package example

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
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type fakeService struct {
	errs     map[string]error
	calls    []string
	contexts []context.Context
	returns  *collection.Request
	readReq  *collection.Request
	mock     *mock.Mock
	warnings []portable.Warning
	fetched  *collection.Request
}

func (s *fakeService) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	s.contexts = append(s.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return s.errs[method]
}

func defaultRequest() *collection.Request {
	return &collection.Request{
		ID: "r1", CollectionID: "c1", Name: "listar", Method: "GET", URL: "/users",
		Headers: []shared.KeyValue{}, Query: []shared.KeyValue{}, PathVariables: []shared.KeyValue{}, Cookies: []shared.KeyValue{},
		Body: collection.Body{Mode: collection.BodyNone}, Auth: collection.Auth{Type: collection.AuthInherit},
		Examples: []collection.Example{{ID: "e1", Name: "ok", Status: 200, Headers: []shared.KeyValue{}, Body: "{}"}}, Position: 1,
	}
}

func defaultMock() *mock.Mock {
	return &mock.Mock{ID: "m1", CollectionID: "c1", Name: "listar — ok", Method: "GET", Path: "/users", Status: 200,
		Headers: []shared.KeyValue{}, Body: "{}", ContentType: "application/json", Enabled: true, Position: 1}
}

func (s *fakeService) request() *collection.Request {
	if s.returns != nil {
		return s.returns
	}
	return defaultRequest()
}

func (s *fakeService) whichRecord(req *collection.Request) string {
	if req != nil && req == s.fetched {
		return "fetched"
	}
	return "other"
}

func quotedShort(text string) string {
	if len(text) > 60 {
		return fmt.Sprintf("%q…(%d bytes)", text[:3], len(text))
	}
	return strconv.Quote(text)
}

func (s *fakeService) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	if err := s.record(ctx, "GetRequest %s", id); err != nil {
		return nil, err
	}
	s.fetched = s.request()
	if s.readReq != nil {
		s.fetched = s.readReq
	}
	return s.fetched, nil
}

func (s *fakeService) Create(ctx context.Context, req *collection.Request, ex collection.Example) (*collection.Request, []portable.Warning, error) {
	if err := s.record(ctx, "Create (%s) %s status=%d", s.whichRecord(req), quotedShort(ex.Name), ex.Status); err != nil {
		return nil, s.warnings, err
	}
	return s.request(), s.warnings, nil
}

func (s *fakeService) CheckExample(ctx context.Context, req *collection.Request, exampleID string) error {
	return s.record(ctx, "CheckExample (%s) %s", s.whichRecord(req), exampleID)
}

func (s *fakeService) Update(ctx context.Context, req *collection.Request, exampleID string, ex collection.Example) (*collection.Request, []portable.Warning, error) {
	if err := s.record(ctx, "Update (%s) %s %s status=%d", s.whichRecord(req), exampleID, quotedShort(ex.Name), ex.Status); err != nil {
		return nil, s.warnings, err
	}
	return s.request(), s.warnings, nil
}

func (s *fakeService) Delete(ctx context.Context, requestID, exampleID string) (*collection.Request, error) {
	if err := s.record(ctx, "Delete %s %s", requestID, exampleID); err != nil {
		return nil, err
	}
	return s.request(), nil
}

func (s *fakeService) CreateMock(ctx context.Context, requestID, exampleID string) (*mock.Mock, error) {
	if err := s.record(ctx, "CreateMock %s %s", requestID, exampleID); err != nil {
		return nil, err
	}
	if s.mock != nil {
		return s.mock, nil
	}
	return defaultMock(), nil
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
	malformedJSON       = `{"name":`
	unknownFieldJSON    = `{"nome":"ok"}`
	eofErrJSON          = `{"error":"corpo inválido: unexpected EOF"}`
	unknownFieldErrJSON = `{"error":"corpo inválido: json: unknown field \"nome\""}`
	emptyErrJSON        = `{"error":"corpo inválido: EOF"}`
	tooLargeErrJSON     = `{"error":"o corpo passa do limite de 5 MiB"}`
)

var createdAt = shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

