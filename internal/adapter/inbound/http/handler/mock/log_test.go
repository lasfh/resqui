package mock

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	const untyped = "erro que ninguém classificou"
	routes := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		calls  []string
	}{
		{"a visão geral", (*Handler).ListServers, http.MethodGet, "", []string{"ListServers"}},
		{"o servidor de mock", (*Handler).GetCollection, http.MethodGet, "", []string{"GetCollection c1"}},
		{"configurar", (*Handler).UpdateCollection, http.MethodPut, `{}`, []string{"GetConfig c1",
			`UpdateCollection c1 (a que o GetConfig devolveu) enabled=false collectionId=c1 port=9000 seed={"n":1} peloMCP=false`}},
		{"listar os mocks", (*Handler).List, http.MethodGet, "", []string{"List c1"}},
		{"criar mock", (*Handler).Create, http.MethodPost, `{}`, []string{"Novo", `Create c1 "" status=200 enabled=true path=/ peloMCP=false`}},
		{"buscar mock", (*Handler).GetByID, http.MethodGet, "", []string{"GetByID c1"}},
		{"atualizar mock", (*Handler).UpdateByID, http.MethodPut, `{}`, []string{"GetByID c1",
			"ConferirEdicao (o que o GetByID devolveu) peloMCP=false", `UpdateByID (o que o GetByID devolveu) "" [] peloMCP=false`}},
		{"apagar mock", (*Handler).Delete, http.MethodDelete, "", []string{"Delete c1"}},
		{"testar", (*Handler).TryCode, http.MethodPost, `{"path":"/p"}`, []string{"ConferirClienteDoTeste peloMCP=false", "TryCode c1 /p peloMCP=false"}},
		{"ler o estado", (*Handler).GetState, http.MethodGet, "", []string{"GetState c1"}},
		{"zerar o estado", (*Handler).ResetState, http.MethodPost, "", []string{"ResetState c1 peloMCP=false"}},
	}

	var cases []testCase
	for _, r := range routes {
		for i, call := range r.calls {
			method, _, _ := strings.Cut(call, " ")
			if method == "Novo" {
				continue
			}
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", serve: r.serve, method: r.method, id: "c1", body: r.body,
				errs:      map[string]error{method: errors.New(untyped)},
				status:    http.StatusInternalServerError,
				wantBody:  `{"error":"erro interno do servidor"}`,
				wantCalls: r.calls[:i+1],
			})
		}
	}
	if len(cases) != 15 {
		t.Fatalf("%d casos montados, quer 15: uma rota ou uma chamada ficou de fora", len(cases))
	}
	runCases(t, cases)
}
