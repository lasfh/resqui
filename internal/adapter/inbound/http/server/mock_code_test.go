package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/dto"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Testes do mock com código nas rotas de mock de sempre e nas rotas que só
// existem para ele. Nenhum roda código: o executor fica ausente na API dos
// testes.

// codigoDeTeste é um manipulador válido e pequeno: devolve 201 com o corpo que
// recebeu.
const codigoDeTeste = "function handle(req, ctx) { return {status: 201, body: req.body} }"

// mcpHeader é o cabeçalho com que o servidor MCP se identifica.
var mcpHeader = map[string]string{handler.ClientHeader: handler.ClientMCP}

// O mock com código é criado, lido e alterado pelas rotas dos mocks: o PUT
// parcial troca o código e deixa o resto, e voltar a resposta fixa leva o
// código embora.
func TestCodeMockUsesMockRoutes(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})

	var created dommock.Mock
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/mocks", map[string]any{
		"name": "criar", "method": "POST", "path": "/produtos", "kind": "code", "code": codigoDeTeste,
	}, &created); code != http.StatusCreated {
		t.Fatalf("criar mock com código = %d", code)
	}
	if !created.IsCode() || created.Code != codigoDeTeste {
		t.Fatalf("mock criado = %+v", created)
	}

	var read dommock.Mock
	if code := h.do(http.MethodGet, "/api/mocks/"+created.ID, nil, &read); code != http.StatusOK || read.Code != codigoDeTeste {
		t.Fatalf("GET = %d, %+v", code, read)
	}

	// PUT parcial: o código muda, o resto fica.
	var updated dommock.Mock
	if code := h.do(http.MethodPut, "/api/mocks/"+created.ID, map[string]any{"code": "function handle(){}"}, &updated); code != http.StatusOK {
		t.Fatalf("PUT código = %d", code)
	}
	if updated.Code != "function handle(){}" || !updated.IsCode() || updated.Path != "/produtos" {
		t.Errorf("depois do PUT = %+v", updated)
	}

	// Voltar a resposta fixa leva o código embora.
	var static dommock.Mock
	if code := h.do(http.MethodPut, "/api/mocks/"+created.ID, map[string]any{"kind": ""}, &static); code != http.StatusOK || static.Code != "" || static.Kind != "" {
		t.Errorf("voltar a resposta fixa = %d, %+v", code, static)
	}
}

// Os tetos do código: o de um mock e o da soma dos mocks da coleção — onde
// trocar o código de um conta a versão nova no lugar da gravada. O mock de
// resposta fixa continua entrando numa coleção no teto.
func TestCodeMockRejectsOverLimits(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	route := "/api/collections/" + col + "/mocks"

	cases := []struct {
		name string
		body map[string]any
	}{
		{"tipo desconhecido", map[string]any{"kind": "lua"}},
		{"código acima do teto", map[string]any{"kind": "code", "code": strings.Repeat("a", dommock.MaxMockCodeBytes+1)}},
	}
	for _, c := range cases {
		if code, raw := h.rawSyncRequest(http.MethodPost, route, c.body, nil); code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", c.name, code, raw)
		}
	}

	// O código somado da coleção também tem teto: o mock que passaria dele é
	// recusado, e os de antes ficam.
	large := strings.Repeat("a", dommock.MaxMockCodeBytes)
	var last string
	for i := range dommock.MaxMockCodeTotalBytes / dommock.MaxMockCodeBytes {
		last = h.mustCreate(route, map[string]any{"name": "m" + string(rune('a'+i)), "kind": "code", "code": large})
	}
	if code, raw := h.rawSyncRequest(http.MethodPost, route, map[string]any{"name": "extra", "kind": "code", "code": "x"}, nil); code != http.StatusBadRequest {
		t.Errorf("mock além do teto da coleção = %d %s", code, raw)
	}
	// Trocar o código de um que já existe conta ele no lugar da versão
	// gravada: o mesmo tamanho passa, um byte a mais não.
	if code, raw := h.rawSyncRequest(http.MethodPut, "/api/mocks/"+last, map[string]any{"code": large}, nil); code != http.StatusOK {
		t.Errorf("trocar pelo mesmo tamanho = %d %s", code, raw)
	}
	if code, raw := h.rawSyncRequest(http.MethodPut, "/api/mocks/"+last, map[string]any{"code": large + "a"}, nil); code != http.StatusBadRequest {
		t.Errorf("trocar por um byte a mais = %d %s", code, raw)
	}
	// Um mock de resposta fixa continua entrando: o teto é do código.
	if code, raw := h.rawSyncRequest(http.MethodPost, route, map[string]any{"name": "fixo", "body": "[]"}, nil); code != http.StatusCreated {
		t.Errorf("mock fixo numa coleção no teto = %d %s", code, raw)
	}
}

