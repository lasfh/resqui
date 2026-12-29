package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Toda resposta que passa por aqui leva os dois headers, sirva o que servir —
// a página, um arquivo estático, um JSON —, e o pedido segue adiante.
func TestSecurityHeaders(t *testing.T) {
	for _, path := range []string{"/", "/api/health", "/assets/app.js"} {
		rec, inner := serve(SecurityHeaders, httptest.NewRequest(http.MethodGet, path, nil))
		if inner.calls != 1 || rec.Code != http.StatusOK {
			t.Errorf("%s não passou: status %d", path, rec.Code)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q, quer nosniff", path, got)
		}
		if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("%s: Referrer-Policy = %q, quer no-referrer", path, got)
		}
	}
}

// Os headers valem também para a resposta que a camada de dentro recusa.
func TestSecurityHeadersOnInnerRejection(t *testing.T) {
	rec := httptest.NewRecorder()
	SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/collections", nil))
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("recusa de dentro = %d com headers %v", rec.Code, rec.Header())
	}
}
