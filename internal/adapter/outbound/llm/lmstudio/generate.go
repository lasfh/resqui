package lmstudio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// generatePath é o único endpoint do LM Studio que aplica json_schema strict;
// /v1/responses e /v1/messages ignoram o esquema e /api/v1/chat recusa response_format.
const generatePath = "/v1/chat/completions"

const (
	// modelOverhead reserva tokens para template de chat e marcadores de papel.
	modelOverhead = 256
	// outputWithoutWindow limita max_tokens quando o modelo não está carregado e a
	// janela padrão do aplicativo não é informada pela API.
	outputWithoutWindow = 8192
)

const schemaName = "mocks"

// requestBody omite reasoning_effort, temperature e ttl para preservar a
// configuração do aplicativo.
type requestBody struct {
	Model          string         `json:"model"`
	Messages       []message      `json:"messages"`
	Stream         bool           `json:"stream"`
	StreamOptions  streamOptions  `json:"stream_options"`
	MaxTokens      int            `json:"max_tokens"`
	ResponseFormat responseFormat `json:"response_format"`
}

// message leva o conteúdo em texto, a única forma medida (a de lista de
// partes não foi).
type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type streamOptions struct {
	// IncludeUsage é o que faz o LM Studio mandar o uso, num pedaço a mais
	// com choices vazio antes do [DONE]; sem ele, não há uso nenhum (medido).
	IncludeUsage bool `json:"include_usage"`
}

type responseFormat struct {
	Type       string     `json:"type"`
	JSONSchema jsonSchema `json:"json_schema"`
}

type jsonSchema struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

