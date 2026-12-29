package mockjs

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
	"uuid"

	"github.com/dop251/goja"
	"github.com/dop251/goja/file"
	"github.com/dop251/goja/parser"

	"github.com/lasfh/resqui/internal/domain/variable"
)

// Este arquivo é o lado do trabalhador: o que roda dentro de
// `resqui mock-worker`. Nada daqui roda no processo principal do Resqui —
// os testes são a única exceção, e só com código benigno.
//
// A fronteira com o código do mock é só de dados: o req entra como texto JSON
// e as funções do host (as de ctx.fake e ctx.uuid, e as que o prelúdio usa
// nos fluxos: o tamanho de um texto, o base64 de um binário, o motivo de um
// fechamento) têm a forma func(goja.FunctionCall) goja.Value e devolvem só
// valores primitivos. Nenhum valor Go é exposto ao JavaScript — o goja
// publica por reflexão os campos e métodos de qualquer struct, mapa ou erro
// de Go que entre no runtime.

//go:embed preludio.js
var preludeSource string

// errInternal marca o pânico do interpretador: o trabalhador responde e sai,
// porque o runtime pode ter ficado num estado que não se confere.
var errInternal = errors.New("pânico no interpretador") //i18n:keep sai só na saída de erro do trabalhador, lida no log em português

// promiseType é o tipo que o goja exporta de uma promessa.
var promiseType = reflect.TypeOf((*goja.Promise)(nil))

// errTimeout é o valor do Interrupt do prazo.
var errTimeout = errors.New("prazo") //i18n:keep valor de interrupção interno, nunca mostrado

// Serve é o lado do trabalhador: lê as mensagens do supervisor de in e
// responde em out, uma linha JSON por mensagem, até in fechar (o pai saiu
// ou encerrou o trabalhador) ou ctx acabar. Liga o vigia de memória e o
// GOMAXPROCS do trabalhador, e o fim de in encerra o processo na hora, com
// os.Exit(0), mesmo no meio de uma chamada: é para rodar sozinho num
// processo, e não dentro de outro programa. Anuncia-se sem versão; o
// supervisor de um binário com versão usa ServeVersion.
func Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	return ServeVersion(ctx, in, out, "")
}

// ServeVersion é Serve anunciando a versão do binário no aperto de mão: o
// supervisor recusa um trabalhador de outra versão, que é o que acontece
// quando o binário é trocado com o Resqui no ar. É ServeWorker só com a
// versão.
func ServeVersion(ctx context.Context, in io.Reader, out io.Writer, version string) error {
	return ServeWorker(ctx, in, out, WorkerOptions{Version: version})
}

// WorkerOptions é como o trabalhador foi chamado.
type WorkerOptions struct {
	// Version é a versão do binário, anunciada no aperto de mão.
	Version string
}

// ServeWorker é o que `resqui mock-worker` roda: Serve com as opções da chamada.
func ServeWorker(ctx context.Context, in io.Reader, out io.Writer, o WorkerOptions) error {
	runtime.GOMAXPROCS(maxProcs)
	debug.SetMemoryLimit(gcMemoryLimit)
	debug.SetMaxStack(maxGoStack)
	go watchMemory(maxMemory, watchdogInterval, func() {
		// Sem defer nem log: a memória está no teto, e o pai lê o código de
		// saída.
		os.Exit(exitCodeMemory)
	})
	prepareWorker(ctx)
	// O fim da entrada encerra o processo na hora, no meio do que ele
	// estiver fazendo: não há a quem responder.
	return serve(ctx, watchInputEOF(in, func() { os.Exit(0) }), out, o.Version)
}

// watchInputEOF lê in numa goroutine à parte, entrega o que leu pelo
// leitor devolvido e chama acabou quando in chega ao fim. O laço do
// protocolo só leria a entrada entre duas mensagens: preso numa chamada
// nativa — um stringify quadrático de array aninhado, que o Interrupt não
// alcança e que não chega ao teto de memória —, o trabalhador de um Resqui
// morto por kill -9 ficava vivo, órfão e gastando CPU, porque o pai que o
// mataria pelo prazo já não existe (medido: mais de 30 s a 180% de CPU).
// O pai nunca fecha a entrada esperando resposta: fechar é sempre "acabou".
func watchInputEOF(in io.Reader, finished func()) io.Reader {
	pr, pw := io.Pipe()
	go func() {
		_, err := io.Copy(pw, in)
		pw.CloseWithError(err)
		finished()
	}()
	return pr
}

