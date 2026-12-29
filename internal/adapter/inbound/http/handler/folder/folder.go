// Package folder contém os handlers HTTP das pastas de uma coleção.
// Rotas de escrita são protegidas pela trava de somente leitura (routes.Travas).
package folder

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
)

// FolderService é o contrato consumido pelo handler de pastas.
type FolderService interface {
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	Create(ctx context.Context, col *collection.Collection, f collection.Folder) (*collection.Folder, error)
	Get(ctx context.Context, id string) (*collection.Folder, error)
	Update(ctx context.Context, current *collection.Folder, updated collection.Folder, present dto.PresentFields) (*collection.Folder, error)
	Delete(ctx context.Context, id string) error
	Move(ctx context.Context, id string, parentID *string, position int) (*collection.Folder, error)
}

// Handler atende as rotas das pastas.
type Handler struct {
	svc FolderService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc FolderService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Create atende POST /api/collections/{id}/folders.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	// Busca a coleção antes de ler o corpo para devolver 404 mesmo com corpo inválido.
	col, err := h.svc.GetCollection(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	var f httpdto.Folder
	if err := handler.Decode(w, r, &f); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	created, err := h.svc.Create(r.Context(), col, httpdto.FolderToDomain(f))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusCreated, httpdto.FolderFromDomain(created))
}

// Get atende GET /api/folders/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.FolderFromDomain(f))
}

// Update atende PUT /api/folders/{id} usando handler.DecodePUT e
// apperr.ApplyPresentFields.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	// Busca antes de ler o corpo para devolver 404 mesmo com corpo inválido.
	current, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	updatedDTO, present, err := handler.DecodePUT(w, r, httpdto.Folder{}, 0)
	if err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	f, err := h.svc.Update(r.Context(), current, httpdto.FolderToDomain(updatedDTO), present)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.FolderFromDomain(f))
}

// Delete atende DELETE /api/folders/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Move atende POST /api/folders/{id}/move.
func (h *Handler) Move(w http.ResponseWriter, r *http.Request) {
	// Lê o corpo antes de buscar a pasta (erro de corpo tem precedência nesta rota).
	var body dto.MoveRequestBody
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	f, err := h.svc.Move(r.Context(), r.PathValue("id"), body.ParentID, body.Position)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.FolderFromDomain(f))
}
