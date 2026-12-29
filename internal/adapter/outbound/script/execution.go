package script

import (
	"context"
	"encoding/json"
	"errors"
	"runtime/debug"
	"strings"
	"time"

	"github.com/dop251/goja"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// errSkip é o valor com que skipRequest interrompe o runtime. Interromper é
// o único jeito de parar o script NA HORA, sem que um try/catch dele engula a
// parada — que é o que pm.execution.skipRequest() faz no Postman.
var errSkip = errors.New("pm.execution.skipRequest")

// errCollect interrompe a função de coleta que passou do prazo dela. É só o
// valor da interrupção: quem chega à tela é a mensagem de scriptFailure.
var errCollect = errors.New("coleta do resultado do script") //i18n:keep valor de interrupção interno, nunca mostrado

// execution é uma execução de script: o que a goroutine dela precisa para
// rodar e o que as funções do host precisam enquanto ela roda.
type execution struct {
	eng *Engine
	ctx context.Context
	// locale é o das mensagens que o sandbox escreve; vai também ao
	// bootstrap, que escolhe por ele o dicionário das mensagens do lado
	// JavaScript.
	locale i18n.Locale

	// Preparado por quem chamou Run, ANTES de a goroutine nascer, e imutável
	// dali em diante. A goroutine pode sobreviver a Run (execução abandonada),
	// então não pode guardar nada que quem chamou ainda vá alterar: as fatias
	// de Input viram texto aqui e não são mais tocadas.
	event   string
	label   string // o nome como veio, para log
	name    string // o nome como aparece no rastro de pilha
	code    string
	data    string // o contexto da execução, em JSON
	body    string // o corpo da resposta, à parte do JSON
	timeout time.Duration

	vm   *goja.Runtime
	loop *eventLoop
	out  *Output

	// Construtores de erro guardados antes de o script rodar: se ele trocar o
	// Error global, as funções do host continuam lançando o Error de verdade.
	ctorError, ctorType, ctorRange goja.Value

	sends            int
	cookieOps        int
	consoleTruncated bool

	// requestJSON é pm.request como o script o deixou, no JSON do próprio
	// bootstrap. A cadeia o entrega ao script seguinte sem passar pelos tipos
	// de Go, que guardam só parte da URL decomposta.
	requestJSON []byte

	// internalReason e internalStack descrevem uma falha do próprio sandbox
	// para o log, sem o texto que pode ter vindo do script.
	internalReason string
	internalStack  string
}

// jsContext é o que o bootstrap recebe como `dadosJSON`.
type jsContext struct {
	Event    string          `json:"evento"`
	Info     Info            `json:"info"`
	Request  json.RawMessage `json:"request"`
	Response *Response       `json:"response"`
	Cookies  []Cookie        `json:"cookies"`
	Scopes   Scopes          `json:"escopos"`
	Limits   jsLimits        `json:"limites"`
	Locale   i18n.Locale     `json:"idioma"`
}

// prepare serializa o contexto. Devolve falso, com o erro já em out, quando o
// que veio de quem chamou não é serializável.
func (ex *execution) prepare(in Input, prevRequest []byte) bool {
	c := jsContext{Event: in.Event, Info: in.Info, Cookies: in.Cookies, Scopes: in.Scopes, Limits: bootstrapLimits, Locale: ex.locale}
	if prevRequest != nil {
		c.Request = prevRequest
	} else {
		b, err := json.Marshal(in.Request)
		if err != nil {
			ex.internalFailure("serializar a requisição", "serializar a requisição: %v", err)
			return false
		}
		c.Request = b
	}
	if in.Response != nil {
		// O corpo vai fora do JSON: pode ter megabytes, e passar por
		// JSON.stringify de um lado e JSON.parse do outro custaria tempo e
		// memória para entregar o mesmo texto.
		r := *in.Response
		ex.body, r.Body = r.Body, ""
		c.Response = &r
	}
	b, err := json.Marshal(c)
	if err != nil {
		ex.internalFailure("serializar o contexto", "serializar o contexto do script: %v", err)
		return false
	}
	ex.data = string(b)
	return true
}

// run é a execução propriamente dita, na goroutine dona do runtime.
func (ex *execution) run() {
	started := time.Now()
	out := ex.out
	defer func() { out.Duration = time.Since(started) }()
	// Uma função nativa nossa que entre em pânico com algo que não seja valor
	// do goja atravessaria o runtime e derrubaria o servidor. O sandbox é o
	// último lugar onde isso pode ser contido.
	defer func() {
		if r := recover(); r != nil {
			// O valor do pânico não vai para a mensagem nem para o log: pode
			// carregar texto do script. A pilha de Go diz onde foi.
			ex.internalStack = string(debug.Stack())
			ex.internalFailure("pânico numa função do sandbox", "falha interna do sandbox")
		}
	}()

	// A compilação vem antes de qualquer runtime existir: um erro de sintaxe
	// não custa nada além do parser.
	program, syntaxErr := compileScript(ex.name, ex.code, ex.locale)
	if syntaxErr != nil {
		out.Err = syntaxErr
		return
	}

	ex.vm = newRuntime()
	ex.loop = newEventLoop(ex.ctx, ex.vm)
	collect, err := ex.setup()
	if err != nil {
		ex.internalFailure("montar o sandbox", "montar o sandbox: %v", err)
		return
	}

	// Promises rejeitadas sem ninguém tratando. No Node isso derruba o
	// processo; no script, vira erro de execução, como qualquer throw.
	unhandled := map[*goja.Promise]struct{}{}
	ex.vm.SetPromiseRejectionTracker(func(p *goja.Promise, op goja.PromiseRejectionOperation) {
		if op == goja.PromiseRejectionReject {
			unhandled[p] = struct{}{}
		} else {
			delete(unhandled, p)
		}
	})

	var main *goja.Promise
	err = ex.withWatchdog(func() error {
		val, err := ex.vm.RunProgram(program)
		if err != nil {
			return err
		}
		main, _ = val.Export().(*goja.Promise)
		return ex.loop.run()
	})

	var interrupted *goja.InterruptedError
	switch {
	case errors.As(err, &interrupted) && interrupted.Value() == errSkip:
		// Parada pedida pelo próprio script: não é erro.
	case errors.As(err, &interrupted), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		// O corpo do script pode ter lançado ANTES do prazo, deixando
		// temporizadores ou requisições pendentes que o seguraram até ali (no
		// Postman também: a execução só acaba quando os pendentes acabam). O
		// erro que explica o que houve é aquele, e não o prazo.
		var prior *ScriptError
		switch {
		case main != nil && main.State() == goja.PromiseStateRejected:
			prior = rejectionError(main.Result(), ex.name, ex.locale)
		case ex.loop.firstErr != nil:
			prior = runtimeError(ex.loop.firstErr, ex.name, ex.locale)
		}
		if prior != nil {
			if ex.timeout > 0 {
				prior.Message = i18n.T(ex.locale, "%s (depois do erro, temporizadores ou requisições pendentes mantiveram o script rodando até o prazo de %s)", prior.Message, ex.timeout)
			} else {
				prior.Message = i18n.T(ex.locale, "%s (depois do erro, temporizadores ou requisições pendentes mantiveram o script rodando até ele ser interrompido)", prior.Message)
			}
			out.Err = prior
			break
		}
		out.Err = &ScriptError{Kind: ErrTimeout, Name: "Error",
			Message: i18n.T(ex.locale, "o script não terminou em %s e foi interrompido", ex.timeout)}
		switch {
		case errors.Is(ex.ctx.Err(), context.Canceled):
			out.Err.Message = i18n.T(ex.locale, "a execução foi cancelada")
		case ex.timeout <= 0:
			// Sem prazo próprio, o que venceu foi o de quem chamou.
			out.Err.Message = i18n.T(ex.locale, "o script foi interrompido pelo prazo de quem o executou")
		}
	case err != nil:
		out.Err = runtimeError(err, ex.name, ex.locale)
	case main != nil && main.State() == goja.PromiseStateRejected:
		out.Err = rejectionError(main.Result(), ex.name, ex.locale)
	case ex.loop.firstErr != nil:
		// Exceção dentro de callback de temporizador ou de pm.sendRequest.
		out.Err = runtimeError(ex.loop.firstErr, ex.name, ex.locale)
	case main != nil && main.State() == goja.PromiseStatePending:
		// O laço esvaziou e a função principal ainda espera: nada mais pode
		// acontecer que a faça andar. O Postman ficaria parado até o prazo;
		// dizer logo o que houve é mais útil que esperar 30 segundos.
		out.Err = &ScriptError{Kind: ErrRuntime, Name: "Error",
			Message: i18n.T(ex.locale, "o script terminou esperando (await) uma promise que nunca é resolvida")}
	default:
		delete(unhandled, main)
		for p := range unhandled {
			out.Err = rejectionError(p.Result(), ex.name, ex.locale)
			out.Err.Message = i18n.T(ex.locale, "promise rejeitada sem tratamento: %s", out.Err.Message)
			break
		}
	}

	ex.collect(collect)
}

// withWatchdog roda f com um vigia que interrompe o JavaScript quando o prazo
// acaba. O vigia é uma goroutine com fim explícito, e não context.AfterFunc,
// porque depois de f nós mesmos ainda chamamos o runtime (a coleta): é
// preciso SABER que ninguém mais vai chamar Interrupt antes de limpar a marca
// de interrupção.
func (ex *execution) withWatchdog(f func() error) error {
	release, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ex.ctx.Done():
			ex.vm.Interrupt(ex.ctx.Err())
		case <-release:
		}
	}()
	defer func() {
		close(release)
		<-stopped
		ex.vm.ClearInterrupt()
	}()
	return f()
}

