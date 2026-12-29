package curl

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// wordTexts devolve só o texto das palavras, que é o que quase todo teste confere.
func wordTexts(words []word) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = w.text
	}
	return out
}

func TestSplitCommandPOSIX(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  []string
	}{
		{"palavras simples", "curl http://x.test/a", []string{"curl", "http://x.test/a"}},
		{"vários espaços e tabs", "curl   -s \t\t http://x.test  ", []string{"curl", "-s", "http://x.test"}},
		{"aspas simples são literais", `curl 'a b' '$x \n "q"'`, []string{"curl", "a b", `$x \n "q"`}},
		{"aspa simples dentro de aspas simples", `curl 'it'\''s'`, []string{"curl", "it's"}},
		{"aspas duplas e seus quatro escapes", `curl "a \"b\" \\ \$x \` + "`" + `y"`, []string{"curl", "a \"b\" \\ $x `y"}},
		{"barra antes de outra letra fica", `curl "a\nb" "c\d"`, []string{"curl", `a\nb`, `c\d`}},
		{"trechos colados formam uma palavra", `curl a'b c'"d e"f`, []string{"curl", "ab cd ef"}},
		{"string vazia é argumento", `curl -d '' -H ""`, []string{"curl", "-d", "", "-H", ""}},
		{"barra escapa o espaço", `curl a\ b c\'d`, []string{"curl", "a b", "c'd"}},
		{"barra solta no fim some", `curl a\`, []string{"curl", "a"}},

		{"emenda com barra", "curl \\\n  -s \\\n  http://x.test", []string{"curl", "-s", "http://x.test"}},
		{"emenda com CRLF", "curl \\\r\n  -s \\\r\n  http://x.test", []string{"curl", "-s", "http://x.test"}},
		{"emenda com espaço depois da barra", "curl \\  \n  -s \\\t\n http://x.test", []string{"curl", "-s", "http://x.test"}},
		{"emenda no meio da palavra junta os pedaços", "curl http://x.te\\\nst/a", []string{"curl", "http://x.test/a"}},
		{"quebra sem emenda separa palavras", "curl\n-s\nhttp://x.test", []string{"curl", "-s", "http://x.test"}},
		{"quebra dentro de aspas é dado", "curl -d '{\n  \"a\": 1\n}'", []string{"curl", "-d", "{\n  \"a\": 1\n}"}},
		{"emenda dentro de aspas duplas some", "curl \"a\\\nb\"", []string{"curl", "ab"}},

		{"aspas ANSI-C", `curl $'a\nb\tc\\d\'e\"f'`, []string{"curl", "a\nb\tc\\d'e\"f"}},
		{"ANSI-C: hexadecimal, octal e controle", `curl $'\x41\x4a\101\0\cA|\e'`, []string{"curl", "AJA\x00\x01|\x1b"}},
		{"ANSI-C: Unicode de quatro e de oito dígitos", `curl $'oi\u0021 caf\u00e9 \U0001F600'`, []string{"curl", "oi! café 😀"}},
		{"ANSI-C: bytes UTF-8 escritos um a um", `curl $'caf\xc3\xa9'`, []string{"curl", "café"}},
		{"ANSI-C: escape desconhecido fica como está", `curl $'a\zb\x'`, []string{"curl", `a\zb\x`}},
		{"ANSI-C: número que não é caractere", `curl $'\UFFFFFFFF\ud800'`, []string{"curl", "\uFFFD\uFFFD"}},
		{"aspas com cifrão do bash", `curl $"a b"`, []string{"curl", "a b"}},

		{"comentário no fim", "curl http://x.test # baixa a página", []string{"curl", "http://x.test"}},
		{"cerquilha no meio é fragmento", "curl http://x.test/#topo", []string{"curl", "http://x.test/#topo"}},
		{"comentário numa linha do meio", "curl \\\n  # nota\n  http://x.test", []string{"curl", "http://x.test"}},

		{"pipe encerra", "curl http://x.test | jq .", []string{"curl", "http://x.test"}},
		{"ponto e vírgula encerra", "curl http://x.test; echo fim", []string{"curl", "http://x.test"}},
		{"e-e encerra", "curl http://x.test && echo ok", []string{"curl", "http://x.test"}},
		{"segundo plano encerra", "curl http://x.test & echo ok", []string{"curl", "http://x.test"}},
		{"e comercial colado é da URL", "curl http://x.test/?a=1&b=2&c=3", []string{"curl", "http://x.test/?a=1&b=2&c=3"}},

		{"saída para arquivo", "curl http://x.test > saida.json", []string{"curl", "http://x.test"}},
		{"saída no meio do comando", "curl http://x.test >saida.json -s", []string{"curl", "http://x.test", "-s"}},
		{"descritor de erro", "curl http://x.test 2>/dev/null -s", []string{"curl", "http://x.test", "-s"}},
		{"erro junto da saída", "curl http://x.test >out.txt 2>&1", []string{"curl", "http://x.test"}},
		{"as duas saídas", "curl http://x.test &>/dev/null", []string{"curl", "http://x.test"}},
		{"acrescentar ao arquivo", "curl http://x.test >> log.txt", []string{"curl", "http://x.test"}},
		{"dígito citado não é descritor", "curl '2'>x http://x.test", []string{"curl", "2", "http://x.test"}},

		{"variável vira variável do Resqui", `curl "$BASE/users/${ID}" -H "X: $TOKEN_1"`, []string{"curl", "{{BASE}}/users/{{ID}}", "-H", "X: {{TOKEN_1}}"}},
		{"variável fora de aspas", `curl $BASE/users`, []string{"curl", "{{BASE}}/users"}},
		{"valor padrão da variável se perde", `curl "${HOST:-localhost}/x"`, []string{"curl", "{{HOST}}/x"}},
		{"cifrão que não é variável", `curl "R$ 5 $5 $? $" '$x'`, []string{"curl", "R$ 5 $5 $? $", "$x"}},
		{"chaves sem nome ficam como estão", `curl "${#x}" "${"`, []string{"curl", "${#x}", "${"}},

		{"substituição de comando fica como texto", `curl -H "X: $(cat token.txt)" http://x.test`, []string{"curl", "-H", "X: $(cat token.txt)", "http://x.test"}},
		{"substituição fora de aspas não se parte", `curl -d $(cat a b) http://x.test`, []string{"curl", "-d", "$(cat a b)", "http://x.test"}},
		{"substituição aninhada", `curl "$(echo $(date))"`, []string{"curl", "$(echo $(date))"}},
		{"crases ficam como texto", "curl -d `cat a b` http://x.test", []string{"curl", "-d", "`cat a b`", "http://x.test"}},
		{"substituição de processo", `curl -d @<(echo oi) http://x.test`, []string{"curl", "-d", "@<(echo oi)", "http://x.test"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			split, err := splitCommand(c.input)
			if err != nil {
				t.Fatalf("splitCommand(%q): %v", c.input, err)
			}
			if split.dialect != dialectPOSIX {
				t.Errorf("dialeto = %d, esperava POSIX", split.dialect)
			}
			if got := wordTexts(split.words); !slices.Equal(got, c.want) {
				t.Errorf("splitCommand(%q)\n  deu  %q\n  quer %q", c.input, got, c.want)
			}
		})
	}
}

func TestSplitCommandRecordsMetadata(t *testing.T) {
	t.Run("variáveis, sem repetir", func(t *testing.T) {
		split, err := splitCommand(`curl "$A/$B" $A '$C'`)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(split.vars, []string{"A", "B"}) {
			t.Errorf("variáveis = %q", split.vars)
		}
	})
	t.Run("execução", func(t *testing.T) {
		for _, input := range []string{`curl "$(id)"`, "curl `id`", `curl <(id)`} {
			split, err := splitCommand(input)
			if err != nil {
				t.Fatal(err)
			}
			if !split.hasCmdSubst {
				t.Errorf("splitCommand(%q) não marcou a substituição de comando", input)
			}
		}
	})
	t.Run("e comercial solto", func(t *testing.T) {
		split, _ := splitCommand("curl http://x.test/?a=1&b=2")
		if !split.hasBareAmpersand {
			t.Error("faltou marcar o & colado")
		}
		split, _ = splitCommand("curl 'http://x.test/?a=1&b=2'")
		if split.hasBareAmpersand {
			t.Error("um & entre aspas não é o caso")
		}
	})
	t.Run("resto depois do terminador", func(t *testing.T) {
		split, _ := splitCommand("curl http://a.test; curl http://b.test")
		if !firstWordIsCurl(split.rest) {
			t.Errorf("resto = %q", split.rest)
		}
		split, _ = splitCommand("curl http://a.test | jq .")
		if firstWordIsCurl(split.rest) {
			t.Errorf("um pipe para o jq não é outro comando curl: %q", split.rest)
		}
	})
	t.Run("primeira palavra de cada linha", func(t *testing.T) {
		split, _ := splitCommand("curl http://a.test\ncurl http://b.test \\\n -s")
		var newLines []string
		for _, w := range split.words {
			if w.newLine {
				newLines = append(newLines, w.text)
			}
		}
		if !slices.Equal(newLines, []string{"curl"}) {
			t.Errorf("palavras em linha nova = %q (a primeira do texto não conta, a emendada também não)", newLines)
		}
	})
}

func TestSplitCommandUnclosedQuote(t *testing.T) {
	cases := []struct {
		input string
		want  error
	}{
		{`curl 'abc`, errUnclosedSingleQuote},
		{`curl "abc`, errUnclosedDoubleQuote},
		{`curl $'abc\'`, errUnclosedSingleQuote},
		{`curl "a\"`, errUnclosedDoubleQuote},
	}
	for _, c := range cases {
		if _, err := splitCommand(c.input); !errors.Is(err, c.want) {
			t.Errorf("splitCommand(%q) = %v, esperava %v", c.input, err, c.want)
		}
	}
}

func TestSplitCommandStdin(t *testing.T) {
	t.Run("here-document literal", func(t *testing.T) {
		split, err := splitCommand("curl -d @- http://x.test <<'FIM'\n{\"a\": \"$b\"}\nlinha 2\nFIM\n")
		if err != nil {
			t.Fatal(err)
		}
		if got := wordTexts(split.words); !slices.Equal(got, []string{"curl", "-d", "@-", "http://x.test"}) {
			t.Errorf("palavras = %q", got)
		}
		if split.stdin == nil || *split.stdin != "{\"a\": \"$b\"}\nlinha 2\n" {
			t.Errorf("entrada = %v", split.stdin)
		}
		if len(split.vars) != 0 {
			t.Errorf("delimitador entre aspas não expande nada: %q", split.vars)
		}
	})
	t.Run("here-document com expansão", func(t *testing.T) {
		split, err := splitCommand("curl -d @- http://x.test <<FIM\n{\"a\": \"$TOKEN\", \"b\": \"\\$5\"}\nFIM")
		if err != nil {
			t.Fatal(err)
		}
		if split.stdin == nil || *split.stdin != "{\"a\": \"{{TOKEN}}\", \"b\": \"$5\"}\n" {
			t.Errorf("entrada = %q", *split.stdin)
		}
		if !slices.Equal(split.vars, []string{"TOKEN"}) {
			t.Errorf("variáveis = %q", split.vars)
		}
	})
	t.Run("here-document que tira os tabs", func(t *testing.T) {
		split, _ := splitCommand("curl -d @- http://x.test <<-FIM\n\t\ta\n\tFIM\n")
		if split.stdin == nil || *split.stdin != "a\n" {
			t.Errorf("entrada = %v", split.stdin)
		}
	})
	t.Run("o comando continua depois do delimitador", func(t *testing.T) {
		split, _ := splitCommand("curl -d @- <<FIM http://x.test -s\ncorpo\nFIM\n")
		if got := wordTexts(split.words); !slices.Equal(got, []string{"curl", "-d", "@-", "http://x.test", "-s"}) {
			t.Errorf("palavras = %q", got)
		}
	})
	t.Run("here-string", func(t *testing.T) {
		split, _ := splitCommand(`curl -d @- http://x.test <<< '{"a":1}'`)
		if split.stdin == nil || *split.stdin != "{\"a\":1}\n" {
			t.Errorf("entrada = %v", split.stdin)
		}
		if got := wordTexts(split.words); !slices.Equal(got, []string{"curl", "-d", "@-", "http://x.test"}) {
			t.Errorf("palavras = %q", got)
		}
	})
	t.Run("arquivo redirecionado não é lido", func(t *testing.T) {
		split, _ := splitCommand("curl -d @- http://x.test < corpo.json")
		if split.stdin != nil || !split.stdinFromFile {
			t.Errorf("entrada = %v, deArquivo = %v", split.stdin, split.stdinFromFile)
		}
		if got := wordTexts(split.words); !slices.Equal(got, []string{"curl", "-d", "@-", "http://x.test"}) {
			t.Errorf("palavras = %q", got)
		}
	})
}

func TestSplitCommandCmd(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  []string
	}{
		{
			"emenda com ^",
			"curl \"http://x.test/a\" ^\r\n  -H \"Accept: */*\" ^\r\n  -s",
			[]string{"curl", "http://x.test/a", "-H", "Accept: */*", "-s"},
		},
		{
			"como o Chrome copia: tudo escapado com ^",
			`curl ^"http://x.test/a?x=1^&y=2^" ^` + "\n" + `  -H ^"sec-ch-ua: ^\^"Chromium^\^";v=^\^"120^\^"^" ^` + "\n" +
				`  --data-raw ^"^{^\^"a^\^":^\^"1 ^< 2^\^"^}^"`,
			[]string{"curl", "http://x.test/a?x=1&y=2", "-H", `sec-ch-ua: "Chromium";v="120"`, "--data-raw", `{"a":"1 < 2"}`},
		},
		{
			"porcentagem do Chrome",
			`curl ^"http://x.test/a^%^20b?p=100^%^"`,
			[]string{"curl", "http://x.test/a%20b?p=100%"},
		},
		{
			"quebra de linha dentro do valor",
			"curl ^\"http://x.test^\" ^\n  --data-raw ^\"linha 1^\n\nlinha 2^\"",
			[]string{"curl", "http://x.test", "--data-raw", "linha 1\nlinha 2"},
		},
		{
			"barras dobradas pelo navegador são desfeitas",
			`curl ^"http://x.test^" ^` + "\n" + `  --data-raw ^"^{^\^"p^\^":^\^"C:^\^\^\^\dir^\^",^\^"n^\^":^\^"a^\^\nb^\^"^}^"`,
			[]string{"curl", "http://x.test", "--data-raw", `{"p":"C:\\dir","n":"a\nb"}`},
		},
		{
			"barra sozinha não é dobra",
			"curl \"http://x.test\" ^\n  -o \"C:\\Users\\ana\\saida.json\" -d \"{\\\"n\\\":\\\"a\\nb\\\"}\"",
			[]string{"curl", "http://x.test", "-o", `C:\Users\ana\saida.json`, "-d", `{"n":"a\nb"}`},
		},
		{
			"aspas dobradas dentro de aspas",
			"curl \"http://x.test\" ^\n  -d \"{\"\"a\"\":\"\"b\"\"}\"",
			[]string{"curl", "http://x.test", "-d", `{"a":"b"}`},
		},
		{
			"^ dentro de aspas do cmd é literal",
			"curl \"http://x.test/?q=a^b\" ^\n  -s",
			[]string{"curl", "http://x.test/?q=a^b", "-s"},
		},
		{
			"variável de ambiente",
			"curl \"%BASE_URL%/users\" ^\n  -H \"Authorization: Bearer %TOKEN%\"",
			[]string{"curl", "{{BASE_URL}}/users", "-H", "Authorization: Bearer {{TOKEN}}"},
		},
		{
			"URL codificada não é variável",
			"curl \"http://x.test/%E2%80%99/%C3%A9t%C3%A9?q=50%\" ^\n  -s",
			[]string{"curl", "http://x.test/%E2%80%99/%C3%A9t%C3%A9?q=50%", "-s"},
		},
		{
			"& encerra, | encerra",
			"curl \"http://x.test\" ^\n  -s & echo fim",
			[]string{"curl", "http://x.test", "-s"},
		},
		{
			"& colado é da URL",
			"curl http://x.test/?a=1&b=2 ^\n  -s",
			[]string{"curl", "http://x.test/?a=1&b=2", "-s"},
		},
		{
			"redirecionamento encerra",
			"curl \"http://x.test\" ^\n  -s > saida.json",
			[]string{"curl", "http://x.test", "-s"},
		},
		{
			"aspas simples de um comando adaptado do bash",
			"curl 'http://x.test/a b' ^\n  -H 'Accept: */*'",
			[]string{"curl", "http://x.test/a b", "-H", "Accept: */*"},
		},
		{
			"aspa simples no meio da palavra é texto",
			"curl http://x.test/it's ^\n  -s",
			[]string{"curl", "http://x.test/it's", "-s"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			split, err := splitCommand(c.input)
			if err != nil {
				t.Fatalf("splitCommand: %v", err)
			}
			if split.dialect != dialectCmd {
				t.Fatalf("dialeto = %d, esperava cmd", split.dialect)
			}
			if got := wordTexts(split.words); !slices.Equal(got, c.want) {
				t.Errorf("deu  %q\nquer %q", got, c.want)
			}
		})
	}
}

