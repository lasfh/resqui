package request

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	const untypedErr = "erro que ninguém classificou"
	routes := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		calls  []string
	}{
		{"criar", (*Handler).Create, http.MethodPost, `{"name":"listar"}`,
			[]string{"GetCollection x1", `Create (a que o GetCollection devolveu) "listar" pasta=<raiz> exemplos=0`}},
		{"buscar", (*Handler).Get, http.MethodGet, "", []string{"Get x1"}},
		{"atualizar", (*Handler).Update, http.MethodPut, `{"name":"outro"}`,
			[]string{"Get x1", `Update (o que o Get devolveu) "outro" [name]`}},
		{"remover", (*Handler).Delete, http.MethodDelete, "", []string{"Delete x1"}},
		{"mover", (*Handler).Move, http.MethodPost, `{"position":2}`, []string{"Move x1 pasta=<raiz> posição=2"}},
		{"duplicar", (*Handler).Duplicate, http.MethodPost, "", []string{"Duplicate x1"}},
	}

	var cases []testCase
	for _, r := range routes {
		for i, call := range r.calls {
			method, _, _ := strings.Cut(call, " ")
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", serve: r.serve, method: r.method, id: "x1", body: r.body,
				warnings:  twoWarnings,
				errs:      map[string]error{method: errors.New(untypedErr)},
				status:    http.StatusInternalServerError,
				wantBody:  `{"error":"erro interno do servidor"}`,
				wantCalls: r.calls[:i+1],
			})
		}
	}
	if len(cases) != 8 {
		t.Fatalf("%d casos montados, quer 8: uma rota ou uma chamada ficou de fora", len(cases))
	}
	runCases(t, cases)
}

func TestFailureLogIncludesRouteAndError(t *testing.T) {
	svc := &fakeRequestService{errs: map[string]error{"Get": errors.New("disco cheio")}}
	var logBuf bytes.Buffer
	h := NewHandler(svc, slog.New(slog.NewTextHandler(&logBuf, nil)))
	r := httptest.NewRequest(http.MethodGet, "/api/requests/r1", nil)
	r.SetPathValue("id", "r1")
	r.Pattern = "GET /api/requests/{id}"
	h.Get(httptest.NewRecorder(), r)
	if got := logBuf.String(); !strings.Contains(got, "level=ERROR") || !strings.Contains(got, `route="GET /api/requests/{id}"`) || !strings.Contains(got, `error="disco cheio"`) {
		t.Errorf("registro = %q, quer o erro com a rota e a causa", got)
	}
}
