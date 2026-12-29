package postman

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Testes de regressão de casos de borda do importador/exportador Postman.

// singleRequest importa uma coleção de uma requisição só, com o request dado.
func singleRequest(t *testing.T, request string) (portable.Node, []portable.Warning) {
	t.Helper()
	doc, ws := importCollection(t, []byte(`{"info":{"name":"C"},"item":[{"name":"r","request":`+request+`}]}`))
	if len(doc.Items) != 1 {
		t.Fatalf("itens = %+v", doc.Items)
	}
	return doc.Items[0], ws
}

// TestImportFourValidForms cobre quatro formas válidas do schema Postman.
func TestImportFourValidForms(t *testing.T) {
	t.Run("request em texto", func(t *testing.T) {
		r, _ := singleRequest(t, `"http://h/x"`)
		if r.Method != "GET" || r.URL != "http://h/x" {
			t.Errorf("requisição = %+v", r)
		}
	})
	t.Run("header em texto", func(t *testing.T) {
		r, _ := singleRequest(t, `{"url":"http://h","header":"A: 1\r\nB: dois\n\tdobrado\nsem-dois-pontos"}`)
		want := []shared.KeyValue{{Key: "A", Value: "1", Enabled: true}, {Key: "B", Value: "dois dobrado", Enabled: true}}
		if !reflect.DeepEqual(r.Headers, want) {
			t.Errorf("headers = %+v", r.Headers)
		}
	})
	t.Run("porta numérica", func(t *testing.T) {
		r, _ := singleRequest(t, `{"url":{"protocol":"http","host":["h"],"port":8080,"path":["x"]}}`)
		if r.URL != "http://h:8080/x" {
			t.Errorf("URL = %q", r.URL)
		}
	})
	t.Run("variables de GraphQL em objeto", func(t *testing.T) {
		r, _ := singleRequest(t, `{"method":"POST","url":"http://h","body":{"mode":"graphql","graphql":{"query":"{a}","variables":{"id":1}}}}`)
		if r.Body.GraphQL == nil || r.Body.GraphQL.Variables != "{\n  \"id\": 1\n}" {
			t.Errorf("graphql = %+v", r.Body.GraphQL)
		}
	})
}

// TestImportPathVariablesDoNotReplaceText garante que a URL não sofre
// ReplaceAll ingênuo (prefixos comuns, ":" fora do segmento, porta ou "?").
func TestImportPathVariablesDoNotReplaceText(t *testing.T) {
	cases := []struct {
		name, url, wantURL string
		wantVars           []shared.KeyValue
	}{
		{
			"prefixo comum",
			`{"raw":"http://h/users/:user/orders/:userId","protocol":"http","host":["h"],"path":["users",":user","orders",":userId"],
				"variable":[{"key":"user","value":"ana"},{"key":"userId","value":"42"}]}`,
			"http://h/users/:user/orders/:userId",
			[]shared.KeyValue{{Key: "user", Value: "ana", Enabled: true}, {Key: "userId", Value: "42", Enabled: true}},
		},
		{
			"dois pontos no meio do segmento",
			`{"raw":"https://api.x/a:id/b/:id","variable":[{"key":"id","value":"7"}]}`,
			"https://api.x/a:id/b/:id",
			[]shared.KeyValue{{Key: "id", Value: "7", Enabled: true}},
		},
		{
			"porta com nome de variável",
			`{"raw":"http://localhost:8080/v/:v","variable":[{"key":"8080","value":"X"},{"key":"v","value":"1"}]}`,
			"http://localhost:8080/v/:v",
			[]shared.KeyValue{{Key: "8080", Value: "X", Enabled: true}, {Key: "v", Value: "1", Enabled: true}},
		},
		{
			"valor com interrogação",
			`{"raw":"http://h/a/:id?x=1","variable":[{"key":"id","value":"a?b"}]}`,
			"http://h/a/:id",
			[]shared.KeyValue{{Key: "id", Value: "a?b", Enabled: true}},
		},
		{
			"sufixo e variável sem valor",
			`"http://h/arquivos/:nome.json/:vazio"`,
			"http://h/arquivos/:nome.json/:vazio",
			[]shared.KeyValue{{Key: "nome", Enabled: true}, {Key: "vazio", Enabled: true}},
		},
		{
			"dois pontos na query e no host não são variável",
			`"http://{{h:x}}:81/a?q=:b#:c"`,
			"http://{{h:x}}:81/a#:c",
			[]shared.KeyValue{},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, _ := singleRequest(t, `{"url":`+c.url+`}`)
			if r.URL != c.wantURL {
				t.Errorf("URL = %q, quer %q", r.URL, c.wantURL)
			}
			got := r.ToRequest().PathVariables
			if !reflect.DeepEqual(got, c.wantVars) {
				t.Errorf("variáveis de caminho = %+v, quer %+v", got, c.wantVars)
			}
		})
	}
}

