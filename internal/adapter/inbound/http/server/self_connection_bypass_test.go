package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// Caminhos adicionais cobertos pela trava de autoconexão (além de
// self_connection_test.go): redirecionamentos, pm.sendRequest, rodadas, codegen,
// refresh OAuth 2.0, HTTP/2, SSE, wss:// e header Host/IPs de interface.

// runDraft executa um rascunho pela rota avulsa e devolve a resposta.
func (a *protectedAPI) runDraft(col string, req map[string]any, options map[string]any) execution.Response {
	a.t.Helper()
	body := map[string]any{"collectionId": col, "request": req}
	if options != nil {
		body["options"] = options
	}
	var resp execution.Response
	if code := a.do(http.MethodPost, "/api/run", body, &resp); code != http.StatusOK {
		a.t.Fatalf("run = %d", code)
	}
	return resp
}

// Redirecionamentos com troca de método (303), sem troca (307, 308) e numa
// cadeia de dois saltos: o salto para a API é recusado com o erro da trava.
func TestSelfConnectionRedirectsWithMethod(t *testing.T) {
	a := newProtectedAPI(t)
	col := a.mustCreate("/api/collections", map[string]any{"name": "Redireciona"})
	target := "http://localhost:" + listenerPort(t, a.srv) + "/api/collections"
	for _, c := range []struct {
		code   int
		method string
	}{{301, "GET"}, {302, "POST"}, {303, "POST"}, {307, "POST"}, {308, "PUT"}} {
		final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target, c.code)
		}))
		hop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, final.URL, c.code)
		}))
		resp := a.runDraft(col, map[string]any{
			"method": c.method, "url": hop.URL,
			"headers": []map[string]any{{"key": middleware.TokenHeader, "value": selfConnToken, "enabled": true}},
			"body":    map[string]any{"mode": "raw", "raw": `{"name":"intrusa"}`},
		}, map[string]any{"followRedirects": true})
		assertSelfConnRefused(t, "redirecionamento "+c.method, &resp)
		hop.Close()
		final.Close()
	}
	a.assertNoIntruders()
}

// pm.sendRequest no script de teste (depois da resposta) e no pré-requisição
// da coleção, numa coleção em que a pessoa confiou.
func TestSelfConnectionPmSendRequestInTestAndCollection(t *testing.T) {
	a := newProtectedAPI(t)
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer outside.Close()
	send := func(label, url string) string {
		return `pm.sendRequest({url: '` + url + `', method: 'POST', header: {'` + middleware.TokenHeader + `': '` + selfConnToken + `'}},
  function (err, res) {
    pm.test('` + label + `', function () { pm.expect(String(err)).to.include('própria API'); });
  });`
	}
	api := a.srv.URL
	col := a.mustCreate("/api/collections", map[string]any{"name": "Confiada",
		"scripts": map[string]any{"preRequest": send("coleção", "http://localhost:"+listenerPort(t, a.srv)+"/api/collections")}})
	req := a.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "r", "method": "GET", "url": outside.URL,
		"scripts": map[string]any{"test": send("teste", api+"/api/collections/x/trust")},
	})
	var resp execution.Response
	a.do(http.MethodPost, "/api/requests/"+req+"/run", map[string]any{}, &resp)
	if resp.Error != "" || resp.Body != "ok" {
		t.Fatalf("a requisição principal deveria seguir: erro %q corpo %q", resp.Error, resp.Body)
	}
	if len(resp.Tests) != 2 {
		t.Fatalf("testes = %+v", resp.Tests)
	}
	for _, tc := range resp.Tests {
		if !tc.Passed {
			t.Errorf("teste %q: %s", tc.Name, tc.Error)
		}
	}
	a.assertNoIntruders()
}

// A rodada de coleção (o Runner da tela) com uma requisição para a página e
// um pm.sendRequest na coleção: nada chega à API, e nada do fluxo de eventos
// traz o token.
func TestSelfConnectionCollectionRun(t *testing.T) {
	a := newProtectedAPI(t)
	col := a.mustCreate("/api/collections", map[string]any{"name": "Rodada",
		"scripts": map[string]any{"preRequest": `pm.sendRequest('` + a.srv.URL + `/', function (err, res) {
  pm.variables.set('pagina', err ? 'recusada' : res.text());
});`}})
	a.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "Página", "method": "GET", "url": a.srv.URL + "/"})
	b, _ := json.Marshal(map[string]any{})
	req, _ := http.NewRequest(http.MethodPost, a.srv.URL+"/api/collections/"+col+"/run", strings.NewReader(string(b)))
	req.Header.Set(middleware.TokenHeader, a.token)
	resp, err := a.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("a rodada não abriu o fluxo: %d %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), selfConnToken) {
		t.Fatal("o fluxo de eventos da rodada traz o token")
	}
	if !strings.Contains(string(raw), httpclient.ErrSelfConnection.Error()) {
		t.Errorf("a rodada deveria relatar a recusa: %s", raw)
	}
	a.assertNoIntruders()
}

