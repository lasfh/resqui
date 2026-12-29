package claude

import (
	"context"
	"encoding/json"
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
)

// Testes de regressão desviados para httptest; nenhum sai da máquina.

type recordedRequest struct {
	method, host, path string
	header             http.Header
	body               string
}

// recorderTransport anota cada pedido (host de destino, caminho, headers e corpo) e o
// desvia para o servidor falso.
type recorderTransport struct {
	target   string
	mu       sync.Mutex
	requests []recordedRequest
}

func (a *recorderTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	a.mu.Lock()
	a.requests = append(a.requests, recordedRequest{method: r.Method, host: r.URL.Host, path: r.URL.Path, header: r.Header.Clone(), body: string(body)})
	a.mu.Unlock()
	r2 := r.Clone(r.Context())
	r2.Body = io.NopCloser(strings.NewReader(string(body)))
	r2.ContentLength = int64(len(body))
	r2.URL.Scheme, r2.URL.Host = "http", strings.TrimPrefix(a.target, "http://")
	return http.DefaultTransport.RoundTrip(r2)
}

// at devolve os pedidos anotados ao caminho dado.
func (a *recorderTransport) at(path string) []recordedRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []recordedRequest
	for _, p := range a.requests {
		if p.path == path {
			out = append(out, p)
		}
	}
	return out
}

