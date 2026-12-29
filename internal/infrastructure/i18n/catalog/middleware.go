package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/adapter/inbound/http/middleware.
func init() {
	i18n.Register(i18n.En, map[string]string{
		"host não reconhecido: %s (use localhost ou o endereço IP)": "unrecognized host: %s (use localhost or the IP address)",
		"token de acesso ausente ou inválido: envie o header %s":    "missing or invalid access token: send the %s header",
	})
	i18n.Register(i18n.Es, map[string]string{
		"host não reconhecido: %s (use localhost ou o endereço IP)": "host no reconocido: %s (usa localhost o la dirección IP)",
		"token de acesso ausente ou inválido: envie o header %s":    "falta el token de acceso o no es válido: envía el header %s",
	})
}
