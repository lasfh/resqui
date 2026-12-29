package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	svcai "github.com/lasfh/resqui/internal/application/ai"
	"github.com/lasfh/resqui/internal/application/llm"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// Testes das rotas da AI com os quatro provedores usando dublês de llm.Provider
// atrás de llm.Router (sem rede; chaves inventadas).

// providerCall é o que um dublê recebeu.
type providerCall struct {
	method      string
	cfg         ai.AIProviderSettings
	req         llm.GenerateRequest
	hasDeadline bool // o ctx tinha prazo
}

// testProvider é o dublê de um provedor: lê a chave salva do banco, como
// os clientes de verdade, anota cada chamada e responde o que o teste
// mandou.
type testProvider struct {
	id      string
	readKey func(context.Context) (string, error)
	fromEnv string // um segredo "do ambiente", para a ocultação

	mu       sync.Mutex
	window   llm.Window
	generate func(ctx context.Context, cfg ai.AIProviderSettings, req llm.GenerateRequest, p func(llm.Progress)) (llm.GenerateResult, error)
	calls    []providerCall
}

// record guarda a chamada que o dublê recebeu: o método, a configuração, o
// pedido e se o contexto tinha prazo.
func (p *testProvider) record(ctx context.Context, method string, cfg ai.AIProviderSettings, req llm.GenerateRequest) {
	_, hasDeadline := ctx.Deadline()
	p.mu.Lock()
	p.calls = append(p.calls, providerCall{method: method, cfg: cfg, req: req, hasDeadline: hasDeadline})
	p.mu.Unlock()
}

func (p *testProvider) seenCalls() []providerCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.calls)
}

func (p *testProvider) methods() []string {
	var out []string
	for _, c := range p.seenCalls() {
		out = append(out, c.method)
	}
	return out
}

// key lê a chave salva do provedor; vazia quando ele não aceita chave ou não
// há nenhuma.
func (p *testProvider) key(ctx context.Context) string {
	if p.readKey == nil {
		return ""
	}
	k, _ := p.readKey(ctx)
	return k
}

// Credential diz de onde viria a credencial: a chave salva, com o final dela;
// sem chave, a falta, onde ela é obrigatória, ou que não é precisa.
func (p *testProvider) Credential(ctx context.Context, cfg ai.AIProviderSettings) ai.AICredential {
	p.record(ctx, "Credential", cfg, llm.GenerateRequest{})
	if k := p.key(ctx); k != "" {
		return ai.AICredential{Source: ai.AICredentialSaved, Hint: ai.AIKeyHint(k)}
	}
	if ai.AIProviderKeyRequired(p.id) {
		return ai.AICredential{Source: ai.AICredentialNone, Detail: "sem chave"}
	}
	return ai.AICredential{Source: ai.AICredentialNotNeeded}
}

// Endpoint diz para onde a chamada iria: nos locais, o endereço da
// configuração, nesta máquina; nos de nuvem, um endereço de mentira na
// internet.
func (p *testProvider) Endpoint(cfg ai.AIProviderSettings) llm.Endpoint {
	p.record(context.Background(), "Endpoint", cfg, llm.GenerateRequest{})
	if ai.AIProviderIsLocal(p.id) {
		return llm.Endpoint{URL: cfg.BaseURL, Destination: ai.AIDestinationThisMachine}
	}
	return llm.Endpoint{URL: p.id + ".example", Destination: ai.AIDestinationInternet}
}

func (p *testProvider) Models(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	p.record(ctx, "Models", cfg, llm.GenerateRequest{})
	return ai.AIModelList{Live: true, Models: []ai.AIModel{{ID: "vivo-" + p.id, Name: "Vivo"}}}
}

func (p *testProvider) KnownModels(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	p.record(ctx, "KnownModels", cfg, llm.GenerateRequest{})
	return ai.AIModelList{Models: ai.AIFallbackModelsFor(p.id)}
}

func (p *testProvider) Test(ctx context.Context, cfg ai.AIProviderSettings) error {
	p.record(ctx, "Test", cfg, llm.GenerateRequest{})
	return nil
}

func (p *testProvider) Window(ctx context.Context, cfg ai.AIProviderSettings) llm.Window {
	p.record(ctx, "Window", cfg, llm.GenerateRequest{})
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.window
}

// Generate roda o que o teste combinou em p.generate; sem combinação, dá dois
// sinais de progresso e devolve um rascunho de um mock só.
func (p *testProvider) Generate(ctx context.Context, cfg ai.AIProviderSettings, req llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error) {
	p.record(ctx, "Generate", cfg, req)
	p.mu.Lock()
	gen := p.generate
	p.mu.Unlock()
	if gen != nil {
		return gen(ctx, cfg, req, progress)
	}
	progress(llm.Progress{Stage: ai.MockGenerationSending})
	progress(llm.Progress{Stage: ai.MockGenerationWaiting})
	output := `{"mocks":[{"target":"T1","name":"Eco","code":"function handle(req, ctx) { return {status: 200}; }"}],"state":"","notes":"ok"}`
	return llm.GenerateResult{Text: output, Model: cfg.Model}, nil
}