// TestImportQueryNullKey garante que query com chave null e valor não some.
func TestImportQueryNullKey(t *testing.T) {
	r, ws := singleRequest(t, `{"url":{"raw":"http://h/a?=v","protocol":"http","host":["h"],"path":["a"],
		"query":[{"key":null,"value":"v"},{"key":null,"value":null}]}}`)
	want := []shared.KeyValue{{Value: "v", Enabled: true}}
	if !reflect.DeepEqual(r.Query, want) {
		t.Errorf("query = %+v", r.Query)
	}
	if len(ws) != 0 {
		t.Errorf("avisos inesperados: %+v", ws)
	}
}

// TestImportHeaderDescription verifica que a descrição do header é preservada.
func TestImportHeaderDescription(t *testing.T) {
	r, _ := singleRequest(t, `{"url":"http://h","header":[{"key":"A","value":"1","description":{"content":"o a"},"disabled":true}]}`)
	want := []shared.KeyValue{{Key: "A", Value: "1", Description: "o a"}}
	if !reflect.DeepEqual(r.Headers, want) {
		t.Errorf("headers = %+v", r.Headers)
	}
}

// TestImportUnnamedRowsWarn: header, campo, variável de caminho e variável
// da coleção sem nome não têm como ser enviados nem referenciados e saem —
// mas com aviso, quando traziam valor. A linha toda em branco sai calada.
func TestImportUnnamedRowsWarn(t *testing.T) {
	raw := []byte(`{"info":{"name":"C"},"variable":[{"key":"","value":"w"},{"key":"a","value":"1"}],
		"item":[{"name":"r","request":{"method":"POST",
			"url":{"raw":"http://h/:id","variable":[{"key":"","value":"z"},{"key":"id","value":"1"}]},
			"header":[{"key":"","value":"x"},{"key":"","value":""},{"key":"B","value":"2"}],
			"body":{"mode":"formdata","formdata":[{"key":"","value":"y","type":"text"},{"key":"c","value":"3","type":"text"}]}}}]}`)
	doc, ws := importCollection(t, raw)
	r := doc.Items[0]
	if len(r.Headers) != 1 || len(r.Body.Fields) != 1 || len(r.PathVariables) != 1 || len(doc.Variables) != 1 {
		t.Errorf("linhas com nome deveriam ficar: %+v / %+v / %+v / %+v", r.Headers, r.Body.Fields, r.PathVariables, doc.Variables)
	}
	if !hasWarning(ws, CodeRowUnnamed, "r", "3 linhas sem nome") {
		t.Errorf("faltou o aviso das três linhas da requisição: %+v", ws)
	}
	if !hasWarning(ws, CodeRowUnnamed, "", "1 linha sem nome") {
		t.Errorf("faltou o aviso da variável da coleção: %+v", ws)
	}
}

// TestImportItemDescription: a descrição vem de request.description ou, nas
// ferramentas que a gravam ali, de item.description; com as duas diferentes,
// fica a da requisição e a outra é avisada.
func TestImportItemDescription(t *testing.T) {
	cases := []struct {
		name, item, request, want string
		wantWarn                  bool
	}{
		{"só no item", `"do item"`, `null`, "do item", false},
		{"só na requisição", `null`, `"da requisição"`, "da requisição", false},
		{"iguais", `"igual"`, `"igual"`, "igual", false},
		{"diferentes", `"do item"`, `{"content":"da requisição"}`, "da requisição", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc, ws := importCollection(t, []byte(`{"info":{"name":"C"},"item":[{"name":"r","description":`+c.item+
				`,"request":{"url":"http://h","description":`+c.request+`}}]}`))
			if doc.Items[0].Description != c.want {
				t.Errorf("descrição = %q, quer %q", doc.Items[0].Description, c.want)
			}
			if _, ok := warningAt(ws, CodeDescriptionDropped, "r"); ok != c.wantWarn {
				t.Errorf("aviso de descrição = %v, quer %v: %+v", ok, c.wantWarn, ws)
			}
		})
	}
}