// O Firefox, ao copiar para o Windows, não usa `^`: dobra as aspas, dobra as
// barras, isola cada `%` entre aspas e escapa `$` e crase com crase.
func TestSplitCommandWindowsFirefox(t *testing.T) {
	input := `curl "http://x.test/a"%"20b" -X POST -H "Content-Type: application/json" ` +
		"--data-raw \"{\"\"q\"\":\"\"query(`$id: ID) { a }\"\",\"\"p\"\":\"\"C:\\\\\\\\dir\"\",\"\"c\"\":\"\"a``b\"\"}\""
	split, err := splitCommand(input)
	if err != nil {
		t.Fatal(err)
	}
	if split.dialect != dialectCmd {
		t.Fatalf("dialeto = %d, esperava cmd", split.dialect)
	}
	want := []string{
		"curl", "http://x.test/a%20b", "-X", "POST", "-H", "Content-Type: application/json",
		"--data-raw", "{\"q\":\"query($id: ID) { a }\",\"p\":\"C:\\\\dir\",\"c\":\"a`b\"}",
	}
	if got := wordTexts(split.words); !slices.Equal(got, want) {
		t.Errorf("deu  %q\nquer %q", got, want)
	}
}

func TestSplitCommandPowerShell(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  []string
	}{
		{
			"emenda com crase",
			"curl.exe 'http://x.test/a' `\n  -H 'Accept: */*' `\r\n  -s",
			[]string{"curl.exe", "http://x.test/a", "-H", "Accept: */*", "-s"},
		},
		{
			"aspa simples dobrada",
			"curl.exe 'http://x.test' `\n  -d 'it''s'",
			[]string{"curl.exe", "http://x.test", "-d", "it's"},
		},
		{
			"aspas duplas: dobrada e escapada com crase",
			"curl.exe \"http://x.test\" `\n  -d \"a \"\"b\"\" `\"c`\" `$d ``e\"",
			[]string{"curl.exe", "http://x.test", "-d", "a \"b\" \"c\" $d `e"},
		},
		{
			"escapes com crase",
			"curl.exe \"http://x.test\" `\n  -d \"a`nb`tc`r`u{e9}`u{1F600}\"",
			[]string{"curl.exe", "http://x.test", "-d", "a\nb\tc\ré😀"},
		},
		{
			"barra invertida é um caractere comum",
			"curl.exe 'http://x.test' `\n  -o C:\\Users\\ana\\s.json -d 'a\\nb'",
			[]string{"curl.exe", "http://x.test", "-o", `C:\Users\ana\s.json`, "-d", `a\nb`},
		},
		{
			"variáveis",
			"curl.exe \"$env:BASE/users/$id\" `\n  -H \"X: ${env:TOKEN}\" -H 'Y: $literal'",
			[]string{"curl.exe", "{{BASE}}/users/{{id}}", "-H", "X: {{TOKEN}}", "-H", "Y: $literal"},
		},
		{
			"aspas escritas para o PowerShell antigo",
			"curl.exe 'http://x.test' `\n  -d '{\\\"a\\\":\\\"b \\\\\\\"c\\\\\\\"\\\"}' -H 'If-None-Match: \\\"abc\\\"'",
			[]string{"curl.exe", "http://x.test", "-d", `{"a":"b \"c\""}`, "-H", `If-None-Match: "abc"`},
		},
		{
			"aspas soltas mostram que não há o que desfazer",
			"curl.exe 'http://x.test' `\n  -d '{\"a\":\"b \\\"c\\\"\"}'",
			[]string{"curl.exe", "http://x.test", "-d", `{"a":"b \"c\""}`},
		},
		{
			"comentário e pipe",
			"curl.exe 'http://x.test' ` \n  -s # nota\n | ConvertFrom-Json",
			[]string{"curl.exe", "http://x.test", "-s"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			split, err := splitCommand(c.input)
			if err != nil {
				t.Fatalf("splitCommand: %v", err)
			}
			if split.dialect != dialectPowerShell {
				t.Fatalf("dialeto = %d, esperava PowerShell", split.dialect)
			}
			if got := wordTexts(split.words); !slices.Equal(got, c.want) {
				t.Errorf("deu  %q\nquer %q", got, c.want)
			}
		})
	}
}

