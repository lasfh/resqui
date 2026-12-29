package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/adapter/outbound/mockserver.
func init() {
	i18n.Register(i18n.En, map[string]string{
		"informe a coleção que o mock deve servir":                           "provide the collection the mock should serve",
		"a porta %d já serve outra coleção":                                  "port %d already serves another collection",
		"abrir a porta do mock em %s: %w":                                    "open mock port at %s: %w",
		"não foi possível ler a coleção servida pelo mock: %v":               "could not read the collection served by the mock: %v",
		"nenhum mock casa com %s %s":                                         "no mock matches %s %s",
		"o executor de mocks com código não está disponível":                 "the code mock executor is not available",
		"o pedido foi cancelado: o mock foi desligado ou o cliente desistiu": "the request was canceled: the mock was turned off or the client gave up",
		// Mocks com código (executor.go).
		"o código deste mock não roda até você confiar na coleção": "this mock's code does not run until you trust the collection",
		"o corpo do pedido passou de 1 MiB":                        "the request body went over 1 MiB",
		"o código do mock devolveu uma resposta inválida: %s":      "the code mock returned an invalid response: %s",
		"status %d fora da faixa de 100 a 599":                     "status %d out of the 100 to 599 range",
		"o código do mock falhou: %s (linha %d, coluna %d)":        "the code mock failed: %s (line %d, column %d)",
		"o código do mock falhou: %s":                              "the code mock failed: %s",
		// Respostas em fluxo (SSE) e WebSocket (fluxo.go).
		"este mock é um WebSocket: conecte com ws://":  "this mock is a WebSocket: connect with ws://",
		"o pedido não é um aperto de mão de WebSocket": "the request is not a WebSocket handshake",
		"o aperto de mão do WebSocket falhou":          "the WebSocket handshake failed",
		"tipo de conexão desconhecido: %q":             "unknown connection type: %q",
		"o mock foi desligado":                         "the mock was turned off",
		"o cliente não lê":                             "the client is not reading",
		"o cliente não respondeu ao ping":              "the client did not answer the ping",
		"a mensagem passou de 1 MiB":                   "the message went over 1 MiB",
		// Serviços em contêiner atrás da porta (servico.go, encaminhar.go, server.go).
		"o serviço %s não aceitou a conexão na porta %d (ele escuta em 0.0.0.0?)": "the service %s did not accept the connection on port %d (does it listen on 0.0.0.0?)",
		"o serviço %s não aceitou a conexão em %d s":                              "the service %s did not accept the connection within %d s",
		"o serviço %s já tem %d conexões abertas":                                 "the service %s already has %d open connections",
		"a ligação com o contêiner do serviço %s caiu":                            "the connection to the container of service %s dropped",
		"o serviço %s não respondeu: %s":                                          "the service %s did not respond: %s",
		"%s em %s":                                                                "%s at %s",
		"o mock desta coleção foi desligado enquanto o pedido esperava":           "the mock for this collection was turned off while the request was waiting",
		"a porta do mock desta coleção mudou enquanto o pedido esperava":          "the mock port for this collection changed while the request was waiting",
		"falha ao encaminhar para o proxy do mock: %s":                            "failed to forward to the mock proxy: %s",
	})
	i18n.Register(i18n.Es, map[string]string{
		"informe a coleção que o mock deve servir":                           "indica la colección que el mock debe servir",
		"a porta %d já serve outra coleção":                                  "el puerto %d ya sirve otra colección",
		"abrir a porta do mock em %s: %w":                                    "abrir el puerto del mock en %s: %w",
		"não foi possível ler a coleção servida pelo mock: %v":               "no se pudo leer la colección servida por el mock: %v",
		"nenhum mock casa com %s %s":                                         "ningún mock coincide con %s %s",
		"o executor de mocks com código não está disponível":                 "el ejecutor de mocks con código no está disponible",
		"o pedido foi cancelado: o mock foi desligado ou o cliente desistiu": "la solicitud se canceló: el mock se apagó o el cliente desistió",
		// Mocks com código (executor.go).
		"o código deste mock não roda até você confiar na coleção": "el código de este mock no se ejecuta hasta que confíes en la colección",
		"o corpo do pedido passou de 1 MiB":                        "el cuerpo de la solicitud superó 1 MiB",
		"o código do mock devolveu uma resposta inválida: %s":      "el mock con código devolvió una respuesta inválida: %s",
		"status %d fora da faixa de 100 a 599":                     "código de estado %d fuera del rango de 100 a 599",
		"o código do mock falhou: %s (linha %d, coluna %d)":        "el mock con código falló: %s (línea %d, columna %d)",
		"o código do mock falhou: %s":                              "el mock con código falló: %s",
		// Respostas en stream (SSE) y WebSocket (fluxo.go).
		"este mock é um WebSocket: conecte com ws://":  "este mock es un WebSocket: conéctate con ws://",
		"o pedido não é um aperto de mão de WebSocket": "la solicitud no es un handshake de WebSocket",
		"o aperto de mão do WebSocket falhou":          "el handshake del WebSocket falló",
		"tipo de conexão desconhecido: %q":             "tipo de conexión desconocido: %q",
		"o mock foi desligado":                         "el mock se apagó",
		"o cliente não lê":                             "el cliente no lee",
		"o cliente não respondeu ao ping":              "el cliente no respondió al ping",
		"a mensagem passou de 1 MiB":                   "el mensaje superó 1 MiB",
		// Serviços em contêiner atrás da porta (servico.go, encaminhar.go, server.go).
		"o serviço %s não aceitou a conexão na porta %d (ele escuta em 0.0.0.0?)": "el servicio %s no aceptó la conexión en el puerto %d (¿escucha en 0.0.0.0?)",
		"o serviço %s não aceitou a conexão em %d s":                              "el servicio %s no aceptó la conexión en %d s",
		"o serviço %s já tem %d conexões abertas":                                 "el servicio %s ya tiene %d conexiones abiertas",
		"a ligação com o contêiner do serviço %s caiu":                            "se cayó la conexión con el contenedor del servicio %s",
		"o serviço %s não respondeu: %s":                                          "el servicio %s no respondió: %s",
		"%s em %s":                                                                "%s en %s",
		"o mock desta coleção foi desligado enquanto o pedido esperava":           "el mock de esta colección se apagó mientras la solicitud esperaba",
		"a porta do mock desta coleção mudou enquanto o pedido esperava":          "el puerto del mock de esta colección cambió mientras la solicitud esperaba",
		"falha ao encaminhar para o proxy do mock: %s":                            "error al reenviar al proxy del mock: %s",
	})
}
