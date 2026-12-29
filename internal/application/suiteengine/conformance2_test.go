package suiteengine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Testes de falhas, modos de parada, scripts de requisição, cookies, herança
// de autenticação, redirecionamentos, prazos e atraso.

func treeCN13() []Node {
	a := withTest(newReq("A", "GET", "{{base}}/status/200"), `pm.test('passa', function () { pm.expect(pm.response.code).to.eql(200); });
		pm.test('falha', function () { pm.expect(pm.response.code).to.eql(418); });
		pm.test('passa depois', function () { pm.expect(true).to.be.true; });
		pm.collectionVariables.set('depois_da_falha', 'sim');`)
	b := withTest(newReq("B", "GET", "{{base}}/status/200"), `pm.test('b', function () {});`)
	return []Node{reqNode(a), reqNode(b)}
}

func TestCN13FailedAssertionWithoutBail(t *testing.T) {
	s := newEchoServer(t)
	out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: treeCN13()})
	assertCounts(t, out.Summary, counts{"", "2/0", "", "2/0", "4/1"})
	if v, _ := finalVar(out, engine.ScopeCollection, "depois_da_falha"); v != "sim" {
		t.Errorf("depois_da_falha = %q", v)
	}
	f := out.Summary.Failures
	if len(f) != 1 {
		t.Fatalf("falhas = %+v", f)
	}
	want := Failure{Iteration: 0, Item: FailureItem{ID: "A", Name: "A"}, Source: SourceAssertion, Test: "falha",
		Message: "expected 200 to deeply equal 418", Name: "AssertionError", At: "assertion:1 in test-script"}
	if g := f[0]; g.Iteration != want.Iteration || g.Item != want.Item || g.Source != want.Source || g.Test != want.Test ||
		g.Message != want.Message || g.Name != want.Name || g.At != want.At {
		t.Errorf("falha = %+v\nquer %+v", g, want)
	}
	if out.Aborted || out.Err != nil {
		t.Errorf("abortada %v, erro %v", out.Aborted, out.Err)
	}
}

func TestCN14FailedAssertionWithBail(t *testing.T) {
	s := newEchoServer(t)
	out, events := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: treeCN13(), Iterations: 3, StopOnFailure: true})
	if n := len(s.requests()); n != 1 {
		t.Errorf("servidor recebeu %d", n)
	}
	assertCounts(t, out.Summary, counts{"1/0", "1/0", "", "", "3/1"})
	if len(out.Summary.Failures) != 1 { // uma vez só
		t.Errorf("falhas = %+v", out.Summary.Failures)
	}
	if v, _ := finalVar(out, engine.ScopeCollection, "depois_da_falha"); v != "sim" {
		t.Errorf("o script de A não rodou inteiro: %q", v)
	}
	if !out.Aborted || out.Err != nil {
		t.Errorf("abortada %v, erro %v", out.Aborted, out.Err)
	}
	if done := events[len(events)-1]; done.Type != EventDone || !done.Aborted || done.Error != "" {
		t.Errorf("done = %+v", done)
	}

	// --bail folder (parar no erro) não para em asserção.
	out, _ = runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: treeCN13(), Iterations: 3, StopOnError: true})
	assertCounts(t, out.Summary, counts{requests: "6/0", assertions: "12/3"})
	if out.Aborted {
		t.Error("parar no erro parou numa asserção")
	}
}

