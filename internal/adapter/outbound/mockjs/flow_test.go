package mockjs

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Testes de fluxos ponta a ponta com o supervisor, trabalhador local e os
// clientes SSE/WebSocket (internal/adapter/outbound/httpclient e
// coder/websocket).

// streamServer serve os mocks com código de uma coleção pelo supervisor,
// numa porta efêmera.
type streamServer struct {
	s            *Supervisor
	srv          *httptest.Server
	collectionID string
	mu           sync.Mutex
	prog         mockserver.Program
	routes       []mockserver.Route
}

func newStreamServer(t *testing.T, s *Supervisor, sources ...mockserver.Source) *streamServer {
	t.Helper()
	return newCollectionServer(t, s, "c1", sources...)
}

// newCollectionServer é newStreamServer para a coleção id.
func newCollectionServer(t *testing.T, s *Supervisor, id string, sources ...mockserver.Source) *streamServer {
	t.Helper()
	sv := &streamServer{s: s, collectionID: id}
	sv.replace(sources...)
	sv.srv = httptest.NewServer(sv)
	t.Cleanup(func() {
		// O supervisor primeiro: as conexões recebem o fim e os
		// manipuladores voltam; depois o servidor fecha o que sobrou.
		s.Close()
		sv.srv.CloseClientConnections()
		sv.srv.Close()
	})
	return sv
}

func (sv *streamServer) url(scheme, path string) string {
	return scheme + strings.TrimPrefix(sv.srv.URL, "http") + path
}

// trocar põe outro programa no ar, como salvar o código na tela: o próximo
// pedido recarrega o trabalhador.
func (sv *streamServer) replace(sources ...mockserver.Source) {
	var mocks []*dommock.Mock
	for _, f := range sources {
		mocks = append(mocks, &dommock.Mock{ID: f.MockID, Name: f.MockID, Method: f.Method, Path: f.Path,
			Kind: dommock.MockKindCode, Code: f.Code, Enabled: true})
	}
	sv.mu.Lock()
	seed := sv.prog.Seed
	sv.prog = program(sv.collectionID, sources...)
	sv.prog.Seed = seed
	sv.routes = mockserver.RoutesOf(mocks)
	sv.mu.Unlock()
}

// semear troca o estado inicial: o próximo pedido recarrega o trabalhador
// com ele.
func (sv *streamServer) seed(seed string) {
	sv.mu.Lock()
	sv.prog.Seed = seed
	sv.mu.Unlock()
}

func (sv *streamServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	prog, route := sv.prog, mockserver.Match(sv.routes, r.Method, r.URL.Path)
	sv.mu.Unlock()
	if route == nil {
		http.NotFound(w, r)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	req := dommock.MockHTTPRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(body)}
	for name, vals := range r.Header {
		for _, v := range vals {
			req.Headers = append(req.Headers, [2]string{name, v})
		}
	}
	res := sv.s.Handle(r.Context(), prog, route.Mocks[0].ID, req)
	switch {
	case res.Error != nil:
		status := http.StatusInternalServerError
		switch res.Error.Kind {
		case dommock.MockErrorTimeout:
			status = http.StatusGatewayTimeout
		case dommock.MockErrorUnavailable, dommock.MockErrorMemory:
			status = http.StatusServiceUnavailable
			w.Header().Set("Retry-After", strconv.Itoa(int((res.RetryAfter+time.Second-1)/time.Second)))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": res.Error.Message})
	case res.Stream != nil && res.Stream.Kind() == mockserver.StreamSSE:
		serveTestSSE(w, r, res.Stream)
	case res.Stream != nil:
		serveTestWebSocket(w, r, res.Stream)
	default:
		for _, h := range res.Response.Headers {
			w.Header().Add(h[0], h[1])
		}
		w.WriteHeader(res.Response.Status)
		_, _ = io.WriteString(w, res.Response.Body)
	}
}

func serveTestSSE(w http.ResponseWriter, r *http.Request, f mockserver.Stream) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	_ = rc.Flush()
	for {
		sends, err := f.Wait(r.Context())
		if err != nil {
			f.Shutdown(1001, "")
			return
		}
		var b strings.Builder
		for _, e := range sends {
			switch {
			case e.Close:
				_, _ = io.WriteString(w, b.String())
				_ = rc.Flush()
				f.Shutdown(e.Code, e.Reason)
				return
			case e.Comment != nil:
				fmt.Fprintf(&b, ": %s\n\n", *e.Comment)
			default:
				ev := e.Event
				if ev.Event != "" {
					fmt.Fprintf(&b, "event: %s\n", ev.Event)
				}
				if ev.HasID {
					fmt.Fprintf(&b, "id: %s\n", ev.ID)
				}
				if ev.HasRetry {
					fmt.Fprintf(&b, "retry: %d\n", ev.Retry)
				}
				for line := range strings.SplitSeq(ev.Data, "\n") {
					fmt.Fprintf(&b, "data: %s\n", line)
				}
				b.WriteString("\n")
			}
		}
		if _, err := io.WriteString(w, b.String()); err != nil {
			f.Shutdown(1006, "")
			return
		}
		_ = rc.Flush()
	}
}

func serveTestWebSocket(w http.ResponseWriter, r *http.Request, f mockserver.Stream) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		f.Shutdown(1002, "")
		w.WriteHeader(http.StatusUpgradeRequired)
		return
	}
	opts := &websocket.AcceptOptions{InsecureSkipVerify: true}
	if p := f.Protocol(); p != "" {
		opts.Subprotocols = []string{p}
	}
	c, err := websocket.Accept(w, r, opts)
	if err != nil {
		f.Shutdown(1002, "")
		return
	}
	c.SetReadLimit(1 << 20)
	exited, notify := context.WithCancel(context.Background())
	defer notify()
	go func() {
		defer notify()
		readCtx := context.WithoutCancel(r.Context())
		for {
			kind, rawData, err := c.Read(readCtx)
			if err != nil {
				code := int(websocket.CloseStatus(err))
				if code < 0 {
					code = 1006
				}
				f.Shutdown(code, "")
				return
			}
			_ = f.Receive(readCtx, rawData, kind == websocket.MessageBinary)
		}
	}()
	for {
		sends, err := f.Wait(exited)
		if err != nil {
			_ = c.CloseNow()
			return
		}
		for _, e := range sends {
			if e.Close {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				go func() { <-ctx.Done(); _ = c.CloseNow() }()
				_ = c.Close(websocket.StatusCode(e.Code), e.Reason)
				cancel()
				return
			}
			kind := websocket.MessageText
			if e.Binary {
				kind = websocket.MessageBinary
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := c.Write(ctx, kind, e.Data)
			cancel()
			if err != nil {
				f.Shutdown(1006, "")
				return
			}
		}
	}
}

// fonteEm é um mock com código no método e no caminho dados.
func sourceAt(id, method, path, code string) mockserver.Source {
	return mockserver.Source{MockID: id, Method: method, Path: path, Code: code}
}

// coletorSSE guarda os eventos que o cliente SSE do Resqui entregou.
type sseCollector struct {
	mu        sync.Mutex
	events    []execution.SSEEvent
	arrivedAt []time.Time
}

func (c *sseCollector) Started(*execution.Response) error { return nil }
func (c *sseCollector) Event(e execution.SSEEvent) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, e)
	c.arrivedAt = append(c.arrivedAt, time.Now())
	return nil
}

const fastCounter = `function handle(req, ctx) {
  const ultimo = Number(req.headers['last-event-id'] || 0);
  return ctx.sse((stream) => {
    let n = ultimo;
    stream.comment('começando');
    const t = setInterval(() => {
      n++;
      stream.send({ event: 'tick', id: String(n), data: { n } });
      if (n === ultimo + 5) { clearInterval(t); stream.close(); }
    }, 100);
  });
}`

