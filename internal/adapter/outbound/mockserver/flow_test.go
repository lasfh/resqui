package mockserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Os testes dos fluxos usam um Stream falso, sem trabalhador: o que interessa
// aqui é o servidor (headers, Flush, prazos, códigos de fechamento, o fim na
// troca de porta e no desligar). Os de WebSocket sobem o servidor de verdade,
// porque o httptest.ResponseRecorder não sequestra a conexão.

// receivedMsg é uma mensagem que o cliente mandou e o servidor entregou ao fluxo.
type receivedMsg struct {
	data   []byte
	binary bool
}

// testStream é o dublê do Stream que o executor implementa: os lotes que o
// teste põe em outgoing saem pelo Wait; o que o cliente manda chega em
// incoming; o primeiro Shutdown fica guardado.
type testStream struct {
	kind     string
	protocol string
	headers  [][2]string
	outgoing chan []Frame
	// flood, quando não é nil, faz o Wait devolver sempre esta
	// mensagem: é o mock que manda sem parar para um cliente que não lê.
	flood    []byte
	incoming chan receivedMsg

	once   sync.Once
	closed chan struct{}
	code   int
	reason string
}

func newTestStream(kind string) *testStream {
	return &testStream{kind: kind, outgoing: make(chan []Frame, 16), incoming: make(chan receivedMsg, 16), closed: make(chan struct{})}
}

func (f *testStream) Kind() string         { return f.kind }
func (f *testStream) Protocol() string     { return f.protocol }
func (f *testStream) Headers() [][2]string { return f.headers }

func (f *testStream) Wait(ctx context.Context) ([]Frame, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if f.flood != nil {
		return []Frame{{Data: f.flood, Event: &SSEEvent{Data: string(f.flood), HasData: true}}}, nil
	}
	select {
	case batch := <-f.outgoing:
		return batch, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *testStream) Receive(ctx context.Context, data []byte, binary bool) error {
	select {
	case f.incoming <- receivedMsg{data: data, binary: binary}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *testStream) Shutdown(code int, reason string) {
	f.once.Do(func() {
		f.code, f.reason = code, reason
		close(f.closed)
	})
}

// waitClose espera o Shutdown e devolve o código e o motivo.
func (f *testStream) waitClose(t *testing.T, timeout time.Duration) (int, string) {
	t.Helper()
	select {
	case <-f.closed:
		return f.code, f.reason
	case <-time.After(timeout):
		t.Fatalf("o fluxo não foi encerrado em %v", timeout)
		return 0, ""
	}
}

// streamExecutor abre um fluxo por pedido, com open, e o entrega ao teste
// por opened.
type streamExecutor struct {
	open    func(req dommock.MockHTTPRequest) *testStream
	opened  chan *testStream
	mu      sync.Mutex
	stopped []string
}

func (e *streamExecutor) Handle(_ context.Context, _ Program, _ string, req dommock.MockHTTPRequest) Result {
	f := e.open(req)
	e.opened <- f
	return Result{Stream: f}
}

func (e *streamExecutor) Stop(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopped = append(e.stopped, id)
}

// nextOpened devolve o próximo fluxo que o executor abriu.
func (e *streamExecutor) nextOpened(t *testing.T) *testStream {
	t.Helper()
	select {
	case f := <-e.opened:
		return f
	case <-time.After(3 * time.Second):
		t.Fatal("o executor não abriu o fluxo")
		return nil
	}
}

// streamManager monta um gerente com mocks com código em /sse (GET, POST e
// HEAD) e /ws (GET), e um executor que abre o fluxo que open devolver.
func streamManager(t *testing.T, open func(req dommock.MockHTTPRequest) *testStream) (*Manager, *streamExecutor) {
	t.Helper()
	var mocks []*dommock.Mock
	for i, r := range [][2]string{{"GET", "/sse"}, {"POST", "/sse"}, {"HEAD", "/sse"}, {"GET", "/ws"}} {
		mocks = append(mocks, &dommock.Mock{ID: fmt.Sprint("m", i), Name: "fluxo " + r[0] + " " + r[1], Method: r[0], Path: r[1],
			Kind: dommock.MockKindCode, Code: "function handle(){}", Enabled: true})
	}
	e := &streamExecutor{open: open, opened: make(chan *testStream, 16)}
	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) { return RoutesOf(mocks), nil }, slog.New(slog.DiscardHandler))
	m.UseExecutor(e, func(_ context.Context, id string) (Program, error) {
		return Program{CollectionID: id, Trusted: true}, nil
	})
	t.Cleanup(m.Close)
	return m, e
}

