package httpclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// withLocale é o contexto de uma execução pedida em l.
func withLocale(l i18n.Locale) context.Context {
	return i18n.WithLocale(context.Background(), l)
}

// O texto que o runner escreve na resposta segue o idioma do contexto; em
// pt-BR é exatamente o de antes da tradução.
func TestRunWritesErrorInContextLocale(t *testing.T) {
	cases := []struct {
		locale i18n.Locale
		want   string
	}{
		{i18n.PtBR, "a URL não pode ficar em branco"},
		{i18n.En, "the URL cannot be blank"},
		{i18n.Es, "la URL no puede quedar en blanco"},
	}
	for _, c := range cases {
		resp := New().Run(withLocale(c.locale), Spec{Method: "GET", URL: "  "})
		if resp.Error != c.want {
			t.Errorf("%s: Error = %q, quer %q", c.locale, resp.Error, c.want)
		}
	}
}

// A recusa da trava de autoconexão é a mensagem que mais importa entender:
// sai inteira no idioma, com o endereço no lugar que a língua pede.
func TestRunGuardRejectionInContextLocale(t *testing.T) {
	api, _ := fakeAPI(t)
	r := guardedRunner(t, api)
	target := api.Listener.Addr().String()
	cases := []struct {
		locale i18n.Locale
		want   string
	}{
		{i18n.PtBR, "o Resqui não envia requisições para a própria API (" + target + " é a porta em que a API do Resqui escuta)"},
		{i18n.En, "Resqui does not send requests to its own API (" + target + " is the port the Resqui API listens on)"},
		{i18n.Es, "Resqui no envía solicitudes a su propia API (" + target + " es el puerto en el que escucha la API de Resqui)"},
	}
	for _, c := range cases {
		resp := r.Run(withLocale(c.locale), Spec{Method: "GET", URL: api.URL})
		if resp.Error != c.want {
			t.Errorf("%s: Error = %q, quer %q", c.locale, resp.Error, c.want)
		}
	}
	// O Error() do tipo não muda, e errors.Is continua reconhecendo a recusa.
	err := (&selfConnectionError{target: target}).explanation()
	rejection := &selfConnectionError{target: target}
	if rejection.Error() != err.Error() || !errors.Is(rejection, ErrSelfConnection) {
		t.Errorf("Error() = %q, errors.Is = %v", rejection.Error(), errors.Is(rejection, ErrSelfConnection))
	}
}

// A recusa embrulhada por quem não conhece o tipo (a busca de token do OAuth
// 2.0, que disca pelo OutboundTransport) ainda se traduz pelo Localize.
func TestWrappedRejectionLocalizes(t *testing.T) {
	err := &url.Error{Op: "Post", URL: "http://127.0.0.1:7378/token",
		Err: &selfConnectionError{target: "127.0.0.1:7378", viaProxy: true}}
	got := i18n.Localize(err, i18n.Es)
	if !strings.Contains(got, "Resqui no envía solicitudes a su propia API (127.0.0.1:7378 pasaría por un proxy") ||
		!strings.Contains(got, "NO_PROXY") {
		t.Errorf("Localize = %q", got)
	}
}

// timeoutErr é um erro de rede com Timeout(), como o do net/http.
type timeoutErr struct{}

func (timeoutErr) Error() string { return "i/o timeout" }
func (timeoutErr) Timeout() bool { return true }

// O prefixo é nosso e muda de idioma; o que vem da biblioteca padrão fica
// como chegou.
func TestNetworkErrorInLocale(t *testing.T) {
	timed := &url.Error{Op: "Get", URL: "http://h", Err: timeoutErr{}}
	canceled := &url.Error{Op: "Get", URL: "http://h", Err: context.Canceled}
	cases := []struct {
		locale   i18n.Locale
		timeout  string
		timedOut string
		sysErr   string
	}{
		{i18n.PtBR, "tempo limite excedido: i/o timeout", "tempo limite excedido", "context canceled"},
		{i18n.En, "timeout exceeded: i/o timeout", "timeout exceeded", "context canceled"},
		{i18n.Es, "tiempo de espera agotado: i/o timeout", "tiempo de espera agotado", "context canceled"},
	}
	for _, c := range cases {
		if got := networkError(timed, false, c.locale); got != c.timeout {
			t.Errorf("%s: tempo = %q, quer %q", c.locale, got, c.timeout)
		}
		if got := networkError(canceled, true, c.locale); got != c.timedOut {
			t.Errorf("%s: prazo nosso = %q, quer %q", c.locale, got, c.timedOut)
		}
		if got := networkError(canceled, false, c.locale); got != c.sysErr {
			t.Errorf("%s: erro do sistema = %q, quer %q", c.locale, got, c.sysErr)
		}
	}
}