// TestImportUnreadableBlocksWarn: event, response e variable que não vêm em
// lista, e evento que não é objeto, não somem calados — ali podia haver um
// script, um exemplo, uma variável.
func TestImportUnreadableBlocksWarn(t *testing.T) {
	raw := []byte(`{"info":{"name":"C"},"variable":{"a":1},"event":{"listen":"test"},"protocolProfileBehavior":[1],
		"item":[{"name":"r","request":"http://h","response":{"name":"x"},"protocolProfileBehavior":"strictSSL",
			"event":[42,{"listen":"test","script":{"exec":["pm.test('a', () => {});"]}}]}]}`)
	doc, ws := importCollection(t, raw)
	if doc.Items[0].Scripts.Test != "pm.test('a', () => {});" {
		t.Errorf("o evento legível deveria ficar: %+v", doc.Items[0].Scripts)
	}
	for _, want := range []struct{ code, path, substr string }{
		{CodeVariableInvalid, "", "não vieram numa lista"},
		{CodeScriptsDropped, "", "1 evento"},
		{CodeScriptsDropped, "r", "1 evento"},
		{CodeExampleInvalid, "r", "não vieram numa lista"},
		{CodeBehaviorUnsupported, "", "não vieram num objeto"},
		{CodeBehaviorUnsupported, "r", "não vieram num objeto"},
	} {
		if !hasWarning(ws, want.code, want.path, want.substr) {
			t.Errorf("faltou o aviso %s em %q com %q: %+v", want.code, want.path, want.substr, ws)
		}
	}
}

// TestImportV1WithoutInfo: o arquivo v1 de verdade não tem info; a frase tem de
// dizer que é v1, não que falta o nome.
func TestImportV1WithoutInfo(t *testing.T) {
	_, _, err := Import([]byte(`{"id":"1","name":"Velha","order":["a"],"requests":[{"id":"a","url":"http://h"}]}`))
	if err == nil || !strings.Contains(err.Error(), "v1") {
		t.Errorf("erro = %v", err)
	}
}

// TestAuthEmptyHeaderPrefix: no oauth2 e no jwt, headerPrefix vazio quer
// dizer "token sem prefixo" e headerPrefix ausente quer dizer "Bearer". As
// duas coisas precisam sobreviver à leitura (SetParam apaga valor vazio) e
// voltar iguais na escrita.
func TestAuthEmptyHeaderPrefix(t *testing.T) {
	for _, typ := range []string{collection.AuthOAuth2, collection.AuthJWT} {
		t.Run(typ, func(t *testing.T) {
			empty := `{"type":"` + typ + `","` + typ + `":[{"key":"addTokenTo","value":"header"},{"key":"headerPrefix","value":""}]}`
			a, ws, err := AuthFromJSON([]byte(empty))
			if err != nil || len(ws) != 0 {
				t.Fatalf("ler: %v %+v", err, ws)
			}
			if p := a.Param("headerPrefix"); p == "" || strings.TrimSpace(p) != "" {
				t.Fatalf("headerPrefix vazio virou %q: perderia a diferença para o ausente", p)
			}
			b, err := AuthToJSON(a)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(b, []byte(`{"key":"headerPrefix","value":"","type":"string"}`)) {
				t.Errorf("headerPrefix deveria sair vazio: %s", b)
			}
			back, _, _ := AuthFromJSON(b)
			if !reflect.DeepEqual(back, a) {
				t.Errorf("ida e volta: %+v → %+v", a, back)
			}

			// Ausente e null ficam ausentes: o padrão Bearer vale.
			for _, block := range []string{
				`{"type":"` + typ + `","` + typ + `":[{"key":"addTokenTo","value":"header"}]}`,
				`{"type":"` + typ + `","` + typ + `":[{"key":"addTokenTo","value":"header"},{"key":"headerPrefix","value":null}]}`,
			} {
				a, _, _ := AuthFromJSON([]byte(block))
				if a.Param("headerPrefix") != "" {
					t.Errorf("%s: headerPrefix = %q, quer ausente", block, a.Param("headerPrefix"))
				}
				b, _ := AuthToJSON(a)
				if bytes.Contains(b, []byte("headerPrefix")) {
					t.Errorf("headerPrefix ausente não deveria sair: %s", b)
				}
			}
		})
	}
	// Em outro tipo, a chave não tem esse sentido e o vazio some como sempre.
	a, _, _ := AuthFromJSON([]byte(`{"type":"bearer","bearer":[{"key":"token","value":"t"},{"key":"headerPrefix","value":""}]}`))
	if a.Param("headerPrefix") != "" {
		t.Errorf("bearer: headerPrefix = %q", a.Param("headerPrefix"))
	}
}

