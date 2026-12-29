package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// threeLocales é o que se espera de um erro em cada idioma. O pt-BR é também
// o Error(): a tradução não pode mudar um byte do texto de hoje.
type threeLocales struct{ pt, en, es string }

func assertThreeLocales(t *testing.T, name string, err error, want threeLocales) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: deveria falhar", name)
	}
	if got := err.Error(); got != want.pt {
		t.Errorf("%s: Error() = %q, quer %q", name, got, want.pt)
	}
	for l, q := range map[i18n.Locale]string{i18n.PtBR: want.pt, i18n.En: want.en, i18n.Es: want.es} {
		if got := i18n.Localize(err, l); got != q {
			t.Errorf("%s em %s:\n got %q\nquer %q", name, l, got, q)
		}
	}
}

// TestConfigErrorsInThreeLocales: o ConfigError monta uma frase com um
// trecho por campo; cada trecho sai na língua pedida, com o nome do atributo
// do Postman intacto.
func TestConfigErrorsInThreeLocales(t *testing.T) {
	k := testKeys(t)
	cases := []struct {
		name string
		kind string
		p    Params
		want threeLocales
	}{
		{"campos que faltam", KindAWSv4, Params{}, threeLocales{
			"configurar autenticação awsv4: campo accessKey obrigatório; campo secretKey obrigatório",
			"configure awsv4 authentication: field accessKey is required; field secretKey is required",
			"configurar la autenticación awsv4: el campo accessKey es obligatorio; el campo secretKey es obligatorio",
		}},
		{"opção fora da lista", KindHawk, Params{"authId": "id", "authKey": "k", "algorithm": "md5"}, threeLocales{
			"configurar autenticação hawk: campo algorithm não reconhecido; use um de: sha256, sha1",
			"configure hawk authentication: field algorithm is not recognized; use one of: sha256, sha1",
			"configurar la autenticación hawk: el campo algorithm no se reconoce; usa uno de: sha256, sha1",
		}},
		{"faltando e inválido juntos", KindJWT, Params{"algorithm": "HS256", "header": "[", "payload": "x"}, threeLocales{
			"configurar autenticação jwt: campo secret obrigatório; campo header não é um objeto JSON válido; campo payload não é um objeto JSON válido",
			"configure jwt authentication: field secret is required; field header is not a valid JSON object; field payload is not a valid JSON object",
			"configurar la autenticación jwt: el campo secret es obligatorio; el campo header no es un objeto JSON válido; el campo payload no es un objeto JSON válido",
		}},
		{"chave que não é PEM", KindJWT, Params{"algorithm": "RS256", "privateKey": "x"}, threeLocales{
			"configurar autenticação jwt: campo privateKey não tem um bloco PEM de chave privada",
			"configure jwt authentication: field privateKey has no private key PEM block",
			"configurar la autenticación jwt: el campo privateKey no tiene un bloque PEM de clave privada",
		}},
		{"chave do tipo errado", KindJWT, Params{"algorithm": "ES256", "privateKey": pkcs8(t, k.rsa)}, threeLocales{
			"configurar autenticação jwt: campo privateKey tem de ser EC para o algoritmo ES256",
			"configure jwt authentication: field privateKey must be EC for the ES256 algorithm",
			"configurar la autenticación jwt: el campo privateKey tiene que ser EC para el algoritmo ES256",
		}},
		{"tipo desconhecido", "kerberos", Params{}, threeLocales{
			`configurar autenticação: tipo "kerberos" não suportado`,
			`configure authentication: unsupported type "kerberos"`,
			`configurar la autenticación: tipo "kerberos" no admitido`,
		}},
	}
	for _, tc := range cases {
		_, err := New(tc.kind, tc.p, Options{})
		assertThreeLocales(t, tc.name, err, tc.want)
	}
}

