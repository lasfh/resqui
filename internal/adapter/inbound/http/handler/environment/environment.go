// Package environment contém os handlers HTTP dos ambientes de uma coleção.
package environment

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	domenv "github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// EnvironmentService é o contrato consumido pelo handler de ambientes.
type EnvironmentService interface {
	List(ctx context.Context, collectionID string) ([]*domenv.Environment, error)
	Create(ctx context.Context, collectionID string, e domenv.Environment) (*domenv.Environment, error)
	Get(ctx context.Context, id string) (*domenv.Environment, error)
	Update(ctx context.Context, current *domenv.Environment, updated domenv.Environment, present dto.PresentFields) (*domenv.Environment, error)
	Delete(ctx context.Context, id string) error
	PatchVariables(ctx context.Context, id string, vars []shared.VariablePatch, fromMCP bool) (dto.VariablesMergeResponse, error)
}

// Handler atende as rotas dos ambientes.
type Handler struct {
	svc EnvironmentService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc EnvironmentService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// List atende GET /api/collections/{id}/environments.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	envs, err := h.svc.List(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.EnvironmentsFromDomain(envs))
}

// Create atende POST /api/collections/{id}/environments.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var e httpdto.Environment
	if err := handler.Decode(w, r, &e); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	created, err := h.svc.Create(r.Context(), r.PathValue("id"), httpdto.EnvironmentToDomain(e))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusCreated, httpdto.EnvironmentFromDomain(created))
}

// Get atende GET /api/environments/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	e, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.EnvironmentFromDomain(e))
}

// Update atende PUT /api/environments/{id} usando handler.DecodePUT e
// apperr.ApplyPresentFields.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	// Busca antes de ler o corpo para devolver 404 mesmo com corpo inválido.
	current, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	updatedDTO, present, err := handler.DecodePUT(w, r, httpdto.Environment{}, 0)
	if err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	e, err := h.svc.Update(r.Context(), current, httpdto.EnvironmentToDomain(updatedDTO), present)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.EnvironmentFromDomain(e))
}

// Delete atende DELETE /api/environments/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PatchVariables atende PATCH /api/environments/{id}/variables.
func (h *Handler) PatchVariables(w http.ResponseWriter, r *http.Request) {
	var body dto.VariablesPatchPayload
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	resp, err := h.svc.PatchVariables(r.Context(), r.PathValue("id"), body.Variables, handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, resp)
}
