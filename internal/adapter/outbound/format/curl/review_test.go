package curl

import (
	"errors"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
)

// TestParseEdgeCases cobre casos de borda comuns de importação de cURL.
func TestParseEdgeCases(t *testing.T) {
	cases := []struct {
		name, command string
		method, url   string
		headers       string
		mode, body    string // body: Raw, ou formatFields() nos formulários
		auth          collection.Auth
	}{
		{name: "URL antes das opções", command: `curl https://x.test/a -H 'A: 1' -d b=2`,
			method: "POST", url: "https://x.test/a", headers: "A: 1", mode: collection.BodyForm, body: "b=2"},
		{name: "URL no meio", command: `curl -H 'A: 1' https://x.test/a -X PUT`,
			method: "PUT", url: "https://x.test/a", headers: "A: 1", mode: collection.BodyNone},
		{name: "-d repetido se junta com &", command: `curl -d 'a=1' -d 'b=2' -d 'c' https://x.test`,
			method: "POST", url: "https://x.test", mode: collection.BodyForm, body: "a=1 | b=2 | c="},
		{name: "--data-urlencode nas três formas com conteúdo", command: `curl --data-urlencode 'n=a b&c' --data-urlencode '=só' --data-urlencode 'cru' https://x.test`,
			method: "POST", url: "https://x.test", mode: collection.BodyForm, body: "n=a b&c | só= | cru="},
		{name: "--data-urlencode com JSON e tipo JSON vai cru e codificado", command: `curl -H 'Content-Type: application/json' --data-urlencode '{"a":1}' https://x.test`,
			method: "POST", url: "https://x.test", headers: "Content-Type: application/json", mode: collection.BodyRaw, body: "%7B%22a%22%3A1%7D"},
		{name: "-F com ;type= e ;filename=", command: `curl -F 'f=@a.png;type=image/png;filename=b.png' -F 'g=texto;type=text/plain' https://x.test`,
			method: "POST", url: "https://x.test", mode: collection.BodyMultipart, body: "f=@ [image/png] | g=texto [text/plain]"},
		{name: "-F com aspas protege o ;", command: `curl -F 'g="a;b";type=text/x' https://x.test`,
			method: "POST", url: "https://x.test", mode: collection.BodyMultipart, body: "g=a;b [text/x]"},
		{name: "-u: só o primeiro dois-pontos separa", command: `curl -u 'ana:se:n:ha' https://x.test`,
			method: "GET", url: "https://x.test", mode: collection.BodyNone,
			auth: collection.Auth{Type: collection.AuthBasic, Username: "ana", Password: "se:n:ha"}},
		{name: "-H com valor vazio (Nome;)", command: `curl -H 'X-Vazio;' https://x.test`,
			method: "GET", url: "https://x.test", headers: "X-Vazio: ", mode: collection.BodyNone},
		{name: "-X em minúsculas", command: `curl -X patch https://x.test`,
			method: "PATCH", url: "https://x.test", mode: collection.BodyNone},
		{name: "método fora do padrão", command: `curl -XPURGE https://x.test`,
			method: "PURGE", url: "https://x.test", mode: collection.BodyNone},
		{name: "$'...' com \\n e \\x41", command: `curl -H $'X: \x41' --data-raw $'linha\nB' https://x.test`,
			// Sem tipo, o curl marcaria o corpo como formulário; o header vem
			// junto para a requisição sair igual.
			method: "POST", url: "https://x.test", headers: "X: A | Content-Type: application/x-www-form-urlencoded", mode: collection.BodyRaw, body: "linha\nB"},
		{name: "DevTools do Chrome (bash)", command: "curl 'https://x.test/api?q=1' \\\n  -H 'accept: */*' \\\n  -H 'content-type: application/json' \\\n  --data-raw '{\"a\":\"b\"}'",
			method: "POST", url: "https://x.test/api?q=1", headers: "accept: */* | content-type: application/json", mode: collection.BodyRaw, body: `{"a":"b"}`},
		{name: "DevTools do Chrome (cmd)", command: "curl ^\"https://x.test/api?q=1^\" ^\n  -H ^\"accept: */*^\" ^\n  -H ^\"content-type: application/json^\" ^\n  --data-raw ^\"^{^\\^\"a^\\^\":^\\^\"b^\\^\"^}^\"",
			method: "POST", url: "https://x.test/api?q=1", headers: "accept: */* | content-type: application/json", mode: collection.BodyRaw, body: `{"a":"b"}`},
		{name: "opção desconhecida com argumento não toma a URL", command: `curl --opcao-que-nao-existe valor https://x.test/a`,
			method: "GET", url: "https://x.test/a", mode: collection.BodyNone},
		{name: "opção conhecida com argumento não toma a URL", command: `curl --output saida.txt --max-filesize 10 -w '%{http_code}' https://x.test/a`,
			method: "GET", url: "https://x.test/a", mode: collection.BodyNone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, warns := mustParse(t, c.command)
			if req.Method != c.method || req.URL != c.url {
				t.Errorf("%s %s, esperado %s %s (avisos %q)", req.Method, req.URL, c.method, c.url, warns)
			}
			if got := formatKVs(req.Headers); got != c.headers {
				t.Errorf("headers = %q, esperado %q", got, c.headers)
			}
			if req.Body.Mode != c.mode {
				t.Fatalf("modo = %q, esperado %q", req.Body.Mode, c.mode)
			}
			body := req.Body.Raw
			if c.mode == collection.BodyForm || c.mode == collection.BodyMultipart {
				body = formatFields(req.Body)
			}
			if body != c.body {
				t.Errorf("corpo = %q, esperado %q", body, c.body)
			}
			wantAuth := c.auth
			if wantAuth.Type == "" {
				wantAuth.Type = collection.AuthInherit
			}
			if req.Auth.Type != wantAuth.Type || req.Auth.Username != wantAuth.Username || req.Auth.Password != wantAuth.Password {
				t.Errorf("auth = %+v, esperado %+v", req.Auth, wantAuth)
			}
		})
	}
}

