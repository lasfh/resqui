package auth

import (
	"fmt"
	"io"
	"log/slog"
)

// Secret guarda um valor que não pode aparecer em log, erro ou dump. O tipo
// existe para que o vazamento exija um gesto explícito (Reveal): qualquer
// caminho de formatação — %v, %s, %q, %+v, %#v, %x, slog, JSON — devolve a
// máscara. Mora neste pacote, e não no modelo, porque o modelo é persistido em
// JSON, e ali o valor precisa sair inteiro.
//
// O texto fica atrás de um PONTEIRO de propósito. O fmt não chama Format nem
// String em valores que alcança por campo não exportado: ele imprime o
// conteúdo por reflexão. Com o texto guardado direto no struct, um %v num tipo
// que tivesse o segredo num campo minúsculo mostraria o valor. Por reflexão,
// de um ponteiro o fmt só imprime o endereço.
type Secret struct{ v *string }

// NewSecret embrulha um valor sensível.
func NewSecret(v string) Secret { return Secret{v: &v} }

// Reveal devolve o valor. É o único caminho até ele; quem chama assume o
// cuidado de não o repassar a log nem a mensagem de erro.
func (s Secret) Reveal() string {
	if s.v == nil {
		return ""
	}
	return *s.v
}

// IsZero diz se não há valor, sem revelá-lo.
func (s Secret) IsZero() bool { return s.v == nil || *s.v == "" }

// mask é o que aparece no lugar de um segredo. Não depende do tamanho do
// valor, para não entregar nem isso.
const mask = "•••"

// Format cobre todos os verbos do fmt de uma vez. Só String não bastaria: %#v
// e %x passam por fora dele.
func (s Secret) Format(f fmt.State, _ rune) { io.WriteString(f, mask) }

// String devolve a máscara, para quem converte sem passar pelo fmt.
func (s Secret) String() string { return mask }

// GoString devolve a máscara no lugar da sintaxe Go do valor.
func (s Secret) GoString() string { return mask }

// LogValue faz o slog gravar a máscara, inclusive dentro de structs e grupos.
func (s Secret) LogValue() slog.Value { return slog.StringValue(mask) }

// MarshalJSON impede que um json.Marshal de depuração leve o valor. Quem
// precisa persistir um segredo o faz por um tipo próprio, de propósito.
func (s Secret) MarshalJSON() ([]byte, error) { return []byte(`"` + mask + `"`), nil }

// MarshalText cobre os codificadores que não são o de JSON.
func (s Secret) MarshalText() ([]byte, error) { return []byte(mask), nil }
