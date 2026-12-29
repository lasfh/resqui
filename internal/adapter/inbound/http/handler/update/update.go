// Package update expõe os handlers HTTP de consulta, alternância e disparo
// manual da verificação de novas versões.
package update

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	domupdate "github.com/lasfh/resqui/internal/domain/update"
)

// UpdateService é o que este handler usa do serviço de atualizações.
type UpdateService interface {
	Status(ctx context.Context) domupdate.Status
	SetEnabled(ctx context.Context, enabled, fromMCP bool) (domupdate.Status, error)
	CheckNow(ctx context.Context, fromMCP bool) (domupdate.Status, error)
}

// Handler atende GET /api/update, PUT /api/update e POST /api/update/check.
type Handler struct {
	svc UpdateService
	log *slog.Logger
}

// NewHandler cria um handler HTTP sobre svc e o logger injetado.
func NewHandler(svc UpdateService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Get devolve o estado atual da verificação de atualizações.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	handler.WriteJSON(w, http.StatusOK, h.svc.Status(r.Context()))
}

// Set liga ou desliga a verificação automática de novas versões.
func (h *Handler) Set(w http.ResponseWriter, r *http.Request) {
	var req domupdate.ToggleRequest
	if err := handler.Decode(w, r, &req); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	status, err := h.svc.SetEnabled(r.Context(), req.Enabled, handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, status)
}

// Check dispara imediatamente uma verificação de nova versão.
func (h *Handler) Check(w http.ResponseWriter, r *http.Request) {
	status, err := h.svc.CheckNow(r.Context(), handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, status)
}
