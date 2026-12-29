package curl

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// mustParse roda Parse e falha o teste se o comando não for aceito.
func mustParse(t *testing.T, command string) (collection.Request, []string) {
	t.Helper()
	req, warns, err := Parse(command)
	if err != nil {
		t.Fatalf("Parse(%q): %v", command, err)
	}
	return req, warns
}

// formatKVs escreve uma lista de pares numa linha só, para comparar de uma vez:
// `A: 1 | B: 2`.
func formatKVs(kvs []shared.KeyValue) string {
	parts := make([]string, len(kvs))
	for i, kv := range kvs {
		parts[i] = kv.Key + ": " + kv.Value
		if !kv.Enabled {
			parts[i] += " (desligado)"
		}
	}
	return strings.Join(parts, " | ")
}

// formatFields faz o mesmo com os campos de um formulário. Campo de arquivo aparece
// como `nome=@`, e o tipo da parte entre colchetes.
func formatFields(b collection.Body) string {
	parts := make([]string, len(b.Fields))
	for i, f := range b.Fields {
		parts[i] = f.Key + "=" + f.Value
		if f.IsFile() {
			parts[i] = f.Key + "=@"
		}
		if f.ContentType != "" {
			parts[i] += " [" + f.ContentType + "]"
		}
	}
	return strings.Join(parts, " | ")
}

func hasWarning(warns []string, substr string) bool {
	for _, w := range warns {
		if strings.Contains(w, substr) {
			return true
		}
	}
	return false
}

func assertWarning(t *testing.T, warns []string, substr string) {
	t.Helper()
	if !hasWarning(warns, substr) {
		t.Errorf("faltou um aviso com %q; avisos: %q", substr, warns)
	}
}

func assertNoWarnings(t *testing.T, warns []string) {
	t.Helper()
	if len(warns) != 0 {
		t.Errorf("não era para haver avisos: %q", warns)
	}
}

func TestParseSimplest(t *testing.T) {
	req, warns := mustParse(t, "curl https://api.exemplo.test/v1/pedidos?pagina=2")
	assertNoWarnings(t, warns)

	if req.Method != "GET" || req.URL != "https://api.exemplo.test/v1/pedidos?pagina=2" {
		t.Errorf("método e URL = %s %s", req.Method, req.URL)
	}
	if req.Name != "api.exemplo.test/v1/pedidos" {
		t.Errorf("nome = %q", req.Name)
	}
	if req.Body.Mode != collection.BodyNone {
		t.Errorf("corpo = %+v", req.Body)
	}
	// Sem credenciais no comando, a requisição herda a da coleção em que for
	// salva, como qualquer requisição nova.
	if req.Auth.Type != collection.AuthInherit {
		t.Errorf("auth = %+v", req.Auth)
	}
	if req.Options != (collection.RequestOptions{}) {
		t.Errorf("opções = %+v: o que o comando não disse fica por conta da coleção", req.Options)
	}
	// A interface percorre estas listas; nula, ela quebraria.
	if req.Headers == nil || req.Query == nil || req.Cookies == nil || req.PathVariables == nil || req.Examples == nil {
		t.Errorf("alguma lista veio nula: %+v", req)
	}
	// A query fica na URL: a interface espelha os dois lados ao abrir.
	if len(req.Query) != 0 {
		t.Errorf("query = %v", req.Query)
	}
}

// Casos de exemplo comuns de comandos cURL (POST, formulário, query, etc.).
func TestParsePostmanExamples(t *testing.T) {
	t.Run("POST com JSON e basic", func(t *testing.T) {
		req, warns := mustParse(t, "curl -X POST 'https://api.exemplo.test/v1/pedidos?debug=1' \\\n"+
			"  -H 'Content-Type: application/json' -H 'X-Trace: abc' \\\n"+
			"  -u ana:segredo --data-raw '{\"item\": 42}'")
		assertNoWarnings(t, warns)
		if req.Method != "POST" || req.URL != "https://api.exemplo.test/v1/pedidos?debug=1" {
			t.Errorf("%s %s", req.Method, req.URL)
		}
		if got := formatKVs(req.Headers); got != "Content-Type: application/json | X-Trace: abc" {
			t.Errorf("headers = %s", got)
		}
		if req.Body.Mode != collection.BodyRaw || req.Body.RawType != "json" || req.Body.Raw != `{"item": 42}` {
			t.Errorf("corpo = %+v", req.Body)
		}
		if req.Auth.Type != collection.AuthBasic || req.Auth.Username != "ana" || req.Auth.Password != "segredo" {
			t.Errorf("auth = %+v", req.Auth)
		}
	})

	t.Run("dados sem tipo viram formulário, e o & separa", func(t *testing.T) {
		req, _ := mustParse(t, "curl https://api.exemplo.test/login -d 'user=ana' -d 'senha=a b&c'")
		if req.Method != "POST" || req.Body.Mode != collection.BodyForm {
			t.Fatalf("%s, corpo %+v", req.Method, req.Body)
		}
		if got := formatFields(req.Body); got != "user=ana | senha=a b | c=" {
			t.Errorf("campos = %s", got)
		}
	})

	t.Run("-G leva os dados para a query", func(t *testing.T) {
		req, _ := mustParse(t, "curl -G https://api.exemplo.test/busca -d q=go -d page=2")
		if req.Method != "GET" || req.URL != "https://api.exemplo.test/busca?q=go&page=2" || req.Body.Mode != collection.BodyNone {
			t.Errorf("%s %s, corpo %+v", req.Method, req.URL, req.Body)
		}
	})

	t.Run("formulário com arquivo", func(t *testing.T) {
		req, warns := mustParse(t, "curl -F 'foto=@/tmp/a.png;type=image/png' -F nome=Ana https://api.exemplo.test/up")
		if req.Method != "POST" || req.Body.Mode != collection.BodyMultipart {
			t.Fatalf("%s, corpo %+v", req.Method, req.Body)
		}
		if got := formatFields(req.Body); got != "foto=@ [image/png] | nome=Ana" {
			t.Errorf("campos = %s", got)
		}
		if req.Body.Fields[0].FileID != "" {
			t.Errorf("o campo de arquivo nasce sem arquivo: %+v", req.Body.Fields[0])
		}
		assertWarning(t, warns, `"/tmp/a.png"`)
	})

	t.Run("opções com argumento não tomam o lugar da URL", func(t *testing.T) {
		// No Postman, `10` e `saida.json` sobram como palavras soltas e a
		// importação falha ou escolhe a palavra errada.
		req, warns := mustParse(t, "curl -L -k -m 10 -o saida.json https://api.exemplo.test/x")
		assertNoWarnings(t, warns)
		if req.URL != "https://api.exemplo.test/x" {
			t.Errorf("URL = %q", req.URL)
		}
		o := req.Options
		if o.FollowRedirects == nil || !*o.FollowRedirects || o.SkipTLSVerify == nil || !*o.SkipTLSVerify ||
			o.TimeoutSeconds == nil || *o.TimeoutSeconds != 10 {
			t.Errorf("opções = %+v", o)
		}
	})
}

