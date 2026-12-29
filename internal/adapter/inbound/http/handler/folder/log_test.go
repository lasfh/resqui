package folder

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
	routes := []struct {
		name   string
		handle func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		calls  []string
	}{
		{"criar", (*Handler).Create, http.MethodPost, `{"name":"v1"}`,
			[]string{"GetCollection x1", `Create (fetched) "v1" parent=<root>`}},
		{"buscar", (*Handler).Get, http.MethodGet, "", []string{"Get x1"}},
		{"atualizar", (*Handler).Update, http.MethodPut, `{"name":"outro"}`,
			[]string{"Get x1", `Update (fetched) "outro" [name]`}},
		{"remover", (*Handler).Delete, http.MethodDelete, "", []string{"Delete x1"}},
		{"mover", (*Handler).Move, http.MethodPost, `{"position":2}`, []string{"Move x1 parent=<root> position=2"}},
	}

	var cases []testCase
	for _, r := range routes {
		for i, call := range r.calls {
			method, _, _ := strings.Cut(call, " ")
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", handle: r.handle, method: r.method, id: "x1", body: r.body,
				errs:   map[string]error{method: errors.New(untyped)},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
				wantCalls: r.calls[:i+1],
			})
		}
	}
	if len(cases) != 7 {
		t.Fatalf("%d casos montados, quer 7: uma rota ou uma chamada ficou de fora", len(cases))
	}
	runCases(t, cases)
}

func TestFailureLogIncludesRouteAndError(t *testing.T) {
	svc := &fakeService{errs: map[string]error{"Get": errors.New("disco cheio")}}
	var logBuf bytes.Buffer
	h := NewHandler(svc, slog.New(slog.NewTextHandler(&logBuf, nil)))
	r := httptest.NewRequest(http.MethodGet, "/api/folders/p1", nil)
	r.SetPathValue("id", "p1")
	r.Pattern = "GET /api/folders/{id}"
	h.Get(httptest.NewRecorder(), r)
	if got := logBuf.String(); !strings.Contains(got, "level=ERROR") || !strings.Contains(got, `route="GET /api/folders/{id}"`) || !strings.Contains(got, `error="disco cheio"`) {
		t.Errorf("registro = %q, quer o erro com a rota e a causa", got)
	}
}
