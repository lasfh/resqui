package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/infrastructure/config.
func init() {
	i18n.Register(i18n.En, map[string]string{
		"criar diretório de dados: %w":    "create data directory: %w",
		"fechar o diretório de dados: %w": "close the data directory: %w",
		"guardar o token de acesso: %w":   "save the access token: %w",
	})
	i18n.Register(i18n.Es, map[string]string{
		"criar diretório de dados: %w":    "crear el directorio de datos: %w",
		"fechar o diretório de dados: %w": "cerrar el directorio de datos: %w",
		"guardar o token de acesso: %w":   "guardar el token de acceso: %w",
	})
}