// esperarAte espera a condição por até 3 s.
func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	timeout := 3 * callTimeout
	limit := time.Now().Add(timeout)
	for !ok() {
		if time.Now().After(limit) {
			t.Fatalf("a condição não se cumpriu em %v", timeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// contar diz quantas conexões, temporizadores e pedidos pendentes a coleção
// id tem no pai.
func (s *Supervisor) count(id string) (conns, timers, pendingList int) {
	s.mu.Lock()
	c := s.collections[id]
	s.mu.Unlock()
	if c == nil {
		return 0, 0, 0
	}
	return c.loop.count()
}

// O cliente SSE do Resqui consome um contador servido por um mock com
// código: um comentário, cinco eventos a cada 100 ms e o fim do corpo; e
// nada sobra no pai.
func TestSSEEndToEndWithResquiClient(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("cont", "GET", "/eventos", fastCounter))
	col := &sseCollector{}
	startTime := time.Now()
	resp := httpclient.New().Run(context.Background(), httpclient.Spec{Method: "GET", URL: sv.url("http", "/eventos"), Stream: col,
		Headers: []shared.KeyValue{{Key: "Last-Event-ID", Value: "10", Enabled: true}}})
	if resp.Error != "" || resp.Status != 200 || !resp.Stream {
		t.Fatalf("resposta = %d %q stream=%v", resp.Status, resp.Error, resp.Stream)
	}
	if len(col.events) != 6 || col.events[0].Comment == nil || *col.events[0].Comment != "começando" {
		t.Fatalf("eventos = %+v", col.events)
	}
	for i, e := range col.events[1:] {
		var d struct{ N int }
		if e.Event != "tick" || e.ID != fmt.Sprint(11+i) || json.Unmarshal([]byte(e.Data), &d) != nil || d.N != 11+i {
			t.Fatalf("evento %d = %+v", i, e)
		}
	}
	total := time.Since(startTime)
	if total < 450*time.Millisecond || total > 3*time.Second {
		t.Errorf("cinco eventos a 100 ms levaram %v", total)
	}
	waitUntil(t, func() bool { n, tm, _ := s.count("c1"); return n == 0 && tm == 0 })
}

const chat = `function handle(req, ctx) {
  if (req.headers.upgrade !== 'websocket') return { status: 426, body: 'use WebSocket' };
  return ctx.websocket((ws) => {
    ws.data.nome = req.query.nome || 'anônimo';
    ws.send('bem-vindo, ' + ws.data.nome);
    ws.onMessage((msg) => {
      if (msg === 'sair') return ws.close(4000, 'tchau');
      if (typeof msg !== 'string') return ws.send(msg);
      for (const c of ctx.connections()) if (c.type === 'websocket') c.send(ws.data.nome + ': ' + msg);
    });
  }, { protocol: 'chat.v1' });
}`

func readWS(t *testing.T, c *websocket.Conn) (websocket.MessageType, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*callTimeout)
	defer cancel()
	kind, b, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("ler: %v", err)
	}
	return kind, string(b)
}

// discar abre um WebSocket de outra origem (o front em desenvolvimento).
func dialWS(t *testing.T, url string, protocols ...string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*callTimeout)
	defer cancel()
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: protocols,
		HTTPHeader: http.Header{"Origin": {"http://localhost:5173"}}})
	if err != nil {
		t.Fatalf("discar %s: %v", url, err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

// wsCloseInfo lê até o fechamento e devolve o código e o motivo.
func wsCloseInfo(t *testing.T, c *websocket.Conn) (websocket.StatusCode, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*callTimeout)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			var ce websocket.CloseError
			if asCloseError(err, &ce) {
				return ce.Code, ce.Reason
			}
			return websocket.CloseStatus(err), err.Error()
		}
	}
}

func asCloseError(err error, ce *websocket.CloseError) bool {
	for e := err; e != nil; {
		if c, ok := e.(websocket.CloseError); ok {
			*ce = c
			return true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}

// Eco, broadcast, binário e fechamento com código, com um cliente de outra
// origem e com o cliente de WebSocket do Resqui.
func TestWebSocketEndToEnd(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("chat", "GET", "/chat", chat))
	ana := dialWS(t, sv.url("ws", "/chat?nome=ana"), "chat.v1")
	if _, m := readWS(t, ana); m != "bem-vindo, ana" || ana.Subprotocol() != "chat.v1" {
		t.Fatalf("boas-vindas = %q, subprotocolo %q", m, ana.Subprotocol())
	}
	sock, handshake, err := httpclient.New().OpenSocket(context.Background(), httpclient.Spec{Method: "GET", URL: sv.url("ws", "/chat?nome=bia"),
		Headers: []shared.KeyValue{{Key: "Sec-WebSocket-Protocol", Value: "chat.v1", Enabled: true}}})
	if err != nil || handshake.Status != 101 {
		t.Fatalf("AbrirSocket: %v %+v", err, handshake)
	}
	defer sock.Shutdown()
	ctx := context.Background()
	if m, err := sock.Receive(ctx); err != nil || m.Data != "bem-vindo, bia" {
		t.Fatalf("boas-vindas do runner = %+v %v", m, err)
	}
	if err := ana.Write(ctx, websocket.MessageText, []byte("oi")); err != nil {
		t.Fatal(err)
	}
	if _, m := readWS(t, ana); m != "ana: oi" {
		t.Fatalf("broadcast em ana = %q", m)
	}
	if m, err := sock.Receive(ctx); err != nil || m.Data != "ana: oi" {
		t.Fatalf("broadcast no runner = %+v %v", m, err)
	}
	if err := ana.Write(ctx, websocket.MessageBinary, []byte{0, 1, 2, 0xff}); err != nil {
		t.Fatal(err)
	}
	if kind, m := readWS(t, ana); kind != websocket.MessageBinary || m != "\x00\x01\x02\xff" {
		t.Fatalf("eco binário = %v %q", kind, m)
	}
	if _, err := sock.Send(ctx, "sair"); err != nil {
		t.Fatal(err)
	}
	_, err = sock.Receive(ctx)
	if end := httpclient.EndOfSession(err); end.Code != 4000 || end.Reason != "tchau" {
		t.Fatalf("fim = %+v", end)
	}
	// Um GET comum no mock de WebSocket: o manipulador decide (426).
	r, err := http.Get(sv.url("http", "/chat"))
	if err != nil || r.StatusCode != 426 {
		t.Fatalf("GET comum = %v %v", r, err)
	}
	r.Body.Close()
	// ana sai: a conexão dela some do pai, com os temporizadores.
	_ = ana.Close(websocket.StatusNormalClosure, "")
	waitUntil(t, func() bool { n, tm, _ := s.count("c1"); return n == 0 && tm == 0 })
}

const clock = `function handle(req, ctx) {
  return ctx.websocket((ws) => { setInterval(() => ws.send('tic'), 50); });
}`

// Fim de época por caso: recarga 1012, morte 1011, Stop 1001, Reconfigure 1012, Close 1001.
func TestStreamEndOnReloadDeathStopAndClose(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("r", "GET", "/r", clock))
	ws := sv.url("ws", "/r")
	check := func(c *websocket.Conn, code websocket.StatusCode, reason, when string) {
		t.Helper()
		if gotCode, gotReason := wsCloseInfo(t, c); gotCode != code || gotReason != reason {
			t.Errorf("%s: %d %q, quer %d %q", when, gotCode, gotReason, code, reason)
		}
	}
	parentEmpty := func() bool { n, tm, p := s.count("c1"); return n == 0 && tm == 0 && p == 0 }

	a := dialWS(t, ws)
	readWS(t, a)
	sv.replace(sourceAt("r", "GET", "/r", clock+"\n// mudou"))
	// A recarga acontece no próximo pedido que lê o programa.
	b := dialWS(t, ws)
	check(a, 1012, "o código do mock mudou", "recarga")
	readWS(t, b)

	// Morte: o trabalhador é morto de fora; a bomba a percebe no próximo
	// tique, e não no próximo pedido.
	s.mu.Lock()
	p := s.collections["c1"].proc
	s.mu.Unlock()
	p.kill()
	check(b, 1011, "o mock parou: o trabalhador saiu", "morte")
	waitUntil(t, parentEmpty)

	d := dialWS(t, ws)
	readWS(t, d)
	s.Stop("c1")
	check(d, 1001, "o mock foi desligado", "desligar")
	waitUntil(t, parentEmpty)

	e := dialWS(t, ws)
	readWS(t, e)
	s.Reconfigure()
	check(e, 1012, "o código do mock mudou", "Reconfigure")

	f := dialWS(t, ws)
	readWS(t, f)
	s.Close()
	check(f, 1001, "o Resqui foi encerrado", "Close")
	if n := s.connections.Load(); n != 0 {
		t.Errorf("%d conexões contadas no Resqui", n)
	}
}

