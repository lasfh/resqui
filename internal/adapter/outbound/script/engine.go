// Package script executa os scripts de pré-requisição e de teste no formato
// do Postman: um sandbox JavaScript com a API pm.* e a interface legada
// (postman.*, tests[...], responseBody).
//
// O motor é o goja, um interpretador de JavaScript em Go puro. Três decisões
// organizam o pacote:
//
//   - Cada script roda num runtime novo. Reaproveitar runtimes economizaria um
//     milissegundo e custaria o isolamento: um script que adultera
//     Array.prototype contaminaria o seguinte, e o goja não tem como desfazer.
//
//   - Pela fronteira Go/JavaScript só passam dados (JSON) e funções escolhidas
//     a dedo. O script nunca recebe um objeto de Go: o goja expõe por reflexão
//     todo campo e método do que recebe, e embrulha erros de Go num objeto que
//     carrega o erro original. As classes que o script manipula (HeaderList,
//     Url, Response...) são JavaScript de verdade, montadas por um bootstrap
//     embutido (js/) sobre o JSON que vem daqui.
//
//   - O script é dado não confiável. Há limite para o tempo, para a pilha,
//     para o console, para as requisições, para o tamanho do que volta — a
//     lista está em limits.go. O que NÃO dá para limitar dentro do processo
//     também está dito lá: a interrupção do goja não alcança código nativo, e
//     um script hostil consegue gastar memória e CPU do Resqui. O sandbox
//     protege contra acidente e contra acesso ao host, que é a ameaça de uma
//     ferramenta local.
//
// O pacote não conhece o cliente HTTP, o banco nem a API: o que precisa de
// fora — enviar uma requisição, falar com o guarda-cookies, gerar uma variável
// dinâmica — chega pelas interfaces Sender, CookieStore e DynamicVars.
package script

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// Sender atende pm.sendRequest. A requisição chega como o script a escreveu:
// sem variáveis resolvidas e sem autenticação herdada, que é como o Postman a
// trata. Quem implementa deve usar o mesmo cliente HTTP das requisições comuns
// — mesmas opções de TLS, mesmo limite de corpo, mesmo guarda-cookies — e
// respeitar ctx, que carrega o prazo do script.
type Sender interface {
	Send(ctx context.Context, req Request) (*Response, error)
}

// CookieStore atende pm.cookies.jar(): o acesso do script ao guarda-cookies,
// por URL. Cookies devolve os que valeriam numa requisição para aquela URL.
type CookieStore interface {
	Cookies(ctx context.Context, url string) ([]Cookie, error)
	Set(ctx context.Context, url string, c Cookie) error
	Remove(ctx context.Context, url, name string) error
	Clear(ctx context.Context, url string) error
}

// DynamicVars gera as variáveis dinâmicas ({{$guid}}, {{$timestamp}}...) que
// pm.variables.replaceIn resolve. O nome chega com o "$". É atendida por
// *variable.Generator, o mesmo gerador da substituição feita fora dos scripts.
type DynamicVars interface {
	Generate(name string) (value string, ok bool)
}

// Options configura um Engine. Todo campo é opcional: o valor zero é um
// Engine com o prazo padrão, sem pm.sendRequest e sem jar de cookies — o que
// serve a quem só valida ou roda scripts que não falam com o mundo.
type Options struct {
	// Logger recebe o que interessa a quem opera: execução abandonada, prazo
	// estourado, falha interna. Nunca o conteúdo de um script nem o valor de
	// uma variável. Nulo usa slog.Default().
	Logger *slog.Logger
	// Timeout é o prazo padrão por script; zero usa DefaultTimeout e negativo
	// remove o limite (apenas o contexto de quem chama interrompe).
	Timeout time.Duration
	// Sender atende pm.sendRequest; nulo faz o script receber um erro claro.
	Sender Sender
	// Cookies atende pm.cookies.jar(); nulo faz o script receber um erro claro.
	Cookies CookieStore
	// Dynamic gera as variáveis dinâmicas de replaceIn; nulo usa um
	// variable.Generator comum.
	Dynamic DynamicVars
}