// Secrets devolve o que o provedor tem de segredo: a chave salva e o segredo do
// ambiente, quando há.
func (p *testProvider) Secrets(ctx context.Context) []string {
	var out []string
	if k := p.key(ctx); k != "" {
		out = append(out, k)
	}
	if p.fromEnv != "" {
		out = append(out, p.fromEnv)
	}
	return out
}

// providersScenario é a API com o despachante de verdade e os quatro
// dublês.
type providersScenario struct {
	*harness
	server    *Server
	st        *sqlite.Repository
	providers map[string]*testProvider
}

// newProvidersScenario sobe a API com o despachante de verdade sobre os
// quatro dublês, com o gerente de mocks e mais nenhum colaborador.
func newProvidersScenario(t *testing.T) *providersScenario {
	t.Helper()
	return newProvidersScenarioWith(t, nil)
}

// newProvidersScenarioWith é o newProvidersScenario para o teste que
// muda algo da montagem: adjust recebe os colaboradores e os tempos como o
// cenário comum os entrega, e o que ele trocar é o que vai ao servidor. O
// servidor é montado uma vez, e por isso o que antes se ligava depois de o
// cenário existir — o gerente dos serviços, o prazo de escrita do fluxo da
// geração — entra por aqui.
func newProvidersScenarioWith(t *testing.T, adjust func(deps *Deps, tp *tempos)) *providersScenario {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := slog.New(slog.DiscardHandler)
	sec := Config{Token: "token-da-api-do-resqui-para-o-teste"}
	mocks := mockserver.NewManager("127.0.0.1", svcmock.NewProgramLoader(st).CollectionRoutes, log)
	t.Cleanup(mocks.Close)
	providers := map[string]*testProvider{}
	routerMap := map[string]llm.Provider{}
	for _, id := range ai.AIProviders() {
		p := &testProvider{id: id}
		if ai.AIProviderKeyAllowed(id) {
			p.readKey = func(ctx context.Context) (string, error) { return st.ReadAIProviderKey(ctx, id) }
		}
		providers[id], routerMap[id] = p, p
	}
	deps, tp := Deps{Repository: st, Mocks: mocks, AI: llm.NewRouter(routerMap)}, tempos{}
	if adjust != nil {
		adjust(&deps, &tp)
	}
	app := montar(sec, deps, log, tp)
	srv := httptest.NewServer(app.Handler())
	t.Cleanup(srv.Close)
	return &providersScenario{harness: &harness{t: t, srv: srv, token: sec.Token}, server: app, st: st, providers: providers}
}

// status lê GET /api/ai.
func (c *providersScenario) status() ai.AIStatus {
	c.t.Helper()
	var st ai.AIStatus
	if code := c.do(http.MethodGet, "/api/ai", nil, &st); code != http.StatusOK {
		c.t.Fatalf("GET /api/ai = %d", code)
	}
	return st
}

// request faz um pedido e devolve o status e o corpo cru.
func (c *providersScenario) request(method, path string, body any) (int, string) {
	c.t.Helper()
	code, raw := c.rawSyncRequest(method, path, body, map[string]string{middleware.TokenHeader: c.token})
	return code, string(raw)
}

// collection cria uma coleção com uma requisição e devolve os ids.
func (c *providersScenario) collection(description string) (col, req string) {
	c.t.Helper()
	col = c.mustCreate("/api/collections", map[string]any{"name": "Loja", "description": description})
	req = c.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "Eco", "method": "POST", "url": "/eco"})
	return col, req
}

// GET /api/ai: os campos de antes descrevem o ativo, e providers traz sempre
// os quatro, na ordem, sem chamar provedor nenhum além de perguntar a
// credencial e o destino.
func TestAIStatusListsAllFourProviders(t *testing.T) {
	c := newProvidersScenario(t)
	st := c.status()
	if st.Provider != "anthropic" || st.Model != ai.DefaultAIModel || st.Effort != ai.DefaultAIEffort ||
		st.Credential.Source != ai.AICredentialNone || st.Endpoint != "anthropic.example" || st.Destination != ai.AIDestinationInternet ||
		!st.EffortSupported || st.Local || st.BaseURL != "" || st.TokenRemoved {
		t.Errorf("ativo = %+v", st)
	}
	ids := make([]string, len(st.Providers))
	for i, p := range st.Providers {
		ids[i] = p.ID
	}
	if !slices.Equal(ids, ai.AIProviders()) {
		t.Fatalf("providers = %v", ids)
	}
	want := map[string]ai.AIProviderStatus{
		"anthropic": {ID: "anthropic", Model: "claude-opus-5-5", Effort: "medium", Endpoint: "anthropic.example", Destination: "internet",
			EffortSupported: true, KeyAllowed: true, KeyRequired: true, Credential: ai.AICredential{Source: "none", Detail: "sem chave"}},
		"openai": {ID: "openai", Model: "gpt-6.2-sol", Effort: "medium", Endpoint: "openai.example", Destination: "internet",
			EffortSupported: true, KeyAllowed: true, KeyRequired: true, Credential: ai.AICredential{Source: "none", Detail: "sem chave"}},
		"gemini": {ID: "gemini", Model: "gemini-4-neon", Effort: "medium", Endpoint: "gemini.example", Destination: "internet",
			EffortSupported: true, KeyAllowed: true, KeyRequired: true, Credential: ai.AICredential{Source: "none", Detail: "sem chave"}},
		"lmstudio": {ID: "lmstudio", BaseURL: "http://127.0.0.1:1234", Endpoint: "http://127.0.0.1:1234", Destination: "this-machine",
			Local: true, KeyAllowed: true, Credential: ai.AICredential{Source: "not-needed"}},
		"ollama": {ID: "ollama", BaseURL: "http://127.0.0.1:11434", Endpoint: "http://127.0.0.1:11434", Destination: "this-machine",
			Local: true, Credential: ai.AICredential{Source: "not-needed"}},
	}
	for _, p := range st.Providers {
		if p != want[p.ID] {
			t.Errorf("%s = %+v", p.ID, p)
		}
	}
	for id, p := range c.providers {
		for _, m := range p.methods() {
			if m != "Credential" && m != "Endpoint" {
				t.Errorf("GET /api/ai chamou %s.%s", id, m)
			}
		}
	}
	_, raw := c.request(http.MethodGet, "/api/ai", nil)
	for _, field := range []string{`"provider":"anthropic"`, `"providers":[`, `"effortSupported":true`, `"local":false`, `"keyAllowed":true`,
		`"keyRequired":false`, `"destination":"this-machine"`, `"baseURL":"http://127.0.0.1:11434"`, `"source":"not-needed"`} {
		if !strings.Contains(raw, field) {
			t.Errorf("o JSON não tem %s: %s", field, raw)
		}
	}
	if strings.Contains(raw, "tokenRemoved") {
		t.Errorf("tokenRemoved fora da troca de endereço: %s", raw)
	}
}

