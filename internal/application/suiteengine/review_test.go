package suiteengine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Garante cancelamento em cada fase, laço de setNextRequest com engine real,
// schema JSON dos eventos e bordas da leitura de dados.

// cancelWhen cancela o contexto assim que cond for verdadeira (ou depois
// de um tempo de segurança), para o teste cancelar NO MEIO da fase certa.
func cancelWhen(t *testing.T, cond func() bool) (context.Context, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for !cond() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	return ctx, cancel
}

// assertAborted confere que a rodada acabou rápido, com done abortado e o
// cancelamento embrulhado em Outcome.Err.
func assertAborted(t *testing.T, out *Outcome, events []Event, start time.Time) {
	t.Helper()
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("a rodada levou %v depois do cancelamento", d)
	}
	if !out.Aborted || !errors.Is(out.Err, context.Canceled) {
		t.Errorf("abortada %v, erro %v", out.Aborted, out.Err)
	}
	done := events[len(events)-1]
	if done.Type != EventDone || !done.Aborted || done.Error == "" {
		t.Errorf("último evento = %+v", done)
	}
}

func TestCancelDuringSendStopsQuickly(t *testing.T) {
	s := newEchoServer(t)
	tree := []Node{reqNode(newReq("A", "GET", "{{base}}/slow?ms=20000")), reqNode(newReq("B", "GET", "{{base}}/echo"))}
	ctx, cancel := cancelWhen(t, func() bool { return len(s.requests()) > 0 })
	defer cancel()
	start := time.Now()
	out, events := runSuiteCtx(t, ctx, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: tree})
	assertAborted(t, out, events, start)
	if n := len(s.requests()); n != 1 {
		t.Errorf("o servidor recebeu %d requisições; B não podia sair", n)
	}
}

func TestCancelDuringPreScriptStopsQuickly(t *testing.T) {
	s := newEchoServer(t)
	started := make(chan struct{})
	tree := []Node{reqNode(withPre(newReq("A", "GET", "{{base}}/echo"), `console.log('entrou'); while (true) {}`))}
	ctx, cancel := cancelWhen(t, func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})
	defer cancel()
	go func() { time.Sleep(100 * time.Millisecond); close(started) }()
	start := time.Now()
	out, events := runSuiteCtx(t, ctx, realEngine(time.Minute), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: tree})
	assertAborted(t, out, events, start)
	if n := len(s.requests()); n != 0 {
		t.Errorf("a requisição saiu (%d) depois do cancelamento no pré-script", n)
	}
}

// O envio avulso roda os testes com context.WithoutCancel (para o "Parar"
// ainda ver os testes); numa rodada cancelada, um script de teste em laço não
// pode prender a rodada até o prazo do sandbox — a rodada liga
// engine.Policy.CancelTests.
func TestCancelDuringTestScriptStopsQuickly(t *testing.T) {
	s := newEchoServer(t)
	tree := []Node{
		reqNode(withTest(newReq("A", "GET", "{{base}}/echo"), `while (true) {}`)),
		reqNode(newReq("B", "GET", "{{base}}/echo")),
	}
	ctx, cancel := cancelWhen(t, func() bool { return len(s.requests()) > 0 })
	defer cancel()
	start := time.Now()
	out, events := runSuiteCtx(t, ctx, realEngine(time.Minute), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: tree})
	assertAborted(t, out, events, start)
	if n := len(s.requests()); n != 1 {
		t.Errorf("o servidor recebeu %d requisições", n)
	}
}

// Um setNextRequest para a própria requisição, sem contador, roda para
// sempre no Newman; aqui o teto encerra, e o cancelamento também.
func TestSetNextRequestLoopWithRealEngine(t *testing.T) {
	s := newEchoServer(t)
	loop := withTest(newReq("L", "GET", "{{base}}/echo"), `pm.execution.setNextRequest('L');`)
	cfg := Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(loop)}, MaxExecutions: 7}
	out, events := runSuite(t, realEngine(0), cfg)
	if !errors.Is(out.Err, ErrMaxExecutions) || !out.Aborted || len(s.requests()) != 7 {
		t.Errorf("teto: erro %v, abortada %v, servidor %d", out.Err, out.Aborted, len(s.requests()))
	}
	if done := events[len(events)-1]; done.Type != EventDone || !done.Aborted {
		t.Errorf("done = %+v", done)
	}

	cfg.MaxExecutions = -1 // sem teto: só o cancelamento para
	before := len(s.requests())
	ctx, cancel := cancelWhen(t, func() bool { return len(s.requests())-before >= 20 })
	defer cancel()
	start := time.Now()
	out, events = runSuiteCtx(t, ctx, realEngine(0), cfg)
	assertAborted(t, out, events, start)
}

