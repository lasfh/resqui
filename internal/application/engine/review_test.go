package engine

import (
	"context"
	"io"
	"log"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	domscript "github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type recordingTransport struct {
	mu    sync.Mutex
	specs []httpclient.Spec
	r     *httpclient.Runner
}

func (t *recordingTransport) Run(_ context.Context, spec httpclient.Spec) *execution.Response {
	t.mu.Lock()
	t.specs = append(t.specs, spec)
	t.mu.Unlock()
	return &execution.Response{Status: 200, Request: execution.ExecutedRequest{Method: spec.Method, URL: spec.URL}}
}

func (t *recordingTransport) Preview(ctx context.Context, spec httpclient.Spec) (execution.ExecutedRequest, error) {
	return t.r.Preview(ctx, spec)
}

func (t *recordingTransport) last(tb testing.TB) httpclient.Spec {
	tb.Helper()
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.specs) == 0 {
		tb.Fatal("nada foi enviado")
	}
	return t.specs[len(t.specs)-1]
}

func dropTouch(hs []httpclient.Header) []httpclient.Header {
	return slices.DeleteFunc(slices.Clone(hs), func(h httpclient.Header) bool { return strings.EqualFold(h.Name, "X-Touch") })
}

// normalizeDynamic normaliza a fronteira aleatória do multipart e assinaturas dependentes de tempo/headers.
func normalizeDynamic(r *httpclient.Resolved) {
	strip := func(v string) string {
		if i := strings.Index(v, "boundary="); i >= 0 {
			return v[:i] + "boundary=*"
		}
		return v
	}
	r.Body.ContentType = strip(r.Body.ContentType)
	for i := range r.Headers {
		r.Headers[i].Value = strip(r.Headers[i].Value)
		switch strings.ToLower(r.Headers[i].Name) {
		case "authorization":
			if scheme, _, ok := strings.Cut(r.Headers[i].Value, " "); ok && !strings.EqualFold(scheme, "Basic") && !strings.EqualFold(scheme, "Bearer") {
				r.Headers[i].Value = scheme + " *"
			}
		case "x-amz-date":
			r.Headers[i].Value = "*"
		case "x-amz-content-sha256":
			if r.Body.Mode == collection.BodyMultipart {
				r.Headers[i].Value = "*"
			}
		}
	}
	// Na volta do script, cookies da requisição viram header Cookie e mudam de posição.
	slices.SortStableFunc(r.Headers, func(a, b httpclient.Header) int {
		return cmpBool(strings.EqualFold(a.Name, "Cookie"), strings.EqualFold(b.Name, "Cookie"))
	})
}

func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

func authParams(a collection.Auth) map[string]string {
	out := map[string]string{}
	for _, k := range a.ParamKeys() {
		out[k] = a.Param(k)
	}
	return out
}

func effectiveAuthOf(s httpclient.Spec) collection.Auth {
	if s.Auth.Type == collection.AuthInherit || s.Auth.Type == "" {
		return s.CollectionAuth
	}
	return s.Auth
}

