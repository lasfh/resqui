package mockjs

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
)

// O lado do trabalhador dos fluxos e dos temporizadores, NO PROCESSO do
// teste e com código benigno (como runtime_test.go): o teste faz o papel do
// pai, chamando e entregando lotes.

func callStream(t *testing.T, m *engine, id string, req mock.MockHTTPRequest, con uint64) callResult {
	t.Helper()
	text, err := buildRequest(req.Path, req)
	if err != nil {
		t.Fatal(err)
	}
	r, fatal := m.call(id, text, con)
	if fatal != nil {
		t.Fatalf("fatal: %v", fatal)
	}
	return r
}

func runBatch(t *testing.T, m *engine, evs ...parentEvent) []action {
	t.Helper()
	r, fatal := m.handleEvents(evs)
	if fatal != nil || r.deferred != 0 {
		t.Fatalf("eventos: %v, adiados %d", fatal, r.deferred)
	}
	return r.done.actions
}

func strPtr(s string) *string { return &s }

// wsRequest é um aperto de mão de WebSocket, como o servidor de mock o passa.
func wsRequest(path, query string, extra ...[2]string) mock.MockHTTPRequest {
	return mock.MockHTTPRequest{Method: "GET", Path: path, Query: query,
		Headers: append([][2]string{{"Upgrade", "websocket"}, {"Connection", "Upgrade"}}, extra...)}
}

const counter = `function handle(req, ctx) {
  return ctx.sse((stream) => {
    let n = 0;
    const t = setInterval(() => {
      n++;
      stream.send({ event: 'tick', id: String(n), data: { n } });
      if (n === 3) { clearInterval(t); stream.close(); }
    }, 1000);
  });
}`

func TestSSECounterInWorker(t *testing.T) {
	m, failures := testEngine(t, "", programSource{ID: "m", Code: counter})
	if len(failures) > 0 {
		t.Fatal(failures)
	}
	r := callStream(t, m, "m", getRequest("/eventos"), 7)
	if r.failure != nil || r.stream == nil || r.stream.Kind != "sse" {
		t.Fatalf("abertura = %+v %+v", r.stream, r.failure)
	}
	if a := r.done.actions; len(a) != 1 || a[0].A != actionArm || a[0].Ms != 1000 || !a[0].Rep || a[0].Dono != 7 {
		t.Fatalf("ações da abertura = %+v", a)
	}
	tid := r.done.actions[0].Tid
	for i := 1; i <= 3; i++ {
		a := runBatch(t, m, parentEvent{E: eventTimer, Tid: tid})
		if a[0].A != actionEvent || a[0].Event != "tick" || *a[0].Data != fmt.Sprintf(`{"n":%d}`, i) || *a[0].IDSSE != fmt.Sprint(i) {
			t.Fatalf("tique %d = %+v", i, a)
		}
		if i == 3 && (len(a) != 3 || a[1].A != actionDisarm || a[2].A != actionClose) {
			t.Fatalf("fim = %+v", a)
		}
	}
	// Depois de fechada, o temporizador não existe mais.
	if a := runBatch(t, m, parentEvent{E: eventTimer, Tid: tid}); len(a) != 0 {
		t.Fatalf("tique depois do fim = %+v", a)
	}
}

const echo = `function handle(req, ctx) {
  if (req.headers.upgrade !== 'websocket') return { status: 426, body: 'use WebSocket' };
  return ctx.websocket((ws) => {
    ws.data.nome = req.query.nome || 'anônimo';
    ws.onMessage((msg) => {
      if (msg === 'sair') return ws.close(4000, 'tchau');
      if (typeof msg !== 'string') return ws.send(msg);
      for (const c of ctx.connections()) c.send(ws.data.nome + ': ' + msg);
    });
    ws.onClose((code, reason) => { ctx.state.fechou = code + ' ' + reason; });
  });
}`

