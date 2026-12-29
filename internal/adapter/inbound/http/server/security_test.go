package server

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	domnet "github.com/lasfh/resqui/internal/domain/network"
	"github.com/lasfh/resqui/internal/infrastructure/loopback"
)

// paginaFalsa simula o frontend embutido.
func paginaFalsa() fs.FS {
	return fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<html><head></head><body>resqui</body></html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log(1)")},
	}
}

// bruto envia uma requisição sem o token automático do harness.
func (h *harness) bruto(method, path string, headers map[string]string) *http.Response {
	h.t.Helper()
	req, err := http.NewRequest(method, h.srv.URL+path, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	// Sem redirecionamento automático, para observar a resposta como ela é.
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// Com token configurado, a API responde 401 sem ele ou com outro, e 200 com o
// certo — no header ou na query; a rota de saúde é livre.
func TestTokenProtectsAPI(t *testing.T) {
	h := newHarnessCom(t, Config{Token: "segredo-de-teste"}, nil)

	cases := []struct {
		name    string
		headers map[string]string
		path    string
		want    int
	}{
		{"sem token", nil, "/api/collections", http.StatusUnauthorized},
		{"token errado", map[string]string{middleware.TokenHeader: "outro"}, "/api/collections", http.StatusUnauthorized},
		{"token certo", map[string]string{middleware.TokenHeader: "segredo-de-teste"}, "/api/collections", http.StatusOK},
		{"token na query", nil, "/api/collections?token=segredo-de-teste", http.StatusOK},
		{"health é livre", nil, "/api/health", http.StatusOK},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := h.bruto(http.MethodGet, c.path, c.headers)
			if resp.StatusCode != c.want {
				t.Errorf("status = %d, quer %d", resp.StatusCode, c.want)
			}
		})
	}
}

// TestTokenProtectsRun cobre o ponto mais sensível: sem token ninguém usa
// o resqui como ponte para a rede interna.
func TestTokenProtectsRun(t *testing.T) {
	h := newHarnessCom(t, Config{Token: "segredo-de-teste"}, nil)
	resp := h.bruto(http.MethodPost, "/api/run", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("POST /api/run sem token = %d, quer 401", resp.StatusCode)
	}
}

func TestAPIStaysOpenWithoutToken(t *testing.T) {
	h := newHarnessCom(t, Config{}, nil)
	resp := h.bruto(http.MethodGet, "/api/collections", nil)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, quer 200", resp.StatusCode)
	}
}

// Em desenvolvimento o CORS libera só as origens do Vite, nunca com curinga, e
// toda resposta leva Vary: Origin.
func TestCORSRejectsUnknownOrigins(t *testing.T) {
	h := newHarnessCom(t, Config{AllowDevOrigins: true}, nil)

	cases := []struct {
		name      string
		origin    string
		wantAllow bool
	}{
		{"site qualquer", "https://site-malicioso.example", false},
		{"outra porta local", "http://localhost:9999", false},
		{"vite em localhost", "http://localhost:5173", true},
		{"vite em 127.0.0.1", "http://127.0.0.1:5173", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := h.bruto(http.MethodGet, "/api/collections", map[string]string{"Origin": c.origin})
			allowed := resp.Header.Get("Access-Control-Allow-Origin") != ""
			if allowed != c.wantAllow {
				t.Errorf("liberou CORS = %v, quer %v", allowed, c.wantAllow)
			}
			if allowed && resp.Header.Get("Access-Control-Allow-Origin") == "*" {
				t.Error("nunca liberar com curinga: qualquer site poderia ler a resposta")
			}
			if !strings.Contains(resp.Header.Get("Vary"), "Origin") {
				t.Error("falta Vary: Origin, um cache poderia servir a versão liberada a outra origem")
			}
		})
	}
}

// Sem a liberação de desenvolvimento nenhuma origem é liberada, nem a do Vite.
func TestCORSDisabledByDefault(t *testing.T) {
	// Em produção o frontend é servido pelo próprio binário: mesma origem,
	// nenhum CORS a liberar.
	h := newHarnessCom(t, Config{}, nil)
	resp := h.bruto(http.MethodGet, "/api/collections",
		map[string]string{"Origin": "http://localhost:5173"})
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("sem -dev, nenhuma origem deveria ser liberada")
	}
}

