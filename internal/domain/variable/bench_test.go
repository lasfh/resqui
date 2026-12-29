package variable

import (
	"math"
	"strings"
	"testing"
)

// benchBody é um corpo JSON de uns 6 KiB com cem marcadores, o retrato de
// uma requisição grande com variáveis espalhadas.
var benchBody = strings.Repeat(`{"id":"{{id}}","nome":"um texto qualquer sem variável","url":"{{base}}/itens"},`, 100)

var benchVars = mapLookup(map[string]string{
	"id":   "42",
	"host": "api.exemplo.test",
	"base": "https://{{host}}/v1",
})

func BenchmarkExpand(b *testing.B) {
	cases := []struct{ name, text string }{
		{"sem marcador", "https://api.exemplo.test/v1/usuarios?pagina=2&tamanho=50"},
		{"um marcador", "https://{{host}}/v1/usuarios"},
		{"valor que cita outro", "{{base}}/usuarios/{{id}}"},
		{"nome aninhado", "{{ba{{sufixo}}}}"},
		{"sem valor", "{{nao_existe}}/usuarios"},
		{"corpo com cem marcadores", benchBody},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			b.SetBytes(int64(len(c.text)))
			b.ReportAllocs()
			for b.Loop() {
				Expand(c.text, benchVars)
			}
		})
	}
}

// BenchmarkExpandReference mede o mesmo corpo com a expressão regular e o
// laço do Postman. Existe para manter honesto o comentário de nextPlaceholder,
// que justifica a varredura escrita à mão pela velocidade.
func BenchmarkExpandReference(b *testing.B) {
	b.SetBytes(int64(len(benchBody)))
	b.ReportAllocs()
	for b.Loop() {
		referenceExpand(benchBody, benchVars, math.MaxInt)
	}
}

func BenchmarkReferences(b *testing.B) {
	b.SetBytes(int64(len(benchBody)))
	b.ReportAllocs()
	for b.Loop() {
		References(benchBody)
	}
}

func BenchmarkGenerate(b *testing.B) {
	g := fixedGenerator(1)
	for _, name := range []string{"$guid", "$timestamp", "$randomInt", "$randomFullName", "$randomBankAccountIban", "$randomLoremParagraphs"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				g.Generate(name)
			}
		})
	}
	b.Run("as 118", func(b *testing.B) {
		names := DynamicNames()
		b.ReportAllocs()
		for b.Loop() {
			for _, name := range names {
				g.Generate(name)
			}
		}
	})
}

func BenchmarkExpandWithDynamic(b *testing.B) {
	lookup := WithDynamic(benchVars, fixedGenerator(1))
	const text = `{"id":"{{$guid}}","criado":"{{$isoTimestamp}}","nome":"{{$randomFullName}}","idade":{{$randomInt}}}`
	b.ReportAllocs()
	for b.Loop() {
		Expand(text, lookup)
	}
}

func BenchmarkStringify(b *testing.B) {
	list := []any{float64(1), "dois", true, nil, []any{1.5, map[string]any{}}}
	b.ReportAllocs()
	for b.Loop() {
		Stringify(1234.5)
		Stringify(list)
	}
}
