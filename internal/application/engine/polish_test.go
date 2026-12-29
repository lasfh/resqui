package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	domscript "github.com/lasfh/resqui/internal/domain/script"
)

func TestScriptErrorIdentifiesSource(t *testing.T) {
	col := &collection.Collection{Name: "Loja", Scripts: domscript.Scripts{PreRequest: "pm.variables.set('a', 1);"}}
	folder := &collection.Folder{Name: "Pedidos", Scripts: domscript.Scripts{PreRequest: "const x = 1;\n  naoExiste();"}}
	req := &collection.Request{
		Name: "Criar", Method: "GET", URL: "http://127.0.0.1:1/",
		Scripts: domscript.Scripts{Test: "pm.test('ok', () => {});\nnull.campo;"},
	}
	e := realEngine()
	res := execRun(t, e, Input{
		Request: req, Context: Context{Collection: col, Folders: []*collection.Folder{folder}},
		Policy: Policy{SendAfterPreRequestError: true},
	})
	s := res.Response.Script
	if s == nil || s.PreRequestErrorAt == nil || s.TestErrorAt == nil {
		t.Fatalf("relato sem a origem dos erros: %+v", s)
	}
	if at := *s.PreRequestErrorAt; at.Level != domscript.ScriptLevelFolder || at.Name != "Pedidos" || at.Line != 2 || at.Column == 0 {
		t.Errorf("origem do erro de pré-requisição = %+v", at)
	}
	if at := *s.TestErrorAt; at.Level != domscript.ScriptLevelRequest || at.Name != "Criar" || at.Line != 2 {
		t.Errorf("origem do erro de teste = %+v", at)
	}

	res = execRun(t, e, Input{Request: &collection.Request{Name: "Limpa", Method: "GET", URL: "http://127.0.0.1:1/",
		Scripts: domscript.Scripts{Test: "pm.test('ok', () => {});"}}})
	if s := res.Response.Script; s == nil || s.PreRequestErrorAt != nil || s.TestErrorAt != nil {
		t.Errorf("sem erro não há origem: %+v", s)
	}
}

func TestErrorSourceIsFirstInPhase(t *testing.T) {
	scripts := &fakeScripts{handlers: map[string]func(script.Chain, *script.ChainOutput){
		"quebra": func(_ script.Chain, out *script.ChainOutput) {
			r := &out.Results[len(out.Results)-1]
			r.Err = &script.ScriptError{Kind: script.ErrRuntime, Name: "Error", Message: "x", Line: len(out.Results), Column: 1}
			r.Script.OwnerName = r.Script.Owner
		},
	}}
	e := New(fakeTransport{resp: execution.Response{Status: 200}}, Options{Scripts: scripts, Logger: discardLogger()})
	res, err := e.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: "http://x", Scripts: domscript.Scripts{Test: "quebra"}},
		Context: Context{Collection: &collection.Collection{Scripts: domscript.Scripts{Test: "quebra"}}},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	at := res.Response.Script.TestErrorAt
	if at == nil || at.Level != domscript.ScriptLevelCollection || at.Line != 1 {
		t.Errorf("a origem devia ser a do primeiro erro (coleção, linha 1): %+v", at)
	}
}

