package websocket

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/run"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// Os testes deste pacote rodam cada sessão dentro de uma bolha do
// testing/synctest: a interface e o destino são dublês que o teste comanda, e
// synctest.Wait espera a sessão parar — o laço na leitura da interface, a
// goroutine na leitura do destino — antes de cada conferência. É o que deixa
// a ordem dos acontecimentos de uma conversa de dois lados ser conferida sem
// relógio e sem rede.

// seenContext é o contexto com que uma chamada chegou a um dublê.
type seenContext struct {
	call string
	ctx  context.Context
}

// callLog é o que os dublês dividem: o que o serviço fez, na ordem em que fez
// — é ele que confere a ordem entre a execução, o destino e a interface —, e
// o contexto de cada chamada. Os dois lados da conversa escrevem nele.
type callLog struct {
	mu sync.Mutex
	// events é cada coisa que o serviço fez: "dublê.Método argumentos". As
	// leituras que esperam (Read, Receive) não entram: quando começam não diz
	// nada da ordem.
	events []string
	// contexts são os contextos de todas as chamadas, as leituras
	// inclusive, na ordem.
	contexts []seenContext
}

// maxLogEntries é quanto um diário aguenta antes de dar o serviço por preso num
// laço. Nenhuma sessão destes testes chega perto disso; sem o teto, o serviço
// que deixasse de sair de um laço — o que segue lendo de uma interface que já
// sumiu, por exemplo — só apareceria quando o prazo do teste estourasse,
// minutos e gigabytes de anotações depois.
const maxLogEntries = 100_000

// record guarda o que o serviço fez.
func (d *callLog) record(format string, args ...any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.events = append(d.events, fmt.Sprintf(format, args...))
	d.checkLoop()
}

// recordCtx guarda o contexto de uma chamada.
func (d *callLog) recordCtx(ctx context.Context, call string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.contexts = append(d.contexts, seenContext{call, ctx})
	d.checkLoop()
}

// checkLoop derruba o teste, com a última coisa anotada, quando o diário
// passa de maxLogEntries: é o serviço que não sai de um laço. Quem chama já
// tem a trava do diário.
func (d *callLog) checkLoop() {
	if len(d.events) <= maxLogEntries && len(d.contexts) <= maxLogEntries {
		return
	}
	lastEvent, lastCall := "nenhuma", "nenhuma"
	if len(d.events) > 0 {
		lastEvent = d.events[len(d.events)-1]
	}
	if len(d.contexts) > 0 {
		lastCall = d.contexts[len(d.contexts)-1].call
	}
	panic(fmt.Sprintf("o serviço não sai de um laço: %d coisas feitas (a última, %s) e %d chamadas com contexto (a última, %s)",
		len(d.events), lastEvent, len(d.contexts), lastCall))
}

// drain devolve o que o serviço fez até agora e esquece: a conferência
// seguinte só vê o que veio depois.
func (d *callLog) drain() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	events := d.events
	d.events = nil
	return events
}

// seen devolve os contextos guardados até agora.
func (d *callLog) seen() []seenContext {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.contexts)
}

// readResult é o que uma leitura da interface devolve: a mensagem, ou o erro de
// quem sumiu.
type readResult struct {
	frame dto.WSClientFrame
	err   error
}

// fakeControl é a ponta da interface nos testes (ConnControl): entrega ao
// serviço as mensagens que o teste manda e guarda as que ele escreve.
type fakeControl struct {
	*callLog
	// inbox é o que a interface manda: cada Read devolve a próxima, ou
	// espera por ela até o contexto cair.
	inbox chan readResult
	// failures é o erro de Write para cada tipo de mensagem ("open",
	// "message", "closed", "error").
	failures map[string]error
	// written são as mensagens que o serviço escreveu, na ordem.
	written []dto.WSServerFrame
	// onWrite, quando há, roda no fim de cada Write, com a mensagem.
	onWrite func(frame dto.WSServerFrame)
}

