package claude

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
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// Nenhum teste daqui chama a Anthropic nem lê credencial de quem roda go
// test: o destino é sempre um httptest (pela TestBaseURL ou por um transporte
// que desvia), as variáveis ANTHROPIC_* ficam zeradas e o diretório do ant
// aponta para um temporário. As chaves são inventadas na hora.

// testKey é inventada; o teste confere que ela nunca sai em erro,
// resposta nem log.
const testKey = "sk-ant-inventada-0123456789abcdef"

// clearEnv zera as variáveis da Anthropic e aponta o diretório do SDK para
// um temporário: nenhum teste deste pacote lê a credencial de quem roda go
// test. Devolve o diretório.
func clearEnv(t *testing.T) string {
	t.Helper()
	for _, v := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_PROFILE",
		"ANTHROPIC_BASE_URL", "ANTHROPIC_CUSTOM_HEADERS", "ANTHROPIC_FEDERATION_RULE_ID",
		"ANTHROPIC_ORGANIZATION_ID", "ANTHROPIC_IDENTITY_TOKEN", "ANTHROPIC_IDENTITY_TOKEN_FILE",
		"ANTHROPIC_WORKSPACE_ID", "ANTHROPIC_WEBHOOK_SIGNING_KEY"} {
		t.Setenv(v, "")
	}
	dir := t.TempDir()
	t.Setenv("ANTHROPIC_CONFIG_DIR", dir)
	return dir
}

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
	method, path, query string
	header              http.Header
	body                map[string]any
	raw                 string
}

// fakeServer é o servidor falso da Anthropic: GET /v1/models e POST /v1/messages,
// cada um com o seu manipulador.
type fakeServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []seenRequest
	message  http.HandlerFunc
	models   http.HandlerFunc
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	f := &fakeServer{models: modelListHandler(modelJSON("claude-opus-5-5", true, true, true))}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		p := seenRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, header: r.Header.Clone(), raw: string(raw)}
		_ = json.Unmarshal(raw, &p.body)
		f.mu.Lock()
		f.requests = append(f.requests, p)
		message, models := f.message, f.models
		f.mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/messages" && message != nil:
			message(w, r)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models" && models != nil:
			models(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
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

type sseEvent struct{ name, data string }

// sseStream responde em text/event-stream, com uma pausa opcional entre eventos.
func sseStream(evs []sseEvent, delay time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("request-id", "req_teste_1")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		for _, e := range evs {
			select {
			case <-r.Context().Done():
				return
			default:
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.name, e.data)
			if fl != nil {
				fl.Flush()
			}
			if delay > 0 {
				time.Sleep(delay)
			}
		}
	}
}

const sampleOutputJSON = `{"mocks":[{"target":"T1","name":"Buscar","code":"function handle(req, ctx) { return {status: 200}; }"}],"state":"","notes":"ok"}`

func startEvent(model string) sseEvent {
	return sseEvent{"message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"` + model + `","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":12,"output_tokens":1,"cache_creation_input_tokens":0,"cache_read_input_tokens":900}}}`}
}

func textChunks(index int, parts []string) []sseEvent {
	evs := []sseEvent{{"content_block_start", fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"text","text":""}}`, index)}}
	for _, p := range parts {
		b, _ := json.Marshal(p)
		evs = append(evs, sseEvent{"content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"text_delta","text":%s}}`, index, b)})
	}
	return append(evs, sseEvent{"content_block_stop", fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, index)})
}

func stopEvents(stop string) []sseEvent {
	return []sseEvent{
		{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"` + stop + `","stop_sequence":null},"usage":{"output_tokens":321}}`},
		{"message_stop", `{"type":"message_stop"}`},
	}
}

// goodResponse é a geração que dá certo: pensamento resumido, depois o JSON em
// três pedaços.
func goodResponse(model string) []sseEvent {
	evs := []sseEvent{
		startEvent(model),
		{"ping", `{"type":"ping"}`},
		{"content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`},
		{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Planejando o manipulador."}}`},
		{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"assinatura"}}`},
		{"content_block_stop", `{"type":"content_block_stop","index":0}`},
	}
	evs = append(evs, textChunks(1, []string{sampleOutputJSON[:20], sampleOutputJSON[20:70], sampleOutputJSON[70:]})...)
	return append(evs, stopEvents("end_turn")...)
}

func modelJSON(id string, structured, adaptive, effort bool) string {
	return fmt.Sprintf(`{"type":"model","id":%q,"display_name":"Nome de %s","created_at":"2026-01-01T00:00:00Z","max_input_tokens":1000000,"max_tokens":128000,"lifecycle":"active","capabilities":{"structured_outputs":{"supported":%t},"thinking":{"supported":true,"types":{"adaptive":{"supported":%t},"enabled":{"supported":false},"disabled":{"supported":false},"between_tools":{"supported":false}}},"effort":{"supported":%t,"low":{"supported":%t},"medium":{"supported":%t},"high":{"supported":%t},"xhigh":{"supported":false},"max":{"supported":false}}}}`,
		id, id, structured, adaptive, effort, effort, effort, effort)
}

func modelListHandler(models ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"data":[%s],"has_more":false,"first_id":null,"last_id":null}`, strings.Join(models, ","))
	}
}