func TestParseMethod(t *testing.T) {
	cases := []struct {
		command string
		want    string
	}{
		{"curl http://x.test", "GET"},
		{"curl -X PATCH http://x.test", "PATCH"},
		{"curl -XPOST http://x.test", "POST"},
		{"curl --request delete http://x.test", "DELETE"},
		{"curl --request=PUT http://x.test", "PUT"},
		{"curl -X PROPFIND http://x.test", "PROPFIND"},
		{"curl -d a=1 http://x.test", "POST"},
		{"curl --data-raw '{}' http://x.test", "POST"},
		{"curl --json '{}' http://x.test", "POST"},
		{"curl -F a=1 http://x.test", "POST"},
		{"curl --form-string a=1 http://x.test", "POST"},
		{"curl -I http://x.test", "HEAD"},
		{"curl --head http://x.test", "HEAD"},
		{"curl -G -d a=1 http://x.test", "GET"},
		{"curl -I -G -d a=1 http://x.test", "HEAD"},
		{"curl -T arquivo.bin http://x.test", "PUT"},
		// -X vence qualquer dedução.
		{"curl -X GET -d '{\"q\":1}' -H 'Content-Type: application/json' http://x.test/_search", "GET"},
		{"curl -X PUT -d a=1 http://x.test", "PUT"},
		{"curl -X POST -T arquivo.bin http://x.test", "POST"},
	}
	for _, c := range cases {
		req, _ := mustParse(t, c.command)
		if req.Method != c.want {
			t.Errorf("%s\n  método = %s, quer %s", c.command, req.Method, c.want)
		}
	}

	t.Run("método inválido é ignorado com aviso", func(t *testing.T) {
		req, warns := mustParse(t, "curl -X 'GE T' -d a=1 http://x.test")
		if req.Method != "POST" {
			t.Errorf("método = %s", req.Method)
		}
		assertWarning(t, warns, "método")
	})
	t.Run("HEAD com dados avisa", func(t *testing.T) {
		req, warns := mustParse(t, "curl -I -d a=1 http://x.test")
		if req.Method != "HEAD" {
			t.Errorf("método = %s", req.Method)
		}
		assertWarning(t, warns, "HEAD")
	})
}

func TestParseHeaders(t *testing.T) {
	t.Run("ordem, espaços e repetidos", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://x.test -H 'B: 2' -H 'a:1' --header 'B:  3  ' -H'C: x: y'")
		assertNoWarnings(t, warns)
		if got := formatKVs(req.Headers); got != "B: 2 | a: 1 | B: 3 | C: x: y" {
			t.Errorf("headers = %s", got)
		}
	})
	t.Run("header de valor vazio", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://x.test -H 'X-Vazio;'")
		assertNoWarnings(t, warns)
		if got := formatKVs(req.Headers); got != "X-Vazio: " {
			t.Errorf("headers = %q", got)
		}
	})
	t.Run("header sem valor pede ao curl para não enviar", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://x.test -H 'Accept:' -H 'B: 2'")
		if got := formatKVs(req.Headers); got != "B: 2" {
			t.Errorf("headers = %q", got)
		}
		assertWarning(t, warns, "Accept")
	})
	t.Run("o que não é header", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://x.test -H 'sem dois pontos' -H ':authority: x.test' -H 'no me: x' -H @headers.txt")
		if len(req.Headers) != 0 {
			t.Errorf("headers = %q", formatKVs(req.Headers))
		}
		assertWarning(t, warns, "sem dois-pontos")
		assertWarning(t, warns, "pseudo-headers")
		assertWarning(t, warns, "nome de header inválido")
		assertWarning(t, warns, `"headers.txt"`)
	})
	t.Run("atalhos", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://x.test -A 'agente/1.0' -e 'http://origem.test/;auto' -r 0-99")
		assertNoWarnings(t, warns)
		if got := formatKVs(req.Headers); got != "User-Agent: agente/1.0 | Referer: http://origem.test/ | Range: bytes=0-99" {
			t.Errorf("headers = %s", got)
		}
	})
	t.Run("-H vence o atalho", func(t *testing.T) {
		req, _ := mustParse(t, "curl http://x.test -A 'do atalho' -H 'user-agent: do header' --referer http://a.test -H 'Referer: http://b.test'")
		if got := formatKVs(req.Headers); got != "user-agent: do header | Referer: http://b.test" {
			t.Errorf("headers = %s", got)
		}
	})
	t.Run("Accept-Encoding e --compressed são descartados", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://x.test -H 'accept-encoding: gzip, deflate, br' -H 'A: 1' --compressed")
		if got := formatKVs(req.Headers); got != "A: 1" {
			t.Errorf("headers = %s", got)
		}
		assertWarning(t, warns, "Accept-Encoding")
		assertWarning(t, warns, "--compressed")
	})
	t.Run("Content-Length é calculado no envio", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://x.test -H 'Content-Length: 3' -H 'Content-Type: text/plain' -d abc")
		if got := formatKVs(req.Headers); got != "Content-Type: text/plain" {
			t.Errorf("headers = %s", got)
		}
		assertWarning(t, warns, "Content-Length")
	})
	t.Run("quebra de linha no valor", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://x.test -H $'X-A: um\\r\\nX-Injetado: dois'")
		if got := formatKVs(req.Headers); got != "X-A: um X-Injetado: dois" {
			t.Errorf("headers = %q", got)
		}
		assertWarning(t, warns, "quebra de linha")
	})
}

func TestParseCookies(t *testing.T) {
	t.Run("-b com pares", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://x.test -b 'sid=abc; tema=escuro' --cookie 'x=1=2'")
		assertNoWarnings(t, warns)
		if got := formatKVs(req.Cookies); got != "sid: abc | tema: escuro | x: 1=2" {
			t.Errorf("cookies = %s", got)
		}
		if len(req.Headers) != 0 {
			t.Errorf("headers = %s", formatKVs(req.Headers))
		}
	})
	t.Run("header Cookie vira a lista", func(t *testing.T) {
		req, _ := mustParse(t, "curl http://x.test -H 'cookie: sid=abc; tema=escuro' -H 'A: 1'")
		if got := formatKVs(req.Cookies); got != "sid: abc | tema: escuro" {
			t.Errorf("cookies = %s", got)
		}
		if got := formatKVs(req.Headers); got != "A: 1" {
			t.Errorf("headers = %s", got)
		}
	})
	t.Run("header Cookie com par sem = fica como header", func(t *testing.T) {
		req, _ := mustParse(t, "curl http://x.test -H 'Cookie: sid=abc; marcado'")
		if len(req.Cookies) != 0 || formatKVs(req.Headers) != "Cookie: sid=abc; marcado" {
			t.Errorf("cookies = %s; headers = %s", formatKVs(req.Cookies), formatKVs(req.Headers))
		}
	})
	t.Run("-b sem = é arquivo, e não é lido", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://x.test -b cookies.txt -c cookies.txt")
		if len(req.Cookies) != 0 {
			t.Errorf("cookies = %s", formatKVs(req.Cookies))
		}
		assertWarning(t, warns, "arquivo de cookies")
	})
}

