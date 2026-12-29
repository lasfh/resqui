package engine

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

// Usa fakeScripts para testar a orquestração sem depender do sandbox JS
// (testes com JS real ficam em scripts_test.go).

func kv(k, v string) shared.KeyValue { return shared.KeyValue{Key: k, Value: v, Enabled: true} }

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newEngine(s Scripts) *Engine {
	return New(httpclient.New(), Options{Scripts: s, Logger: discardLogger()})
}

func echoServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "abc", Path: "/"})
		}
		_, _ = io.WriteString(w, r.URL.Path+"|"+r.URL.RawQuery+"|"+r.Header.Get("Authorization")+"|"+r.Header.Get("Cookie"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

type fakeScripts struct {
	mu       sync.Mutex
	handlers map[string]func(c script.Chain, out *script.ChainOutput)
	ran      []string
}

func (s *fakeScripts) RunChain(_ context.Context, c script.Chain) *script.ChainOutput {
	out := &script.ChainOutput{Scopes: c.Scopes}
	if c.Event == script.EventPrerequest {
		req := c.Request
		out.Request = &req
	}
	for _, sc := range c.Scripts {
		s.mu.Lock()
		s.ran = append(s.ran, c.Event+":"+sc.Owner)
		f := s.handlers[sc.Code]
		s.mu.Unlock()
		out.Results = append(out.Results, script.ScriptResult{Script: script.Script{Name: sc.Name, Owner: sc.Owner}})
		if f != nil {
			f(c, out)
		}
	}
	return out
}

func setVar(scope *[]script.Mutation, k string, v any, text string) {
	*scope = append(*scope, script.Mutation{Op: script.MutationSet, Key: k, Value: v, Text: text})
}

func TestScopesPrecedence(t *testing.T) {
	srv := echoServer(t)
	res, err := newEngine(nil).Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL + "/{{a}}/{{b}}/{{c}}/{{d}}/{{e}}"},
		Context: Context{
			Globals:     []shared.KeyValue{kv("a", "global"), kv("b", "global"), kv("c", "global"), kv("d", "global"), kv("e", "global")},
			Collection:  &collection.Collection{Variables: []shared.KeyValue{kv("b", "colecao"), kv("c", "colecao"), kv("d", "colecao"), kv("e", "colecao")}},
			Environment: &environment.Environment{Variables: []shared.KeyValue{kv("c", "ambiente"), kv("d", "ambiente"), kv("e", "ambiente")}},
		},
		Options: collection.DefaultRunOptions(),
		Data:    map[string]any{"d": "dados", "e": 5.0},
		Locals:  map[string]string{"e": "local"},
	})
	if err != nil || res.Response.Error != "" {
		t.Fatalf("executar: %v %+v", err, res)
	}
	if !strings.HasPrefix(res.Response.Body, "/global/colecao/ambiente/dados/local|") {
		t.Errorf("corpo = %q", res.Response.Body)
	}
	if res.Sent != 1 {
		t.Errorf("sent = %d", res.Sent)
	}
}

// null em escopo forte bloqueia a queda para escopos inferiores.
func TestNullInDataBlocksLowerScopes(t *testing.T) {
	scopes := NewScopes(Context{Environment: &environment.Environment{Variables: []shared.KeyValue{kv("id", "do-ambiente"), kv("n", "x")}}},
		map[string]any{"id": nil, "n": 1.5, "ok": true, "lista": []any{1.0, "a"}}, nil)
	if _, ok := scopes.Get("id"); ok {
		t.Error("null nos dados não pode cair no ambiente")
	}
	cases := map[string]string{"n": "1.5", "ok": "true", "lista": "1,a"}
	for name, want := range cases {
		if got, _ := scopes.Get(name); got != want {
			t.Errorf("%s = %q, quer %q", name, got, want)
		}
	}
	flat := scopes.Flatten()
	if _, exists := flat["id"]; exists || flat["n"] != "1.5" {
		t.Errorf("flatten = %v", flat)
	}
}

