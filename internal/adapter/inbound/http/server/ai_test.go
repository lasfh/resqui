package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/outbound/llm/claude"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	svcai "github.com/lasfh/resqui/internal/application/ai"
	"github.com/lasfh/resqui/internal/application/llm"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// Testes das rotas da AI sem chamadas externas: testes comuns ficam sem
// cliente e os demais apontam *claude.Client (via llm.Router) para um httptest.
// Nenhuma credencial real do ambiente é lida.

// fakeAIKey é a chave que o teste salva; ela nunca pode voltar em
// resposta, erro ou log.
const fakeAIKey = "sk-ant-api03-inventada-para-o-teste-9f8e7d6c"

// aiRoutes lista todas as rotas da AI com um corpo válido para cada uma.
func aiRoutes(col string) []struct {
	method, path string
	body         any
} {
	payload := map[string]any{"prompt": "CRUD", "requestIds": []string{"r1"}}
	return []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/ai", nil},
		{http.MethodPut, "/api/ai", map[string]any{"effort": "high"}},
		{http.MethodPut, "/api/ai/key", map[string]any{"apiKey": fakeAIKey}},
		{http.MethodDelete, "/api/ai/key", nil},
		{http.MethodGet, "/api/ai/models", nil},
		{http.MethodPost, "/api/ai/test", nil},
		{http.MethodPost, "/api/collections/" + col + "/mocks/generate/preview", payload},
		{http.MethodPost, "/api/collections/" + col + "/mocks/generate", payload},
	}
}

// Toda rota da AI recusa o cliente MCP com 403, com a mesma frase, no idioma do
// pedido.
func TestAIRoutesRejectMCPClient(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	want := map[string]string{
		"":   "o cliente MCP não pode usar a integração com a IA",
		"en": "the MCP client cannot use the AI integration",
		"es": "el cliente MCP no puede usar la integración con la IA",
	}
	for _, r := range aiRoutes(col) {
		for locale, msg := range want {
			hdr := map[string]string{handler.ClientHeader: handler.ClientMCP}
			if locale != "" {
				hdr["Accept-Language"] = locale
			}
			code, raw := h.rawSyncRequest(r.method, r.path, r.body, hdr)
			var body struct{ Error string }
			_ = json.Unmarshal(raw, &body)
			if code != http.StatusForbidden || body.Error != msg {
				t.Errorf("%s %s (%q) = %d %s", r.method, r.path, locale, code, raw)
			}
		}
	}
}

// Sem o cliente da AI (o caso de todo teste comum), a configuração funciona
// e nada sai para a rede: a credencial é "none", a lista é a fixa, o teste e
// a geração respondem que a AI não está disponível.
func TestAIWithoutClientStaysOffline(t *testing.T) {
	h := newHarness(t)
	var st ai.AIStatus
	if code := h.do(http.MethodGet, "/api/ai", nil, &st); code != http.StatusOK ||
		st.Model != ai.DefaultAIModel || st.Effort != ai.DefaultAIEffort || st.Credential.Source != ai.AICredentialNone || st.Credential.Detail == "" {
		t.Errorf("GET /api/ai = %d %+v", code, st)
	}
	var list ai.AIModelList
	if code := h.do(http.MethodGet, "/api/ai/models", nil, &list); code != http.StatusOK || list.Live || len(list.Models) != len(ai.AIFallbackModels()) {
		t.Errorf("modelos = %d %+v", code, list)
	}
	var apiErr ai.AIError
	if code := h.do(http.MethodPost, "/api/ai/test", nil, &apiErr); code != http.StatusBadGateway || apiErr.Kind != ai.AIErrorUpstream {
		t.Errorf("teste = %d %+v", code, apiErr)
	}
}

// fakeAnthropic imita a API da Anthropic: GET /v1/models e POST
// /v1/messages. Conta os pedidos e guarda o header de autorização visto.
type fakeAnthropic struct {
	*httptest.Server
	mu       sync.Mutex
	messages int
	models   int
	auth     []string
	bodies   []string
	respond  func(w http.ResponseWriter, r *http.Request)
}

