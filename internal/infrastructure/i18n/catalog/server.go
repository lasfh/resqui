package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/adapter/inbound/http/server.
func init() {
	i18n.Register(i18n.En, map[string]string{
		"interface indisponível":             "interface unavailable",
		"porta da escuta principal inválida": "invalid primary listener port",
	})
	i18n.Register(i18n.Es, map[string]string{
		"interface indisponível":             "interfaz no disponible",
		"porta da escuta principal inválida": "puerto de escucha principal no válido",
	})
}