func TestEchoAndBroadcastInWorker(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: echo})
	ws := func(con uint64, name string) {
		r := callStream(t, m, "m", wsRequest("/chat", "nome="+name), con)
		if r.stream == nil || r.stream.Kind != "websocket" {
			t.Fatalf("abertura = %+v %+v", r.res, r.failure)
		}
	}
	ws(1, "ana")
	ws(2, "bia")
	a := runBatch(t, m, parentEvent{E: eventMsg, Con: 1, Message: strPtr("oi")})
	if len(a) != 2 || a[0].Con != 1 || a[1].Con != 2 || *a[1].Message != "ana: oi" {
		t.Fatalf("broadcast = %+v", a)
	}
	bin := base64.StdEncoding.EncodeToString([]byte{0, 1, 2, 255})
	a = runBatch(t, m, parentEvent{E: eventMsg, Con: 2, Bin: bin})
	if len(a) != 1 || a[0].Bin != bin || a[0].Con != 2 {
		t.Fatalf("eco binário = %+v", a)
	}
	a = runBatch(t, m, parentEvent{E: eventMsg, Con: 2, Message: strPtr("sair")})
	if len(a) != 1 || a[0].A != actionClose || a[0].Code != 4000 || a[0].Reason != "tchau" {
		t.Fatalf("fechar = %+v", a)
	}
	state, _, _ := m.snapshot()
	if !strings.Contains(state, `"fechou":"4000 tchau"`) {
		t.Fatalf("onClose não rodou: %s", state)
	}
	// O cliente 1 sai: onClose com o código dele.
	runBatch(t, m, parentEvent{E: eventClosed, Con: 1, Code: 1001, Reason: "foi"})
	state, _, _ = m.snapshot()
	if !strings.Contains(state, `"fechou":"1001 foi"`) {
		t.Fatalf("onClose do cliente: %s", state)
	}
}

const asyncHandler = `async function handle(req, ctx) {
  await new Promise((r) => setTimeout(r, 300));
  await new Promise((r) => setTimeout(r, 200));
  return { status: 201, body: { ok: true } };
}`

// Um handle async espera os seus temporizadores — também o de depois do
// primeiro await, que roda numa continuação e é do mesmo pedido.
func TestAsyncHandleWithSetTimeout(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: asyncHandler})
	r := callStream(t, m, "m", getRequest("/x"), 5)
	if !r.pending || len(r.done.actions) != 1 || r.done.actions[0].Ms != 300 || r.done.actions[0].Dono != 5 {
		t.Fatalf("pendente = %+v", r)
	}
	a := runBatch(t, m, parentEvent{E: eventTimer, Tid: r.done.actions[0].Tid})
	if len(a) != 1 || a[0].A != actionArm || a[0].Ms != 200 || a[0].Dono != 5 {
		t.Fatalf("segundo await = %+v", a)
	}
	a = runBatch(t, m, parentEvent{E: eventTimer, Tid: a[0].Tid})
	if len(a) != 1 || a[0].A != actionRespond || a[0].Con != 5 || a[0].Res == nil || a[0].Res.Status != 201 {
		t.Fatalf("responder = %+v", a)
	}
}

// Nenhum temporizador sobrevive à resposta de um handle comum.
func TestRegularHandleTimerDroppedOnResponse(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  ctx.state.status = 'rodando';
  setTimeout(() => { ctx.state.status = 'pronto'; }, 2000);
  const t = setInterval(() => {}, 50);
  setTimeout(() => {}, 10);
  clearTimeout(t);
  return { status: 202 };
}`})
	r := callStream(t, m, "m", getRequest("/x"), 9)
	if r.res == nil || r.res.Status != 202 || r.done.discarded != 2 {
		t.Fatalf("resposta = %+v", r)
	}
	for _, a := range r.done.actions {
		if a.A == actionArm {
			t.Fatalf("um armar saiu para o pai: %+v", r.done.actions)
		}
	}
	// O vencimento que um pai adulterado mandasse não acha closure.
	if a := runBatch(t, m, parentEvent{E: eventTimer, Tid: 1}); len(a) != 0 {
		t.Fatalf("o temporizador sobreviveu: %+v", a)
	}
	if state, _, _ := m.snapshot(); state != `{"status":"rodando"}` {
		t.Fatalf("estado = %s", state)
	}
	if n := m.liveTimers(t); n != 0 {
		t.Fatalf("%d temporizadores no trabalhador", n)
	}
}

// liveTimers conta os temporizadores que o prelúdio ainda guarda.
func (m *engine) liveTimers(t *testing.T) int {
	t.Helper()
	n := 0
	for con := range uint64(100) {
		if m.hasTimer(con) {
			n++
		}
	}
	return n
}

// setTimeout fora de um handle e de um fluxo — no topo do código, que roda
// na carga — lança o TypeError que diz onde eles existem.
func TestSetTimeoutAtTopLevelThrows(t *testing.T) {
	_, failures := testEngine(t, "", programSource{ID: "m", Code: `setInterval(() => {}, 10);
