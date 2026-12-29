package openai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptrace"
	"strings"
	"sync"
	"unicode/utf8"

	sdk "github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/param"
	"github.com/openai/openai-go/v4/responses"
	"github.com/openai/openai-go/v4/shared"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// DefaultMaxOutputTokens é o teto padrão de saída (inclui raciocínio), igual
// ao da Anthropic: cobre saídas grandes sem estourar limites por minuto.
const DefaultMaxOutputTokens = 64000

// formatName é o nome do esquema da saída para a OpenAI (o campo name de
// text.format: letras, dígitos, _ e -, até 64).
const formatName = "resqui_mocks"

// errIncompleteRequest é o pedido sem uma das partes que a API exige. É erro
// de quem chama, não da OpenAI, e por isso nem sai da máquina.
var errIncompleteRequest = i18n.New("pedido de geração para a OpenAI incompleto: faltam o modelo, o prompt de sistema, o contexto, o pedido ou o esquema")

// reasoningMode controla os campos de reasoning. Os flags só passam de true
// para false em caso de 400 antes do fluxo (no máximo três tentativas).
type reasoningMode struct {
	reasoning bool
	summary   bool
}

// Generate roda uma geração em fluxo pela Responses (POST /v1/responses):
// store false e strict true explícitos, o prompt de sistema como primeira
// mensagem developer, o contexto abrindo o primeiro turno do usuário, a saída
// pelo esquema de req.Schema e, nos modelos de raciocínio, o esforço e o
// resumo do raciocínio, que é o sinal de vida da tela. progress é chamado a
// cada pedaço (pode ser nil): "sending", "waiting" logo depois de o pedido
// sair e a cada HeartbeatInterval de silêncio, "thinking" com a CONTAGEM do
// resumo (o texto nunca sai daqui) e "writing". Cancelar ctx interrompe a
// chamada e solta a conexão. O erro é um *llm.Error.
func (c *Client) Generate(ctx context.Context, _ ai.AIProviderSettings, req llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error) {
	if req.Model == "" || !ai.ValidAIModelIDFor(ai.AIProviderOpenAI, req.Model) || req.System == "" ||
		req.Context == "" || req.Prompt == "" || len(req.Schema) == 0 {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRequest}
	}
	for _, t := range req.Turns {
		if t.Prompt == "" || t.Output == "" {
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRequest}
		}
	}
	schema, err := parseRequestSchema(req.Schema)
	if err != nil {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRequest}
	}
	cred := c.resolveCredential(ctx)
	if cred.source == ai.AICredentialNone {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorNoCredential, Err: cred.reason}
	}
	k, known := lookupKnownModel(req.Model)
	if known && k.window > 0 {
		// A janela da tabela é larga (1,05 milhão), e isto quase nunca
		// recusa; mas o que nem no melhor caso cabe não sai da máquina.
		cons, opt := llm.EstimateTokens(llm.RequestBytes(req))
		w := llm.Window{ContextTokens: k.window, MaxOutputTokens: k.maxOutput}
		if llm.Fit(cons, opt, w) == ai.MockGenerationFitTooBig {
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorContext,
				Err: i18n.Errorf("o pedido tem cerca de %d tokens e não cabe na janela de %d tokens do modelo %q: escolha menos alvos ou desligue os corpos dos exemplos", cons, k.window, req.Model)}
		}
	}

	g := &generation{c: c, req: req, schema: schema, key: cred.value}
	g.hb = aihttp.StartHeartbeat(c.heartbeat, g.notify(progress), llm.Progress{Stage: ai.MockGenerationWaiting})
	defer g.hb.Stop()
	defer g.close()
	g.hb.Emit(llm.Progress{Stage: ai.MockGenerationSending})

	mode := reasoningMode{reasoning: !k.noReasoning, summary: !k.noReasoning}
	for {
		res, f, err := g.attempt(ctx, mode)
		if err == nil {
			return res, nil
		}
		switch {
		case f != nil && mode.summary && isSummaryError(*f):
			c.cfg.Log.Info("a OpenAI recusou o resumo do raciocínio; repetindo sem ele", "model", req.Model)
			mode.summary = false
			continue
		case f != nil && f.status == 400 && mode.reasoning && isReasoningError(*f):
			c.cfg.Log.Info("a OpenAI recusou o raciocínio para este modelo; repetindo sem ele", "model", req.Model)
			mode = reasoningMode{}
			continue
		}
		return llm.GenerateResult{}, err
	}
}

