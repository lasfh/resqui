package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// Testes de geração via httptest (TestBaseURL), sem credenciais do ambiente.

// logBuffer é um log em memória, seguro para goroutines.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (r *logBuffer) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}

func (r *logBuffer) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

// seenRequest é o que o servidor falso recebeu.
type seenRequest struct {
	method, path string
	header       http.Header
	body         map[string]any
	raw          string
}

// fakeServer é o servidor falso da OpenAI: POST /v1/responses e GET /v1/models.
type fakeServer struct {
	*httptest.Server
	mu        sync.Mutex
	requests  []seenRequest
	responses []http.HandlerFunc // um por pedido; o último se repete
	models    http.HandlerFunc
}

// newFakeServer sobe o servidor falso com TLS: é o caminho de produção (https),
// em que o SDK usa o cliente HTTP do aihttp.
func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	f := &fakeServer{}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeServer) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	p := seenRequest{method: r.Method, path: r.URL.Path, header: r.Header.Clone(), raw: string(raw)}
	_ = json.Unmarshal(raw, &p.body)
	f.mu.Lock()
	n := 0
	for _, v := range f.requests {
		if v.path == r.URL.Path {
			n++
		}
	}
	f.requests = append(f.requests, p)
	var h http.HandlerFunc
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/responses" && len(f.responses) > 0:
		h = f.responses[min(n, len(f.responses)-1)]
	case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
		h = f.models
	}
	f.mu.Unlock()
	if h == nil {
		http.NotFound(w, r)
		return
	}
	h(w, r)
}

func (f *fakeServer) seen(path string) []seenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []seenRequest
	for _, p := range f.requests {
		if p.path == path {
			out = append(out, p)
		}
	}
	return out
}

// client monta o cliente apontado para o falso, com a chave salva e o log
// capturado.
func (f *fakeServer) client(log *logBuffer) *Client {
	return New(Config{
		ReadKey:     func(context.Context) (string, error) { return testAPIKey, nil },
		TestBaseURL: f.URL + "/v1/",
		Getenv:      mapEnv(nil),
		HTTPClient:  f.Client(),
		Log:         slog.New(slog.NewTextHandler(log, nil)),
	})
}

// sseEvent é uma linha de SSE da Responses: event: e data:, com o type
// repetido no JSON.
func sseEvent(eventType, fields string) string {
	if fields != "" {
		fields = "," + fields
	}
	return fmt.Sprintf("event: %s\ndata: {\"type\":%q%s}\n\n", eventType, eventType, fields)
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// testUsageJSON é o exemplo da documentação do cache: 12000 de entrada, 4000
// lidos e 7000 escritos (entrada comum 1000).
const testUsageJSON = `"usage":{"input_tokens":12000,"input_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000},"output_tokens":900,"output_tokens_details":{"reasoning_tokens":300},"total_tokens":12900}`

// responseJSON é o objeto response de um evento final. extra troca o error e o
// incomplete_details, que sem ele vão null.
func responseJSON(status, output, extra string) string {
	if extra == "" {
		extra = `"error":null,"incomplete_details":null`
	}
	return fmt.Sprintf(`"response":{"id":"resp_1","object":"response","status":%q,"model":"gpt-6.2-sol-2026-11-04",%s,"output":[%s],%s}`, status, extra, output, testUsageJSON)
}

// outputMessageJSON é um item message com uma parte output_text.
func outputMessageJSON(text string) string {
	return `{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":` + jsonString(text) + `,"annotations":[]}]}`
}

const validOutputJSON = `{"mocks":[{"target":"T1","name":"lista","code":"function handle(req, ctx) { return {status: 200} }"}],"state":"","notes":"ok"}`

// happyStream é a sequência de uma geração com raciocínio: o resumo em dois
// pedaços, a resposta em três, um evento desconhecido no meio e o fim.
func happyStream(withReasoning bool) []string {
	ev := []string{
		sseEvent("response.created", `"sequence_number":0,`+strings.Replace(responseJSON("in_progress", "", ""), testUsageJSON, `"usage":null`, 1)),
		sseEvent("response.in_progress", `"sequence_number":1,`+strings.Replace(responseJSON("in_progress", "", ""), testUsageJSON, `"usage":null`, 1)),
	}
	if withReasoning {
		ev = append(ev,
			sseEvent("response.output_item.added", `"sequence_number":2,"output_index":0,"item":{"id":"rs_1","type":"reasoning","summary":[]}`),
			sseEvent("response.reasoning_summary_part.added", `"sequence_number":3,"item_id":"rs_1","output_index":0,"summary_index":0,"part":{"type":"summary_text","text":""}`),
			sseEvent("response.reasoning_summary_text.delta", `"sequence_number":4,"item_id":"rs_1","output_index":0,"summary_index":0,"delta":"Vou escrever "`),
			sseEvent("response.reasoning_summary_text.delta", `"sequence_number":5,"item_id":"rs_1","output_index":0,"summary_index":0,"delta":"os mocks"`),
			sseEvent("response.reasoning_summary_text.done", `"sequence_number":6,"item_id":"rs_1","output_index":0,"summary_index":0,"text":"Vou escrever os mocks"`),
			sseEvent("response.output_item.done", `"sequence_number":7,"output_index":0,"item":{"id":"rs_1","type":"reasoning","summary":[{"type":"summary_text","text":"Vou escrever os mocks"}]}`),
		)
	}
	parts := []string{validOutputJSON[:20], validOutputJSON[20:60], validOutputJSON[60:]}
	ev = append(ev,
		sseEvent("response.output_item.added", `"sequence_number":8,"output_index":1,"item":{"id":"msg_1","type":"message","role":"assistant","status":"in_progress","content":[]}`),
		sseEvent("response.content_part.added", `"sequence_number":9,"item_id":"msg_1","output_index":1,"content_index":0,"part":{"type":"output_text","text":"","annotations":[]}`),
		"event: keepalive\ndata: {\"type\":\"keepalive\",\"sequence_number\":10}\n\n",
	)
	for i, p := range parts {
		ev = append(ev, sseEvent("response.output_text.delta", fmt.Sprintf(`"sequence_number":%d,"item_id":"msg_1","output_index":1,"content_index":0,"delta":%s,"logprobs":[]`, 11+i, jsonString(p))))
	}
	ev = append(ev,
		sseEvent("response.output_text.done", `"sequence_number":14,"item_id":"msg_1","output_index":1,"content_index":0,"text":`+jsonString(validOutputJSON)+`,"logprobs":[]`),
		sseEvent("response.content_part.done", `"sequence_number":15,"item_id":"msg_1","output_index":1,"content_index":0,"part":{"type":"output_text","text":`+jsonString(validOutputJSON)+`,"annotations":[]}`),
		sseEvent("response.output_item.done", `"sequence_number":16,"output_index":1,"item":`+outputMessageJSON(validOutputJSON)),
		sseEvent("response.completed", `"sequence_number":17,`+responseJSON("completed", outputMessageJSON(validOutputJSON), "")),
	)
	return ev
}

// sseHandler serve um fluxo SSE com os eventos dados.
func sseHandler(events ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "req_fluxo")
		w.WriteHeader(http.StatusOK)
		for _, e := range events {
			io.WriteString(w, e)
			w.(http.Flusher).Flush()
		}
	}
}

