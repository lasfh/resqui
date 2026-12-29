package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/dto"
	svcoauth2 "github.com/lasfh/resqui/internal/application/oauth2"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// fakeProvider é um servidor de autorização mínimo: autoriza na hora (sem
// tela), troca o code conferindo PKCE e redirect_uri, e atende o
// client_credentials. Conta os pedidos de token para os testes saberem se o
// guardado foi reaproveitado.
type fakeProvider struct {
	srv     *httptest.Server
	pedidos atomic.Int32

	mu        sync.Mutex
	challenge string
	redirect  string
}

const (
	tokenDoCliente  = "tok-cc-0123456789"
	tokenDoCodigo   = "tok-ac-0123456789"
	codigoEmitido   = "codigo-de-uso-unico"
	segredoDoClient = "segredo-do-cliente"
)

// newFakeProvider sobe o provedor de mentira: /authorize redireciona na hora para
// o redirect_uri com o code e o state, e /token atende o client_credentials e a
// troca do código, conferindo o code, o redirect_uri e o PKCE.
func newFakeProvider(t *testing.T) *fakeProvider {
	p := &fakeProvider{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		p.mu.Lock()
		p.challenge, p.redirect = q.Get("code_challenge"), q.Get("redirect_uri")
		p.mu.Unlock()
		target := q.Get("redirect_uri") + "?code=" + codigoEmitido + "&state=" + url.QueryEscape(q.Get("state"))
		http.Redirect(w, r, target, http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		p.pedidos.Add(1)
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		switch r.Form.Get("grant_type") {
		case "client_credentials":
			_, _ = io.WriteString(w, `{"access_token":"`+tokenDoCliente+`","token_type":"Bearer","expires_in":3600}`)
		case "authorization_code":
			p.mu.Lock()
			challenge, redirect := p.challenge, p.redirect
			p.mu.Unlock()
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if r.Form.Get("code") != codigoEmitido || r.Form.Get("redirect_uri") != redirect ||
				base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"`+tokenDoCodigo+`","refresh_token":"r1","token_type":"Bearer","expires_in":3600}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"unsupported_grant_type"}`)
		}
	})
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

// harnessOAuth sobe a API com token de acesso (a rota de retorno tem de
// funcionar sem ele) e devolve também o repositório.
func harnessOAuth(t *testing.T) (*harness, *sqlite.Repository) {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	sec := Config{Token: "token-da-api"}
	s := New(sec, Deps{Repository: st}, slog.New(slog.DiscardHandler))
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv, token: sec.Token}, st
}

// rawPost faz um POST autenticado e devolve status e corpo cru, para o teste
// conferir que o token não aparece em lugar nenhum da resposta.
func (h *harness) rawPost(path string, body any) (int, string) {
	h.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+path, strings.NewReader(string(b)))
	req.Header.Set(middleware.TokenHeader, h.token)
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

// authCliente é a auth OAuth 2.0 de client_credentials, com a URL de token numa
// variável.
func authCliente() map[string]any {
	return map[string]any{"type": "oauth2", "params": map[string]string{
		"grant_type": "client_credentials", "accessTokenUrl": "{{base}}/token",
		"clientId": "cliente", "clientSecret": segredoDoClient,
	}}
}

// O token obtido pela tela é o que a execução encontra: a mesma chave dos
// dois lados (variáveis resolvidas igual, coleção no prefixo), e nenhuma
// resposta traz o valor do token.
func TestOAuth2NonInteractiveFetchesAndRunReuses(t *testing.T) {
	prov := newFakeProvider(t)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Header.Get("Authorization"))
	}))
	defer target.Close()
	h, st := harnessOAuth(t)

	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo", "auth": authCliente()})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "dev",
		"variables": []map[string]any{{"key": "base", "value": prov.srv.URL, "enabled": true}}})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "method": "GET", "url": target.URL})
	body := map[string]any{"auth": authCliente(), "collectionId": col, "environmentId": env}

	var state dto.TokenState
	h.do(http.MethodPost, "/api/oauth2/token/status", body, &state)
	if state.Cached || state.Interactive || state.Grant != "client_credentials" ||
		!strings.HasSuffix(state.RedirectURI, "/oauth2/callback") || !strings.HasPrefix(state.RedirectURI, "http://127.0.0.1:") {
		t.Fatalf("status inicial = %+v", state)
	}

	code, raw := h.rawPost("/api/oauth2/token", body)
	if code != http.StatusOK || strings.Contains(raw, tokenDoCliente) || strings.Contains(raw, segredoDoClient) {
		t.Fatalf("POST token = %d %s", code, raw)
	}
	var acquired dto.AcquiredToken
	_ = json.Unmarshal([]byte(raw), &acquired)
	if acquired.Token == nil || acquired.Token.TokenType != "Bearer" || acquired.Token.ExpiresAt == nil {
		t.Fatalf("token = %+v", acquired)
	}
	code, raw = h.rawPost("/api/oauth2/token/status", body)
	if code != http.StatusOK || !strings.Contains(raw, `"cached":true`) || strings.Contains(raw, tokenDoCliente) {
		t.Errorf("status depois = %d %s", code, raw)
	}

	var resp execution.Response
	h.do(http.MethodPost, "/api/requests/"+req+"/run", map[string]any{"environmentId": env}, &resp)
	if resp.Body != "Bearer "+tokenDoCliente {
		t.Errorf("a execução levou %q (erro %q)", resp.Body, resp.Error)
	}
	if n := prov.pedidos.Load(); n != 1 {
		t.Errorf("pedidos de token = %d, quer 1: a execução deveria ter usado o guardado", n)
	}

	h.rawPost("/api/oauth2/token", map[string]any{"auth": body["auth"], "collectionId": col, "environmentId": env, "force": true})
	if n := prov.pedidos.Load(); n != 2 {
		t.Errorf("force não pediu token novo: %d pedidos", n)
	}

	b, _ := json.Marshal(body)
	del, _ := http.NewRequest(http.MethodDelete, h.srv.URL+"/api/oauth2/token", strings.NewReader(string(b)))
	del.Header.Set(middleware.TokenHeader, h.token)
	r, err := h.srv.Client().Do(del)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	h.do(http.MethodPost, "/api/oauth2/token/status", body, &state)
	if r.StatusCode != http.StatusNoContent || state.Cached {
		t.Errorf("DELETE = %d, cached = %v", r.StatusCode, state.Cached)
	}

	// Apagar a coleção leva os tokens dela.
	h.rawPost("/api/oauth2/token", body)
	if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
		t.Fatalf("DELETE coleção = %d", code)
	}
	if n, err := st.DeleteOAuthTokensByPrefix(t.Context(), col+":"); err != nil || n != 0 {
		t.Errorf("sobraram %d tokens da coleção apagada (%v)", n, err)
	}
}

// Exige que o serviço OAuth 2.0 e o engine compartilhem o mesmo TokenManager
// em New para deduplicar pedidos concorrentes da mesma chave. Em máquinas muito
// lentas a janela pode expirar sem sobreposição, evitando falso negativo.
func TestUIAndRunFetchSameTokenOnce(t *testing.T) {
	const (
		runWait     = 700 * time.Millisecond
		testTimeout = 10 * time.Second
	)
	var requests atomic.Int32
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(release) })
	prov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		entered <- struct{}{}
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"`+tokenDoCliente+`","token_type":"Bearer","expires_in":3600}`)
	}))
	defer prov.Close()
	// Registrado após prov.Close (LIFO) para não travar o shutdown em caso de falha.
	defer releaseOnce()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Header.Get("Authorization"))
	}))
	defer target.Close()
	h, _ := harnessOAuth(t)

	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo", "auth": authCliente()})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "dev",
		"variables": []map[string]any{{"key": "base", "value": prov.URL, "enabled": true}}})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "method": "GET", "url": target.URL})
	body := map[string]any{"auth": authCliente(), "collectionId": col, "environmentId": env}

	// A tela pede o token e fica parada no provedor.
	fromUI := make(chan int, 1)
	go func() {
		code, _ := h.rawPost("/api/oauth2/token", body)
		fromUI <- code
	}()
	select {
	case <-entered:
	case <-time.After(testTimeout):
		t.Fatal("o pedido de token da tela não chegou ao provedor")
	}
	// Enquanto isso, a execução precisa do mesmo token.
	fromRun := make(chan execution.Response, 1)
	go func() {
		var resp execution.Response
		h.do(http.MethodPost, "/api/requests/"+req+"/run", map[string]any{"environmentId": env}, &resp)
		fromRun <- resp
	}()
	select {
	case <-entered:
		t.Error("a execução pediu outro token ao provedor com o da tela ainda em curso: os dois lados não dividem o gerente de tokens")
	case <-time.After(runWait):
	}
	releaseOnce()
	select {
	case code := <-fromUI:
		if code != http.StatusOK {
			t.Errorf("POST /api/oauth2/token = %d", code)
		}
	case <-time.After(testTimeout):
		t.Fatal("o pedido de token da tela não terminou depois de o provedor responder")
	}
	select {
	case resp := <-fromRun:
		if resp.Body != "Bearer "+tokenDoCliente {
			t.Errorf("a execução levou %q (erro %q)", resp.Body, resp.Error)
		}
	case <-time.After(testTimeout):
		t.Fatal("a execução não terminou depois de o provedor responder")
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("pedidos de token ao provedor = %d, quer 1", n)
	}
}