// O preflight de uma origem que não é liberada responde 403.
func TestPreflightRejectedForUnknownOrigin(t *testing.T) {
	h := newHarnessCom(t, Config{AllowDevOrigins: true}, nil)
	resp := h.bruto(http.MethodOptions, "/api/collections",
		map[string]string{"Origin": "https://site-malicioso.example"})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("preflight de origem desconhecida = %d, quer 403", resp.StatusCode)
	}
}

// TestHostCheckBlocksDNSRebinding cobre o ataque em que um domínio do atacante
// passa a resolver para 127.0.0.1 e vira "mesma origem" para o navegador.
func TestHostCheckBlocksDNSRebinding(t *testing.T) {
	h := newHarnessCom(t, Config{ExtraHosts: []string{"resqui.local"}}, nil)

	cases := []struct {
		host string
		want int
	}{
		{"localhost:8080", http.StatusOK},
		{"127.0.0.1:8080", http.StatusOK},
		{"[::1]:8080", http.StatusOK},
		{"192.168.0.10:8080", http.StatusOK},
		{"resqui.local:8080", http.StatusOK},
		{"attacker.example:8080", http.StatusMisdirectedRequest},
		{"rebind.evil.com", http.StatusMisdirectedRequest},
	}
	for _, c := range cases {
		t.Run(c.host, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, h.srv.URL+"/api/health", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Host = c.host
			resp, err := h.srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != c.want {
				t.Errorf("Host %q = %d, quer %d", c.host, resp.StatusCode, c.want)
			}
		})
	}
}

// A página da interface sai estática, sem token embutido e sem cache.
func TestIndexDoesNotEmbedToken(t *testing.T) {
	h := newHarnessCom(t, Config{Token: "tok-abc"}, paginaFalsa())

	resp := h.bruto(http.MethodGet, "/", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	data, _ := io.ReadAll(resp.Body)
	html := string(data)

	if strings.Contains(html, "__RESQUI_TOKEN__") || strings.Contains(html, "tok-abc") || strings.Contains(html, "<script") {
		t.Errorf("o HTML não deveria conter token nem script inline: %q", html)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Error("a página não pode ser cacheada")
	}
}

// O fluxo de abertura do navegador troca um código descartável de uso único
// por um cookie HttpOnly; SameSite=Strict, exige X-Resqui-Client nas chamadas
// HTTP e bloqueia replay do código e elevação para sessionToken/login code.
func TestSessionCookieAndOneTimeCodeFlow(t *testing.T) {
	const master = "tok-mestre-e2e"
	h := newHarnessCom(t, Config{Token: master}, paginaFalsa())

	// 1. Código descartável emitido com token mestre.
	reqCode, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/api/auth/code", nil)
	reqCode.Header.Set(middleware.TokenHeader, master)
	respCode, err := h.srv.Client().Do(reqCode)
	if err != nil {
		t.Fatal(err)
	}
	defer respCode.Body.Close()
	if respCode.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/auth/code = %d", respCode.StatusCode)
	}
	bodyCode, _ := io.ReadAll(respCode.Body)
	_, rest, ok := strings.Cut(string(bodyCode), `"code":"`)
	code, _, _ := strings.Cut(rest, `"`)
	if !ok || code == "" {
		t.Fatalf("code ausente: %s", bodyCode)
	}

	// 2. Callback troca código por cookie HttpOnly e redireciona para /.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	respCB, err := client.Get(h.srv.URL + "/auth/callback?code=" + code)
	if err != nil {
		t.Fatal(err)
	}
	respCB.Body.Close()
	if respCB.StatusCode != http.StatusSeeOther || respCB.Header.Get("Location") != "/" {
		t.Fatalf("callback = %d Location=%q", respCB.StatusCode, respCB.Header.Get("Location"))
	}
	cookies := respCB.Cookies()
	if len(cookies) != 1 || cookies[0].Name != middleware.SessionCookie || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie inesperado: %+v", cookies)
	}
	sessCookie := cookies[0]

	// 3. Replay do código falha com 400.
	respReplay, err := client.Get(h.srv.URL + "/auth/callback?code=" + code)
	if err != nil {
		t.Fatal(err)
	}
	respReplay.Body.Close()
	if respReplay.StatusCode != http.StatusBadRequest {
		t.Errorf("replay callback = %d, quer 400", respReplay.StatusCode)
	}

	// 4. Cookie sem X-Resqui-Client é recusado (CSRF); com X-Resqui-Client=1 passa.
	sendWithCookie := func(method, path string, body string, headers map[string]string) int {
		r, _ := http.NewRequest(method, h.srv.URL+path, strings.NewReader(body))
		r.AddCookie(sessCookie)
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		resp, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if status := sendWithCookie(http.MethodGet, "/api/collections", "", nil); status != http.StatusUnauthorized {
		t.Errorf("cookie sem X-Resqui-Client = %d, quer 401", status)
	}
	if status := sendWithCookie(http.MethodGet, "/api/collections", "", map[string]string{middleware.ClientHeader: "1"}); status != http.StatusOK {
		t.Errorf("cookie com X-Resqui-Client=1 = %d, quer 200", status)
	}

	// 5. Cookie não pode emitir login code nem criar sessionToken legível.
	if status := sendWithCookie(http.MethodPost, "/api/auth/code", "", map[string]string{middleware.ClientHeader: "1"}); status != http.StatusForbidden {
		t.Errorf("cookie em /api/auth/code = %d, quer 403", status)
	}
	if status := sendWithCookie(http.MethodPost, "/api/auth/session", `{"mode":"token"}`, map[string]string{middleware.ClientHeader: "1", "Content-Type": "application/json"}); status != http.StatusUnauthorized {
		t.Errorf("cookie criando sessionToken = %d, quer 401", status)
	}

	// 6. Logout revoga o cookie.
	if status := sendWithCookie(http.MethodDelete, "/api/auth/session", "", map[string]string{middleware.ClientHeader: "1"}); status != http.StatusNoContent {
		t.Errorf("DELETE /api/auth/session = %d, quer 204", status)
	}
	if status := sendWithCookie(http.MethodGet, "/api/collections", "", map[string]string{middleware.ClientHeader: "1"}); status != http.StatusUnauthorized {
		t.Errorf("cookie revogado = %d, quer 401", status)
	}
}

