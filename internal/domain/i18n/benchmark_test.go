package i18n

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Os caminhos quentes do pacote: o Match roda em todo pedido da API, e o
// Localize e o T em toda resposta de erro e em todo aviso. Os números servem
// de referência para quem mexer no pacote: go test -bench . ./internal/domain/i18n

func BenchmarkMatch(b *testing.B) {
	cases := map[string]string{
		"navegador": "pt-BR,pt;q=0.9,en-US;q=0.8,en;q=0.7,es;q=0.6",
		"hostil":    strings.Repeat("fr;q=0.9,", 100_000) + "es",
		"gigante":   strings.Repeat("a", 1<<20),
	}
	for name, h := range cases {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Match(h)
			}
		})
	}
}

func BenchmarkLocalize(b *testing.B) {
	registerTestTranslations()
	short := Errorf("teste i18n: abrir %q: %w", "a.txt", errors.New("permission denied"))
	deep := New("teste i18n: interrompido")
	for i := range 32 {
		deep = Errorf("teste i18n: abrir %q: %w", fmt.Sprint(i), deep)
	}
	external := error(short)
	for i := range 32 {
		external = fmt.Errorf("elo %d: %w", i, external)
	}
	cases := map[string]error{"curta": short, "funda": deep, "de fora": external}
	for name, err := range cases {
		b.Run(name+"/pt-BR", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Localize(err, PtBR)
			}
		})
		b.Run(name+"/en", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Localize(err, En)
			}
		})
	}
}

func BenchmarkTc(b *testing.B) {
	registerTestTranslations()
	ctx := WithLocale(context.Background(), Es)
	b.ReportAllocs()
	for b.Loop() {
		Tc(ctx, "teste i18n: %d resultados", 3)
	}
}
