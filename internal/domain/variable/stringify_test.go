package variable

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestStringifyFollowsPostmanTable(t *testing.T) {
	// O que {{x}} vira no Postman para cada tipo de valor: a conversão é a de
	// postman-collection (Variable.toString, em lib/collection/variable.js, e
	// Substitutor.replacer, em lib/superstring/index.js), que chama o
	// toString() do próprio valor. Os casos de lista seguem o
	// Array.prototype.join do JavaScript.
	cases := []struct {
		name  string
		value any
		want  string
	}{
		{"string entra como está", "texto", "texto"},
		{"string vazia", "", ""},
		{"string que parece JSON não é interpretada", `{"a":1}`, `{"a":1}`},
		{"string com marcador fica para o Expand", "{{host}}", "{{host}}"},
		{"inteiro", float64(5), "5"},
		{"decimal", 1.5, "1.5"},
		{"falso", false, "false"},
		{"verdadeiro", true, "true"},
		{"nulo vira o texto null", nil, "null"},
		{"objeto", map[string]any{"a": float64(1)}, "[object Object]"},
		{"objeto vazio", map[string]any{}, "[object Object]"},
		{"lista de números", []any{float64(1), float64(2)}, "1,2"},
		{"lista vazia", []any{}, ""},
		{"lista de um", []any{"só"}, "só"},
		{"lista mista", []any{"a", float64(1.5), true, false}, "a,1.5,true,false"},
		{"nulo dentro de lista vira vazio", []any{float64(1), nil, float64(2)}, "1,,2"},
		{"lista só de nulos", []any{nil, nil, nil}, ",,"},
		{"lista dentro de lista entra achatada", []any{float64(1), []any{float64(2), float64(3)}, float64(4)}, "1,2,3,4"},
		{"lista vazia dentro de lista", []any{"a", []any{}, "b"}, "a,,b"},
		{"objeto dentro de lista", []any{map[string]any{"a": true}, "x"}, "[object Object],x"},
		{"texto com vírgula dentro de lista não ganha aspas", []any{"a,b", "c"}, "a,b,c"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Stringify(c.value); got != c.want {
				t.Errorf("Stringify(%#v) = %q, quer %q", c.value, got, c.want)
			}
		})
	}
}

