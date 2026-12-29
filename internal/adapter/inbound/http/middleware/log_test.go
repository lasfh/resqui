package middleware

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// O log registra os pedidos à API — o método e o caminho, sem a consulta e sem
// o segmento secreto —, e mais nada. O pedido sempre segue adiante.
func TestLoggingRecordsMethodAndPath(t *testing.T) {
	cases := []struct {
		method, target string
		path           string // o que vai para o log; vazio: nada é registrado
	}{
		{http.MethodGet, "/api/collections", "/api/collections"},
		{http.MethodPost, "/api/run", "/api/run"},
		// A consulta não vai para o log: é onde o token pode vir.
		{http.MethodGet, "/api/collections?token=segredo-de-teste&lang=es", "/api/collections"},
		{http.MethodGet, "/api/oauth2/pending/state-secreto", "/api/oauth2/pending/•••"},
		// A interface e os arquivos dela não são registrados.
		{http.MethodGet, "/", ""},
		{http.MethodGet, "/assets/app.js", ""},
		{http.MethodGet, "/oauth2/callback?state=x", ""},
		{http.MethodGet, "/api", ""},
	}
	for _, c := range cases {
		t.Run(c.method+" "+c.target, func(t *testing.T) {
			var g logRecorder
			rec, inner := serve(Logging(slog.New(&g)), httptest.NewRequest(c.method, c.target, nil))
			if inner.calls != 1 || rec.Code != http.StatusOK {
				t.Fatalf("o pedido não passou: status %d", rec.Code)
			}
			logged := g.all()
			if c.path == "" {
				if len(logged) != 0 {
					t.Errorf("registrou %d vez(es) o que não é da API", len(logged))
				}
				return
			}
			if len(logged) != 1 {
				t.Fatalf("%d registros, quer 1", len(logged))
			}
			if logged[0].Level != slog.LevelDebug || logged[0].Message != "requisição" {
				t.Errorf("registro = %s %q", logged[0].Level, logged[0].Message)
			}
			fields := fieldsOf(logged[0])
			if len(fields) != 2 || fields["method"] != c.method || fields["path"] != c.path {
				t.Errorf("campos = %v, quer method %q e path %q", fields, c.method, c.path)
			}
		})
	}
}

// O segredo que vem no caminho ou na consulta não aparece em parte alguma do
// que é escrito no log.
func TestLoggingRedactsSecrets(t *testing.T) {
	var out strings.Builder
	log := slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))
	for _, target := range []string{
		"/api/oauth2/pending/SEGREDO-1/paste",
		"/api/collections?token=SEGREDO-4",
	} {
		serve(Logging(log), httptest.NewRequest(http.MethodGet, target, nil))
	}
	if strings.Contains(out.String(), "SEGREDO") {
		t.Errorf("um segredo foi para o log:\n%s", out.String())
	}
	for _, want := range []string{
		"path=/api/oauth2/pending/•••/paste", "path=/api/collections",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("log sem %q:\n%s", want, out.String())
		}
	}
}

// Sem logger o middleware some: o pedido passa e nada quebra.
func TestLoggingWithoutLogger(t *testing.T) {
	rec, inner := serve(Logging(nil), httptest.NewRequest(http.MethodGet, "/api/collections", nil))
	if inner.calls != 1 || rec.Code != http.StatusOK {
		t.Errorf("sem logger o pedido não passou: status %d", rec.Code)
	}
}

// redactPathForLog troca só o segmento que é credencial — o state de uma
// autorização pendente — e deixa o resto, que é o que diz qual rota foi
// chamada.
func TestRedactPathForLog(t *testing.T) {
	cases := map[string]string{
		"/api/oauth2/pending/abc":       "/api/oauth2/pending/•••",
		"/api/oauth2/pending/abc/paste": "/api/oauth2/pending/•••/paste",
		"/api/oauth2/pending/":          "/api/oauth2/pending/",
		"/api/oauth2/token":             "/api/oauth2/token",
		"/api/collections/c1/run":       "/api/collections/c1/run",
		"/":                             "/",
		"":                              "",
	}
	for input, want := range cases {
		if got := redactPathForLog(input); got != want {
			t.Errorf("redactPathForLog(%q) = %q, quer %q", input, got, want)
		}
	}
	if PendingOAuthPrefix != "/api/oauth2/pending/" {
		t.Errorf("o prefixo mudou: %q", PendingOAuthPrefix)
	}
}
