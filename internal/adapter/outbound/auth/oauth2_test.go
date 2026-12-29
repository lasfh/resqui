package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPKCERFC7636AppendixB(t *testing.T) {
	// Os 32 octetos do apêndice B, de onde sai o verifier.
	octets := []byte{116, 24, 223, 180, 151, 153, 224, 37, 79, 250, 96, 125, 216, 173, 187, 186, 22, 212, 37, 77,
		105, 214, 191, 240, 91, 88, 5, 88, 83, 132, 141, 121}
	verifier := base64.RawURLEncoding.EncodeToString(octets)
	if want := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"; verifier != want {
		t.Fatalf("verifier = %s, quer %s", verifier, want)
	}
	challenge, ok := pkceChallenge(verifier, "S256")
	if want := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"; !ok || challenge != want {
		t.Errorf("challenge = %s, quer %s", challenge, want)
	}
	if plain, _ := pkceChallenge(verifier, "plain"); plain != verifier {
		t.Errorf("plain deveria devolver o próprio verifier")
	}
	if _, ok := pkceChallenge(verifier, "S512"); ok {
		t.Error("método desconhecido deveria falhar")
	}
	if v := newVerifier(); len(v) != 43 || !validVerifier(v) {
		t.Errorf("verifier gerado inválido (%d caracteres)", len(v))
	}
	if validVerifier("curto") || validVerifier(strings.Repeat("a", 129)) || validVerifier(strings.Repeat("a", 42)+"!") {
		t.Error("verifier fora da gramática da RFC 7636 §4.1 foi aceito")
	}
	if a, b := NewState(), NewState(); a == b || len(a) != 22 {
		t.Errorf("state: 128 bits em base64url são 22 caracteres, e dois não se repetem (%d)", len(a))
	}
}

// equalForm compara dois form-urlencoded pelo conteúdo decodificado: a RFC
// escreve "client%2Eexample%2Ecom" e nós "client.example.com", que é o mesmo.
func equalForm(t *testing.T, got, want string) {
	t.Helper()
	g, err1 := url.ParseQuery(got)
	q, err2 := url.ParseQuery(want)
	if err1 != nil || err2 != nil || !reflect.DeepEqual(g, q) {
		t.Errorf("form =\n%s\nquer (decodificado igual a)\n%s", got, want)
	}
}

// rfc6749Params são o cliente e os endereços dos exemplos da RFC 6749.
var rfc6749Params = Params{
	"authUrl": "https://server.example.com/authorize", "accessTokenUrl": "https://server.example.com/token",
	"clientId": "s6BhdRkqt3", "clientSecret": "gX1fBat3bV", "redirect_uri": "https://client.example.com/cb",
}

func oauth2Config(t *testing.T, p Params) OAuth2Config {
	t.Helper()
	c, err := OAuth2FromParams(p)
	if err != nil {
		t.Fatalf("OAuth2FromParams: %v", err)
	}
	return c
}