// TestAuthParamsOverLimit: collection.MaxAuthParams limita o mapa; o que não
// coube é avisado, não perdido em silêncio.
func TestAuthParamsOverLimit(t *testing.T) {
	var attrs []string
	for i := range collection.MaxAuthParams + 44 {
		attrs = append(attrs, fmt.Sprintf(`{"key":"k%03d","value":"v"}`, i))
	}
	a, ws, err := AuthFromJSON([]byte(`{"type":"bearer","bearer":[` + strings.Join(attrs, ",") + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Params) != collection.MaxAuthParams {
		t.Errorf("parâmetros = %d", len(a.Params))
	}
	if len(ws) != 1 || ws[0].Code != CodeAuthParamDropped || !strings.Contains(ws[0].Message, "44 parâmetros") {
		t.Errorf("avisos = %+v", ws)
	}
}

// authAttributes lê um bloco de auth v2.1 como chave → (valor JSON compacto, tipo
// anotado).
func authAttributes(t *testing.T, block []byte, typ string) map[string][2]string {
	t.Helper()
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(block, &doc); err != nil {
		t.Fatalf("bloco ilegível: %v\n%s", err, block)
	}
	var list []struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
		Type  string          `json:"type"`
	}
	if raw, ok := doc[typ]; ok {
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatalf("atributos não estão em lista: %s", raw)
		}
	}
	out := map[string][2]string{}
	for _, a := range list {
		out[a.Key] = [2]string{compactJSON(a.Value), a.Type}
	}
	return out
}

// TestAuthRoundTripThroughPostman verifica que cada um dos 13 tipos v2.1 mantém
// chaves, valores e tipos JSON na ida e volta (evita "false" virar string).
func TestAuthRoundTripThroughPostman(t *testing.T) {
	s := func(k, v string) string { return fmt.Sprintf(`{"key":%q,"value":%q,"type":"string"}`, k, v) }
	b := func(k string, v bool) string { return fmt.Sprintf(`{"key":%q,"value":%v,"type":"boolean"}`, k, v) }
	x := func(k, v, typ string) string { return fmt.Sprintf(`{"key":%q,"value":%s,"type":%q}`, k, v, typ) }
	cases := map[string][]string{
		"noauth": nil,
		"apikey": {s("key", "X-Chave"), s("value", "{{chave}}"), s("in", "query")},
		"basic":  {s("username", "{{u}}"), s("password", "{{p}}"), b("showPassword", false)},
		"bearer": {s("token", "{{t}}")},
		"digest": {s("username", "u"), s("password", "p"), s("realm", "r"), s("nonce", "n"), s("algorithm", "SHA-256-sess"),
			s("qop", "auth-int"), s("nonceCount", "00000001"), s("clientNonce", "abcd1234"), s("opaque", "o"), b("disableRetryRequest", true)},
		"oauth1": {s("consumerKey", "ck"), s("consumerSecret", "{{cs}}"), s("token", "t"), s("tokenSecret", "ts"),
			s("signatureMethod", "RSA-SHA256"), s("privateKey", "-----BEGIN PRIVATE KEY-----\nAAA\n-----END PRIVATE KEY-----"),
			s("timestamp", "1700000000"), s("nonce", "abc"), s("version", "1.0"), s("realm", "r"), s("callback", "http://cb"),
			s("verifier", "v"), b("addParamsToHeader", true), b("addEmptyParamsToSign", false), b("includeBodyHash", true),
			b("disableHeaderEncoding", false)},
		"oauth2": {s("tokenName", "API"), s("grant_type", "authorization_code_with_pkce"), s("authUrl", "https://id/authorize"),
			s("accessTokenUrl", "https://id/token"), s("clientId", "{{clientId}}"), s("clientSecret", "{{cs}}"), s("scope", "openid profile"),
			s("redirect_uri", "http://localhost:8080/callback"), s("challengeAlgorithm", "S256"), s("client_authentication", "body"),
			b("useBrowser", false), x("tokenRequestParams", `[{"key":"audience","value":"https://api","enabled":true,"send_as":"request_body"}]`, "any"),
			x("audience", `{"1":"https://api"}`, "any"), s("addTokenTo", "queryParams"), s("headerPrefix", ""), s("accessToken", "{{at}}"),
			s("tokenType", "mac")},
		"awsv4": {s("accessKey", "{{ak}}"), s("secretKey", "{{sk}}"), s("region", "sa-east-1"), s("service", "s3"),
			s("sessionToken", "st"), b("addAuthDataToQuery", true)},
		"hawk": {s("authId", "i"), s("authKey", "k"), s("algorithm", "sha1"), s("user", "u"), s("nonce", "n"), s("extraData", "e"),
			s("app", "a"), s("delegation", "d"), s("timestamp", "1"), b("includePayloadHash", true)},
		"ntlm": {s("username", `DOM\u`), s("password", "p"), s("domain", "D"), s("workstation", "W"), b("disableRetryRequest", false)},
		"edgegrid": {s("accessToken", "a"), s("clientToken", "c"), s("clientSecret", "s"), s("baseURL", "https://akab.net"),
			s("nonce", "n"), s("timestamp", "20261211T16:18:11+0000"), x("headersToSign", `["x-a","x-b"]`, "any"), x("maxBodySize", "131072", "number")},
		"jwt": {s("algorithm", "HS256"), s("secret", "{{s}}"), b("isSecretBase64Encoded", true), s("privateKey", "pk"),
			s("payload", `{"iat": {{$timestamp}}}`), s("header", "{}"), s("addTokenTo", "queryParam"), s("headerPrefix", ""),
			s("queryParamKey", "t")},
		"asap": {s("alg", "ES256"), s("kid", "k"), s("iss", "i"), s("aud", "a"), s("sub", "s"), s("exp", "3600"),
			s("privateKey", "pk"), s("claims", `{"x":1}`)},
	}
	if len(cases) != 13 {
		t.Fatalf("são treze tipos, a tabela tem %d", len(cases))
	}
	for typ, attrs := range cases {
		t.Run(typ, func(t *testing.T) {
			input := []byte(`{"type":"` + typ + `","` + typ + `":[` + strings.Join(attrs, ",") + `]}`)
			if typ == "noauth" {
				input = []byte(`{"type":"noauth"}`)
			}
			a, ws, err := AuthFromJSON(input)
			if err != nil || len(ws) != 0 {
				t.Fatalf("ler: %v %+v", err, ws)
			}
			output, err := AuthToJSON(a)
			if err != nil {
				t.Fatal(err)
			}
			before, after := authAttributes(t, input, typ), authAttributes(t, output, typ)
			if !reflect.DeepEqual(before, after) {
				t.Errorf("o bloco mudou:\nfoi    %v\nvoltou %v", before, after)
			}
		})
	}
}

