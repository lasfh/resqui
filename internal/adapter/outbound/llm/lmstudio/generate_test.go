package lmstudio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// testSchema é a forma do esquema de mockgen.OutputSchema, com as chaves
// na ordem em que vão ao servidor.
const testSchema = `{"type":"object","properties":{"mocks":{"type":"array","items":{"type":"object","properties":{"target":{"type":"string","enum":["T1"]},"name":{"type":"string"},"code":{"type":"string"}},"required":["target","name","code"],"additionalProperties":false}},"state":{"type":"string"},"notes":{"type":"string"}},"required":["mocks","state","notes"],"additionalProperties":false}`

// testResponse é o texto JSON que o modelo devolve nos testes.
const testResponse = `{"mocks":[{"target":"T1","name":"Lista","code":"function handle(req, ctx) { return {status: 200} }"}],"state":"","notes":"ok"}`

func sampleRequest() llm.GenerateRequest {
	return llm.GenerateRequest{
		Model:   "google/gemma-4-e2b",
		System:  "prompt de sistema inventado",
		Context: "<collection_context>coleção inventada</collection_context>",
		Prompt:  "pedido inventado",
		Schema:  json.RawMessage(testSchema),
	}
}

// sseChunk é um pedaço de /v1/chat/completions na forma medida: o "model"
// é o id da instância, não o pedido.
func sseChunk(delta map[string]any, finish string) string {
	var reason any
	if finish != "" {
		reason = finish
	}
	b, _ := json.Marshal(map[string]any{
		"id": "chatcmpl-inventado", "object": "chat.completion.chunk", "created": 1797452150,
		"model": "google/gemma-4-e2b:2", "system_fingerprint": "google/gemma-4-e2b",
		"choices": []any{map[string]any{"index": 0, "delta": delta, "logprobs": nil, "finish_reason": reason}},
	})
	return string(b)
}

// usageChunk é o pedaço só de uso, com choices vazio (include_usage).
func usageChunk(input, output int) string {
	return fmt.Sprintf(`{"id":"chatcmpl-inventado","object":"chat.completion.chunk","created":1797452150,"model":"google/gemma-4-e2b:2",`+
		`"choices":[],"usage":{"prompt_tokens":%d,"completion_tokens":%d,"total_tokens":%d,"completion_tokens_details":{"reasoning_tokens":0}}}`,
		input, output, input+output)
}

// measuredStream é a sequência de um fluxo que deu certo: raciocínio (quando
// pedido), o texto em pedaços, o fim, o uso e o [DONE].
func measuredStream(reasoning []string, field string, text string, finish string) []string {
	var evs []string
	for i, r := range reasoning {
		d := map[string]any{field: r}
		if i == 0 {
			d["role"] = "assistant"
		}
		evs = append(evs, sseChunk(d, ""))
	}
	for len(text) > 0 {
		n := min(7, len(text))
		evs = append(evs, sseChunk(map[string]any{"content": text[:n]}, ""))
		text = text[n:]
	}
	evs = append(evs, sseChunk(map[string]any{}, finish), usageChunk(25, 30), "[DONE]")
	return evs
}

// streamHandler responde em text/event-stream, escrevendo cada trecho como veio (já
// com "data:" e a linha em branco; ver sseData), com uma pausa opcional entre
// eles.
func streamHandler(evs []string, delay time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		for _, e := range evs {
			if r.Context().Err() != nil {
				return
			}
			io.WriteString(w, e)
			fl.Flush()
			if delay > 0 {
				time.Sleep(delay)
			}
		}
	}
}

// sseData prepara eventos "data:" para streamHandler.
func sseData(evs []string) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = "data: " + e + "\n\n"
	}
	return out
}

// progressLog guarda as etapas recebidas, seguro para goroutines.
type progressLog struct {
	mu   sync.Mutex
	list []llm.Progress
}

func (p *progressLog) record(pr llm.Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = append(p.list, pr)
}

func (p *progressLog) snapshot() []llm.Progress {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]llm.Progress(nil), p.list...)
}

// stages devolve a sequência de etapas sem repetições seguidas.
func (p *progressLog) stages() []string {
	var out []string
	for _, pr := range p.snapshot() {
		if len(out) == 0 || out[len(out)-1] != pr.Stage {
			out = append(out, pr.Stage)
		}
	}
	return out
}