function handle() { return {} }`})
	if len(failures) != 1 || failures[0].Kind != errKindJS || !strings.Contains(failures[0].Mensagem, "timers only exist inside handle or inside a stream") {
		t.Fatalf("falhas = %+v", failures)
	}
}

func TestThrowingCallbackClosesConnectionAndDisarmsTimer(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onMessage(() => { null.x; });
    setInterval(() => { throw new Error('tique'); }, 50);
  });
}`})
	r := callStream(t, m, "m", wsRequest("/ws", ""), 3)
	tid := r.done.actions[0].Tid
	// O intervalo lança: ele é desarmado, e a conexão dona fecha com 1011.
	res, fatal := m.handleEvents([]parentEvent{{E: eventTimer, Tid: tid}})
	if fatal != nil {
		t.Fatal(fatal)
	}
	a := res.done.actions
	if len(a) != 2 || a[0].A != actionDisarm || a[0].Tid != tid || a[1].A != actionClose || a[1].Code != 1011 ||
		!strings.Contains(a[1].Reason, "Error: tique") || len(res.done.logs) != 1 {
		t.Fatalf("lançou = %+v, logs %q", a, res.done.logs)
	}
	if a := runBatch(t, m, parentEvent{E: eventTimer, Tid: tid}); len(a) != 0 {
		t.Fatalf("o intervalo sobreviveu: %+v", a)
	}
}

// O callback que passa do prazo é interrompido, desarma o seu e fecha a
// conexão; o motivo fica para o pai escrever no idioma da conexão.
func TestTimedOutCallbackDisarmsTimer(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  return ctx.sse((s) => { setInterval(() => { for (;;) {} }, 10); });
}`})
	r := callStream(t, m, "m", getRequest("/s"), 4)
	tid := r.done.actions[0].Tid
	startTime := time.Now()
	a := runBatch(t, m, parentEvent{E: eventTimer, Tid: tid})
	if d := time.Since(startTime); d > 2*callTimeout {
		t.Errorf("o lote levou %v", d)
	}
	if len(a) != 2 || a[0].A != actionDisarm || a[1].A != actionClose || !a[1].Interrompido || a[1].Con != 4 {
		t.Fatalf("interrompido = %+v", a)
	}
	startTime = time.Now()
	if a := runBatch(t, m, parentEvent{E: eventTimer, Tid: tid}); len(a) != 0 || time.Since(startTime) > 100*time.Millisecond {
		t.Fatalf("o queimador voltou: %+v em %v", a, time.Since(startTime))
	}
}

// Um lote que passa do prazo devolve, como adiados, os eventos do fim que
// não rodaram; os que rodaram não voltam.
func TestBatchDefersEventsBeyondTimeout(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onMessage((ms) => { const t0 = Date.now(); while (Date.now() - t0 < Number(ms)) {} ws.send('feito ' + ms); });
  });
}`})
	for con := uint64(1); con <= 3; con++ {
		callStream(t, m, "m", wsRequest("/ws", ""), con)
	}
	res, fatal := m.handleEvents([]parentEvent{
		{E: eventMsg, Con: 1, Message: strPtr("600")},
		{E: eventMsg, Con: 2, Message: strPtr("600")},
		{E: eventMsg, Con: 3, Message: strPtr("0")},
	})
	if fatal != nil {
		t.Fatal(fatal)
	}
	// O primeiro coube; o segundo começou antes de o prazo do lote passar e
	// rodou inteiro, com o prazo dele (antes, recebia só o que sobrava do
	// lote, era interrompido e a conexão dele fechava); o terceiro começaria
	// depois do prazo do lote e não rodou.
	if res.deferred != 1 {
		t.Fatalf("adiados = %d, ações %+v", res.deferred, res.done.actions)
	}
	var doneList, closedList []uint64
	for _, a := range res.done.actions {
		switch a.A {
		case actionSend:
			doneList = append(doneList, a.Con)
		case actionClose:
			closedList = append(closedList, a.Con)
		}
	}
	if fmt.Sprint(doneList) != "[1 2]" || fmt.Sprint(closedList) != "[]" {
		t.Fatalf("enviados %v, fechados %v", doneList, closedList)
	}
	if a := runBatch(t, m, parentEvent{E: eventMsg, Con: 3, Message: strPtr("0")}); len(a) != 1 || *a[0].Message != "feito 0" {
		t.Fatalf("o adiado, de novo = %+v", a)
	}
}

func TestSSEFieldInjection(t *testing.T) {
	for _, field := range []string{`event: 'a\ndata: injetado'`, `id: 'a\rb'`, `id: 'a\u0000b'`} {
		m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  return ctx.sse((s) => { s.send({ ` + field + `, data: 'x' }); });
}`})
		r := callStream(t, m, "m", getRequest("/s"), 1)
		if r.failure == nil || !strings.Contains(r.failure.Mensagem, "line breaks or NUL") {
			t.Fatalf("%s aceito: %+v %+v", field, r.stream, r.failure)
		}
	}
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  return ctx.sse((s) => { s.comment('a\nb'); });
}`})
	if r := callStream(t, m, "m", getRequest("/s"), 1); r.failure == nil || !strings.Contains(r.failure.Mensagem, "line breaks") {
		t.Fatalf("comentário com quebra aceito: %+v", r.failure)
	}
}

