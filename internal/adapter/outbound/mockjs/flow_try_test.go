package mockjs

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
)

// O Testar de um mock de SSE ou de WebSocket, em relógio simulado, no
// trabalhador avulso de verdade.

// exemplo1: contador SSE que para no décimo evento e encerra com 204 na reconexão.
const example1 = `function handle(req, ctx) {
  if (req.headers['last-event-id'] === '10') return { status: 204 }; // o EventSource para de reconectar
  return ctx.sse((stream) => {
    let n = Number(stream.lastEventId || 0);
    const t = setInterval(() => {
      n++;
      stream.send({ event: 'tick', id: String(n), data: { n } });
      if (n >= 10) { clearInterval(t); stream.close(); }
    }, 1000);
  });
}`

// exemplo2 é o exemplo 2: o progresso com await dentro do fluxo.
const example2 = `function handle(req, ctx) {
  return ctx.sse(async (stream) => {
    for (let p = 0; p <= 100 && stream.open; p += 25) {
      stream.send({ event: 'progresso', data: { p } });
      await new Promise((r) => setTimeout(r, 500));
    }
    stream.close();
  });
}`

// exemplo3 é o exemplo 3: o eco de WebSocket, que responde JSON a um GET.
const example3 = `function handle(req, ctx) {
  if (req.headers.upgrade !== 'websocket') return { body: { info: 'conecte por WebSocket' } };
  return ctx.websocket((ws) => {
    ws.send('conectado');
    ws.onMessage((msg) => ws.send(msg)); // texto volta como texto, ArrayBuffer como binário
  });
}`

// exemplo6 é o exemplo 6: o processamento demorado, com o prazo no estado.
const example6 = `async function handle(req, ctx) {
  if (!ctx.state.jobs) ctx.state.jobs = {};
  if (req.method === 'POST') {
    const id = ctx.uuid();
    ctx.state.jobs[id] = { prontoEm: Date.now() + 5000 };
    await new Promise((r) => setTimeout(r, 300)); // latência simulada
    return { status: 202, body: { id } };
  }
  const job = ctx.state.jobs[req.params.id];
  if (!job) return { status: 404 };
  return { body: { id: req.params.id, status: Date.now() >= job.prontoEm ? 'pronto' : 'processando' } };
}`

func sseRequest(path string, extra ...[2]string) mock.MockHTTPRequest {
	return mock.MockHTTPRequest{Method: "GET", Path: path, Headers: append([][2]string{{"Accept", "text/event-stream"}}, extra...)}
}

// O exemplo 1 no Testar: dez eventos de 1 s em relógio simulado, sem
// esperar o relógio; e o 204 da reconexão que para o EventSource.
func TestTryCounterSimulatedTime(t *testing.T) {
	s := newSupervisor(t, Config{})
	startTime := time.Now()
	r := s.Try(context.Background(), mock.MockTryRequest{Code: example1, Path: "/contador", Request: sseRequest("/contador")})
	real := time.Since(startTime)
	if r.Error != nil || r.Type != mock.MockTryTypeSSE || r.End != mock.MockTryEndClosed || !r.Simulated || len(r.Events) != 10 {
		t.Fatalf("resultado = %+v", r)
	}
	for i, e := range r.Events {
		n := i + 1
		if e.Index != n || e.ElapsedMS != float64(n*1000) || e.Event != "tick" || e.ID != strconv.Itoa(n) || e.Data != fmt.Sprintf(`{"n":%d}`, n) {
			t.Fatalf("evento %d = %+v", n, e)
		}
	}
	if r.DurationMS != 10000 || r.Sandbox == "" || r.State != "{}" {
		t.Errorf("duração %d, sandbox %q, estado %q", r.DurationMS, r.Sandbox, r.State)
	}
	t.Logf("10 eventos de 1 s em tempo simulado: %v de relógio (com a subida do trabalhador)", real.Round(time.Millisecond))
	if real > 2*time.Second {
		t.Errorf("o tempo simulado esperou o relógio: %v", real)
	}
	r = s.Try(context.Background(), mock.MockTryRequest{Code: example1, Path: "/contador",
		Request: sseRequest("/contador", [2]string{"Last-Event-ID", "10"})})
	if r.Error != nil || r.Type != mock.MockTryTypeHTTP || r.Simulated || r.Response == nil || r.Response.Status != 204 {
		t.Fatalf("reconexão = %+v", r)
	}
}