func TestGenerateWithReasoning(t *testing.T) {
	clearEnv(t)
	for _, field := range []string{"reasoning_content", "reasoning"} {
		t.Run(field, func(t *testing.T) {
			f := newFakeServer(t)
			f.use(respondJSON(http.StatusOK, measuredList(16384)),
				streamHandler(sseData(measuredStream([]string{"\n", "Pensando", " no pedido"}, field, testResponse, "stop")), 0))
			c, log := f.client(t, "")
			var pr progressLog
			req := sampleRequest()
			req.Turns = []llm.Turn{{Prompt: "pedido anterior inventado", Output: testResponse}}
			res, err := c.Generate(context.Background(), f.testCfg, req, pr.record)
			if err != nil {
				t.Fatal(err)
			}
			if res.Text != testResponse || res.Model != "google/gemma-4-e2b" ||
				res.Usage != (ai.MockGenerationUsage{InputTokens: 25, OutputTokens: 30}) {
				t.Errorf("resultado = %+v", res)
			}
			want := []string{ai.MockGenerationSending, ai.MockGenerationWaiting, ai.MockGenerationThinking, ai.MockGenerationWriting}
			if got := pr.stages(); fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("etapas = %v", got)
			}
			last := pr.snapshot()[len(pr.snapshot())-1]
			if last.Chars != len(testResponse) {
				t.Errorf("último progresso = %+v", last)
			}
			for _, p := range pr.snapshot() {
				if p.Stage == ai.MockGenerationThinking && p.Chars > len("\nPensando no pedido") {
					t.Errorf("contagem do raciocínio = %d", p.Chars)
				}
			}
			if strings.Contains(log.String(), "Pensando") {
				t.Error("o texto do raciocínio foi ao log")
			}
			assertRequestBody(t, f, req, 16384)
		})
	}
}

// assertRequestBody confere o pedido que chegou ao servidor: a forma medida do
// /v1/chat/completions, sem reasoning_effort, com o teto da janela.
func assertRequestBody(t *testing.T, f *fakeServer, req llm.GenerateRequest, window int) {
	t.Helper()
	seen := f.seen("/v1/chat/completions")
	if len(seen) != 1 {
		t.Fatalf("pedidos de geração = %d", len(seen))
	}
	p := seen[0]
	if p.method != http.MethodPost || p.query != "" || p.header.Get("Content-Type") != "application/json" ||
		p.header.Get("Accept") != "text/event-stream" || p.header.Get("Authorization") != "" {
		t.Errorf("pedido = %s %s?%s %v", p.method, p.path, p.query, p.header)
	}
	var body struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
		Stream        bool `json:"stream"`
		StreamOptions struct {
			IncludeUsage bool `json:"include_usage"`
		} `json:"stream_options"`
		MaxTokens      int `json:"max_tokens"`
		ResponseFormat struct {
			Type       string `json:"type"`
			JSONSchema struct {
				Name   string          `json:"name"`
				Strict bool            `json:"strict"`
				Schema json.RawMessage `json:"schema"`
			} `json:"json_schema"`
		} `json:"response_format"`
	}
	if err := json.Unmarshal([]byte(p.raw), &body); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"reasoning_effort", "reasoning", "temperature", "ttl", "max_completion_tokens"} {
		if _, ok := p.body[forbidden]; ok {
			t.Errorf("o corpo leva %s", forbidden)
		}
	}
	if body.Model != req.Model || !body.Stream || !body.StreamOptions.IncludeUsage ||
		body.ResponseFormat.Type != "json_schema" || body.ResponseFormat.JSONSchema.Name != "mocks" || !body.ResponseFormat.JSONSchema.Strict ||
		string(body.ResponseFormat.JSONSchema.Schema) != testSchema {
		t.Errorf("corpo = %s", p.raw)
	}
	// A ordem das chaves do esquema chega como foi escrita: alvo antes do código.
	if i, j := strings.Index(p.raw, `"target"`), strings.Index(p.raw, `"code"`); i < 0 || i > j {
		t.Error("a ordem do esquema mudou")
	}
	var roles []string
	for _, m := range body.Messages {
		if _, ok := m.Content.(string); !ok {
			t.Errorf("conteúdo que não é texto: %v", m.Content)
		}
		roles = append(roles, m.Role)
	}
	want := []string{"system"}
	for range req.Turns {
		want = append(want, "user", "assistant")
	}
	want = append(want, "user")
	if fmt.Sprint(roles) != fmt.Sprint(want) {
		t.Errorf("papéis = %v", roles)
	}
	if body.Messages[0].Content != req.System || body.Messages[1].Content != req.Context+"\n\n"+firstPrompt(req) ||
		body.Messages[len(body.Messages)-1].Content != lastPrompt(req) {
		t.Errorf("mensagens = %+v", body.Messages)
	}
	if window > 0 {
		cons, _ := llm.EstimateTokens(llm.RequestBytes(req))
		if want := min(window-cons-modelOverhead, llm.ReservedOutputTokens); body.MaxTokens != want {
			t.Errorf("max_tokens = %d, quer %d", body.MaxTokens, want)
		}
	}
}

