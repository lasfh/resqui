package mockjs

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
)

// Testes do runtime e da normalização NO PROCESSO do teste — a única
// exceção à regra de nunca rodar código de mock no processo principal, e só
// com código benigno: os ataques vão para o trabalhador de verdade
// (attacks_test.go).

// testEngine carrega as fontes (id → código) num runtime do processo.
func testEngine(t *testing.T, seed string, sources ...programSource) (*engine, []workerError) {
	t.Helper()
	m, failures, err := loadEngine(sources, seed)
	if err != nil {
		t.Fatalf("carregar: %v", err)
	}
	return m, failures
}

// chamarNoProcesso roda o mock id para req, com o caminho padrao.
func callInProcess(t *testing.T, m *engine, id, pattern string, req mock.MockHTTPRequest) (*mock.MockHTTPResponse, *mock.MockCodeError, []string) {
	t.Helper()
	text, err := buildRequest(pattern, req)
	if err != nil {
		t.Fatal(err)
	}
	rc, fatal := m.call(id, text, 1)
	if fatal != nil {
		t.Fatalf("fatal: %v", fatal)
	}
	r := callResultToMock(&workerMessage{T: msgResponse, Res: rc.res, Error: rc.failure, Logs: rc.done.logs}, i18n.PtBR)
	return r.Response, r.Error, r.Logs
}

func headerValue(r *mock.MockHTTPResponse, name string) string {
	for _, h := range r.Headers {
		if strings.EqualFold(h[0], name) {
			return h[1]
		}
	}
	return ""
}

func TestHandlerReceivesRequest(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `
		function handle(req, ctx) {
			return {body: {method: req.method, path: req.path, params: req.params, query: req.query,
				headers: req.headers, body: req.body, raw: req.rawBody, kind: typeof req.bodyKind}};
		}`})
	cases := []struct {
		name, pattern string
		req           mock.MockHTTPRequest
		want          string
	}{
		{"json", "/produtos/{{id}}/:sub.json", mock.MockHTTPRequest{Method: "post", Path: "/produtos/42/x.json",
			Query: "a=1&b=2&b=3", Headers: [][2]string{{"Content-Type", "application/json"}, {"X-A", "1"}, {"x-a", "2"}, {"Cookie", "s=1"}},
			Body: `{"nome":"café"}`},
			`{"method":"POST","path":"/produtos/42/x.json","params":{"id":"42","sub":"x"},"query":{"a":"1","b":["2","3"]},"headers":{"content-type":"application/json","x-a":"1, 2"},"body":{"nome":"café"},"raw":"{\"nome\":\"café\"}","kind":"undefined"}`},
		{"json quebrado", "/", mock.MockHTTPRequest{Path: "/", Headers: [][2]string{{"Content-Type", "application/vnd.api+json"}}, Body: "{"},
			`{"method":"GET","path":"/","params":{},"query":{},"headers":{"content-type":"application/vnd.api+json"},"body":null,"raw":"{","kind":"undefined"}`},
		{"formulário", "/f", mock.MockHTTPRequest{Method: "PUT", Path: "/f", Headers: [][2]string{{"Content-Type", "application/x-www-form-urlencoded; charset=utf-8"}}, Body: "x=1&y=a+b"},
			`{"method":"PUT","path":"/f","params":{},"query":{},"headers":{"content-type":"application/x-www-form-urlencoded; charset=utf-8"},"body":{"x":"1","y":"a b"},"raw":"x=1&y=a+b","kind":"undefined"}`},
		{"texto", "/t", mock.MockHTTPRequest{Method: "POST", Path: "/t", Body: "oi\xff"},
			`{"method":"POST","path":"/t","params":{},"query":{},"headers":{},"body":null,"raw":"oi�","kind":"undefined"}`},
	}
	for _, c := range cases {
		res, e, _ := callInProcess(t, m, "m", c.pattern, c.req)
		if e != nil {
			t.Fatalf("%s: %+v", c.name, e)
		}
		if res.Body != c.want {
			t.Errorf("%s:\n tem %s\nquer %s", c.name, res.Body, c.want)
		}
	}
}

