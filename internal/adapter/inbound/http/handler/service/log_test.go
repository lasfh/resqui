package service

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	const (
		untypedErr = "erro que ninguém classificou"
		fromUI     = "ConferirCliente peloMCP=false"
	)
	routes := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		id     string
		query  string
		body   string
		calls  []string
	}{
		{"predefinições", (*Handler).ListPresets, http.MethodGet, "", "", "", []string{"ListPresets peloMCP=false"}},
		{"inspecionar imagem", (*Handler).InspectImage, http.MethodGet, "", "?ref=x:1", "", []string{`InspectImage "x:1" peloMCP=false`}},
		{"imagens locais", (*Handler).ListImages, http.MethodGet, "", "", "", []string{"ListImages peloMCP=false"}},
		{"listar", (*Handler).List, http.MethodGet, "c1", "", "", []string{"List c1 peloMCP=false"}},
		{"criar", (*Handler).Create, http.MethodPost, "c1", "", `{"name":"api"}`, []string{fromUI, `Create c1 "api" arquivo=0 peloMCP=false`}},
		{"buscar", (*Handler).Get, http.MethodGet, "s1", "", "", []string{"Get s1 peloMCP=false"}},
		{"gravar", (*Handler).Update, http.MethodPut, "s1", "", `{"name":"outro"}`, []string{fromUI, `Update s1 "outro" arquivo=0 peloMCP=false`}},
		{"apagar", (*Handler).Delete, http.MethodDelete, "s1", "", "", []string{"Delete s1 peloMCP=false"}},
		{"aprovar", (*Handler).Approve, http.MethodPost, "s1", "", "", []string{"Approve s1 peloMCP=false"}},
		{"iniciar", (*Handler).Start, http.MethodPost, "s1", "", "", []string{"Start s1 peloMCP=false"}},
		{"parar", (*Handler).Stop, http.MethodPost, "s1", "", "", []string{"Stop s1 peloMCP=false"}},
		{"reiniciar", (*Handler).Restart, http.MethodPost, "s1", "", "", []string{"Restart s1 peloMCP=false"}},
		{"baixar a imagem", (*Handler).PullImage, http.MethodPost, "s1", "", `{"image":"python:3-alpine"}`, []string{fromUI, `PullImage s1 "python:3-alpine" peloMCP=false`}},
		{"cancelar o download", (*Handler).CancelPull, http.MethodPost, "s1", "", "", []string{"CancelPull s1 peloMCP=false"}},
	}

	caseCount := 0
	for _, r := range routes {
		for i, call := range r.calls {
			caseCount++
			method, _, _ := strings.Cut(call, " ")
			t.Run(r.name+": "+method+" falha", func(t *testing.T) {
				a := &recorder{errs: map[string]error{method: errors.New(untypedErr)}}
				var log bytes.Buffer
				h := newTestHandler(a, nil, &log)

				req := httptest.NewRequest(r.method, "/"+r.query, strings.NewReader(r.body))
				req.SetPathValue("id", r.id)
				rec := httptest.NewRecorder()
				w := &singleWriter{ResponseWriter: rec}
				r.serve(h, w, req)

				if rec.Code != http.StatusInternalServerError {
					t.Errorf("status = %d, quer 500", rec.Code)
				}
				if w.writes != 1 {
					t.Errorf("o status foi escrito %d vezes, quer 1", w.writes)
				}
				if got, want := strings.TrimSuffix(rec.Body.String(), "\n"), `{"error":"erro interno do servidor"}`; got != want {
					t.Errorf("corpo = %s\nquer   %s", got, want)
				}
				if want := r.calls[:i+1]; !slices.Equal(a.calls, want) {
					t.Errorf("o serviço recebeu\n  %s\nquer\n  %s", strings.Join(a.calls, "\n  "), strings.Join(want, "\n  "))
				}
				records := strings.Split(strings.TrimSuffix(log.String(), "\n"), "\n")
				if len(records) != 1 || !strings.Contains(records[0], "level=ERROR") || !strings.Contains(records[0], untypedErr) {
					t.Errorf("quer um registro de erro no log, com a causa; o log:\n%s", log.String())
				}
			})
		}
	}
	if caseCount != 17 {
		t.Fatalf("%d casos montados, quer 17: uma rota ou uma chamada ficou de fora", caseCount)
	}
}