func TestOAuth2RFC6749Requests(t *testing.T) {
	cfg := oauth2Config(t, rfc6749Params)
	bodyOf := func(r *http.Request) string {
		b, _ := io.ReadAll(r.Body)
		return string(b)
	}
	makeReq := func(c OAuth2Config, grant url.Values, extras []OAuth2Param) *http.Request {
		t.Helper()
		req, err := c.tokenRequest(context.Background(), c.TokenURL, grant, extras)
		if err != nil {
			t.Fatal(err)
		}
		return req
	}

	t.Run("§4.1.1 URL de autorização, com PKCE (RFC 7636 §4.3)", func(t *testing.T) {
		c := cfg
		c.CodeVerifier = NewSecret("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
		got, verifier, err := c.AuthCodeURL("xyz", "")
		if err != nil {
			t.Fatal(err)
		}
		u := mustURL(t, got)
		if u.Scheme+"://"+u.Host+u.Path != "https://server.example.com/authorize" {
			t.Errorf("URL = %s", got)
		}
		equalForm(t, u.RawQuery, "response_type=code&client_id=s6BhdRkqt3&state=xyz&redirect_uri=https%3A%2F%2Fclient%2Eexample%2Ecom%2Fcb"+
			"&code_challenge=E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM&code_challenge_method=S256")
		if verifier.Reveal() != "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk" {
			t.Error("o verifier devolvido tem de ser o do desafio")
		}
	})

	t.Run("§4.1.1 com scope, query pré-existente e parâmetros avulsos", func(t *testing.T) {
		c := oauth2Config(t, withParams(rfc6749Params, "authUrl", "https://server.example.com/authorize?tenant=acme&state=velho",
			"scope", "openid profile", "challengeAlgorithm", "plain",
			"authRequestParams", `[{"key":"prompt","value":"consent","enabled":true,"send_as":"request_url"},{"key":"fora","value":"x","enabled":false}]`,
			"audience", "https://api.example.com"))
		got, verifier, err := c.AuthCodeURL("xyz", "http://127.0.0.1:7378/oauth2/callback")
		if err != nil {
			t.Fatal(err)
		}
		// O que authUrl já trazia fica na frente; o state velho sai; o
		// redirect_uri do argumento vence o da configuração.
		if q := mustURL(t, got).RawQuery; !strings.HasPrefix(q, "tenant=acme&response_type=code&client_id=s6BhdRkqt3&redirect_uri=http%3A%2F%2F127.0.0.1%3A7378%2Foauth2%2Fcallback&scope=openid%20profile&state=xyz&") {
			t.Errorf("query = %s", q)
		}
		equalForm(t, mustURL(t, got).RawQuery, "tenant=acme&response_type=code&client_id=s6BhdRkqt3&state=xyz"+
			"&redirect_uri=http%3A%2F%2F127.0.0.1%3A7378%2Foauth2%2Fcallback&scope=openid+profile"+
			"&code_challenge="+verifier.Reveal()+"&code_challenge_method=plain&prompt=consent&audience=https%3A%2F%2Fapi.example.com")
		if len(verifier.Reveal()) != 43 {
			t.Errorf("verifier gerado com %d caracteres", len(verifier.Reveal()))
		}
	})

	t.Run("URL de autorização: o que falta e o que não cabe", func(t *testing.T) {
		if _, _, err := (OAuth2Config{}).AuthCodeURL("s", ""); !errors.Is(err, ErrIncomplete) {
			t.Errorf("sem authUrl e clientId: %v", err)
		}
		if _, _, err := cfg.AuthCodeURL("", ""); err == nil {
			t.Error("state vazio deveria ser recusado")
		}
		nonInteractive := cfg
		nonInteractive.GrantType = GrantClientCredentials
		if _, _, err := nonInteractive.AuthCodeURL("s", ""); err == nil {
			t.Error("client_credentials não tem URL de autorização")
		}
		implicit := cfg
		implicit.GrantType = GrantImplicit
		got, verifier, err := implicit.AuthCodeURL("s", "")
		if err != nil || !verifier.IsZero() || !strings.Contains(got, "response_type=token") || strings.Contains(got, "code_challenge") {
			t.Errorf("implícito: %s (%v)", got, err)
		}
	})

	t.Run("§4.1.3 authorization_code com Basic", func(t *testing.T) {
		req := makeReq(cfg, url.Values{"grant_type": {"authorization_code"}, "code": {"SplxlOBeZQQYbYS6WxSbIA"}, "redirect_uri": {cfg.RedirectURI}}, nil)
		if got, want := req.Header.Get("Authorization"), "Basic czZCaGRSa3F0MzpnWDFmQmF0M2JW"; got != want {
			t.Errorf("Authorization = %s, quer %s", got, want)
		}
		if req.Method != "POST" || req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || req.Header.Get("Accept") != "application/json" {
			t.Errorf("método %s, Content-Type %q, Accept %q", req.Method, req.Header.Get("Content-Type"), req.Header.Get("Accept"))
		}
		equalForm(t, bodyOf(req), "grant_type=authorization_code&code=SplxlOBeZQQYbYS6WxSbIA&redirect_uri=https%3A%2F%2Fclient%2Eexample%2Ecom%2Fcb")
	})

	t.Run("§4.3.2 password", func(t *testing.T) {
		req := makeReq(cfg, url.Values{"grant_type": {"password"}, "username": {"johndoe"}, "password": {"A3ddj3w"}}, nil)
		if got, want := req.Header.Get("Authorization"), "Basic czZCaGRSa3F0MzpnWDFmQmF0M2JW"; got != want {
			t.Errorf("Authorization = %s, quer %s", got, want)
		}
		equalForm(t, bodyOf(req), "grant_type=password&username=johndoe&password=A3ddj3w")
	})

	t.Run("§4.4.2 client_credentials", func(t *testing.T) {
		equalForm(t, bodyOf(makeReq(cfg, url.Values{"grant_type": {"client_credentials"}}, nil)), "grant_type=client_credentials")
	})

	t.Run("§6 refresh_token", func(t *testing.T) {
		req := makeReq(cfg, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"tGzv3JOkF0XG5Qx2TlKWIA"}}, nil)
		equalForm(t, bodyOf(req), "grant_type=refresh_token&refresh_token=tGzv3JOkF0XG5Qx2TlKWIA")
	})

	t.Run("§2.3.1 credenciais do cliente no corpo, com os parâmetros avulsos em cada destino", func(t *testing.T) {
		c := oauth2Config(t, withParams(rfc6749Params, "client_authentication", "body",
			"audience", "https://api.example.com", "resource", `{"id1":"https://rs.example.com/"}`,
			"tokenRequestParams", `[{"key":"tenant","value":"acme"},{"key":"v","value":2,"send_as":"request_url"},{"key":"X-Extra","value":"h","send_as":"request_header"},{"key":"tenant","value":"outro","send_as":"request_body"}]`))
		req := makeReq(c, url.Values{"grant_type": {"client_credentials"}, "scope": {"a b"}}, c.TokenParams)
		if req.Header.Get("Authorization") != "" {
			t.Error("não deveria haver Authorization")
		}
		if req.URL.RawQuery != "v=2" || req.Header.Get("X-Extra") != "h" {
			t.Errorf("query %q, X-Extra %q", req.URL.RawQuery, req.Header.Get("X-Extra"))
		}
		equalForm(t, bodyOf(req), "grant_type=client_credentials&scope=a+b&client_id=s6BhdRkqt3&client_secret=gX1fBat3bV"+
			"&audience=https%3A%2F%2Fapi.example.com&resource=https%3A%2F%2Frs.example.com%2F&tenant=acme&tenant=outro")
	})

	// Valor derivado, sem vetor na RFC: o par dentro do Basic depois do
	// form-urlencode que a §2.3.1 manda aplicar.
	t.Run("§2.3.1 Basic com caracteres especiais passa por form-urlencode antes", func(t *testing.T) {
		c := oauth2Config(t, withParams(rfc6749Params, "clientId", "id com espaço+&", "clientSecret", "s3gr:edo/é"))
		req := makeReq(c, url.Values{"grant_type": {"client_credentials"}}, nil)
		raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(req.Header.Get("Authorization"), "Basic "))
		if want := "id+com+espa%C3%A7o%2B%26:s3gr%3Aedo%2F%C3%A9"; string(raw) != want {
			t.Errorf("par do Basic com %d bytes; quer %d", len(raw), len(want))
		}
	})

	t.Run("cliente público: sem segredo o client_id vai no corpo", func(t *testing.T) {
		c := oauth2Config(t, withParams(rfc6749Params, "clientSecret", ""))
		req := makeReq(c, url.Values{"grant_type": {"authorization_code"}, "code": {"c"}, "code_verifier": {"v"}}, nil)
		if req.Header.Get("Authorization") != "" {
			t.Error("cliente público não manda Basic")
		}
		equalForm(t, bodyOf(req), "grant_type=authorization_code&code=c&code_verifier=v&client_id=s6BhdRkqt3")
	})
}

