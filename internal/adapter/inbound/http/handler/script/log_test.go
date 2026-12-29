package script

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

// Cobre falhas sem tipo em todas as chamadas ao serviço, pois essas rotas não
// acessam o banco e ficam fora do teste integrado em internal/adapter/inbound/http/server.
func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	const untypedErr = "erro que ninguém classificou"
	routes := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		calls  []string
	}{
		{"conferir", (*Handler).Check, http.MethodPost, `{}`, []string{`Check ""`}},
		{"variáveis dinâmicas", (*Handler).DynamicVariables, http.MethodGet, "", []string{"DynamicVariables"}},
	}

	var cases []testCase
	for _, r := range routes {
		for i, call := range r.calls {
			method, _, _ := strings.Cut(call, " ")
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", serve: r.serve, method: r.method, body: r.body,
				errs:      map[string]error{method: errors.New(untypedErr)},
				status:    http.StatusInternalServerError,
				wantBody:  `{"error":"erro interno do servidor"}`,
				wantCalls: r.calls[:i+1],
			})
		}
	}
	if len(cases) != 2 {
		t.Fatalf("%d casos montados, quer 2: uma rota ou uma chamada ficou de fora", len(cases))
	}
	runCases(t, cases)
}
