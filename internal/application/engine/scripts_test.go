package engine

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	domscript "github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Testes com o sandbox JavaScript real ligado ao engine.

func realEngine() *Engine {
	scripts := script.New(script.Options{Logger: discardLogger(), Sender: ScriptHost{}, Cookies: ScriptHost{}})
	return New(httpclient.New(), Options{Scripts: scripts, Logger: discardLogger()})
}

func execRun(t *testing.T, e *Engine, in Input) *Result {
	t.Helper()
	if in.Options == (collection.RunOptions{}) {
		in.Options = collection.DefaultRunOptions()
	}
	res, err := e.Execute(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if s := res.Response.Script; s != nil && (s.PreRequestError != "" || s.TestError != "") {
		t.Logf("erros de script: pre=%q test=%q", s.PreRequestError, s.TestError)
	}
	return res
}

func assertTestsPassed(t *testing.T, resp *execution.Response, count int) {
	t.Helper()
	if len(resp.Tests) != count {
		t.Fatalf("testes = %+v, quer %d", resp.Tests, count)
	}
	for _, r := range resp.Tests {
		if !r.Passed {
			t.Errorf("teste %q reprovou: %s", r.Name, r.Error)
		}
	}
}

func TestTokenCapturedInTestUsedInNext(t *testing.T) {
	var received atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"token":"tk-777","expira":3600}`)
			return
		}
		received.Store(r.Header.Get("Authorization"))
	}))
	t.Cleanup(srv.Close)

	e := realEngine()
	env := &environment.Environment{Name: "local", Variables: []shared.KeyValue{kv("base", srv.URL)}}
	ctx := Context{Environment: env}
	scopes := NewScopes(ctx, nil, nil)

	login := execRun(t, e, Input{
		Request: &collection.Request{Name: "Login", Method: "POST", URL: "{{base}}/login", Scripts: domscript.Scripts{Test: `
			pm.test('status 200', () => pm.response.to.have.status(200));
			const corpo = pm.response.json();
			pm.environment.set('token', corpo.token);
			pm.environment.set('expira', corpo.expira);
		`}},
		Context: ctx, Scopes: scopes,
	})
	assertTestsPassed(t, login.Response, 1)
	if len(login.Mutations) != 2 || login.Mutations[0] != (Mutation{Scope: ScopeEnvironment, Key: "token", Value: "tk-777"}) ||
		login.Mutations[1].Value != "3600" {
		t.Errorf("mutações = %+v", login.Mutations)
	}

	profile := execRun(t, e, Input{
		Request: &collection.Request{Method: "GET", URL: "{{base}}/perfil", Auth: collection.Auth{Type: collection.AuthBearer, Token: "{{token}}"},
			Scripts: domscript.Scripts{Test: `pm.test('tipo mantido', () => pm.expect(pm.environment.get('expira')).to.equal(3600));`}},
		Context: ctx, Scopes: login.Scopes,
	})
	assertTestsPassed(t, profile.Response, 1)
	if received.Load() != "Bearer tk-777" {
		t.Errorf("authorization = %v", received.Load())
	}
}

func TestHMACSignatureInPreRequest(t *testing.T) {
	const secret = "chave-de-teste"
	var valid atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(r.Method + "\n" + r.URL.Path + "\n" + string(body)))
		expected := hex.EncodeToString(mac.Sum(nil))
		valid.Store(hmac.Equal([]byte(expected), []byte(r.Header.Get("X-Assinatura"))))
	}))
	t.Cleanup(srv.Close)

	res := execRun(t, realEngine(), Input{
		Request: &collection.Request{
			Method: "POST", URL: srv.URL + "/pedidos",
			Body: collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{"item":"café","qtd":2}`},
			Scripts: domscript.Scripts{PreRequest: `
				const enc = new TextEncoder();
				const corpo = pm.request.body.raw;
				const caminho = pm.request.url.getPath();
				const base = pm.request.method + '\n' + caminho + '\n' + corpo;
				const key = await crypto.subtle.importKey('raw', enc.encode(pm.variables.get('segredo')), {name: 'HMAC', hash: 'SHA-256'}, false, ['sign']);
				const raw = await crypto.subtle.sign('HMAC', key, enc.encode(base));
				const sig = Buffer.from(raw).toString('hex');
				pm.request.headers.add({key: 'X-Assinatura', value: sig});
			`},
		},
		Locals: map[string]string{"segredo": secret},
	})
	if res.Response.Error != "" || !valid.Load() {
		t.Errorf("assinatura não conferiu: erro %q, relato %+v", res.Response.Error, res.Response.Script)
	}
}