// Engine executa scripts. É imutável depois de New e seguro para uso
// concorrente: cada Run cria o próprio runtime.
type Engine struct {
	log     *slog.Logger
	timeout time.Duration
	sender  Sender
	cookies CookieStore
	dynamic DynamicVars

	// Contadores, no mesmo espírito do contador de execuções da API: baratos
	// de manter e suficientes para responder "os scripts estão falhando?".
	runs      atomic.Int64
	errors    [4]atomic.Int64 // por tipo, na ordem de errorKinds
	abandoned atomic.Int64
	running   atomic.Int64
}

// errorKinds fixa a posição de cada tipo de erro no contador.
var errorKinds = [...]string{ErrSyntax, ErrRuntime, ErrTimeout, ErrInternal}

// New cria um Engine. Não compila nada: o bootstrap é compilado na primeira
// vez em que é usado (ou em Warm).
func New(opts Options) *Engine {
	e := &Engine{log: opts.Logger, timeout: opts.Timeout, sender: opts.Sender, cookies: opts.Cookies, dynamic: opts.Dynamic}
	if e.log == nil {
		e.log = slog.Default()
	}
	if e.timeout == 0 {
		e.timeout = DefaultTimeout
	}
	if e.dynamic == nil {
		e.dynamic = &variable.Generator{}
	}
	return e
}

// Stats é um retrato dos contadores de um Engine.
type Stats struct {
	// Runs conta os scripts executados (os vazios, que não rodam, ficam fora).
	Runs int64
	// Errors conta, por tipo (ErrSyntax, ErrRuntime, ErrTimeout, ErrInternal),
	// os scripts que terminaram com erro. Teste que falha não é erro.
	Errors map[string]int64
	// Abandoned conta as execuções que não responderam à interrupção e foram
	// deixadas para trás. Cada uma é uma goroutine que pode estar viva.
	Abandoned int64
	// Running é quantos scripts estão rodando agora, abandonados inclusive.
	Running int64
}

// Stats devolve os contadores desde que o Engine foi criado.
func (e *Engine) Stats() Stats {
	s := Stats{Runs: e.runs.Load(), Abandoned: e.abandoned.Load(), Running: e.running.Load(), Errors: make(map[string]int64, len(errorKinds))}
	for i, kind := range errorKinds {
		s.Errors[kind] = e.errors[i].Load()
	}
	return s
}

// Warm compila o bootstrap embutido. É opcional: serve para ser chamado numa
// goroutine ao subir o servidor.
func (e *Engine) Warm() {
	if _, err := bootstrapProgram(); err != nil {
		e.log.Error("não foi possível compilar o bootstrap do sandbox de scripts", "error", err)
	}
}

// Check só compila: valida o script ao salvar e ao importar, sem rodar nada.
// Devolve nil quando o script é sintaticamente válido (ou vazio). As
// mensagens saem em pt-BR; quem responde a um pedido usa CheckContext.
func Check(code string) *ScriptError {
	return CheckContext(context.Background(), code)
}

// CheckContext é o Check com as mensagens no idioma do contexto
// (i18n.FromContext). O contexto não interrompe nada: compilar é rápido e
// limitado por MaxCodeSize.
func CheckContext(ctx context.Context, code string) *ScriptError {
	if strings.TrimSpace(code) == "" {
		return nil
	}
	_, err := compileScript("script", code, i18n.FromContext(ctx))
	return err
}

// executionLocale decide o idioma das mensagens de uma execução: o escolhido
// em Input.Locale (ou Chain.Locale), e sem ele o do contexto. Um valor fora
// dos suportados é lido como preferência declarada, e o que não se reconhece
// vira inglês — a mesma regra do resto da aplicação.
func executionLocale(ctx context.Context, chosen i18n.Locale) i18n.Locale {
	if chosen == "" {
		return i18n.FromContext(ctx)
	}
	if l, ok := i18n.Parse(string(chosen)); ok {
		return l
	}
	return i18n.En
}

