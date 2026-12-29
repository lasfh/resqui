package variable

import (
	"math"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// mapLookup faz um Lookup de um mapa, que é como os casos descrevem as variáveis.
func mapLookup(m map[string]string) Lookup {
	return func(name string) (string, bool) {
		v, ok := m[name]
		return v, ok
	}
}

// postmanRegex é a expressão de postman-collection
// (lib/superstring/index.js, REGEX_EXTRACT_VARS). O pacote não a usa — a
// varredura é escrita à mão —, e por isso os testes a usam como juiz.
var postmanRegex = regexp.MustCompile(`\{\{([^{}]*?)\}\}`)

// referenceExpand é o algoritmo do Postman escrito do jeito mais direto possível,
// com a expressão regular e o laço de lá (Substitutor.parse, no mesmo arquivo)
// — repete enquanto a passada casar algum marcador, mesmo sem valor, até
// MaxPasses —, mais a tolerância do nome aparado. Serve de juiz para Expand.
//
// ok falso quer dizer que o texto passaria de limit no meio do caminho e a
// comparação não vale; a partir daí as trocas param, para que uma bomba de
// variáveis não custe ao teste a memória que custaria sem limite nenhum.
func referenceExpand(s string, lookup Lookup, limit int) (string, bool) {
	for range MaxPasses {
		matched, overflowed := false, false
		size := len(s)
		s = postmanRegex.ReplaceAllStringFunc(s, func(placeholder string) string {
			matched = true
			if overflowed {
				return placeholder
			}
			value, ok := lookup(placeholder[2 : len(placeholder)-2])
			if !ok {
				if trimmed := strings.TrimSpace(placeholder[2 : len(placeholder)-2]); len(trimmed) != len(placeholder)-4 {
					value, ok = lookup(trimmed)
				}
			}
			if !ok {
				return placeholder
			}
			if size += len(value) - len(placeholder); size > limit {
				overflowed = true
				return placeholder
			}
			return value
		})
		if overflowed || len(s) > limit {
			return "", false
		}
		if !matched {
			break
		}
	}
	return s, true
}

// exampleVars exercitam cada regra do algoritmo: valor que cita outra
// variável, nome composto, ciclo, cadeia e valor vazio.
var exampleVars = map[string]string{
	"base":     "https://{{host}}/v1",
	"host":     "api.exemplo.test",
	"env":      "prod",
	"url_prod": "https://prod",
	"ciclo":    "{{ciclo}}",
	"a":        "{{b}}",
	"b":        "{{c}}",
	"c":        "fim",
	"vazio":    "",
}

func TestExpandFollowsPostmanAlgorithm(t *testing.T) {
	cases := []struct {
		name, input, want string
	}{
		// O que o Postman faz, regra por regra.
		{"valor que cita outra variável", "{{base}}/users", "https://api.exemplo.test/v1/users"},
		{"nome aninhado resolve de dentro para fora", "{{url_{{env}}}}/x", "https://prod/x"},
		{"sem valor fica literal", "{{nao_existe}}/x", "{{nao_existe}}/x"},
		{"referência circular para no limite", "{{ciclo}}", "{{ciclo}}"},
		{"cadeia de três", "{{a}}", "fim"},
		{"nome vazio", "{{}}", "{{}}"},
		{"valor vazio é valor", "[{{vazio}}]", "[]"},
		{"chaves soltas em volta", "{ {{host}} }", "{ api.exemplo.test }"},
		{"chave tripla", "{{{host}}}", "{api.exemplo.test}"},

		// Chaves que não formam marcador.
		{"texto sem marcador", "sem variável nenhuma", "sem variável nenhuma"},
		{"texto vazio", "", ""},
		{"fecha antes de abrir", "}}{{", "}}{{"},
		{"falta uma chave no fim", "{{host}", "{{host}"},
		{"falta uma chave no começo", "{host}}", "{host}}"},
		{"chave no meio do nome", "{{ho}st}}", "{{ho}st}}"},
		{"abre sem fechar e depois um marcador", "{{a{{host}}", "{{aapi.exemplo.test"},
		{"sobra de fechamento", "{{host}}}}", "api.exemplo.test}}"},
		{"só chaves abrindo", "{{{{{{", "{{{{{{"},
		{"chave quádrupla vira marcador de outro nome", "{{{{host}}}}", "{{api.exemplo.test}}"},
		{"corpo JSON com objetos aninhados", `{"a":{"b":"{{c}}"}}`, `{"a":{"b":"fim"}}`},
		{"marcador colado nas chaves do JSON", `{"a":{{c}}}`, `{"a":fim}`},

		// Vários marcadores.
		{"dois colados", "{{host}}{{host}}", "api.exemplo.testapi.exemplo.test"},
		{"com e sem valor no mesmo texto", "{{host}}/{{falta}}/{{c}}", "api.exemplo.test/{{falta}}/fim"},
		{"em linhas diferentes", "{{host}}\n{{c}}", "api.exemplo.test\nfim"},

		// A tolerância do Resqui: sem o nome exato, vale o nome aparado.
		{"espaços nas pontas", "{{ host }}", "api.exemplo.test"},
		{"espaço só de um lado", "{{host }}", "api.exemplo.test"},
		{"quebra de linha e tabulação nas pontas", "{{\n\thost\n}}", "api.exemplo.test"},
		{"espaço não separável, colado de uma página", "{{\u00a0host\u00a0}}", "api.exemplo.test"},
		{"só espaços", "{{   }}", "{{   }}"},
		{"aparado sem valor fica literal como veio", "{{ falta }}", "{{ falta }}"},
		{"nome aparado e aninhado", "{{ url_{{ env }} }}", "https://prod"},
	}
	lookup := mapLookup(exampleVars)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Expand(c.input, lookup); got != c.want {
				t.Errorf("Expand(%q) = %q, quer %q", c.input, got, c.want)
			}
			// O juiz precisa concordar: é ele que garante que o caso descreve o
			// Postman, e não só esta implementação.
			if ref, _ := referenceExpand(c.input, lookup, math.MaxInt); ref != c.want {
				t.Errorf("a referência dá %q para %q, e o caso quer %q", ref, c.input, c.want)
			}
		})
	}
}

