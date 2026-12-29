package suiteengine

import (
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Cenários de execução da rodada sobre engine real, sandbox JS e servidor de eco.

func TestCN01ScriptOrderAcrossLevels(t *testing.T) {
	s := newEchoServer(t)
	sc := func(n string) script.Scripts {
		return script.Scripts{PreRequest: traceScript(`'pre:` + n + ` '`), Test: traceScript(`'test:` + n + ` '`)}
	}
	build := func(f1 script.Scripts) Config {
		r1, r0 := newReq("R1", "GET", "{{base}}/echo"), newReq("R0", "GET", "{{base}}/echo")
		r1.Scripts, r0.Scripts = sc("r1"), sc("r0")
		return Config{Collection: newCollection(s.URL, sc("c")), Tree: []Node{
			folderNode("F1", f1, folderNode("F2", sc("f2"), reqNode(r1))), reqNode(r0),
		}}
	}
	out, _ := runSuite(t, realEngine(0), build(sc("f1")))
	if got, _ := finalVar(out, engine.ScopeCollection, "trace"); got != "pre:c pre:f1 pre:f2 pre:r1 test:c test:f1 test:f2 test:r1 pre:c pre:r0 test:c test:r0 " {
		t.Errorf("rastro = %q", got)
	}
	if n := len(s.requests()); n != 2 {
		t.Errorf("servidor recebeu %d", n)
	}
	assertCounts(t, out.Summary, counts{"1/0", "2/0", "6/0", "6/0", "0/0"})

	// Variante: sem o teste de F1 (o "disabled" do Postman).
	out, _ = runSuite(t, realEngine(0), build(script.Scripts{PreRequest: sc("f1").PreRequest}))
	if got, _ := finalVar(out, engine.ScopeCollection, "trace"); strings.Contains(got, "test:f1") {
		t.Errorf("rastro = %q", got)
	}
	assertCounts(t, out.Summary, counts{tests: "5/0"})
}

func TestCN02RequestOrder(t *testing.T) {
	s := newEchoServer(t)
	r := func(n string) Node { return reqNode(newReq(n, "GET", "{{base}}/echo?nome="+n)) }
	tree := []Node{
		r("A"),
		folderNode("F1", script.Scripts{}, r("B"), folderNode("F1a", script.Scripts{}, r("C")), r("D")),
		r("E"),
		folderNode("F2", script.Scripts{}, r("F")),
	}
	col := newCollection(s.URL, script.Scripts{Test: `pm.collectionVariables.set('ordem', (pm.collectionVariables.get('ordem') || '') + pm.info.requestName + ',');`})
	out, _ := runSuite(t, realEngine(0), Config{Collection: col, Tree: tree})
	if got, _ := finalVar(out, engine.ScopeCollection, "ordem"); got != "A,B,C,D,E,F," {
		t.Errorf("ordem = %q", got)
	}
	if got := strings.Join(s.queryValues("nome"), ","); got != "A,B,C,D,E,F" {
		t.Errorf("servidor viu %s", got)
	}
	assertCounts(t, out.Summary, counts{requests: "6/0", tests: "6/0"})
}

func TestCN03FiveScopesPrecedence(t *testing.T) {
	s := newEchoServer(t)
	t.Run("com dados", func(t *testing.T) {
		url := "{{base}}/echo?v={{v}}&g={{soG}}&c={{soC}}&e={{soE}}&d={{soD}}"
		own := `pm.expect(pm.globals.get('v')).to.eql('global');
			pm.expect(pm.collectionVariables.get('v')).to.eql('collection');
			pm.expect(pm.environment.get('v')).to.eql('environment');
			pm.expect(pm.iterationData.get('v')).to.eql('data');`
		r1 := withTest(newReq("R1", "GET", url), `var q = pm.response.json().query;
			pm.test('r1', function () {
				pm.expect(q.v[0]).to.eql('data');
				pm.expect([q.g[0], q.c[0], q.e[0], q.d[0]]).to.eql(['g', 'c', 'e', 'd']);
				pm.expect(pm.variables.get('v')).to.eql('data');
				`+own+`
			});`)
		r2 := withPre(withTest(newReq("R2", "GET", url), `var q = pm.response.json().query;
			pm.test('r2', function () {
				pm.expect(q.v[0]).to.eql('local');
				pm.expect(pm.variables.get('v')).to.eql('local');
				`+own+`
			});`), `pm.variables.set('v', 'local');`)
		r3 := withPre(withTest(newReq("R3", "GET", url), `pm.test('r3', function () { pm.expect(pm.response.json().query.v[0]).to.eql('data'); });`),
			`pm.variables.unset('v');`)
		col := newCollection(s.URL, script.Scripts{})
		col.Variables = append(col.Variables, kv("v", "collection"), kv("soC", "c"))
		out, _ := runSuite(t, realEngine(0), Config{
			Collection: col, Tree: []Node{reqNode(r1), reqNode(r2), reqNode(r3)},
			Globals:     []shared.KeyValue{kv("v", "global"), kv("soG", "g")},
			Environment: &environment.Environment{Name: "dev", Variables: []shared.KeyValue{kv("v", "environment"), kv("soE", "e")}},
			Data:        []map[string]any{{"v": "data", "soD": "d"}},
		})
		assertCounts(t, out.Summary, counts{assertions: "3/0"})
	})
	t.Run("sem dados", func(t *testing.T) {
		url := "{{base}}/echo?v={{v}}&g={{soG}}&c={{soC}}&e={{soE}}"
		item := func(name, want, pre string) Node {
			r := withTest(newReq(name, "GET", url), `pm.test('`+name+`', function () { pm.expect(pm.response.json().query.v[0]).to.eql('`+want+`'); });`)
			return reqNode(withPre(r, pre))
		}
		r4 := withPre(withTest(newReq("R4", "GET", url), `pm.test('r4', function () {
				pm.expect(pm.variables.has('v')).to.eql(false);
				pm.expect(pm.variables.replaceIn('{{v}}')).to.eql('{{v}}');
			});`), `pm.globals.unset('v');`)
		col := newCollection(s.URL, script.Scripts{})
		col.Variables = append(col.Variables, kv("v", "collection"), kv("soC", "c"))
		out, _ := runSuite(t, realEngine(0), Config{
			Collection: col,
			Tree: []Node{item("R1", "environment", ""), item("R2", "collection", `pm.environment.unset('v');`),
				item("R3", "global", `pm.collectionVariables.unset('v');`), reqNode(r4)},
			Globals:     []shared.KeyValue{kv("v", "global"), kv("soG", "g")},
			Environment: &environment.Environment{Name: "dev", Variables: []shared.KeyValue{kv("v", "environment"), kv("soE", "e")}},
		})
		assertCounts(t, out.Summary, counts{assertions: "4/0"})
		for _, scope := range []string{engine.ScopeGlobals, engine.ScopeCollection, engine.ScopeEnvironment} {
			if _, ok := finalVar(out, scope, "v"); ok {
				t.Errorf("v continua em %s", scope)
			}
		}
		for scope, key := range map[string]string{engine.ScopeGlobals: "soG", engine.ScopeCollection: "soC", engine.ScopeEnvironment: "soE"} {
			if _, ok := finalVar(out, scope, key); !ok {
				t.Errorf("%s sumiu de %s", key, scope)
			}
		}
	})
}

func TestCN04PersistenceAcrossRequestsAndIterations(t *testing.T) {
	s := newEchoServer(t)
	r1 := withPre(newReq("R1", "GET", "{{base}}/echo"), `function inc(escopo, chave) { escopo.set(chave, Number(escopo.get(chave) || 0) + 1); }
		inc(pm.globals, 'g'); inc(pm.collectionVariables, 'c');
		inc(pm.environment, 'e'); inc(pm.variables, 'l');`)
	r2 := withTest(newReq("R2", "GET", "{{base}}/echo"), `var esperado = pm.info.iteration + 1;
		pm.test('persistiram', function () {
			pm.expect(pm.globals.get('g')).to.eql(esperado);
			pm.expect(pm.collectionVariables.get('c')).to.eql(esperado);
			pm.expect(pm.environment.get('e')).to.eql(esperado);
			pm.expect(pm.variables.get('l')).to.eql(esperado);
		});`)
	out, _ := runSuite(t, realEngine(0), Config{
		Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(r1), reqNode(r2)}, Iterations: 3,
		Environment: &environment.Environment{Name: "dev"},
	})
	assertCounts(t, out.Summary, counts{"3/0", "6/0", "", "", "3/0"})
	for scope, key := range map[string]string{engine.ScopeGlobals: "g", engine.ScopeCollection: "c", engine.ScopeEnvironment: "e"} {
		if got, _ := finalVar(out, scope, key); got != "3" {
			t.Errorf("%s.%s = %q, quer 3", scope, key, got)
		}
	}
	for _, scope := range []string{engine.ScopeGlobals, engine.ScopeCollection, engine.ScopeEnvironment} {
		if _, ok := finalVar(out, scope, "l"); ok {
			t.Errorf("a local l foi parar em %s", scope)
		}
	}
}