// Run executa um script num runtime novo e devolve o que ele produziu.
//
// Nunca devolve erro: o que dá errado com o script é resultado a mostrar, e
// vai em Output.Err junto do que ele conseguiu fazer antes — os testes que já
// tinham rodado e o que já tinha ido para o console.
//
// O script roda em goroutine própria porque a interrupção do goja só alcança
// JavaScript: uma função nativa demorada (uma regex que retrocede sem fim, um
// JSON.stringify de objeto gigante) segue até o fim, e não existe jeito de
// matar uma goroutine. Quando isso acontece, Run desiste de esperar e devolve
// erro de prazo — quem chamou volta a responder —, e a goroutine presa termina
// sozinha quando a função nativa retornar. É um vazamento assumido, que fica
// registrado em Output.Abandoned, no log e em Stats.
func (e *Engine) Run(ctx context.Context, in Input) *Output {
	out, _ := e.run(ctx, in, nil)
	return out
}

// run é Run com o que só a cadeia usa: a requisição já serializada pelo
// script anterior entra como veio, e a deste script sai do mesmo jeito.
func (e *Engine) run(ctx context.Context, in Input, prevRequest []byte) (*Output, []byte) {
	// Script vazio não roda: não há o que ele possa fazer, e montar um runtime
	// para nada custaria o bootstrap inteiro.
	if strings.TrimSpace(in.Code) == "" {
		out := &Output{}
		if in.Event == EventPrerequest {
			req := in.Request
			out.Request = &req
		}
		return out, prevRequest
	}
	timeout := in.Timeout
	if timeout == 0 {
		timeout = e.timeout
	}
	// O idioma vai também no contexto: é por ele que o laço de eventos e
	// quem atende pm.sendRequest e pm.cookies (Sender, CookieStore) escrevem
	// as suas mensagens na língua de quem pediu.
	locale := executionLocale(ctx, in.Locale)
	if i18n.FromContext(ctx) != locale {
		ctx = i18n.WithLocale(ctx, locale)
	}
	// O cancelamento próprio existe mesmo sem prazo: é por ele que a goroutine
	// do vigia sabe que a execução acabou.
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}
	defer cancel()
	start := time.Now()

	ex := &execution{eng: e, ctx: ctx, locale: locale, event: in.Event, label: in.Name, name: internalName(in.Name), code: in.Code, timeout: timeout, out: &Output{}}
	e.runs.Add(1)
	if !ex.prepare(in, prevRequest) {
		return e.finish(ex)
	}
	e.running.Add(1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer e.running.Add(-1)
		ex.run()
	}()

	select {
	case <-done:
		return e.finish(ex)
	case <-ctx.Done():
	}
	// O prazo acabou (ou quem chamou desistiu). A interrupção já foi pedida; o
	// script tem a tolerância para percebê-la e devolver o que fez.
	grace := time.NewTimer(abandonGrace)
	defer grace.Stop()
	select {
	case <-done:
		return e.finish(ex)
	case <-grace.C:
	}
	e.abandoned.Add(1)
	e.countError(ErrTimeout)
	e.log.Warn("script abandonado: não respondeu à interrupção e segue preso em código nativo",
		"script", in.Name, "event", in.Event, "timeout", timeoutText(timeout))
	// O Output da execução abandonada continua sendo escrito pela goroutine
	// presa; quem chamou recebe um novo, que ninguém mais toca.
	msg := i18n.T(locale, "o script não terminou em %s e não respondeu à interrupção (está preso em código nativo)", timeout)
	if timeout <= 0 {
		msg = i18n.T(locale, "o script foi interrompido e não respondeu à interrupção (está preso em código nativo)")
	}
	return &Output{Abandoned: true, Duration: time.Since(start), Err: &ScriptError{Kind: ErrTimeout, Name: "Error",
		Message: msg}}, nil
}