// startOnPort põe o mock da coleção c1 no ar na primeira porta livre a partir de
// startPort e devolve a porta. A faixa é a de testServer, deslocada, pelo
// mesmo motivo: a configuração não aceita porta 0.
func startOnPort(t *testing.T, m *Manager, startPort int) int {
	t.Helper()
	var lastErr error
	for port := startPort; port < startPort+50; port++ {
		if lastErr = m.Apply(dommock.MockConfig{Enabled: true, CollectionID: "c1", Port: port}); lastErr == nil {
			return port
		}
	}
	t.Fatalf("não foi possível abrir porta para o mock: %v", lastErr)
	return 0
}

func mockURL(scheme string, port int, path string) string {
	return fmt.Sprintf("%s://127.0.0.1:%d%s", scheme, port, path)
}

// readEvent lê do corpo SSE até a linha vazia que termina um bloco.
func readEvent(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	var b strings.Builder
	for {
		line, err := r.ReadString('\n')
		b.WriteString(line)
		if err != nil {
			t.Fatalf("ler o fluxo: %v (lido %q)", err, b.String())
		}
		if line == "\n" {
			return b.String()
		}
	}
}

func TestWriteSSE(t *testing.T) {
	comment := "aqui\r\n: event: x"
	cases := []struct {
		name  string
		frame Frame
		want  string
	}{
		{"evento completo", Frame{Event: &SSEEvent{Event: "tick", ID: "7", HasID: true, Retry: 3000, HasRetry: true, Data: `{"n":7}`, HasData: true}},
			"event: tick\nid: 7\nretry: 3000\ndata: {\"n\":7}\n\n"},
		{"dados em várias linhas", Frame{Event: &SSEEvent{Data: "a\r\nb\rc\nd", HasData: true}},
			"data: a\ndata: b\ndata: c\ndata: d\n\n"},
		{"dado vazio ainda é um dado", Frame{Event: &SSEEvent{HasData: true}}, "data: \n\n"},
		{"id vazio zera o Last-Event-ID", Frame{Event: &SSEEvent{HasID: true, Data: "x", HasData: true}}, "id: \ndata: x\n\n"},
		// O executor já recusa quebras em event e id; o escritor as tira de
		// novo, porque uma que passasse injetaria um evento inteiro.
		{"injeção em event e id", Frame{Event: &SSEEvent{Event: "a\n\ndata: forjado", ID: "1\r\n\x00", HasID: true}},
			"event: adata: forjado\nid: 1\n\n"},
		{"comentário", Frame{Comment: &comment}, ": aqui: event: x\n\n"},
		{"envio de WebSocket num SSE não escreve nada", Frame{Data: []byte("x")}, ""},
	}
	for _, c := range cases {
		var b strings.Builder
		writeSSE(&b, c.frame)
		if b.String() != c.want {
			t.Errorf("%s: %q, want %q", c.name, b.String(), c.want)
		}
	}
}

