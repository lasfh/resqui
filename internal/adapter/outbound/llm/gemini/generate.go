package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// DefaultMaxOutputTokens é o teto padrão de saída (inclui raciocínio), igual
// ao dos demais provedores de nuvem.
const DefaultMaxOutputTokens = 64000

var errIncompleteRequest = i18n.New("pedido de geração para o Gemini incompleto: faltam o modelo, o prompt de sistema, o contexto, o pedido ou o esquema")

// thinkingMode controla o bloco thinkingConfig enviado ao Gemini. Os flags só
// passam de true para false em caso de HTTP 400 antes do fluxo (máximo 3 tentativas).
type thinkingMode struct {
	enabled  bool
	thoughts bool
}

type contentPart struct {
	Text    string `json:"text,omitempty"`
	Thought bool   `json:"thought,omitempty"`
}

type contentMessage struct {
	Role  string        `json:"role,omitempty"`
	Parts []contentPart `json:"parts"`
}

type thinkingConfig struct {
	ThinkingLevel   string `json:"thinkingLevel,omitempty"`
	ThinkingBudget  *int   `json:"thinkingBudget,omitempty"`
	IncludeThoughts *bool  `json:"includeThoughts,omitempty"`
}

type generationConfig struct {
	MaxOutputTokens    int64           `json:"maxOutputTokens,omitempty"`
	ResponseMimeType   string          `json:"responseMimeType"`
	ResponseJSONSchema json.RawMessage `json:"responseJsonSchema"`
	ThinkingConfig     *thinkingConfig `json:"thinkingConfig,omitempty"`
}

type generateRequestBody struct {
	SystemInstruction *contentMessage  `json:"systemInstruction,omitempty"`
	Contents          []contentMessage `json:"contents"`
	GenerationConfig  generationConfig `json:"generationConfig"`
}