// finish faz a contabilidade e o log de uma execução que terminou.
func (e *Engine) finish(ex *execution) (*Output, []byte) {
	out := ex.out
	if out.Err != nil {
		e.countError(out.Err.Kind)
	}
	if ex.internalReason != "" {
		// Defeito nosso, e não do script. O motivo é uma categoria fixa: a
		// mensagem completa pode trazer texto que veio do script.
		e.log.ErrorContext(ex.ctx, "falha interna do sandbox de scripts", "script", ex.label, "event", ex.event, "reason", ex.internalReason, "stack", ex.internalStack)
	}
	if out.Err != nil && out.Err.Kind == ErrTimeout {
		e.log.WarnContext(ex.ctx, "script interrompido pelo prazo", "script", ex.label, "event", ex.event, "timeout", timeoutText(ex.timeout))
	}
	if ex.consoleTruncated {
		e.log.WarnContext(ex.ctx, "console do script cortado no limite de entradas", "script", ex.label, "event", ex.event, "limit", maxConsoleEntries)
	}
	if e.log.Enabled(ex.ctx, slog.LevelDebug) {
		kind := ""
		if out.Err != nil {
			kind = out.Err.Kind
		}
		e.log.DebugContext(ex.ctx, "script executado", "script", ex.label, "event", ex.event, "duration", out.Duration.String(),
			"tests", len(out.Tests), "error", kind)
	}
	return out, ex.requestJSON
}

func (e *Engine) countError(kind string) {
	for i, t := range errorKinds {
		if t == kind {
			e.errors[i].Add(1)
			return
		}
	}
}

// RunChain executa os scripts de um evento na ordem em que vieram — coleção,
// pastas, requisição —, levando de um para o outro as variáveis e a
// requisição, como o Postman faz.
//
// Cada script continua rodando num runtime só dele: `var` e funções de um não
// existem no seguinte. O que atravessa são as variáveis dos escopos (as locais
// inclusive), a requisição como o script anterior a deixou, a última diretiva
// de setNextRequest e o último visualizer.
//
// Um script que falha não interrompe a cadeia, salvo StopOnError (ou
// StopOnFailure, para uma asserção reprovada); o que
// interrompe sempre é pm.execution.skipRequest(), em pré-requisição, e o
// cancelamento do contexto — que aparece em Results como erro de prazo no
// primeiro script que deixou de rodar, para ChainOutput.Err() acusá-lo. Decidir o que fazer com uma cadeia que teve erro
// (ChainOutput.Err) é de quem chama.
func (e *Engine) RunChain(ctx context.Context, c Chain) *ChainOutput {
	out := &ChainOutput{Scopes: cloneScopes(c.Scopes)}
	isPre := c.Event == EventPrerequest
	if isPre {
		req := c.Request
		out.Request = &req
	}
	var prevRequest []byte
	for _, s := range c.Scripts {
		// A maior parte dos níveis de uma coleção não tem script: pular custa
		// nada, e rodar custaria um runtime e um bootstrap por nível vazio.
		if strings.TrimSpace(s.Code) == "" {
			continue
		}
		identity := s
		identity.Code = ""
		if ctx.Err() != nil {
			// Cancelada no meio, a cadeia não pode terminar com Err() nil: quem
			// chama decide pelo erro se a requisição sai, e uma pré-requisição
			// que não rodou (a que assina, por exemplo) não pode parecer ok.
			out.Results = append(out.Results, ScriptResult{Script: identity, Err: &ScriptError{Kind: ErrTimeout, Name: "Error",
				Message: i18n.T(executionLocale(ctx, c.Locale), "a execução foi cancelada antes de este script rodar")}})
			break
		}
		info := c.Info
		if s.OwnerName != "" {
			info.Current = s.OwnerName
		}
		in := Input{Event: c.Event, Name: s.Name, Code: s.Code, Info: info, Response: c.Response, Cookies: c.Cookies, Scopes: out.Scopes, Timeout: c.Timeout, Locale: c.Locale}
		if out.Request != nil {
			in.Request = *out.Request
		} else {
			in.Request = c.Request
		}
		r, requestJSON := e.run(ctx, in, prevRequest)
		out.Results = append(out.Results, ScriptResult{Script: identity, Tests: r.Tests, Console: r.Console, Err: r.Err, Duration: r.Duration, Abandoned: r.Abandoned})

		applyMutations(&out.Scopes, r.Mutations)
		out.Mutations.Environment = append(out.Mutations.Environment, r.Mutations.Environment...)
		out.Mutations.Globals = append(out.Mutations.Globals, r.Mutations.Globals...)
		out.Mutations.Collection = append(out.Mutations.Collection, r.Mutations.Collection...)
		out.Mutations.Local = append(out.Mutations.Local, r.Mutations.Local...)
		if r.Next.Defined {
			out.Next = r.Next
		}
		if r.Visualizer != nil {
			out.Visualizer = r.Visualizer
		}
		if isPre && r.Request != nil {
			out.Request = r.Request
			prevRequest = requestJSON
			out.RequestChanged = out.RequestChanged || r.RequestChanged
		}
		if r.Skip {
			out.Skip = true
			break
		}
		if r.Err != nil && c.StopOnError {
			break
		}
		if c.StopOnFailure && hasFailure(r.Tests) {
			break
		}
	}
	return out
}

