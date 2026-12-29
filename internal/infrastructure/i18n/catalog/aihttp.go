package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/adapter/outbound/llm/aihttp.
func init() {
	i18n.Register(i18n.En, map[string]string{
		"a chamada ao servidor de IA passou do prazo total":                                 "the call to the AI server went past the total time limit",
		"a resposta do servidor de IA passou de %d bytes e foi descartada":                  "the AI server response went past %d bytes and was discarded",
		"a resposta do servidor de IA passou do tamanho esperado e foi descartada":          "the AI server response went past the expected size and was discarded",
		"a resposta do servidor de IA trouxe uma linha maior que %d bytes e foi descartada": "the AI server response had a line longer than %d bytes and was discarded",
		"a rota do servidor de IA não é um caminho fixo":                                    "the AI server route is not a fixed path",
		"conectar a %q: %w":             "connect to %q: %w",
		"o destino não é desta máquina": "the destination is not on this machine",
		"o endereço do servidor de IA não é uma URL http(s) sem usuário, parâmetros ou fragmento":                                                                  "the AI server address is not an http(s) URL without user, parameters or fragment",
		"o endereço do servidor tem de ser desta máquina — http://127.0.0.1, http://[::1] ou http://localhost, com a porta — e sem usuário, caminho ou parâmetros": "the server address must be on this machine — http://127.0.0.1, http://[::1] or http://localhost, with the port — and without user, path or parameters",
		"o servidor de IA ficou em silêncio por tempo demais":                                                                                                      "the AI server stayed silent for too long",
		"o servidor de IA respondeu com um redirecionamento, que o Resqui não segue":                                                                               "the AI server answered with a redirect, which Resqui does not follow",
		"o texto gerado passou de %d bytes e foi descartado":                                                                                                       "the generated text went past %d bytes and was discarded",
	})
	i18n.Register(i18n.Es, map[string]string{
		"a chamada ao servidor de IA passou do prazo total":                                 "la llamada al servidor de IA superó el tiempo total",
		"a resposta do servidor de IA passou de %d bytes e foi descartada":                  "la respuesta del servidor de IA superó los %d bytes y se descartó",
		"a resposta do servidor de IA passou do tamanho esperado e foi descartada":          "la respuesta del servidor de IA superó el tamaño esperado y se descartó",
		"a resposta do servidor de IA trouxe uma linha maior que %d bytes e foi descartada": "la respuesta del servidor de IA trajo una línea de más de %d bytes y se descartó",
		"a rota do servidor de IA não é um caminho fixo":                                    "la ruta del servidor de IA no es una ruta fija",
		"conectar a %q: %w":             "conectar a %q: %w",
		"o destino não é desta máquina": "el destino no está en esta máquina",
		"o endereço do servidor de IA não é uma URL http(s) sem usuário, parâmetros ou fragmento":                                                                  "la dirección del servidor de IA no es una URL http(s) sin usuario, parámetros ni fragmento",
		"o endereço do servidor tem de ser desta máquina — http://127.0.0.1, http://[::1] ou http://localhost, com a porta — e sem usuário, caminho ou parâmetros": "la dirección del servidor tiene que ser de esta máquina — http://127.0.0.1, http://[::1] o http://localhost, con el puerto — y sin usuario, ruta ni parámetros",
		"o servidor de IA ficou em silêncio por tempo demais":                                                                                                      "el servidor de IA se quedó en silencio demasiado tiempo",
		"o servidor de IA respondeu com um redirecionamento, que o Resqui não segue":                                                                               "el servidor de IA respondió con una redirección, que Resqui no sigue",
		"o texto gerado passou de %d bytes e foi descartado":                                                                                                       "el texto generado superó los %d bytes y se descartó",
	})
}