// PUT /api/ai: com provider, grava naquele e o torna o ativo; sem, vale para
// o ativo. Cada provedor guarda o seu; as recusas não mexem em nada.
func TestAISwitchProviderKeepsEachSettings(t *testing.T) {
	c := newProvidersScenario(t)
	var st ai.AIStatus
	if code := c.do(http.MethodPut, "/api/ai", map[string]any{"model": "claude-sonnet-5-5", "effort": "high"}, &st); code != http.StatusOK || st.Model != "claude-sonnet-5-5" {
		t.Fatalf("PUT na Anthropic = %d %+v", code, st)
	}
	if code := c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "ollama"}, &st); code != http.StatusOK ||
		st.Provider != "ollama" || st.Model != "" || st.Effort != "" || !st.Local || st.EffortSupported ||
		st.Destination != ai.AIDestinationThisMachine || st.Endpoint != ai.DefaultOllamaBaseURL || st.Credential.Source != ai.AICredentialNotNeeded {
		t.Fatalf("trocar para o Ollama = %d %+v", code, st)
	}
	// Sem provider: vale para o ativo (o Ollama).
	if code := c.do(http.MethodPut, "/api/ai", map[string]any{"model": "qwen3:0.6b", "baseURL": "http://localhost:11500/"}, &st); code != http.StatusOK ||
		st.Model != "qwen3:0.6b" || st.BaseURL != "http://localhost:11500" || st.Endpoint != "http://localhost:11500" {
		t.Fatalf("modelo do Ollama = %d %+v", code, st)
	}
	if code := c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "openai", "model": "gpt-6.3-astra", "effort": "low"}, &st); code != http.StatusOK ||
		st.Provider != "openai" || st.Model != "gpt-6.3-astra" || st.Effort != "low" {
		t.Fatalf("OpenAI = %d %+v", code, st)
	}
	rejections := []map[string]any{
		{"provider": "lmstudio", "effort": "high"},
		{"provider": "openai", "baseURL": "http://127.0.0.1:1234"},
		{"provider": "ollama", "baseURL": "http://192.168.0.10:11434"},
		{"provider": "ollama", "baseURL": "http://usuario:SEGREDO-inventado@127.0.0.1:11434"},
		{"provider": "lmstudio", "model": "../fora"},
		{"provider": "anthropic", "effort": "max"},
		{"provider": "anthropic", "model": "qwen3:0.6b"},
		{"provider": "mistral"},
		{"provider": ""},
		{"effort": "max"}, // o ativo é a OpenAI
		{"provedor": "ollama"},
	}
	for _, body := range rejections {
		if code, raw := c.request(http.MethodPut, "/api/ai", body); code != http.StatusBadRequest || strings.Contains(raw, "SEGREDO") {
			t.Errorf("%v = %d %s", body, code, raw)
		}
	}
	st = c.status()
	if st.Provider != "openai" {
		t.Errorf("uma recusa trocou o ativo: %s", st.Provider)
	}
	want := map[string][3]string{
		"anthropic": {"claude-sonnet-5-5", "high", ""},
		"openai":    {"gpt-6.3-astra", "low", ""},
		"gemini":    {"gemini-4-neon", "medium", ""},
		"lmstudio":  {"", "", ai.DefaultLMStudioBaseURL},
		"ollama":    {"qwen3:0.6b", "", "http://localhost:11500"},
	}
	for _, p := range st.Providers {
		if got := [3]string{p.Model, p.Effort, p.BaseURL}; got != want[p.ID] {
			t.Errorf("%s = %v, quer %v", p.ID, got, want[p.ID])
		}
	}
	// Um binário de antes desta rodada continua lendo a Anthropic onde ela
	// sempre esteve.
	if a, _ := c.st.GetAISettings(t.Context()); a != (ai.AISettings{Model: "claude-sonnet-5-5", Effort: "high"}) {
		t.Errorf("ai_settings = %+v", a)
	}
}