// hasFailure diz se algum pm.test do script falhou. Pulado não é falha.
func hasFailure(tests []TestResult) bool {
	for _, t := range tests {
		if !t.Passed && !t.Skipped {
			return true
		}
	}
	return false
}

// cloneScopes copia as listas para que as mutações da cadeia não alterem as
// fatias de quem chamou. Os valores em si não são copiados: nunca são
// alterados no lugar, só trocados.
func cloneScopes(s Scopes) Scopes {
	copySlice := func(v []Variable) []Variable { return append([]Variable(nil), v...) }
	return Scopes{
		Globals: copySlice(s.Globals), Collection: copySlice(s.Collection), Environment: copySlice(s.Environment),
		EnvironmentName: s.EnvironmentName, Data: copySlice(s.Data), Local: copySlice(s.Local),
	}
}

// applyMutations refaz no Go o que o script fez nos seus escopos, para o
// script seguinte da cadeia (e a requisição seguinte de uma rodada) partir do
// estado certo. As regras são as de VariableScope: set atualiza a variável
// ligada de mesmo nome ou cria uma; unset tira as ligadas e deixa as
// desligadas.
func applyMutations(s *Scopes, m Mutations) {
	s.Environment = applyToScope(s.Environment, m.Environment)
	s.Globals = applyToScope(s.Globals, m.Globals)
	s.Collection = applyToScope(s.Collection, m.Collection)
	s.Local = applyToScope(s.Local, m.Local)
}

func applyToScope(list []Variable, ms []Mutation) []Variable {
	for _, m := range ms {
		switch m.Op {
		case MutationSet:
			found := false
			// De trás para a frente: entre duplicatas vale a última ligada, e é
			// ela que o script atualizou.
			for i := len(list) - 1; i >= 0; i-- {
				if list[i].Key == m.Key && !list[i].Disabled {
					list[i].Value = m.Value
					found = true
					break
				}
			}
			if !found {
				list = append(list, Variable{Key: m.Key, Value: m.Value})
			}
		case MutationUnset:
			kept := list[:0]
			for _, v := range list {
				if v.Key != m.Key || v.Disabled {
					kept = append(kept, v)
				}
			}
			list = kept
		}
	}
	return list
}
