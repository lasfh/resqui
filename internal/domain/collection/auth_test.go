package collection

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestAuthParamUsesLegacyFields(t *testing.T) {
	cases := []struct {
		key   string
		field func(*Auth) *string
	}{
		{"token", func(a *Auth) *string { return &a.Token }},
		{"username", func(a *Auth) *string { return &a.Username }},
		{"password", func(a *Auth) *string { return &a.Password }},
		{"key", func(a *Auth) *string { return &a.Key }},
		{"value", func(a *Auth) *string { return &a.APIValue }},
		{"in", func(a *Auth) *string { return &a.In }},
	}
	if len(cases) != len(legacyKeys) {
		t.Fatalf("a tabela cobre %d chaves e o modelo tem %d", len(cases), len(legacyKeys))
	}
	for _, c := range cases {
		t.Run(c.key, func(t *testing.T) {
			if !slices.Contains(legacyKeys[:], c.key) {
				t.Errorf("%q devia estar entre as chaves antigas", c.key)
			}

			// Leitura: o que está no campo responde pelo nome do parâmetro.
			var read Auth
			*c.field(&read) = "do campo"
			if got := read.Param(c.key); got != "do campo" {
				t.Errorf("Param(%q) = %q, devia ler o campo", c.key, got)
			}

			// Gravação: vai para o campo — e só para ele —, sem criar Params.
			var written, want Auth
			written.SetParam(c.key, "gravado")
			*c.field(&want) = "gravado"
			if !reflect.DeepEqual(written, want) {
				t.Errorf("SetParam(%q) devia gravar só no campo: %+v", c.key, written)
			}

			// Valor vazio limpa o campo, e o Auth volta a ser o que era.
			written.SetParam(c.key, "")
			if !reflect.DeepEqual(written, Auth{}) {
				t.Errorf("SetParam(%q, \"\") devia limpar o campo: %+v", c.key, written)
			}
		})
	}

	if !slices.IsSorted(legacyKeys[:]) {
		t.Errorf("legacyKeys devia estar em ordem alfabética: %v", legacyKeys)
	}
}

func TestAuthParamOnlySixUseLegacyFields(t *testing.T) {
	for _, key := range []string{"", "realm", "accessToken", "apiValue", "Token", "USERNAME", "tokenSecret", "type"} {
		var a Auth
		if a.legacyField(key) != nil {
			t.Errorf("%q não devia atender por um campo antigo", key)
		}
	}
}

func TestAuthParamStoresRestInParams(t *testing.T) {
	var a Auth
	a.SetParam("realm", "api@exemplo.com")
	a.SetParam("algorithm", "SHA-256")
	want := map[string]string{"realm": "api@exemplo.com", "algorithm": "SHA-256"}
	if !reflect.DeepEqual(a.Params, want) {
		t.Fatalf("Params = %v, queria %v", a.Params, want)
	}
	if got := a.Param("realm"); got != "api@exemplo.com" {
		t.Errorf("Param(realm) = %q", got)
	}
	if got := a.Param("nonce"); got != "" {
		t.Errorf("parâmetro que ninguém gravou devia vir vazio: %q", got)
	}

	// Valor vazio apaga a chave, em vez de deixá-la no JSON sem conteúdo.
	a.SetParam("realm", "")
	if _, exists := a.Params["realm"]; exists {
		t.Errorf("a chave devia ter saído de Params: %v", a.Params)
	}
	// Apagada a última, o Auth fica igual a um que nunca teve parâmetros.
	a.SetParam("algorithm", "")
	if a.Params != nil {
		t.Errorf("sem parâmetros, Params devia voltar a ser nulo: %v", a.Params)
	}

	// Nada disto cria um mapa à toa.
	a.SetParam("nonce", "")
	a.SetParam("", "sem nome")
	if a.Params != nil {
		t.Errorf("apagar o que não existe e gravar sem nome não deviam criar Params: %v", a.Params)
	}
	if got := a.Param(""); got != "" {
		t.Errorf("parâmetro sem nome não existe: %q", got)
	}
}