func TestOAuth2RejectsInvalidRequests(t *testing.T) {
	h, _ := harnessOAuth(t)
	cases := []struct {
		name string
		body map[string]any
		want int
	}{
		{"não é oauth2", map[string]any{"auth": map[string]any{"type": "bearer"}}, http.StatusBadRequest},
		{"coleção inexistente", map[string]any{"auth": authCliente(), "collectionId": "x"}, http.StatusNotFound},
		{"parâmetro malformado", map[string]any{"auth": map[string]any{"type": "oauth2",
			"params": map[string]string{"grant_type": "voar"}}}, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if code, _ := h.rawPost("/api/oauth2/token/status", c.body); code != c.want {
				t.Errorf("status = %d, quer %d", code, c.want)
			}
		})
	}
	if code := h.do(http.MethodGet, "/api/oauth2/pending/nao-existe", nil, nil); code != http.StatusNotFound {
		t.Errorf("pendência inexistente = %d", code)
	}
}

// codeAuth é a auth OAuth 2.0 de código de autorização com PKCE contra o
// provedor prov; redirect vazio deixa o padrão.
func codeAuth(prov, redirect string) map[string]any {
	p := map[string]string{
		"grant_type": "authorization_code_with_pkce", "authUrl": prov + "/authorize",
		"accessTokenUrl": prov + "/token", "clientId": "cliente", "clientSecret": segredoDoClient,
	}
	if redirect != "" {
		p["redirect_uri"] = redirect
	}
	return map[string]any{"type": "oauth2", "params": p}
}