func TestOAuth2RFC6749Responses(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	t.Run("§5.1 sucesso", func(t *testing.T) {
		body := `{
       "access_token":"2YotnFZFEjr1zCsicMWpAA",
       "token_type":"example",
       "expires_in":3600,
       "refresh_token":"tGzv3JOkF0XG5Qx2TlKWIA",
       "example_parameter":"example_value"
     }`
		tok, err := parseToken(200, "application/json;charset=UTF-8", []byte(body), now)
		if err != nil {
			t.Fatal(err)
		}
		if tok.AccessToken.Reveal() != "2YotnFZFEjr1zCsicMWpAA" || tok.TokenType != "example" || tok.RefreshToken.Reveal() != "tGzv3JOkF0XG5Qx2TlKWIA" ||
			!tok.ExpiresAt.Equal(now.Add(time.Hour)) || !tok.ObtainedAt.Equal(now) || !tok.IDToken.IsZero() {
			t.Errorf("token lido errado (tipo %q, vence %v)", tok.TokenType, tok.ExpiresAt)
		}
		if tok.Expired(now.Add(59*time.Minute), 30*time.Second) {
			t.Error("aos 59 min ainda vale")
		}
		if !tok.Expired(now.Add(59*time.Minute+31*time.Second), 30*time.Second) {
			t.Error("a 29 s do fim, com folga de 30 s, já conta como vencido")
		}
	})

	t.Run("§5.2 erro", func(t *testing.T) {
		_, err := parseToken(400, "application/json;charset=UTF-8", []byte(`{"error":"invalid_request"}`), now)
		var oe *OAuth2Error
		if !errors.As(err, &oe) || oe.Code != "invalid_request" || oe.Status != 400 {
			t.Fatalf("erro = %#v", err)
		}
		if got, want := err.Error(), "servidor de autorização recusou o pedido (HTTP 400, invalid_request)"; got != want {
			t.Errorf("mensagem = %q, quer %q", got, want)
		}
	})

	t.Run("variações do mundo real", func(t *testing.T) {
		// expires_in como texto; erro com status 200; resposta form-urlencoded
		// (o GitHub, sem Accept: application/json).
		tok, err := parseToken(200, "application/json", []byte(`{"access_token":"a","token_type":"Bearer","expires_in":"7200","scope":"x y","id_token":"e.y.J"}`), now)
		if err != nil || !tok.ExpiresAt.Equal(now.Add(2*time.Hour)) || tok.Scope != "x y" || tok.IDToken.Reveal() != "e.y.J" {
			t.Errorf("expires_in em texto: vence %v, %v", tok.ExpiresAt, err)
		}
		if _, err := parseToken(200, "application/json", []byte(`{"error":"bad_verification_code","error_description":"expirou"}`), now); err == nil ||
			!strings.HasSuffix(err.Error(), "(HTTP 200, bad_verification_code): expirou") {
			t.Errorf("erro com status 200 tem de ser erro: %v", err)
		}
		tok, err = parseToken(200, "application/x-www-form-urlencoded; charset=utf-8", []byte("access_token=gho_abc&scope=repo%2Cgist&token_type=bearer"), now)
		if err != nil || tok.AccessToken.Reveal() != "gho_abc" || tok.Scope != "repo,gist" || tok.Expired(now.Add(1000*time.Hour), 0) {
			t.Errorf("form-urlencoded: %v", err)
		}
		if _, err := parseToken(200, "application/json", []byte(`{"token_type":"Bearer"}`), now); err == nil {
			t.Error("sem access_token tem de ser erro")
		}
		// expires_in zero, negativo ou ilegível deixa o token sem validade
		// conhecida, em vez de derrubar a resposta.
		for _, ttl := range []string{`0`, `-5`, `"amanhã"`, `null`} {
			tok, err := parseToken(200, "application/json", []byte(`{"access_token":"a","expires_in":`+ttl+`}`), now)
			if err != nil || !tok.ExpiresAt.IsZero() {
				t.Errorf("expires_in %s: vence %v, %v", ttl, tok.ExpiresAt, err)
			}
		}
	})

	// O corpo de uma resposta do servidor de autorização pode ecoar o segredo
	// do cliente ou trazer um token: nunca entra na mensagem de erro.
	t.Run("o corpo cru nunca aparece no erro", func(t *testing.T) {
		const marker = "SEGREDO-VAZADO-NO-CORPO"
		for _, c := range []struct{ contentType, body string }{
			{"text/html", "<html>" + marker + "</html>"},
			{"application/json", `{"error":"invalid_client","client_secret":"` + marker + `","access_token":"` + marker + `"}`},
			{"application/json", `{"access_token":` + marker},
			{"application/x-www-form-urlencoded", "%zz=" + marker},
		} {
			_, err := parseToken(500, c.contentType, []byte(c.body), now)
			if err == nil || strings.Contains(err.Error(), marker) {
				t.Errorf("%s: o erro repetiu o corpo, ou não houve erro", c.contentType)
			}
		}
		// error_description é texto do servidor: entra cortado e sem
		// caracteres de controle.
		long := `{"error":"invalid_grant","error_description":"linha1\nlinha2` + strings.Repeat("x", 5000) + `"}`
		_, err := parseToken(400, "application/json", []byte(long), now)
		if err == nil || len(err.Error()) > 500 || strings.ContainsAny(err.Error(), "\n\r") {
			t.Errorf("descrição não foi contida: %d bytes", len(err.Error()))
		}
	})
}

func TestOAuth2FromParams(t *testing.T) {
	// O bloco oauth2 como o aplicativo do Postman o grava (PKCE), com os
	// valores não textuais na forma em que o modelo os guarda.
	c := oauth2Config(t, Params{
		"tokenName": "API", "grant_type": "authorization_code_with_pkce",
		"authUrl": "https://id.exemplo.test/authorize", "accessTokenUrl": "https://id.exemplo.test/token",
		"clientId": "cliente", "scope": "openid profile", "redirect_uri": "http://localhost:8080/callback",
		"challengeAlgorithm": "S256", "client_authentication": "body", "useBrowser": "false",
		"tokenRequestParams": `[{"key":"audience","value":"https://api.exemplo.test","enabled":true,"send_as":"request_body"}]`,
		"addTokenTo":         "header",
	})
	if c.TokenName != "API" || c.GrantType != GrantAuthorizationCodePKCE || !c.ClientAuthInBody || c.ChallengeMethod != "S256" ||
		!c.Interactive() || c.wireGrant() != "authorization_code" {
		t.Errorf("configuração lida errada: %+v", c)
	}
	if !reflect.DeepEqual(c.TokenParams, []OAuth2Param{{Key: "audience", Value: "https://api.exemplo.test", SendAs: SendInBody}}) {
		t.Errorf("TokenParams = %+v", c.TokenParams)
	}

	// Sem nada, a leitura não reclama: uma configuração que só anexa um token
	// colado à mão não tem URL nenhuma. O fluxo padrão é o do aplicativo.
	empty := oauth2Config(t, Params{"accessToken": "tok"})
	if empty.GrantType != GrantAuthorizationCode || empty.ChallengeMethod != "S256" || empty.ClientAuthInBody {
		t.Errorf("padrões: %+v", empty)
	}
	pw := oauth2Config(t, Params{"grant_type": "password_credentials", "username": " ana ", "password": " s "})
	if pw.Interactive() || pw.wireGrant() != "password" || pw.Username != " ana " || pw.Password.Reveal() != " s " {
		t.Errorf("fluxo de senha: %+v", pw)
	}

	const marker = "VALOR-QUE-NAO-PODE-APARECER"
	for name, tc := range map[string]struct {
		p     Params
		field string
	}{
		"fluxo desconhecido":      {Params{"grant_type": marker}, "grant_type"},
		"URL sem esquema":         {Params{"accessTokenUrl": "id.exemplo.test/token?k=" + marker}, "accessTokenUrl"},
		"URL de outro esquema":    {Params{"authUrl": "ftp://" + marker}, "authUrl"},
		"URL ilegível":            {Params{"refreshTokenUrl": "http://[" + marker}, "refreshTokenUrl"},
		"autenticação do cliente": {Params{"client_authentication": marker}, "client_authentication"},
		"método do PKCE":          {Params{"challengeAlgorithm": marker}, "challengeAlgorithm"},
		"verifier curto":          {Params{"code_verifier": marker}, "code_verifier"},
		"lista que não é JSON":    {Params{"tokenRequestParams": `[{"key":"` + marker}, "tokenRequestParams"},
		"lista que é objeto":      {Params{"authRequestParams": `{"key":"` + marker + `"}`}, "authRequestParams"},
		"send_as desconhecido":    {Params{"refreshRequestParams": `[{"key":"a","value":"b","send_as":"` + marker + `"}]`}, "refreshRequestParams"},
		"lista grande demais":     {Params{"tokenRequestParams": "[" + strings.Repeat(`{"key":"a"},`, 300) + `{"key":"a"}]`}, "tokenRequestParams"},
	} {
		_, err := OAuth2FromParams(tc.p)
		var ce *ConfigError
		if !errors.As(err, &ce) || ce.Kind != KindOAuth2 || len(ce.Fields) != 1 || ce.Fields[0].Field != tc.field {
			t.Errorf("%s: erro = %v, quer só o campo %s", name, err, tc.field)
		} else if strings.Contains(err.Error(), marker) {
			t.Errorf("%s: o erro repetiu o valor", name)
		}
	}
}

