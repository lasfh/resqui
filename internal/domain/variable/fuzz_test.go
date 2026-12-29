package variable

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// FuzzExpand entrega ao algoritmo um texto qualquer e três variáveis — a, b e
// c — cujos valores também são quaisquer: podem citar umas às outras, a si
// mesmas, em dobro, com chaves soltas, com bytes inválidos. O que tem de valer
// sempre:
//
//   - nunca dá pânico e sempre termina (o próprio fuzzer acusa os dois);
//   - a saída é limitada: no máximo a entrada mais a folga, por mais que as
//     variáveis se multipliquem, e com um número limitado de consultas;
//   - sem variável conhecida, o texto volta byte a byte como entrou;
//   - a varredura escrita à mão acha os mesmos marcadores que a expressão do
//     Postman;
//   - enquanto o texto não explode, o resultado é idêntico ao do algoritmo do
//     Postman escrito com a expressão regular e o laço de lá.
func FuzzExpand(f *testing.F) {
	seeds := [][4]string{
		// As regras do algoritmo, uma por semente.
		{"{{base}}/users", "https://{{b}}/v1", "api.exemplo.test", ""},
		{"{{url_{{a}}}}/x", "prod", "", ""},
		{"{{nao_existe}}/x", "", "", ""},
		{"{{a}}", "{{b}}", "{{c}}", "fim"},
		{"{{ a }}", "valor", "", ""},
		{"{{}}", "", "", ""},
		{"[{{a}}]", "", "", ""},
		{"{ {{a}} }", "api", "", ""},
		{"{{{a}}}", "api", "", ""},
		{"{{$randomInt}}-{{$randomInt}}", "", "", ""},
		// Ciclos e bombas.
		{"{{a}}", "{{a}}", "", ""},
		{"{{a}}", "{{b}}", "{{a}}", ""},
		{"{{a}}", "x{{a}}", "", ""},
		{"{{a}}", "{{a}}{{a}}", "", ""},
		{"{{a}}", "{{b}}{{b}}{{b}}", "{{c}}{{c}}{{c}}", "{{a}}{{a}}{{a}}"},
		{"{{a}}{{b}}{{c}}", strings.Repeat("{{b}}", 40), strings.Repeat("{{c}}", 40), strings.Repeat("{{a}}", 40)},
		// Valores que montam marcador, chaves soltas, bytes estranhos.
		{"{{a}}b{{c}}", "{{", "achou", "}}"},
		{"{{{{{{", "}", "{", ""},
		{"}}}}{{{{", "", "", ""},
		{"{{a}", "x", "", ""},
		{"{{\xff}}{{a\x00}}{{ a\n}}", "\xff{{b}}", "\x00", "{{\xff}}"},
		{`{"a":{"b":"{{a}}"}}`, `{"c":{{c}}}`, "", "1"},
		{"{{ a}}{{a }}{{\ta\t}}", " ", "{{ c }}", "{{ b }}"},
		{"", "", "", ""},
	}
	for _, s := range seeds {
		f.Add(s[0], s[1], s[2], s[3])
	}

	f.Fuzz(func(t *testing.T, s, a, b, c string) {
		vars := map[string]string{"a": a, "b": b, "c": c}
		lookups := 0
		lookup := func(name string) (string, bool) {
			lookups++
			v, ok := vars[name]
			return v, ok
		}

		// Saída limitada, com uma folga pequena para o teto ser de fato
		// alcançado pelas entradas que explodem.
		const allowance = 4096
		got := expand(s, lookup, allowance)
		if len(got) > len(s)+allowance {
			t.Fatalf("saíram %d bytes de uma entrada de %d com folga de %d", len(got), len(s), allowance)
		}
		// Trabalho limitado: um marcador tem ao menos quatro bytes, cada um
		// custa no máximo duas consultas, e são no máximo MaxPasses passadas
		// sobre um texto que nunca passa do teto.
		if limit := 2 * MaxPasses * (len(s) + allowance) / 4; lookups > limit {
			t.Fatalf("%d consultas para uma entrada de %d bytes (teto %d)", lookups, len(s), limit)
		}

		// Sem variável nenhuma, nada muda.
		none := func(string) (string, bool) { return "", false }
		if got := Expand(s, none); got != s {
			t.Fatalf("sem variáveis o texto mudou: %q virou %q", s, got)
		}
		if got := Expand(s, nil); got != s {
			t.Fatalf("com lookup nulo o texto mudou: %q virou %q", s, got)
		}

		// A varredura e a expressão acham os mesmos marcadores.
		var names []string
		for _, m := range postmanRegex.FindAllStringSubmatch(s, -1) {
			if name := strings.TrimSpace(m[1]); name != "" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
		if refs := References(s); !slices.Equal(refs, names) {
			t.Fatalf("References(%q) = %q, e a expressão acha %q", s, refs, names)
		}

		// Enquanto o texto cabe em 64 KiB a cada passada, o teto de 16 MiB não
		// entra em jogo, e o resultado tem de ser o do Postman.
		if want, ok := referenceExpand(s, mapLookup(vars), 64<<10); ok {
			if got := Expand(s, mapLookup(vars)); got != want {
				t.Fatalf("Expand(%q) = %q, e a referência dá %q (a=%q b=%q c=%q)", s, got, want, a, b, c)
			}
			if got := expand(s, mapLookup(vars), math.MaxInt); got != want {
				t.Fatalf("sem teto: %q, e a referência dá %q", got, want)
			}
		}
	})
}

// FuzzStringify confere que nenhum valor que o JSON produz derruba a conversão
// e que o texto de um número volta a ser o mesmo número.
func FuzzStringify(f *testing.F) {
	for _, n := range []float64{0, 1, -1, 1.5, 1e21, 1e-7, 0.1, 123456789012345680000, 5e-324, math.MaxFloat64} {
		f.Add(n, "texto", true)
	}
	f.Fuzz(func(t *testing.T, n float64, s string, b bool) {
		if got := Stringify(s); got != s {
			t.Fatalf("Stringify(%q) = %q", s, got)
		}
		list := []any{n, s, b, nil, []any{n, map[string]any{s: n}}}
		got := Stringify(list)
		if strings.Count(got, ",") < 5 {
			t.Fatalf("Stringify(%v) = %q: faltam separadores", list, got)
		}
		text := Stringify(n)
		if text == "" || strings.ContainsAny(text, " \t\n") {
			t.Fatalf("Stringify(%v) = %q", n, text)
		}
		// O texto de um número finito tem de ser lido de volta como o mesmo
		// número: é o menor texto que o identifica, não uma aproximação.
		if !math.IsNaN(n) && !math.IsInf(n, 0) {
			if parsed, err := strconv.ParseFloat(text, 64); err != nil || parsed != n {
				t.Fatalf("Stringify(%v) = %q, que se lê como %v (%v)", n, text, parsed, err)
			}
		}
	})
}