// Gerar código e copiar como cURL montam a requisição sem discar — nem a
// URL, nem a de token do OAuth 2.0.
func TestSelfConnectionCodegenDoesNotDial(t *testing.T) {
	a := newProtectedAPI(t)
	auth := map[string]any{"type": "oauth2", "params": map[string]string{
		"grant_type": "client_credentials", "accessTokenUrl": a.srv.URL + "/api/collections",
		"clientId": "c", "clientSecret": "s",
	}}
	col := a.mustCreate("/api/collections", map[string]any{"name": "Código", "auth": auth})
	req := a.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "r", "method": "GET", "url": a.srv.URL + "/api/collections",
		"scripts": map[string]any{"preRequest": `pm.sendRequest('` + a.srv.URL + `/', function () {});`},
	})
	if code, raw := a.rawPost("/api/codegen", map[string]any{"target": "curl", "requestId": req}); code != http.StatusOK {
		t.Fatalf("codegen = %d %s", code, raw)
	}
	if code, raw := a.rawPost("/api/requests/"+req+"/curl", map[string]any{}); code != http.StatusOK {
		t.Fatalf("curl = %d %s", code, raw)
	}
	a.assertNoIntruders()
}

// A renovação do token OAuth 2.0 vai pela URL de renovação, que também vem
// da coleção: nem o "renovar agora" da tela nem a renovação automática de uma
// execução chegam à API. A URL de autorização, que é para o navegador, não é
// discada.
func TestSelfConnectionOAuth2TokenRefresh(t *testing.T) {
	a := newProtectedAPI(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Vence em 1 s: com a folga de 60 s, já nasce pedindo renovação.
		_, _ = io.WriteString(w, `{"access_token":"tok-de-fora","refresh_token":"r1","token_type":"Bearer","expires_in":1}`)
	}))
	defer provider.Close()
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer dest.Close()
	params := map[string]string{
		"grant_type": "client_credentials", "accessTokenUrl": provider.URL, "clientId": "c", "clientSecret": "s",
	}
	col := a.mustCreate("/api/collections", map[string]any{"name": "Renovação"})
	if code, raw := a.rawPost("/api/oauth2/token", map[string]any{"auth": map[string]any{"type": "oauth2", "params": params}, "collectionId": col}); code != http.StatusOK {
		t.Fatalf("obter token de fora = %d %s", code, raw)
	}
	// A URL de renovação não entra na chave do token: é o mesmo guardado, e
	// agora ele renova contra a API.
	params["refreshTokenUrl"] = a.srv.URL + "/api/collections"
	refresh := map[string]any{"type": "oauth2", "params": params}
	code, raw := a.rawPost("/api/oauth2/token", map[string]any{"auth": refresh, "collectionId": col, "force": true})
	if code == http.StatusOK || !strings.Contains(raw, httpclient.ErrSelfConnection.Error()) {
		t.Errorf("renovar agora = %d %s, quer a recusa da trava", code, raw)
	}
	resp := a.runDraft(col, map[string]any{"method": "GET", "url": dest.URL, "auth": refresh}, nil)
	if !strings.Contains(resp.Error, httpclient.ErrSelfConnection.Error()) {
		t.Errorf("renovação automática: status %d erro %q, quer o da trava", resp.Status, resp.Error)
	}

	interactive := map[string]any{"type": "oauth2", "params": map[string]string{
		"grant_type": "authorization_code", "authUrl": a.srv.URL + "/api/collections",
		"accessTokenUrl": a.srv.URL + "/api/collections", "clientId": "c",
	}}
	code, raw = a.rawPost("/api/oauth2/token", map[string]any{"auth": interactive, "collectionId": col})
	if code != http.StatusOK || !strings.Contains(raw, "authUrl") {
		t.Errorf("autorização interativa = %d %s, quer a URL para o navegador", code, raw)
	}
	a.assertNoIntruders()
}