func TestExpandAcceptsAnyCharInName(t *testing.T) {
	vars := map[string]string{
		"api.url":         "ponto",
		"vault:token":     "dois-pontos",
		"nome com espaço": "espaço",
		"a-b":             "hífen",
		"a/b":             "barra",
		"ação":            "acento",
		"$guid":           "do usuário",
		"@x#y":            "símbolos",
		"1":               "dígito",
		"日本":              "ideograma",
		`com "aspas"`:     "aspas",
		"a\tb":            "tabulação",
		"MAIUSCULA":       "maiúscula",
		"\xff":            "byte inválido",
	}
	lookup := mapLookup(vars)
	for name, value := range vars {
		if got := Expand("<{{"+name+"}}>", lookup); got != "<"+value+">" {
			t.Errorf("{{%s}}: saiu %q, quer %q", name, got, "<"+value+">")
		}
	}
	// O nome diferencia maiúsculas de minúsculas.
	if got := Expand("{{maiuscula}}", lookup); got != "{{maiuscula}}" {
		t.Errorf("{{maiuscula}} não devia achar MAIUSCULA: saiu %q", got)
	}
}

func TestExpandPrefersExactOverTrimmedName(t *testing.T) {
	lookup := mapLookup(map[string]string{
		" host ": "exato",
		"host":   "aparado",
	})
	cases := map[string]string{
		"{{ host }}":   "exato",   // o nome com os espaços existe: é ele, como no Postman
		"{{host}}":     "aparado", // nome sem espaços
		"{{  host}}":   "aparado", // "  host" não existe; aparado, sim
		"{{ host  }}":  "aparado", // dois espaços no fim: outro nome
		"{{\thost\t}}": "aparado",
	}
	for input, want := range cases {
		if got := Expand(input, lookup); got != want {
			t.Errorf("Expand(%q) = %q, quer %q", input, got, want)
		}
	}
}