// Um handle async que espera um setTimeout responde depois dele, fora da
// vez: os outros pedidos da coleção não esperam.
func TestAsyncHandleEndToEnd(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s,
		sourceAt("lento", "GET", "/lento", `async function handle(req, ctx) {
  await new Promise((r) => setTimeout(r, 400));
  return { body: { ok: true } };
}`),
		sourceAt("rapido", "GET", "/rapido", `function handle() { return { body: 1 }; }`))
	var wg sync.WaitGroup
	var slow time.Duration
	wg.Go(func() {
		startTime := time.Now()
		r, err := http.Get(sv.url("http", "/lento"))
		if err != nil || r.StatusCode != 200 {
			t.Errorf("lento = %v %v", r, err)
			return
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		slow = time.Since(startTime)
		if string(b) != `{"ok":true}` {
			t.Errorf("corpo = %s", b)
		}
	})
	time.Sleep(150 * time.Millisecond)
	startTime := time.Now()
	r, err := http.Get(sv.url("http", "/rapido"))
	if err != nil || r.StatusCode != 200 {
		t.Fatalf("rápido = %v %v", r, err)
	}
	r.Body.Close()
	if d := time.Since(startTime); d > 200*time.Millisecond {
		t.Errorf("o pedido rápido esperou o lento: %v", d)
	}
	wg.Wait()
	if slow < 400*time.Millisecond || slow > 2*time.Second {
		t.Errorf("o lento levou %v", slow)
	}
	waitUntil(t, func() bool { _, tm, p := s.count("c1"); return tm == 0 && p == 0 })
}

// Contrapressão: um cliente que não lê não faz o pai guardar sem limite. A
// fila de saída enche e a conexão fecha com 1008; o mock sabe (onClose).
func TestSlowReaderCloses1008(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("jorro", "GET", "/j", `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    const bloco = 'x'.repeat(60000);
    setInterval(() => { for (let i = 0; i < 20; i++) ws.send(bloco); }, 10);
    ws.onClose((codigo) => { ctx.state.fim = codigo; });
  });
}`))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cli, _, err := websocket.Dial(ctx, sv.url("ws", "/j"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.CloseNow()
	// Não lê nada; espera o pai desistir.
	waitUntil(t, func() bool {
		state, _, _ := s.State(context.Background(), "c1")
		return strings.Contains(state, `"fim":1008`)
	})
	if n, tm, _ := s.count("c1"); n != 0 || tm != 0 {
		t.Errorf("sobrou no pai: %d conexões, %d temporizadores", n, tm)
	}
	if used := s.outbound.used; used != 0 {
		t.Logf("orçamento de saída ainda reservado: %d bytes (o servidor ainda escoa)", used)
	}
}

// Um callback em laço infinito fecha só a conexão dele, com 1011 e o motivo
// no idioma de quem conectou; o pedido comum seguinte responde.
func TestInfiniteCallbackClosesOnlyConnection(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s,
		sourceAt("preso", "GET", "/preso", `function handle(req, ctx) {
  return ctx.websocket((ws) => { ws.onMessage(() => { for (;;) {} }); });
}`),
		sourceAt("conta", "GET", "/conta", crud))
	c := dialWS(t, sv.url("ws", "/preso"))
	if err := c.Write(context.Background(), websocket.MessageText, []byte("x")); err != nil {
		t.Fatal(err)
	}
	startTime := time.Now()
	if code, reason := wsCloseInfo(t, c); code != 1011 || reason != "o código do mock passou de 1 s e foi interrompido" {
		t.Fatalf("fim = %d %q", code, reason)
	}
	if d := time.Since(startTime); d > 3*callTimeout {
		t.Errorf("levou %v", d)
	}
	r, err := http.Get(sv.url("http", "/conta"))
	if err != nil || r.StatusCode != 200 {
		t.Fatalf("pedido comum = %v %v", r, err)
	}
	r.Body.Close()
}