// TestParseInvalidInputs: aspa sem fechar, texto vazio e
// `curl` sozinho dão erro claro, de tipo conhecido, sem rascunho pela metade.
func TestParseInvalidInputs(t *testing.T) {
	cases := []struct {
		command string
		wantErr error
		substr  string
	}{
		{"curl 'https://x.test", errUnclosedSingleQuote, "aspa simples"},
		{`curl "https://x.test`, errUnclosedDoubleQuote, "aspa dupla"},
		{"", ErrNotCurl, "vazio"},
		{"   \n\t", ErrNotCurl, "vazio"},
		{"curl", ErrNoURL, "URL"},
		{"curl -s -H 'A: 1'", ErrNoURL, "URL"},
		{"wget https://x.test", ErrNotCurl, "wget"},
		{strings.Repeat("a", MaxCommandBytes+1), ErrTooLarge, "1 MiB"},
	}
	for _, c := range cases {
		req, warns, err := Parse(c.command)
		if !errors.Is(err, c.wantErr) || !strings.Contains(err.Error(), c.substr) {
			t.Errorf("Parse(%.30q): erro = %v, esperava %v com %q", c.command, err, c.wantErr, c.substr)
		}
		if req.URL != "" || warns != nil {
			t.Errorf("Parse(%.30q): com erro, devolveu rascunho %q e avisos %q", c.command, req.URL, warns)
		}
	}
}

// TestParsePrefersURLWithScheme: com dois candidatos a URL (o argumento de
// uma opção desconhecida e a URL de verdade), fica o que tem esquema, com
// aviso; sem nenhum com esquema, o primeiro.
func TestParsePrefersURLWithScheme(t *testing.T) {
	req, warns := mustParse(t, "curl --nova-opcao arg https://x.test/a")
	if req.URL != "https://x.test/a" {
		t.Errorf("URL = %q", req.URL)
	}
	assertWarning(t, warns, "mais de uma URL")
	assertWarning(t, warns, "--nova-opcao")

	req, _ = mustParse(t, "curl x.test/a y.test/b")
	if req.URL != "x.test/a" {
		t.Errorf("sem esquema: URL = %q", req.URL)
	}
}

// TestParseTextWithFilenameWarns: `-F 'g=texto;filename=a.txt'` faz o curl
// mandar o texto como upload; o rascunho fica com um campo de texto, e o
// aviso diz isso em vez de calar.
func TestParseTextWithFilenameWarns(t *testing.T) {
	req, warns := mustParse(t, `curl -F 'g=texto;filename=a.txt' https://x.test`)
	if got := formatFields(req.Body); got != "g=texto" {
		t.Errorf("campos = %q", got)
	}
	assertWarning(t, warns, ";filename=")
	_, warns = mustParse(t, `curl -F 'g=texto;type=text/plain' https://x.test`)
	assertNoWarnings(t, warns)
}