// Read devolve a próxima mensagem que o teste mandou, ou espera por ela até o
// contexto cair.
func (c *fakeControl) Read(ctx context.Context) (dto.WSClientFrame, error) {
	c.recordCtx(ctx, "controle.Ler")
	select {
	case l := <-c.inbox:
		return l.frame, l.err
	case <-ctx.Done():
		return dto.WSClientFrame{}, ctx.Err()
	}
}

// Write anota a mensagem e a guarda, e devolve a falha combinada para o
// tipo dela, se houver. A que chega com o contexto já caído é anotada assim:
// na conexão de verdade ela derrubaria a interface.
func (c *fakeControl) Write(ctx context.Context, frame dto.WSServerFrame) error {
	c.recordCtx(ctx, "controle.Escrever "+frame.Type)
	c.mu.Lock()
	c.written = append(c.written, frame)
	c.mu.Unlock()
	canceled := ""
	if ctx.Err() != nil {
		canceled = " (com o contexto já caído)"
	}
	c.record("controle.Escrever %s%s", summarizeFrame(frame), canceled)
	if c.onWrite != nil {
		c.onWrite(frame)
	}
	return c.failures[frame.Type]
}

// Close anota a despedida.
func (c *fakeControl) Close() {
	c.record("controle.Fechar")
}

// lastFrame devolve a última mensagem que o serviço escreveu.
func (c *fakeControl) lastFrame(t *testing.T) dto.WSServerFrame {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.written) == 0 {
		t.Fatal("o serviço não escreveu nada para a interface")
	}
	return c.written[len(c.written)-1]
}

// summarizeFrame escreve numa linha o que uma mensagem para a interface leva.
func summarizeFrame(frame dto.WSServerFrame) string {
	parts := []string{frame.Type}
	if frame.Error != "" {
		parts = append(parts, fmt.Sprintf("%q", frame.Error))
	}
	if m := frame.Message; m != nil {
		parts = append(parts, summarizeMessage(*m))
	}
	if r := frame.Response; r != nil {
		parts = append(parts, summarizeResponse(r))
	}
	return strings.Join(parts, " ")
}

// summarizeMessage escreve uma mensagem da conversa: o número, o lado, o
// conteúdo e o tamanho.
func summarizeMessage(m execution.WSMessage) string {
	binary := ""
	if m.Binary {
		binary = " (binária)"
	}
	return fmt.Sprintf("#%d %s %q%s %dB", m.Index, m.Direction, m.Data, binary, m.Size)
}

// summarizeResponse escreve o retrato de uma sessão: o status, o erro, a
// conversa guardada e o total, o tamanho, a duração e a despedida.
func summarizeResponse(r *execution.Response) string {
	parts := []string{fmt.Sprintf("status=%d", r.Status)}
	if r.Error != "" {
		parts = append(parts, fmt.Sprintf("erro=%q", r.Error))
	}
	if r.MessageCount != 0 || r.Messages != nil || r.Close != nil {
		var conv []string
		for _, m := range r.Messages {
			conv = append(conv, summarizeMessage(m))
		}
		parts = append(parts, fmt.Sprintf("conversa=[%s] total=%d bytes=%d duração=%v", strings.Join(conv, ", "), r.MessageCount, r.Size, r.DurationMS))
	}
	if r.Close != nil {
		parts = append(parts, fmt.Sprintf("fim=%d %q", r.Close.Code, r.Close.Reason))
	}
	return strings.Join(parts, " ")
}

// received é o que uma leitura do destino devolve: o texto de uma mensagem,
// ou o erro que encerra a sessão.
type received struct {
	text string
	err  error
}

// sessionDuration é quanto o socket de mentira diz que a sessão durou.
const sessionDuration = 42.5