// newFakeAnthropic sobe a Anthropic de mentira: a lista de modelos é fixa, e
// o /v1/messages responde o que f.respond disser (404 enquanto ninguém disser
// nada).
func newFakeAnthropic(t *testing.T) *fakeAnthropic {
	t.Helper()
	f := &fakeAnthropic{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		resp := f.respond
		if r.URL.Path == "/v1/messages" {
			f.messages++
			f.bodies = append(f.bodies, string(raw))
		} else {
			f.models++
		}
		f.mu.Unlock()
		switch {
		case r.URL.Path == "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[{"type":"model","id":"claude-opus-5-5","display_name":"Claude Opus 5.5","created_at":"2026-01-01T00:00:00Z","max_input_tokens":1000000,"max_tokens":128000,"lifecycle":"active","capabilities":{"structured_outputs":{"supported":true},"thinking":{"supported":true,"types":{"adaptive":{"supported":true}}},"effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true}}}}],"has_more":false}`)
		case r.URL.Path == "/v1/messages" && resp != nil:
			resp(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

// sseResponse escreve uma geração que deu certo, com a saída dada.
func sseResponse(output string, pause time.Duration) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fl := w.(http.Flusher)
		text, _ := json.Marshal(output)
		events := []string{
			`event: message_start` + "\n" + `data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"usage":{"input_tokens":100,"output_tokens":1,"cache_read_input_tokens":50,"cache_creation_input_tokens":10}}}`,
			`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Pensando."}}`,
			`event: content_block_stop` + "\n" + `data: {"type":"content_block_stop","index":0}`,
			`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":` + string(text) + `}}`,
			`event: content_block_stop` + "\n" + `data: {"type":"content_block_stop","index":1}`,
			`event: message_delta` + "\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":200}}`,
			`event: message_stop` + "\n" + `data: {"type":"message_stop"}`,
		}
		for _, e := range events {
			if r.Context().Err() != nil {
				return
			}
			fmt.Fprint(w, e+"\n\n")
			fl.Flush()
			time.Sleep(pause)
		}
	}
}

// testLogBuffer é o log do servidor em memória, para conferir que a chave
// não vai para ele.
type testLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (r *testLogBuffer) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}

func (r *testLogBuffer) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

// aiScenario é uma API com o cliente da AI ligado a uma Anthropic falsa.
type aiScenario struct {
	*harness
	server    *Server
	anthropic *fakeAnthropic
	log       *testLogBuffer
}

// newAIScenario monta a API com token, o cliente da AI de verdade
// (claude.New, lendo a chave do banco) e a Anthropic falsa como destino de
// teste. O ambiente do processo é zerado: o cliente só vê a chave salva.
func newAIScenario(t *testing.T, withExecutor bool) *aiScenario {
	t.Helper()
	return newAIScenarioWithEnv(t, withExecutor, nil)
}

// newAIScenarioWithEnv é newAIScenario com o ambiente que o cliente da
// AI vê (ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN…), num mapa: o do processo
// continua zerado.
func newAIScenarioWithEnv(t *testing.T, withExecutor bool, env map[string]string) *aiScenario {
	t.Helper()
	return buildAIScenario(t, withExecutor, env, nil)
}

// newAIScenarioWith é o newAIScenario, sem executor, para o teste que muda
// algo da montagem: adjust recebe os colaboradores e os tempos como o
// cenário comum os entrega, e o que ele trocar é o que vai ao servidor. O
// servidor é montado uma vez, e por isso o que antes se trocava depois de o
// cenário existir — outro cliente da AI no lugar da Anthropic falsa, o prazo
// de escrita do fluxo da geração — entra por aqui.
func newAIScenarioWith(t *testing.T, adjust func(deps *Deps, tp *tempos)) *aiScenario {
	t.Helper()
	return buildAIScenario(t, false, nil, adjust)
}

// buildAIScenario é o corpo comum dos cenários da AI: o de
// newAIScenarioWithEnv, com o ajuste da montagem de newAIScenarioWith
// (nil é sem ajuste).
func buildAIScenario(t *testing.T, withExecutor bool, env map[string]string, adjust func(deps *Deps, tp *tempos)) *aiScenario {
	t.Helper()
	for _, v := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_PROFILE", "ANTHROPIC_BASE_URL", "ANTHROPIC_CUSTOM_HEADERS"} {
		t.Setenv(v, "")
	}
	t.Setenv("ANTHROPIC_CONFIG_DIR", t.TempDir())
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	buf := &testLogBuffer{}
	log := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	sec := Config{Token: "token-da-api-do-resqui-para-o-teste"}
	mocks := mockserver.NewManager("127.0.0.1", svcmock.NewProgramLoader(st).CollectionRoutes, log)
	t.Cleanup(mocks.Close)
	f := newFakeAnthropic(t)
	deps, tp := Deps{Repository: st, Mocks: mocks}, tempos{}
	deps.AI = anthropicOnly(claude.New(claude.Config{
		ReadKey: st.ReadAIKey, TestBaseURL: f.URL,
		Getenv: func(k string) string { return env[k] }, Log: log,
	}).AsProvider())
	if withExecutor {
		deps.Executor = &syntaxExecutor{}
	}
	if adjust != nil {
		adjust(&deps, &tp)
	}
	app := montar(sec, deps, log, tp)
	srv := httptest.NewServer(app.Handler())
	t.Cleanup(srv.Close)
	return &aiScenario{harness: &harness{t: t, srv: srv, token: sec.Token}, server: app, anthropic: f, log: buf}
}

// anthropicOnly é o despachante com um provedor só, na vaga da Anthropic (o
// provedor ativo de um banco novo).
func anthropicOnly(p llm.Provider) *llm.Router {
	return llm.NewRouter(map[string]llm.Provider{ai.AIProviderAnthropic: p})
}

// syntaxExecutor é o dublê do executor: só a conferência de sintaxe, que
// acusa erro no código que tem "quebrado". Os outros métodos não são usados
// pela geração (a interface embutida fica nil).
type syntaxExecutor struct {
	MockExecutor
}

// CheckSyntax acusa um erro de sintaxe, sempre na mesma posição, em cada código
// que tem a palavra "quebrado"; nos outros, nil.
func (syntaxExecutor) CheckSyntax(_ context.Context, codes []string) ([]*ai.MockSyntaxError, error) {
	out := make([]*ai.MockSyntaxError, len(codes))
	for i, c := range codes {
		if strings.Contains(c, "quebrado") {
			out[i] = &ai.MockSyntaxError{Message: "SyntaxError: Unexpected end of input", Line: 1, Column: 30}
		}
	}
	return out, nil
}

// raw faz um pedido com token e devolve status, headers e corpo.
func (c *aiScenario) raw(method, path string, body any, headers map[string]string) (int, http.Header, string) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.srv.URL+path, reader)
	req.Header.Set(middleware.TokenHeader, c.token)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.srv.Client().Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(b), fakeAIKey) || strings.Contains(string(b), fakeAIKey[10:]) {
		c.t.Errorf("%s %s devolveu a chave: %s", method, path, b)
	}
	return resp.StatusCode, resp.Header, string(b)
}

// sseEvent é um evento lido do fluxo.
type sseEvent struct {
	name string
	data string
}

// readSSEStream separa o corpo de um text/event-stream nos eventos dele, cada um com
// o nome e os dados.
func readSSEStream(t *testing.T, body string) []sseEvent {
	t.Helper()
	var out []sseEvent
	var current sseEvent
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			current.name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			current.data = strings.TrimPrefix(line, "data: ")
		case line == "" && current.name != "":
			out = append(out, current)
			current = sseEvent{}
		}
	}
	return out
}

// collectionForGeneration cria uma coleção com uma requisição, um exemplo e
// segredos, e devolve os ids.
func (c *aiScenario) collectionForGeneration() (col, req string) {
	c.t.Helper()
	col = c.mustCreate("/api/collections", map[string]any{
		"name":      "Loja",
		"variables": []map[string]any{{"key": "token", "value": "VAZOU-segredo-da-variavel", "enabled": true, "secret": true}},
		"auth":      map[string]any{"type": "bearer", "token": "{{token}}"},
	})
	req = c.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "Buscar produto", "method": "GET", "url": "{{base}}/produtos/{{id}}?api_key=VAZOU-chave-na-url",
		"headers": []map[string]any{{"key": "Authorization", "value": "Bearer VAZOU-header", "enabled": true}},
		"examples": []map[string]any{{"name": "achado", "status": 200,
			"headers": []map[string]any{{"key": "Content-Type", "value": "application/json"}, {"key": "Set-Cookie", "value": "sid=VAZOU-cookie"}},
			"body":    `{"id": 1, "nome": "Lâmpada", "eco": "VAZOU-segredo-da-variavel", "api": "token-da-api-do-resqui-para-o-teste"}`,
			"url":     "http://VAZOU-host/produtos/1"}},
	})
	return col, req
}

// A configuração da AI pelas rotas: a chave entra por PUT e não sai em resposta
// nenhuma, nem vai para o log; a recusa de uma chave malformada não a repete; o
// PUT parcial não mexe no que não veio; o teste da credencial manda a chave
// salva ao provedor; e, apagada a chave, o teste responde 409, sem credencial.
func TestAIConfigAndWriteOnlyKey(t *testing.T) {
	c := newAIScenario(t, false)
	code, _, body := c.raw(http.MethodGet, "/api/ai", nil, nil)
	var st ai.AIStatus
	_ = json.Unmarshal([]byte(body), &st)
	if code != http.StatusOK || st.Credential.Source != ai.AICredentialNone || !st.TestEndpoint {
		t.Fatalf("GET /api/ai = %d %s", code, body)
	}

	code, _, body = c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": fakeAIKey}, nil)
	_ = json.Unmarshal([]byte(body), &st)
	if code != http.StatusOK || st.Credential.Source != ai.AICredentialSaved || st.Credential.Hint != "…"+fakeAIKey[len(fakeAIKey)-4:] {
		t.Fatalf("PUT /api/ai/key = %d %s", code, body)
	}
	// A recusa de uma chave malformada não a repete.
	code, _, body = c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": "sk-ant com espaço VAZOU"}, map[string]string{"Accept-Language": "en"})
	if code != http.StatusBadRequest || strings.Contains(body, "VAZOU") {
		t.Errorf("chave malformada = %d %s", code, body)
	}
	code, _, body = c.raw(http.MethodPut, "/api/ai", map[string]any{"model": "claude-sonnet-5-5", "effort": "high"}, nil)
	_ = json.Unmarshal([]byte(body), &st)
	if code != http.StatusOK || st.Model != "claude-sonnet-5-5" || st.Effort != "high" {
		t.Errorf("PUT /api/ai = %d %s", code, body)
	}
	code, _, body = c.raw(http.MethodPut, "/api/ai", map[string]any{"effort": "max"}, nil)
	if code != http.StatusBadRequest {
		t.Errorf("esforço fora da lista = %d %s", code, body)
	}
	// Campo ausente não mexe: o modelo continua o de antes.
	code, _, body = c.raw(http.MethodPut, "/api/ai", map[string]any{"effort": "low"}, nil)
	_ = json.Unmarshal([]byte(body), &st)
	if code != http.StatusOK || st.Model != "claude-sonnet-5-5" || st.Effort != "low" {
		t.Errorf("PUT parcial = %d %s", code, body)
	}

	// O teste usa a chave salva, e a Anthropic falsa a vê no header.
	code, _, body = c.raw(http.MethodPost, "/api/ai/test", nil, nil)
	if code != http.StatusOK || body != `{"ok":true}`+"\n" {
		t.Errorf("POST /api/ai/test = %d %q", code, body)
	}
	c.anthropic.mu.Lock()
	seen := c.anthropic.auth[len(c.anthropic.auth)-1]
	c.anthropic.mu.Unlock()
	if seen != "Bearer "+fakeAIKey {
		t.Errorf("a Anthropic falsa viu %q", seen)
	}
	var list ai.AIModelList
	code, _, body = c.raw(http.MethodGet, "/api/ai/models?live=1", nil, nil)
	_ = json.Unmarshal([]byte(body), &list)
	if code != http.StatusOK || !list.Live || len(list.Models) != 1 {
		t.Errorf("modelos = %d %s", code, body)
	}

	code, _, body = c.raw(http.MethodDelete, "/api/ai/key", nil, nil)
	_ = json.Unmarshal([]byte(body), &st)
	if code != http.StatusOK || st.Credential.Source != ai.AICredentialNone {
		t.Errorf("DELETE /api/ai/key = %d %s", code, body)
	}
	code, _, body = c.raw(http.MethodPost, "/api/ai/test", nil, map[string]string{"Accept-Language": "es"})
	if code != http.StatusConflict || !strings.Contains(body, `"kind":"no-credential"`) || !strings.Contains(body, "guarda una clave de API") {
		t.Errorf("teste sem chave = %d %s", code, body)
	}
	if strings.Contains(c.log.String(), fakeAIKey) {
		t.Error("a chave foi para o log")
	}
}

// A prévia mostra o que iria, sem chamar a Anthropic, e o que iria não tem
// segredo.
func TestAIPreviewDoesNotCallAnthropic(t *testing.T) {
	c := newAIScenario(t, false)
	c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": fakeAIKey}, nil)
	col, req := c.collectionForGeneration()
	code, _, body := c.raw(http.MethodPost, "/api/collections/"+col+"/mocks/generate/preview",
		map[string]any{"prompt": "CRUD de produtos", "requestIds": []string{req}, "includeExampleBodies": true}, nil)
	var p ai.MockGenerationPreview
	_ = json.Unmarshal([]byte(body), &p)
	if code != http.StatusOK || len(p.Targets) != 1 || p.Targets[0].Path != "/produtos/{{id}}" || p.Bytes != len(p.Context) {
		t.Fatalf("prévia = %d %s", code, body)
	}
	if strings.Contains(p.Context, "VAZOU") || strings.Contains(p.Context, "token-da-api-do-resqui") {
		t.Errorf("a prévia leva segredo:\n%s", p.Context)
	}
	if !strings.Contains(p.Context, "Lâmpada") {
		t.Errorf("a prévia devia ter o exemplo limpo:\n%s", p.Context)
	}
	c.anthropic.mu.Lock()
	calls := c.anthropic.messages + c.anthropic.models
	c.anthropic.mu.Unlock()
	if calls != 0 {
		t.Errorf("a prévia chamou a Anthropic %d vezes", calls)
	}

	cases := []struct {
		path   string
		body   any
		status int
	}{
		{"/api/collections/" + col + "/mocks/generate/preview", map[string]any{"prompt": "x", "requestIds": []string{"nao-existe"}}, http.StatusBadRequest},
		{"/api/collections/" + col + "/mocks/generate/preview", map[string]any{"prompt": "", "requestIds": []string{req}}, http.StatusBadRequest},
		{"/api/collections/" + col + "/mocks/generate/preview", map[string]any{"prompt": "x", "requestIds": []string{req}, "campo": 1}, http.StatusBadRequest},
		{"/api/collections/nao-existe/mocks/generate/preview", map[string]any{"prompt": "x", "requestIds": []string{req}}, http.StatusNotFound},
	}
	for _, cs := range cases {
		if code, _, body := c.raw(http.MethodPost, cs.path, cs.body, nil); code != cs.status {
			t.Errorf("%s %v = %d %s", cs.path, cs.body, code, body)
		}
	}
}

// A geração de mocks em fluxo, de ponta a ponta: os eventos status e o result
// com o rascunho — com o erro de sintaxe do código que o executor acusou —, o
// que foi mandado ao provedor (o contexto sem segredo, o prompt de sistema e o
// esquema com o alvo), e o segundo pedido da conversa, que leva o turno
// anterior como turno do assistente.
func TestAIGeneratesInStream(t *testing.T) {
	c := newAIScenario(t, true)
	c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": fakeAIKey}, nil)
	col, req := c.collectionForGeneration()
	output := `{"mocks":[{"target":"T1","name":"Buscar produto","code":"function handle(req, ctx) { quebrado"}],"state":"{\"produtos\":[]}","notes":"Notas."}`
	c.anthropic.mu.Lock()
	c.anthropic.respond = sseResponse(output, 0)
	c.anthropic.mu.Unlock()

	code, hdr, body := c.raw(http.MethodPost, "/api/collections/"+col+"/mocks/generate",
		map[string]any{"prompt": "CRUD de produtos", "requestIds": []string{req}, "language": "pt-BR", "includeExampleBodies": true}, nil)
	if code != http.StatusOK || !strings.HasPrefix(hdr.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("geração = %d %s %s", code, hdr.Get("Content-Type"), body)
	}
	events := readSSEStream(t, body)
	if len(events) < 2 || events[0].name != ai.MockGenerationEventStatus || events[len(events)-1].name != ai.MockGenerationEventResult {
		t.Fatalf("eventos = %+v", events)
	}
	var st ai.MockGenerationStatus
	_ = json.Unmarshal([]byte(events[0].data), &st)
	if st.Stage != ai.MockGenerationSending {
		t.Errorf("primeiro status = %+v", st)
	}
	var res ai.MockGenerationResult
	if err := json.Unmarshal([]byte(events[len(events)-1].data), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Mocks) != 1 || res.Mocks[0].Path != "/produtos/{{id}}" || res.Mocks[0].Method != "GET" || res.Mocks[0].Error == nil ||
		res.State != `{"produtos":[]}` || res.Notes != "Notas." || res.Output != output || res.Model != "claude-opus-5-5" ||
		res.Usage.InputTokens != 100 || res.Usage.OutputTokens != 200 || res.Usage.CacheReadTokens != 50 {
		t.Errorf("resultado = %+v", res)
	}

	// O que foi à Anthropic: o contexto delimitado, sem segredo, o prompt de
	// sistema estável e o esquema com o alvo.
	c.anthropic.mu.Lock()
	sent := c.anthropic.bodies[len(c.anthropic.bodies)-1]
	c.anthropic.mu.Unlock()
	if strings.Contains(sent, "VAZOU") || strings.Contains(sent, "token-da-api-do-resqui") || strings.Contains(sent, fakeAIKey) {
		t.Errorf("o corpo enviado leva segredo")
	}
	for _, want := range []string{"collection_context", `"enum":["T1"]`, "Brazilian Portuguese", "CRUD de produtos", `"fallbacks":"default"`} {
		if !strings.Contains(sent, want) {
			t.Errorf("o corpo enviado não tem %q", want)
		}
	}

	// "Ajuste isto": o turno anterior volta como turno do assistente.
	code, _, body = c.raw(http.MethodPost, "/api/collections/"+col+"/mocks/generate",
		map[string]any{"prompt": "agora com 404", "requestIds": []string{req}, "turns": []map[string]string{{"prompt": "CRUD de produtos", "output": output}}}, nil)
	if code != http.StatusOK || !strings.Contains(body, "event: result") {
		t.Errorf("segundo turno = %d %s", code, body)
	}
	c.anthropic.mu.Lock()
	sent = c.anthropic.bodies[len(c.anthropic.bodies)-1]
	c.anthropic.mu.Unlock()
	var payload struct {
		Messages []struct {
			Role string `json:"role"`
		} `json:"messages"`
	}
	_ = json.Unmarshal([]byte(sent), &payload)
	if len(payload.Messages) != 3 || payload.Messages[1].Role != "assistant" {
		t.Errorf("conversa enviada = %+v", payload.Messages)
	}
	if strings.Contains(c.log.String(), fakeAIKey) {
		t.Error("a chave foi para o log")
	}
}

// Antes de o fluxo abrir, a recusa é JSON comum: sem credencial (409),
// gerações demais (429). Depois, o erro vem num evento.
func TestAIGenerationErrors(t *testing.T) {
	c := newAIScenario(t, false)
	col, req := c.collectionForGeneration()
	payload := map[string]any{"prompt": "CRUD", "requestIds": []string{req}}
	path := "/api/collections/" + col + "/mocks/generate"

	code, hdr, body := c.raw(http.MethodPost, path, payload, map[string]string{"Accept-Language": "en"})
	if code != http.StatusConflict || !strings.HasPrefix(hdr.Get("Content-Type"), "application/json") || !strings.Contains(body, `"kind":"no-credential"`) {
		t.Errorf("sem credencial = %d %s", code, body)
	}

	c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": fakeAIKey}, nil)
	for range svcai.MaxConcurrentGenerations {
		if !c.server.iaVagas.Acquire() {
			t.Fatal("as vagas acabaram antes")
		}
	}
	code, _, body = c.raw(http.MethodPost, path, payload, map[string]string{"Accept-Language": "es"})
	if code != http.StatusTooManyRequests || !strings.Contains(body, `"kind":"busy"`) || !strings.Contains(body, "ya hay 2 generaciones") {
		t.Errorf("ocupado = %d %s", code, body)
	}
	for range svcai.MaxConcurrentGenerations {
		c.server.iaVagas.Release()
	}

	// A Anthropic sobrecarregada: o fluxo já abriu (status sending), e o
	// erro vem no evento error.
	c.anthropic.mu.Lock()
	c.anthropic.respond = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("retry-after-ms", "1")
		w.WriteHeader(529)
		fmt.Fprint(w, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
	}
	c.anthropic.mu.Unlock()
	code, _, body = c.raw(http.MethodPost, path, payload, map[string]string{"Accept-Language": "en"})
	events := readSSEStream(t, body)
	if code != http.StatusOK || len(events) == 0 || events[len(events)-1].name != ai.MockGenerationEventError ||
		!strings.Contains(events[len(events)-1].data, `"kind":"overloaded"`) {
		t.Errorf("erro no fluxo = %d %s", code, body)
	}

	// Saída que não é o JSON do esquema: erro no evento, nada no rascunho.
	c.anthropic.mu.Lock()
	c.anthropic.respond = sseResponse(`não é json`, 0)
	c.anthropic.mu.Unlock()
	_, _, body = c.raw(http.MethodPost, path, payload, map[string]string{"Accept-Language": "en"})
	if !strings.Contains(body, "event: error") || !strings.Contains(body, "the model's response is not the expected JSON") {
		t.Errorf("saída ruim = %s", body)
	}
	if strings.Contains(c.log.String(), fakeAIKey) {
		t.Error("a chave foi para o log")
	}
}

// Close a conexão cancela a geração: o cancelamento chega à Anthropic (a
// falsa vê o pedido dela cancelado no meio do fluxo), e a vaga volta.
func TestAICanceledGenerationReleasesSlot(t *testing.T) {
	c := newAIScenario(t, false)
	c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": fakeAIKey}, nil)
	col, req := c.collectionForGeneration()
	// A falsa manda o começo e espera, por mais tempo do que o teste aceita,
	// que o pedido dela seja cancelado. Sem o cancelamento, o fluxo só
	// terminaria sozinho depois do prazo do teste.
	arrived, canceled := make(chan struct{}), make(chan struct{})
	c.anthropic.mu.Lock()
	c.anthropic.respond = func(w http.ResponseWriter, r *http.Request) {
		close(arrived)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "event: message_start\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"usage":{"input_tokens":1,"output_tokens":1}}}`+"\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-time.After(20 * time.Second):
		}
	}
	c.anthropic.mu.Unlock()

	ctx, cancel := context.WithCancel(t.Context())
	b, _ := json.Marshal(map[string]any{"prompt": "CRUD", "requestIds": []string{req}})
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.srv.URL+"/api/collections/"+col+"/mocks/generate", bytes.NewReader(b))
	httpReq.Header.Set(middleware.TokenHeader, c.token)
	resp, err := c.srv.Client().Do(httpReq)
	if err != nil {
		t.Fatal(err)
	}
	// Lê o primeiro evento e, com a geração já na Anthropic, desiste.
	reader := bufio.NewReader(resp.Body)
	if line, _ := reader.ReadString('\n'); !strings.HasPrefix(line, "event: status") {
		t.Errorf("primeira linha = %q", line)
	}
	select {
	case <-arrived:
	case <-time.After(5 * time.Second):
		t.Fatal("a geração não chegou à Anthropic")
	}
	cancel()
	resp.Body.Close()

	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("o cancelamento não chegou à Anthropic")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		n := c.server.iaVagas.InFlight()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a vaga da geração cancelada não voltou")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Abrir a aba da AI não chama a Anthropic: GET /api/ai/models sem live=1 não
