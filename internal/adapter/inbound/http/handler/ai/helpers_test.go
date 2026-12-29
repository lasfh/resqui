package ai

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
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	svcai "github.com/lasfh/resqui/internal/application/ai"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type recorder struct {
	errs     map[string]error
	calls    []string
	contexts []context.Context
	canceled []bool
}

func (r *recorder) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	r.contexts = append(r.contexts, ctx)
	r.canceled = append(r.canceled, ctx.Err() != nil)
	method, _, _ := strings.Cut(call, " ")
	return r.errs[method]
}

// singleResponse garante que o handler escreva o status exatamente uma vez.
type singleResponse struct {
	http.ResponseWriter
	count int
}

func (s *singleResponse) WriteHeader(status int) {
	s.count++
	s.ResponseWriter.WriteHeader(status)
}

func (s *singleResponse) Write(b []byte) (int, error) {
	if s.count == 0 {
		s.count++
	}
	return s.ResponseWriter.Write(b)
}

// Unwrap permite que http.ResponseController alcance Flush e SetWriteDeadline.
func (s *singleResponse) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func failErr(kind apperr.Kind, text string) error { return apperr.Fail(kind, errors.New(text)) }

func aiFailErr(kind string, errKind apperr.Kind) *svcai.Error {
	return &svcai.Error{Err: apperr.Fail(errKind, svcai.ErrUnavailable), Kind: kind}
}

const (
	reasonPt = "a integração com a IA não está disponível neste servidor"
	reasonEn = "the AI integration is not available on this server"
	reasonEs = "la integración con la IA no está disponible en este servidor"
)

const (
	malformedJSON       = `{"model":`
	unknownFieldJSON    = `{"nome":"x"}`
	eofErrJSON          = `{"error":"corpo inválido: unexpected EOF"}`
	emptyErrJSON        = `{"error":"corpo inválido: EOF"}`
	unknownFieldErrJSON = `{"error":"corpo inválido: json: unknown field \"nome\""}`
	tooLargeErrJSON     = `{"error":"o corpo passa do limite de 5 MiB"}`
	mcpErrJSON          = `{"error":"o cliente MCP não pode usar a integração com a IA"}`
)

func mcpForbidden() error {
	return failErr(apperr.Forbidden, "o cliente MCP não pode usar a integração com a IA")
}

var oversizedBody = `{"model":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`

// withPadding adiciona padding após o JSON válido para ultrapassar limit em 1 byte.
func withPadding(body string, limit int) string {
	return body + strings.Repeat(" ", limit-len(body)+1)
}

type testCase struct {
	name    string
	handle  func(*Handler, http.ResponseWriter, *http.Request)
	method  string
	id      string
	query   string
	body    string
	fromMCP bool
	locale  i18n.Locale
	errs    map[string]error
	empty   bool

	status    int
	wantBody  string
	wantCalls []string
}

func buildHandler(r *recorder, empty bool, log *bytes.Buffer) *Handler {
	return NewHandler(&fakeService{recorder: r, empty: empty}, &fakeGeneration{recorder: r, empty: empty},
		&fakeChat{recorder: r, empty: empty}, slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})), time.Second)
}

func runCases(t *testing.T, cases []testCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := &recorder{errs: c.errs}
			var log bytes.Buffer
			h := buildHandler(rec, c.empty, &log)

			r := httptest.NewRequest(c.method, "/"+c.query, strings.NewReader(c.body))
			r.SetPathValue("id", c.id)
			if c.fromMCP {
				r.Header.Set(handler.ClientHeader, handler.ClientMCP)
			}
			if c.locale != "" {
				r = r.WithContext(i18n.WithLocale(r.Context(), c.locale))
			}
			rr := httptest.NewRecorder()
			w := &singleResponse{ResponseWriter: rr}
			c.handle(h, w, r)

			if rr.Code != c.status {
				t.Errorf("status = %d, quer %d", rr.Code, c.status)
			}
			if w.count != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.count)
			}
			if got := strings.TrimSuffix(rr.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			headers := rr.Result().Header
			contentType := ""
			if c.wantBody != "" {
				contentType = "application/json; charset=utf-8"
			}
			if got := headers.Get("Content-Type"); got != contentType {
				t.Errorf("Content-Type = %q, quer %q", got, contentType)
			}
			locale := ""
			if c.status >= 400 {
				locale = string(cmp.Or(c.locale, i18n.PtBR))
			}
			if got := headers.Get("Content-Language"); got != locale {
				t.Errorf("Content-Language = %q, quer %q", got, locale)
			}
			if got, want := headers.Values("Vary"), locale != ""; (len(got) == 1 && got[0] == "Accept-Language") != want || (!want && len(got) != 0) {
				t.Errorf("Vary = %q; quer Accept-Language só na resposta de erro", got)
			}
			if !slices.Equal(rec.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu\n  %s\nquer\n  %s", strings.Join(rec.calls, "\n  "), strings.Join(c.wantCalls, "\n  "))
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
