package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/grpc"

// registerGRPC registra a descoberta de serviços e métodos gRPC via Server
// Reflection ou compilação de arquivos .proto.
func registerGRPC(mux RouteRegistrar, h *grpc.Handler) {
	mux.HandleFunc("POST /api/grpc/reflect", h.Reflect)
}