// faz requisições externas; ?live=1 consulta e guarda a lista em cache.
func TestAIModelsFetchedOnlyOnDemand(t *testing.T) {
	c := newAIScenarioWithEnv(t, false, map[string]string{"ANTHROPIC_API_KEY": "chave-do-ambiente-inventada-0001"})
	c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": fakeAIKey}, nil)
	requests := func() int {
		c.anthropic.mu.Lock()
		defer c.anthropic.mu.Unlock()
		return c.anthropic.models + c.anthropic.messages
	}
	var list ai.AIModelList
	code, _, body := c.raw(http.MethodGet, "/api/ai/models", nil, nil)
	_ = json.Unmarshal([]byte(body), &list)
	if code != http.StatusOK || list.Live || list.Detail != "" || len(list.Models) != len(ai.AIFallbackModels()) || requests() != 0 {
		t.Fatalf("sem parâmetro = %d %s (%d pedidos à Anthropic)", code, body, requests())
	}
	code, _, body = c.raw(http.MethodGet, "/api/ai/models?live=1", nil, nil)
	list = ai.AIModelList{}
	_ = json.Unmarshal([]byte(body), &list)
	if code != http.StatusOK || !list.Live || len(list.Models) != 1 || requests() != 1 {
		t.Fatalf("com live=1 = %d %s (%d pedidos)", code, body, requests())
	}
	code, _, body = c.raw(http.MethodGet, "/api/ai/models", nil, nil)
	list = ai.AIModelList{}
	_ = json.Unmarshal([]byte(body), &list)
	if code != http.StatusOK || !list.Live || len(list.Models) != 1 || requests() != 1 {
		t.Errorf("guardada = %d %s (%d pedidos)", code, body, requests())
	}
	// GET /api/ai também não fala com a Anthropic.
	c.raw(http.MethodGet, "/api/ai", nil, nil)
	if requests() != 1 {
		t.Errorf("GET /api/ai chamou a Anthropic")
	}
}