// O exemplo 2: o await dentro do fluxo (a continuação de depois do await é
// do fluxo, e o temporizador dela também).
func TestTryProgressWithAwait(t *testing.T) {
	s := newSupervisor(t, Config{})
	r := s.Try(context.Background(), mock.MockTryRequest{Code: example2, Path: "/", Request: sseRequest("/")})
	if r.Error != nil || r.End != mock.MockTryEndClosed || len(r.Events) != 5 {
		t.Fatalf("resultado = %+v", r)
	}
	for i, e := range r.Events {
		if e.ElapsedMS != float64(i*500) || e.Data != fmt.Sprintf(`{"p":%d}`, i*25) {
			t.Fatalf("evento %d = %+v", i, e)
		}
	}
	if r.DurationMS != 2500 {
		t.Errorf("duração %d", r.DurationMS)
	}
}

// O exemplo 3 com o cliente simulado: as entradas fora de ordem são
// ordenadas pelo instante, o binário volta binário, e o fechamento do
// cliente termina a sessão.
func TestTryWebSocketWithInputs(t *testing.T) {
	s := newSupervisor(t, Config{})
	oi, bin, end := "oi", base64.StdEncoding.EncodeToString([]byte{0, 1, 255}), 1000
	r := s.Try(context.Background(), mock.MockTryRequest{Code: example3, Path: "/eco", Request: wsRequest("/eco", ""),
		Stream: &mock.MockTryStream{Inputs: []mock.MockTryInput{{AtMS: 1500, Close: &end}, {AtMS: 500, Text: &oi}, {AtMS: 700, Base64: &bin}}}})
	if r.Error != nil || r.Type != mock.MockTryTypeWebSocket || r.End != mock.MockTryEndClosed || r.Close == nil || r.Close.Code != 1000 {
		t.Fatalf("resultado = %+v", r)
	}
	want := []execution.WSMessage{
		{Index: 1, Direction: execution.WSReceived, Data: "conectado", Size: 9},
		{Index: 2, Direction: execution.WSSent, Data: "oi", Size: 2, ElapsedMS: 500},
		{Index: 3, Direction: execution.WSReceived, Data: "oi", Size: 2, ElapsedMS: 500},
		{Index: 4, Direction: execution.WSSent, Data: bin, Binary: true, Size: 3, ElapsedMS: 700},
		{Index: 5, Direction: execution.WSReceived, Data: bin, Binary: true, Size: 3, ElapsedMS: 700},
	}
	if fmt.Sprint(r.Messages) != fmt.Sprint(want) {
		t.Fatalf("mensagens =\n%+v\nquer\n%+v", r.Messages, want)
	}
	if r.DurationMS != 1500 {
		t.Errorf("duração %d", r.DurationMS)
	}
	// Sem o aperto de mão, o Testar mostra o 426 do servidor.
	r = s.Try(context.Background(), mock.MockTryRequest{Code: `function handle(req, ctx) { return ctx.websocket(() => {}) }`,
		Path: "/", Request: getRequest("/")})
	if r.Error != nil || r.Response == nil || r.Response.Status != 426 || !strings.Contains(r.Response.Body, "ws://") {
		t.Fatalf("sem aperto de mão = %+v", r)
	}
}

