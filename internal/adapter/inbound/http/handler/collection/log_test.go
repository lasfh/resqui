package collection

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
		{"listar", (*Handler).List, http.MethodGet, "", []string{"List"}},
		{"criar", (*Handler).Create, http.MethodPost, `{}`, []string{"New", `Create "" options={30 true false auto false  false false} origin="" source=false fromMCP=false`}},
		{"buscar", (*Handler).Get, http.MethodGet, "", []string{"Get c1"}},
		{"atualizar", (*Handler).Update, http.MethodPut, `{}`, []string{"Get c1",
			`Update (fetched) "" options={45 false false http2 true  false false} [] fromMCP=false`}},
		{"remover", (*Handler).Delete, http.MethodDelete, "", []string{"Delete c1"}},
		{"árvore", (*Handler).Tree, http.MethodGet, "", []string{"Tree c1"}},
		{"definir variáveis", (*Handler).PatchVariables, http.MethodPatch, `{"variables":[{"key":"a"}]}`, []string{`PatchVariables c1 ["a"] fromMCP=false`}},
		{"confiar", (*Handler).Trust, http.MethodPost, "", []string{"Trust c1 fromMCP=false"}},
	}

	var cases []testCase
	for _, r := range routes {
		for i, call := range r.calls {
			method, _, _ := strings.Cut(call, " ")
			if method == "New" {
				continue // os padrões de uma coleção nova não têm como falhar
			}
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", handle: r.handle, method: r.method, id: "c1", body: r.body,
				errs:   map[string]error{method: errors.New(untyped)},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
				wantCalls: r.calls[:i+1],
			})
		}
	}
	if len(cases) != 9 {
		t.Fatalf("%d casos montados, quer 9: uma rota ou uma chamada ficou de fora", len(cases))
	}
	runCases(t, cases)
}