func TestCN15ScriptError(t *testing.T) {
	s := newEchoServer(t)
	build := func(testOfA string) []Node {
		a := withPre(newReq("A", "GET", "{{base}}/echo?n=A"), `pm.collectionVariables.set('antes', '1');
funcaoQueNaoExiste();
pm.collectionVariables.set('depois', '1');`)
		a.Scripts.Test = testOfA
		b := withTest(newReq("B", "GET", "{{base}}/echo?n=B"), `pm.test('b', function () {});`)
		return []Node{reqNode(a), reqNode(b)}
	}
	testOfA := `pm.test('a respondeu', function () { pm.response.to.have.status(200); });`

	t.Run("como o Newman", func(t *testing.T) {
		before := len(s.requests())
		out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: build(testOfA),
			Policy: engine.Policy{SendAfterPreRequestError: true}})
		if got := strings.Join(s.queryValues("n")[before:], ","); got != "A,B" {
			t.Errorf("servidor viu %s", got)
		}
		assertCounts(t, out.Summary, counts{"", "2/0", "1/1", "2/0", "2/0"})
		f := out.Summary.Failures
		if len(f) != 1 || f[0].Name != "ReferenceError" || f[0].Source != SourceScript || !strings.HasPrefix(f[0].At, "prerequest-script:2:") || f[0].Item.Name != "A" {
			t.Errorf("falhas = %+v", f)
		}
		if _, ok := finalVar(out, engine.ScopeCollection, "depois"); ok {
			t.Error("o script seguiu depois da exceção")
		}
		if v, _ := finalVar(out, engine.ScopeCollection, "antes"); v != "1" {
			t.Errorf("antes = %q", v)
		}
	})
	t.Run("padrão do Resqui: não envia", func(t *testing.T) {
		before := len(s.requests())
		out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: build(testOfA)})
		if got := strings.Join(s.queryValues("n")[before:], ","); got != "B" {
			t.Errorf("servidor viu %s", got)
		}
		assertCounts(t, out.Summary, counts{"", "1/0", "1/1", "1/0", "1/0"})
	})
	t.Run("com bail", func(t *testing.T) {
		before := len(s.requests())
		out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: build(testOfA),
			Policy: engine.Policy{SendAfterPreRequestError: true}, StopOnFailure: true})
		if n := len(s.requests()) - before; n != 0 {
			t.Errorf("servidor recebeu %d", n)
		}
		assertCounts(t, out.Summary, counts{"", "0/0", "1/1", "", ""})
		if len(out.Summary.Failures) != 1 {
			t.Errorf("falhas = %+v", out.Summary.Failures)
		}
	})
	t.Run("erro no teste", func(t *testing.T) {
		out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: build(`pm.test('antes', function () {}); null.x; pm.test('depois', function () {});`),
			Policy: engine.Policy{SendAfterPreRequestError: true}})
		assertCounts(t, out.Summary, counts{requests: "2/0", tests: "2/1", assertions: "2/0"})
		var inTest []Failure
		for _, f := range out.Summary.Failures {
			if f.Phase == script.PhaseTest {
				inTest = append(inTest, f)
			}
		}
		if len(inTest) != 1 || inTest[0].Name != "TypeError" || !strings.HasPrefix(inTest[0].At, "test-script") {
			t.Errorf("falhas do teste = %+v", inTest)
		}
	})
}

func TestCN16RequestError(t *testing.T) {
	s := newEchoServer(t)
	build := func() []Node {
		a := withTest(newReq("A", "GET", closedPortURL(t)+"/x"), `pm.test('tem resposta', function () { pm.expect(pm.response).to.be.an('object'); });`)
		b := withTest(newReq("B", "GET", "{{base}}/echo"), `pm.test('b', function () {});`)
		return []Node{reqNode(a), reqNode(b)}
	}
	out, events := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: build()})
	assertCounts(t, out.Summary, counts{"", "2/1", "", "2/0", "2/1"})
	f := out.Summary.Failures
	if len(f) != 2 || f[0].At != "request" || f[0].Item.Name != "A" || f[1].At != "assertion:0 in test-script" ||
		f[1].Message != "expected undefined to be an object" {
		t.Errorf("falhas = %+v", f)
	}
	if events[3].Response.Error == "" || events[3].Response.Status != 0 {
		t.Errorf("evento de A = %+v", events[3].Response)
	}

	out, _ = runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: build(), StopOnFailure: true})
	assertCounts(t, out.Summary, counts{"", "1/1", "", "0/0", "0/0"})
	if len(out.Summary.Failures) != 1 {
		t.Errorf("falhas com bail = %+v", out.Summary.Failures)
	}
}