// streamChunk é um evento do fluxo, nos campos que o Resqui lê. O raciocínio tem
// dois nomes: reasoning_content (o padrão, com a opção "separate
// reasoning_content" ligada no aplicativo) e reasoning (gpt-oss).
type streamChunk struct {
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Content          json.RawMessage `json:"content"`
			ReasoningContent json.RawMessage `json:"reasoning_content"`
			Reasoning        json.RawMessage `json:"reasoning"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int64 `json:"prompt_tokens"`
		CompletionTokens int64 `json:"completion_tokens"`
	} `json:"usage"`
}

// Generate roda uma geração em fluxo no LM Studio. Antes de mandar qualquer
// coisa da coleção, confere na lista que o modelo existe e é de conversa (um
// id que não está lá seria respondido por outro modelo, com 200) e calcula o
// teto da saída pela janela da instância carregada; um pedido que nem na
// estimativa otimista cabe é o erro context, sem chamar a geração. O
// progresso passa pelas etapas sending, waiting (com o batimento a cada
// silêncio), thinking (só a contagem) e writing. Cancelar ctx fecha a
// conexão, e o LM Studio para a geração (medido; durante a leitura do prompt
// ele só para depois de terminá-la).
func (c *Client) Generate(ctx context.Context, cfg ai.AIProviderSettings, req llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error) {
	if req.Model == "" {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorModel, Err: errNoModel}
	}
	if !ai.ValidAIModelIDFor(ai.AIProviderLMStudio, req.Model) {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorModel, Err: errNoModel}
	}
	if !isComplete(req) {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRq}
	}
	l, base, token, err := c.fetchModels(ctx, cfg)
	if err != nil {
		return llm.GenerateResult{}, err
	}
	m, err := l.verify(req.Model, base)
	if err != nil {
		return llm.GenerateResult{}, err
	}
	conservative, optimistic := llm.EstimateTokens(llm.RequestBytes(req))
	limit, err := c.outputLimit(m, conservative, optimistic, req.MaxTokens)
	if err != nil {
		return llm.GenerateResult{}, err
	}
	body, err := json.Marshal(requestBody{
		Model:          req.Model,
		Messages:       buildMessages(req),
		Stream:         true,
		StreamOptions:  streamOptions{IncludeUsage: true},
		MaxTokens:      limit,
		ResponseFormat: responseFormat{Type: "json_schema", JSONSchema: jsonSchema{Name: schemaName, Strict: true, Schema: req.Schema}},
	})
	if err != nil {
		// Só o esquema pode falhar aqui (um json.RawMessage inválido); é
		// defeito de quem montou o pedido.
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRq}
	}

	// A primeira etapa sai antes do batimento, e só depois de tudo o que
	// pode falhar sem rede: até aqui, uma falha ainda volta como JSON na rota
	// (o 422 de context, o 409 de no-credential), e não no meio do fluxo.
	if progress != nil {
		progress(llm.Progress{Stage: ai.MockGenerationSending})
	}
	ctx, watchdog := aihttp.Watch(ctx, c.timeouts)
	defer watchdog.Stop()
	httpReq, err := c.newRequest(ctx, http.MethodPost, base, generatePath, token, body)
	if err != nil {
		return llm.GenerateResult{}, err
	}
	httpReq.Header.Set("Accept", "text/event-stream")

	// Daqui em diante todo progresso passa pelo batimento, que serializa as
	// emissões: a função da rota escreve no fluxo da tela e não pode ser
	// chamada por duas goroutines.
	waiting := llm.Progress{Stage: ai.MockGenerationWaiting}
	hb := aihttp.StartHeartbeat(c.heartbeat, progress, waiting)
	defer hb.Stop()
	hb.Emit(waiting)

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return llm.GenerateResult{}, c.connectionError(ctx, watchdog, err, base, token)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return llm.GenerateResult{}, c.statusError(aihttp.ReadError(resp, token), base, req.Model, token != "")
	}
	if !isSSE(resp.Header.Get("Content-Type")) {
		// O 200 que não é fluxo: o {"error": "Unexpected endpoint…"} de um
		// LM Studio antigo, ou outro programa na porta.
		e := aihttp.ReadError(resp, token)
		if e.NotJSON {
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errVersion(base)}
		}
		return llm.GenerateResult{}, c.statusError(e, base, req.Model, token != "")
	}
	res, err := c.readStream(ctx, watchdog, resp.Body, hb, base, token, limit)
	if err != nil {
		return llm.GenerateResult{}, err
	}
	if err := c.checkOverflow(ctx, cfg, m, res.Usage); err != nil {
		return llm.GenerateResult{}, err
	}
	// O modelo do resultado é o id pedido, já conferido na lista: o que vem
	// nos pedaços é o id da instância ("google/gemma-4-e2b:2", medido), e
	// compará-lo daria falso "modelo trocado".
	res.Model = req.Model
	return res, nil
}

// checkOverflow recusa respostas cuja soma entrada + saída exceda a
// janela da instância carregada: o LM Studio descarta parte da conversa sem
// erro e termina com "stop". Se não havia janela conhecida antes da geração
// (carga automática), relê a lista ao final.
func (c *Client) checkOverflow(ctx context.Context, cfg ai.AIProviderSettings, m localModel, usage ai.MockGenerationUsage) error {
	used := usage.InputTokens + usage.OutputTokens
	if usage.InputTokens <= 0 || usage.OutputTokens <= 0 {
		return nil
	}
	window := m.window
	if window <= 0 {
		l, _, _, err := c.fetchModels(ctx, cfg)
		if err != nil {
			return nil
		}
		if after, ok := l.find(m.id); ok {
			window = after.window
		}
	}
	if window <= 0 || used <= int64(window) {
		return nil
	}
	c.cfg.Log.Warn("a resposta do LM Studio passou da janela do modelo carregado; descartada",
		"model", m.id, "window", window, "input_tokens", usage.InputTokens, "output_tokens", usage.OutputTokens)
	return &llm.Error{Kind: ai.AIErrorTruncated,
		Err: i18n.Errorf("a entrada (%d tokens) e a resposta (%d tokens) passaram da janela de %d tokens do modelo carregado no LM Studio, que descartou parte da conversa no meio da geração: carregue o modelo com uma janela maior no LM Studio ou peça menos mocks de uma vez", usage.InputTokens, usage.OutputTokens, window)}
}

// isComplete valida os campos antes de chamar o servidor, pois um pedido
// inválido ainda dispara a carga do modelo antes de retornar 400.
func isComplete(req llm.GenerateRequest) bool {
	if req.System == "" || req.Context == "" || req.Prompt == "" || !json.Valid(req.Schema) ||
		!bytes.HasPrefix(bytes.TrimSpace(req.Schema), []byte("{")) {
		return false
	}
	for _, t := range req.Turns {
		if t.Prompt == "" || t.Output == "" {
			return false
		}
	}
	return true
}

// outputLimit calcula max_tokens com base na janela da instância carregada (ou
// outputWithoutWindow quando não carregada), recusando como context se nem a
// estimativa otimista couber com a saída mínima.
func (c *Client) outputLimit(m localModel, conservative, optimistic int, requested int64) (int, error) {
	limit := outputWithoutWindow
	if m.window > 0 {
		if optimistic+llm.MinOutputTokens > m.window {
			c.cfg.Log.Warn("o pedido não cabe na janela do modelo do LM Studio; nada foi mandado",
				"model", m.id, "window", m.window, "estimate", conservative)
			return 0, &llm.Error{Kind: ai.AIErrorContext,
				Err: i18n.Errorf("o pedido (cerca de %d tokens) não cabe na janela de %d tokens do modelo %q carregado no LM Studio: carregue o modelo com uma janela maior no LM Studio, ou escolha menos alvos ou desligue os corpos dos exemplos", conservative, m.window, m.id)}
		}
		limit = m.window - conservative - c.overhead
		if limit < llm.MinOutputTokens {
			limit = m.window - optimistic
		}
		limit = min(limit, llm.ReservedOutputTokens)
	}
	if requested > 0 && requested < int64(limit) {
		limit = int(requested)
	}
	return limit, nil
}

// buildMessages monta a conversa: o prompt de sistema, o contexto da coleção na
// frente do primeiro pedido (o prefixo estável que o cache de prompt do
// LM Studio aproveita) e cada turno anterior com a saída dele como resposta
// do assistente.
func buildMessages(req llm.GenerateRequest) []message {
	msgs := make([]message, 0, 2*len(req.Turns)+2)
	msgs = append(msgs, message{Role: "system", Content: req.System})
	first := true
	addUser := func(text string) {
		if first {
			text = req.Context + "\n\n" + text
			first = false
		}
		msgs = append(msgs, message{Role: "user", Content: text})
	}
	for _, t := range req.Turns {
		addUser(t.Prompt)
		msgs = append(msgs, message{Role: "assistant", Content: t.Output})
	}
	addUser(req.Prompt)
	return msgs
}

// isSSE diz se a resposta é text/event-stream.
func isSSE(contentType string) bool {
	m, _, err := mime.ParseMediaType(contentType)
	return err == nil && m == "text/event-stream"
}

// readStream lê os eventos até o [DONE] (ou o fim do corpo) e confere o motivo
// do fim antes do texto: num "length" o JSON está pela metade.
func (c *Client) readStream(ctx context.Context, watchdog *aihttp.Watchdog, body io.Reader, hb *aihttp.Heartbeat[llm.Progress],
	base, token string, limit int) (llm.GenerateResult, error) {
	sse := aihttp.NewSSE(watchdog.Body(io.NopCloser(body)), aihttp.Limits{})
	var (
		budget       aihttp.Budget
		text         strings.Builder
		finishReason string
		usage        ai.MockGenerationUsage
		stage        string
		chars        int
	)
	advance := func(nextStage string, chunk string) {
		if nextStage != stage {
			stage, chars = nextStage, 0
		}
		chars += utf8.RuneCountInString(chunk)
		hb.Emit(llm.Progress{Stage: stage, Chars: chars})
	}
	for {
		ev, err := sse.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return llm.GenerateResult{}, c.readError(ctx, watchdog, err, base, token)
		}
		if ev.Done() {
			break
		}
		if e, ok := aihttp.ParseError(ev.Data, token); ok || ev.Name == "error" {
			// O erro de janela estourada chega assim, dentro do 200 do fluxo
			// (medido): "event: error" e "data: {"error": {…}}", sem [DONE].
			return llm.GenerateResult{}, c.streamError(e, base)
		}
		var p streamChunk
		if err := json.Unmarshal(ev.Data, &p); err != nil {
			c.cfg.Log.Warn("pedaço do fluxo do LM Studio que não é JSON", "address", base, "bytes", len(ev.Data))
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errBadFormat}
		}
		if p.Usage != nil {
			usage.InputTokens = aihttp.ClampTokens(p.Usage.PromptTokens)
			usage.OutputTokens = aihttp.ClampTokens(p.Usage.CompletionTokens)
		}
		// O pedaço final de uso vem com choices vazio.
		for _, ch := range p.Choices {
			if ch.Index != 0 {
				continue
			}
			reasoning := jsonString(ch.Delta.ReasoningContent) + jsonString(ch.Delta.Reasoning)
			content := jsonString(ch.Delta.Content)
			if err := budget.Add(len(reasoning) + len(content)); err != nil {
				c.cfg.Log.Warn("resposta do LM Studio grande demais; descartada", "address", base, "bytes", budget.Used())
				return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("ler a resposta do LM Studio: %w", err)}
			}
			if reasoning != "" {
				// Apenas a contagem de caracteres do raciocínio é emitida.
				advance(ai.MockGenerationThinking, reasoning)
			}
			if content != "" {
				text.WriteString(content)
				advance(ai.MockGenerationWriting, content)
			}
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				finishReason = *ch.FinishReason
			}
		}
	}
	switch finishReason {
	case "":
		// Sem motivo do fim: o fluxo acabou no meio (servidor fechado, LM
		// Studio que caiu).
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncomplete}
	case "length":
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorTruncated,
			Err: i18n.Errorf("a resposta do LM Studio passou do limite de %d tokens e veio cortada: carregue o modelo com uma janela maior no LM Studio ou peça menos mocks de uma vez", limit)}
	case "content_filter":
		// O LM Studio não tem recusa (medido); um servidor compatível que a
		// tenha a manda assim.
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorRefusal, Err: errRefusal}
	}
	if strings.TrimSpace(text.String()) == "" {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errNoText}
	}
	return llm.GenerateResult{Text: text.String(), Usage: usage}, nil
}

// jsonString devolve o valor JSON quando é texto; null, ausente ou outra coisa
// dão "".
func jsonString(raw json.RawMessage) string {
	if len(raw) == 0 || raw[0] != '"' {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// readError classifica a falha ao ler o corpo do fluxo.
func (c *Client) readError(ctx context.Context, watchdog *aihttp.Watchdog, err error, base, token string) *llm.Error {
	switch {
	case watchdog.Cause() != nil:
		return c.timeoutError(watchdog.Cause(), base, false)
	case ctx.Err() != nil:
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: errCanceled}
	case errors.Is(err, aihttp.ErrTooLarge):
		c.cfg.Log.Warn("resposta do LM Studio grande demais; descartada", "address", base)
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("ler a resposta do LM Studio: %w", err)}
	}
	c.cfg.Log.Warn("a conexão com o LM Studio caiu no meio da resposta", "address", base, "error", aihttp.CleanMessage(err.Error(), token))
	return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("a conexão com o LM Studio em %s caiu no meio da resposta: tente de novo", base)}
}
