package script

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	validJSON      = `{"ok":true}`
	withErrorJSON  = `{"ok":false,"error":{"name":"SyntaxError","message":"Unexpected token )","line":3,"column":4}}`
	emptyErrorJSON = `{"ok":false,"error":{"name":"","message":"","line":0,"column":0}}`
	emptyResJSON   = `{"ok":false}`
	dynamicJSON    = `{"names":["$guid","$timestamp"]}`
)

type fakeScriptService struct {
	*recorder
	result   *dto.CheckResult
	names    []string
	nilNames bool
}

func (s *fakeScriptService) Check(ctx context.Context, code string) (dto.CheckResult, error) {
	codeDesc := fmt.Sprintf("%q", code)
	if len(code) > 64 {
		codeDesc = fmt.Sprintf("(%d bytes)", len(code))
	}
	if err := s.record(ctx, "Check %s", codeDesc); err != nil {
		return dto.CheckResult{}, err
	}
	if s.result != nil {
		return *s.result, nil
	}
	return dto.CheckResult{OK: true}, nil
}

func (s *fakeScriptService) DynamicVariables(ctx context.Context) ([]string, error) {
	if err := s.record(ctx, "DynamicVariables"); err != nil {
		return nil, err
	}
	if s.nilNames {
		return nil, nil
	}
	if s.names != nil {
		return s.names, nil
	}
	return []string{"$guid", "$timestamp"}, nil
}

func TestRoutes(t *testing.T) {
	const untypedErr = "erro que ninguém classificou"
	const wrapperLen = len(`{"code":""}`)
	runCases(t, []testCase{
		{
			name: "conferir", serve: (*Handler).Check, method: http.MethodPost, body: `{"code":"pm.test('x')"}`,
			status: http.StatusOK, wantBody: validJSON, wantCalls: []string{`Check "pm.test('x')"`},
		},
		{
			name: "conferir: sem código", serve: (*Handler).Check, method: http.MethodPost, body: `{}`,
			status: http.StatusOK, wantBody: validJSON, wantCalls: []string{`Check ""`},
		},
		{
			name: "conferir: código null", serve: (*Handler).Check, method: http.MethodPost, body: `{"code":null}`,
			status: http.StatusOK, wantBody: validJSON, wantCalls: []string{`Check ""`},
		},
		{
			name: "conferir: o script com erro responde 200", serve: (*Handler).Check, method: http.MethodPost, body: `{"code":"\n\n   )"}`,
			result: &dto.CheckResult{Error: &dto.ScriptError{Name: "SyntaxError", Message: "Unexpected token )", Line: 3, Column: 4}},
			status: http.StatusOK, wantBody: withErrorJSON, wantCalls: []string{`Check "\n\n   )"`},
		},
		{
			name: "conferir: o erro sem nada", serve: (*Handler).Check, method: http.MethodPost, body: `{"code":"x"}`,
			result: &dto.CheckResult{Error: &dto.ScriptError{}},
			status: http.StatusOK, wantBody: emptyErrorJSON, wantCalls: []string{`Check "x"`},
		},
		{
			name: "conferir: o resultado sem nada", serve: (*Handler).Check, method: http.MethodPost, body: `{"code":"x"}`,
			result: &dto.CheckResult{},
			status: http.StatusOK, wantBody: emptyResJSON, wantCalls: []string{`Check "x"`},
		},
		{
			name: "variáveis dinâmicas", serve: (*Handler).DynamicVariables, method: http.MethodGet,
			status: http.StatusOK, wantBody: dynamicJSON, wantCalls: []string{"DynamicVariables"},
		},
		{
			name: "variáveis dinâmicas: nenhuma", serve: (*Handler).DynamicVariables, method: http.MethodGet, names: []string{},
			status: http.StatusOK, wantBody: `{"names":[]}`, wantCalls: []string{"DynamicVariables"},
		},
		{
			name: "variáveis dinâmicas: a lista nula", serve: (*Handler).DynamicVariables, method: http.MethodGet, nilNames: true,
			status: http.StatusOK, wantBody: `{"names":null}`, wantCalls: []string{"DynamicVariables"},
		},

		{
			name: "conferir o script que passa do teto do sandbox", serve: (*Handler).Check, method: http.MethodPost, body: `{"code":"x"}`,
			errs:   map[string]error{"Check": appErr(apperr.TooLarge, "o script passa do limite de 1 MiB")},
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"o script passa do limite de 1 MiB"}`, wantCalls: []string{`Check "x"`},
		},
		{
			name: "conferir o script que passa do teto do sandbox, em inglês", serve: (*Handler).Check, method: http.MethodPost, body: `{"code":"x"}`, locale: i18n.En,
			errs:   map[string]error{"Check": apperr.Fail(apperr.TooLarge, i18n.Errorf("o script passa do limite de %d MiB", 1))},
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"the script exceeds the 1 MiB limit"}`, wantCalls: []string{`Check "x"`},
		},
		{
			name: "conferir com erro que ninguém classificou", serve: (*Handler).Check, method: http.MethodPost, body: `{"code":"x"}`,
			errs:   map[string]error{"Check": errors.New(untypedErr)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{`Check "x"`},
		},
		{
			name: "variáveis dinâmicas com erro que ninguém classificou", serve: (*Handler).DynamicVariables, method: http.MethodGet,
			errs:   map[string]error{"DynamicVariables": errors.New(untypedErr)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"DynamicVariables"},
		},

		{
			name: "conferir com corpo malformado", serve: (*Handler).Check, method: http.MethodPost, body: malformed,
			status: http.StatusBadRequest, wantBody: errEOF,
		},
		{
			name: "conferir com campo desconhecido", serve: (*Handler).Check, method: http.MethodPost, body: unknownField,
			status: http.StatusBadRequest, wantBody: errUnknownField,
		},
		{
			name: "conferir sem corpo", serve: (*Handler).Check, method: http.MethodPost,
			status: http.StatusBadRequest, wantBody: errEmpty,
		},
		{
			name: "conferir com corpo um byte além do teto", serve: (*Handler).Check, method: http.MethodPost,
			body:   fillToLimit(`{"code":"`, `"}`, handler.MaxRequestBody+1),
			status: http.StatusRequestEntityTooLarge, wantBody: errTooLarge,
		},
		{
			name: "conferir com o maior corpo que cabe", serve: (*Handler).Check, method: http.MethodPost,
			body:   fillToLimit(`{"code":"`, `"}`, handler.MaxRequestBody),
			status: http.StatusOK, wantBody: validJSON, wantCalls: []string{fmt.Sprintf("Check (%d bytes)", handler.MaxRequestBody-wrapperLen)},
		},
	})
}