// httpErrorHandler responde um erro da API no formato da OpenAI. O
// retry-after-ms curto deixa as repetições do SDK rápidas.
func httpErrorHandler(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "req_abc123")
		w.Header().Set("Retry-After-Ms", "1")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func testGenerateRequest() llm.GenerateRequest {
	return llm.GenerateRequest{
		Model:   "gpt-6.2-sol",
		Effort:  ai.AIEffortMedium,
		System:  "prompt de sistema inventado",
		Context: "<collection_context>coleção inventada</collection_context>",
		Prompt:  "gere um mock para T1",
		Schema:  json.RawMessage(`{"type":"object","properties":{"mocks":{"type":"array","items":{"type":"object","properties":{"target":{"type":"string","enum":["T1"]},"name":{"type":"string"},"code":{"type":"string"}},"required":["target","name","code"],"additionalProperties":false}},"state":{"type":"string"},"notes":{"type":"string"}},"required":["mocks","state","notes"],"additionalProperties":false}`),
	}
}

func testSettings() ai.AIProviderSettings {
	return ai.AIProviderSettings{Provider: ai.AIProviderOpenAI, Model: "gpt-6.2-sol", Effort: ai.AIEffortMedium}
}

// progressLog guarda o que a geração avisou.
type progressLog struct {
	mu     sync.Mutex
	events []llm.Progress
}

func (p *progressLog) record(e llm.Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, e)
}

func (p *progressLog) stages() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, e := range p.events {
		if len(out) == 0 || out[len(out)-1] != e.Stage {
			out = append(out, e.Stage)
		}
	}
	return out
}

// assertNoLeak confere que a chave não aparece no texto.
func assertNoLeak(t *testing.T, where string, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if strings.Contains(s, testAPIKey) || strings.Contains(s, "inventada-0123") || strings.Contains(s, "sk-proj") {
			t.Errorf("a chave vazou em %s: %q", where, s)
		}
	}
}