func TestExpandBuildsPlaceholderFromValues(t *testing.T) {
	// Consequência de examinar o resultado de novo a cada passada, igual à do
	// Postman: valores que trazem as chaves montam um marcador, e ele resolve.
	lookup := mapLookup(map[string]string{"abre": "{{", "fecha": "}}", "x": "achou"})
	if got := Expand("{{abre}}x{{fecha}}", lookup); got != "achou" {
		t.Errorf("saiu %q, quer %q", got, "achou")
	}
	// O valor trocado numa passada só é examinado na seguinte: aqui o "{{" que
	// chega de abre não se junta ao "x}}" na mesma passada.
	if got := expandOnePass("{{abre}}x}}", lookup); got != "{{x}}" {
		t.Errorf("uma passada: saiu %q, quer %q", got, "{{x}}")
	}
}

// expandOnePass expõe a passada isolada, sem o laço.
func expandOnePass(s string, lookup Lookup) string {
	out, _ := pass(s, lookup, math.MaxInt)
	return out
}

func TestExpandStopsAtMaxPasses(t *testing.T) {
	// chain(n) faz v1 citar v2, que cita v3... até vn, que vale "fim": são
	// precisas n passadas para chegar ao fim.
	chain := func(n int) Lookup {
		m := map[string]string{"v" + strconv.Itoa(n): "fim"}
		for i := 1; i < n; i++ {
			m["v"+strconv.Itoa(i)] = "{{v" + strconv.Itoa(i+1) + "}}"
		}
		return mapLookup(m)
	}
	if got := Expand("{{v1}}", chain(MaxPasses)); got != "fim" {
		t.Errorf("cadeia de %d: saiu %q, quer %q", MaxPasses, got, "fim")
	}
	want := "{{v" + strconv.Itoa(MaxPasses+1) + "}}"
	if got := Expand("{{v1}}", chain(MaxPasses+1)); got != want {
		t.Errorf("cadeia de %d: saiu %q, quer %q (o que passa do limite fica como está)", MaxPasses+1, got, want)
	}
}

func TestExpandStopsOnCircularReference(t *testing.T) {
	cases := []struct {
		name  string
		vars  map[string]string
		input string
		want  string
	}{
		{"a si mesma", map[string]string{"a": "{{a}}"}, "{{a}}", "{{a}}"},
		// Dezenove passadas alternando entre a e b: a ímpar termina em b.
		{"duas que se citam", map[string]string{"a": "{{b}}", "b": "{{a}}"}, "{{a}}", "{{b}}"},
		{"três em roda", map[string]string{"a": "{{b}}", "b": "{{c}}", "c": "{{a}}"}, "{{a}}", "{{b}}"},
		{"que cresce a cada volta", map[string]string{"a": "x{{a}}"}, "{{a}}", strings.Repeat("x", MaxPasses) + "{{a}}"},
		{"pelo nome aparado", map[string]string{"a": "{{ a }}"}, "{{a}}", "{{ a }}"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lookups := 0
			lookup := func(name string) (string, bool) {
				lookups++
				v, ok := c.vars[name]
				return v, ok
			}
			if got := Expand(c.input, lookup); got != c.want {
				t.Errorf("saiu %q, quer %q", got, c.want)
			}
			// Um marcador por passada, e no máximo duas consultas por marcador
			// (o nome exato e o aparado).
			if lookups > 2*MaxPasses {
				t.Errorf("%d consultas: o laço passou de %d passadas", lookups, MaxPasses)
			}
		})
	}
}