// Os tetos de conexões: a 33ª da coleção recebe 503 com Retry-After 5, e o
// mock sabe que a conexão não abriu.
func TestTooManyConnectionsReturn503(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("s", "GET", "/s", `function handle(req, ctx) {
  return ctx.sse((st) => { ctx.state.n = (ctx.state.n || 0) + 1; st.onClose(() => { ctx.state.fechadas = (ctx.state.fechadas || 0) + 1; }); });
}`))
	var bodies []io.Closer
	defer func() {
		for _, c := range bodies {
			c.Close()
		}
	}()
	for i := range maxConnectionsPerCollection {
		r, err := http.Get(sv.url("http", "/s"))
		if err != nil || r.StatusCode != 200 {
			t.Fatalf("conexão %d = %v %v", i+1, r, err)
		}
		bodies = append(bodies, r.Body)
	}
	r, err := http.Get(sv.url("http", "/s"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 503 || r.Header.Get("Retry-After") != "5" || !strings.Contains(string(body), "este mock já tem 32 conexões abertas") {
		t.Fatalf("33ª = %d %q %s", r.StatusCode, r.Header.Get("Retry-After"), body)
	}
	waitUntil(t, func() bool {
		state, _, _ := s.State(context.Background(), "c1")
		return state == `{"n":33,"fechadas":1}`
	})
	if n := s.connections.Load(); n != maxConnectionsPerCollection {
		t.Errorf("%d conexões contadas no Resqui", n)
	}
}

// A conferência das ações no pai: o que o prelúdio nunca produziria mata o
// trabalhador (conta como morte), e o pedido recebe o erro de um trabalhador
// que parou.
func TestTamperedActionsKillWorker(t *testing.T) {
	processOnly(t)
	for _, scenario := range []string{"acao-dono-zero", "acao-crlf", "acao-sem-tipo", "pendente-sem-armar",
		"acao-texto64-quebrado", "acao-texto-e-texto64", "acao-data64-nao-utf8", "body64-nao-utf8",
		"bytes-alem-da-resposta", "envios-alem-da-resposta", "acoes-alem-da-resposta"} {
		t.Run(scenario, func(t *testing.T) {
			s := newSupervisor(t, Config{Log: discard, Command: lyingCommand(scenario)})
			res := s.Handle(context.Background(), program("c1", source("m", "/", crud)), "m", getRequest("/"))
			if res.Error == nil || res.Error.Kind != dommock.MockErrorUnavailable || res.Stream != nil || res.Response != nil {
				t.Fatalf("Handle = %+v", res)
			}
			s.mu.Lock()
			c := s.collections["c1"]
			aliveList, deaths := len(s.aliveProcs), len(c.deaths)
			s.mu.Unlock()
			if aliveList != 0 || deaths != 1 {
				t.Errorf("vivos %d, mortes %d", aliveList, deaths)
			}
			if n, tm, p := s.count("c1"); n+tm+p != 0 {
				t.Errorf("sobrou no pai: %d, %d, %d", n, tm, p)
			}
			// No Testar, o mesmo.
			if r := s.Try(context.Background(), dommock.MockTryRequest{Code: crud, Path: "/", Request: getRequest("/")}); r.Error == nil ||
				r.Error.Kind != dommock.MockErrorUnavailable {
				t.Errorf("Try = %+v", r)
			}
		})
	}
}

// lyingCommand sobe o trabalhador adulterado do cenário (main_test.go).
func lyingCommand(scenario string) func() *exec.Cmd {
	return func() *exec.Cmd { return exec.Command(os.Args[0], "mentiroso", scenario) }
}

// lerSSE lê os eventos de um corpo text/event-stream, um bloco por evento.
type sseReader struct {
	t *testing.T
	r *bufio.Reader
}

func (l *sseReader) next() string {
	l.t.Helper()
	var block strings.Builder
	for {
		line, err := l.r.ReadString('\n')
		if err != nil {
			l.t.Fatalf("ler o SSE: %v (até aqui %q)", err, block.String())
		}
		if line == "\n" {
			return block.String()
		}
		block.WriteString(line)
	}
}

func openSSE(t *testing.T, url string) *sseReader {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Accept", "text/event-stream")
	r, err := http.DefaultClient.Do(req)
	if err != nil || r.StatusCode != 200 {
		t.Fatalf("SSE %s = %v %v", url, r, err)
	}
	t.Cleanup(func() { r.Body.Close() })
	return &sseReader{t: t, r: bufio.NewReader(r.Body)}
}

// Exemplos de fluxos ponta a ponta (eco, chat com salas, broadcast POST->SSE e job com prazo).
func TestContractExamplesEndToEnd(t *testing.T) {
	t.Run("3 eco", func(t *testing.T) {
		s := newSupervisor(t, Config{})
		sv := newStreamServer(t, s, sourceAt("eco", "GET", "/eco", example3))
		c := dialWS(t, sv.url("ws", "/eco"))
		ctx := context.Background()
		if _, m := readWS(t, c); m != "conectado" {
			t.Fatalf("abertura = %q", m)
		}
		_ = c.Write(ctx, websocket.MessageText, []byte("oi"))
		if kind, m := readWS(t, c); kind != websocket.MessageText || m != "oi" {
			t.Fatalf("eco = %v %q", kind, m)
		}
		_ = c.Write(ctx, websocket.MessageBinary, []byte{9, 8, 7})
		if kind, m := readWS(t, c); kind != websocket.MessageBinary || m != "\x09\x08\x07" {
			t.Fatalf("eco binário = %v %q", kind, m)
		}
		r, err := http.Get(sv.url("http", "/eco"))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != 200 || string(b) != `{"info":"conecte por WebSocket"}` {
			t.Fatalf("GET comum = %d %s", r.StatusCode, b)
		}
	})
	t.Run("4 chat com salas", func(t *testing.T) {
		s := newSupervisor(t, Config{})
		sv := newStreamServer(t, s, sourceAt("salas", "GET", "/salas/{{sala}}", example4))
		ana := dialWS(t, sv.url("ws", "/salas/a?nome=ana"), "chat.v1")
		if _, m := readWS(t, ana); m != `{"tipo":"entrou","nome":"ana"}` || ana.Subprotocol() != "chat.v1" {
			t.Fatalf("ana entrou = %q (%q)", m, ana.Subprotocol())
		}
		bia := dialWS(t, sv.url("ws", "/salas/a?nome=bia"), "chat.v1")
		readWS(t, bia)
		if _, m := readWS(t, ana); m != `{"tipo":"entrou","nome":"bia"}` {
			t.Fatalf("ana viu bia entrar = %q", m)
		}
		caio := dialWS(t, sv.url("ws", "/salas/b?nome=caio"), "chat.v1")
		readWS(t, caio)
		_ = ana.Write(context.Background(), websocket.MessageText, []byte("oi"))
		for _, c := range []*websocket.Conn{ana, bia} {
			if _, m := readWS(t, c); m != `{"tipo":"msg","de":"ana","texto":"oi"}` {
				t.Fatalf("mensagem na sala = %q", m)
			}
		}
		_ = ana.Write(context.Background(), websocket.MessageText, []byte("/sair"))
		if code, reason := wsCloseInfo(t, ana); code != 4000 || reason != "até logo" {
			t.Fatalf("ana saiu = %d %q", code, reason)
		}
		if _, m := readWS(t, bia); m != `{"tipo":"saiu","nome":"ana"}` {
			t.Fatalf("bia viu ana sair = %q", m)
		}
		// caio, na outra sala, não recebeu nada.
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		if _, m, err := caio.Read(ctx); err == nil {
			t.Fatalf("caio recebeu %q", m)
		}
	})
	t.Run("5 POST avisa o SSE de outro mock", func(t *testing.T) {
		s := newSupervisor(t, Config{})
		sv := newStreamServer(t, s,
			sourceAt("ouvir", "GET", "/notificacoes", `function handle(req, ctx) { return ctx.sse((s) => s.comment('pronto')); }`),
			sourceAt("avisar", "POST", "/notificacoes", example5))
		sse := openSSE(t, sv.url("http", "/notificacoes"))
		if b := sse.next(); b != ": pronto\n" {
			t.Fatalf("abertura = %q", b)
		}
		r, err := http.Post(sv.url("http", "/notificacoes"), "application/json", strings.NewReader(`{"pedido":42}`))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != 202 || string(b) != `{"ok":true}` {
			t.Fatalf("POST = %d %s", r.StatusCode, b)
		}
		if b := sse.next(); b != "event: notificacao\ndata: {\"pedido\":42}\n" {
			t.Fatalf("aviso = %q", b)
		}
	})
	t.Run("6 processamento com prazo no estado", func(t *testing.T) {
		s := newSupervisor(t, Config{})
		sv := newStreamServer(t, s, sourceAt("criar", "POST", "/jobs", example6), sourceAt("ver", "GET", "/jobs/{{id}}", example6))
		startTime := time.Now()
		r, err := http.Post(sv.url("http", "/jobs"), "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		var job struct{ ID string }
		_ = json.NewDecoder(r.Body).Decode(&job)
		r.Body.Close()
		if r.StatusCode != 202 || job.ID == "" || time.Since(startTime) < 300*time.Millisecond {
			t.Fatalf("POST = %d %+v em %v", r.StatusCode, job, time.Since(startTime))
		}
		status := func(id string) string {
			t.Helper()
			r, err := http.Get(sv.url("http", "/jobs/"+id))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(r.Body)
			r.Body.Close()
			return fmt.Sprintf("%d %s", r.StatusCode, b)
		}
		if got := status(job.ID); got != fmt.Sprintf(`200 {"id":"%s","status":"processando"}`, job.ID) {
			t.Fatalf("GET = %s", got)
		}
		if n, tm, p := s.count("c1"); n+tm+p != 0 {
			t.Errorf("sobrou no pai: %d, %d, %d", n, tm, p)
		}
		// O prazo vencido, pelo estado inicial: sem esperar os 5 s.
		sv.seed(`{"jobs":{"x":{"prontoEm":0}}}`)
		if got := status("x"); got != `200 {"id":"x","status":"pronto"}` {
			t.Fatalf("GET depois do prazo = %s", got)
		}
		if got := status("nada"); !strings.HasPrefix(got, "404") {
			t.Fatalf("GET sem job = %s", got)
		}
	})
}

// exemplo4: chat com salas por parâmetro de rota e subprotocolo.
const example4 = `function handle(req, ctx) {
  const sala = req.params.sala;
  const daSala = () => ctx.connections().filter((c) => c.type === 'websocket' && c.data.sala === sala);
  return ctx.websocket((ws) => {
    ws.data.sala = sala;
    ws.data.nome = req.query.nome || 'anônimo';
    for (const c of daSala()) c.send({ tipo: 'entrou', nome: ws.data.nome });
    ws.onMessage((texto) => {
      if (texto === '/sair') return ws.close(4000, 'até logo');
      for (const c of daSala()) c.send({ tipo: 'msg', de: ws.data.nome, texto });
    });
    ws.onClose(() => { for (const c of daSala()) c.send({ tipo: 'saiu', nome: ws.data.nome }); });
  }, { protocol: 'chat.v1' });
}`

// exemplo5 é o exemplo 5: um POST comum que avisa quem ouve o SSE de outro
// mock da coleção.
const example5 = `function handle(req, ctx) {
  for (const c of ctx.connections()) {
    if (c.type === 'sse') c.send({ event: 'notificacao', data: req.body });
  }
  return { status: 202, body: { ok: true } };
}`

// Cem conexões SSE com um evento a cada 100 ms, em quatro coleções: a
// latência de um evento (do callback ao cliente), a CPU dos trabalhadores e
// o pedido comum na mesma coleção. E os tetos: 32 por coleção e 128 no
// Resqui todo.
func TestHundredConnections(t *testing.T) {
	if testing.Short() {
		t.Skip("mede por alguns segundos")
	}
	s := newSupervisor(t, Config{})
	const tick = `function handle(req, ctx) {
  if (req.method === 'POST') return { body: 1 };
  return ctx.sse((s) => { setInterval(() => s.send(String(Date.now())), 100); });
}`
	var servers []*streamServer
	for i := range 4 {
		servers = append(servers, newCollectionServer(t, s, fmt.Sprint("c", i+1),
			sourceAt("t", "GET", "/t", tick), sourceAt("p", "POST", "/t", tick)))
	}
	var (
		mu          sync.Mutex
		latencies   []time.Duration
		events      int
		ctx, stopFn = context.WithCancel(context.Background())
		wg          sync.WaitGroup
	)
	defer stopFn()
	for i := range 100 {
		sv := servers[i%4]
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, sv.url("http", "/t"), nil)
		r, err := http.DefaultClient.Do(req)
		if err != nil || r.StatusCode != 200 {
			t.Fatalf("conexão %d = %v %v", i, r, err)
		}
		wg.Go(func() {
			defer r.Body.Close()
			sc := bufio.NewScanner(r.Body)
			for sc.Scan() {
				data, ok := strings.CutPrefix(sc.Text(), "data: ")
				if !ok {
					continue
				}
				sentAt, _ := strconv.ParseInt(data, 10, 64)
				l := time.Since(time.UnixMilli(sentAt))
				mu.Lock()
				latencies, events = append(latencies, l), events+1
				mu.Unlock()
			}
		})
	}
	cpuBefore := collectionsCPU(t, s, 4)
	startTime := time.Now()
	var regular []time.Duration
	for time.Since(startTime) < 3*time.Second {
		i := time.Now()
		r, err := http.Post(servers[0].url("http", "/t"), "text/plain", nil)
		if err != nil || r.StatusCode != 200 {
			t.Fatalf("pedido comum = %v %v", r, err)
		}
		_, _ = io.Copy(io.Discard, r.Body)
		r.Body.Close()
		regular = append(regular, time.Since(i))
		time.Sleep(20 * time.Millisecond)
	}
	duration := time.Since(startTime)
	cpuAfter := collectionsCPU(t, s, 4)
	stopFn()
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if events < 100*20 {
		t.Errorf("%d eventos de 100 conexões a 100 ms em %v", events, duration)
	}
	cpu := ""
	if cpuBefore >= 0 && cpuAfter >= 0 {
		cpu = fmt.Sprintf("; CPU dos 4 trabalhadores %.0f%% de um núcleo", 100*float64(cpuAfter-cpuBefore)/float64(duration))
	}
	t.Logf("100 conexões SSE a 100 ms por %v: %d eventos; evento do callback ao cliente p50=%v p99=%v (resolução de 1 ms do Date.now); "+
		"pedido comum na mesma coleção p50=%v p99=%v%s", duration.Round(time.Millisecond), events,
		percentile(latencies, .5), percentile(latencies, .99), percentile(regular, .5), percentile(regular, .99), cpu)

	// Os tetos: 4 × 32 = 128 conexões abertas; a 129ª, numa quinta coleção,
	// recebe o 503 do Resqui todo.
	idle := `function handle(req, ctx) { return ctx.sse(() => {}); }`
	var bodies []io.Closer
	defer func() {
		for _, c := range bodies {
			c.Close()
		}
	}()
	waitUntil(t, func() bool { return s.connections.Load() == 0 })
	for i := range 4 {
		servers[i].replace(sourceAt("t", "GET", "/t", idle))
		for range maxConnectionsPerCollection {
			r, err := http.Get(servers[i].url("http", "/t"))
			if err != nil || r.StatusCode != 200 {
				t.Fatalf("conexão = %v %v", r, err)
			}
			bodies = append(bodies, r.Body)
		}
	}
	fifth := newCollectionServer(t, s, "c5", sourceAt("t", "GET", "/t", idle))
	r, err := http.Get(fifth.url("http", "/t"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 503 || !strings.Contains(string(b), "o Resqui já tem 128 conexões de mock abertas") {
		t.Fatalf("129ª = %d %s", r.StatusCode, b)
	}
}

// collectionsCPU soma a CPU dos trabalhadores c1…cn, ou -1 se indisponível.
func collectionsCPU(t *testing.T, s *Supervisor, n int) time.Duration {
	t.Helper()
	var total time.Duration
	for i := range n {
		cpu, pid := workerCPU(t, s, fmt.Sprint("c", i+1))
		if pid == 0 {
			return -1
		}
		total += cpu
	}
	return total
}

// percentil é o valor no percentil p de d.
func percentile(d []time.Duration, p float64) time.Duration {
	if len(d) == 0 {
		return 0
	}
	s := slices.Clone(d)
	slices.Sort(s)
	return s[min(len(s)-1, int(float64(len(s))*p))]
}

// O lote de eventos tem até 64 eventos E até maxBatchBytes de dados (o
// primeiro sempre vai): 64 mensagens de 1 MiB em base64 dariam ~85 MiB numa
// linha, e o trabalhador só aceita linhas de 16 MiB. Com 1 MiB, uma mensagem
// cheia vai sozinha, ou com os eventos sem dados que vêm atrás dela.
func TestBatchRespectsLimits(t *testing.T) {
	s := New(Config{Log: discard})
	l := newLoop(s, &collection{id: "c1", turn: make(chan struct{}, 1)})
	item := func(ev parentEvent) queueItem { return queueItem{ev: ev, lineBytes: eventSize(ev)} }
	mega := strings.Repeat("x", maxStreamMessage)
	for range 20 {
		l.queue = append(l.queue, item(parentEvent{E: eventMsg, Con: 1, Message: &mega}))
	}
	for range 100 {
		l.queue = append(l.queue, item(parentEvent{E: eventTimer, Tid: 1}))
	}
	var sizes []string
	for {
		batch, _, ok := l.dequeue()
		if !ok {
			break
		}
		bytes := 0
		for _, ev := range batch {
			if ev.Message != nil {
				bytes += len(*ev.Message)
			}
		}
		if len(batch) > maxBatchEvents || bytes > maxBatchBytes {
			t.Fatalf("lote de %d eventos e %d bytes", len(batch), bytes)
		}
		sizes = append(sizes, fmt.Sprint(len(batch)))
	}
	if want := strings.Repeat("1 ", 19) + "64 37"; strings.Join(sizes, " ") != want {
		t.Errorf("lotes = %v", sizes)
	}
	// Uma mensagem maior que o teto do lote ainda vai, sozinha.
	large := strings.Repeat("y", maxBatchBytes+1)
	l.queue = append(l.queue, item(parentEvent{E: eventMsg, Con: 1, Message: &large}),
		item(parentEvent{E: eventTimer, Tid: 2}))
	if batch, _, _ := l.dequeue(); len(batch) != 1 {
		t.Errorf("o primeiro não foi sozinho: %d", len(batch))
	}
	send, kept := splitBatch([]parentEvent{{E: eventMsg, Message: &mega}, {E: eventMsg, Bin: strings.Repeat("A", 8<<20)}, {E: eventTimer}})
	if len(send) != 1 || len(kept) != 2 {
		t.Errorf("cortarLote = %d + %d", len(send), len(kept))
	}
}

// O que o prelúdio nunca produziria é recusado — e quem manda morre (ver
// TestTamperedActionsKillWorker); o que pode ser corrida passa, e
// aplicar o descarta.
func TestValidateActions(t *testing.T) {
	allocated := func(con uint64) bool { return con > 0 && con <= 5 }
	s := func(v string) *string { return &v }
	n := func(v int) *int { return &v }
	mega := strings.Repeat("x", maxStreamMessage)
	repeat := func(a action, k int) []action {
		out := make([]action, k)
		for i := range out {
			out[i] = a
		}
		return out
	}
	cases := []struct {
		name    string
		actions []action
		ok      bool
	}{
		{"vazio", nil, true},
		{"evento", []action{{A: actionEvent, Con: 1, Event: "e", IDSSE: s("1"), Data: s("d"), Retry: n(100)}}, true},
		{"evento para quem já fechou", []action{{A: actionEvent, Con: 4, Data: s("d")}}, true},
		{"tipo desconhecido", []action{{A: "executar", Con: 1}}, false},
		{"sem tipo", []action{{Con: 1, Message: s("x")}}, false},
		{"evento com CR", []action{{A: actionEvent, Con: 1, Event: "a\rb"}}, false},
		{"id com LF", []action{{A: actionEvent, Con: 1, IDSSE: s("a\nb")}}, false},
		{"id com NUL", []action{{A: actionEvent, Con: 1, IDSSE: s("a\x00b")}}, false},
		{"event grande", []action{{A: actionEvent, Con: 1, Event: strings.Repeat("e", 257)}}, false},
		{"retry 99", []action{{A: actionEvent, Con: 1, Retry: n(99)}}, false},
		{"retry de uma hora e um ms", []action{{A: actionEvent, Con: 1, Retry: n(3600001)}}, false},
		{"data de 1 MiB", []action{{A: actionEvent, Con: 1, Data: &mega}}, true},
		{"data de 1 MiB e 1 byte", []action{{A: actionEvent, Con: 1, Data: s(mega + "x")}}, false},
		{"comentário com quebra", []action{{A: actionComment, Con: 1, Message: s("a\nb")}}, false},
		{"comentário de 4 KiB e 1 byte", []action{{A: actionComment, Con: 1, Message: s(strings.Repeat("c", 4097))}}, false},
		{"base64 inválido", []action{{A: actionSend, Con: 1, Bin: "@@@"}}, false},
		{"binário grande", []action{{A: actionSend, Con: 1, Bin: strings.Repeat("A", 4*(maxStreamMessage/3+2))}}, false},
		{"enviar com os dois", []action{{A: actionSend, Con: 1, Message: s("x"), Bin: "AA=="}}, false},
		{"enviar sem nada", []action{{A: actionSend, Con: 1}}, false},
		{"enviar sem conexão", []action{{A: actionSend, Message: s("x")}}, false},
		{"fechar 1005", []action{{A: actionClose, Con: 1, Code: 1005}}, false},
		{"fechar 0", []action{{A: actionClose, Con: 1}}, true},
		{"armar sem dono", []action{{A: actionArm, Tid: 1, Ms: 10, Dono: 0}}, false},
		{"armar de dono que o pai nunca deu", []action{{A: actionArm, Tid: 1, Ms: 10, Dono: 6}}, false},
		{"armar de dono que já fechou", []action{{A: actionArm, Tid: 1, Ms: 10, Dono: 3}}, true},
		{"armar abaixo do mínimo", []action{{A: actionArm, Tid: 1, Ms: 3, Dono: 1}}, false},
		{"intervalo abaixo do mínimo", []action{{A: actionArm, Tid: 1, Ms: 9, Rep: true, Dono: 1}}, false},
		{"armar sem tid", []action{{A: actionArm, Ms: 10, Dono: 1}}, false},
		{"responder sem nada", []action{{A: actionRespond, Con: 1}}, false},
		// Os tetos de uma resposta são o limiar do lote mais uma chamada
		// cheia: o trabalhador honesto corta o lote antes do callback que
		// passaria do limiar, e cada callback tem os tetos de uma chamada.
		{"257 envios a uma conexão (limiar e um callback)", repeat(action{A: actionSend, Con: 1, Message: s("x")}, 257), true},
		{"envios a uma conexão no teto da resposta", repeat(action{A: actionSend, Con: 1, Message: s("x")}, maxParentSendsPerConnection), true},
		{"envios a uma conexão além do teto da resposta", repeat(action{A: actionSend, Con: 1, Message: s("x")}, maxParentSendsPerConnection+1), false},
		{"4 MiB e 1 byte numa resposta", append(repeat(action{A: actionSend, Con: 1, Message: &mega}, 4),
			action{A: actionSend, Con: 2, Message: s("x")}), true},
		{"bytes no teto da resposta", append(repeat(action{A: actionSend, Con: 1, Message: &mega}, 4),
			action{A: actionSend, Con: 2, Message: s(strings.Repeat("y", maxParentBytes-4*maxStreamMessage))}), true},
		{"bytes além do teto da resposta", append(repeat(action{A: actionSend, Con: 1, Message: &mega}, 4),
			action{A: actionSend, Con: 2, Message: s(strings.Repeat("y", maxParentBytes-4*maxStreamMessage+1))}), false},
		{"ações no teto da resposta", repeat(action{A: actionDisarm, Tid: 1}, maxParentActions), true},
		{"ações demais", repeat(action{A: actionDisarm, Tid: 1}, maxParentActions+1), false},
	}
	for _, c := range cases {
		if _, err := validateActions(c.actions, allocated); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// O orçamento do Resqui todo: tentar recusa o que não cabe (a fila de
// saída), pegar espera a devolução (a entrada, que segura o socket).
func TestConnectionBudget(t *testing.T) {
	o := budget{limit: 10}
	if !o.tryAcquire(8) || o.tryAcquire(3) || !o.tryAcquire(2) {
		t.Fatal("tentar não respeitou o teto")
	}
	gotLock := make(chan error, 1)
	go func() { gotLock <- o.acquire(context.Background(), 5, nil) }()
	select {
	case <-gotLock:
		t.Fatal("pegar não esperou")
	case <-time.After(50 * time.Millisecond):
	}
	o.release(8)
	if err := <-gotLock; err != nil || o.used != 7 {
		t.Fatalf("pegar = %v, usado %d", err, o.used)
	}
	closedCh := make(chan struct{})
	close(closedCh)
	if err := o.acquire(context.Background(), 5, closedCh); err != errConnectionClosed {
		t.Fatalf("pegar com a conexão fechada = %v", err)
	}
	// O primeiro sempre cabe, mesmo maior que o teto.
	emptyStr := budget{limit: 1}
	if !emptyStr.tryAcquire(5) {
		t.Fatal("o primeiro não coube")
	}
}

// Os eventos que não couberam no prazo de um lote voltam à FRENTE da fila e
// rodam no lote seguinte: sem isso, a mensagem do terceiro cliente se
// perderia. Um pedido que segura a vez faz as três mensagens caírem no mesmo
// lote; a primeira gasta 600 ms, a segunda começa antes de o prazo do lote
// passar e roda com o prazo inteiro dela (antes, recebia só os 400 ms que
// sobravam, era interrompida e a conexão dela fechava com 1011), e a
// terceira, que começaria depois do prazo do lote, fica para o próximo.
func TestDeferredEventsReturnToFrontOfQueue(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s,
		sourceAt("ws", "GET", "/ws", `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onMessage((ms) => { const t0 = Date.now(); while (Date.now() - t0 < Number(ms)) {} ws.send('feito ' + ms); });
  });
}`),
		sourceAt("segura", "POST", "/segura", `function handle() { const t0 = Date.now(); while (Date.now() - t0 < 500) {} return {}; }`))
	a, b, c := dialWS(t, sv.url("ws", "/ws")), dialWS(t, sv.url("ws", "/ws")), dialWS(t, sv.url("ws", "/ws"))
	held := make(chan struct{})
	go func() {
		defer close(held)
		r, err := http.Post(sv.url("http", "/segura"), "text/plain", nil)
		if err == nil {
			r.Body.Close()
		}
	}()
	time.Sleep(100 * time.Millisecond)
	ctx := context.Background()
	for _, pair := range []struct {
		c  *websocket.Conn
		ms string
	}{{a, "600"}, {b, "600"}, {c, "0"}} {
		if err := pair.c.Write(ctx, websocket.MessageText, []byte(pair.ms)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	<-held
	if _, m := readWS(t, a); m != "feito 600" {
		t.Fatalf("a = %q", m)
	}
	if _, m := readWS(t, b); m != "feito 600" {
		t.Fatalf("b = %q", m)
	}
	if _, m := readWS(t, c); m != "feito 0" {
		t.Fatalf("c, o adiado = %q", m)
	}
	if n := s.deathsOf("c1"); n != 0 {
		t.Errorf("o trabalhador morreu %d vez(es)", n)
	}
}

// Os handles async pendentes de uma coleção têm teto: o 33º recebe 503, e o
// trabalhador esquece a promessa dele.
func TestTooManyPendingReturn503(t *testing.T) {
	s := newSupervisor(t, Config{})
	prog := program("c1", source("m", "/", `async function handle() { await new Promise((r) => setTimeout(r, 1500)); return { body: 'ok' }; }`))
	ctx := context.Background()
	var wg sync.WaitGroup
	responses := make(chan string, maxPending)
	for range maxPending {
		wg.Go(func() {
			r := s.Handle(ctx, prog, "m", getRequest("/"))
			if r.Error != nil {
				responses <- r.Error.Message
				return
			}
			responses <- r.Response.Body
		})
		waitUntil(t, func() bool { _, _, p := s.count("c1"); return p > 0 })
		time.Sleep(5 * time.Millisecond)
	}
	waitUntil(t, func() bool { _, _, p := s.count("c1"); return p == maxPending })
	r := s.Handle(ctx, prog, "m", getRequest("/"))
	if r.Error == nil || r.Error.Kind != dommock.MockErrorUnavailable || !strings.Contains(r.Error.Message, "32 pedidos esperando um temporizador") {
		t.Fatalf("33º = %+v", r)
	}
	wg.Wait()
	close(responses)
	for response := range responses {
		if response != "ok" {
			t.Errorf("pendente = %q", response)
		}
	}
	if n, tm, p := s.count("c1"); n+tm+p != 0 {
		t.Errorf("sobrou no pai: %d, %d, %d", n, tm, p)
	}
}

// jsonStringSize bate byte a byte com encoding/json (ou >= em UTF-8 inválido).
func TestJSONStringSizeMatchesEncodingJSON(t *testing.T) {
	cases := []string{"", "abc", "\x01", "\"\\", "\b\f\n\r\t", "<>&", "\x7f", "ação", "😀", "\u2028\u2029",
		"\xff\xfe", "a\xc3", "\xed\xa0\x80", strings.Repeat("\x00\"", 10)}
	for b := range 256 {
		cases = append(cases, string([]byte{byte(b)}), string([]byte{'x', byte(b), byte(255 - b)}))
	}
	for _, c := range cases {
		line, err := jsonLine(c)
		if err != nil {
			t.Fatal(err)
		}
		want := len(line) - len(`""`+"\n")
		if n := jsonStringSize(c); n < want || (utf8.ValidString(c) && n != want) {
			t.Errorf("tamanhoNaLinha(%q) = %d, o JSON escreve %d", c, n, want)
		}
	}
}

// stoppedCollection é uma coleção cuja vez ninguém tem: a bomba do laço espera
// por ela para sempre, e o que entra na fila fica lá para o teste olhar.
func stoppedCollection(s *Supervisor, id string) *collection {
	c := &collection{id: id, turn: make(chan struct{}, 1)}
	c.loop = newLoop(s, c)
	return c
}

// O teto do lote conta os dados já codificados na linha (texto JSON ou base64).
func TestBatchWithEscapesFitsWorkerLine(t *testing.T) {
	s := New(Config{Log: discard})
	l := stoppedCollection(s, "c1").loop
	defer l.shutdown(1001, reasonDisabled)
	cx, reject := l.open(l.nextConnID(), &streamOutput{Kind: mockserver.StreamWebSocket}, i18n.PtBR)
	if reject != opened {
		t.Fatal("não abriu")
	}
	for _, b := range []byte{0x01, '"'} {
		msg := bytes.Repeat([]byte{b}, maxStreamMessage)
		for range maxPendingInbound {
			if err := cx.Receive(context.Background(), msg, false); err != nil {
				t.Fatal(err)
			}
		}
		batches := 0
		for {
			batch, _, ok := l.dequeue()
			if !ok {
				break
			}
			batches++
			line, err := jsonLine(parentMessage{T: msgEvents, ID: 1, Eventos: batch})
			if err != nil || len(line) > maxParentLine {
				t.Fatalf("%q: lote de %d eventos com %d MiB na linha (o trabalhador lê até %d MiB)", b, len(batch), len(line)>>20, maxParentLine>>20)
			}
			send, _ := splitBatch(batch)
			if len(send) != len(batch) {
				t.Errorf("%q: o Testar cortaria o lote de outro jeito (%d de %d)", b, len(send), len(batch))
			}
		}
		if batches < 2 {
			t.Errorf("%q: %d lote(s)", b, batches)
		}
	}
	if s.inbound.inUse() != 0 {
		t.Errorf("%d bytes ficaram reservados na entrada", s.inbound.inUse())
	}
}

// inUse é o que o orçamento tem reservado, lido sob a trava.
func (o *budget) inUse() int64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.used
}

// deathsOf é quantas mortes a coleção id tem na janela do disjuntor.
func (s *Supervisor) deathsOf(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.collections[id]; c != nil {
		return len(c.deaths)
	}
	return 0
}

// Rajada de 1 MiB de controles não pode derrubar o trabalhador nem outra conexão.
func TestControlCharsClientDoesNotCrashCollection(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("surdo", "GET", "/surdo", `function handle(req, ctx) {
  return ctx.websocket((ws) => { ws.onMessage(() => {}); });
}`), sourceAt("r", "GET", "/r", clock))
	witness := dialWS(t, sv.url("ws", "/r"))
	if _, m := readWS(t, witness); m != "tic" {
		t.Fatalf("testemunha = %q", m)
	}
	client := dialWS(t, sv.url("ws", "/surdo"))
	msg := bytes.Repeat([]byte{1}, maxStreamMessage)
	for range 12 {
		if err := client.Write(context.Background(), websocket.MessageText, msg); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, func() bool { return s.inbound.inUse() == 0 })
	for range 3 {
		if _, m := readWS(t, witness); m != "tic" {
			t.Fatalf("testemunha = %q", m)
		}
	}
	if n := s.deathsOf("c1"); n != 0 {
		t.Errorf("o trabalhador morreu %d vez(es)", n)
	}
}

// broadcastAndClose manda cada mensagem a todas as conexões e fecha quem a
// mandou: as ações da conversa são os envios e o fechar.
const broadcastAndClose = `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onMessage((m) => {
      for (const c of ctx.connections()) c.send(m);
      ws.close(4001, 'feito');
    });
  });
}`

// Broadcast de 900 KiB de controles vai em base64 sem perder o fechar.
func TestBroadcastWithControlsPreservesActions(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("b", "GET", "/b", broadcastAndClose))
	a := dialWS(t, sv.url("ws", "/b"))
	b := dialWS(t, sv.url("ws", "/b"))
	for _, c := range []*websocket.Conn{a, b} {
		c.SetReadLimit(2 << 20)
	}
	waitUntil(t, func() bool { n, _, _ := s.count("c1"); return n == 2 })
	msg := strings.Repeat("\x01", 900<<10)
	if err := a.Write(context.Background(), websocket.MessageText, []byte(msg)); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*websocket.Conn{"a": a, "b": b} {
		if _, m := readWS(t, c); m != msg {
			t.Errorf("%s recebeu %d bytes, diferentes do que foi mandado", name, len(m))
		}
	}
	if code, reason := wsCloseInfo(t, a); code != 4001 || reason != "feito" {
		t.Fatalf("a fechou com %d %q", code, reason)
	}
	waitUntil(t, func() bool { n, _, _ := s.count("c1"); return n == 1 })
	if n := s.deathsOf("c1"); n != 0 {
		t.Errorf("o trabalhador morreu %d vez(es)", n)
	}
}

// O teto da conversa é em bytes UTF-8 (maxActionBytes): 900 KiB para cinco
// conexões são 4,4 MiB e passam dele. O código recebe o RangeError — com a
// mensagem simples, sem falar de escapes — e só a conexão dele fecha (1011);
// as outras continuam, e o mock continua respondendo a elas.
func TestBroadcastOverLimitClosesOnlySender(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("b", "GET", "/b", broadcastAndClose))
	var cs []*websocket.Conn
	for range 5 {
		c := dialWS(t, sv.url("ws", "/b"))
		c.SetReadLimit(2 << 20)
		cs = append(cs, c)
	}
	waitUntil(t, func() bool { n, _, _ := s.count("c1"); return n == 5 })
	if err := cs[0].Write(context.Background(), websocket.MessageText, bytes.Repeat([]byte{'x'}, 900<<10)); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("RangeError: too much data sent in one call (max %d bytes)", maxActionBytes)
	if code, reason := wsCloseInfo(t, cs[0]); code != websocket.StatusInternalError || !strings.Contains(reason, want) {
		t.Fatalf("quem mandou fechou com %d %q", code, reason)
	}
	waitUntil(t, func() bool { n, _, _ := s.count("c1"); return n == 4 })
	if n := s.deathsOf("c1"); n != 0 {
		t.Errorf("o trabalhador morreu %d vez(es)", n)
	}
	// b continua de pé, e o mock continua respondendo a ela. Antes do "oi",
	// pode chegar o envio que coube antes do RangeError, se b estava entre as
	// quatro primeiras da lista.
	b := cs[1]
	if err := b.Write(context.Background(), websocket.MessageText, []byte("oi")); err != nil {
		t.Fatal(err)
	}
	m := ""
	for range 2 {
		if _, m = readWS(t, b); m != strings.Repeat("x", 900<<10) {
			break
		}
	}
	if m != "oi" {
		t.Errorf("b recebeu %d bytes, e não o \"oi\"", len(m))
	}
}

// Stop/Reconfigure entre Handle e registro não cria fluxo zumbi.
func TestStreamDoesNotOpenOnStoppedLoop(t *testing.T) {
	s := New(Config{Log: discard})
	l := stoppedCollection(s, "c1").loop
	con := l.nextConnID()
	l.shutdown(1012, reasonChanged)
	if cx, reject := l.open(con, &streamOutput{Kind: mockserver.StreamWebSocket}, i18n.PtBR); cx != nil || reject != loopStopped {
		t.Fatalf("abrir num laço parado = %v, %d", cx != nil, reject)
	}
	if ch, reject := l.waitSlot(l.nextConnID()); ch != nil || reject != loopStopped {
		t.Fatalf("esperar num laço parado = %v, %d", ch != nil, reject)
	}
	if n := s.connections.Load(); n != 0 {
		t.Errorf("%d conexões contadas no Resqui", n)
	}
	if m := l.stopReason()(i18n.PtBR); m != "o código do mock mudou" {
		t.Errorf("motivo = %q", m)
	}
}

// Conexão encerrada remove suas mensagens pendentes e devolve o orçamento.
func TestClosingConnectionReleasesQueueReservation(t *testing.T) {
	s := New(Config{Log: discard})
	l := stoppedCollection(s, "c1").loop
	defer l.shutdown(1001, reasonDisabled)
	cx, _ := l.open(l.nextConnID(), &streamOutput{Kind: mockserver.StreamWebSocket}, i18n.PtBR)
	other, _ := l.open(l.nextConnID(), &streamOutput{Kind: mockserver.StreamWebSocket}, i18n.PtBR)
	mega := bytes.Repeat([]byte("a"), 1<<20)
	for range 4 {
		if err := cx.Receive(context.Background(), mega, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := other.Receive(context.Background(), []byte("b"), false); err != nil {
		t.Fatal(err)
	}
	cx.Shutdown(1000, "")
	if s.inbound.inUse() != 1 || len(cx.inbound) != 0 {
		t.Fatalf("depois do Encerrar: %d bytes reservados, %d vagas ocupadas", s.inbound.inUse(), len(cx.inbound))
	}
	l.mu.Lock()
	var kinds []string
	for _, it := range l.queue {
		kinds = append(kinds, fmt.Sprintf("%s:%d", it.ev.E, it.ev.Con))
	}
	l.mu.Unlock()
	if strings.Join(kinds, " ") != "msg:2 fechou:1" {
		t.Errorf("fila = %v", kinds)
	}
}

// Headers de abertura de fluxo passam pela mesma conferência da resposta comum.
func TestStreamHeadersValidatedLikeResponse(t *testing.T) {
	s := newSupervisor(t, Config{})
	prog := program("c1", sourceAt("m", "GET", "/m", `function handle(req, ctx) {
  return ctx.sse((s) => s.close(), { headers: { 'X-Id': 'a\u0000b', 'X-Q': 'c\r\nSet-Cookie: x=1', 'X-Bom': 'sim', 'Set-Cookie': 'x=1' } });
}`))
	r := s.Handle(context.Background(), prog, "m", getRequest("/m"))
	if r.Stream == nil {
		t.Fatalf("%+v", r.Error)
	}
	defer r.Stream.Shutdown(1000, "")
	if h := fmt.Sprint(r.Stream.Headers()); h != "[[X-Bom sim]]" {
		t.Errorf("cabeçalhos do fluxo = %q", h)
	}
	tooMany := make([][2]string, maxOutputHeaders+1)
	for i := range tooMany {
		tooMany[i] = [2]string{fmt.Sprintf("X-%d", i), "v"}
	}
	if err := validateShape(&workerMessage{T: msgResponse, Stream: &streamOutput{Kind: mockserver.StreamSSE, Headers: tooMany}}, 1); err == nil {
		t.Error("um fluxo com headers demais passou")
	}
	if p := sanitizeSubprotocol("chat\x00v1"); p != "" {
		t.Errorf("subprotocolo com NUL = %q", p)
	}
}

// Com orçamento de saída cheio, despeja a conexão de maior fila (1008).
func TestFullOutboundBudgetEvictsSlowReader(t *testing.T) {
	s := New(Config{Log: discard})
	mega := strings.Repeat("x", 1000*1000)
	var stalled []*connection
	for _, id := range []string{"ca", "cb"} {
		l := stoppedCollection(s, id).loop
		defer l.shutdown(1001, reasonDisabled)
		for range 16 {
			c, reject := l.open(l.nextConnID(), &streamOutput{Kind: mockserver.StreamSSE}, i18n.PtBR)
			if reject != opened {
				t.Fatal("não abriu")
			}
			stalled = append(stalled, c)
			l.mu.Lock()
			for range 2 {
				if !c.enqueue(mockserver.Frame{Event: &mockserver.SSEEvent{Data: mega, HasData: true}}, s) {
					t.Fatal("a fila de uma parada encheu antes do orçamento")
				}
			}
			l.mu.Unlock()
		}
	}
	// O resto do orçamento, ocupado por quem não está na lista (outras
	// paradas, de mocks que não vêm ao caso): o leitor não cabe sem alguém
	// sair.
	if !s.outbound.tryAcquire(s.outbound.limit - s.outbound.inUse()) {
		t.Fatal("o resto do orçamento não coube")
	}
	l := stoppedCollection(s, "cz").loop
	defer l.shutdown(1001, reasonDisabled)
	con := l.nextConnID()
	reader, _ := l.open(con, &streamOutput{Kind: mockserver.StreamSSE}, i18n.PtBR)
	l.apply([]action{{A: actionEvent, Con: con, Data: strPtr(strings.Repeat("y", 900*1000))}}, make([][]byte, 1))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	sends, err := reader.Wait(ctx)
	if err != nil || len(sends) != 1 || sends[0].Close || sends[0].Event == nil {
		t.Fatalf("o leitor recebeu %+v, %v", sends, err)
	}
	closedCount := 0
	for _, c := range stalled {
		c.mu.Lock()
		if c.done {
			closedCount++
			if f := c.outbound[len(c.outbound)-1]; !f.Close || f.Code != 1008 || f.Reason != "o cliente não lê" {
				t.Errorf("a parada fechou com %+v", f)
			}
		}
		c.mu.Unlock()
	}
	if closedCount == 0 {
		t.Error("nenhuma parada saiu")
	}
	if s.outbound.inUse() > maxTotalOutbound {
		t.Errorf("saída reservada: %d MiB", s.outbound.inUse()>>20)
	}
}

// Morte do trabalhador sem pedido em curso fecha WS (1011) e SSE na hora.
func TestDeathWithoutRequestClosesStreamsImmediately(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("eco", "GET", "/eco", example3),
		sourceAt("mudo", "GET", "/mudo", `function handle(req, ctx) { return ctx.sse(() => {}); }`))
	ws := dialWS(t, sv.url("ws", "/eco"))
	readWS(t, ws)
	sse := openSSE(t, sv.url("http", "/mudo"))
	waitUntil(t, func() bool { n, _, _ := s.count("c1"); return n == 2 })
	s.mu.Lock()
	c := s.collections["c1"]
	s.mu.Unlock()
	c.mu.Lock()
	p := c.proc
	c.mu.Unlock()
	sseDone := make(chan error, 1)
	go func() {
		_, err := io.ReadAll(sse.r)
		sseDone <- err
	}()
	startTime := time.Now()
	if err := p.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	code, reason := wsCloseInfo(t, ws)
	if code != websocket.StatusInternalError || !strings.HasPrefix(reason, "o mock parou: ") {
		t.Errorf("o WebSocket fechou com %d %q", code, reason)
	}
	if d := time.Since(startTime); d > time.Second {
		t.Errorf("o WebSocket fechou %v depois da morte", d)
	}
	select {
	case err := <-sseDone:
		if err != nil {
			t.Errorf("o corpo do SSE terminou com %v", err)
		}
	case <-time.After(time.Second):
		t.Error("o corpo do SSE não terminou em 1 s")
	}
	// A contagem de morte acontece logo após o término do processo.
	waitUntil(t, func() bool { return s.deathsOf("c1") == 1 })
	// O próximo pedido sobe outro trabalhador.
	readWS(t, dialWS(t, sv.url("ws", "/eco")))
}