// Verifica que cada evento serializado contém apenas as chaves esperadas.
func TestSuiteEventsMatchJSONContract(t *testing.T) {
	s := newEchoServer(t)
	tree := []Node{
		reqNode(withTest(newReq("A", "GET", "{{base}}/echo"), `pm.test('ok', function () {}); console.log('oi'); pm.execution.setNextRequest(null);`)),
		folderNode("P", script.Scripts{}, reqNode(withPre(newReq("B", "GET", "{{base}}/echo"), `pm.execution.skipRequest();`))),
	}
	var raw [][]byte
	obs := ObserverFunc(func(e Event) {
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, b)
	})
	if _, err := Run(t.Context(), realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: tree, Iterations: 1}, obs); err != nil {
		t.Fatal(err)
	}
	// Sem setNextRequest(null) B rodaria; com ele a iteração acaba em A. Roda
	// de novo só B para ver o evento de item pulado.
	if _, err := Run(t.Context(), realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: tree, Folders: []string{"P"}}, obs); err != nil {
		t.Fatal(err)
	}

	allowedKeys := map[string][]string{
		EventStart:     {"type", "collection", "iterations", "plan"},
		EventIteration: {"type", "iteration", "iterations"},
		EventProgress:  {"type", "iteration", "position", "item"},
		EventRequest:   {"type", "iteration", "position", "item", "response", "tests", "console", "script", "skipped", "next", "full"},
		EventDone:      {"type", "summary", "aborted", "error"},
	}
	requiredKeys := map[string][]string{
		EventStart:     {"type", "collection", "iterations", "plan"},
		EventIteration: {"type", "iteration", "iterations"},
		EventProgress:  {"type", "iteration", "position", "item"},
		EventRequest:   {"type", "iteration", "position", "item", "response", "tests", "console"},
		EventDone:      {"type", "summary"},
	}
	seen := map[string]int{}
	var sawSkipped, sawNext bool
	for _, b := range raw {
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		typ, _ := m["type"].(string)
		seen[typ]++
		for k := range m {
			if !slices.Contains(allowedKeys[typ], k) {
				t.Errorf("%s: chave fora do contrato %q em %s", typ, k, b)
			}
		}
		for _, k := range requiredKeys[typ] {
			if _, ok := m[k]; !ok {
				t.Errorf("%s: falta a chave %q em %s", typ, k, b)
			}
		}
		checkItem := func(v any) {
			it, ok := v.(map[string]any)
			if !ok {
				t.Errorf("%s: item não é objeto: %s", typ, b)
				return
			}
			for _, k := range []string{"id", "name", "method", "path"} {
				if _, ok := it[k]; !ok {
					t.Errorf("%s: item sem %q: %s", typ, k, b)
				}
			}
			if _, ok := it["path"].([]any); !ok {
				t.Errorf("%s: item.path não é lista: %s", typ, b)
			}
		}
		switch typ {
		case EventStart:
			col := m["collection"].(map[string]any)
			if col["id"] != "col" || col["name"] != "Exemplo" {
				t.Errorf("start.collection = %v", col)
			}
			for _, p := range m["plan"].([]any) {
				checkItem(p)
			}
		case EventIteration:
			if m["iteration"] != 0.0 {
				t.Errorf("a primeira iteração deveria ser 0: %s", b)
			}
		case EventProgress:
			checkItem(m["item"])
		case EventRequest:
			checkItem(m["item"])
			resp := m["response"].(map[string]any)
			for _, k := range []string{"status", "statusText", "durationMs", "size", "method", "url"} {
				if _, ok := resp[k]; !ok {
					t.Errorf("request.response sem %q: %s", k, b)
				}
			}
			for k := range resp {
				if !slices.Contains([]string{"status", "statusText", "durationMs", "size", "error", "method", "url"}, k) {
					t.Errorf("request.response com chave fora do contrato %q", k)
				}
			}
			if _, ok := m["tests"].([]any); !ok {
				t.Errorf("tests não é lista: %s", b)
			}
			if _, ok := m["console"].([]any); !ok {
				t.Errorf("console não é lista: %s", b)
			}
			if m["skipped"] == true {
				sawSkipped = true
				if resp["method"] != "GET" || !strings.Contains(resp["url"].(string), "/echo") {
					t.Errorf("item pulado sem método e URL: %s", b)
				}
			}
			if n, ok := m["next"].(map[string]any); ok {
				sawNext = true
				if n["set"] != true || n["target"] != nil {
					t.Errorf("next de setNextRequest(null) = %v", n)
				}
				if _, ok := n["target"]; !ok {
					t.Errorf("next sem target: %s", b)
				}
			}
		case EventDone:
			sum := m["summary"].(map[string]any)
			for _, k := range []string{"iterations", "requests", "prerequestScripts", "testScripts", "assertions", "durationMs",
				"responseAverageMs", "responseMinMs", "responseMaxMs", "responseSdMs", "bytesReceived", "failures"} {
				if _, ok := sum[k]; !ok {
					t.Errorf("summary sem %q: %s", k, b)
				}
			}
			if len(sum) != 12 {
				t.Errorf("summary com %d chaves, quer 12: %s", len(sum), b)
			}
			if a := sum["assertions"].(map[string]any); len(a) != 3 {
				t.Errorf("assertions = %v", a)
			}
			if _, ok := sum["failures"].([]any); !ok {
				t.Errorf("failures não é lista: %s", b)
			}
		}
	}
	if seen[EventStart] != 2 || seen[EventDone] != 2 || seen[EventRequest] != 2 || !sawSkipped || !sawNext {
		t.Errorf("eventos vistos %v, pulado %v, next %v", seen, sawSkipped, sawNext)
	}
}

