package history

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

func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	const untyped = "erro que ninguém classificou"
	routes := []struct {
		name   string
		handle func(*Handler, http.ResponseWriter, *http.Request)
		method string
		calls  []string
	}{
		{"listar", (*Handler).List, http.MethodGet, []string{"List 0"}},
		{"limpar", (*Handler).Clear, http.MethodDelete, []string{"Clear"}},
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

				rr := httptest.NewRecorder()
				w := &singleResponse{ResponseWriter: rr}
				route.handle(h, w, httptest.NewRequest(route.method, "/api/history", nil))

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
	if caseCount != 2 {
		t.Fatalf("%d casos montados, quer 2: uma rota ou uma chamada ficou de fora", caseCount)
	}
}
