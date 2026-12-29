package lmstudio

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
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// Nenhum teste daqui lê credenciais do ambiente nem chama um LM Studio real
// (integration_test.go exige RESQUI_TESTE_LMSTUDIO).

const testToken = "token-do-lmstudio-inventado-0123"

// clearEnv zera as variáveis de credencial e de destino dos provedores:
// se o cliente lesse alguma, o teste veria o valor zerado, nunca o de quem
// roda go test.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, v := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL",
		"OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_ORG_ID", "OPENAI_PROJECT_ID",
		"OLLAMA_HOST", "OLLAMA_API_KEY", "LM_API_TOKEN", "LM_STUDIO_HOST"} {
		t.Setenv(v, "")
	}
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

// fakeServer é o servidor falso do LM Studio: GET /api/v1/models e POST
// /v1/chat/completions, cada um com o seu manipulador.
type fakeServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []seenRequest
	models   http.HandlerFunc
	generate http.HandlerFunc
	testCfg  ai.AIProviderSettings
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	f := &fakeServer{models: respondJSON(http.StatusOK, measuredList(0))}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		p := seenRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, header: r.Header.Clone(), raw: string(raw)}
		_ = json.Unmarshal(raw, &p.body)
		f.mu.Lock()
		f.requests = append(f.requests, p)
		models, generate := f.models, f.generate
		f.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/models" && models != nil:
			models(w, r)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions" && generate != nil:
			generate(w, r)
		default:
			// O LM Studio responde 200 a rota desconhecida (medido).
			respondJSON(http.StatusOK, fmt.Sprintf(`{"error":"Unexpected endpoint or method. (%s %s)"}`, r.Method, r.URL.Path))(w, r)
		}
	}))
	t.Cleanup(f.Close)
	f.testCfg = ai.AIProviderSettings{Provider: ai.AIProviderLMStudio, Model: "google/gemma-4-e2b", BaseURL: f.URL}
	return f
}