func TestGenerateViaResponsesWithReasoning(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{sseHandler(happyStream(true)...)}
	var log logBuffer
	c := f.client(&log)
	var prog progressLog
	res, err := c.Generate(context.Background(), testSettings(), testGenerateRequest(), prog.record)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.Text != validOutputJSON {
		t.Errorf("texto = %q", res.Text)
	}
	// O servidor responde pela versão com data; o resultado leva o id pedido.
	if res.Model != "gpt-6.2-sol" {
		t.Errorf("modelo = %q", res.Model)
	}
	if res.Usage != (ai.MockGenerationUsage{InputTokens: 1000, OutputTokens: 900, CacheReadTokens: 4000, CacheCreationTokens: 7000}) {
		t.Errorf("uso = %+v", res.Usage)
	}
	if got := prog.stages(); !slices.Equal(got, []string{ai.MockGenerationSending, ai.MockGenerationWaiting, ai.MockGenerationThinking, ai.MockGenerationWriting}) {
		t.Errorf("etapas = %q", got)
	}
	// Do raciocínio só a contagem: "Vou escrever os mocks" tem 21 runas.
	prog.mu.Lock()
	var thought, written int
	for _, e := range prog.events {
		switch e.Stage {
		case ai.MockGenerationThinking:
			thought = e.Chars
		case ai.MockGenerationWriting:
			written = e.Chars
		}
	}
	prog.mu.Unlock()
	if thought != 21 || written != len(validOutputJSON) {
		t.Errorf("contagens: pensando %d, escrevendo %d", thought, written)
	}

	seen := f.seen("/v1/responses")
	if len(seen) != 1 {
		t.Fatalf("%d pedidos", len(seen))
	}
	p := seen[0]
	if p.method != http.MethodPost || p.header.Get("Authorization") != "Bearer "+testAPIKey {
		t.Errorf("método %s, Authorization %q", p.method, p.header.Get("Authorization"))
	}
	for _, h := range []string{"OpenAI-Organization", "OpenAI-Project"} {
		if v, ok := p.header[http.CanonicalHeaderKey(h)]; ok {
			t.Errorf("cabeçalho %s = %q", h, v)
		}
	}
	// store false e strict true explícitos, no corpo cru.
	if !strings.Contains(p.raw, `"store":false`) || !strings.Contains(p.raw, `"strict":true`) || !strings.Contains(p.raw, `"stream":true`) {
		t.Errorf("corpo sem store/strict/stream explícitos: %s", p.raw)
	}
	for _, forbidden := range []string{"instructions", "metadata", "user", "prompt_cache_key", "background", "previous_response_id", "temperature", "top_p"} {
		if _, ok := p.body[forbidden]; ok {
			t.Errorf("o corpo leva %q", forbidden)
		}
	}
	if p.body["max_output_tokens"] != float64(DefaultMaxOutputTokens) || p.body["model"] != "gpt-6.2-sol" {
		t.Errorf("max_output_tokens %v, model %v", p.body["max_output_tokens"], p.body["model"])
	}
	format, _ := p.body["text"].(map[string]any)["format"].(map[string]any)
	if format["type"] != "json_schema" || format["name"] != formatName || format["strict"] != true || format["schema"] == nil {
		t.Errorf("text.format = %v", format)
	}
	// A ordem das chaves do esquema chega preservada na saída.
	assertOrder := func(keys ...string) {
		t.Helper()
		last := -1
		for _, k := range keys {
			i := strings.Index(p.raw, `"`+k+`":{"type"`)
			if i < 0 || i < last {
				t.Errorf("ordem do esquema: %q fora do lugar em %s", k, p.raw)
			}
			last = i
		}
	}
	assertOrder("target", "name", "code")
	assertOrder("mocks", "state", "notes")
	reasoning, _ := p.body["reasoning"].(map[string]any)
	if reasoning["effort"] != "medium" || reasoning["summary"] != "auto" {
		t.Errorf("reasoning = %v", reasoning)
	}
	input, _ := p.body["input"].([]any)
	if len(input) != 2 {
		t.Fatalf("input = %v", input)
	}
	dev, _ := input[0].(map[string]any)
	usr, _ := input[1].(map[string]any)
	if dev["role"] != "developer" || !strings.Contains(fmt.Sprint(dev["content"]), "prompt de sistema inventado") {
		t.Errorf("1ª mensagem = %v", dev)
	}
	parts, _ := usr["content"].([]any)
	if usr["role"] != "user" || len(parts) != 2 ||
		parts[0].(map[string]any)["text"] != testGenerateRequest().Context || parts[1].(map[string]any)["text"] != "gere um mock para T1" ||
		parts[0].(map[string]any)["type"] != "input_text" {
		t.Errorf("1º turno do usuário = %v", usr)
	}
	assertNoLeak(t, "log", log.String())
	if !strings.Contains(log.String(), "gpt-6.2-sol-2026-11-04") {
		t.Errorf("o log não diz a versão servida: %s", log.String())
	}
}

// Um modelo sem raciocínio (chat-latest) não recebe reasoning, e o fluxo
// sem resumo vai direto de esperando a escrevendo.
func TestGenerateWithoutReasoning(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{sseHandler(happyStream(false)...)}
	var log logBuffer
	c := f.client(&log)
	req := testGenerateRequest()
	req.Model = "chat-latest"
	var prog progressLog
	if _, err := c.Generate(context.Background(), testSettings(), req, prog.record); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if got := prog.stages(); !slices.Equal(got, []string{ai.MockGenerationSending, ai.MockGenerationWaiting, ai.MockGenerationWriting}) {
		t.Errorf("etapas = %q", got)
	}
	if _, ok := f.seen("/v1/responses")[0].body["reasoning"]; ok {
		t.Error("chat-latest recebeu reasoning")
	}
}

// Numa conversa, os turnos vão como user/assistant depois do primeiro, e o
// contexto fica só no primeiro turno.
func TestPreviousTurnsInOrder(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{sseHandler(happyStream(true)...)}
	var log logBuffer
	req := testGenerateRequest()
	req.Turns = []llm.Turn{{Prompt: "primeiro pedido", Output: `{"mocks":[]}`}}
	req.Prompt = "ajuste"
	if _, err := f.client(&log).Generate(context.Background(), testSettings(), req, nil); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	input, _ := f.seen("/v1/responses")[0].body["input"].([]any)
	var roles []string
	for _, m := range input {
		roles = append(roles, m.(map[string]any)["role"].(string))
	}
	if !slices.Equal(roles, []string{"developer", "user", "assistant", "user"}) {
		t.Fatalf("papéis = %q", roles)
	}
	if fmt.Sprint(input[2].(map[string]any)["content"]) != `{"mocks":[]}` {
		t.Errorf("turno do assistente = %v", input[2])
	}
	if strings.Contains(fmt.Sprint(input[3]), "collection_context") || !strings.Contains(fmt.Sprint(input[1]), "collection_context") {
		t.Errorf("o contexto não ficou só no primeiro turno: %v", input)
	}
}

