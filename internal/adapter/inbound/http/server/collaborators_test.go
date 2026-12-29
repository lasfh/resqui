package server

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Colaboradores opcionais (mocks, executor e serviços) chegam via Deps; rotas
// respondem à ausência quando nil e passam a atender quando fornecidos.
func TestMockAndServiceCollaboratorsEachRouteWithoutAndWith(t *testing.T) {
	a := newReassemblableAPI(t)
	h := a.harness
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	base := "/api/collections/" + col
	doReq := func(method, path string, body any) (int, string) {
		t.Helper()
		code, raw := h.rawSyncRequest(method, path, body, nil)
		return code, string(raw)
	}

	t.Run("o gerente de mocks", func(t *testing.T) {
		disabled := map[string]any{"enabled": false, "port": 0}
		if code, raw := doReq(http.MethodPut, base+"/mock", disabled); code != http.StatusServiceUnavailable || !strings.Contains(raw, "este processo não tem servidor mock") {
			t.Fatalf("PUT do mock sem gerente = %d %s", code, raw)
		}
		mocks := mockserver.NewManager("127.0.0.1", svcmock.NewProgramLoader(a.st).CollectionRoutes, slog.New(slog.DiscardHandler))
		t.Cleanup(mocks.Close)
		a.remontar(func(deps *Deps) { deps.Mocks = mocks })
		if code, raw := doReq(http.MethodPut, base+"/mock", disabled); code != http.StatusOK {
			t.Errorf("PUT do mock com o gerente = %d %s", code, raw)
		}
	})

	t.Run("o executor do mock com código", func(t *testing.T) {
		tryPayload := map[string]any{"code": codigoDeTeste}
		if code, raw := doReq(http.MethodPost, base+"/mocks/try", tryPayload); code != http.StatusServiceUnavailable {
			t.Fatalf("teste sem executor = %d %s", code, raw)
		}
		e := isolatedMockExecutor{testMockExecutor: &testMockExecutor{}, isolamento: dommock.MockSandboxSeatbelt}
		a.remontar(func(deps *Deps) { deps.Executor = e })
		if code, raw := doReq(http.MethodPost, base+"/mocks/try", tryPayload); code != http.StatusOK || !strings.Contains(raw, `"logs":["oi"]`) {
			t.Errorf("teste com o executor = %d %s", code, raw)
		}
		// O estado do mock passa a dizer o sandbox, que é o executor que sabe.
		var state dommock.MockState
		if code := h.do(http.MethodGet, base+"/mock/state", nil, &state); code != http.StatusOK || state.Sandbox != dommock.MockSandboxSeatbelt {
			t.Errorf("estado com o executor = %d %+v", code, state)
		}
	})

	t.Run("o gerente dos serviços", func(t *testing.T) {
		if code, raw := doReq(http.MethodGet, "/api/services/presets", nil); code != http.StatusServiceUnavailable {
			t.Fatalf("predefinições sem gerente = %d %s", code, raw)
		}
		if code, raw := doReq(http.MethodGet, base+"/mock", nil); code != http.StatusOK || !strings.Contains(raw, `"services":[]`) {
			t.Fatalf("mock da coleção sem gerente dos serviços = %d %s", code, raw)
		}
		a.remontar(func(deps *Deps) { deps.Services = newFakeServiceManager() })
		if code, raw := doReq(http.MethodGet, "/api/services/presets", nil); code != http.StatusOK {
			t.Errorf("predefinições com o gerente dos serviços = %d %s", code, raw)
		}
		// O mock da coleção passa a dizer o estado que o gerente dá a cada
		// serviço dela.
		svc := createService(t, h, col, testService("api", "/api"))
		if code, raw := doReq(http.MethodGet, base+"/mock", nil); code != http.StatusOK || !strings.Contains(raw, `"id":"`+svc.ID+`"`) || strings.Contains(raw, `"state":"no-engine"`) {
			t.Errorf("mock da coleção com o gerente dos serviços = %d %s", code, raw)
		}
	})
}
