package variable_test

import (
	"fmt"
	"time"

	"github.com/lasfh/resqui/internal/domain/variable"
)

// Quem chama decide a precedência dos escopos ao montar o Lookup; aqui o
// ambiente vence a coleção.
func ExampleExpand() {
	collection := map[string]string{"base": "https://{{host}}/v1", "host": "localhost:8080"}
	environment := map[string]string{"host": "api.exemplo.test"}

	lookup := func(name string) (string, bool) {
		if v, ok := environment[name]; ok {
			return v, true
		}
		v, ok := collection[name]
		return v, ok
	}

	fmt.Println(variable.Expand("{{base}}/pedidos/{{id}}", lookup))
	// Output: https://api.exemplo.test/v1/pedidos/{{id}}
}

// As dinâmicas entram por último: só valem para o nome que nenhum escopo define.
func ExampleWithDynamic() {
	clock := func() time.Time { return time.Date(2026, 12, 11, 16, 18, 11, 521e6, time.UTC) }
	user := func(name string) (string, bool) {
		if name == "$randomInt" {
			return "sempre 7", true
		}
		return "", false
	}

	lookup := variable.WithDynamic(user, &variable.Generator{Now: clock})
	fmt.Println(variable.Expand("{{$isoTimestamp}} | {{$randomInt}} | {{$naoExiste}}", lookup))
	// Output: 2026-12-11T16:18:11.521Z | sempre 7 | {{$naoExiste}}
}

func ExampleReferences() {
	fmt.Println(variable.References("{{base}}/pedidos/{{ id }}?de={{$isoTimestamp}}&ate={{base}}"))
	// Output: [base id $isoTimestamp]
}

func ExampleStringify() {
	fmt.Println(variable.Stringify(1.0))
	fmt.Println(variable.Stringify([]any{1.5, "dois", nil, true}))
	fmt.Println(variable.Stringify(map[string]any{"a": 1.0}))
	fmt.Println(variable.Stringify(nil))
	// Output:
	// 1
	// 1.5,dois,,true
	// [object Object]
	// null
}