// Reflexos de outras bibliotecas viram TypeError instrutivo.
func TestActionableErrors(t *testing.T) {
	cases := []struct{ code, substr string }{
		{`ctx.websocket((ws) => { ws.on('message', () => {}); })`, "use ws.onMessage(fn): the message arrives directly in fn, not in an event"},
		{`ctx.websocket((ws) => { ws.addEventListener('message', () => {}); })`, "use ws.onMessage(fn)"},
		{`ctx.websocket((ws) => { ws.onmessage = () => {}; })`, "use ws.onMessage(fn)"},
		{`ctx.websocket((ws) => { ws.onclose = () => {}; })`, "use ws.onClose(fn)"},
		{`ctx.sse((s) => { s.write('x'); })`, "use stream.send({ event, data })"},
		{`ctx.sse((s) => { s.writeSSE({ data: 'x' }); })`, "use stream.send({ event, data })"},
		{`ctx.sse((s) => { s.sleep(10); })`, "use await new Promise((r) => setTimeout(r, ms))"},
		{`ctx.sse('não é função')`, "ctx.sse expects a function"},
	}
	for _, c := range cases {
		m, _ := testEngine(t, "", programSource{ID: "m", Code: "function handle(req, ctx) { return " + c.code + " }"})
		r := callStream(t, m, "m", wsRequest("/", ""), 1)
		if r.failure == nil || !strings.Contains(r.failure.Mensagem, "TypeError: "+c.substr) {
			t.Errorf("%s: %+v", c.code, r.failure)
		}
	}
	// ctx.sse devolvido depois de um await: o pai já trata o pedido como
	// resposta que espera, e o erro ensina a forma certa.
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `async function handle(req, ctx) {
  await new Promise((r) => setTimeout(r, 10));
  return ctx.sse((s) => s.send('tarde'));
}`})
	r := callStream(t, m, "m", getRequest("/"), 1)
	a := runBatch(t, m, parentEvent{E: eventTimer, Tid: r.done.actions[0].Tid})
	if len(a) != 1 || a[0].Error == nil || a[0].Error.Code != rejectLateStream {
		t.Fatalf("fluxo tardio = %+v", a)
	}
	e := codeError(a[0].Error, i18n.PtBR)
	if e.Kind != mock.MockErrorInvalidResponse || !strings.Contains(e.Message, "antes do primeiro await do handle") {
		t.Errorf("erro = %+v", e)
	}
}

// ctx.sse, ctx.websocket e ctx.connections são graváveis — um mock salvo
// que os troca continua funcionando —, e o fluxo é reconhecido pelo
// objeto que o ctx.sse original devolveu: uma cópia dele, com tudo o que dá
// para ler, é só um objeto.
func TestStreamMarkerCannotBeForged(t *testing.T) {
	m, failures := testEngine(t, "",
		programSource{ID: "troca", Code: `const original = ctx => ctx.sse;
function handle(req, ctx) {
  const sse = ctx.sse;
  ctx.sse = () => ({ status: 418 });
  ctx.websocket = 1;
  ctx.connections = 'x';
  const verdadeiro = sse((s) => s.send('ok'));
  ctx.sse = sse;
  return verdadeiro;
}`},
		programSource{ID: "forja", Code: `function handle(req, ctx) {
  const v = ctx.sse((s) => s.send('não'));
  const f = {};
  for (const k of Reflect.ownKeys(v)) f[k] = v[k];
  Object.setPrototypeOf(f, Object.getPrototypeOf(v));
  return Object.assign(f, { status: 200, body: 'forjado' });
}`})
	if len(failures) > 0 {
		t.Fatal(failures)
	}
	r := callStream(t, m, "troca", getRequest("/"), 1)
	if r.failure != nil || r.stream == nil || len(r.done.actions) != 1 || *r.done.actions[0].Data != "ok" {
		t.Fatalf("troca = %+v %+v", r.stream, r.failure)
	}
	r = callStream(t, m, "forja", getRequest("/"), 2)
	if r.stream != nil || r.res == nil || r.res.Body != "forjado" || len(r.done.actions) != 0 {
		t.Fatalf("forja abriu um fluxo: %+v %+v %+v", r.stream, r.res, r.done.actions)
	}
}