// A página sai com CSP estrita: script-src 'self', sem nonce nem script inline.
func TestIndexCarriesStrictCSP(t *testing.T) {
	h := newHarnessCom(t, Config{Token: "tok-abc"}, paginaFalsa())

	resp := h.bruto(http.MethodGet, "/", nil)
	policy := resp.Header.Get("Content-Security-Policy")
	for _, directive := range []string{
		"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'", "object-src 'none'", "base-uri 'none'",
	} {
		if !strings.Contains(policy, directive) {
			t.Errorf("faltou %q na política: %q", directive, policy)
		}
	}
	// Liberar script inline, nonce ou eval enfraqueceria a CSP estática.
	for _, danger := range []string{"'unsafe-eval'", "script-src 'self' 'unsafe-inline'", "'nonce-"} {
		if strings.Contains(policy, danger) {
			t.Errorf("a política não deveria conter %q: %q", danger, policy)
		}
	}
}

// A página não pode ser emoldurada (X-Frame-Options: DENY), e toda resposta — a
// página, a API e os arquivos — leva nosniff e Referrer-Policy: no-referrer.
func TestResponsesCarrySecurityHeaders(t *testing.T) {
	h := newHarnessCom(t, Config{Token: "tok-abc"}, paginaFalsa())

	page := h.bruto(http.MethodGet, "/", nil)
	if page.Header.Get("X-Frame-Options") != "DENY" {
		t.Error("a interface não deveria poder ser emoldurada por outra página")
	}
	for _, path := range []string{"/", "/api/health", "/assets/app.js"} {
		resp := h.bruto(http.MethodGet, path, nil)
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s deveria vir com nosniff", path)
		}
		if resp.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s deveria vir com Referrer-Policy: no-referrer", path)
		}
	}
}

