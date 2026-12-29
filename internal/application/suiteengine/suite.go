package suiteengine

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Executor executa uma requisição (implementado por *engine.Engine).
type Executor interface {
	Execute(ctx context.Context, in engine.Input) (*engine.Result, error)
}

// DefaultMaxExecutions é a folga somada a (plano × iterações) para encerrar
// laços infinitos de setNextRequest sem limitar arquivos de dados legítimos.
const DefaultMaxExecutions = 10000

// ErrMaxExecutions encerra a rodada que passou do teto de execuções.
var ErrMaxExecutions = i18n.New("a rodada passou do teto de execuções (um setNextRequest em laço?)")

// ErrStoppedOnError encerra a rodada no primeiro erro de script ou de
// requisição, com StopOnError ligado.
var ErrStoppedOnError = i18n.New("a rodada parou no primeiro erro")

// Config é uma rodada: o que rodar e como.
type Config struct {
	// Collection é a coleção da rodada: variáveis, autenticação, scripts e
	// opções que valem para todas as requisições. Obrigatória.
	Collection *collection.Collection
	// Tree é a árvore da coleção, na ordem da tela.
	Tree []Node
	// Environment é nulo sem ambiente selecionado.
	Environment *environment.Environment
	// Globals são as variáveis globais de partida.
	Globals []shared.KeyValue

	// Folders e RequestIDs recortam o plano (ver BuildPlan).
	Folders    []string
	RequestIDs []string

	// Iterations é o número de iterações. Zero usa o número de linhas de
	// Data, ou 1 sem dados.
	Iterations int
	// Data são as linhas do arquivo de dados (ParseData), uma por iteração.
	// Com mais iterações que linhas, a última se repete; com menos, as
	// linhas a mais ficam de fora.
	Data []map[string]any

	// Delay é o atraso antes de cada requisição do plano — inclusive a
	// primeira e as alcançadas por setNextRequest —, fora do tempo de
	// resposta. Zero desliga.
	Delay time.Duration
	// StopOnError é o "Stop run if an error occurs" do aplicativo do
	// Postman: para no primeiro erro de script ou de requisição, mas não numa
	// asserção reprovada.
	StopOnError bool
	// StopOnFailure é o --bail do Newman: para na primeira falha de qualquer
	// tipo, asserção inclusive. Com ele o item termina, mas a requisição que
	// falhou no pré-script não sai, e os testes não rodam depois de um erro de
	// rede (com o embrulho de Instrument).
	StopOnFailure bool
	// MaxExecutions é o teto de execuções da rodada inteira; zero usa o
	// tamanho natural da rodada (plano × iterações) mais DefaultMaxExecutions,
	// e negativo tira o teto (quem chama assume o laço, com um prazo no
	// contexto).
	MaxExecutions int

	// Policy vale para toda requisição da rodada. SendAfterPreRequestError
	// reproduz o Newman, que envia mesmo com erro no pré-script; os modos de
	// parada o desligam.
	Policy engine.Policy
	// Override ajusta opções da coleção apenas nesta rodada.
	Override func(*collection.RunOptions) error
	// Jar é o guarda-cookies da rodada, que atravessa requisições e
	// iterações. Nulo, a rodada cria um vazio — no Newman o jar está sempre
	// ligado —, salvo DisableCookies.
	Jar            *httpclient.Jar
	DisableCookies bool
	// Files traz, por id, os arquivos que os corpos das requisições
	// referenciam.
	Files map[string]httpclient.File
	// Locals são variáveis locais de partida: valem acima de tudo, até um
	// script trocá-las.
	Locals map[string]string

	// FullResponses põe a resposta inteira em cada evento request (Full): a
	// tela que guarda respostas para inspeção.
	FullResponses bool
	// KeepVariables retorna em Outcome os valores finais das variáveis e mutações.
	KeepVariables bool
}