// generation é o estado de uma chamada a Generate.
type generation struct {
	c      *Client
	req    llm.GenerateRequest
	schema map[string]any
	key    string
	hb     *aihttp.Heartbeat[llm.Progress]

	// mu protege closed: depois de Generate voltar, nenhum progresso sai
	// (o rastreio do HTTP roda em outra goroutine).
	mu     sync.Mutex
	closed bool
}

// notify é a função que o batimento chama: o progress de quem pediu, calado
// depois do fim.
func (g *generation) notify(progress func(llm.Progress)) func(llm.Progress) {
	if progress == nil {
		return nil
	}
	return func(p llm.Progress) {
		g.mu.Lock()
		done := g.closed
		g.mu.Unlock()
		if !done {
			progress(p)
		}
	}
}

// close cala o progresso.
func (g *generation) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
}

// attempt faz uma tentativa. Devolve o resultado ou o *llm.Error e, quando a
// falha foi um erro HTTP antes de o fluxo começar, a falha lida — é por ela
// que Generate decide repetir sem o resumo ou sem o raciocínio.
func (g *generation) attempt(ctx context.Context, mode reasoningMode) (llm.GenerateResult, *apiFailure, error) {
	c := g.c
	ctx, watchdog := aihttp.Watch(ctx, c.timeouts)
	defer watchdog.Stop()
	// O "waiting" sai quando o pedido acaba de ser escrito no fio: dali em
	// diante é a OpenAI que trabalha. Numa repetição do SDK ele sai de novo.
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) {
		if i.Err == nil {
			g.hb.Emit(llm.Progress{Stage: ai.MockGenerationWaiting})
		}
	}})
	call := &sdkCall{watchdog: watchdog, limit: c.maxStreamBytes, key: g.key}
	svc := c.responseService(call)
	stream := svc.NewStreaming(ctx, g.buildParams(mode))
	defer stream.Close()

	var (
		budget   = aihttp.Budget{Max: c.maxTextBytes}
		text     strings.Builder
		stage    string
		chars    int
		refused  bool
		final    *responses.Response
		terminal string
	)
	for stream.Next() {
		ev := stream.Current()
		switch ev.Type {
		case "response.reasoning_summary_text.delta", "response.output_text.delta":
			if err := budget.Add(len(ev.Delta)); err != nil {
				c.cfg.Log.Warn("resposta da OpenAI grande demais; descartada", "bytes", budget.Used())
				return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta da OpenAI passou do tamanho esperado e foi descartada")}
			}
			next := ai.MockGenerationThinking
			if ev.Type == "response.output_text.delta" {
				next = ai.MockGenerationWriting
				text.WriteString(ev.Delta)
			}
			if next != stage {
				stage, chars = next, 0
			}
			chars += utf8.RuneCountInString(ev.Delta)
			g.hb.Emit(llm.Progress{Stage: stage, Chars: chars})
		case "response.refusal.delta":
			// O texto da recusa não interessa: ela vira o tipo refusal.
			refused = true
			g.hb.Touch()
		case "response.completed", "response.incomplete", "response.failed":
			r := ev.Response
			final, terminal = &r, ev.Type
		case "error":
			e := aihttp.APIError{Code: aihttp.CleanID(ev.Code), Param: aihttp.CleanID(ev.Param), Message: aihttp.CleanMessage(ev.Message, g.key)}
			return llm.GenerateResult{}, nil, c.fromFailure(failureFromStream(e), g.req.Model)
		default:
			// Os eventos de estrutura (created, output_item.added…) e os
			// novos, que a OpenAI acrescenta sem aviso (keepalive), só
			// mostram que a conexão está viva.
			g.hb.Touch()
		}
		if final != nil {
			break
		}
	}
	if err := stream.Err(); err != nil {
		var f *apiFailure
		var apierr *sdk.Error
		if errors.As(err, &apierr) && watchdog.Cause() == nil {
			parsed := failureFromSDK(apierr, g.key)
			f = &parsed
		}
		return llm.GenerateResult{}, f, c.classify(ctx, err, watchdog, g.key, g.req.Model)
	}
	if final == nil {
		if watchdog.Cause() != nil || ctx.Err() != nil {
			return llm.GenerateResult{}, nil, c.classify(ctx, context.Cause(ctx), watchdog, g.key, g.req.Model)
		}
		// "After iteration ends, check whether you received a response
		// completion, failure, or incomplete event. If none arrived …
		// report an interrupted response."
		c.cfg.Log.Warn("a resposta da OpenAI terminou sem evento final")
		return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.New("a resposta da OpenAI terminou antes do fim: tente de novo")}
	}
	res, err := g.buildResult(final, terminal, refused, text.String())
	return res, nil, err
}