// fakeSocket é a sessão aberta no destino, nos testes: entrega ao
// serviço o que o teste manda como se viesse do destino, e anota o que o
// serviço manda para lá.
type fakeSocket struct {
	*callLog
	// fromRemote é o que o destino manda: cada Receive devolve o próximo, ou
	// espera por ele até o contexto cair.
	fromRemote chan received
	// seq numera as mensagens dos dois lados pela mesma sequência,
	// como a sessão de verdade.
	seq atomic.Int64
	// sendErr é o erro de Send e de SendBinary.
	sendErr error
	// onSend, quando há, roda no meio de um envio: depois de a mensagem ter
	// saído e antes de ela ser numerada e devolvida.
	onSend func()
	// onClose, quando há, roda dentro de Close: é como o teste diz o que o
	// destino faz com a despedida.
	onClose func()
	// convCtx é o contexto do último Receive: o da conversa.
	convCtx atomic.Pointer[context.Context]
}

// message numera uma mensagem da conversa.
func (s *fakeSocket) message(direction, text string) execution.WSMessage {
	return execution.WSMessage{Index: int(s.seq.Add(1)), Direction: direction, Data: text, Size: len(text), ElapsedMS: 1}
}

// Receive devolve o próximo que o teste mandou pelo destino, ou espera por
// ele até o contexto cair.
func (s *fakeSocket) Receive(ctx context.Context) (execution.WSMessage, error) {
	s.recordCtx(ctx, "socket.Receber")
	s.convCtx.Store(&ctx)
	select {
	case r := <-s.fromRemote:
		if r.err != nil {
			return execution.WSMessage{}, r.err
		}
		return s.message(execution.WSReceived, r.text), nil
	case <-ctx.Done():
		return execution.WSMessage{}, ctx.Err()
	}
}

// Send anota o texto mandado ao destino e devolve a mensagem numerada.
func (s *fakeSocket) Send(ctx context.Context, text string) (execution.WSMessage, error) {
	s.recordCtx(ctx, "socket.Enviar")
	s.record("socket.Enviar %q", text)
	if s.sendErr != nil {
		return execution.WSMessage{}, s.sendErr
	}
	if s.onSend != nil {
		s.onSend()
	}
	return s.message(execution.WSSent, text), nil
}

// SendBinary anota os bytes mandados ao destino e devolve a mensagem
// numerada, com o conteúdo em base64 e o tamanho dos bytes.
func (s *fakeSocket) SendBinary(ctx context.Context, data []byte) (execution.WSMessage, error) {
	s.recordCtx(ctx, "socket.EnviarBinario")
	s.record("socket.EnviarBinario %v", data)
	if s.sendErr != nil {
		return execution.WSMessage{}, s.sendErr
	}
	m := s.message(execution.WSSent, base64.StdEncoding.EncodeToString(data))
	m.Binary, m.Size = true, len(data)
	return m, nil
}

// Close anota a despedida mandada ao destino.
func (s *fakeSocket) Close(code int, reason string) error {
	s.record("socket.Fechar %d %q", code, reason)
	if s.onClose != nil {
		s.onClose()
	}
	return nil
}

// Shutdown anota que a conexão com o destino foi derrubada.
func (s *fakeSocket) Shutdown() {
	s.record("socket.Encerrar")
}

// Duration devolve sempre a mesma duração.
func (s *fakeSocket) Duration() float64 { return sessionDuration }

// errCloseAck é o erro com que a leitura do destino termina quando ele
// devolve a despedida.
var errCloseAck = errors.New("o destino devolveu a despedida")

// ackClose é o que o destino de verdade faz com um Close, na
// ordem que se vê quase sempre: quem está lendo dele recebe o fim, e o Close
// só volta depois de o leitor ter saído — o contexto da conversa cai quando
// ele sai.
func (s *fakeSocket) ackClose() {
	convCtx := *s.convCtx.Load()
	select {
	case s.fromRemote <- received{err: errCloseAck}:
	case <-convCtx.Done():
	}
	<-convCtx.Done()
}

// fakeRunner é a execução dos testes: monta um preparo com a URL da
// requisição que recebeu e anota o que lhe pedem para gravar.
type fakeRunner struct {
	*callLog
	// err é o erro de Prepare.
	err error
	// prepared é o que o último Prepare devolveu.
	prepared *run.PreparedRun
	// request é a que o último Prepare recebeu.
	request *collection.Request
	// recordedResp e recordedReq são a resposta e a requisição do último
	// RecordHistory.
	recordedResp *execution.Response
	recordedReq  *collection.Request
}

