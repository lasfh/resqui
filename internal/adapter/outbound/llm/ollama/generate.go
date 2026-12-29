package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// defaultNumPredict limita options.num_predict para evitar loops infinitos em
// modelos pequenos e manter pedidos pequenos no degrau num_ctx de 16384
// (janelas maiores consomem memória linearmente).
const defaultNumPredict = 8192

// templateOverhead é o que o template de chat do modelo soma à entrada (os
// marcadores de papel de cada mensagem), que a estimativa por bytes não vê.
const templateOverhead = 512

// windowSteps são as janelas que a geração pede (options.num_ctx).
// Degraus, e não a conta exata: trocar num_ctx recarrega o modelo (0,65 s
// num modelo de 400 MB, medido; dezenas de segundos num grande), e com
// degraus os turnos de uma conversa caem quase sempre na mesma janela.
var windowSteps = []int{8192, 16384, 32768, 65536, 131072}

// errIncompleteRequest é o pedido sem uma das partes da geração. É erro de
// quem chama, e por isso nem sai da máquina.
var errIncompleteRequest = i18n.New("pedido ao Ollama incompleto: faltam o modelo, o prompt de sistema, o contexto, o pedido ou o esquema")

// errNoModel é a geração sem um modelo do Ollama escolhido (ou com um id
// que não tem a forma de um): o tipo model, que a tela resolve levando à
// aba IA.
var errNoModel = i18n.New("nenhum modelo do Ollama escolhido: escolha um na aba IA")

// plan é o tamanho da chamada: a janela pedida e o teto de saída.
type plan struct {
	numCtx     int
	numPredict int
}

// buildPlan define num_ctx e num_predict pela estimativa de tokens da entrada e
// pela janela do modelo (0 = desconhecida), recusando antes do envio quando nem
// a estimativa otimista cabe com a saída mínima.
func buildPlan(req llm.GenerateRequest, window int) (plan, error) {
	conservative, optimistic := llm.EstimateTokens(llm.RequestBytes(req))
	output := defaultNumPredict
	if req.MaxTokens > 0 && req.MaxTokens < int64(output) {
		output = int(req.MaxTokens)
	}
	if window > 0 {
		if optimistic+llm.MinOutputTokens > window {
			return plan{}, i18n.Errorf("o pedido tem cerca de %d tokens e o modelo %s do Ollama aceita até %d: escolha menos alvos, desligue os corpos dos exemplos ou use um modelo com janela maior", conservative, req.Model, window)
		}
		if fits := window - conservative - templateOverhead; fits < output {
			output = max(fits, min(llm.MinOutputTokens, output))
		}
	}
	needed := conservative + output + templateOverhead
	numCtx := 0
	for _, step := range windowSteps {
		if step >= needed {
			numCtx = step
			break
		}
	}
	if numCtx == 0 {
		// Além do maior degrau: a conta arredondada para cima, em blocos de
		// 8192.
		numCtx = (needed + 8191) / 8192 * 8192
	}
	if window > 0 && numCtx > window {
		numCtx = window
	}
	return plan{numCtx: numCtx, numPredict: output}, nil
}

// chatMessage é uma mensagem de /api/chat.
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// chatOptions são as options de /api/chat que o Resqui manda. Os nomes
// errados não dão erro no Ollama (são ignorados em silêncio, medido): um
// teste trava estes.
type chatOptions struct {
	NumCtx     int `json:"num_ctx"`
	NumPredict int `json:"num_predict"`
}

// chatRequest define o corpo de POST /api/chat. Truncate e Shift vão sempre
// explícitos como false (sem omitempty) para evitar corte silencioso do prompt
// ou da conversa. think e keep_alive são omitidos para respeitar o padrão do
// modelo e do servidor Ollama.
type chatRequest struct {
	Model    string          `json:"model"`
	Messages []chatMessage   `json:"messages"`
	Format   json.RawMessage `json:"format"`
	Stream   bool            `json:"stream"`
	Truncate bool            `json:"truncate"`
	Shift    bool            `json:"shift"`
	Options  chatOptions     `json:"options"`
}