func TestOAuth2CacheKey(t *testing.T) {
	base := withParams(rfc6749Params, "grant_type", "client_credentials", "scope", "ler escrever", "tokenName", "API")
	key := oauth2Config(t, base).CacheKey()

	// A chave é a de uma coluna de banco: trocar o formato deixaria órfãos
	// todos os tokens guardados. Estes dois valores só mudam de propósito.
	if want := "ce872fa1e55d16e07d062c246ebc633c0a679d6bae10b2e61041efc2f7d74856"; key != want {
		t.Errorf("chave = %s, quer %s", key, want)
	}
	if got, want := (OAuth2Config{}).CacheKey(), "fa8d04e5e4f0f93a5a6b4e64490e8502e470cce4566e53c48994448dd7e33016"; got != want {
		t.Errorf("chave da configuração vazia = %s, quer %s", got, want)
	}
	if other := oauth2Config(t, base).CacheKey(); other != key {
		t.Error("a mesma configuração tem de dar a mesma chave")
	}

	// O que NÃO muda a chave: segredo do cliente, senha, ordem dos escopos,
	// como o cliente se autentica, endereço de retorno, parâmetros de
	// renovação, cliente HTTP.
	same := oauth2Config(t, withParams(base, "clientSecret", "outro-segredo", "password", "outra", "scope", " escrever   ler ",
		"client_authentication", "body", "redirect_uri", "http://127.0.0.1:1/cb", "refreshRequestParams", `[{"key":"a","value":"b"}]`))
	same.HTTP = http.DefaultClient
	if same.CacheKey() != key {
		t.Error("segredo, senha, ordem do escopo e afins não podem mudar a chave")
	}
	// authorization_code e authorization_code_with_pkce pedem o mesmo token.
	if a, b := oauth2Config(t, withParams(base, "grant_type", "authorization_code")), oauth2Config(t, withParams(base, "grant_type", "authorization_code_with_pkce")); a.CacheKey() != b.CacheKey() {
		t.Error("com ou sem PKCE o token é o mesmo")
	}

	// O que muda: tudo que identifica o token.
	seen := map[string]string{key: "base"}
	for name, p := range map[string]Params{
		"fluxo":             withParams(base, "grant_type", "password_credentials"),
		"usuário":           withParams(base, "grant_type", "password_credentials", "username", "ana"),
		"URL de token":      withParams(base, "accessTokenUrl", "https://server.example.com/token2"),
		"URL de auth":       withParams(base, "authUrl", "https://server.example.com/authorize2"),
		"cliente":           withParams(base, "clientId", "outro"),
		"escopo":            withParams(base, "scope", "ler"),
		"rótulo":            withParams(base, "tokenName", "Admin"),
		"audiência":         withParams(base, "audience", "https://api.example.com"),
		"parâmetro avulso":  withParams(base, "tokenRequestParams", `[{"key":"tenant","value":"acme"}]`),
		"valor do avulso":   withParams(base, "tokenRequestParams", `[{"key":"tenant","value":"outro"}]`),
		"destino do avulso": withParams(base, "tokenRequestParams", `[{"key":"tenant","value":"acme","send_as":"request_url"}]`),
		// Os campos têm o tamanho na frente: deslocar texto de um para outro
		// não pode dar a mesma chave.
		"fronteira entre campos": withParams(base, "clientId", "s6BhdRkqt3\nscope=12:ler escrever", "scope", ""),
	} {
		k := oauth2Config(t, p).CacheKey()
		if other, dup := seen[k]; dup {
			t.Errorf("%s deu a mesma chave que %s", name, other)
		}
		seen[k] = name
	}

	// A chave não pode servir para adivinhar segredo: nem o segredo do cliente
	// nem a senha entram na conta, e nada da configuração aparece nela.
	for _, part := range []string{"gX1fBat3bV", "s6BhdRkqt3", "server.example.com"} {
		if strings.Contains(key, part) {
			t.Errorf("a chave expõe %q", part)
		}
	}
}

// oauthServer é um servidor de autorização de mentira, estrito o bastante
// para pegar pedido malformado.
type oauthServer struct {
	clientID     string
	clientSecret string
	// rotation troca o refresh token a cada renovação e invalida o anterior.
	rotation bool
	// expiresIn é o expires_in das respostas; zero omite o campo.
	expiresIn int

	mu         sync.Mutex
	challenges map[string]string // code → code_challenge
	redirects  map[string]string // code → redirect_uri
	scopes     map[string]string // code → scope pedido na autorização
	requests   []string          // grant_type de cada pedido aceito no /token
	refresh    string            // refresh token que vale agora
	issued     int
	deny       string // quando preenchido, todo pedido ao /token falha com este erro
	delay      time.Duration
}

func newOAuthServer(id, secret string) *oauthServer {
	return &oauthServer{clientID: id, clientSecret: secret, expiresIn: 3600,
		challenges: map[string]string{}, redirects: map[string]string{}, scopes: map[string]string{}, refresh: "refresh-0"}
}

func (s *oauthServer) count(grant string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, g := range s.requests {
		if g == grant {
			n++
		}
	}
	return n
}

