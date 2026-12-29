package portable

import (
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Warning é um alias para shared.Warning para que conversores de formato e
// camadas de aplicação usem exatamente o mesmo tipo sem duplicação.
type Warning = shared.Warning

// NewWarning constrói um aviso localizável de importação/exportação.
func NewWarning(code, path string, msg error) Warning {
	return shared.NewWarning(code, path, msg)
}

// Localize traduz uma lista de avisos para o idioma l.
func Localize(warnings []Warning, l i18n.Locale) []Warning {
	return shared.Localize(warnings, l)
}

const (
	CodeFlowStepMissing      = shared.CodeFlowStepMissing
	CodeExamplesTruncated    = shared.CodeExamplesTruncated
	CodeServiceNeedsApproval = shared.CodeServiceNeedsApproval
)

// Messages extrai os textos das mensagens dos avisos, sempre devolvendo um slice não nulo.
func Messages(warnings []Warning) []string {
	return shared.Messages(warnings)
}

// JoinPath junta segmentos de caminho da árvore com "/".
func JoinPath(names ...string) string {
	return shared.JoinPath(names...)
}
