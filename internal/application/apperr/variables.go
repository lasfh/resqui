package apperr

import (
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// ValidateVariablePatch valida um lote de alterações de variáveis antes da
// persistência, impedindo que clientes MCP removam a marca de segredo.
func ValidateVariablePatch(patches []shared.VariablePatch, fromMCP bool) error {
	if len(patches) == 0 {
		return Fail(InvalidInput, i18n.New("informe ao menos uma variável"))
	}
	for _, v := range patches {
		if v.Key == "" {
			return Fail(InvalidInput, i18n.New("toda variável precisa de um nome"))
		}
		if v.Secret != nil && !*v.Secret && fromMCP {
			return Fail(Forbidden, i18n.New("a marca de segredo só pode ser retirada pela interface"))
		}
	}
	return nil
}