// O cliente MCP não cria nem altera mock com código, não testa código e não
// mexe no estado inicial: é 403, e nada do que foi recusado muda. O que não é
// código continua valendo para ele.
func TestMCPClientCannotWriteMockCode(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	route := "/api/collections/" + col + "/mocks"
	withCode := h.mustCreate(route, map[string]any{"name": "c", "kind": "code", "code": codigoDeTeste})
	static := h.mustCreate(route, map[string]any{"name": "f", "body": "[]"})

	rejections := []struct {
		name, method, path string
		body               map[string]any
	}{
		{"criar com código", http.MethodPost, route, map[string]any{"kind": "code", "code": codigoDeTeste}},
		{"criar com código sem tipo", http.MethodPost, route, map[string]any{"code": codigoDeTeste}},
		{"mexer num mock com código", http.MethodPut, "/api/mocks/" + withCode, map[string]any{"enabled": false}},
		{"transformar em código", http.MethodPut, "/api/mocks/" + static, map[string]any{"kind": "code", "code": codigoDeTeste}},
		{"mudar o estado inicial", http.MethodPut, "/api/collections/" + col + "/mock", map[string]any{"seed": `{"a":1}`}},
		{"testar código", http.MethodPost, route + "/try", map[string]any{"code": codigoDeTeste}},
	}
	for _, c := range rejections {
		if code, raw := h.rawSyncRequest(c.method, c.path, c.body, mcpHeader); code != http.StatusForbidden {
			t.Errorf("%s pelo MCP = %d %s", c.name, code, raw)
		}
	}

	// O que não é código continua valendo para o agente.
	if code, raw := h.rawSyncRequest(http.MethodPost, route, map[string]any{"name": "outro", "body": "{}"}, mcpHeader); code != http.StatusCreated {
		t.Errorf("criar mock fixo pelo MCP = %d %s", code, raw)
	}
	if code, raw := h.rawSyncRequest(http.MethodPut, "/api/mocks/"+static, map[string]any{"status": 404}, mcpHeader); code != http.StatusOK {
		t.Errorf("mudar mock fixo pelo MCP = %d %s", code, raw)
	}
	if code, raw := h.rawSyncRequest(http.MethodPut, "/api/collections/"+col+"/mock", map[string]any{"enabled": false}, mcpHeader); code != http.StatusOK {
		t.Errorf("configurar o mock sem mexer no estado pelo MCP = %d %s", code, raw)
	}

	// Nada do que foi recusado mudou.
	var read dommock.Mock
	if h.do(http.MethodGet, "/api/mocks/"+withCode, nil, &read); !read.Enabled || read.Code != codigoDeTeste {
		t.Errorf("mock com código depois das recusas = %+v", read)
	}
}

