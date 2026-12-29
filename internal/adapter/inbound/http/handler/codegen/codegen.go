// Package codegen contém os handlers HTTP de geração de código e a rota
// legada de exportação cURL (curl.go).
package codegen

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
)

// CodegenService é o contrato consumido pelo handler de geração de código.
type CodegenService interface {
	Targets(ctx context.Context) ([]dto.CodegenTarget, error)
	Generate(ctx context.Context, payload dto.CodegenPayload) (dto.CodegenResult, error)
	GetRequest(ctx context.Context, id string) (*collection.Request, error)
	ExportCurl(ctx context.Context, saved *collection.Request, payload dto.RunPayload) (dto.CurlExport, error)
}

// Handler atende as rotas da geração de código.
type Handler struct {
	svc CodegenService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc CodegenService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Targets atende GET /api/codegen/targets.
func (h *Handler) Targets(w http.ResponseWriter, r *http.Request) {
	targets, err := h.svc.Targets(r.Context())
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, targets)
}

// Generate atende POST /api/codegen (400 para alvo desconhecido, 422 quando o
// alvo não suporta a requisição).
func (h *Handler) Generate(w http.ResponseWriter, r *http.Request) {
	var payload dto.CodegenPayload
	if err := handler.Decode(w, r, &payload); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	result, err := h.svc.Generate(r.Context(), payload)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, result)
}