// setup instala os globais, roda o bootstrap e devolve a função de coleta.
func (ex *execution) setup() (goja.Callable, error) {
	vm := ex.vm
	ex.ctorError, ex.ctorType, ex.ctorRange = vm.Get("Error"), vm.Get("TypeError"), vm.Get("RangeError")
	if err := ex.loop.install(); err != nil {
		return nil, err
	}

	// `host` é passado ao bootstrap como argumento e nunca vira global: o
	// script do usuário não tem como alcançar estas funções diretamente.
	//
	// Todas têm a assinatura func(goja.FunctionCall) goja.Value. Uma função Go
	// com retorno `error` faria o goja embrulhar o erro num GoError, que
	// carrega o valor de Go e o deixa navegável por reflexão.
	host := vm.NewObject()
	for name, fn := range map[string]func(goja.FunctionCall) goja.Value{
		"console":     ex.hostConsole,
		"sendRequest": ex.hostSendRequest,
		"cookies":     ex.hostCookies,
		"expand":      ex.hostExpand,
		"skip":        ex.hostSkip,
		"uuid":        ex.hostUUID,
		"randomFill":  ex.hostRandomFill,
		"encode":      ex.hostEncode,
		"decode":      ex.hostDecode,
		"btoa":        ex.hostBtoa,
		"atob":        ex.hostAtob,
		"urlParse":    ex.hostURLParse,
		"urlSet":      ex.hostURLSet,
		"xml":         ex.hostXML,
		"csv":         ex.hostCSV,
		"digest":      ex.hostDigest,
		"hmac":        ex.hostHMAC,
	} {
		if err := host.Set(name, fn); err != nil {
			return nil, err
		}
	}

	prog, err := bootstrapProgram()
	if err != nil {
		return nil, err
	}
	factory, err := vm.RunProgram(prog)
	if err != nil {
		return nil, i18n.Errorf("rodar o bootstrap: %w", err)
	}
	start, ok := goja.AssertFunction(factory)
	if !ok {
		return nil, i18n.New("o bootstrap não é uma função")
	}
	ret, err := start(goja.Undefined(), host, vm.ToValue(ex.data), vm.ToValue(ex.body))
	if err != nil {
		return nil, i18n.Errorf("iniciar o bootstrap: %w", err)
	}
	collect, ok := goja.AssertFunction(ret)
	if !ok {
		return nil, i18n.New("o bootstrap não devolveu a função de coleta")
	}
	// GoError é o construtor que o goja usa para embrulhar erros de Go. Não
	// serve ao script, e a existência dele denuncia a implementação.
	_ = vm.GlobalObject().Delete("GoError")
	return collect, nil
}

