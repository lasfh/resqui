package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
)

// Piso de rotas que retornam 500 com o banco fechado, evitando falso positivo.
const minFailingRoutes = 70

// Com o banco fechado, cada rota do código é chamada com {} e todo 500 deve
// gerar exatamente um registro de erro no logger injetado. Garante que New e
// routes.Register conectaram o logger em todos os handlers.
func TestEveryServerFailureLogsOnce(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	var log safeBuffer
	logger := slog.New(slog.NewTextHandler(&log, nil))
	// Com os colaboradores ligados, como no processo de verdade: sem eles
	// várias rotas recusam (503) antes de chegar ao banco, e o handler delas
	// ficaria fora da conferência.
	mocks := mockserver.NewManager("127.0.0.1", svcmock.NewProgramLoader(st).CollectionRoutes, slog.New(slog.DiscardHandler))
	t.Cleanup(mocks.Close)
	s := New(Config{}, Deps{Repository: st, Mocks: mocks, Services: newFakeServiceManager(), Executor: &testMockExecutor{}}, logger)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	ids := map[string]string{
		"collections": "c", "folders": "p", "requests": "r", "examples": "x", "environments": "e",
		"flows": "f", "mocks": "m", "services": "s", "files": "a", "docs": "d",
	}
	requested, failed := 0, 0
	for _, route := range packageRoutes(t) {
		// Ficam de fora as rotas que não respondem um pedido comum: o aperto
		// de mão do WebSocket e o console de um serviço, que é um fluxo sem
		// fim.
		if route.padrao == "/api/ws" || strings.HasSuffix(route.padrao, "/events") {
			continue
		}
		var body io.Reader
		switch route.metodo {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
			body = strings.NewReader(`{}`)
		}
		path := strings.ReplaceAll(materializeRoute(route.padrao, ids), "{resto...}", "x")
		r, err := http.NewRequest(route.metodo, srv.URL+path, body)
		if err != nil {
			t.Fatalf("%s: %v", route, err)
		}
		r.Header.Set("Content-Type", "application/json")

		before := strings.Count(log.String(), "level=ERROR")
		resp, err := srv.Client().Do(r)
		if err != nil {
			t.Errorf("%s: %v", route, err)
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		requested++
		if resp.StatusCode != http.StatusInternalServerError {
			continue
		}
		failed++
		if n := strings.Count(log.String(), "level=ERROR") - before; n != 1 {
			t.Errorf("%s respondeu 500 com %d registro(s) de erro no log, quer 1", route, n)
		}
	}
	t.Logf("%d rotas pedidas, %d responderam 500", requested, failed)
	if failed < minFailingRoutes {
		t.Errorf("só %d das %d rotas pedidas responderam 500 com o banco fechado, quer ao menos %d: a conferência esvaziou",
			failed, requested, minFailingRoutes)
	}
}