// Fallback sem resumo e sem raciocínio em caso de 400 antes do fluxo, limitado
// a no máximo três tentativas mesmo se o erro persistir.
func TestRetriesWithoutSummaryAndReasoningNoLoop(t *testing.T) {
	clearEnv(t)
	summaryErr := httpErrorHandler(400, `{"error":{"message":"Your organization must be verified to generate reasoning summaries.","type":"invalid_request_error","param":"reasoning.summary","code":"unsupported_value"}}`)
	effortErr := httpErrorHandler(400, `{"error":{"message":"Unsupported parameter: 'reasoning.effort' is not supported with this model.","type":"invalid_request_error","param":"reasoning.effort","code":"unsupported_parameter"}}`)

	t.Run("as duas, e depois gera", func(t *testing.T) {
		f := newFakeServer(t)
		f.responses = []http.HandlerFunc{summaryErr, effortErr, sseHandler(happyStream(false)...)}
		var log logBuffer
		if _, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil); err != nil {
			t.Fatalf("Generate: %v", err)
		}
		seen := f.seen("/v1/responses")
		if len(seen) != 3 {
			t.Fatalf("%d tentativas", len(seen))
		}
		r1, _ := seen[0].body["reasoning"].(map[string]any)
		r2, _ := seen[1].body["reasoning"].(map[string]any)
		_, has3 := seen[2].body["reasoning"]
		if r1["summary"] != "auto" || r2["summary"] != nil || r2["effort"] != "medium" || has3 {
			t.Errorf("reasoning: %v, %v, %v", r1, r2, seen[2].body["reasoning"])
		}
	})
	t.Run("sem laço", func(t *testing.T) {
		f := newFakeServer(t)
		f.responses = []http.HandlerFunc{summaryErr}
		var log logBuffer
		_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
		if llm.KindOf(err) != ai.AIErrorModel {
			t.Errorf("err = %v (%s)", err, llm.KindOf(err))
		}
		if n := len(f.seen("/v1/responses")); n != 3 {
			t.Errorf("%d tentativas", n)
		}
	})
}

// Verifica o mapeamento dos principais erros HTTP da OpenAI.
func TestHTTPErrorsMapToResquiKinds(t *testing.T) {
	clearEnv(t)
	cases := []struct {
		name   string
		status int
		body   string
		kind   string
		has    string
		lacks  string
	}{
		{"401 com a chave mascarada", 401, `{"error":{"message":"Incorrect API key provided: sk-proj-********cdef. You can find your API key at https://platform.openai.com/account/api-keys.","type":"invalid_request_error","param":null,"code":"invalid_api_key"}}`,
			ai.AIErrorAuth, "OPENAI_API_KEY", "cdef"},
		{"401 sem bearer", 401, `{"error":{"message":"Missing bearer authentication in header","type":"invalid_request_error","param":null,"code":null}}`,
			ai.AIErrorAuth, "req_abc123", "Missing"},
		{"403 país", 403, `{"error":{"message":"Country, region, or territory not supported","type":"request_forbidden","param":null,"code":"unsupported_country_region_territory"}}`,
			ai.AIErrorPermission, "país", ""},
		{"403 política", 403, `{"error":{"message":"stop","type":"invalid_request_error","param":null,"code":"misalignment_policy_violation"}}`,
			ai.AIErrorRefusal, "misalignment_policy_violation", ""},
		{"404 modelo", 404, `{"error":{"message":"The model 'gpt-6.2-sol' does not exist","type":"invalid_request_error","param":"model","code":"model_not_found"}}`,
			ai.AIErrorModel, "gpt-6.2-sol", ""},
		{"429 cota", 429, `{"error":{"message":"You exceeded your current quota","type":"insufficient_quota","param":null,"code":"insufficient_quota"}}`,
			ai.AIErrorBilling, "platform.openai.com", ""},
		{"429 crédito", 429, `{"error":{"message":"credit","type":"invalid_request_error","param":null,"code":"credit_balance_exhausted"}}`,
			ai.AIErrorBilling, "crédito", ""},
		{"429 gasto do projeto", 429, `{"error":{"message":"limit","type":"invalid_request_error","param":null,"code":"project_spend_limit_exceeded"}}`,
			ai.AIErrorBilling, "", ""},
		{"429 taxa", 429, `{"error":{"message":"Rate limit reached","type":"rate_limit_error","param":null,"code":"rate_limit_exceeded"}}`,
			ai.AIErrorRate, "taxa", ""},
		{"503 sobrecarga", 503, `{"error":{"message":"overloaded","type":"service_unavailable_error","param":null,"code":"server_is_overloaded"}}`,
			ai.AIErrorOverloaded, "sobrecarregada", ""},
		{"502 HTML", 502, `<html>bad gateway</html>`, ai.AIErrorOverloaded, "", "html"},
		{"500", 500, `{"error":{"message":"The server had an error","type":"server_error","param":null,"code":null}}`,
			ai.AIErrorUpstream, "500", ""},
		{"400 contexto", 400, `{"error":{"message":"This model's maximum context length is 1050000 tokens.","type":"invalid_request_error","param":"input","code":"context_length_exceeded"}}`,
			ai.AIErrorContext, "janela de contexto", ""},
		{"400 esquema", 400, `{"error":{"message":"Invalid schema for response_format 'resqui_mocks'","type":"invalid_request_error","param":"text.format.schema","code":"invalid_json_schema"}}`,
			ai.AIErrorUpstream, "Invalid schema", ""},
		{"400 que ecoa o contexto", 400, `{"error":{"message":"bad input near <collection_context>segredo da coleção","type":"invalid_request_error","param":"input","code":null}}`,
			ai.AIErrorUpstream, "400", "segredo da coleção"},
		{"400 com a chave inteira", 400, `{"error":{"message":"bad key ` + testAPIKey + `","type":"invalid_request_error","param":null,"code":null}}`,
			ai.AIErrorUpstream, "•••", ""},
		{"413", 413, `{"error":{"message":"too large","type":"invalid_request_error","param":null,"code":null}}`,
			ai.AIErrorUpstream, "menos alvos", ""},
		{"400 nível de serviço", 400, `{"error":{"message":"tier","type":"invalid_request_error","param":"service_tier","code":null}}`,
			ai.AIErrorPermission, "", ""},
		{"corpo de erro enorme", 400, `{"error":{"message":"` + strings.Repeat("x", 1<<20) + `"}}`, ai.AIErrorUpstream, "400", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			f.responses = []http.HandlerFunc{httpErrorHandler(tc.status, tc.body)}
			var log logBuffer
			_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
			var le *llm.Error
			if !errors.As(err, &le) || le.Kind != tc.kind {
				t.Fatalf("err = %v (%s), quer %s", err, llm.KindOf(err), tc.kind)
			}
			msg := i18n.Localize(err, i18n.PtBR)
			if tc.has != "" && !strings.Contains(msg, tc.has) {
				t.Errorf("mensagem %q sem %q", msg, tc.has)
			}
			if tc.lacks != "" && strings.Contains(msg, tc.lacks) {
				t.Errorf("mensagem %q com %q", msg, tc.lacks)
			}
			if len([]rune(msg)) > 700 {
				t.Errorf("mensagem longa demais: %d runas", len([]rune(msg)))
			}
			assertNoLeak(t, "mensagem", msg, i18n.Localize(err, i18n.En), log.String())
		})
	}
}

