package suiteengine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	domscript "github.com/lasfh/resqui/internal/domain/script"
)

// Verifica que o JSON de cada tipo de evento contém apenas os campos previstos.
func TestEventJSONContract(t *testing.T) {
	target := "B"
	item := ItemRef{ID: "r1", Name: "Listar", Method: "GET", Path: []string{"Usuários"}}
	cases := []struct {
		ev   Event
		want string
	}{
		{Event{Type: EventStart, Collection: Ref{ID: "c", Name: "Exemplo"}, Iterations: 2, Plan: []ItemRef{item}, Iteration: 9},
			`{"type":"start","collection":{"id":"c","name":"Exemplo"},"iterations":2,"plan":[{"id":"r1","name":"Listar","method":"GET","path":["Usuários"]}]}`},
		{Event{Type: EventIteration, Iteration: 0, Iterations: 2},
			`{"type":"iteration","iteration":0,"iterations":2}`},
		{Event{Type: EventProgress, Iteration: 1, Position: 0, Item: ItemRef{ID: "r", Name: "R", Method: "GET"}},
			`{"type":"progress","iteration":1,"position":0,"item":{"id":"r","name":"R","method":"GET","path":[]}}`},
		{Event{Type: EventRequest, Iteration: 0, Position: 3, Item: item,
			Response: ResponseSummary{Status: 200, StatusText: "OK", DurationMS: 12.5, Size: 10, Method: "GET", URL: "http://x/"},
			Tests:    []domscript.TestResult{{Name: "ok", Passed: true, Phase: "test"}},
			Next:     &Next{Set: true, Target: &target}, Raw: &execution.Response{Body: "segredo"}, Failures: []Failure{{Message: "x"}}},
			`{"type":"request","iteration":0,"position":3,"item":{"id":"r1","name":"Listar","method":"GET","path":["Usuários"]},` +
				`"response":{"status":200,"statusText":"OK","durationMs":12.5,"size":10,"method":"GET","url":"http://x/"},` +
				`"tests":[{"name":"ok","passed":true,"phase":"test"}],"console":[],"next":{"set":true,"target":"B"}}`},
		{Event{Type: EventRequest, Skipped: true, Next: &Next{Set: true}, Response: ResponseSummary{Error: "falhou"}},
			`{"type":"request","iteration":0,"position":0,"item":{"id":"","name":"","method":"","path":[]},` +
				`"response":{"status":0,"statusText":"","durationMs":0,"size":0,"error":"falhou","method":"","url":""},` +
				`"tests":[],"console":[],"skipped":true,"next":{"set":true,"target":null}}`},
		{Event{Type: EventDone, Aborted: true, Error: "rodada interrompida", Summary: &Summary{
			Iterations: Counter{1, 0}, Assertions: AssertionCounter{3, 1, 1}, DurationMS: 10, BytesReceived: 5,
			Failures: []Failure{{Iteration: 0, Item: FailureItem{"r1", "Listar"}, Source: SourceAssertion, Test: "t", Message: "m", At: "x", Name: "AssertionError"}},
		}},
			`{"type":"done","summary":{"iterations":{"total":1,"failed":0},"requests":{"total":0,"failed":0},` +
				`"prerequestScripts":{"total":0,"failed":0},"testScripts":{"total":0,"failed":0},` +
				`"assertions":{"total":3,"failed":1,"skipped":1},"durationMs":10,"responseAverageMs":0,"responseMinMs":0,` +
				`"responseMaxMs":0,"responseSdMs":0,"bytesReceived":5,` +
				`"failures":[{"iteration":0,"item":{"id":"r1","name":"Listar"},"source":"assertion","test":"t","message":"m"}]},` +
				`"aborted":true,"error":"rodada interrompida"}`},
	}
	for _, tc := range cases {
		b, err := json.Marshal(tc.ev)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != tc.want {
			t.Errorf("%s:\n got %s\nquer %s", tc.ev.Type, b, tc.want)
		}
	}
	// full só quando pedido, e então com a resposta inteira.
	b, _ := json.Marshal(Event{Type: EventRequest, Full: &execution.Response{Status: 201}})
	if !strings.Contains(string(b), `"full":{"status":201`) {
		t.Errorf("full = %s", b)
	}
}

// fakeExecutor responde sem rede: cada requisição devolve 200, e o script
// "falso" da requisição (o texto do pré-script) diz o setNextRequest.
type fakeExecutor struct {
	calls []engine.Input
	delay time.Duration
}

