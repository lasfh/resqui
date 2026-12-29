package middleware

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// serverChain compõe os seis middlewares como o comentário do pacote
// diz que o servidor os compõe, com a liberação de desenvolvimento ligada.
func serverChain(log *slog.Logger, inner http.Handler) http.Handler {
	return Locale(HostCheck(nil)(SecurityHeaders(CORS(true)(Auth(testSecret)(Logging(log)(inner))))))
}

// A ordem do comentário do pacote, conferida no que ela decide: o Host ruim
// é recusado antes de tudo, o preflight é respondido antes do token, o token
// antes da rota, e só o que passou pelas defesas vai para o log.
func TestMiddlewareOrder(t *testing.T) {
	send := func(t *testing.T, r *http.Request) (*httptest.ResponseRecorder, *nextHandler, []slog.Record) {
		t.Helper()
		var g logRecorder
		inner := &nextHandler{}
		rec := httptest.NewRecorder()
		serverChain(slog.New(&g), inner).ServeHTTP(rec, r)
		return rec, inner, g.all()
	}
	localReq := func(method, target string) *http.Request {
		r := httptest.NewRequest(method, target, nil)
		r.Host = "127.0.0.1:7378"
		return r
	}
	hasSecurityHeaders := func(rec *httptest.ResponseRecorder) bool {
		return rec.Header().Get("X-Content-Type-Options") == "nosniff" && rec.Header().Get("Referrer-Policy") == "no-referrer"
	}

	t.Run("o Host ruim é recusado antes de tudo, já no idioma do pedido", func(t *testing.T) {
		// Nem o token certo nem ser um preflight de origem liberada salva o
		// pedido que chegou por um nome que não é daqui.
		r := httptest.NewRequest(http.MethodOptions, "/api/collections?token="+testSecret, nil)
		r.Host = "rebind.evil.com"
		r.Header.Set("Origin", "http://localhost:5173")
		r.Header.Set("Accept-Language", "es")
		rec, inner, logged := send(t, r)
		want := "host no reconocido: rebind.evil.com (usa localhost o la dirección IP)"
		if got := responseError(t, rec, http.StatusMisdirectedRequest, i18n.Es); got != want {
			t.Errorf("erro = %q, quer %q", got, want)
		}
		if inner.calls != 0 || len(logged) != 0 {
			t.Errorf("o pedido recusado seguiu adiante: %d chamadas, %d registros", inner.calls, len(logged))
		}
		// A recusa do Host sai de fora dos cabeçalhos de segurança e do CORS.
		if hasSecurityHeaders(rec) || rec.Header().Get("Access-Control-Allow-Origin") != "" || slices.Contains(rec.Header().Values("Vary"), "Origin") {
			t.Errorf("a recusa do Host passou pelas camadas de dentro: %v", rec.Header())
		}
	})

	t.Run("o preflight é respondido antes do token", func(t *testing.T) {
		r := localReq(http.MethodOptions, "/api/collections")
		r.Header.Set("Origin", "https://site-malicioso.example")
		rec, inner, logged := send(t, r)
		if rec.Code != http.StatusForbidden || rec.Body.Len() != 0 {
			t.Errorf("preflight de origem desconhecida = %d %q, quer 403 sem corpo", rec.Code, rec.Body.String())
		}
		if !hasSecurityHeaders(rec) {
			t.Errorf("o preflight recusado saiu sem os cabeçalhos de segurança: %v", rec.Header())
		}

		r = localReq(http.MethodOptions, "/api/collections")
		r.Header.Set("Origin", "http://localhost:5173")
		allowedRec, allowedInner, allowedLogged := send(t, r)
		if allowedRec.Code != http.StatusNoContent || allowedRec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
			t.Errorf("preflight do Vite = %d com %v, quer 204 liberado", allowedRec.Code, allowedRec.Header())
		}
		if inner.calls+allowedInner.calls != 0 || len(logged)+len(allowedLogged) != 0 {
			t.Error("um preflight chegou à rota ou ao log")
		}
	})

	t.Run("sem o token a rota não é alcançada nem registrada", func(t *testing.T) {
		r := localReq(http.MethodGet, "/api/collections?lang=en")
		r.Header.Set("Origin", "http://localhost:5173")
		rec, inner, logged := send(t, r)
		want := "missing or invalid access token: send the X-Resqui-Token header"
		if got := responseError(t, rec, http.StatusUnauthorized, i18n.En); got != want {
			t.Errorf("erro = %q, quer %q", got, want)
		}
		if inner.calls != 0 || len(logged) != 0 {
			t.Errorf("o pedido sem token seguiu adiante: %d chamadas, %d registros", inner.calls, len(logged))
		}
		// A recusa do token já passou pelos cabeçalhos e pela origem.
		if !hasSecurityHeaders(rec) || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
			t.Errorf("a recusa do token saiu sem os cabeçalhos das camadas de fora: %v", rec.Header())
		}
		if got := rec.Header().Values("Vary"); !slices.Equal(got, []string{"Origin", "Accept-Language"}) {
			t.Errorf("Vary = %q, quer Origin e Accept-Language", got)
		}
	})

	t.Run("com o token o pedido chega à rota, no idioma dele, e é registrado", func(t *testing.T) {
		r := localReq(http.MethodGet, "/api/collections")
		r.Header.Set(TokenHeader, testSecret)
		r.Header.Set("Accept-Language", "es-MX")
		rec, inner, logged := send(t, r)
		if rec.Code != http.StatusOK || inner.calls != 1 || !hasSecurityHeaders(rec) {
			t.Fatalf("pedido com token = %d, %d chamadas, headers %v", rec.Code, inner.calls, rec.Header())
		}
		if got := i18n.FromContext(inner.req.Context()); got != i18n.Es {
			t.Errorf("idioma na rota = %q, quer %q", got, i18n.Es)
		}
		if len(logged) != 1 || fieldsOf(logged[0])["path"] != "/api/collections" {
			t.Errorf("log = %+v, quer o pedido registrado uma vez", logged)
		}
	})

	t.Run("a saúde responde sem token", func(t *testing.T) {
		rec, inner, _ := send(t, localReq(http.MethodGet, "/api/health"))
		if rec.Code != http.StatusOK || inner.calls != 1 {
			t.Errorf("/api/health sem token = %d", rec.Code)
		}
	})
}
