package environment

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	domenv "github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
)

const (
	envJSON  = `{"id":"e1","collectionId":"c1","name":"dev","variables":[],"createdAt":"","updatedAt":""}`
	varsJSON = `{"name":"dev","variables":[{"key":"a","value":"1","enabled":true}],"created":["a"]}`
)

type fakeService struct {
	errs     map[string]error
	calls    []string
	contexts []context.Context
	fetched  *domenv.Environment
	empty    bool
}

func (s *fakeService) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	s.contexts = append(s.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return s.errs[method]
}

func sampleEnv() *domenv.Environment {
	return &domenv.Environment{ID: "e1", CollectionID: "c1", Name: "dev", Variables: []shared.KeyValue{}}
}

func (s *fakeService) List(ctx context.Context, collectionID string) ([]*domenv.Environment, error) {
	if err := s.record(ctx, "List %s", collectionID); err != nil {
		return nil, err
	}
	return []*domenv.Environment{sampleEnv()}, nil
}

func (s *fakeService) Create(ctx context.Context, collectionID string, e domenv.Environment) (*domenv.Environment, error) {
	if err := s.record(ctx, "Create %s %q", collectionID, e.Name); err != nil {
		return nil, err
	}
	return sampleEnv(), nil
}

func (s *fakeService) Get(ctx context.Context, id string) (*domenv.Environment, error) {
	if err := s.record(ctx, "Get %s", id); err != nil {
		return nil, err
	}
	s.fetched = sampleEnv()
	if s.empty {
		s.fetched = &domenv.Environment{Variables: []shared.KeyValue{}}
	}
	return s.fetched, nil
}

func (s *fakeService) Update(ctx context.Context, current *domenv.Environment, updated domenv.Environment, present dto.PresentFields) (*domenv.Environment, error) {
	recLabel := "other"
	if current != nil && current == s.fetched {
		recLabel = "fetched"
	}
	if err := s.record(ctx, "Update (%s) %q %v", recLabel, updated.Name, slices.Sorted(maps.Keys(present))); err != nil {
		return nil, err
	}
	return sampleEnv(), nil
}

func (s *fakeService) Delete(ctx context.Context, id string) error {
	return s.record(ctx, "Delete %s", id)
}

