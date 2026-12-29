package claude

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// maxStreamResponse é o teto, em bytes, do texto e do resumo do pensamento
// que uma geração acumula. Com DefaultMaxTokens a saída real fica perto de
// 100 KiB; o teto dá folga larga e impede que um destino que não para de
// mandar texto esgote a memória do processo.
const maxStreamResponse = 8 << 20

// errIncompleteRequest é o pedido sem uma das partes que a API exige. É erro
// de quem chama, não da Anthropic, e por isso nem sai da máquina.
var errIncompleteRequest = i18n.New("pedido de geração incompleto: faltam o modelo, o prompt de sistema, o contexto, o pedido ou o esquema")

// Generate executa a geração em streaming no endpoint beta (único com
// fallbacks), com pensamento adaptativo resumido, saída estruturada e cache no
// prefixo estável (system, contexto e, em conversas, o último turno).
func (c *Client) Generate(ctx context.Context, req GenerateRequest, progress func(Progress)) (GenerateResult, error) {
	if !ai.ValidAIModelID(req.Model) || req.System == "" || req.Context == "" || req.Prompt == "" || len(req.Schema) == 0 {
		return GenerateResult{}, &Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRequest}
	}
	for _, t := range req.Turns {
		if t.Prompt == "" || t.Output == "" {
			return GenerateResult{}, &Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRequest}
		}
	}
	cred := c.resolve(ctx)
	if cred.source == sourceNone {
		return GenerateResult{}, &Error{Kind: ai.AIErrorNoCredential, Err: cred.reason}
	}
	notify := func(p Progress) {
		if progress != nil {
			progress(p)
		}
	}
	notify(Progress{Stage: ai.MockGenerationSending})

	params := c.buildParams(ctx, cred, req)
	cli := c.sdk(cred)
	stream := cli.Beta.Messages.NewStreaming(ctx, params)
	defer stream.Close()

	var msg anthropic.BetaMessage
	stage, chars, received := ai.MockGenerationSending, 0, 0
	for stream.Next() {
		ev := stream.Current()
		if err := msg.Accumulate(ev); err != nil {
			c.cfg.Log.Warn("resposta da Anthropic fora de ordem", "error", err)
			return GenerateResult{}, &Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta da Anthropic veio fora de ordem")}
		}
		switch e := ev.AsAny().(type) {
		case anthropic.BetaRawContentBlockStartEvent:
			// Depois de um fallback, o texto recomeça no modelo que assumiu.
			if e.ContentBlock.Type == "fallback" {
				chars = 0
			}
		case anthropic.BetaRawContentBlockDeltaEvent:
			var nextStage, chunk string
			switch d := e.Delta.AsAny().(type) {
			case anthropic.BetaThinkingDelta:
				nextStage, chunk = ai.MockGenerationThinking, d.Thinking
			case anthropic.BetaTextDelta:
				nextStage, chunk = ai.MockGenerationWriting, d.Text
			default:
				continue
			}
			if received += len(chunk); received > maxStreamResponse {
				// A saída cabe em max_tokens; passar muito disso é um destino
				// que não se comporta como a API, e acumular sem fim derrubaria
				// o Resqui por memória.
				c.cfg.Log.Warn("resposta da Anthropic grande demais; descartada", "bytes", received)
				return GenerateResult{}, &Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta da Anthropic passou do tamanho esperado e foi descartada")}
			}
			n := utf8.RuneCountInString(chunk)
			if nextStage != stage {
				stage, chars = nextStage, 0
			}
			chars += n
			notify(Progress{Stage: stage, Chars: chars})
		}
	}
	if err := stream.Err(); err != nil {
		return GenerateResult{}, c.classify(ctx, err, cred, req.Model)
	}

	// O stop_reason vem antes do conteúdo: numa recusa o conteúdo pode estar
	// vazio, e num max_tokens o JSON está pela metade.
	switch msg.StopReason {
	case anthropic.BetaStopReasonRefusal:
		category := cleanID(string(msg.StopDetails.Category))
		c.cfg.Log.Warn("o modelo recusou a geração", "category", category, "model", string(msg.Model))
		if category == "" {
			return GenerateResult{}, &Error{Kind: ai.AIErrorRefusal, Err: i18n.New("o modelo recusou o pedido")}
		}
		return GenerateResult{}, &Error{Kind: ai.AIErrorRefusal, Err: i18n.Errorf("o modelo recusou o pedido (categoria %s)", category)}
	case anthropic.BetaStopReasonMaxTokens, "model_context_window_exceeded":
		return GenerateResult{}, &Error{Kind: ai.AIErrorTruncated,
			Err: i18n.Errorf("a resposta do modelo passou do limite de %d tokens e veio cortada: peça menos mocks de uma vez", params.MaxTokens)}
	case "":
		return GenerateResult{}, &Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta da Anthropic terminou antes do fim")}
	}
	text := finalText(msg)
	if strings.TrimSpace(text) == "" {
		return GenerateResult{}, &Error{Kind: ai.AIErrorUpstream, Err: i18n.New("o modelo não devolveu texto")}
	}
	return GenerateResult{Text: text, Model: string(msg.Model), Usage: usageOf(msg.Usage)}, nil
}

