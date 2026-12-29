package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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

// Nenhum teste daqui depende do ambiente nem chama um Ollama real
// (integration_test.go exige RESQUI_TESTE_OLLAMA).

// clearEnv define valores falsos em OLLAMA_* e proxies para provar que são ignorados.
func clearEnv(t *testing.T) {
	t.Helper()
	t.Setenv("OLLAMA_HOST", "http://192.0.2.1:11434")
	t.Setenv("OLLAMA_API_KEY", fakeCloudKey)
	t.Setenv("OLLAMA_ORIGINS", "*")
	t.Setenv("HTTP_PROXY", "http://192.0.2.2:3128")
	t.Setenv("HTTPS_PROXY", "http://192.0.2.2:3128")
	t.Setenv("NO_PROXY", "")
}

// fakeCloudKey é inventada: o teste confere que ela nunca sai do processo.
const fakeCloudKey = "ollama-chave-inventada-0123456789"

// measuredTags reflete a resposta de /api/tags do Ollama 0.40.22.
const measuredTags = `{"models":[` + qwen25 + `,` + qwen3 + `]}`

const qwen25 = `{"name":"qwen2.5:0.5b","model":"qwen2.5:0.5b","modified_at":"2026-12-16T20:15:21.575595012Z","size":397821319,"digest":"a8b0c51577010a279d933d14c2a8ab4b268079d44c5c8830c0a93900f1827c67","details":{"parent_model":"","format":"gguf","family":"qwen2","families":["qwen2"],"parameter_size":"494.03M","quantization_level":"Q4_K_M","context_length":32768,"embedding_length":896,"runner":"ggml"},"capabilities":["completion","tools"]}`

const qwen3 = `{"name":"qwen3:0.6b","model":"qwen3:0.6b","modified_at":"2026-12-16T20:15:09.476595007Z","size":522653767,"digest":"7df6b6e09427a769808717c0a93cadc4ae99ed4eb8bf5ca557c90846becea435","details":{"parent_model":"","format":"gguf","family":"qwen3","families":["qwen3"],"parameter_size":"751.63M","quantization_level":"Q4_K_M","context_length":40960,"embedding_length":1024,"runner":"ggml"},"capabilities":["completion","tools","thinking"]}`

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