func (s *fakeService) PatchVariables(ctx context.Context, id string, vars []shared.VariablePatch, fromMCP bool) (dto.VariablesMergeResponse, error) {
	keys := make([]string, len(vars))
	for i, v := range vars {
		keys[i] = v.Key
	}
	if err := s.record(ctx, "PatchVariables %s %v fromMCP=%t", id, keys, fromMCP); err != nil {
		return dto.VariablesMergeResponse{}, err
	}
	return dto.VariablesMergeResponse{
		Name:      "dev",
		Variables: []shared.KeyValue{{Key: "a", Value: "1", Enabled: true}},
		Created:   []string{"a"},
	}, nil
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

func TestSingleResponseSupportsStreamAndFile(t *testing.T) {
	rr := httptest.NewRecorder()
	w := &singleResponse{ResponseWriter: rr}
	stream := handler.NewSSEStream(w)
	stream.Open()
	if err := stream.Emit("status", map[string]string{"stage": "sending"}); err != nil {
		t.Fatalf("o fluxo sobre o dublê falhou ao emitir: %v", err)
	}
	if err := stream.Comment(); err != nil {
		t.Fatalf("o fluxo sobre o dublê falhou no batimento: %v", err)
	}
	if w.count != 1 || !rr.Flushed {
		t.Errorf("fluxo: status escrito %d vez(es), entregue: %v; quer 1 e entregue", w.count, rr.Flushed)
	}

	rr = httptest.NewRecorder()
	w = &singleResponse{ResponseWriter: rr}
	for _, part := range []string{"{", "}"} {
		if _, err := w.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	if w.count != 1 || rr.Code != http.StatusOK || rr.Body.String() != "{}" {
		t.Errorf("arquivo: status escrito %d vez(es), %d %q; quer 1, 200 e o corpo", w.count, rr.Code, rr.Body.String())
	}
	w.WriteHeader(http.StatusInternalServerError)
	if w.count != 2 {
		t.Errorf("WriteHeader depois do corpo: %d, quer 2", w.count)
	}
}

func TestRoutes(t *testing.T) {
	failErr := func(kind apperr.Kind, text string) error { return apperr.Fail(kind, errors.New(text)) }
	const (
		varsBody            = `{"variables":[{"key":"a","value":"1"}]}`
		malformedJSON       = `{"name":`
		unknownFieldJSON    = `{"nome":"dev"}`
		eofErrJSON          = `{"error":"corpo inválido: unexpected EOF"}`
		unknownFieldErrJSON = `{"error":"corpo inválido: json: unknown field \"nome\""}`
		tooLargeErrJSON     = `{"error":"o corpo passa do limite de 5 MiB"}`
	)
	oversizedBody := `{"name":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`

	cases := []struct {
		name    string
		handle  func(*Handler, http.ResponseWriter, *http.Request)
		method  string
		id      string
		body    string
		fromMCP bool
		empty   bool
		errs    map[string]error

		status    int
		wantBody  string
		wantCalls []string
	}{
		{
			name: "listar", handle: (*Handler).List, method: http.MethodGet, id: "c1",
			status: http.StatusOK, wantBody: "[" + envJSON + "]", wantCalls: []string{"List c1"},
		},
		{
			name: "criar", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"dev"}`,
			status: http.StatusCreated, wantBody: envJSON, wantCalls: []string{`Create c1 "dev"`},
		},
		{
			name: "buscar", handle: (*Handler).Get, method: http.MethodGet, id: "e1",
			status: http.StatusOK, wantBody: envJSON, wantCalls: []string{"Get e1"},
		},
		{
			name: "buscar um ambiente com tudo vazio", handle: (*Handler).Get, method: http.MethodGet, id: "e1", empty: true,
			status: http.StatusOK, wantBody: `{"id":"","collectionId":"","name":"","variables":[],"createdAt":"","updatedAt":""}`, wantCalls: []string{"Get e1"},
		},
		{
			name: "atualizar", handle: (*Handler).Update, method: http.MethodPut, id: "e1", body: `{"name":"prod","variables":null}`,
			status: http.StatusOK, wantBody: envJSON, wantCalls: []string{"Get e1", `Update (fetched) "prod" [name variables]`},
		},
		{
			name: "remover", handle: (*Handler).Delete, method: http.MethodDelete, id: "e1",
			status: http.StatusNoContent, wantCalls: []string{"Delete e1"},
		},
		{
			name: "definir variáveis", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "e1", body: varsBody,
			status: http.StatusOK, wantBody: varsJSON, wantCalls: []string{"PatchVariables e1 [a] fromMCP=false"},
		},
		{
			name: "definir variáveis pelo MCP", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "e1", body: varsBody, fromMCP: true,
			status: http.StatusOK, wantBody: varsJSON, wantCalls: []string{"PatchVariables e1 [a] fromMCP=true"},
		},

		{
			name: "listar com falha do banco", handle: (*Handler).List, method: http.MethodGet, id: "c1",
			errs:   map[string]error{"List": failErr(apperr.Internal, "listar ambientes: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"List c1"},
		},
		{
			name: "criar sem nome", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{}`,
			errs:   map[string]error{"Create": failErr(apperr.InvalidInput, "o nome do ambiente é obrigatório")},
			status: http.StatusBadRequest, wantBody: `{"error":"o nome do ambiente é obrigatório"}`, wantCalls: []string{`Create c1 ""`},
		},
		{
			name: "buscar o que não existe", handle: (*Handler).Get, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"Get": failErr(apperr.NotFound, "buscar ambiente: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar ambiente: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "atualizar o que não existe, com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, id: "nada", body: malformedJSON,
			errs:   map[string]error{"Get": failErr(apperr.NotFound, "buscar ambiente: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar ambiente: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "atualizar com falha na gravação", handle: (*Handler).Update, method: http.MethodPut, id: "e1", body: `{"name":"prod"}`,
			errs:   map[string]error{"Update": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Get e1", `Update (fetched) "prod" [name]`},
		},
		{
			name: "remover o que não existe", handle: (*Handler).Delete, method: http.MethodDelete, id: "nada",
			errs:   map[string]error{"Delete": failErr(apperr.NotFound, "remover ambiente: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"remover ambiente: não encontrado"}`, wantCalls: []string{"Delete nada"},
		},
		{
			name: "tirar a marca de segredo pelo MCP", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "e1", body: varsBody, fromMCP: true,
			errs:      map[string]error{"PatchVariables": failErr(apperr.Forbidden, "a marca de segredo só pode ser retirada pela interface")},
			status:    http.StatusForbidden,
			wantBody:  `{"error":"a marca de segredo só pode ser retirada pela interface"}`,
			wantCalls: []string{"PatchVariables e1 [a] fromMCP=true"},
		},

		{
			name: "criar com corpo malformado", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON,
		},
		{
			name: "criar com campo desconhecido", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON,
		},
		{
			name: "criar com corpo grande demais", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: oversizedBody,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON,
		},
		{
			name: "atualizar com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, id: "e1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{"Get e1"},
		},
		{
			name: "atualizar com campo desconhecido", handle: (*Handler).Update, method: http.MethodPut, id: "e1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{"Get e1"},
		},
		{
			name: "atualizar com corpo grande demais", handle: (*Handler).Update, method: http.MethodPut, id: "e1", body: oversizedBody,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{"Get e1"},
		},
		{
			name: "definir variáveis com corpo malformado", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "e1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON,
		},
		{
			name: "definir variáveis com corpo grande demais", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "e1", body: oversizedBody,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeService{errs: c.errs, empty: c.empty}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body))
			r.SetPathValue("id", c.id)
			if c.fromMCP {
				r.Header.Set(handler.ClientHeader, handler.ClientMCP)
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
			contentType := ""
			if c.wantBody != "" {
				contentType = "application/json; charset=utf-8"
			}
			if got := rr.Header().Get("Content-Type"); got != contentType {
				t.Errorf("Content-Type = %q, quer %q", got, contentType)
			}
			if !slices.Equal(svc.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu %q, quer %q", svc.calls, c.wantCalls)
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