// A credencial da Anthropic (salva ou do ambiente) colada na coleção não pode
// ir no contexto enviado ao provedor.
func TestAIContextRedactsAnthropicCredential(t *testing.T) {
	const (
		saved    = "chave-do-gateway-INVENTADA-7f3a9c2e"
		fromEnv  = "chave-do-ambiente-INVENTADA-1b2c3d"
		tokenEnv = "token-do-ambiente-INVENTADO-4e5f6a"
	)
	c := newAIScenarioWithEnv(t, false, map[string]string{"ANTHROPIC_API_KEY": fromEnv, "ANTHROPIC_AUTH_TOKEN": tokenEnv})
	c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": saved}, nil)
	col := c.mustCreate("/api/collections", map[string]any{
		"name": "Gateway", "description": "chave do gateway: " + saved + " e a do ambiente " + fromEnv,
	})
	req := c.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "Eco", "method": "POST", "url": "/eco", "description": "token " + tokenEnv,
		"examples": []map[string]any{{"name": "ok", "status": 200,
			"headers": []map[string]any{{"key": "Content-Type", "value": "application/json"}},
			"body":    `{"eco": "` + saved + `", "outro": "` + tokenEnv + `", "nome": "Lâmpada"}`}},
	})
	code, _, body := c.raw(http.MethodPost, "/api/collections/"+col+"/mocks/generate/preview",
		map[string]any{"prompt": "eco", "requestIds": []string{req}, "includeExampleBodies": true}, nil)
	var p ai.MockGenerationPreview
	_ = json.Unmarshal([]byte(body), &p)
	if code != http.StatusOK || !strings.Contains(p.Context, "Lâmpada") {
		t.Fatalf("prévia = %d %s", code, body)
	}
	for _, secret := range []string{saved, fromEnv, tokenEnv} {
		if strings.Contains(p.Context, secret) {
			t.Errorf("a prévia leva %q:\n%s", secret, p.Context)
		}
	}
	for _, secret := range []string{saved, fromEnv, tokenEnv} {
		if strings.Contains(c.log.String(), secret) {
			t.Errorf("%q foi para o log", secret)
		}
	}
}

