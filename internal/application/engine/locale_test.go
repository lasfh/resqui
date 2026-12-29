package engine

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domscript "github.com/lasfh/resqui/internal/domain/script"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

func withLocale(l i18n.Locale) context.Context {
	return i18n.WithLocale(context.Background(), l)
}

var locales = []i18n.Locale{i18n.PtBR, i18n.En, i18n.Es}

func TestReportWarningUsesContextLocale(t *testing.T) {
	srv := echoServer(t)
	want := map[i18n.Locale]string{
		i18n.PtBR: `Nenhum ambiente selecionado: "token" valeu só nesta execução e não foi gravada (pm.environment precisa de um ambiente selecionado).`,
		i18n.En:   `No environment selected: "token" applied only to this run and was not saved (pm.environment needs a selected environment).`,
		i18n.Es:   `No hay ningún entorno seleccionado: "token" solo tuvo efecto en esta ejecución y no se guardó (pm.environment necesita un entorno seleccionado).`,
	}
	e := newEngine(&fakeScripts{handlers: map[string]func(script.Chain, *script.ChainOutput){
		"definir": func(_ script.Chain, out *script.ChainOutput) {
			setVar(&out.Mutations.Environment, "token", "x", "x")
		},
	}})
	for _, l := range locales {
		res, err := e.Execute(withLocale(l), Input{
			Request: &collection.Request{Method: "GET", URL: srv.URL, Scripts: domscript.Scripts{PreRequest: "definir"}},
			Options: collection.DefaultRunOptions(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if s := res.Response.Script; s == nil || len(s.Warnings) != 1 || s.Warnings[0] != want[l] {
			t.Errorf("%s: avisos = %+v, quer %q", l, res.Response.Script, want[l])
		}
	}
}

func TestTokenErrorUsesContextLocale(t *testing.T) {
	source := &fakeTokenSource{err: errors.New("precisa do navegador")}
	e := New(httpclient.New(), Options{Tokens: source, Logger: discardLogger()})
	want := map[i18n.Locale]string{
		i18n.PtBR: "obter o token OAuth 2.0: precisa do navegador",
		i18n.En:   "get the OAuth 2.0 token: precisa do navegador",
		i18n.Es:   "obtener el token OAuth 2.0: precisa do navegador",
	}
	for _, l := range locales {
		res, err := e.Execute(withLocale(l), Input{
			Request: &collection.Request{Method: "GET", URL: "http://h/x",
				Auth: collection.Auth{Type: collection.AuthOAuth2, Params: map[string]string{"grant_type": "client_credentials"}}},
			Options: collection.DefaultRunOptions(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Response.Error != want[l] {
			t.Errorf("%s: Error = %q, quer %q", l, res.Response.Error, want[l])
		}
	}
}

func TestLocaleReachesTransport(t *testing.T) {
	want := map[i18n.Locale]string{
		i18n.PtBR: "a URL não pode ficar em branco",
		i18n.En:   "the URL cannot be blank",
		i18n.Es:   "la URL no puede quedar en blanco",
	}
	e := newEngine(nil)
	for _, l := range locales {
		res, err := e.Execute(withLocale(l), Input{Request: &collection.Request{Method: "GET", URL: " "}, Options: collection.DefaultRunOptions()})
		if err != nil {
			t.Fatal(err)
		}
		if res.Response.Error != want[l] {
			t.Errorf("%s: Error = %q, quer %q", l, res.Response.Error, want[l])
		}
	}
}

type nilTransport struct{}

func (nilTransport) Run(context.Context, httpclient.Spec) *execution.Response { return nil }
func (nilTransport) Preview(_ context.Context, spec httpclient.Spec) (execution.ExecutedRequest, error) {
	return execution.ExecutedRequest{Method: spec.Method, URL: spec.URL}, nil
}

func TestNilTransportErrorUsesContextLocale(t *testing.T) {
	want := map[i18n.Locale]string{
		i18n.PtBR: "o transporte não devolveu resposta",
		i18n.En:   "the transport returned no response",
		i18n.Es:   "el transporte no devolvió ninguna respuesta",
	}
	e := New(nilTransport{}, Options{Logger: discardLogger()})
	for _, l := range locales {
		res, err := e.Execute(withLocale(l), Input{Request: &collection.Request{Method: "GET", URL: "http://h"}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Response.Error != want[l] {
			t.Errorf("%s: Error = %q, quer %q", l, res.Response.Error, want[l])
		}
	}
}

type scriptNameSpy struct {
	mu    sync.Mutex
	names []string
}

func (s *scriptNameSpy) RunChain(_ context.Context, c script.Chain) *script.ChainOutput {
	out := &script.ChainOutput{Scopes: c.Scopes}
	for i, sc := range c.Scripts {
		s.mu.Lock()
		s.names = append(s.names, sc.Name)
		s.mu.Unlock()
		r := script.ScriptResult{Script: sc}
		if i == 0 {
			r.Err = &script.ScriptError{Name: "TypeError", Message: "x"}
		}
		out.Results = append(out.Results, r)
	}
	return out
}

func TestScriptNameUsesContextLocale(t *testing.T) {
	want := map[i18n.Locale][]string{
		i18n.PtBR: {"prerequest · coleção Loja", "prerequest · pasta Pedidos", "prerequest · requisição Criar"},
		i18n.En:   {"prerequest · collection Loja", "prerequest · folder Pedidos", "prerequest · request Criar"},
		i18n.Es:   {"prerequest · colección Loja", "prerequest · carpeta Pedidos", "prerequest · solicitud Criar"},
	}
	for _, l := range locales {
		s := &scriptNameSpy{}
		e := New(fakeTransport{}, Options{Scripts: s, Logger: discardLogger()})
		res, err := e.Execute(withLocale(l), Input{
			Request: &collection.Request{Name: "Criar", Method: "GET", URL: "http://h", Scripts: domscript.Scripts{PreRequest: "c"}},
			Context: Context{
				Collection: &collection.Collection{Name: "Loja", Scripts: domscript.Scripts{PreRequest: "a"}},
				Folders:    []*collection.Folder{{Name: "Pedidos", Scripts: domscript.Scripts{PreRequest: "b"}}},
			},
			Policy: Policy{SendAfterPreRequestError: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(s.names) != 3 || s.names[0] != want[l][0] || s.names[1] != want[l][1] || s.names[2] != want[l][2] {
			t.Errorf("%s: nomes = %q, quer %q", l, s.names, want[l])
		}
		if got := res.Response.Script.PreRequestError; got != want[l][0]+": TypeError: x" {
			t.Errorf("%s: erro do relato = %q", l, got)
		}
	}
}

func TestHostErrorsTranslate(t *testing.T) {
	_, err := ScriptHost{}.Send(context.Background(), script.Request{})
	if err == nil || err.Error() != "pm.sendRequest: disponível só durante a execução de uma requisição" {
		t.Fatalf("err = %v", err)
	}
	if got := i18n.Localize(err, i18n.En); got != "pm.sendRequest: only available while a request is running" {
		t.Errorf("en = %q", got)
	}
	if got := i18n.Localize(err, i18n.Es); got != "pm.sendRequest: solo disponible durante la ejecución de una solicitud" {
		t.Errorf("es = %q", got)
	}
	if got := i18n.Localize(ErrEnvironmentFromOtherCollection, i18n.En); got != "the given environment belongs to another collection" {
		t.Errorf("sentinela en = %q", got)
	}
}