// O estado inicial dos mocks com código entra pela configuração do mock da
// coleção: o PUT sem seed não apaga o gravado, o que não é um objeto JSON é
// recusado sem mexer nele, e a visão geral não o carrega.
func TestSeedInMockConfig(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	route := "/api/collections/" + col + "/mock"

	var cfg dto.MockPayload
	if code := h.do(http.MethodPut, route, map[string]any{"seed": `{"produtos":[]}`}, &cfg); code != http.StatusOK || cfg.Seed != `{"produtos":[]}` {
		t.Fatalf("PUT seed = %d, %+v", code, cfg)
	}
	// Um PUT sem seed não apaga o que está gravado.
	if code := h.do(http.MethodPut, route, map[string]any{"port": cfg.Port}, &cfg); code != http.StatusOK || cfg.Seed != `{"produtos":[]}` {
		t.Fatalf("PUT sem seed = %d, %+v", code, cfg)
	}
	for _, bad := range []string{"[]", "null", "{", `"texto"`, `{"a":"` + strings.Repeat("x", dommock.MaxMockSeedBytes) + `"}`} {
		if code, raw := h.rawSyncRequest(http.MethodPut, route, map[string]any{"seed": bad}, nil); code != http.StatusBadRequest {
			t.Errorf("seed %.20q = %d %.120s", bad, code, raw)
		}
	}
	if h.do(http.MethodGet, route, nil, &cfg); cfg.Seed != `{"produtos":[]}` {
		t.Errorf("as recusas mexeram no estado inicial: %q", cfg.Seed)
	}
	// A visão geral não carrega o estado inicial.
	var overview []map[string]any
	h.do(http.MethodGet, "/api/mock", nil, &overview)
	for _, row := range overview {
		if _, ok := row["seed"]; ok {
			t.Errorf("a visão geral trouxe o estado inicial: %v", row)
		}
	}
}

// A exportação leva o código dos mocks e o estado inicial, e a importação os
// recria; o arquivo com um estado inicial que não é objeto é recusado inteiro.
func TestExportAndImportPreserveCodeAndSeed(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "criar", "method": "POST", "path": "/p", "kind": "code", "code": codigoDeTeste})
	if code := h.do(http.MethodPut, "/api/collections/"+col+"/mock", map[string]any{"seed": `{"p":[]}`}, nil); code != http.StatusOK {
		t.Fatalf("PUT seed = %d", code)
	}

	resp, err := h.srv.Client().Get(h.srv.URL + "/api/collections/" + col + "/export")
	if err != nil {
		t.Fatal(err)
	}
	file, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var doc struct {
		MockSeed string `json:"mockSeed"`
		Mocks    []struct {
			Kind, Code string
		} `json:"mocks"`
	}
	if err := json.Unmarshal(file, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.MockSeed != `{"p":[]}` || len(doc.Mocks) != 1 || doc.Mocks[0].Kind != "code" || doc.Mocks[0].Code != codigoDeTeste {
		t.Fatalf("exportação = %s", file)
	}

	var res dto.ImportResult
	if code := h.doRaw(http.MethodPost, "/api/collections/import", file, &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	var mocks []dommock.Mock
	h.do(http.MethodGet, "/api/collections/"+res.Collection.ID+"/mocks", nil, &mocks)
	if len(mocks) != 1 || !mocks[0].IsCode() || mocks[0].Code != codigoDeTeste {
		t.Errorf("mocks importados = %+v", mocks)
	}
	var cfg dto.MockPayload
	if h.do(http.MethodGet, "/api/collections/"+res.Collection.ID+"/mock", nil, &cfg); cfg.Seed != `{"p":[]}` {
		t.Errorf("estado inicial importado = %q", cfg.Seed)
	}

	// Um arquivo com estado inicial que não é objeto é recusado inteiro.
	bad := strings.Replace(string(file), `"mockSeed": "{\"p\":[]}"`, `"mockSeed": "[]"`, 1)
	if bad == string(file) {
		bad = strings.Replace(string(file), `"mockSeed":"{\"p\":[]}"`, `"mockSeed":"[]"`, 1)
	}
	if code := h.doRaw(http.MethodPost, "/api/collections/import", []byte(bad), nil); code != http.StatusBadRequest {
		t.Errorf("importar estado inicial ruim = %d", code)
	}
}

// testMockExecutor simula o executor de mocks com código para API
// (MockExecutor) e gerente de mocks (mockserver.Executor).
type testMockExecutor struct {
	mu      sync.Mutex
	estado  string
	vivo    bool
	erro    error
	tries   []dommock.MockTryRequest
	resets  []mockserver.Program
	parados []string
}

func (e *testMockExecutor) Try(_ context.Context, req dommock.MockTryRequest) dommock.MockTryResult {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tries = append(e.tries, req)
	return dommock.MockTryResult{Response: &dommock.MockHTTPResponse{Status: 201, Headers: [][2]string{}, Body: "ok"}, Logs: []string{"oi"}, State: "{}", DurationMS: 1}
}

func (e *testMockExecutor) State(context.Context, string) (string, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.estado, e.vivo, e.erro
}

func (e *testMockExecutor) Reset(_ context.Context, prog mockserver.Program) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.resets = append(e.resets, prog)
	e.estado = prog.Seed
	return nil
}

