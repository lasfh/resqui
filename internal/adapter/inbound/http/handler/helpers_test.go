package handler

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

var locales = []i18n.Locale{i18n.PtBR, i18n.En, i18n.Es}

func newRequest(method, body string, l i18n.Locale) *http.Request {
	r := httptest.NewRequest(method, "/api/x", strings.NewReader(body))
	return r.WithContext(i18n.WithLocale(r.Context(), l))
}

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
func (l *logRecorder) WithGroup(string) slog.Handler      { return l }

func (l *logRecorder) all() []slog.Record {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.records)
}

func fieldsOf(r slog.Record) map[string]any {
	fields := map[string]any{}
	r.Attrs(func(a slog.Attr) bool {
		fields[a.Key] = a.Value.Any()
		return true
	})
	return fields
}