// O handle async que espera 5 s responde no instante 5000, na hora; e o que
// espera além do horizonte para nele.
func TestTryAsyncHandle(t *testing.T) {
	s := newSupervisor(t, Config{})
	r := s.Try(context.Background(), mock.MockTryRequest{Code: `async function handle() {
  await new Promise((r) => setTimeout(r, 5000));
  return { status: 201, body: 'pronto' };
}`, Path: "/x", Request: getRequest("/x")})
	if r.Error != nil || r.Response == nil || r.Response.Status != 201 || r.DurationMS != 5000 || !r.Simulated || r.Type != mock.MockTryTypeHTTP {
		t.Fatalf("resultado = %+v", r)
	}
	r = s.Try(context.Background(), mock.MockTryRequest{Code: `async function handle() {
  await new Promise((r) => setTimeout(r, 20000));
  return {};
}`, Path: "/x", Request: getRequest("/x"), Stream: &mock.MockTryStream{HorizonMS: 3000}})
	// O relógio simulado chegou ao horizonte: é o tempo que o teste esperou,
	// e não o 0 de quem nunca viu um evento.
	if r.Error != nil || r.Response != nil || r.End != mock.MockTryEndHorizon || r.DurationMS != 3000 {
		t.Fatalf("além do horizonte = %+v", r)
	}
	// O exemplo 6: a latência simulada do POST, e o estado com o prazo.
	r = s.Try(context.Background(), mock.MockTryRequest{Code: example6, Path: "/jobs", Request: mock.MockHTTPRequest{Method: "POST", Path: "/jobs"}})
	if r.Error != nil || r.Response == nil || r.Response.Status != 202 || r.DurationMS != 300 || !strings.Contains(r.State, "prontoEm") {
		t.Fatalf("exemplo 6 = %+v", r)
	}
}

// Por que a transcrição parou: o horizonte, nada mais armado, o teto de
// itens.
func TestTryStopsAtHorizonIdleAndLimit(t *testing.T) {
	s := newSupervisor(t, Config{})
	r := s.Try(context.Background(), mock.MockTryRequest{Code: `function handle(req, ctx) {
  return ctx.sse((s) => { setInterval(() => s.send('t'), 1000); });
}`, Path: "/", Request: sseRequest("/"), Stream: &mock.MockTryStream{HorizonMS: 3000}})
	if r.Error != nil || r.End != mock.MockTryEndHorizon || len(r.Events) != 3 {
		t.Fatalf("horizonte = %+v", r)
	}
	r = s.Try(context.Background(), mock.MockTryRequest{Code: `function handle(req, ctx) {
  return ctx.sse((s) => { s.comment('oi'); setTimeout(() => s.send('fim'), 200); });
}`, Path: "/", Request: sseRequest("/")})
	if r.Error != nil || r.End != mock.MockTryEndIdle || len(r.Events) != 2 || r.Events[0].Comment == nil || r.Events[1].ElapsedMS != 200 {
		t.Fatalf("ocioso = %+v", r)
	}
	startTime := time.Now()
	r = s.Try(context.Background(), mock.MockTryRequest{Code: `function handle(req, ctx) {
  return ctx.sse((s) => { setInterval(() => s.send('t'), 10); });
}`, Path: "/", Request: sseRequest("/"), Stream: &mock.MockTryStream{HorizonMS: 60000}})
	if r.Error != nil || r.End != mock.MockTryEndLimit || len(r.Events) != maxTryItems {
		t.Fatalf("teto = %+v (%d eventos)", r.End, len(r.Events))
	}
	t.Logf("teto do Testar: %d eventos em %v de relógio", len(r.Events), time.Since(startTime).Round(time.Millisecond))
}