func TestParseBody(t *testing.T) {
	cases := []struct {
		name    string
		command string
		mode    string
		rawType string // RawType
		raw     string
		fields  string
		headers string
		warn    string
	}{
		{
			name:    "formulário simples",
			command: "curl http://x.test -d 'a=1&b=dois'",
			mode:    collection.BodyForm, fields: "a=1 | b=dois",
		},
		{
			name:    "formulário é decodificado, porque o envio codifica de novo",
			command: "curl http://x.test -d 'nome=Ana+Maria&cidade=S%C3%A3o%20Paulo&a%26b=1%3D2'",
			mode:    collection.BodyForm, fields: "nome=Ana Maria | cidade=São Paulo | a&b=1=2",
		},
		{
			name:    "tipo de formulário escrito no comando",
			command: "curl http://x.test -H 'Content-Type: application/x-www-form-urlencoded; charset=UTF-8' --data-raw 'a=1'",
			mode:    collection.BodyForm, fields: "a=1",
			headers: "Content-Type: application/x-www-form-urlencoded; charset=UTF-8",
		},
		{
			name:    "--data-urlencode guarda o conteúdo sem decodificar",
			command: "curl http://x.test -d a=1 --data-urlencode 'b=x y&z%20' --data-urlencode 'nome%20do%20campo=v' --data-urlencode '=só valor'",
			mode:    collection.BodyForm, fields: "a=1 | b=x y&z%20 | nome do campo=v | só valor=",
		},
		{
			name:    "chave sem valor num formulário",
			command: "curl http://x.test -d 'a=1&marcado'",
			mode:    collection.BodyForm, fields: "a=1 | marcado=",
		},
		{
			name:    "JSON sem tipo vai cru, com o tipo que o curl mandaria",
			command: `curl http://x.test -d '{"a": "b=c&d"}'`,
			mode:    collection.BodyRaw, rawType: "json", raw: `{"a": "b=c&d"}`,
			headers: "Content-Type: application/x-www-form-urlencoded",
			warn:    "sem dizer o tipo",
		},
		{
			name:    "texto sem = não é formulário",
			command: "curl http://x.test -d 'um texto qualquer'",
			mode:    collection.BodyRaw, rawType: "text", raw: "um texto qualquer",
			headers: "Content-Type: application/x-www-form-urlencoded",
			warn:    "sem dizer o tipo",
		},
		{
			name:    "% que não é código não é formulário",
			command: "curl http://x.test -d 'desconto=100%&x=1'",
			mode:    collection.BodyRaw, rawType: "text", raw: "desconto=100%&x=1",
			headers: "Content-Type: application/x-www-form-urlencoded",
		},
		{
			name:    "XML sem tipo",
			command: "curl http://x.test -d '<a b=\"1\"/>'",
			mode:    collection.BodyRaw, rawType: "xml", raw: `<a b="1"/>`,
			headers: "Content-Type: application/x-www-form-urlencoded",
		},
		{
			name:    "JSON com o tipo certo",
			command: `curl http://x.test -H 'content-type: application/json; charset=utf-8' -d '{"a":1}'`,
			mode:    collection.BodyRaw, rawType: "json", raw: `{"a":1}`,
			headers: "content-type: application/json; charset=utf-8",
		},
		{
			name:    "tipos derivados de JSON e de XML",
			command: `curl http://x.test -H 'Content-Type: application/problem+json' -d '{}'`,
			mode:    collection.BodyRaw, rawType: "json", raw: `{}`,
			headers: "Content-Type: application/problem+json",
		},
		{
			name:    "XML",
			command: `curl http://x.test -H 'Content-Type: text/xml' -d '<a/>'`,
			mode:    collection.BodyRaw, rawType: "xml", raw: `<a/>`, headers: "Content-Type: text/xml",
		},
		{
			name:    "HTML",
			command: `curl http://x.test -H 'Content-Type: text/html' -d '<p>oi</p>'`,
			mode:    collection.BodyRaw, rawType: "html", raw: `<p>oi</p>`, headers: "Content-Type: text/html",
		},
		{
			name:    "texto com tipo próprio fica como texto",
			command: `curl http://x.test -H 'Content-Type: text/csv' --data-binary $'a,b\n1,2\n'`,
			mode:    collection.BodyRaw, rawType: "text", raw: "a,b\n1,2\n", headers: "Content-Type: text/csv",
		},
		{
			name:    "vários -d com tipo JSON são unidos com &",
			command: `curl http://x.test -H 'Content-Type: text/plain' -d um -d dois --data-raw '@tres'`,
			mode:    collection.BodyRaw, rawType: "text", raw: "um&dois&@tres", headers: "Content-Type: text/plain",
		},
		{
			name:    "--json",
			command: `curl http://x.test --json '{"a":1}'`,
			mode:    collection.BodyRaw, rawType: "json", raw: `{"a":1}`,
			headers: "Content-Type: application/json | Accept: application/json",
		},
		{
			name:    "--json repetido é concatenado sem &",
			command: `curl http://x.test --json '{"a":' --json '1}' -H 'Accept: */*'`,
			mode:    collection.BodyRaw, rawType: "json", raw: `{"a":1}`,
			headers: "Accept: */* | Content-Type: application/json",
		},
		{
			name:    "corpo vazio",
			command: `curl http://x.test -X POST -d ''`,
			mode:    collection.BodyRaw, rawType: "text", raw: "",
			headers: "Content-Type: application/x-www-form-urlencoded",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, warns := mustParse(t, c.command)
			if req.Body.Mode != c.mode {
				t.Fatalf("modo = %q, quer %q (corpo %+v)", req.Body.Mode, c.mode, req.Body)
			}
			if req.Body.RawType != c.rawType || req.Body.Raw != c.raw {
				t.Errorf("cru = %q (%s), quer %q (%s)", req.Body.Raw, req.Body.RawType, c.raw, c.rawType)
			}
			if got := formatFields(req.Body); got != c.fields {
				t.Errorf("campos = %s, quer %s", got, c.fields)
			}
			if got := formatKVs(req.Headers); got != c.headers {
				t.Errorf("headers = %s, quer %s", got, c.headers)
			}
			if c.warn != "" {
				assertWarning(t, warns, c.warn)
			} else if c.headers == "" || !strings.Contains(c.headers, "x-www-form-urlencoded") {
				assertNoWarnings(t, warns)
			}
		})
	}
}

func TestParseGet(t *testing.T) {
	cases := []struct {
		command string
		url     string
	}{
		{"curl -G http://x.test/busca -d q=go", "http://x.test/busca?q=go"},
		{"curl -G 'http://x.test/busca?z=9' -d q=go -d p=2", "http://x.test/busca?z=9&q=go&p=2"},
		{"curl -G 'http://x.test/busca?' -d q=go", "http://x.test/busca?q=go"},
		{"curl -G 'http://x.test/busca#topo' -d q=go", "http://x.test/busca?q=go#topo"},
		// O curl codifica o conteúdo de --data-urlencode; o nome vai como está.
		{"curl --get http://x.test/busca --data-urlencode 'q=a b&c/ç' --data-urlencode 'solto x'", "http://x.test/busca?q=a+b%26c%2F%C3%A7&solto+x"},
		{"curl -G http://x.test/busca -d 'a=1&b=2' --data-raw c=3", "http://x.test/busca?a=1&b=2&c=3"},
		{"curl http://x.test/busca --url-query 'q=a b' --url-query '+cru=1&x'", "http://x.test/busca?q=a+b&cru=1&x"},
		{"curl -G http://x.test/busca", "http://x.test/busca"},
	}
	for _, c := range cases {
		req, _ := mustParse(t, c.command)
		if req.URL != c.url {
			t.Errorf("%s\n  URL = %s\n  quer  %s", c.command, req.URL, c.url)
		}
		if req.Body.Mode != collection.BodyNone {
			t.Errorf("%s: sobrou corpo %+v", c.command, req.Body)
		}
	}
}