func TestCN17SendRequestFeedsVariable(t *testing.T) {
	s := newEchoServer(t)
	r1 := withPre(newReq("R1", "GET", "{{base}}/echo"), `pm.sendRequest(pm.variables.replaceIn('{{base}}/token'), function (err, res) {
			pm.test('token obtido', function () {
				pm.expect(err).to.equal(null);
				pm.expect(res.code).to.eql(200);
			});
			pm.environment.set('token', res.json().token);
		});`)
	r1.Headers = []shared.KeyValue{kv("Authorization", "Bearer {{token}}")}
	withTest(r1, `pm.test('token chegou', function () {
			pm.expect(pm.response.json().headers.authorization).to.eql('Bearer abc123');
		});`)
	out, events := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(r1)}, Environment: &environment.Environment{Name: "dev"}})
	got := s.requests()
	if len(got) != 2 || got[0].Path != "/token" || got[1].Path != "/echo" || got[1].Header.Get("Authorization") != "Bearer abc123" {
		t.Errorf("servidor viu %+v", got)
	}
	assertCounts(t, out.Summary, counts{"", "2/0", "1/0", "1/0", "2/0"})
	if v, _ := finalVar(out, engine.ScopeEnvironment, "token"); v != "abc123" {
		t.Errorf("token = %q", v)
	}
	if events[3].Sent != 2 {
		t.Errorf("Sent do item = %d", events[3].Sent)
	}
}

func TestCN18LegacySyntax(t *testing.T) {
	s := newEchoServer(t)
	r1 := withTest(newReq("R1", "GET", "{{base}}/echo?value=42"), `tests["status 200"] = responseCode.code === 200;
		tests["falha legada"] = responseBody.indexOf("isto-nao-existe") !== -1;
		var corpo = JSON.parse(responseBody);
		postman.setEnvironmentVariable("legado", corpo.query.value[0]);
		postman.setGlobalVariable("lg", 7);
		tests["cabecalho"] = postman.getResponseHeader("Content-Type").indexOf("json") !== -1;
		tests["tempo"] = responseTime >= 0;
		pm.test("pm.test vem antes", function () {});`)
	out, events := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(r1)}, Environment: &environment.Environment{Name: "dev"}})
	var names []string
	for _, tr := range events[3].Tests {
		names = append(names, tr.Name)
	}
	if got := strings.Join(names, "|"); got != "pm.test vem antes|status 200|falha legada|cabecalho|tempo" {
		t.Errorf("asserções = %s", got)
	}
	assertCounts(t, out.Summary, counts{assertions: "5/1"})
	if f := out.Summary.Failures; len(f) != 1 || f[0].Test != "falha legada" || f[0].Message != "expected false to be truthy" || f[0].At != "assertion:2 in test-script" {
		t.Errorf("falhas = %+v", f)
	}
	if v, _ := finalVar(out, engine.ScopeEnvironment, "legado"); v != "42" {
		t.Errorf("legado = %q", v)
	}
	if v, _ := finalVar(out, engine.ScopeGlobals, "lg"); v != "7" {
		t.Errorf("lg = %q", v)
	}
}

