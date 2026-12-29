package redact

import (
	"strings"
	"testing"
)

// Cada caso usa o marcador VAZOU, que não pode sobrar na saída.

func TestXMLBodyHidesSensitiveElementsAndAttrs(t *testing.T) {
	cases := []struct{ input, want string }{
		{`<r><access_token>VAZOU</access_token><nome>Ana</nome></r>`, `<r><access_token>` + m + `</access_token><nome>Ana</nome></r>`},
		{`<s:Body xmlns:s="urn:x"><ns:Password>VAZOU</ns:Password></s:Body>`, `<s:Body xmlns:s="urn:x"><ns:Password>` + m + `</ns:Password></s:Body>`},
		{`<a token="VAZOU" tipo='web' senha='VAZOU' api_key = "VAZOU" ref="{{t}}"/>`, `<a token="` + m + `" tipo='web' senha='` + m + `' api_key = "` + m + `" ref="{{t}}"/>`},
		{`<a secret=VAZOU id=1>x</a>`, `<a secret=` + m + ` id=1>x</a>`},
		{`<p><password><![CDATA[VAZOU </password> <x>]]></password><id>1</id></p>`, `<p><password>` + m + `</password><id>1</id></p>`},
		{`<p><secret>VAZOU&amp;&#x41;</secret></p>`, `<p><secret>` + m + `</secret></p>`},
		{`<p><credentials><user>VAZOU</user><credentials>VAZOU</credentials></credentials><id>2</id></p>`, `<p><credentials>` + m + `</credentials><id>2</id></p>`},
		{`<p><token>{{token}}</token><token></token><token/></p>`, `<p><token>{{token}}</token><token></token><token/></p>`},
		{`<p><!-- <token> --><a>1</a></p>`, `<p><!-- <token> --><a>1</a></p>`},
		{"\ufeff<?xml version=\"1.0\"?>\n<r><Senha>VAZOU</Senha></r>", "\ufeff<?xml version=\"1.0\"?>\n<r><Senha>" + m + "</Senha></r>"},
		{`<r><token>VAZOU-cortado-sem-fim`, `<r><token>` + m},
		{`<r><a x="1" token="VAZOU-cortado`, `<r><a x="1" token="` + m},
		{`<r>a < b e <token>VAZOU</token></r>`, `<r>a < b e <token>` + m + `</token></r>`},
		// O fechamento considerado é o do mesmo nome local (evita vazar com </x> ou <br>).
		{`<r><token></x>VAZOU</token><id>1</id></r>`, `<r><token>` + m + `</token><id>1</id></r>`},
		{`<r><token><br>VAZOU</token><id>1</id></r>`, `<r><token>` + m + `</token><id>1</id></r>`},
		{`<r><ns:Token>VAZOU</Token><id>1</id></r>`, `<r><ns:Token>` + m + `</Token><id>1</id></r>`},
		// Pares nome/valor do HTML (<input name=... value=...>, <meta name=... content=...>).
		{`<form><input type="hidden" name="csrf_token" value="VAZOU"><input name='q' value='livro'><input type=password value=VAZOU></form>`,
			`<form><input type="hidden" name="csrf_token" value="` + m + `"><input name='q' value='livro'><input type=password value=` + m + `></form>`},
		{`<!DOCTYPE html><head><meta name="csrf-token" content="VAZOU"><meta property="og:title" content="Loja"></head>`,
			`<!DOCTYPE html><head><meta name="csrf-token" content="` + m + `"><meta property="og:title" content="Loja"></head>`},
		{`<input value="VAZOU" id="api_key"/>`, `<input value="` + m + `" id="api_key"/>`},
	}
	for _, c := range cases {
		got, ok := XMLBody(c.input, m)
		if !ok || got != c.want {
			t.Errorf("XMLBody(%q) =\n%q %v, quer\n%q", c.input, got, ok, c.want)
		}
		if strings.Contains(got, "VAZOU") {
			t.Errorf("vazou: %q", got)
		}
	}
	for _, nonXML := range []string{`{"a":1}`, `texto <b>`, `< 5`, ``, `  `} {
		if got, ok := XMLBody(nonXML, m); ok {
			t.Errorf("XMLBody aceitou %q: %q", nonXML, got)
		}
	}
}

