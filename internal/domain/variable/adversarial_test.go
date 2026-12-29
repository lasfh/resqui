package variable

import (
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"uuid"
)

// Entradas adversariais (aninhamento acima do limite, 1 MiB de chaves, bytes
// não UTF-8) e garantias de concorrência/determinismo do pacote.

// countingLookup embrulha um Lookup e conta as consultas, para os testes provarem
// que o trabalho ficou limitado e não só que o resultado saiu certo.
func countingLookup(lookup Lookup) (Lookup, *int) {
	n := new(int)
	return func(name string) (string, bool) {
		*n++
		return lookup(name)
	}, n
}

// onlyVs conhece todo nome feito só de "v" e devolve "v": em {{v{{v}}}} o miolo
// vira "v", o de fora passa a ser {{vv}}, que também vira "v", e assim por
// diante — um nível resolvido por passada.
func onlyVs(name string) (string, bool) {
	if name != "" && strings.Trim(name, "v") == "" {
		return "v", true
	}
	return "", false
}

// nested monta {{v{{v ... {{v}} ... }}}} com o número de níveis pedido.
func nested(levels int) string {
	s := "{{v}}"
	for range levels - 1 {
		s = "{{v" + s + "}}"
	}
	return s
}

func TestExpandResolvesNestedInsideOutUpToLimit(t *testing.T) {
	cases := []struct {
		levels  int
		want    string
		lookups int
	}{
		{1, "v", 1},
		{2, "v", 2},
		{MaxPasses, "v", MaxPasses},
		// Vinte níveis pedem vinte passadas: a vigésima não acontece, e sobra o
		// marcador de fora, já com o miolo resolvido.
		{MaxPasses + 1, "{{vv}}", MaxPasses},
		// Com cinco a mais, sobram cinco níveis, e o de dentro já é {{vv}}.
		{MaxPasses + 5, strings.Replace(nested(5), "{{v}}", "{{vv}}", 1), MaxPasses},
	}
	for _, c := range cases {
		t.Run(strconv.Itoa(c.levels)+" níveis", func(t *testing.T) {
			input := nested(c.levels)
			lookup, n := countingLookup(onlyVs)
			if got := Expand(input, lookup); got != c.want {
				t.Errorf("saiu %q, quer %q", got, c.want)
			}
			// Uma consulta por passada prova que só o marcador mais interno casa
			// a cada vez: o de fora nunca é perguntado antes de o miolo sumir.
			if *n != c.lookups {
				t.Errorf("%d consultas, quer %d", *n, c.lookups)
			}
			if ref, _ := referenceExpand(input, onlyVs, math.MaxInt); ref != c.want {
				t.Errorf("a referência dá %q, e o caso quer %q", ref, c.want)
			}
		})
	}
}

func TestExpandOneMiBBraces(t *testing.T) {
	const mib = 1 << 20
	n := mib / 4 // repetições de um trecho de quatro bytes
	vars := mapLookup(map[string]string{"a": "x", "x": "{{a}}"})
	cases := []struct {
		name, input, want string
	}{
		{"só chaves abrindo", strings.Repeat("{", mib), strings.Repeat("{", mib)},
		{"só chaves fechando", strings.Repeat("}", mib), strings.Repeat("}", mib)},
		{"pares vazios", strings.Repeat("{{}}", n), strings.Repeat("{{}}", n)},
		{"abre e nunca fecha", "{{" + strings.Repeat("a", mib), "{{" + strings.Repeat("a", mib)},
		{"fecha com uma chave só", strings.Repeat("{{a}", n), strings.Repeat("{{a}", n)},
		{"só o último fecha", strings.Repeat("{{a", n) + "}}", strings.Repeat("{{a", n-1) + "x"},
		{
			"um quarto de milhão de níveis", strings.Repeat("{{", n) + "a" + strings.Repeat("}}", n),
			// a vira x, e {{x}} vira {{a}}: o miolo alterna a cada passada, e
			// a cada duas um nível de fora é consumido. A décima nona passada,
			// ímpar, termina em x com dez níveis a menos.
			strings.Repeat("{{", n-10) + "x" + strings.Repeat("}}", n-10),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lookup, lookups := countingLookup(vars)
			got := Expand(c.input, lookup)
			if got != c.want {
				t.Errorf("saíram %d bytes diferentes do esperado (%d bytes); começo %.40q", len(got), len(c.want), got)
			}
			if limit := 2 * MaxPasses * (len(c.input) + growthAllowance) / 4; *lookups > limit {
				t.Errorf("%d consultas para %d bytes", *lookups, len(c.input))
			}
			// References atravessa o mesmo texto sem pânico e sem nome vazio.
			if slices.Contains(References(c.input), "") {
				t.Error("References devolveu um nome vazio")
			}
		})
	}
}