func (e *testMockExecutor) Stop(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.parados = append(e.parados, id)
}

func (e *testMockExecutor) CheckSyntax(context.Context, []string) ([]*ai.MockSyntaxError, error) {
	return nil, nil
}

func (e *testMockExecutor) Handle(context.Context, mockserver.Program, string, dommock.MockHTTPRequest) mockserver.Result {
	return mockserver.Result{Response: &dommock.MockHTTPResponse{Status: 200, Body: "do executor"}}
}

func (e *testMockExecutor) contar() (resets int, parados []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.resets), slices.Clone(e.parados)
}

// harnessWithExecutor é o harness da API com o executor de teste ligado à
// API e ao gerente de mocks, como o main liga o de verdade.
func harnessWithExecutor(t *testing.T, e *testMockExecutor) *harness {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := slog.New(slog.DiscardHandler)
	loader := svcmock.NewProgramLoader(st)
	mocks := mockserver.NewManager("127.0.0.1", loader.CollectionRoutes, log)
	mocks.UseExecutor(e, loader.CollectionProgram)
	t.Cleanup(mocks.Close)
	app := New(Config{}, Deps{Repository: st, Mocks: mocks, Executor: e}, log)
	srv := httptest.NewServer(app.Handler())
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv}
}

// Sem executor (o caso dos testes e de um processo sem sandbox), o teste
// responde 503 no idioma do pedido, e o estado é o inicial.
func TestCodeMockRoutesWithoutExecutor(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	base := "/api/collections/" + col
	code, raw := h.rawSyncRequest(http.MethodPost, base+"/mocks/try", map[string]any{"code": codigoDeTeste}, map[string]string{"Accept-Language": "en"})
	if code != http.StatusServiceUnavailable || !strings.Contains(string(raw), "not available in this process") {
		t.Errorf("try = %d %s", code, raw)
	}
	if code := h.do(http.MethodPut, base+"/mock", map[string]any{"seed": `{"a":1}`}, nil); code != http.StatusOK {
		t.Fatalf("PUT seed = %d", code)
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		path := base + "/mock/state"
		if method == http.MethodPost {
			path += "/reset"
		}
		var state dommock.MockState
		if code := h.do(method, path, nil, &state); code != http.StatusOK || state.Running || state.State != `{"a":1}` || state.Bytes != 7 {
			t.Errorf("%s %s = %d %+v", method, path, code, state)
		}
	}
	var empty dommock.MockState
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	if h.do(http.MethodGet, "/api/collections/"+other+"/mock/state", nil, &empty); empty.State != "{}" || empty.Bytes != 2 {
		t.Errorf("estado sem estado inicial = %+v", empty)
	}
	// Corpo com campo desconhecido é 400; código acima do teto também.
	if code, raw := h.rawSyncRequest(http.MethodPost, base+"/mocks/try", map[string]any{"codigo": "x"}, nil); code != http.StatusBadRequest {
		t.Errorf("campo desconhecido = %d %s", code, raw)
	}
	if code, raw := h.rawSyncRequest(http.MethodPost, base+"/mocks/try", map[string]any{"code": strings.Repeat("a", dommock.MaxMockCodeBytes+1)}, nil); code != http.StatusBadRequest {
		t.Errorf("código grande = %d %s", code, raw)
	}
	if code, _ := h.rawSyncRequest(http.MethodGet, "/api/collections/nao-existe/mock/state", nil, nil); code != http.StatusNotFound {
		t.Errorf("coleção que não existe = %d", code)
	}
}