// Variables são os valores finais das variáveis de uma rodada, como texto —
// a forma que se grava. Nulo onde não havia o que mudar: Environment sem
// ambiente selecionado, Globals com Policy.NoGlobals.
type Variables struct {
	Globals     []shared.KeyValue
	Collection  []shared.KeyValue
	Environment []shared.KeyValue
}

// Outcome é o que sobra de uma rodada.
type Outcome struct {
	Summary Summary
	// Aborted diz que a rodada não chegou ao fim: parada na falha ou no
	// erro, cancelamento, teto de execuções.
	Aborted bool
	// Err indica parada antecipada (nulo em término normal ou StopOnFailure).
	Err error
	// Warnings são avisos que não são falha (setNextRequest para um alvo
	// que não está no plano), para quem chamou escrever no stderr.
	Warnings []string
	// Variables e Mutations só vêm com Config.KeepVariables.
	Variables *Variables
	Mutations []engine.Mutation
	// Jar é o guarda-cookies que a rodada usou (o de Config ou o que ela
	// criou), para quem exporta os cookies depois.
	Jar *httpclient.Jar
}

// Run executa a rodada e entrega os eventos a obs (que pode ser nulo). O
// erro devolvido é só o de uma rodada que não pode começar — seleção que não
// existe, opção inválida, ambiente de outra coleção —, e nesse caso nenhum
// evento é emitido. O que acontece depois de começar vem em Outcome e no
// evento done.
func Run(ctx context.Context, exec Executor, cfg Config, obs Observer) (*Outcome, error) {
	if exec == nil {
		return nil, i18n.New("rodar coleção: falta quem execute as requisições")
	}
	if cfg.Collection == nil {
		return nil, i18n.New("rodar coleção: falta a coleção")
	}
	if cfg.Iterations < 0 {
		return nil, i18n.New("rodar coleção: o número de iterações não pode ser negativo")
	}
	plan, err := BuildPlan(cfg.Tree, cfg.Folders, cfg.RequestIDs)
	if err != nil {
		return nil, err
	}
	options := make([]collection.RunOptions, len(plan))
	for i, it := range plan {
		c := engine.Context{Collection: cfg.Collection, Folders: it.Folders, Environment: cfg.Environment, Globals: cfg.Globals}
		if err := c.Check(it.Request); err != nil {
			return nil, err
		}
		if options[i], err = engine.OptionsFor(cfg.Collection, cfg.Override, it.Request); err != nil {
			return nil, err
		}
	}
	if obs == nil {
		obs = ObserverFunc(func(Event) {})
	}
	r := &suiteRun{cfg: cfg, exec: exec, obs: obs, plan: plan, options: options, out: &Outcome{}}
	r.prepare()
	r.execute(ctx)
	return r.out, nil
}

// suiteRun é o estado de uma chamada a Run.
type suiteRun struct {
	cfg     Config
	exec    Executor
	obs     Observer
	plan    []Item
	options []collection.RunOptions
	refs    []ItemRef
	byID    map[string]int
	byName  map[string]int
	total   int // iterações
	limit   int
	pol     engine.Policy
	jar     *httpclient.Jar
	scopes  *engine.Scopes
	out     *Outcome

	summary   Summary
	times     []float64
	dns       []float64
	firstByte []float64
	vars      *Variables
}