// Confere a ordem de composição dos middlewares no Handler (cada camada tem
// testes próprios em internal/adapter/inbound/http/middleware).
func TestHandlerComposesDefensesInOrder(t *testing.T) {
	const token = "segredo-da-ordem"
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var log safeBuffer
	srvInstance := New(Config{Token: token, AllowDevOrigins: true}, Deps{Repository: st},
		slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	srv := httptest.NewServer(srvInstance.Handler())
	t.Cleanup(srv.Close)

	send := func(t *testing.T, method, path string, adjust func(*http.Request)) (*http.Response, string) {
		t.Helper()
		r, err := http.NewRequest(method, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		adjust(r)
		resp, err := srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp, string(body)
	}
	hasSecurityHeaders := func(resp *http.Response) bool {
		return resp.Header.Get("X-Content-Type-Options") == "nosniff" && resp.Header.Get("Referrer-Policy") == "no-referrer"
	}
	const vite = "http://localhost:5173"

	// 1 e 2 — o idioma antes do Host, e o Host antes de todo o resto: nem o
	// token certo nem ser um preflight de origem liberada salva o pedido que
	// chegou por um nome que não é daqui, e a recusa já sai no idioma pedido,
	// sem os cabeçalhos das camadas de dentro.
	resp, body := send(t, http.MethodOptions, "/api/collections?token="+token, func(r *http.Request) {
		r.Host = "rebind.evil.com"
		r.Header.Set("Origin", vite)
		r.Header.Set("Accept-Language", "es")
	})
	if resp.StatusCode != http.StatusMisdirectedRequest || !strings.Contains(body, "host no reconocido: rebind.evil.com") {
		t.Errorf("Host desconhecido = %d %s, quer 421 em espanhol", resp.StatusCode, body)
	}
	if hasSecurityHeaders(resp) || resp.Header.Get("Access-Control-Allow-Origin") != "" || slices.Contains(resp.Header.Values("Vary"), "Origin") {
		t.Errorf("a recusa do Host passou pelas camadas de dentro: %v", resp.Header)
	}

	// 3 e 4 — os cabeçalhos antes da origem, e a origem antes do token: o
	// preflight é respondido sem token, com os cabeçalhos de segurança.
	resp, body = send(t, http.MethodOptions, "/api/collections", func(r *http.Request) {
		r.Header.Set("Origin", "https://site-malicioso.example")
	})
	if resp.StatusCode != http.StatusForbidden || body != "" || !hasSecurityHeaders(resp) {
		t.Errorf("preflight de origem desconhecida = %d %q com %v, quer 403 sem corpo e com os cabeçalhos de segurança", resp.StatusCode, body, resp.Header)
	}
	resp, _ = send(t, http.MethodOptions, "/api/collections", func(r *http.Request) { r.Header.Set("Origin", vite) })
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Access-Control-Allow-Origin") != vite || !hasSecurityHeaders(resp) {
		t.Errorf("preflight do Vite = %d com %v, quer 204 liberado", resp.StatusCode, resp.Header)
	}

	// 5 — o token depois da origem: a recusa do token já leva os cabeçalhos
	// e a liberação das camadas de fora, no idioma do pedido.
	resp, body = send(t, http.MethodGet, "/api/collections?lang=en", func(r *http.Request) { r.Header.Set("Origin", vite) })
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "missing or invalid access token: send the X-Resqui-Token header") {
		t.Errorf("sem token = %d %s, quer 401 em inglês", resp.StatusCode, body)
	}
	if !hasSecurityHeaders(resp) || resp.Header.Get("Access-Control-Allow-Origin") != vite {
		t.Errorf("a recusa do token saiu sem os cabeçalhos das camadas de fora: %v", resp.Header)
	}
	if got := resp.Header.Values("Vary"); !slices.Equal(got, []string{"Origin", "Accept-Language"}) {
		t.Errorf("Vary = %q, quer Origin e Accept-Language, nessa ordem", got)
	}

	// 6 — o log por último: nada do que as defesas recusaram foi registrado.
	if logged := log.String(); strings.Contains(logged, "msg=requisição") {
		t.Errorf("um pedido recusado pelas defesas foi para o log:\n%s", logged)
	}
	// E o pedido que passou por todas chega à rota e é registrado uma vez,
	// sem a consulta da URL (o ?token= não vai para o log).
	resp, _ = send(t, http.MethodGet, "/api/collections?token="+token, func(*http.Request) {})
	if resp.StatusCode != http.StatusOK || !hasSecurityHeaders(resp) {
		t.Fatalf("com o token = %d com %v", resp.StatusCode, resp.Header)
	}
	logged := log.String()
	if n := strings.Count(logged, "msg=requisição"); n != 1 || !strings.Contains(logged, "method=GET path=/api/collections\n") {
		t.Errorf("log com %d pedido(s) registrado(s), quer só o que passou, com método e caminho:\n%s", n, logged)
	}
	if strings.Contains(logged, token) {
		t.Errorf("o token foi para o log:\n%s", logged)
	}
}