func TestAuthParamOr(t *testing.T) {
	a := Auth{Type: AuthDigest, Username: "ana", Params: map[string]string{"algorithm": "SHA-256", "qop": ""}}
	cases := []struct {
		name, key, want string
	}{
		{"campo antigo preenchido", "username", "ana"},
		{"campo antigo vazio", "password", "padrão"},
		{"parâmetro preenchido", "algorithm", "SHA-256"},
		{"parâmetro gravado em branco", "qop", "padrão"},
		{"parâmetro ausente", "realm", "padrão"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := a.ParamOr(c.key, "padrão"); got != c.want {
				t.Errorf("ParamOr(%q) = %q, queria %q", c.key, got, c.want)
			}
		})
	}
}

func TestAuthParamKeys(t *testing.T) {
	cases := []struct {
		name string
		auth Auth
		want []string
	}{
		{"sem nada", Auth{Type: AuthNone}, nil},
		{
			"as seis antigas", Auth{Token: "t", Username: "u", Password: "p", Key: "k", APIValue: "v", In: "header"},
			[]string{"in", "key", "password", "token", "username", "value"},
		},
		{
			"campos e Params misturados, em ordem alfabética",
			Auth{Type: AuthDigest, Username: "u", Password: "p", Params: map[string]string{"realm": "r", "algorithm": "MD5"}},
			[]string{"algorithm", "password", "realm", "username"},
		},
		{
			"chave sem valor não entra",
			Auth{Type: AuthHawk, Params: map[string]string{"authId": "id", "nonce": "", "user": ""}},
			[]string{"authId"},
		},
		{
			// Trocar de tipo não apaga o que estava preenchido, e a lista não
			// esconde isso: quem exporta é que escolhe o que é do tipo.
			"não filtra pelo tipo",
			Auth{Type: AuthBasic, Token: "sobrou do bearer", Username: "u"},
			[]string{"token", "username"},
		},
		{
			"cópia perdida de chave antiga e chave sem nome ficam de fora",
			Auth{Type: AuthDigest, Params: map[string]string{"token": "perdida", "": "sem nome", "realm": "r"}},
			[]string{"realm"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.auth.ParamKeys()
			if !slices.Equal(got, c.want) {
				t.Errorf("ParamKeys() = %v, queria %v", got, c.want)
			}
			// A lista e Param têm de concordar: tudo o que é listado tem valor.
			for _, key := range got {
				if c.auth.Param(key) == "" {
					t.Errorf("%q está na lista, mas Param a devolve vazia", key)
				}
			}
		})
	}

	// Sem parâmetro nenhum a lista vem vazia, e não nula: quem a serializa não
	// deve precisar tratar `null`.
	if got := (Auth{}).ParamKeys(); got == nil {
		t.Error("ParamKeys devia devolver lista vazia, e não nula")
	}
}

// Garante que cópia perdida de campo legado em Params não seja lida sem aparecer na UI.
func TestAuthParamIgnoresStrayParamsCopy(t *testing.T) {
	a := Auth{Type: AuthDigest, Params: map[string]string{"username": "fantasma", "realm": "r"}}
	if got := a.Param("username"); got != "" {
		t.Errorf("a cópia perdida não devia ser lida: %q", got)
	}

	// Gravar pelo caminho certo leva o valor para o campo e limpa a sobra.
	a.SetParam("username", "ana")
	if a.Username != "ana" {
		t.Errorf("Username = %q, queria o valor gravado", a.Username)
	}
	if want := map[string]string{"realm": "r"}; !reflect.DeepEqual(a.Params, want) {
		t.Errorf("Params = %v, queria %v", a.Params, want)
	}
}