// TestRequestJSONRoundTripEachBodyAndAuth: RequestFromJSON(RequestToJSON(r))
// devolve r para cada modo de corpo e cada tipo de auth — é o caminho de toda
// requisição cujo pré-script mexe em pm.request.
func TestRequestJSONRoundTripEachBodyAndAuth(t *testing.T) {
	bodies := map[string]collection.Body{
		"none":      {Mode: collection.BodyNone},
		"raw json":  {Mode: collection.BodyRaw, RawType: "json", Raw: "{\n  \"a\": {{a}}\n}"},
		"raw xml":   {Mode: collection.BodyRaw, RawType: "xml", Raw: "<a>&amp;</a>"},
		"raw text":  {Mode: collection.BodyRaw, RawType: "text", Raw: "linha 1\r\nlinha 2"},
		"form":      {Mode: collection.BodyForm, Fields: []collection.BodyField{{Key: "a", Value: "1 2", Enabled: true, Description: "d"}, {Key: "b", Value: "&", Enabled: false}}},
		"multipart": {Mode: collection.BodyMultipart, Fields: []collection.BodyField{{Key: "t", Value: "x", ContentType: "application/json", Enabled: true}, {Key: "f", Type: collection.FieldFile, FileID: "id1", Enabled: false}}},
		"binário":   {Mode: collection.BodyBinary, FileID: "id2"},
		"graphql":   {Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{Query: "query Q { a }", Variables: `{"x": {{x}}}`, OperationName: "Q"}},
	}
	auths := map[string]collection.Auth{
		"inherit":  {Type: collection.AuthInherit},
		"none":     {Type: collection.AuthNone},
		"apikey":   *authWith(collection.AuthAPIKey, "key", "X-K", "value", "{{v}}", "in", "query"),
		"basic":    *authWith(collection.AuthBasic, "username", "u", "password", "{{p}}"),
		"bearer":   *authWith(collection.AuthBearer, "token", "{{t}}"),
		"digest":   *authWith(collection.AuthDigest, "username", "u", "password", "p", "algorithm", "MD5", "disableRetryRequest", "true"),
		"oauth1":   *authWith(collection.AuthOAuth1, "consumerKey", "ck", "signatureMethod", "HMAC-SHA1", "addParamsToHeader", "false"),
		"oauth2":   *authWith(collection.AuthOAuth2, "accessToken", "{{at}}", "headerPrefix", emptyPrefix, "tokenRequestParams", `[{"key":"a","value":"b"}]`),
		"awsv4":    *authWith(collection.AuthAWSv4, "accessKey", "a", "secretKey", "{{s}}", "region", "us-east-1", "addAuthDataToQuery", "true"),
		"hawk":     *authWith(collection.AuthHawk, "authId", "i", "authKey", "k", "algorithm", "sha256"),
		"ntlm":     *authWith(collection.AuthNTLM, "username", "u", "password", "p", "domain", "D"),
		"edgegrid": *authWith(collection.AuthEdgeGrid, "accessToken", "a", "clientToken", "c", "clientSecret", "s", "maxBodySize", "1024"),
		"jwt":      *authWith(collection.AuthJWT, "algorithm", "HS256", "secret", "{{s}}", "payload", `{"a":1}`, "isSecretBase64Encoded", "false"),
		"asap":     *authWith(collection.AuthASAP, "alg", "RS256", "kid", "k", "iss", "i", "aud", "a", "privateKey", "pk", "exp", "60"),
	}
	base := func() collection.Request {
		return collection.Request{
			Method: "POST", URL: "{{baseUrl}}/a/:id", Description: "d",
			Headers:       []shared.KeyValue{{Key: "X-A", Value: "1", Enabled: true}},
			Query:         []shared.KeyValue{{Key: "q", Value: "", Enabled: true}, {Key: "off", Value: "x", Enabled: false}},
			PathVariables: []shared.KeyValue{{Key: "id", Value: "{{id}}", Enabled: true}},
		}
	}
	check := func(t *testing.T, r collection.Request) {
		t.Helper()
		r.Normalize()
		b, err := RequestToJSON(r)
		if err != nil {
			t.Fatal(err)
		}
		got, ws, err := RequestFromJSON(b)
		if err != nil {
			t.Fatal(err)
		}
		if len(ws) != 0 {
			t.Errorf("avisos inesperados: %+v", ws)
		}
		if !reflect.DeepEqual(got, r) {
			t.Errorf("ida e volta:\nfoi    %+v\nvoltou %+v\njson %s", r, got, b)
		}
	}
	for name, body := range bodies {
		t.Run("corpo "+name, func(t *testing.T) {
			r := base()
			r.Body = body
			check(t, r)
		})
	}
	for name, auth := range auths {
		t.Run("auth "+name, func(t *testing.T) {
			r := base()
			r.Body = bodies["raw json"]
			r.Auth = auth
			check(t, r)
		})
	}
}