func (r *suiteRun) prepare() {
	cfg := r.cfg
	r.total = cfg.Iterations
	if r.total == 0 {
		r.total = max(len(cfg.Data), 1)
	}
	r.limit = cfg.MaxExecutions
	if r.limit == 0 {
		r.limit = defaultMaxExecutions(len(r.plan), r.total)
	}
	r.pol = cfg.Policy
	if cfg.StopOnError || cfg.StopOnFailure {
		r.pol.SendAfterPreRequestError = false
	}
	// Parar a rodada é desistir dela: um script de teste em laço não pode
	// prendê-la até o prazo do sandbox, e o resultado daquele item já não
	// importa. No envio avulso o engine faz o contrário, de propósito.
	r.pol.CancelTests = true
	r.jar = cfg.Jar
	if r.jar == nil && !cfg.DisableCookies {
		r.jar = httpclient.NewJar(nil)
	}
	if cfg.DisableCookies {
		r.jar = nil
	}
	r.out.Jar = r.jar
	// Índice construído em ordem: nome repetido resolve para a última requisição.
	r.byID, r.byName = map[string]int{}, map[string]int{}
	r.refs = make([]ItemRef, len(r.plan))
	for i, it := range r.plan {
		r.refs[i] = ItemRef{ID: it.Request.ID, Name: it.Request.Name, Method: normalizeMethod(it.Request.Method), Path: it.Path()}
		if it.Request.ID != "" {
			r.byID[it.Request.ID] = i
		}
		r.byName[it.Request.Name] = i
	}
	if cfg.KeepVariables {
		r.vars = &Variables{Collection: cloneKV(cfg.Collection.Variables)}
		if !cfg.Policy.NoGlobals {
			r.vars.Globals = cloneKV(cfg.Globals)
		}
		if cfg.Environment != nil {
			r.vars.Environment = cloneKV(cfg.Environment.Variables)
		}
	}
}

// defaultMaxExecutions satura em math.MaxInt para evitar overflow com iterações altas.
func defaultMaxExecutions(planLen, iterations int) int {
	if planLen > 0 && iterations > (math.MaxInt-DefaultMaxExecutions)/planLen {
		return math.MaxInt
	}
	return planLen*iterations + DefaultMaxExecutions
}

func normalizeMethod(m string) string {
	m = strings.ToUpper(strings.TrimSpace(m))
	if m == "" {
		return "GET"
	}
	return m
}

func cloneKV(kvs []shared.KeyValue) []shared.KeyValue {
	out := make([]shared.KeyValue, len(kvs))
	copy(out, kvs)
	return out
}

func (r *suiteRun) emit(e Event) {
	e.Time = time.Now()
	r.obs.Observe(e)
}

func (r *suiteRun) execute(ctx context.Context) {
	start := time.Now()
	r.summary.Started = start
	r.emit(Event{Type: EventStart, Collection: Ref{ID: r.cfg.Collection.ID, Name: r.cfg.Collection.Name},
		Iterations: r.total, Plan: r.refs})

	executions := 0
	first := true
	stop := false
	for iter := 0; iter < r.total && len(r.plan) > 0 && !stop; iter++ {
		if err := ctx.Err(); err != nil {
			r.abort(err)
			break
		}
		row := r.dataRow(iter)
		r.summary.Iterations.Total++
		r.emit(Event{Type: EventIteration, Iteration: iter, Iterations: r.total})
		for pos := 0; pos >= 0 && !stop; {
			if r.limit > 0 && executions >= r.limit {
				r.out.Aborted = true
				r.out.Err = i18n.Errorf("%w: %d", ErrMaxExecutions, r.limit)
				stop = true
				break
			}
			if err := sleepCtx(ctx, r.cfg.Delay); err != nil {
				r.abort(err)
				stop = true
				break
			}
			executions++
			var next int
			next, stop = r.runItem(ctx, iter, pos, row, &first)
			pos = next
		}
	}

	end := time.Now()
	r.finalize(start, end)
	ev := Event{Type: EventDone, Summary: &r.out.Summary, Aborted: r.out.Aborted}
	if r.out.Err != nil {
		// O evento vai para a tela (ou para o agente) de quem pediu a
		// rodada: sai no idioma do contexto. Outcome.Err continua sendo o
		// erro, para quem o compara com errors.Is.
		ev.Error = i18n.Localize(r.out.Err, i18n.FromContext(ctx))
	}
	r.emit(ev)
}

// abort registra o cancelamento do contexto como fim da rodada.
func (r *suiteRun) abort(err error) {
	r.out.Aborted = true
	r.out.Err = i18n.Errorf("rodada interrompida: %w", err)
}