func (s *oauthServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/token" && s.delay > 0 {
		time.Sleep(s.delay) // fora da trava: é o que deixa os pedidos se cruzarem
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.URL.Path {
	case "/authorize":
		q := r.URL.Query()
		dest, _ := url.Parse(q.Get("redirect_uri"))
		back := dest.Query()
		back.Set("state", q.Get("state"))
		if s.deny != "" {
			back.Set("error", s.deny)
			back.Set("error_description", "<script>alert(1)</script>")
		} else {
			if q.Get("response_type") != "code" || q.Get("client_id") != s.clientID || q.Get("code_challenge_method") != "S256" {
				http.Error(w, "pedido de autorização inválido", http.StatusBadRequest)
				return
			}
			code := "code-" + q.Get("state")
			s.challenges[code], s.redirects[code], s.scopes[code] = q.Get("code_challenge"), q.Get("redirect_uri"), q.Get("scope")
			back.Set("code", code)
		}
		dest.RawQuery = back.Encode()
		http.Redirect(w, r, dest.String(), http.StatusFound)

	case "/token":
		fail := func(code string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": code})
		}
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			fail("invalid_request")
			return
		}
		r.ParseForm()
		id, secret, basic := r.BasicAuth()
		if basic {
			id, _ = url.QueryUnescape(id)
			secret, _ = url.QueryUnescape(secret)
		} else {
			id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
		}
		if id != s.clientID || secret != s.clientSecret {
			fail("invalid_client")
			return
		}
		if s.deny != "" {
			fail(s.deny)
			return
		}
		grant, scope := r.PostForm.Get("grant_type"), r.PostForm.Get("scope")
		switch grant {
		case "authorization_code":
			code := r.PostForm.Get("code")
			challenge, _ := pkceChallenge(r.PostForm.Get("code_verifier"), "S256")
			if s.challenges[code] == "" || challenge != s.challenges[code] || r.PostForm.Get("redirect_uri") != s.redirects[code] {
				fail("invalid_grant")
				return
			}
			delete(s.challenges, code) // code é de uso único
			scope = s.scopes[code]     // o escopo foi pedido na autorização, não na troca
		case "refresh_token":
			if r.PostForm.Get("refresh_token") != s.refresh {
				fail("invalid_grant")
				return
			}
		case "password":
			if r.PostForm.Get("username") != "ana" || r.PostForm.Get("password") != "s3nha" {
				fail("invalid_grant")
				return
			}
		case "client_credentials":
		default:
			fail("unsupported_grant_type")
			return
		}
		s.requests = append(s.requests, grant)
		s.issued++
		reply := map[string]any{"access_token": fmt.Sprintf("acesso-%d", s.issued), "token_type": "Bearer", "scope": scope}
		if s.expiresIn > 0 {
			reply["expires_in"] = s.expiresIn
		}
		switch {
		case grant == "client_credentials":
			// RFC 6749 §4.4.3: sem refresh token neste fluxo.
		case grant == "refresh_token" && !s.rotation:
			// Sem rotação o servidor não repete o refresh token.
		default:
			if s.rotation || grant != "refresh_token" {
				s.refresh = fmt.Sprintf("refresh-%d", s.issued)
			}
			reply["refresh_token"] = s.refresh
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(reply)
	}
}

// fakeClock é um relógio que o teste adianta.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// TestOAuth2FullFlow: authorization_code com PKCE S256 de ponta a ponta
// contra o servidor de mentira, com o cliente autenticado por Basic e pelo
// corpo — e com identificador e segredo cheios de caracteres especiais. O
// "navegador" é um http.Client que não segue o redirecionamento: a URL de
// retorno é lida do Location, como faria quem a colasse.
func TestOAuth2FullFlow(t *testing.T) {
	for _, mode := range []string{"header", "body"} {
		t.Run("cliente autenticado por "+mode, func(t *testing.T) {
			as := newOAuthServer("cliente &1", "s3gr:edo/é")
			srv := httptest.NewServer(as)
			defer srv.Close()
			const redirectURI = "http://127.0.0.1:7378/oauth2/callback"
			cfg := oauth2Config(t, Params{"grant_type": "authorization_code_with_pkce",
				"authUrl": srv.URL + "/authorize", "accessTokenUrl": srv.URL + "/token",
				"clientId": as.clientID, "clientSecret": as.clientSecret, "scope": "ler escrever",
				"client_authentication": mode})
			clk := &fakeClock{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
			tm := NewTokenManager(NewMemoryTokenStore(), Options{Now: clk.now})
			ctx := context.Background()

			// Sem token guardado, só uma pessoa resolve.
			if _, err := tm.Token(ctx, cfg); !errors.Is(err, ErrInteractionRequired) {
				t.Fatalf("erro = %v, quer ErrInteractionRequired", err)
			}

			state := NewState()
			authURL, verifier, err := cfg.AuthCodeURL(state, redirectURI)
			if err != nil {
				t.Fatal(err)
			}
			browser := &http.Client{Transport: testTransport(t), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			resp, err := browser.Get(authURL)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			back, err := ParseRedirect(resp.Header.Get("Location"), clk.now())
			if err != nil || back.State != state || back.Code == "" || back.Token != nil {
				t.Fatalf("retorno: %+v, %v", back, err)
			}

			// redirect_uri diferente do da autorização: o servidor recusa.
			if _, err := tm.Exchange(ctx, cfg, back.Code, verifier, "http://127.0.0.1:1/outro"); err == nil {
				t.Fatal("redirect_uri trocado deveria ser recusado")
			}
			tok, err := tm.Exchange(ctx, cfg, back.Code, verifier, redirectURI)
			if err != nil {
				t.Fatal(err)
			}
			if tok.AccessToken.Reveal() != "acesso-1" || tok.RefreshToken.Reveal() != "refresh-1" || tok.Scope != "ler escrever" ||
				!tok.ExpiresAt.Equal(clk.now().Add(time.Hour)) {
				t.Errorf("token inesperado: tipo %q, escopo %q, vence %v", tok.TokenType, tok.Scope, tok.ExpiresAt)
			}

			// O code é de uso único: repetir a troca falha com invalid_grant.
			var oe *OAuth2Error
			if _, err := tm.Exchange(ctx, cfg, back.Code, verifier, redirectURI); !errors.As(err, &oe) || oe.Code != "invalid_grant" || oe.Status != 400 {
				t.Errorf("reuso do code: %v", err)
			}

			// O token trocado ficou guardado: agora Token o entrega sem rede.
			before := len(as.requests)
			stored, err := tm.Token(ctx, cfg)
			if err != nil || stored.AccessToken.Reveal() != "acesso-1" || len(as.requests) != before {
				t.Errorf("token guardado: %v (%d pedidos a mais)", err, len(as.requests)-before)
			}

			// A 60 s do vencimento ele é renovado, e o refresh token antigo
			// continua valendo porque o servidor não mandou outro.
			clk.advance(time.Hour - 59*time.Second)
			next, err := tm.Token(ctx, cfg)
			if err != nil || next.AccessToken.Reveal() != "acesso-2" || next.RefreshToken.Reveal() != "refresh-1" || next.Scope != "ler escrever" {
				t.Errorf("renovação: %v", err)
			}
			if as.count("refresh_token") != 1 {
				t.Errorf("%d renovações, quer 1", as.count("refresh_token"))
			}
		})
	}
}

func TestParseRedirect(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	// RFC 6749 §4.1.2: o retorno de sucesso.
	r, err := ParseRedirect("https://client.example.com/cb?code=SplxlOBeZQQYbYS6WxSbIA&state=xyz", now)
	if err != nil || r.Code != "SplxlOBeZQQYbYS6WxSbIA" || r.State != "xyz" || r.Token != nil {
		t.Errorf("§4.1.2: %+v, %v", r, err)
	}

	// §4.1.2.1: o retorno de erro. error_description é texto de quem
	// redirecionou: entra cortado, e o state volta junto para ser conferido.
	r, err = ParseRedirect("https://client.example.com/cb?error=access_denied&state=xyz&error_description="+
		url.QueryEscape("<script>alert(1)</script>\n"+strings.Repeat("x", 2000)), now)
	var oe *OAuth2Error
	if !errors.As(err, &oe) || oe.Code != "access_denied" || oe.Status != 0 || r.State != "xyz" {
		t.Fatalf("§4.1.2.1: %+v, %v", r, err)
	}
	if len(oe.Description) > 400 || strings.Contains(oe.Description, "\n") || !strings.HasPrefix(err.Error(), "servidor de autorização recusou o pedido (access_denied): ") {
		t.Errorf("descrição não foi contida: %d bytes", len(oe.Description))
	}

	// §4.2.2: no fluxo implícito o token vem no fragmento.
	r, err = ParseRedirect("http://example.com/cb#access_token=2YotnFZFEjr1zCsicMWpAA&state=xyz&token_type=example&expires_in=3600", now)
	if err != nil || r.Token == nil || r.Token.AccessToken.Reveal() != "2YotnFZFEjr1zCsicMWpAA" || r.Token.TokenType != "example" ||
		!r.Token.ExpiresAt.Equal(now.Add(time.Hour)) || r.State != "xyz" || r.Code != "" {
		t.Errorf("§4.2.2: %+v, %v", r, err)
	}

	for name, bad := range map[string]string{
		"sem code nem token": "https://client.example.com/cb?state=xyz",
		"vazia":              "",
		"ilegível":           "http://[::1",
		"grande demais":      "https://client.example.com/cb?code=" + strings.Repeat("a", 20000),
	} {
		if _, err := ParseRedirect(bad, now); err == nil {
			t.Errorf("%s: deveria falhar", name)
		}
	}
}

func TestOAuth2Attach(t *testing.T) {
	cases := []struct {
		name       string
		p          Params
		wantHeader string
		wantQuery  string
	}{
		{"padrão: header com Bearer", Params{"accessToken": "tok"}, "Bearer tok", "x=1"},
		{"prefixo aparado", Params{"accessToken": "tok", "headerPrefix": "  Token  "}, "Token tok", "x=1"},
		{"prefixo vazio: token puro", Params{"accessToken": "tok", "headerPrefix": ""}, "tok", "x=1"},
		{"só espaços: token puro", Params{"accessToken": "tok", "headerPrefix": "  "}, "tok", "x=1"},
		{"na query", Params{"accessToken": "t/k+=", "addTokenTo": "queryParams", "headerPrefix": "Bearer"}, "", "x=1&access_token=t%2Fk%2B%3D"},
		{"sem token: nada muda", Params{"addTokenTo": "queryParams"}, "Basic manual", "access_token=manual&x=1"},
		{"qualquer tokenType que não seja mac vale como bearer", Params{"accessToken": "tok", "tokenType": "example"}, "Bearer tok", "x=1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", "https://api.example.com/r?access_token=manual&x=1", nil)
			req.Header.Set("Authorization", "Basic manual")
			if err := newScheme(t, KindOAuth2, c.p, Options{}).Sign(req); err != nil {
				t.Fatal(err)
			}
			if got := req.Header.Get("Authorization"); got != c.wantHeader {
				t.Errorf("Authorization = %q, quer %q", got, c.wantHeader)
			}
			if req.URL.RawQuery != c.wantQuery {
				t.Errorf("query = %q, quer %q", req.URL.RawQuery, c.wantQuery)
			}
		})
	}
	for name, p := range map[string]Params{
		"token MAC":            {"accessToken": "tok", "tokenType": "MAC"},
		"destino desconhecido": {"accessToken": "tok", "addTokenTo": "cookie"},
		"token com quebra":     {"accessToken": "tok\n"},
	} {
		if _, err := New(KindOAuth2, p, Options{}); err == nil {
			t.Errorf("%s: deveria ser recusado", name)
		}
	}

	// WithToken põe o token obtido onde o esquema o lê, sem tocar no original.
	saved := Params{"accessToken": "velho", "headerPrefix": "Token"}
	with := saved.WithToken(Token{AccessToken: NewSecret("novo"), TokenType: "Bearer"})
	req, _ := http.NewRequest("GET", "https://api.example.com/", nil)
	if err := newScheme(t, KindOAuth2, with, Options{}).Sign(req); err != nil {
		t.Fatal(err)
	}
	if req.Header.Get("Authorization") != "Token novo" || saved["accessToken"] != "velho" || saved["tokenType"] != "" {
		t.Errorf("WithToken: %q, original %v", req.Header.Get("Authorization"), saved)
	}
	if (Params)(nil).WithToken(Token{AccessToken: NewSecret("t")})["accessToken"] != "t" {
		t.Error("WithToken sobre nil")
	}
}