func TestExpandDoublesOnlyUpToMaxPasses(t *testing.T) {
	// Uma variável que se cita duas vezes dobra o texto a cada passada. Com 19
	// passadas são 2¹⁹ marcadores — o tamanho exato prova o limite.
	lookup := mapLookup(map[string]string{"a": "{{a}}{{a}}"})
	got := Expand("{{a}}", lookup)
	if want := len("{{a}}") << MaxPasses; len(got) != want {
		t.Fatalf("saíram %d bytes, quer %d", len(got), want)
	}
	if strings.ReplaceAll(got, "{{a}}", "") != "" {
		t.Error("o resultado devia ser só marcadores {{a}}")
	}
}

func TestExpandLooksUpEachOccurrence(t *testing.T) {
	// O contador faz o papel de {{$randomInt}}: se Expand guardasse o valor por
	// nome, os dois marcadores sairiam iguais.
	n := 0
	lookup := func(name string) (string, bool) {
		if name != "$randomInt" {
			return "", false
		}
		n++
		return strconv.Itoa(n), true
	}
	if got := Expand("{{$randomInt}}-{{$randomInt}}-{{$randomInt}}", lookup); got != "1-2-3" {
		t.Errorf("saiu %q, quer %q", got, "1-2-3")
	}
	// Também quando o marcador chega pelo valor de outra variável.
	n = 0
	indirect := func(name string) (string, bool) {
		if name == "par" {
			return "{{$randomInt}}/{{$randomInt}}", true
		}
		return lookup(name)
	}
	if got := Expand("{{par}} {{par}}", indirect); got != "1/2 3/4" {
		t.Errorf("saiu %q, quer %q", got, "1/2 3/4")
	}
}

func TestExpandDoesNotRepeatFailedLookup(t *testing.T) {
	// O Postman gasta as 19 passadas num marcador sem valor; aqui a passada que
	// não troca nada encerra o laço, e o resultado é o mesmo.
	cases := map[string]int{
		"{{falta}}":         1, // só o nome exato
		"{{ falta }}":       2, // o exato e o aparado
		"{{falta}}{{nada}}": 2,
		"sem marcador":      0,
		"{{":                0,
		"{{}}":              0, // o nome vazio nem é consultado
		"{{   }}":           1, // o exato, só de espaços; aparado, ficaria vazio
	}
	for input, want := range cases {
		lookups := 0
		got := Expand(input, func(string) (string, bool) {
			lookups++
			return "", false
		})
		if got != input {
			t.Errorf("Expand(%q) mudou o texto: %q", input, got)
		}
		if lookups != want {
			t.Errorf("Expand(%q) fez %d consultas, quer %d", input, lookups, want)
		}
	}
}

func TestExpandNeverResolvesEmptyName(t *testing.T) {
	// Um Lookup ingênuo, feito de um mapa em que entrou uma linha sem chave:
	// nem assim {{}} vira valor.
	queried := []string{}
	lookup := func(name string) (string, bool) {
		queried = append(queried, name)
		v, ok := map[string]string{"": "linha sem chave", "a": "1"}[name]
		return v, ok
	}
	for input, want := range map[string]string{
		"{{}}":            "{{}}",
		"{{ }}":           "{{ }}",
		"{{\t\n}}":        "{{\t\n}}",
		"[{{}}{{a}}{{}}]": "[{{}}1{{}}]",
	} {
		if got := Expand(input, lookup); got != want {
			t.Errorf("Expand(%q) = %q, quer %q", input, got, want)
		}
	}
	if slices.Contains(queried, "") {
		t.Error("o nome vazio chegou ao Lookup")
	}
}

func TestExpandWithNilLookup(t *testing.T) {
	for _, s := range []string{"", "texto", "{{a}}", "{{$guid}}"} {
		if got := Expand(s, nil); got != s {
			t.Errorf("Expand(%q, nil) = %q, quer o texto como veio", s, got)
		}
	}
}