// fakeServer é o servidor falso do Ollama: cada rota da API nativa com o seu
// manipulador; o que não tem manipulador é 404 com o corpo do Ollama.
type fakeServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []seenRequest
	routes   map[string]http.HandlerFunc
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	f := &fakeServer{routes: map[string]http.HandlerFunc{
		"GET /api/version": fixedJSON(http.StatusOK, `{"version":"0.40.22"}`),
		"GET /api/tags":    fixedJSON(http.StatusOK, measuredTags),
		"GET /api/ps":      fixedJSON(http.StatusOK, `{"models":[]}`),
		"POST /api/show":   fixedJSON(http.StatusNotFound, `{"error":"model not found"}`),
	}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		p := seenRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, header: r.Header.Clone(), raw: string(raw)}
		_ = json.Unmarshal(raw, &p.body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		f.mu.Lock()
		f.requests = append(f.requests, p)
		h := f.routes[r.Method+" "+r.URL.Path]
		f.mu.Unlock()
		if h == nil {
			fixedJSON(http.StatusNotFound, `{"error":"404 page not found"}`)(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

// route troca o manipulador de uma rota ("POST /api/chat").
func (f *fakeServer) route(key string, h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.routes[key] = h
}

func (f *fakeServer) seen(path string) []seenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []seenRequest
	for _, p := range f.requests {
		if path == "" || p.path == path {
			out = append(out, p)
		}
	}
	return out
}

func fixedJSON(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

// configFor é a configuração do Ollama apontada para o servidor falso.
func configFor(f *fakeServer, model string) ai.AIProviderSettings {
	return ai.AIProviderSettings{Provider: ai.AIProviderOllama, Model: model, BaseURL: f.URL}
}

// newTestClient monta o cliente com prazos curtos e o log no logBuffer. O
// Getenv devolve valores inventados para tudo: o cliente não deveria lê-los.
func newTestClient(log *logBuffer) *Client {
	c := New(Config{
		Getenv: func(k string) string {
			return map[string]string{"OLLAMA_HOST": "http://192.0.2.1:11434", "OLLAMA_API_KEY": fakeCloudKey}[k]
		},
		Log: slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	c.shortTimeout = 2 * time.Second
	c.timeouts = aihttp.Timeouts{FirstByte: 5 * time.Second, Idle: 5 * time.Second, Total: 20 * time.Second}
	c.heartbeat = time.Hour
	return c
}

func TestOllamaNoCredentialAndLocalhost(t *testing.T) {
	clearEnv(t)
	c := newTestClient(&logBuffer{})
	ctx := context.Background()
	cfg := ai.DefaultAIProviderSettings(ai.AIProviderOllama)
	if cred := c.Credential(ctx, cfg); cred != (ai.AICredential{Source: ai.AICredentialNotNeeded}) {
		t.Errorf("credencial = %+v", cred)
	}
	if s := c.Secrets(ctx); len(s) != 0 {
		t.Errorf("segredos = %q", s)
	}
	if e := c.Endpoint(cfg); e != (llm.Endpoint{URL: ai.DefaultOllamaBaseURL, Destination: ai.AIDestinationThisMachine}) {
		t.Errorf("destino = %+v", e)
	}
	cfg.BaseURL = "http://[::1]:11500"
	if e := c.Endpoint(cfg); e.URL != "http://[::1]:11500" {
		t.Errorf("destino configurado = %+v", e)
	}
	cfg.BaseURL = "http://192.168.0.10:11434"
	if e := c.Endpoint(cfg); e.URL != "" || e.Destination != ai.AIDestinationThisMachine {
		t.Errorf("destino fora da máquina = %+v", e)
	}
}

// Endereços fora do loopback nunca devem ser chamados.
func TestNonLoopbackAddressNotCalled(t *testing.T) {
	clearEnv(t)
	c := newTestClient(&logBuffer{})
	ctx := context.Background()
	for _, b := range []string{"http://192.168.0.10:11434", "http://localhost.:11434", "http://127.1:11434",
		"http://127.0.0.1:11434/v1", "http://usuario@127.0.0.1:11434", "ftp://127.0.0.1:11434", "http://[::ffff:127.0.0.1]:11434"} {
		cfg := ai.AIProviderSettings{Provider: ai.AIProviderOllama, Model: "qwen3:0.6b", BaseURL: b}
		if err := c.Test(ctx, cfg); llm.KindOf(err) != ai.AIErrorUpstream || !strings.Contains(err.Error(), "não é desta máquina") {
			t.Errorf("%s: Test = %v", b, err)
		}
		if l := c.Models(ctx, cfg); l.Live || l.Detail == "" || l.Models == nil {
			t.Errorf("%s: Models = %+v", b, l)
		}
		if w := c.Window(ctx, cfg); w != (llm.Window{}) {
			t.Errorf("%s: Window = %+v", b, w)
		}
		if _, err := c.Generate(ctx, cfg, sampleGenerateRequest("qwen3:0.6b"), nil); llm.KindOf(err) != ai.AIErrorUpstream {
			t.Errorf("%s: Generate = %v", b, err)
		}
		if strings.Contains(fmt.Sprint(c.Test(ctx, cfg)), b) {
			t.Errorf("%s: a mensagem repete o endereço recusado", b)
		}
	}
}

// Nem OLLAMA_HOST nem OLLAMA_API_KEY valem: o pedido vai ao endereço da
// configuração e nunca leva Authorization.
func TestEnvDoesNotChangeEndpointOrCredential(t *testing.T) {
	clearEnv(t)
	other := newFakeServer(t)
	f := newFakeServer(t)
	log := &logBuffer{}
	c := New(Config{Getenv: func(k string) string {
		return map[string]string{"OLLAMA_HOST": other.URL, "OLLAMA_API_KEY": fakeCloudKey}[k]
	}, Log: slog.New(slog.NewTextHandler(log, nil))})
	if err := c.Test(context.Background(), configFor(f, "")); err != nil {
		t.Fatalf("Test = %v", err)
	}
	c.Models(context.Background(), configFor(f, ""))
	if n := len(other.seen("")); n != 0 {
		t.Errorf("o servidor de OLLAMA_HOST recebeu %d pedidos", n)
	}
	for _, p := range f.seen("") {
		if p.header.Get("Authorization") != "" || p.header.Get("Origin") != "" {
			t.Errorf("%s %s levou Authorization ou Origin: %v", p.method, p.path, p.header)
		}
		if strings.Contains(p.raw, fakeCloudKey) {
			t.Errorf("a chave do ambiente foi no corpo de %s", p.path)
		}
	}
	if strings.Contains(log.String(), fakeCloudKey) {
		t.Error("a chave do ambiente apareceu no log")
	}
}

func TestTestChecksVersion(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c := newTestClient(&logBuffer{})
	ctx := context.Background()
	if err := c.Test(ctx, configFor(f, "")); err != nil {
		t.Fatalf("Test = %v", err)
	}
	if v := f.seen(""); len(v) != 1 || v[0].path != "/api/version" || v[0].method != http.MethodGet {
		t.Errorf("pedidos = %+v", v)
	}
	// Com um modelo escolhido, o teste confere o modelo como a geração (e
	// como o teste do LM Studio): o botão não diz "ok" para um modelo que a
	// geração recusaria. Nada é carregado: nenhum /api/chat.
	if err := c.Test(ctx, configFor(f, "qwen3:0.6b")); err != nil {
		t.Errorf("Test com modelo instalado = %v", err)
	}
	if err := c.Test(ctx, configFor(f, "nao-instalado:1b")); llm.KindOf(err) != ai.AIErrorModel || !strings.Contains(err.Error(), "ollama pull nao-instalado:1b") {
		t.Errorf("Test com modelo ausente = %v (%s)", err, llm.KindOf(err))
	}
	if n := len(f.seen("/api/chat")); n != 0 {
		t.Errorf("o teste chamou o chat %d vezes", n)
	}

	// Outro programa na porta: o LM Studio responde 200 a rota que não
	// conhece, com um erro no corpo.
	f.route("GET /api/version", fixedJSON(http.StatusOK, `{"error":"Unexpected endpoint or method. (GET /api/version)"}`))
	if err := c.Test(ctx, configFor(f, "")); llm.KindOf(err) != ai.AIErrorUpstream || !strings.Contains(err.Error(), "não respondeu como um Ollama") {
		t.Errorf("outro servidor: %v", err)
	}
	f.route("GET /api/version", fixedJSON(http.StatusOK, `Ollama is running`))
	if err := c.Test(ctx, configFor(f, "")); llm.KindOf(err) != ai.AIErrorUpstream {
		t.Errorf("corpo que não é JSON: %v", err)
	}

	// Fora do ar: a mensagem diz o endereço e o que fazer.
	dead := httptest.NewServer(http.NotFoundHandler())
	addr := dead.URL
	dead.Close()
	err := c.Test(ctx, ai.AIProviderSettings{Provider: ai.AIProviderOllama, BaseURL: addr})
	if llm.KindOf(err) != ai.AIErrorNetwork || !strings.Contains(err.Error(), "o Ollama não respondeu em "+addr) ||
		!strings.Contains(err.Error(), "ollama serve") {
		t.Errorf("fora do ar: %v (%s)", err, llm.KindOf(err))
	}
	if got := i18n.Localize(err, i18n.En); !strings.Contains(got, "Ollama did not answer at "+addr) {
		t.Errorf("em inglês: %q", got)
	}
}

// Um servidor que aceita a conexão e não responde não prende a aba: o prazo
// curto corta, e o erro é o "não respondeu".
func TestShortQueryHasTimeout(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	stalled := func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
	f.route("GET /api/version", stalled)
	f.route("GET /api/tags", stalled)
	c := newTestClient(&logBuffer{})
	c.shortTimeout = 150 * time.Millisecond
	start := time.Now()
	err := c.Test(context.Background(), configFor(f, ""))
	if llm.KindOf(err) != ai.AIErrorNetwork || !strings.Contains(err.Error(), "não respondeu em") {
		t.Errorf("Test = %v (%s)", err, llm.KindOf(err))
	}
	l := c.Models(i18n.WithLocale(context.Background(), i18n.Es), configFor(f, ""))
	if l.Live || !strings.Contains(l.Detail, "Ollama no respondió en") {
		t.Errorf("Models = %+v", l)
	}
	if w := c.Window(context.Background(), configFor(f, "qwen3:0.6b")); w != (llm.Window{}) {
		t.Errorf("Window = %+v", w)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("as três consultas levaram %v", d)
	}
}

func TestModelList(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	embeddings := `{"name":"nomic-embed-text:latest","model":"nomic-embed-text:latest","size":274302450,"details":{"parameter_size":"137M","quantization_level":"F16","context_length":2048},"capabilities":["embedding"]}`
	cloud := `{"name":"gpt-oss:20b-cloud","model":"gpt-oss:20b-cloud","remote_model":"gpt-oss:20b","remote_host":"https://ollama.com:443","size":384,"details":{"parameter_size":"20.9B","quantization_level":"MXFP4"},"capabilities":["completion","tools","thinking"]}`
	cloudByName := `{"name":"gemma4:cloud","model":"gemma4:cloud","size":0,"details":{},"capabilities":["completion"]}`
	legacy := `{"name":"llama3.2:3b","model":"llama3.2:3b","size":2019393189,"details":{"parameter_size":"3.2B","quantization_level":"Q4_K_M"}}`
	hostile := `{"name":"qwen‮3:evil","model":"x","size":1,"details":{},"capabilities":["completion"]}`
	control := `{"name":"hf.co/Org/Repo-GGUF:Q4_K_M","model":"hf.co/Org/Repo-GGUF:Q4_K_M","size":12500000000,"details":{"parameter_size":"7B\u001b[31m","quantization_level":"Q4_K_M‏","context_length":-5},"capabilities":["completion"]}`
	f.route("GET /api/tags", fixedJSON(http.StatusOK, `{"models":[`+strings.Join([]string{qwen25, qwen3, embeddings, cloud, cloudByName, legacy, hostile, control}, ",")+`]}`))
	f.route("GET /api/ps", fixedJSON(http.StatusOK, `{"models":[{"name":"qwen3:0.6b","model":"qwen3:0.6b","size":1020054016,"size_vram":0,"context_length":4096}]}`))
	f.route("POST /api/show", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body.Model {
		case "llama3.2:3b":
			fixedJSON(http.StatusOK, `{"license":"…","capabilities":["completion","tools"],"details":{"parameter_size":"3.2B"},"model_info":{"general.architecture":"llama","llama.context_length":131072}}`)(w, r)
		case "hf.co/Org/Repo-GGUF:Q4_K_M":
			fixedJSON(http.StatusOK, `{"capabilities":["completion"],"model_info":{"general.architecture":"qwen2","qwen2.context_length":32768}}`)(w, r)
		default:
			fixedJSON(http.StatusNotFound, `{"error":"model not found"}`)(w, r)
		}
	})
	c := newTestClient(&logBuffer{})
	l := c.Models(context.Background(), configFor(f, ""))
	if !l.Live || l.Detail != "" || l.Provider != ai.AIProviderOllama {
		t.Fatalf("lista = %+v", l)
	}
	byID := map[string]ai.AIModel{}
	var ids []string
	for _, m := range l.Models {
		byID[m.ID] = m
		ids = append(ids, m.ID)
	}
	if got := strings.Join(ids, ","); got != "qwen2.5:0.5b,qwen3:0.6b,gpt-oss:20b-cloud,gemma4:cloud,llama3.2:3b,hf.co/Org/Repo-GGUF:Q4_K_M" {
		t.Errorf("ids = %s", got)
	}
	if m := byID["qwen3:0.6b"]; m.Name != "qwen3:0.6b" || m.ContextLength != 40960 || !m.Loaded || m.Detail != "751.63M · Q4_K_M · 523 MB" || m.Unavailable != "" {
		t.Errorf("qwen3 = %+v", m)
	}
	if m := byID["qwen2.5:0.5b"]; m.ContextLength != 32768 || m.Loaded || m.Detail != "494.03M · Q4_K_M · 398 MB" {
		t.Errorf("qwen2.5 = %+v", m)
	}
	for _, id := range []string{"gpt-oss:20b-cloud", "gemma4:cloud"} {
		if m := byID[id]; m.Unavailable != "modelos de nuvem do Ollama não são usados: o contexto sairia desta máquina" {
			t.Errorf("%s = %+v", id, m)
		}
	}
	if m := byID["llama3.2:3b"]; m.ContextLength != 131072 || m.Detail != "3.2B · Q4_K_M · 2,0 GB" {
		t.Errorf("modelo sem capacidades no tags (completado pelo show) = %+v", m)
	}
	if m := byID["hf.co/Org/Repo-GGUF:Q4_K_M"]; m.ContextLength != 32768 || m.Detail != "7B [31m · Q4_K_M · 13 GB" {
		t.Errorf("modelo com controle nos detalhes = %+v", m)
	}
	// Os da nuvem não são consultados no show: nada da conta da pessoa.
	for _, p := range f.seen("/api/show") {
		if m, _ := p.body["model"].(string); strings.HasSuffix(m, "cloud") {
			t.Errorf("show consultado para %s", m)
		}
	}
	// Em inglês, o motivo e o tamanho mudam.
	l = c.Models(i18n.WithLocale(context.Background(), i18n.En), configFor(f, ""))
	for _, m := range l.Models {
		if m.ID == "gemma4:cloud" && m.Unavailable != "Ollama cloud models are not used: the context would leave this machine" {
			t.Errorf("em inglês: %+v", m)
		}
		if m.ID == "llama3.2:3b" && m.Detail != "3.2B · Q4_K_M · 2.0 GB" {
			t.Errorf("em inglês: %+v", m)
		}
	}
	// KnownModels é a mesma consulta.
	if k := c.KnownModels(context.Background(), configFor(f, "")); !k.Live || len(k.Models) != 6 {
		t.Errorf("KnownModels = %+v", k)
	}
	for _, p := range f.seen("") {
		if p.path != "/api/tags" && p.path != "/api/ps" && p.path != "/api/show" {
			t.Errorf("rota inesperada: %s %s", p.method, p.path)
		}
	}
}

func TestEmptyListAndNonOllamaServer(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c := newTestClient(&logBuffer{})
	f.route("GET /api/tags", fixedJSON(http.StatusOK, `{"models":[]}`))
	if l := c.Models(context.Background(), configFor(f, "")); !l.Live || l.Models == nil || len(l.Models) != 0 || l.Detail != "" {
		t.Errorf("sem modelos = %#v", l)
	}
	for _, body := range []string{`{"error":"Unexpected endpoint or method. (GET /api/tags)"}`, `[1,2]`, `{"models":{}}`, `nada`} {
		f.route("GET /api/tags", fixedJSON(http.StatusOK, body))
		l := c.Models(context.Background(), configFor(f, ""))
		if l.Live || l.Models == nil || !strings.Contains(l.Detail, "não respondeu como um Ollama") {
			t.Errorf("%s: %#v", body, l)
		}
	}
	// Um item fora da forma é pulado (como no LM Studio), e a lista continua
	// viva: o servidor respondeu como um Ollama.
	f.route("GET /api/tags", fixedJSON(http.StatusOK, `{"models":[{"name":1}]}`))
	if l := c.Models(context.Background(), configFor(f, "")); !l.Live || len(l.Models) != 0 || l.Detail != "" {
		t.Errorf("item fora da forma: %#v", l)
	}
	f.route("GET /api/tags", fixedJSON(http.StatusInternalServerError, `{"error":"boom"}`))
	if l := c.Models(context.Background(), configFor(f, "")); l.Live || !strings.Contains(l.Detail, "erro 500: boom") {
		t.Errorf("500: %#v", l)
	}
	dead := httptest.NewServer(http.NotFoundHandler())
	addr := dead.URL
	dead.Close()
	l := c.Models(i18n.WithLocale(context.Background(), i18n.En), ai.AIProviderSettings{Provider: ai.AIProviderOllama, BaseURL: addr})
	if l.Live || l.Detail != "Ollama did not answer at "+addr+": open Ollama (or run ollama serve)" {
		t.Errorf("fora do ar: %#v", l)
	}
}

// Uma lista hostil de cem mil modelos não vira cem mil itens: a leitura para
// no teto, e o resto do corpo nem é lido.
func TestListWithHundredThousandModels(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.route("GET /api/tags", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"models":[`)
		for i := range 100_000 {
			if i > 0 {
				io.WriteString(w, ",")
			}
			fmt.Fprintf(w, `{"name":"m%d:1b","details":{"context_length":4096},"capabilities":["completion"]}`, i)
		}
		io.WriteString(w, `]}`)
	})
	c := newTestClient(&logBuffer{})
	l := c.Models(context.Background(), configFor(f, ""))
	if !l.Live || len(l.Models) != maxListItems {
		t.Errorf("Live = %v, %d modelos", l.Live, len(l.Models))
	}
	if n := len(f.seen("/api/show")); n != 0 {
		t.Errorf("%d consultas ao show", n)
	}
}

// Um corpo de lista sem fim é cortado no teto de bytes.
func TestEndlessListIsCapped(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.route("GET /api/tags", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"models":[{"name":"`)
		chunk := strings.Repeat("a", 64<<10)
		for range (maxListBody / len(chunk)) + 4 {
			if _, err := io.WriteString(w, chunk); err != nil {
				return
			}
		}
	})
	c := newTestClient(&logBuffer{})
	if l := c.Models(context.Background(), configFor(f, "")); l.Live {
		t.Errorf("lista sem fim = Live, %d modelos", len(l.Models))
	}
}

func TestModelWindow(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c := newTestClient(&logBuffer{})
	ctx := context.Background()
	if w := c.Window(ctx, configFor(f, "qwen3:0.6b")); w != (llm.Window{ContextTokens: 40960, MaxOutputTokens: 8192}) {
		t.Errorf("qwen3 = %+v", w)
	}
	if w := c.Window(ctx, configFor(f, "qwen2.5:0.5b")); w.ContextTokens != 32768 {
		t.Errorf("qwen2.5 = %+v", w)
	}
	if w := c.Window(ctx, configFor(f, "nao-instalado:1b")); w != (llm.Window{}) {
		t.Errorf("modelo ausente = %+v", w)
	}
	before := len(f.seen(""))
	if w := c.Window(ctx, configFor(f, "")); w != (llm.Window{}) || len(f.seen("")) != before {
		t.Errorf("sem modelo = %+v, com pedido", w)
	}
	// Ollama antigo: o tags sem a janela; ela vem do show.
	f.route("GET /api/tags", fixedJSON(http.StatusOK, `{"models":[{"name":"qwen3:latest","model":"qwen3:latest","size":1}]}`))
	f.route("POST /api/show", fixedJSON(http.StatusOK, `{"capabilities":["completion","thinking"],"model_info":{"general.architecture":"qwen3","qwen3.context_length":40960}}`))
	if w := c.Window(ctx, configFor(f, "qwen3")); w.ContextTokens != 40960 {
		t.Errorf("pelo show, com :latest implícito = %+v", w)
	}
	if v := f.seen("/api/show"); len(v) != 1 || v[0].body["model"] != "qwen3:latest" {
		t.Errorf("show = %+v", v)
	}
}