// PUT /api/ai/key: sem provider é a Anthropic, nunca "o ativo"; cada chave é
// de um provedor; o Ollama não tem chave; DELETE ?provider= apaga só aquela.
func TestAIKeyAppliesToRequestedProvider(t *testing.T) {
	c := newProvidersScenario(t)
	const (
		anthropicKey = "sk-ant-api03-INVENTADA-para-provedores-0001"
		openAIKey    = "sk-proj-INVENTADA-para-provedores-0002"
	)
	// O ativo é o Ollama; a chave sem provider vai para a Anthropic assim
	// mesmo.
	c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "ollama"}, nil)
	var st ai.AIStatus
	if code := c.do(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": anthropicKey}, &st); code != http.StatusOK ||
		st.Providers[0].Credential.Source != ai.AICredentialSaved || st.Providers[1].Credential.Source != ai.AICredentialNone {
		t.Fatalf("chave sem provider = %d %+v", code, st.Providers)
	}
	if code := c.do(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": openAIKey, "provider": "openai"}, &st); code != http.StatusOK ||
		st.Providers[1].Credential.Source != ai.AICredentialSaved || st.Providers[1].Credential.Hint != "…0002" {
		t.Fatalf("chave da OpenAI = %d %+v", code, st.Providers[1])
	}
	for _, body := range []map[string]any{
		{"apiKey": "qualquer-INVENTADA-0003", "provider": "ollama"},
		{"apiKey": "qualquer-INVENTADA-0004", "provider": "mistral"},
		{"apiKey": "com espaço INVENTADA", "provider": "openai"},
	} {
		if code, raw := c.request(http.MethodPut, "/api/ai/key", body); code != http.StatusBadRequest || strings.Contains(raw, "INVENTADA") {
			t.Errorf("%v = %d %s", body["provider"], code, raw)
		}
	}
	for _, q := range []string{"?provider=ollama", "?provider=mistral"} {
		if code, raw := c.request(http.MethodDelete, "/api/ai/key"+q, nil); code != http.StatusBadRequest {
			t.Errorf("DELETE %s = %d %s", q, code, raw)
		}
	}
	if code := c.do(http.MethodDelete, "/api/ai/key?provider=openai", nil, &st); code != http.StatusOK ||
		st.Providers[1].Credential.Source != ai.AICredentialNone || st.Providers[0].Credential.Source != ai.AICredentialSaved {
		t.Fatalf("DELETE da OpenAI = %d %+v", code, st.Providers)
	}
	if code := c.do(http.MethodDelete, "/api/ai/key", nil, &st); code != http.StatusOK || st.Providers[0].Credential.Source != ai.AICredentialNone {
		t.Fatalf("DELETE sem provider = %d %+v", code, st.Providers[0])
	}
	for _, k := range []string{anthropicKey, openAIKey} {
		for _, id := range []string{"anthropic", "openai"} {
			if got, _ := c.st.ReadAIProviderKey(t.Context(), id); got == k {
				t.Errorf("a chave de %s ficou salva", id)
			}
		}
	}
}

// Trocar o endereço do LM Studio apaga o token salvo e sinaliza tokenRemoved.
func TestAIChangingLMStudioBaseURLDeletesToken(t *testing.T) {
	c := newProvidersScenario(t)
	var st ai.AIStatus
	c.do(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": "token-INVENTADO-lmstudio-0005", "provider": "lmstudio"}, &st)
	if st.Providers[3].Credential.Source != ai.AICredentialSaved {
		t.Fatalf("token do LM Studio = %+v", st.Providers[3])
	}
	// O mesmo endereço não é troca.
	if code := c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "lmstudio", "baseURL": "http://127.0.0.1:1234", "model": "google/gemma-4-e2b"}, &st); code != http.StatusOK ||
		st.TokenRemoved || st.Credential.Source != ai.AICredentialSaved {
		t.Fatalf("mesmo endereço = %d %+v", code, st)
	}
	code, raw := c.request(http.MethodPut, "/api/ai", map[string]any{"baseURL": "http://127.0.0.1:1299"})
	_ = json.Unmarshal([]byte(raw), &st)
	if code != http.StatusOK || !st.TokenRemoved || !strings.Contains(raw, `"tokenRemoved":true`) ||
		st.Credential.Source != ai.AICredentialNotNeeded || st.Endpoint != "http://127.0.0.1:1299" {
		t.Fatalf("troca de endereço = %d %s", code, raw)
	}
	if got, _ := c.st.ReadAIProviderKey(t.Context(), "lmstudio"); got != "" {
		t.Error("o token seguiu para o endereço novo")
	}
	if st := c.status(); st.TokenRemoved {
		t.Error("tokenRemoved ficou no GET seguinte")
	}
}

