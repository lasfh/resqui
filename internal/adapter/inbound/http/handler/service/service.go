// Package service expõe os handlers HTTP dos serviços em contêiner e seu
// console SSE (console.go). Clientes MCP recebem 403 e processos sem gerente
// recebem 503; em rotas com corpo, a verificação de MCP precede a leitura.
package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	svcservice "github.com/lasfh/resqui/internal/application/service"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
)

// MaxBodyBytes é o teto de criação e atualização de serviços: comporta
// domsvc.MaxServiceBytes (8 MiB) considerando o overhead de escape JSON.
const MaxBodyBytes = 4 * domsvc.MaxServiceBytes

// ContainerService é o contrato do serviço para cadastro e ações.
type ContainerService interface {
	CheckClient(ctx context.Context, fromMCP bool) error
	ListPresets(ctx context.Context, fromMCP bool) ([]domsvc.ServicePreset, error)
	InspectImage(ctx context.Context, ref string, fromMCP bool) (domsvc.ServiceImageInfo, error)
	ListImages(ctx context.Context, fromMCP bool) ([]string, error)
	List(ctx context.Context, collectionID string, fromMCP bool) ([]dto.ServiceWithStatus, error)
	Create(ctx context.Context, collectionID string, svc domsvc.MockService, fromMCP bool) (dto.ServiceWithStatus, error)
	Get(ctx context.Context, id string, fromMCP bool) (dto.ServiceWithStatus, error)
	Update(ctx context.Context, id string, svc domsvc.MockService, fromMCP bool) (dto.ServiceWithStatus, error)
	Delete(ctx context.Context, id string, fromMCP bool) error
	Approve(ctx context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error)
	Start(ctx context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error)
	Stop(ctx context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error)
	Restart(ctx context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error)
	PullImage(ctx context.Context, id string, req dto.PullRequest, fromMCP bool) (dto.ServiceStateResponse, error)
	CancelPull(ctx context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error)
}

type Handler struct {
	svc       ContainerService
	console   ConsoleService
	log       *slog.Logger
	lifecycle *handler.Lifecycle
	heartbeat time.Duration
}

// NewHandler devolve o handler HTTP sobre os serviços de cadastro e console.
// lifecycle encerra streams SSE no shutdown (nil nunca encerra); heartbeat <= 0
// usa defaultConsoleHeartbeat.
func NewHandler(svc ContainerService, console ConsoleService, log *slog.Logger, lifecycle *handler.Lifecycle, heartbeat time.Duration) *Handler {
	if heartbeat <= 0 {
		heartbeat = defaultConsoleHeartbeat
	}
	return &Handler{svc: svc, console: console, log: log, lifecycle: lifecycle, heartbeat: heartbeat}
}

// fail responde NoEngineResponse com 200 (estado do motor) e ActionError com corpo
// próprio (motivo localizado e estado); demais erros delegam para handler.Fail.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var noEngine *svcservice.NoEngineError
	var action *svcservice.ActionError
	switch {
	case errors.As(err, &noEngine):
		handler.WriteJSON(w, http.StatusOK, dto.NoEngineResponse{Engine: noEngine.Engine})
	case errors.As(err, &action):
		l := handler.LocalizeResponse(w, r)
		handler.WriteJSON(w, handler.StatusFor(apperr.KindOf(err)), dto.ServiceConflict{Error: action.Reason(l), State: action.State})
	default:
		handler.Fail(w, r, h.log, err)
	}
}

// ListPresets atende GET /api/services/presets.
func (h *Handler) ListPresets(w http.ResponseWriter, r *http.Request) {
	presets, err := h.svc.ListPresets(r.Context(), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.ServicePresetsFromDomain(presets))
}

// InspectImage atende GET /api/services/image?ref= (retorna {"engine": status} sem motor).
func (h *Handler) InspectImage(w http.ResponseWriter, r *http.Request) {
	info, err := h.svc.InspectImage(r.Context(), r.URL.Query().Get("ref"), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.ServiceImageInfoFromDomain(info))
}

// ListImages atende GET /api/services/images (retorna {"engine": status} sem motor).
func (h *Handler) ListImages(w http.ResponseWriter, r *http.Request) {
	images, err := h.svc.ListImages(r.Context(), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, images)
}

// List atende GET /api/collections/{id}/services (sem conteúdo de arquivos nem segredos).
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	services, err := h.svc.List(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, services)
}

// Create atende POST /api/collections/{id}/services e responde 201 com serviço e estado.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	// Recusa o cliente MCP antes de ler o corpo.
	fromMCP := handler.IsMCPRequest(r)
	if err := h.svc.CheckClient(r.Context(), fromMCP); err != nil {
		h.fail(w, r, err)
		return
	}
	var svc httpdto.MockService
	if err := handler.DecodeLimit(w, r, &svc, MaxBodyBytes); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	created, err := h.svc.Create(r.Context(), r.PathValue("id"), httpdto.MockServiceToDomain(svc), fromMCP)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusCreated, created)
}

// Get atende GET /api/services/{id} com arquivos, segredos e estado.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	svc, err := h.svc.Get(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, svc)
}

// Update atende PUT /api/services/{id} gravando o serviço completo.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	// Recusa o cliente MCP antes de ler o corpo.
	fromMCP := handler.IsMCPRequest(r)
	if err := h.svc.CheckClient(r.Context(), fromMCP); err != nil {
		h.fail(w, r, err)
		return
	}
	var svc httpdto.MockService
	if err := handler.DecodeLimit(w, r, &svc, MaxBodyBytes); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	saved, err := h.svc.Update(r.Context(), r.PathValue("id"), httpdto.MockServiceToDomain(svc), fromMCP)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, saved)
}

// Delete atende DELETE /api/services/{id}: para o serviço, limpa as imagens
// dele e o apaga (204).
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r)); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Approve atende POST /api/services/{id}/approve e responde 200 com o estado
// mesmo se não puder subir agora.
func (h *Handler) Approve(w http.ResponseWriter, r *http.Request) {
	state, err := h.svc.Approve(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, state)
}

// Start atende POST /api/services/{id}/start (409 para não aprovado/agente;
// 200 com estado port-off se a porta estiver desligada).
func (h *Handler) Start(w http.ResponseWriter, r *http.Request) {
	state, err := h.svc.Start(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, state)
}

// Stop atende POST /api/services/{id}/stop: desliga o serviço e o para.
func (h *Handler) Stop(w http.ResponseWriter, r *http.Request) {
	state, err := h.svc.Stop(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, state)
}

// Restart atende POST /api/services/{id}/restart: para e sobe o serviço, sem
// mexer em ligado.
func (h *Handler) Restart(w http.ResponseWriter, r *http.Request) {
	state, err := h.svc.Restart(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, state)
}

// PullImage atende POST /api/services/{id}/pull e responde 202; o progresso sai no console.
func (h *Handler) PullImage(w http.ResponseWriter, r *http.Request) {
	// Recusa o cliente MCP antes de ler o corpo.
	fromMCP := handler.IsMCPRequest(r)
	if err := h.svc.CheckClient(r.Context(), fromMCP); err != nil {
		h.fail(w, r, err)
		return
	}
	var req dto.PullRequest
	if err := handler.Decode(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	state, err := h.svc.PullImage(r.Context(), r.PathValue("id"), req, fromMCP)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusAccepted, state)
}

// CancelPull atende POST /api/services/{id}/pull/cancel: cancela o download
// em curso do serviço.
func (h *Handler) CancelPull(w http.ResponseWriter, r *http.Request) {
	state, err := h.svc.CancelPull(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, state)
}