// largeResultAI devolve imediatamente 20 mocks de ~30 KiB cada.
type largeResultAI struct{}

func (largeResultAI) Credential(context.Context, ai.AIProviderSettings) ai.AICredential {
	return ai.AICredential{Source: ai.AICredentialSaved}
}

func (largeResultAI) Endpoint(ai.AIProviderSettings) llm.Endpoint {
	return llm.Endpoint{URL: "127.0.0.1", Destination: ai.AIDestinationInternet, Test: true}
}

func (largeResultAI) Models(context.Context, ai.AIProviderSettings) ai.AIModelList {
	return ai.AIModelList{}
}

func (largeResultAI) KnownModels(context.Context, ai.AIProviderSettings) ai.AIModelList {
	return ai.AIModelList{}
}

func (largeResultAI) Test(context.Context, ai.AIProviderSettings) error { return nil }

func (largeResultAI) Window(context.Context, ai.AIProviderSettings) llm.Window {
	return llm.Window{}
}

func (largeResultAI) Secrets(context.Context) []string { return nil }

func (largeResultAI) Generate(_ context.Context, _ ai.AIProviderSettings, req llm.GenerateRequest, p func(llm.Progress)) (llm.GenerateResult, error) {
	p(llm.Progress{Stage: ai.MockGenerationWriting, Chars: 1})
	var mocks []map[string]string
	for i := range 20 {
		mocks = append(mocks, map[string]string{"target": fmt.Sprintf("T%d", i+1), "name": "m",
			"code": "function handle(req, ctx) { return {body: 1}; } //" + strings.Repeat("x", 30000)})
	}
	b, _ := json.Marshal(map[string]any{"mocks": mocks, "state": "", "notes": "n"})
	return llm.GenerateResult{Text: string(b), Model: "claude-opus-5-5"}, nil
}