// TestRequestFromJSONWithoutLanguage: o corpo raw sem options.raw.language que
// volta de um script fica sem tipo — o Postman o envia como text/plain, e o
// Resqui também. Deduzir JSON pelo conteúdo mudaria o Content-Type só porque
// um script tocou na requisição.
func TestRequestFromJSONWithoutLanguage(t *testing.T) {
	r, _, err := RequestFromJSON([]byte(`{"method":"POST","url":"http://h","body":{"mode":"raw","raw":"{\"a\":1}"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.Body.Mode != collection.BodyRaw || r.Body.RawType != "" {
		t.Errorf("corpo = %+v", r.Body)
	}
}

// TestExportRawWithoutType: o raw sem tipo sai como text — é o que o Resqui envia
// —, e a volta não o transforma em JSON.
func TestExportRawWithoutType(t *testing.T) {
	c := portable.Collection{Name: "C", Items: []portable.Node{{
		Type: portable.TypeRequest, Name: "r", Method: "POST", URL: "http://h",
		Body: &collection.Body{Mode: collection.BodyRaw, Raw: `{"a":1}`},
	}}}
	b, _ := exportCollection(t, c, ExportOptions{})
	got, _ := importCollection(t, b)
	if got.Items[0].Body.RawType != "text" {
		t.Errorf("tipo na volta = %q, quer text:\n%s", got.Items[0].Body.RawType, b)
	}
}

// TestExportWithoutOptionsDisablesCookies: coleção sem Options usa as padrão (como
// ToCollection), e o guarda-cookies desligado do Resqui precisa ir escrito.
func TestExportWithoutOptionsDisablesCookies(t *testing.T) {
	b, _ := exportCollection(t, portable.Collection{Name: "C"}, ExportOptions{})
	if !bytes.Contains(b, []byte(`"disableCookies": true`)) {
		t.Errorf("faltou disableCookies:\n%s", b)
	}
	got, _ := importCollection(t, b)
	if got.Options == nil || got.Options.CookieJar {
		t.Errorf("opções na volta = %+v", got.Options)
	}
}

// TestExportInheritedHeadersWarning: o aviso conta os headers definidos, não
// as cópias, e diz dos desligados que ficaram de fora.
func TestExportInheritedHeadersWarning(t *testing.T) {
	c := portable.Collection{
		Name:    "H",
		Headers: []shared.KeyValue{{Key: "X-App", Value: "1", Enabled: true}, {Key: "X-Off", Value: "0"}},
		Items: []portable.Node{
			{Type: portable.TypeRequest, Name: "A", Method: "GET", URL: "http://x"},
			{Type: portable.TypeRequest, Name: "B", Method: "GET", URL: "http://x"},
			{Type: portable.TypeRequest, Name: "C", Method: "GET", URL: "http://x"},
		},
	}
	_, ws := exportCollection(t, c, ExportOptions{})
	w, ok := warningAt(ws, CodeExportHeadersInherited, "")
	if !ok || !strings.HasPrefix(w.Message, "O header da coleção e das pastas foi copiado") ||
		!strings.Contains(w.Message, "1 desligado ficou de fora") {
		t.Errorf("aviso = %+v", ws)
	}
}

// TestImportRobustness: entrada de fora sem forma nenhuma termina, sem pânico,
// em erro ou em coleção — lixo binário, aninhamento além do que o decodificador
// aceita, UTF-8 inválido, números que não cabem em float64.
func TestImportRobustness(t *testing.T) {
	garbage := make([]byte, 50<<20)
	r := rand.New(rand.NewPCG(1, 2))
	for i := range garbage {
		garbage[i] = byte(r.UintN(256))
	}
	if _, _, err := Import(garbage); err == nil {
		t.Error("50 MiB de lixo deveriam dar erro")
	}

	deep := `{"info":{"name":"x"},"item":[` + strings.Repeat(`{"name":"p","item":[`, 10_000) + strings.Repeat(`]}`, 10_000) + `]}`
	if _, _, err := Import([]byte(deep)); err == nil {
		t.Error("10.000 pastas aninhadas deveriam dar erro")
	}

	doc, _, err := Import([]byte("{\"info\":{\"name\":\"\xff\xfeC\"},\"item\":[{\"name\":\"\xc3\",\"request\":\"http://\xff/\"}]}"))
	if err != nil || len(doc.Items) != 1 {
		t.Errorf("UTF-8 inválido: %v %+v", err, doc)
	}

	doc, _, err = Import([]byte(`{"info":{"name":1e999999},"item":[{"name":"r","request":{"url":{"protocol":"http","host":["h"],"port":1e99999999}},
		"response":[{"code":1e400}]}],"variable":[{"key":"n","value":123456789012345678901234567890}]}`))
	if err != nil {
		t.Fatalf("números gigantes: %v", err)
	}
	if doc.Name != "1e999999" || doc.Variables[0].Value != "123456789012345678901234567890" ||
		doc.Items[0].URL != "http://h:1e99999999" || doc.Items[0].Examples[0].Status != 200 {
		t.Errorf("números gigantes viraram %+v", doc)
	}
}

// TestImportShapeLimits: antes de decodificar, o documento é medido. Uma
// lista enorme de "{}" cabe em poucos megabytes e, montada, custava dezenas de
// gigabytes; agora é recusada sem alocar quase nada. Vale para os quatro
// leitores de fora.
func TestImportShapeLimits(t *testing.T) {
	list := `[` + strings.Repeat(`{},`, MaxElements) + `{}]`
	obj := `{` + strings.Repeat(`"k":0,`, MaxElements) + `"k":0}`
	var many strings.Builder
	many.WriteString(`[`)
	for i := range MaxValues/MaxElements + 1 {
		if i > 0 {
			many.WriteString(`,`)
		}
		many.WriteString(`[` + strings.Repeat(`0,`, MaxElements-1) + `0]`)
	}
	many.WriteString(`]`)
	deep := strings.Repeat(`[`, MaxNesting+1) + strings.Repeat(`]`, MaxNesting+1)

	cases := map[string]string{
		"lista":    `{"info":{"name":"x"},"item":[{"name":"r","request":{"url":"http://h","header":` + list + `}}]}`,
		"objeto":   `{"info":{"name":"x"},"auth":{"type":"bearer","bearer":` + obj + `},"item":[]}`,
		"valores":  `{"info":{"name":"x"},"variable":[{"key":"v","value":` + many.String() + `}],"item":[]}`,
		"aninhado": `{"info":{"name":"x"},"variable":[{"key":"v","value":` + deep + `}],"item":[]}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := Import([]byte(raw))
			if !errors.Is(err, errShape) {
				t.Errorf("erro = %v, quer o de limite de forma", err)
			}
		})
	}
	if _, _, err := ReadEnvironment([]byte(`{"name":"e","values":` + list + `}`)); !errors.Is(err, errShape) {
		t.Errorf("ambiente: %v", err)
	}
	if _, _, err := RequestFromJSON([]byte(`{"url":"http://h","header":` + list + `}`)); !errors.Is(err, errShape) {
		t.Errorf("requisição: %v", err)
	}
	if _, _, err := AuthFromJSON([]byte(`{"type":"bearer","bearer":` + list + `}`)); !errors.Is(err, errShape) {
		t.Errorf("auth: %v", err)
	}
	// Dentro dos limites, nada muda: a lista do tamanho do teto passa.
	full := `[` + strings.Repeat(`{},`, MaxElements-1) + `{}]`
	if _, _, err := Import([]byte(`{"info":{"name":"x"},"item":[{"name":"r","request":{"url":"http://h","header":` + full + `}}]}`)); err != nil {
		t.Errorf("lista no teto: %v", err)
	}
}

