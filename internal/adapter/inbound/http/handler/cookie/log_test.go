package cookie

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

// Planta falha sem tipo em cada chamada de serviço para garantir 500 e um registro no log.
func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	const untyped = "erro que ninguém classificou"
	routes := []struct {
		name   string
		handle func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		calls  []string
	}{
		{"listar", (*Handler).List, http.MethodGet, "", []string{"List c1"}},
		{"limpar", (*Handler).Clear, http.MethodDelete, "", []string{"Clear c1"}},
		{"remover", (*Handler).Remove, http.MethodPost, `{}`, []string{`Remove c1 domain="" path="" name="" value="" secure=false`}},
	}

	var cases []testCase
	for _, r := range routes {
		for i, call := range r.calls {
			method, _, _ := strings.Cut(call, " ")
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", handle: r.handle, method: r.method, id: "c1", body: r.body,
				errs:   map[string]error{method: errors.New(untyped)},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
				wantCalls: r.calls[:i+1],
			})
		}
	}
	if len(cases) != 3 {
		t.Fatalf("%d casos montados, quer 3: uma rota ou uma chamada ficou de fora", len(cases))
	}
	runCases(t, cases)
}
