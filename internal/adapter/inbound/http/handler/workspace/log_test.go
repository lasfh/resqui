package workspace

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
	const untypedErr = "erro que ninguém classificou"
	routes := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		calls  []string
	}{
		{"buscar", (*Handler).Get, http.MethodGet, "", []string{"Get"}},
		{"gravar", (*Handler).Update, http.MethodPut, `{}`, []string{"Save [] ativa="}},
	}

	caseCount := 0
	for _, route := range routes {
		for i, call := range route.calls {
			method, _, _ := strings.Cut(call, " ")
			caseCount++
			t.Run(route.name+": "+method+" falha", func(t *testing.T) {
				svc := &fakeWorkspaceService{errs: map[string]error{method: errors.New(untypedErr)}}
				var log bytes.Buffer
				h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

				rec := httptest.NewRecorder()
				w := &singleWriter{ResponseWriter: rec}
				route.serve(h, w, httptest.NewRequest(route.method, "/", strings.NewReader(route.body)))

				if rec.Code != http.StatusInternalServerError || w.writes != 1 {
					t.Errorf("status = %d, escrito %d vez(es); quer 500, uma vez", rec.Code, w.writes)
				}
				if got, want := strings.TrimSuffix(rec.Body.String(), "\n"), `{"error":"erro interno do servidor"}`; got != want {
					t.Errorf("corpo = %s\nquer   %s", got, want)
				}
				if want := route.calls[:i+1]; !slices.Equal(svc.calls, want) {
					t.Errorf("o serviço recebeu %q, quer %q", svc.calls, want)
				}
				if got := log.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "level=ERROR") || !strings.Contains(got, untypedErr) {
					t.Errorf("quer um registro de erro no log, com a causa; o log:\n%s", got)
				}
			})
		}
	}
	if caseCount != 2 {
		t.Fatalf("%d casos montados, quer 2: uma rota ou uma chamada ficou de fora", caseCount)
	}
}