// stalledWriter é a resposta de um cliente que abriu a geração e não lê:
// a escrita do evento result fica parada até o prazo de escrita
// (SetWriteDeadline, pelo http.ResponseController) — sem prazo, para sempre.
type stalledWriter struct {
	header   http.Header
	mu       sync.Mutex
	deadline time.Time
	stopped  chan struct{}
	stopOnce sync.Once
	release  chan struct{}
}

func (e *stalledWriter) Header() http.Header { return e.header }

func (e *stalledWriter) WriteHeader(int) {}

func (e *stalledWriter) Flush() {}

func (e *stalledWriter) SetWriteDeadline(t time.Time) error {
	e.mu.Lock()
	e.deadline = t
	e.mu.Unlock()
	return nil
}

// Write aceita tudo até o evento result; nele avisa que parou (e.stopped) e fica
// parado até o prazo de escrita vencer — o erro é o do prazo — ou até o teste o
// soltar.
func (e *stalledWriter) Write(p []byte) (int, error) {
	if !bytes.Contains(p, []byte("event: result")) {
		return len(p), nil
	}
	e.stopOnce.Do(func() { close(e.stopped) })
	for {
		e.mu.Lock()
		deadline := e.deadline
		e.mu.Unlock()
		wait := time.Hour
		if !deadline.IsZero() {
			wait = time.Until(deadline)
			if wait <= 0 {
				return 0, os.ErrDeadlineExceeded
			}
		}
		select {
		case <-time.After(min(wait, 10*time.Millisecond)):
		case <-e.release:
			return 0, io.ErrClosedPipe
		}
	}
}

