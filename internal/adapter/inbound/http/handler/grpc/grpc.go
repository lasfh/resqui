// Package grpc expõe o handler HTTP de descoberta de schemas gRPC via Server
// Reflection (v1/v1alpha) ou compilação de arquivos .proto anexados.
package grpc

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
)

// GRPCService é o contrato que o handler consome do serviço de reflexão gRPC.
type GRPCService interface {
	Reflect(ctx context.Context, req *collection.Request, payload dto.RunPayload) (domgrpc.ReflectResult, error)
}

// Handler atende as rotas gRPC da API.
type Handler struct {
	svc GRPCService
	log *slog.Logger
}

// NewHandler devolve o handler HTTP sobre o serviço gRPC.
func NewHandler(svc GRPCService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Reflect atende POST /api/grpc/reflect: compila arquivos .proto anexados ou
// consulta o servidor gRPC via Server Reflection.
func (h *Handler) Reflect(w http.ResponseWriter, r *http.Request) {
	var body httpdto.GRPCReflectRequest
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	var req *collection.Request
	if body.Request != nil {
		converted := httpdto.RequestToDomain(*body.Request)
		req = &converted
	}
	res, err := h.svc.Reflect(r.Context(), req, dto.RunPayload{
		CollectionID:  body.CollectionID,
		EnvironmentID: body.EnvironmentID,
	})
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.GRPCReflectResponseFromDomain(res))
}
