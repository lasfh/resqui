package codegen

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
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

const (
	targetsJSON       = `[{"id":"curl","label":"cURL","language":"shell"},{"id":"http","label":"HTTP","language":"http"}]`
	codeJSON          = `{"code":"curl 'https://api.exemplo.com'","language":"shell","warnings":["troque o caminho do arquivo"]}`
	codeNoWarningJSON = `{"code":"curl 'https://api.exemplo.com'","language":"shell"}`
	curlJSON          = `{"command":"curl 'https://api.exemplo.com'","notes":["troque o caminho do arquivo"]}`
	curlNoNoteJSON    = `{"command":"curl 'https://api.exemplo.com'"}`
)

type fakeService struct {
	errs       map[string]error
	calls      []string
	fetched    *collection.Request
	noWarnings bool
	seen       []string
	contexts   []context.Context
}

func (s *fakeService) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	method, _, _ := strings.Cut(call, " ")
	s.seen = append(s.seen, method)
	s.contexts = append(s.contexts, ctx)
	return s.errs[method]
}

func shortStr(value string) string {
	if len(value) > 100 {
		return fmt.Sprintf("(%d bytes)", len(value))
	}
	return fmt.Sprintf("%q", value)
}

func (s *fakeService) warnings() []string {
	if s.noWarnings {
		return nil
	}
	return []string{"troque o caminho do arquivo"}
}

func (s *fakeService) Targets(ctx context.Context) ([]dto.CodegenTarget, error) {
	if err := s.record(ctx, "Targets"); err != nil {
		return nil, err
	}
	return []dto.CodegenTarget{{ID: "curl", Label: "cURL", Language: "shell"}, {ID: "http", Label: "HTTP", Language: "http"}}, nil
}

func (s *fakeService) Generate(ctx context.Context, payload dto.CodegenPayload) (dto.CodegenResult, error) {
	draft := "none"
	if payload.Draft != nil {
		draft = fmt.Sprintf("%q", payload.Draft.Name)
	}
	if err := s.record(ctx, "Generate target=%q request=%q draft=%s env=%s shell=%q",
		payload.Target, payload.RequestID, draft, shortStr(payload.EnvironmentID), payload.Options.Shell); err != nil {
		return dto.CodegenResult{}, err
	}
	return dto.CodegenResult{Code: "curl 'https://api.exemplo.com'", Language: "shell", Warnings: s.warnings()}, nil
}

func (s *fakeService) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	if err := s.record(ctx, "GetRequest %s", id); err != nil {
		return nil, err
	}
	s.fetched = &collection.Request{ID: id, Name: "Salva"}
	return s.fetched, nil
}

func (s *fakeService) ExportCurl(ctx context.Context, saved *collection.Request, payload dto.RunPayload) (dto.CurlExport, error) {
	record := "other"
	if saved != nil && saved == s.fetched {
		record = "fetched"
	}
	draft := "none"
	if payload.Request != nil {
		draft = fmt.Sprintf("%q", payload.Request.Name)
	}
	history := "absent"
	if payload.SaveHistory != nil {
		history = fmt.Sprint(*payload.SaveHistory)
	}
	if err := s.record(ctx, "ExportCurl (%s) draft=%s collection=%q env=%s options=%s history=%s stream=%t skipScripts=%t",
		record, draft, payload.CollectionID, shortStr(payload.EnvironmentID), string(payload.Options), history, payload.Stream, payload.SkipScripts); err != nil {
		return dto.CurlExport{}, err
	}
	return dto.CurlExport{Command: "curl 'https://api.exemplo.com'", Notes: s.warnings()}, nil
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

const (
	malformedJSON       = `{"target":`
	unknownFieldJSON    = `{"alvo":"curl"}`
	eofErrJSON          = `{"error":"corpo inválido: unexpected EOF"}`
	unknownFieldErrJSON = `{"error":"corpo inválido: json: unknown field \"alvo\""}`
	tooLargeErrJSON     = `{"error":"o corpo passa do limite de 5 MiB"}`
)

var (
	oversizedBody = `{"environmentId":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`
	atLimitBody   = `{"environmentId":"` + strings.Repeat("a", handler.MaxRequestBody-len(`{"environmentId":""}`)) + `"}`
)

type testCase struct {
	name       string
	handle     func(*Handler, http.ResponseWriter, *http.Request)
	method     string
	id         string
	body       string
	noLength   bool
	locale     i18n.Locale
	errs       map[string]error
	noWarnings bool

	status    int
	wantBody  string
	wantCalls []string
}

func runCases(t *testing.T, cases []testCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeService{errs: c.errs, noWarnings: c.noWarnings}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body))
			r.SetPathValue("id", c.id)
			if c.noLength {
				r.ContentLength = -1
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
				t.Errorf("corpo = %.300s\nquer   %.300s", got, c.wantBody)
			}
			if got := rr.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q, quer o do JSON", got)
			}
			locale := ""
			if c.status >= 400 {
				locale = string(cmp.Or(c.locale, i18n.PtBR))
			}
			if got := rr.Header().Get("Content-Language"); got != locale {
				t.Errorf("Content-Language = %q, quer %q", got, locale)
			}
			if got, want := rr.Header().Values("Vary"), locale != ""; (len(got) == 1 && got[0] == "Accept-Language") != want || (!want && len(got) != 0) {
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