// Os atrasos mínimos são aplicados no JavaScript: o pai trata um armar
// abaixo deles como adulterado.
func TestTimerMinimums(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  return ctx.sse(() => {
    setTimeout(() => {}, 0); setTimeout(() => {}, -5); setTimeout(() => {}, 'x'); setTimeout(() => {}, 7);
    setInterval(() => {}, 0); setInterval(() => {}, 3); setInterval(() => {}, 25);
  });
}`})
	r := callStream(t, m, "m", getRequest("/"), 1)
	var ms []string
	for _, a := range r.done.actions {
		ms = append(ms, fmt.Sprintf("%d/%v", a.Ms, a.Rep))
	}
	if strings.Join(ms, " ") != "4/false 4/false 4/false 7/false 10/true 10/true 25/true" {
		t.Fatalf("atrasos = %v", ms)
	}
}

// Os tetos de uma conversa: 256 envios por conexão (a fila de saída), 32
// temporizadores por dono, a mensagem de 1 MiB em bytes UTF-8, o retry e o
// código de fechamento.
func TestStreamLimits(t *testing.T) {
	cases := []struct {
		name, code, substr string
	}{
		{"256 envios", `for (let i = 0; i < 256; i++) ws.send('x')`, ""},
		{"257 envios", `for (let i = 0; i < 257; i++) ws.send('x')`, "RangeError: too many messages to one connection in one call (max 256)"},
		{"32 temporizadores", `for (let i = 0; i < 32; i++) setTimeout(() => {}, 10)`, ""},
		{"33 temporizadores", `for (let i = 0; i < 33; i++) setTimeout(() => {}, 10)`, "RangeError: too many timers in this request or connection (max 32)"},
		{"1 MiB", `ws.send('x'.repeat(1 << 20))`, ""},
		{"1 MiB e 1 byte", `ws.send('x'.repeat((1 << 20) + 1))`, "RangeError: message too large"},
		{"1 MiB em UTF-8", `ws.send('€'.repeat(400000))`, "RangeError: message too large"},
		{"binário de 1 MiB e 1 byte", `ws.send(new Uint8Array((1 << 20) + 1))`, "RangeError: message too large"},
		{"objeto grande", `ws.send({ s: 'x'.repeat(1 << 20) })`, "RangeError: message too large"},
		{"código 1005", `ws.close(1005)`, "RangeError: invalid close code 1005"},
		{"motivo de 124 bytes", `ws.close(4000, 'x'.repeat(124))`, "RangeError: the close reason must be at most 123 bytes"},
		{"código 4999", `ws.close(4999, 'x'.repeat(123))`, ""},
		{"4 MiB numa conversa", `for (let i = 0; i < 5; i++) ws.send('x'.repeat(1 << 20))`, "RangeError: too much data sent in one call"},
		{"função", `ws.send(() => 1)`, "TypeError: cannot send a function"},
	}
	for _, c := range cases {
		m, _ := testEngine(t, "", programSource{ID: "m", Code: "function handle(req, ctx) { return ctx.websocket((ws) => { " + c.code + " }) }"})
		r := callStream(t, m, "m", wsRequest("/", ""), 1)
		if c.substr == "" {
			if r.failure != nil || r.stream == nil {
				t.Errorf("%s: %+v", c.name, r.failure)
			}
			continue
		}
		if r.failure == nil || !strings.Contains(r.failure.Mensagem, c.substr) {
			t.Errorf("%s: %+v", c.name, r.failure)
		}
	}
	for retry, ok := range map[string]bool{"99": false, "100": true, "3600000": true, "3600001": false, "1.5": false, "'x'": false} {
		m, _ := testEngine(t, "", programSource{ID: "m", Code: "function handle(req, ctx) { return ctx.sse((s) => { s.send({ data: 'x', retry: " + retry + " }) }) }"})
		r := callStream(t, m, "m", getRequest("/"), 1)
		if (r.failure == nil) != ok || (!ok && !strings.Contains(r.failure.Mensagem, "RangeError: retry must be an integer from 100 to 3600000")) {
			t.Errorf("retry %s: %+v", retry, r.failure)
		}
	}
}

// O binário vai em base64 com os bytes que a vista enxerga — o
// deslocamento e o tamanho dela, e não o buffer inteiro.
func TestBinaryRespectsView(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    const buf = new Uint8Array([0, 1, 2, 3, 4, 5, 6, 7]).buffer;
    ws.send(buf);
    ws.send(new Uint8Array(buf, 2, 3));
    ws.send(new DataView(buf, 6));
    ws.send(new Uint16Array(buf, 2, 1));
    const falso = { byteLength: 3 };
    ws.send(falso);
  });
}`})
	r := callStream(t, m, "m", wsRequest("/", ""), 1)
	var bins []string
	for _, a := range r.done.actions {
		if a.Bin != "" {
			b, _ := base64.StdEncoding.DecodeString(a.Bin)
			bins = append(bins, fmt.Sprint(b))
		} else {
			bins = append(bins, *a.Message)
		}
	}
	if strings.Join(bins, " ") != `[0 1 2 3 4 5 6 7] [2 3 4] [6 7] [2 3] {"byteLength":3}` {
		t.Fatalf("binários = %v", bins)
	}
}