func firstPrompt(req llm.GenerateRequest) string {
	if len(req.Turns) > 0 {
		return req.Turns[0].Prompt
	}
	return req.Prompt
}

func lastPrompt(req llm.GenerateRequest) string {
	if len(req.Turns) > 0 {
		return req.Prompt
	}
	return req.Context + "\n\n" + req.Prompt
}

func TestGenerateWithoutReasoningOrProgress(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	// Sem instância carregada: a janela é a padrão do aplicativo, que a API
	// não diz, e o teto é outputWithoutWindow.
	f.use(nil, streamHandler(sseData(measuredStream(nil, "", testResponse, "stop")), 0))
	c, _ := f.client(t, "")
	res, err := c.Generate(context.Background(), f.testCfg, sampleRequest(), nil)
	if err != nil || res.Text != testResponse {
		t.Fatalf("Generate = %+v, %v", res, err)
	}
	if got := f.seen("/v1/chat/completions")[0].body["max_tokens"]; got != float64(outputWithoutWindow) {
		t.Errorf("max_tokens = %v", got)
	}
}

// A entrada cabe, a entrada mais a resposta não: o LM Studio não dá erro,
// descarta parte da conversa e termina com "stop" (medido: 7.259 + 2.465 numa
// janela de 8192). O Resqui vê pelo uso e devolve truncated, como o Ollama
// com shift: false — e não um sucesso escrito sem o começo do pedido.
func TestResponseExceedingWindowReturnsTruncated(t *testing.T) {
	clearEnv(t)
	overflow := func(input, output int) []string {
		return sseData([]string{sseChunk(map[string]any{"role": "assistant", "content": testResponse}, ""),
			sseChunk(map[string]any{}, "stop"), usageChunk(input, output), "[DONE]"})
	}
	cases := []struct {
		name          string
		before, after int // a janela da instância na lista antes e depois da geração (0: sem instância)
		input, output int
		wantTruncated bool
		wantLists     int
	}{
		{"carregado, passou", 8192, 8192, 7259, 2465, true, 1},
		{"carregado, coube", 8192, 8192, 6000, 2192, false, 1},
		{"carregado pela geração, passou", 0, 8192, 7259, 2465, true, 2},
		{"carregado pela geração, coube", 0, 8192, 3000, 500, false, 2},
		{"janela desconhecida até depois", 0, 0, 70000, 9000, false, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			var lists int
			var mu sync.Mutex
			f.use(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				lists++
				window := tc.before
				if lists > 1 {
					window = tc.after
				}
				mu.Unlock()
				respondJSON(http.StatusOK, measuredList(window))(w, r)
			}, streamHandler(overflow(tc.input, tc.output), 0))
			c, log := f.client(t, "")
			res, err := c.Generate(context.Background(), f.testCfg, sampleRequest(), nil)
			if tc.wantTruncated {
				if llm.KindOf(err) != ai.AIErrorTruncated || !strings.Contains(err.Error(), fmt.Sprintf("a entrada (%d tokens) e a resposta (%d tokens) passaram da janela de 8192 tokens", tc.input, tc.output)) {
					t.Errorf("Generate = %+v, %v (%s)", res, err, llm.KindOf(err))
				}
				for _, s := range errorTexts(err)[1:] {
					if strings.Contains(s, "passaram da janela") {
						t.Errorf("sem tradução: %q", s)
					}
				}
				if !strings.Contains(log.String(), "passou da janela") {
					t.Errorf("log = %s", log.String())
				}
			} else if err != nil || res.Text != testResponse {
				t.Errorf("Generate = %+v, %v", res, err)
			}
			if got := len(f.seen("/api/v1/models")); got != tc.wantLists {
				t.Errorf("listas = %d, quer %d", got, tc.wantLists)
			}
		})
	}
}