// O fluxo com navegador inteiro: a URL de autorização, o retorno do provedor
// na rota fora de /api (sem o token da API), a troca no servidor e a consulta
// da pendência.
func TestOAuth2BrowserFlowViaCallbackRoute(t *testing.T) {
	prov := newFakeProvider(t)
	h, _ := harnessOAuth(t)
	body := map[string]any{"auth": codeAuth(prov.srv.URL, "")}

	code, raw := h.rawPost("/api/oauth2/token", body)
	var acquired dto.AcquiredToken
	_ = json.Unmarshal([]byte(raw), &acquired)
	if code != http.StatusOK || acquired.AuthURL == "" || acquired.State == "" || acquired.Token != nil {
		t.Fatalf("POST token = %d %s", code, raw)
	}
	u, _ := url.Parse(acquired.AuthURL)
	if !strings.HasPrefix(u.Query().Get("redirect_uri"), "http://127.0.0.1:") || u.Query().Get("code_challenge") == "" {
		t.Errorf("authUrl = %s", acquired.AuthURL)
	}

	// O "navegador": segue o provedor até o retorno, sem o token da API.
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := browser.Get(acquired.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	callback := resp.Header.Get("Location")
	resp, err = browser.Get(callback)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "default-src 'none'") ||
		strings.Contains(string(page), codigoEmitido) || strings.Contains(string(page), acquired.State) {
		t.Fatalf("retorno = %d, CSP %q, página %s", resp.StatusCode, resp.Header.Get("Content-Security-Policy"), page)
	}

	var status dto.AuthorizationStatus
	h.do(http.MethodGet, "/api/oauth2/pending/"+acquired.State, nil, &status)
	if status.Status != dto.AuthStatusCompleted || status.Token == nil || !status.Token.HasRefreshToken {
		t.Fatalf("pendência = %+v", status)
	}
	var state dto.TokenState
	h.do(http.MethodPost, "/api/oauth2/token/status", body, &state)
	if !state.Cached || !state.Interactive {
		t.Errorf("status = %+v", state)
	}
	// Com token bom guardado, pedir de novo devolve o guardado.
	_, raw = h.rawPost("/api/oauth2/token", body)
	if !strings.Contains(raw, `"token"`) || strings.Contains(raw, "authUrl") || strings.Contains(raw, tokenDoCodigo) {
		t.Errorf("segundo pedido = %s", raw)
	}

	// O state vale uma vez só.
	resp, err = browser.Get(callback)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || prov.pedidos.Load() != 1 {
		t.Errorf("retorno repetido = %d, pedidos = %d", resp.StatusCode, prov.pedidos.Load())
	}
}

