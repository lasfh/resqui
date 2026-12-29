package globals

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

const (
	globalsJSON = `{"variables":[{"key":"a","value":"1","enabled":true},` +
		`{"key":"s","value":"x","description":"um segredo","enabled":false,"secret":true}],"updatedAt":"2026-01-02T03:04:05Z"}`
	emptyGlobalsJSON = `{"variables":null,"updatedAt":""}`
	varsJSON         = `{"name":"Globais","variables":[{"key":"a","value":"1","enabled":true}],"created":["a"]}`
	emptyVarsJSON    = `{"name":"","variables":null}`
)

type fakeService struct {
	*recorder
	empty bool
}

func (s *fakeService) globals() environment.Globals {
	if s.empty {
		return environment.Globals{}
	}
	return environment.Globals{
		Variables: []shared.KeyValue{
			{Key: "a", Value: "1", Enabled: true},
			{Key: "s", Value: "x", Description: "um segredo", Secret: true},
		},
		UpdatedAt: shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
	}
}

func (s *fakeService) Get(ctx context.Context) (environment.Globals, error) {
	if err := s.record(ctx, "Get"); err != nil {
		return environment.Globals{}, err
	}
	return s.globals(), nil
}

func (s *fakeService) Update(ctx context.Context, body dto.GlobalsPayload, present dto.PresentFields) (environment.Globals, error) {
	vars := "nil"
	if body.Variables != nil {
		keys := make([]string, len(body.Variables))
		for i, v := range body.Variables {
			keys[i] = v.Key
		}
		vars = fmt.Sprintf("%q", keys)
	}
	if err := s.record(ctx, "Update variables=%s updatedAt=%t %v", vars, !body.UpdatedAt.IsZero(), slices.Sorted(maps.Keys(present))); err != nil {
		return environment.Globals{}, err
	}
	return s.globals(), nil
}

func (s *fakeService) PatchVariables(ctx context.Context, vars []shared.VariablePatch, fromMCP bool) (dto.VariablesMergeResponse, error) {
	keys := make([]string, len(vars))
	for i, v := range vars {
		keys[i] = v.Key
	}
	if err := s.record(ctx, "PatchVariables %q fromMCP=%t", keys, fromMCP); err != nil {
		return dto.VariablesMergeResponse{}, err
	}
	if s.empty {
		return dto.VariablesMergeResponse{}, nil
	}
	return dto.VariablesMergeResponse{
		Name:      "Globais",
		Variables: []shared.KeyValue{{Key: "a", Value: "1", Enabled: true}},
		Created:   []string{"a"},
	}, nil
}