// dataRow devolve a linha de dados da iteração: a da posição, ou a última
// repetida quando há mais iterações que linhas. Nunca nula: com Data nulo o
// engine manteria a linha da iteração anterior.
func (r *suiteRun) dataRow(iter int) map[string]any {
	if len(r.cfg.Data) == 0 {
		return map[string]any{}
	}
	row := r.cfg.Data[min(iter, len(r.cfg.Data)-1)]
	if row == nil {
		return map[string]any{}
	}
	return row
}

// sleepCtx é o atraso entre requisições, cortado pelo cancelamento.
func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// runItem executa a posição pos do plano e devolve a próxima posição (-1 encerra
// a iteração) e se a rodada deve parar.
func (r *suiteRun) runItem(ctx context.Context, iter, pos int, row map[string]any, first *bool) (int, bool) {
	it := r.plan[pos]
	ref := r.refs[pos]
	r.emit(Event{Type: EventProgress, Iteration: iter, Position: pos, Item: ref})

	in := engine.Input{
		Request: it.Request,
		Context: engine.Context{Collection: r.cfg.Collection, Folders: it.Folders, Environment: r.cfg.Environment, Globals: r.cfg.Globals},
		Options: r.options[pos],
		Scopes:  r.scopes,
		Data:    row,
		Jar:     r.jar,
		Files:   r.cfg.Files,
		Info:    engine.Info{RequestName: it.Request.Name, RequestID: it.Request.ID, Iteration: iter, IterationCount: r.total},
		Policy:  r.pol,
	}
	if *first {
		// Só na primeira chamada para não sobrescrever alterações locais seguintes.
		in.Locals = r.cfg.Locals
		*first = false
	}
	g := &recorder{stopOnError: r.cfg.StopOnError || r.cfg.StopOnFailure, stopOnFailure: r.cfg.StopOnFailure}
	res, err := r.exec.Execute(withRecorder(ctx, g), in)
	if err != nil {
		r.out.Aborted = true
		r.out.Err = i18n.Errorf("executar %q: %w", it.Request.Name, err)
		return -1, true
	}
	if res.Scopes != nil {
		r.scopes = res.Scopes
	}
	a := r.analyze(it, ref, iter, pos, res, g)
	r.applyMutations(res.Mutations)

	ev := Event{
		Type: EventRequest, Iteration: iter, Position: pos, Item: ref,
		Response: summarizeResponse(res.Response, ref), Tests: res.Response.Tests, Console: res.Response.Console,
		Script: res.Response.Script, Skipped: res.Skipped && !g.blocked, Raw: res.Response,
		Failures: a.failures, FailureBase: a.base, Scripts: g.scripts, Sent: res.Sent,
	}
	if r.cfg.FullResponses {
		ev.Full = res.Response
	}

	nextPos, warning := r.nextPosition(i18n.FromContext(ctx), pos, res.Next)
	if res.Next.Set {
		ev.Next = &Next{Set: true, Target: res.Next.Target}
	}
	if warning != "" {
		r.out.Warnings = append(r.out.Warnings, warning)
		if res.Response.Script == nil {
			res.Response.Script = &script.ScriptReport{}
		}
		res.Response.Script.Warnings = append(res.Response.Script.Warnings, warning)
		ev.Script = res.Response.Script
	}
	r.emit(ev)

	if err := ctx.Err(); err != nil {
		r.abort(err)
		return -1, true
	}
	if r.cfg.StopOnFailure && len(a.failures) > 0 {
		// StopOnFailure encerra sem erro de execução e ignora setNextRequest.
		r.out.Aborted = true
		return -1, true
	}
	if r.cfg.StopOnError {
		for _, f := range a.failures {
			if f.Source != SourceAssertion {
				r.out.Aborted = true
				r.out.Err = i18n.Errorf("%w: %s", ErrStoppedOnError, f.Message)
				return -1, true
			}
		}
	}
	return nextPos, false
}