// O Host vem de um header, e parte dele entra na política. Só passa o que não
// tem como acrescentar uma diretiva.
func TestSocketHost(t *testing.T) {
	cases := map[string]string{
		"localhost:7378":             "localhost:7378",
		"127.0.0.1:7378":             "127.0.0.1:7378",
		"resqui.local":               "resqui.local",
		"[::1]:7378":                 "",
		"localhost:80; script-src *": "",
		"a b:80":                     "",
		"":                           "",
	}
	for host, want := range cases {
		if got := hostDeSocket(host); got != want {
			t.Errorf("hostDeSocket(%q) = %q, quer %q", host, got, want)
		}
	}
}

type fakeNetworkPref struct {
	allow bool
}

func (f *fakeNetworkPref) AllowLAN() bool { return f.allow }
func (f *fakeNetworkPref) SetAllowLAN(allow bool) error {
	f.allow = allow
	return nil
}

// Confere que a opção PUT /api/network troca dinamicamente a escuta real
// entre 127.0.0.1:<porta> e :<porta> (todas as interfaces) sem derrubar o
// servidor nem verificar IP, mantendo MCP e modo gerenciado bloqueados.
func TestLocalNetworkAccess(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "rede.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	pref := &fakeNetworkPref{}
	var callbackCalls []bool
	s := New(Config{}, Deps{
		Repository:   st,
		NetworkPrefs: pref,
		OnAllowLANChange: func(allow bool) {
			callbackCalls = append(callbackCalls, allow)
		},
	}, slog.New(slog.DiscardHandler))

	ln, err := loopback.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.SetMainListener(ln)
	base := "http://" + ln.Addr().String()
	_, initialPort, _ := net.SplitHostPort(ln.Addr().String())
	baseV6 := "http://" + net.JoinHostPort("::1", initialPort)
	hasIPv6 := false
	if ln6, err6 := net.Listen("tcp6", "[::1]:0"); err6 == nil {
		hasIPv6 = true
		_ = ln6.Close()
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- s.Serve(ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
		if err := <-serveErr; err != nil {
			t.Errorf("Serve erro = %v", err)
		}
	})

	cli := &http.Client{Timeout: 5 * time.Second}
	send := func(method, target, body string, headers map[string]string) int {
		t.Helper()
		r, err := http.NewRequest(method, base+target, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		resp, err := cli.Do(r)
		if err != nil {
			t.Fatalf("%s %s erro = %v", method, target, err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	activeIP := func() net.IP {
		s.lanMu.Lock()
		defer s.lanMu.Unlock()
		if s.activeLn == nil {
			return nil
		}
		tcpAddr, ok := s.activeLn.Addr().(*net.TCPAddr)
		if !ok {
			t.Fatalf("endereço inesperado: %T", s.activeLn.Addr())
		}
		return tcpAddr.IP
	}

	if ip := activeIP(); ip == nil || !ip.IsLoopback() || s.AllowLAN() {
		t.Fatalf("escuta inicial inesperada: ip=%v allowLAN=%v", ip, s.AllowLAN())
	}
	if hasIPv6 {
		resp, err := cli.Get(baseV6 + "/api/health")
		if err != nil {
			t.Fatalf("health IPv6 inicial em %s erro = %v", baseV6, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("health IPv6 inicial = %d, quer 200", resp.StatusCode)
		}
	}
	if code := send(http.MethodPut, "/api/network", `{"allowLAN":true}`, map[string]string{"X-Resqui-Client": "mcp"}); code != http.StatusForbidden {
		t.Fatalf("MCP em PUT /api/network = %d, quer 403", code)
	}
	if code := send(http.MethodPut, "/api/network", `{"allowLAN":true}`, nil); code != http.StatusOK {
		t.Fatalf("ligar rede local = %d, quer 200", code)
	}
	if ip := activeIP(); ip == nil || !ip.IsUnspecified() {
		t.Fatalf("após ligar, esperava escuta wildcard (0.0.0.0/::), obtido %v", ip)
	}
	if !pref.allow || !s.AllowLAN() || !slices.Equal(callbackCalls, []bool{true}) {
		t.Fatalf("estado após ligar inesperado: pref=%v server=%v calls=%v", pref.allow, s.AllowLAN(), callbackCalls)
	}
	if code := send(http.MethodGet, "/api/health", "", nil); code != http.StatusOK {
		t.Fatalf("health após ligar = %d, quer 200", code)
	}

	// Regressão: uma conexão HTTP/1.1 Keep-Alive aberta pelo IP da rede
	// precisa ser encerrada imediatamente ao desabilitar a exposição.
	var lanIP string
	for _, ip := range domnet.LocalNetworkIPs() {
		if parsed := net.ParseIP(ip); parsed != nil && parsed.To4() != nil {
			lanIP = ip
			break
		}
	}
	var kaConn net.Conn
	var kaReader *bufio.Reader
	if lanIP != "" {
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		lanAddr := net.JoinHostPort(lanIP, port)
		c, dialErr := net.DialTimeout("tcp", lanAddr, 2*time.Second)
		if dialErr != nil {
			t.Logf("aviso: conexão LAN em %s indisponível neste ambiente (%v); validando via TestConnTrackingListenerCloseNonLoopback", lanAddr, dialErr)
		} else {
			_ = c.SetDeadline(time.Now().Add(2 * time.Second))
			kaReaderTmp := bufio.NewReader(c)
			_, _ = fmt.Fprintf(c, "GET /api/health HTTP/1.1\r\nHost: %s\r\nConnection: keep-alive\r\n\r\n", lanAddr)
			resp1, err := http.ReadResponse(kaReaderTmp, nil)
			if err != nil {
				_ = c.Close()
				t.Logf("aviso: leitura Keep-Alive LAN em %s falhou (firewall local?): %v", lanAddr, err)
			} else {
				if resp1.StatusCode != http.StatusOK {
					_ = resp1.Body.Close()
					_ = c.Close()
					t.Fatalf("Keep-Alive LAN #1 = %d, quer 200", resp1.StatusCode)
				}
				_, _ = io.Copy(io.Discard, resp1.Body)
				_ = resp1.Body.Close()
				_ = c.SetDeadline(time.Time{})
				kaConn = c
				kaReader = kaReaderTmp
				defer kaConn.Close()
			}
		}
	}

	if code := send(http.MethodPut, "/api/network", `{"allowLAN":false}`, nil); code != http.StatusOK {
		t.Fatalf("desligar rede local = %d, quer 200", code)
	}
	if ip := activeIP(); ip == nil || !ip.IsLoopback() {
		t.Fatalf("após desligar, esperava escuta em loopback, obtido %v", ip)
	}
	if pref.allow || s.AllowLAN() || !slices.Equal(callbackCalls, []bool{true, false}) {
		t.Fatalf("estado após desligar inesperado: pref=%v server=%v calls=%v", pref.allow, s.AllowLAN(), callbackCalls)
	}
	if code := send(http.MethodGet, "/api/health", "", nil); code != http.StatusOK {
		t.Fatalf("health após desligar = %d, quer 200", code)
	}
	if hasIPv6 {
		resp, err := cli.Get(baseV6 + "/api/health")
		if err != nil {
			t.Fatalf("health IPv6 após desligar em %s erro = %v", baseV6, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("health IPv6 após desligar = %d, quer 200", resp.StatusCode)
		}
	}
	if lanIP != "" && kaConn != nil {
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		lanAddr := net.JoinHostPort(lanIP, port)
		if c2, err := net.DialTimeout("tcp", lanAddr, 500*time.Millisecond); err == nil {
			_ = c2.Close()
			t.Fatalf("nova conexão LAN em %s ainda foi aceita após desligar", lanAddr)
		}
		_ = kaConn.SetDeadline(time.Now().Add(500 * time.Millisecond))
		_, writeErr := fmt.Fprintf(kaConn, "GET /api/health HTTP/1.1\r\nHost: %s\r\nConnection: keep-alive\r\n\r\n", lanAddr)
		if writeErr == nil {
			if resp2, readErr := http.ReadResponse(kaReader, nil); readErr == nil {
				resp2.Body.Close()
				t.Fatalf("conexão Keep-Alive LAN continuou respondendo %d após desligar", resp2.StatusCode)
			}
		}
	}

	// Instância gerenciada (VS Code) recusa alteração.
	managed := New(Config{Managed: true}, Deps{Repository: st, NetworkPrefs: pref}, slog.New(slog.DiscardHandler))
	r := httptest.NewRequest(http.MethodPut, "/api/network", strings.NewReader(`{"allowLAN":true}`))
	r.Host = "127.0.0.1:7378"
	w := httptest.NewRecorder()
	managed.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("modo gerenciado em PUT /api/network = %d, quer 403", w.Code)
	}
}
