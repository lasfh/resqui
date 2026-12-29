package run

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
)

func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	const (
		untypedErr   = "erro que ninguém classificou"
		emptySummary = `requisição=nenhuma coleção="" ambiente="" opções= histórico=ausente stream=false semScripts=false fluxo=nil`
	)
	routes := []struct {
		name  string
		serve func(*Handler, http.ResponseWriter, *http.Request)
		body  string
		calls []string
	}{
		{"executar a salva", (*Handler).Saved, `{}`, []string{"GetRequest r1", "Saved (a que o GetRequest devolveu) " + emptySummary}},
		{"executar a avulsa", (*Handler).AdHoc, `{}`, []string{"AdHoc " + emptySummary}},
	}

	caseCount := 0
	for _, route := range routes {
		for i, call := range route.calls {
			method, _, _ := strings.Cut(call, " ")
			caseCount++
			t.Run(route.name+": "+method+" falha", func(t *testing.T) {
				svc := &fakeRunService{errs: map[string]error{method: errors.New(untypedErr)}}
				var log bytes.Buffer
				h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)), handler.NewLifecycle())

				r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(route.body))
				r.SetPathValue("id", "r1")
				rec := httptest.NewRecorder()
				w := &singleWriter{ResponseWriter: rec}
				route.serve(h, w, r)

				if rec.Code != http.StatusInternalServerError || w.writes != 1 {
					t.Errorf("status = %d, escrito %d vez(es); quer 500, uma vez", rec.Code, w.writes)
				}
				if got, want := strings.TrimSuffix(rec.Body.String(), "\n"), `{"error":"erro interno do servidor"}`; got != want {
					t.Errorf("corpo = %s\nquer   %s", got, want)
				}
				if want := route.calls[:i+1]; !slices.Equal(svc.calls, want) {
					t.Errorf("o serviço recebeu\n  %q\nquer\n  %q", svc.calls, want)
				}
				if got := log.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "level=ERROR") || !strings.Contains(got, untypedErr) {
					t.Errorf("quer um registro de erro no log, com a causa; o log:\n%s", got)
				}
			})
		}
	}
	if caseCount != 3 {
		t.Fatalf("%d casos montados, quer 3: uma rota ou uma chamada ficou de fora", caseCount)
	}
}