// O SSE sai evento a evento (Flush), com os headers do servidor por cima dos
// do manipulador, e o keep-alive no silêncio. O prazo de escrita é menor que
// o intervalo do keep-alive, como os de verdade (10 s e 15 s): o prazo tem de
// ser zerado depois de cada escrita, senão a escrita depois do silêncio
// falharia com o cliente lendo normalmente.
func TestSSEStreamWritesEventByEventWithServerHeaders(t *testing.T) {
	m, e := streamManager(t, func(dommock.MockHTTPRequest) *testStream {
		f := newTestStream(StreamSSE)
		f.headers = [][2]string{{"X-Contador", "1"}, {"Content-Type", "application/json"}, {"content-encoding", "gzip"},
			{"Set-Cookie", "s=1"}, {"Cache-Control", "max-age=60"}, {"Access-Control-Allow-Origin", "https://mal.example"}}
		return f
	})
	m.timeouts.keepAlive = 80 * time.Millisecond
	m.timeouts.write = 30 * time.Millisecond
	port := startOnPort(t, m, 39100)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, mockURL("http", port, "/sse"), nil)
	req.Header.Set("Origin", "http://localhost:5173")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	f := e.nextOpened(t)

	want := map[string]string{
		"Content-Type": "text/event-stream; charset=utf-8", "Cache-Control": "no-cache", "X-Accel-Buffering": "no",
		MockHeader: "fluxo GET /sse", "X-Contador": "1", "Access-Control-Allow-Origin": "*",
		"Content-Encoding": "", "Set-Cookie": "", "Content-Length": "",
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	for name, value := range want {
		if got := strings.Join(resp.Header.Values(name), ", "); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}

	r := bufio.NewReader(resp.Body)
	// Cada evento chega antes de o próximo existir: é o Flush.
	for i := range 3 {
		f.outgoing <- []Frame{{Event: &SSEEvent{Event: "tick", ID: fmt.Sprint(i), HasID: true, Data: fmt.Sprint(i), HasData: true}}}
		if got, wantEvent := readEvent(t, r), fmt.Sprintf("event: tick\nid: %d\ndata: %d\n\n", i, i); got != wantEvent {
			t.Fatalf("evento %d = %q, want %q", i, got, wantEvent)
		}
	}
	// Dois keep-alives seguidos, e um evento depois deles: o fluxo
	// sobreviveu a silêncios maiores que o prazo de escrita.
	for range 2 {
		if got := readEvent(t, r); got != ":\n\n" {
			t.Fatalf("keep-alive = %q", got)
		}
	}
	f.outgoing <- []Frame{{Event: &SSEEvent{Data: "depois do silêncio", HasData: true}}}
	if got := readEvent(t, r); got != "data: depois do silêncio\n\n" {
		t.Fatalf("evento depois do silêncio = %q", got)
	}

	f.outgoing <- []Frame{{Event: &SSEEvent{Data: "último", HasData: true}}, {Close: true}, {Event: &SSEEvent{Data: "depois do fim", HasData: true}}}
	rest, err := io.ReadAll(r)
	if err != nil || string(rest) != "data: último\n\n" {
		t.Fatalf("fim do corpo = %q, %v", rest, err)
	}
	if code, _ := f.waitClose(t, time.Second); code != 1000 {
		t.Errorf("Shutdown com %d, want 1000", code)
	}
}