func TestPmRequestMutationAppliesToSend(t *testing.T) {
	var method, path, query, header, body atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		method.Store(r.Method)
		path.Store(r.URL.Path)
		query.Store(r.URL.RawQuery)
		header.Store(r.Header.Get("X-Novo") + "/" + r.Header.Get("X-Herdado"))
		body.Store(string(b))
	}))
	t.Cleanup(srv.Close)

	saved := &collection.Request{
		Method: "GET", URL: "{{base}}/itens/:id",
		PathVariables: []shared.KeyValue{kv("id", "7")},
		Query:         []shared.KeyValue{kv("pagina", "1")},
		Body:          collection.Body{Mode: collection.BodyRaw, Raw: "antes"},
		Scripts: domscript.Scripts{
			PreRequest: `
				pm.request.headers.upsert({key: 'X-Novo', value: 'sim'});
				pm.request.method = 'PUT';
				pm.request.url.query.add({key: 'extra', value: '{{valor}}'});
				pm.request.url.variables.one('id').set('99');
				pm.request.body.raw = 'depois {{valor}}';
			`,
			Test: `
				pm.test('método enviado', () => pm.expect(pm.request.method).to.equal('PUT'));
				pm.test('url enviada', () => pm.expect(pm.request.url.toString()).to.include('/itens/99?pagina=1&extra=v'));
			`,
		},
	}
	col := &collection.Collection{
		Headers:   []shared.KeyValue{kv("X-Herdado", "h")},
		Variables: []shared.KeyValue{kv("base", srv.URL), kv("valor", "v")},
	}
	res := execRun(t, realEngine(), Input{Request: saved, Context: Context{Collection: col}})
	if method.Load() != "PUT" || path.Load() != "/itens/99" || query.Load() != "pagina=1&extra=v" ||
		header.Load() != "sim/h" || body.Load() != "depois v" {
		t.Errorf("enviado: %v %v ?%v header=%v corpo=%v", method.Load(), path.Load(), query.Load(), header.Load(), body.Load())
	}
	assertTestsPassed(t, res.Response, 2)
	if saved.Method != "GET" || saved.Body.Raw != "antes" || saved.PathVariables[0].Value != "7" {
		t.Errorf("a requisição salva mudou: %+v", saved)
	}
}

func TestSkipRequestDoesNotSend(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	t.Cleanup(srv.Close)
	res := execRun(t, realEngine(), Input{Request: &collection.Request{
		Method: "GET", URL: srv.URL,
		Scripts: domscript.Scripts{PreRequest: `pm.execution.skipRequest();`, Test: `pm.test('não roda', () => {});`},
	}})
	if !res.Skipped || calls.Load() != 0 || len(res.Response.Tests) != 0 || res.Response.Request.URL != srv.URL {
		t.Errorf("pulada = %v, chamadas = %d, resposta = %+v", res.Skipped, calls.Load(), res.Response)
	}
}

// Por padrão erro no pré-script aborta o envio; com SendAfterPreRequestError envia mesmo assim.
func TestPreRequestErrorDoesNotSend(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	t.Cleanup(srv.Close)
	req := &collection.Request{
		Name: "Assinada", Method: "GET", URL: srv.URL,
		Scripts: domscript.Scripts{PreRequest: `pm.test('antes do erro', () => {}); naoExiste();`, Test: `pm.test('depois', () => {});`},
	}
	e := realEngine()

	res := execRun(t, e, Input{Request: req})
	if calls.Load() != 0 || res.Sent != 0 {
		t.Errorf("a requisição saiu: %d", calls.Load())
	}
	s := res.Response.Script
	if s == nil || !strings.Contains(s.PreRequestError, "ReferenceError") || !strings.Contains(s.PreRequestError, "requisição Assinada") {
		t.Errorf("relato = %+v", s)
	}
	if len(res.Response.Tests) != 1 || res.Response.Tests[0].Name != "antes do erro" {
		t.Errorf("os testes de antes do erro ficam: %+v", res.Response.Tests)
	}

	res = execRun(t, e, Input{Request: req, Policy: Policy{SendAfterPreRequestError: true}})
	if calls.Load() != 1 || len(res.Response.Tests) != 2 || res.Response.Script.PreRequestError == "" {
		t.Errorf("com a política do Newman: chamadas %d, testes %+v", calls.Load(), res.Response.Tests)
	}
}

func TestFiveScopesPrecedenceInScript(t *testing.T) {
	srv := echoServer(t)
	res := execRun(t, realEngine(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL + "/{{v}}", Scripts: domscript.Scripts{Test: `
			pm.test('local vence', () => pm.expect(pm.variables.get('v')).to.equal('local'));
			pm.test('dados', () => pm.expect(pm.iterationData.get('v')).to.equal('dados'));
			pm.test('ambiente', () => pm.expect(pm.environment.get('v')).to.equal('ambiente'));
			pm.test('coleção', () => pm.expect(pm.collectionVariables.get('v')).to.equal('colecao'));
			pm.test('globais', () => pm.expect(pm.globals.get('v')).to.equal('global'));
			pm.test('só global', () => pm.expect(pm.variables.get('g')).to.equal('so-global'));
		`}},
		Context: Context{
			Globals:     []shared.KeyValue{kv("v", "global"), kv("g", "so-global")},
			Collection:  &collection.Collection{Variables: []shared.KeyValue{kv("v", "colecao")}},
			Environment: &environment.Environment{Variables: []shared.KeyValue{kv("v", "ambiente")}},
		},
		Data:   map[string]any{"v": "dados"},
		Locals: map[string]string{"v": "local"},
	})
	assertTestsPassed(t, res.Response, 6)
	if !strings.HasPrefix(res.Response.Body, "/local|") {
		t.Errorf("corpo = %q", res.Response.Body)
	}
}

