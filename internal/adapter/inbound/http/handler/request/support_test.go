package request

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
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
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type fakeRequestService struct {
	errs     map[string]error
	calls    []string
	contexts []context.Context
	retReq   *collection.Request
	readReq  *collection.Request
	warnings []portable.Warning
	col      *collection.Collection
	fetched  *collection.Request
}

func (s *fakeRequestService) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	s.contexts = append(s.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return s.errs[method]
}

func sampleRequest() *collection.Request {
	return &collection.Request{
		ID: "r1", CollectionID: "c1", Name: "listar", Method: "GET", URL: "/users",
		Headers: []shared.KeyValue{}, Query: []shared.KeyValue{}, PathVariables: []shared.KeyValue{}, Cookies: []shared.KeyValue{},
		Body: collection.Body{Mode: collection.BodyNone}, Auth: collection.Auth{Type: collection.AuthInherit},
		Examples: []collection.Example{}, Position: 1,
	}
}

func (s *fakeRequestService) request() *collection.Request {
	if s.retReq != nil {
		return s.retReq
	}
	return sampleRequest()
}

func quoteValue(text string) string {
	if len(text) > 60 {
		return fmt.Sprintf("%q…(%d bytes)", text[:3], len(text))
	}
	return strconv.Quote(text)
}

func folderLabel(id *string) string {
	switch {
	case id == nil:
		return "<raiz>"
	case len(*id) > 60:
		return quoteValue(*id)
	}
	return *id
}

func (s *fakeRequestService) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	if err := s.record(ctx, "GetCollection %s", id); err != nil {
		return nil, err
	}
	s.col = &collection.Collection{ID: id, Name: "Demo"}
	return s.col, nil
}

func (s *fakeRequestService) Create(ctx context.Context, col *collection.Collection, req collection.Request) (*collection.Request, []portable.Warning, error) {
	recordDesc := "outra coleção"
	if col != nil && col == s.col {
		recordDesc = "a que o GetCollection devolveu"
	}
	if err := s.record(ctx, "Create (%s) %s pasta=%s exemplos=%d", recordDesc, quoteValue(req.Name), folderLabel(req.FolderID), len(req.Examples)); err != nil {
		return nil, s.warnings, err
	}
	return s.request(), s.warnings, nil
}

func (s *fakeRequestService) Get(ctx context.Context, id string) (*collection.Request, error) {
	if err := s.record(ctx, "Get %s", id); err != nil {
		return nil, err
	}
	s.fetched = s.request()
	if s.readReq != nil {
		s.fetched = s.readReq
	}
	return s.fetched, nil
}

func (s *fakeRequestService) Update(ctx context.Context, current *collection.Request, next collection.Request, present dto.PresentFields) (*collection.Request, []portable.Warning, error) {
	recordDesc := "outro registro"
	if current != nil && current == s.fetched {
		recordDesc = "o que o Get devolveu"
	}
	if err := s.record(ctx, "Update (%s) %s %v", recordDesc, quoteValue(next.Name), slices.Sorted(maps.Keys(present))); err != nil {
		return nil, s.warnings, err
	}
	return s.request(), s.warnings, nil
}

func (s *fakeRequestService) Delete(ctx context.Context, id string) error {
	return s.record(ctx, "Delete %s", id)
}

func (s *fakeRequestService) Move(ctx context.Context, id string, folderID *string, position int) (*collection.Request, error) {
	if err := s.record(ctx, "Move %s pasta=%s posição=%d", id, folderLabel(folderID), position); err != nil {
		return nil, err
	}
	return s.request(), nil
}

func (s *fakeRequestService) Duplicate(ctx context.Context, id string) (*collection.Request, error) {
	if err := s.record(ctx, "Duplicate %s", id); err != nil {
		return nil, err
	}
	return s.request(), nil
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
	malformed       = `{"name":`
	unknownField    = `{"nome":"listar"}`
	errEOF          = `{"error":"corpo inválido: unexpected EOF"}`
	errUnknownField = `{"error":"corpo inválido: json: unknown field \"nome\""}`
	errEmptyBody    = `{"error":"corpo inválido: EOF"}`
	errTooLarge     = `{"error":"o corpo passa do limite de 5 MiB"}`
	errReqTooLarge  = `{"error":"o corpo passa do limite de 64 MiB"}`
)

var createdAt = shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