func TestAuthInheritedFromNearestFolder(t *testing.T) {
	srv := echoServer(t)
	e := newEngine(nil)
	col := &collection.Collection{Auth: collection.Auth{Type: collection.AuthBearer, Token: "da-colecao"}}
	root := &collection.Folder{Name: "raiz", Auth: collection.Auth{Type: collection.AuthBearer, Token: "da-raiz"}}
	mid := &collection.Folder{Name: "meio", Auth: collection.Auth{Type: collection.AuthInherit}}
	noAuth := &collection.Folder{Name: "aberta", Auth: collection.Auth{Type: collection.AuthNone}}

	cases := []struct {
		name    string
		folders []*collection.Folder
		auth    collection.Auth
		want    string
	}{
		{"sem pasta, vale a coleção", nil, collection.Auth{Type: collection.AuthInherit}, "Bearer da-colecao"},
		{"pasta que herda não interrompe", []*collection.Folder{mid}, collection.Auth{Type: collection.AuthInherit}, "Bearer da-colecao"},
		{"a pasta mais próxima que definiu", []*collection.Folder{root, mid}, collection.Auth{Type: collection.AuthInherit}, "Bearer da-raiz"},
		{"pasta sem autenticação corta a herança", []*collection.Folder{root, noAuth}, collection.Auth{Type: collection.AuthInherit}, ""},
		{"a da requisição vence todas", []*collection.Folder{root}, collection.Auth{Type: collection.AuthBearer, Token: "propria"}, "Bearer propria"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := e.Execute(context.Background(), Input{
				Request: &collection.Request{Method: "GET", URL: srv.URL + "/x", Auth: tc.auth},
				Context: Context{Collection: col, Folders: tc.folders},
				Options: collection.DefaultRunOptions(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Split(res.Response.Body, "|")[2]; got != tc.want {
				t.Errorf("authorization = %q, quer %q", got, tc.want)
			}
		})
	}
}

func TestScriptsRunInOrderAndReturnMutations(t *testing.T) {
	srv := echoServer(t)
	scripts := &fakeScripts{handlers: map[string]func(script.Chain, *script.ChainOutput){
		"definir-token": func(c script.Chain, out *script.ChainOutput) {
			setVar(&out.Mutations.Environment, "token", "tk-1", "tk-1")
			out.Request.URL = script.URL{Raw: c.Request.URL.Raw + "?visto=sim"}
			out.RequestChanged = true
			out.Results[len(out.Results)-1].Console = []script.ConsoleEntry{{Level: "log", Message: "antes"}}
		},
		"testar": func(c script.Chain, out *script.ChainOutput) {
			out.Results[len(out.Results)-1].Tests = []script.TestResult{{Name: "status 200", Passed: c.Response.Code == 200}}
			next := "Perfil"
			out.Next = script.NextRequest{Defined: true, Value: &next}
		},
	}}
	saved := &collection.Request{
		Name: "Login", Method: "GET", URL: srv.URL + "/{{token}}",
		Scripts: domscript.Scripts{PreRequest: "definir-token", Test: "testar"},
	}
	res, err := newEngine(scripts).Execute(context.Background(), Input{
		Request: saved,
		Context: Context{
			Collection:  &collection.Collection{Name: "API", Scripts: domscript.Scripts{PreRequest: "nada", Test: "nada"}},
			Folders:     []*collection.Folder{{Name: "v1", Scripts: domscript.Scripts{PreRequest: "nada"}}},
			Environment: &environment.Environment{Name: "local"},
		},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(scripts.ran, " "); got !=
		"prerequest:collection prerequest:folder prerequest:request test:collection test:request" {
		t.Errorf("ordem dos scripts = %q", got)
	}
	if !strings.HasPrefix(res.Response.Body, "/tk-1|visto=sim|") {
		t.Errorf("a variável e a query definidas pelo script deveriam ter ido: %q", res.Response.Body)
	}
	if len(res.Response.Tests) != 1 || !res.Response.Tests[0].Passed || res.Response.Tests[0].Phase != domscript.PhaseTest {
		t.Errorf("testes = %+v", res.Response.Tests)
	}
	if len(res.Response.Console) != 1 || res.Response.Console[0].Message != "antes" || res.Response.Console[0].Phase != domscript.PhasePreRequest {
		t.Errorf("console = %+v", res.Response.Console)
	}
	if len(res.Mutations) != 1 || res.Mutations[0] != (Mutation{Scope: ScopeEnvironment, Key: "token", Value: "tk-1"}) {
		t.Errorf("mutações = %+v", res.Mutations)
	}
	if !res.Next.Set || res.Next.Target == nil || *res.Next.Target != "Perfil" {
		t.Errorf("próxima = %+v", res.Next)
	}
	if s := res.Response.Script; s == nil || len(s.Changes) != 1 || s.Changes[0] != (domscript.VariableRef{Scope: ScopeEnvironment, Key: "token"}) {
		t.Errorf("relato = %+v", res.Response.Script)
	}
	if saved.URL != srv.URL+"/{{token}}" || len(saved.Query) != 0 {
		t.Errorf("a requisição de quem chamou foi alterada: %+v", saved)
	}
}

func TestPreRequestCanSkipSend(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	t.Cleanup(srv.Close)

	tests := 0
	e := newEngine(&fakeScripts{handlers: map[string]func(script.Chain, *script.ChainOutput){
		"pular":  func(_ script.Chain, out *script.ChainOutput) { out.Skip = true },
		"testar": func(script.Chain, *script.ChainOutput) { tests++ },
	}})
	res, err := e.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "post", URL: srv.URL + "/x", Scripts: domscript.Scripts{PreRequest: "pular", Test: "testar"}},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Skipped || calls.Load() != 0 || tests != 0 || res.Sent != 0 {
		t.Errorf("pulada = %v, chamadas = %d, testes = %d, sent = %d", res.Skipped, calls.Load(), tests, res.Sent)
	}
	if res.Response.Request.Method != "POST" || res.Response.Request.URL != srv.URL+"/x" || !res.Response.Script.Skipped {
		t.Errorf("resposta = %+v", res.Response)
	}
}

func TestStatelessRunCarriesVariablesAndCookies(t *testing.T) {
	srv := echoServer(t)
	e := newEngine(&fakeScripts{handlers: map[string]func(script.Chain, *script.ChainOutput){
		"guardar": func(_ script.Chain, out *script.ChainOutput) {
			setVar(&out.Mutations.Collection, "id", 42.0, "42")
		},
	}})
	col := &collection.Collection{Variables: []shared.KeyValue{kv("host", srv.URL)}}
	scopes := NewScopes(Context{Collection: col}, nil, nil)
	jar := httpclient.NewJar(nil)
	opts := collection.DefaultRunOptions()

	first, err := e.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: "{{host}}/login", Scripts: domscript.Scripts{Test: "guardar"}},
		Context: Context{Collection: col}, Options: opts, Scopes: scopes, Jar: jar,
	})
	if err != nil || first.Response.Error != "" {
		t.Fatalf("primeira: %v %+v", err, first)
	}
	second, err := e.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: "{{host}}/pedidos/{{id}}"},
		Context: Context{Collection: col}, Options: opts, Scopes: first.Scopes, Jar: jar,
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Response.Body != "/pedidos/42|||sessao=abc" {
		t.Errorf("a segunda deveria levar a variável e o cookie da primeira: %q", second.Response.Body)
	}
	if len(first.Mutations) != 1 || len(second.Mutations) != 0 {
		t.Errorf("mutações = %+v e %+v", first.Mutations, second.Mutations)
	}
	if upsert, _ := jar.Changes(); len(upsert) != 1 {
		t.Errorf("o jar deveria ter o cookie a persistir: %+v", upsert)
	}
}

