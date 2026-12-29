package example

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
		{"guardar", (*Handler).Create, http.MethodPost, `{"name":"ok","status":200}`,
			[]string{"GetRequest r1", `Create (fetched) "ok" status=200`}},
		{"trocar", (*Handler).Update, http.MethodPut, `{"name":"ok","status":200}`,
			[]string{"GetRequest r1", "CheckExample (fetched) e1", `Update (fetched) e1 "ok" status=200`}},
		{"apagar", (*Handler).Delete, http.MethodDelete, "", []string{"Delete r1 e1"}},
		{"criar o mock", (*Handler).CreateMock, http.MethodPost, "", []string{"CreateMock r1 e1"}},
	}

	var cases []testCase
	for _, r := range routes {
		for i, call := range r.calls {
			method, _, _ := strings.Cut(call, " ")
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", handle: r.handle, method: r.method, id: "r1", eid: "e1", body: r.body,
				warnings: oneWarning,
				errs:     map[string]error{method: errors.New(untyped)},
				status:   http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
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
	svc := &fakeService{errs: map[string]error{"Delete": errors.New("disco cheio")}}
	var logBuf bytes.Buffer
	h := NewHandler(svc, slog.New(slog.NewTextHandler(&logBuf, nil)))
	r := httptest.NewRequest(http.MethodDelete, "/api/requests/r1/examples/e1", nil)
	r.SetPathValue("id", "r1")
	r.SetPathValue("eid", "e1")
	r.Pattern = "DELETE /api/requests/{id}/examples/{eid}"
	h.Delete(httptest.NewRecorder(), r)
	if got := logBuf.String(); !strings.Contains(got, "level=ERROR") || !strings.Contains(got, `route="DELETE /api/requests/{id}/examples/{eid}"`) || !strings.Contains(got, `error="disco cheio"`) {
		t.Errorf("registro = %q, quer o erro com a rota e a causa", got)
	}
}