// ctx.websocket num pedido que não é aperto de mão: o servidor responde 426,
// e o fn nem roda.
func TestWebSocketWithoutHandshakeDoesNotRunFn(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => { ctx.state.rodou = true; ws.send('oi'); setTimeout(() => {}, 10); });
}`})
	for _, req := range []mock.MockHTTPRequest{getRequest("/"), {Method: "POST", Path: "/", Headers: [][2]string{{"Upgrade", "websocket"}, {"Connection", "Upgrade"}}},
		{Method: "GET", Path: "/", Headers: [][2]string{{"Upgrade", "websocket"}}}} {
		r := callStream(t, m, "m", req, 1)
		if r.stream == nil || r.stream.Kind != "websocket" || len(r.done.actions) != 0 {
			t.Fatalf("%s %v: %+v %+v", req.Method, req.Headers, r.stream, r.done.actions)
		}
	}
	if state, _, _ := m.snapshot(); state != `{}` {
		t.Fatalf("o fn rodou: %s", state)
	}
}

// O subprotocolo só vale se o cliente o ofereceu; o Last-Event-ID chega ao
// fluxo.
func TestSubprotocolAndLastEventID(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  if (req.headers.accept === 'text/event-stream') return ctx.sse((s) => s.send(s.lastEventId + '|' + s.type));
  return ctx.websocket((ws) => ws.send(ws.protocol + '|' + ws.type + '|' + ws.open), { protocol: 'chat.v1' });
}`})
	r := callStream(t, m, "m", wsRequest("/", "", [2]string{"Sec-WebSocket-Protocol", "x, chat.v1"}), 1)
	if r.stream.Protocol != "chat.v1" || *r.done.actions[0].Message != "chat.v1|websocket|true" {
		t.Fatalf("oferecido = %+v %+v", r.stream, r.done.actions)
	}
	r = callStream(t, m, "m", wsRequest("/", ""), 2)
	if r.stream.Protocol != "" || *r.done.actions[0].Message != "|websocket|true" {
		t.Fatalf("não oferecido = %+v %+v", r.stream, r.done.actions)
	}
	r = callStream(t, m, "m", mock.MockHTTPRequest{Method: "GET", Path: "/", Headers: [][2]string{{"Accept", "text/event-stream"},
		{"Last-Event-ID", "41"}}}, 3)
	if *r.done.actions[0].Data != "41|sse" {
		t.Fatalf("last-event-id = %+v", r.done.actions)
	}
}

// Um onClose preso é interrompido sozinho: as ações dos outros callbacks do
// lote saem.
func TestStuckOnCloseDoesNotDropActions(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onMessage((m) => ws.send('eco ' + m));
    if (req.query.preso) ws.onClose(() => { for (;;) {} });
  });
}`})
	callStream(t, m, "m", wsRequest("/", "preso=1"), 1)
	callStream(t, m, "m", wsRequest("/", ""), 2)
	a := runBatch(t, m, parentEvent{E: eventMsg, Con: 2, Message: strPtr("oi")}, parentEvent{E: eventClosed, Con: 1, Code: 1001})
	if len(a) != 1 || *a[0].Message != "eco oi" {
		t.Fatalf("ações = %+v", a)
	}
}

// Um handle async sem temporizador nenhum é o erro de sempre, na hora — e a
// mensagem diz que nenhum foi armado.
func TestPendingWithoutTimerFailsImmediately(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `async function handle() { await new Promise(() => {}); }`})
	r := callStream(t, m, "m", getRequest("/"), 1)
	if r.pending || r.failure == nil || r.failure.Kind != errKindPending {
		t.Fatalf("pendente = %+v", r)
	}
	if e := codeError(r.failure, i18n.PtBR); !strings.Contains(e.Message, "nenhum temporizador foi armado") {
		t.Errorf("mensagem = %q", e.Message)
	}
}

// Um callback async que rejeita depois do primeiro await fecha a conexão
// com 1011: o erro não some.
func TestRejectingAsyncCallbackClosesConnection(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onMessage(async () => { await Promise.resolve(); throw new RangeError('depois'); });
  });
}`})
	callStream(t, m, "m", wsRequest("/", ""), 1)
	a := runBatch(t, m, parentEvent{E: eventMsg, Con: 1, Message: strPtr("x")})
	if len(a) != 1 || a[0].A != actionClose || a[0].Code != 1011 || a[0].Reason != "RangeError: depois" {
		t.Fatalf("ações = %+v", a)
	}
}