// GET /api/ai/models e POST /api/ai/test vão ao provedor de ?provider= (sem
// ele, o ativo), com a configuração dele; a lista diz de quem é.
func TestAIModelsAndTestUseRequestedProvider(t *testing.T) {
	c := newProvidersScenario(t)
	c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "ollama", "model": "qwen3:0.6b"}, nil)
	var list ai.AIModelList
	if code := c.do(http.MethodGet, "/api/ai/models?provider=lmstudio", nil, &list); code != http.StatusOK || list.Provider != "lmstudio" || list.Live {
		t.Errorf("lista guardada do LM Studio = %d %+v", code, list)
	}
	if code := c.do(http.MethodGet, "/api/ai/models?live=1", nil, &list); code != http.StatusOK || list.Provider != "ollama" || !list.Live || list.Models[0].ID != "vivo-ollama" {
		t.Errorf("lista viva do ativo = %d %+v", code, list)
	}
	if code := c.do(http.MethodGet, "/api/ai/models?provider=openai", nil, &list); code != http.StatusOK || list.Provider != "openai" ||
		len(list.Models) != len(ai.AIFallbackModelsFor("openai")) {
		t.Errorf("lista fixa da OpenAI = %d %+v", code, list)
	}
	if code, raw := c.request(http.MethodPost, "/api/ai/test?provider=lmstudio", nil); code != http.StatusOK || raw != `{"ok":true}`+"\n" {
		t.Errorf("teste do LM Studio = %d %q", code, raw)
	}
	for _, path := range []string{"/api/ai/models?provider=mistral", "/api/ai/test?provider=mistral"} {
		method := http.MethodGet
		if strings.Contains(path, "test") {
			method = http.MethodPost
		}
		if code, raw := c.request(method, path, nil); code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", path, code, raw)
		}
	}
	var lm, ol []string
	for _, ch := range c.providers["lmstudio"].seenCalls() {
		if ch.method == "KnownModels" || ch.method == "Test" {
			lm = append(lm, ch.method)
			if ch.cfg != ai.DefaultAIProviderSettings("lmstudio") {
				t.Errorf("LM Studio recebeu %+v", ch.cfg)
			}
		}
	}
	for _, ch := range c.providers["ollama"].seenCalls() {
		if ch.method == "Models" {
			ol = append(ol, ch.method)
			if ch.cfg.Model != "qwen3:0.6b" {
				t.Errorf("Ollama recebeu %+v", ch.cfg)
			}
		}
	}
	if !slices.Equal(lm, []string{"KnownModels", "Test"}) || !slices.Equal(ol, []string{"Models"}) {
		t.Errorf("chamadas: LM Studio %v, Ollama %v", lm, ol)
	}
	for _, m := range c.providers["openai"].methods() {
		if m != "Credential" && m != "Endpoint" && m != "KnownModels" {
			t.Errorf("a lista guardada da OpenAI chamou %s", m)
		}
	}
}