func TestCN19DynamicVariables(t *testing.T) {
	s := newEchoServer(t)
	r1 := newReq("R1", "POST", "{{base}}/echo")
	r1.Headers = []shared.KeyValue{kv("X-Req", "{{$randomUUID}}")}
	r1.Body = collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{"a":"{{$guid}}","b":"{{$guid}}","ts":{{$timestamp}},"n":{{$randomInt}},"iso":"{{$isoTimestamp}}"}`}
	withTest(r1, `var j = pm.response.json().json;
		var uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;
		pm.test('guid', function () {
			pm.expect(j.a).to.match(uuid);
			pm.expect(j.b).to.match(uuid);
			pm.expect(j.a).to.not.eql(j.b);
		});
		pm.test('timestamp em segundos', function () {
			pm.expect(Math.abs(j.ts - Math.floor(Date.now() / 1000))).to.be.below(5);
		});
		pm.test('randomInt', function () {
			pm.expect(j.n).to.be.within(0, 1000);
			pm.expect(Math.floor(j.n)).to.eql(j.n);
		});
		pm.test('iso', function () { pm.expect(new Date(j.iso).toISOString()).to.eql(j.iso); });
		pm.test('replaceIn', function () {
			pm.expect(pm.variables.replaceIn('{{$randomInt}}')).to.match(/^\d+$/);
			pm.expect(pm.variables.replaceIn('{{$naoExiste}}')).to.eql('{{$naoExiste}}');
		});
		pm.test('cabecalho', function () {
			pm.expect(pm.response.json().headers['x-req']).to.match(uuid);
		});`)
	out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(r1)}, Iterations: 2})
	assertCounts(t, out.Summary, counts{assertions: "12/0"})
	got := s.requests()
	if len(got) != 2 || got[0].Body == got[1].Body {
		t.Errorf("as duas iterações mandaram o mesmo corpo: %+v", got)
	}
	if !strings.Contains(r1.Body.Raw, "{{$guid}}") {
		t.Error("a definição da requisição mudou")
	}
}

func TestCN20RequestMutationDoesNotPersist(t *testing.T) {
	s := newEchoServer(t)
	r1 := newReq("R1", "POST", "{{base}}/echo")
	r1.Headers = []shared.KeyValue{kv("Content-Type", "application/json")}
	r1.Body = collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{"a":1}`}
	withPre(r1, `pm.request.headers.add({ key: 'X-Iter', value: String(pm.info.iteration) });
		pm.request.headers.upsert({ key: 'X-Fixo', value: 'v' });
		pm.request.body.raw = JSON.stringify({ a: 2, iter: pm.info.iteration });`)
	withTest(r1, `var eco = pm.response.json();
		pm.test('header da iteração', function () {
			pm.expect(eco.headers['x-iter']).to.eql(String(pm.info.iteration));
			pm.expect(eco.headers['x-fixo']).to.eql('v');
		});
		pm.test('corpo mutado', function () {
			pm.expect(eco.json).to.eql({ a: 2, iter: pm.info.iteration });
		});`)
	out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(r1)}, Iterations: 2})
	assertCounts(t, out.Summary, counts{assertions: "4/0"})
	got := s.requests()
	if len(got) != 2 || len(got[1].Header.Values("X-Iter")) != 1 || got[1].Header.Get("X-Iter") != "1" {
		t.Errorf("segunda iteração: %+v", got)
	}
	if len(r1.Headers) != 1 || r1.Body.Raw != `{"a":1}` {
		t.Errorf("a requisição salva mudou: %+v %q", r1.Headers, r1.Body.Raw)
	}
}

func TestCN21CookiesAcrossRequestsAndIterations(t *testing.T) {
	s := newEchoServer(t)
	login := withTest(newReq("Login", "GET", "{{base}}/cookies/set?sid=abc"), `pm.test('jar entre iterações', function () {
			var recebidos = pm.response.json().cookies;
			if (pm.info.iteration === 0) { pm.expect(recebidos).to.not.have.property('sid'); }
			else { pm.expect(recebidos.sid).to.eql('abc'); }
		});`)
	profile := withTest(newReq("Perfil", "GET", "{{base}}/echo"), `pm.test('cookie enviado', function () {
			pm.expect(pm.response.json().cookies.sid).to.eql('abc');
		});`)
	out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(login), reqNode(profile)}, Iterations: 2})
	assertCounts(t, out.Summary, counts{assertions: "4/0"})
	cookies, err := out.Jar.CookiesFor(s.URL)
	if err != nil || len(cookies) != 1 || cookies[0].Name != "sid" || cookies[0].Value != "abc" || !cookies[0].HostOnly {
		t.Errorf("jar = %+v %v", cookies, err)
	}

	// Variante (b): o cookie recebido num salto vai no salto seguinte.
	hop := withTest(newReq("Salto", "GET", "{{base}}/redirect-to?status=302&url=/echo&cookie=r=1"), `pm.test('cookie do salto', function () {
			pm.expect(pm.response.json().cookies.r).to.eql('1');
		});`)
	out, _ = runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(hop)}})
	assertCounts(t, out.Summary, counts{assertions: "1/0"})
}

