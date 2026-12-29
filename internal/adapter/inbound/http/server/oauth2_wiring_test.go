package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net"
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
)

// Testes de ligação do OAuth 2.0 com o servidor: compartilhamento de
// autorizações pendentes, registro em log e retornos simultâneos.

func oauthServer(t *testing.T, log *slog.Logger) (*Server, *harness, *sqlite.Repository) {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := New(Config{}, Deps{Repository: st}, log)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return s, &harness{t: t, srv: srv}, st
}

func rejectingProvider(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (h *harness) openOAuth2Authorization(provider string) string {
	h.t.Helper()
	var acquired dto.AcquiredToken
	if code := h.do(http.MethodPost, "/api/oauth2/token", map[string]any{"auth": codeAuth(provider, ""), "force": true}, &acquired); code != http.StatusOK || acquired.State == "" {
		h.t.Fatalf("abrir a autorização = %d %+v", code, acquired)
	}
	return acquired.State
}

func (h *harness) oauth2Pending(state string) (int, dto.AuthorizationStatus) {
	h.t.Helper()
	r, err := http.NewRequest(http.MethodGet, h.srv.URL+"/api/oauth2/pending/"+url.PathEscape(state), nil)
	if err != nil {
		h.t.Fatal(err)
	}
	if h.token != "" {
		r.Header.Set(middleware.TokenHeader, h.token)
	}
	resp, err := h.srv.Client().Do(r)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	var status dto.AuthorizationStatus
	if resp.StatusCode == http.StatusOK {
		_ = json.NewDecoder(resp.Body).Decode(&status)
	}
	return resp.StatusCode, status
}

func (h *harness) oauth2Callback(query string) (int, string) {
	h.t.Helper()
	resp, err := http.Get(h.srv.URL + "/oauth2/callback?" + query)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	page, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(page)
}

// Autorizações pendentes e o teto pertencem ao Server, não ao httptest que
// o serve: outro roteador sobre o mesmo Server enxerga o mesmo estado.
func TestAuthorizationSharedAcrossServerHandlers(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	s, a, _ := oauthServer(t, quiet)
	otherRouter := httptest.NewServer(s.Handler())
	t.Cleanup(otherRouter.Close)
	b := &harness{t: t, srv: otherRouter}
	_, fromOtherServer, _ := oauthServer(t, quiet)

	state := a.openOAuth2Authorization("http://127.0.0.1:1")
	if code, status := b.oauth2Pending(state); code != http.StatusOK || status.Status != "pending" {
		t.Errorf("pelo outro roteador do mesmo servidor = %d %+v, quer 200 e pending", code, status)
	}
	if code, _ := fromOtherServer.oauth2Pending(state); code != http.StatusNotFound {
		t.Errorf("por outro servidor = %d, quer 404", code)
	}

	// Teto fixo em 16, compartilhado entre roteadores do mesmo Server.
	if svcoauth2.MaxPendingAuthorizations != 16 {
		t.Errorf("o teto de autorizações pendentes é %d, quer 16", svcoauth2.MaxPendingAuthorizations)
	}
	for range 15 {
		b.openOAuth2Authorization("http://127.0.0.1:1")
	}
	if code, raw := a.rawPost("/api/oauth2/token", map[string]any{"auth": codeAuth("http://127.0.0.1:1", ""), "force": true}); code != http.StatusTooManyRequests {
		t.Errorf("além do teto, pelo outro roteador = %d %s; quer 429", code, raw)
	}
	fromOtherServer.openOAuth2Authorization("http://127.0.0.1:1")
}

// Apenas falhas na troca do code geram aviso no log; erros ou states
// desconhecidos no retorno não registram nada.
func TestFailedCodeExchangeIsLogged(t *testing.T) {
	prov := rejectingProvider(t)
	var log safeBuffer
	_, h, _ := oauthServer(t, slog.New(slog.NewTextHandler(&log, nil)))
	warnings := func() []string {
		var lines []string
		for line := range strings.Lines(log.String()) {
			if strings.Contains(line, "level=WARN") || strings.Contains(line, "level=ERROR") {
				lines = append(lines, line)
			}
		}
		return lines
	}

	// Sem troca, sem aviso.
	if code, _ := h.oauth2Callback("code=c&state=nao-existe"); code != http.StatusBadRequest {
		t.Fatalf("retorno não reconhecido = %d", code)
	}
	rejected := h.openOAuth2Authorization(prov.URL)
	if code, _ := h.oauth2Callback("error=access_denied&state=" + url.QueryEscape(rejected)); code != http.StatusBadGateway {
		t.Fatalf("retorno com a recusa do provedor = %d", code)
	}
	if got := warnings(); len(got) != 0 {
		t.Fatalf("sem troca nenhuma, o log tem %q", got)
	}

	state := h.openOAuth2Authorization(prov.URL)
	if code, _ := h.oauth2Callback("code=c&state=" + url.QueryEscape(state)); code != http.StatusBadGateway {
		t.Fatalf("retorno com a troca recusada = %d, quer 502", code)
	}
	got := warnings()
	if len(got) != 1 || !strings.Contains(got[0], "level=WARN") || !strings.Contains(got[0], `msg="a troca do código OAuth 2.0 falhou"`) || !strings.Contains(got[0], "invalid_grant") {
		t.Fatalf("depois da troca que falhou pela rota de retorno, o log tem %q; quer um aviso da troca", got)
	}
	if strings.Contains(got[0], state) {
		t.Errorf("o aviso traz o state: %s", got[0])
	}

	state = h.openOAuth2Authorization(prov.URL)
	if code, raw := h.rawPost("/api/oauth2/pending/"+state+"/paste", map[string]string{"url": "http://127.0.0.1/cb?code=c&state=" + url.QueryEscape(state)}); code != http.StatusOK || !strings.Contains(raw, `"status":"error"`) {
		t.Fatalf("colar com a troca recusada = %d %s", code, raw)
	}
	if got := warnings(); len(got) != 2 || !strings.Contains(got[1], `msg="a troca do código OAuth 2.0 falhou"`) {
		t.Errorf("depois da troca que falhou pela colagem, o log tem %q; quer dois avisos da troca", got)
	}
}

// Corpo válido é necessário para alcançar o banco e exercitar o log de erro
// nas rotas de token (o corpo {} é recusado antes).
func TestOAuth2FailureIsLogged(t *testing.T) {
	var log safeBuffer
	_, h, st := oauthServer(t, slog.New(slog.NewTextHandler(&log, nil)))
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	const body = `{"auth":{"type":"oauth2","params":{"grant_type":"client_credentials"}}}`
	routes := []struct{ method, path string }{
		{http.MethodPost, "/api/oauth2/token/status"},
		{http.MethodPost, "/api/oauth2/token"},
		{http.MethodDelete, "/api/oauth2/token"},
	}
	for _, route := range routes {
		before := strings.Count(log.String(), "level=ERROR")
		r, err := http.NewRequest(route.method, h.srv.URL+route.path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(string(raw), `{"error":"erro interno do servidor"}`) {
			t.Errorf("%s %s com o banco fechado = %d %s", route.method, route.path, resp.StatusCode, raw)
			continue
		}
		records := log.String()
		if n := strings.Count(records, "level=ERROR") - before; n != 1 {
			t.Errorf("%s %s respondeu 500 com %d registro(s) de erro no log, quer 1", route.method, route.path, n)
		}
		if !strings.Contains(records, "buscar variáveis globais:") {
			t.Errorf("o log não tem o erro interno:\n%s", records)
		}
		if want := `route="` + route.method + " " + route.path + `"`; !strings.Contains(records, want) {
			t.Errorf("o log não tem o registro de %s:\n%s", want, records)
		}
	}
}

// Retornos simultâneos com o mesmo state trocam o code apenas uma vez;
// chamadas concorrentes recebem resposta imediata sem esperar pela troca.
func TestConcurrentCallbacksExchangeCodeOnce(t *testing.T) {
	inExchange, release := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	prov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Segura só a primeira troca para que uma eventual segunda responda na hora.
		if requests.Add(1) == 1 {
			close(inExchange)
			<-release
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"tok-simultaneo","token_type":"Bearer","expires_in":3600}`)
	}))
	t.Cleanup(prov.Close)
	h, _ := harnessOAuth(t)
	// Registrado após os servidores: t.Cleanup roda em LIFO, liberando a troca
	// antes do Close dos servidores que aguardam pedidos ativos.
	releaseProvider := sync.OnceFunc(func() { close(release) })
	t.Cleanup(releaseProvider)

	state := h.openOAuth2Authorization(prov.URL)
	query := "code=c&state=" + url.QueryEscape(state)

	first := make(chan int, 1)
	go func() {
		resp, err := http.Get(h.srv.URL + "/oauth2/callback?" + query)
		if err != nil {
			first <- 0
			return
		}
		resp.Body.Close()
		first <- resp.StatusCode
	}()
	select {
	case <-inExchange:
	case <-time.After(10 * time.Second):
		t.Fatal("o primeiro retorno não chegou à troca")
	}

	// Prazo curto garante que retorno/colagem concorrentes não ficam na fila da troca.
	noWait := &http.Client{Timeout: 5 * time.Second}
	resp, err := noWait.Get(h.srv.URL + "/oauth2/callback?" + query)
	if err != nil {
		t.Fatalf("o segundo retorno, com a troca em curso, não respondeu: %v", err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(string(page), "<h1>A autorização não foi concluída</h1>") {
		t.Errorf("o segundo retorno, com a troca em curso = %d %s; quer 502", resp.StatusCode, page)
	}
	if code, status := h.oauth2Pending(state); code != http.StatusOK || status.Status != "pending" {
		t.Errorf("a pendência, com a troca em curso = %d %+v; quer pending", code, status)
	}
	paste, err := http.NewRequest(http.MethodPost, h.srv.URL+"/api/oauth2/pending/"+state+"/paste", strings.NewReader(`{"url":"http://127.0.0.1/cb?`+query+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	paste.Header.Set(middleware.TokenHeader, h.token)
	resp, err = noWait.Do(paste)
	if err != nil {
		t.Fatalf("colar, com a troca em curso, não respondeu: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"status":"pending"`) {
		t.Errorf("colar, com a troca em curso = %d %s; quer 200 e pending", resp.StatusCode, raw)
	}

	releaseProvider()
	select {
	case code := <-first:
		if code != http.StatusOK {
			t.Errorf("o primeiro retorno = %d, quer 200", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("o primeiro retorno não voltou")
	}
	if code, status := h.oauth2Pending(state); code != http.StatusOK || status.Status != "done" {
		t.Errorf("a pendência, depois da troca = %d %+v; quer done", code, status)
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("%d pedidos de token ao provedor, quer 1", n)
	}
}

// Retorno sem code nem erro (ex.: fluxo implícito com token no fragmento) não
// consome a autorização, permitindo concluir depois via colagem da URL.
func TestIncompleteCallbackPreservesAuthorization(t *testing.T) {
	h, _ := harnessOAuth(t)
	implicit := map[string]any{"auth": map[string]any{"type": "oauth2", "params": map[string]string{
		"grant_type": "implicit", "authUrl": "http://127.0.0.1:1/authorize", "clientId": "cliente",
	}}}
	var acquired dto.AcquiredToken
	if code := h.do(http.MethodPost, "/api/oauth2/token", implicit, &acquired); code != http.StatusOK || acquired.State == "" {
		t.Fatalf("abrir a autorização = %d %+v", code, acquired)
	}
	query := "state=" + url.QueryEscape(acquired.State)
	for range 2 {
		if code, page := h.oauth2Callback(query); code != http.StatusBadRequest || !strings.Contains(page, "<h1>Retorno incompleto</h1>") {
			t.Fatalf("retorno sem code nem erro = %d %s; quer 400, retorno incompleto", code, page)
		}
	}
	if code, status := h.oauth2Pending(acquired.State); code != http.StatusOK || status.Status != "pending" {
		t.Fatalf("depois do retorno incompleto = %d %+v; quer pending", code, status)
	}
	pasted := h.srv.URL + "/oauth2/callback?" + query + "#access_token=do-fragmento&token_type=bearer&expires_in=60"
	if code, raw := h.rawPost("/api/oauth2/pending/"+acquired.State+"/paste", map[string]string{"url": pasted}); code != http.StatusOK ||
		!strings.Contains(raw, `"status":"done"`) || strings.Contains(raw, "do-fragmento") {
		t.Fatalf("colar depois do retorno incompleto = %d %s", code, raw)
	}
	if code, page := h.oauth2Callback(query); code != http.StatusBadRequest || !strings.Contains(page, "<h1>Autorização não reconhecida</h1>") {
		t.Errorf("o retorno depois de concluída = %d %s; quer 400, não reconhecida", code, page)
	}
}

// Valida a ordem das recusas nas rotas de token e de colagem, garantindo que
// nenhuma delas consome a autorização pendente.
func TestOAuth2RejectsInOrder(t *testing.T) {
	h, _ := harnessOAuth(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "dev"})
	fromOther := h.mustCreate("/api/collections/"+other+"/environments", map[string]any{"name": "de outra"})

	send := func(method, path, body string) (int, string) {
		t.Helper()
		r, err := http.NewRequest(method, h.srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set(middleware.TokenHeader, h.token)
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, strings.TrimSpace(string(raw))
	}

	// A autenticação malformada ("voar" não é fluxo nenhum) acompanha cada
	// recusa que vem antes dela.
	const malformed = `"auth":{"type":"oauth2","params":{"grant_type":"voar"}}`
	refusals := []struct {
		name   string
		body   string
		status int
		errMsg string
	}{
		{"malformado", `{"auth":`, http.StatusBadRequest, "corpo inválido: unexpected EOF"},
		{"não é OAuth 2.0", `{"auth":{"type":"bearer"},"collectionId":"nao-existe","environmentId":"nao-existe"}`, http.StatusBadRequest, "a autenticação não é OAuth 2.0"},
		{"a coleção não existe", `{` + malformed + `,"collectionId":"nao-existe","environmentId":"nao-existe"}`, http.StatusNotFound, "buscar coleção: não encontrado"},
		{"o ambiente não existe", `{` + malformed + `,"collectionId":"` + col + `","environmentId":"nao-existe"}`, http.StatusNotFound, "buscar ambiente: não encontrado"},
		{"o ambiente é de outra coleção", `{` + malformed + `,"collectionId":"` + col + `","environmentId":"` + fromOther + `"}`, http.StatusBadRequest, "o ambiente informado é de outra coleção"},
		{"o ambiente sem a coleção dele", `{` + malformed + `,"environmentId":"` + env + `"}`, http.StatusBadRequest, "o ambiente informado é de outra coleção"},
		{
			"os parâmetros não formam uma configuração", `{` + malformed + `,"collectionId":"` + col + `","environmentId":"` + env + `"}`, http.StatusBadRequest,
			"configurar autenticação oauth2: campo grant_type não reconhecido; use um de: authorization_code, authorization_code_with_pkce, implicit, password_credentials, client_credentials",
		},
	}
	routes := []struct{ method, path string }{
		{http.MethodPost, "/api/oauth2/token/status"},
		{http.MethodPost, "/api/oauth2/token"},
		{http.MethodDelete, "/api/oauth2/token"},
	}
	for _, route := range routes {
		for _, r := range refusals {
			code, raw := send(route.method, route.path, r.body)
			if want := `{"error":"` + strings.ReplaceAll(r.errMsg, `"`, `\"`) + `"}`; code != r.status || raw != want {
				t.Errorf("%s %s, %s = %d %s\nquer %d %s", route.method, route.path, r.name, code, raw, r.status, want)
			}
		}
	}

	state := h.openOAuth2Authorization("http://127.0.0.1:1")
	pastes := []struct {
		name   string
		state  string
		body   string
		status int
		errMsg string
	}{
		{"o corpo malformado vem antes do state", "nao-existe", `{"url":`, http.StatusBadRequest, "corpo inválido: unexpected EOF"},
		{"o state vem antes da URL", "nao-existe", `{"url":"::::"}`, http.StatusNotFound, "autorização não encontrada ou expirada; peça o token de novo"},
		{"a URL que não é um retorno", state, `{"url":"::::"}`, http.StatusBadRequest, "ler URL de retorno: não é uma URL de retorno de autorização"},
		{"a URL sem code nem token, de outra autorização", state, `{"url":"http://127.0.0.1/cb?state=outro"}`, http.StatusBadRequest, "ler URL de retorno: ela não trouxe code nem token"},
		{"a URL de outra autorização", state, `{"url":"http://127.0.0.1/cb?code=c&state=outro"}`, http.StatusBadRequest, "a URL colada não é o retorno desta autorização (o state não confere)"},
		{"a recusa do provedor a outra autorização", state, `{"url":"http://127.0.0.1/cb?error=access_denied&state=outro"}`, http.StatusBadRequest, "a URL colada não é o retorno desta autorização (o state não confere)"},
		{"sem a URL", state, `{}`, http.StatusBadRequest, "ler URL de retorno: ela não trouxe code nem token"},
	}
	for _, c := range pastes {
		code, raw := send(http.MethodPost, "/api/oauth2/pending/"+c.state+"/paste", c.body)
		if want := `{"error":"` + c.errMsg + `"}`; code != c.status || raw != want {
			t.Errorf("colar, %s = %d %s\nquer %d %s", c.name, code, raw, c.status, want)
		}
	}
	// Nenhuma recusa gastou a autorização.
	if code, status := h.oauth2Pending(state); code != http.StatusOK || status.Status != "pending" {
		t.Errorf("depois das recusas = %d %+v; quer pending", code, status)
	}
}

// O token obtido por navegador fica escopado à coleção em que a autorização
// foi aberta, pois o retorno do provedor não carrega collectionId.
func TestAuthCodeTokenScopedToAuthorizationCollection(t *testing.T) {
	prov := newFakeProvider(t)
	h, st := harnessOAuth(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	cached := func(collectionID string) bool {
		t.Helper()
		var state dto.TokenState
		if code := h.do(http.MethodPost, "/api/oauth2/token/status", map[string]any{"auth": codeAuth(prov.srv.URL, ""), "collectionId": collectionID}, &state); code != http.StatusOK {
			t.Fatalf("estado do token de %q = %d", collectionID, code)
		}
		return state.Cached
	}
	// authorize abre a autorização na coleção e faz o papel do navegador até
	// o provedor mandá-lo de volta: devolve o state e a URL do retorno.
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	authorize := func(collectionID string) (state, callback string) {
		t.Helper()
		var acquired dto.AcquiredToken
		if code := h.do(http.MethodPost, "/api/oauth2/token", map[string]any{"auth": codeAuth(prov.srv.URL, ""), "collectionId": collectionID, "force": true}, &acquired); code != http.StatusOK || acquired.State == "" {
			t.Fatalf("abrir a autorização em %q = %d %+v", collectionID, code, acquired)
		}
		resp, err := browser.Get(acquired.AuthURL)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return acquired.State, resp.Header.Get("Location")
	}

	_, callback := authorize(col)
	resp, err := browser.Get(callback)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("retorno = %d", resp.StatusCode)
	}
	if !cached(col) || cached(other) || cached("") {
		t.Errorf("concluída na coleção, pela rota de retorno: guardado nela=%v, em outra=%v, na avulsa=%v; quer só nela", cached(col), cached(other), cached(""))
	}
	if n, err := st.DeleteOAuthTokensByPrefix(t.Context(), col+":"); err != nil || n != 1 {
		t.Errorf("%d tokens sob o prefixo da coleção (%v), quer 1", n, err)
	}

	state, callback := authorize(other)
	if code, raw := h.rawPost("/api/oauth2/pending/"+state+"/paste", map[string]string{"url": callback}); code != http.StatusOK || !strings.Contains(raw, `"status":"done"`) {
		t.Fatalf("colar = %d %s", code, raw)
	}
	if !cached(other) || cached(col) || cached("") {
		t.Errorf("concluída na outra coleção, pela colagem: guardado nela=%v, na primeira=%v, na avulsa=%v; quer só nela", cached(other), cached(col), cached(""))
	}
	if n, err := st.DeleteOAuthTokensByPrefix(t.Context(), other+":"); err != nil || n != 1 {
		t.Errorf("%d tokens sob o prefixo da outra coleção (%v), quer 1", n, err)
	}
}

// O erro da autorização é traduzido no idioma de quem consulta a pendência,
// não no de quem concluiu o callback.
func TestPendingStatusUsesCallerLocale(t *testing.T) {
	h, _ := harnessOAuth(t)
	state := h.openOAuth2Authorization("http://127.0.0.1:1")
	// Quem conclui é um navegador em espanhol: um token pronto num fluxo de
	// código, que é recusado.
	r, err := http.NewRequest(http.MethodGet, h.srv.URL+"/oauth2/callback?access_token=injetado&state="+url.QueryEscape(state), nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Accept-Language", "es")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("retorno com um token pronto = %d, quer 502", resp.StatusCode)
	}

	failures := map[string]string{
		"":      "o retorno trouxe um token pronto, mas este fluxo só aceita o código de autorização",
		"pt-BR": "o retorno trouxe um token pronto, mas este fluxo só aceita o código de autorização",
		"en":    "the redirect returned a token directly, but this flow only accepts the authorization code",
		"es":    "la redirección trajo un token ya emitido, pero este flujo solo acepta el código de autorización",
	}
	for lang, want := range failures {
		headers := map[string]string{"Accept-Language": lang, middleware.TokenHeader: h.token}
		code, raw := h.rawSyncRequest(http.MethodGet, "/api/oauth2/pending/"+state, nil, headers)
		if expected := `{"status":"error","error":"` + want + `"}`; code != http.StatusOK || strings.TrimSpace(string(raw)) != expected {
			t.Errorf("pendência em %q = %d %s\nquer 200 %s", lang, code, raw, expected)
		}
		// Colar de novo devolve o mesmo desfecho, na língua de quem cola.
		code, raw = h.rawSyncRequest(http.MethodPost, "/api/oauth2/pending/"+state+"/paste", map[string]string{"url": "qualquer coisa"}, headers)
		if expected := `{"status":"error","error":"` + want + `"}`; code != http.StatusOK || strings.TrimSpace(string(raw)) != expected {
			t.Errorf("colar de novo em %q = %d %s\nquer 200 %s", lang, code, raw, expected)
		}
	}
}

// O redirect_uri usa o endereço da escuta (127.0.0.1:<porta>) e não o Host do
// pedido, pois provedores aceitam loopback IP sem cadastrar a porta.
func TestCallbackUsesListenerAddressNotHost(t *testing.T) {
	h, _ := harnessOAuth(t)
	_, port, err := net.SplitHostPort(h.srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	want := "http://127.0.0.1:" + port + "/oauth2/callback"
	send := func(path string, body any, out any) {
		t.Helper()
		b, _ := json.Marshal(body)
		r, err := http.NewRequest(http.MethodPost, h.srv.URL+path, strings.NewReader(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		// O mesmo servidor, chamado pelo nome.
		r.Host = "localhost:" + port
		r.Header.Set(middleware.TokenHeader, h.token)
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST %s por localhost = %d", path, resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}

	body := map[string]any{"auth": codeAuth("http://127.0.0.1:1", "")}
	var state dto.TokenState
	send("/api/oauth2/token/status", body, &state)
	if state.RedirectURI != want {
		t.Errorf("redirectUri do estado = %q, quer %q", state.RedirectURI, want)
	}
	var acquired dto.AcquiredToken
	send("/api/oauth2/token", body, &acquired)
	u, err := url.Parse(acquired.AuthURL)
	if err != nil || u.Query().Get("redirect_uri") != want {
		t.Errorf("redirect_uri da URL de autorização = %q (%v), quer %q", u.Query().Get("redirect_uri"), err, want)
	}
}

// Execute fluxo com navegador sem token guardado deve orientar o usuário a
// autorizar pela aba de autenticação, sem expor o erro interno nem chamar o provedor.
func TestRunWithoutBrowserFlowTokenPromptsUser(t *testing.T) {
	prov := newFakeProvider(t)
	h, _ := harnessOAuth(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo", "auth": codeAuth(prov.srv.URL, "")})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "method": "GET", "url": "http://127.0.0.1:1/x"})

	phrases := map[string]string{
		"":   `não há token guardado para esta configuração: use "Obter token" na aba de autenticação para autorizar pelo navegador`,
		"en": `no token stored for this configuration: use "Get token" in the authentication tab to authorize in the browser`,
		"es": `no hay ningún token guardado para esta configuración: usa «Obtener token» en la pestaña de autenticación para autorizar en el navegador`,
	}
	for lang, want := range phrases {
		code, raw := h.rawSyncRequest(http.MethodPost, "/api/requests/"+req+"/run", map[string]any{"saveHistory": false},
			map[string]string{"Accept-Language": lang, middleware.TokenHeader: h.token})
		var response struct {
			Status int    `json:"status"`
			Error  string `json:"error"`
		}
		if err := json.Unmarshal(raw, &response); err != nil {
			t.Fatalf("execução em %q = %d %s", lang, code, raw)
		}
		if code != http.StatusOK || response.Status != 0 || !strings.Contains(response.Error, want) {
			t.Errorf("execução em %q = %d, status %d, erro %q\nquer o erro com %q", lang, code, response.Status, response.Error, want)
		}
		if strings.Contains(response.Error, "auth: é preciso autorizar pelo navegador") {
			t.Errorf("execução em %q trouxe o erro cru do gerente de tokens: %q", lang, response.Error)
		}
	}
	if n := prov.pedidos.Load(); n != 0 {
		t.Errorf("%d pedidos de token ao provedor, quer nenhum", n)
	}
}