// TestImportExamplesOverLimit: só collection.MaxExamples exemplos são lidos; o
// resto é avisado com o código que portable.Validate também usa.
func TestImportExamplesOverLimit(t *testing.T) {
	responses := strings.Repeat(`{"name":"e","code":200},`, collection.MaxExamples+9) + `{"name":"e","code":200}`
	doc, ws := importCollection(t, []byte(`{"info":{"name":"C"},"item":[{"name":"r","request":"http://h","response":[`+responses+`]}]}`))
	if len(doc.Items[0].Examples) != collection.MaxExamples {
		t.Errorf("exemplos = %d", len(doc.Items[0].Examples))
	}
	if !hasWarning(ws, portable.CodeExamplesTruncated, "r", fmt.Sprintf("%d de %d", collection.MaxExamples, collection.MaxExamples+10)) {
		t.Errorf("avisos = %+v", ws)
	}
}

// TestExportMethodUppercase: o método sai em maiúsculas, como o aplicativo
// escreve, e um "get" com corpo também ganha disableBodyPruning.
func TestExportMethodUppercase(t *testing.T) {
	c := portable.Collection{Name: "C", Items: []portable.Node{{
		Type: portable.TypeRequest, Name: "r", Method: "get", URL: "http://h",
		Body: &collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: "{}"},
	}}}
	b, _ := exportCollection(t, c, ExportOptions{})
	if !bytes.Contains(b, []byte(`"method": "GET"`)) || !bytes.Contains(b, []byte(`"disableBodyPruning": true`)) {
		t.Errorf("método ou poda:\n%s", b)
	}
}

