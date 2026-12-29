// Package collection contém os handlers HTTP de /api/collections (CRUD, árvore,
// PATCH de variáveis e confiança). Lê handler.ClientHeader com
// handler.IsMCPRequest e repassa ao serviço, que aplica as restrições do MCP.
package collection

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	domcol "github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// CollectionService é o contrato consumido pelo handler de coleções.
type CollectionService interface {
	List(ctx context.Context) ([]*domcol.Collection, error)
	New() domcol.Collection
	Create(ctx context.Context, c domcol.Collection, fromMCP bool) (*domcol.Collection, error)
	Get(ctx context.Context, id string) (*domcol.Collection, error)
	Update(ctx context.Context, current *domcol.Collection, updated domcol.Collection, present dto.PresentFields, fromMCP bool) (*domcol.Collection, error)
	Delete(ctx context.Context, id string) error
	Tree(ctx context.Context, id string) ([]*domcol.TreeNode, error)
	PatchVariables(ctx context.Context, id string, vars []shared.VariablePatch, fromMCP bool) (dto.VariablesMergeResponse, error)
	Trust(ctx context.Context, id string, fromMCP bool) (*domcol.Collection, error)
}

// Handler atende as rotas das coleções.
type Handler struct {
	svc CollectionService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc CollectionService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// List atende GET /api/collections.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	cs, err := h.svc.List(r.Context())
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.CollectionsFromDomain(cs))
}

// Create atende POST /api/collections.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	// Decodifica sobre os padrões para que options parcial ou ausente chegue completo.
	c := httpdto.CollectionFromDomain(new(h.svc.New()))
	if err := handler.Decode(w, r, c); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	created, err := h.svc.Create(r.Context(), httpdto.CollectionToDomain(*c), handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusCreated, httpdto.CollectionFromDomain(created))
}

// Get atende GET /api/collections/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.CollectionFromDomain(c))
}

// Update atende PUT /api/collections/{id} usando handler.DecodePUT e
// apperr.ApplyPresentFields. Options parte das opções gravadas para que
// booleanos omitidos não sejam zerados.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	// Busca antes de ler o corpo para devolver 404 mesmo com corpo inválido e
	// entregar o estado lido ao serviço.
	current, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	updatedDTO, present, err := handler.DecodePUT(w, r, httpdto.Collection{Options: httpdto.RunOptionsFromDomain(current.Options)}, 0)
	if err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	c, err := h.svc.Update(r.Context(), current, httpdto.CollectionToDomain(updatedDTO), present, handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.CollectionFromDomain(c))
}

// Delete atende DELETE /api/collections/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Tree atende GET /api/collections/{id}/tree.
func (h *Handler) Tree(w http.ResponseWriter, r *http.Request) {
	tree, err := h.svc.Tree(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.TreeNodesFromDomain(tree))
}

// PatchVariables atende PATCH /api/collections/{id}/variables.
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

// Trust atende POST /api/collections/{id}/trust, removendo a marca de origem
// não confiável (o serviço recusa chamadas do MCP).
func (h *Handler) Trust(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.Trust(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.CollectionFromDomain(c))
}
