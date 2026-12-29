package mockserver

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// Sem executor, o mock com código falha fechado: 503, sem rodar nada neste
// processo, com o header dizendo qual mock respondeu e a mensagem no idioma
// do pedido. O mock de resposta fixa da mesma coleção continua servindo. O
// teste chama o manipulador direto, sem porta.
func TestCodeMockWithoutExecutorReturns503(t *testing.T) {
	mocks := []*dommock.Mock{
		{Name: "codigo", Method: "POST", Path: "/produtos", Kind: dommock.MockKindCode,
			Code: "function handle(){ return {status: 201} }", Enabled: true},
		mk("listar", "GET", "/produtos", 200, "[]"),
	}
	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) { return RoutesOf(mocks), nil }, nil)

	cases := []struct{ locale, want string }{
		{"", "o executor de mocks com código não está disponível"},
		{"en", "the code mock executor is not available"},
		{"es", "el ejecutor de mocks con código no está disponible"},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPost, "/produtos", nil)
		if c.locale != "" {
			r.Header.Set("Accept-Language", c.locale)
		}
		w := httptest.NewRecorder()
		m.serve(w, r, "c1")
		if w.Code != http.StatusServiceUnavailable || w.Header().Get(MockHeader) != "codigo" {
			t.Fatalf("%q: status %d, %s %q", c.locale, w.Code, MockHeader, w.Header().Get(MockHeader))
		}
		var body struct {
			Error string `json:"error"`
		}
		if err := json.NewDecoder(w.Body).Decode(&body); err != nil || body.Error != c.want {
			t.Errorf("%q: error = %q, %v", c.locale, body.Error, err)
		}
	}

	w := httptest.NewRecorder()
	m.serve(w, httptest.NewRequest(http.MethodGet, "/produtos", nil), "c1")
	if w.Code != http.StatusOK || w.Body.String() != "[]" {
		t.Errorf("mock fixo = %d %q", w.Code, w.Body.String())
	}
}

// testExecutor é o dublê do executor: guarda o que recebeu e devolve o
// resultado pedido.
type testExecutor struct {
	mu       sync.Mutex
	result   Result
	requests []dommock.MockHTTPRequest
	mocks    []string
	locales  []i18n.Locale
	stopped  []string
}

func (e *testExecutor) Handle(ctx context.Context, prog Program, mockID string, req dommock.MockHTTPRequest) Result {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.requests = append(e.requests, req)
	e.mocks = append(e.mocks, mockID)
	e.locales = append(e.locales, i18n.FromContext(ctx))
	return e.result
}

func (e *testExecutor) Stop(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopped = append(e.stopped, id)
}

// managerWithCode monta um gerente com um mock com código em POST
// /produtos/{{id}} e o executor de teste; trusted é a confiança da
// coleção.
func managerWithCode(t *testing.T, e *testExecutor, trusted bool) *Manager {
	t.Helper()
	mocks := []*dommock.Mock{{ID: "m1", Name: "criar", Method: "POST", Path: "/produtos/{{id}}", Kind: dommock.MockKindCode,
		Code: "function handle(){}", Enabled: true}}
	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) { return RoutesOf(mocks), nil }, slog.New(slog.DiscardHandler))
	m.UseExecutor(e, func(_ context.Context, id string) (Program, error) {
		return Program{CollectionID: id, Trusted: trusted, Sources: []Source{{MockID: "m1", Method: "POST", Path: "/produtos/{{id}}", Code: "x"}}}, nil
	})
	return m
}