func TestParseMultipart(t *testing.T) {
	t.Run("texto, tipo da parte e aspas", func(t *testing.T) {
		req, warns := mustParse(t, `curl http://x.test -F nome=Ana -F 'doc={"a":1};type=application/json' `+
			`-F 'frase="a; b, \"c\"";type=text/plain;charset=utf-8' -F 'cortado=a;b' -F 'vazio='`)
		assertNoWarnings(t, warns)
		want := `nome=Ana | doc={"a":1} [application/json] | frase=a; b, "c" [text/plain;charset=utf-8] | cortado=a | vazio=`
		if got := formatFields(req.Body); got != want {
			t.Errorf("campos = %s\n   quer  %s", got, want)
		}
	})
	t.Run("--form-string não interpreta nada", func(t *testing.T) {
		req, warns := mustParse(t, `curl http://x.test --form-string 'a=@/etc/passwd' --form-string 'b=<x;type=y'`)
		assertNoWarnings(t, warns)
		if got := formatFields(req.Body); got != "a=@/etc/passwd | b=<x;type=y" {
			t.Errorf("campos = %s", got)
		}
	})
	t.Run("arquivos nunca são lidos", func(t *testing.T) {
		req, warns := mustParse(t, `curl http://x.test -F 'foto=@"/tmp/minha foto, final;v2.png";type=image/png;filename=f.png' `+
			`-F 'nota=<nota.txt' -F 'varios=@a.txt,b.txt'`)
		if got := formatFields(req.Body); got != "foto=@ [image/png] | nota= | varios=@" {
			t.Errorf("campos = %s", got)
		}
		if got := req.Body.Fields[0].Description; got != "arquivo original: /tmp/minha foto, final;v2.png" {
			t.Errorf("descrição = %q", got)
		}
		assertWarning(t, warns, `"/tmp/minha foto, final;v2.png"`)
		assertWarning(t, warns, `"nota.txt"`)
		assertWarning(t, warns, "mais de um arquivo")
	})
	t.Run("o Content-Type do comando sai: o boundary é do envio", func(t *testing.T) {
		req, _ := mustParse(t, `curl http://x.test -H 'Content-Type: multipart/form-data; boundary=xyz' -H 'A: 1' -F a=1`)
		if got := formatKVs(req.Headers); got != "A: 1" {
			t.Errorf("headers = %s", got)
		}
	})
	t.Run("-F sem =", func(t *testing.T) {
		req, warns := mustParse(t, `curl http://x.test -F solto -F a=1`)
		if got := formatFields(req.Body); got != "a=1" {
			t.Errorf("campos = %s", got)
		}
		assertWarning(t, warns, "sem `=`")
	})
	t.Run("multipart já montado, como o navegador copia", func(t *testing.T) {
		req, warns := mustParse(t, "curl 'http://x.test/up' "+
			"-H 'content-type: multipart/form-data; boundary=----WebKitFormBoundaryAbC123' "+
			`--data-raw $'------WebKitFormBoundaryAbC123\r\nContent-Disposition: form-data; name="titulo"\r\n\r\nrelatório\r\n`+
			`------WebKitFormBoundaryAbC123\r\nContent-Disposition: form-data; name="anexo"; filename="nota.txt"\r\nContent-Type: text/plain\r\n\r\nconteúdo secreto\r\n`+
			`------WebKitFormBoundaryAbC123--\r\n'`)
		if req.Body.Mode != collection.BodyMultipart {
			t.Fatalf("corpo = %+v", req.Body)
		}
		if got := formatFields(req.Body); got != "titulo=relatório | anexo=@ [text/plain]" {
			t.Errorf("campos = %s", got)
		}
		if len(req.Headers) != 0 {
			t.Errorf("headers = %s", formatKVs(req.Headers))
		}
		assertWarning(t, warns, `"nota.txt"`)
		if strings.Contains(req.Body.Raw, "secreto") {
			t.Error("o conteúdo do arquivo não deveria ficar no corpo")
		}
	})
	t.Run("multipart quebrado fica cru", func(t *testing.T) {
		req, _ := mustParse(t, "curl http://x.test -H 'Content-Type: multipart/form-data; boundary=abc' --data-raw 'isto não é multipart'")
		if req.Body.Mode != collection.BodyRaw || req.Body.Raw != "isto não é multipart" {
			t.Errorf("corpo = %+v", req.Body)
		}
	})
}

func TestParseGraphQL(t *testing.T) {
	t.Run("operação com variáveis", func(t *testing.T) {
		req, warns := mustParse(t, `curl https://api.exemplo.test/graphql -H 'Content-Type: application/json' `+
			`--data-raw '{"query":"query P($id: ID!) { pedido(id: $id) { total } }","variables":{"id": 42},"operationName":"P"}'`)
		assertNoWarnings(t, warns)
		if req.Body.Mode != collection.BodyGraphQL || req.Body.GraphQL == nil {
			t.Fatalf("corpo = %+v", req.Body)
		}
		g := req.Body.GraphQL
		if g.Query != "query P($id: ID!) { pedido(id: $id) { total } }" || g.Variables != `{"id": 42}` || g.OperationName != "P" {
			t.Errorf("GraphQL = %+v", g)
		}
	})
	t.Run("só a consulta, na forma curta", func(t *testing.T) {
		req, _ := mustParse(t, `curl https://api.exemplo.test/graphql -H 'Content-Type: application/json' -d '{"query":"{ eu { nome } }","variables":null}'`)
		if req.Body.Mode != collection.BodyGraphQL || req.Body.GraphQL.Query != "{ eu { nome } }" || req.Body.GraphQL.Variables != "" {
			t.Errorf("corpo = %+v", req.Body.GraphQL)
		}
	})
	notGraphQL := []string{
		// Corpo de API de busca: tem `query`, mas não é GraphQL.
		`{"query":"sapatos"}`,
		`{"query":"{ eu { nome } }","pagina":1}`,
		`{"query":{"match_all":{}}}`,
		`{"query":"{ a }","variables":"texto"}`,
		`[{"query":"{ a }"}]`,
	}
	for _, body := range notGraphQL {
		req, _ := mustParse(t, "curl https://api.exemplo.test/busca -H 'Content-Type: application/json' -d '"+body+"'")
		if req.Body.Mode != collection.BodyRaw || req.Body.Raw != body {
			t.Errorf("%s não é GraphQL: corpo = %+v", body, req.Body)
		}
	}
	t.Run("sem o Content-Type de JSON não é GraphQL", func(t *testing.T) {
		req, _ := mustParse(t, `curl https://api.exemplo.test/graphql -H 'Content-Type: text/plain' -d '{"query":"{ a }"}'`)
		if req.Body.Mode != collection.BodyRaw {
			t.Errorf("corpo = %+v", req.Body)
		}
	})
}

func TestParseAuth(t *testing.T) {
	cases := []struct {
		name    string
		command string
		want    collection.Auth
		headers string
		warn    string
	}{
		{name: "sem credenciais", command: "curl http://x.test", want: collection.Auth{Type: collection.AuthInherit}},
		{name: "basic", command: "curl http://x.test -u ana:segredo",
			want: collection.Auth{Type: collection.AuthBasic, Username: "ana", Password: "segredo"}},
		{name: "a senha pode ter dois-pontos", command: "curl http://x.test --user 'ana:se:gre:do'",
			want: collection.Auth{Type: collection.AuthBasic, Username: "ana", Password: "se:gre:do"}},
		{name: "só o usuário", command: "curl http://x.test -u ana",
			want: collection.Auth{Type: collection.AuthBasic, Username: "ana"}},
		{name: "--basic explícito", command: "curl http://x.test --basic -u ana:x",
			want: collection.Auth{Type: collection.AuthBasic, Username: "ana", Password: "x"}},
		{name: "digest", command: "curl http://x.test --digest -u ana:x",
			want: collection.Auth{Type: collection.AuthDigest, Username: "ana", Password: "x"}},
		{name: "ntlm", command: `curl http://x.test --ntlm -u 'EMPRESA\ana:x'`,
			want: collection.Auth{Type: collection.AuthNTLM, Username: `EMPRESA\ana`, Password: "x"}},
		{name: "anyauth vira basic, com aviso", command: "curl http://x.test --anyauth -u ana:x",
			want: collection.Auth{Type: collection.AuthBasic, Username: "ana", Password: "x"}, warn: "--anyauth"},
		{name: "negotiate não é suportado", command: "curl http://x.test --negotiate -u :",
			want: collection.Auth{Type: collection.AuthInherit}, warn: "Negotiate"},
		{name: "--oauth2-bearer", command: "curl http://x.test --oauth2-bearer tok.en-123",
			want: collection.Auth{Type: collection.AuthBearer, Token: "tok.en-123"}},
		{name: "header Bearer vira autenticação", command: "curl http://x.test -H 'authorization: bearer tok.en-123' -H 'A: 1'",
			want: collection.Auth{Type: collection.AuthBearer, Token: "tok.en-123"}, headers: "A: 1"},
		{name: "header Basic é aberto", command: "curl http://x.test -H 'Authorization: Basic YW5hOnNlZ3JlZG8='",
			want: collection.Auth{Type: collection.AuthBasic, Username: "ana", Password: "segredo"}},
		{name: "header Basic que não se deixa abrir fica como header",
			command: "curl http://x.test -H 'Authorization: Basic ###'",
			want:    collection.Auth{Type: collection.AuthNone}, headers: "Authorization: Basic ###"},
		{name: "outro esquema fica como header, e nada herda por cima dele",
			command: "curl http://x.test -H 'Authorization: Token abc123'",
			want:    collection.Auth{Type: collection.AuthNone}, headers: "Authorization: Token abc123"},
		{name: "o header vence -u, como no curl",
			command: "curl http://x.test -u ana:x -H 'Authorization: Bearer tok'",
			want:    collection.Auth{Type: collection.AuthBearer, Token: "tok"}, warn: "o curl manda o header"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, warns := mustParse(t, c.command)
			if req.Auth.Type != c.want.Type || req.Auth.Username != c.want.Username ||
				req.Auth.Password != c.want.Password || req.Auth.Token != c.want.Token {
				t.Errorf("auth = %+v, quer %+v", req.Auth, c.want)
			}
			if got := formatKVs(req.Headers); got != c.headers {
				t.Errorf("headers = %s, quer %s", got, c.headers)
			}
			if c.warn != "" {
				assertWarning(t, warns, c.warn)
			} else {
				assertNoWarnings(t, warns)
			}
		})
	}

	t.Run("AWS SigV4", func(t *testing.T) {
		req, warns := mustParse(t, "curl https://s3.exemplo.test/balde --aws-sigv4 'aws:amz:us-east-1:s3' -u 'AKIAEXEMPLO:segredo/da+chave'")
		assertNoWarnings(t, warns)
		a := req.Auth
		if a.Type != collection.AuthAWSv4 || a.Param("accessKey") != "AKIAEXEMPLO" || a.Param("secretKey") != "segredo/da+chave" ||
			a.Param("region") != "us-east-1" || a.Param("service") != "s3" {
			t.Errorf("auth = %+v", a)
		}
		if a.Username != "" || a.Password != "" {
			t.Errorf("as chaves da AWS não são usuário e senha: %+v", a)
		}
	})
	t.Run("AWS SigV4 sem região avisa", func(t *testing.T) {
		req, warns := mustParse(t, "curl https://s3.exemplo.test/balde --aws-sigv4 'aws:amz' -u 'AKIA:x'")
		if req.Auth.Type != collection.AuthAWSv4 || req.Auth.Param("region") != "" {
			t.Errorf("auth = %+v", req.Auth)
		}
		assertWarning(t, warns, "região")
	})
	t.Run("AWS SigV4 sem credenciais", func(t *testing.T) {
		req, warns := mustParse(t, "curl https://s3.exemplo.test/balde --aws-sigv4 'aws:amz:us-east-1:s3'")
		if req.Auth.Type != collection.AuthInherit {
			t.Errorf("auth = %+v", req.Auth)
		}
		assertWarning(t, warns, "--aws-sigv4")
	})
}