// Os avisos do transporte e o resumo do corpo binário também são texto da
// tela.
func TestWarningsAndPreviewInContextLocale(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "br")
		_, _ = w.Write([]byte{0x8b, 0x00, 0x80})
	}))
	defer srv.Close()
	cases := []struct {
		locale  i18n.Locale
		warning string
		body    string
	}{
		{i18n.PtBR, `a resposta veio com Content-Encoding "br", que o Resqui não sabe descomprimir: o corpo aparece como chegou`, "<2 bytes binários>"},
		{i18n.En, `the response came with Content-Encoding "br", which Resqui cannot decompress: the body is shown as received`, "<2 binary bytes>"},
		{i18n.Es, `la respuesta llegó con Content-Encoding "br", que Resqui no sabe descomprimir: el cuerpo se muestra tal como llegó`, "<2 bytes binarios>"},
	}
	for _, c := range cases {
		resp := New().Run(withLocale(c.locale), Spec{
			Method: "POST", URL: srv.URL,
			Body:  collection.Body{Mode: collection.BodyBinary, FileID: "f"},
			Files: map[string]File{"f": {Name: "b.bin", Content: []byte{0x00, 0xff}}},
		})
		if len(resp.Warnings) != 1 || resp.Warnings[0] != c.warning {
			t.Errorf("%s: Warnings = %q, quer %q", c.locale, resp.Warnings, c.warning)
		}
		if resp.Request.Body != c.body {
			t.Errorf("%s: corpo no retrato = %q, quer %q", c.locale, resp.Request.Body, c.body)
		}
	}
}

// O aviso do retrato de um esquema que depende do desafio sai no idioma de
// quem pediu o retrato.
func TestResolveWarnsInContextLocale(t *testing.T) {
	cases := []struct {
		locale i18n.Locale
		want   string
	}{
		{i18n.PtBR, "a autenticação digest depende do desafio do servidor: o retrato vai sem a credencial, que só existe no envio"},
		{i18n.En, "digest authentication depends on the server's challenge: the preview is shown without the credential, which only exists at send time"},
		{i18n.Es, "la autenticación digest depende del desafío del servidor: la vista previa se muestra sin la credencial, que solo existe en el envío"},
	}
	for _, c := range cases {
		r, err := New().Resolve(withLocale(c.locale), Spec{Method: "GET", URL: "http://h/x",
			Auth: collection.Auth{Type: collection.AuthDigest, Username: "u", Password: "p"}})
		if err != nil {
			t.Fatalf("%s: %v", c.locale, err)
		}
		if len(r.Warnings) != 1 || r.Warnings[0] != c.want {
			t.Errorf("%s: Warnings = %q, quer %q", c.locale, r.Warnings, c.want)
		}
	}
}

// O fim da sessão escrito por nós segue o idioma; EndOfSession, sem idioma,
// continua em pt-BR para quem ainda a chama.
func TestEndOfSessionInLocale(t *testing.T) {
	if got := EndOfSession(context.Canceled).Reason; got != "encerrado por aqui" {
		t.Errorf("EndOfSession = %q", got)
	}
	if got := EndOfSessionIn(context.Canceled, i18n.En).Reason; got != "closed on this side" {
		t.Errorf("en = %q", got)
	}
	if got := EndOfSessionIn(context.Canceled, i18n.Es).Reason; got != "cerrado desde este lado" {
		t.Errorf("es = %q", got)
	}
	// O que veio de fora fica como veio.
	if got := EndOfSessionIn(errors.New("EOF de teste"), i18n.En).Reason; got != "EOF de teste" {
		t.Errorf("erro de fora = %q", got)
	}
}

// O erro de montagem de um socket também segue o contexto.
func TestOpenSocketInContextLocale(t *testing.T) {
	_, resp, err := New().OpenSocket(withLocale(i18n.Es), Spec{URL: "ws://h/x",
		Auth: collection.Auth{Type: collection.AuthNTLM, Username: "u", Password: "p"}})
	if err == nil {
		t.Fatal("NTLM no aperto de mão deveria ser recusado")
	}
	want := "autenticar el WebSocket: NTLM no es compatible con el handshake; usa otro tipo de autenticación"
	if resp.Error != want {
		t.Errorf("Error = %q, quer %q", resp.Error, want)
	}
	// O erro devolvido continua em português, como Error() sempre foi.
	if !strings.HasPrefix(err.Error(), "autenticar o WebSocket") {
		t.Errorf("err = %q", err)
	}
}