func TestCN22AuthInheritance(t *testing.T) {
	s := newEchoServer(t)
	col := newCollection(s.URL, script.Scripts{})
	col.Auth = collection.Auth{Type: collection.AuthBearer, Token: "{{tok}}"}
	col.Variables = append(col.Variables, kv("tok", "col-123"))
	testNode := func(r *collection.Request, code string) Node {
		return reqNode(withTest(r, `var h = pm.response.json().headers; pm.test('auth', function () { `+code+` });`))
	}
	inheritFolder := newReq("herda da pasta", "GET", "{{base}}/echo")
	noAuth := newReq("sem auth", "GET", "{{base}}/echo")
	noAuth.Auth = collection.Auth{Type: collection.AuthNone}
	own := newReq("própria", "GET", "{{base}}/echo")
	own.Auth = collection.Auth{Type: collection.AuthAPIKey, Key: "X-Key", APIValue: "k1", In: "header"}
	inheritCol := newReq("herda da coleção", "GET", "{{base}}/echo")
	root := withPre(newReq("raiz herda", "GET", "{{base}}/echo"), `pm.collectionVariables.set('tok', 'novo-456');`)
	admin := folderNode("Admin", script.Scripts{},
		testNode(inheritFolder, `pm.expect(h.authorization).to.eql('Basic YWRtaW46czNjcjN0');`),
		testNode(noAuth, `pm.expect(h).to.not.have.property('authorization');`),
		testNode(own, `pm.expect(h).to.not.have.property('authorization'); pm.expect(h['x-key']).to.eql('k1');`))
	admin.Folder.Auth = collection.Auth{Type: collection.AuthBasic, Username: "admin", Password: "s3cr3t"}
	tree := []Node{
		admin,
		folderNode("Público", script.Scripts{}, testNode(inheritCol, `pm.expect(h.authorization).to.eql('Bearer col-123');`)),
		testNode(root, `pm.expect(h.authorization).to.eql('Bearer novo-456');`),
	}
	out, _ := runSuite(t, realEngine(0), Config{Collection: col, Tree: tree})
	assertCounts(t, out.Summary, counts{assertions: "5/0"})

	// Variante: rodar só a pasta não muda a herança.
	out, _ = runSuite(t, realEngine(0), Config{Collection: col, Tree: tree, Folders: []string{"Admin"}})
	assertCounts(t, out.Summary, counts{assertions: "3/0"})
}

func TestCN23Redirects(t *testing.T) {
	s := newEchoServer(t)
	r2 := newReq("R2", "POST", "{{base}}/redirect-to?status=302&url=/echo")
	r2.Body = collection.Body{Mode: collection.BodyRaw, Raw: "x"}
	r3 := newReq("R3", "POST", "{{base}}/redirect-to?status=307&url=/echo")
	r3.Body = collection.Body{Mode: collection.BodyRaw, Raw: "x"}
	tree := []Node{
		reqNode(withTest(newReq("R1", "GET", "{{base}}/redirect/2"), `pm.test('r1', function () { pm.response.to.have.status(200); pm.expect(pm.response.json().path).to.eql('/echo'); });`)),
		reqNode(withTest(r2, `pm.test('r2', function () { var j = pm.response.json(); pm.expect(j.method).to.eql('GET'); pm.expect(j.body).to.eql(''); });`)),
		reqNode(withTest(r3, `pm.test('r3', function () { var j = pm.response.json(); pm.expect(j.method).to.eql('POST'); pm.expect(j.body).to.eql('x'); });`)),
	}
	out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: tree})
	assertCounts(t, out.Summary, counts{requests: "3/0", assertions: "3/0"})

	// --ignore-redirects: cada uma vê o próprio 3xx.
	_, events := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: tree,
		Override: func(o *collection.RunOptions) error { o.FollowRedirects = false; return nil }})
	var statuses []int
	for _, e := range events {
		if e.Type == EventRequest {
			statuses = append(statuses, e.Response.Status)
		}
	}
	if len(statuses) != 3 || statuses[0] != 302 || statuses[1] != 302 || statuses[2] != 307 {
		t.Errorf("status sem seguir = %v", statuses)
	}

	// Saltos demais viram erro de requisição.
	out, _ = runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(newReq("longe", "GET", "{{base}}/redirect/11"))}})
	if f := out.Summary.Failures; len(f) != 1 || f[0].At != "request" {
		t.Errorf("falhas = %+v", f)
	}
}