func TestNormalizedResponse(t *testing.T) {
	cases := []struct {
		name, code      string
		status          int
		kind, bodyBytes string
		delay           int
		errKind         string // kind esperado, vazio para resposta
	}{
		{"padrão", `return {}`, 200, "", "", 0, ""},
		{"texto", `return {status: 201, body: "oi"}`, 201, "text/plain; charset=utf-8", "oi", 0, ""},
		{"objeto", `return {body: {a: [1, true, null]}}`, 200, "application/json; charset=utf-8", `{"a":[1,true,null]}`, 0, ""},
		{"null", `return {body: null}`, 200, "application/json; charset=utf-8", "null", 0, ""},
		{"número", `return {body: 42}`, 200, "application/json; charset=utf-8", "42", 0, ""},
		{"tipo próprio", `return {body: "<p/>", headers: {"content-type": "text/html"}}`, 200, "text/html", "<p/>", 0, ""},
		{"atraso", `return {status: 204, delayMs: 150.7}`, 204, "", "", 150, ""},
		{"async", `return Promise.resolve({status: 202})`, 202, "", "", 0, ""},
		{"status fora", `return {status: 1000}`, 0, "", "", 0, mock.MockErrorInvalidResponse},
		{"status texto", `return {status: "200"}`, 0, "", "", 0, mock.MockErrorInvalidResponse},
		{"sem objeto", `return 42`, 0, "", "", 0, mock.MockErrorInvalidResponse},
		{"undefined", `return undefined`, 0, "", "", 0, mock.MockErrorInvalidResponse},
		{"atraso fora", `return {delayMs: 60001}`, 0, "", "", 0, mock.MockErrorInvalidResponse},
		{"corpo função", `return {body: function(){}}`, 0, "", "", 0, mock.MockErrorInvalidResponse},
		{"headers demais", `const h = {}; for (let i = 0; i < 65; i++) h['x-' + i] = 'v'; return {headers: h}`, 0, "", "", 0, mock.MockErrorInvalidResponse},
		{"pendente", `return new Promise(() => {})`, 0, "", "", 0, mock.MockErrorRuntime},
		{"rejeitada", `return Promise.reject(new TypeError("não"))`, 0, "", "", 0, mock.MockErrorRuntime},
		{"exceção", `null.x`, 0, "", "", 0, mock.MockErrorRuntime},
	}
	for _, c := range cases {
		m, failures := testEngine(t, "", programSource{ID: "m", Code: "async function nada(){}\nfunction handle(req, ctx) { " + c.code + " }"})
		if len(failures) > 0 {
			t.Fatalf("%s: carga %+v", c.name, failures)
		}
		res, e, _ := callInProcess(t, m, "m", "/", mock.MockHTTPRequest{})
		if c.errKind != "" {
			if e == nil || e.Kind != c.errKind {
				t.Errorf("%s: erro %+v, resposta %+v; quer %s", c.name, e, res, c.errKind)
			}
			continue
		}
		if e != nil {
			t.Errorf("%s: %+v", c.name, e)
			continue
		}
		if res.Status != c.status || res.Body != c.bodyBytes || headerValue(res, "Content-Type") != c.kind || res.DelayMS != c.delay {
			t.Errorf("%s: %+v", c.name, res)
		}
	}
}