func (f *fakeExecutor) Execute(ctx context.Context, in engine.Input) (*engine.Result, error) {
	f.calls = append(f.calls, in)
	if f.delay > 0 {
		select {
		case <-ctx.Done():
		case <-time.After(f.delay):
		}
	}
	res := &engine.Result{Response: &execution.Response{Status: 200, StatusText: "OK", DurationMS: 1, Size: 2,
		Request: execution.ExecutedRequest{Method: in.Request.Method, URL: in.Request.URL}}, Sent: 1, RequestSent: true, Scopes: in.Scopes}
	if res.Scopes == nil {
		res.Scopes = engine.NewScopes(in.Context, in.Data, in.Locals)
	}
	if target, ok := strings.CutPrefix(in.Request.Scripts.PreRequest, "next:"); ok {
		res.Next = engine.NextRequest{Set: true, Target: &target}
	}
	return res, nil
}

func TestMaxExecutionsStopsLoop(t *testing.T) {
	ex := &fakeExecutor{}
	loop := newReq("L", "GET", "http://x/")
	loop.Scripts.PreRequest = "next:L"
	out, events := runSuite(t, ex, Config{Collection: &collection.Collection{Name: "c"}, Tree: []Node{reqNode(loop)}, MaxExecutions: 5})
	if len(ex.calls) != 5 || !out.Aborted || !errors.Is(out.Err, ErrMaxExecutions) {
		t.Errorf("chamadas %d, abortada %v, erro %v", len(ex.calls), out.Aborted, out.Err)
	}
	if done := events[len(events)-1]; !strings.Contains(done.Error, "teto") {
		t.Errorf("done = %+v", done)
	}
}

func TestCancelDuringDelayStops(t *testing.T) {
	ex := &fakeExecutor{}
	ctx, cancel := context.WithCancel(t.Context())
	cfg := Config{Collection: &collection.Collection{Name: "c"}, Tree: []Node{reqNode(newReq("A", "GET", "http://x/")), reqNode(newReq("B", "GET", "http://x/"))},
		Delay: time.Hour}
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	start := time.Now()
	out, _ := runSuiteCtx(t, ctx, ex, cfg)
	if time.Since(start) > 5*time.Second || len(ex.calls) != 0 || !errors.Is(out.Err, context.Canceled) {
		t.Errorf("chamadas %d, erro %v", len(ex.calls), out.Err)
	}
}

// As variáveis locais de partida entram na primeira requisição; nas
// seguintes, o escopo que o engine devolveu segue sozinho (senão um
// pm.variables.set seria apagado pela variável inicial).
func TestInitialLocalsOnlyOnFirstRequest(t *testing.T) {
	ex := &fakeExecutor{}
	cfg := Config{Collection: &collection.Collection{Name: "c"}, Tree: []Node{reqNode(newReq("A", "GET", "u")), reqNode(newReq("B", "GET", "u"))},
		Locals: map[string]string{"x": "1"}, Data: []map[string]any{{"d": 1.0}, {"d": 2.0}}}
	_, _ = runSuite(t, ex, cfg)
	if len(ex.calls) != 4 {
		t.Fatalf("chamadas = %d", len(ex.calls))
	}
	if ex.calls[0].Locals == nil || ex.calls[1].Locals != nil || ex.calls[1].Scopes == nil {
		t.Errorf("Locals/Scopes por chamada: %+v", ex.calls)
	}
	if ex.calls[2].Data["d"] != 2.0 || ex.calls[2].Info.Iteration != 1 || ex.calls[2].Info.IterationCount != 2 {
		t.Errorf("terceira chamada = %+v", ex.calls[2])
	}
	if ex.calls[0].Jar == nil || ex.calls[0].Jar != ex.calls[3].Jar {
		t.Error("o jar não atravessou a rodada")
	}
}

func TestEmptyPlanFinishesWithNoIterations(t *testing.T) {
	out, events := runSuite(t, &fakeExecutor{}, Config{Collection: &collection.Collection{Name: "c"}})
	if len(events) != 2 || events[0].Type != EventStart || events[1].Type != EventDone || out.Summary.Iterations.Total != 0 {
		t.Errorf("eventos = %+v", events)
	}
}