const (
	requestJSON      = `{"id":"r1","collectionId":"c1","folderId":null,"name":"listar","method":"GET","url":"/users","headers":[],"query":[],"pathVariables":[],"cookies":[],"body":{"mode":"none"},"auth":{"type":"inherit"},"options":{},"scripts":{},"examples":[{"id":"e1","name":"ok","status":200,"headers":[],"body":"{}"}],"position":1,"createdAt":"","updatedAt":""}`
	fullRequestJSON  = `{"id":"r2","collectionId":"c1","folderId":"p1","name":"criar","description":"cria um usuário","method":"POST","url":"{{base}}/users/:id","headers":[],"query":[],"pathVariables":[],"cookies":[],"body":{"mode":"none"},"auth":{"type":"inherit"},"options":{},"scripts":{},"examples":[{"id":"e1","name":"criado","status":201,"statusText":"201 Created","headers":[{"key":"Content-Type","value":"application/json","description":"o tipo","enabled":true}],"body":"{\"id\":7}","language":"json","method":"POST","url":"https://api/users"},{"name":"","status":0,"headers":null}],"sourceKey":"POST /users/{}","position":3,"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z"}`
	emptyRequestJSON = `{"id":"","collectionId":"","folderId":null,"name":"","method":"","url":"","headers":null,"query":null,"pathVariables":null,"cookies":null,"body":{"mode":""},"auth":{"type":""},"options":{},"scripts":{},"examples":null,"position":0,"createdAt":"","updatedAt":""}`
	mockJSON         = `{"id":"m1","collectionId":"c1","name":"listar — ok","method":"GET","path":"/users","status":200,"headers":[],"body":"{}","contentType":"application/json","enabled":true,"position":1,"createdAt":"","updatedAt":""}`
	fullMockJSON     = `{"id":"m2","collectionId":"c1","name":"criar — criado","method":"POST","path":"/users/:id","status":201,"headers":[{"key":"X-A","value":"1","enabled":true}],"body":"{\"id\":7}","contentType":"application/json","delayMs":120,"kind":"code","code":"function handle(){}","enabled":true,"position":3,"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z"}`
	emptyMockJSON    = `{"id":"","collectionId":"","name":"","method":"","path":"","status":0,"headers":null,"enabled":false,"position":0,"createdAt":"","updatedAt":""}`
)

func fullRequest() *collection.Request {
	r := defaultRequest()
	r.ID, r.FolderID, r.Name, r.Description = "r2", new("p1"), "criar", "cria um usuário"
	r.Method, r.URL, r.SourceKey, r.Position = "POST", "{{base}}/users/:id", "POST /users/{}", 3
	r.CreatedAt, r.UpdatedAt = createdAt, createdAt
	r.Examples = []collection.Example{
		{
			ID: "e1", Name: "criado", Status: 201, StatusText: "201 Created",
			Headers: []shared.KeyValue{{Key: "Content-Type", Value: "application/json", Description: "o tipo", Enabled: true}},
			Body:    `{"id":7}`, Language: "json", Method: "POST", URL: "https://api/users",
		},
		{},
	}
	return r
}

func fullMock() *mock.Mock {
	return &mock.Mock{
		ID: "m2", CollectionID: "c1", Name: "criar — criado", Method: "POST", Path: "/users/:id", Status: 201,
		Headers: []shared.KeyValue{{Key: "X-A", Value: "1", Enabled: true}}, Body: `{"id":7}`, ContentType: "application/json",
		DelayMS: 120, Kind: mock.MockKindCode, Code: "function handle(){}", Enabled: true, Position: 3,
		CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

var (
	oneWarning = []portable.Warning{
		{Code: portable.CodeExamplesTruncated, Path: "listar", Message: `O corpo do exemplo "ok" passava de 1024 KiB e foi cortado.`},
	}
	oneWarningHeader = `[{"code":"example.truncated","path":"listar","message":"O corpo do exemplo \"ok\" passava de 1024 KiB e foi cortado."}]`
)

func manyWarnings() []portable.Warning {
	warnings := make([]portable.Warning, handler.MaxWarningsInHeader+1)
	for i := range warnings {
		warnings[i] = portable.Warning{Code: "a.b", Message: "x"}
	}
	return warnings
}

const noWarningsHeader = "[]"

type testCase struct {
	name     string
	handle   func(*Handler, http.ResponseWriter, *http.Request)
	method   string
	id       string
	eid      string
	body     string
	locale   i18n.Locale
	errs     map[string]error
	returns  *collection.Request
	readReq  *collection.Request
	mock     *mock.Mock
	warnings []portable.Warning

	status     int
	wantBody   string
	wantHeader string
	wantCalls  []string
}

func runCases(t *testing.T, cases []testCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeService{errs: c.errs, returns: c.returns, readReq: c.readReq, mock: c.mock, warnings: c.warnings}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body))
			r.SetPathValue("id", c.id)
			r.SetPathValue("eid", c.eid)
			if c.locale != "" {
				r = r.WithContext(i18n.WithLocale(r.Context(), c.locale))
			}
			rr := httptest.NewRecorder()
			w := &singleResponse{ResponseWriter: rr}
			c.handle(h, w, r)

			if rr.Code != c.status {
				t.Errorf("status = %d, quer %d", rr.Code, c.status)
			}
			headers := rr.Result().Header
			if w.count != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.count)
			}
			if got := strings.TrimSuffix(rr.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			if got := headers.Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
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
			if got := headers.Values(handler.WarningsHeader); (c.wantHeader == "" && len(got) != 0) || (c.wantHeader != "" && !slices.Equal(got, []string{c.wantHeader})) {
				t.Errorf("%s = %q\nquer %q (vazio é sem o header)", handler.WarningsHeader, got, c.wantHeader)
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
