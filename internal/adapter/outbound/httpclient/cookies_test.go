package httpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestCookiesMergeIntoSingleHeader(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	resp := New().Run(context.Background(), Spec{
		Method: "GET",
		URL:    srv.URL,
		Vars:   Vars{"tok": "abc"},
		Cookies: []shared.KeyValue{
			kv("sessao", "{{tok}}", true),
			kv("tema", "escuro", true),
			kv("ignorado", "x", false),
			kv("", "sem nome", true),
		},
	})

	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	if c := got.header.Get("Cookie"); c != "sessao=abc; tema=escuro" {
		t.Errorf("Cookie = %q, quer %q", c, "sessao=abc; tema=escuro")
	}
	// O que foi enviado precisa aparecer no retrato da requisição, senão a aba
	// "Enviado" mostraria uma requisição sem os cookies que ela levou.
	if c := resp.Request.Headers["Cookie"]; len(c) != 1 || c[0] != "sessao=abc; tema=escuro" {
		t.Errorf("cookies não apareceram no enviado: %v", c)
	}
}

func TestCookiesOverrideManualHeader(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	resp := New().Run(context.Background(), Spec{
		Method:           "GET",
		URL:              srv.URL,
		InheritedHeaders: []shared.KeyValue{kv("Cookie", "sessao=antiga; idioma=pt", true)},
		Cookies:          []shared.KeyValue{kv("sessao", "nova", true)},
	})

	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	if c := got.header.Get("Cookie"); c != "idioma=pt; sessao=nova" {
		t.Errorf("Cookie = %q, quer %q", c, "idioma=pt; sessao=nova")
	}
}

func TestWithoutCookiesManualHeaderPassesThrough(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	New().Run(context.Background(), Spec{
		Method:  "GET",
		URL:     srv.URL,
		Headers: []shared.KeyValue{kv("Cookie", "sessao=antiga", true)},
	})

	if c := got.header.Get("Cookie"); c != "sessao=antiga" {
		t.Errorf("Cookie = %q, quer sessao=antiga", c)
	}
}

func TestResponseSetCookieIsParsed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "sessao=abc; Path=/; Max-Age=60; HttpOnly; Secure; SameSite=Lax")
		w.Header().Add("Set-Cookie", "isto não é um cookie")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL})
	if len(resp.Cookies) != 2 {
		t.Fatalf("cookies = %+v, quer 2", resp.Cookies)
	}

	c := resp.Cookies[0]
	if c.Name != "sessao" || c.Value != "abc" || c.Path != "/" || c.MaxAge != 60 {
		t.Errorf("cookie mal interpretado: %+v", c)
	}
	if !c.Secure || !c.HTTPOnly || c.SameSite != execution.SameSiteLax {
		t.Errorf("atributos mal interpretados: %+v", c)
	}

	// A linha que o parser recusa continua na lista, só com o texto original:
	// esconder um Set-Cookie inválido faria parecer que ele não foi mandado.
	if invalid := resp.Cookies[1]; invalid.Name != "" || invalid.Raw != "isto não é um cookie" {
		t.Errorf("linha inválida deveria vir só com Raw: %+v", invalid)
	}
}

func TestResponseWithoutSetCookieHasNoCookies(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	if resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL}); resp.Cookies != nil {
		t.Errorf("cookies = %+v, quer nenhum", resp.Cookies)
	}
}
