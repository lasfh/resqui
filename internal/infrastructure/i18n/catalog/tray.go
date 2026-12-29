package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/adapter/inbound/tray: o menu do indicador na barra do sistema.
func init() {
	i18n.Register(i18n.En, map[string]string{
		"Escutando em %s":              "Listening on %s",
		"Abrir no navegador":           "Open in browser",
		"Copiar link da interface":     "Copy interface link",
		"Copiar token de acesso":       "Copy access token",
		"Token desligado":              "Token off",
		"Carregando…":                  "Loading…",
		"Mostrar banco de dados":       "Show database",
		"⚠︎ Exposto na rede":           "⚠︎ Exposed to the network",
		"Nova versão disponível (v%s)": "New version available (v%s)",
		"Encerrar Resqui":              "Quit Resqui",
		"%d coleções":                  "%d collections",
		"%d coleção":                   "%d collection",
		"%d requisições":               "%d requests",
		"%d requisição":                "%d request",
		"%d execução nesta sessão":     "%d run in this session",
		"%d execuções nesta sessão":    "%d runs in this session",
	})
	i18n.Register(i18n.Es, map[string]string{
		"Escutando em %s":              "Escuchando en %s",
		"Abrir no navegador":           "Abrir en el navegador",
		"Copiar link da interface":     "Copiar enlace de la interfaz",
		"Copiar token de acesso":       "Copiar token de acceso",
		"Token desligado":              "Token desactivado",
		"Carregando…":                  "Cargando…",
		"Mostrar banco de dados":       "Mostrar base de datos",
		"⚠︎ Exposto na rede":           "⚠︎ Expuesto a la red",
		"Nova versão disponível (v%s)": "Nueva versión disponible (v%s)",
		"Encerrar Resqui":              "Salir de Resqui",
		"%d coleções":                  "%d colecciones",
		"%d coleção":                   "%d colección",
		"%d requisições":               "%d solicitudes",
		"%d requisição":                "%d solicitud",
		"%d execução nesta sessão":     "%d ejecución en esta sesión",
		"%d execuções nesta sessão":    "%d ejecuciones en esta sesión",
	})
}