// Prepare anota a requisição e o corpo que recebeu e devolve o preparo.
func (e *fakeRunner) Prepare(ctx context.Context, req *collection.Request, payload dto.RunPayload) (*run.PreparedRun, error) {
	e.recordCtx(ctx, "execucao.Preparar")
	draft := "nenhum"
	if payload.Request != nil {
		draft = fmt.Sprintf("%q", payload.Request.Name)
	}
	history := "ausente"
	if payload.SaveHistory != nil {
		history = fmt.Sprint(*payload.SaveHistory)
	}
	e.record("execucao.Preparar %q coleção=%q %s | rascunho=%s coleção=%q ambiente=%q opções=%s histórico=%s stream=%t semScripts=%t",
		req.Name, req.CollectionID, req.URL,
		draft, payload.CollectionID, payload.EnvironmentID, string(payload.Options), history, payload.Stream, payload.SkipScripts)
	e.request = req
	if e.err != nil {
		return nil, e.err
	}
	e.prepared = &run.PreparedRun{Spec: httpclient.Spec{Method: "GET", URL: req.URL}}
	return e.prepared, nil
}

// SaveCookies anota de qual preparo vieram os cookies a guardar.
func (e *fakeRunner) SaveCookies(ctx context.Context, p *run.PreparedRun) {
	e.recordCtx(ctx, "execucao.GuardarCookies")
	which := "outro preparo"
	if p != nil && p == e.prepared {
		which = "o que o Preparar devolveu"
	}
	e.record("execucao.GuardarCookies (%s)", which)
}

// RecordHistory anota a requisição, o método e a resposta que vão para
// o histórico.
func (e *fakeRunner) RecordHistory(ctx context.Context, req *collection.Request, resp *execution.Response, method string) {
	e.recordCtx(ctx, "execucao.RegistrarHistorico")
	e.recordedResp, e.recordedReq = resp, req
	e.record("execucao.RegistrarHistorico %q %s %s", req.Name, method, summarizeResponse(resp))
}

// fakeCounter é o contador de execuções dos testes.
type fakeCounter struct {
	*callLog
	total atomic.Int64
}

// Add anota quanto foi somado.
func (c *fakeCounter) Add(delta int64) int64 {
	c.record("contador.Add %d", delta)
	return c.total.Add(delta)
}

// concurrentRunner é a execução de um serviço que atende várias sessões ao
// mesmo tempo: guarda, com trava, o resumo que cada uma mandou para o
// histórico, pelo nome da requisição dela.
type concurrentRunner struct {
	mu        sync.Mutex
	summaries map[string]*execution.Response
}

// Prepare devolve um preparo com a URL da requisição.
func (e *concurrentRunner) Prepare(_ context.Context, req *collection.Request, _ dto.RunPayload) (*run.PreparedRun, error) {
	return &run.PreparedRun{Spec: httpclient.Spec{URL: req.URL}}, nil
}

// SaveCookies não faz nada.
func (e *concurrentRunner) SaveCookies(context.Context, *run.PreparedRun) {}

// RecordHistory guarda o resumo da sessão da requisição.
func (e *concurrentRunner) RecordHistory(_ context.Context, req *collection.Request, resp *execution.Response, _ string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.summaries[req.Name] = resp
}

// summary devolve o que a sessão da requisição de nome name mandou para o
// histórico.
func (e *concurrentRunner) summary(name string) *execution.Response {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.summaries[name]
}

// fixture junta o serviço e os dublês dele — a interface, a execução, o
// destino e o contador —, com o diário que dividem. Só serve dentro de uma
// bolha do synctest: os canais dele nascem nela.
type fixture struct {
	*callLog
	svc     *Service
	control *fakeControl
	runner  *fakeRunner
	socket  *fakeSocket
	counter *fakeCounter
	// opened é a resposta do aperto de mão que o destino dá.
	opened *execution.Response
	// openErr, quando há, é o erro de abrir a sessão; rejected é a
	// resposta que vem com ele.
	openErr  error
	rejected *execution.Response
	// done recebe o que Proxy devolveu.
	done chan error
}