func TestOutputLimitByWindow(t *testing.T) {
	c := New(Config{})
	cases := []struct {
		name        string
		window      int
		cons, opt   int
		requested   int64
		want        int
		wantContext bool
	}{
		{"janela grande", 131072, 5000, 3400, 0, llm.ReservedOutputTokens, false},
		{"janela de 16384", 16384, 5000, 3400, 0, 16384 - 5000 - modelOverhead, false},
		{"conservadora não deixa o mínimo", 8192, 6500, 4400, 0, 8192 - 4400, false},
		{"nem a otimista cabe", 8192, 9000, 6200, 0, 0, true},
		{"sem instância", 0, 90000, 60000, 0, outputWithoutWindow, false},
		{"pedido menor manda", 131072, 100, 70, 1000, 1000, false},
	}
	for _, tc := range cases {
		limit, err := c.outputLimit(localModel{id: "a/b", window: tc.window}, tc.cons, tc.opt, tc.requested)
		if tc.wantContext {
			if llm.KindOf(err) != ai.AIErrorContext || !strings.Contains(err.Error(), "cerca de 9000 tokens") ||
				!strings.Contains(err.Error(), "janela de 8192 tokens") || !strings.Contains(err.Error(), "carregue o modelo com uma janela maior no LM Studio") {
				t.Errorf("%s: %v", tc.name, err)
			}
			continue
		}
		if err != nil || limit != tc.want {
			t.Errorf("%s: teto = %d, %v (quer %d)", tc.name, limit, err, tc.want)
		}
	}
}

func TestOversizedContextNotSent(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.use(respondJSON(http.StatusOK, measuredList(8192)), streamHandler(sseData(measuredStream(nil, "", testResponse, "stop")), 0))
	c, _ := f.client(t, "")
	req := sampleRequest()
	req.Context = "<collection_context>" + strings.Repeat("dado inventado ", 3000) + "</collection_context>"
	var pr progressLog
	_, err := c.Generate(context.Background(), f.testCfg, req, pr.record)
	if llm.KindOf(err) != ai.AIErrorContext || !strings.Contains(err.Error(), "8192") {
		t.Errorf("Generate = %v", err)
	}
	if n := len(f.seen("/v1/chat/completions")); n != 0 || len(pr.snapshot()) != 0 {
		t.Errorf("pedidos = %d, progresso = %v", n, pr.snapshot())
	}
}

func TestUnlistedModelNotSent(t *testing.T) {
	// Um id que não está na lista seria respondido, com 200, pelo modelo que
	// estiver carregado (medido): a conferência vem antes.
	clearEnv(t)
	cases := map[string]string{
		"nao-existe/xyz":                       "não está no LM Studio",
		"text-embedding-nomic-embed-text-v1.5": "não é de conversa",
		"":                                     "nenhum modelo do LM Studio escolhido",
		"id com espaço":                        "nenhum modelo do LM Studio escolhido",
	}
	for id, substr := range cases {
		f := newFakeServer(t)
		f.use(nil, streamHandler(sseData(measuredStream(nil, "", testResponse, "stop")), 0))
		c, _ := f.client(t, "")
		req := sampleRequest()
		req.Model = id
		_, err := c.Generate(context.Background(), f.testCfg, req, nil)
		if llm.KindOf(err) != ai.AIErrorModel || !strings.Contains(err.Error(), substr) {
			t.Errorf("%q: %v", id, err)
		}
		if n := len(f.seen("/v1/chat/completions")); n != 0 {
			t.Errorf("%q: %d pedidos", id, n)
		}
	}
}