// Os headers proibidos ficam fora; os de nome inválido também.
func TestFilteredHeaders(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle() { return {body: "x", headers: {
		"X-Total": 3, "Content-Length": "999", "Transfer-Encoding": "chunked", "Set-Cookie": "s=1",
		"Access-Control-Allow-Origin": "https://mal.example", "X-Resqui-Mock": "outro", "Connection": "close",
		"Proxy-Authenticate": "x", "Nome Ruim": "x", "X-Quebra": "a\r\nSet-Cookie: b=2"}} }`})
	res, e, _ := callInProcess(t, m, "m", "/", mock.MockHTTPRequest{})
	if e != nil {
		t.Fatal(e)
	}
	var names []string
	for _, h := range res.Headers {
		names = append(names, h[0])
	}
	if strings.Join(names, ",") != "X-Total,Content-Type" || headerValue(res, "X-Total") != "3" {
		t.Errorf("headers = %v", res.Headers)
	}
}

func TestStateSharedAcrossMocks(t *testing.T) {
	m, _ := testEngine(t, `{"produtos":[{"id":"1"}]}`,
		programSource{ID: "criar", Code: `function handle(req, ctx) { const p = {id: ctx.uuid(), nome: req.body.nome};
			ctx.state.produtos.push(p); ctx.log("criado", p, 1); return {status: 201, body: p} }`},
		programSource{ID: "listar", Code: `async function handle(req, ctx) { return {body: ctx.state.produtos.length} }`})
	created, e, logs := callInProcess(t, m, "criar", "/produtos", mock.MockHTTPRequest{Method: "POST", Path: "/produtos",
		Headers: [][2]string{{"Content-Type", "application/json"}}, Body: `{"nome":"x"}`})
	if e != nil || created.Status != 201 {
		t.Fatalf("criar = %+v %+v", created, e)
	}
	if len(logs) != 1 || !strings.HasPrefix(logs[0], `criado {"id":"`) || !strings.HasSuffix(logs[0], `","nome":"x"} 1`) {
		t.Errorf("logs = %q", logs)
	}
	list, e, _ := callInProcess(t, m, "listar", "/produtos", mock.MockHTTPRequest{Path: "/produtos"})
	if e != nil || list.Body != "2" {
		t.Errorf("listar = %+v %+v", list, e)
	}
	state, failure, _ := m.snapshot()
	if failure != nil || !strings.Contains(state, `"nome":"x"`) {
		t.Errorf("estado = %s %+v", state, failure)
	}
}

func TestLoadErrorsWithPosition(t *testing.T) {
	_, failures := testEngine(t, "",
		programSource{ID: "sintaxe", Code: "function handle() {\n  return {\n}"},
		programSource{ID: "topo", Code: "const x = 1;\nnull.y;\nfunction handle() {}"},
		programSource{ID: "sem", Code: "function outra() {}"},
		programSource{ID: "boa", Code: "function handle() { return {} }"})
	byID := map[string]workerError{}
	for _, f := range failures {
		byID[f.ID] = f
	}
	if f := byID["sintaxe"]; f.Kind != errKindSyntax || f.Linha < 2 || !contains(f.Mensagem, "SyntaxError") {
		t.Errorf("sintaxe = %+v", f)
	}
	if f := byID["topo"]; f.Kind != errKindJS || f.Linha != 2 || !contains(f.Mensagem, "TypeError") {
		t.Errorf("topo = %+v", f)
	}
	if f := byID["sem"]; f.Kind != errKindNoHandle {
		t.Errorf("sem handle = %+v", f)
	}
	if _, ok := byID["boa"]; ok || len(failures) != 3 {
		t.Errorf("falhas = %+v", failures)
	}
}

func TestRuntimeErrorWithPosition(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: "function handle(req) {\n  const a = 1;\n    return req.nada.x;\n}"})
	_, e, _ := callInProcess(t, m, "m", "/", mock.MockHTTPRequest{})
	if e == nil || e.Kind != mock.MockErrorRuntime || e.Line != 3 || e.Column < 5 || !contains(e.Message, "TypeError") {
		t.Errorf("erro = %+v", e)
	}
}

// Nada do host ou reflexão Go é alcançável; temporizadores e fluxos são
// funções JS do prelúdio.
func TestHostNotReachable(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
		let erroFake;
		try { ctx.fake('naoExiste') } catch (e) { erroFake = e }
		const nomes = Object.getOwnPropertyNames(globalThis).filter((n) => !/^[A-Z]/.test(n) || n === 'GoError');
		return {body: {
			tipos: [typeof GoError, typeof require, typeof process, typeof fetch, typeof Intl,
				typeof WebAssembly, typeof console, typeof Buffer, typeof host, typeof pm],
			fake: /native code|mockjs|goja|hostFake/.test(String(ctx.fake) + String(ctx.uuid)),
			temporizadores: [setTimeout, setInterval, clearTimeout, clearInterval, ctx.sse, ctx.websocket, ctx.connections]
				.map((f) => typeof f === 'function' && !/native code|mockjs|goja|host/.test(String(f)) && f.name),
			chaves: Object.getOwnPropertyNames(ctx.fake).sort(),
			error: [erroFake instanceof TypeError, 'value' in erroFake, String(erroFake)],
			global: Function('return this')() === globalThis && ctx.fake.constructor('return this')() === globalThis,
			minusculos: nomes.sort(),
			email: /@/.test(ctx.fake('$randomEmail')) && /@/.test(ctx.fake('randomEmail')),
			uuid: /^[0-9a-f-]{36}$/.test(ctx.uuid()),
		}};
	}`})
	res, e, _ := callInProcess(t, m, "m", "/", mock.MockHTTPRequest{})
	if e != nil {
		t.Fatal(e)
	}
	var v struct {
		Tipos          []string
		Fake           bool
		Temporizadores []any
		Chaves         []string
		Error          []any
		Global         bool
		Minusculos     []string
		Email          bool
		UUID           bool
	}
	if err := json.Unmarshal([]byte(res.Body), &v); err != nil {
		t.Fatal(err)
	}
	for i, kind := range v.Tipos {
		if kind != "undefined" {
			t.Errorf("tipo %d = %s (%s)", i, kind, res.Body)
		}
	}
	if v.Fake || strings.Join(v.Chaves, ",") != "length,name,prototype" || !v.Global || !v.Email || !v.UUID {
		t.Errorf("ctx = %s", res.Body)
	}
	// setTimeout é a função do prelúdio, com o nome dela, e não nada do Go.
	want := []any{"setTimeout", "setInterval", "clearTimeout", "clearInterval", "sse", "websocket", "connections"}
	if fmt.Sprint(v.Temporizadores) != fmt.Sprint(want) {
		t.Errorf("temporizadores e fluxos = %v, quer %v", v.Temporizadores, want)
	}
	if v.Error[0] != true || v.Error[1] != false {
		t.Errorf("erro de ctx.fake = %v", v.Error)
	}
	allowed := map[string]bool{"globalThis": true, "undefined": true, "decodeURI": true, "decodeURIComponent": true, "encodeURI": true,
		"encodeURIComponent": true, "escape": true, "eval": true, "isFinite": true, "isNaN": true, "parseFloat": true,
		"parseInt": true, "unescape": true,
		// Temporizadores definidos pelo prelúdio.
		"setTimeout": true, "setInterval": true, "clearTimeout": true, "clearInterval": true}
	for _, n := range v.Minusculos {
		if !allowed[n] {
			t.Errorf("global inesperado: %s", n)
		}
	}
}