// newFixture monta o serviço sobre os dublês. O destino devolve a despedida
// que recebe, como o de verdade.
func newFixture() *fixture {
	d := &callLog{}
	f := &fixture{
		callLog:  d,
		control:  &fakeControl{callLog: d, inbox: make(chan readResult)},
		runner:   &fakeRunner{callLog: d},
		socket:   &fakeSocket{callLog: d, fromRemote: make(chan received)},
		counter:  &fakeCounter{callLog: d},
		opened:   &execution.Response{WebSocket: true, Status: 101, Request: execution.ExecutedRequest{Method: "GET", URL: "ws://destino.test/sala"}},
		rejected: &execution.Response{WebSocket: true, Error: "o servidor não aceitou o upgrade para WebSocket", Request: execution.ExecutedRequest{Method: "GET", URL: "ws://destino.test/sala"}},
		done:     make(chan error, 1),
	}
	f.socket.onClose = f.socket.ackClose
	f.svc = &Service{runner: f.runner, open: f.open, runs: f.counter}
	return f
}

// open é o destino dos testes: anota a requisição montada que recebeu e
// devolve a sessão de mentira com a resposta do aperto de mão — ou a falha
// combinada, com a resposta da recusa e sem sessão.
func (f *fixture) open(ctx context.Context, spec httpclient.Spec) (socket, *execution.Response, error) {
	f.recordCtx(ctx, "abrir")
	f.record("abrir %s %s", spec.Method, spec.URL)
	if f.openErr != nil {
		return nil, f.rejected, f.openErr
	}
	return f.socket, f.opened, nil
}

// start roda a sessão numa goroutine, com o contexto dado, e guarda em done
// o que ela devolver.
func (f *fixture) start(ctx context.Context) {
	go func() { f.done <- f.svc.Proxy(ctx, f.control) }()
}

// send entrega uma mensagem da interface ao serviço, e só volta quando ele
// a leu.
func (f *fixture) send(frame dto.WSClientFrame) {
	f.control.inbox <- readResult{frame: frame}
}

// disconnect faz a leitura da interface falhar: a aba fechou.
func (f *fixture) disconnect() {
	f.control.inbox <- readResult{err: errors.New("a interface sumiu")}
}

// deliver entrega ao serviço uma mensagem vinda do destino.
func (f *fixture) deliver(text string) {
	f.socket.fromRemote <- received{text: text}
}

// drop faz a leitura do destino terminar com o erro dado.
func (f *fixture) drop(err error) {
	f.socket.fromRemote <- received{err: err}
}

// testRequest devolve a requisição de sempre de um start, nova a cada chamada.
func testRequest() *collection.Request {
	return &collection.Request{ID: "r1", Name: "sala", Method: "GET", URL: "ws://destino.test/sala"}
}

// assertEvents compara o que o serviço fez desde a última conferência com o
// esperado, na ordem.
func (f *fixture) assertEvents(t *testing.T, want ...string) {
	t.Helper()
	if got := f.drain(); !slices.Equal(got, want) {
		t.Errorf("o serviço fez\n  %s\nquer\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// O que toda sessão que abre faz até a conversa começar, na ordem.
const (
	// preparedEvent é o preparo de um start só com a requisição de sempre.
	preparedEvent = `execucao.Preparar "sala" coleção="" ws://destino.test/sala | rascunho=nenhum coleção="" ambiente="" opções= histórico=ausente stream=false semScripts=false`
	// countedEvent é a sessão somada às execuções.
	countedEvent = "contador.Add 1"
	// dialedEvent é a abertura no destino.
	dialedEvent = "abrir GET ws://destino.test/sala"
	// cookiesSavedEvent é a gravação dos cookies do aperto de mão.
	cookiesSavedEvent = "execucao.GuardarCookies (o que o Preparar devolveu)"
	// openedEvent é o `open` mandado à interface.
	openedEvent = "controle.Escrever open status=101"
)