func TestIncompleteRequestDoesNotCallServer(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c, _ := f.client(t, "")
	corrupt := []func(*llm.GenerateRequest){
		func(r *llm.GenerateRequest) { r.System = "" },
		func(r *llm.GenerateRequest) { r.Context = "" },
		func(r *llm.GenerateRequest) { r.Prompt = "" },
		func(r *llm.GenerateRequest) { r.Schema = nil },
		func(r *llm.GenerateRequest) { r.Schema = json.RawMessage(`{"type":`) },
		func(r *llm.GenerateRequest) { r.Schema = json.RawMessage(`"texto"`) },
		func(r *llm.GenerateRequest) { r.Turns = []llm.Turn{{Prompt: "a"}} },
	}
	for i, fn := range corrupt {
		req := sampleRequest()
		fn(&req)
		if _, err := c.Generate(context.Background(), f.testCfg, req, nil); llm.KindOf(err) != ai.AIErrorUpstream {
			t.Errorf("%d: %v", i, err)
		}
	}
	if n := len(f.requests); n != 0 {
		t.Errorf("%d pedidos", n)
	}
}

// TestLMStudioErrorTable cobre os formatos de erro retornados pelo LM Studio.
func TestLMStudioErrorTable(t *testing.T) {
	clearEnv(t)
	contextOverflow := "The number of tokens to keep from the initial prompt is greater than the context length. Try to load the model with a larger context length, or provide a shorter input"
	cases := []struct {
		name    string
		handler http.HandlerFunc
		kind    string
		substr  string
	}{
		{"janela sem fluxo", respondJSON(400, `{"error":"`+contextOverflow+`"}`), ai.AIErrorContext, "janela maior"},
		{"janela no fluxo", streamHandler([]string{"event: error\ndata: {\"error\":{\"message\":\"" + contextOverflow + "\"},\"message\":\"" + contextOverflow + "\"}\n\n"}, 0),
			ai.AIErrorContext, "janela maior"},
		{"janela no fluxo sem linha em branco final", streamHandler([]string{"event: error\ndata: {\"error\":{\"message\":\"" + contextOverflow + "\"}}"}, 0),
			ai.AIErrorContext, "janela maior"},
		{"erro em data sem nome de evento", streamHandler(sseData([]string{sseChunk(map[string]any{"content": "{"}, ""), `{"error":{"message":"falha inventada no meio"}}`}), 0),
			ai.AIErrorUpstream, "interrompeu a resposta: falha inventada no meio"},
		{"carga automática desligada", respondJSON(400, `{"error":{"message":"No models loaded. Please load a model in the developer page or use the 'lms load' command.","type":"invalid_request_error","param":"model","code":null}}`),
			ai.AIErrorModel, "lms load google/gemma-4-e2b"},
		{"modelo não encontrado no nativo", respondJSON(404, `{"error":{"message":"Invalid model identifier \"x\".","type":"invalid_request","param":"model","code":"model_not_found"}}`),
			ai.AIErrorModel, "não está no LM Studio"},
		{"corpo que não é JSON", respondJSON(400, `{"error":{"message":"Invalid body: failed to parse JSON value.","type":"invalid_request","code":"invalid_json"}}`),
			ai.AIErrorUpstream, "erro 400: Invalid body"},
		{"validação em texto", respondJSON(400, `{"error":"'messages' field is required"}`), ai.AIErrorUpstream, "'messages' field is required"},
		{"json_object", respondJSON(400, `{"error":"'response_format.type' must be 'json_schema' or 'text'"}`), ai.AIErrorUpstream, "json_schema"},
		{"reasoning_effort", respondJSON(400, `{"error":{"message":"Invalid 'reasoning_effort' value: 'bogus'.","type":"invalid_request_error","param":"reasoning_effort","code":"invalid_value"}}`),
			ai.AIErrorUpstream, "reasoning_effort"},
		{"erro interno", respondJSON(500, `{"error":"falha inventada"}`), ai.AIErrorUpstream, "erro 500: falha inventada"},
		{"erro sem corpo", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(502) }, ai.AIErrorUpstream, "erro 502"},
		// Não medidos no LM Studio (ele enfileira), mas com o mesmo tipo que
		// no Ollama quando chegam (de um proxy ou de outra versão).
		{"limite de taxa", respondJSON(429, `{"error":"too many requests"}`), ai.AIErrorRate, "limitou a taxa"},
		{"ocupado", respondJSON(503, `{"error":"busy"}`), ai.AIErrorOverloaded, "ocupado"},
		{"rota desconhecida com 200", respondJSON(200, `{"error":"Unexpected endpoint or method. (POST /v1/chat/completions)"}`), ai.AIErrorUpstream, "0.4.0"},
		{"200 que não é fluxo nem JSON", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<html>")
		},
			ai.AIErrorUpstream, "0.4.0"},
		{"resposta cortada", streamHandler(sseData(measuredStream(nil, "", `{"mocks":[{"target":"T1","na`, "length")), 0), ai.AIErrorTruncated, "veio cortada"},
		{"recusa", streamHandler(sseData(measuredStream(nil, "", "", "content_filter")), 0), ai.AIErrorRefusal, "recusou"},
		{"texto vazio", streamHandler(sseData(measuredStream([]string{"só pensou"}, "reasoning_content", " \n", "stop")), 0), ai.AIErrorUpstream, "não devolveu texto"},
		{"fluxo que acaba no meio", streamHandler(sseData([]string{sseChunk(map[string]any{"content": "{\"mo"}, "")}), 0), ai.AIErrorUpstream, "terminou antes do fim"},
		{"[DONE] sem motivo do fim", streamHandler(sseData([]string{sseChunk(map[string]any{"content": "{}"}, ""), "[DONE]"}), 0), ai.AIErrorUpstream, "terminou antes do fim"},
		{"pedaço que não é JSON", streamHandler(sseData([]string{"{quebrado"}), 0), ai.AIErrorUpstream, "formato esperado"},
		{"linha gigante", streamHandler([]string{"data: \"" + strings.Repeat("x", aihttp.DefaultMaxLine+10) + "\"\n\n"}, 0), ai.AIErrorUpstream, "descartada"},
		{"redirecionamento", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/outro", http.StatusTemporaryRedirect)
		},
			ai.AIErrorUpstream, "redirecionamento"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			f.use(respondJSON(http.StatusOK, measuredList(16384)), tc.handler)
			c, log := f.client(t, testToken)
			_, err := c.Generate(context.Background(), f.testCfg, sampleRequest(), nil)
			if llm.KindOf(err) != tc.kind || !strings.Contains(err.Error(), tc.substr) {
				t.Errorf("Generate = %v (%s)", err, llm.KindOf(err))
			}
			if strings.Contains(err.Error(), "collection_context") || strings.Contains(err.Error(), "coleção inventada") {
				t.Errorf("o pedido voltou no erro: %v", err)
			}
			for _, txt := range errorTexts(err)[1:] {
				if txt == err.Error() {
					// en e es não podem cair no português.
					t.Errorf("sem tradução: %q", txt)
				}
			}
			assertNoSecret(t, testToken, append(errorTexts(err), log.String())...)
			if n := len(f.seen("/outro")); n != 0 {
				t.Error("o redirecionamento foi seguido")
			}
		})
	}
}