func TestSendRequestInPreScript(t *testing.T) {
	var received atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = io.WriteString(w, `{"t":"de-fora","q":"`+r.URL.RawQuery+`"}`)
			return
		}
		received.Store(r.Header.Get("X-Token"))
	}))
	t.Cleanup(srv.Close)
	res := execRun(t, realEngine(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL + "/dados",
			Headers: []shared.KeyValue{kv("X-Token", "{{tk}}")},
			Scripts: domscript.Scripts{PreRequest: `
				const r = await pm.sendRequest(pm.variables.get('base') + '/token?x={{naoResolve}}');
				pm.variables.set('tk', r.json().t);
				pm.test('sem resolver', () => pm.expect(r.json().q).to.include('naoResolve'));
			`}},
		Locals: map[string]string{"base": srv.URL, "naoResolve": "resolvido"},
	})
	assertTestsPassed(t, res.Response, 1)
	if received.Load() != "de-fora" || res.Sent != 2 {
		t.Errorf("header = %v, sent = %d", received.Load(), res.Sent)
	}
}

func TestPmCookiesUsesExecutionJar(t *testing.T) {
	srv := echoServer(t)
	jar := httpclient.NewJar(nil)
	res := execRun(t, realEngine(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL + "/x", Scripts: domscript.Scripts{
			PreRequest: `await pm.cookies.jar().set(pm.variables.get('base'), 'sabor', 'chocolate');`,
			Test:       `pm.test('pm.cookies', () => pm.expect(pm.cookies.get('sabor')).to.equal('chocolate'));`,
		}},
		Locals: map[string]string{"base": srv.URL},
		Jar:    jar,
	})
	if got := strings.Split(res.Response.Body, "|")[3]; got != "sabor=chocolate" {
		t.Errorf("cookie = %q (relato %+v)", got, res.Response.Script)
	}
	assertTestsPassed(t, res.Response, 1)
	if upsert, _ := jar.Changes(); len(upsert) != 1 || upsert[0].Name != "sabor" {
		t.Errorf("delta = %+v", upsert)
	}

	res = execRun(t, realEngine(), Input{Request: &collection.Request{Method: "GET", URL: srv.URL, Scripts: domscript.Scripts{
		PreRequest: `let m; try { await pm.cookies.jar().set('http://a/', 'x', 'y'); } catch (e) { m = String(e.message || e); }
			pm.test('erro claro', () => pm.expect(m).to.include('desligado'));`,
	}}})
	assertTestsPassed(t, res.Response, 1)
}

func TestRunWithRealScripts(t *testing.T) {
	srv := echoServer(t)
	e := realEngine()
	col := &collection.Collection{Name: "API", Variables: []shared.KeyValue{kv("host", srv.URL)},
		Scripts: domscript.Scripts{PreRequest: `pm.variables.set('contador', (pm.variables.get('contador') || 0) + 1);`}}
	scopes := NewScopes(Context{Collection: col}, nil, nil)
	jar := httpclient.NewJar(nil)
	var last *Result
	for i, path := range []string{"/login", "/a/{{contador}}", "/b/{{contador}}"} {
		last = execRun(t, e, Input{
			Request: &collection.Request{Method: "GET", URL: "{{host}}" + path},
			Context: Context{Collection: col}, Scopes: scopes, Jar: jar,
			Info: Info{Iteration: 0, IterationCount: 1},
		})
		if i > 0 && strings.Split(last.Response.Body, "|")[3] != "sessao=abc" {
			t.Errorf("requisição %d sem o cookie do login", i)
		}
	}
	if !strings.HasPrefix(last.Response.Body, "/b/3|") {
		t.Errorf("corpo = %q", last.Response.Body)
	}
	if len(last.Mutations) != 0 || last.Response.Script.Changes[0] != (domscript.VariableRef{Scope: ScopeLocal, Key: "contador"}) {
		t.Errorf("local não se persiste, mas se relata: %+v %+v", last.Mutations, last.Response.Script)
	}
}

func TestTestsRunAfterNetworkError(t *testing.T) {
	res := execRun(t, realEngine(), Input{Request: &collection.Request{
		Method: "GET", URL: "http://127.0.0.1:1/",
		Scripts: domscript.Scripts{Test: `pm.test('sem resposta', () => pm.expect(pm.response).to.be.undefined);`},
	}})
	if res.Response.Error == "" {
		t.Fatal("devia falhar na rede")
	}
	assertTestsPassed(t, res.Response, 1)
}