func TestCN05CSVData(t *testing.T) {
	s := newEchoServer(t)
	data, err := ParseCSV([]byte("user,age,code,active\nalice,30,\"007\",true\nbob,41,\"008\",false\ncarol,25,\"009\",true\n"))
	if err != nil {
		t.Fatal(err)
	}
	r1 := withTest(newReq("R1", "GET", "{{base}}/echo?user={{user}}&age={{age}}&code={{code}}"), `var nomes = ['alice', 'bob', 'carol'], codigos = ['007', '008', '009'];
		var i = Math.min(pm.info.iteration, nomes.length - 1);
		var q = pm.response.json().query;
		pm.collectionVariables.set('count', pm.info.iterationCount);
		pm.test('linha certa', function () {
			pm.expect(pm.iterationData.get('user')).to.eql(nomes[i]);
			pm.expect(q.user[0]).to.eql(nomes[i]);
			pm.expect(q.code[0]).to.eql(codigos[i]);
		});
		pm.test('tipos do CSV', function () {
			pm.expect(pm.iterationData.get('age')).to.be.a('number');
			pm.expect(pm.iterationData.get('code')).to.be.a('string');
			pm.expect(pm.iterationData.get('active')).to.be.a('string');
		});
		pm.test('legado', function () {
			pm.expect(data.user).to.eql(nomes[i]);
			pm.expect(iteration).to.eql(pm.info.iteration);
		});`)
	cases := []struct {
		n                 int
		users, assertions string
		iterations, count string
	}{
		{0, "alice,bob,carol", "9/0", "3/0", "3"},
		{5, "alice,bob,carol,carol,carol", "15/0", "5/0", "5"},
		{2, "alice,bob", "6/0", "2/0", "2"},
	}
	for _, tc := range cases {
		before := len(s.requests())
		out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(r1)}, Data: data, Iterations: tc.n})
		assertCounts(t, out.Summary, counts{iterations: tc.iterations, assertions: tc.assertions})
		if got := strings.Join(s.queryValues("user")[before:], ","); got != tc.users {
			t.Errorf("-n %d: user = %s, quer %s", tc.n, got, tc.users)
		}
		if got, _ := finalVar(out, engine.ScopeCollection, "count"); got != tc.count {
			t.Errorf("-n %d: iterationCount = %s", tc.n, got)
		}
		if got := s.queryValues("code")[before]; got != "007" {
			t.Errorf("code chegou como %q", got)
		}
	}
}