func TestErrorEchoingRequestOrTokenRedacted(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.use(nil, respondJSON(400, `{"error":"o servidor ecoou <collection_context>coleção inventada</collection_context>"}`))
	c, _ := f.client(t, testToken)
	_, err := c.Generate(context.Background(), f.testCfg, sampleRequest(), nil)
	if err == nil || strings.Contains(err.Error(), "coleção inventada") || !strings.Contains(err.Error(), "erro 400") {
		t.Errorf("Generate = %v", err)
	}
	f.use(nil, respondJSON(500, `{"error":"token `+testToken+` e sk-abc123def456ghi789jkl012 no texto"}`))
	_, err = c.Generate(context.Background(), f.testCfg, sampleRequest(), nil)
	assertNoSecret(t, testToken, errorTexts(err)...)
	if strings.Contains(err.Error(), "sk-abc123") {
		t.Errorf("chave no erro: %v", err)
	}
}

func TestTokenOnlyInHeaderNeverFromEnv(t *testing.T) {
	clearEnv(t)
	t.Setenv("LM_API_TOKEN", "token-do-ambiente-inventado-que-nao-vale")
	for _, token := range []string{"", testToken} {
		f := newFakeServer(t)
		f.use(nil, streamHandler(sseData(measuredStream(nil, "", testResponse, "stop")), 0))
		c, log := f.client(t, token)
		res, err := c.Generate(context.Background(), f.testCfg, sampleRequest(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range f.requests {
			want := ""
			if token != "" {
				want = "Bearer " + token
			}
			if got := p.header.Get("Authorization"); got != want {
				t.Errorf("%s: Authorization = %q", p.path, got)
			}
			if strings.Contains(p.raw, "inventado-que-nao-vale") || token != "" && strings.Contains(p.raw, token) {
				t.Errorf("credencial no corpo de %s", p.path)
			}
		}
		assertNoSecret(t, token, log.String(), res.Text, res.Model)
	}
}

func TestServerSilence(t *testing.T) {
	clearEnv(t)
	cases := []struct {
		name   string
		before []string // o que sai antes do silêncio
		substr string
	}{
		{"antes do primeiro byte", nil, "sem responder"},
		{"no meio do fluxo", sseData([]string{sseChunk(map[string]any{"content": "{\"mo"}, "")}), "sem responder"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			release := make(chan struct{})
			t.Cleanup(func() { close(release) })
			f.use(respondJSON(http.StatusOK, measuredList(16384)), func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				for _, e := range tc.before {
					io.WriteString(w, e)
				}
				w.(http.Flusher).Flush()
				select {
				case <-release:
				case <-r.Context().Done():
				}
			})
			c, _ := f.client(t, "")
			c.timeouts = aihttp.Timeouts{FirstByte: 300 * time.Millisecond, Idle: 300 * time.Millisecond, Total: 10 * time.Second}
			c.heartbeat = 50 * time.Millisecond
			var pr progressLog
			start := time.Now()
			_, err := c.Generate(context.Background(), f.testCfg, sampleRequest(), pr.record)
			if llm.KindOf(err) != ai.AIErrorNetwork || !strings.Contains(err.Error(), tc.substr) || time.Since(start) > 5*time.Second {
				t.Errorf("Generate = %v em %s", err, time.Since(start))
			}
			// O batimento mostrou vida durante o silêncio, com Chars 0.
			waits := 0
			for _, p := range pr.snapshot() {
				if p.Stage == ai.MockGenerationWaiting {
					waits++
					if p.Chars != 0 {
						t.Errorf("espera com Chars %d", p.Chars)
					}
				}
			}
			if waits < 2 {
				t.Errorf("esperas = %d (%v)", waits, pr.snapshot())
			}
		})
	}
}