// O SDK repete 429 de taxa; erros de cobrança não devem ser repetidos.
func TestSDKRetries(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{
		httpErrorHandler(429, `{"error":{"message":"Rate limit reached","type":"rate_limit_error","param":null,"code":"rate_limit_exceeded"}}`),
		httpErrorHandler(500, `{"error":{"message":"oops","type":"server_error","param":null,"code":null}}`),
		sseHandler(happyStream(true)...),
	}
	var log logBuffer
	if _, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if n := len(f.seen("/v1/responses")); n != 3 {
		t.Errorf("%d tentativas", n)
	}
}

// Os erros do meio do fluxo: o evento error (campos no topo), o
// response.failed e um "data:" com "error" no topo.
func TestMidStreamErrors(t *testing.T) {
	clearEnv(t)
	prefix := happyStream(true)[:5]
	cases := []struct {
		name  string
		event string
		kind  string
		has   string
	}{
		{"error de taxa", sseEvent("error", `"sequence_number":6,"code":"rate_limit_exceeded","message":"Rate limit reached","param":null`), ai.AIErrorRate, "taxa"},
		{"error de servidor", sseEvent("error", `"sequence_number":6,"code":"server_error","message":"The server had an error","param":null`), ai.AIErrorUpstream, "The server had an error"},
		{"error sem code", sseEvent("error", `"sequence_number":6,"code":null,"message":"algo","param":null`), ai.AIErrorUpstream, "algo"},
		{"failed de política", sseEvent("response.failed", `"sequence_number":6,`+responseJSON("failed", "", `"error":{"code":"invalid_prompt","message":"flagged"}`)), ai.AIErrorRefusal, "invalid_prompt"},
		{"failed de servidor", sseEvent("response.failed", `"sequence_number":6,`+responseJSON("failed", "", `"error":{"code":"server_error","message":"falhou lá"}`)), ai.AIErrorUpstream, "falhou lá"},
		{"failed de taxa", sseEvent("response.failed", `"sequence_number":6,`+responseJSON("failed", "", `"error":{"code":"rate_limit_exceeded","message":"x"}`)), ai.AIErrorRate, ""},
		{"data com error no topo", "data: {\"error\":{\"message\":\"no quota\",\"type\":\"insufficient_quota\",\"code\":\"insufficient_quota\"}}\n\n", ai.AIErrorBilling, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			f.responses = []http.HandlerFunc{sseHandler(append(slices.Clone(prefix), tc.event)...)}
			var log logBuffer
			_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
			if llm.KindOf(err) != tc.kind {
				t.Fatalf("err = %v (%s), quer %s", err, llm.KindOf(err), tc.kind)
			}
			if msg := i18n.Localize(err, i18n.PtBR); tc.has != "" && !strings.Contains(msg, tc.has) {
				t.Errorf("mensagem %q sem %q", msg, tc.has)
			}
			// O SDK não repete um erro do meio do fluxo.
			if n := len(f.seen("/v1/responses")); n != 1 {
				t.Errorf("%d tentativas", n)
			}
		})
	}
}