// Garante que cada modo de corpo e tipo de auth sobrevive à ida e volta por pm.request.
func TestPmRequestRoundTripPreservesRequest(t *testing.T) {
	files := map[string]httpclient.File{
		"f-1": {Name: "foto.png", ContentType: "image/png", Content: []byte("PNG")},
		"f-2": {Name: "dados.bin", ContentType: "application/octet-stream", Content: []byte{0, 1, 2}},
	}
	bodies := map[string]collection.Body{
		"nenhum":    {Mode: collection.BodyNone},
		"raw texto": {Mode: collection.BodyRaw, Raw: "olá {{v}}"},
		"raw json":  {Mode: collection.BodyRaw, RawType: "json", Raw: `{"a": "{{v}}"}`},
		"raw xml":   {Mode: collection.BodyRaw, RawType: "xml", Raw: `<a>{{v}}</a>`},
		"form": {Mode: collection.BodyForm, Fields: []collection.BodyField{
			{Key: "a", Value: "1 {{v}}", Enabled: true}, {Key: "b", Value: "2", Enabled: false}, {Key: "c", Value: "3", Enabled: true},
		}},
		"multipart": {Mode: collection.BodyMultipart, Fields: []collection.BodyField{
			{Key: "texto", Value: "{{v}}", Enabled: true},
			{Key: "arquivo", Type: collection.FieldFile, FileID: "f-1", Enabled: true},
			{Key: "json", Value: "{}", ContentType: "application/json", Enabled: true},
		}},
		"binário": {Mode: collection.BodyBinary, FileID: "f-2"},
		"graphql": {Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{
			Query: "query Q($id: ID) { item(id: $id) { nome } }", Variables: `{"id": "{{v}}"}`, OperationName: "Q",
		}},
	}
	auths := map[string]collection.Auth{
		"none":          {Type: collection.AuthNone},
		"inherit":       {Type: collection.AuthInherit},
		"bearer":        {Type: collection.AuthBearer, Token: "{{v}}"},
		"basic":         {Type: collection.AuthBasic, Username: "u", Password: "p{{v}}"},
		"apikey header": {Type: collection.AuthAPIKey, Key: "X-Chave", APIValue: "k", In: "header"},
		"apikey query":  {Type: collection.AuthAPIKey, Key: "chave", APIValue: "k+/=", In: "query"},
		"digest":        {Type: collection.AuthDigest, Username: "u", Password: "p", Params: map[string]string{"realm": "r", "algorithm": "MD5"}},
		"oauth1": {Type: collection.AuthOAuth1, Params: map[string]string{
			"consumerKey": "ck", "consumerSecret": "cs", "token": "t", "tokenSecret": "ts", "signatureMethod": "HMAC-SHA1", "addParamsToHeader": "true",
		}},
		"oauth2": {Type: collection.AuthOAuth2, Params: map[string]string{"accessToken": "at", "headerPrefix": "Bearer", "addTokenTo": "header"}},
		"awsv4":  {Type: collection.AuthAWSv4, Params: map[string]string{"accessKey": "ak", "secretKey": "sk", "region": "us-east-1", "service": "s3"}},
		"hawk":   {Type: collection.AuthHawk, Params: map[string]string{"authId": "id", "authKey": "k", "algorithm": "sha256"}},
		"ntlm":   {Type: collection.AuthNTLM, Username: "u", Password: "p", Params: map[string]string{"domain": "D"}},
		"jwt":    {Type: collection.AuthJWT, Params: map[string]string{"algorithm": "HS256", "secret": "s", "payload": `{"a":1}`, "addTokenTo": "header"}},
		"edgegrid": {Type: collection.AuthEdgeGrid, Params: map[string]string{
			"accessToken": "a", "clientToken": "c", "clientSecret": "s",
		}},
		"asap": {Type: collection.AuthASAP, Params: map[string]string{"alg": "RS256", "iss": "i", "aud": "a", "kid": "k", "privateKey": "pk"}},
	}

	col := &collection.Collection{
		Name:      "API",
		Headers:   []shared.KeyValue{kv("X-Colecao", "c"), kv("X-Dup", "da-colecao")},
		Variables: []shared.KeyValue{kv("v", "valor"), kv("base", "http://exemplo.test")},
		Auth:      collection.Auth{Type: collection.AuthBearer, Token: "da-colecao"},
	}
	folder := &collection.Folder{Name: "p", Headers: []shared.KeyValue{kv("X-Pasta", "p"), kv("X-Dup", "da-pasta")}, Auth: collection.Auth{Type: collection.AuthInherit}}

	touch := &fakeScripts{handlers: map[string]func(script.Chain, *script.ChainOutput){
		"tocar": func(_ script.Chain, out *script.ChainOutput) {
			out.Request.Header = append(out.Request.Header, script.Header{Key: "X-Touch", Value: "1"})
			out.RequestChanged = true
		},
	}}
	realSandbox := script.New(script.Options{Logger: discardLogger(), Sender: ScriptHost{}, Cookies: ScriptHost{}})
	engines := map[string]Scripts{"de mentira": touch, "sandbox": realSandbox}
	code := map[string]string{"de mentira": "tocar", "sandbox": `pm.request.headers.add({key: 'X-Touch', value: '1'});`}

	ctx := context.Background()
	for engineName, eng := range engines {
		for bodyName, body := range bodies {
			for authName, auth := range auths {
				t.Run(engineName+"/"+bodyName+"/"+authName, func(t *testing.T) {
					base := collection.Request{
						Name: "r", Method: "POST", URL: "{{base}}/itens/:id",
						PathVariables: []shared.KeyValue{kv("id", "{{v}}"), {Key: "outro", Value: "x"}},
						Query:         []shared.KeyValue{kv("q", "1 2"), {Key: "desligada", Value: "x"}, kv("flag", "")},
						Headers:       []shared.KeyValue{kv("X-Req", "r"), kv("X-Dup", "da-req"), {Key: "X-Desligado", Value: "x"}},
						Cookies:       []shared.KeyValue{kv("sabor", "{{v}}"), {Key: "desligado", Value: "x"}},
						Body:          body, Auth: auth,
					}
					run := func(scripts domscript.Scripts) httpclient.Spec {
						tr := &recordingTransport{r: httpclient.New()}
						e := New(tr, Options{Scripts: eng, Logger: discardLogger()})
						req := base
						req.Scripts = scripts
						res, err := e.Execute(ctx, Input{
							Request: &req, Context: Context{Collection: col, Folders: []*collection.Folder{folder}},
							Options: collection.DefaultRunOptions(), Files: files,
						})
						if err != nil {
							t.Fatal(err)
						}
						if s := res.Response.Script; s != nil && s.PreRequestError != "" {
							t.Fatalf("barrada: %s", s.PreRequestError)
						}
						return tr.last(t)
					}
					without := run(domscript.Scripts{})
					with := run(domscript.Scripts{PreRequest: code[engineName]})

					rWithout, errWithout := httpclient.New().Resolve(ctx, without)
					rWith, errWith := httpclient.New().Resolve(ctx, with)
					if (errWithout == nil) != (errWith == nil) {
						t.Fatalf("erros diferentes: %v × %v", errWithout, errWith)
					}
					if len(dropTouch(rWith.Headers)) == len(rWith.Headers) {
						t.Fatalf("o header do script não chegou: o teste não exercitou a volta (%+v)", rWith.Headers)
					}
					rWith.Headers = dropTouch(rWith.Headers)
					normalizeDynamic(&rWithout)
					normalizeDynamic(&rWith)
					if !reflect.DeepEqual(rWithout, rWith) {
						t.Errorf("enviado mudou:\nsem script: %+v\ncom script: %+v", rWithout, rWith)
					}
					aWithout, aWith := effectiveAuthOf(without), effectiveAuthOf(with)
					if aWithout.Type != aWith.Type || !maps.Equal(authParams(aWithout), authParams(aWith)) {
						t.Errorf("auth mudou:\nsem script: %s %v\ncom script: %s %v", aWithout.Type, authParams(aWithout), aWith.Type, authParams(aWith))
					}
				})
			}
		}
	}
}

