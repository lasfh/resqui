package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/adapter/outbound/grpcclient.
func init() {
	i18n.Register(i18n.En, map[string]string{
		"payload JSON inválido para a mensagem protobuf: %w":                                   "invalid JSON payload for protobuf message: %w",
		"este método usa streaming de cliente/bidirecional; execute pela interface interativa": "this method uses client/bidirectional streaming; run it from the interactive UI",
		"arquivo .proto não encontrado: %s":                                                    ".proto file not found: %s",
		"nenhum arquivo .proto válido foi informado":                                           "no valid .proto file was provided",
		"compilar arquivo .proto: %w":                                                          "compile .proto file: %w",
		"registrar descritor .proto: %w":                                                       "register .proto descriptor: %w",
		"informe o serviço e o método gRPC":                                                    "provide the gRPC service and method",
		"serviço gRPC %q não encontrado: %w":                                                   "gRPC service %q not found: %w",
		"%q não é um serviço gRPC":                                                             "%q is not a gRPC service",
		"método gRPC %q não encontrado em %q":                                                  "gRPC method %q not found in %q",
		"abrir Server Reflection gRPC: %w":                                                     "open gRPC Server Reflection: %w",
		"listar serviços gRPC via reflection: %w":                                              "list gRPC services via reflection: %w",
		"obter descritor de %q via reflection: %w":                                             "fetch descriptor for %q via reflection: %w",
		"decodificar FileDescriptorProto: %w":                                                  "decode FileDescriptorProto: %w",
		"construir registro protobuf: %w":                                                      "build protobuf registry: %w",
	})
	i18n.Register(i18n.Es, map[string]string{
		"payload JSON inválido para a mensagem protobuf: %w":                                   "payload JSON no válido para el mensaje protobuf: %w",
		"este método usa streaming de cliente/bidirecional; execute pela interface interativa": "este método usa streaming de cliente/bidireccional; ejecútalo desde la interfaz interactiva",
		"arquivo .proto não encontrado: %s":                                                    "archivo .proto no encontrado: %s",
		"nenhum arquivo .proto válido foi informado":                                           "no se indicó ningún archivo .proto válido",
		"compilar arquivo .proto: %w":                                                          "compilar archivo .proto: %w",
		"registrar descritor .proto: %w":                                                       "registrar descriptor .proto: %w",
		"informe o serviço e o método gRPC":                                                    "indica el servicio y el método gRPC",
		"serviço gRPC %q não encontrado: %w":                                                   "servicio gRPC %q no encontrado: %w",
		"%q não é um serviço gRPC":                                                             "%q no es un servicio gRPC",
		"método gRPC %q não encontrado em %q":                                                  "método gRPC %q no encontrado en %q",
		"abrir Server Reflection gRPC: %w":                                                     "abrir Server Reflection gRPC: %w",
		"listar serviços gRPC via reflection: %w":                                              "listar servicios gRPC mediante reflection: %w",
		"obter descritor de %q via reflection: %w":                                             "obtener descriptor de %q mediante reflection: %w",
		"decodificar FileDescriptorProto: %w":                                                  "decodificar FileDescriptorProto: %w",
		"construir registro protobuf: %w":                                                      "construir registro protobuf: %w",
	})
}