// As falhas no resumo têm as chaves do contrato e o test só nas asserções.
func TestSummaryFailuresJSONContract(t *testing.T) {
	s := newEchoServer(t)
	tree := []Node{
		reqNode(withTest(newReq("A", "GET", "{{base}}/echo"), `pm.test('ruim', function () { pm.expect(1).to.eql(2); }); null.x;`)),
		reqNode(newReq("B", "GET", closedPortURL(t)+"/x")),
	}
	var doneJSON []byte
	_, err := Run(t.Context(), realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: tree}, ObserverFunc(func(e Event) {
		if e.Type == EventDone {
			doneJSON, _ = json.Marshal(e)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Summary struct {
			Failures []map[string]any `json:"failures"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(doneJSON, &m); err != nil {
		t.Fatal(err)
	}
	sources := []string{}
	for _, f := range m.Summary.Failures {
		sources = append(sources, f["source"].(string))
		_, hasTest := f["test"]
		if hasTest != (f["source"] == SourceAssertion) {
			t.Errorf("test presente %v numa falha %v", hasTest, f)
		}
		for k := range f {
			if !slices.Contains([]string{"iteration", "item", "source", "test", "message"}, k) {
				t.Errorf("falha com chave fora do contrato %q", k)
			}
		}
		if f["iteration"] != 0.0 || f["message"] == "" {
			t.Errorf("falha = %v", f)
		}
	}
	if got := strings.Join(sources, ","); got != "assertion,script,request" {
		t.Errorf("fontes = %s", got)
	}
}

// Os dados da iteração são só leitura: o que um script muda no objeto legado
// data não chega à requisição seguinte nem à iteração seguinte.
func TestIterationDataIsReadOnly(t *testing.T) {
	s := newEchoServer(t)
	tree := []Node{
		reqNode(withTest(newReq("A", "GET", "{{base}}/echo?u={{u}}"), `data.u = 'mexido'; try { pm.iterationData.set('u', 'mexido'); } catch (e) {}`)),
		reqNode(newReq("B", "GET", "{{base}}/echo?u={{u}}")),
	}
	_, _ = runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: tree,
		Data: []map[string]any{{"u": "um"}, {"u": "dois"}}})
	if got := strings.Join(s.queryValues("u"), ","); got != "um,um,dois,dois" {
		t.Errorf("u por requisição = %s", got)
	}
}

// Mais iterações que linhas: a última linha se repete; e as variáveis finais
// (KeepVariables) acompanham set e unset na ordem.
func TestFinalVariablesAndMutations(t *testing.T) {
	s := newEchoServer(t)
	tree := []Node{
		reqNode(withTest(newReq("A", "GET", "{{base}}/echo"), `pm.environment.set('tok', 'x' + pm.info.iteration); pm.globals.unset('velha'); pm.collectionVariables.set('n', 1);`)),
	}
	out, _ := runSuite(t, realEngine(0), Config{
		Collection: newCollection(s.URL, script.Scripts{}), Tree: tree, Iterations: 2,
		Environment: &environment.Environment{Name: "dev", Variables: []shared.KeyValue{kv("tok", "inicial")}},
		Globals:     []shared.KeyValue{kv("velha", "1"), kv("fica", "2")},
	})
	if got, _ := finalVar(out, "environment", "tok"); got != "x1" {
		t.Errorf("tok = %q", got)
	}
	if _, ok := finalVar(out, "globals", "velha"); ok {
		t.Error("velha deveria ter saído das globais")
	}
	if got, _ := finalVar(out, "globals", "fica"); got != "2" {
		t.Errorf("fica = %q", got)
	}
	if got, _ := finalVar(out, "collection", "n"); got != "1" {
		t.Errorf("n = %q", got)
	}
	if len(out.Mutations) != 6 {
		t.Errorf("mutações = %+v", out.Mutations)
	}
}

func TestParseCSVEdgeCases(t *testing.T) {
	cases := []struct {
		name, csv string
		want      []map[string]any
	}{
		{"vírgula dentro de aspas", "a,b\n\"x, y\",2\n", []map[string]any{{"a": "x, y", "b": 2.0}}},
		{"cabeçalho repetido: a última coluna vence", "a,a\n1,2\n", []map[string]any{{"a": 2.0}}},
		{"linha em branco no meio é ignorada", "a\n1\n\n2\n", []map[string]any{{"a": 1.0}, {"a": 2.0}}},
		{"número grande sem aspas perde precisão como no JavaScript", "a\n12345678901234567890\n", []map[string]any{{"a": 12345678901234567890.0}}},
		{"aspas no cabeçalho", "\"nome completo\",b\nx,y\n", []map[string]any{{"nome completo": "x", "b": "y"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseCSV([]byte(tc.csv))
			if err != nil {
				t.Fatal(err)
			}
			if !equalRows(got, tc.want) {
				t.Errorf("ParseCSV = %#v, quer %#v", got, tc.want)
			}
		})
	}
}

func equalRows(a, b []map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
		for k, v := range a[i] {
			if b[i][k] != v {
				return false
			}
		}
	}
	return true
}

// Ponto e vírgula (o CSV do Excel em português) não é separador no Newman: o
// arquivo viraria uma coluna só, com o nome "a;b", e toda variável ficaria
// literal na requisição. Melhor um erro que diga o que fazer.
func TestParseCSVSemicolonReturnsClearError(t *testing.T) {
	for _, csv := range []string{"a;b\n1;2\n", "\xEF\xBB\xBFnome;idade\r\nAna;3\r\n", "a\tb\n1\t2\n"} {
		_, err := ParseCSV([]byte(csv))
		if err == nil || !strings.Contains(err.Error(), "vírgula") {
			t.Errorf("ParseCSV(%q) = %v, quer erro sobre o separador", csv, err)
		}
	}
	// Uma coluna só com ponto e vírgula entre aspas é um nome legítimo.
	if got, err := ParseCSV([]byte("\"a;b\"\n1\n")); err != nil || got[0]["a;b"] != 1.0 {
		t.Errorf("coluna citada com ';': %v %v", got, err)
	}
}

// O teto padrão é folga sobre o tamanho natural da rodada: um arquivo de
// dados grande roda inteiro, e um laço de setNextRequest ainda para.
func TestDefaultMaxExecutionsAllowsLargeRun(t *testing.T) {
	ex := &fakeExecutor{}
	out, _ := runSuite(t, ex, Config{Collection: &collection.Collection{Name: "c"}, Tree: []Node{reqNode(newReq("A", "GET", "u"))}, Iterations: DefaultMaxExecutions + 50})
	if out.Err != nil || len(ex.calls) != DefaultMaxExecutions+50 {
		t.Errorf("chamadas %d, erro %v", len(ex.calls), out.Err)
	}
	ex = &fakeExecutor{}
	loop := newReq("L", "GET", "u")
	loop.Scripts.PreRequest = "next:L"
	out, _ = runSuite(t, ex, Config{Collection: &collection.Collection{Name: "c"}, Tree: []Node{reqNode(loop)}})
	if !errors.Is(out.Err, ErrMaxExecutions) || len(ex.calls) != DefaultMaxExecutions+1 {
		t.Errorf("laço: chamadas %d, erro %v", len(ex.calls), out.Err)
	}
	if got := defaultMaxExecutions(3, int(^uint(0)>>1)); got != int(^uint(0)>>1) {
		t.Errorf("defaultMaxExecutions saturado = %d", got)
	}
}
