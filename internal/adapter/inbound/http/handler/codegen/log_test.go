package codegen

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Planta falha sem tipo em cada chamada de serviço para garantir 500 e um registro no log.
func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	const untyped = "erro que ninguém classificou"
	const noBody = `draft=none collection="" env="" options= history=absent stream=false skipScripts=false`
	routes := []struct {
		name   string
		handle func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		calls  []string
	}{
		{"listar os alvos", (*Handler).Targets, http.MethodGet, "", []string{"Targets"}},
		{"gerar o código", (*Handler).Generate, http.MethodPost, `{"target":"curl"}`,
			[]string{`Generate target="curl" request="" draft=none env="" shell=""`}},
		{"exportar para cURL", (*Handler).ExportCurl, http.MethodPost, `{}`,
			[]string{"GetRequest r1", "ExportCurl (fetched) " + noBody}},
	}

	var cases []testCase
	for _, r := range routes {
		for i, call := range r.calls {
			method, _, _ := strings.Cut(call, " ")
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", handle: r.handle, method: r.method, id: "r1", body: r.body,
				errs:   map[string]error{method: errors.New(untyped)},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
				wantCalls: r.calls[:i+1],
			})
		}
	}
	if len(cases) != 4 {
		t.Fatalf("%d casos montados, quer 4: uma rota ou uma chamada ficou de fora", len(cases))
	}
	runCases(t, cases)
}

func TestFailureLogIncludesRouteAndError(t *testing.T) {
	var log bytes.Buffer
	h := NewHandler(&fakeService{errs: map[string]error{"GetRequest": errors.New("disco cheio")}}, slog.New(slog.NewTextHandler(&log, nil)))
	r := httptest.NewRequest(http.MethodPost, "/api/requests/r1/curl", nil)
	r.Pattern = "POST /api/requests/{id}/curl"
	rr := httptest.NewRecorder()
	h.ExportCurl(rr, r)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, quer 500", rr.Code)
	}
	entry := log.String()
	for _, part := range []string{"level=ERROR", `route="POST /api/requests/{id}/curl"`, `error="disco cheio"`} {
		if !strings.Contains(entry, part) {
			t.Errorf("o registro não tem %s:\n%s", part, entry)
		}
	}
	if strings.Contains(entry, "/api/requests/r1/curl") {
		t.Errorf("o registro leva o caminho, com o id, e não o padrão da rota:\n%s", entry)
	}
}
