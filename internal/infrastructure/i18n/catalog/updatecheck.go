package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/adapter/outbound/updatecheck: consulta à última release no GitHub.
func init() {
	i18n.Register(i18n.En, map[string]string{
		"consultar última versão: HTTP %d":                      "check latest version: HTTP %d",
		"resposta da verificação de atualizações grande demais": "update check response is too large",
	})
	i18n.Register(i18n.Es, map[string]string{
		"consultar última versão: HTTP %d":                      "consultar última versión: HTTP %d",
		"resposta da verificação de atualizações grande demais": "la respuesta de comprobación de actualizaciones es demasiado grande",
	})
}
