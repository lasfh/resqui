package middleware

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// fromOrigin monta um pedido com o header Origin dado (vazio não manda).
func fromOrigin(method, origin string) *http.Request {
	r := httptest.NewRequest(method, "/api/collections", nil)
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	return r
}

// corsHeaders são os que só a origem liberada recebe.
var corsHeaders = []string{
	"Access-Control-Allow-Origin", "Access-Control-Allow-Methods",
	"Access-Control-Allow-Headers", "Access-Control-Max-Age",
}

// Só as duas origens do Vite são liberadas, e só com a liberação ligada;
// nunca com curinga. A resposta sempre avisa aos caches que varia com a
// origem.
func TestCORSAllowsOnlyDevOrigins(t *testing.T) {
	cases := []struct {
		name    string
		dev     bool
		origin  string
		allowed bool
	}{
		{"site qualquer", true, "https://site-malicioso.example", false},
		{"outra porta local", true, "http://localhost:9999", false},
		{"vite por https", true, "https://localhost:5173", false},
		{"vite com barra no fim", true, "http://localhost:5173/", false},
		{"sem origem", true, "", false},
		{"vite em localhost", true, "http://localhost:5173", true},
		{"vite em 127.0.0.1", true, "http://127.0.0.1:5173", true},
		// Em produção o frontend é servido pelo próprio binário: mesma
		// origem, nenhum CORS a liberar.
		{"vite sem a liberação", false, "http://localhost:5173", false},
		{"site qualquer sem a liberação", false, "https://site-malicioso.example", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec, inner := serve(CORS(c.dev), fromOrigin(http.MethodGet, c.origin))
			// Quem barra a leitura é o navegador, por falta dos headers: o
			// pedido que não é preflight segue adiante de qualquer jeito.
			if inner.calls != 1 || rec.Code != http.StatusOK {
				t.Errorf("o GET não passou: status %d", rec.Code)
			}
			if got := rec.Header().Values("Vary"); !slices.Contains(got, "Origin") {
				t.Errorf("Vary = %q: sem Origin, um cache poderia servir a versão liberada a outra origem", got)
			}
			if !c.allowed {
				for _, name := range corsHeaders {
					if got := rec.Header().Get(name); got != "" {
						t.Errorf("%s = %q numa origem que não foi liberada", name, got)
					}
				}
				return
			}
			for name, want := range map[string]string{
				"Access-Control-Allow-Origin":      c.origin,
				"Access-Control-Allow-Credentials": "true",
				"Access-Control-Allow-Methods":     "GET, POST, PUT, PATCH, DELETE, OPTIONS",
				"Access-Control-Allow-Headers":     "Content-Type, Accept-Language, X-Resqui-Token, X-Resqui-Client",
				"Access-Control-Max-Age":           "600",
			} {
				if got := rec.Header().Get(name); got != want {
					t.Errorf("%s = %q, quer %q", name, got, want)
				}
			}
		})
	}
}

// Todo OPTIONS termina no CORS, sem corpo e sem chegar à rota: 204 para a
// origem liberada, 403 para qualquer outra.
func TestCORSHandlesPreflight(t *testing.T) {
	cases := []struct {
		name   string
		dev    bool
		origin string
		status int
	}{
		{"origem liberada", true, "http://localhost:5173", http.StatusNoContent},
		{"origem desconhecida", true, "https://site-malicioso.example", http.StatusForbidden},
		{"sem origem", true, "", http.StatusForbidden},
		{"vite sem a liberação", false, "http://127.0.0.1:5173", http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := fromOrigin(http.MethodOptions, c.origin)
			r.Header.Set("Access-Control-Request-Method", "POST")
			r.Header.Set("Access-Control-Request-Headers", "accept-language, x-resqui-token")
			rec, inner := serve(CORS(c.dev), r)
			if rec.Code != c.status {
				t.Errorf("preflight = %d, quer %d", rec.Code, c.status)
			}
			if inner.calls != 0 {
				t.Error("o preflight chegou à rota")
			}
			if rec.Body.Len() != 0 {
				t.Errorf("o preflight tem corpo: %q", rec.Body.String())
			}
			if got := rec.Header().Values("Vary"); !slices.Contains(got, "Origin") {
				t.Errorf("Vary = %q, sem Origin", got)
			}
			allowed := rec.Header().Get("Access-Control-Allow-Origin") != ""
			if allowed != (c.status == http.StatusNoContent) {
				t.Errorf("liberou = %v com status %d", allowed, rec.Code)
			}
		})
	}
}

// As duas formas das origens de desenvolvimento saem da mesma lista: a do
// header Origin, para o CORS, e a de host e porta, para o aperto de mão do
// WebSocket. Quem as recebe pode mexer na cópia sem estragar a lista.
func TestDevOrigins(t *testing.T) {
	origins, hosts := DevOrigins(), DevHosts()
	if !slices.Equal(origins, []string{"http://localhost:5173", "http://127.0.0.1:5173"}) {
		t.Errorf("origens = %q", origins)
	}
	if !slices.Equal(hosts, []string{"localhost:5173", "127.0.0.1:5173"}) {
		t.Errorf("hosts = %q", hosts)
	}
	for i, host := range hosts {
		if origins[i] != "http://"+host {
			t.Errorf("as duas formas se desencontraram: %q e %q", origins[i], host)
		}
	}

	origins[0], hosts[0] = "http://evil.example", "evil.example"
	if DevOrigins()[0] != "http://localhost:5173" || DevHosts()[0] != "localhost:5173" {
		t.Error("mexer na lista devolvida mudou a do pacote")
	}
	if rec, _ := serve(CORS(true), fromOrigin(http.MethodGet, "http://evil.example")); rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("a origem posta na lista devolvida foi liberada")
	}
}