func TestExpandNoAllocsWhenUnchanged(t *testing.T) {
	lookup := mapLookup(map[string]string{})
	for _, s := range []string{
		"https://api.exemplo.test/v1/users?pagina=2",
		`{"a":{"b":[1,2,3]}}`,
		"{{sem_valor}}",
	} {
		if n := testing.AllocsPerRun(100, func() { Expand(s, lookup) }); n != 0 {
			t.Errorf("Expand(%q) fez %v alocações; texto que não muda devia voltar sem nenhuma", s, n)
		}
	}
}

func TestExpandRespectsGrowthLimit(t *testing.T) {
	value := strings.Repeat("v", 40)
	lookup := mapLookup(map[string]string{
		"v":     value,
		"curto": "c",
		"bomba": "{{bomba}}{{bomba}}{{bomba}}",
	})

	t.Run("a troca que estouraria fica literal", func(t *testing.T) {
		// 15 bytes de entrada e folga de 100: cabem duas trocas de 40 (85
		// bytes); a terceira levaria a 120.
		got := expand("{{v}}{{v}}{{v}}", lookup, 100)
		if want := value + value + "{{v}}"; got != want {
			t.Errorf("saiu %q, quer %q", got, want)
		}
	})
	t.Run("o que cabe depois do que não coube ainda entra", func(t *testing.T) {
		got := expand("{{v}}{{v}}{{v}}{{curto}}", lookup, 80)
		if want := value + value + "{{v}}c"; got != want {
			t.Errorf("saiu %q, quer %q", got, want)
		}
	})
	t.Run("troca que encolhe sempre cabe", func(t *testing.T) {
		if got := expand("{{curto}}{{curto}}", lookup, 0); got != "cc" {
			t.Errorf("saiu %q, quer %q", got, "cc")
		}
	})
	t.Run("folga zero não deixa crescer", func(t *testing.T) {
		if got := expand("{{v}}", lookup, 0); got != "{{v}}" {
			t.Errorf("saiu %q, quer o marcador literal", got)
		}
	})
	t.Run("bomba para no teto", func(t *testing.T) {
		for _, allowance := range []int{0, 1, 64, 1000, 4096} {
			got := expand("{{bomba}}", lookup, allowance)
			if len(got) > len("{{bomba}}")+allowance {
				t.Errorf("folga %d: saíram %d bytes", allowance, len(got))
			}
		}
	})
	t.Run("folga enorme não dá a volta", func(t *testing.T) {
		if got := expand("{{v}}", lookup, math.MaxInt); got != value {
			t.Errorf("saiu %q, quer %q", got, value)
		}
	})
}

func TestExpandWithRealGrowthLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("monta textos de dezenas de MiB")
	}
	t.Run("valor grande cabe até a folga", func(t *testing.T) {
		// Três vezes 6 MiB: duas cabem nos 16 MiB de folga, a terceira não.
		large := strings.Repeat("r", 6<<20)
		got := Expand("{{r}}{{r}}{{r}}", mapLookup(map[string]string{"r": large}))
		if want := 2*len(large) + len("{{r}}"); len(got) != want {
			t.Fatalf("saíram %d bytes, quer %d", len(got), want)
		}
		if !strings.HasSuffix(got, "r{{r}}") {
			t.Error("a terceira ocorrência devia ter ficado literal")
		}
	})
	t.Run("bomba de variáveis", func(t *testing.T) {
		// Triplicando a cada passada seriam 3¹⁹ marcadores — quase 6 GiB.
		input := "{{bomba}}"
		got := Expand(input, mapLookup(map[string]string{"bomba": "{{bomba}}{{bomba}}{{bomba}}"}))
		if limit := len(input) + growthAllowance; len(got) > limit {
			t.Fatalf("saíram %d bytes, e o teto é %d", len(got), limit)
		}
		if len(got) < growthAllowance/2 {
			t.Errorf("saíram só %d bytes: o teto cortou cedo demais", len(got))
		}
	})
}

func TestPlaceholderMatchesRegex(t *testing.T) {
	// Todo texto de até nove caracteres feito de "{", "}" e "a": cobre toda
	// combinação de chaves que cabe nesse tamanho.
	allTexts("{}a", 9, func(s string) {
		want := postmanRegex.FindAllStringIndex(s, -1)
		var got [][]int
		for i := 0; ; {
			start, end := nextPlaceholder(s, i)
			if start < 0 {
				break
			}
			got = append(got, []int{start, end})
			i = end
		}
		if !slices.EqualFunc(got, want, func(a, b []int) bool { return slices.Equal(a, b) }) {
			t.Fatalf("%q: a varredura achou %v e a expressão %v", s, got, want)
		}
	})
}

func TestExpandMatchesReferenceOnAllShortTexts(t *testing.T) {
	// As variáveis cobrem valor simples, valor vazio, citação, citação em dobro,
	// ciclo e nome que só existe com espaço.
	lookup := mapLookup(map[string]string{
		"a":   "x",
		"aa":  "{{a}}",
		"aaa": "{{aa}}{{a}} ",
		" a":  "{{ a}}",
		"a ":  "",
		"x":   "{{",
	})
	length := 7
	if testing.Short() {
		length = 6
	}
	allTexts("{}a ", length, func(s string) {
		want, ok := referenceExpand(s, lookup, 1<<20)
		if !ok {
			t.Fatalf("%q: a referência estourou, e não devia com estas variáveis", s)
		}
		if got := Expand(s, lookup); got != want {
			t.Fatalf("Expand(%q) = %q, e a referência dá %q", s, got, want)
		}
	})
}

// allTexts chama f com cada texto de 0 a maxLen caracteres do alfabeto.
func allTexts(alphabet string, maxLen int, f func(string)) {
	buf := make([]byte, 0, maxLen)
	var gen func()
	gen = func() {
		f(string(buf))
		if len(buf) == maxLen {
			return
		}
		for i := 0; i < len(alphabet); i++ {
			buf = append(buf, alphabet[i])
			gen()
			buf = buf[:len(buf)-1]
		}
	}
	gen()
}

func TestReferencesListsCitedNames(t *testing.T) {
	cases := []struct {
		name, input string
		want        []string
	}{
		{"nenhum", "sem marcador", []string{}},
		{"texto vazio", "", []string{}},
		{"um", "{{host}}/v1", []string{"host"}},
		{"na ordem em que aparecem", "{{b}} {{a}} {{c}}", []string{"b", "a", "c"}},
		{"sem repetição", "{{a}}{{b}}{{a}}{{b}}{{a}}", []string{"a", "b"}},
		{"aparados", "{{ host }} {{\thost}} {{host}}", []string{"host"}},
		{"nome vazio não é citação", "{{}} {{   }} {{a}}", []string{"a"}},
		{"aninhado só entra o miolo", "{{url_{{env}}}}", []string{"env"}},
		{"dinâmicas entram como qualquer nome", "{{$guid}}-{{id}}", []string{"$guid", "id"}},
		{"nome com espaço no meio", "{{nome do meio}}", []string{"nome do meio"}},
		{"chaves soltas não contam", "{{a} {b}} {{{c}}}", []string{"c"}},
		{"maiúsculas distinguem", "{{Host}} {{host}}", []string{"Host", "host"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := References(c.input)
			if got == nil {
				t.Fatal("a lista nunca devia ser nula: num JSON ela tem de virar []")
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("References(%q) = %q, quer %q", c.input, got, c.want)
			}
		})
	}
}