// Qualquer método abre o SSE (um POST que responde em fluxo, como as APIs de
// IA); o HEAD manda só os headers e encerra o fluxo.
func TestSSEStreamOnAnyMethodAndHEADHeadersOnly(t *testing.T) {
	m, e := streamManager(t, func(dommock.MockHTTPRequest) *testStream { return newTestStream(StreamSSE) })
	port := startOnPort(t, m, 39100)

	resp, err := http.Head(mockURL("http", port, "/sse"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream; charset=utf-8" || len(body) != 0 {
		t.Fatalf("HEAD = %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	if code, _ := e.nextOpened(t).waitClose(t, time.Second); code != 1000 {
		t.Errorf("HEAD encerrou com %d", code)
	}

	resp, err = http.Post(mockURL("http", port, "/sse"), "application/json", strings.NewReader(`{"prompt":"oi"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	f := e.nextOpened(t)
	f.outgoing <- []Frame{{Event: &SSEEvent{Event: "delta", Data: "o", HasData: true}}, {Close: true}}
	body, _ = io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != "event: delta\ndata: o\n\n" {
		t.Fatalf("POST = %d %q", resp.StatusCode, body)
	}
}

// Desligar o mock e trocar a porta encerram o SSE daquela porta na hora, sem
// esperar os 3 s do Shutdown sob a trava do Manager nem deixá-lo vivo na porta
// antiga.
func TestSSEStreamEndsOnShutdownAndPortSwitch(t *testing.T) {
	m, e := streamManager(t, func(dommock.MockHTTPRequest) *testStream { return newTestStream(StreamSSE) })
	cases := []struct {
		name    string
		after   func(port int) error
		stopped int
	}{
		{"troca de porta", func(port int) error {
			return m.Apply(dommock.MockConfig{Enabled: true, CollectionID: "c1", Port: findFreePortFrom(t, port+1)})
		}, 0},
		{"desligar", func(int) error {
			return m.Apply(dommock.MockConfig{Enabled: false, CollectionID: "c1"})
		}, 1},
	}
	for _, c := range cases {
		port := startOnPort(t, m, 39100)
		resp, err := http.Get(mockURL("http", port, "/sse"))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		f := e.nextOpened(t)
		start := time.Now()
		if err := c.after(port); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s levou %v com o SSE aberto", c.name, d)
		}
		readDone := make(chan error, 1)
		go func() { _, err := io.ReadAll(resp.Body); readDone <- err }()
		select {
		case <-readDone:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: o corpo do SSE não terminou", c.name)
		}
		resp.Body.Close()
		if code, reason := f.waitClose(t, time.Second); code != 1001 || reason != "o mock foi desligado" {
			t.Errorf("%s: Shutdown(%d, %q)", c.name, code, reason)
		}
		e.mu.Lock()
		if len(e.stopped) != c.stopped {
			t.Errorf("%s: executor parado %d vezes, quer %d", c.name, len(e.stopped), c.stopped)
		}
		e.mu.Unlock()
	}
}

// findFreePortFrom acha uma porta livre a partir de startPort, sem a ocupar.
func findFreePortFrom(t *testing.T, startPort int) int {
	t.Helper()
	for port := startPort; port < startPort+50; port++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			ln.Close()
			return port
		}
	}
	t.Fatal("nenhuma porta livre")
	return 0
}

// dialWS abre um WebSocket no mock, com a origem de um front em
// desenvolvimento: é sempre outra origem do mock.
func dialWS(t *testing.T, port int, opts *websocket.DialOptions) (*websocket.Conn, *http.Response) {
	t.Helper()
	if opts == nil {
		opts = &websocket.DialOptions{}
	}
	if opts.HTTPHeader == nil {
		opts.HTTPHeader = http.Header{}
	}
	opts.HTTPHeader.Set("Origin", "http://localhost:5173")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, mockURL("ws", port, "/ws"), opts)
	if err != nil {
		t.Fatalf("dialWS: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c, resp
}

// O WebSocket aceita outra origem (o padrão do coder/websocket a recusaria
// com 403), entrega texto e binário ao fluxo, escreve o que ele manda e fecha
// com o código do manipulador. Os headers do manipulador passam pelo mesmo
// filtro do HTTP, menos os Sec-WebSocket-*, que são do aperto de mão.
func TestWebSocketStreamCrossOriginEchoAndMockCloseCode(t *testing.T) {
	m, e := streamManager(t, func(dommock.MockHTTPRequest) *testStream {
		f := newTestStream(StreamWebSocket)
		f.headers = [][2]string{{"X-Sala", "geral"}, {"Sec-WebSocket-Protocol", "forjado"}, {"Set-Cookie", "s=1"}}
		return f
	})
	port := startOnPort(t, m, 39100)
	c, resp := dialWS(t, port, nil)
	f := e.nextOpened(t)
	if resp.Header.Get("X-Sala") != "geral" || resp.Header.Get(MockHeader) != "fluxo GET /ws" ||
		resp.Header.Get("Set-Cookie") != "" || c.Subprotocol() != "" {
		t.Fatalf("aperto de mão: %v, subprotocolo %q", resp.Header, c.Subprotocol())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, msg := range []receivedMsg{{data: []byte("oi")}, {data: []byte{0, 1, 2}, binary: true}} {
		msgType := websocket.MessageText
		if msg.binary {
			msgType = websocket.MessageBinary
		}
		if err := c.Write(ctx, msgType, msg.data); err != nil {
			t.Fatal(err)
		}
		var r receivedMsg
		select {
		case r = <-f.incoming:
		case <-ctx.Done():
			t.Fatal("o fluxo não recebeu a mensagem")
		}
		if string(r.data) != string(msg.data) || r.binary != msg.binary {
			t.Fatalf("recebido %+v, want %+v", r, msg)
		}
		// Eco: o que o fluxo devolve sai com o mesmo tipo.
		f.outgoing <- []Frame{{Data: r.data, Binary: r.binary}}
		gotType, got, err := c.Read(ctx)
		if err != nil || gotType != msgType || string(got) != string(msg.data) {
			t.Fatalf("eco = %v %q %v", gotType, got, err)
		}
	}

	f.outgoing <- []Frame{{Close: true, Code: 4000, Reason: "até logo"}}
	_, _, err := c.Read(ctx)
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != 4000 || ce.Reason != "até logo" {
		t.Fatalf("fechamento = %v", err)
	}
	if code, reason := f.waitClose(t, time.Second); code != 4000 || reason != "até logo" {
		t.Errorf("Shutdown(%d, %q)", code, reason)
	}
}

// O cliente que fecha: o fluxo recebe o código e o motivo dele.
func TestWebSocketStreamClientCloseNotifiesStream(t *testing.T) {
	m, e := streamManager(t, func(dommock.MockHTTPRequest) *testStream { return newTestStream(StreamWebSocket) })
	port := startOnPort(t, m, 39100)
	c, _ := dialWS(t, port, nil)
	f := e.nextOpened(t)
	if err := c.Close(websocket.StatusGoingAway, "fui"); err != nil {
		t.Fatal(err)
	}
	if code, reason := f.waitClose(t, 2*time.Second); code != 1001 || reason != "fui" {
		t.Errorf("Shutdown(%d, %q)", code, reason)
	}
}

// ctx.websocket num pedido que não é aperto de mão: 426 com Upgrade, a
// mensagem no idioma do pedido, e o fluxo encerrado com 1002 sem abrir.
func TestWebSocketStreamWithoutHandshakeReturns426(t *testing.T) {
	m, e := streamManager(t, func(dommock.MockHTTPRequest) *testStream { return newTestStream(StreamWebSocket) })
	cases := []struct {
		name, method, locale, want string
		headers                    map[string]string
	}{
		{"GET comum", "GET", "", "este mock é um WebSocket: conecte com ws://", nil},
		{"em inglês", "GET", "en", "this mock is a WebSocket: connect with ws://", nil},
		{"em espanhol", "GET", "es", "este mock es un WebSocket: conéctate con ws://", nil},
		{"Upgrade sem Connection", "GET", "", "este mock é um WebSocket: conecte com ws://", map[string]string{"Upgrade": "websocket"}},
		{"aperto de mão em POST", "POST", "", "este mock é um WebSocket: conecte com ws://",
			map[string]string{"Upgrade": "websocket", "Connection": "keep-alive, Upgrade"}},
	}
	for _, c := range cases {
		path := "/ws"
		if c.method == "POST" {
			path = "/sse" // o único POST da coleção; o executor de teste abre um WebSocket em todo caminho
		}
		r := httptest.NewRequest(c.method, path, nil)
		if c.locale != "" {
			r.Header.Set("Accept-Language", c.locale)
		}
		for k, v := range c.headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		m.serve(w, r, "c1")
		var body struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(w.Body).Decode(&body)
		if w.Code != http.StatusUpgradeRequired || w.Header().Get("Upgrade") != "websocket" || body.Error != c.want {
			t.Errorf("%s: %d Upgrade=%q %q", c.name, w.Code, w.Header().Get("Upgrade"), body.Error)
		}
		if code, _ := e.nextOpened(t).waitClose(t, time.Second); code != 1002 {
			t.Errorf("%s: Shutdown com %d, want 1002", c.name, code)
		}
	}
}

// O executor que devolve fluxo e erro juntos, ou um tipo desconhecido: vale o
// erro, e o fluxo é encerrado para o executor soltar a conexão.
func TestContradictoryOrUnknownStreamIsClosed(t *testing.T) {
	f := newTestStream(StreamSSE)
	ex := &testExecutor{result: Result{Stream: f, Error: &dommock.MockCodeError{Kind: dommock.MockErrorRuntime, Message: "x"}}}
	m := managerWithCode(t, ex, true)
	w := httptest.NewRecorder()
	m.serve(w, httptest.NewRequest(http.MethodPost, "/produtos/1", nil), "c1")
	if w.Code != 500 {
		t.Errorf("fluxo com erro = %d", w.Code)
	}
	if code, _ := f.waitClose(t, time.Second); code != 1011 {
		t.Errorf("fluxo com erro encerrado com %d", code)
	}

	f = newTestStream("http2")
	ex.result = Result{Stream: f}
	w = httptest.NewRecorder()
	m.serve(w, httptest.NewRequest(http.MethodPost, "/produtos/1", nil), "c1")
	if w.Code != 500 || !strings.Contains(w.Body.String(), `tipo de conexão desconhecido: \"http2\"`) {
		t.Errorf("tipo desconhecido = %d %s", w.Code, w.Body.String())
	}
	if code, _ := f.waitClose(t, time.Second); code != 1011 {
		t.Errorf("tipo desconhecido encerrado com %d", code)
	}
}

// Desligar o mock e trocar a porta fecham o WebSocket com 1001 e o motivo no
// idioma do aperto de mão. Sem o RegisterOnShutdown, a troca de porta
// deixaria a conexão viva na porta antiga; e lida com o contexto do pedido, o
// desligar a derrubaria sem quadro (o cliente veria EOF).
func TestWebSocketStreamClosesWith1001OnShutdownAndPortSwitch(t *testing.T) {
	m, e := streamManager(t, func(dommock.MockHTTPRequest) *testStream { return newTestStream(StreamWebSocket) })
	cases := []struct {
		name, locale, reason string
		change               func(port int) error
	}{
		{"troca de porta", "", "o mock foi desligado", func(port int) error {
			return m.Apply(dommock.MockConfig{Enabled: true, CollectionID: "c1", Port: findFreePortFrom(t, port+1)})
		}},
		{"desligar", "en", "the mock was turned off", func(int) error {
			return m.Apply(dommock.MockConfig{Enabled: false, CollectionID: "c1"})
		}},
	}
	for _, c := range cases {
		port := startOnPort(t, m, 39100)
		opts := &websocket.DialOptions{HTTPHeader: http.Header{}}
		if c.locale != "" {
			opts.HTTPHeader.Set("Accept-Language", c.locale)
		}
		cli, _ := dialWS(t, port, opts)
		f := e.nextOpened(t)
		readDone := make(chan error, 1)
		go func() {
			_, _, err := cli.Read(context.Background())
			readDone <- err
		}()
		start := time.Now()
		if err := c.change(port); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if d := time.Since(start); d > 1500*time.Millisecond {
			t.Errorf("%s levou %v com o WebSocket aberto", c.name, d)
		}
		var err error
		select {
		case err = <-readDone:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: o cliente não recebeu o fechamento", c.name)
		}
		var ce websocket.CloseError
		if !errors.As(err, &ce) || ce.Code != websocket.StatusGoingAway || ce.Reason != c.reason {
			t.Errorf("%s: o cliente leu %v", c.name, err)
		}
		if code, reason := f.waitClose(t, time.Second); code != 1001 || reason != c.reason {
			t.Errorf("%s: Shutdown(%d, %q)", c.name, code, reason)
		}
	}
}

// Close com um cliente WebSocket que não lê (o mock manda sem parar, o TCP
// enche e a escrita fica presa) termina em até 2 s: a escrita presa cai
// closeTimeout depois do desligar, em vez de esperar os 10 s do prazo
// de escrita, e o quadro de fechamento não espera os 5 s do Close.
func TestCloseWithNonReadingWebSocketClientFinishesInTwoSeconds(t *testing.T) {
	m, e := streamManager(t, func(dommock.MockHTTPRequest) *testStream {
		f := newTestStream(StreamWebSocket)
		f.flood = []byte(strings.Repeat("x", 64<<10))
		return f
	})
	port := startOnPort(t, m, 39100)
	dialWS(t, port, nil) // e nunca lê
	f := e.nextOpened(t)
	time.Sleep(300 * time.Millisecond) // o bastante para encher os buffers do loopback

	start := time.Now()
	m.Close()
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("Close levou %v", d)
	}
	if code, _ := f.waitClose(t, 100*time.Millisecond); code != 1001 {
		t.Errorf("Shutdown com %d, want 1001", code)
	}
}

// Um cliente que não lê é desconectado no prazo de escrita, no SSE e no
// WebSocket, e o fluxo recebe 1008; um que não responde ao ping cai com 1006.
func TestNonReadingClientIsDisconnected(t *testing.T) {
	flood := []byte(strings.Repeat("x", 64<<10))
	m, e := streamManager(t, func(req dommock.MockHTTPRequest) *testStream {
		kind := StreamSSE
		if req.Path == "/ws" {
			kind = StreamWebSocket
		}
		f := newTestStream(kind)
		if !strings.Contains(req.Query, "calado") {
			f.flood = flood
		}
		return f
	})
	m.timeouts.write = 200 * time.Millisecond
	m.timeouts.ping = 100 * time.Millisecond
	port := startOnPort(t, m, 39100)

	t.Run("SSE", func(t *testing.T) {
		// Um cliente de TCP cru: manda o pedido e nunca lê a resposta.
		conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		fmt.Fprintf(conn, "GET /sse HTTP/1.1\r\nHost: x\r\n\r\n")
		if code, reason := e.nextOpened(t).waitClose(t, 5*time.Second); code != 1008 || reason != "o cliente não lê" {
			t.Errorf("Shutdown(%d, %q)", code, reason)
		}
	})
	t.Run("WebSocket", func(t *testing.T) {
		dialWS(t, port, nil)
		if code, reason := e.nextOpened(t).waitClose(t, 5*time.Second); code != 1008 || reason != "o cliente não lê" {
			t.Errorf("Shutdown(%d, %q)", code, reason)
		}
	})
	t.Run("WebSocket sem pong", func(t *testing.T) {
		// O cliente do coder/websocket só responde ao ping enquanto lê.
		c, _, err := websocket.Dial(context.Background(), mockURL("ws", port, "/ws?calado"), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		if code, reason := e.nextOpened(t).waitClose(t, 5*time.Second); code != 1006 || reason != "o cliente não respondeu ao ping" {
			t.Errorf("Shutdown(%d, %q)", code, reason)
		}
	})
	t.Run("WebSocket que lê sobrevive ao ping", func(t *testing.T) {
		c, _, err := websocket.Dial(context.Background(), mockURL("ws", port, "/ws?calado"), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		f := e.nextOpened(t)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		readDone := make(chan string, 1)
		go func() {
			_, d, _ := c.Read(ctx)
			readDone <- string(d)
		}()
		time.Sleep(500 * time.Millisecond) // cinco pings
		select {
		case <-f.closed:
			t.Fatalf("o fluxo caiu com um cliente que lê: %d %q", f.code, f.reason)
		default:
		}
		f.outgoing <- []Frame{{Data: []byte("ainda aqui")}}
		if got := <-readDone; got != "ainda aqui" {
			t.Errorf("leu %q", got)
		}
	})
}

// Uma mensagem acima de 1 MiB fecha a conexão com 1009, e o fluxo sabe por
// quê.
func TestWebSocketStreamLargeMessageClosesWith1009(t *testing.T) {
	m, e := streamManager(t, func(dommock.MockHTTPRequest) *testStream { return newTestStream(StreamWebSocket) })
	port := startOnPort(t, m, 39100)
	c, _ := dialWS(t, port, nil)
	f := e.nextOpened(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	readDone := make(chan error, 1)
	go func() {
		_, _, err := c.Read(ctx)
		readDone <- err
	}()
	_ = c.Write(ctx, websocket.MessageText, []byte(strings.Repeat("x", 2<<20)))
	if code, reason := f.waitClose(t, 3*time.Second); code != 1009 || reason != "a mensagem passou de 1 MiB" {
		t.Errorf("Shutdown(%d, %q)", code, reason)
	}
	// O cliente pode ver o quadro 1009 ou, se a conexão cair antes de o
	// quadro chegar ao meio da própria escrita, só o erro dela.
	if err := <-readDone; websocket.CloseStatus(err) != -1 && websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
		t.Errorf("o cliente leu %v", err)
	}
	select {
	case r := <-f.incoming:
		t.Errorf("a mensagem grande chegou ao fluxo: %d bytes", len(r.data))
	default:
	}
}

// O subprotocolo do manipulador só sai quando o cliente o ofereceu; sem
// oferta, a conexão abre sem subprotocolo (e não é recusada).
func TestWebSocketStreamSubprotocol(t *testing.T) {
	m, e := streamManager(t, func(dommock.MockHTTPRequest) *testStream {
		f := newTestStream(StreamWebSocket)
		f.protocol = "chat.v1"
		return f
	})
	port := startOnPort(t, m, 39100)
	cases := []struct {
		offered []string
		want    string
	}{
		{nil, ""},
		{[]string{"outro", "chat.v1"}, "chat.v1"},
		{[]string{"outro"}, ""},
	}
	for _, c := range cases {
		cli, _ := dialWS(t, port, &websocket.DialOptions{Subprotocols: c.offered})
		f := e.nextOpened(t)
		if cli.Subprotocol() != c.want {
			t.Errorf("oferecidos %v: subprotocolo %q, want %q", c.offered, cli.Subprotocol(), c.want)
		}
		f.outgoing <- []Frame{{Data: []byte("ok")}}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if _, d, err := cli.Read(ctx); err != nil || string(d) != "ok" {
			t.Errorf("oferecidos %v: %q %v", c.offered, d, err)
		}
		cancel()
		_ = cli.Close(websocket.StatusNormalClosure, "")
	}
}

func TestCloseCodeAndTruncateReason(t *testing.T) {
	cases := map[int]websocket.StatusCode{0: 1000, 1000: 1000, 1001: 1001, 1011: 1011, 1012: 1012, 4000: 4000,
		1005: 1011, 1006: 1011, 1015: 1011, 5000: 1011, -1: 1011}
	for code, want := range cases {
		if got := closeCode(code); got != want {
			t.Errorf("closeCode(%d) = %d, want %d", code, got, want)
		}
	}
	long := strings.Repeat("á", 100) // 200 bytes
	if got := truncateReason(long); len(got) > maxCloseReasonBytes || !strings.HasPrefix(long, got) || len(got)%2 != 0 {
		t.Errorf("truncateReason = %d bytes", len(got))
	}
	if got := truncateReason("curto"); got != "curto" {
		t.Errorf("truncateReason(curto) = %q", got)
	}
}
