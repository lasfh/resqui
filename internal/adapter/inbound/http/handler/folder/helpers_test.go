package folder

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
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type fakeService struct {
	errs       map[string]error
	calls      []string
	contexts   []context.Context
	returns    *collection.Folder
	readFolder *collection.Folder
	col        *collection.Collection
	fetched    *collection.Folder
}

func (s *fakeService) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	s.contexts = append(s.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return s.errs[method]
}

func defaultFolder() *collection.Folder {
	return &collection.Folder{ID: "p1", CollectionID: "c1", Name: "v1", Headers: []shared.KeyValue{},
		Auth: collection.Auth{Type: collection.AuthInherit}, Position: 1}
}

func (s *fakeService) folder() *collection.Folder {
	if s.returns != nil {
		return s.returns
	}
	return defaultFolder()
}

func quotedShort(text string) string {
	if len(text) > 60 {
		return fmt.Sprintf("%q…(%d bytes)", text[:3], len(text))
	}
	return strconv.Quote(text)
}

func parentLabel(id *string) string {
	switch {
	case id == nil:
		return "<root>"
	case len(*id) > 60:
		return quotedShort(*id)
	}
	return *id
}

func (s *fakeService) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	if err := s.record(ctx, "GetCollection %s", id); err != nil {
		return nil, err
	}
	s.col = &collection.Collection{ID: id, Name: "Demo"}
	return s.col, nil
}

func (s *fakeService) Create(ctx context.Context, col *collection.Collection, f collection.Folder) (*collection.Folder, error) {
	recLabel := "other"
	if col != nil && col == s.col {
		recLabel = "fetched"
	}
	if err := s.record(ctx, "Create (%s) %s parent=%s", recLabel, quotedShort(f.Name), parentLabel(f.ParentID)); err != nil {
		return nil, err
	}
	return s.folder(), nil
}

func (s *fakeService) Get(ctx context.Context, id string) (*collection.Folder, error) {
	if err := s.record(ctx, "Get %s", id); err != nil {
		return nil, err
	}
	s.fetched = s.folder()
	if s.readFolder != nil {
		s.fetched = s.readFolder
	}
	return s.fetched, nil
}

func (s *fakeService) Update(ctx context.Context, current *collection.Folder, updated collection.Folder, present dto.PresentFields) (*collection.Folder, error) {
	recLabel := "other"
	if current != nil && current == s.fetched {
		recLabel = "fetched"
	}
	if err := s.record(ctx, "Update (%s) %s %v", recLabel, quotedShort(updated.Name), slices.Sorted(maps.Keys(present))); err != nil {
		return nil, err
	}
	return s.folder(), nil
}

func (s *fakeService) Delete(ctx context.Context, id string) error {
	return s.record(ctx, "Delete %s", id)
}

func (s *fakeService) Move(ctx context.Context, id string, parentID *string, position int) (*collection.Folder, error) {
	if err := s.record(ctx, "Move %s parent=%s position=%d", id, parentLabel(parentID), position); err != nil {
		return nil, err
	}
	return s.folder(), nil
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
	unknownFieldJSON    = `{"nome":"v1"}`
	eofErrJSON          = `{"error":"corpo inválido: unexpected EOF"}`
	unknownFieldErrJSON = `{"error":"corpo inválido: json: unknown field \"nome\""}`
	emptyErrJSON        = `{"error":"corpo inválido: EOF"}`
	tooLargeErrJSON     = `{"error":"o corpo passa do limite de 5 MiB"}`
)

var oversizedBody = `{"name":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`

var createdAt = shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

const (
	folderJSON      = `{"id":"p1","collectionId":"c1","parentId":null,"name":"v1","headers":[],"auth":{"type":"inherit"},"scripts":{},"position":1,"createdAt":"","updatedAt":""}`
	fullFolderJSON  = `{"id":"p2","collectionId":"c1","parentId":"p1","name":"users","description":"da API","headers":[{"key":"X-A","value":"1","description":"um","enabled":true,"secret":true}],"auth":{"type":"bearer","token":"t","params":{"a":"b"}},"scripts":{"preRequest":"a()","test":"b()"},"position":3,"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z"}`
	emptyFolderJSON = `{"id":"","collectionId":"","parentId":null,"name":"","headers":null,"auth":{"type":""},"scripts":{},"position":0,"createdAt":"","updatedAt":""}`
)

func fullFolder() *collection.Folder {
	return &collection.Folder{
		ID: "p2", CollectionID: "c1", ParentID: new("p1"), Name: "users", Description: "da API",
		Headers:  []shared.KeyValue{{Key: "X-A", Value: "1", Description: "um", Enabled: true, Secret: true}},
		Auth:     collection.Auth{Type: collection.AuthBearer, Token: "t", Params: map[string]string{"a": "b"}},
		Scripts:  script.Scripts{PreRequest: "a()", Test: "b()"},
		Position: 3, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

type testCase struct {
	name       string
	handle     func(*Handler, http.ResponseWriter, *http.Request)
	method     string
	id         string
	body       string
	locale     i18n.Locale
	errs       map[string]error
	returns    *collection.Folder
	readFolder *collection.Folder

	status    int
	wantBody  string
	wantCalls []string
}

func runCases(t *testing.T, cases []testCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeService{errs: c.errs, returns: c.returns, readFolder: c.readFolder}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body))
			r.SetPathValue("id", c.id)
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
			if got, has := headers[handler.WarningsHeader]; has {
				t.Errorf("%s = %q, e as rotas de pasta não o escrevem", handler.WarningsHeader, got)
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
