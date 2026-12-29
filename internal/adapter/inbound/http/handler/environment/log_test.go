package environment

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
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
		{"listar", (*Handler).List, http.MethodGet, "", []string{"List e1"}},
		{"criar", (*Handler).Create, http.MethodPost, `{}`, []string{`Create e1 ""`}},
		{"buscar", (*Handler).Get, http.MethodGet, "", []string{"Get e1"}},
		{"atualizar", (*Handler).Update, http.MethodPut, `{}`, []string{"Get e1", `Update (fetched) "" []`}},
		{"remover", (*Handler).Delete, http.MethodDelete, "", []string{"Delete e1"}},
		{"definir variáveis", (*Handler).PatchVariables, http.MethodPatch, `{}`, []string{"PatchVariables e1 [] fromMCP=false"}},
	}

	caseCount := 0
	for _, route := range routes {
		for i, call := range route.calls {
			method, _, _ := strings.Cut(call, " ")
			caseCount++
			t.Run(route.name+": "+method+" falha", func(t *testing.T) {
				svc := &fakeService{errs: map[string]error{method: errors.New(untyped)}}
				var log bytes.Buffer
				h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

				r := httptest.NewRequest(route.method, "/", strings.NewReader(route.body))
				r.SetPathValue("id", "e1")
				rr := httptest.NewRecorder()
				w := &singleResponse{ResponseWriter: rr}
				route.handle(h, w, r)

				if rr.Code != http.StatusInternalServerError || w.count != 1 {
					t.Errorf("status = %d, escrito %d vez(es); quer 500, uma vez", rr.Code, w.count)
				}
				if got, want := strings.TrimSuffix(rr.Body.String(), "\n"), `{"error":"erro interno do servidor"}`; got != want {
					t.Errorf("corpo = %s\nquer   %s", got, want)
				}
				if want := route.calls[:i+1]; !slices.Equal(svc.calls, want) {
					t.Errorf("o serviço recebeu %q, quer %q", svc.calls, want)
				}
				if got := log.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "level=ERROR") || !strings.Contains(got, untyped) {
					t.Errorf("quer um registro de erro no log, com a causa; o log:\n%s", got)
				}
			})
		}
	}
	if caseCount != 7 {
		t.Fatalf("%d casos montados, quer 7: uma rota ou uma chamada ficou de fora", caseCount)
	}
}
