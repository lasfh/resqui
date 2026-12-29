package oauth2

import (
	"context"
	"strings"
	"testing"
)

// A coleção marcada no contexto é a que se lê de volta — inclusive a vazia,
// que é a requisição avulsa —, a marca de dentro vale sobre a de fora, e o
// contexto que ninguém marcou vale como o da avulsa.
func TestTokenCollectionInContext(t *testing.T) {
	if got := TokenCollectionFromContext(t.Context()); got != "" {
		t.Errorf("contexto sem marca = %q, quer vazio", got)
	}
	for _, id := range []string{"c1", "", "0123456789abcdef0123456789abcdef"} {
		if got := TokenCollectionFromContext(WithTokenCollection(t.Context(), id)); got != id {
			t.Errorf("marcado com %q, lido %q", id, got)
		}
	}
	// A execução marca de novo um contexto que já veio marcado: vale a última.
	inner := WithTokenCollection(WithTokenCollection(t.Context(), "de-fora"), "de-dentro")
	if got := TokenCollectionFromContext(inner); got != "de-dentro" {
		t.Errorf("marcado duas vezes, lido %q, quer a de dentro", got)
	}
	// E o contexto de fora continua com a marca dele.
	outer := WithTokenCollection(t.Context(), "de-fora")
	_ = WithTokenCollection(outer, "de-dentro")
	if got := TokenCollectionFromContext(outer); got != "de-fora" {
		t.Errorf("o contexto de fora passou a dizer %q", got)
	}
}

// A marca é só deste pacote: um valor posto no contexto por outra chave, mesmo
// com o mesmo conteúdo, não é lido como a coleção do token.
func TestTokenCollectionIgnoresForeignKey(t *testing.T) {
	type foreignKey struct{}
	ctx := context.WithValue(t.Context(), foreignKey{}, "c1")
	if got := TokenCollectionFromContext(ctx); got != "" {
		t.Errorf("leu %q de uma chave que não é a dele", got)
	}
	// E o que foi posto pela chave certa com outro tipo de valor não derruba:
	// vale como sem marca.
	ctx = context.WithValue(t.Context(), tokenCollectionKey{}, 7)
	if got := TokenCollectionFromContext(ctx); got != "" {
		t.Errorf("leu %q de um valor que não é texto", got)
	}
}

// O prefixo é o id com o separador, e a requisição avulsa tem o dela. O
// separador é o que impede apagar pelo prefixo de uma coleção os tokens de
// outra cujo id começa igual.
func TestNormalizeTokenPrefix(t *testing.T) {
	cases := map[string]string{"": "avulsa:", "c1": "c1:", "c10": "c10:"}
	for id, want := range cases {
		if got := NormalizeTokenPrefix(id); got != want {
			t.Errorf("NormalizeTokenPrefix(%q) = %q, quer %q", id, got, want)
		}
	}
	if strings.HasPrefix(NormalizeTokenPrefix("c10")+"chave", NormalizeTokenPrefix("c1")) {
		t.Error("o prefixo de c1 alcança as chaves de c10")
	}
}