// Resposta cortada, recusa e texto vazio: o estado vem antes do conteúdo.
func TestResponseEnding(t *testing.T) {
	clearEnv(t)
	prefix := happyStream(true)[:11]
	refusal := `{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"refusal","refusal":"I'm sorry, I cannot assist with that request."}]}`
	cases := []struct {
		name   string
		events []string
		kind   string
		has    string
	}{
		{"cortada no teto", []string{sseEvent("response.incomplete", `"sequence_number":12,`+responseJSON("incomplete", outputMessageJSON(`{"mocks":[{"tar`), `"incomplete_details":{"reason":"max_output_tokens"}`))},
			ai.AIErrorTruncated, "64000"},
		{"cortada no prazo do raciocínio", []string{sseEvent("response.incomplete", `"sequence_number":12,`+responseJSON("incomplete", "", `"incomplete_details":{"reason":"reasoning_deadline_exceeded"}`))},
			ai.AIErrorTruncated, ""},
		{"filtro de conteúdo", []string{sseEvent("response.incomplete", `"sequence_number":12,`+responseJSON("incomplete", "", `"incomplete_details":{"reason":"content_filter"}`))},
			ai.AIErrorRefusal, "filtro"},
		{"recusa com status completed", []string{
			sseEvent("response.refusal.delta", `"sequence_number":12,"item_id":"msg_1","output_index":1,"content_index":0,"delta":"I'm sorry"`),
			sseEvent("response.completed", `"sequence_number":13,`+responseJSON("completed", refusal, ""))},
			ai.AIErrorRefusal, "recusou"},
		{"recusa só na resposta final", []string{sseEvent("response.completed", `"sequence_number":12,`+responseJSON("completed", refusal, ""))},
			ai.AIErrorRefusal, ""},
		{"texto vazio", []string{sseEvent("response.completed", `"sequence_number":12,`+responseJSON("completed", outputMessageJSON("  "), ""))},
			ai.AIErrorUpstream, "não devolveu texto"},
		{"fim sem evento final", nil, ai.AIErrorNetwork, "antes do fim"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			f.responses = []http.HandlerFunc{sseHandler(append(slices.Clone(prefix), tc.events...)...)}
			var log logBuffer
			_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
			if llm.KindOf(err) != tc.kind {
				t.Fatalf("err = %v (%s), quer %s", err, llm.KindOf(err), tc.kind)
			}
			if msg := i18n.Localize(err, i18n.PtBR); tc.has != "" && !strings.Contains(msg, tc.has) {
				t.Errorf("mensagem %q sem %q", msg, tc.has)
			}
		})
	}
}

// Sem response.output no completed, valem os deltas; e o uso hostil é
// limitado.
func TestTextFromDeltasAndClampedUsage(t *testing.T) {
	clearEnv(t)
	ev := happyStream(false)
	ev[len(ev)-1] = sseEvent("response.completed", `"sequence_number":17,"response":{"id":"resp_1","status":"completed","model":"x","output":[],"usage":{"input_tokens":-5,"input_tokens_details":{"cached_tokens":99999999999999,"cache_write_tokens":0},"output_tokens":99999999999999}}`)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{sseHandler(ev...)}
	var log logBuffer
	res, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.Text != validOutputJSON {
		t.Errorf("texto = %q", res.Text)
	}
	if res.Usage.InputTokens != 0 || res.Usage.OutputTokens != 1_000_000_000 || res.Usage.CacheReadTokens != 1_000_000_000 {
		t.Errorf("uso = %+v", res.Usage)
	}
}

// Respostas hostis: linha gigante, JSON quebrado, texto sem fim.
func TestHostileResponse(t *testing.T) {
	clearEnv(t)
	prefix := happyStream(true)[:2]
	t.Run("linha gigante", func(t *testing.T) {
		f := newFakeServer(t)
		f.responses = []http.HandlerFunc{sseHandler(append(slices.Clone(prefix), "data: {\"type\":\"x\",\"delta\":\""+strings.Repeat("a", 2<<20)+"\"}\n\n")...)}
		var log logBuffer
		c := f.client(&log)
		c.maxStreamBytes = 1 << 20
		_, err := c.Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
		if llm.KindOf(err) != ai.AIErrorUpstream || !strings.Contains(i18n.Localize(err, i18n.PtBR), "tamanho") {
			t.Errorf("err = %v (%s)", err, llm.KindOf(err))
		}
	})
	t.Run("JSON quebrado", func(t *testing.T) {
		f := newFakeServer(t)
		f.responses = []http.HandlerFunc{sseHandler(append(slices.Clone(prefix), "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\n\n")...)}
		var log logBuffer
		_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
		if llm.KindOf(err) != ai.AIErrorUpstream {
			t.Errorf("err = %v (%s)", err, llm.KindOf(err))
		}
	})
	t.Run("texto sem fim", func(t *testing.T) {
		f := newFakeServer(t)
		var ev []string
		for i := range 50 {
			ev = append(ev, sseEvent("response.output_text.delta", fmt.Sprintf(`"sequence_number":%d,"item_id":"m","output_index":0,"content_index":0,"delta":%q,"logprobs":[]`, i, strings.Repeat("b", 100))))
		}
		f.responses = []http.HandlerFunc{sseHandler(append(slices.Clone(prefix), ev...)...)}
		var log logBuffer
		c := f.client(&log)
		c.maxTextBytes = 1000
		_, err := c.Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
		if llm.KindOf(err) != ai.AIErrorUpstream || !strings.Contains(i18n.Localize(err, i18n.PtBR), "tamanho") {
			t.Errorf("err = %v (%s)", err, llm.KindOf(err))
		}
	})
}

