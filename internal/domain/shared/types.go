// Package shared define objetos de valor transversais do domínio, sentinelas
// de erro, regras de mesclagem de variáveis, avisos e utilitários compartilhados
// entre os pacotes de domínio.
package shared

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

// Timestamp é um instante que aceita entradas vazias ao ser desserializado.
//
// Quem define createdAt e updatedAt é sempre o servidor, mas o cliente devolve
// o objeto inteiro ao salvar ou executar — inclusive o de uma requisição que
// ainda é rascunho e por isso tem esses campos em branco. Recusar o corpo por
// causa deles transformaria um detalhe interno em erro para o usuário.
type Timestamp struct {
	time.Time
}

// NewTimestamp embrulha um instante.
func NewTimestamp(t time.Time) Timestamp { return Timestamp{Time: t} }

// MarshalJSON escreve o instante em RFC 3339, ou "" quando ele não foi
// definido.
func (t Timestamp) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte(`""`), nil
	}
	return json.Marshal(t.Time)
}

// UnmarshalJSON lê o instante em RFC 3339; o texto vazio e o null valem o
// instante não definido, sem erro.
func (t *Timestamp) UnmarshalJSON(b []byte) error {
	raw := strings.Trim(string(b), `"`)
	if raw == "" || raw == "null" {
		t.Time = time.Time{}
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return err
	}
	t.Time = parsed
	return nil
}

// KeyValue representa um par usado em headers, query params e form fields.
// Enabled permite desligar uma linha sem apagá-la, como em clientes HTTP usuais.
type KeyValue struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	// Secret marca o valor que a interface não escreve por extenso — uma senha,
	// um token. Só tem efeito em listas de variáveis. Não cifra nada: o banco
	// continua em texto claro, e isto só evita que o valor apareça numa tela
	// compartilhada ou num print.
	Secret bool `json:"secret,omitempty"`
}

// NonNil troca a lista nula por uma vazia para serializar como [] em vez de null.
func NonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// JSONOr devolve o JSON de v, ou fb caso a serialização falhe.
func JSONOr(v any, fb string) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fb
	}
	return string(b)
}

// NewID gera um identificador aleatório de 128 bits em hexadecimal.
func NewID() string {
	b := make([]byte, 16)
	// O Read do crypto/rand não devolve erro: se a entropia do SO estiver
	// quebrada, ele aborta o processo.
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Shorten trunca s em até 64 runas com reticências ao final para manter
// mensagens de erro concisas ao citar entradas não confiáveis.
func Shorten(s string) string {
	const limit = 64
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + "…"
}