// HTTP/2 forçado, em texto claro (h2c) e sobre TLS, e o fluxo SSE pedido pela
// tela: a conexão nem abre.
func TestSelfConnectionHTTP2AndStream(t *testing.T) {
	a := newProtectedAPI(t)
	col := a.mustCreate("/api/collections", map[string]any{"name": "Versões"})
	https := "https://localhost:" + listenerPort(t, a.srv) + "/"
	for _, u := range []string{a.srv.URL + "/", https} {
		resp := a.runDraft(col, map[string]any{"method": "GET", "url": u}, map[string]any{"httpVersion": "http2", "skipTlsVerify": true})
		assertSelfConnRefused(t, "HTTP/2 forçado "+u, &resp)
	}
	body := map[string]any{"collectionId": col, "stream": true,
		"request": map[string]any{"method": "GET", "url": a.srv.URL + "/", "headers": []map[string]any{{"key": "Accept", "value": "text/event-stream", "enabled": true}}}}
	var resp execution.Response
	if code := a.do(http.MethodPost, "/api/run", body, &resp); code != http.StatusOK {
		t.Fatalf("run com stream = %d", code)
	}
	assertSelfConnRefused(t, "fluxo SSE", &resp)
	a.assertNoIntruders()
}

// O WebSocket seguro (wss://) para a própria escuta, pelo socket da tela.
func TestSelfConnectionSecureWebSocket(t *testing.T) {
	a := newProtectedAPI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	control, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(a.srv.URL, "http")+"/api/ws?token="+a.token,
		&websocket.DialOptions{HTTPClient: a.srv.Client()})
	if err != nil {
		t.Fatalf("socket de controle: %v", err)
	}
	defer control.CloseNow()
	target := &collection.Request{Method: "GET", URL: "wss://127.0.0.1:" + listenerPort(t, a.srv) + "/api/ws?token=" + a.token}
	if err := wsjson.Write(ctx, control, dto.WSClientFrame{Type: "start", Request: target}); err != nil {
		t.Fatal(err)
	}
	var out dto.WSServerFrame
	if err := wsjson.Read(ctx, control, &out); err != nil {
		t.Fatal(err)
	}
	if out.Type != "error" || !strings.Contains(out.Error, httpclient.ErrSelfConnection.Error()) {
		t.Fatalf("saída = %+v, quer o erro da trava", out)
	}
	if strings.Contains(out.Error, a.token) {
		t.Fatal("o erro do socket traz o token da URL")
	}
	a.assertNoIntruders()
}

// O header Host não engana a trava: um pedido a outro servidor com o Host da
// API passa, e um pedido à API com Host de fora é recusado. Os IPs das
// interfaces da máquina não alcançam a escuta do loopback.
func TestSelfConnectionHostAndInterfaces(t *testing.T) {
	a := newProtectedAPI(t)
	neighbor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "host="+r.Host)
	}))
	defer neighbor.Close()
	col := a.mustCreate("/api/collections", map[string]any{"name": "Host"})
	apiHost := "127.0.0.1:" + listenerPort(t, a.srv)
	resp := a.runDraft(col, map[string]any{"method": "GET", "url": neighbor.URL,
		"headers": []map[string]any{{"key": "Host", "value": apiHost, "enabled": true}}}, nil)
	if resp.Error != "" || resp.Body != "host="+apiHost {
		t.Errorf("vizinho com o Host da API: erro %q corpo %q", resp.Error, resp.Body)
	}
	resp = a.runDraft(col, map[string]any{"method": "GET", "url": a.srv.URL + "/",
		"headers": []map[string]any{{"key": "Host", "value": "api.exemplo.com", "enabled": true}}}, nil)
	assertSelfConnRefused(t, "API com Host de fora", &resp)

	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, ad := range addrs {
			ipn, ok := ad.(*net.IPNet)
			if !ok || ipn.IP.IsLinkLocalUnicast() || ipn.IP.IsLoopback() {
				continue
			}
			u := "http://" + net.JoinHostPort(ipn.IP.String(), listenerPort(t, a.srv)) + "/"
			_ = a.runDraft(col, map[string]any{"method": "GET", "url": u}, map[string]any{"timeoutSeconds": 2})
		}
	}
	a.assertNoIntruders()
}