func TestCodeMockForwardsRequestAndWritesResponse(t *testing.T) {
	e := &testExecutor{result: Result{Response: &dommock.MockHTTPResponse{Status: 201, Body: `{"ok":true}`,
		Headers: [][2]string{{"Content-Type", "application/json"}, {"X-Total", "1"}, {"Set-Cookie", "s=1"},
			{"Content-Length", "999"}, {"Access-Control-Allow-Origin", "https://mal.example"}, {"X-Resqui-Mock", "outro"}}}}}
	m := managerWithCode(t, e, true)
	r := httptest.NewRequest(http.MethodPost, "/produtos/42?pagina=2", strings.NewReader(`{"nome":"x"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept-Language", "es")
	w := httptest.NewRecorder()
	m.serve(w, r, "c1")

	if w.Code != 201 || w.Body.String() != `{"ok":true}` || w.Header().Get("X-Total") != "1" || w.Header().Get(MockHeader) != "criar" {
		t.Fatalf("resposta = %d %q %v", w.Code, w.Body.String(), w.Header())
	}
	for _, forbidden := range []string{"Set-Cookie", "Content-Length"} {
		if w.Header().Get(forbidden) != "" {
			t.Errorf("%s passou: %q", forbidden, w.Header().Get(forbidden))
		}
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("o CORS é do servidor: %q", w.Header().Get("Access-Control-Allow-Origin"))
	}
	if len(e.requests) != 1 || e.mocks[0] != "m1" || e.locales[0] != i18n.Es {
		t.Fatalf("executor recebeu %+v %v %v", e.requests, e.mocks, e.locales)
	}
	req := e.requests[0]
	if req.Method != "POST" || req.Path != "/produtos/42" || req.Query != "pagina=2" || req.Body != `{"nome":"x"}` {
		t.Errorf("pedido = %+v", req)
	}
}

func TestCodeMockErrorsMapToStatus(t *testing.T) {
	cases := []struct {
		err            dommock.MockCodeError
		retryAfter     time.Duration
		status         int
		retry, snippet string
	}{
		{dommock.MockCodeError{Kind: dommock.MockErrorRuntime, Message: "TypeError: x", Line: 3, Column: 7}, 0, 500, "", "the code mock failed: TypeError: x (line 3, column 7)"},
		{dommock.MockCodeError{Kind: dommock.MockErrorSyntax, Message: "SyntaxError: y"}, 0, 500, "", "the code mock failed: SyntaxError: y"},
		{dommock.MockCodeError{Kind: dommock.MockErrorInvalidResponse, Message: "status 99"}, 0, 500, "", "returned an invalid response: status 99"},
		{dommock.MockCodeError{Kind: dommock.MockErrorTimeout, Message: "passou de 1 s"}, 0, 504, "", "passou de 1 s"},
		{dommock.MockCodeError{Kind: dommock.MockErrorMemory, Message: "memória"}, 0, 503, "1", "memória"},
		{dommock.MockCodeError{Kind: dommock.MockErrorUnavailable, Message: "pausado"}, 29500 * time.Millisecond, 503, "30", "pausado"},
	}
	for _, c := range cases {
		e := &testExecutor{result: Result{Error: &c.err, RetryAfter: c.retryAfter}}
		m := managerWithCode(t, e, true)
		r := httptest.NewRequest(http.MethodPost, "/produtos/1", nil)
		r.Header.Set("Accept-Language", "en")
		w := httptest.NewRecorder()
		m.serve(w, r, "c1")
		if w.Code != c.status || w.Header().Get("Retry-After") != c.retry || !strings.Contains(w.Body.String(), c.snippet) {
			t.Errorf("%s: %d retry=%q %s", c.err.Kind, w.Code, w.Header().Get("Retry-After"), w.Body.String())
		}
	}
}

// Coleção não confiável: 403 sem chamar o executor. Corpo acima de 1 MiB:
// 413 sem chamar o executor.
func TestCodeMockRejectionsBeforeExecutor(t *testing.T) {
	e := &testExecutor{}
	m := managerWithCode(t, e, false)
	w := httptest.NewRecorder()
	m.serve(w, httptest.NewRequest(http.MethodPost, "/produtos/1", nil), "c1")
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "confiar na coleção") {
		t.Errorf("não confiável = %d %s", w.Code, w.Body.String())
	}

	m = managerWithCode(t, e, true)
	w = httptest.NewRecorder()
	m.serve(w, httptest.NewRequest(http.MethodPost, "/produtos/1", strings.NewReader(strings.Repeat("x", dommock.MaxMockRequestBodyBytes+1))), "c1")
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("corpo grande = %d %s", w.Code, w.Body.String())
	}
	if len(e.requests) != 0 {
		t.Errorf("o executor foi chamado %d vezes", len(e.requests))
	}
}

// O atraso é aplicado pelo servidor, e cai junto com o cliente que
// desistiu; HEAD não leva corpo.
func TestCodeMockDelayAndHEAD(t *testing.T) {
	e := &testExecutor{result: Result{Response: &dommock.MockHTTPResponse{Status: 200, Body: "x", DelayMS: 60_000}}}
	m := managerWithCode(t, e, true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	start := time.Now()
	m.serve(w, httptest.NewRequest(http.MethodPost, "/produtos/1", nil).WithContext(ctx), "c1")
	if time.Since(start) > time.Second || w.Body.Len() != 0 {
		t.Errorf("atraso com o cliente fora = %v, %q", time.Since(start), w.Body.String())
	}
	e.result.Response.DelayMS = 30
	start = time.Now()
	w = httptest.NewRecorder()
	m.serve(w, httptest.NewRequest(http.MethodPost, "/produtos/1", nil), "c1")
	if time.Since(start) < 30*time.Millisecond || w.Body.String() != "x" {
		t.Errorf("atraso = %v %q", time.Since(start), w.Body.String())
	}
}

// Desligar o mock da coleção encerra o trabalhador dela.
func TestDisableMockStopsExecutor(t *testing.T) {
	e := &testExecutor{}
	m := managerWithCode(t, e, true)
	if err := m.Apply(dommock.MockConfig{CollectionID: "c1", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if len(e.stopped) != 1 || e.stopped[0] != "c1" {
		t.Errorf("stopped = %v", e.stopped)
	}
}

func TestParams(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          map[string]string
	}{
		{"/produtos/{{id}}", "/produtos/42", map[string]string{"id": "42"}},
		{"/a/:x/b/{{ y }}/", "/a/1/b/2", map[string]string{"x": "1", "y": "2"}},
		{"/r/:id.json", "/r/7.json", map[string]string{"id": "7"}},
		{"/p/{{id}}", "/p/café com leite", map[string]string{"id": "café com leite"}},
		{"/p/{{id}}", "/outro/1", map[string]string{}},
		{"/p", "/p", map[string]string{}},
		{"/p/{{}}", "/p/1", map[string]string{}},
	}
	for _, c := range cases {
		if got := Params(c.pattern, c.path); !maps.Equal(got, c.want) {
			t.Errorf("Params(%q, %q) = %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
}

func TestAllowedHeader(t *testing.T) {
	for name, want := range map[string]bool{
		"X-Total": true, "Content-Type": true, "cache-control": true,
		"Content-Length": false, "transfer-encoding": false, "Connection": false, "Set-Cookie": false,
		"Access-Control-Allow-Origin": false, "Proxy-Authenticate": false, "X-Resqui-Mock": false,
		"Nome Ruim": false, "": false, "X:Y": false,
	} {
		if AllowedHeader(name) != want {
			t.Errorf("AllowedHeader(%q) = %v", name, !want)
		}
	}
}

// O mock de resposta fixa também não copia os headers de enquadramento: um
// Content-Length gravado à mão que não bate com o corpo travaria o cliente.
func TestStaticMockDoesNotCopyFramingHeaders(t *testing.T) {
	mkItem := mk("listar", "GET", "/p", 200, "[]")
	mkItem.Headers = []shared.KeyValue{{Key: "Content-Length", Value: "999", Enabled: true}, {Key: "X-Ok", Value: "1", Enabled: true}}
	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) { return RoutesOf([]*dommock.Mock{mkItem}), nil }, nil)
	w := httptest.NewRecorder()
	m.serve(w, httptest.NewRequest(http.MethodGet, "/p", nil), "c1")
	if w.Header().Get("Content-Length") != "" || w.Header().Get("X-Ok") != "1" || w.Body.String() != "[]" {
		t.Errorf("resposta = %v %q", w.Header(), w.Body.String())
	}
}