func TestCN06JSONData(t *testing.T) {
	s := newEchoServer(t)
	data, err := ParseData([]byte(`[
		{"user": "alice", "age": 30, "tags": ["a", "b"], "active": true,  "perfil": {"plano": "pro"}},
		{"user": "bob",   "age": 41, "tags": [],         "active": false, "perfil": {"plano": "free"}}
	]`), "")
	if err != nil {
		t.Fatal(err)
	}
	r1 := newReq("R1", "POST", "{{base}}/echo")
	r1.Body = collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{"user":"{{user}}","age":{{age}},"active":{{active}}}`}
	withTest(r1, `var linha = pm.iterationData.toObject();
		pm.test('corpo com os tipos', function () {
			pm.expect(pm.response.json().json).to.eql({user: linha.user, age: linha.age, active: linha.active});
		});
		pm.test('tipos preservados', function () {
			pm.expect(pm.iterationData.get('age')).to.be.a('number');
			pm.expect(pm.iterationData.get('active')).to.be.a('boolean');
			pm.expect(pm.iterationData.get('tags')).to.be.an('array');
			pm.expect(pm.iterationData.get('perfil').plano).to.eql(['pro', 'free'][pm.info.iteration]);
		});`)
	out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(r1)}, Data: data})
	assertCounts(t, out.Summary, counts{iterations: "2/0", assertions: "4/0"})
	if len(out.Summary.Failures) != 0 {
		t.Errorf("falhas: %+v", out.Summary.Failures)
	}
	// Variante: objeto na raiz é erro antes de começar.
	if _, err := ParseData([]byte(`{"user": "alice"}`), ""); err == nil {
		t.Error("objeto na raiz deveria ser recusado")
	}
}

// ---- setNextRequest e skipRequest (conferidos no modelo da pesquisa) ----

func orderedCollection(base string) *collection.Collection {
	return newCollection(base, script.Scripts{Test: `pm.collectionVariables.set('ordem', (pm.collectionVariables.get('ordem') || '') + pm.info.requestName + ',');`})
}

func TestCN07SetNextRequestLoopWithCounter(t *testing.T) {
	s := newEchoServer(t)
	tree := []Node{
		reqNode(newReq("Start", "GET", "{{base}}/echo?nome=Start")),
		reqNode(withTest(newReq("Poll", "GET", "{{base}}/echo?nome=Poll"), `var n = Number(pm.collectionVariables.get('n') || 0) + 1;
			pm.collectionVariables.set('n', n);
			if (n < 3) { pm.execution.setNextRequest('Poll'); }
			pm.test('rodou', function () {});`)),
		reqNode(newReq("Done", "GET", "{{base}}/echo?nome=Done")),
	}
	out, events := runSuite(t, realEngine(0), Config{Collection: orderedCollection(s.URL), Tree: tree})
	if got := requestOrder(events); got != "Start,Poll,Poll,Poll,Done" {
		t.Errorf("ordem = %s", got)
	}
	assertCounts(t, out.Summary, counts{"1/0", "5/0", "", "8/0", "3/0"})
	if n, _ := finalVar(out, engine.ScopeCollection, "n"); n != "3" {
		t.Errorf("n = %s", n)
	}

	out, events = runSuite(t, realEngine(0), Config{Collection: orderedCollection(s.URL), Tree: tree, Iterations: 2})
	if got := requestOrder(events); got != "Start,Poll,Poll,Poll,Done,Start,Poll,Done" {
		t.Errorf("ordem com -n 2 = %s", got)
	}
	assertCounts(t, out.Summary, counts{"2/0", "8/0", "", "12/0", "4/0"})
	if n, _ := finalVar(out, engine.ScopeCollection, "n"); n != "4" {
		t.Errorf("n = %s", n)
	}
}

func TestCN08LastSetNextRequestWins(t *testing.T) {
	s := newEchoServer(t)
	build := func(testOfA string) []Node {
		a := withPre(newReq("A", "GET", "{{base}}/echo"), `pm.execution.setNextRequest('D');`)
		a.Scripts.Test = testOfA
		return []Node{reqNode(a), reqNode(newReq("B", "GET", "{{base}}/echo")), reqNode(newReq("C", "GET", "{{base}}/echo")), reqNode(newReq("D", "GET", "{{base}}/echo"))}
	}
	out, events := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: build(`pm.execution.setNextRequest('B');
		postman.setNextRequest('C');
		pm.collectionVariables.set('a_done', 'yes');`)})
	if got := requestOrder(events); got != "A,C,D" {
		t.Errorf("ordem = %s", got)
	}
	if v, _ := finalVar(out, engine.ScopeCollection, "a_done"); v != "yes" {
		t.Errorf("a_done = %q", v)
	}
	assertCounts(t, out.Summary, counts{requests: "3/0"})

	out, events = runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: build("")})
	if got := requestOrder(events); got != "A,D" {
		t.Errorf("ordem da variante = %s", got)
	}
	assertCounts(t, out.Summary, counts{requests: "2/0"})
}

func TestCN09NullAndMissingTargetEndIteration(t *testing.T) {
	s := newEchoServer(t)
	for _, target := range []string{"null", "'Inexistente'"} {
		tree := []Node{
			reqNode(withTest(newReq("A", "GET", "{{base}}/echo"), `if (pm.info.iteration === 0) { pm.execution.setNextRequest(`+target+`); }`)),
			reqNode(newReq("B", "GET", "{{base}}/echo")), reqNode(newReq("C", "GET", "{{base}}/echo")),
		}
		out, events := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: tree, Iterations: 2})
		if got := requestOrder(events); got != "A,A,B,C" {
			t.Errorf("%s: ordem = %s", target, got)
		}
		assertCounts(t, out.Summary, counts{iterations: "2/0", requests: "4/0"})
		if len(out.Summary.Failures) != 0 || out.Aborted {
			t.Errorf("%s: falhas %+v, abortada %v", target, out.Summary.Failures, out.Aborted)
		}
		// Alvo inexistente avisa; null encerra sem aviso.
		if wantWarn := target != "null"; (len(out.Warnings) > 0) != wantWarn {
			t.Errorf("%s: avisos = %q", target, out.Warnings)
		}
		if target != "null" && (events[3].Script == nil || len(events[3].Script.Warnings) == 0) {
			t.Errorf("o aviso não chegou ao relato da requisição: %+v", events[3])
		}
	}
}

func TestCN10DuplicateNameAndID(t *testing.T) {
	s := newEchoServer(t)
	build := func(target string) []Node {
		x1, x2 := newReq("X", "GET", "{{base}}/echo?qual=1"), newReq("X", "GET", "{{base}}/echo?qual=2")
		x1.ID, x2.ID = "x1", "x2"
		return []Node{
			reqNode(withTest(newReq("A", "GET", "{{base}}/echo?qual=A"), `pm.execution.setNextRequest('`+target+`');`)),
			reqNode(x1), reqNode(newReq("B", "GET", "{{base}}/echo?qual=B")), reqNode(x2), reqNode(newReq("C", "GET", "{{base}}/echo?qual=C")),
		}
	}
	out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: build("X")})
	if got := strings.Join(s.queryValues("qual"), ","); got != "A,2,C" {
		t.Errorf("por nome: servidor viu %s", got)
	}
	assertCounts(t, out.Summary, counts{requests: "3/0"})

	before := len(s.requests())
	out, _ = runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: build("x1")})
	if got := strings.Join(s.queryValues("qual")[before:], ","); got != "A,1,B,2,C" {
		t.Errorf("por id: servidor viu %s", got)
	}
	assertCounts(t, out.Summary, counts{requests: "5/0"})
}

func TestCN11SetNextRequestInFolderRun(t *testing.T) {
	s := newEchoServer(t)
	build := func(testOfA string) Config {
		col := newCollection(s.URL, script.Scripts{PreRequest: traceScript(`'c:' + pm.info.requestName + ' '`)})
		return Config{Collection: col, Tree: []Node{
			folderNode("F1", script.Scripts{PreRequest: traceScript(`'f1:' + pm.info.requestName + ' '`)},
				reqNode(withTest(newReq("A", "GET", "{{base}}/echo?n=A"), testOfA)), reqNode(newReq("B", "GET", "{{base}}/echo?n=B"))),
			folderNode("F2", script.Scripts{}, reqNode(newReq("C", "GET", "{{base}}/echo?n=C"))),
			reqNode(newReq("R", "GET", "{{base}}/echo?n=R")),
		}}
	}
	t.Run("alvo fora da pasta", func(t *testing.T) {
		cfg := build(`pm.execution.setNextRequest('C');`)
		cfg.Folders = []string{"F1"}
		before := len(s.requests())
		out, _ := runSuite(t, realEngine(0), cfg)
		if got := strings.Join(s.queryValues("n")[before:], ","); got != "A" {
			t.Errorf("servidor viu %s", got)
		}
		if tr, _ := finalVar(out, engine.ScopeCollection, "trace"); tr != "c:A f1:A " {
			t.Errorf("rastro = %q", tr)
		}
		assertCounts(t, out.Summary, counts{iterations: "1/0", requests: "1/0"})
	})
	t.Run("pasta sem setNextRequest", func(t *testing.T) {
		cfg := build("")
		cfg.Folders = []string{"F1"}
		out, _ := runSuite(t, realEngine(0), cfg)
		if tr, _ := finalVar(out, engine.ScopeCollection, "trace"); tr != "c:A f1:A c:B f1:B " {
			t.Errorf("rastro = %q", tr)
		}
	})
	t.Run("várias pastas na ordem da coleção", func(t *testing.T) {
		cfg := build("")
		cfg.Folders = []string{"R", "F1"}
		_, events := runSuite(t, realEngine(0), cfg)
		if got := requestOrder(events); got != "A,B,R" {
			t.Errorf("ordem = %s", got)
		}
	})
	for _, sel := range [][]string{{"Nope"}, {"F1", "Nope"}} {
		cfg := build("")
		cfg.Folders = sel
		before := len(s.requests())
		if _, err := Run(t.Context(), realEngine(0), cfg, nil); err == nil {
			t.Errorf("%v: deveria recusar antes de começar", sel)
		}
		if len(s.requests()) != before {
			t.Errorf("%v: o servidor recebeu requisição", sel)
		}
	}
}

func TestCN12SkipRequest(t *testing.T) {
	s := newEchoServer(t)
	col := orderedCollection(s.URL)
	col.Scripts.PreRequest = `pm.collectionVariables.set('pre_' + pm.info.requestName, 'col');
		if (pm.info.requestName === 'B') { pm.execution.skipRequest(); }`
	b := withPre(withTest(newReq("B", "GET", "{{base}}/echo?n=B"), `pm.test('nunca roda', function () { throw new Error('x'); });`),
		`pm.collectionVariables.set('b_proprio', 'rodou');`)
	tree := []Node{reqNode(newReq("A", "GET", "{{base}}/echo?n=A")), reqNode(b), reqNode(newReq("C", "GET", "{{base}}/echo?n=C"))}
	out, events := runSuite(t, realEngine(0), Config{Collection: col, Tree: tree})
	if got := strings.Join(s.queryValues("n"), ","); got != "A,C" {
		t.Errorf("servidor viu %s", got)
	}
	if o, _ := finalVar(out, engine.ScopeCollection, "ordem"); o != "A,C," {
		t.Errorf("ordem = %q", o)
	}
	for _, n := range []string{"A", "B", "C"} {
		if v, _ := finalVar(out, engine.ScopeCollection, "pre_"+n); v != "col" {
			t.Errorf("pre_%s = %q", n, v)
		}
	}
	if _, ok := finalVar(out, engine.ScopeCollection, "b_proprio"); ok {
		t.Error("o pré-script de B rodou")
	}
	assertCounts(t, out.Summary, counts{"", "2/0", "3/0", "2/0", "0/0"})
	if len(out.Summary.Failures) != 0 {
		t.Errorf("falhas: %+v", out.Summary.Failures)
	}
	var skipped Event
	for _, e := range events {
		if e.Type == EventRequest && e.Item.Name == "B" {
			skipped = e
		}
	}
	if !skipped.Skipped || skipped.Response.Method != "GET" || !strings.HasSuffix(skipped.Response.URL, "/echo?n=B") {
		t.Errorf("evento de B = %+v", skipped)
	}

	// Variante: skipRequest num teste é erro de script comum, e a rodada segue.
	c := withTest(newReq("C", "GET", "{{base}}/echo"), `pm.execution.skipRequest();`)
	out, _ = runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(c), reqNode(newReq("D", "GET", "{{base}}/echo"))}})
	if f := out.Summary.Failures; len(f) != 1 || f[0].Source != SourceScript || !strings.HasPrefix(f[0].At, "test-script") {
		t.Errorf("falhas = %+v", f)
	}
	assertCounts(t, out.Summary, counts{requests: "2/0", tests: "1/1"})
}