// TestExportQueryWithSeparators: "&", "#" e "=" na chave (e "&" e "#" no
// valor) partiriam o raw em outro lugar; saem codificados, como no SDK, e a
// volta não acusa divergência entre raw e componentes.
func TestExportQueryWithSeparators(t *testing.T) {
	c := portable.Collection{Name: "C", Items: []portable.Node{{
		Type: portable.TypeRequest, Name: "r", Method: "GET", URL: "http://h/a",
		Query: []shared.KeyValue{{Key: "a&b=#", Value: "x&y#z=w", Enabled: true}, {Key: "{{k&}}", Value: "{{v#}}", Enabled: true}},
	}}}
	b, _ := exportCollection(t, c, ExportOptions{})
	if !bytes.Contains(b, []byte(`"raw": "http://h/a?a%26b%3D%23=x%26y%23z=w&{{k&}}={{v#}}"`)) {
		t.Errorf("raw:\n%s", b)
	}
	got, ws := importCollection(t, b)
	if !reflect.DeepEqual(got.Items[0].Query, c.Items[0].Query) || len(ws) != 0 {
		t.Errorf("volta = %+v, avisos = %+v", got.Items[0].Query, ws)
	}
}

// TestImportIgnoresResquiSrc: o src "resqui-file:<id>" só vale na requisição
// que volta de um script. Num arquivo importado, um src assim não pode
// apontar para um arquivo guardado aqui.
func TestImportIgnoresResquiSrc(t *testing.T) {
	r, ws := singleRequest(t, `{"method":"POST","url":"http://h","body":{"mode":"formdata","formdata":[
		{"key":"f","type":"file","src":"`+FileSrcPrefix+`alheio"}]}}`)
	if len(r.Body.Fields) != 1 || r.Body.Fields[0].FileID != "" {
		t.Errorf("campos = %+v", r.Body.Fields)
	}
	if _, ok := warningAt(ws, CodeFileMissing, "r"); !ok {
		t.Errorf("faltou o aviso do arquivo: %+v", ws)
	}
	r, _ = singleRequest(t, `{"method":"POST","url":"http://h","body":{"mode":"file","file":{"src":"`+FileSrcPrefix+`alheio"}}}`)
	if r.Body.FileID != "" {
		t.Errorf("corpo = %+v", r.Body)
	}
}