func TestRoutes(t *testing.T) {
	const (
		varsBody = `{"variables":[{"key":"a","value":"1"}]}`
		untyped  = "erro que ninguém classificou"
	)
	runCases(t, []testCase{
		{
			name: "buscar", handle: (*Handler).Get, method: http.MethodGet,
			status: http.StatusOK, wantBody: globalsJSON, wantCalls: []string{"Get"},
		},
		{
			name: "buscar: sem nada", handle: (*Handler).Get, method: http.MethodGet, empty: true,
			status: http.StatusOK, wantBody: emptyGlobalsJSON, wantCalls: []string{"Get"},
		},
		{
			name: "substituir", handle: (*Handler).Update, method: http.MethodPut,
			body:   `{"variables":[{"key":"a","value":"1","enabled":true},{"key":"b","value":"2"}]}`,
			status: http.StatusOK, wantBody: globalsJSON, wantCalls: []string{`Update variables=["a" "b"] updatedAt=false [variables]`},
		},
		{
			name: "substituir: sem variables no corpo", handle: (*Handler).Update, method: http.MethodPut, body: `{}`,
			status: http.StatusOK, wantBody: globalsJSON, wantCalls: []string{"Update variables=nil updatedAt=false []"},
		},
		{
			name: "substituir: variables null", handle: (*Handler).Update, method: http.MethodPut, body: `{"variables":null}`,
			status: http.StatusOK, wantBody: globalsJSON, wantCalls: []string{"Update variables=nil updatedAt=false [variables]"},
		},
		{
			name: "substituir: lista vazia e a data de quem leu", handle: (*Handler).Update, method: http.MethodPut,
			body:   `{"variables":[],"updatedAt":"2020-01-01T00:00:00Z"}`,
			status: http.StatusOK, wantBody: globalsJSON, wantCalls: []string{"Update variables=[] updatedAt=true [updatedAt variables]"},
		},
		{
			name: "substituir: a chave em outra caixa", handle: (*Handler).Update, method: http.MethodPut,
			body:   `{"VARIABLES":[{"key":"a"}]}`,
			status: http.StatusOK, wantBody: globalsJSON, wantCalls: []string{`Update variables=["a"] updatedAt=false [VARIABLES]`},
		},
		{
			// Lixo após o primeiro JSON faz present ficar vazio em DecodeJSONFields.
			name: "substituir: com lixo depois do JSON", handle: (*Handler).Update, method: http.MethodPut,
			body:   `{"variables":[{"key":"a"}]} lixo`,
			status: http.StatusOK, wantBody: globalsJSON, wantCalls: []string{`Update variables=["a"] updatedAt=false []`},
		},
		{
			name: "substituir: a resposta sem nada", handle: (*Handler).Update, method: http.MethodPut, body: `{"variables":[]}`, empty: true,
			status: http.StatusOK, wantBody: emptyGlobalsJSON, wantCalls: []string{"Update variables=[] updatedAt=false [variables]"},
		},
		{
			name: "definir variáveis", handle: (*Handler).PatchVariables, method: http.MethodPatch, body: varsBody,
			status: http.StatusOK, wantBody: varsJSON, wantCalls: []string{`PatchVariables ["a"] fromMCP=false`},
		},
		{
			name: "definir variáveis pelo MCP", handle: (*Handler).PatchVariables, method: http.MethodPatch, body: varsBody, fromMCP: true,
			status: http.StatusOK, wantBody: varsJSON, wantCalls: []string{`PatchVariables ["a"] fromMCP=true`},
		},
		{
			name: "definir variáveis: a resposta sem nada", handle: (*Handler).PatchVariables, method: http.MethodPatch, body: varsBody, empty: true,
			status: http.StatusOK, wantBody: emptyVarsJSON, wantCalls: []string{`PatchVariables ["a"] fromMCP=false`},
		},

		{
			name: "buscar com falha do banco", handle: (*Handler).Get, method: http.MethodGet,
			errs:   map[string]error{"Get": failErr(apperr.Internal, "buscar variáveis globais: buscar globais: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Get"},
		},
		{
			name: "buscar com falha do banco, em espanhol", handle: (*Handler).Get, method: http.MethodGet, locale: i18n.Es,
			errs:   map[string]error{"Get": apperr.FromRepository(errors.New("disco cheio"), i18n.New("buscar variáveis globais"))},
			status: http.StatusInternalServerError, wantBody: `{"error":"error interno del servidor"}`, wantCalls: []string{"Get"},
		},
		{
			name: "substituir com falha do banco", handle: (*Handler).Update, method: http.MethodPut, body: `{"variables":[]}`,
			errs:      map[string]error{"Update": failErr(apperr.Internal, "salvar variáveis globais: gravar globais: disco cheio")},
			status:    http.StatusInternalServerError,
			wantBody:  `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"Update variables=[] updatedAt=false [variables]"},
		},
		{
			name: "substituir com erro que ninguém classificou", handle: (*Handler).Update, method: http.MethodPut, body: `{}`,
			errs:      map[string]error{"Update": errors.New(untyped)},
			status:    http.StatusInternalServerError,
			wantBody:  `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"Update variables=nil updatedAt=false []"},
		},
		{
			name: "definir nenhuma variável", handle: (*Handler).PatchVariables, method: http.MethodPatch, body: `{"variables":[]}`,
			errs:   map[string]error{"PatchVariables": failErr(apperr.InvalidInput, "informe ao menos uma variável")},
			status: http.StatusBadRequest, wantBody: `{"error":"informe ao menos uma variável"}`, wantCalls: []string{"PatchVariables [] fromMCP=false"},
		},
		{
			name: "tirar a marca de segredo pelo MCP", handle: (*Handler).PatchVariables, method: http.MethodPatch, fromMCP: true,
			body:      `{"variables":[{"key":"a","secret":false}]}`,
			errs:      map[string]error{"PatchVariables": failErr(apperr.Forbidden, "a marca de segredo só pode ser retirada pela interface")},
			status:    http.StatusForbidden,
			wantBody:  `{"error":"a marca de segredo só pode ser retirada pela interface"}`,
			wantCalls: []string{`PatchVariables ["a"] fromMCP=true`},
		},
		{
			name: "definir variáveis com falha do banco", handle: (*Handler).PatchVariables, method: http.MethodPatch, body: varsBody,
			errs:   map[string]error{"PatchVariables": errors.New(untyped)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{`PatchVariables ["a"] fromMCP=false`},
		},

		{
			name: "substituir com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON,
		},
		{
			name: "substituir com campo desconhecido", handle: (*Handler).Update, method: http.MethodPut, body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON,
		},
		{
			name: "substituir sem corpo", handle: (*Handler).Update, method: http.MethodPut,
			status: http.StatusBadRequest, wantBody: emptyErrJSON,
		},
		{
			name: "substituir com corpo um byte além do teto", handle: (*Handler).Update, method: http.MethodPut,
			body:   atLimit(`{"variables":[{"key":"k","value":"`, `"}]}`, handler.MaxRequestBody+1),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON,
		},
		{
			name: "substituir com o maior corpo que cabe", handle: (*Handler).Update, method: http.MethodPut,
			body:   atLimit(`{"variables":[{"key":"k","value":"`, `"}]}`, handler.MaxRequestBody),
			status: http.StatusOK, wantBody: globalsJSON, wantCalls: []string{`Update variables=["k"] updatedAt=false [variables]`},
		},
		{
			name: "definir variáveis com corpo malformado", handle: (*Handler).PatchVariables, method: http.MethodPatch, body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON,
		},
		{
			name: "definir variáveis com campo desconhecido", handle: (*Handler).PatchVariables, method: http.MethodPatch, body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON,
		},
		{
			name: "definir variáveis sem corpo", handle: (*Handler).PatchVariables, method: http.MethodPatch,
			status: http.StatusBadRequest, wantBody: emptyErrJSON,
		},
		{
			name: "definir variáveis com corpo um byte além do teto", handle: (*Handler).PatchVariables, method: http.MethodPatch,
			body:   atLimit(`{"variables":[{"key":"k","value":"`, `"}]}`, handler.MaxRequestBody+1),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON,
		},
		{
			name: "definir variáveis com o maior corpo que cabe", handle: (*Handler).PatchVariables, method: http.MethodPatch,
			body:   atLimit(`{"variables":[{"key":"k","value":"`, `"}]}`, handler.MaxRequestBody),
			status: http.StatusOK, wantBody: varsJSON, wantCalls: []string{`PatchVariables ["k"] fromMCP=false`},
		},
	})
}