// TestConfigErrorLocalizedWithoutChangingIs: o Unwrap que leva o
// ConfigError à tradução não pode fazer errors.Is achar o que não achava.
func TestConfigErrorLocalizedWithoutChangingIs(t *testing.T) {
	_, missing := New(KindAWSv4, Params{}, Options{})
	_, invalid := New(KindHawk, Params{"authId": "id", "authKey": "k", "algorithm": "md5"}, Options{})
	if !errors.Is(missing, ErrIncomplete) || errors.Is(invalid, ErrIncomplete) {
		t.Errorf("errors.Is(…, ErrIncomplete) mudou: faltando=%v, inválido=%v", errors.Is(missing, ErrIncomplete), errors.Is(invalid, ErrIncomplete))
	}
	var ce *ConfigError
	if !errors.As(invalid, &ce) || ce.Fields[0].Reason != "não reconhecido; use um de: sha256, sha1" {
		t.Errorf("Reason deveria continuar em português: %+v", ce)
	}

	// Montado fora do pacote, sem motivo traduzível: o Reason sai como está,
	// e o resto da frase é traduzido.
	external := &ConfigError{Kind: KindBasic, Fields: []FieldError{{Field: "username", Reason: "vazio"}}}
	assertThreeLocales(t, "montado fora", external, threeLocales{
		"configurar autenticação basic: campo username vazio",
		"configure basic authentication: field username vazio",
		"configurar la autenticación basic: el campo username vazio",
	})
}

// TestSignErrorsInThreeLocales: o erro de Sign embrulha a sentinela, e
// as duas partes saem traduzidas sem quebrar o errors.Is.
func TestSignErrorsInThreeLocales(t *testing.T) {
	req, _ := http.NewRequest("POST", "https://api.example.com/", io.NopCloser(strings.NewReader("corpo")))
	req.GetBody = nil
	err := newScheme(t, KindAWSv4, Params{"accessKey": "AKID", "secretKey": "s"}, Options{}).Sign(req)
	if !errors.Is(err, ErrBodyNotReplayable) {
		t.Fatalf("errors.Is deveria achar ErrBodyNotReplayable: %v", err)
	}
	assertThreeLocales(t, "Sign sem GetBody", err, threeLocales{
		"assinar requisição (awsv4): auth: o corpo da requisição não pode ser relido (falta GetBody)",
		"sign request (awsv4): auth: the request body cannot be read again (GetBody is missing)",
		"firmar la solicitud (awsv4): auth: el cuerpo de la solicitud no se puede volver a leer (falta GetBody)",
	})
}

