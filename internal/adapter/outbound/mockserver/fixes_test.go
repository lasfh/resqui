package mockserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A autoridade sai do caminho também numa URL sem esquema: o caminho vai para
// o contexto da IA e para o mock gerado, e não pode levar usuário, senha nem
// host.
func TestPathStripsAuthorityWithoutScheme(t *testing.T) {
	cases := map[string]string{
		"admin:S3nh4Real@intranet.corp/ws/login":  "/ws/login",
		"admin:S3nh4Real@intranet.corp":           "/",
		"admin@intranet.corp/x/":                  "/x",
		"//admin:VAZOU@h/x":                       "/x",
		"//intranet.corp/api/itens?q=1":           "/api/itens",
		"//intranet.corp":                         "/",
		"{{usuario}}:{{senha}}@{{host}}/pedidos":  "/pedidos",
		"  admin:senha@intranet.corp/a/b#frag  ":  "/a/b",
		"https://admin:senha@intranet.corp/ws/x":  "/ws/x",
		"pedidos?email=alguem@exemplo.com":        "/pedidos",
		"/usuarios/@me":                           "/usuarios/@me",
		"api/usuarios/fulano@exemplo.com/pedidos": "/api/usuarios/fulano@exemplo.com/pedidos",
	}
	for url, want := range cases {
		got := Path(url)
		if got != want {
			t.Errorf("Path(%q) = %q, want %q", url, got, want)
		}
		for _, leaked := range []string{"S3nh4Real", "VAZOU", "senha", "intranet.corp", "{{host}}"} {
			if strings.Contains(got, leaked) {
				t.Errorf("Path(%q) = %q leaks %q", url, got, leaked)
			}
		}
	}
}

// O manipulador recebe o host do pedido em req.headers: o net/http o tira do
// mapa de headers e o põe em r.Host.
func TestCodeMockReceivesHost(t *testing.T) {
	e := &testExecutor{result: Result{Response: nil}}
	m := managerWithCode(t, e, true)
	r := httptest.NewRequest(http.MethodPost, "/produtos/42", strings.NewReader("{}"))
	r.Host = "127.0.0.1:3999"
	r.Header.Set("X-A", "1")
	m.serve(httptest.NewRecorder(), r, "c1")
	if len(e.requests) != 1 {
		t.Fatalf("o executor recebeu %d pedidos", len(e.requests))
	}
	hosts := 0
	for _, h := range e.requests[0].Headers {
		if strings.EqualFold(h[0], "Host") {
			hosts++
			if h[1] != "127.0.0.1:3999" {
				t.Errorf("host = %q", h[1])
			}
		}
	}
	if hosts != 1 {
		t.Errorf("o host veio %d vezes em %v", hosts, e.requests[0].Headers)
	}
}