// rawResult é o JSON que a função de coleta do bootstrap devolve.
//
// As partes ficam cruas e são decodificadas uma a uma: se o script conseguiu
// entortar uma delas (um protótipo adulterado e depois congelado, que a
// coleta não consegue desfazer), só ela se perde — os testes e as variáveis
// que já estavam certos continuam chegando a quem chamou.
type rawResult struct {
	Tests          json.RawMessage `json:"testes"`
	Request        json.RawMessage `json:"request"`
	RequestChanged bool            `json:"requestMudou"`
	Mutations      json.RawMessage `json:"mutacoes"`
	Next           json.RawMessage `json:"proxima"`
	Skip           bool            `json:"pular"`
	Visualizer     json.RawMessage `json:"visualizer"`
	// Failures lista o que o bootstrap não conseguiu recolher porque o script
	// deixou o próprio sandbox quebrado (um toJSON que lança, um protótipo
	// adulterado).
	Failures json.RawMessage `json:"falhas"`
}

// collect chama a função de coleta do bootstrap e preenche a saída. Roda com
// prazo próprio: o script já acabou, mas pode ter deixado armadilhas.
//
// O que volta é dado não confiável — passou pelas mãos do script —, então tem
// teto de tamanho e é decodificado em tipos fechados.
//
// O prazo da coleta nunca passa do momento em que Run desiste de esperar
// (prazo do script mais metade da tolerância de abandono): uma armadilha do
// script na coleta não pode fazer uma execução que ainda responde ser dada
// como abandonada — e perder os testes que já tinham terminado.
func (ex *execution) collect(fn goja.Callable) {
	timeout := collectTimeout
	if ex.ctx.Err() != nil {
		timeout = abandonGrace / 2
	} else if deadline, ok := ex.ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline)+abandonGrace/2)
	}
	timer := time.AfterFunc(timeout, func() { ex.vm.Interrupt(errCollect) })
	val, err := fn(goja.Undefined())
	// Stop devolve falso se o relógio já disparou; nesse caso a interrupção já
	// foi entregue (err != nil) ou chega a um runtime que não será mais usado.
	timer.Stop()
	if err != nil {
		ex.scriptFailure("o script deixou o sandbox num estado em que não dá para recolher o resultado")
		return
	}
	text := val.String()
	if len(text) > maxResultBytes {
		ex.scriptFailure("o resultado do script (requisição alterada, testes e variáveis) passou de %d bytes", maxResultBytes)
		return
	}
	var raw rawResult
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		ex.internalFailure("decodificar o resultado do script", "o resultado do script não tem o formato esperado")
		return
	}
	out := ex.out
	out.Skip = raw.Skip
	// O nome de uma parte só é traduzido quando ela se perde: o caminho
	// comum, em que tudo chega certo, não paga a tradução.
	var broken []string
	if !decodePart(raw.Tests, &out.Tests) {
		broken = append(broken, i18n.T(ex.locale, "os testes"))
	}
	if !decodePart(raw.Mutations, &out.Mutations) {
		broken = append(broken, i18n.T(ex.locale, "as variáveis"))
	}
	if !decodePart(raw.Next, &out.Next) {
		broken = append(broken, "setNextRequest")
	}
	if !decodePart(raw.Visualizer, &out.Visualizer) {
		broken = append(broken, "pm.visualizer")
	}
	// O que o próprio bootstrap acusou vem antes do que só o Go percebeu. Os
	// nomes que ele manda já estão no idioma da execução.
	var reported []string
	if len(raw.Failures) > 0 && json.Unmarshal(raw.Failures, &reported) != nil {
		reported = []string{i18n.T(ex.locale, "a lista de falhas")}
	}
	broken = append(reported, broken...)
	if len(raw.Request) > 0 && string(raw.Request) != "null" {
		var req Request
		if err := json.Unmarshal(raw.Request, &req); err != nil {
			ex.scriptFailure("o script deixou pm.request num formato que não dá para enviar")
		} else {
			out.Request, out.RequestChanged, ex.requestJSON = &req, raw.RequestChanged, raw.Request
		}
	}
	if len(broken) > 0 {
		ex.scriptFailure("o script deixou o sandbox num estado em que não dá para recolher: %s", strings.Join(broken, "; "))
	}
}