// buildResult lê o evento final. O estado vem antes do conteúdo: uma resposta
// cortada traz o JSON pela metade, e uma recusa vem com status completed.
func (g *generation) buildResult(final *responses.Response, terminal string, refused bool, deltas string) (llm.GenerateResult, error) {
	c := g.c
	if served := aihttp.CleanID(final.Model); served != "" && served != g.req.Model {
		// A OpenAI responde com a versão fixa (gpt-6.2-sol-2026-11-04); o
		// resultado leva o id pedido, que é o que a tela e a conversa usam.
		c.cfg.Log.Info("a OpenAI respondeu por uma versão do modelo pedido", "requested", g.req.Model, "served", served)
	}
	status := string(final.Status)
	switch {
	case terminal == "response.failed" || status == "failed":
		e, _ := aihttp.ParseErrorObject([]byte(final.Error.RawJSON()), g.key)
		if e.Code == "" {
			e.Code = aihttp.CleanID(string(final.Error.Code))
		}
		return llm.GenerateResult{}, c.fromFailure(failureFromStream(e), g.req.Model)
	case terminal == "response.incomplete" || status == "incomplete":
		reason := aihttp.CleanID(final.IncompleteDetails.Reason)
		c.cfg.Log.Warn("a resposta da OpenAI veio incompleta", "reason", reason, "model", g.req.Model)
		switch reason {
		case "max_output_tokens", "reasoning_deadline_exceeded":
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorTruncated,
				Err: i18n.Errorf("a resposta do modelo da OpenAI passou do limite de %d tokens e veio cortada: peça menos mocks de uma vez", g.maxTokens())}
		case "content_filter":
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorRefusal, Err: i18n.New("o filtro de conteúdo da OpenAI interrompeu a resposta")}
		}
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("a OpenAI devolveu uma resposta incompleta (%s)", firstNonEmpty(reason))}
	case status != "" && status != "completed":
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("a OpenAI terminou a resposta no estado %q", aihttp.CleanID(status))}
	}
	output, outputRefused := extractOutputText(*final)
	if refused || outputRefused {
		c.cfg.Log.Warn("o modelo da OpenAI recusou a geração", "model", g.req.Model)
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorRefusal, Err: i18n.New("o modelo da OpenAI recusou o pedido")}
	}
	// O texto final é o da resposta completa (o dos deltas é provisório até
	// o response.completed); sem saída na resposta, valem os deltas.
	text := output
	if text == "" {
		text = deltas
	}
	if len(text) > c.maxTextBytes {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta da OpenAI passou do tamanho esperado e foi descartada")}
	}
	if strings.TrimSpace(text) == "" {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("o modelo da OpenAI não devolveu texto")}
	}
	return llm.GenerateResult{Text: text, Model: g.req.Model, Usage: convertUsage(final.Usage)}, nil
}

// extractOutputText junta, na ordem, o texto das partes output_text das
// mensagens da resposta, e diz se alguma parte é uma recusa.
func extractOutputText(r responses.Response) (string, bool) {
	var sb strings.Builder
	refused := false
	for _, item := range r.Output {
		if item.Type != "message" {
			continue
		}
		for _, part := range item.Content {
			switch part.Type {
			case "output_text":
				sb.WriteString(part.Text)
			case "refusal":
				refused = true
			}
		}
	}
	return sb.String(), refused
}

// convertUsage traduz o uso da OpenAI. Aqui input_tokens INCLUI os tokens
// lidos do cache e os escritos nele (na Anthropic, não): a entrada comum é a
// diferença. output_tokens já inclui o raciocínio. Os números vêm de fora e
// passam por aihttp.ClampTokens.
func convertUsage(u responses.ResponseUsage) ai.MockGenerationUsage {
	input := aihttp.ClampTokens(u.InputTokens)
	cached := aihttp.ClampTokens(u.InputTokensDetails.CachedTokens)
	written := aihttp.ClampTokens(u.InputTokensDetails.CacheWriteTokens)
	return ai.MockGenerationUsage{
		InputTokens:         max(input-cached-written, 0),
		OutputTokens:        aihttp.ClampTokens(u.OutputTokens),
		CacheReadTokens:     cached,
		CacheCreationTokens: written,
	}
}

