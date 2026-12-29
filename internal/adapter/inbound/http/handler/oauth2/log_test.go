package oauth2

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

// Cobre falhas sem tipo em todas as chamadas ao serviço, pois com corpo {} o
// teste integrado em internal/adapter/inbound/http/server não alcança o banco.
func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	routes := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		target string
		body   string
		calls  []string
	}{
		{"estado", (*Handler).Status, http.MethodPost, "", `{}`, []string{`Status tipo="" grant="" coleção="" ambiente="" force=false retorno=` + testCallbackURL}},
		{"obter o token", (*Handler).Token, http.MethodPost, "", `{}`, []string{`Token tipo="" grant="" coleção="" ambiente="" force=false retorno=` + testCallbackURL}},
		{"esquecer", (*Handler).Forget, http.MethodDelete, "", `{}`, []string{`Forget tipo="" grant="" coleção="" ambiente="" force=false`}},
		{"consultar a pendência", (*Handler).Pending, http.MethodGet, "", "", []string{`Pending "s1"`}},
		{"colar", (*Handler).Paste, http.MethodPost, "", `{}`, []string{`Paste "s1" ""`}},
		{"o retorno do provedor", (*Handler).Callback, http.MethodGet, "/oauth2/callback?state=s1", "", []string{`Callback "s1" "/oauth2/callback?state=s1"`}},
	}

	var cases []testCase
	for _, r := range routes {
		for i, call := range r.calls {
			method, _, _ := strings.Cut(call, " ")
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", serve: r.serve, method: r.method, target: r.target, state: "s1", body: r.body,
				errs:      map[string]error{method: errors.New(untypedErr)},
				status:    http.StatusInternalServerError,
				wantBody:  `{"error":"erro interno do servidor"}`,
				wantCalls: r.calls[:i+1],
			})
		}
	}
	if len(cases) != 6 {
		t.Fatalf("%d casos montados, quer 6: uma rota ou uma chamada ficou de fora", len(cases))
	}
	runCases(t, cases)
}