// watchMemory lê a memória do processo a cada intervalo e chama estourou
// quando ela passa de limite. Lê o que o runtime do Go mapeou (menos o que
// já devolveu ao sistema), e não o RSS: assim pega uma alocação gigante
// antes de as páginas serem tocadas. O Interrupt do goja não serve aqui —
// ele não entra em código nativo, e é dentro dele que um stringify ou um
// bind encadeado aloca.
func watchMemory(limit uint64, interval time.Duration, onOOM func()) {
	samples := []metrics.Sample{
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for range t.C {
		metrics.Read(samples)
		total, released := samples[0].Value.Uint64(), samples[1].Value.Uint64()
		if total > released && total-released > limit {
			onOOM()
			return
		}
	}
}

// servir é o laço do protocolo, sem o vigia: os testes o rodam no processo
// com código benigno.
func serve(ctx context.Context, in io.Reader, out io.Writer, ver string) error {
	outBuf := bufio.NewWriter(out)
	write := func(m workerMessage) error {
		line, err := responseLine(m)
		if err != nil {
			return err
		}
		if _, err := outBuf.Write(line); err != nil {
			return err
		}
		return outBuf.Flush()
	}
	if err := write(workerMessage{T: msgHello, Proto: ProtocolVersion, Versao: ver}); err != nil {
		return err
	}

	input := bufio.NewScanner(in)
	input.Buffer(make([]byte, 0, 64<<10), maxParentLine)
	var m *engine
	for input.Scan() {
		if ctx.Err() != nil {
			return nil
		}
		var msg parentMessage
		if err := json.Unmarshal(input.Bytes(), &msg); err != nil {
			return fmt.Errorf("ler mensagem do supervisor: %w", err) //i18n:keep sai só na saída de erro do trabalhador, lida no log em português
		}
		resp := workerMessage{T: msg.T, ID: msg.ID}
		var fatal error
		switch msg.T {
		case msgLoad:
			resp.T = msgLoaded
			m, resp.Erros, fatal = loadEngine(msg.Sources, msg.Estado)
		case msgCall:
			resp.T = msgResponse
			if m == nil {
				resp.Error = &workerError{Kind: errKindNoMock}
				break
			}
			var r callResult
			r, fatal = m.call(msg.Mock, msg.Req, msg.Con)
			resp.Res, resp.Error, resp.Logs, resp.Stream, resp.Pendente = r.res, r.failure, r.done.logs, r.stream, r.pending
			resp.Acoes, resp.Descartados, resp.Mais = r.done.actions, r.done.discarded, r.done.more
		case msgEvents:
			resp.T = msgDone
			if m == nil {
				// Sem programa, não há closure a chamar: os eventos são de
				// uma carga que já se foi.
				break
			}
			var r batchResult
			r, fatal = m.handleEvents(msg.Eventos)
			resp.Acoes, resp.Logs, resp.Adiados = r.done.actions, r.done.logs, r.deferred
			resp.Descartados, resp.Mais = r.done.discarded, r.done.more
		case msgState:
			if m == nil {
				resp.JSON = "{}"
				break
			}
			resp.JSON, resp.Error, fatal = m.snapshot()
		case msgCheck:
			resp.T = msgChecked
			resp.Erros = checkSyntaxAll(msg.Codigos)
		default:
			return fmt.Errorf("mensagem desconhecida do supervisor: %q", msg.T) //i18n:keep sai só na saída de erro do trabalhador, lida no log em português
		}
		if err := write(resp); err != nil {
			return err
		}
		if fatal != nil {
			return fatal
		}
	}
	return input.Err()
}

// errLineTooLarge é a resposta que não coube na linha nem depois de
// responseLine tirar dela o que podia: o trabalhador sai, e o pai trata
// como morte (o 1011 das conexões), em vez de seguir dessincronizado.
var errLineTooLarge = errors.New("a resposta não cabe na linha do protocolo") //i18n:keep sai só na saída de erro do trabalhador, lida no log em português

// responseLine serializa m dentro de maxWorkerLine preservando
// sempre as ações (sem elas pai e trabalhador ficariam dessincronizados).
// Quando não cabe, descarta em ordem: logs; corpos das respostas (com erro de
// corpo); ambos; e, em fluxo, headers (registrados em SemCabecalhos). Para
// estado, devolve erro de estado grande. Se nem assim couber, retorna
// errLineTooLarge e o trabalhador sai.
func responseLine(m workerMessage) ([]byte, error) {
	line, err := jsonLine(m)
	if err != nil || len(line) <= maxWorkerLine {
		return line, err
	}
	if m.T == msgState {
		return jsonLine(workerMessage{T: m.T, ID: m.ID, Error: &workerError{Kind: errKindState, Code: stateCodeTooLarge}})
	}
	noLogs := m
	noLogs.Logs = nil
	noBody := m
	if noBody.Res != nil {
		noBody.Res, noBody.Error = nil, &workerError{Kind: errKindResponse, Code: rejectBody}
	}
	noBody.Acoes = slices.Clone(m.Acoes)
	for i := range noBody.Acoes {
		if a := &noBody.Acoes[i]; a.A == actionRespond && a.Res != nil {
			a.Res, a.Error = nil, &workerError{Kind: errKindResponse, Code: rejectBody}
		}
	}
	stripped := noBody
	stripped.Logs = nil
	attempts := []workerMessage{noLogs, noBody, stripped}
	if m.Stream != nil && len(m.Stream.Headers) > 0 {
		// A conexão abre sem os headers, mas o pai fica sabendo e deixa o
		// registro (SemCabecalhos): sumir com eles em silêncio deixaria quem
		// escreveu o mock procurando por que o Content-Type ou o
		// Cache-Control não chegaram.
		noHeaders := stripped
		f := *m.Stream
		f.Headers = [][2]string{}
		noHeaders.Stream = &f
		noHeaders.SemCabecalhos = len(m.Stream.Headers)
		attempts = append(attempts, noHeaders)
	}
	for _, attempt := range attempts {
		if line, err = jsonLine(attempt); err != nil || len(line) <= maxWorkerLine {
			return line, err
		}
	}
	return nil, errLineTooLarge
}

// motor é o runtime de uma coleção: o prelúdio, os handle de cada mock e o
// ctx.state que eles dividem. Vive até a próxima carga.
type engine struct {
	vm      *goja.Runtime
	prelude struct {
		seed, call, respond, describe, logs, state goja.Callable
		// Os dos fluxos e dos temporizadores (worker_flow.go).
		beginBatch, event, failed, endCall, timersOf, forgetCall, hasPendingClose, drainOne, batchFull, actions goja.Callable
	}
	// pendentes são os handle async cuja promessa espera um temporizador que
	// eles armaram, pela identidade do pedido (con).
	pending map[uint64]pendingCall
	// jejum é, por fila de trabalho das conversas de lote (respostas,
	// onClose, eventos), quantas conversas seguidas ela terminou com
	// trabalho esperando sem começar nada: decide a ordem das filas na
	// próxima (fila, em worker_flow.go). É do runtime: código novo
	// começa do zero.
	starvation [numQueues]int
	// handles são as funções handle de cada mock, como valores do runtime.
	handles map[string]goja.Value
	// fontes guarda o nome com que cada mock foi compilado, para achar no
	// rastro de uma exceção a linha que é dele.
	sources map[string]string
	// codigos é o código de cada mock como a pessoa o escreveu, pelo nome
	// da fonte: é sobre ele que a posição de um erro é contada.
	codes map[string]string
	// falhas são os mocks que não carregaram; chamá-los devolve o erro.
	failures map[string]*workerError
}

// newRuntime cria o runtime cru, com as travas que valem para todo código
// de mock: pilha de JavaScript limitada, eval e new Function sem mapas de
// fonte (o parser do goja leria do disco o arquivo de um
// //# sourceMappingURL) e sem o GoError que o goja deixa no global.
func newRuntime() *goja.Runtime {
	vm := goja.New()
	vm.SetMaxCallStackSize(jsStackLimit)
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	_ = vm.GlobalObject().Delete("GoError")
	return vm
}

// compilar é o único caminho de fonte para programa: Parse com os mapas de
// fonte desligados, e não goja.Compile, que não aceita a opção.
func compile(name, src string) (*goja.Program, error) {
	ast, err := goja.Parse(name, src, parser.WithDisableSourceMaps)
	if err != nil {
		return nil, err
	}
	return goja.CompileAST(ast, false)
}

// O código de cada mock roda embrulhado numa função em modo estrito, que
// devolve o handle que ele declarou: os nomes de um mock não vazam para o
// global nem colidem com os de outro. A posição de um erro no programa
// embrulhado volta ao código da pessoa pelo deslocamento em bytes, menos o
// tamanho do prefixo (mockPosition).
const (
	mockPrefix = "(function(){\"use strict\";\n"
	mockSuffix = "\n;return typeof handle === \"function\" ? handle : undefined;})()"
)

// carregar monta um runtime novo com o prelúdio, o estado inicial e o código
// de cada fonte, dentro do prazo da carga. O erro de uma fonte não impede as
// outras: o mock que falhou responde o erro dele, e os outros funcionam.
func loadEngine(sources []programSource, seed string) (m *engine, failures []workerError, fatal error) {
	m = &engine{vm: newRuntime(), handles: map[string]goja.Value{}, pending: map[uint64]pendingCall{},
		sources: map[string]string{}, codes: map[string]string{}, failures: map[string]*workerError{}}
	startTime := time.Now()
	remaining := func() time.Duration { return loadTimeout - time.Since(startTime) }

	if err := m.withTimeout(remaining(), m.buildPrelude); err != nil {
		return nil, nil, fmt.Errorf("montar o prelúdio: %w", err) //i18n:keep sai só na saída de erro do trabalhador, lida no log em português
	}
	if err := m.seed(seed, remaining()); err != nil {
		// O estado inicial é conferido ao salvar; se mesmo assim não
		// carregar, cada mock responde o motivo.
		for _, f := range sources {
			m.failures[f.ID] = err
		}
	}
	for i, f := range sources {
		if m.failures[f.ID] != nil {
			continue
		}
		name := "mock" + strconv.Itoa(i)
		m.sources[f.ID] = name
		m.codes[name] = f.Code
		if remaining() <= 0 {
			m.failures[f.ID] = &workerError{Kind: errKindTimeout}
			continue
		}
		prog, failure := compileMock(name, f.Code)
		if failure != nil {
			m.failures[f.ID] = failure
			continue
		}
		err := m.withTimeout(remaining(), func() error {
			v, err := m.vm.RunProgram(prog)
			if err != nil {
				failure = m.describeError(err, name)
				return nil
			}
			if _, ok := goja.AssertFunction(v); ok {
				m.handles[f.ID] = v
			} else {
				failure = &workerError{Kind: errKindNoHandle}
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		if failure != nil {
			m.failures[f.ID] = failure
		}
	}
	for _, f := range sources {
		if e := m.failures[f.ID]; e != nil {
			copied := *e
			copied.ID = f.ID
			failures = append(failures, copied)
		}
	}
	return m, failures, nil
}

// buildPrelude roda o prelúdio e guarda as funções que ele devolve. O host
// que ele recebe é um objeto de funções que devolvem valores primitivos;
// nenhum valor Go entra, e o host fica na closure do prelúdio, fora do
// alcance do código do mock.
func (m *engine) buildPrelude() error {
	prog, err := compile("preludio", preludeSource)
	if err != nil {
		return err
	}
	factory, err := m.vm.RunProgram(prog)
	if err != nil {
		return err
	}
	create, ok := goja.AssertFunction(factory)
	if !ok {
		return errors.New("o prelúdio não é uma função") //i18n:keep sai só na saída de erro do trabalhador, lida no log em português
	}
	host := m.vm.NewObject()
	for name, fn := range map[string]func(goja.FunctionCall) goja.Value{
		"fake": m.hostFake, "uuid": m.hostUUID,
		"bytes": m.hostBytes, "base64": m.hostBase64, "motivo": m.hostMotivo,
	} {
		if err := host.Set(name, fn); err != nil {
			return err
		}
	}
	limits, err := json.Marshal(map[string]int{
		"texto": maxText, "itens": maxItems, "corpo": maxOutputBody,
		"cabecalhos": maxOutputHeaders, "valorCabecalho": maxHeaderValue,
		"atraso": maxDelayMS, "estado": maxStateBytes, "logs": maxLogs, "log": maxLogBytes,
		"mensagem": maxMessage, "profundidade": maxDepth,
		"acoes": maxActions, "bytesAcoes": maxActionBytes, "enviosPorConexao": maxSendsPerConnection,
		"corteAcoes": batchActionsThreshold, "corteBytes": batchBytesThreshold, "corteEnvios": batchSendsThreshold,
		"mensagemFluxo": maxStreamMessage, "campoSSE": maxSSEField, "comentario": maxComment,
		"minRetry": minRetry, "maxRetry": maxRetry, "motivo": maxCloseReason,
		"temporizadores": maxTimers, "temporizadoresPorDono": maxTimersPerOwner,
		"minTimeout": int(minTimeout / time.Millisecond), "minIntervalo": int(minInterval / time.Millisecond),
	})
	if err != nil {
		return err
	}
	v, err := create(goja.Undefined(), host, m.vm.ToValue(string(limits)))
	if err != nil {
		return err
	}
	obj := v.ToObject(m.vm)
	for name, dst := range map[string]*goja.Callable{
		"semear": &m.prelude.seed, "chamar": &m.prelude.call, "responder": &m.prelude.respond,
		"descrever": &m.prelude.describe, "logs": &m.prelude.logs, "estado": &m.prelude.state,
		"comecarLote": &m.prelude.beginBatch, "evento": &m.prelude.event, "falhou": &m.prelude.failed,
		"fimDaChamada": &m.prelude.endCall, "temporizadoresDe": &m.prelude.timersOf,
		"esquecerChamada": &m.prelude.forgetCall, "restaAFechar": &m.prelude.hasPendingClose, "drenarUm": &m.prelude.drainOne,
		"loteCheio": &m.prelude.batchFull, "acoes": &m.prelude.actions,
	} {
		fn, ok := goja.AssertFunction(obj.Get(name))
		if !ok {
			return fmt.Errorf("o prelúdio não devolveu %s", name) //i18n:keep sai só na saída de erro do trabalhador, lida no log em português
		}
		*dst = fn
	}
	return nil
}

// hostFake é ctx.fake: as variáveis dinâmicas do Postman, com ou sem o $.
// O gerador sem Rand próprio usa a fonte global, segura entre goroutines.
func (m *engine) hostFake(call goja.FunctionCall) goja.Value {
	name := call.Argument(0).String()
	var g variable.Generator
	v, ok := g.Generate(name)
	if !ok {
		// TypeError do próprio runtime, e não vm.NewGoError: este penduraria
		// o erro de Go no objeto, e por ele o código alcançaria o host.
		panic(m.vm.NewTypeError("ctx.fake: unknown name %q", name))
	}
	return m.vm.ToValue(v)
}

// hostUUID é ctx.uuid: um UUID v4, da biblioteca padrão.
func (m *engine) hostUUID(goja.FunctionCall) goja.Value {
	return m.vm.ToValue(uuid.NewV4().String())
}

// semear põe o estado inicial no ctx.state.
func (m *engine) seed(seed string, timeout time.Duration) *workerError {
	var failure *workerError
	err := m.withTimeout(timeout, func() error {
		if _, err := m.prelude.seed(goja.Undefined(), m.vm.ToValue(seed)); err != nil {
			failure = m.describeError(err, "")
			if failure.Kind == errKindJS {
				failure.Kind = errKindState
			}
		}
		return nil
	})
	if err != nil {
		return &workerError{Kind: errKindInternal}
	}
	return failure
}

// withTimeout roda fn com o Interrupt armado para depois de prazo, e o desarma
// no fim — esperando o temporizador que já disparou, para que o Interrupt
// atrasado não caia na chamada seguinte. Um pânico em fn vira errInternal.
func (m *engine) withTimeout(timeout time.Duration, fn func() error) (err error) {
	if timeout <= 0 {
		timeout = time.Millisecond
	}
	fired := make(chan struct{})
	t := time.AfterFunc(timeout, func() {
		m.vm.Interrupt(errTimeout)
		close(fired)
	})
	defer func() {
		if !t.Stop() {
			<-fired
		}
		m.vm.ClearInterrupt()
		if p := recover(); p != nil {
			err = fmt.Errorf("%w: %v", errInternal, p) //i18n:keep sai só na saída de erro do trabalhador, lida no log em português
		}
	}()
	return fn()
}

// callResult é o que uma chamada de handle produz: a resposta, a
// abertura de um fluxo, a promessa pendente ou o erro — um deles —, mais o
// fim da conversa (as ações e os logs).
type callResult struct {
	res     *handlerOutput
	stream  *streamOutput
	pending bool
	failure *workerError
	done    conversationEnd
}

// Como termina a conversa de um pedido (o endCall do prelúdio).
const (
	modeImmediate = "imediato"
	modeStream    = "fluxo"
	modePending   = "pendente"
	modeFailed    = "falhou"
)

// chamar roda o handle do mock para o req (texto JSON) e devolve a resposta
// normalizada — ou a abertura de um fluxo, ou a promessa que espera um
// temporizador, ou o erro —, com as ações e o registro de ctx.log. con é a
// identidade que o pai deu ao pedido: vira a da conexão, se o handle abrir
// um fluxo, e a do handle pendente, se a promessa dele esperar um
// temporizador; o pai nunca manda 0. fatal não nulo pede que o trabalhador
// saia depois de responder.
func (m *engine) call(mockID, req string, con uint64) (r callResult, fatal error) {
	if con == 0 {
		r.failure = &workerError{Kind: errKindInternal}
		return r, nil
	}
	if e := m.failures[mockID]; e != nil {
		copied := *e
		r.failure = &copied
		return r, nil
	}
	handle, ok := m.handles[mockID]
	if !ok {
		r.failure = &workerError{Kind: errKindNoMock}
		return r, nil
	}
	name := m.sources[mockID]
	mode := modeImmediate
	err := m.withTimeout(callTimeout, func() error {
		v, err := m.prelude.call(goja.Undefined(), handle, m.vm.ToValue(req), m.vm.ToValue(con))
		if err != nil {
			r.failure = m.describeError(err, name)
			return nil
		}
		if p, ok := pendingPromise(v); ok {
			if !m.hasTimer(con) {
				// Nada que esta chamada armou pode resolvê-la: é o erro na
				// hora, e não 60 s de espera.
				r.failure = &workerError{Kind: errKindPending}
				return nil
			}
			m.pending[con] = pendingCall{promise: p, name: name}
			r.pending, mode = true, modePending
			return nil
		}
		if v, r.failure = m.resolvePromise(v); r.failure != nil {
			return nil
		}
		r.res, r.stream, r.failure = m.respondValue(v, con, name, false)
		if r.stream != nil {
			mode = modeStream
		}
		return nil
	})
	if err != nil {
		return callResult{failure: &workerError{Kind: errKindInternal}}, err
	}
	if r.failure != nil {
		mode = modeFailed
	}
	// O handle foi a chamada desta conversa, e outra não cabe nela: com o
	// prazo inteiro que toda chamada tem, um onClose ou o toJSON da resposta
	// de um handle pendente passaria da espera do pai (callTimeout mais a
	// tolerância) e ele mataria o trabalhador honesto; com só o que sobrasse
	// ao handle, seriam interrompidos sem culpa. Ficam para o lote seguinte,
	// que o pai pede na hora (mais) e que os roda na vez que o jejum der à
	// fila deles — com tudo zerado, antes de qualquer evento. O chamar não
	// mexe no jejum (fila, em worker_flow.go).
	r.done, err = m.closeConversation(con, mode, newHandleConversation(m))
	if err != nil {
		return callResult{failure: &workerError{Kind: errKindInternal}}, err
	}
	return r, nil
}

// responderValor normaliza o valor do handle: a resposta comum ou a
// abertura de um fluxo (a conexão con). tardio é o valor de um handle async
// que só se resolveu depois, quando um fluxo não abre mais. Roda dentro do
// prazo de quem chama.
func (m *engine) respondValue(v goja.Value, con uint64, name string, late bool) (*handlerOutput, *streamOutput, *workerError) {
	text, err := m.prelude.respond(goja.Undefined(), v, m.vm.ToValue(con), m.vm.ToValue(late))
	if err != nil {
		return nil, nil, m.describeError(err, name)
	}
	return parseEnvelope(text.String())
}

// resolver trata o handle async: a promessa já resolvida vale pelo valor, a
// rejeitada pelo motivo e a pendente é erro (a que espera um temporizador
// do próprio handle chamar já separou). ExportType é o tipo interno do
// objeto, que o código não falsifica; Export só é chamado numa promessa (num
// objeto comum ele copiaria o grafo inteiro para o Go).
func (m *engine) resolvePromise(v goja.Value) (goja.Value, *workerError) {
	obj, ok := v.(*goja.Object)
	if !ok || obj.ExportType() != promiseType {
		return v, nil
	}
	p, ok := obj.Export().(*goja.Promise)
	if !ok {
		return v, nil
	}
	switch p.State() {
	case goja.PromiseStateFulfilled:
		return p.Result(), nil
	case goja.PromiseStateRejected:
		return nil, &workerError{Kind: errKindJS, Mensagem: m.errorText(p.Result())}
	default:
		return nil, &workerError{Kind: errKindPending}
	}
}

// maxEnvelope é o maior texto que o prelúdio escreve para uma resposta: o
// corpo de maxOutputBody unidades UTF-16 e os headers, cada unidade com
// até seis bytes no JSON.stringify (um caractere de controle, um surrogate
// sozinho), e folga para o resto. Não é a linha do protocolo — o envelope
// nunca sai do trabalhador assim: o corpo que os escapes incham vai na linha
// em base64 (handlerOutput.MarshalJSON). Com o teto da linha aqui, um
// corpo honesto de 1,5 MiB de caracteres de controle virava "o handle tem de
// devolver um objeto".
const maxEnvelope = 6*(maxOutputBody+maxOutputHeaders*(256+maxHeaderValue)) + 64<<10

// parseEnvelope decodifica o envelope do prelúdio num tipo fechado: a
// resposta comum ou a abertura de um fluxo. Um envelope fora da forma (um
// mock que adulterou o JSON.stringify do prelúdio pelo Array.prototype, por
// exemplo) é resposta inválida.
func parseEnvelope(text string) (*handlerOutput, *streamOutput, *workerError) {
	var env struct {
		Res    *handlerOutput `json:"res"`
		Stream *streamOutput  `json:"fluxo"`
		Recusa string         `json:"recusa"`
		Valor  string         `json:"valor"`
	}
	if len(text) > maxEnvelope || json.Unmarshal([]byte(text), &env) != nil {
		return nil, nil, &workerError{Kind: errKindResponse, Code: rejectObject}
	}
	if env.Recusa != "" {
		return nil, nil, &workerError{Kind: errKindResponse, Code: env.Recusa, Valor: truncateUTF8(env.Valor, 256)}
	}
	if env.Stream != nil {
		return nil, env.Stream, nil
	}
	if env.Res == nil {
		return nil, nil, &workerError{Kind: errKindResponse, Code: rejectObject}
	}
	return env.Res, nil, nil
}

// instantaneo devolve ctx.state em texto JSON, com o teto de maxStateBytes em
// bytes. O prelúdio confere o teto em unidades de UTF-16, antes de
// materializar o texto; aqui ele é conferido de novo em bytes UTF-8, que é o
// que viaja ('€' é uma unidade e três bytes). As falhas levam um Code do
// estado atual (codigoEstado*): o estado inicial é outro assunto.
func (m *engine) snapshot() (state string, failure *workerError, fatal error) {
	err := m.withTimeout(callTimeout, func() error {
		v, err := m.prelude.state(goja.Undefined())
		switch {
		case err != nil:
			failure = m.describeError(err, "")
			if failure.Kind == errKindJS {
				failure.Kind, failure.Code = errKindState, stateCodeUnserializable
			}
		case goja.IsNull(v) || goja.IsUndefined(v):
			failure = &workerError{Kind: errKindState, Code: stateCodeTooLarge}
		default:
			state = v.String()
			if len(state) > maxStateBytes {
				state, failure = "", &workerError{Kind: errKindState, Code: stateCodeTooLarge}
			}
		}
		return nil
	})
	if err != nil {
		return "", &workerError{Kind: errKindInternal}, err
	}
	return state, failure, nil
}

// describeError classifica o erro de uma chamada ao runtime. nome é o da
// fonte do mock, para a posição do erro ser a do código dele, nas
// coordenadas do editor; "" quando a chamada não é de um mock.
func (m *engine) describeError(err error, name string) *workerError {
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		return &workerError{Kind: errKindTimeout}
	}
	var overflow *goja.StackOverflowError
	if errors.As(err, &overflow) {
		e := &workerError{Kind: errKindJS, Mensagem: "RangeError: Maximum call stack size exceeded"}
		e.Linha, e.Coluna = stackPosition(overflow.Stack(), name, m.codes[name])
		return e
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		e := &workerError{Kind: errKindJS, Mensagem: m.errorText(ex.Value())}
		e.Linha, e.Coluna = stackPosition(ex.Stack(), name, m.codes[name])
		return e
	}
	var syntaxErr *goja.CompilerSyntaxError
	var list parser.ErrorList
	if errors.As(err, &syntaxErr) || errors.As(err, &list) {
		return compileError(err, name, m.codes[name])
	}
	return &workerError{Kind: errKindInternal}
}

// errorText escreve o valor lançado pelo descrever do prelúdio, que roda
// dentro do prazo: um getter de message que não termina é interrompido.
func (m *engine) errorText(v goja.Value) (text string) {
	defer func() {
		if recover() != nil {
			text = "Error"
		}
	}()
	if v == nil {
		return "Error"
	}
	t, err := m.prelude.describe(goja.Undefined(), v)
	if err != nil {
		return "Error"
	}
	return truncateUTF8(t.String(), maxMessage)
}

// stackPosition acha no rastro o primeiro quadro do código do mock e
// devolve a posição dele nas coordenadas do editor (editorPosition). codigo
// é o que a pessoa escreveu, sem o embrulho; sem quadro do mock, ou sem
// posição no quadro, a posição é 0/0.
func stackPosition(stack []goja.StackFrame, name, code string) (line, col int) {
	if name == "" {
		return 0, 0
	}
	for i := range stack {
		if stack[i].SrcName() == name {
			p := stack[i].Position()
			if p.Line < 1 {
				return 0, 0
			}
			source := mockPrefix + code + mockSuffix
			return mockPosition(code, gojaOffset(source, p.Line, p.Column))
		}
	}
	return 0, 0
}

// mockPosition leva um deslocamento em bytes no programa embrulhado para a
// posição do editor no código da pessoa. Um ponto no prefixo vai para o
// começo do código e um no sufixo para o fim dele: o embrulho não é da
// pessoa, e a borda é o que mais perto dele ela escreveu.
func mockPosition(code string, offset int) (line, col int) {
	return editorPosition(code, offset-len(mockPrefix))
}

// gojaOffset desfaz a posição que o goja dá (linha e coluna a partir
// de 1, ver file.File.Position) num deslocamento em bytes em fonte, pelas
// regras de linha do goja: quebram "\r\n" (uma só), "\r" sozinho, "\n",
// U+2028 e U+2029, e a coluna conta bytes. Uma posição além do fim fica no
// fim.
func gojaOffset(src string, line, col int) int {
	start := 0
	for l := 1; l < line; l++ {
		p := nextGojaLine(src[start:])
		if p < 0 {
			return len(src)
		}
		start += p
	}
	return min(start+max(col, 1)-1, len(src))
}

// nextGojaLine é o deslocamento em bytes do começo da linha seguinte
// em s, ou -1 quando s não tem quebra: o mesmo que o findNextLineStart do
// pacote file do goja, que o parser usa para numerar as linhas.
func nextGojaLine(s string) int {
	for i, r := range s {
		switch r {
		case '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				return i + 2
			}
			return i + 1
		case '\n':
			return i + 1
		case '\u2028', '\u2029':
			return i + utf8.RuneLen(r)
		}
	}
	return -1
}

// editorPosition é a posição, nas coordenadas do editor da tela, do ponto
// que está deslocamento bytes depois do começo de codigo. É o contrato de
// toda posição de erro de um mock com código (no Testar, no servidor de
// mock e na conferência de sintaxe da geração), porque é a tela que a
// marca: o editor é um <textarea>, que separa as linhas só por "\n" (o
// navegador normaliza "\r\n" e "\r" sozinho para "\n") e conta a coluna em
// unidades UTF-16. Então:
//
//   - linha = 1 + quantas quebras há antes do ponto, sendo quebra "\r\n"
//     (uma só), "\r" sozinho ou "\n" — U+2028 e U+2029 não quebram, embora
//     o JavaScript os conte;
//   - coluna = 1 + quantas unidades UTF-16 há entre o começo da linha e o
//     ponto — um caractere fora do plano básico, como um emoji, conta 2;
//     um byte que não é UTF-8 válido conta 1, como o U+FFFD que o substitui.
//
// Um deslocamento antes do começo vale o começo, e um depois do fim vale o
// fim; um no meio de um caractere vale o começo dele.
func editorPosition(code string, offset int) (line, col int) {
	offset = min(max(offset, 0), len(code))
	for offset > 0 && offset < len(code) && !utf8.RuneStart(code[offset]) {
		offset--
	}
	line, startTime := 1, 0
	for i := 0; i < offset; i++ {
		switch code[i] {
		case '\r':
			line, startTime = line+1, i+1
		case '\n':
			// O '\n' de um "\r\n" já foi contado no '\r'.
			if i == 0 || code[i-1] != '\r' {
				line++
			}
			startTime = i + 1
		}
	}
	col = 1
	for _, r := range code[startTime:offset] {
		col += max(utf16.RuneLen(r), 1)
	}
	return line, col
}

// parserError é o primeiro erro do parser ou do compilador do goja — o
// primeiro é a causa; os outros costumam ser consequência.
type parserError struct {
	message string
	// deslocamento é o do erro no texto compilado, em bytes a partir de 0, e
	// fonte é o nome desse texto. Só valem com posicao.
	offset int
	source string
	hasPos bool
}

// firstParserError tira de err o primeiro erro do parser ou do
// compilador; ok é falso quando err não é nenhum dos dois.
func firstParserError(err error) (e parserError, ok bool) {
	var list parser.ErrorList
	var syntaxErr *goja.CompilerSyntaxError
	var filePath *file.File
	switch {
	case errors.As(err, &list) && len(list) > 0:
		e.message, e.offset, filePath = list[0].Message, list[0].Offset, list[0].File
	case errors.As(err, &syntaxErr):
		e.message, e.offset, filePath = syntaxErr.Message, syntaxErr.Offset, syntaxErr.File
	default:
		return e, false
	}
	if filePath != nil {
		e.source, e.hasPos = filePath.Name(), true
	}
	return e, true
}

// compileError traduz a falha do parser ou do compilador ao compilar o
// código de um mock (codigo, sem o embrulho) com o nome nome. A posição só
// sai quando o erro é desse texto.
func compileError(err error, name, code string) *workerError {
	e := &workerError{Kind: errKindSyntax, Mensagem: truncateUTF8(err.Error(), maxMessage)}
	if p, ok := firstParserError(err); ok {
		e.Mensagem = "SyntaxError: " + truncateUTF8(p.message, maxMessage)
		if p.hasPos && name != "" && p.source == name {
			e.Linha, e.Coluna = mockPosition(code, p.offset)
		}
	}
	return e
}

// conferir compila cada código, sem rodar nada, e devolve os erros de
// sintaxe com o índice de cada um. Compilar com o mesmo embrulho da carga é
// o que garante que o código que passa aqui é o que carrega depois.
func checkSyntaxAll(codes []string) []workerError {
	var errs []workerError
	for i, code := range codes {
		if e := checkOneSyntax(code); e != nil {
			e.Indice = i
			errs = append(errs, *e)
		}
	}
	return errs
}

// checkOneSyntax compila um código sem rodá-lo.
func checkOneSyntax(code string) *workerError {
	_, e := compileMock("mock", code)
	return e
}

// compileMock compila o código de um mock no embrulho. O parser também é
// código nativo sobre entrada hostil: um pânico dele vira erro de sintaxe
// sem posição.
func compileMock(name, code string) (prog *goja.Program, e *workerError) {
	defer func() {
		if p := recover(); p != nil {
			prog, e = nil, &workerError{Kind: errKindSyntax, Mensagem: "SyntaxError"}
		}
	}()
	prog, err := compile(name, mockPrefix+code+mockSuffix)
	if err != nil {
		e := compileError(err, name, code)
		// O parser só falhou no sufixo do embrulho: a posição e a mensagem
		// dele (um ';' ou um ')' que a pessoa não escreveu) apontariam para
		// depois do fim do código. A conferência é pelo deslocamento, e não
		// pela linha: o parser conta um '\r' sozinho e o U+2028 como quebra
		// de linha, e um erro no meio de um código com eles passaria da
		// última linha contada por '\n'.
		if p, ok := firstParserError(err); ok && p.hasPos && p.offset >= len(mockPrefix)+len(code) {
			if alone := standaloneCodeError(name, code); alone != nil {
				return nil, alone
			}
			// O código terminou sem fechar uma função, um bloco ou uma
			// expressão: o erro vai para o fim do que a pessoa escreveu, com
			// a mensagem do pai (syntaxCodeEOF).
			e.Linha, e.Coluna = endOfCode(code)
			e.Code, e.Mensagem = syntaxCodeEOF, "SyntaxError"
		}
		return nil, e
	}
	return prog, nil
}

// standaloneCodeError compila o código fora do embrulho, só para achar a
// causa de um erro que o parser só viu no sufixo. Um '}' ou um ')' a mais
// no fim do código fecha o embrulho antes da hora, e o erro do código
// sozinho aponta para ele, na posição da pessoa. Devolve nil quando o código
// sozinho também só falha no fim (falta fechar alguma coisa, que é o caso
// comum) ou falha por um return no topo, que o embrulho permite.
func standaloneCodeError(name, code string) *workerError {
	_, err := goja.Parse(name, code, parser.WithDisableSourceMaps)
	if err == nil {
		return nil
	}
	p, ok := firstParserError(err)
	if !ok || !p.hasPos || p.message == "Illegal return statement" ||
		p.offset >= len(strings.TrimRightFunc(code, unicode.IsSpace)) {
		return nil
	}
	line, col := editorPosition(code, p.offset)
	return &workerError{Kind: errKindSyntax, Mensagem: "SyntaxError: " + truncateUTF8(p.message, maxMessage),
		Linha: line, Coluna: col}
}

// endOfCode é a posição, nas coordenadas do editor, logo depois do
// último caractere do código que não é espaço: onde falta o que fecharia a
// construção aberta.
func endOfCode(code string) (line, col int) {
	return editorPosition(code, len(strings.TrimRightFunc(code, unicode.IsSpace)))
}

// truncateUTF8 corta s em até n bytes sem partir um caractere.
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// utf8RuneStart diz se o byte começa um caractere em UTF-8.
func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }
