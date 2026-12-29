// Package mock expõe os handlers HTTP do servidor mock por coleção e da visão
// geral em GET /api/mock. Rotas de mock com código ficam em code.go.
package mock

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// MockService é o contrato do serviço consumido pelo handler.
type MockService interface {
	ListServers(ctx context.Context) ([]dto.MockSummary, error)
	GetCollection(ctx context.Context, collectionID string) (dto.MockPayload, error)
	GetConfig(ctx context.Context, collectionID string) (dommock.MockConfig, error)
	UpdateCollection(ctx context.Context, collectionID string, current, cfg dommock.MockConfig, fromMCP bool) (dto.MockPayload, error)
	List(ctx context.Context, collectionID string) ([]*dommock.Mock, error)
	New() dommock.Mock
	Create(ctx context.Context, collectionID string, m dommock.Mock, fromMCP bool) (*dommock.Mock, error)
	GetByID(ctx context.Context, id string) (*dommock.Mock, error)
	CheckEdit(ctx context.Context, m *dommock.Mock, fromMCP bool) error
	UpdateByID(ctx context.Context, current *dommock.Mock, next dommock.Mock, present dto.PresentFields, fromMCP bool) (*dommock.Mock, error)
	Delete(ctx context.Context, id string) error
}

// Handler atende as rotas do servidor mock.
type Handler struct {
	svc        MockService
	code       CodeService
	inspection InspectionService
	log        *slog.Logger
	lifecycle  *handler.Lifecycle
	heartbeat  time.Duration
}

// NewHandler devolve o handler HTTP sobre os serviços de mock e código.
func NewHandler(svc MockService, code CodeService, log *slog.Logger) *Handler {
	insp, _ := svc.(InspectionService)
	return &Handler{svc: svc, code: code, inspection: insp, log: log, heartbeat: defaultInspectionHeartbeat}
}

// WithLifecycle configura o ciclo de vida e o intervalo de batimento para o
// stream SSE do inspetor ao vivo.
func (h *Handler) WithLifecycle(lifecycle *handler.Lifecycle, heartbeat time.Duration) *Handler {
	h.lifecycle = lifecycle
	if heartbeat > 0 {
		h.heartbeat = heartbeat
	}
	return h
}

// ListServers atende GET /api/mock: a visão geral, uma linha por coleção
// com mock configurado.
func (h *Handler) ListServers(w http.ResponseWriter, r *http.Request) {
	servers, err := h.svc.ListServers(r.Context())
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, servers)
}

// GetCollection atende GET /api/collections/{id}/mock.
func (h *Handler) GetCollection(w http.ResponseWriter, r *http.Request) {
	payload, err := h.svc.GetCollection(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, payload)
}

// UpdateCollection atende PUT /api/collections/{id}/mock: liga, desliga,
// troca a porta ou o estado inicial do servidor de mock da coleção.
func (h *Handler) UpdateCollection(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// Busca antes de ler o corpo para devolver 404 imediato e reaproveitar a
	// configuração atual ao mesclar o PUT parcial.
	current, err := h.svc.GetConfig(r.Context(), id)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	cfg := httpdto.MockConfigFromDomain(current)
	if err := handler.Decode(w, r, &cfg); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	payload, err := h.svc.UpdateCollection(r.Context(), id, current, httpdto.MockConfigToDomain(cfg), handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, payload)
}

// List atende GET /api/collections/{id}/mocks.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	mocks, err := h.svc.List(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.MocksFromDomain(mocks))
}

// Create atende POST /api/collections/{id}/mocks.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	// Parte dos padrões para que campos omitidos no corpo preservem o default.
	m := httpdto.MockFromDomain(new(h.svc.New()))
	if err := handler.Decode(w, r, m); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	created, err := h.svc.Create(r.Context(), r.PathValue("id"), httpdto.MockToDomain(*m), handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusCreated, httpdto.MockFromDomain(created))
}

// GetByID atende GET /api/mocks/{id}.
func (h *Handler) GetByID(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.GetByID(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.MockFromDomain(m))
}

// UpdateByID atende PUT /api/mocks/{id}, aplicando apenas os campos presentes
// no corpo (handler.DecodePUT e apperr.ApplyPresentFields).
func (h *Handler) UpdateByID(w http.ResponseWriter, r *http.Request) {
	// Busca e valida permissão MCP antes de ler o corpo para evitar decodificar
	// payloads que serão recusados com 404 ou 403.
	current, err := h.svc.GetByID(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	fromMCP := handler.IsMCPRequest(r)
	if err := h.svc.CheckEdit(r.Context(), current, fromMCP); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	nextDTO, present, err := handler.DecodePUT(w, r, httpdto.Mock{}, 0)
	if err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	m, err := h.svc.UpdateByID(r.Context(), current, httpdto.MockToDomain(nextDTO), present, fromMCP)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.MockFromDomain(m))
}

// Delete atende DELETE /api/mocks/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