func TestParseExecutionOptions(t *testing.T) {
	t.Run("-L, -k e versão", func(t *testing.T) {
		req, _ := mustParse(t, "curl -L --insecure --http1.1 http://x.test")
		o := req.Options
		if o.FollowRedirects == nil || !*o.FollowRedirects || o.SkipTLSVerify == nil || !*o.SkipTLSVerify ||
			o.HTTPVersion == nil || *o.HTTPVersion != collection.HTTPVersion11 || o.TimeoutSeconds != nil || o.CookieJar != nil {
			t.Errorf("opções = %+v", o)
		}
	})
	t.Run("a negação é explícita", func(t *testing.T) {
		req, _ := mustParse(t, "curl --no-location --no-insecure http://x.test")
		o := req.Options
		if o.FollowRedirects == nil || *o.FollowRedirects || o.SkipTLSVerify == nil || *o.SkipTLSVerify {
			t.Errorf("opções = %+v", o)
		}
	})
	t.Run("HTTP/2", func(t *testing.T) {
		for _, opt := range []string{"--http2", "--http2-prior-knowledge"} {
			req, _ := mustParse(t, "curl "+opt+" http://x.test")
			if req.Options.HTTPVersion == nil || *req.Options.HTTPVersion != collection.HTTPVersion2 {
				t.Errorf("%s: opções = %+v", opt, req.Options)
			}
		}
	})
	t.Run("HTTP/3", func(t *testing.T) {
		cases := []struct{ opts, want string }{
			{"--http3", collection.HTTPVersion3},
			{"--http3-only", collection.HTTPVersion3},
			// Vale a última opção de versão, como no curl.
			{"--http2 --http3", collection.HTTPVersion3},
			{"--http1.1 --http3-only", collection.HTTPVersion3},
			{"--http3 --http2", collection.HTTPVersion2},
			{"--http3-only --http1.1", collection.HTTPVersion11},
			// A forma negada não define versão nem desfaz a que foi pedida.
			{"--http2 --no-http3", collection.HTTPVersion2},
			{"--http3 --no-http2", collection.HTTPVersion3},
		}
		for _, c := range cases {
			req, warns := mustParse(t, "curl "+c.opts+" https://x.test")
			if v := req.Options.HTTPVersion; v == nil || *v != c.want {
				t.Errorf("%s: opções = %+v, quer a versão %s", c.opts, req.Options, c.want)
			}
			assertNoWarnings(t, warns)
		}

		req, warns := mustParse(t, "curl --no-http3 https://x.test")
		if v := req.Options.HTTPVersion; v != nil {
			t.Errorf("--no-http3: versão = %s, quer nenhuma", *v)
		}
		assertNoWarnings(t, warns)
	})
	t.Run("HTTP/1.0, que o Resqui não fala", func(t *testing.T) {
		for _, opt := range []string{"--http1.0", "-0"} {
			req, warns := mustParse(t, "curl "+opt+" http://x.test")
			if req.Options.HTTPVersion != nil {
				t.Errorf("%s: opções = %+v", opt, req.Options)
			}
			assertWarning(t, warns, "não fala HTTP/1.0")
		}
	})

	timeouts := []struct {
		arg  string
		want int // 0: sem valor
		warn string
	}{
		{"10", 10, ""},
		{"2.5", 3, ""},
		{"0.2", 1, ""},
		{"600", 600, ""},
		{"9999", 600, "máximo"},
		{"0", 0, ""},
		{"abc", 0, "não é um número"},
		{"-5", 0, "não é um número"},
		{"NaN", 0, "não é um número"},
		{"1e400", 600, "máximo"},
	}
	for _, c := range timeouts {
		req, warns := mustParse(t, "curl --max-time "+c.arg+" http://x.test")
		got := 0
		if req.Options.TimeoutSeconds != nil {
			got = *req.Options.TimeoutSeconds
		}
		if got != c.want {
			t.Errorf("--max-time %s: tempo = %d, quer %d", c.arg, got, c.want)
		}
		if c.warn != "" {
			assertWarning(t, warns, c.warn)
		}
	}
}