func TestStringifyFormatsNumbersLikeJS(t *testing.T) {
	// Os valores esperados são os de Number.prototype.toString (ECMA-262,
	// Number::toString): por extenso de 1e-6 até abaixo de 1e21, notação
	// científica fora disso, sempre com o menor número de dígitos.
	// Em variáveis, para a soma ser feita em float64 na execução: entre
	// constantes o Go soma com precisão exata, e 0.1 + 0.2 daria 0.3.
	oneTenth, twoTenths := 0.1, 0.2
	cases := []struct {
		value float64
		want  string
	}{
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{1, "1"},
		{-1, "-1"},
		{1.0, "1"},
		{1.5, "1.5"},
		{-27.3644, "-27.3644"},
		{0.1, "0.1"},
		{oneTenth + twoTenths, "0.30000000000000004"},
		{100, "100"},
		{1e6, "1000000"},
		{123456789, "123456789"},
		{9007199254740992, "9007199254740992"}, // 2⁵³
		{1e20, "100000000000000000000"},
		{123456789012345680000, "123456789012345680000"},
		{1e21, "1e+21"},
		{1.5e21, "1.5e+21"},
		{-1e21, "-1e+21"},
		{1.2345e25, "1.2345e+25"},
		{1e100, "1e+100"},
		{1.7976931348623157e308, "1.7976931348623157e+308"},
		{0.000001, "0.000001"},
		{0.00000123, "0.00000123"},
		{0.0000001, "1e-7"},
		{0.00000015, "1.5e-7"},
		{-0.0000001, "-1e-7"},
		{1e-10, "1e-10"},
		{1.5e-10, "1.5e-10"},
		{1e-100, "1e-100"},
		{5e-324, "5e-324"},
		{math.NaN(), "NaN"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
	}
	for _, c := range cases {
		if got := Stringify(c.value); got != c.want {
			t.Errorf("Stringify(%v) = %q, quer %q", c.value, got, c.want)
		}
	}
}

func TestStringifyDecodedJSON(t *testing.T) {
	// O caminho real: uma linha de arquivo de dados, decodificada por
	// encoding/json, vira o texto de cada marcador.
	const line = `{
		"texto": "abc", "inteiro": 42, "um_ponto_zero": 1.0, "decimal": 0.5,
		"grande": 12345678901234567890123, "expoente": 1e3, "negativo": -7,
		"sim": true, "nulo": null, "lista": [1, "dois", null, [3, 4]],
		"objeto": {"a": 1}
	}`
	want := map[string]string{
		"texto":         "abc",
		"inteiro":       "42",
		"um_ponto_zero": "1",
		"decimal":       "0.5",
		"grande":        "1.2345678901234568e+22",
		"expoente":      "1000",
		"negativo":      "-7",
		"sim":           "true",
		"nulo":          "null",
		"lista":         "1,dois,,3,4",
		"objeto":        "[object Object]",
	}

	var asFloat map[string]any
	if err := json.Unmarshal([]byte(line), &asFloat); err != nil {
		t.Fatal(err)
	}
	// Com UseNumber o número chega como texto, e o resultado tem de ser o mesmo.
	var asNumber map[string]any
	dec := json.NewDecoder(strings.NewReader(line))
	dec.UseNumber()
	if err := dec.Decode(&asNumber); err != nil {
		t.Fatal(err)
	}

	for key, text := range want {
		if got := Stringify(asFloat[key]); got != text {
			t.Errorf("%s: Stringify(%#v) = %q, quer %q", key, asFloat[key], got, text)
		}
		if got := Stringify(asNumber[key]); got != text {
			t.Errorf("%s com UseNumber: Stringify(%#v) = %q, quer %q", key, asNumber[key], got, text)
		}
	}
}

func TestStringifyAcceptsGoTypes(t *testing.T) {
	cases := []struct {
		value any
		want  string
	}{
		{int(-3), "-3"},
		{int8(-8), "-8"},
		{int16(16), "16"},
		{int32(32), "32"},
		{int64(math.MinInt64), "-9223372036854775808"},
		{uint(3), "3"},
		{uint8(8), "8"},
		{uint16(16), "16"},
		{uint32(32), "32"},
		{uint64(math.MaxUint64), "18446744073709551615"},
		{float32(1.5), "1.5"},
		{float32(0.1), "0.1"},
		{float32(1e-7), "1e-7"},
		{json.Number("1.0"), "1"},
		{json.Number("não é número"), "não é número"},
		{[]any{int(1), int64(2), uint8(3)}, "1,2,3"},
		// Fora do que o JSON entrega, vale o formato do pacote fmt.
		{[]string{"a", "b"}, "[a b]"},
		{struct{ A int }{1}, "{1}"},
	}
	for _, c := range cases {
		if got := Stringify(c.value); got != c.want {
			t.Errorf("Stringify(%#v) = %q, quer %q", c.value, got, c.want)
		}
	}
}

func TestStringifyHandlesSelfReferentialSlice(t *testing.T) {
	// Um valor que o JSON não produz, mas que código Go monta: sem o limite de
	// profundidade a recursão só pararia com o processo morto.
	cycle := []any{"a", nil}
	cycle[1] = cycle
	got := Stringify(cycle)
	if !strings.HasPrefix(got, "a,a,a,") {
		t.Errorf("começo inesperado: %q", got[:min(len(got), 20)])
	}
	if len(got) > 4*maxDepth {
		t.Errorf("saíram %d bytes: o limite de profundidade não cortou", len(got))
	}
}

func TestStringifyTruncatesExponentialSlice(t *testing.T) {
	if testing.Short() {
		t.Skip("monta um texto de 16 MiB")
	}
	// A mesma lista duas vezes dentro de outra, quarenta vezes: 2⁴⁰ itens que
	// ocupam, em Go, quarenta listas de dois ponteiros. Um script monta isso em
	// três linhas.
	var v any = []any{"item"}
	for range 40 {
		v = []any{v, v}
	}
	got := Stringify(v)
	if len(got) > maxTextLen+len("item,") {
		t.Fatalf("saíram %d bytes; o limite é %d", len(got), maxTextLen)
	}
	if len(got) < maxTextLen {
		t.Errorf("saíram só %d bytes: o corte veio antes do limite", len(got))
	}
	if !strings.HasPrefix(got, "item,item,item,") {
		t.Errorf("começo inesperado: %q", got[:20])
	}

	// O mesmo com listas vazias, em que só as vírgulas ocupam espaço: tem de
	// parar do mesmo jeito, e não percorrer o trilhão de listas.
	v = []any{}
	for range 40 {
		v = []any{v, v}
	}
	if got := Stringify(v); len(got) > maxTextLen+1 || strings.Trim(got, ",") != "" {
		t.Errorf("listas vazias: saíram %d bytes", len(got))
	}
}

func TestStringifyConvertsMaxJSONDepth(t *testing.T) {
	// O decodificador de encoding/json aceita até dez mil níveis; todos eles
	// têm de sobreviver à conversão.
	const levels = 10000
	var v any = "fundo"
	for range levels {
		v = []any{v}
	}
	if got := Stringify(v); got != "fundo" {
		t.Errorf("saiu %q, quer %q", got, "fundo")
	}
}