// Silêncio: antes do primeiro byte e no meio do fluxo, com os prazos
// encurtados. O batimento manda "waiting" com Chars 0 durante a espera.
func TestStalledStream(t *testing.T) {
	clearEnv(t)
	stalled := func(before []string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if before != nil {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				for _, e := range before {
					io.WriteString(w, e)
				}
				w.(http.Flusher).Flush()
			}
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
		}
	}
	cases := []struct {
		name   string
		before []string
		has    string
	}{
		{"antes do primeiro byte", nil, "não começou a responder"},
		{"no meio", happyStream(true)[:5], "sem mandar nada"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			f.responses = []http.HandlerFunc{stalled(tc.before)}
			var log logBuffer
			c := f.client(&log)
			c.timeouts = aihttp.Timeouts{FirstByte: 400 * time.Millisecond, Idle: 400 * time.Millisecond, Total: 5 * time.Second}
			c.heartbeat = 50 * time.Millisecond
			var prog progressLog
			start := time.Now()
			_, err := c.Generate(context.Background(), testSettings(), testGenerateRequest(), prog.record)
			if llm.KindOf(err) != ai.AIErrorNetwork || !strings.Contains(i18n.Localize(err, i18n.PtBR), tc.has) {
				t.Errorf("err = %v (%s)", err, llm.KindOf(err))
			}
			if d := time.Since(start); d > 4*time.Second {
				t.Errorf("demorou %v", d)
			}
			// O SDK não repete depois de a vigia cancelar.
			if n := len(f.seen("/v1/responses")); n != 1 {
				t.Errorf("%d tentativas", n)
			}
			waits := 0
			prog.mu.Lock()
			for _, e := range prog.events {
				if e.Stage == ai.MockGenerationWaiting && e.Chars == 0 {
					waits++
				}
			}
			prog.mu.Unlock()
			if waits < 3 {
				t.Errorf("%d batidas de espera", waits)
			}
		})
	}
}