// A tabela de aridade é o que impede o argumento de uma opção de ser tomado
// pela URL. Cada linha aqui é uma opção que o importador ignora, e a URL tem de
// sair intacta de todas.
func TestParseIgnoredOptionsDoNotShiftURL(t *testing.T) {
	const rawURL = "https://api.exemplo.test/x"
	cases := []struct {
		opts string
		warn string // vazio: some em silêncio
	}{
		{"-o saida.json", ""},
		{"--output saida.json --create-dirs", ""},
		{"-O -J", ""},
		{"-s -S -v -i -f -N -#", ""},
		{"-sSvifN", ""},
		{"-w '%{http_code}\\n'", ""},
		{"--write-out %{http_code}", ""},
		{"-D cabecalhos.txt", ""},
		{"-D -", ""},
		{"-c jarra.txt", ""},
		{"--connect-timeout 5 --retry 3 --retry-delay 2 --retry-max-time 60", ""},
		{"--limit-rate 100K --max-filesize 1000 --max-redirs 5", ""},
		{"--trace-ascii rastro.txt --trace-time", ""},
		{"--stderr erros.txt", ""},
		{"--tlsv1.2 --tls-max 1.3 --ciphers ECDHE-RSA-AES128-GCM-SHA256", ""},
		{"-4 --ipv6 --tcp-nodelay --no-keepalive --keepalive-time 30", ""},
		{"--proto =https --proto-redir =https --proto-default https", ""},
		{"-Z --parallel-max 4", ""},
		{"--pass frase --cert-type PEM --key-type PEM", ""},
		{"--noproxy '*'", ""},
		{"--buffer --keepalive --no-buffer --progress-meter", ""},
		{"--ech true --ip-tos lowdelay --out-null", ""},

		{"-x http://proxy.test:8080", "proxy"},
		{"--proxy http://proxy.test:8080 -U usuario:senha -p", "proxy"},
		{"--socks5-hostname 127.0.0.1:9050", "proxy"},
		{"-E cliente.pem --key cliente.key", "certificados"},
		{"--cacert ca.pem", "certificados"},
		{"--resolve api.exemplo.test:443:127.0.0.1", "para onde a conexão vai"},
		{"--connect-to ::127.0.0.1:8443", "para onde a conexão vai"},
		{"--unix-socket /var/run/docker.sock", "para onde a conexão vai"},
		{"--interface eth0", "para onde a conexão vai"},
		{"-n", "arquivos ou do ambiente"},
		{"--netrc-file segredos.netrc", "arquivos ou do ambiente"},
		{"--variable nome=valor", "arquivos ou do ambiente"},
		{"-z 'Wed, 01 Jan 2025 00:00:00 GMT'", "arquivos ou do ambiente"},
		{"-K curlrc", "lê opções de um arquivo"},
		{"--config curlrc", "lê opções de um arquivo"},
	}
	for _, c := range cases {
		// A opção antes e depois da URL: a posição não pode fazer diferença.
		for _, command := range []string{"curl " + c.opts + " " + rawURL, "curl " + rawURL + " " + c.opts} {
			req, warns := mustParse(t, command)
			if req.URL != rawURL {
				t.Errorf("%s\n  URL = %q", command, req.URL)
			}
			if req.Method != "GET" || req.Body.Mode != collection.BodyNone || len(req.Headers) != 0 {
				t.Errorf("%s\n  mudou a requisição: %s, corpo %+v, headers %s", command, req.Method, req.Body, formatKVs(req.Headers))
			}
			if c.warn == "" {
				if len(warns) != 0 {
					t.Errorf("%s\n  avisos = %q", command, warns)
				}
			} else if !hasWarning(warns, c.warn) {
				t.Errorf("%s\n  faltou aviso com %q: %q", command, c.warn, warns)
			}
		}
	}
}

func TestParseOptionSyntaxes(t *testing.T) {
	t.Run("grupo de letras com argumento colado", func(t *testing.T) {
		req, warns := mustParse(t, "curl -sSLkXPUT -H'A: 1' -uana:x -m5 http://x.test")
		assertNoWarnings(t, warns)
		if req.Method != "PUT" || formatKVs(req.Headers) != "A: 1" || req.Auth.Username != "ana" ||
			req.Options.FollowRedirects == nil || req.Options.SkipTLSVerify == nil || *req.Options.TimeoutSeconds != 5 {
			t.Errorf("req = %+v", req)
		}
	})
	t.Run("abreviação sem ambiguidade, como no curl antigo", func(t *testing.T) {
		req, warns := mustParse(t, "curl --data-url 'a=b c' --insec http://x.test")
		assertNoWarnings(t, warns)
		if formatFields(req.Body) != "a=b c" || req.Options.SkipTLSVerify == nil {
			t.Errorf("corpo = %+v, opções = %+v", req.Body, req.Options)
		}
	})
	t.Run("abreviação ambígua é desconhecida", func(t *testing.T) {
		_, warns := mustParse(t, "curl --data- http://x.test")
		assertWarning(t, warns, "--data-")
	})
	t.Run("opção=valor", func(t *testing.T) {
		req, warns := mustParse(t, "curl --request=POST --header='A: 1' --data-raw='x=y=z' http://x.test")
		assertNoWarnings(t, warns)
		if req.Method != "POST" || formatKVs(req.Headers) != "A: 1" || formatFields(req.Body) != "x=y=z" {
			t.Errorf("req = %+v", req)
		}
	})
	t.Run("opção desconhecida avisa e não leva argumento", func(t *testing.T) {
		req, warns := mustParse(t, "curl --inventada http://x.test -Ñ")
		if req.URL != "http://x.test" {
			t.Errorf("URL = %q", req.URL)
		}
		assertWarning(t, warns, "--inventada")
	})
	t.Run("opção sem o argumento", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://x.test -H")
		if len(req.Headers) != 0 {
			t.Errorf("headers = %s", formatKVs(req.Headers))
		}
		assertWarning(t, warns, "-H ficou sem o argumento")
	})
	t.Run("--expand usa as variáveis do curl, que têm a mesma cara das do Resqui", func(t *testing.T) {
		req, warns := mustParse(t, "curl --variable host=api.exemplo.test --expand-url 'https://{{host}}/x'")
		if req.URL != "https://{{host}}/x" {
			t.Errorf("URL = %q", req.URL)
		}
		assertWarning(t, warns, "--expand-url")
	})
	t.Run("depois de -- tudo é URL", func(t *testing.T) {
		req, _ := mustParse(t, "curl -s -- -estranho.test/x")
		if req.URL != "-estranho.test/x" {
			t.Errorf("URL = %q", req.URL)
		}
	})
	t.Run("--url", func(t *testing.T) {
		req, _ := mustParse(t, "curl -s --url http://x.test/a")
		if req.URL != "http://x.test/a" {
			t.Errorf("URL = %q", req.URL)
		}
	})
}

func TestParseMultipleRequests(t *testing.T) {
	t.Run("duas URLs", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://a.test http://b.test")
		if req.URL != "http://a.test" {
			t.Errorf("URL = %q", req.URL)
		}
		assertWarning(t, warns, "mais de uma URL")
	})
	t.Run("--next", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://a.test -H 'A: 1' --next -X POST http://b.test -H 'B: 2'")
		if req.URL != "http://a.test" || req.Method != "GET" || formatKVs(req.Headers) != "A: 1" {
			t.Errorf("req = %s %s, headers %s", req.Method, req.URL, formatKVs(req.Headers))
		}
		assertWarning(t, warns, "--next")
	})
	t.Run("dois comandos em linhas separadas", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://a.test -H 'A: 1'\ncurl -X POST http://b.test\n")
		if req.URL != "http://a.test" || req.Method != "GET" {
			t.Errorf("req = %s %s", req.Method, req.URL)
		}
		assertWarning(t, warns, "Só o primeiro comando")
	})
	t.Run("dois comandos na mesma linha", func(t *testing.T) {
		for _, command := range []string{"curl http://a.test; curl http://b.test", "curl http://a.test && curl.exe http://b.test"} {
			req, warns := mustParse(t, command)
			if req.URL != "http://a.test" {
				t.Errorf("%s: URL = %q", command, req.URL)
			}
			assertWarning(t, warns, "Só o primeiro comando")
		}
	})
	t.Run("pipe para outro programa não é segundo comando", func(t *testing.T) {
		_, warns := mustParse(t, "curl -s http://a.test | jq '.itens[]' > saida.json")
		assertNoWarnings(t, warns)
	})
	t.Run("linhas sem emenda são toleradas", func(t *testing.T) {
		req, warns := mustParse(t, "curl http://a.test\n  -H 'A: 1'\n  -d x=1\n")
		assertNoWarnings(t, warns)
		if req.Method != "POST" || formatKVs(req.Headers) != "A: 1" {
			t.Errorf("req = %s, headers %s", req.Method, formatKVs(req.Headers))
		}
	})
}

func TestParseGlobbing(t *testing.T) {
	warnCases := []string{
		"curl 'http://x.test/{a,b}/c'",
		"curl 'http://x.test/pagina[1-10].html'",
		"curl 'http://x.test/[a-z]/[001-100:5]'",
	}
	for _, command := range warnCases {
		_, warns := mustParse(t, command)
		assertWarning(t, warns, "várias requisições")
	}
	quietCases := []string{
		"curl -g 'http://x.test/{a,b}/c'",
		"curl 'http://{{host}}/{{caminho}}?f={{a}},{{b}}'",
		"curl 'http://[::1]:8080/x'",
		"curl 'http://[fe80::1-2]/x'",
		"curl 'http://x.test/?filtro[nome]=ana&ids[]=1'",
		"curl 'http://x.test/?q={\"a\":1}'",
	}
	for _, command := range quietCases {
		req, warns := mustParse(t, command)
		if hasWarning(warns, "várias requisições") {
			t.Errorf("%s: aviso indevido de globbing: %q", command, warns)
		}
		if !strings.Contains(command, req.URL) {
			t.Errorf("%s: a URL mudou: %q", command, req.URL)
		}
	}
}