func TestEngineRejectsEnvironmentFromOtherCollection(t *testing.T) {
	e := newEngine(nil)
	_, err := e.Execute(context.Background(), Input{
		Request: &collection.Request{CollectionID: "a", Method: "GET", URL: "http://127.0.0.1:1"},
		Context: Context{Environment: &environment.Environment{CollectionID: "b"}},
	})
	if !errors.Is(err, ErrEnvironmentFromOtherCollection) {
		t.Errorf("erro = %v", err)
	}
	if _, err := e.Prepare(context.Background(), Input{}); !errors.Is(err, ErrNoRequest) {
		t.Errorf("sem requisição: %v", err)
	}
}

func TestOptionsForPrecedence(t *testing.T) {
	five := 5
	col := &collection.Collection{Options: collection.RunOptions{TimeoutSeconds: 7, FollowRedirects: true, HTTPVersion: "auto"}}
	req := &collection.Request{Options: collection.RequestOptions{TimeoutSeconds: &five}}

	opts, err := OptionsFor(col, func(o *collection.RunOptions) error { o.FollowRedirects = false; o.TimeoutSeconds = 9; return nil }, req)
	if err != nil {
		t.Fatal(err)
	}
	if opts.TimeoutSeconds != 5 || opts.FollowRedirects {
		t.Errorf("opções = %+v", opts)
	}
	if def, _ := OptionsFor(nil, nil, &collection.Request{}); def != collection.DefaultRunOptions() {
		t.Errorf("sem coleção valem os padrões: %+v", def)
	}
	failure := errors.New("opções inválidas")
	if _, err := OptionsFor(nil, func(*collection.RunOptions) error { return failure }, req); !errors.Is(err, failure) {
		t.Errorf("erro da sobreposição = %v", err)
	}
}