// buildMessages monta a conversa: o sistema, o contexto abrindo o primeiro
// turno do usuário, e cada turno anterior com a saída dele como resposta do
// assistente.
func buildMessages(req llm.GenerateRequest) []chatMessage {
	msgs := make([]chatMessage, 0, 2*len(req.Turns)+2)
	msgs = append(msgs, chatMessage{Role: "system", Content: req.System})
	first := true
	addUser := func(text string) {
		if first {
			text = req.Context + "\n\n" + text
			first = false
		}
		msgs = append(msgs, chatMessage{Role: "user", Content: text})
	}
	for _, t := range req.Turns {
		addUser(t.Prompt)
		msgs = append(msgs, chatMessage{Role: "assistant", Content: t.Output})
	}
	addUser(req.Prompt)
	return msgs
}

// chatChunk é uma linha do fluxo NDJSON de /api/chat.
type chatChunk struct {
	Message struct {
		Content  string `json:"content"`
		Thinking string `json:"thinking"`
	} `json:"message"`
	Done            bool   `json:"done"`
	DoneReason      string `json:"done_reason"`
	PromptEvalCount int64  `json:"prompt_eval_count"`
	EvalCount       int64  `json:"eval_count"`
}

// Generate executa a geração em streaming via POST /api/chat após validar
// modelo (instalado, de texto e local) e janela. Cancela o servidor ao
// cancelar ctx.
func (c *Client) Generate(ctx context.Context, cfg ai.AIProviderSettings, req llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error) {
	if req.Model == "" || !ai.ValidAIModelIDFor(ai.AIProviderOllama, req.Model) {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorModel, Err: errNoModel}
	}
	if req.System == "" || req.Context == "" || req.Prompt == "" || len(req.Schema) == 0 || !json.Valid(req.Schema) {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRequest}
	}
	for _, t := range req.Turns {
		if t.Prompt == "" || t.Output == "" {
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRequest}
		}
	}
	addr, err := base(cfg)
	if err != nil {
		return llm.GenerateResult{}, err
	}

	info, err := c.checkModel(ctx, addr, req.Model)
	if err != nil {
		return llm.GenerateResult{}, err
	}
	p, err := buildPlan(req, info.window)
	if err != nil {
		c.cfg.Log.Warn("o pedido não cabe na janela do modelo do Ollama; nada foi mandado", "window", info.window)
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorContext, Err: err}
	}
	body, err := json.Marshal(chatRequest{
		Model: req.Model, Messages: buildMessages(req), Format: req.Schema, Stream: true,
		Options: chatOptions{NumCtx: p.numCtx, NumPredict: p.numPredict},
	})
	if err != nil {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("montar o pedido ao Ollama: %w", err)}
	}
	u, err := aihttp.LocalURL(addr, "/api/chat")
	if err != nil {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errInvalidAddress}
	}

	// A primeira etapa sai só depois de tudo o que pode falhar antes de o
	// pedido sair (o modelo ausente, da nuvem ou de embeddings, o contexto que
	// não cabe, o Ollama fora do ar na conferência): até aqui, a falha ainda
	// volta como JSON na rota (o 422 de context, com o diálogo oferecendo
	// ajustar), e não como evento no meio de um fluxo já aberto — como no
	// LM Studio.
	if progress != nil {
		progress(llm.Progress{Stage: ai.MockGenerationSending})
	}
	gctx, watchdog := aihttp.Watch(ctx, c.timeouts)
	defer watchdog.Stop()
	httpReq, err := http.NewRequestWithContext(gctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errInvalidAddress}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/x-ndjson")

	// Daqui em diante todo progresso passa pelo batimento, que serializa as
	// emissões dele com as nossas. A espera sai antes do Do porque o Do só
	// volta com o cabeçalho, e o Ollama só manda o cabeçalho depois de
	// carregar o modelo e ler o prompt inteiro (53 s medidos em CPU).
	waiting := llm.Progress{Stage: ai.MockGenerationWaiting}
	hb := aihttp.StartHeartbeat(c.heartbeat, progress, waiting)
	defer hb.Stop()
	hb.Emit(waiting)
	c.cfg.Log.Info("geração no Ollama", "model", req.Model, "num_ctx", p.numCtx, "num_predict", p.numPredict)

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return llm.GenerateResult{}, c.noConnection(gctx, err, addr, true)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return llm.GenerateResult{}, c.byStatus(aihttp.ReadError(resp), addr, req.Model, p.numCtx)
	}
	return c.readStream(gctx, watchdog.Body(resp.Body), hb, req.Model, addr, p)
}