func TestTokenManagerNonInteractiveFlows(t *testing.T) {
	as := newOAuthServer("cli", "seg")
	srv := httptest.NewServer(as)
	defer srv.Close()
	clk := &fakeClock{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	store := NewMemoryTokenStore()
	tm := NewTokenManager(store, Options{Now: clk.now})
	ctx := context.Background()
	base := Params{"accessTokenUrl": srv.URL + "/token", "clientId": "cli", "clientSecret": "seg", "scope": "ler"}

	t.Run("client_credentials: busca, guarda, e busca de novo ao vencer", func(t *testing.T) {
		cfg := oauth2Config(t, withParams(base, "grant_type", "client_credentials"))
		tok, err := tm.Token(ctx, cfg)
		if err != nil || tok.AccessToken.Reveal() != "acesso-1" || !tok.RefreshToken.IsZero() || tok.Scope != "ler" {
			t.Fatalf("primeiro token: %v", err)
		}
		for range 3 {
			if tok, err = tm.Token(ctx, cfg); err != nil || tok.AccessToken.Reveal() != "acesso-1" {
				t.Fatalf("token guardado: %v", err)
			}
		}
		// A 61 s do fim ainda vale; a 60 s já não.
		clk.advance(time.Hour - 61*time.Second)
		if tok, _ = tm.Token(ctx, cfg); tok.AccessToken.Reveal() != "acesso-1" {
			t.Error("a 61 s do vencimento o token ainda serve")
		}
		clk.advance(time.Second)
		if tok, err = tm.Token(ctx, cfg); err != nil || tok.AccessToken.Reveal() != "acesso-2" {
			t.Errorf("a 60 s do vencimento deveria buscar outro: %v", err)
		}
		if n := as.count("client_credentials"); n != 2 {
			t.Errorf("%d pedidos, quer 2", n)
		}

		// Stored mostra o que há; Forget apaga; Refresh força.
		if g, ok, _ := tm.Stored(ctx, cfg); !ok || g.AccessToken.Reveal() != "acesso-2" {
			t.Error("Stored deveria devolver o token guardado")
		}
		if tok, err = tm.Refresh(ctx, cfg); err != nil || tok.AccessToken.Reveal() != "acesso-3" {
			t.Errorf("Refresh: %v", err)
		}
		if err := tm.Forget(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		if _, ok, _ := tm.Stored(ctx, cfg); ok {
			t.Error("Forget não apagou")
		}
	})

	t.Run("password_credentials: usuário e senha no corpo, renovação pelo refresh token", func(t *testing.T) {
		cfg := oauth2Config(t, withParams(base, "grant_type", "password_credentials", "username", "ana", "password", "s3nha"))
		tok, err := tm.Token(ctx, cfg)
		if err != nil || tok.RefreshToken.IsZero() {
			t.Fatalf("token: %v", err)
		}
		before := as.count("password")
		clk.advance(2 * time.Hour)
		if _, err := tm.Token(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		if as.count("password") != before || as.count("refresh_token") == 0 {
			t.Error("vencido e com refresh token, deveria renovar em vez de mandar a senha de novo")
		}

		// O refresh token morreu no servidor: o guardado é apagado e, como o
		// fluxo não depende de ninguém, pede-se um token novo.
		as.mu.Lock()
		as.refresh = "trocado-por-fora"
		as.mu.Unlock()
		clk.advance(2 * time.Hour)
		if _, err := tm.Token(ctx, cfg); err != nil {
			t.Fatalf("depois de invalid_grant: %v", err)
		}
		if as.count("password") != before+1 {
			t.Errorf("%d pedidos de senha, quer %d", as.count("password"), before+1)
		}

		// Senha errada: o erro é o do servidor, sem a senha.
		wrong := oauth2Config(t, withParams(base, "grant_type", "password_credentials", "username", "ana", "password", "SENHA-ERRADA", "tokenName", "x"))
		_, err = tm.Token(ctx, wrong)
		var oe *OAuth2Error
		if !errors.As(err, &oe) || oe.Code != "invalid_grant" || strings.Contains(err.Error(), "SENHA-ERRADA") {
			t.Errorf("senha errada: %v", err)
		}
	})

	t.Run("o que falta é dito pelo campo", func(t *testing.T) {
		for name, tc := range map[string]struct {
			p     Params
			field string
		}{
			"sem URL de token": {Params{"grant_type": "client_credentials", "clientId": "c"}, "accessTokenUrl"},
			"sem cliente":      {Params{"grant_type": "client_credentials", "accessTokenUrl": srv.URL + "/token"}, "clientId"},
			"sem usuário":      {Params{"grant_type": "password_credentials", "accessTokenUrl": srv.URL + "/token"}, "username"},
		} {
			_, err := tm.Token(ctx, oauth2Config(t, tc.p))
			var ce *ConfigError
			if !errors.As(err, &ce) || !errors.Is(err, ErrIncomplete) || ce.Fields[0].Field != tc.field {
				t.Errorf("%s: %v", name, err)
			}
		}
	})

	t.Run("bloco guardado que não se lê vale como ausente", func(t *testing.T) {
		cfg := oauth2Config(t, withParams(base, "grant_type", "client_credentials", "tokenName", "estragado"))
		store.Put(ctx, cfg.CacheKey(), []byte(`{"v":99,"access_token":"de-outra-versao"}`))
		if _, ok, err := tm.Stored(ctx, cfg); ok || err != nil {
			t.Errorf("Stored: ok=%v, %v", ok, err)
		}
		if tok, err := tm.Token(ctx, cfg); err != nil || tok.AccessToken.Reveal() == "de-outra-versao" {
			t.Errorf("deveria buscar um token novo: %v", err)
		}
	})
}

// TestTokenManagerSingleRefresh: com rotação de refresh token, duas
// renovações simultâneas invalidam uma à outra — a segunda apresentaria um
// refresh token que a primeira já gastou. O runner de coleção e abas
// simultâneas fazem isso acontecer; aqui são trinta goroutines.
func TestTokenManagerSingleRefresh(t *testing.T) {
	as := newOAuthServer("cli", "seg")
	as.rotation, as.delay = true, 20*time.Millisecond
	srv := httptest.NewServer(as)
	defer srv.Close()
	clk := &fakeClock{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	tm := NewTokenManager(NewMemoryTokenStore(), Options{Now: clk.now})
	cfg := oauth2Config(t, Params{"grant_type": "password_credentials", "accessTokenUrl": srv.URL + "/token",
		"clientId": "cli", "clientSecret": "seg", "username": "ana", "password": "s3nha"})
	ctx := context.Background()
	if _, err := tm.Token(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	clk.advance(2 * time.Hour)

	var failures atomic.Int32
	tokens := make([]string, 30)
	var wg sync.WaitGroup
	for i := range tokens {
		wg.Go(func() {
			tok, err := tm.Token(ctx, cfg)
			if err != nil {
				failures.Add(1)
				return
			}
			tokens[i] = tok.AccessToken.Reveal()
		})
	}
	wg.Wait()
	if failures.Load() != 0 || as.count("refresh_token") != 1 || as.count("password") != 1 {
		t.Fatalf("%d falhas, %d renovações e %d pedidos de senha; quer 0, 1 e 1",
			failures.Load(), as.count("refresh_token"), as.count("password"))
	}
	for _, tok := range tokens {
		if tok != "acesso-2" {
			t.Fatalf("todas as goroutines deveriam receber o token da única renovação; uma recebeu %q", tok)
		}
	}
	// O refresh token novo substituiu o guardado.
	if g, _, _ := tm.Stored(ctx, cfg); g.RefreshToken.Reveal() != "refresh-2" {
		t.Error("com rotação, o refresh token guardado tem de ser o novo")
	}

	// Quem espera a vez desiste quando o contexto acaba.
	clk.advance(2 * time.Hour)
	as.delay = 300 * time.Millisecond
	first := make(chan error, 1)
	go func() { _, err := tm.Token(ctx, cfg); first <- err }()
	time.Sleep(50 * time.Millisecond)
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := tm.Token(short, cfg); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("erro = %v, quer o do contexto", err)
	}
	if err := <-first; err != nil {
		t.Errorf("a renovação em curso não pode ser afetada: %v", err)
	}
}

func TestTokenManagerRefreshRejected(t *testing.T) {
	as := newOAuthServer("cli", "seg")
	srv := httptest.NewServer(as)
	defer srv.Close()
	clk := &fakeClock{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	tm := NewTokenManager(nil, Options{Now: clk.now}) // nil usa um store em memória
	ctx := context.Background()
	cfg := oauth2Config(t, Params{"authUrl": srv.URL + "/authorize", "accessTokenUrl": srv.URL + "/token",
		"refreshTokenUrl": srv.URL + "/token", "clientId": "cli", "clientSecret": "seg"})

	// Um token do fluxo com navegador, guardado por fora.
	storeTok := func(refresh string, ttl time.Duration) {
		t.Helper()
		tok := Token{AccessToken: NewSecret("acesso-velho"), RefreshToken: NewSecret(refresh), IDToken: NewSecret("id-velho"),
			TokenType: "Bearer", Scope: "ler", ObtainedAt: clk.now()}
		if ttl > 0 {
			tok.ExpiresAt = clk.now().Add(ttl)
		}
		if err := tm.Save(ctx, cfg, tok); err != nil {
			t.Fatal(err)
		}
	}

	// Sem validade informada, o token nunca é dado como vencido.
	storeTok("refresh-0", 0)
	clk.advance(1000 * time.Hour)
	if tok, err := tm.Token(ctx, cfg); err != nil || tok.AccessToken.Reveal() != "acesso-velho" {
		t.Errorf("token sem validade: %v", err)
	}

	// Falha que não é invalid_grant (o servidor fora do ar, por exemplo): o
	// erro sobe e o que está guardado fica, para a próxima tentativa.
	storeTok("refresh-0", time.Minute)
	clk.advance(time.Hour)
	as.deny = "temporarily_unavailable"
	if _, err := tm.Token(ctx, cfg); err == nil || errors.Is(err, ErrInteractionRequired) {
		t.Errorf("erro = %v", err)
	}
	if _, ok, _ := tm.Stored(ctx, cfg); !ok {
		t.Error("uma falha passageira não pode apagar o token guardado")
	}
	as.deny = ""

	// Renovação que dá certo conserva id_token e escopo, que o servidor só
	// repete quando mudam.
	tok, err := tm.Token(ctx, cfg)
	if err != nil || tok.AccessToken.Reveal() != "acesso-1" || tok.IDToken.Reveal() != "id-velho" || tok.RefreshToken.Reveal() != "refresh-0" {
		t.Errorf("renovação: %v", err)
	}

	// invalid_grant: o refresh token morreu. O guardado é apagado e, num
	// fluxo com navegador, só resta pedir autorização de novo.
	storeTok("refresh-que-nao-existe", time.Minute)
	clk.advance(time.Hour)
	_, err = tm.Token(ctx, cfg)
	var oe *OAuth2Error
	if !errors.Is(err, ErrInteractionRequired) || !errors.As(err, &oe) || oe.Code != "invalid_grant" {
		t.Errorf("erro = %v, quer ErrInteractionRequired com o invalid_grant", err)
	}
	if _, ok, _ := tm.Stored(ctx, cfg); ok {
		t.Error("depois de invalid_grant o token guardado tem de sumir")
	}

	// Vencido e sem refresh token: idem, sem apagar nada.
	storeTok("", time.Minute)
	clk.advance(time.Hour)
	if _, err := tm.Token(ctx, cfg); !errors.Is(err, ErrInteractionRequired) {
		t.Errorf("erro = %v, quer ErrInteractionRequired", err)
	}
	if err := tm.Save(ctx, cfg, Token{}); err == nil {
		t.Error("guardar token vazio deveria falhar")
	}
}

// TestTokenManagerNetworkErrorOmitsURL: o erro do http.Client traz a URL
// inteira, query incluída — e a URL de token pode levar parâmetro sensível.
func TestTokenManagerNetworkErrorOmitsURL(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	target := closed.URL + "/token?api_key=SEGREDO-NA-QUERY"
	closed.Close() // a porta não responde mais
	cfg := oauth2Config(t, Params{"grant_type": "client_credentials", "accessTokenUrl": target, "clientId": "c", "clientSecret": "SEGREDO-DO-CLIENTE"})
	_, err := NewTokenManager(nil, Options{}).Token(context.Background(), cfg)
	if err == nil {
		t.Fatal("a porta fechada respondeu?")
	}
	if strings.Contains(err.Error(), "SEGREDO") || strings.Contains(err.Error(), "/token") {
		t.Errorf("o erro de rede levou a URL ou o segredo: %d bytes", len(err.Error()))
	}

	// O cliente padrão não segue redirecionamento: o 307 reenviaria o segredo
	// do cliente para onde o servidor mandasse.
	var otherReceived atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { otherReceived.Store(true) }))
	defer other.Close()
	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/token", http.StatusTemporaryRedirect)
	}))
	defer redirectSrv.Close()
	cfg = oauth2Config(t, Params{"grant_type": "client_credentials", "accessTokenUrl": redirectSrv.URL + "/token", "clientId": "c", "clientSecret": "s"})
	_, err = NewTokenManager(nil, Options{}).Token(context.Background(), cfg)
	var oe *OAuth2Error
	if !errors.As(err, &oe) || oe.Status != http.StatusTemporaryRedirect || otherReceived.Load() {
		t.Errorf("erro = %v; o destino do redirecionamento recebeu o pedido = %v", err, otherReceived.Load())
	}

	// OAuth2Config.HTTP troca o cliente de uma configuração.
	var used atomic.Bool
	cfg.HTTP = doerFunc(func(r *http.Request) (*http.Response, error) {
		used.Store(true)
		return nil, errors.New("cliente do teste")
	})
	if _, err := NewTokenManager(nil, Options{}).Token(context.Background(), cfg); err == nil || !used.Load() {
		t.Errorf("o cliente da configuração não foi usado: %v", err)
	}
}