func TestExpandRandomLongTextMatchesReference(t *testing.T) {
	// Cento e vinte e oito KiB de chaves, letras e espaços sorteados, com variáveis que se citam
	// em roda, citam o nome com espaço e montam marcador com o valor: nenhuma
	// cresce, e o resultado tem de ser o do Postman byte a byte.
	r := rand.New(rand.NewPCG(2026, 12))
	const alphabet = "{{{}}}a "
	// A referência, com o pacote regexp, leva segundos com -race num mega; o
	// mega inteiro fica para TestExpandOneMiBBraces, que já sabe o
	// resultado esperado de cada caso.
	b := make([]byte, 128<<10)
	for i := range b {
		b[i] = alphabet[r.IntN(len(alphabet))]
	}
	input := string(b)
	vars := mapLookup(map[string]string{"a": "{{b}}", "b": "{{a}}", " a": "", "a ": "{{", "aa": "}}"})
	lookup, lookups := countingLookup(vars)
	got := Expand(input, lookup)
	ref, ok := referenceExpand(input, vars, math.MaxInt)
	if !ok || got != ref {
		t.Fatalf("Expand e a referência discordam (%d e %d bytes)", len(got), len(ref))
	}
	if limit := 2 * MaxPasses * len(input) / 4; *lookups > limit {
		t.Errorf("%d consultas para %d bytes (teto %d)", *lookups, len(input), limit)
	}
}

func TestExpandBombOverOneMiBStopsAtLimit(t *testing.T) {
	// Duzentos mil marcadores de uma variável que se cita em dobro: sem teto,
	// 2¹⁹ vezes o texto.
	input := strings.Repeat("{{a}}", (1<<20)/5)
	const allowance = 1 << 20
	lookup, lookups := countingLookup(mapLookup(map[string]string{"a": "{{a}}{{a}}"}))
	got := expand(input, lookup, allowance)
	if len(got) > len(input)+allowance {
		t.Fatalf("saíram %d bytes; o teto é %d", len(got), len(input)+allowance)
	}
	if strings.ReplaceAll(got, "{{a}}", "") != "" {
		t.Error("o resultado devia ser só marcadores {{a}} inteiros")
	}
	if limit := 2 * MaxPasses * (len(input) + allowance) / 4; *lookups > limit {
		t.Errorf("%d consultas (teto %d)", *lookups, limit)
	}
}

func TestExpandPreservesNonUTF8Bytes(t *testing.T) {
	lookup := mapLookup(map[string]string{
		"a":    "\xc3",       // meia sequência de dois bytes
		"\xff": "byte solto", // nome que não é UTF-8
		"b":    "\xfe{{c}}",  // valor inválido que cita outra variável
		"c":    "\x80",
	})
	cases := []struct{ input, want string }{
		{"\xff{{a}}\xfe", "\xff\xc3\xfe"},
		// O marcador corta uma sequência de dois bytes ao meio e o valor
		// completa outra: os bytes passam como estão, sem U+FFFD no lugar.
		{"\xc3{{a}}\xa7", "\xc3\xc3\xa7"},
		{"{{\xff}}", "byte solto"},
		{"{{ \xff }}", "byte solto"},
		{"{{\t\xff\n}}", "byte solto"},
		{"<{{b}}>", "<\xfe\x80>"},
		{"{{\xff", "{{\xff"},
		{"\xe2\x82{{a}}", "\xe2\x82\xc3"},
	}
	for _, c := range cases {
		if got := Expand(c.input, lookup); got != c.want {
			t.Errorf("Expand(%q) = %q, quer %q", c.input, got, c.want)
		}
		if ref, _ := referenceExpand(c.input, lookup, math.MaxInt); ref != c.want {
			t.Errorf("a referência dá %q para %q, e o caso quer %q", ref, c.input, c.want)
		}
	}
	if got, want := References("{{\xff}} {{ \xfe }} {{\xff}}"), []string{"\xff", "\xfe"}; !slices.Equal(got, want) {
		t.Errorf("References = %q, quer %q", got, want)
	}
}