// checkModel faz a conferência de antes da geração, com o prazo curto: o
// modelo está instalado, não é da nuvem e gera texto. Devolve o que se sabe
// dele (a janela, para planejar).
func (c *Client) checkModel(ctx context.Context, addr, id string) (modelInfo, error) {
	cctx, watchdog := c.withShortTimeout(ctx)
	defer watchdog.Stop()
	m, err := c.findModel(cctx, addr, id)
	if err != nil {
		return modelInfo{}, err
	}
	if m.cloud {
		c.cfg.Log.Warn("modelo da nuvem do Ollama recusado; nada foi mandado")
		return modelInfo{}, &llm.Error{Kind: ai.AIErrorModel, Err: errCloudModel}
	}
	if !m.isTextModel() {
		return modelInfo{}, &llm.Error{Kind: ai.AIErrorModel, Err: i18n.Errorf("o modelo %s do Ollama não gera texto (é de embeddings ou de outro tipo): escolha outro na aba IA", id)}
	}
	return m, nil
}

// readStream lê o NDJSON de /api/chat até a linha com done: true. O texto do
// raciocínio (message.thinking) só é contado; o da resposta
// (message.content) é juntado. Só done_reason "stop" é um fim bom: "length"
// é a resposta cortada (pelo num_predict, ou pela janela, com shift: false),
// e um fluxo que acaba sem done está incompleto, mesmo com 200.
func (c *Client) readStream(ctx context.Context, body io.Reader, hb *aihttp.Heartbeat[llm.Progress], model, addr string, p plan) (llm.GenerateResult, error) {
	lines := aihttp.NewLines(body, aihttp.Limits{})
	var (
		text      strings.Builder
		budget    aihttp.Budget
		stage     string
		chars     int
		doneChunk chatChunk
	)
	for {
		line, err := lines.Next()
		if err == io.EOF {
			c.cfg.Log.Warn("a resposta do Ollama terminou sem a linha final")
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta do Ollama terminou antes do fim")}
		}
		if err != nil {
			return llm.GenerateResult{}, c.noConnection(ctx, err, addr, true)
		}
		if e, ok := aihttp.ParseError(line); ok {
			return llm.GenerateResult{}, c.midStreamError(e, model, p.numCtx)
		}
		var chunk chatChunk
		if err := json.Unmarshal(line, &chunk); err != nil {
			c.cfg.Log.Warn("linha do fluxo do Ollama fora do formato", "error", err)
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta do Ollama veio num formato inesperado")}
		}
		thinking, content := chunk.Message.Thinking, chunk.Message.Content
		if err := budget.Add(len(thinking) + len(content)); err != nil {
			c.cfg.Log.Warn("resposta do Ollama grande demais; descartada", "bytes", budget.Used())
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("ler a resposta do Ollama: %w", err)}
		}
		for _, part := range []struct{ stage, text string }{
			{ai.MockGenerationThinking, thinking},
			{ai.MockGenerationWriting, content},
		} {
			if part.text == "" {
				continue
			}
			if part.stage != stage {
				stage, chars = part.stage, 0
			}
			chars += utf8.RuneCountInString(part.text)
			hb.Emit(llm.Progress{Stage: stage, Chars: chars})
		}
		text.WriteString(content)
		if chunk.Done {
			doneChunk = chunk
			break
		}
	}
	switch doneChunk.DoneReason {
	case "stop":
	case "length":
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorTruncated,
			Err: i18n.Errorf("a resposta do Ollama passou do limite de %d tokens (numa janela de %d) e veio cortada: peça menos mocks de uma vez", p.numPredict, p.numCtx)}
	default:
		reason := aihttp.CleanID(doneChunk.DoneReason)
		c.cfg.Log.Warn("o Ollama terminou a resposta com um motivo inesperado", "reason", reason)
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("o Ollama terminou a resposta com o motivo %q", reason)}
	}
	if strings.TrimSpace(text.String()) == "" {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("o Ollama não devolveu texto: tente de novo ou escolha outro modelo")}
	}
	usage := ai.MockGenerationUsage{
		InputTokens:  aihttp.ClampTokens(doneChunk.PromptEvalCount),
		OutputTokens: aihttp.ClampTokens(doneChunk.EvalCount),
	}
	c.cfg.Log.Info("geração no Ollama terminada", "model", model, "input_tokens", usage.InputTokens, "output_tokens", usage.OutputTokens)
	// O modelo do resultado é o id pedido, já conferido: o nome que o
	// servidor local diz ter usado não é confiável.
	return llm.GenerateResult{Text: text.String(), Model: model, Usage: usage}, nil
}
