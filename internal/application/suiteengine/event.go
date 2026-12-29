package suiteengine

import (
	"encoding/json"
	"time"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/script"
)

// Tipos de Event emitidos em ordem: start, iteration, progress, request, done.
const (
	EventStart     = "start"
	EventIteration = "iteration"
	EventProgress  = "progress"
	EventRequest   = "request"
	EventDone      = "done"
)

// Observer recebe os eventos da rodada na ordem e na goroutine de Run.
type Observer interface {
	Observe(e Event)
}

type ObserverFunc func(e Event)

func (f ObserverFunc) Observe(e Event) { f(e) }

// Tee encaminha cada evento a todos os observadores não nulos, em ordem.
func Tee(observers ...Observer) Observer {
	return ObserverFunc(func(e Event) {
		for _, o := range observers {
			if o != nil {
				o.Observe(e)
			}
		}
	})
}

// Ref identifica a coleção num evento start.
type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ItemRef identifica uma requisição do plano nos eventos: id, nome, método e o
// caminho de pastas (sem a coleção e sem a própria requisição).
type ItemRef struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Method string   `json:"method"`
	Path   []string `json:"path"`
}

// ResponseSummary é o resumo de uma resposta que viaja em todo evento request:
// o bastante para a lista da tela e para a linha do reporter cli, sem corpo.
type ResponseSummary struct {
	Status     int     `json:"status"`
	StatusText string  `json:"statusText"`
	DurationMS float64 `json:"durationMs"`
	Size       int64   `json:"size"`
	Error      string  `json:"error,omitempty"`
	Method     string  `json:"method"`
	URL        string  `json:"url"`
}

// Next é o setNextRequest que valeu para um item. Target nulo com Set é o
// setNextRequest(null).
type Next struct {
	Set    bool    `json:"set"`
	Target *string `json:"target"`
}

// Counter é um par executados/falhos do resumo.
type Counter struct {
	Total  int `json:"total"`
	Failed int `json:"failed"`
}