func TestRequestChangedFalseDoesNotConvert(t *testing.T) {
	tr := &recordingTransport{r: httpclient.New()}
	e := New(tr, Options{Logger: discardLogger(), Scripts: &fakeScripts{handlers: map[string]func(script.Chain, *script.ChainOutput){
		"so-ida-e-volta": func(_ script.Chain, out *script.ChainOutput) {
			out.Request.Method = "DELETE"
			out.Request.URL = script.URL{Raw: "http://outro.test/"}
			out.RequestChanged = false
		},
	}}})
	_, err := e.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: "http://exemplo.test/x", Scripts: domscript.Scripts{PreRequest: "so-ida-e-volta"}},
		Context: Context{Collection: &collection.Collection{Headers: []shared.KeyValue{kv("X-Herdado", "1")}}},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	spec := tr.last(t)
	if spec.Method != "GET" || spec.URL != "http://exemplo.test/x" || len(spec.InheritedHeaderLevels) != 1 {
		t.Errorf("a requisição foi trocada sem RequestChanged: %+v", spec)
	}
}

func TestInvalidScriptRequestIsBlocked(t *testing.T) {
	cases := map[string]struct {
		mutate func(*script.Request)
		want   string
	}{
		"auth desconhecida": {func(r *script.Request) { r.Auth = []byte(`{"type":"inventada","inventada":[]}`) }, "não cabe"},
		"corpo desligado": {func(r *script.Request) {
			r.Body = &script.Body{Mode: "raw", Raw: "x", Disabled: true}
		}, "não cabe"},
		"arquivo alheio": {func(r *script.Request) {
			r.Body = &script.Body{Mode: "file", File: []byte(`{"src":"resqui-file:de-outro"}`)}
		}, "arquivo"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tr := &recordingTransport{r: httpclient.New()}
			e := New(tr, Options{Logger: discardLogger(), Scripts: &fakeScripts{handlers: map[string]func(script.Chain, *script.ChainOutput){
				"mudar": func(_ script.Chain, out *script.ChainOutput) { tc.mutate(out.Request); out.RequestChanged = true },
			}}})
			res, err := e.Execute(context.Background(), Input{
				Request: &collection.Request{Method: "POST", URL: "http://exemplo.test/x", Scripts: domscript.Scripts{PreRequest: "mudar"}},
				Options: collection.DefaultRunOptions(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(tr.specs) != 0 || res.Sent != 0 {
				t.Fatalf("a requisição saiu: %+v", tr.specs)
			}
			if s := res.Response.Script; s == nil || !strings.Contains(s.PreRequestError, tc.want) {
				t.Errorf("relato = %+v", res.Response.Script)
			}
			if res.Response.Request.Method != "POST" || res.Response.Request.URL != "http://exemplo.test/x" {
				t.Errorf("retrato = %+v", res.Response.Request)
			}
		})
	}
}

func TestAuthInheritanceWithEmptyFolderType(t *testing.T) {
	tr := &recordingTransport{r: httpclient.New()}
	e := New(tr, Options{Logger: discardLogger()})
	col := &collection.Collection{Auth: collection.Auth{Type: collection.AuthBasic, Username: "c", Password: "c"}}
	outer := &collection.Folder{Auth: collection.Auth{Type: collection.AuthBearer, Token: "externa"}}
	inner := &collection.Folder{Auth: collection.Auth{}}
	cases := []struct {
		name    string
		folders []*collection.Folder
		want    collection.Auth
	}{
		{"interna vazia sobe à externa", []*collection.Folder{outer, inner}, outer.Auth},
		{"só vazias sobem à coleção", []*collection.Folder{inner, inner}, col.Auth},
	}
	for _, tc := range cases {
		_, err := e.Execute(context.Background(), Input{
			Request: &collection.Request{Method: "GET", URL: "http://exemplo.test/", Auth: collection.Auth{}},
			Context: Context{Collection: col, Folders: tc.folders}, Options: collection.DefaultRunOptions(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := effectiveAuthOf(tr.last(t)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: auth = %+v, quer %+v", tc.name, got, tc.want)
		}
	}
}

func TestDuplicatesAndTypesWithinExecution(t *testing.T) {
	srv := echoServer(t)
	res := execRun(t, realEngine(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL + "/{{a}}/{{n}}/{{o}}/{{l}}", Scripts: domscript.Scripts{
			PreRequest: `
				pm.environment.set('n', 5);
				pm.environment.set('o', {x: 1});
				pm.environment.set('l', [1, 'b']);
				pm.environment.set('tmp', 'x');
				pm.environment.unset('tmp');
				pm.environment.set('tmp', 'y');
			`,
			Test: `
				pm.test('a última ligada', () => pm.expect(pm.environment.get('a')).to.equal('2'));
				pm.test('tipo mantido', () => pm.expect(pm.environment.get('n')).to.equal(5));
				pm.test('objeto mantido', () => pm.expect(pm.environment.get('o')).to.deep.equal({x: 1}));
			`,
		}},
		Context: Context{Environment: &environment.Environment{Name: "e", Variables: []shared.KeyValue{
			kv("a", "1"), kv("a", "2"), {Key: "a", Value: "3", Enabled: false},
		}}},
	})
	assertTestsPassed(t, res.Response, 3)
	if !strings.HasPrefix(res.Response.Body, "/2/5/[object Object]/1,b|") {
		t.Errorf("corpo = %q", res.Response.Body)
	}
	var ops []string
	for _, m := range res.Mutations {
		op := m.Key + "=" + m.Value
		if m.Unset {
			op = "-" + m.Key
		}
		ops = append(ops, op)
	}
	if got := strings.Join(ops, " "); got != "n=5 o=[object Object] l=1,b tmp=x -tmp tmp=y" {
		t.Errorf("mutações em ordem = %q", got)
	}
}

func TestStuckScriptAndCanceledContext(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	t.Cleanup(srv.Close)
	scripts := script.New(script.Options{Logger: discardLogger(), Timeout: 200 * time.Millisecond})
	e := New(httpclient.New(), Options{Scripts: scripts, Logger: discardLogger()})

	start := time.Now()
	res, err := e.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL, Scripts: domscript.Scripts{PreRequest: `while (true) {}`}},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second || calls.Load() != 0 || res.Response.Script == nil || res.Response.Script.PreRequestError == "" {
		t.Errorf("pré-script travado: %v, chamadas %d, relato %+v", time.Since(start), calls.Load(), res.Response.Script)
	}

	start = time.Now()
	res, err = e.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL, Scripts: domscript.Scripts{Test: `pm.test('antes', () => {}); while (true) {}`}},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second || calls.Load() != 1 || res.Response.Status != 200 ||
		res.Response.Script == nil || res.Response.Script.TestError == "" || len(res.Response.Tests) != 1 {
		t.Errorf("teste travado: %v, chamadas %d, resposta %+v", time.Since(start), calls.Load(), res.Response)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err = e.Execute(ctx, Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL, Scripts: domscript.Scripts{PreRequest: `pm.variables.set('x', 1);`}},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || res.Sent != 0 || res.Response.Script == nil || res.Response.Script.PreRequestError == "" {
		t.Errorf("contexto cancelado: chamadas %d, relato %+v", calls.Load(), res.Response.Script)
	}
}

func TestSendRequestNoInheritanceNoVarsWithTLS(t *testing.T) {
	type seenReq struct{ auth, query, header string }
	var mu sync.Mutex
	var seen []seenReq
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, seenReq{r.Header.Get("Authorization"), r.URL.RawQuery, r.Header.Get("X-Colecao")})
		mu.Unlock()
		if r.URL.Path == "/lento" {
			time.Sleep(1500 * time.Millisecond)
		}
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	col := &collection.Collection{
		Name: "API", Auth: collection.Auth{Type: collection.AuthBearer, Token: "da-colecao"},
		Headers:   []shared.KeyValue{kv("X-Colecao", "c")},
		Variables: []shared.KeyValue{kv("base", srv.URL), kv("v", "resolvido")},
		Scripts:   domscript.Scripts{Test: `pm.test('teste da coleção', () => {});`},
	}
	req := &collection.Request{Method: "GET", URL: "{{base}}/principal", Scripts: domscript.Scripts{PreRequest: `
		const r = await pm.sendRequest(pm.variables.get('base') + '/lateral?a={{v}}&b={{$guid}}');
		pm.test('lateral respondeu', () => pm.expect(r.code).to.equal(200));
		let erro = '';
		try { await pm.sendRequest(pm.variables.get('base') + '/lento'); } catch (e) { erro = String(e.message || e); }
		pm.test('prazo da execução vale', () => pm.expect(erro).to.not.equal(''));
	`}}
	opts := collection.DefaultRunOptions()
	opts.SkipTLSVerify = true
	opts.TimeoutSeconds = 1
	res := execRun(t, realEngine(), Input{Request: req, Context: Context{Collection: col}, Options: opts})
	assertTestsPassed(t, res.Response, 3)
	if res.Sent != 3 {
		t.Errorf("sent = %d, quer 3", res.Sent)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) < 2 || seen[0] != (seenReq{"", "a=%7B%7Bv%7D%7D&b=%7B%7B$guid%7D%7D", ""}) {
		t.Errorf("pm.sendRequest resolveu ou herdou: %+v", seen)
	}
	if last := seen[len(seen)-1]; last.auth != "Bearer da-colecao" || last.header != "c" {
		t.Errorf("a principal perdeu a herança: %+v", last)
	}

	opts.SkipTLSVerify = false
	res = execRun(t, realEngine(), Input{Request: &collection.Request{Method: "GET", URL: srv.URL + "/x", Scripts: domscript.Scripts{PreRequest: `
		let erro = '';
		try { await pm.sendRequest(pm.variables.get('base') + '/y'); } catch (e) { erro = String(e.message || e); }
		pm.test('certificado recusado', () => pm.expect(erro).to.not.equal(''));
	`}}, Context: Context{Collection: &collection.Collection{Variables: []shared.KeyValue{kv("base", srv.URL)}}}, Options: opts})
	assertTestsPassed(t, res.Response, 1)
	if res.Response.Error == "" {
		t.Error("a principal também devia recusar o certificado")
	}
}

func TestVariableValuesNeverLeakToLogOrChanges(t *testing.T) {
	const secret = "s3gr3d0-do-cofre"
	srv := echoServer(t)
	var buf strings.Builder
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(lockedWriter{&mu, &buf}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	scripts := script.New(script.Options{Logger: logger, Timeout: 200 * time.Millisecond, Sender: ScriptHost{}, Cookies: ScriptHost{}})
	e := New(httpclient.New(), Options{Scripts: scripts, Logger: logger})
	res, err := e.Execute(context.Background(), Input{
		Request: &collection.Request{Name: "r", Method: "GET", URL: srv.URL + "/{{token}}", Scripts: domscript.Scripts{
			PreRequest: `pm.environment.set('token', pm.globals.get('chave')); pm.collectionVariables.set('c', pm.globals.get('chave'));`,
			Test:       `console.log(pm.environment.get('token')); throw new Error('falhou');`,
		}},
		Context: Context{
			Collection:  &collection.Collection{Name: "API", Scripts: domscript.Scripts{Test: `while (true) {}`}},
			Environment: &environment.Environment{Name: "e"},
			Globals:     []shared.KeyValue{kv("chave", secret)},
		},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	logged := buf.String()
	mu.Unlock()
	if logged == "" {
		t.Fatal("o log devia ter registrado algo (o prazo estourado), senão o teste não prova nada")
	}
	if strings.Contains(logged, secret) {
		t.Errorf("o valor foi para o log:\n%s", logged)
	}
	if raw := shared.JSONOr(res.Response.Script, ""); strings.Contains(raw, secret) {
		t.Errorf("o valor foi para o relato: %s", raw)
	}
	if len(res.Mutations) != 2 || res.Mutations[0].Value != secret {
		t.Errorf("a mutação, que é o que se grava, leva o valor: %+v", res.Mutations)
	}
}

// lockedWriter serializa escritas porque o sandbox registra de outra goroutine.
type lockedWriter struct {
	mu  *sync.Mutex
	buf *strings.Builder
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}