func TestParseStdin(t *testing.T) {
	t.Run("corpo num here-document", func(t *testing.T) {
		req, warns := mustParse(t, "curl https://api.exemplo.test/x -H 'Content-Type: application/json' --data-binary @- <<'FIM'\n{\n  \"a\": 1\n}\nFIM\n")
		assertNoWarnings(t, warns)
		if req.Body.Mode != collection.BodyRaw || req.Body.Raw != "{\n  \"a\": 1\n}\n" || req.Body.RawType != "json" {
			t.Errorf("corpo = %+v", req.Body)
		}
	})
	t.Run("-d tira as quebras de linha, como no curl", func(t *testing.T) {
		req, _ := mustParse(t, "curl https://api.exemplo.test/x -H 'Content-Type: application/json' -d @- <<'FIM'\n{\n  \"a\": 1\n}\nFIM\n")
		if req.Body.Raw != `{  "a": 1}` {
			t.Errorf("corpo = %q", req.Body.Raw)
		}
	})
	t.Run("--json com here-string", func(t *testing.T) {
		req, _ := mustParse(t, `curl https://api.exemplo.test/x --json @- <<< '{"a":1}'`)
		if req.Body.Raw != "{\"a\":1}\n" || req.Body.RawType != "json" {
			t.Errorf("corpo = %+v", req.Body)
		}
	})
	t.Run("-T - com here-document", func(t *testing.T) {
		req, _ := mustParse(t, "curl -T - https://api.exemplo.test/x <<FIM\nconteúdo\nFIM")
		if req.Method != "PUT" || req.Body.Mode != collection.BodyRaw || req.Body.Raw != "conteúdo\n" {
			t.Errorf("%s, corpo = %+v", req.Method, req.Body)
		}
	})
	t.Run("entrada que viria de um arquivo", func(t *testing.T) {
		req, warns := mustParse(t, "curl https://api.exemplo.test/x -d @- < corpo.json")
		if req.Body.Mode != collection.BodyBinary {
			t.Errorf("corpo = %+v", req.Body)
		}
		assertWarning(t, warns, "entrada padrão")
	})
}

