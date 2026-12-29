// Package example contém os handlers HTTP dos exemplos de uma requisição.
// Rotas de mutação enviam handler.WarningsHeader (mesmo vazio) e usam a trava
// de somente leitura em routes.Travas; CreateMock não altera a requisição.
package example

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// ExampleService é o contrato consumido pelo handler de exemplos.
type ExampleService interface {
	GetRequest(ctx context.Context, id string) (*collection.Request, error)
	Create(ctx context.Context, req *collection.Request, ex collection.Example) (*collection.Request, []shared.Warning, error)
	CheckExample(ctx context.Context, req *collection.Request, exampleID string) error
	Update(ctx context.Context, req *collection.Request, exampleID string, ex collection.Example) (*collection.Request, []shared.Warning, error)
	Delete(ctx context.Context, requestID, exampleID string) (*collection.Request, error)
	CreateMock(ctx context.Context, requestID, exampleID string) (*mock.Mock, error)
}

// Handler atende as rotas dos exemplos de uma requisição.
type Handler struct {
	svc ExampleService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc ExampleService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Create atende POST /api/requests/{id}/examples (201 com a requisição e
// handler.WarningsHeader para eventuais cortes no corpo do exemplo).
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	// Busca antes de ler o corpo para devolver 404 mesmo com corpo inválido.
	req, err := h.svc.GetRequest(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	var ex httpdto.Example
	if err := handler.Decode(w, r, &ex); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	saved, warnings, err := h.svc.Create(r.Context(), req, httpdto.ExampleToDomain(ex))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteWarnings(w, r, warnings)
	handler.WriteJSON(w, http.StatusCreated, httpdto.RequestFromDomain(saved))
}

// Update atende PUT /api/requests/{id}/examples/{eid}, substituindo o exemplo
// inteiro (o ID vem da rota).
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	// Busca requisição e valida existência do exemplo antes de ler o corpo (404).
	req, err := h.svc.GetRequest(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	eid := r.PathValue("eid")
	if err := h.svc.CheckExample(r.Context(), req, eid); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	var ex httpdto.Example
	if err := handler.Decode(w, r, &ex); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	saved, warnings, err := h.svc.Update(r.Context(), req, eid, httpdto.ExampleToDomain(ex))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteWarnings(w, r, warnings)
	handler.WriteJSON(w, http.StatusOK, httpdto.RequestFromDomain(saved))
}

// Delete atende DELETE /api/requests/{id}/examples/{eid} (200 com a requisição
// atualizada, não 204).
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	req, err := h.svc.Delete(r.Context(), r.PathValue("id"), r.PathValue("eid"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.RequestFromDomain(req))
}

// CreateMock atende POST /api/requests/{id}/examples/{eid}/mock (201).
func (h *Handler) CreateMock(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.CreateMock(r.Context(), r.PathValue("id"), r.PathValue("eid"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusCreated, httpdto.MockFromDomain(m))
}