// Garante copy-on-write em SetParam para resolver variáveis sem mutar o Auth salvo.
func TestAuthSetParamDoesNotMutateCopiedMap(t *testing.T) {
	saved := Auth{Type: AuthOAuth2, Params: map[string]string{"clientId": "{{id}}", "scope": "ler"}}
	resolved := saved

	resolved.SetParam("clientId", "abc")           // variável resolvida
	resolved.SetParam("accessToken", "anexado")    // token buscado na hora
	resolved.SetParam("scope", "")                 // parâmetro apagado
	resolved.SetParam("username", "do formulário") // campo antigo: nunca foi do mapa

	if want := map[string]string{"clientId": "{{id}}", "scope": "ler"}; !reflect.DeepEqual(saved.Params, want) {
		t.Errorf("o Auth salvo foi alterado pela cópia: tem as chaves %v", mapKeys(saved.Params))
	}
	if saved.Username != "" {
		t.Error("o campo do Auth salvo foi alterado pela cópia")
	}
	if want := map[string]string{"clientId": "abc", "accessToken": "anexado"}; !reflect.DeepEqual(resolved.Params, want) {
		t.Errorf("a cópia devia ter as suas mudanças: tem as chaves %v", mapKeys(resolved.Params))
	}

	// Limpar a sobra de uma chave antiga também é mudança, e também não pode
	// vazar para o original.
	withExtra := Auth{Params: map[string]string{"token": "perdida", "realm": "r"}}
	other := withExtra
	other.SetParam("token", "novo")
	if _, exists := withExtra.Params["token"]; !exists {
		t.Error("limpar a sobra na cópia alterou o mapa do original")
	}
}

// mapKeys evita vazar valores de token em mensagens de falha.
func mapKeys(m map[string]string) []string {
	return slices.Sorted(maps.Keys(m))
}

func TestAuthSetParamRespectsLimit(t *testing.T) {
	var a Auth
	for i := range MaxAuthParams + 50 {
		a.SetParam(fmt.Sprintf("p%04d", i), "v")
	}
	if len(a.Params) != MaxAuthParams {
		t.Fatalf("Params ficou com %d chaves, o teto é %d", len(a.Params), MaxAuthParams)
	}
	if a.Param("p0000") == "" || a.Param(fmt.Sprintf("p%04d", MaxAuthParams)) != "" {
		t.Error("deviam ficar as primeiras chaves, e não as que chegaram depois do teto")
	}

	// O que já está lá continua podendo mudar e sair; e, saindo uma, cabe outra.
	a.SetParam("p0000", "outro")
	if got := a.Param("p0000"); got != "outro" {
		t.Errorf("no teto, uma chave existente devia aceitar valor novo: %q", got)
	}
	a.SetParam("p0001", "")
	a.SetParam("nova", "v")
	if a.Param("nova") != "v" || len(a.Params) != MaxAuthParams {
		t.Errorf("aberta uma vaga, a chave nova devia entrar: %d chaves", len(a.Params))
	}

	// Os seis campos antigos não ocupam vaga nenhuma.
	a.SetParam("token", "t")
	if a.Token != "t" {
		t.Error("o teto de Params não devia barrar um campo antigo")
	}
}

func TestAuthParamSecret(t *testing.T) {
	cases := []struct {
		name string
		keys []string
		want bool
	}{
		{
			"a lista do contrato, como está escrita nele",
			[]string{
				"password", "token", "tokenSecret", "consumerSecret", "clientSecret", "accessToken",
				"refreshToken", "idToken", "secretKey", "sessionToken", "authKey", "secret", "privateKey",
				"value", "code_verifier", "clientToken", "passphrase",
			},
			true,
		},
		{
			"qualquer nome com um dos quatro trechos, em qualquer caixa",
			[]string{"isSecretBase64Encoded", "userPassword", "PASSWORD_HASH", "keyPassphrase", "rsaPrivateKeyPem", "MySecretThing"},
			true,
		},
		{
			"o mesmo nome escrito por outra ferramenta",
			[]string{
				"access_token", "Access-Token", "ACCESSTOKEN", "refresh_token", "id_token", "session_token",
				"private_key", "private-key", "codeVerifier", "client secret", "Token", "VALUE", "auth.key",
			},
			true,
		},
		{
			"o nome do campo da api key no JSON",
			[]string{"apiValue"},
			true,
		},
		{
			// Esconder tudo seria tão inútil quanto não esconder nada: é por
			// estes que a pessoa confere, na tela, o que configurou.
			"o vocabulário do Postman que não é credencial",
			[]string{
				"", "username", "key", "in",
				"realm", "nonce", "algorithm", "qop", "nonceCount", "clientNonce", "opaque", "disableRetryRequest",
				"accessKey", "region", "service", "addAuthDataToQuery",
				"authId", "user", "extraData", "app", "delegation", "timestamp", "includePayloadHash",
				"domain", "workstation",
				"consumerKey", "signatureMethod", "version", "callback", "verifier", "addParamsToHeader",
				"addEmptyParamsToSign", "includeBodyHash", "disableHeaderEncoding",
				"addTokenTo", "headerPrefix", "tokenType", "tokenName", "grant_type", "authUrl", "accessTokenUrl",
				"refreshTokenUrl", "clientId", "scope", "state", "redirect_uri", "challengeAlgorithm",
				"client_authentication", "useBrowser", "tokenRequestParams", "authRequestParams",
				"payload", "queryParamKey", "header", "baseURL", "headersToSign",
				"alg", "kid", "iss", "aud", "sub", "exp", "claims",
			},
			false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, key := range c.keys {
				if got := AuthParamSecret(key); got != c.want {
					t.Errorf("AuthParamSecret(%q) = %v, queria %v", key, got, c.want)
				}
			}
		})
	}
}