func TestCN24Timeouts(t *testing.T) {
	s := newEchoServer(t)
	t.Run("por requisição", func(t *testing.T) {
		start := time.Now()
		out, _ := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}),
			Tree:     []Node{reqNode(newReq("R1", "GET", "{{base}}/slow?ms=3000")), reqNode(newReq("R2", "GET", "{{base}}/echo"))},
			Override: func(o *collection.RunOptions) error { o.TimeoutSeconds = 1; return nil }})
		assertCounts(t, out.Summary, counts{requests: "2/1"})
		if d := time.Since(start); d > 2500*time.Millisecond {
			t.Errorf("a rodada levou %v", d)
		}
	})
	t.Run("por script", func(t *testing.T) {
		before := len(s.requests())
		out, _ := runSuite(t, realEngine(300*time.Millisecond), Config{Collection: newCollection(s.URL, script.Scripts{}),
			Tree:   []Node{reqNode(withPre(newReq("R1", "GET", "{{base}}/echo?n=1"), `while (true) {}`)), reqNode(newReq("R2", "GET", "{{base}}/echo?n=2"))},
			Policy: engine.Policy{SendAfterPreRequestError: true}})
		assertCounts(t, out.Summary, counts{requests: "2/0", pre: "1/1"})
		if got := strings.Join(s.queryValues("n")[before:], ","); got != "1,2" {
			t.Errorf("servidor viu %s", got)
		}
	})
	t.Run("da rodada inteira", func(t *testing.T) {
		before := len(s.requests())
		ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
		defer cancel()
		out, events := runSuiteCtx(t, ctx, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{
			reqNode(newReq("S1", "GET", "{{base}}/slow?ms=300")), reqNode(newReq("S2", "GET", "{{base}}/slow?ms=300")), reqNode(newReq("E", "GET", "{{base}}/echo")),
		}})
		if !out.Aborted || !errors.Is(out.Err, context.DeadlineExceeded) {
			t.Errorf("abortada %v, erro %v", out.Aborted, out.Err)
		}
		for _, c := range s.requests()[before:] {
			if c.Path == "/echo" {
				t.Error("a terceira rodou")
			}
		}
		if done := events[len(events)-1]; done.Type != EventDone || !done.Aborted || done.Error == "" {
			t.Errorf("done = %+v", done)
		}
	})
}

func TestCN25DelayBetweenRequests(t *testing.T) {
	s := newEchoServer(t)
	const delay = 150 * time.Millisecond
	start := time.Now()
	out, events := runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Delay: delay, Tree: []Node{
		reqNode(newReq("A", "GET", "{{base}}/echo")), reqNode(newReq("B", "GET", "{{base}}/echo")), reqNode(newReq("C", "GET", "{{base}}/echo")),
	}})
	got := s.requests()
	if len(got) != 3 {
		t.Fatalf("servidor recebeu %d", len(got))
	}
	if d := got[0].At.Sub(start); d < delay {
		t.Errorf("a primeira chegou %v depois do começo", d)
	}
	for i := 1; i < 3; i++ {
		if d := got[i].At.Sub(got[i-1].At); d < delay {
			t.Errorf("chegadas %d e %d separadas por %v", i-1, i, d)
		}
	}
	if out.Summary.DurationMS < 450 {
		t.Errorf("duração = %v ms", out.Summary.DurationMS)
	}
	for _, e := range events {
		if e.Type == EventRequest && e.Response.DurationMS >= float64(delay.Milliseconds()) {
			t.Errorf("o tempo de %s inclui o atraso: %v", e.Item.Name, e.Response.DurationMS)
		}
	}
}

// Variável desligada no ambiente não existe na rodada.
func TestCN26DisabledEnvironmentVarIgnored(t *testing.T) {
	s := newEchoServer(t)
	r := newReq("R", "GET", "{{base}}/echo?k={{k}}")
	_, _ = runSuite(t, realEngine(0), Config{Collection: newCollection(s.URL, script.Scripts{}), Tree: []Node{reqNode(r)},
		Environment: &environment.Environment{Name: "dev", Variables: []shared.KeyValue{{Key: "k", Value: "x", Enabled: false}}}})
	if got := s.requests(); len(got) != 1 || !strings.Contains(got[0].Query, "k=%7B%7Bk%7D%7D") && !strings.Contains(got[0].Query, "k={{k}}") {
		t.Errorf("servidor viu %+v", got)
	}
}