// O retorno do provedor com um state que ninguém abriu responde 400 com uma
// página que não ecoa nada do que veio na URL e não pode ser guardada em cache;
// e a rota de retorno ser livre de token não libera as da API, que sem ele
// continuam 401.
func TestOAuth2CallbackWithUnknownStateEchoesNothing(t *testing.T) {
	h, _ := harnessOAuth(t)
	resp, err := http.Get(h.srv.URL + "/oauth2/callback?code=x&state=nao-existe&error_description=%3Cscript%3E")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || strings.Contains(string(page), "nao-existe") ||
		strings.Contains(string(page), "<script") || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("retorno = %d %s", resp.StatusCode, page)
	}
	// Fora do retorno, sem token continua 401.
	resp, err = http.Post(h.srv.URL+"/api/oauth2/token/status", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("rota da API sem token = %d", resp.StatusCode)
	}
}

// Plano B: o fluxo implícito (token no fragmento) e o redirect_uri de outro
// endereço terminam colando a URL.
func TestOAuth2PasteCallbackURL(t *testing.T) {
	prov := newFakeProvider(t)
	h, _ := harnessOAuth(t)

	implicit := map[string]any{"auth": map[string]any{"type": "oauth2", "params": map[string]string{
		"grant_type": "implicit", "authUrl": prov.srv.URL + "/authorize", "clientId": "cliente",
	}}}
	var acquired dto.AcquiredToken
	h.do(http.MethodPost, "/api/oauth2/token", implicit, &acquired)
	if u, _ := url.Parse(acquired.AuthURL); u == nil || u.Query().Get("response_type") != "token" || acquired.State == "" {
		t.Fatalf("implícito = %+v", acquired)
	}
	wrong := "http://127.0.0.1/cb#access_token=abc&token_type=bearer&state=outro"
	if code, _ := h.rawPost("/api/oauth2/pending/"+acquired.State+"/paste", map[string]string{"url": wrong}); code != http.StatusBadRequest {
		t.Errorf("URL de outra autorização = %d, quer 400", code)
	}
	right := "http://127.0.0.1/cb#access_token=abc&token_type=bearer&expires_in=60&state=" + acquired.State
	code, raw := h.rawPost("/api/oauth2/pending/"+acquired.State+"/paste", map[string]string{"url": right})
	if code != http.StatusOK || !strings.Contains(raw, `"status":"done"`) || strings.Contains(raw, "abc") {
		t.Errorf("colar = %d %s", code, raw)
	}

	// redirect_uri próprio da coleção: vai ele na autorização, e a troca usa o mesmo.
	custom := map[string]any{"auth": codeAuth(prov.srv.URL, "https://oauth.exemplo/callback")}
	h.do(http.MethodPost, "/api/oauth2/token", custom, &acquired)
	if u, _ := url.Parse(acquired.AuthURL); u.Query().Get("redirect_uri") != "https://oauth.exemplo/callback" {
		t.Fatalf("authUrl = %s", acquired.AuthURL)
	}
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := browser.Get(acquired.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	var status dto.AuthorizationStatus
	code, raw = h.rawPost("/api/oauth2/pending/"+acquired.State+"/paste", map[string]string{"url": resp.Header.Get("Location")})
	_ = json.Unmarshal([]byte(raw), &status)
	if code != http.StatusOK || status.Status != dto.AuthStatusCompleted {
		t.Errorf("colar com redirect próprio = %d %s", code, raw)
	}
}

func TestOAuth2PendingAuthorizationsLimit(t *testing.T) {
	h, _ := harnessOAuth(t)
	body := map[string]any{"auth": codeAuth("http://127.0.0.1:1", "")}
	for i := range svcoauth2.MaxPendingAuthorizations {
		if code, raw := h.rawPost("/api/oauth2/token", body); code != http.StatusOK {
			t.Fatalf("pedido %d = %d %s", i, code, raw)
		}
	}
	if code, _ := h.rawPost("/api/oauth2/token", body); code != http.StatusTooManyRequests {
		t.Errorf("além do teto = %d, quer 429", code)
	}
}