type streamChunk struct {
	Candidates []struct {
		Content *struct {
			Parts []contentPart `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata *struct {
		PromptTokenCount        int64 `json:"promptTokenCount"`
		CandidatesTokenCount    int64 `json:"candidatesTokenCount"`
		ThoughtsTokenCount      int64 `json:"thoughtsTokenCount"`
		CachedContentTokenCount int64 `json:"cachedContentTokenCount"`
	} `json:"usageMetadata"`
	ModelVersion string `json:"modelVersion"`
}

// Generate executa uma geração em streaming via
// POST /models/{model}:streamGenerateContent?alt=sse com responseJsonSchema
// (preservando a ordem das chaves de req.Schema), systemInstruction estável e
// controle de raciocínio conforme a família do modelo.
func (c *Client) Generate(ctx context.Context, _ ai.AIProviderSettings, req llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error) {
	if req.Model == "" || !ai.ValidAIModelIDFor(ai.AIProviderGemini, req.Model) || req.System == "" ||
		req.Context == "" || req.Prompt == "" || len(req.Schema) == 0 {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRequest}
	}
	for _, t := range req.Turns {
		if t.Prompt == "" || t.Output == "" {
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRequest}
		}
	}
	if !validSchemaObject(req.Schema) {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRequest}
	}
	cred := c.resolveCredential(ctx)
	if cred.source == ai.AICredentialNone {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorNoCredential, Err: cred.reason}
	}
	w := c.Window(ctx, ai.AIProviderSettings{Provider: ai.AIProviderGemini, Model: req.Model})
	if w.ContextTokens > 0 {
		cons, opt := llm.EstimateTokens(llm.RequestBytes(req))
		if llm.Fit(cons, opt, w) == ai.MockGenerationFitTooBig {
			return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorContext,
				Err: i18n.Errorf("o pedido tem cerca de %d tokens e não cabe na janela de %d tokens do modelo %q: escolha menos alvos ou desligue os corpos dos exemplos", cons, w.ContextTokens, req.Model)}
		}
	}

	g := &generation{c: c, req: req, window: w, key: cred.value}
	g.hb = aihttp.StartHeartbeat(c.heartbeat, g.notify(progress), llm.Progress{Stage: ai.MockGenerationWaiting})
	defer g.hb.Stop()
	defer g.close()
	g.hb.Emit(llm.Progress{Stage: ai.MockGenerationSending})

	mode := thinkingMode{enabled: true, thoughts: true}
	for {
		res, f, err := g.attempt(ctx, mode)
		if err == nil {
			return res, nil
		}
		switch {
		case f != nil && mode.thoughts && isThoughtsError(*f):
			c.cfg.Log.Info("o Gemini recusou o resumo do raciocínio; repetindo sem ele", "model", req.Model)
			mode.thoughts = false
			continue
		case f != nil && mode.enabled && isThinkingError(*f):
			c.cfg.Log.Info("o Gemini recusou o raciocínio para este modelo; repetindo sem ele", "model", req.Model)
			mode = thinkingMode{}
			continue
		}
		return llm.GenerateResult{}, err
	}
}

type generation struct {
	c      *Client
	req    llm.GenerateRequest
	window llm.Window
	key    string
	hb     *aihttp.Heartbeat[llm.Progress]

	mu     sync.Mutex
	closed bool
}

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

func (g *generation) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
}

func (g *generation) attempt(ctx context.Context, mode thinkingMode) (llm.GenerateResult, *apiFailure, error) {
	c := g.c
	ctx, watchdog := aihttp.Watch(ctx, c.timeouts)
	defer watchdog.Stop()

	modelURL, err := aihttp.RouteURL(c.base(), "/models/"+g.req.Model)
	if err != nil {
		return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: err}
	}
	payload, err := json.Marshal(g.buildBody(mode))
	if err != nil {
		return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncompleteRequest}
	}

	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) {
		if i.Err == nil {
			g.hb.Emit(llm.Progress{Stage: ai.MockGenerationWaiting})
		}
	}})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, modelURL+":streamGenerateContent?alt=sse", bytes.NewReader(payload))
	if err != nil {
		return llm.GenerateResult{}, nil, c.classify(ctx, err, watchdog, g.key, g.req.Model)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set(apiKeyHeader, g.key)

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return llm.GenerateResult{}, nil, c.classify(ctx, err, watchdog, g.key, g.req.Model)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		f := readAPIError(resp, g.key)
		return llm.GenerateResult{}, &f, c.fromFailure(f, g.req.Model)
	}

	sse := aihttp.NewSSE(watchdog.Body(resp.Body), aihttp.Limits{Total: c.maxStreamBytes})
	var (
		budget       = aihttp.Budget{Max: c.maxTextBytes}
		text         strings.Builder
		stage        string
		chars        int
		finishReason string
		servedModel  string
		usage        ai.MockGenerationUsage
	)
	for {
		ev, err := sse.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if errors.Is(err, aihttp.ErrTooLarge) {
				c.cfg.Log.Warn("resposta do Gemini grande demais; descartada", "bytes", budget.Used())
				return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta do Gemini passou do tamanho esperado e foi descartada")}
			}
			if watchdog.Cause() != nil || ctx.Err() != nil {
				return llm.GenerateResult{}, nil, c.classify(ctx, err, watchdog, g.key, g.req.Model)
			}
			c.cfg.Log.Warn("a conexão com o Gemini caiu no meio da resposta", "error", aihttp.CleanMessage(err.Error()))
			return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.New("a conexão com o Gemini caiu no meio da resposta: tente de novo")}
		}
		if ev.Done() || len(bytes.TrimSpace(ev.Data)) == 0 {
			g.hb.Touch()
			continue
		}
		if f, ok := parseAPIError(ev.Data, g.key); ok {
			return llm.GenerateResult{}, nil, c.fromFailure(f, g.req.Model)
		}
		var chunk streamChunk
		if json.Unmarshal(ev.Data, &chunk) != nil {
			c.cfg.Log.Warn("resposta do Gemini num formato inesperado")
			return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta do Gemini veio num formato inesperado")}
		}
		if chunk.ModelVersion != "" {
			servedModel = aihttp.CleanID(chunk.ModelVersion)
		}
		if chunk.UsageMetadata != nil {
			prompt := aihttp.ClampTokens(chunk.UsageMetadata.PromptTokenCount)
			cached := aihttp.ClampTokens(chunk.UsageMetadata.CachedContentTokenCount)
			out := aihttp.ClampTokens(chunk.UsageMetadata.CandidatesTokenCount) + aihttp.ClampTokens(chunk.UsageMetadata.ThoughtsTokenCount)
			usage = ai.MockGenerationUsage{
				InputTokens:     max(prompt-cached, 0),
				OutputTokens:    out,
				CacheReadTokens: cached,
			}
		}
		if chunk.PromptFeedback != nil && chunk.PromptFeedback.BlockReason != "" {
			c.cfg.Log.Warn("o modelo do Gemini recusou a geração", "model", g.req.Model, "reason", aihttp.CleanID(chunk.PromptFeedback.BlockReason))
			return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorRefusal, Err: i18n.New("o filtro de segurança do Gemini interrompeu a resposta")}
		}
		if len(chunk.Candidates) == 0 {
			g.hb.Touch()
			continue
		}
		cand := chunk.Candidates[0]
		if cand.Content != nil {
			for _, part := range cand.Content.Parts {
				if part.Text == "" {
					continue
				}
				if err := budget.Add(len(part.Text)); err != nil {
					c.cfg.Log.Warn("resposta do Gemini grande demais; descartada", "bytes", budget.Used())
					return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta do Gemini passou do tamanho esperado e foi descartada")}
				}
				next := ai.MockGenerationWriting
				if part.Thought {
					next = ai.MockGenerationThinking
				} else {
					text.WriteString(part.Text)
				}
				if next != stage {
					stage, chars = next, 0
				}
				chars += utf8.RuneCountInString(part.Text)
				g.hb.Emit(llm.Progress{Stage: stage, Chars: chars})
			}
		}
		if cand.FinishReason != "" {
			finishReason = aihttp.CleanID(cand.FinishReason)
		}
	}

	if finishReason == "" {
		c.cfg.Log.Warn("a resposta do Gemini terminou sem evento final")
		return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.New("a resposta do Gemini terminou antes do fim: tente de novo")}
	}
	if servedModel != "" && servedModel != g.req.Model {
		c.cfg.Log.Info("o Gemini respondeu por uma versão do modelo pedido", "requested", g.req.Model, "served", servedModel)
	}
	switch finishReason {
	case "STOP":
	case "MAX_TOKENS":
		c.cfg.Log.Warn("a resposta do Gemini veio incompleta", "reason", finishReason, "model", g.req.Model)
		return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorTruncated,
			Err: i18n.Errorf("a resposta do modelo do Gemini passou do limite de %d tokens e veio cortada: peça menos mocks de uma vez", g.maxTokens())}
	case "SAFETY", "RECITATION", "PROHIBITED_CONTENT", "BLOCKLIST", "SPII", "IMAGE_SAFETY":
		c.cfg.Log.Warn("o modelo do Gemini recusou a geração", "reason", finishReason, "model", g.req.Model)
		return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorRefusal, Err: i18n.New("o filtro de segurança do Gemini interrompeu a resposta")}
	default:
		c.cfg.Log.Warn("a resposta do Gemini veio incompleta", "reason", finishReason, "model", g.req.Model)
		return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("o Gemini terminou a resposta no estado %q", finishReason)}
	}
	outText := text.String()
	if strings.TrimSpace(outText) == "" {
		return llm.GenerateResult{}, nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("o modelo do Gemini não devolveu texto")}
	}
	return llm.GenerateResult{Text: outText, Model: g.req.Model, Usage: usage}, nil, nil
}

func (g *generation) maxTokens() int64 {
	n := g.req.MaxTokens
	if n <= 0 {
		n = DefaultMaxOutputTokens
	}
	if g.window.MaxOutputTokens > 0 {
		n = min(n, int64(g.window.MaxOutputTokens))
	}
	return n
}

func (g *generation) buildBody(mode thinkingMode) generateRequestBody {
	body := generateRequestBody{
		SystemInstruction: &contentMessage{Parts: []contentPart{{Text: g.req.System}}},
		Contents:          buildContents(g.req),
		GenerationConfig: generationConfig{
			MaxOutputTokens:    g.maxTokens(),
			ResponseMimeType:   "application/json",
			ResponseJSONSchema: g.req.Schema,
		},
	}
	if mode.enabled {
		tc := &thinkingConfig{}
		if strings.HasPrefix(g.req.Model, "gemini-2.5") {
			b := thinkingBudgetFor(g.req.Effort)
			tc.ThinkingBudget = &b
		} else {
			tc.ThinkingLevel = thinkingLevelFor(g.req.Effort)
		}
		if mode.thoughts {
			t := true
			tc.IncludeThoughts = &t
		}
		body.GenerationConfig.ThinkingConfig = tc
	}
	return body
}

func thinkingLevelFor(effort string) string {
	switch effort {
	case ai.AIEffortLow:
		return "LOW"
	case ai.AIEffortHigh:
		return "HIGH"
	default:
		return "MEDIUM"
	}
}

func thinkingBudgetFor(effort string) int {
	switch effort {
	case ai.AIEffortLow:
		return 1024
	case ai.AIEffortHigh:
		return 24576
	default:
		return 8192
	}
}

func buildContents(req llm.GenerateRequest) []contentMessage {
	var out []contentMessage
	first := true
	addUser := func(prompt string) {
		if first {
			out = append(out, contentMessage{
				Role:  "user",
				Parts: []contentPart{{Text: req.Context}, {Text: prompt}},
			})
			first = false
			return
		}
		out = append(out, contentMessage{
			Role:  "user",
			Parts: []contentPart{{Text: prompt}},
		})
	}
	for _, t := range req.Turns {
		addUser(t.Prompt)
		out = append(out, contentMessage{
			Role:  "model",
			Parts: []contentPart{{Text: t.Output}},
		})
	}
	addUser(req.Prompt)
	return out
}

func validSchemaObject(raw json.RawMessage) bool {
	var topLevel map[string]json.RawMessage
	return json.Unmarshal(raw, &topLevel) == nil && len(topLevel) > 0
}