// O importador nunca lê arquivo local. O teste cria um arquivo com um segredo
// e o aponta de todas as formas que o curl aceita; o segredo não pode aparecer
// em lugar nenhum do resultado.
func TestParseNeverReadsLocalFile(t *testing.T) {
	const secret = "SEGREDO-NO-DISCO-7f3a"
	path := filepath.Join(t.TempDir(), "segredo.txt")
	if err := os.WriteFile(path, []byte("chave="+secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		opts string
		mode string // modo do corpo esperado
	}{
		{"-d @" + path, collection.BodyBinary},
		{"--data @" + path, collection.BodyBinary},
		{"--data-ascii @" + path, collection.BodyBinary},
		{"--data-binary @" + path, collection.BodyBinary},
		{"--json @" + path, collection.BodyBinary},
		{"--data-urlencode campo@" + path, collection.BodyBinary},
		{"--data-urlencode @" + path, collection.BodyBinary},
		{"-d a=1 -d @" + path, collection.BodyForm},
		{"-G -d a=1 -d @" + path, collection.BodyNone},
		{"--url-query campo@" + path, collection.BodyNone},
		{"-F arquivo=@" + path, collection.BodyMultipart},
		{"-F 'arquivo=@\"" + path + "\";type=text/plain'", collection.BodyMultipart},
		{"-F 'texto=<" + path + "'", collection.BodyMultipart},
		{"-T " + path, collection.BodyBinary},
		{"-H @" + path, collection.BodyNone},
		{"-K " + path, collection.BodyNone},
		{"-b " + path, collection.BodyNone},
		{"--netrc-file " + path, collection.BodyNone},
		{"--cacert " + path + " --cert " + path + " --key " + path, collection.BodyNone},
		{"--variable x@" + path + " --expand-data '{{x}}'", collection.BodyRaw},
		{"--etag-compare " + path, collection.BodyNone},
		{"-d @- < " + path, collection.BodyBinary},
	}
	for _, c := range cases {
		command := "curl https://api.exemplo.test/x " + c.opts
		req, warns := mustParse(t, command)
		if req.Body.Mode != c.mode {
			t.Errorf("%s\n  modo = %q, quer %q", c.opts, req.Body.Mode, c.mode)
		}
		all := shared.JSONOr(req, "") + strings.Join(warns, "\n")
		if strings.Contains(all, secret) {
			t.Errorf("%s\n  o conteúdo do arquivo apareceu no resultado", c.opts)
		}
		if len(warns) == 0 {
			t.Errorf("%s\n  um arquivo ignorado precisa de aviso", c.opts)
		}
		if req.Body.FileID != "" {
			t.Errorf("%s\n  o corpo não pode nascer apontando para um arquivo guardado", c.opts)
		}
	}
}

// Os avisos dizem o que foi ignorado, e nunca o valor: token, senha, corpo e
// credenciais de proxy não podem aparecer neles.
func TestParseWarningsDoNotLeakSecrets(t *testing.T) {
	const secret = "s3gr3d0-MUITO-particular"
	commands := []string{
		"curl http://x.test -H 'Authorization: Bearer " + secret + "' -u ana:" + secret,
		"curl http://x.test -H 'X-Api-Key " + secret + "'",
		"curl http://x.test -H '" + secret + "'",
		"curl http://x.test -H 'nome invalido " + secret + ": x'",
		"curl http://x.test -H 'X-A: " + secret + "\nX-B: 2'",
		"curl http://x.test -U proxy:" + secret + " -x http://proxy:" + secret + "@p.test:8080",
		"curl http://x.test --pass " + secret + " --cert c.pem:" + secret,
		"curl http://x.test --oauth2-bearer " + secret + " -H 'Authorization: Token " + secret + "'",
		"curl http://x.test -b " + secret,
		"curl http://x.test -d 'senha=" + secret + "' -F a=1",
		"curl http://x.test --" + secret + "=1 -d '{\"senha\":\"" + secret + "\"}'",
		"curl http://x.test --opcao-" + strings.Repeat("x", 40) + secret,
		"curl http://x.test -X '" + secret + " x'",
		"curl http://x.test -m " + secret,
		"curl http://x.test --variable token=" + secret + " --aws-sigv4 aws:amz -u AKIA:" + secret,
		"curl http://x.test --data-urlencode 'senha=" + secret + "' -G --next -u a:" + secret,
	}
	for _, command := range commands {
		_, warns := mustParse(t, command)
		for _, w := range warns {
			if strings.Contains(w, secret) {
				t.Errorf("%s\n  o aviso repete o segredo: %q", strings.ReplaceAll(command, secret, "<segredo>"),
					strings.ReplaceAll(w, secret, "<SEGREDO>"))
			}
		}
	}

	// Os erros também não: nem o texto do comando nem pedaços dele.
	for _, command := range []string{"curl -H 'Authorization: Bearer " + secret, "curl -u ana:" + secret, secret + " curl"} {
		_, _, err := Parse(command)
		if err == nil {
			t.Fatalf("%q deveria falhar", strings.ReplaceAll(command, secret, "<segredo>"))
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("o erro repete o segredo: %s", strings.ReplaceAll(err.Error(), secret, "<SEGREDO>"))
		}
	}
}

func TestParseErrors(t *testing.T) {
	t.Run("grande demais", func(t *testing.T) {
		_, _, err := Parse("curl http://x.test -d '" + strings.Repeat("a", MaxCommandBytes) + "'")
		if !errors.Is(err, ErrTooLarge) {
			t.Errorf("erro = %v", err)
		}
		// No limite exato ainda passa.
		command := "curl http://x.test -d '"
		command += strings.Repeat("a", MaxCommandBytes-len(command)-1) + "'"
		if _, _, err := Parse(command); err != nil {
			t.Errorf("comando de %d bytes: %v", len(command), err)
		}
	})
	t.Run("sem URL", func(t *testing.T) {
		for _, command := range []string{"curl", "curl -s -L", "curl -H 'A: 1' -d x", "curl ''", "curl   "} {
			if _, _, err := Parse(command); !errors.Is(err, ErrNoURL) {
				t.Errorf("Parse(%q) = %v, esperava ErrNoURL", command, err)
			}
		}
	})
	t.Run("aspa aberta", func(t *testing.T) {
		_, _, err := Parse("curl 'http://x.test")
		if err == nil || !strings.Contains(err.Error(), "aspa simples") {
			t.Errorf("erro = %v", err)
		}
	})
	t.Run("não é cURL", func(t *testing.T) {
		cases := []struct {
			text   string
			substr string
		}{
			{"", "vazio"},
			{"   \n", "vazio"},
			{"wget http://x.test", "wget"},
			{"http POST x.test a=1", "HTTPie"},
			{`Invoke-WebRequest -Uri "http://x.test" -Method POST`, "PowerShell"},
			{`$session = New-Object Microsoft.PowerShell.Commands.WebRequestSession`, "PowerShell"},
			{`fetch("http://x.test", {"method": "GET"});`, "JavaScript"},
			{`{"info": {"name": "coleção"}}`, "JSON"},
			{"curlhttp://x.test", "começar com `curl`"},
			{"echo curl http://x.test", "começar com `curl`"},
			{"GET http://x.test", "começar com `curl`"},
		}
		for _, c := range cases {
			_, _, err := Parse(c.text)
			if !errors.Is(err, ErrNotCurl) || !strings.Contains(err.Error(), c.substr) {
				t.Errorf("Parse(%q) = %v, esperava ErrNotCurl com %q", c.text, err, c.substr)
			}
		}
	})
}

func TestIsCommand(t *testing.T) {
	yes := []string{
		"curl http://x.test",
		"  \n\tcurl http://x.test",
		"\uFEFFcurl http://x.test",
		"CURL http://x.test",
		"curl.exe http://x.test",
		"Curl.EXE http://x.test",
		"$ curl http://x.test",
		"# curl http://x.test",
		"> curl http://x.test",
		"% curl http://x.test",
		`PS C:\Users\ana> curl.exe http://x.test`,
		`C:\Users\ana>curl http://x.test`,
		"/usr/bin/curl http://x.test",
		`C:\Windows\System32\curl.exe http://x.test`,
		`"C:\Program Files\curl\bin\curl.exe"`,
		"curl",
		"curl\n-s http://x.test",
	}
	for _, text := range yes {
		if !IsCommand(text) {
			t.Errorf("IsCommand(%q) = false", text)
		}
	}
	no := []string{
		"", "   ", "curlie http://x.test", "mycurl http://x.test", "http://x.test/curl",
		"echo curl", `{"curl": true}`, "$curl http://x.test", "wget http://x.test",
		"curl-config --version", "curl_easy_setopt(curl, CURLOPT_URL, url);",
	}
	for _, text := range no {
		if IsCommand(text) {
			t.Errorf("IsCommand(%q) = true", text)
		}
	}
}

func TestParseWithPrompt(t *testing.T) {
	for _, command := range []string{
		"$ curl -s http://x.test/a",
		`PS C:\Users\ana> curl.exe -s http://x.test/a`,
		`C:\>curl -s http://x.test/a`,
		"/usr/local/bin/curl -s http://x.test/a",
	} {
		req, warns := mustParse(t, command)
		assertNoWarnings(t, warns)
		if req.URL != "http://x.test/a" {
			t.Errorf("%s: URL = %q", command, req.URL)
		}
	}
}

func TestParseShellVars(t *testing.T) {
	req, warns := mustParse(t, `curl "$BASE_URL/usuarios/${ID}" -H "Authorization: Bearer $TOKEN" -d '{"preco": "$5"}' -H 'Content-Type: application/json'`)
	if req.URL != "{{BASE_URL}}/usuarios/{{ID}}" {
		t.Errorf("URL = %q", req.URL)
	}
	if req.Auth.Type != collection.AuthBearer || req.Auth.Token != "{{TOKEN}}" {
		t.Errorf("auth = %+v", req.Auth)
	}
	if req.Body.Raw != `{"preco": "$5"}` {
		t.Errorf("corpo = %q", req.Body.Raw)
	}
	assertWarning(t, warns, "{{BASE_URL}}, {{ID}}, {{TOKEN}}")
}

func TestParseRequestName(t *testing.T) {
	cases := []struct{ url, want string }{
		{"https://api.exemplo.test/v1/pedidos/?a=1#x", "api.exemplo.test/v1/pedidos"},
		{"api.exemplo.test", "api.exemplo.test"},
		{"https://ana:senha@api.exemplo.test/x", "api.exemplo.test/x"},
		{"https://ana:senha@api.exemplo.test", "api.exemplo.test"},
		{"http://x.test/a@b", "x.test/a@b"},
		{"{{base}}/usuarios", "{{base}}/usuarios"},
		{"https://x.test/" + strings.Repeat("ã", 200), "x.test/" + strings.Repeat("ã", 73) + "…"},
		{"?", "Requisição importada"},
	}
	for _, c := range cases {
		if got := requestName(c.url); got != c.want {
			t.Errorf("requestName(%q) = %q, quer %q", c.url, got, c.want)
		}
	}
}

// Um comando feito para abusar do importador sai com as listas dentro dos
// tetos, e os avisos também.
func TestParseLimits(t *testing.T) {
	command := "curl http://x.test" + strings.Repeat(" -H 'A: 1'", maxHeaders+50) +
		strings.Repeat(" -F a=1", maxFields+50) + strings.Repeat(" --inventada", 100)
	for i := range 200 {
		command += " --opcao-nova-" + strings.Repeat("x", i%30)
	}
	req, warns := mustParse(t, command)
	if len(req.Headers) != maxHeaders || len(req.Body.Fields) != maxFields {
		t.Errorf("headers = %d, campos = %d", len(req.Headers), len(req.Body.Fields))
	}
	if len(warns) > maxWarnings+1 {
		t.Errorf("avisos = %d", len(warns))
	}
	for _, w := range warns {
		if len(w) > 2000 {
			t.Errorf("aviso de %d bytes", len(w))
		}
	}
}

// Nenhum texto, por mais repetitivo, pode custar mais do que uma passada. Sem
// isso o teto de 1 MiB não seria limite de tempo: um laço quadrático sobre um
// quarto disso já levaria dezenas de segundos.
func TestParseHostileInput(t *testing.T) {
	chunks := []string{
		"$(", "`", "\\", "^\n", "'", "\"", "${", "<<X ", "%A", "$'\\", "&", ">", "[", "{",
		" -H a:b", " -F a=b", " --x", " -d a=1", " -d @a", "^\"", "\"\"", "`\n", " <<X\n", "$a",
		" --data-urlencode a=b", ";", " -b a=b;c", "%A%", "\\\"", "' '", "--no-", " -", "=&", "%",
		";type=", " --url-query a", "`u{",
	}
	prefixes := []string{
		"curl ",
		"curl http://x.test ",
		"curl http://x.test/",
		"curl -H 'Content-Type: multipart/form-data; boundary=b' -d '",
		"curl -H 'Content-Type: application/json' -d '",
		"curl -F 'a=",
		"curl -G http://x.test -d '",
	}
	const size = MaxCommandBytes / 4
	for _, prefix := range prefixes {
		for _, chunk := range chunks {
			input := prefix + strings.Repeat(chunk, (size-len(prefix))/len(chunk))
			start := time.Now()
			_, _, _ = Parse(input)
			if elapsed := time.Since(start); elapsed > 5*time.Second {
				t.Errorf("prefixo %q, pedaço %q: %v para %d bytes", prefix, chunk, elapsed, len(input))
			}
		}
	}
}