// A prévia diz o provedor, o modelo, o destino, os tokens estimados, a janela
// e se cabe; nos locais, avisa quando não cabe com folga. A janela de um
// local é pedida com prazo; a de um de nuvem não gera aviso.
func TestAIPreviewReportsDestinationAndWindow(t *testing.T) {
	c := newProvidersScenario(t)
	col, req := c.collection("loja de teste")
	path := "/api/collections/" + col + "/mocks/generate/preview"
	body := map[string]any{"prompt": "CRUD", "requestIds": []string{req}}
	preview := func(window llm.Window) ai.MockGenerationPreview {
		t.Helper()
		for _, p := range c.providers {
			p.mu.Lock()
			p.window = window
			p.mu.Unlock()
		}
		var p ai.MockGenerationPreview
		if code := c.do(http.MethodPost, path, body, &p); code != http.StatusOK {
			t.Fatalf("prévia = %d", code)
		}
		return p
	}
	// Na Anthropic (ativo), sem janela: desconhecida, sem aviso.
	p := preview(llm.Window{})
	if p.Provider != "anthropic" || p.Model != ai.DefaultAIModel || p.Endpoint != "anthropic.example" || p.Destination != "internet" ||
		p.EstimatedTokens <= 0 || p.ContextWindow != 0 || p.Fit != ai.MockGenerationFitUnknown || hasWindowWarning(p.Warnings) {
		t.Errorf("prévia da Anthropic = %+v", withoutContext(p))
	}
	// O conselho muda com o provedor: carregar com janela maior só existe no
	// LM Studio; no Ollama quem abre a janela é o Resqui (num_ctx), e uma
	// janela desconhecida ali não é "modelo não carregado".
	cases := []struct {
		provider, model string
		window          llm.Window
		fit             string
		warning, never  string
	}{
		{"ollama", "qwen3:0.6b", llm.Window{ContextTokens: 262144}, ai.MockGenerationFitOK, "", ""},
		{"ollama", "qwen3:0.6b", llm.Window{ContextTokens: 8192}, ai.MockGenerationFitTight, "podem passar da janela do modelo (8192 tokens): se a resposta vier cortada, escolha menos alvos ou use um modelo com janela maior", "carregue"},
		{"ollama", "qwen3:0.6b", llm.Window{ContextTokens: 2000}, ai.MockGenerationFitTooBig, "não cabe na janela do modelo (2000 tokens)", "carregue"},
		{"ollama", "qwen3:0.6b", llm.Window{}, ai.MockGenerationFitUnknown, "não foi possível saber a janela de contexto do modelo", "carregue"},
		{"lmstudio", "google/gemma-4-e2b", llm.Window{ContextTokens: 8192}, ai.MockGenerationFitTight, "podem passar da janela do modelo (8192 tokens): se a resposta vier cortada, escolha menos alvos ou carregue o modelo com uma janela maior", ""},
		{"lmstudio", "google/gemma-4-e2b", llm.Window{}, ai.MockGenerationFitUnknown, "não é conhecida (o modelo pode não estar carregado)", ""},
	}
	for _, cs := range cases {
		c.do(http.MethodPut, "/api/ai", map[string]any{"provider": cs.provider, "model": cs.model}, nil)
		p := preview(cs.window)
		if p.Provider != cs.provider || p.Model != cs.model || p.Endpoint != ai.DefaultAIBaseURL(cs.provider) || p.Destination != "this-machine" ||
			p.ContextWindow != cs.window.ContextTokens || p.Fit != cs.fit {
			t.Errorf("%s %+v: prévia = %+v", cs.provider, cs.window, withoutContext(p))
		}
		found := slices.ContainsFunc(p.Warnings, func(a string) bool { return cs.warning != "" && strings.Contains(a, cs.warning) })
		if (cs.warning != "") != found || (cs.warning == "" && hasWindowWarning(p.Warnings)) {
			t.Errorf("%s %+v: avisos = %q", cs.provider, cs.window, p.Warnings)
		}
		if cs.never != "" && strings.Contains(strings.Join(p.Warnings, " "), cs.never) {
			t.Errorf("%s %+v: o aviso traz %q: %q", cs.provider, cs.window, cs.never, p.Warnings)
		}
		if cs.warning != "" && !strings.Contains(strings.Join(p.Warnings, " "), fmt.Sprintf("≈%d tokens", p.EstimatedTokens)) && cs.fit != ai.MockGenerationFitUnknown {
			t.Errorf("o aviso não traz a estimativa: %q", p.Warnings)
		}
	}
	// O aviso sai no idioma do pedido (o LM Studio está ativo, sem janela).
	code, raw := c.rawSyncRequest(http.MethodPost, path, body, map[string]string{middleware.TokenHeader: c.token, "Accept-Language": "en"})
	if code != http.StatusOK || !strings.Contains(string(raw), "the model's context window is unknown") {
		t.Errorf("prévia em inglês = %d %.300s", code, raw)
	}
	c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "ollama"}, nil)
	code, raw = c.rawSyncRequest(http.MethodPost, path, body, map[string]string{middleware.TokenHeader: c.token, "Accept-Language": "es"})
	if code != http.StatusOK || !strings.Contains(string(raw), "no se pudo saber la ventana de contexto del modelo") {
		t.Errorf("prévia em espanhol = %d %.300s", code, raw)
	}
	// Sem modelo escolhido não há aviso de janela: o diálogo já mostra a
	// faixa de "nenhum modelo" e deixa o Gerar desligado.
	c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "lmstudio", "model": ""}, nil)
	if p := preview(llm.Window{}); p.Fit != ai.MockGenerationFitUnknown || hasWindowWarning(p.Warnings) {
		t.Errorf("sem modelo: prévia = %+v", withoutContext(p))
	}
	// A janela do local foi pedida com prazo; ninguém gerou, listou nem
	// testou.
	for id, prov := range c.providers {
		for _, ch := range prov.seenCalls() {
			switch ch.method {
			case "Window":
				if id == "ollama" && !ch.hasDeadline {
					t.Error("a janela do Ollama foi pedida sem prazo")
				}
			case "Generate", "Models", "Test":
				t.Errorf("a prévia chamou %s.%s", id, ch.method)
			}
		}
	}
}

// hasWindowWarning diz se algum aviso da prévia fala da janela do modelo (os
// outros são do contexto, como o da requisição sem exemplo).
func hasWindowWarning(warnings []string) bool {
	return slices.ContainsFunc(warnings, func(a string) bool { return strings.Contains(a, "janela") })
}

// withoutContext é a prévia sem o texto do contexto, para a mensagem de erro do
// teste caber na tela.
func withoutContext(p ai.MockGenerationPreview) ai.MockGenerationPreview {
	p.Context = fmt.Sprintf("(%d bytes)", len(p.Context))
	return p
}