// httpError responde um erro da API com o status dado.
func httpError(status int, errType, code, message string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("request-id", "req_erro_1")
		w.Header().Set("retry-after-ms", "1")
		w.WriteHeader(status)
		det := ""
		if code != "" {
			det = `,"details":{"error_code":"` + code + `"}`
		}
		fmt.Fprintf(w, `{"type":"error","error":{"type":%q,"message":%q%s},"request_id":"req_erro_1"}`, errType, message, det)
	}
}

// mapEnv é um Getenv em mapa: o teste diz o que o cliente vê.
func mapEnv(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

// newTestClient aponta um cliente com a chave salva dada para o servidor falso.
func newTestClient(f *fakeServer, key string, log *logBuffer) *Client {
	return New(Config{
		ReadKey:     func(context.Context) (string, error) { return key, nil },
		TestBaseURL: f.URL,
		Getenv:      mapEnv(nil),
		Log:         slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
}

func sampleGenRequest() GenerateRequest {
	return GenerateRequest{
		Model: "claude-opus-5-5", Effort: ai.AIEffortMedium,
		System: "You write mock handlers.", Context: "<collection_context>\nx\n</collection_context>",
		Prompt: "gere um CRUD", Schema: json.RawMessage(`{"type": "object"}`),
	}
}

// assertNoKey confere que a chave não apareceu em lugar nenhum que sai.
func assertNoKey(t *testing.T, where string, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if strings.Contains(s, testKey) || strings.Contains(s, testKey[7:]) {
			t.Errorf("%s: a chave apareceu em %q", where, s)
		}
	}
}

func TestGenerateStreaming(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.message = sseStream(goodResponse("claude-opus-5-5"), 0)
	log := &logBuffer{}
	c := newTestClient(f, testKey, log)

	var stages []Progress
	res, err := c.Generate(context.Background(), sampleGenRequest(), func(p Progress) { stages = append(stages, p) })
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.Text != sampleOutputJSON || res.Model != "claude-opus-5-5" {
		t.Errorf("resultado = %+v", res)
	}
	if res.Usage != (ai.MockGenerationUsage{InputTokens: 12, OutputTokens: 321, CacheReadTokens: 900}) {
		t.Errorf("uso = %+v", res.Usage)
	}
	if len(stages) < 3 || stages[0].Stage != ai.MockGenerationSending ||
		stages[1].Stage != ai.MockGenerationThinking || stages[len(stages)-1].Stage != ai.MockGenerationWriting ||
		stages[len(stages)-1].Chars != len(sampleOutputJSON) {
		t.Errorf("progresso = %+v", stages)
	}

	seen := f.seen("/v1/messages")
	if len(seen) != 1 {
		t.Fatalf("pedidos de geração = %d", len(seen))
	}
	p := seen[0]
	if got := p.header.Get("Authorization"); got != "Bearer "+testKey {
		t.Errorf("Authorization = %q", got)
	}
	if p.header.Get("X-Api-Key") != "" {
		t.Error("a chave foi também em x-api-key")
	}
	if !strings.Contains(p.header.Get("Anthropic-Beta"), "server-side-fallback-2026-07-01") {
		t.Errorf("beta = %q", p.header.Get("Anthropic-Beta"))
	}
	body := p.body
	if body["stream"] != true || body["fallbacks"] != "default" || body["model"] != "claude-opus-5-5" || body["max_tokens"] != float64(DefaultMaxTokens) {
		t.Errorf("corpo = %s", p.raw)
	}
	if th, _ := body["thinking"].(map[string]any); th["type"] != "adaptive" || th["display"] != "summarized" {
		t.Errorf("thinking = %v", body["thinking"])
	}
	oc, _ := body["output_config"].(map[string]any)
	if fm, _ := oc["format"].(map[string]any); oc["effort"] != "medium" || fm["type"] != "json_schema" || fm["schema"] == nil {
		t.Errorf("output_config = %v", oc)
	}
	for _, forbidden := range []string{"temperature", "top_p", "top_k", "tool_choice"} {
		if _, ok := body[forbidden]; ok {
			t.Errorf("o corpo levou %s", forbidden)
		}
	}
	system, _ := body["system"].([]any)
	if len(system) != 1 || system[0].(map[string]any)["cache_control"] == nil {
		t.Errorf("system = %v", body["system"])
	}
	msgs, _ := body["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("mensagens = %v", msgs)
	}
	blocks := msgs[0].(map[string]any)["content"].([]any)
	ctxBlock := blocks[0].(map[string]any)
	if ctxBlock["text"] != sampleGenRequest().Context || ctxBlock["cache_control"] == nil || blocks[1].(map[string]any)["text"] != "gere um CRUD" {
		t.Errorf("primeiro turno = %v", blocks)
	}
	assertNoKey(t, "log", log.String())
}

// O que o modelo não aceita não vai: um modelo sem pensamento adaptativo nem
// esforço recebe a geração sem eles, em vez de um 400.
func TestGenerateSendsOnlySupportedModelParams(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.models = modelListHandler(modelJSON("claude-velho-1", true, false, false))
	f.message = sseStream(goodResponse("claude-velho-1"), 0)
	c := newTestClient(f, testKey, &logBuffer{})
	req := sampleGenRequest()
	req.Model = "claude-velho-1"
	if _, err := c.Generate(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	body := f.seen("/v1/messages")[0].body
	if _, ok := body["thinking"]; ok {
		t.Errorf("thinking foi para um modelo sem adaptativo: %v", body["thinking"])
	}
	if oc := body["output_config"].(map[string]any); oc["effort"] != nil || oc["format"] == nil {
		t.Errorf("output_config = %v", oc)
	}
	// A lista é pedida uma vez e fica no cache: a segunda geração não a pede.
	if _, err := c.Generate(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	if n := len(f.seen("/v1/models")); n != 1 {
		t.Errorf("a lista de modelos foi pedida %d vezes", n)
	}
}

func TestFallbackUsesOnlyTextAfterBlock(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	evs := []sseEvent{startEvent("claude-opus-5-5")}
	evs = append(evs, textChunks(0, []string{`{"mocks":[{"target":"T1","name":"parcial`})...)
	evs = append(evs,
		sseEvent{"content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"fallback","from":{"model":"claude-opus-5-5"},"to":{"model":"claude-opus-5"},"trigger":{"type":"refusal","category":"cyber"}}}`},
		sseEvent{"content_block_stop", `{"type":"content_block_stop","index":1}`},
	)
	evs = append(evs, textChunks(2, []string{sampleOutputJSON})...)
	evs = append(evs,
		sseEvent{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":50,"iterations":[{"type":"message","model":"claude-opus-5-5","input_tokens":5,"output_tokens":3,"cache_read_input_tokens":0,"cache_creation_input_tokens":0},{"type":"fallback_message","model":"claude-opus-5","input_tokens":7,"output_tokens":47,"cache_read_input_tokens":2,"cache_creation_input_tokens":1}]}}`},
		sseEvent{"message_stop", `{"type":"message_stop"}`},
	)
	f.message = sseStream(evs, 0)
	res, err := newTestClient(f, testKey, &logBuffer{}).Generate(context.Background(), sampleGenRequest(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != sampleOutputJSON || res.Model != "claude-opus-5" {
		t.Errorf("resultado = %+v", res)
	}
	if res.Usage != (ai.MockGenerationUsage{InputTokens: 12, OutputTokens: 50, CacheReadTokens: 2, CacheCreationTokens: 1}) {
		t.Errorf("uso somado das tentativas = %+v", res.Usage)
	}
}

// O stop_reason é conferido antes do conteúdo, e o erro no meio do fluxo
// (que chega com status 200) é classificado pelo tipo.
func TestStopWithoutUsefulContent(t *testing.T) {
	cases := []struct {
		name    string
		events  []sseEvent
		kind    string
		message string
	}{
		{"recusa", []sseEvent{
			startEvent("claude-opus-5-5"),
			{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"refusal","stop_sequence":null,"stop_details":{"type":"refusal","category":"cyber","explanation":"x"}},"usage":{"output_tokens":0}}`},
			{"message_stop", `{"type":"message_stop"}`},
		}, ai.AIErrorRefusal, "the model refused the request (category cyber)"},
		{"max_tokens", append(append([]sseEvent{startEvent("claude-opus-5-5")}, textChunks(0, []string{sampleOutputJSON[:30]})...), stopEvents("max_tokens")...),
			ai.AIErrorTruncated, "64000-token limit"},
		{"erro no meio", append(append([]sseEvent{startEvent("claude-opus-5-5")}, textChunks(0, []string{sampleOutputJSON[:10]})[:2]...),
			sseEvent{"error", `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"},"request_id":"req_fluxo"}`}),
			ai.AIErrorOverloaded, "Anthropic is overloaded"},
		{"erro de api no meio", append([]sseEvent{startEvent("claude-opus-5-5")},
			sseEvent{"error", `{"type":"error","error":{"type":"api_error","message":"falha interna\nsegunda linha"},"request_id":"req_fluxo"}`}),
			ai.AIErrorUpstream, "Anthropic interrupted the response: falha interna segunda linha"},
		{"sem fim", []sseEvent{startEvent("claude-opus-5-5")}, ai.AIErrorUpstream, "ended before it was complete"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			f := newFakeServer(t)
			f.message = sseStream(tc.events, 0)
			log := &logBuffer{}
			_, err := newTestClient(f, testKey, log).Generate(context.Background(), sampleGenRequest(), nil)
			msg := i18n.Localize(err, i18n.En)
			if KindOf(err) != tc.kind || !strings.Contains(msg, tc.message) {
				t.Errorf("err = %v (%s) / %q", err, KindOf(err), msg)
			}
			assertNoKey(t, tc.name, err.Error(), msg, i18n.Localize(err, i18n.Es), log.String())
		})
	}
}

func TestHTTPErrorsMapToKinds(t *testing.T) {
	cases := []struct {
		status        int
		errType, code string
		kind          string
	}{
		{401, "authentication_error", "", ai.AIErrorAuth},
		{402, "billing_error", "", ai.AIErrorBilling},
		{403, "permission_error", "", ai.AIErrorPermission},
		{404, "not_found_error", "", ai.AIErrorModel},
		{429, "rate_limit_error", "", ai.AIErrorRate},
		{429, "rate_limit_error", "enforced_spend_limit_reached", ai.AIErrorBilling},
		{529, "overloaded_error", "", ai.AIErrorOverloaded},
		{500, "api_error", "", ai.AIErrorUpstream},
		{400, "invalid_request_error", "", ai.AIErrorUpstream},
		{413, "request_too_large", "", ai.AIErrorUpstream},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%d-%s", tc.status, tc.code), func(t *testing.T) {
			clearEnv(t)
			f := newFakeServer(t)
			// A API às vezes cita o que recebeu; a chave, se viesse, não passa.
			f.message = httpError(tc.status, tc.errType, tc.code, "mensagem da api com "+testKey)
			log := &logBuffer{}
			_, err := newTestClient(f, testKey, log).Generate(context.Background(), sampleGenRequest(), nil)
			if KindOf(err) != tc.kind {
				t.Errorf("kind = %s (%v)", KindOf(err), err)
			}
			en := i18n.Localize(err, i18n.En)
			if !strings.Contains(en, "req_erro_1") {
				t.Errorf("a mensagem devia trazer o request-id: %q", en)
			}
			assertNoKey(t, "erro", err.Error(), en, i18n.Localize(err, i18n.Es), log.String())
			var e *Error
			if !errors.As(err, &e) || strings.Contains(fmt.Sprintf("%+v %#v", err, e), testKey) {
				t.Error("o erro carrega a chave")
			}
		})
	}
}

// Uma API que ecoa o corpo do pedido na mensagem de erro não vaza o contexto.
func TestErrorEchoingBodyOmitsContext(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.message = func(w http.ResponseWriter, r *http.Request) {
		seen := f.seen("/v1/messages")
		raw := seen[len(seen)-1].raw
		httpError(400, "invalid_request_error", "", "bad request; body="+raw[:min(len(raw), 200)])(w, r)
	}
	req := sampleGenRequest()
	req.Context = "<collection_context>\nSEGREDO-DO-CONTEXTO\n</collection_context>"
	_, err := newTestClient(f, testKey, &logBuffer{}).Generate(context.Background(), req, nil)
	msg := i18n.Localize(err, i18n.En)
	if KindOf(err) != ai.AIErrorUpstream || strings.Contains(msg, "SEGREDO") || strings.Contains(msg, "collection_context") ||
		!strings.Contains(msg, "invalid_request_error") {
		t.Errorf("err = %q (%s)", msg, KindOf(err))
	}
}

// Um destino que não para de mandar texto não esgota a memória: passando do
// teto, a geração é descartada.
func TestOversizedResponseDiscarded(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	chunk := strings.Repeat("a", 256<<10)
	var parts []string
	for range (maxStreamResponse / len(chunk)) + 2 {
		parts = append(parts, chunk)
	}
	f.message = sseStream(append(append([]sseEvent{startEvent("claude-opus-5-5")}, textChunks(0, parts)...), stopEvents("end_turn")...), 0)
	_, err := newTestClient(f, testKey, &logBuffer{}).Generate(context.Background(), sampleGenRequest(), nil)
	if KindOf(err) != ai.AIErrorUpstream || !strings.Contains(i18n.Localize(err, i18n.En), "expected size") {
		t.Errorf("err = %v", err)
	}
}

// A base de teste só vale em loopback, mesmo para quem monta o cliente sem
// passar por cmd/resqui: fora disso a chave vai para a produção, nunca para o
// destino pedido.
func TestTestBaseURLLoopbackOnly(t *testing.T) {
	clearEnv(t)
	for _, base := range []string{"http://127.0.0.1:8080", "http://[::1]:9", "https://LOCALHOST/v1"} {
		if !New(Config{TestBaseURL: base, Log: slog.New(slog.DiscardHandler)}).TestEndpoint() {
			t.Errorf("%q devia valer", base)
		}
	}
	f := newFakeServer(t)
	for _, base := range []string{"http://outro-host.invalid", "http://127.0.0.1.nip.io", "http://user:senha@127.0.0.1",
		"http://127.0.0.2", "ftp://127.0.0.1", "http://[::ffff:127.0.0.1]", "http://localhost.", "127.0.0.1:80"} {
		d := &redirectTransport{target: f.URL}
		c := New(Config{ReadKey: func(context.Context) (string, error) { return testKey, nil }, TestBaseURL: base,
			Getenv: mapEnv(nil), HTTPClient: &http.Client{Transport: d}, Log: slog.New(slog.DiscardHandler)})
		if c.TestEndpoint() {
			t.Errorf("%q não devia valer", base)
		}
		if err := c.Test(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(d.hosts) != 1 || d.hosts[0] != "api.anthropic.com" {
			t.Errorf("%q: destino = %v", base, d.hosts)
		}
	}
}

func TestCancelStopsGeneration(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.message = sseStream(goodResponse("claude-opus-5-5"), 200*time.Millisecond)
	c := newTestClient(f, testKey, &logBuffer{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	_, err := c.Generate(ctx, sampleGenRequest(), func(p Progress) {
		if p.Stage == ai.MockGenerationThinking {
			cancel()
		}
	})
	if err == nil || !errors.Is(err, errCanceled) {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Errorf("o cancelamento levou %v", d)
	}
}

func TestNetworkUnavailable(t *testing.T) {
	clearEnv(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	c := New(Config{ReadKey: func(context.Context) (string, error) { return testKey, nil }, TestBaseURL: url,
		Getenv: mapEnv(nil), Log: slog.New(slog.DiscardHandler)})
	if err := c.Test(context.Background()); KindOf(err) != ai.AIErrorNetwork {
		t.Errorf("Test sem rede = %v (%s)", err, KindOf(err))
	}
}

func TestIncompleteRequestNotSent(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c := newTestClient(f, testKey, &logBuffer{})
	req := sampleGenRequest()
	req.Schema = nil
	if _, err := c.Generate(context.Background(), req, nil); err == nil {
		t.Error("pedido sem esquema passou")
	}
	req = sampleGenRequest()
	req.Turns = []Turn{{Prompt: "antes", Output: ""}}
	if _, err := c.Generate(context.Background(), req, nil); err == nil {
		t.Error("turno sem saída passou")
	}
	if len(f.seen("/v1/messages")) != 0 {
		t.Error("o pedido incompleto saiu")
	}
}

// "Ajuste isto": o contexto vai só no primeiro turno, e cada turno anterior
// volta com o texto JSON como turno do assistente.
func TestConversationContinuation(t *testing.T) {
	req := sampleGenRequest()
	req.Turns = []Turn{{Prompt: "primeiro", Output: sampleOutputJSON}, {Prompt: "segundo", Output: `{"mocks":[],"state":"","notes":""}`}}
	req.Prompt = "terceiro"
	b, err := json.Marshal(buildMessages(req))
	if err != nil {
		t.Fatal(err)
	}
	var msgs []struct {
		Role    string           `json:"role"`
		Content []map[string]any `json:"content"`
	}
	if err := json.Unmarshal(b, &msgs); err != nil {
		t.Fatal(err)
	}
	roles := []string{"user", "assistant", "user", "assistant", "user"}
	if len(msgs) != len(roles) {
		t.Fatalf("mensagens = %s", b)
	}
	for i, m := range msgs {
		if m.Role != roles[i] {
			t.Errorf("mensagem %d: %s", i, m.Role)
		}
	}
	if len(msgs[0].Content) != 2 || msgs[0].Content[0]["text"] != req.Context || msgs[0].Content[1]["text"] != "primeiro" {
		t.Errorf("primeiro turno = %v", msgs[0].Content)
	}
	if msgs[1].Content[0]["text"] != sampleOutputJSON || len(msgs[2].Content) != 1 || msgs[4].Content[0]["text"] != "terceiro" {
		t.Errorf("conversa = %s", b)
	}
	if strings.Count(string(b), "collection_context") != 2 {
		t.Error("o contexto foi repetido")
	}
}

// writeProfile cria um perfil falso do ant no diretório dado.
func writeProfile(t *testing.T, dir, name, baseURL, token string) {
	t.Helper()
	for _, sub := range []string{"configs", "credentials"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cfg := `{"version":"1.0","authentication":{"type":"user_oauth"}`
	if baseURL != "" {
		cfg += `,"base_url":"` + baseURL + `"`
	}
	cfg += "}"
	if err := os.WriteFile(filepath.Join(dir, "configs", name+".json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(24 * time.Hour).Unix()
	cred := fmt.Sprintf(`{"version":"1.0","type":"oauth_token","access_token":%q,"expires_at":%d}`, token, exp)
	if err := os.WriteFile(filepath.Join(dir, "credentials", name+".json"), []byte(cred), 0o600); err != nil {
		t.Fatal(err)
	}
}

// redirectTransport é um transporte que anota o host pedido e manda tudo para o servidor
// falso: o destino de produção é conferido sem sair da máquina.
type redirectTransport struct {
	target string
	mu     sync.Mutex
	hosts  []string
}

func (d *redirectTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	d.mu.Lock()
	d.hosts = append(d.hosts, r.URL.Host)
	d.mu.Unlock()
	r2 := r.Clone(r.Context())
	r2.URL.Scheme, r2.URL.Host = "http", strings.TrimPrefix(d.target, "http://")
	return http.DefaultTransport.RoundTrip(r2)
}

func TestCredentialChain(t *testing.T) {
	f := newFakeServer(t)
	saved := func(key string) func(context.Context) (string, error) {
		return func(context.Context) (string, error) { return key, nil }
	}
	cases := []struct {
		name    string
		readKey func(context.Context) (string, error)
		env     map[string]string
		source  string
		auth    string
	}{
		{"nada", nil, nil, ai.AICredentialNone, ""},
		{"salva", saved(testKey), map[string]string{"ANTHROPIC_API_KEY": "chave-do-ambiente-1"}, ai.AICredentialSaved, "Bearer " + testKey},
		{"variável de chave", saved(""), map[string]string{"ANTHROPIC_API_KEY": "chave-do-ambiente-1", "ANTHROPIC_AUTH_TOKEN": "token-do-ambiente-1"}, ai.AICredentialEnvAPIKey, "Bearer chave-do-ambiente-1"},
		{"variável de token", nil, map[string]string{"ANTHROPIC_AUTH_TOKEN": "token-do-ambiente-1"}, ai.AICredentialEnvAuthToken, "Bearer token-do-ambiente-1"},
		{"falha ao ler a salva", func(context.Context) (string, error) { return "", errors.New("banco fechado") },
			map[string]string{"ANTHROPIC_API_KEY": "chave-do-ambiente-1"}, ai.AICredentialNone, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			c := New(Config{ReadKey: tc.readKey, TestBaseURL: f.URL, Getenv: mapEnv(tc.env), Log: slog.New(slog.DiscardHandler)})
			cred := c.Credential(context.Background())
			if cred.Source != tc.source {
				t.Fatalf("fonte = %+v", cred)
			}
			if tc.source == ai.AICredentialSaved && cred.Hint != "…cdef" {
				t.Errorf("dica = %q", cred.Hint)
			}
			if tc.source == ai.AICredentialNone && cred.Detail == "" {
				t.Error("sem credencial e sem motivo")
			}
			before := len(f.seen("/v1/models"))
			err := c.Test(context.Background())
			after := f.seen("/v1/models")
			if tc.source == ai.AICredentialNone {
				if KindOf(err) != ai.AIErrorNoCredential || len(after) != before {
					t.Errorf("sem credencial: err = %v, pedidos %d → %d", err, before, len(after))
				}
				return
			}
			if err != nil {
				t.Fatalf("Test: %v", err)
			}
			last := after[len(after)-1]
			if last.header.Get("Authorization") != tc.auth || last.query != "limit=1" {
				t.Errorf("Authorization = %q, query = %q", last.header.Get("Authorization"), last.query)
			}
		})
	}
}

// O perfil do ant: carregado do diretório de ANTHROPIC_CONFIG_DIR, mandado à
// produção mesmo quando o perfil traz outra base, e nunca usado com o
// servidor de teste.
func TestAntProfile(t *testing.T) {
	f := newFakeServer(t)
	t.Run("ativo", func(t *testing.T) {
		dir := clearEnv(t)
		writeProfile(t, dir, "trabalho", "http://outro-destino.invalid", "token-do-perfil-1")
		if err := os.WriteFile(filepath.Join(dir, "active_config"), []byte("trabalho\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		d := &redirectTransport{target: f.URL}
		c := New(Config{Getenv: mapEnv(map[string]string{"ANTHROPIC_CONFIG_DIR": dir}), HTTPClient: &http.Client{Transport: d},
			Log: slog.New(slog.DiscardHandler)})
		if cred := c.Credential(context.Background()); cred.Source != ai.AICredentialProfile || cred.Profile != "trabalho" {
			t.Fatalf("credencial = %+v", cred)
		}
		if err := c.Test(context.Background()); err != nil {
			t.Fatalf("Test: %v", err)
		}
		seen := f.seen("/v1/models")
		if got := seen[len(seen)-1].header.Get("Authorization"); got != "Bearer token-do-perfil-1" {
			t.Errorf("Authorization = %q", got)
		}
		if len(d.hosts) == 0 || d.hosts[0] != "api.anthropic.com" {
			t.Errorf("destino = %v (a base do perfil não vale)", d.hosts)
		}
	})
	t.Run("com o servidor de teste", func(t *testing.T) {
		dir := clearEnv(t)
		writeProfile(t, dir, "default", "", "token-do-perfil-2")
		c := New(Config{TestBaseURL: f.URL, Getenv: mapEnv(map[string]string{"ANTHROPIC_CONFIG_DIR": dir}), Log: slog.New(slog.DiscardHandler)})
		before := len(f.requests)
		if cred := c.Credential(context.Background()); cred.Source != ai.AICredentialNone || !strings.Contains(cred.Detail, "RESQUI_ANTHROPIC_BASE_URL") {
			t.Errorf("credencial = %+v", cred)
		}
		if err := c.Test(context.Background()); KindOf(err) != ai.AIErrorNoCredential {
			t.Errorf("Test = %v", err)
		}
		f.mu.Lock()
		after := len(f.requests)
		f.mu.Unlock()
		if after != before {
			t.Error("o perfil foi mandado ao servidor de teste")
		}
	})
	t.Run("escolhido e ausente", func(t *testing.T) {
		dir := clearEnv(t)
		c := New(Config{Getenv: mapEnv(map[string]string{"ANTHROPIC_CONFIG_DIR": dir, "ANTHROPIC_PROFILE": "sumido"}),
			Log: slog.New(slog.DiscardHandler)})
		cred := c.Credential(i18n.WithLocale(context.Background(), i18n.En))
		if cred.Source != ai.AICredentialNone || !strings.Contains(cred.Detail, `"sumido"`) {
			t.Errorf("credencial = %+v", cred)
		}
	})
}

// ANTHROPIC_BASE_URL e ANTHROPIC_CUSTOM_HEADERS do ambiente não valem: a chave
// salva só vai à produção.
func TestEnvironmentDoesNotOverrideEndpoint(t *testing.T) {
	clearEnv(t)
	t.Setenv("ANTHROPIC_BASE_URL", "http://host-do-ambiente.invalid")
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-Vazou: sim")
	f := newFakeServer(t)
	d := &redirectTransport{target: f.URL}
	c := New(Config{ReadKey: func(context.Context) (string, error) { return testKey, nil },
		HTTPClient: &http.Client{Transport: d}, Log: slog.New(slog.DiscardHandler)})
	if err := c.Test(context.Background()); err != nil {
		t.Fatal(err)
	}
	seen := f.seen("/v1/models")
	if len(d.hosts) != 1 || d.hosts[0] != "api.anthropic.com" || seen[0].header.Get("X-Vazou") != "" {
		t.Errorf("destino = %v, header = %q", d.hosts, seen[0].header.Get("X-Vazou"))
	}
	if c.TestEndpoint() {
		t.Error("sem TestBaseURL o destino não é de teste")
	}
}

func TestLiveModelsFilteredAndCached(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.models = modelListHandler(
		modelJSON("claude-opus-5-5", true, true, true),
		modelJSON("claude-sem-saida", false, true, true),
		modelJSON("claude-sem-esforco", true, true, false),
		modelJSON("Id Inválido", true, true, true),
	)
	key := testKey
	c := New(Config{ReadKey: func(context.Context) (string, error) { return key, nil }, TestBaseURL: f.URL,
		Getenv: mapEnv(nil), Log: slog.New(slog.DiscardHandler)})
	now := time.Now()
	c.now = func() time.Time { return now }

	// Antes de qualquer clique, a lista guardada é a fixa, sem chamar a API.
	if l := c.KnownModels(context.Background()); l.Live || l.Detail != "" || len(l.Models) != len(ai.AIFallbackModels()) ||
		len(f.seen("/v1/models")) != 0 {
		t.Fatalf("lista guardada antes do clique = %+v", l)
	}
	list := c.Models(context.Background())
	if !list.Live || len(list.Models) != 1 || list.Models[0] != (ai.AIModel{ID: "claude-opus-5-5", Name: "Nome de claude-opus-5-5"}) {
		t.Fatalf("lista = %+v", list)
	}
	// A lista guardada vale sem rede; o clique em Atualizar pede de novo.
	if l := c.KnownModels(context.Background()); !l.Live || len(l.Models) != 1 || len(f.seen("/v1/models")) != 1 {
		t.Errorf("lista guardada = %+v, %d pedidos", l, len(f.seen("/v1/models")))
	}
	c.Models(context.Background())
	if n := len(f.seen("/v1/models")); n != 2 {
		t.Errorf("Models não pediu a lista de novo: %d pedidos", n)
	}
	now = now.Add(6 * time.Minute)
	if l := c.KnownModels(context.Background()); l.Live || l.Detail != "" || len(f.seen("/v1/models")) != 2 {
		t.Errorf("lista guardada vencida = %+v", l)
	}
	c.Models(context.Background())
	key = "sk-ant-outra-chave-inventada-99"
	if l := c.KnownModels(context.Background()); l.Live || len(f.seen("/v1/models")) != 3 {
		t.Errorf("a lista guardada de outra chave valeu: %+v", l)
	}
	c.Models(context.Background())
	if n := len(f.seen("/v1/models")); n != 4 {
		t.Errorf("trocar a chave não renovou a lista: %d", n)
	}

	// Falha da Anthropic: a lista fixa, com o motivo, nunca um erro.
	f.mu.Lock()
	f.models = httpError(401, "authentication_error", "", "invalid x-api-key")
	f.mu.Unlock()
	key = testKey + "-3"
	list = c.Models(i18n.WithLocale(context.Background(), i18n.Es))
	if list.Live || len(list.Models) != len(ai.AIFallbackModels()) || !strings.Contains(list.Detail, "Anthropic rechazó la credencial") {
		t.Errorf("lista com falha = %+v", list)
	}
	assertNoKey(t, "detalhe", list.Detail)

	// Sem credencial: a lista fixa, sem pedido nenhum.
	none := New(Config{TestBaseURL: f.URL, Getenv: mapEnv(nil), Log: slog.New(slog.DiscardHandler)})
	before := len(f.seen("/v1/models"))
	if l := none.Models(context.Background()); l.Live || l.Detail == "" || len(f.seen("/v1/models")) != before {
		t.Errorf("sem credencial = %+v", l)
	}
}

func TestKindOfReportsFailureKind(t *testing.T) {
	err := &Error{Kind: ai.AIErrorRate, Err: errCanceled}
	if KindOf(err) != ai.AIErrorRate || KindOf(errors.Join(errors.New("x"), err)) != ai.AIErrorRate {
		t.Errorf("KindOf = %q", KindOf(err))
	}
	if KindOf(errors.New("solta")) != ai.AIErrorUpstream {
		t.Error("falha sem tipo não é upstream")
	}
	if !errors.Is(err, errCanceled) {
		t.Error("Unwrap não alcança a causa")
	}
	if New(Config{}).TestEndpoint() || !New(Config{TestBaseURL: "http://127.0.0.1:9"}).TestEndpoint() {
		t.Error("TestEndpoint não segue a configuração")
	}
}
