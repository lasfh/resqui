package redact

import (
	"encoding/base64"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// As suítes do MCP (internal/adapter/inbound/mcp) exercitam esta política com
// a marca dele; aqui se validam o comportamento geral e as regras extras de mockgen.

const m = Placeholder

func TestSensitiveName(t *testing.T) {
	yes := []string{"Authorization", "X-Api-Key", "senha", "client_secret", "Cookie", "sessao", "X-Empresa-Auth", "code", "PIN", "S_ID", "refreshToken"}
	no := []string{"Accept", "Content-Type", "nome", "zipcode", "encoding", "pinned", "id", "pagina"}
	for _, n := range yes {
		if !SensitiveName(n) {
			t.Errorf("%q devia ser sensível", n)
		}
	}
	for _, n := range no {
		if SensitiveName(n) {
			t.Errorf("%q não devia ser sensível", n)
		}
	}
}

func TestValueKeepsOnlyReferences(t *testing.T) {
	cases := map[string]string{
		"{{token}}":        "{{token}}",
		" {{a}} {{b}} ":    " {{a}} {{b}} ",
		"Bearer {{token}}": m,
		"abc":              m,
	}
	for v, want := range cases {
		if got := Value(v, m); got != want {
			t.Errorf("Value(%q) = %q, quer %q", v, got, want)
		}
	}
}

func TestURLRedactsCredentials(t *testing.T) {
	cases := []struct{ input, want string }{
		{"https://api.x.com/v1/itens?pagina=2&api_key=abc123", "https://api.x.com/v1/itens?pagina=2&api_key=" + m},
		{"https://usuario:senha@host/x", "https://" + m + ":" + m + "@host/x"},
		{"{{base}}/token/abcdef123", "{{base}}/token/" + m},
		{"/bot123456:AAEabcdefghijklmnopqrstu/enviar", "/bot123456:" + m + "/enviar"},
		{"/pedidos/{{id}}?q={{busca}}", "/pedidos/{{id}}?q={{busca}}"},
		{"https://x/cb#access_token=zzz&state=1", "https://x/cb#access_token=" + m + "&state=1"},
		{"/x?jwt=eyJhbGciOi.eyJzdWIiOi.assinatura", "/x?jwt=" + m},
	}
	for _, c := range cases {
		if got := URL(c.input, m); got != c.want {
			t.Errorf("URL(%q) = %q, quer %q", c.input, got, c.want)
		}
	}
}

func TestWrittenBody(t *testing.T) {
	input := `{"usuario":"ana","senha":"hunter2","pin":1234,"token":"{{tok}}"}`
	want := `{"usuario":"ana","senha":"` + m + `","pin":"` + m + `","token":"{{tok}}"}`
	if got := WrittenBody(input, m); got != want {
		t.Errorf("WrittenBody = %q, quer %q", got, want)
	}
}

func TestCleanJSONRedactsEntireSensitiveValue(t *testing.T) {
	input := `{
	  "id": 7, "nome": "Ana", "ativo": true, "nada": null,
	  "token": {"value": "abc-dentro-do-objeto", "exp": 3600},
	  "cookies": ["a=1", "b=2"],
	  "apiKey": 123456,
	  "ref": {"password": "{{senha}}"},
	  "lista": [{"secret": "s1"}, {"ok": "<b>&</b>"}]
	}`
	got, ok := CleanJSON(input, m)
	if !ok {
		t.Fatal("JSON válido recusado")
	}
	want := `{"id":7,"nome":"Ana","ativo":true,"nada":null,"token":"` + m + `","cookies":"` + m + `","apiKey":"` + m +
		`","ref":{"password":"{{senha}}"},"lista":[{"secret":"` + m + `"},{"ok":"<b>&</b>"}]}`
	if got != want {
		t.Errorf("CleanJSON =\n%s\nquer\n%s", got, want)
	}
	for _, bad := range []string{`{"id": {{id}}}`, `<xml/>`, `{"a":1} {"b":2}`, ``, `{"a":`} {
		if _, ok := CleanJSON(bad, m); ok {
			t.Errorf("CleanJSON aceitou %q", bad)
		}
	}
	// Fundo demais cai para o caminho de texto, em vez de recursar sem fim.
	deep := strings.Repeat("[", 200) + strings.Repeat("]", 200)
	if _, ok := CleanJSON(deep, m); ok {
		t.Error("CleanJSON aceitou um JSON fundo demais")
	}
}

// Um JSON cortado no teto de leitura continua limpo pela estrutura: o objeto
// sob a chave sensível some inteiro, e o que o corte partiu não sai.
func TestCleanJSONPrefixCleansTruncatedJSON(t *testing.T) {
	full := `{"id": 1, "auth": {"value": "segredo-no-objeto"}, "itens": [{"a": 1}, {"a": 2}], "fim": "ultimo-valor"}`
	cases := []struct{ input, want string }{
		{full, `{"id":1,"auth":"` + m + `","itens":[{"a":1},{"a":2}],"fim":"ultimo-valor"}`},
		{full[:60], `{"id":1,"auth":"` + m + `","itens":[`},
		{full[:80], `{"id":1,"auth":"` + m + `","itens":[{"a":1},{"a":2}]`},
		{full[:30], `{"id":1,"auth":`},
		{full[:len(full)-6], `{"id":1,"auth":"` + m + `","itens":[{"a":1},{"a":2}],"fim":`},
		{`[{"senha": {"x": "abc`, `[{"senha":`},
	}
	for _, c := range cases {
		got, ok := CleanJSONPrefix(c.input, m)
		if !ok || got != c.want {
			t.Errorf("CleanJSONPrefix(%q) = %q %v, quer %q", c.input, got, ok, c.want)
		}
		if strings.Contains(got, "segredo-no-objeto") || strings.Contains(got, "abc") {
			t.Errorf("vazou: %q", got)
		}
	}
	for _, bad := range []string{`texto`, `"só uma string`, `{"a": 1} lixo`, `{"a" 1, "token": "x"`, `<xml/>`, ``} {
		if got, ok := CleanJSONPrefix(bad, m); ok {
			t.Errorf("CleanJSONPrefix aceitou %q: %q", bad, got)
		}
	}
}

func TestFormPairsHidesSensitivePairs(t *testing.T) {
	cases := map[string]string{
		"usuario=ana&senha=hunter2&x=1":         "usuario=ana&senha=" + m + "&x=1",
		"token=abc\napi_key=def":                "token=" + m + "\napi_key=" + m,
		"application/json; api_key=xyz; q=0.9":  "application/json; api_key=" + m + "; q=0.9",
		`{"cb": "/volta?access_token=abc&p=2"}`: `{"cb": "/volta?access_token=` + m + `&p=2"}`,
		`{"cookie": "sid=abc123"}`:              `{"cookie": "sid=` + m + `"}`,
		"senha={{senha}}&token=&nome=x":         "senha={{senha}}&token=&nome=x",
		"a%5Fsenha=abc":                         "a%5Fsenha=" + m,
		"sem par nenhum, e = solto":             "sem par nenhum, e = solto",
		"pagina=2&tamanho=10":                   "pagina=2&tamanho=10",
		"password=com,virgula&x=1":              "password=" + m + "&x=1",
	}
	for input, want := range cases {
		if got := FormPairs(input, m); got != want {
			t.Errorf("FormPairs(%q) = %q, quer %q", input, got, want)
		}
	}
}

func TestRedactorFindsSecretInAllForms(t *testing.T) {
	r := New(m)
	secret := "s3nh4 com/barra+e<sinal>"
	r.Add(secret, "curto", "{{ref}}")
	forms := []string{
		secret, url.QueryEscape(secret), url.PathEscape(secret),
		base64.StdEncoding.EncodeToString([]byte(secret)), base64.RawURLEncoding.EncodeToString([]byte(secret)),
		JSONString(secret, true), JSONString(secret, false),
	}
	for _, f := range forms {
		if got := r.Text("[" + f + "]"); got != "["+m+"]" {
			t.Errorf("forma %q: %q", f, got)
		}
	}
	if got := r.Text("curto {{ref}}"); got != "curto {{ref}}" {
		t.Errorf("valor curto e referência não são padrão: %q", got)
	}
	// O fim cortado que é começo de um segredo também some.
	if got := r.TextCut(`{"x":"s3nh4 c`); got != `{"x":"`+m {
		t.Errorf("TextCut = %q", got)
	}
	var nilRedactor *Redactor
	if nilRedactor.Text("abc") != "abc" {
		t.Error("o redator nulo devolve o texto como veio")
	}
}

func TestCleanCatchesURLJWTAndBearer(t *testing.T) {
	r := New(m)
	r.Add("valor-conhecido-1")
	got := r.Clean("a valor-conhecido-1 https://h/x?token=abc Authorization: Bearer abcdefgh12345 e eyJhbGciOi.eyJzdWIiOi.xyz")
	for _, leaked := range []string{"valor-conhecido-1", "token=abc", "abcdefgh12345", "eyJhbGciOi"} {
		if strings.Contains(got, leaked) {
			t.Errorf("%q vazou em %q", leaked, got)
		}
	}
}

func TestAuthSecretsIncludesLeftoverParams(t *testing.T) {
	a := collection.Auth{Type: collection.AuthBasic, Username: "ana", Password: "senha-basica"}
	a.SetParam("token", "bearer-antigo")
	got := AuthSecrets(a)
	if !slices.Contains(got, "senha-basica") || !slices.Contains(got, "bearer-antigo") || slices.Contains(got, "ana") {
		t.Errorf("AuthSecrets = %v", got)
	}
	// Tipo desconhecido: todo parâmetro conta.
	d := collection.Auth{Type: "novo"}
	d.SetParam("qualquer", "valor-de-tipo-novo")
	if !slices.Contains(AuthSecrets(d), "valor-de-tipo-novo") {
		t.Error("tipo desconhecido devia contar tudo como segredo")
	}
	// As listas devolvidas são cópias.
	vis := AuthVisibleParams()
	vis[collection.AuthBasic] = append(vis[collection.AuthBasic], "password")
	if slices.Contains(AuthVisibleParams()[collection.AuthBasic], "password") {
		t.Error("alterar a cópia mexeu na política")
	}
}

func TestCollectFromRequest(t *testing.T) {
	r := New(m)
	req := &collection.Request{
		Headers: []shared.KeyValue{{Key: "X-Api-Key", Value: "{{chave}}"}, {Key: "Accept", Value: "application/json"}},
		Body:    collection.Body{Mode: collection.BodyRaw, Raw: `{"senha": "senha-do-login"}`},
		Scripts: script.Scripts{PreRequest: `pm.environment.set("t", "literal-de-script")`},
	}
	expand := func(s string) string { return strings.ReplaceAll(s, "{{chave}}", "chave-resolvida-1") }
	r.AddRequest(req, expand)
	got := r.Text("chave-resolvida-1 senha-do-login literal-de-script application/json")
	if got != m+" "+m+" "+m+" application/json" {
		t.Errorf("coleta = %q", got)
	}
}

func TestResponseSecretsFromExecution(t *testing.T) {
	resp := &execution.Response{
		Request: execution.ExecutedRequest{
			URL: "http://api.exemplo/x?api_key=QUERY-SEGREDO-1&q=parametro-livre",
			Headers: map[string][]string{
				"Authorization": {"Bearer TOKEN-ENVIADO-2"},
				"Cookie":        {"tema=escuro-total; sessao=SESSAO-DO-JAR-3"},
				"X-Comum":       {"valor-publico"},
			},
		},
		Cookies: []execution.ResponseCookie{{Name: "nova", Value: "SESSAO-NOVA-4"}},
	}
	secrets := strings.Join(ResponseSecrets(resp), "\n")
	for _, want := range []string{"Bearer TOKEN-ENVIADO-2", "TOKEN-ENVIADO-2", "SESSAO-DO-JAR-3", "escuro-total", "QUERY-SEGREDO-1", "SESSAO-NOVA-4"} {
		if !strings.Contains(secrets, want) {
			t.Errorf("faltou %q: %q", want, secrets)
		}
	}
	for _, no := range []string{"valor-publico", "parametro-livre"} {
		if strings.Contains(secrets, no) {
			t.Errorf("%q não é segredo: %q", no, secrets)
		}
	}
	r := New(Placeholder)
	r.AddResponse(resp)
	if got := r.Text(`{"id":"SESSAO-DO-JAR-3"}`); got != `{"id":"‹oculto›"}` {
		t.Errorf("AddResponse não registrou o valor do cookie enviado: %s", got)
	}
	if ResponseSecrets(nil) != nil {
		t.Error("resposta nula devolveu segredos")
	}
}
