package flow

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

// Planta falha sem tipo em cada chamada de serviço para garantir 500 e um registro no log.
func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	const (
		untyped = "erro que ninguém classificou"
		noBody  = `env="" options= history=absent vars=[] until="" draft=none skipScripts=false`
	)
	routes := []struct {
		name   string
		handle func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		calls  []string
	}{
		{"listar", (*Handler).List, http.MethodGet, "", []string{"List f1"}},
		{"criar", (*Handler).Create, http.MethodPost, `{}`, []string{`Create f1 "" steps=[] bodyCollection=""`}},
		{"buscar", (*Handler).Get, http.MethodGet, "", []string{"Get f1"}},
		{"atualizar", (*Handler).Update, http.MethodPut, `{}`, []string{"Get f1", `Update (fetched) "" steps=[] []`}},
		{"remover", (*Handler).Delete, http.MethodDelete, "", []string{"Delete f1"}},
		{"executar", (*Handler).Run, http.MethodPost, `{}`, []string{"Get f1", "Run (fetched) " + noBody}},
	}

	var cases []testCase
	for _, r := range routes {
		for i, call := range r.calls {
			method, _, _ := strings.Cut(call, " ")
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", handle: r.handle, method: r.method, id: "f1", body: r.body,
				errs:   map[string]error{method: errors.New(untyped)},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
				wantCalls: r.calls[:i+1],
			})
		}
	}
	if len(cases) != 8 {
		t.Fatalf("%d casos montados, quer 8: uma rota ou uma chamada ficou de fora", len(cases))
	}
	runCases(t, cases)
}
