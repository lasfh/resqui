// Package flow contém os handlers HTTP dos fluxos encadeados de uma coleção.
// Run responde um único JSON ao final (200 mesmo quando um passo falha).
package flow

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	domflow "github.com/lasfh/resqui/internal/domain/flow"
)

// FlowService é o contrato consumido pelo handler de fluxos.
type FlowService interface {
	List(ctx context.Context, collectionID string) ([]*domflow.Flow, error)
	Create(ctx context.Context, collectionID string, f domflow.Flow) (*domflow.Flow, error)
	Get(ctx context.Context, id string) (*domflow.Flow, error)
	Update(ctx context.Context, current *domflow.Flow, updated domflow.Flow, present dto.PresentFields) (*domflow.Flow, error)
	Delete(ctx context.Context, id string) error
	Run(ctx context.Context, f *domflow.Flow, payload dto.FlowRunPayload) (*domflow.FlowRun, error)
}

// Handler atende as rotas dos fluxos.
type Handler struct {
	svc FlowService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc FlowService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// List atende GET /api/collections/{id}/flows.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	flows, err := h.svc.List(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.FlowsFromDomain(flows))
}

// Create atende POST /api/collections/{id}/flows.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var f httpdto.Flow
	if err := handler.Decode(w, r, &f); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	created, err := h.svc.Create(r.Context(), r.PathValue("id"), httpdto.FlowToDomain(f))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusCreated, httpdto.FlowFromDomain(created))
}

// Get atende GET /api/flows/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.FlowFromDomain(f))
}

// Update atende PUT /api/flows/{id} usando handler.DecodePUT e
// apperr.ApplyPresentFields.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	// Busca antes de ler o corpo para devolver 404 mesmo com corpo inválido.
	current, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	updatedDTO, present, err := handler.DecodePUT(w, r, httpdto.Flow{}, 0)
	if err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	f, err := h.svc.Update(r.Context(), current, httpdto.FlowToDomain(updatedDTO), present)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.FlowFromDomain(f))
}

// Delete atende DELETE /api/flows/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Run atende POST /api/flows/{id}/run e devolve o relato passo a passo.
func (h *Handler) Run(w http.ResponseWriter, r *http.Request) {
	// Busca antes de ler o corpo para devolver 404 mesmo com corpo inválido.
	f, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	// Corpo opcional: só lê quando Content-Length > 0.
	var payload dto.FlowRunPayload
	if r.ContentLength > 0 {
		if err := handler.Decode(w, r, &payload); err != nil {
			handler.WriteInvalidBody(w, r, err)
			return
		}
	}
	report, err := h.svc.Run(r.Context(), f, payload)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.FlowRunFromDomain(report))
}
