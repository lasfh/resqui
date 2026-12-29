package middleware

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// locales são os três que a API fala, para os testes que conferem a mesma
// recusa em cada um.
var locales = []i18n.Locale{i18n.PtBR, i18n.En, i18n.Es}

// nextHandler é o handler de dentro nos testes: conta as vezes em que o
// middleware deixou passar, guarda o pedido que chegou e responde 200.
type nextHandler struct {
	calls int
	req   *http.Request
}

func (n *nextHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n.calls++
	n.req = r
	w.WriteHeader(http.StatusOK)
}

// serve passa um pedido pelo middleware e devolve a resposta gravada e o
// handler de dentro, para o teste ver se o pedido chegou até ele.
func serve(mw func(http.Handler) http.Handler, r *http.Request) (*httptest.ResponseRecorder, *nextHandler) {
	inner := &nextHandler{}
	rec := httptest.NewRecorder()
	mw(inner).ServeHTTP(rec, r)
	return rec, inner
}

// withLocale devolve o pedido com o idioma l no contexto, como Locale o
// deixaria.
func withLocale(r *http.Request, l i18n.Locale) *http.Request {
	return r.WithContext(i18n.WithLocale(r.Context(), l))
}

// responseError lê o {"error": "..."} de uma recusa, conferindo o status, o
// tipo, o Content-Language e o Vary que toda resposta de erro leva.
func responseError(t *testing.T, rec *httptest.ResponseRecorder, status int, l i18n.Locale) string {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, quer %d (corpo %s)", rec.Code, status, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Content-Language"); got != string(l) {
		t.Errorf("Content-Language = %q, quer %q", got, l)
	}
	if got := rec.Header().Values("Vary"); !strings.Contains(strings.Join(got, ","), "Accept-Language") {
		t.Errorf("Vary = %q, sem Accept-Language", got)
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("a resposta não é o JSON de erro: %v\n%s", err, rec.Body.String())
	}
	return body.Error
}

// logRecorder é um slog.Handler que guarda o que foi logado, para o teste
// conferir o nível, a mensagem e os campos.
type logRecorder struct {
	mu      sync.Mutex
	records []slog.Record
}

func (l *logRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (l *logRecorder) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, r.Clone())
	return nil
}

func (l *logRecorder) WithAttrs([]slog.Attr) slog.Handler { return l }

func (l *logRecorder) WithGroup(string) slog.Handler { return l }

// all devolve uma cópia do que foi logado até agora.
func (l *logRecorder) all() []slog.Record {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.records)
}

// fieldsOf devolve os atributos de um registro, pelo nome.
func fieldsOf(r slog.Record) map[string]any {
	fields := map[string]any{}
	r.Attrs(func(a slog.Attr) bool {
		fields[a.Key] = a.Value.Any()
		return true
	})
	return fields
}