// O pedido de con 0 não existe: o pai sempre dá uma identidade.
func TestCallWithoutConnIDIsRejected(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle() { return {} }`})
	if r := callStream(t, m, "m", getRequest("/"), 0); r.failure == nil || r.failure.Kind != errKindInternal {
		t.Fatalf("con 0 = %+v", r)
	}
}

// setTimeout após ws.close() no mesmo callback nasce morto para não vazar.
func TestTimerAfterCloseDoesNotLeak(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onMessage((m) => {
      if (m === 'tchau') ws.close();
      const t = setTimeout(() => ws.send('atrasado'), 100);
      if (m === 'tchau') clearTimeout(t);
    });
  });
}`})
	for con := uint64(1); con <= 5; con++ {
		if r := callStream(t, m, "m", wsRequest("/w", ""), con); r.stream == nil {
			t.Fatalf("abertura %d = %+v", con, r)
		}
		for _, a := range runBatch(t, m, parentEvent{E: eventMsg, Con: con, Message: strPtr("tchau")}) {
			if a.A == actionArm {
				t.Fatalf("armou depois do close: %+v", a)
			}
		}
	}
	if n := m.liveTimers(t); n != 0 {
		t.Fatalf("%d temporizadores de conexões fechadas no trabalhador", n)
	}
	// Uma conexão aberta continua armando.
	callStream(t, m, "m", wsRequest("/w", ""), 6)
	armed := false
	for _, a := range runBatch(t, m, parentEvent{E: eventMsg, Con: 6, Message: strPtr("oi")}) {
		armed = armed || (a.A == actionArm && a.Dono == 6)
	}
	if !armed {
		t.Error("a conexão aberta não armou")
	}
}

// Todo callback do mock roda com this undefined para não expor objetos internos.
func TestCallbacksRunWithUndefinedThis(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `function handle(req, ctx) {
  if (req.path === '/sse') {
    return ctx.sse(function (stream) {
      ctx.state.sse = typeof this;
      stream.onClose(function () { ctx.state.sseClose = typeof this; });
    });
  }
  return ctx.websocket(function (ws) {
    ctx.state.ws = typeof this;
    ws.onMessage(function () { ctx.state.msg = typeof this; setTimeout(function () { ctx.state.tempo = typeof this; }, 10); });
    ws.onClose(function () { ctx.state.close = typeof this; });
  });
}`})
	callStream(t, m, "m", wsRequest("/ws", ""), 1)
	callStream(t, m, "m", mock.MockHTTPRequest{Method: "GET", Path: "/sse"}, 2)
	var tid uint64
	for _, a := range runBatch(t, m, parentEvent{E: eventMsg, Con: 1, Message: strPtr("oi")}) {
		if a.A == actionArm {
			tid = a.Tid
		}
	}
	runBatch(t, m, parentEvent{E: eventTimer, Tid: tid})
	runBatch(t, m, parentEvent{E: eventClosed, Con: 1, Code: 1000}, parentEvent{E: eventClosed, Con: 2})
	state, _, _ := m.snapshot()
	if want := `{"ws":"undefined","sse":"undefined","msg":"undefined","tempo":"undefined","close":"undefined","sseClose":"undefined"}`; state != want {
		t.Errorf("estado = %s", state)
	}
}