// Fora do PowerShell, `\"` dentro de aspas simples só é relido quando o
// resultado é JSON e o original não era.
func TestRewriteQuotesOutsidePowerShell(t *testing.T) {
	cases := []struct {
		input   string
		want    string
		rewrite bool
	}{
		{`curl -d '{\"a\":1}' http://x.test`, `{"a":1}`, true},
		{`curl -d '{\"a\":\"b \\\"c\\\"\"}' http://x.test`, `{"a":"b \"c\""}`, true},
		{`curl -d '{"a":"b \"c\""}' http://x.test`, `{"a":"b \"c\""}`, false},
		{`curl -d 'diga \"oi\"' http://x.test`, `diga \"oi\"`, false},
		{`curl -d '"\"citado\""' http://x.test`, `"\"citado\""`, false},
	}
	for _, c := range cases {
		split, err := splitCommand(c.input)
		if err != nil {
			t.Fatal(err)
		}
		if got := split.words[2].text; got != c.want {
			t.Errorf("splitCommand(%q): corpo = %q, quer %q", c.input, got, c.want)
		}
		if split.quotesRewritten != c.rewrite {
			t.Errorf("splitCommand(%q): quotesRewritten = %v", c.input, split.quotesRewritten)
		}
	}
}

func TestUnescapeCQuotes(t *testing.T) {
	cases := []struct {
		input string
		want  string
		ok    bool
	}{
		{`{\"a\":1}`, `{"a":1}`, true},
		{`a\\\"b`, `a\"b`, true},
		{`C:\dir \"x\"`, `C:\dir "x"`, true},
		{`sem aspas`, `sem aspas`, false},
		{`{"a":1}`, `{"a":1}`, false},
		{`a\\"b`, `a\\"b`, false}, // número par de barras: a aspa está solta
		{`\"a" b`, `\"a" b`, false},
	}
	for _, c := range cases {
		got, ok := unescapeCQuotes(c.input)
		if got != c.want || ok != c.ok {
			t.Errorf("unescapeCQuotes(%q) = %q, %v; quer %q, %v", c.input, got, ok, c.want, c.ok)
		}
	}
}

// Um texto enorme feito só de caracteres especiais não pode custar mais do que
// uma passada: é a garantia de que o teto de 1 MiB basta como limite de tempo.
func TestSplitCommandHostileInput(t *testing.T) {
	for _, chunk := range []string{"$(", "`", "\\", "^\n", "'", "\"", "${", "<<X ", "%A", "$'\\", "&", ">"} {
		input := "curl " + strings.Repeat(chunk, MaxCommandBytes/len(chunk)/8)
		if _, err := splitCommand(input); err != nil &&
			!errors.Is(err, errUnclosedSingleQuote) && !errors.Is(err, errUnclosedDoubleQuote) {
			t.Errorf("pedaço %q: erro inesperado: %v", chunk, err)
		}
	}
}