func TestPrepareBuildsSpecWithoutRunningScripts(t *testing.T) {
	scripts := &fakeScripts{}
	e := newEngine(scripts)
	col := &collection.Collection{
		Headers:   []shared.KeyValue{kv("X-Colecao", "1")},
		Variables: []shared.KeyValue{kv("host", "ws://exemplo")},
		Auth:      collection.Auth{Type: collection.AuthBearer, Token: "t"},
		Scripts:   domscript.Scripts{PreRequest: "qualquer"},
	}
	prep, err := e.Prepare(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: "{{host}}/s", Auth: collection.Auth{Type: collection.AuthInherit}},
		Context: Context{Collection: col, Folders: []*collection.Folder{{Headers: []shared.KeyValue{kv("X-Pasta", "2")}}}},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(scripts.ran) != 0 {
		t.Errorf("scripts rodaram: %v", scripts.ran)
	}
	if len(prep.Spec.InheritedHeaderLevels) != 2 || prep.Spec.CollectionAuth.Token != "t" || prep.Spec.Vars["host"] != "ws://exemplo" {
		t.Errorf("spec = %+v", prep.Spec)
	}
	if v, _ := prep.Spec.Lookup("host"); v != "ws://exemplo" {
		t.Errorf("lookup = %q", v)
	}
}

func TestNoEnvironmentSelectedWarns(t *testing.T) {
	srv := echoServer(t)
	e := newEngine(&fakeScripts{handlers: map[string]func(script.Chain, *script.ChainOutput){
		"definir": func(_ script.Chain, out *script.ChainOutput) {
			setVar(&out.Mutations.Environment, "token", "x", "x")
			setVar(&out.Mutations.Globals, "g", "y", "y")
		},
	}})
	res, err := e.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL + "/{{token}}", Scripts: domscript.Scripts{PreRequest: "definir"}},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Response.Body, "/x|") {
		t.Errorf("na execução a variável vale: %q", res.Response.Body)
	}
	if len(res.Mutations) != 1 || res.Mutations[0].Scope != ScopeGlobals {
		t.Errorf("só a global se grava: %+v", res.Mutations)
	}
	if s := res.Response.Script; s == nil || len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], `"token"`) {
		t.Errorf("aviso = %+v", res.Response.Script)
	}
}