// AssertionCounter conta as asserções, com as puladas (pm.test.skip) à parte:
// elas entram no total, como no Newman, e não são falha.
type AssertionCounter struct {
	Total   int `json:"total"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
}

// Fontes de uma Failure.
const (
	SourceAssertion = "assertion"
	SourceScript    = "script"
	SourceRequest   = "request"
)

// FailureItem é a requisição em que uma falha aconteceu.
type FailureItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Failure descreve uma falha da rodada (asserção, script ou requisição).
type Failure struct {
	Iteration int         `json:"iteration"`
	Item      FailureItem `json:"item"`
	Source    string      `json:"source"`
	Test      string      `json:"test,omitempty"`
	Message   string      `json:"message"`

	Name string `json:"-"`
	// At indica o local (ex.: "assertion:1 in test-script", "prerequest-script:3:7", "request").
	At string `json:"-"`
	// Phase é script.PhasePreRequest ou script.PhaseTest (vazio em erro de requisição).
	Phase    string   `json:"-"`
	Index    int      `json:"-"`
	Stack    string   `json:"-"`
	Path     []string `json:"-"`
	Position int      `json:"-"`
}

// Summary é o resumo da rodada: os contadores da tabela do Newman, os tempos
// de resposta e as falhas.
type Summary struct {
	// Iterations.Failed fica em zero, como no Newman: a iteração não falha,
	// as requisições dela é que falham.
	Iterations Counter `json:"iterations"`
	// Requests conta toda requisição que saiu, as de pm.sendRequest
	// inclusive; Failed, as do plano que deram erro de rede.
	Requests          Counter          `json:"requests"`
	PrerequestScripts Counter          `json:"prerequestScripts"`
	TestScripts       Counter          `json:"testScripts"`
	Assertions        AssertionCounter `json:"assertions"`
	// DurationMS é a rodada inteira, atrasos inclusive.
	DurationMS float64 `json:"durationMs"`
	// Os tempos de resposta são das requisições do plano que tiveram
	// resposta; o desvio é o populacional, como no Newman.
	ResponseAverageMS float64   `json:"responseAverageMs"`
	ResponseMinMS     float64   `json:"responseMinMs"`
	ResponseMaxMS     float64   `json:"responseMaxMs"`
	ResponseSdMS      float64   `json:"responseSdMs"`
	BytesReceived     int64     `json:"bytesReceived"`
	Failures          []Failure `json:"failures"`

	// Items conta os itens visitados, pulados inclusive; PrerequestPhases e
	// TestPhases, as fases que chegaram a acontecer (uma por item, haja
	// script ou não). São os contadores items, prerequests e tests do
	// relatório json do Newman.
	Items            int `json:"-"`
	PrerequestPhases int `json:"-"`
	TestPhases       int `json:"-"`
	// Started e Completed são o começo e o fim da rodada.
	Started   time.Time `json:"-"`
	Completed time.Time `json:"-"`
	// DNS e FirstByte são as médias, mínimos, máximos e desvios das fases da
	// conexão que o transporte mediu (zeros sem medida).
	DNS       Stats `json:"-"`
	FirstByte Stats `json:"-"`
}

// Stats são média, mínimo, máximo e desvio padrão de uma série de tempos, em
// milissegundos.
type Stats struct {
	Average, Min, Max, Sd float64
}

// Event é um acontecimento da rodada. Um tipo só, com Type dizendo quais
// campos valem — é a forma que o SSE e os reporters consomem, e a que vira
// JSON (MarshalJSON escreve só os campos do tipo, com os nomes do contrato).
type Event struct {
	Type string
	// Time é quando o evento aconteceu.
	Time time.Time

	// start
	Collection Ref
	Plan       []ItemRef
	// start e iteration: o total de iterações da rodada.
	Iterations int

	// iteration, progress e request. Iteration começa em zero; Position é o
	// índice do item no plano.
	Iteration int
	Position  int
	Item      ItemRef

	// request
	Response ResponseSummary
	Tests    []script.TestResult
	Console  []script.ConsoleEntry
	Script   *script.ScriptReport
	Skipped  bool
	Next     *Next
	// Full é a resposta inteira, no JSON só quando a rodada foi pedida com
	// FullResponses (a tela que guarda respostas).
	Full *execution.Response
	// Raw é a resposta inteira, sempre presente em request, para os
	// reporters em Go (o json do Newman traz cabeçalhos e corpo). Não vai
	// para o JSON do evento.
	Raw *execution.Response
	// Failures são as falhas deste item, na ordem e com a numeração global
	// (FailureBase + índice + 1). Não vão para o JSON do evento: lá elas
	// chegam no resumo.
	Failures    []Failure
	FailureBase int
	// Scripts são os scripts que rodaram neste item, por fase; vem vazio
	// quando o motor de scripts não foi instrumentado (ver Instrument).
	Scripts []ScriptRun
	// Sent conta as requisições que este item pôs na rede, pm.sendRequest
	// inclusive.
	Sent int

	// done
	Summary *Summary
	Aborted bool
	Error   string
}

// ScriptRun é um script que rodou num item: em que fase, de quem, e o erro que
// o interrompeu (vazio quando chegou ao fim).
type ScriptRun struct {
	Phase string
	Name  string
	// ErrName, ErrMessage, Line e Column descrevem o erro do script.
	ErrName    string
	ErrMessage string
	Line       int
	Column     int
	Stack      string
}

// Failed diz se o script terminou em erro.
func (s ScriptRun) Failed() bool { return s.ErrName != "" || s.ErrMessage != "" }

// MarshalJSON serializa apenas os campos correspondentes ao Type do evento.
func (e Event) MarshalJSON() ([]byte, error) {
	switch e.Type {
	case EventStart:
		plan := e.Plan
		if plan == nil {
			plan = []ItemRef{}
		}
		return json.Marshal(struct {
			Type       string    `json:"type"`
			Collection Ref       `json:"collection"`
			Iterations int       `json:"iterations"`
			Plan       []ItemRef `json:"plan"`
		}{e.Type, e.Collection, e.Iterations, plan})
	case EventIteration:
		return json.Marshal(struct {
			Type       string `json:"type"`
			Iteration  int    `json:"iteration"`
			Iterations int    `json:"iterations"`
		}{e.Type, e.Iteration, e.Iterations})
	case EventProgress:
		return json.Marshal(struct {
			Type      string  `json:"type"`
			Iteration int     `json:"iteration"`
			Position  int     `json:"position"`
			Item      ItemRef `json:"item"`
		}{e.Type, e.Iteration, e.Position, itemJSON(e.Item)})
	case EventRequest:
		tests, console := e.Tests, e.Console
		if tests == nil {
			tests = []script.TestResult{}
		}
		if console == nil {
			console = []script.ConsoleEntry{}
		}
		return json.Marshal(struct {
			Type      string                `json:"type"`
			Iteration int                   `json:"iteration"`
			Position  int                   `json:"position"`
			Item      ItemRef               `json:"item"`
			Response  ResponseSummary       `json:"response"`
			Tests     []script.TestResult   `json:"tests"`
			Console   []script.ConsoleEntry `json:"console"`
			Script    *script.ScriptReport  `json:"script,omitempty"`
			Skipped   bool                  `json:"skipped,omitempty"`
			Next      *Next                 `json:"next,omitempty"`
			Full      *execution.Response   `json:"full,omitempty"`
		}{e.Type, e.Iteration, e.Position, itemJSON(e.Item), e.Response, tests, console, e.Script, e.Skipped, e.Next, e.Full})
	case EventDone:
		var summary Summary
		if e.Summary != nil {
			summary = *e.Summary
		}
		if summary.Failures == nil {
			summary.Failures = []Failure{}
		}
		return json.Marshal(struct {
			Type    string  `json:"type"`
			Summary Summary `json:"summary"`
			Aborted bool    `json:"aborted,omitempty"`
			Error   string  `json:"error,omitempty"`
		}{e.Type, summary, e.Aborted, e.Error})
	}
	return json.Marshal(struct {
		Type string `json:"type"`
	}{e.Type})
}

// itemJSON evita path nulo no JSON (a UI itera sobre ele).
func itemJSON(it ItemRef) ItemRef {
	if it.Path == nil {
		it.Path = []string{}
	}
	return it
}
