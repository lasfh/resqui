package curl

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// FuzzParse garante que nenhum texto derruba o importador nem o faz devolver
// um rascunho que o resto do sistema não aguenta. O comando vem colado de
// qualquer lugar, e é exatamente o tipo de entrada que ninguém conferiu antes.
//
// Rode com `go test ./internal/curl -fuzz FuzzParse -fuzztime 30s`.
func FuzzParse(f *testing.F) {
	commands, _ := filepath.Glob("testdata/comandos/*.txt")
	for _, file := range commands {
		if data, err := os.ReadFile(file); err == nil {
			f.Add(string(data))
		}
	}
	for _, seed := range []string{
		"curl http://x.test",
		"curl -X POST -d 'a=1&b=2' http://x.test",
		`curl -H "A: $B" "http://x.test/${C}" -d "$(cat x)"`,
		"curl $'\\x00\\xff\\u00e9\\U0010FFFF\\777\\c' http://x.test",
		"curl ^\"http://x.test^\" ^\n -H ^\"a: ^\\^\"b^\\^\"^\" --data-raw ^\"%A%^\n\n^\"",
		"curl.exe 'http://x.test' `\n -d '{\\\"a\\\":1}' -H \"x: `u{41}`n$env:Y\"",
		"curl \"http://x.test\" -d \"{\"\"a\"\":\"\"`$b\"\"}\"",
		"curl -d @- http://x.test <<FIM\n$a\\$b\nFIM\n",
		"curl -d @- http://x.test <<-'FIM'\n\tx\n\tFIM",
		"curl -F 'a=@\"b;c\";type=d/e;filename=f' -F 'g=<h' -F 'i=\"j\\\"k\";type=l/m;n=o' http://x.test",
		"curl -G -d a=1 --data-urlencode 'b@c' --url-query '+d' 'http://x.test/?e#f'",
		"curl -H 'Content-Type: multipart/form-data; boundary=b' -d $'--b\\r\\nContent-Disposition: form-data; name=\"a\"\\r\\n\\r\\n1\\r\\n--b--\\r\\n' http://x.test",
		"curl -H 'Content-Type: application/json' -d '{\"query\":\"{a}\",\"variables\":{}}' http://x.test",
		"curl -u a:b --digest --aws-sigv4 aws:amz:r:s -m 1e9 -sSLkXPUT --no-location --expand-url '{{a}}' http://x.test",
		"curl http://a.test; curl http://b.test | jq . > x 2>&1 &",
		"$ curl -- -x",
		"curl 'aberta",
		"curl \"aberta",
		"curl http://x.test/[1-3]/{a,b}?c[]=d&e=f",
		"curl -H 'Authorization: Basic YTpi' -H 'Cookie: a=1; b' -b c=d -b arquivo http://x.test",
		"PS C:\\> curl.exe -o C:\\saida \"http://x.test\"",
		"# nota\ncurl http://x.test # fim",
		"curl\t\r\n\\\r\n -s \\  \n http://x.test",
		"",
		"curl",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, command string) {
		req, warns, err := Parse(command)
		if err != nil {
			if req.URL != "" || warns != nil {
				t.Errorf("com erro, o resto tem de vir vazio: %q, %q", req.URL, warns)
			}
			// Todo erro é de um dos tipos conhecidos, ou fala de aspas abertas.
			known := errors.Is(err, ErrTooLarge) || errors.Is(err, ErrNotCurl) || errors.Is(err, ErrNoURL) ||
				errors.Is(err, errUnclosedSingleQuote) || errors.Is(err, errUnclosedDoubleQuote)
			if !known {
				t.Errorf("erro de tipo desconhecido: %v", err)
			}
			return
		}

		if !IsCommand(command) {
			t.Error("Parse aceitou um texto que IsCommand recusa")
		}
		if req.URL == "" || strings.TrimSpace(req.URL) != req.URL {
			t.Errorf("URL = %q", req.URL)
		}
		if !isToken(req.Method) || strings.ToUpper(req.Method) != req.Method {
			t.Errorf("método = %q", req.Method)
		}
		if req.Name == "" {
			t.Error("rascunho sem nome")
		}
		if req.Headers == nil || req.Query == nil || req.Cookies == nil {
			t.Error("lista nula no rascunho")
		}
		if len(req.Headers) > maxHeaders+3 || len(req.Body.Fields) > maxFields+1 || len(req.Cookies) > maxFields {
			t.Errorf("tetos estourados: %d headers, %d campos, %d cookies", len(req.Headers), len(req.Body.Fields), len(req.Cookies))
		}
		for _, h := range req.Headers {
			if !isToken(h.Key) || strings.ContainsAny(h.Value, "\r\n\x00") {
				t.Errorf("header inválido: %q: %q", h.Key, h.Value)
			}
		}
		if len(warns) > maxWarnings+1 {
			t.Errorf("%d avisos", len(warns))
		}

		// O rascunho vira JSON para chegar à interface: tem de ser texto válido
		// do começo ao fim, sem byte nulo perdido no meio.
		if _, err := json.Marshal(req); err != nil {
			t.Fatalf("o rascunho não vira JSON: %v", err)
		}
		noEscapes := utf8.ValidString(command) && !strings.Contains(command, "\uFFFD") && !hasByteEscape(command)
		for _, text := range requestTexts(req) {
			if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
				t.Errorf("texto inválido no rascunho: %q", text)
			}
			// Sem escapes no comando, nada autoriza o importador a trocar um
			// caractere pelo sinal de substituição.
			if noEscapes && strings.ContainsRune(text, utf8.RuneError) {
				t.Errorf("o importador estragou um caractere: %q", text)
			}
		}
		for _, w := range warns {
			if !utf8.ValidString(w) || strings.ContainsAny(w, "\x00\r\n") {
				t.Errorf("aviso malformado: %q", w)
			}
		}
	})
}

