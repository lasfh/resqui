// Package request expõe os handlers HTTP do CRUD, mover e duplicar de
// requisições salvas. Execução fica em handler/run e exemplos em
// handler/example; rotas de escrita passam por routes.Travas.
package request

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// MaxBodyBytes é o teto de criação e atualização de requisições: comporta até
// collection.MaxExamples exemplos de collection.MaxExampleBodyBytes (50 MiB).
const MaxBodyBytes = handler.MaxImportBody

// RequestService é o contrato do serviço consumido pelo handler.
type RequestService interface {
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	Create(ctx context.Context, col *collection.Collection, req collection.Request) (*collection.Request, []shared.Warning, error)
	Get(ctx context.Context, id string) (*collection.Request, error)
	Update(ctx context.Context, current *collection.Request, next collection.Request, present dto.PresentFields) (*collection.Request, []shared.Warning, error)
	Delete(ctx context.Context, id string) error
	Move(ctx context.Context, id string, folderID *string, position int) (*collection.Request, error)
	Duplicate(ctx context.Context, id string) (*collection.Request, error)
}

// Handler atende as rotas das requisições salvas.
type Handler struct {
	svc RequestService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc RequestService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Create atende POST /api/collections/{id}/requests com limite MaxBodyBytes e
// escreve eventuais avisos de truncamento em handler.WarningsHeader.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	// Busca antes de ler o corpo para devolver 404 imediato e evitar reler no Create.
	col, err := h.svc.GetCollection(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	var req httpdto.Request
	if err := handler.DecodeLimit(w, r, &req, MaxBodyBytes); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	created, warnings, err := h.svc.Create(r.Context(), col, httpdto.RequestToDomain(req))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	if len(warnings) > 0 {
		handler.WriteWarnings(w, r, warnings)
	}
	handler.WriteJSON(w, http.StatusCreated, httpdto.RequestFromDomain(created))
}

// Get atende GET /api/requests/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	req, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.RequestFromDomain(req))
}

// Update atende PUT /api/requests/{id}, aplicando apenas os campos presentes
// no corpo (handler.DecodePUT e apperr.ApplyPresentFields).
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	// Busca antes de ler o corpo para devolver 404 imediato e evitar reler no Update.
	current, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	nextDTO, present, err := handler.DecodePUT(w, r, httpdto.Request{}, MaxBodyBytes)
	if err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	req, warnings, err := h.svc.Update(r.Context(), current, httpdto.RequestToDomain(nextDTO), present)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	if len(warnings) > 0 {
		handler.WriteWarnings(w, r, warnings)
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.RequestFromDomain(req))
}

// Delete atende DELETE /api/requests/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Move atende POST /api/requests/{id}/move.
func (h *Handler) Move(w http.ResponseWriter, r *http.Request) {
	// O corpo é validado antes de buscar a requisição para manter 400 em payload inválido.
	var body dto.MoveRequestBody
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	req, err := h.svc.Move(r.Context(), r.PathValue("id"), body.ParentID, body.Position)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.RequestFromDomain(req))
}

// Duplicate atende POST /api/requests/{id}/duplicate e responde 201 com a cópia.
func (h *Handler) Duplicate(w http.ResponseWriter, r *http.Request) {
	copied, err := h.svc.Duplicate(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusCreated, httpdto.RequestFromDomain(copied))
}