// decodePart lê uma parte do resultado em dst e diz se deu certo.
// Parte ausente não é falha: o script só não produziu nada ali.
func decodePart(raw json.RawMessage, dst any) bool {
	if len(raw) == 0 || string(raw) == "null" {
		return true
	}
	return json.Unmarshal(raw, dst) == nil
}

// internalFailure registra um defeito do sandbox sem apagar o erro do script, que
// é o que o usuário pode consertar. reason vai para o log e não pode conter
// nada que venha do script (nem é traduzido: o log é do operador); a
// mensagem, montada de format e args no idioma da execução, é o que o
// usuário vê.
func (ex *execution) internalFailure(reason, format string, args ...any) {
	if ex.internalReason == "" {
		ex.internalReason = reason
	}
	if ex.out.Err == nil {
		ex.out.Err = &ScriptError{Kind: ErrInternal, Name: "Error", Message: i18n.T(ex.locale, format, args...)}
	}
}

// scriptFailure registra que o resultado não pôde ser recolhido por causa do
// que o próprio script fez. É erro de execução, e não interno: quem conserta
// é quem escreveu o script.
func (ex *execution) scriptFailure(format string, args ...any) {
	if ex.out.Err == nil {
		ex.out.Err = &ScriptError{Kind: ErrRuntime, Name: "Error", Message: i18n.T(ex.locale, format, args...)}
	}
}