// requestTexts junta todo texto que o importador escreve na requisição.
func requestTexts(req collection.Request) []string {
	texts := []string{req.Name, req.Method, req.URL, req.Body.Raw, req.Body.RawType}
	for _, list := range [][]shared.KeyValue{req.Headers, req.Cookies, req.Query} {
		for _, kv := range list {
			texts = append(texts, kv.Key, kv.Value)
		}
	}
	for _, f := range req.Body.Fields {
		texts = append(texts, f.Key, f.Value, f.ContentType, f.Description)
	}
	if g := req.Body.GraphQL; g != nil {
		texts = append(texts, g.Query, g.Variables, g.OperationName)
	}
	for _, key := range req.Auth.ParamKeys() {
		texts = append(texts, req.Auth.Param(key))
	}
	return texts
}

// hasByteEscape diz se o comando pode ter produzido um byte solto por conta
// própria: os escapes de `$'...'` e a crase do PowerShell fabricam bytes e
// números de caractere quaisquer, e aí o sinal de substituição é esperado.
func hasByteEscape(command string) bool {
	return strings.Contains(command, `\`) || strings.Contains(command, "`")
}

// FuzzSplitCommand exercita só o divisor de palavras, nos três dialetos, sem as
// regras do curl por cima: é onde mora quase todo o tratamento de índice.
func FuzzSplitCommand(f *testing.F) {
	for _, seed := range []string{
		`a 'b' "c" $'d' \e`,
		"a ^\n b ^\"c^\" %D% \"e\"\"f\"",
		"a `\n 'b''c' \"d`\"e\" $env:F",
		"a <<X\nb\nX\n",
		"${a} $(b) `c` <(d) >e 2>&1 &>f",
		"$'\\",
		"\"\\",
		"'",
		"^",
		"`",
		"%",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 1<<16 {
			return
		}
		split, err := splitCommand(text)
		if err != nil {
			return
		}
		total := 0
		for _, w := range split.words {
			total += len(w.text)
		}
		// Nenhum dialeto cria texto do nada: fora as variáveis, que crescem
		// quatro bytes cada (`$a` vira `{{a}}`), a saída cabe na entrada.
		if total > 4*len(text)+16 {
			t.Errorf("as palavras somam %d bytes para uma entrada de %d", total, len(text))
		}
	})
}