func TestTextPairsHidesSensitiveLinePairs(t *testing.T) {
	cases := map[string]string{
		"usuario: ana\npassword: VAZOU\n":                   "usuario: ana\npassword: " + m + "\n",
		"- api_key: VAZOU # x\r\nnome: a\r\n":               "- api_key: " + m + "\r\nnome: a\r\n",
		"[db]\napi_key = VAZOU\nhost = db.local":            "[db]\napi_key = " + m + "\nhost = db.local",
		"export API_TOKEN=VAZOU\nPATH=/bin":                 "export API_TOKEN=" + m + "\nPATH=/bin",
		`"secret": VAZOU`:                                   `"secret": ` + m,
		"Authorization: Token VAZOU\nAccept: */*":           "Authorization: " + m + "\nAccept: */*",
		"auth:\n  user: VAZOU\n\n  value: VAZOU\nnome: ana": "auth:\n  " + m + "\nnome: ana",
		"senha: |\n  VAZOU\n  VAZOU\nfim: 1":                "senha: " + m + "\n  " + m + "\nfim: 1",
		"token: {{token}}\nsenha: \"" + m + "\"":            "token: {{token}}\nsenha: \"" + m + "\"",
		"senha=VAZOU&lembrar=1":                             "senha=VAZOU&lembrar=1", // formulário: é de FormPairs
		"O token: deve ir no header\nnada aqui":             "O token: deve ir no header\nnada aqui",
		"descrição: usa token\ntoken:\nnome: x":             "descrição: usa token\ntoken:\nnome: x",
		// Nome com várias palavras oculta apenas valor de uma palavra; Markdown também conta.
		"Client Secret: VAZOU-1\nAPI Key = VAZOU-2\n":                                       "Client Secret: " + m + "\nAPI Key = " + m + "\n",
		"Access token: deve ir no header":                                                   "Access token: deve ir no header",
		"Sobre o token:\n  - expira em 1h":                                                  "Sobre o token:\n  - expira em 1h",
		"**Password:** VAZOU\n- **api_key**: VAZOU\n`token`: VAZOU\n* **API Key:** VAZOU-3": "**Password:** " + m + "\n- **api_key**: " + m + "\n`token`: " + m + "\n* **API Key:** " + m,
		"**Nota:** veja o token":                                                            "**Nota:** veja o token",
		// Referência entre aspas com vírgula continua visível.
		"{\n  \"key\": \"{{apiKey}}\",\n  \"token\": '{{t}}'\n}": "{\n  \"key\": \"{{apiKey}}\",\n  \"token\": '{{t}}'\n}",
		"Client Secret: \"{{cs}}\",":                             "Client Secret: \"{{cs}}\",",
	}
	for input, want := range cases {
		if got := TextPairs(input, m); got != want {
			t.Errorf("TextPairs(%q) =\n%q, quer\n%q", input, got, want)
		}
	}
}

func TestAuthSchemesQuotedHeadersAndKeysByShape(t *testing.T) {
	cases := []struct {
		f           func(string, string) string
		input, want string
	}{
		{AuthSchemes, `veja o header Authorization: Digest username="ana", response="VAZOU"`, `veja o header Authorization: Digest ` + m},
		{AuthSchemes, `{"h":"Authorization: Token VAZOU123","n":1}`, `{"h":"Authorization: Token ` + m + `","n":1}`},
		{AuthSchemes, `{"h":"proxy-authorization: AWS4-HMAC-SHA256 Credential=VAZOU, Signature=VAZOU"}`, `{"h":"proxy-authorization: AWS4-HMAC-SHA256 ` + m + `"}`},
		{AuthSchemes, `/cb?authorization=abc&p=2`, `/cb?authorization=abc&p=2`},
		{AuthSchemes, `Authorization: {{auth}}`, `Authorization: {{auth}}`},
		{AuthSchemes, `Authorization: VAZOUsemesquema`, `Authorization: ` + m},
		{AuthSchemes, `use Token VAZOU22abcdefghij aqui`, `use Token ` + m + ` aqui`},
		{AuthSchemes, `o token expirado e o Token renovado`, `o token expirado e o Token renovado`},
		{QuotedHeaders, `curl -H 'X-Api-Key: VAZOU' -H "Authorization: Basic VAZOU" -H 'Accept: x'`, `curl -H 'X-Api-Key: ` + m + `' -H "Authorization: ` + m + `" -H 'Accept: x'`},
		{QuotedHeaders, `{"senha":"x","a":"b: c"}`, `{"senha":"x","a":"b: c"}`},
		{AnthropicKeys, `chave sk-ant-api03-VAZOU_abc-123 e sk-ant-oat01-VAZOUVAZOU.`, `chave ` + m + ` e ` + m + `.`},
		{AnthropicKeys, `task-ant-x e sk-ant-`, `task-ant-x e sk-ant-`},
		{OpenAIKeys, `chave sk-proj-VAZOU_abc-1234567890XYZ e sk-VAZOU0123456789abcdefg.`, `chave ` + m + ` e ` + m + `.`},
		{OpenAIKeys, `"sk-svcacct-VAZOU-0123456789abcdef"`, `"` + m + `"`},
		{OpenAIKeys, `o pacote sk-learn-compatible-models-and-tools e task-proj-abcdefghij0123456789`, `o pacote sk-learn-compatible-models-and-tools e task-proj-abcdefghij0123456789`},
		{OpenAIKeys, `curta sk-abc123 e sk-`, `curta sk-abc123 e sk-`},
		{OpenAIKeys, `só dígitos sk-01234567890123456789012`, `só dígitos sk-01234567890123456789012`},
		{GeminiKeys, `chave AIzaSyD-VAZOU_abc1234567890XYZ_99 e curta AIza123.`, `chave ` + m + ` e curta AIza123.`},
		{GeminiKeys, `"AIzaSyB0123456789abcdefghijklmnop"`, `"` + m + `"`},
	}
	for _, c := range cases {
		if got := c.f(c.input, m); got != c.want {
			t.Errorf("(%q) =\n%q, quer\n%q", c.input, got, c.want)
		}
	}
}

