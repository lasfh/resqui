package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/adapter/outbound/preferences (config.json).
func init() {
	i18n.Register(i18n.En, map[string]string{
		"ler a configuração do usuário: %w":                                                    "read user settings: %w",
		"a configuração do usuário passa de %d KiB":                                            "user settings exceed %d KiB",
		"o sistema não diz onde fica a configuração do usuário: não há onde guardar a escolha": "the system does not say where the user settings live: there is nowhere to save the choice",
		"gravar a configuração do usuário: %w":                                                 "save user settings: %w",
	})
	i18n.Register(i18n.Es, map[string]string{
		"ler a configuração do usuário: %w":                                                    "leer la configuración del usuario: %w",
		"a configuração do usuário passa de %d KiB":                                            "la configuración del usuario supera %d KiB",
		"o sistema não diz onde fica a configuração do usuário: não há onde guardar a escolha": "el sistema no indica dónde está la configuración del usuario: no hay dónde guardar la elección",
		"gravar a configuração do usuário: %w":                                                 "guardar la configuración del usuario: %w",
	})
}