// buildParams monta a chamada. Pensamento adaptativo e esforço só vão quando o
// modelo os aceita (pelas capacidades da lista de modelos; sem saber, vão):
// mandar a um modelo um parâmetro que ele não tem é 400.
func (c *Client) buildParams(ctx context.Context, cred credential, req GenerateRequest) anthropic.BetaMessageNewParams {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = DefaultMaxTokens
	}
	cp, known := c.capabilityOf(ctx, cred, req.Model)
	params := anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(req.Model),
		MaxTokens: maxTokens,
		System: []anthropic.BetaTextBlockParam{{
			Text:         req.System,
			CacheControl: anthropic.NewBetaCacheControlEphemeralParam(),
		}},
		Messages: buildMessages(req),
		OutputConfig: anthropic.BetaOutputConfigParam{
			Format: anthropic.BetaJSONOutputFormatParam{Schema: req.Schema},
		},
		// "default" e não uma lista: num modelo sem fallback a lista é 400, e
		// "default" vira só o modelo pedido (doc do BetaFallbacksParamUnion).
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}
	if !known || cp.adaptive {
		// summarized: o padrão dos modelos novos é omitted, e a tela ficaria
		// sem sinal de vida durante o pensamento.
		adaptive := anthropic.BetaThinkingConfigAdaptiveParam{Display: anthropic.BetaThinkingConfigAdaptiveDisplaySummarized}
		params.Thinking = anthropic.BetaThinkingConfigParamUnion{OfAdaptive: &adaptive}
	}
	if ai.ValidAIEffort(req.Effort) && (!known || cp.effort[req.Effort]) {
		params.OutputConfig.Effort = anthropic.BetaOutputConfigEffort(req.Effort)
	}
	return params
}

// buildMessages monta a conversa mantendo o contexto só no primeiro turno do
// usuário (prefixo cacheável) e reenviando apenas o JSON de cada turno
// anterior, sem blocos de pensamento. Em conversas, marca o último pedido
// para cachear o histórico (teto de 4 marcadores com system e contexto).
func buildMessages(req GenerateRequest) []anthropic.BetaMessageParam {
	msgs := make([]anthropic.BetaMessageParam, 0, 2*len(req.Turns)+1)
	first := true
	addUser := func(text string, markCache bool) {
		var blocks []anthropic.BetaContentBlockParamUnion
		if first {
			block := anthropic.BetaTextBlockParam{Text: req.Context, CacheControl: anthropic.NewBetaCacheControlEphemeralParam()}
			blocks = append(blocks, anthropic.BetaContentBlockParamUnion{OfText: &block})
			first = false
		}
		block := anthropic.BetaTextBlockParam{Text: text}
		if markCache {
			block.CacheControl = anthropic.NewBetaCacheControlEphemeralParam()
		}
		blocks = append(blocks, anthropic.BetaContentBlockParamUnion{OfText: &block})
		msgs = append(msgs, anthropic.NewBetaUserMessage(blocks...))
	}
	for _, t := range req.Turns {
		addUser(t.Prompt, false)
		msgs = append(msgs, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{
			Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(t.Output)},
		}})
	}
	addUser(req.Prompt, len(req.Turns) > 0)
	return msgs
}

// finalText retorna o texto após o último bloco fallback quando ele forma
// JSON válido; caso contrário, tenta a junção completa (caso o fallback tenha
// continuado o parcial).
func finalText(msg anthropic.BetaMessage) string {
	start := 0
	for i, b := range msg.Content {
		if b.Type == "fallback" {
			start = i + 1
		}
	}
	after := blocksText(msg.Content[start:])
	if start == 0 || json.Valid([]byte(after)) {
		return after
	}
	if joined := blocksText(msg.Content); json.Valid([]byte(joined)) {
		return joined
	}
	return after
}

// blocksText junta, na ordem, o texto dos blocos de texto.
func blocksText(blocks []anthropic.BetaContentBlockUnion) string {
	var sb strings.Builder
	for _, b := range blocks {
		if t, ok := b.AsAny().(anthropic.BetaTextBlock); ok {
			sb.WriteString(t.Text)
		}
	}
	return sb.String()
}

// usageOf soma os tokens. Com fallback, o uso de cima cobre só a tentativa que
// respondeu, e cada tentativa vem em Iterations: a soma é o que a pessoa
// gastou.
func usageOf(u anthropic.BetaUsage) ai.MockGenerationUsage {
	var sum ai.MockGenerationUsage
	for _, it := range u.Iterations {
		if it.Type != "message" && it.Type != "fallback_message" {
			continue
		}
		sum.InputTokens += it.InputTokens
		sum.OutputTokens += it.OutputTokens
		sum.CacheReadTokens += it.CacheReadInputTokens
		sum.CacheCreationTokens += it.CacheCreationInputTokens
	}
	if sum != (ai.MockGenerationUsage{}) {
		return sum
	}
	return ai.MockGenerationUsage{
		InputTokens:         u.InputTokens,
		OutputTokens:        u.OutputTokens,
		CacheReadTokens:     u.CacheReadInputTokens,
		CacheCreationTokens: u.CacheCreationInputTokens,
	}
}