// 409 changed: o provedor ou o modelo que a tela mostrou não é mais o da
// configuração — na prévia e na geração —, e nada vai a provedor nenhum.
func TestAIGenerationRejectsChangedConfiguration(t *testing.T) {
	c := newProvidersScenario(t)
	col, req := c.collection("")
	c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "ollama", "model": "qwen3:0.6b"}, nil)
	for _, route := range []string{"/generate/preview", "/generate"} {
		for _, expected := range []map[string]any{
			{"provider": "openai"},
			{"provider": "ollama", "model": "qwen3:8b"},
			{"model": "outro"},
		} {
			body := map[string]any{"prompt": "CRUD", "requestIds": []string{req}}
			maps.Copy(body, expected)
			code, raw := c.rawSyncRequest(http.MethodPost, "/api/collections/"+col+"/mocks"+route, body, map[string]string{middleware.TokenHeader: c.token, "Accept-Language": "es"})
			if code != http.StatusConflict || !strings.Contains(string(raw), `"kind":"changed"`) || !strings.Contains(string(raw), "cambió desde que esta ventana") {
				t.Errorf("%s %v = %d %s", route, expected, code, raw)
			}
		}
		// A expectativa certa passa.
		body := map[string]any{"prompt": "CRUD", "requestIds": []string{req}, "provider": "ollama", "model": "qwen3:0.6b"}
		if code, raw := c.request(http.MethodPost, "/api/collections/"+col+"/mocks"+route, body); code != http.StatusOK {
			t.Errorf("%s com a expectativa certa = %d %.300s", route, code, raw)
		}
	}
	for id, p := range c.providers {
		if n := strings.Count(strings.Join(p.methods(), ","), "Generate"); (id == "ollama") != (n == 1) {
			t.Errorf("%s gerou %d vezes", id, n)
		}
	}
}

// A geração vai ao provedor ativo, com o modelo dele posto pelo despachante,
// MaxTokens 0 (o padrão do provedor) e o esquema na ordem; a etapa waiting
// chega à tela; num provedor local, o resultado avisa para conferir.
func TestAIGenerationRoutesToActiveProvider(t *testing.T) {
	c := newProvidersScenario(t)
	col, req := c.collection("")
	c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "lmstudio", "model": "google/gemma-4-e2b@4bit"}, nil)
	code, raw := c.request(http.MethodPost, "/api/collections/"+col+"/mocks/generate",
		map[string]any{"prompt": "CRUD", "requestIds": []string{req}, "provider": "lmstudio", "model": "google/gemma-4-e2b@4bit"})
	events := readSSEStream(t, raw)
	if code != http.StatusOK || len(events) < 2 || events[len(events)-1].name != ai.MockGenerationEventResult {
		t.Fatalf("geração = %d %s", code, raw)
	}
	if !strings.Contains(raw, `"stage":"sending"`) {
		t.Errorf("sem a etapa sending: %s", raw)
	}
	var res ai.MockGenerationResult
	if err := json.Unmarshal([]byte(events[len(events)-1].data), &res); err != nil {
		t.Fatal(err)
	}
	if res.Model != "google/gemma-4-e2b@4bit" || len(res.Mocks) != 1 || !slices.Contains(res.Warnings, "modelo local: confira e teste cada mock") {
		t.Errorf("resultado = %+v", res)
	}
	var generated []providerCall
	for id, p := range c.providers {
		for _, ch := range p.seenCalls() {
			if ch.method == "Generate" {
				if id != "lmstudio" {
					t.Errorf("%s gerou", id)
				}
				generated = append(generated, ch)
			}
		}
	}
	if len(generated) != 1 {
		t.Fatalf("gerações = %d", len(generated))
	}
	g := generated[0]
	if g.req.Model != "google/gemma-4-e2b@4bit" || g.req.Effort != "" || g.req.MaxTokens != 0 || g.cfg.BaseURL != ai.DefaultLMStudioBaseURL ||
		g.req.System == "" || !strings.Contains(g.req.Context, "collection_context") || !strings.Contains(g.req.Prompt, "CRUD") {
		t.Errorf("pedido = %+v, cfg = %+v", g.req.Model, g.cfg)
	}
	schema := string(g.req.Schema)
	if !json.Valid(g.req.Schema) || strings.Index(schema, `"target"`) > strings.Index(schema, `"code"`) || !strings.Contains(schema, `"enum":["T1"]`) {
		t.Errorf("esquema = %s", schema)
	}

	// Na Anthropic (nuvem) não há o aviso do modelo local.
	c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "anthropic"}, nil)
	c.do(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": "sk-ant-api03-INVENTADA-geracao-0006"}, nil)
	_, raw = c.request(http.MethodPost, "/api/collections/"+col+"/mocks/generate", map[string]any{"prompt": "CRUD", "requestIds": []string{req}})
	if strings.Contains(raw, "modelo local") || !strings.Contains(raw, `"stage":"waiting"`) {
		t.Errorf("geração na Anthropic = %.500s", raw)
	}
}