// O caminho do MCP (Clean) não muda: Token e Digest continuam fora do padrão
// dele, e as regras novas só valem para quem as chama.
func TestCleanKeepsBearerAndBasicOnly(t *testing.T) {
	r := New(m)
	input := "Authorization: Token abcdefgh12345678 e sk-ant-api03-abcdefgh"
	if got := r.Clean(input); got != input {
		t.Errorf("Clean mudou: %q", got)
	}
}

func TestCleanJSONCleansEmbeddedJSONString(t *testing.T) {
	input := `{"statusCode":200,"body":"{\"access_token\":\"VAZOU\",\"n\":1}","texto":"{nao é json}","lista":"[{\"senha\":\"VAZOU\"}]"}`
	want := `{"statusCode":200,"body":"{\"access_token\":\"` + m + `\",\"n\":1}","texto":"{nao é json}","lista":"[{\"senha\":\"` + m + `\"}]"}`
	got, ok := CleanJSON(input, m)
	if !ok || got != want {
		t.Errorf("CleanJSON =\n%s %v\nquer\n%s", got, ok, want)
	}
	// Dentro de outra string, de novo.
	nested := `{"a":"{\"b\":\"{\\\"token\\\":\\\"VAZOU\\\"}\"}"}`
	if got, ok := CleanJSON(nested, m); !ok || strings.Contains(got, "VAZOU") {
		t.Errorf("CleanJSON(nested) = %s %v", got, ok)
	}
	// Uma string que aninha além do teto vira a marca, sem derrubar o resto.
	deep := `{"ok":1,"x":"` + strings.Repeat("[", 100) + `\"VAZOU\"` + strings.Repeat("]", 100) + `"}`
	if got, ok := CleanJSON(deep, m); !ok || got != `{"ok":1,"x":"`+m+`"}` {
		t.Errorf("CleanJSON(deep) = %s %v", got, ok)
	}
	// JSON embutido com texto extra, truncado ou com erro parcial.
	for input, want := range map[string]string{
		`{"msg":"{\"access_token\":\"VAZOU\",\"n\":1} recebido"}`:                `{"msg":"{\"access_token\":\"` + m + `\",\"n\":1} recebido"}`,
		`{"msg":"{\"auth\":{\"v\":\"VAZOU\"}} e {\"senha\":\"VAZOU\"}"}`:         `{"msg":"{\"auth\":\"` + m + `\"} e {\"senha\":\"` + m + `\"}"}`,
		`{"preview":"{\"auth\":{\"v\":\"VAZOU\"},\"exp\":3600,\"scope\":\"a b"}`: `{"preview":"{\"auth\":\"` + m + `\",\"exp\":3600,\"scope\":"}`,
		`{"x":"{\"password\":\"VAZOU\", id: {{id}}}"}`:                           `{"x":"{\"password\":\"` + m + `\", id: {{id}}}"}`,
		`{"texto":"[INFO] pronto"}`:                                              `{"texto":"[INFO] pronto"}`,
	} {
		got, ok := CleanJSON(input, m)
		if !ok || got != want || strings.Contains(got, "VAZOU") {
			t.Errorf("CleanJSON(%s) =\n%s %v, quer\n%s", input, got, ok, want)
		}
	}
}