// Com o executor, as rotas do mock com código chegam a ele: o teste de um
// manipulador, o estado — o do trabalhador no ar vale mais que o inicial — e o
// reset, que recarrega o programa da coleção. O cliente MCP lê o estado, mas
// não testa nem zera.
func TestCodeMockRoutesWithExecutor(t *testing.T) {
	e := &testMockExecutor{}
	h := harnessWithExecutor(t, e)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	base := "/api/collections/" + col

	var res dommock.MockTryResult
	if code := h.do(http.MethodPost, base+"/mocks/try", map[string]any{"code": codigoDeTeste, "path": "/p/{{id}}",
		"request": map[string]any{"method": "GET", "path": "/p/1"}}, &res); code != http.StatusOK || res.Response == nil || res.Response.Body != "ok" {
		t.Fatalf("try = %d %+v", code, res)
	}
	if len(e.tries) != 1 || e.tries[0].Path != "/p/{{id}}" || e.tries[0].Request.Path != "/p/1" {
		t.Errorf("o executor recebeu %+v", e.tries)
	}

	// O estado do trabalhador no ar vale mais que o inicial.
	e.estado, e.vivo = `{"n":3}`, true
	var state dommock.MockState
	if code := h.do(http.MethodGet, base+"/mock/state", nil, &state); code != http.StatusOK || state.State != `{"n":3}` || state.Bytes != 7 {
		t.Errorf("state = %d %+v", code, state)
	}
	e.erro = errors.New("grande demais")
	if code, raw := h.rawSyncRequest(http.MethodGet, base+"/mock/state", nil, nil); code != http.StatusConflict {
		t.Errorf("state com erro = %d %s", code, raw)
	}
	e.erro = nil

	// O reset recarrega o programa da coleção.
	h.do(http.MethodPut, base+"/mock", map[string]any{"seed": `{"n":0}`}, nil)
	before, _ := e.contar()
	if code := h.do(http.MethodPost, base+"/mock/state/reset", nil, &state); code != http.StatusOK || state.State != `{"n":0}` {
		t.Errorf("reset = %d %+v", code, state)
	}
	if after, _ := e.contar(); after != before+1 || e.resets[len(e.resets)-1].CollectionID != col {
		t.Errorf("resets = %+v", e.resets)
	}

	// O MCP lê o estado, mas não testa nem zera.
	if code, _ := h.rawSyncRequest(http.MethodGet, base+"/mock/state", nil, mcpHeader); code != http.StatusOK {
		t.Errorf("state pelo MCP = %d", code)
	}
	for _, c := range []string{base + "/mocks/try", base + "/mock/state/reset"} {
		if code, raw := h.rawSyncRequest(http.MethodPost, c, map[string]any{}, mcpHeader); code != http.StatusForbidden {
			t.Errorf("%s pelo MCP = %d %s", c, code, raw)
		}
	}
}

// Mudar um mock com código, o estado inicial, ou apagar um mock com código
// recarrega o programa no trabalhador (e o estado volta ao inicial); mexer
// num mock de resposta fixa não.
func TestChangingCodeMockReloadsProgram(t *testing.T) {
	e := &testMockExecutor{}
	h := harnessWithExecutor(t, e)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	route := "/api/collections/" + col + "/mocks"
	type step struct {
		name    string
		action  func() int
		reloads bool
	}
	var withCode, static string
	steps := []step{
		{"criar com código", func() int {
			withCode = h.mustCreate(route, map[string]any{"name": "c", "kind": "code", "code": codigoDeTeste})
			return http.StatusCreated
		}, true},
		{"criar fixo", func() int { static = h.mustCreate(route, map[string]any{"name": "f"}); return http.StatusCreated }, false},
		{"mudar o código", func() int {
			return h.do(http.MethodPut, "/api/mocks/"+withCode, map[string]any{"code": "function handle(){ return {} }"}, nil)
		}, true},
		{"desligar", func() int {
			return h.do(http.MethodPut, "/api/mocks/"+withCode, map[string]any{"enabled": false}, nil)
		}, true},
		{"mudar o fixo", func() int { return h.do(http.MethodPut, "/api/mocks/"+static, map[string]any{"status": 404}, nil) }, false},
		{"mudar o estado inicial", func() int {
			return h.do(http.MethodPut, "/api/collections/"+col+"/mock", map[string]any{"seed": `{"a":1}`}, nil)
		}, true},
		{"PUT sem mudar o estado inicial", func() int { return h.do(http.MethodPut, "/api/collections/"+col+"/mock", map[string]any{}, nil) }, false},
		{"apagar o fixo", func() int { return h.do(http.MethodDelete, "/api/mocks/"+static, nil, nil) }, false},
		{"apagar o com código", func() int { return h.do(http.MethodDelete, "/api/mocks/"+withCode, nil, nil) }, true},
	}
	for _, p := range steps {
		before, _ := e.contar()
		if code := p.action(); code >= 300 {
			t.Fatalf("%s = %d", p.name, code)
		}
		after, _ := e.contar()
		if (after > before) != p.reloads {
			t.Errorf("%s: recarregou %d vezes", p.name, after-before)
		}
	}
	if last := e.resets[len(e.resets)-1]; len(last.Sources) != 0 || last.Seed != `{"a":1}` || !last.Trusted {
		t.Errorf("último programa recarregado = %+v", last)
	}
}

