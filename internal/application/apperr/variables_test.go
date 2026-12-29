package apperr

import (
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestValidateVariablePatch(t *testing.T) {
	const (
		noVariable    = "informe ao menos uma variável"
		noName        = "toda variável precisa de um nome"
		interfaceOnly = "a marca de segredo só pode ser retirada pela interface"
	)
	cases := []struct {
		name    string
		patches []shared.VariablePatch
		fromMCP bool
		kind    Kind
		text    string // vazio: passa
	}{
		{"lista nula", nil, false, InvalidInput, noVariable},
		{"lista vazia", []shared.VariablePatch{}, true, InvalidInput, noVariable},
		{"sem nome", []shared.VariablePatch{{Key: "a", Value: "1"}, {Value: "2"}}, false, InvalidInput, noName},
		{"remoção sem nome", []shared.VariablePatch{{Remove: true}}, false, InvalidInput, noName},
		{
			"desmarcar segredo pelo MCP",
			[]shared.VariablePatch{{Key: "token", Secret: new(false)}}, true, Forbidden, interfaceOnly,
		},
		{"desmarcar segredo pela interface", []shared.VariablePatch{{Key: "token", Secret: new(false)}}, false, 0, ""},
		{"marcar segredo pelo MCP", []shared.VariablePatch{{Key: "token", Secret: new(true)}}, true, 0, ""},
		{"sem mexer na marca pelo MCP", []shared.VariablePatch{{Key: "token", Value: "x"}}, true, 0, ""},
		{"várias, todas boas", []shared.VariablePatch{{Key: "a"}, {Key: "b", Remove: true}}, true, 0, ""},
		// A ordem valida primeiro o nome de cada variável, depois a marca de segredo.
		{
			"sem nome e desmarcando, na mesma variável",
			[]shared.VariablePatch{{Secret: new(false)}}, true, InvalidInput, noName,
		},
		{
			"a marca da primeira antes do nome da segunda",
			[]shared.VariablePatch{{Key: "a", Secret: new(false)}, {}}, true, Forbidden, interfaceOnly,
		},
		{
			"o nome da primeira antes da marca da segunda",
			[]shared.VariablePatch{{}, {Key: "a", Secret: new(false)}}, true, InvalidInput, noName,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateVariablePatch(c.patches, c.fromMCP)
			if c.text == "" {
				if err != nil {
					t.Fatalf("recusou: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("passou; queria %q", c.text)
			}
			if err.Error() != c.text {
				t.Errorf("mensagem = %q, quer %q", err.Error(), c.text)
			}
			if got := KindOf(err); got != c.kind {
				t.Errorf("tipo = %d, quer %d", got, c.kind)
			}
		})
	}
}

func TestValidateVariablePatchInRequestLocale(t *testing.T) {
	err := ValidateVariablePatch([]shared.VariablePatch{{Key: "token", Secret: new(false)}}, true)
	for l, want := range map[i18n.Locale]string{
		i18n.PtBR: "a marca de segredo só pode ser retirada pela interface",
		i18n.En:   "the secret mark can only be removed through the interface",
		i18n.Es:   "la marca de secreto solo se puede quitar desde la interfaz",
	} {
		if got := i18n.Localize(err, l); got != want {
			t.Errorf("em %s = %q, quer %q", l, got, want)
		}
	}
}