// Os erros de antes de o fluxo abrir são JSON comum: context é 422; sem
// modelo num local é o tipo model, sem chamar o provedor.
func TestAIGenerationProviderErrors(t *testing.T) {
	c := newProvidersScenario(t)
	col, req := c.collection("")
	path := "/api/collections/" + col + "/mocks/generate"
	payload := map[string]any{"prompt": "CRUD", "requestIds": []string{req}}

	c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "ollama"}, nil)
	code, raw := c.request(http.MethodPost, path, payload)
	if code != http.StatusBadGateway || !strings.Contains(raw, `"kind":"model"`) || !strings.Contains(raw, "escolha um na aba IA") {
		t.Errorf("sem modelo = %d %s", code, raw)
	}
	if slices.Contains(c.providers["ollama"].methods(), "Generate") {
		t.Error("o Ollama foi chamado sem modelo")
	}

	c.do(http.MethodPut, "/api/ai", map[string]any{"model": "qwen3:0.6b"}, nil)
	p := c.providers["ollama"]
	p.mu.Lock()
	p.generate = func(context.Context, ai.AIProviderSettings, llm.GenerateRequest, func(llm.Progress)) (llm.GenerateResult, error) {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorContext, Err: svcai.ErrUnavailable}
	}
	p.mu.Unlock()
	code, raw = c.request(http.MethodPost, path, payload)
	if code != http.StatusUnprocessableEntity || !strings.Contains(raw, `"kind":"context"`) {
		t.Errorf("contexto = %d %s", code, raw)
	}
	// Depois de o fluxo abrir, o mesmo erro vem no evento.
	p.mu.Lock()
	p.generate = func(_ context.Context, _ ai.AIProviderSettings, _ llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error) {
		progress(llm.Progress{Stage: ai.MockGenerationWaiting})
		time.Sleep(10 * time.Millisecond)
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorContext, Err: svcai.ErrUnavailable}
	}
	p.mu.Unlock()
	code, raw = c.request(http.MethodPost, path, payload)
	events := readSSEStream(t, raw)
	if code != http.StatusOK || len(events) < 2 || events[0].data != `{"stage":"waiting","chars":0}` ||
		events[len(events)-1].name != ai.MockGenerationEventError || !strings.Contains(events[len(events)-1].data, `"kind":"context"`) {
		t.Errorf("contexto no fluxo = %d %s", code, raw)
	}
	if code := handler.StatusFor(svcai.ErrorKind(ai.AIErrorChanged)); code != http.StatusConflict {
		t.Errorf("changed = %d", code)
	}
}

// As chaves salvas de todos os provedores, e os segredos do ambiente que
// eles leem, colados num texto da coleção, não vão no contexto — com
// qualquer provedor ativo.
func TestAIContextRedactsAllProviderKeys(t *testing.T) {
	c := newProvidersScenario(t)
	keys := map[string]string{
		"anthropic": "sk-ant-api03-INVENTADA-contexto-0007",
		"openai":    "sk-proj-INVENTADA-contexto-0008",
		"lmstudio":  "token-INVENTADO-contexto-0009",
	}
	for p, k := range keys {
		c.do(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": k, "provider": p}, nil)
	}
	const fromEnv = "chave-do-ambiente-OPENAI-INVENTADA-0010"
	c.providers["openai"].fromEnv = fromEnv
	all := []string{keys["anthropic"], keys["openai"], keys["lmstudio"], fromEnv}
	col, req := c.collection("chaves: " + strings.Join(all, " e "))
	c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "ollama", "model": "qwen3:0.6b"}, nil)
	var p ai.MockGenerationPreview
	if code := c.do(http.MethodPost, "/api/collections/"+col+"/mocks/generate/preview",
		map[string]any{"prompt": "eco", "requestIds": []string{req}}, &p); code != http.StatusOK || !strings.Contains(p.Context, "chaves:") {
		t.Fatalf("prévia = %d %+v", code, withoutContext(p))
	}
	for _, secret := range all {
		if strings.Contains(p.Context, secret) {
			t.Errorf("a prévia leva %q", secret)
		}
	}
}

// Toda rota da AI recusa o cliente MCP também com os parâmetros e os campos
// novos.
func TestAIRoutesWithProviderRejectMCPClient(t *testing.T) {
	c := newProvidersScenario(t)
	col, req := c.collection("")
	payload := map[string]any{"prompt": "CRUD", "requestIds": []string{req}, "provider": "anthropic"}
	routes := []struct {
		method, path string
		body         any
	}{
		{http.MethodPut, "/api/ai", map[string]any{"provider": "ollama", "baseURL": "http://127.0.0.1:11434"}},
		{http.MethodPut, "/api/ai/key", map[string]any{"apiKey": "x-INVENTADA-0011", "provider": "openai"}},
		{http.MethodDelete, "/api/ai/key?provider=lmstudio", nil},
		{http.MethodGet, "/api/ai/models?provider=ollama&live=1", nil},
		{http.MethodPost, "/api/ai/test?provider=lmstudio", nil},
		{http.MethodPost, "/api/collections/" + col + "/mocks/generate/preview", payload},
		{http.MethodPost, "/api/collections/" + col + "/mocks/generate", payload},
	}
	for _, r := range routes {
		code, raw := c.rawSyncRequest(r.method, r.path, r.body, map[string]string{middleware.TokenHeader: c.token, handler.ClientHeader: handler.ClientMCP})
		if code != http.StatusForbidden {
			t.Errorf("%s %s = %d %s", r.method, r.path, code, raw)
		}
	}
	for id, p := range c.providers {
		if n := len(p.seenCalls()); n != 0 {
			t.Errorf("o cliente MCP chegou a %s (%v)", id, p.methods())
		}
	}
	if st, _ := c.st.GetActiveAIProvider(t.Context()); st != "anthropic" {
		t.Errorf("o cliente MCP trocou o provedor: %s", st)
	}
}