func TestWithDynamicEmptyUserValueWins(t *testing.T) {
	// Valor vazio é valor: a variável do usuário existe, e a dinâmica de mesmo
	// nome não é sorteada.
	lookup := WithDynamic(mapLookup(map[string]string{"$randomInt": ""}), &Generator{})
	if got := Expand("[{{$randomInt}}]", lookup); got != "[]" {
		t.Errorf("saiu %q, quer %q", got, "[]")
	}
	// Com o nome aparado a regra é a mesma.
	if got := Expand("[{{ $randomInt }}]", lookup); got != "[]" {
		t.Errorf("aparado: saiu %q, quer %q", got, "[]")
	}
}

func TestEachGuidIsNewUUID(t *testing.T) {
	// Mil ocorrências do mesmo marcador, com o gerador sem ajuste que o envio
	// usa: mil UUIDs v4 distintos.
	const n = 1000
	got := Expand(strings.TrimSuffix(strings.Repeat("{{$guid}} ", n), " "), WithDynamic(nil, &Generator{}))
	parts := strings.Split(got, " ")
	if len(parts) != n {
		t.Fatalf("saíram %d partes, quer %d", len(parts), n)
	}
	for _, p := range parts {
		if u, err := uuid.Parse(p); err != nil || u.String() != p || !uuidV4.MatchString(p) {
			t.Fatalf("%q não é um UUID v4 canônico (%v)", p, err)
		}
	}
	if d := distinctCount(parts); d != n {
		t.Errorf("só %d UUIDs distintos em %d", d, n)
	}
}

func TestWithDynamicConcurrentUse(t *testing.T) {
	// O Lookup que o envio monta uma vez e usa em vários campos ao mesmo tempo:
	// sem Rand próprio, nada nele é escrito durante a geração. É com -race que
	// este teste prova alguma coisa.
	lookups := map[string]Lookup{
		"gerador sem ajuste": WithDynamic(mapLookup(map[string]string{"id": "{{$guid}}"}), &Generator{}),
		"gerador nulo":       WithDynamic(mapLookup(map[string]string{"id": "{{$guid}}"}), nil),
	}
	var text strings.Builder
	text.WriteString("{{id}}")
	for _, name := range DynamicNames() {
		text.WriteString("{{" + name + "}}")
	}
	for name, lookup := range lookups {
		t.Run(name, func(t *testing.T) {
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					for range 10 {
						if got := Expand(text.String(), lookup); strings.Contains(got, "{{") {
							t.Errorf("sobrou marcador: %.120q", got)
							return
						}
					}
				})
			}
			wg.Wait()
		})
	}
}

func TestGeneratorDedicatedRandPerGoroutine(t *testing.T) {
	// Um *rand.Rand não aguenta duas goroutines; o uso certo de um Rand fixado
	// em paralelo é um Generator por goroutine, e cada um repete a sua
	// sequência como se estivesse sozinho.
	sequence := func(seed uint64) []string {
		g := fixedGenerator(seed)
		out := make([]string, 0, len(DynamicNames()))
		for _, name := range DynamicNames() {
			v, _ := g.Generate(name)
			out = append(out, v)
		}
		return out
	}
	want := make([][]string, 8)
	for i := range want {
		want[i] = sequence(uint64(i))
	}
	got := make([][]string, len(want))
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() { got[i] = sequence(uint64(i)) })
	}
	wg.Wait()
	for i := range got {
		if !slices.Equal(got[i], want[i]) {
			t.Errorf("a goroutine %d não repetiu a sequência da sua semente", i)
		}
	}
}

func TestStringifyTableA83(t *testing.T) {
	// null vira "null" aqui; deixar o marcador literal (quando aplicável) cabe
	// a quem monta o Lookup.
	cases := []struct {
		name  string
		value any
		want  string
	}{
		{"5", float64(5), "5"},
		{"1.5", 1.5, "1.5"},
		{"1e21", 1e21, "1e+21"},
		{"-0", math.Copysign(0, -1), "0"},
		{"true", true, "true"},
		{"false", false, "false"},
		{"null", nil, "null"},
		{"objeto", map[string]any{"a": float64(1)}, "[object Object]"},
		{"lista", []any{float64(1), float64(2)}, "1,2"},
		// [1, [2, [3, null]], {}].toString() no JavaScript.
		{"lista aninhada", []any{float64(1), []any{float64(2), []any{float64(3), nil}}, map[string]any{}}, "1,2,3,,[object Object]"},
	}
	for _, c := range cases {
		if got := Stringify(c.value); got != c.want {
			t.Errorf("%s: Stringify = %q, quer %q", c.name, got, c.want)
		}
	}
}