// Apagar a coleção desliga o servidor de mock (liberando a porta) e encerra o
// trabalhador.
func TestDeleteCollectionStopsMock(t *testing.T) {
	e := &testMockExecutor{}
	h := harnessWithExecutor(t, e)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "c", "path": "/p", "kind": "code", "code": codigoDeTeste})
	port := freePort(t)
	var cfg dto.MockPayload
	if code := h.do(http.MethodPut, "/api/collections/"+col+"/mock", map[string]any{"enabled": true, "port": port}, &cfg); code != http.StatusOK || !cfg.Running {
		t.Fatalf("ligar = %d %+v", code, cfg)
	}
	resp, err := http.Get(cfg.URL + "/p")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "do executor" {
		t.Fatalf("mock com código no ar = %d %q", resp.StatusCode, body)
	}

	if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
		t.Fatalf("apagar = %d", code)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("a porta do mock da coleção apagada continua presa: %v", err)
	}
	ln.Close()
	if _, stopped := e.contar(); !slices.Contains(stopped, col) {
		t.Errorf("o trabalhador da coleção apagada não foi encerrado: %v", stopped)
	}
	var overview []dto.MockSummary
	if h.do(http.MethodGet, "/api/mock", nil, &overview); len(overview) != 0 {
		t.Errorf("visão geral depois de apagar = %+v", overview)
	}
}

// O programa de uma coleção, lido do banco de verdade: só os mocks com código
// ligados, com o método, o caminho e o código de cada um, o estado inicial e a
// confiança da coleção — a de um agente não é confiável. A coleção que não
// existe é erro.
func TestCollectionProgramIncludesOnlyEnabledCodeMocks(t *testing.T) {
	ctx := t.Context()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := svcmock.NewProgramLoader(st)

	col := &collection.Collection{Name: "Loja", Origin: collection.OriginMCP}
	if err := st.CreateCollection(ctx, col); err != nil {
		t.Fatal(err)
	}
	enabled := &dommock.Mock{CollectionID: col.ID, Name: "a", Method: "GET", Path: "/p/{{id}}", Kind: dommock.MockKindCode, Code: "function handle(){}", Enabled: true}
	disabled := &dommock.Mock{CollectionID: col.ID, Name: "b", Kind: dommock.MockKindCode, Code: "function handle(){}"}
	static := &dommock.Mock{CollectionID: col.ID, Name: "c", Enabled: true}
	for _, m := range []*dommock.Mock{enabled, disabled, static} {
		if err := st.CreateMock(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	cfg, _ := st.GetMockConfig(ctx, col.ID)
	cfg.Seed = `{"p":{}}`
	if err := st.SaveMockConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	prog, err := s.CollectionProgram(ctx, col.ID)
	if err != nil {
		t.Fatal(err)
	}
	if prog.CollectionID != col.ID || prog.Trusted || prog.Seed != `{"p":{}}` {
		t.Errorf("programa = %+v", prog)
	}
	if len(prog.Sources) != 1 || prog.Sources[0].MockID != enabled.ID || prog.Sources[0].Path != "/p/{{id}}" ||
		prog.Sources[0].Method != "GET" || prog.Sources[0].Code != enabled.Code {
		t.Errorf("fontes = %+v", prog.Sources)
	}
	if _, err := s.CollectionProgram(ctx, "nao-existe"); err == nil {
		t.Error("programa de coleção que não existe")
	}
}