// nextPosition decide a posição seguinte: setNextRequest (id antes de nome; null
// encerra a iteração; alvo ausente encerra com aviso localizado em l) ou ordem.
func (r *suiteRun) nextPosition(l i18n.Locale, pos int, next engine.NextRequest) (int, string) {
	if next.Set {
		if next.Target == nil {
			return -1, ""
		}
		target := *next.Target
		if i, ok := r.byID[target]; ok {
			return i, ""
		}
		if i, ok := r.byName[target]; ok {
			return i, ""
		}
		return -1, i18n.T(l, "setNextRequest(%q): nenhuma requisição desta rodada tem esse nome ou id; a iteração terminou aqui", target)
	}
	if pos+1 < len(r.plan) {
		return pos + 1, ""
	}
	return -1, ""
}

// summarizeResponse monta o resumo da resposta que viaja no evento.
func summarizeResponse(resp *execution.Response, ref ItemRef) ResponseSummary {
	s := ResponseSummary{
		Status: resp.Status, StatusText: resp.StatusText, DurationMS: resp.DurationMS, Size: resp.Size,
		Error: resp.Error, Method: resp.Request.Method, URL: resp.Request.URL,
	}
	if s.Method == "" {
		s.Method = ref.Method
	}
	return s
}

// applyMutations aplica as mutações aos valores finais, quando pedidos. A regra é a
// do Postman: set troca a última variável ligada de mesmo nome ou acrescenta
// uma; unset tira as ligadas daquele nome.
func (r *suiteRun) applyMutations(ms []engine.Mutation) {
	if r.vars == nil {
		return
	}
	r.out.Mutations = append(r.out.Mutations, ms...)
	for _, m := range ms {
		var list *[]shared.KeyValue
		switch m.Scope {
		case engine.ScopeGlobals:
			list = &r.vars.Globals
		case engine.ScopeCollection:
			list = &r.vars.Collection
		case engine.ScopeEnvironment:
			if r.cfg.Environment == nil {
				continue
			}
			list = &r.vars.Environment
		default:
			continue
		}
		*list = mutateVars(*list, m)
	}
}

func mutateVars(list []shared.KeyValue, m engine.Mutation) []shared.KeyValue {
	if m.Unset {
		out := list[:0]
		for _, kv := range list {
			if !(kv.Key == m.Key && kv.Enabled) {
				out = append(out, kv)
			}
		}
		return out
	}
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Key == m.Key && list[i].Enabled {
			list[i].Value = m.Value
			return list
		}
	}
	return append(list, shared.KeyValue{Key: m.Key, Value: m.Value, Enabled: true})
}

// finalize calcula o que só se sabe no fim: duração, médias e desvios.
func (r *suiteRun) finalize(start, end time.Time) {
	r.summary.Completed = end
	r.summary.DurationMS = float64(end.Sub(start).Microseconds()) / 1000
	st := computeStats(r.times)
	r.summary.ResponseAverageMS, r.summary.ResponseMinMS, r.summary.ResponseMaxMS, r.summary.ResponseSdMS = st.Average, st.Min, st.Max, st.Sd
	r.summary.DNS = computeStats(r.dns)
	r.summary.FirstByte = computeStats(r.firstByte)
	if r.summary.Failures == nil {
		r.summary.Failures = []Failure{}
	}
	r.out.Summary = r.summary
	if r.vars != nil {
		r.out.Variables = r.vars
	}
}

// computeStats calcula média, mínimo, máximo e desvio padrão populacional —
// a conta do resumo do Newman.
func computeStats(xs []float64) Stats {
	if len(xs) == 0 {
		return Stats{}
	}
	s := Stats{Min: xs[0], Max: xs[0]}
	sum := 0.0
	for _, x := range xs {
		sum += x
		s.Min, s.Max = min(s.Min, x), max(s.Max, x)
	}
	s.Average = sum / float64(len(xs))
	q := 0.0
	for _, x := range xs {
		q += (x - s.Average) * (x - s.Average)
	}
	s.Sd = math.Sqrt(q / float64(len(xs)))
	return s
}
