// Package history expõe os handlers HTTP para listar e limpar o histórico de
// execuções. A gravação ocorre na própria execução.
package history

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// HistoryService é o contrato do serviço consumido pelo handler.
type HistoryService interface {
	List(ctx context.Context, limit int) ([]*execution.HistoryEntry, error)
	Clear(ctx context.Context) error
}

// Handler atende as rotas do histórico.
type Handler struct {
	svc HistoryService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc HistoryService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// List atende GET /api/history, com o ?limit= opcional.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	// Valores ausentes ou não numéricos viram 0, que pede o limite padrão ao serviço.
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	entries, err := h.svc.List(r.Context(), limit)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.HistoryEntriesFromDomain(entries))
}

// Clear atende DELETE /api/history.
func (h *Handler) Clear(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Clear(r.Context()); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