// doerFunc faz de uma função um Doer.
type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestMemoryTokenStore(t *testing.T) {
	s := NewMemoryTokenStore()
	ctx := context.Background()
	if _, ok, err := s.Get(ctx, "k"); ok || err != nil {
		t.Errorf("vazio: ok=%v, %v", ok, err)
	}
	blob := []byte("abc")
	s.Put(ctx, "k", blob)
	blob[0] = 'X' // o store guarda uma cópia
	got, ok, _ := s.Get(ctx, "k")
	if !ok || string(got) != "abc" {
		t.Errorf("Get = %q, %v", got, ok)
	}
	got[0] = 'Y' // e devolve outra
	if again, _, _ := s.Get(ctx, "k"); string(again) != "abc" {
		t.Errorf("o chamador alterou o que estava guardado: %q", again)
	}
	s.Delete(ctx, "k")
	s.Delete(ctx, "não existe")
	if _, ok, _ := s.Get(ctx, "k"); ok {
		t.Error("Delete não apagou")
	}
	var _ TokenStore = s
}

// Cached lê o token guardado sem rede nem renovação, e só o devolve enquanto
// ele vale: é o que a prévia (código gerado, WebSocket) pode usar.
func TestTokenManagerCachedSkipsNetwork(t *testing.T) {
	clk := &fakeClock{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	tm := NewTokenManager(NewMemoryTokenStore(), Options{Now: clk.now})
	ctx := context.Background()
	cfg := oauth2Config(t, Params{"grant_type": "client_credentials", "accessTokenUrl": srv.URL + "/token", "clientId": "cli"})

	if _, ok, err := tm.Cached(ctx, cfg); ok || err != nil {
		t.Fatalf("sem token guardado: ok %v, erro %v", ok, err)
	}
	expiresAt := clk.now().Add(time.Minute)
	if err := tm.Save(ctx, cfg, Token{AccessToken: NewSecret("guardado"), RefreshToken: NewSecret("r"), ExpiresAt: expiresAt}); err != nil {
		t.Fatal(err)
	}
	if tok, ok, err := tm.Cached(ctx, cfg); !ok || err != nil || tok.AccessToken.Reveal() != "guardado" {
		t.Fatalf("token válido: ok %v, erro %v", ok, err)
	}
	// Vencido, não serve — e nem por isso Cached tenta renovar.
	clk.advance(2 * time.Minute)
	if _, ok, err := tm.Cached(ctx, cfg); ok || err != nil {
		t.Errorf("token vencido: ok %v, erro %v", ok, err)
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("Cached fez %d pedido(s) ao servidor de autorização", n)
	}
}
