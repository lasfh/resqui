// Package ai contém os handlers HTTP da integração com provedores de IA:
// configuração (ai.go), geração de mocks em SSE (generate.go), geração de corpo
// (body.go) e histórico de chat (chat.go).
//
// O cliente MCP recebe 403 em todas as rotas antes da leitura do corpo. Falhas
// da IA (svcai.Error) retornam no formato httpdto.AIError; demais erros seguem
// handler.Fail.
package ai

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	svcai "github.com/lasfh/resqui/internal/application/ai"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// AIService é o contrato de configuração da IA consumido por este handler.
type AIService interface {
	CheckClient(ctx context.Context, fromMCP bool) error
	Get(ctx context.Context, fromMCP bool) (ai.AIStatus, error)
	Update(ctx context.Context, body ai.AISettingsUpdate, fromMCP bool) (ai.AIStatus, error)
	SaveKey(ctx context.Context, body ai.AIKeyUpdate, fromMCP bool) (ai.AIStatus, error)
	DeleteKey(ctx context.Context, provider string, fromMCP bool) (ai.AIStatus, error)
	ListModels(ctx context.Context, provider string, live, fromMCP bool) (ai.AIModelList, error)
	Test(ctx context.Context, provider string, fromMCP bool) (ai.AITestResult, error)
}

// Handler atende as rotas da IA.
type Handler struct {
	svc          AIService
	gen          GenerationService
	chat         ChatService
	log          *slog.Logger
	writeTimeout time.Duration
}

// NewHandler cria o handler de IA. writeTimeout <= 0 usa defaultStreamWriteTimeout.
func NewHandler(svc AIService, gen GenerationService, chat ChatService, log *slog.Logger, writeTimeout time.Duration) *Handler {
	if writeTimeout <= 0 {
		writeTimeout = defaultStreamWriteTimeout
	}
	return &Handler{svc: svc, gen: gen, chat: chat, log: log, writeTimeout: writeTimeout}
}

// fail responde svcai.Error como httpdto.AIError (localizado) e delega o
// restante a handler.Fail.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	if aiErr, ok := errors.AsType[*svcai.Error](err); ok {
		l := handler.LocalizeResponse(w, r)
		handler.WriteJSON(w, handler.StatusFor(apperr.KindOf(err)), httpdto.AIError{Error: aiErr.Reason(l), Kind: aiErr.Kind})
		return
	}
	handler.Fail(w, r, h.log, err)
}

// Get atende GET /api/ai (configuração atual sem a chave).
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Get(r.Context(), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.AIStatusFromDomain(st))
}

// Update atende PUT /api/ai. tokenRemoved só aparece quando o token do LM Studio é removido.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	// Recusa MCP antes de ler o corpo.
	fromMCP := handler.IsMCPRequest(r)
	if err := h.svc.CheckClient(r.Context(), fromMCP); err != nil {
		h.fail(w, r, err)
		return
	}
	var body httpdto.AISettingsUpdate
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	st, err := h.svc.Update(r.Context(), httpdto.AISettingsUpdateToDomain(body), fromMCP)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.AIStatusFromDomain(st))
}

// SaveKey atende PUT /api/ai/key (grava a chave sem devolvê-la na resposta).
func (h *Handler) SaveKey(w http.ResponseWriter, r *http.Request) {
	// Recusa MCP antes de ler o corpo.
	fromMCP := handler.IsMCPRequest(r)
	if err := h.svc.CheckClient(r.Context(), fromMCP); err != nil {
		h.fail(w, r, err)
		return
	}
	var body httpdto.AIKeyUpdate
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	st, err := h.svc.SaveKey(r.Context(), httpdto.AIKeyUpdateToDomain(body), fromMCP)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.AIStatusFromDomain(st))
}

// DeleteKey atende DELETE /api/ai/key?provider= (padrão: Anthropic).
func (h *Handler) DeleteKey(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.DeleteKey(r.Context(), r.URL.Query().Get("provider"), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.AIStatusFromDomain(st))
}

// ListModels atende GET /api/ai/models?provider=&live=1 (com live=1 consulta o
// provedor; sem, usa a lista guardada ou fixa).
func (h *Handler) ListModels(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := h.svc.ListModels(r.Context(), q.Get("provider"), q.Get("live") == "1", handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.AIModelListFromDomain(list))
}

// Test atende POST /api/ai/test?provider= (valida credencial e destino do provedor).
func (h *Handler) Test(w http.ResponseWriter, r *http.Request) {
	result, err := h.svc.Test(r.Context(), r.URL.Query().Get("provider"), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.AITestResultFromDomain(result))
}