const (
	requestJSON      = `{"id":"r1","collectionId":"c1","folderId":null,"name":"listar","method":"GET","url":"/users","headers":[],"query":[],"pathVariables":[],"cookies":[],"body":{"mode":"none"},"auth":{"type":"inherit"},"options":{},"scripts":{},"examples":[],"position":1,"createdAt":"","updatedAt":""}`
	fullRequestJSON  = `{"id":"r2","collectionId":"c1","folderId":"p1","name":"criar","description":"cria um usuário","method":"POST","url":"{{base}}/users/:id","headers":[{"key":"X-A","value":"1","enabled":true}],"query":[{"key":"q","value":"2","enabled":false}],"pathVariables":[{"key":"id","value":"7","enabled":true}],"cookies":[{"key":"sessao","value":"abc","enabled":true}],"body":{"mode":"raw","raw":"{}","rawType":"json"},"auth":{"type":"bearer","token":"t"},"options":{"timeoutSeconds":5,"followRedirects":false},"scripts":{"preRequest":"a()","test":"b()"},"examples":[{"id":"e1","name":"ok","status":201,"statusText":"201 Created","headers":[{"key":"Content-Type","value":"application/json","enabled":true}],"body":"{\"id\":7}","language":"json","method":"POST","url":"https://api/users"}],"sourceKey":"POST /users/{}","position":3,"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z"}`
	emptyRequestJSON = `{"id":"","collectionId":"","folderId":null,"name":"","method":"","url":"","headers":null,"query":null,"pathVariables":null,"cookies":null,"body":{"mode":""},"auth":{"type":""},"options":{},"scripts":{},"examples":null,"position":0,"createdAt":"","updatedAt":""}`
)

func fullRequest() *collection.Request {
	return &collection.Request{
		ID: "r2", CollectionID: "c1", FolderID: new("p1"), Name: "criar", Description: "cria um usuário",
		Method: "POST", URL: "{{base}}/users/:id",
		Headers:       []shared.KeyValue{{Key: "X-A", Value: "1", Enabled: true}},
		Query:         []shared.KeyValue{{Key: "q", Value: "2"}},
		PathVariables: []shared.KeyValue{{Key: "id", Value: "7", Enabled: true}},
		Cookies:       []shared.KeyValue{{Key: "sessao", Value: "abc", Enabled: true}},
		Body:          collection.Body{Mode: collection.BodyRaw, Raw: "{}", RawType: "json"},
		Auth:          collection.Auth{Type: collection.AuthBearer, Token: "t"},
		Options:       collection.RequestOptions{TimeoutSeconds: new(5), FollowRedirects: new(false)},
		Scripts:       script.Scripts{PreRequest: "a()", Test: "b()"},
		Examples: []collection.Example{{
			ID: "e1", Name: "ok", Status: 201, StatusText: "201 Created",
			Headers: []shared.KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}},
			Body:    `{"id":7}`, Language: "json", Method: "POST", URL: "https://api/users",
		}},
		SourceKey: "POST /users/{}", Position: 3, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

var (
	twoWarnings = []portable.Warning{
		{Code: portable.CodeExamplesTruncated, Path: "listar", Message: "só os primeiros 50 exemplos foram guardados; vieram 51"},
		{Code: "outro.aviso", Message: "sem caminho"},
	}
	twoWarningsHeader = `[{"code":"example.truncated","path":"listar","message":"s\u00f3 os primeiros 50 exemplos foram guardados; vieram 51"},{"code":"outro.aviso","message":"sem caminho"}]`
)

type testCase struct {
	name       string
	serve      func(*Handler, http.ResponseWriter, *http.Request)
	method     string
	id         string
	body       string
	locale     i18n.Locale
	errs       map[string]error
	retReq     *collection.Request
	readReq    *collection.Request
	warnings   []portable.Warning
	status     int
	wantBody   string
	wantHeader string
	wantCalls  []string
}

func runCases(t *testing.T, cases []testCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeRequestService{errs: c.errs, retReq: c.retReq, readReq: c.readReq, warnings: c.warnings}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body))
			r.SetPathValue("id", c.id)
			if c.locale != "" {
				r = r.WithContext(i18n.WithLocale(r.Context(), c.locale))
			}
			rec := httptest.NewRecorder()
			w := &singleWriter{ResponseWriter: rec}
			c.serve(h, w, r)

			if rec.Code != c.status {
				t.Errorf("status = %d, quer %d", rec.Code, c.status)
			}
			// Lê rec.Result().Header porque headers gravados após WriteHeader são ignorados.
			headers := rec.Result().Header
			if w.writes != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.writes)
			}
			if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			contentType := ""
			if c.wantBody != "" {
				contentType = "application/json; charset=utf-8"
			}
			if got := headers.Get("Content-Type"); got != contentType {
				t.Errorf("Content-Type = %q, quer %q", got, contentType)
			}
			lang := ""
			if c.status >= 400 {
				lang = string(cmp.Or(c.locale, i18n.PtBR))
			}
			if got := headers.Get("Content-Language"); got != lang {
				t.Errorf("Content-Language = %q, quer %q", got, lang)
			}
			if got, want := headers.Values("Vary"), lang != ""; (len(got) == 1 && got[0] == "Accept-Language") != want || (!want && len(got) != 0) {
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