func TestRequestSentFlag(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	t.Cleanup(srv.Close)
	e := realEngine()

	cases := []struct {
		name    string
		in      Input
		sent    bool
		skipped bool
		hits    int32
		hasErr  bool
	}{
		{"enviada", Input{Request: &collection.Request{Method: "GET", URL: srv.URL}}, true, false, 1, false},
		{"erro de rede conta como enviada", Input{Request: &collection.Request{Method: "GET", URL: "http://127.0.0.1:1/"}}, true, false, 0, true},
		{"pulada por skipRequest", Input{Request: &collection.Request{Method: "GET", URL: srv.URL,
			Scripts: domscript.Scripts{PreRequest: "pm.execution.skipRequest();"}}}, false, true, 0, false},
		{"barrada pelo pré-script", Input{Request: &collection.Request{Method: "GET", URL: srv.URL,
			Scripts: domscript.Scripts{PreRequest: "naoExiste();"}}}, false, false, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := calls.Load()
			res := execRun(t, e, tc.in)
			if res.RequestSent != tc.sent || res.Skipped != tc.skipped || calls.Load()-before != tc.hits {
				t.Errorf("RequestSent = %v, Skipped = %v, chegaram %d", res.RequestSent, res.Skipped, calls.Load()-before)
			}
			if (res.Response.Error != "") != tc.hasErr {
				t.Errorf("erro = %q", res.Response.Error)
			}
			if tc.skipped && (res.Response.Status != 0 || res.Response.Script == nil || !res.Response.Script.Skipped) {
				t.Errorf("pulada: %+v", res.Response)
			}
		})
	}

	source := &fakeTokenSource{err: errors.New("precisa do navegador")}
	noToken := New(httpclient.New(), Options{Tokens: source, Logger: discardLogger()})
	res, err := noToken.Execute(context.Background(), Input{
		Request: &collection.Request{Method: "GET", URL: srv.URL, Auth: collection.Auth{Type: collection.AuthOAuth2}},
		Options: collection.DefaultRunOptions(),
	})
	if err != nil || res.RequestSent || res.Response.Error == "" {
		t.Errorf("barrada pelo token: RequestSent = %v, erro = %q", res.RequestSent, res.Response.Error)
	}
}

func TestCancelTestsPropagatesCancel(t *testing.T) {
	for _, shouldCancel := range []bool{false, true} {
		var ctxErr error
		spy := ctxSpyScripts{fakeScripts: &fakeScripts{}, inspect: func(ctx context.Context) {
			ctxErr = ctx.Err()
		}}
		e := New(fakeTransport{resp: execution.Response{Status: 200}}, Options{Scripts: spy, Logger: discardLogger()})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := e.Execute(ctx, Input{
			Request: &collection.Request{Method: "GET", URL: "http://x", Scripts: domscript.Scripts{Test: "testar"}},
			Options: collection.DefaultRunOptions(), Policy: Policy{CancelTests: shouldCancel},
		})
		if err != nil {
			t.Fatal(err)
		}
		if (ctxErr != nil) != shouldCancel {
			t.Errorf("CancelTests = %v: contexto da fase de teste com erro %v", shouldCancel, ctxErr)
		}
	}

	scripts := script.New(script.Options{Logger: discardLogger(), Timeout: time.Minute})
	e := New(fakeTransport{resp: execution.Response{Status: 200}}, Options{Scripts: scripts, Logger: discardLogger()})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	res, err := e.Execute(ctx, Input{
		Request: &collection.Request{Method: "GET", URL: "http://x", Scripts: domscript.Scripts{Test: "while (true) {}"}},
		Options: collection.DefaultRunOptions(), Policy: Policy{CancelTests: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("o teste em laço prendeu a execução por %s", d)
	}
	if res.Response.Script == nil || res.Response.Script.TestError == "" {
		t.Errorf("o teste interrompido devia aparecer como erro: %+v", res.Response.Script)
	}
}

// PhaseTimeout: zero usa o padrão, negativo desativa o limite, positivo define o prazo.
func TestConfigurablePhaseTimeout(t *testing.T) {
	cases := []struct {
		name        string
		timeout     time.Duration
		hasDeadline bool
		maxLeft     time.Duration
	}{
		{"padrão", 0, true, defaultPhaseTimeout},
		{"sem limite", -1, false, 0},
		{"escolhido", time.Second, true, time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hasDeadline bool
			var left time.Duration
			spy := ctxSpyScripts{fakeScripts: &fakeScripts{}, inspect: func(ctx context.Context) {
				var end time.Time
				end, hasDeadline = ctx.Deadline()
				left = time.Until(end)
			}}
			e := New(fakeTransport{resp: execution.Response{Status: 200}},
				Options{Scripts: spy, Logger: discardLogger(), PhaseTimeout: tc.timeout})
			_, err := e.Execute(context.Background(), Input{
				Request: &collection.Request{Method: "GET", URL: "http://x", Scripts: domscript.Scripts{PreRequest: "a", Test: "b"}},
				Options: collection.DefaultRunOptions(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if hasDeadline != tc.hasDeadline || (tc.hasDeadline && (left > tc.maxLeft || left <= 0)) {
				t.Errorf("prazo da fase: tem %v, resta %s", hasDeadline, left)
			}
		})
	}
}