// TestOAuth2ErrorsInThreeLocales: o que o servidor de autorização escreveu
// (error, error_description) vem de fora e fica como veio; o resto da frase,
// e a descrição quando é do próprio Resqui, muda de língua.
func TestOAuth2ErrorsInThreeLocales(t *testing.T) {
	now := time.Now()
	_, refusal := parseToken(http.StatusBadRequest, "application/json",
		[]byte(`{"error":"invalid_grant","error_description":"código expirado"}`), now)
	assertThreeLocales(t, "recusa do servidor", refusal, threeLocales{
		"servidor de autorização recusou o pedido (HTTP 400, invalid_grant): código expirado",
		"authorization server rejected the request (HTTP 400, invalid_grant): código expirado",
		"el servidor de autorización rechazó la solicitud (HTTP 400, invalid_grant): código expirado",
	})
	var oe *OAuth2Error
	if !errors.As(refusal, &oe) || oe.Code != "invalid_grant" || oe.Description != "código expirado" {
		t.Errorf("OAuth2Error mudou: %+v", oe)
	}

	_, noToken := parseToken(http.StatusOK, "application/json", []byte(`{}`), now)
	assertThreeLocales(t, "resposta sem access_token", noToken, threeLocales{
		"servidor de autorização recusou o pedido (HTTP 200): a resposta não trouxe access_token",
		"authorization server rejected the request (HTTP 200): the response did not include access_token",
		"el servidor de autorización rechazó la solicitud (HTTP 200): la respuesta no trajo access_token",
	})

	_, err := ParseRedirect("http://127.0.0.1/cb?error=access_denied", now)
	assertThreeLocales(t, "retorno com erro", err, threeLocales{
		"servidor de autorização recusou o pedido (access_denied)",
		"authorization server rejected the request (access_denied)",
		"el servidor de autorización rechazó la solicitud (access_denied)",
	})
	_, err = ParseRedirect("http://127.0.0.1/cb?state=x", now)
	assertThreeLocales(t, "retorno sem code", err, threeLocales{
		"ler URL de retorno: ela não trouxe code nem token",
		"read redirect URL: it has neither code nor token",
		"leer la URL de redirección: no trajo code ni token",
	})

	// A cadeia inteira de TokenManager.Token: o prefixo do gerenciador, a
	// recusa e o status, cada pedaço na língua pedida.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"invalid_client"}`)
	}))
	defer srv.Close()
	cfg, err := OAuth2FromParams(Params{"grant_type": GrantClientCredentials, "accessTokenUrl": srv.URL, "clientId": "c", "clientSecret": "s"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewTokenManager(NewMemoryTokenStore(), Options{}).Token(context.Background(), cfg)
	if !errors.As(err, &oe) {
		t.Fatalf("errors.As deveria achar o OAuth2Error: %v", err)
	}
	assertThreeLocales(t, "gerenciador", err, threeLocales{
		"obter token: servidor de autorização recusou o pedido (HTTP 401, invalid_client)",
		"get token: authorization server rejected the request (HTTP 401, invalid_client)",
		"obtener el token: el servidor de autorización rechazó la solicitud (HTTP 401, invalid_client)",
	})

	// O fluxo que precisa de uma pessoa: a sentinela traduzida continua
	// sendo a sentinela.
	interactive := cfg
	interactive.GrantType = GrantAuthorizationCode
	_, err = NewTokenManager(NewMemoryTokenStore(), Options{}).Token(context.Background(), interactive)
	if !errors.Is(err, ErrInteractionRequired) {
		t.Fatalf("errors.Is deveria achar ErrInteractionRequired: %v", err)
	}
	assertThreeLocales(t, "interação", err, threeLocales{
		"auth: é preciso autorizar pelo navegador para obter o token",
		"auth: you need to authorize in the browser to get the token",
		"auth: tienes que autorizar en el navegador para obtener el token",
	})
}

// ConfigError e OAuth2Error chegam ao Localize por um Unwrap que devolve a
// própria frase como erro do i18n. Embrulhados — por i18n.Errorf, por um
// fmt.Errorf de fora, por um url.Error, num errors.Join —, a frase sai
// traduzida uma vez só, a moldura de fora continua inteira, e errors.As ainda
// acha o tipo.
func TestWrappedErrorsDoNotDuplicateOrLoseLinks(t *testing.T) {
	_, cfgErr := New(KindHawk, Params{}, Options{})
	refusal := &OAuth2Error{Status: http.StatusBadRequest, Code: "invalid_client"}
	wrappers := []struct {
		name   string
		wrap   func(error) error
		expect func(l i18n.Locale, inner string) string
	}{
		{"sozinho", func(e error) error { return e }, func(_ i18n.Locale, d string) string { return d }},
		{"fmt.Errorf com %w", func(e error) error { return fmt.Errorf("camada externa: %w", e) },
			func(_ i18n.Locale, d string) string { return "camada externa: " + d }},
		{"url.Error", func(e error) error { return &url.Error{Op: "Get", URL: "http://h.test", Err: e} },
			func(_ i18n.Locale, d string) string { return `Get "http://h.test": ` + d }},
		{"duas vezes o mesmo", func(e error) error { return errors.Join(e, fmt.Errorf("de novo: %w", e)) },
			func(_ i18n.Locale, d string) string { return d + "\nde novo: " + d }},
	}
	for _, orig := range []error{cfgErr, refusal} {
		for _, w := range wrappers {
			err := w.wrap(orig)
			for _, l := range []i18n.Locale{i18n.PtBR, i18n.En, i18n.Es} {
				inner := i18n.Localize(orig, l)
				if got, want := i18n.Localize(err, l), w.expect(l, inner); got != want {
					t.Errorf("%T %s em %s:\n got %q\nquer %q", orig, w.name, l, got, want)
				}
			}
			if i18n.Localize(orig, i18n.En) == orig.Error() {
				t.Errorf("%T: o inglês não foi traduzido", orig)
			}
			var ce *ConfigError
			var oe *OAuth2Error
			if errors.As(err, &ce) != (orig == error(cfgErr)) || errors.As(err, &oe) != (orig == error(refusal)) {
				t.Errorf("%T %s: errors.As mudou", orig, w.name)
			}
		}
	}
}
