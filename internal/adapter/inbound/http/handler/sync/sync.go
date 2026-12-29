// Package sync expõe os handlers HTTP para sincronizar e desvincular coleções
// ligadas a arquivos. A trava de somente leitura é aplicada por
// middleware.ReadOnly nas rotas de escrita.
package sync

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	svcsync "github.com/lasfh/resqui/internal/application/sync"
	"github.com/lasfh/resqui/internal/domain/collection"
)

// MaxEnvelope é o teto de POST /api/collections/sync considerando o escape do
// documento JSON embutido como string.
const MaxEnvelope = 2*svcsync.MaxDocumentBytes + 1<<20

// SyncService é o contrato do serviço consumido pelo handler.
type SyncService interface {
	CheckClient(ctx context.Context, fromMCP bool) error
	Sync(ctx context.Context, req dto.SyncRequest, fromMCP bool) (dto.SyncResponse, error)
	Unlink(ctx context.Context, id string) (*collection.Collection, error)
}

// Handler atende as rotas da coleção sincronizada com um arquivo.
type Handler struct {
	svc SyncService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc SyncService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Sync atende POST /api/collections/sync (201 na criação, 200 na atualização,
// 404 se create=false e não existir coleção).
func (h *Handler) Sync(w http.ResponseWriter, r *http.Request) {
	// Recusa o cliente MCP antes de ler o corpo.
	fromMCP := handler.IsMCPRequest(r)
	if err := h.svc.CheckClient(r.Context(), fromMCP); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	var req dto.SyncRequest
	if err := handler.DecodeLimit(w, r, &req, MaxEnvelope); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	out, err := h.svc.Sync(r.Context(), req, fromMCP)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	status := http.StatusOK
	if out.Created {
		status = http.StatusCreated
	}
	handler.WriteJSON(w, status, out)
}

// Unlink atende DELETE /api/collections/{id}/source (idempotente).
func (h *Handler) Unlink(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.Unlink(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.CollectionFromDomain(c))
}