// Os tetos do lado do JavaScript viram RangeError, como no V8, em vez de
// alocar o que pedirem.
func TestJSSideLimits(t *testing.T) {
	cases := map[string]string{
		"repeat":      `'x'.repeat(1 << 25)`,
		"padStart":    `''.padStart(1 << 25)`,
		"fill":        `new Array(1 << 21).fill(0)`,
		"join":        `const a = []; a.length = 1 << 21; a.join(',')`,
		"Array.from":  `Array.from({length: 1 << 21})`,
		"typed":       `new Float64Array(1 << 24)`,
		"ArrayBuffer": `new ArrayBuffer(1 << 27)`,
		"recursão":    `(function f() { return f() })()`,
	}
	for name, code := range cases {
		m, _ := testEngine(t, "", programSource{ID: "m", Code: "function handle() { " + code + "; return {} }"})
		_, e, _ := callInProcess(t, m, "m", "/", mock.MockHTTPRequest{})
		if e == nil || e.Kind != mock.MockErrorRuntime || !contains(e.Message, "RangeError") {
			t.Errorf("%s: %+v", name, e)
		}
	}
	// E o uso normal continua valendo.
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle() {
		return {body: [ 'ab'.repeat(3), '7'.padStart(3, '0'), new Array(3).fill(1).join('-'), Array.from({length: 2}, (_, i) => i).length,
			new Uint8Array(4).length, new Uint8Array([1, 2]) instanceof Uint8Array ] } }`})
	res, e, _ := callInProcess(t, m, "m", "/", mock.MockHTTPRequest{})
	if e != nil || res.Body != `["ababab","007","1-1-1",2,4,true]` {
		t.Errorf("uso normal = %+v %+v", res, e)
	}
}

// Uma corda dobrada trinta vezes no corpo é recusada pelo comprimento, sem
// ser achatada: o pai recebe "resposta inválida", não 1 GiB.
func TestRopeInBodyDoesNotMaterialize(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle() {
		let s = 'x'; for (let i = 0; i < 30; i++) s += s; return {body: s} }`})
	_, e, _ := callInProcess(t, m, "m", "/", mock.MockHTTPRequest{})
	if e == nil || e.Kind != mock.MockErrorInvalidResponse {
		t.Errorf("erro = %+v", e)
	}
	m, _ = testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
		let s = 'x'; for (let i = 0; i < 30; i++) s += s; ctx.log(s); ctx.log({s}); return {body: {s}} }`})
	_, e, logs := callInProcess(t, m, "m", "/", mock.MockHTTPRequest{})
	if e == nil || e.Kind != mock.MockErrorInvalidResponse || len(logs) != 2 || !contains(logs[0], "1073741824") || logs[1] != "[object too large]" {
		t.Errorf("erro = %+v, logs %q", e, logs)
	}
}

func TestCheckSyntaxAll(t *testing.T) {
	errs := checkSyntaxAll([]string{"function handle() { return {} }", "function handle( {", "", "while(true){}"})
	if len(errs) != 1 || errs[0].Indice != 1 || errs[0].Kind != errKindSyntax || errs[0].Linha < 1 {
		t.Errorf("erros = %+v", errs)
	}
}