// O callback que passa do prazo no Testar: a conexão fecha com 1011, o
// motivo e a linha dos logs no idioma do pedido.
func TestTryCallbackInterrupted(t *testing.T) {
	s := newSupervisor(t, Config{})
	ctx := i18n.WithLocale(context.Background(), i18n.En)
	r := s.Try(ctx, mock.MockTryRequest{Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => { setTimeout(() => { for (;;) {} }, 100); });
}`, Path: "/", Request: wsRequest("/", "")})
	want := i18n.T(i18n.En, "o código do mock passou de 1 s e foi interrompido")
	if r.Error != nil || r.Close == nil || r.Close.Code != 1011 || r.Close.Reason != want || r.End != mock.MockTryEndClosed {
		t.Fatalf("resultado = %+v", r)
	}
	if len(r.Logs) == 0 || r.Logs[len(r.Logs)-1] != want {
		t.Errorf("logs = %q", r.Logs)
	}
}

// Os temporizadores que caem com a resposta de um handle comum aparecem nos
// logs do Testar, no idioma do pedido.
func TestTryShowsDiscardedTimers(t *testing.T) {
	s := newSupervisor(t, Config{})
	ctx := i18n.WithLocale(context.Background(), i18n.Es)
	r := s.Try(ctx, mock.MockTryRequest{Code: `function handle() { setTimeout(() => {}, 10); setInterval(() => {}, 10); return {} }`,
		Path: "/", Request: getRequest("/")})
	if r.Error != nil || r.Type != mock.MockTryTypeHTTP || r.Simulated || len(r.Logs) != 1 ||
		r.Logs[0] != i18n.T(i18n.Es, "%d temporizador(es) descartado(s): o handle já respondeu", 2) {
		t.Fatalf("resultado = %+v", r)
	}
}

// Try informa em ClosedBy se quem fechou foi o cliente simulado ou o mock.
func TestTryReportsClosedBy(t *testing.T) {
	s := newSupervisor(t, Config{})
	oi, end := "oi", 1000
	r := s.Try(context.Background(), mock.MockTryRequest{Code: example3, Path: "/eco", Request: wsRequest("/eco", ""),
		Stream: &mock.MockTryStream{Inputs: []mock.MockTryInput{{AtMS: 500, Text: &oi}, {AtMS: 1000, Close: &end}}}})
	if r.End != mock.MockTryEndClosed || r.ClosedBy != mock.MockTryClosedByClient {
		t.Errorf("o roteiro fechou: end %q, closedBy %q", r.End, r.ClosedBy)
	}
	r = s.Try(context.Background(), mock.MockTryRequest{Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => ws.onMessage(() => ws.close(4000, 'tchau')));
}`, Path: "/", Request: wsRequest("/", ""), Stream: &mock.MockTryStream{Inputs: []mock.MockTryInput{{AtMS: 100, Text: &oi}, {AtMS: 1000, Close: &end}}}})
	if r.End != mock.MockTryEndClosed || r.ClosedBy != mock.MockTryClosedByMock || r.Close == nil || r.Close.Code != 4000 {
		t.Errorf("o mock fechou: end %q, closedBy %q, close %+v", r.End, r.ClosedBy, r.Close)
	}
	r = s.Try(context.Background(), mock.MockTryRequest{Code: example1, Path: "/", Request: sseRequest("/"),
		Stream: &mock.MockTryStream{Inputs: []mock.MockTryInput{{AtMS: 2500, Close: &end}}}})
	if r.End != mock.MockTryEndClosed || r.ClosedBy != mock.MockTryClosedByClient || len(r.Events) != 2 {
		t.Errorf("o roteiro fechou o SSE: end %q, closedBy %q, %d eventos", r.End, r.ClosedBy, len(r.Events))
	}
	r = s.Try(context.Background(), mock.MockTryRequest{Code: example1, Path: "/", Request: sseRequest("/"),
		Stream: &mock.MockTryStream{HorizonMS: 20000}})
	if r.End != mock.MockTryEndClosed || r.ClosedBy != mock.MockTryClosedByMock {
		t.Errorf("o mock fechou o SSE: end %q, closedBy %q", r.End, r.ClosedBy)
	}
}