// Cancelar o contexto no meio do fluxo solta tudo: a geração volta logo, o
// servidor vê a conexão cair, nenhuma goroutine fica, e nada de progresso
// depois da volta.
func TestCancellationReleasesEverything(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	dropped := make(chan struct{})
	f.responses = []http.HandlerFunc{func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		for _, e := range happyStream(true)[:5] {
			io.WriteString(w, e)
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(dropped)
	}}
	var log logBuffer
	c := f.client(&log)
	before := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	var afterReturn atomic.Bool
	var thinking atomic.Bool
	go func() {
		for !thinking.Load() {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
	}()
	_, err := c.Generate(ctx, testSettings(), testGenerateRequest(), func(p llm.Progress) {
		if afterReturn.Load() {
			t.Errorf("progresso depois da volta: %+v", p)
		}
		if p.Stage == ai.MockGenerationThinking {
			thinking.Store(true)
		}
	})
	afterReturn.Store(true)
	if llm.KindOf(err) != ai.AIErrorUpstream || !strings.Contains(i18n.Localize(err, i18n.PtBR), "cancelada") {
		t.Errorf("err = %v (%s)", err, llm.KindOf(err))
	}
	select {
	case <-dropped:
	case <-time.After(3 * time.Second):
		t.Fatal("o servidor não viu a conexão cair")
	}
	c.http.CloseIdleConnections()
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > before+1 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+1 {
		t.Errorf("goroutines: %d antes, %d depois", before, n)
	}
}

// Sem chave, nada sai da máquina; pedido incompleto também não.
func TestNothingSentWithoutKeyOrIncompleteRequest(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{sseHandler(happyStream(true)...)}
	var log logBuffer
	c := New(Config{TestBaseURL: f.URL + "/v1/", Getenv: mapEnv(nil), HTTPClient: f.Client(), Log: slog.New(slog.NewTextHandler(&log, nil))})
	if _, err := c.Generate(context.Background(), testSettings(), testGenerateRequest(), nil); llm.KindOf(err) != ai.AIErrorNoCredential {
		t.Errorf("sem chave: %v", err)
	}
	if err := c.Test(context.Background(), testSettings()); llm.KindOf(err) != ai.AIErrorNoCredential {
		t.Errorf("Test sem chave: %v", err)
	}
	withKey := f.client(&log)
	for name, mutate := range map[string]func(*llm.GenerateRequest){
		"sem modelo":      func(r *llm.GenerateRequest) { r.Model = "" },
		"modelo inválido": func(r *llm.GenerateRequest) { r.Model = "gpt/../x" },
		"sem contexto":    func(r *llm.GenerateRequest) { r.Context = "" },
		"sem esquema":     func(r *llm.GenerateRequest) { r.Schema = nil },
		"esquema torto":   func(r *llm.GenerateRequest) { r.Schema = json.RawMessage(`[1]`) },
		"turno vazio":     func(r *llm.GenerateRequest) { r.Turns = []llm.Turn{{Prompt: "x"}} },
	} {
		req := testGenerateRequest()
		mutate(&req)
		if _, err := withKey.Generate(context.Background(), testSettings(), req, nil); llm.KindOf(err) != ai.AIErrorUpstream {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := len(f.seen("/v1/responses")) + len(f.seen("/v1/models")); n != 0 {
		t.Errorf("%d pedidos saíram", n)
	}
}

// O que nem no melhor caso cabe na janela é context antes de enviar.
func TestOversizedContextNotSent(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{sseHandler(happyStream(true)...)}
	var log logBuffer
	req := testGenerateRequest()
	req.Model = "gpt-5.4-mini" // janela de 400 mil
	req.Context = strings.Repeat("x", 2<<20)
	_, err := f.client(&log).Generate(context.Background(), testSettings(), req, nil)
	if llm.KindOf(err) != ai.AIErrorContext || !strings.Contains(i18n.Localize(err, i18n.PtBR), "400000") {
		t.Errorf("err = %v (%s)", err, llm.KindOf(err))
	}
	if n := len(f.seen("/v1/responses")); n != 0 {
		t.Errorf("%d pedidos saíram", n)
	}
}

// O SDK é montado sem as defaults de ambiente: OPENAI_BASE_URL,
// OPENAI_ORG_ID, OPENAI_PROJECT_ID, OPENAI_CUSTOM_HEADERS e OPENAI_API_KEY do
// processo não valem. A chave do ambiente só entra pelo Getenv injetado.
func TestProcessEnvIgnoredBySDK(t *testing.T) {
	clearEnv(t)
	divert := newFakeServer(t)
	divert.responses = []http.HandlerFunc{sseHandler(happyStream(true)...)}
	divert.models = modelListHandler(`{"id":"gpt-6.2-sol","object":"model","created":1,"owned_by":"system"}`)
	t.Setenv("OPENAI_BASE_URL", divert.URL+"/v1/")
	t.Setenv("OPENAI_API_KEY", "sk-do-processo-0123456789abcdef")
	t.Setenv("OPENAI_ORG_ID", "org-do-processo")
	t.Setenv("OPENAI_PROJECT_ID", "proj-do-processo")
	t.Setenv("OPENAI_CUSTOM_HEADERS", "X-Vazou: sim")

	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{sseHandler(happyStream(true)...)}
	f.models = modelListHandler(`{"id":"gpt-6.2-sol","object":"model","created":1,"owned_by":"system"}`)
	const envKey = "sk-do-getenv-0123456789abcdef"
	var log logBuffer
	c := New(Config{TestBaseURL: f.URL + "/v1/", HTTPClient: f.Client(), Log: slog.New(slog.NewTextHandler(&log, nil)),
		Getenv: mapEnv(map[string]string{"OPENAI_API_KEY": envKey})})
	ctx := context.Background()
	if err := c.Test(ctx, testSettings()); err != nil {
		t.Fatalf("Test: %v", err)
	}
	if l := c.Models(ctx, testSettings()); !l.Live {
		t.Errorf("Models = %+v", l)
	}
	if _, err := c.Generate(ctx, testSettings(), testGenerateRequest(), nil); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if n := len(divert.seen("/v1/responses")) + len(divert.seen("/v1/models")); n != 0 {
		t.Errorf("%d pedidos foram à base do ambiente", n)
	}
	f.mu.Lock()
	requests := slices.Clone(f.requests)
	f.mu.Unlock()
	if len(requests) != 3 {
		t.Fatalf("%d pedidos", len(requests))
	}
	for _, p := range requests {
		if p.header.Get("Authorization") != "Bearer "+envKey {
			t.Errorf("%s: Authorization %q", p.path, p.header.Get("Authorization"))
		}
		for _, h := range []string{"OpenAI-Organization", "OpenAI-Project", "X-Vazou"} {
			if v := p.header.Get(h); v != "" {
				t.Errorf("%s: cabeçalho %s = %q", p.path, h, v)
			}
		}
	}
}

// Redirecionamento não é seguido: o corpo nunca chega ao outro destino.
func TestRedirectNotFollowed(t *testing.T) {
	clearEnv(t)
	other := newFakeServer(t)
	other.responses = []http.HandlerFunc{sseHandler(happyStream(true)...)}
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/v1/responses", http.StatusTemporaryRedirect)
	}}
	var log logBuffer
	_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
	if llm.KindOf(err) != ai.AIErrorUpstream || !strings.Contains(i18n.Localize(err, i18n.PtBR), "redirecionamento") {
		t.Errorf("err = %v (%s)", err, llm.KindOf(err))
	}
	if n := len(other.seen("/v1/responses")); n != 0 {
		t.Errorf("o redirecionamento foi seguido (%d)", n)
	}
	if n := len(f.seen("/v1/responses")); n != 1 {
		t.Errorf("%d tentativas", n)
	}
}

// A base de teste em http (a de RESQUI_OPENAI_BASE_URL com um servidor
// local) também serve: o SDK só manda a chave por http a loopback.
func TestHTTPTestBaseURL(t *testing.T) {
	clearEnv(t)
	f := &fakeServer{}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	f.responses = []http.HandlerFunc{sseHandler(happyStream(true)...)}
	var log logBuffer
	c := New(Config{
		ReadKey:     func(context.Context) (string, error) { return testAPIKey, nil },
		TestBaseURL: f.URL + "/v1/",
		Getenv:      mapEnv(nil),
		Log:         slog.New(slog.NewTextHandler(&log, nil)),
	})
	res, err := c.Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
	if err != nil || res.Text != validOutputJSON {
		t.Fatalf("Generate: %v, %q", err, res.Text)
	}
}

// Servidor fora do ar é network, sem a chave na mensagem.
func TestNoConnection(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	base := f.URL + "/v1/"
	cli := f.Client()
	f.Close()
	var log logBuffer
	c := New(Config{ReadKey: func(context.Context) (string, error) { return testAPIKey, nil }, TestBaseURL: base,
		Getenv: mapEnv(nil), HTTPClient: cli, Log: slog.New(slog.NewTextHandler(&log, nil))})
	err := c.Test(context.Background(), testSettings())
	if llm.KindOf(err) != ai.AIErrorNetwork {
		t.Errorf("err = %v (%s)", err, llm.KindOf(err))
	}
	assertNoLeak(t, "erro e log", i18n.Localize(err, i18n.PtBR), log.String())
}
