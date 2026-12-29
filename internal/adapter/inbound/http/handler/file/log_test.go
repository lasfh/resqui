package file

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
		upload upload
		calls  []string
	}{
		{"enviar", (*Handler).Upload, http.MethodPost, multipartWith(t, "file", "nota.txt", "", []byte("oi")), []string{`Save "nota.txt" "" 2 bytes: "oi"`}},
		{"buscar", (*Handler).Get, http.MethodGet, upload{}, []string{"Get a1"}},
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

				r := httptest.NewRequest(route.method, "/", bytes.NewReader(route.upload.body))
				r.SetPathValue("id", "a1")
				if route.upload.contentType != "" {
					r.Header.Set("Content-Type", route.upload.contentType)
				}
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
	if caseCount != 2 {
		t.Fatalf("%d casos montados, quer 2: uma rota ou uma chamada ficou de fora", caseCount)
	}
}