// writeExpiredProfile escreve um perfil user_oauth com client_id, o token de acesso
// vencido e um refresh token: a próxima chamada renova. extra entra no JSON
// do configs/default.json (base_url, workspace_id…).
func writeExpiredProfile(t *testing.T, dir, extra string) {
	t.Helper()
	for _, sub := range []string{"configs", "credentials"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cfg := `{"version":"1.0","authentication":{"type":"user_oauth","client_id":"cliente-inventado"}` + extra + `}`
	if err := os.WriteFile(filepath.Join(dir, "configs", "default.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	cred := fmt.Sprintf(`{"version":"1.0","type":"oauth_token","access_token":"acesso-vencido","refresh_token":"REFRESH-INVENTADO","expires_at":%d}`,
		time.Now().Add(-time.Hour).Unix())
	if err := os.WriteFile(filepath.Join(dir, "credentials", "default.json"), []byte(cred), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeOAuthServer é a Anthropic falsa com a renovação do token: o
// /v1/oauth/token demora delay e devolve um token novo; /v1/models devolve um
// modelo que serve.
func fakeOAuthServer(t *testing.T, delay time.Duration) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/oauth/token":
			time.Sleep(delay)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"access_token":"acesso-novo","refresh_token":"REFRESH-NOVO","expires_in":3600,"token_type":"Bearer"}`)
		case "/v1/models":
			modelListHandler(modelJSON("claude-opus-5-5", true, true, true))(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A renovação do token do perfil vai sempre à produção, ignorando base_url do
// perfil e variáveis ANTHROPIC_BASE_URL/ANTHROPIC_WORKSPACE_ID do ambiente.
func TestProfileRefreshOnlyUsesProduction(t *testing.T) {
	cases := []struct {
		name, extra string
		env         map[string]string
		workspace   string
	}{
		{"base no perfil", `,"base_url":"https://base-do-perfil.invalid"`, nil, ""},
		{"base no ambiente", "", map[string]string{"ANTHROPIC_BASE_URL": "https://gateway-do-ambiente.invalid"}, ""},
		{"workspace no ambiente", "", map[string]string{"ANTHROPIC_WORKSPACE_ID": "wrkspc_do_ambiente", "ANTHROPIC_ORGANIZATION_ID": "org-do-ambiente"}, ""},
		{"workspace no arquivo", `,"workspace_id":"wrkspc_do_arquivo"`, map[string]string{"ANTHROPIC_WORKSPACE_ID": "wrkspc_do_ambiente"}, "wrkspc_do_arquivo"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := clearEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			writeExpiredProfile(t, dir, tc.extra)
			a := &recorderTransport{target: fakeOAuthServer(t, 0).URL}
			c := New(Config{Getenv: mapEnv(map[string]string{"ANTHROPIC_CONFIG_DIR": dir}), HTTPClient: &http.Client{Transport: a},
				Log: slog.New(slog.DiscardHandler)})
			if err := c.Test(context.Background()); err != nil {
				t.Fatalf("Test: %v", err)
			}
			refreshes := a.at("/v1/oauth/token")
			if len(refreshes) != 1 || refreshes[0].host != "api.anthropic.com" {
				t.Fatalf("renovação = %+v (só vale api.anthropic.com)", refreshes)
			}
			if !strings.Contains(refreshes[0].body, "REFRESH-INVENTADO") {
				t.Errorf("corpo da renovação = %s", refreshes[0].body)
			}
			for _, p := range a.requests {
				if p.host != "api.anthropic.com" {
					t.Errorf("pedido a %s%s", p.host, p.path)
				}
				if got := p.header.Get("anthropic-workspace-id"); got != tc.workspace && p.path != "/v1/oauth/token" {
					t.Errorf("%s: anthropic-workspace-id = %q, quer %q", p.path, got, tc.workspace)
				}
			}
			models := a.at("/v1/models")
			if len(models) != 1 || models[0].header.Get("Authorization") != "Bearer acesso-novo" {
				t.Errorf("chamada depois da renovação = %+v", models)
			}
		})
	}
}

// Perfis de federação sem identity_token no arquivo são recusados.
func TestFederationProfileRequiresFileToken(t *testing.T) {
	dir := clearEnv(t)
	t.Setenv("ANTHROPIC_IDENTITY_TOKEN", "jwt-do-ambiente")
	for _, sub := range []string{"configs", "credentials"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cfg := `{"version":"1.0","organization_id":"org-1","authentication":{"type":"oidc_federation","federation_rule_id":"fdrl_1"}}`
	if err := os.WriteFile(filepath.Join(dir, "configs", "default.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &recorderTransport{target: fakeOAuthServer(t, 0).URL}
	c := New(Config{Getenv: mapEnv(map[string]string{"ANTHROPIC_CONFIG_DIR": dir}), HTTPClient: &http.Client{Transport: a},
		Log: slog.New(slog.DiscardHandler)})
	cred := c.Credential(context.Background())
	if cred.Source != ai.AICredentialNone || !strings.Contains(cred.Detail, `"default"`) {
		t.Errorf("credencial = %+v", cred)
	}
	if err := c.Test(context.Background()); KindOf(err) != ai.AIErrorNoCredential {
		t.Errorf("Test = %v", err)
	}
	if len(a.requests) != 0 {
		t.Errorf("pedidos = %+v", a.requests)
	}
}

// Chamadas simultâneas com token vencido renovam apenas uma vez (refresh token
// de uso único), e novo login em disco invalida a opção guardada.
func TestConcurrentRefreshRunsOnce(t *testing.T) {
	dir := clearEnv(t)
	writeExpiredProfile(t, dir, "")
	a := &recorderTransport{target: fakeOAuthServer(t, 300*time.Millisecond).URL}
	c := New(Config{Getenv: mapEnv(map[string]string{"ANTHROPIC_CONFIG_DIR": dir}), HTTPClient: &http.Client{Transport: a},
		Log: slog.New(slog.DiscardHandler)})
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Go(func() { errs[i] = c.Test(context.Background()) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("chamada %d: %v", i, err)
		}
	}
	if n := len(a.at("/v1/oauth/token")); n != 1 {
		t.Fatalf("%d renovações com o mesmo refresh token", n)
	}

	// A pessoa entra de novo (outro token, válido): a próxima chamada o usa,
	// e não o que ficou na memória da opção anterior.
	cred := fmt.Sprintf(`{"version":"1.0","type":"oauth_token","access_token":"acesso-do-novo-login","refresh_token":"REFRESH-2","expires_at":%d}`,
		time.Now().Add(time.Hour).Unix())
	if err := os.WriteFile(filepath.Join(dir, "credentials", "default.json"), []byte(cred), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.Test(context.Background()); err != nil {
		t.Fatal(err)
	}
	models := a.at("/v1/models")
	if got := models[len(models)-1].header.Get("Authorization"); got != "Bearer acesso-do-novo-login" {
		t.Errorf("depois do novo login, Authorization = %q", got)
	}
}

// Um 307 não é seguido nem leva corpo ou chave a outro destino.
func TestRedirectNotFollowed(t *testing.T) {
	clearEnv(t)
	var mu sync.Mutex
	var seenAtB []string
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenAtB = append(seenAtB, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer b.Close()
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Mesmo host, outra porta: o Go mandaria até o Authorization.
		http.Redirect(w, r, b.URL+r.URL.RequestURI(), http.StatusTemporaryRedirect)
	}))
	defer a.Close()
	for _, hc := range []*http.Client{nil, {Transport: http.DefaultTransport}} {
		log := &logBuffer{}
		c := New(Config{ReadKey: func(context.Context) (string, error) { return testKey, nil }, TestBaseURL: a.URL,
			Getenv: mapEnv(nil), HTTPClient: hc, Log: slog.New(slog.NewTextHandler(log, nil))})
		_, err := c.Generate(i18n.WithLocale(context.Background(), i18n.En), sampleGenRequest(), nil)
		if KindOf(err) != ai.AIErrorUpstream || err == nil || !strings.Contains(i18n.Localize(err, i18n.En), "redirect") {
			t.Errorf("geração redirecionada: %v", err)
		}
		if err := c.Test(context.Background()); err == nil {
			t.Error("teste redirecionado sem erro")
		}
		assertNoKey(t, "log", log.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seenAtB) != 0 {
		t.Errorf("o redirecionamento foi seguido: %v", seenAtB)
	}
}

// Lista viva filtrada vazia vira a lista fixa com motivo também via KnownModels.
func TestEmptyCachedListFallsBack(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.models = modelListHandler(modelJSON("claude-sem-esforco", true, true, false))
	c := New(Config{ReadKey: func(context.Context) (string, error) { return testKey, nil }, TestBaseURL: f.URL,
		Getenv: mapEnv(nil), Log: slog.New(slog.DiscardHandler)})
	for i := range 2 {
		l := c.Models(context.Background())
		if l.Live || len(l.Models) != len(ai.AIFallbackModels()) || !strings.Contains(l.Detail, "nenhum modelo") {
			t.Errorf("chamada %d: %+v", i+1, l)
		}
	}
	before := len(f.seen("/v1/models"))
	l := c.KnownModels(i18n.WithLocale(context.Background(), i18n.En))
	if l.Live || len(l.Models) != len(ai.AIFallbackModels()) || !strings.Contains(l.Detail, "listed no model") {
		t.Errorf("lista guardada vazia = %+v", l)
	}
	if n := len(f.seen("/v1/models")); n != before {
		t.Errorf("KnownModels chamou a Anthropic: %d pedidos, eram %d", n, before)
	}
}

// Se o fallback continuar o JSON parcial, usa-se a junção quando só ela é JSON válido.
func TestFallbackContinuingPartialOutput(t *testing.T) {
	cases := []struct {
		name, before, after, want string
	}{
		{"continua", sampleOutputJSON[:40], sampleOutputJSON[40:], sampleOutputJSON},
		{"recomeça", `{"mocks":[{"target":"T1","name":"parcial`, sampleOutputJSON, sampleOutputJSON},
		{"nenhum dos dois", `{"mocks":[`, `nem JSON`, `nem JSON`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			f := newFakeServer(t)
			evs := []sseEvent{startEvent("claude-opus-5-5")}
			evs = append(evs, textChunks(0, []string{tc.before})...)
			evs = append(evs,
				sseEvent{"content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"fallback","from":{"model":"claude-opus-5-5"},"to":{"model":"claude-opus-5"},"trigger":{"type":"refusal","category":"cyber"}}}`},
				sseEvent{"content_block_stop", `{"type":"content_block_stop","index":1}`},
			)
			evs = append(evs, textChunks(2, []string{tc.after})...)
			evs = append(evs, stopEvents("end_turn")...)
			f.message = sseStream(evs, 0)
			res, err := newTestClient(f, testKey, &logBuffer{}).Generate(context.Background(), sampleGenRequest(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if res.Text != tc.want {
				t.Errorf("texto = %q, quer %q", res.Text, tc.want)
			}
		})
	}
}

// Em conversas com Turns, o último bloco do usuário recebe o terceiro marcador de cache.
func TestCacheControlOnLastTurn(t *testing.T) {
	count := func(req GenerateRequest) (int, map[string]any) {
		b, err := json.Marshal(buildMessages(req))
		if err != nil {
			t.Fatal(err)
		}
		var msgs []struct {
			Content []map[string]any `json:"content"`
		}
		if err := json.Unmarshal(b, &msgs); err != nil {
			t.Fatal(err)
		}
		last := msgs[len(msgs)-1].Content
		return strings.Count(string(b), `"cache_control"`), last[len(last)-1]
	}
	req := sampleGenRequest()
	if n, _ := count(req); n != 1 {
		t.Errorf("sem turnos: %d marcadores nas mensagens (só o do contexto)", n)
	}
	req.Turns = []Turn{{Prompt: "primeiro", Output: sampleOutputJSON}}
	req.Prompt = "segundo"
	n, last := count(req)
	if n != 2 || last["text"] != "segundo" || last["cache_control"] == nil {
		t.Errorf("com turnos: %d marcadores, último bloco = %v", n, last)
	}

	// No corpo enviado: system + contexto + último turno = 3 (o teto é 4).
	clearEnv(t)
	f := newFakeServer(t)
	f.message = sseStream(goodResponse("claude-opus-5-5"), 0)
	if _, err := newTestClient(f, testKey, &logBuffer{}).Generate(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	seen := f.seen("/v1/messages")
	if c := strings.Count(seen[len(seen)-1].raw, `"cache_control"`); c != 3 {
		t.Errorf("%d marcadores de cache no pedido", c)
	}
}

func TestDefaultMaxTokens(t *testing.T) {
	if DefaultMaxTokens != 64000 {
		t.Fatalf("DefaultMaxTokens = %d", DefaultMaxTokens)
	}
	clearEnv(t)
	f := newFakeServer(t)
	f.message = sseStream(goodResponse("claude-opus-5-5"), 0)
	if _, err := newTestClient(f, testKey, &logBuffer{}).Generate(context.Background(), sampleGenRequest(), nil); err != nil {
		t.Fatal(err)
	}
	if got := f.seen("/v1/messages")[0].body["max_tokens"]; got != float64(64000) {
		t.Errorf("max_tokens = %v", got)
	}
}

func TestCredentialSecrets(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c := New(Config{ReadKey: func(context.Context) (string, error) { return testKey, nil }, TestBaseURL: f.URL,
		Getenv: mapEnv(map[string]string{"ANTHROPIC_API_KEY": "chave-do-ambiente-1", "ANTHROPIC_AUTH_TOKEN": "token-do-ambiente-1"}),
		Log:    slog.New(slog.DiscardHandler)})
	got := c.CredentialSecrets(context.Background())
	if strings.Join(got, ",") != testKey+",chave-do-ambiente-1,token-do-ambiente-1" {
		t.Errorf("segredos = %q", got)
	}
	log := &logBuffer{}
	none := New(Config{ReadKey: func(context.Context) (string, error) { return "", fmt.Errorf("banco fechado") },
		Getenv: mapEnv(nil), Log: slog.New(slog.NewTextHandler(log, nil))})
	if got := none.CredentialSecrets(context.Background()); len(got) != 0 {
		t.Errorf("sem credencial = %q", got)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) != 0 {
		t.Errorf("%d pedidos à Anthropic", len(f.requests))
	}
}