func TestTotalTimeoutStopsTricklingServer(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.use(nil, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for r.Context().Err() == nil {
			io.WriteString(w, "data: "+sseChunk(map[string]any{"content": " "}, "")+"\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(20 * time.Millisecond)
		}
	})
	c, _ := f.client(t, "")
	c.timeouts = aihttp.Timeouts{FirstByte: time.Second, Idle: time.Second, Total: 400 * time.Millisecond}
	_, err := c.Generate(context.Background(), f.testCfg, sampleRequest(), nil)
	if llm.KindOf(err) != ai.AIErrorNetwork || !strings.Contains(err.Error(), "prazo total") {
		t.Errorf("Generate = %v", err)
	}
}

func TestCancelReleasesResources(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	disconnected := make(chan struct{})
	f.use(nil, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: "+sseChunk(map[string]any{"content": "{"}, "")+"\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(disconnected)
	})
	c, _ := f.client(t, "")
	c.heartbeat = 20 * time.Millisecond
	before := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	var pr progressLog
	wrote := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		_, err := c.Generate(ctx, f.testCfg, sampleRequest(), func(p llm.Progress) {
			pr.record(p)
			if p.Stage == ai.MockGenerationWriting {
				select {
				case wrote <- struct{}{}:
				default:
				}
			}
		})
		done <- err
	}()
	<-wrote
	cancel()
	select {
	case err := <-done:
		if llm.KindOf(err) != ai.AIErrorUpstream || !strings.Contains(err.Error(), "cancelada") {
			t.Errorf("Generate = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Generate não voltou depois do cancelamento")
	}
	select {
	case <-disconnected:
	case <-time.After(3 * time.Second):
		t.Fatal("a conexão com o servidor ficou aberta")
	}
	// Nenhuma batida depois da volta: o batimento parou junto.
	n := len(pr.snapshot())
	time.Sleep(100 * time.Millisecond)
	if len(pr.snapshot()) != n {
		t.Error("progresso depois da volta")
	}
	// As goroutines da chamada (vigia, batimento, leitura) foram embora; as
	// do servidor falso e as conexões ociosas do transporte podem demorar um
	// pouco a sair.
	c.http.CloseIdleConnections()
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > before+2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if g := runtime.NumGoroutine(); g > before+2 {
		t.Errorf("goroutines: %d antes, %d depois", before, g)
	}
}