func TestNoGlobalsHidesAndDiscards(t *testing.T) {
	srv := echoServer(t)
	var seen []script.Variable
	e := newEngine(&fakeScripts{handlers: map[string]func(script.Chain, *script.ChainOutput){
		"espiar": func(c script.Chain, out *script.ChainOutput) {
			seen = c.Scopes.Globals
			setVar(&out.Mutations.Globals, "baseUrl", "http://outro", "http://outro")
		},
	}})
	res, err := e.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL + "/{{segredo}}", Scripts: domscript.Scripts{PreRequest: "espiar"}},
		Context: Context{Globals: []shared.KeyValue{kv("segredo", "s3")}},
		Options: collection.DefaultRunOptions(),
		Policy:  Policy{NoGlobals: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 0 || strings.Contains(res.Response.Body, "s3") || len(res.Mutations) != 0 {
		t.Errorf("globais vazaram: vistas %+v, corpo %q, mutações %+v", seen, res.Response.Body, res.Mutations)
	}
}

func TestOAuth2FetchesTokenWhenMissing(t *testing.T) {
	srv := echoServer(t)
	source := &fakeTokenSource{token: "tk-oauth"}
	e := New(httpclient.New(), Options{Tokens: source, Logger: discardLogger()})
	col := &collection.Collection{
		Variables: []shared.KeyValue{kv("cliente", "app-1")},
		Auth:      collection.Auth{Type: collection.AuthOAuth2, Params: map[string]string{"clientId": "{{cliente}}", "grant_type": "client_credentials"}},
	}
	res, err := e.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL + "/x", Auth: collection.Auth{Type: collection.AuthInherit}},
		Context: Context{Collection: col}, Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if source.params["clientId"] != "app-1" || source.params["grant_type"] != "client_credentials" {
		t.Errorf("parâmetros = %v", source.params)
	}
	if col.Auth.Param("accessToken") != "" {
		t.Error("o token voltou para a coleção")
	}
	if got := strings.Split(res.Response.Body, "|")[2]; got != "Bearer tk-oauth" {
		t.Errorf("authorization = %q", got)
	}

	source.err = errors.New("precisa do navegador")
	res, err = e.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL + "/x", Auth: collection.Auth{Type: collection.AuthInherit}},
		Context: Context{Collection: col}, Options: collection.DefaultRunOptions(),
	})
	if err != nil || !strings.Contains(res.Response.Error, "precisa do navegador") || res.Sent != 0 {
		t.Errorf("sem token não se envia: %v %+v", err, res.Response)
	}
}

type fakeTokenSource struct {
	token   string
	err     error
	params  map[string]string
	cached  string
	fetches int
}

func (f *fakeTokenSource) Token(_ context.Context, params map[string]string) (string, error) {
	f.params = params
	f.fetches++
	return f.token, f.err
}

func (f *fakeTokenSource) CachedToken(_ context.Context, params map[string]string) (string, bool, error) {
	f.params = params
	return f.cached, f.cached != "", nil
}