func TestStopOnErrorWithNetworkFailure(t *testing.T) {
	s := newEchoServer(t)
	tree := []Node{
		reqNode(withTest(newReq("A", "GET", closedPortURL(t)+"/x"), `pm.test('nunca roda', function () {});`)),
		reqNode(newReq("B", "GET", "{{base}}/echo")),
	}
	out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, domscript.Scripts{}), Tree: tree, StopOnError: true})
	if !out.Aborted || !errors.Is(out.Err, ErrStoppedOnError) || len(s.requests()) != 0 {
		t.Errorf("abortada %v, erro %v, servidor %d", out.Aborted, out.Err, len(s.requests()))
	}
	assertCounts(t, out.Summary, counts{requests: "1/1", tests: "0/0", assertions: "0/0"})
}

// Sem Instrument a rodada funciona: os scripts são contados pela cadeia do
// item e cada fase relata o primeiro erro.
func TestWithoutInstrumentCountsFromChain(t *testing.T) {
	s := newEchoServer(t)
	raw := engine.New(httpclient.New(), engine.Options{Logger: discardLogger(),
		Scripts: script.New(script.Options{Logger: discardLogger(), Sender: engine.ScriptHost{}, Cookies: engine.ScriptHost{}})})
	a := withPre(withTest(newReq("A", "GET", "{{base}}/echo"), `pm.test('ok', function () {}); pm.test('ruim', function () { pm.expect(1).to.eql(2); });`),
		`pm.variables.set('x', 1);`)
	out, _ := runSuite(t, raw, Config{Collection: newCollection(s.URL, domscript.Scripts{Test: `pm.test('col', function () {});`}), Tree: []Node{reqNode(a)}})
	assertCounts(t, out.Summary, counts{"1/0", "1/0", "1/0", "2/0", "3/1"})
	if f := out.Summary.Failures; len(f) != 1 || f[0].Test != "ruim" || f[0].At != "assertion:2 in test-script" { // sem o embrulho, o índice conta a fase inteira
		t.Errorf("falhas = %+v", f)
	}
}

// Fora de uma rodada o embrulho só repassa: o mesmo engine serve ao "Enviar".
func TestInstrumentOutsideSuitePassesThrough(t *testing.T) {
	s := newEchoServer(t)
	e := realEngine(0)
	r := withTest(newReq("A", "GET", s.URL+"/echo"), `pm.test('ok', function () { pm.response.to.have.status(200); });`)
	res, err := e.Execute(t.Context(), engine.Input{Request: r, Options: collection.DefaultRunOptions()})
	if err != nil || len(res.Response.Tests) != 1 || !res.Response.Tests[0].Passed {
		t.Fatalf("res = %+v, err %v", res, err)
	}
}

// Com FullResponses o evento leva a resposta inteira; a resposta inteira
// sempre vai em Raw, para os reporters.
func TestFullResponseOnlyWhenRequested(t *testing.T) {
	for _, wantFull := range []bool{false, true} {
		_, events := runSuite(t, &fakeExecutor{}, Config{Collection: &collection.Collection{Name: "c"}, Tree: []Node{reqNode(newReq("A", "GET", "u"))}, FullResponses: wantFull})
		ev := events[3]
		if ev.Raw == nil || (ev.Full != nil) != wantFull {
			t.Errorf("pedir=%v: Full %v Raw %v", wantFull, ev.Full, ev.Raw)
		}
	}
}

// Com --bail, a asserção reprovada no pré-script impede o envio (o Newman faz
// igual); sem ele, a requisição sai e a rodada segue.
func TestFailedAssertionInPreScript(t *testing.T) {
	s := newEchoServer(t)
	tree := []Node{
		reqNode(withTest(withPre(newReq("A", "GET", "{{base}}/echo?n=A"), `pm.test('pre', function () { pm.expect(1).to.eql(2); });`),
			`pm.test('teste', function () {});`)),
		reqNode(newReq("B", "GET", "{{base}}/echo?n=B")),
	}
	out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, domscript.Scripts{}), Tree: tree})
	if got := strings.Join(s.queryValues("n"), ","); got != "A,B" {
		t.Errorf("sem bail o servidor viu %s", got)
	}
	if f := out.Summary.Failures; len(f) != 1 || f[0].At != "assertion:0 in prerequest-script" {
		t.Errorf("falhas = %+v", f) // o lugar diz o tipo real do script
	}

	before := len(s.requests())
	out, events := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, domscript.Scripts{}), Tree: tree, StopOnFailure: true})
	if n := len(s.requests()) - before; n != 0 {
		t.Errorf("com bail o servidor recebeu %d", n)
	}
	assertCounts(t, out.Summary, counts{requests: "0/0", pre: "1/0", tests: "0/0", assertions: "1/1"})
	if events[3].Skipped || !out.Aborted {
		t.Errorf("evento %+v, abortada %v", events[3], out.Aborted)
	}
}
