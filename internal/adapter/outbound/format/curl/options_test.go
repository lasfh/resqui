package curl

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// optionLineRe casa uma linha do `curl --help all`:
//
//	-d, --data <data>                   HTTP POST data
//	    --compressed                    Request compressed response
//	-x, --proxy [protocol://]host[:port]  Use this proxy
var optionLineRe = regexp.MustCompile(`^\s+(?:-(.), )?--([A-Za-z0-9.-]+)( (?:<[^>]*>|\[\S+))?`)

// TestOptionTableMatchesCurl compara a tabela com a ajuda do curl 8.7.1, guardada
// em testdata como saiu de `curl --help all`. Cada opção da ajuda precisa
// existir na tabela com a mesma letra e a mesma aridade — é a aridade errada de
// uma única opção que faz o argumento dela ser lido como URL.
func TestOptionTableMatchesCurl(t *testing.T) {
	help, err := os.ReadFile("testdata/curl-8.7.1-help.txt")
	if err != nil {
		t.Fatal(err)
	}

	seen := 0
	for line := range strings.Lines(string(help)) {
		m := optionLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		seen++
		letter, name, takesArg := m[1], m[2], m[3] != ""

		o, ok := longOptions[name]
		if !ok {
			t.Errorf("--%s não está na tabela", name)
			continue
		}
		if o.takesArg != takesArg {
			t.Errorf("--%s: argumento = %v na tabela, %v no curl", name, o.takesArg, takesArg)
		}
		switch {
		case letter == "" && o.short != 0:
			t.Errorf("--%s: a tabela dá a letra -%c, que o curl não tem", name, o.short)
		case letter != "" && o.short != letter[0]:
			t.Errorf("--%s: letra = %q na tabela, -%s no curl", name, string(o.short), letter)
		case letter != "" && shortOptions[letter[0]] != o:
			t.Errorf("-%s não leva a --%s", letter, name)
		}
	}
	// A contagem garante que a expressão regular não deixou a ajuda passar em
	// branco: são 258 opções na versão 8.7.1.
	if seen != 258 {
		t.Errorf("li %d opções da ajuda, esperava 258", seen)
	}
}

// As listas em texto são fáceis de editar e fáceis de errar: um nome repetido
// ou uma letra usada duas vezes passaria despercebido, porque o mapa fica com
// a última.
func TestOptionTableNoDuplicates(t *testing.T) {
	names := map[string]int{}
	letters := map[byte]string{}
	record := func(name string, letter byte) {
		names[name]++
		if letter == 0 {
			return
		}
		if other, exists := letters[letter]; exists && other != name {
			t.Errorf("a letra -%c serve a --%s e a --%s", letter, other, name)
		}
		letters[letter] = name
	}
	for _, o := range handledOptions {
		record(o.long, o.short)
	}
	for _, list := range []string{silentWithArg, silentNoArg} {
		for item := range strings.FieldsSeq(list) {
			name, letter, _ := strings.Cut(item, "/")
			if len(letter) > 1 {
				t.Errorf("%q: a forma curta tem uma letra só", item)
			}
			var l byte
			if letter != "" {
				l = letter[0]
			}
			record(name, l)
		}
	}
	for name, count := range names {
		if count > 1 {
			t.Errorf("--%s aparece %d vezes", name, count)
		}
	}
	if len(names) != len(longOptions) {
		t.Errorf("%d nomes nas listas, %d no índice", len(names), len(longOptions))
	}
}

func TestLookupLongOption(t *testing.T) {
	cases := []struct {
		name     string
		want     string // nome canônico; vazio: desconhecida
		negated  bool
		expanded bool
	}{
		{"data", "data", false, false},
		{"data-raw", "data-raw", false, false},
		{"user", "user", false, false}, // nome exato vence o prefixo de user-agent
		{"location", "location", false, false},
		{"no-location", "location", true, false},
		{"no-insecure", "insecure", true, false},
		{"no-buffer", "no-buffer", false, false},
		{"buffer", "no-buffer", true, false},
		{"keepalive", "no-keepalive", true, false},
		{"expand-data", "data", false, true},
		{"expand-url", "url", false, true},

		// Abreviações: só quando uma única opção começa assim.
		{"data-url", "data-urlencode", false, false},
		{"user-", "user-agent", false, false},
		{"compr", "", false, false}, // compressed e compressed-ssh
		{"loc", "", false, false},
		{"data-", "", false, false},
		{"h", "", false, false},

		// `--no-` só nega opção sem argumento, e `--expand-` só expande com.
		{"no-data", "", false, false},
		{"no-proxy", "", false, false},
		{"expand-location", "", false, false},

		{"", "", false, false},
		{"inventada", "", false, false},
		{"Data", "", false, false}, // o curl distingue maiúsculas
	}
	for _, c := range cases {
		m, ok := lookupLongOption(c.name)
		switch {
		case c.want == "" && ok:
			t.Errorf("lookupLongOption(%q) achou --%s", c.name, m.spec.long)
		case c.want != "" && !ok:
			t.Errorf("lookupLongOption(%q) não achou nada, esperava --%s", c.name, c.want)
		case c.want != "" && (m.spec.long != c.want || m.negated != c.negated || m.expanded != c.expanded):
			t.Errorf("lookupLongOption(%q) = --%s (negada %v, expandida %v)", c.name, m.spec.long, m.negated, m.expanded)
		}
	}
}