// contractRule espelha authParamSecret em web/src/lib/auth-params.ts.
func contractRule(key string) bool {
	exact := []string{
		"password", "token", "tokenSecret", "consumerSecret", "clientSecret", "accessToken", "refreshToken",
		"idToken", "secretKey", "sessionToken", "authKey", "secret", "privateKey", "value", "code_verifier",
		"clientToken", "passphrase",
	}
	if slices.Contains(exact, key) {
		return true
	}
	lower := strings.ToLower(key)
	for _, sub := range []string{"secret", "password", "passphrase", "privatekey"} {
		if strings.Contains(lower, sub) {
			return true
		}
	}
	return false
}

// O servidor pode ocultar a mais, mas nunca menos do que a regra da interface.
func TestAuthParamSecretMatchesContractRule(t *testing.T) {
	postmanKeys := []string{
		"token", "username", "password", "key", "value", "in",
		"realm", "nonce", "algorithm", "qop", "nonceCount", "clientNonce", "opaque", "disableRetryRequest",
		"accessKey", "secretKey", "region", "service", "sessionToken", "addAuthDataToQuery",
		"authId", "authKey", "user", "extraData", "app", "delegation", "timestamp", "includePayloadHash",
		"domain", "workstation",
		"consumerKey", "consumerSecret", "tokenSecret", "signatureMethod", "version", "callback", "verifier",
		"addParamsToHeader", "addEmptyParamsToSign", "includeBodyHash", "privateKey", "disableHeaderEncoding",
		"accessToken", "refreshToken", "idToken", "addTokenTo", "headerPrefix", "tokenType", "tokenName",
		"grant_type", "authUrl", "accessTokenUrl", "refreshTokenUrl", "clientId", "clientSecret", "scope", "state",
		"redirect_uri", "code_verifier", "challengeAlgorithm", "client_authentication", "useBrowser",
		"tokenRequestParams", "authRequestParams", "refreshRequestParams",
		"secret", "isSecretBase64Encoded", "payload", "queryParamKey", "header", "passphrase",
		"clientToken", "baseURL", "headersToSign",
		"alg", "kid", "iss", "aud", "sub", "exp", "claims",
	}
	for _, key := range postmanKeys {
		if got, want := AuthParamSecret(key), contractRule(key); got != want {
			t.Errorf("AuthParamSecret(%q) = %v, e a regra do contrato diz %v", key, got, want)
		}
	}

	// Fora do vocabulário, vale só a direção: qualquer variação de escrita de
	// um nome que o contrato esconde continua escondida.
	variations := []func(string) string{
		func(s string) string { return s },
		strings.ToUpper,
		strings.ToLower,
		func(s string) string { return "x-" + s },
		func(s string) string { return s + "_2" },
		func(s string) string { return strings.ReplaceAll(s, "e", "E") },
	}
	for _, key := range postmanKeys {
		for _, vary := range variations {
			if varied := vary(key); contractRule(varied) && !AuthParamSecret(varied) {
				t.Errorf("o contrato esconde %q e AuthParamSecret a mostraria", varied)
			}
		}
	}
}

func TestAuthParamSecretCoversLegacyFields(t *testing.T) {
	want := map[string]bool{"token": true, "password": true, "value": true, "username": false, "key": false, "in": false}
	for _, key := range legacyKeys {
		expected, known := want[key]
		if !known {
			t.Errorf("%q é chave antiga e este teste não diz se é credencial", key)
			continue
		}
		if got := AuthParamSecret(key); got != expected {
			t.Errorf("AuthParamSecret(%q) = %v, queria %v", key, got, expected)
		}
	}
}