func TestPrepareUsesCachedTokenWithoutFetching(t *testing.T) {
	col := &collection.Collection{
		Variables: []shared.KeyValue{kv("cliente", "app-1")},
		Auth:      collection.Auth{Type: collection.AuthOAuth2, Params: map[string]string{"clientId": "{{cliente}}", "grant_type": "client_credentials"}},
	}
	in := Input{
		Request: &collection.Request{Method: "GET", URL: "http://exemplo.test/x", Auth: collection.Auth{Type: collection.AuthInherit}},
		Context: Context{Collection: col}, Options: collection.DefaultRunOptions(),
	}

	source := &fakeTokenSource{token: "da-rede", cached: "tk-guardado"}
	e := New(fakeTransport{}, Options{Tokens: source, Logger: discardLogger()})
	prep, err := e.Prepare(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if got := prep.Spec.CollectionAuth.Param("accessToken"); got != "tk-guardado" {
		t.Errorf("accessToken na spec = %q, quer o guardado", got)
	}
	if source.params["clientId"] != "app-1" {
		t.Errorf("parâmetros resolvidos = %v", source.params)
	}
	if col.Auth.Param("accessToken") != "" {
		t.Error("o token voltou para a coleção")
	}
	if _, _, err := e.Preview(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if source.fetches != 0 {
		t.Errorf("a prévia buscou token na rede %d vez(es)", source.fetches)
	}

	source.cached = ""
	prep, err = e.Prepare(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if got := prep.Spec.CollectionAuth.Param("accessToken"); got != "" || source.fetches != 0 {
		t.Errorf("sem token guardado: accessToken %q, buscas %d", got, source.fetches)
	}

	source.cached, source.params = "tk-guardado", nil
	explicit := *in.Request
	explicit.Auth = collection.Auth{Type: collection.AuthOAuth2, Params: map[string]string{"accessToken": "escrito"}}
	in.Request = &explicit
	prep, _ = e.Prepare(context.Background(), in)
	if got := prep.Spec.Auth.Param("accessToken"); got != "escrito" || source.params != nil {
		t.Errorf("accessToken escrito = %q, consultou o guardado: %v", got, source.params != nil)
	}
}

type fakeTransport struct{ resp execution.Response }

func (f fakeTransport) Run(context.Context, httpclient.Spec) *execution.Response {
	r := f.resp
	return &r
}

func (f fakeTransport) Preview(_ context.Context, spec httpclient.Spec) (execution.ExecutedRequest, error) {
	return execution.ExecutedRequest{Method: spec.Method, URL: spec.URL}, nil
}

func TestTestPhaseSurvivesCancelAndKeepsWarnings(t *testing.T) {
	var ctxErr error
	var hasDeadline bool
	scripts := &fakeScripts{handlers: map[string]func(script.Chain, *script.ChainOutput){
		"testar": func(c script.Chain, out *script.ChainOutput) {
			out.Results[0].Tests = []script.TestResult{{Name: "chegou", Passed: c.Response != nil && c.Response.Code == 200}}
		},
	}}
	spy := ctxSpyScripts{fakeScripts: scripts, inspect: func(ctx context.Context) {
		ctxErr = ctx.Err()
		_, hasDeadline = ctx.Deadline()
	}}
	e := New(fakeTransport{resp: execution.Response{
		Status: 200, BodyTruncated: true,
		Warnings: []string{"aviso do transporte"},
	}}, Options{Scripts: spy, Logger: discardLogger()})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := e.Execute(ctx, Input{
		Request: &collection.Request{Method: "GET", URL: "http://x", Scripts: domscript.Scripts{Test: "testar"}},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if ctxErr != nil || !hasDeadline {
		t.Errorf("contexto da fase de teste: erro %v, prazo %v", ctxErr, hasDeadline)
	}
	if len(res.Response.Tests) != 1 || !res.Response.Tests[0].Passed {
		t.Errorf("testes = %+v", res.Response.Tests)
	}
	if w := res.Response.Warnings; len(w) != 1 || w[0] != "aviso do transporte" {
		t.Errorf("avisos do transporte = %q", w)
	}
	if w := res.Response.Script.Warnings; len(w) != 1 || !strings.Contains(w[0], "cortado") {
		t.Errorf("avisos dos scripts = %q", w)
	}
}

type ctxSpyScripts struct {
	*fakeScripts
	inspect func(context.Context)
}

func (s ctxSpyScripts) RunChain(ctx context.Context, c script.Chain) *script.ChainOutput {
	s.inspect(ctx)
	return s.fakeScripts.RunChain(ctx, c)
}