// Quando a resposta excede a linha, descarta logs/corpo/headers preservando as ações.
func TestOversizedResponsePreservesActions(t *testing.T) {
	// 4 Mi caracteres de '€' passam no teto do prelúdio (contado em
	// caracteres) e são 12 MiB em UTF-8: não cabem na linha nem como texto
	// nem em base64 (o pai os recusaria de todo jeito, acima de 4 MiB).
	large := strings.Repeat("€", 4<<20)
	ctrl := strings.Repeat("\x01", 2<<20) // ~2,7 MiB na linha, em base64
	actions := []action{{A: actionClose, Con: 1, Code: 4001}, {A: actionArm, Tid: 1, Ms: 10, Dono: 2},
		{A: actionRespond, Con: 3, Res: &handlerOutput{Status: 200, Body: large, Corpo: true}}}
	readWS := func(m workerMessage) workerMessage {
		t.Helper()
		line, err := responseLine(m)
		if err != nil || len(line) > maxWorkerLine {
			t.Fatalf("linha de %d bytes, %v", len(line), err)
		}
		var out workerMessage
		if err := json.Unmarshal(line, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	kinds := func(as []action) string {
		var out []string
		for _, a := range as {
			s := a.A
			if a.Error != nil {
				s += ":" + a.Error.Code
			}
			out = append(out, s)
		}
		return strings.Join(out, " ")
	}
	// Um lote: o corpo do pendente vira o erro do corpo; o fechar e o armar
	// ficam.
	done := readWS(workerMessage{T: msgDone, ID: 7, Acoes: actions, Logs: []string{"ok"}})
	if done.Error != nil || kinds(done.Acoes) != "fechar armar responder:corpo" || len(done.Logs) != 1 {
		t.Errorf("feito = %s, logs %v, erro %+v", kinds(done.Acoes), done.Logs, done.Error)
	}
	// Os logs grandes saem primeiro, e a resposta que cabia continua.
	logs := make([]string, maxLogs)
	for i := range logs {
		logs[i] = strings.Repeat("\x02", maxLogBytes)
	}
	res := &handlerOutput{Status: 200, Body: strings.Repeat("a", 6<<20), Corpo: true} // 6 MiB na linha
	r := readWS(workerMessage{T: msgResponse, ID: 8, Res: res, Acoes: actions[:2], Logs: logs})
	if r.Res == nil || len(r.Logs) != 0 || kinds(r.Acoes) != "fechar armar" {
		t.Errorf("resposta com logs grandes = res %v, %d logs, %s", r.Res != nil, len(r.Logs), kinds(r.Acoes))
	}
	// A resposta grande vira o erro do corpo, com as ações.
	r = readWS(workerMessage{T: msgResponse, ID: 9, Res: &handlerOutput{Status: 200, Body: large, Corpo: true}, Acoes: actions[:2]})
	if r.Res != nil || r.Error == nil || r.Error.Code != rejectBody || kinds(r.Acoes) != "fechar armar" {
		t.Errorf("resposta grande = %+v, %s", r.Error, kinds(r.Acoes))
	}
	// O estado grande vira o erro do estado.
	if e := readWS(workerMessage{T: msgState, ID: 10, JSON: large}); e.Error == nil || e.Error.Code != stateCodeTooLarge {
		t.Errorf("estado grande = %+v", e.Error)
	}
	// O corpo de 2 MiB de caracteres de controle, que como texto JSON seria
	// 12 MiB, vai em base64 e chega inteiro, com as ações.
	r = readWS(workerMessage{T: msgResponse, ID: 11, Res: &handlerOutput{Status: 200, Body: ctrl, Corpo: true}, Acoes: actions[:2]})
	if r.Res == nil || r.Res.Body != ctrl || kinds(r.Acoes) != "fechar armar" {
		t.Errorf("corpo de controles = res %v, %s", r.Res != nil && r.Res.Body == ctrl, kinds(r.Acoes))
	}
	// A abertura de um fluxo com 64 headers de 8 KiB de controles (~3 MiB na
	// linha) e 4 MiB de ações: os headers saem; a abertura e as ações ficam.
	hdrs := make([][2]string, maxOutputHeaders)
	for i := range hdrs {
		hdrs[i] = [2]string{fmt.Sprintf("X-%d", i), strings.Repeat("\x01", maxHeaderValue)}
	}
	mega := strings.Repeat("\x01", maxStreamMessage)
	sends := make([]action, maxActionBytes/maxStreamMessage)
	for i := range sends {
		sends[i] = action{A: actionSend, Con: 1, Message: &mega}
	}
	f := readWS(workerMessage{T: msgResponse, ID: 12, Stream: &streamOutput{Kind: "websocket", Headers: hdrs},
		Acoes: sends, Logs: []string{"ok"}})
	if f.Stream == nil || f.Stream.Kind != "websocket" || len(f.Stream.Headers) != 0 || len(f.Acoes) != len(sends) || *f.Acoes[0].Message != mega {
		t.Errorf("fluxo com headers grandes = %+v, %d ações", f.Stream != nil, len(f.Acoes))
	}
	// E o pai fica sabendo quantos se perderam, para deixar o registro
	// (warnDroppedHeaders); quando cabem, nada.
	if f.SemCabecalhos != len(hdrs) {
		t.Errorf("semCabecalhos = %d, quer %d", f.SemCabecalhos, len(hdrs))
	}
	if p := readWS(workerMessage{T: msgResponse, ID: 13, Stream: &streamOutput{Kind: "sse", Headers: hdrs[:1]}}); p.SemCabecalhos != 0 ||
		len(p.Stream.Headers) != 1 {
		t.Errorf("fluxo pequeno = semCabecalhos %d, %d headers", p.SemCabecalhos, len(p.Stream.Headers))
	}
	// Ações que sozinhas não cabem: o trabalhador sai.
	repeat := make([]action, 5)
	for i := range repeat {
		repeat[i] = action{A: actionSend, Con: 1, Message: &ctrl}
	}
	if _, err := responseLine(workerMessage{T: msgDone, Acoes: repeat}); err != errLineTooLarge {
		t.Errorf("ações grandes demais = %v", err)
	}
}