func (f *fakeServer) use(models, generate http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if models != nil {
		f.models = models
	}
	f.generate = generate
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

// client monta o cliente contra o servidor falso, com o log capturado, o
// Getenv que devolveria um token de ambiente (que não pode ser usado) e
// prazos curtos o bastante para os testes de silêncio não esperarem minutos.
func (f *fakeServer) client(t *testing.T, token string) (*Client, *logBuffer) {
	t.Helper()
	log := &logBuffer{}
	cfg := Config{
		HTTPClient: f.Client(),
		Getenv:     func(string) string { return "token-do-ambiente-inventado-que-nao-vale" },
		Log:        slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	if token != "" {
		cfg.ReadKey = func(context.Context) (string, error) { return token, nil }
	}
	c := New(cfg)
	c.timeouts = aihttp.Timeouts{FirstByte: 5 * time.Second, Idle: 5 * time.Second, Total: 20 * time.Second}
	c.heartbeat = time.Hour
	return c, log
}

func respondJSON(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

// measuredList é a resposta de GET /api/v1/models medida nesta máquina, com
// os três modelos de conversa e o de embeddings. window > 0 põe uma instância
// carregada do gemma com essa janela.
func measuredList(window int) string {
	instances := `[]`
	if window > 0 {
		instances = fmt.Sprintf(`[{"id":"google/gemma-4-e2b:2","engine":"mlx-llm","config":{"context_length":%d,"parallel":4},"remaining_ttl_seconds":3592}]`, window)
	}
	return `{"models":[{"type":"llm","publisher":"google","key":"google/gemma-4-e2b","display_name":"Gemma 4 E2B","architecture":"gemma4",` +
		`"quantization":{"name":"4bit","bits_per_weight":4},"size_bytes":4372431878,"params_string":"2B","loaded_instances":` + instances + `,` +
		`"max_context_length":131072,"format":"mlx","capabilities":{"vision":true,"trained_for_tool_use":true,"reasoning":{"allowed_options":["off","on"],"default":"on"}},` +
		`"description":null,"variants":["google/gemma-4-e2b@4bit"],"selected_variant":"google/gemma-4-e2b@4bit"},` +
		`{"type":"llm","publisher":"qwen","key":"qwen/qwen3.8-27b","display_name":"Qwen3.8 27B","architecture":"qwen3_5","quantization":{"name":"4bit","bits_per_weight":4},` +
		`"size_bytes":16081678492,"params_string":"27B","loaded_instances":[],"max_context_length":262144,"format":"mlx",` +
		`"capabilities":{"vision":true,"trained_for_tool_use":true,"reasoning":{"allowed_options":["off","low","medium","xhigh","on"],"default":"xhigh"}}},` +
		`{"type":"llm","publisher":"mistralai","key":"mistralai/devstral-small-2-2512","display_name":"Devstral Small 2","quantization":{"name":"4bit","bits_per_weight":4},` +
		`"params_string":"24B","loaded_instances":[],"max_context_length":393216,"format":"mlx","capabilities":{"vision":true,"trained_for_tool_use":true}},` +
		`{"type":"embedding","publisher":"nomic-ai","key":"text-embedding-nomic-embed-text-v1.5","display_name":"Nomic Embed Text v1.5",` +
		`"quantization":{"name":"Q4_K_M","bits_per_weight":4},"loaded_instances":[],"max_context_length":2048,"format":"gguf"}]}`
}

// assertNoSecret confere que o token não saiu em nada que o cliente devolve ou
// registra, nem traduzido.
func assertNoSecret(t *testing.T, token string, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if token != "" && strings.Contains(s, token) {
			t.Errorf("o token vazou: %q", s)
		}
		if strings.Contains(s, "token-do-ambiente-inventado") {
			t.Errorf("o token do ambiente foi lido: %q", s)
		}
	}
}

// errorTexts são as mensagens de err nos três idiomas.
func errorTexts(err error) []string {
	if err == nil {
		return nil
	}
	return []string{err.Error(), i18n.Localize(err, i18n.En), i18n.Localize(err, i18n.Es)}
}

func TestLMStudioCredential(t *testing.T) {
	clearEnv(t)
	t.Setenv("LM_API_TOKEN", "token-do-ambiente-inventado-que-nao-vale")
	reader := func(v string, err error) func(context.Context) (string, error) {
		return func(context.Context) (string, error) { return v, err }
	}
	cases := []struct {
		name    string
		read    func(context.Context) (string, error)
		source  string
		secrets []string
	}{
		{"token salvo", reader(testToken, nil), ai.AICredentialSaved, []string{testToken}},
		{"sem token", reader("", nil), ai.AICredentialNotNeeded, nil},
		{"sem leitura", nil, ai.AICredentialNotNeeded, nil},
		{"falha fechada", reader("", errors.New("banco fechado")), ai.AICredentialNone, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			c := New(Config{ReadKey: tc.read, Getenv: func(string) string { return "token-do-ambiente-inventado-que-nao-vale" },
				Log: slog.New(slog.NewTextHandler(&log, nil))})
			cred := c.Credential(context.Background(), ai.DefaultAIProviderSettings(ai.AIProviderLMStudio))
			if cred.Source != tc.source || cred.Variable != "" {
				t.Errorf("credencial = %+v", cred)
			}
			if tc.source == ai.AICredentialSaved && cred.Hint != "…0123" {
				t.Errorf("dica = %q", cred.Hint)
			}
			if tc.source == ai.AICredentialNone && cred.Detail == "" {
				t.Error("sem motivo")
			}
			if got := c.Secrets(context.Background()); !slices.Equal(got, tc.secrets) {
				t.Errorf("segredos = %q", got)
			}
			if strings.Contains(cred.Hint+cred.Detail+log.String(), "inventado") {
				t.Errorf("o token vazou: %+v %s", cred, log.String())
			}
		})
	}
}

func TestLMStudioEndpointIsThisMachine(t *testing.T) {
	c := New(Config{})
	cases := map[string]string{
		"":                       ai.DefaultLMStudioBaseURL,
		"http://localhost:1235":  "http://localhost:1235",
		"http://10.0.0.2:1234":   "",
		"http://127.0.0.1:1234/": "http://127.0.0.1:1234",
	}
	for base, want := range cases {
		e := c.Endpoint(ai.AIProviderSettings{Provider: ai.AIProviderLMStudio, BaseURL: base})
		if e.URL != want || e.Destination != ai.AIDestinationThisMachine || e.Test {
			t.Errorf("%q = %+v", base, e)
		}
	}
}

// noCallTransport é o transporte de um cliente que não pode
// chamar ninguém: a base fora da regra tem de parar antes da rede.
type noCallTransport struct{ calls int }

func (d *noCallTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	d.calls++
	return nil, errors.New("o transporte não devia ter sido chamado")
}

func TestInvalidBaseURLMakesNoCalls(t *testing.T) {
	clearEnv(t)
	stub := &noCallTransport{}
	c := New(Config{HTTPClient: &http.Client{Transport: stub}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	req := sampleRequest()
	for _, base := range []string{"http://10.0.0.2:1234", "http://usuario:senha@127.0.0.1:1234", "http://127.0.0.1:1234/v1",
		"http://127.1:1234", "http://localhost.:1234", "http://127.0.0.1", "ftp://127.0.0.1:21"} {
		cfg := ai.AIProviderSettings{Provider: ai.AIProviderLMStudio, Model: "google/gemma-4-e2b", BaseURL: base}
		if l := c.Models(context.Background(), cfg); l.Live || l.Detail == "" || l.Models == nil || strings.Contains(l.Detail, "senha") {
			t.Errorf("%s: lista = %+v", base, l)
		}
		if err := c.Test(context.Background(), cfg); llm.KindOf(err) != ai.AIErrorUpstream {
			t.Errorf("%s: Test = %v", base, err)
		}
		_, err := c.Generate(context.Background(), cfg, req, nil)
		if llm.KindOf(err) != ai.AIErrorUpstream || strings.Contains(err.Error(), "senha") {
			t.Errorf("%s: Generate = %v", base, err)
		}
	}
	if stub.calls != 0 {
		t.Errorf("o transporte foi chamado %d vezes", stub.calls)
	}
}

// Uma base normalizável (ex.: barra final ou esquema em maiúsculas) deve ir ao
// mesmo destino exibido por llm.LocalEndpoint.
func TestNormalizedBaseMatchesDisplayedEndpoint(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c, _ := f.client(t, "")
	for _, base := range []string{" " + f.URL + "/", f.URL + "/", strings.ToUpper(f.URL[:4]) + f.URL[4:]} {
		cfg := f.testCfg
		cfg.BaseURL = base
		before := len(f.seen("/api/v1/models"))
		l := c.Models(context.Background(), cfg)
		if !l.Live || len(f.seen("/api/v1/models")) != before+1 {
			t.Errorf("%q: lista = %+v, pedidos ao servidor = %d", base, l, len(f.seen("/api/v1/models"))-before)
		}
		if e := c.Endpoint(cfg); e.URL != f.URL {
			t.Errorf("%q: a tela mostra %q, o cliente chamou %q", base, e.URL, f.URL)
		}
	}
}

func TestCustomTransportPassesHostCheck(t *testing.T) {
	// Um transporte que não é *http.Transport não tem discador para travar;
	// o cliente local do aihttp confere o host da URL. Aqui a base passa na
	// regra (localhost) e o duble responde: a conferência deixa passar.
	clearEnv(t)
	calls := 0
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(measuredList(0))), Request: r}, nil
	})
	c := New(Config{HTTPClient: &http.Client{Transport: rt}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	l := c.Models(context.Background(), ai.AIProviderSettings{Provider: ai.AIProviderLMStudio, BaseURL: "http://localhost:1234"})
	if !l.Live || len(l.Models) != 3 || calls != 1 {
		t.Errorf("lista = %+v, chamadas = %d", l, calls)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
