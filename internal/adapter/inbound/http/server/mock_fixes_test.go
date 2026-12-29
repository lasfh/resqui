package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/mock"
)

// isolatedMockExecutor estende testMockExecutor informando o isolamento,
// como mockjs.Supervisor.
type isolatedMockExecutor struct {
	*testMockExecutor
	isolamento string
}

func (e isolatedMockExecutor) Isolation() string { return e.isolamento }

// O estado do mock informa o isolamento dos trabalhadores no GET e no reset;
// sem executor que o implemente, o campo é omitido.
func TestMockStateReportsIsolation(t *testing.T) {
	e := &testMockExecutor{}
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	app := New(Config{}, Deps{Repository: st, Executor: isolatedMockExecutor{e, mock.MockSandboxSeatbelt}}, slog.New(slog.DiscardHandler))
	h := harnessDe(t, app)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		path := "/api/collections/" + col + "/mock/state"
		if method == http.MethodPost {
			path += "/reset"
		}
		var state mock.MockState
		if code := h.do(method, path, nil, &state); code != http.StatusOK || state.Sandbox != mock.MockSandboxSeatbelt {
			t.Errorf("%s %s = %d %+v", method, path, code, state)
		}
	}

	// Sem o método, o campo some do JSON.
	h2 := harnessWithExecutor(t, &testMockExecutor{})
	col2 := h2.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	_, raw := h2.rawSyncRequest(http.MethodGet, "/api/collections/"+col2+"/mock/state", nil, nil)
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded["sandbox"]; ok {
		t.Errorf("sandbox sem executor que o saiba: %s", raw)
	}
}

// harnessDe é o harness da API em cima de um servidor já montado.
func harnessDe(t *testing.T, servidor *Server) *harness {
	t.Helper()
	srv := httptest.NewServer(servidor.Handler())
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv}
}

// O programa dos mocks com código não deve carregar os corpos dos mocks de
// resposta fixa: com 8 MiB de corpos fixos, a leitura aloca menos de 1 MiB.
func TestCollectionProgramSkipsStaticMockBodies(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	loader := svcmock.NewProgramLoader(st)
	ctx := t.Context()
	col := &collection.Collection{Name: "Loja"}
	if err := st.CreateCollection(ctx, col); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("x", 1<<20)
	for i := range 8 {
		m := &mock.Mock{CollectionID: col.ID, Name: "fixo" + string(rune('a'+i)), Method: "GET", Path: "/f", Body: body, Enabled: true}
		if err := st.CreateMock(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	codeMock := &mock.Mock{CollectionID: col.ID, Name: "c", Method: "POST", Path: "/c/{{id}}", Kind: mock.MockKindCode,
		Code: "function handle(){ return {} }", Enabled: true}
	if err := st.CreateMock(ctx, codeMock); err != nil {
		t.Fatal(err)
	}

	if _, err := loader.CollectionProgram(ctx, col.ID); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	prog, err := loader.CollectionProgram(ctx, col.ID)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if len(prog.Sources) != 1 || prog.Sources[0].MockID != codeMock.ID || prog.Sources[0].Path != "/c/{{id}}" || prog.Sources[0].Code != codeMock.Code {
		t.Fatalf("programa = %+v", prog)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 1<<20 {
		t.Errorf("ler o programa alocou %d KiB: leu os corpos dos mocks fixos", allocated>>10)
	}
}