// A vaga da geração é liberada antes da escrita do resultado, e a escrita tem
// prazo para que um cliente lento não prenda a vaga nem o handler.
func TestAISlowClientDoesNotHoldSlot(t *testing.T) {
	c := newAIScenarioWith(t, func(deps *Deps, tp *tempos) {
		deps.AI = anthropicOnly(largeResultAI{})
		tp.escritaDaGeracao = 300 * time.Millisecond
	})
	col := c.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	var ids []string
	for i := range 20 {
		ids = append(ids, c.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": fmt.Sprint("R", i), "method": "GET", "url": fmt.Sprint("/r", i)}))
	}

	b, _ := json.Marshal(map[string]any{"prompt": "x", "requestIds": ids})
	r := httptest.NewRequest(http.MethodPost, "/api/collections/"+col+"/mocks/generate", bytes.NewReader(b))
	r.Host = "127.0.0.1"
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set(middleware.TokenHeader, c.token)
	r.Header.Set("Content-Type", "application/json")
	w := &stalledWriter{header: http.Header{}, stopped: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(func() { close(w.release) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.server.Handler().ServeHTTP(w, r)
	}()
	select {
	case <-w.stopped:
	case <-done:
		t.Fatal("a geração terminou sem tentar entregar o resultado")
	case <-time.After(10 * time.Second):
		t.Fatal("o resultado não chegou a ser escrito")
	}
	n := c.server.iaVagas.InFlight()
	if n != 0 {
		t.Errorf("com o resultado parado na escrita, %d vaga(s) ocupada(s)", n)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a escrita parada não teve prazo: o manipulador continua preso")
	}
	if !strings.Contains(c.log.String(), "não foi possível entregar o resultado da geração") {
		t.Errorf("log = %s", c.log.String())
	}
}

// O prazo de escrita do fluxo não pode vazar para o pedido seguinte numa
// conexão keep-alive (net/http o zera ao concluir a resposta).
func TestAIStreamDeadlineDoesNotLeakToConnection(t *testing.T) {
	const streamWriteTimeout = 200 * time.Millisecond
	c := newAIScenarioWith(t, func(deps *Deps, tp *tempos) {
		deps.AI = anthropicOnly(largeResultAI{})
		tp.escritaDaGeracao = streamWriteTimeout
	})
	col := c.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	var ids []string
	for i := range 20 {
		ids = append(ids, c.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": fmt.Sprint("R", i), "method": "GET", "url": fmt.Sprint("/r", i)}))
	}

	conn, err := net.Dial("tcp", c.srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	reader := bufio.NewReader(conn)
	doReq := func(method, path string, body []byte) (*http.Response, string, error) {
		t.Helper()
		r, _ := http.NewRequest(method, c.srv.URL+path, bytes.NewReader(body))
		r.Header.Set(middleware.TokenHeader, c.token)
		r.Header.Set("Content-Type", "application/json")
		if err := r.Write(conn); err != nil {
			t.Fatal(err)
		}
		resp, err := http.ReadResponse(reader, r)
		if err != nil {
			return nil, "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return resp, string(b), err
	}
	b, _ := json.Marshal(map[string]any{"prompt": "x", "requestIds": ids})
	resp, body, err := doReq(http.MethodPost, "/api/collections/"+col+"/mocks/generate", b)
	if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(body, "event: result") {
		t.Fatalf("geração = %v %v (%d bytes)", resp, err, len(body))
	}
	// O prazo da última escrita do fluxo já passou; a conexão continua boa.
	time.Sleep(3 * streamWriteTimeout)
	resp, body, err = doReq(http.MethodGet, "/api/ai", nil)
	if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(body, `"credential"`) {
		t.Fatalf("pedido seguinte na mesma conexão = %v %v %s", resp, err, body)
	}
}

// deadlineRecorder é uma resposta em memória que anota o último prazo de
// escrita pedido pelo http.ResponseController.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	mu       sync.Mutex
	deadline time.Time
}

func (e *deadlineRecorder) SetWriteDeadline(t time.Time) error {
	e.mu.Lock()
	e.deadline = t
	e.mu.Unlock()
	return nil
}

// O handler não deve zerar o prazo de escrita ao sair, para que o chunk final
// escrito pelo net/http também tenha deadline.
func TestAIStreamEndKeepsWriteDeadline(t *testing.T) {
	c := newAIScenarioWith(t, func(deps *Deps, _ *tempos) { deps.AI = anthropicOnly(largeResultAI{}) })
	col := c.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	var ids []string
	for i := range 20 {
		ids = append(ids, c.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": fmt.Sprint("R", i), "method": "GET", "url": fmt.Sprint("/r", i)}))
	}
	b, _ := json.Marshal(map[string]any{"prompt": "x", "requestIds": ids})
	r := httptest.NewRequest(http.MethodPost, "/api/collections/"+col+"/mocks/generate", bytes.NewReader(b))
	r.Host = "127.0.0.1"
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set(middleware.TokenHeader, c.token)
	r.Header.Set("Content-Type", "application/json")
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	c.server.Handler().ServeHTTP(w, r)
	exited := time.Now()
	if !strings.Contains(w.Body.String(), "event: result") {
		t.Fatalf("geração = %d %.300s", w.Code, w.Body.String())
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.deadline.After(exited) {
		t.Errorf("prazo de escrita ao sair do manipulador = %v: a escrita final do servidor fica sem prazo", w.deadline)
	}
}