func TestAuthLegacyJSONUnchanged(t *testing.T) {
	legacy := []string{
		`{"type":"none"}`,
		`{"type":"inherit"}`,
		`{"type":"bearer","token":"{{token}}"}`,
		`{"type":"basic","username":"ana","password":"{{senha}}"}`,
		`{"type":"apikey","key":"X-API-Key","apiValue":"{{chave}}","in":"header"}`,
	}
	for _, raw := range legacy {
		var a Auth
		decodeStrict(t, raw, &a)
		if a.Params != nil {
			t.Errorf("%s: um Auth antigo não devia ganhar Params: %v", raw, a.Params)
		}
		if got := encode(t, a); got != raw {
			t.Errorf("recodificado = %s, queria %s", got, raw)
		}
	}
}

func TestAuthJSONWithParams(t *testing.T) {
	// As chaves de Params saem em ordem alfabética, o que mantém estável o que
	// vai para o banco e para um arquivo exportado.
	const want = `{"type":"digest","username":"ana","password":"{{senha}}","params":{"algorithm":"SHA-256","qop":"auth","realm":"api@exemplo.com"}}`

	a := Auth{Type: AuthDigest}
	a.SetParam("username", "ana")
	a.SetParam("password", "{{senha}}")
	a.SetParam("realm", "api@exemplo.com")
	a.SetParam("qop", "auth")
	a.SetParam("algorithm", "SHA-256")
	roundTrip(t, a, want)

	// Valor que no Postman não é texto viaja como o JSON compacto dele.
	oauth := Auth{Type: AuthOAuth2}
	oauth.SetParam("useBrowser", "true")
	oauth.SetParam("tokenRequestParams", `[{"key":"audience","value":"api","enabled":true,"send_as":"request_body"}]`)
	var got Auth
	decodeStrict(t, encode(t, oauth), &got)
	if !reflect.DeepEqual(got, oauth) {
		t.Errorf("o Auth com valores em JSON compacto não sobreviveu à ida e volta: chaves %v", got.ParamKeys())
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(got.Param("tokenRequestParams")), &list); err != nil || len(list) != 1 {
		t.Errorf("tokenRequestParams devia voltar como o JSON que entrou: %v", err)
	}
}

func TestAuthTypes(t *testing.T) {
	cases := []struct{ got, want string }{
		{AuthNone, "none"}, {AuthBearer, "bearer"}, {AuthBasic, "basic"}, {AuthAPIKey, "apikey"}, {AuthInherit, "inherit"},
		{AuthDigest, "digest"}, {AuthOAuth1, "oauth1"}, {AuthOAuth2, "oauth2"}, {AuthAWSv4, "awsv4"},
		{AuthHawk, "hawk"}, {AuthNTLM, "ntlm"}, {AuthJWT, "jwt"}, {AuthEdgeGrid, "edgegrid"}, {AuthASAP, "asap"},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("tipo %q devia valer %q", c.got, c.want)
		}
		if seen[c.got] {
			t.Errorf("dois tipos de autenticação com o valor %q", c.got)
		}
		seen[c.got] = true
	}
}

func FuzzAuthParamSecret(f *testing.F) {
	for _, key := range []string{
		"", "token", "Token", "access_token", "code_verifier", "isSecretBase64Encoded", "privateKey", "private-key",
		"username", "key", "accessTokenUrl", "tokenName", "apiValue", "senha", "pass\x00word", "sécret", "PASSPHRASE ",
	} {
		f.Add(key)
	}
	f.Fuzz(func(t *testing.T, key string) {
		got := AuthParamSecret(key)
		if contractRule(key) && !got {
			t.Fatalf("o contrato esconde %q e AuthParamSecret a mostraria", key)
		}
		if withUnderscores := strings.Join(strings.Split(key, ""), "_"); AuthParamSecret(withUnderscores) != got {
			t.Fatalf("AuthParamSecret(%q) = %v, mas com sublinhados entre as letras deu o contrário", key, got)
		}
	})
}