func TestReferencesManyDistinctNames(t *testing.T) {
	// Vinte mil nomes distintos: com busca linear na lista seriam duzentos
	// milhões de comparações, e o teste demoraria a ponto de se notar.
	var b strings.Builder
	const n = 20000
	for i := range n {
		b.WriteString("{{v")
		b.WriteString(strconv.Itoa(i))
		b.WriteString("}} {{v0}} ")
	}
	got := References(b.String())
	if len(got) != n {
		t.Fatalf("saíram %d nomes, quer %d", len(got), n)
	}
	if got[0] != "v0" || got[n-1] != "v"+strconv.Itoa(n-1) {
		t.Errorf("ordem errada: primeiro %q, último %q", got[0], got[n-1])
	}
}

func TestWithDynamicFallsBackLast(t *testing.T) {
	g := &Generator{Rand: rand.New(rand.NewPCG(7, 11))}
	user := mapLookup(map[string]string{
		"host":  "api.exemplo.test",
		"$guid": "do-usuario",
	})
	lookup := WithDynamic(user, g)

	t.Run("variável do usuário vence a dinâmica de mesmo nome", func(t *testing.T) {
		if got := Expand("{{$guid}}", lookup); got != "do-usuario" {
			t.Errorf("saiu %q, quer %q", got, "do-usuario")
		}
	})
	t.Run("dinâmica entra quando ninguém define o nome", func(t *testing.T) {
		got := Expand("{{host}}/{{$randomInt}}", lookup)
		if !regexp.MustCompile(`^api\.exemplo\.test/\d{1,4}$`).MatchString(got) {
			t.Errorf("saiu %q", got)
		}
	})
	t.Run("dinâmica desconhecida fica literal", func(t *testing.T) {
		for _, s := range []string{"{{$naoExiste}}", "{{$randomIp}}", "{{$}}", "{{$$guid}}", "{{$GUID}}"} {
			if got := Expand(s, lookup); got != s {
				t.Errorf("Expand(%q) = %q, quer literal", s, got)
			}
		}
	})
	t.Run("sem cifrão não é dinâmica", func(t *testing.T) {
		for _, s := range []string{"{{guid}}", "{{randomInt}}", "{{timestamp}}"} {
			if got := Expand(s, lookup); got != s {
				t.Errorf("Expand(%q) = %q, quer literal", s, got)
			}
		}
	})
	t.Run("nome aparado também acha a dinâmica", func(t *testing.T) {
		got := Expand("{{ $randomBoolean }}", lookup)
		if got != "true" && got != "false" {
			t.Errorf("saiu %q, quer true ou false", got)
		}
	})
	t.Run("cada ocorrência gera um valor novo", func(t *testing.T) {
		parts := strings.Split(Expand("{{$randomUUID}} {{$randomUUID}} {{$randomUUID}}", lookup), " ")
		if len(parts) != 3 || parts[0] == parts[1] || parts[1] == parts[2] || parts[0] == parts[2] {
			t.Errorf("os três deviam ser diferentes: %q", parts)
		}
	})
	t.Run("lookup nulo deixa só as dinâmicas", func(t *testing.T) {
		only := WithDynamic(nil, g)
		if got := Expand("{{host}}", only); got != "{{host}}" {
			t.Errorf("saiu %q, quer literal", got)
		}
		if got := Expand("{{$randomProtocol}}", only); got != "http" && got != "https" {
			t.Errorf("saiu %q, quer http ou https", got)
		}
	})
	t.Run("gerador nulo vale um sem ajuste", func(t *testing.T) {
		got := Expand("{{$randomInt}}", WithDynamic(user, nil))
		if _, err := strconv.Atoi(got); err != nil {
			t.Errorf("saiu %q, quer um número", got)
		}
	})
	t.Run("valor do usuário pode citar uma dinâmica", func(t *testing.T) {
		compound := WithDynamic(mapLookup(map[string]string{"id": "pedido-{{$randomInt}}"}), g)
		if got := Expand("{{id}}", compound); !regexp.MustCompile(`^pedido-\d{1,4}$`).MatchString(got) {
			t.Errorf("saiu %q", got)
		}
	})
}