// maxTokens é o teto de saída da geração: o do pedido, ou o padrão, nunca
// acima da saída máxima de um modelo conhecido.
func (g *generation) maxTokens() int64 {
	n := g.req.MaxTokens
	if n <= 0 {
		n = DefaultMaxOutputTokens
	}
	if k, ok := lookupKnownModel(g.req.Model); ok && k.maxOutput > 0 {
		n = min(n, int64(k.maxOutput))
	}
	return n
}

// buildParams monta o corpo do pedido. Vão sempre store false (o padrão da
// Responses é guardar a resposta por 30 dias) e strict true (o padrão é
// false, e o esquema viraria sugestão). Nunca vão instructions (nos GPT-6.2
// em diante ele vai depois do input e é cobrado sem cache), metadata, user,
// prompt_cache_key, background (guarda os dados mesmo com store false) nem
// previous_response_id (exige store).
func (g *generation) buildParams(mode reasoningMode) responses.ResponseNewParams {
	p := responses.ResponseNewParams{
		Model:           shared.ResponsesModel(g.req.Model),
		Store:           param.NewOpt(false),
		MaxOutputTokens: param.NewOpt(g.maxTokens()),
		Input:           responses.ResponseNewParamsInputUnion{OfInputItemList: buildInput(g.req)},
		Text: responses.ResponseTextConfigParam{Format: responses.ResponseFormatTextConfigUnionParam{
			OfJSONSchema: &responses.ResponseFormatTextJSONSchemaConfigParam{
				Name:   formatName,
				Schema: g.schema,
				Strict: param.NewOpt(true),
			},
		}},
	}
	if mode.reasoning {
		if ai.ValidAIEffort(g.req.Effort) {
			p.Reasoning.Effort = shared.ReasoningEffort(g.req.Effort)
		}
		if mode.summary {
			// "auto": sem resumo pedido, o raciocínio não manda nada, e a
			// tela ficaria minutos parada num esforço alto.
			p.Reasoning.Summary = shared.ReasoningSummaryAuto
		}
	}
	return p
}

// buildInput monta a conversa: o prompt de sistema como primeira mensagem
// developer (estável, para o prefixo de cache), o contexto da coleção como o
// primeiro texto do primeiro turno do usuário (nunca no developer: é dado não
// confiável e ganharia autoridade de instrução), e cada turno anterior com o
// texto JSON que o modelo devolveu. O histórico só cresce, e o prefixo
// cacheado não muda; o cache da OpenAI é automático, por prefixo.
func buildInput(req llm.GenerateRequest) responses.ResponseInputParam {
	textPart := func(s string) responses.ResponseInputContentUnionParam {
		return responses.ResponseInputContentUnionParam{OfInputText: &responses.ResponseInputTextParam{Text: s}}
	}
	msg := func(role responses.EasyInputMessageRole, parts ...responses.ResponseInputContentUnionParam) responses.ResponseInputItemUnionParam {
		return responses.ResponseInputItemUnionParam{OfMessage: &responses.EasyInputMessageParam{
			Role:    role,
			Content: responses.EasyInputMessageContentUnionParam{OfInputItemContentList: parts},
		}}
	}
	items := responses.ResponseInputParam{msg(responses.EasyInputMessageRoleDeveloper, textPart(req.System))}
	first := true
	addUser := func(prompt string) {
		if first {
			items = append(items, msg(responses.EasyInputMessageRoleUser, textPart(req.Context), textPart(prompt)))
			first = false
			return
		}
		items = append(items, msg(responses.EasyInputMessageRoleUser, textPart(prompt)))
	}
	for _, t := range req.Turns {
		addUser(t.Prompt)
		items = append(items, responses.ResponseInputItemUnionParam{OfMessage: &responses.EasyInputMessageParam{
			Role:    responses.EasyInputMessageRoleAssistant,
			Content: responses.EasyInputMessageContentUnionParam{OfString: param.NewOpt(t.Output)},
		}})
	}
	addUser(req.Prompt)
	return items
}

// parseRequestSchema converte o JSON em map[string]any mantendo apenas o topo
// como json.RawMessage para preservar a ordem interna das chaves na saída
// estruturada (alvo antes do código).
func parseRequestSchema(raw json.RawMessage) (map[string]any, error) {
	var topLevel map[string]json.RawMessage
	if err := json.Unmarshal(raw, &topLevel); err != nil || len(topLevel) == 0 {
		return nil, errIncompleteRequest
	}
	out := make(map[string]any, len(topLevel))
	for k, v := range topLevel {
		out[k] = v
	}
	return out, nil
}
