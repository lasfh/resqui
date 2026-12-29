package script

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type recorder struct {
	errs     map[string]error
	calls    []string
	received []context.Context
}

func (a *recorder) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	a.calls = append(a.calls, call)
	a.received = append(a.received, ctx)
	method, _, _ := strings.Cut(call, " ")
	return a.errs[method]
}

// singleWriter garante que WriteHeader seja chamado uma única vez por resposta.
type singleWriter struct {
	http.ResponseWriter
	writes int
}

func (u *singleWriter) WriteHeader(status int) {
	u.writes++
	u.ResponseWriter.WriteHeader(status)
}

func (u *singleWriter) Write(b []byte) (int, error) {
	if u.writes == 0 {
		u.writes++
	}
	return u.ResponseWriter.Write(b)
}

// Unwrap permite que http.ResponseController alcance Flush e prazos de escrita.
func (u *singleWriter) Unwrap() http.ResponseWriter { return u.ResponseWriter }

func appErr(kind apperr.Kind, text string) error { return apperr.Fail(kind, errors.New(text)) }

const (
	malformed       = `{"code":`
	unknownField    = `{"nome":"x"}`
	errEOF          = `{"error":"corpo inválido: unexpected EOF"}`
	errUnknownField = `{"error":"corpo inválido: json: unknown field \"nome\""}`
	errEmpty        = `{"error":"corpo inválido: EOF"}`
	errTooLarge     = `{"error":"o corpo passa do limite de 5 MiB"}`
)

func fillToLimit(before, after string, n int) string {
	return before + strings.Repeat("a", n-len(before)-len(after)) + after
}

type testCase struct {
	name      string
	serve     func(*Handler, http.ResponseWriter, *http.Request)
	method    string
	body      string
	locale    i18n.Locale
	result    *dto.CheckResult
	names     []string
	nilNames  bool
	errs      map[string]error
	status    int
	wantBody  string
	wantCalls []string
}

func runCases(t *testing.T, cases []testCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeScriptService{recorder: &recorder{errs: c.errs}, result: c.result, names: c.names, nilNames: c.nilNames}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body))
			// Rotas de script ignoram o cliente; o header MCP não deve alterar nada.
			r.Header.Set(handler.ClientHeader, handler.ClientMCP)
			if c.locale != "" {
				r = r.WithContext(i18n.WithLocale(r.Context(), c.locale))
			}
			rec := httptest.NewRecorder()
			w := &singleWriter{ResponseWriter: rec}
			c.serve(h, w, r)

			if rec.Code != c.status {
				t.Errorf("status = %d, quer %d", rec.Code, c.status)
			}
			if w.writes != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.writes)
			}
			if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
			}
			lang := ""
			if c.status >= 400 {
				lang = string(cmp.Or(c.locale, i18n.PtBR))
			}
			if got := rec.Header().Get("Content-Language"); got != lang {
				t.Errorf("Content-Language = %q, quer %q", got, lang)
			}
			if got, want := rec.Header().Values("Vary"), lang != ""; (len(got) == 1 && got[0] == "Accept-Language") != want || (!want && len(got) != 0) {
				t.Errorf("Vary = %q; quer Accept-Language só na resposta de erro", got)
			}
			if !slices.Equal(svc.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu\n  %s\nquer\n  %s", strings.Join(svc.calls, "\n  "), strings.Join(c.wantCalls, "\n  "))
			}
			want := 0
			if c.status == http.StatusInternalServerError {
				want = 1
			}
			if got := strings.Count(log.String(), "\n"); got != want {
				t.Errorf("%d registros no log, quer %d:\n%s", got, want, log.String())
			}
		})
	}
}
