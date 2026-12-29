package ai

import (
	"context"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// ChatService é o contrato de histórico do chat de IA consumido por este handler.
// As rotas de serviço não exigem o gerenciador de contêineres (só acessam o banco).
type ChatService interface {
	CheckClient(ctx context.Context, fromMCP bool) error
	GetServiceChat(ctx context.Context, id string, fromMCP bool) (ai.AIChat, error)
	SaveServiceChat(ctx context.Context, id string, chat ai.AIChat, fromMCP bool) (ai.AIChat, error)
	DeleteServiceChat(ctx context.Context, id string, fromMCP bool) error
	GetMockChat(ctx context.Context, id string, fromMCP bool) (ai.AIChat, error)
	SaveMockChat(ctx context.Context, id string, chat ai.AIChat, fromMCP bool) (ai.AIChat, error)
	DeleteMockChat(ctx context.Context, id string, fromMCP bool) error
}

// GetServiceChat atende GET /api/services/{id}/ai-chat.
func (h *Handler) GetServiceChat(w http.ResponseWriter, r *http.Request) {
	h.getChat(w, r, h.chat.GetServiceChat)
}

// SaveServiceChat atende PUT /api/services/{id}/ai-chat.
func (h *Handler) SaveServiceChat(w http.ResponseWriter, r *http.Request) {
	h.saveChat(w, r, h.chat.SaveServiceChat)
}

// DeleteServiceChat atende DELETE /api/services/{id}/ai-chat.
func (h *Handler) DeleteServiceChat(w http.ResponseWriter, r *http.Request) {
	h.deleteChat(w, r, h.chat.DeleteServiceChat)
}

// GetMockChat atende GET /api/mocks/{id}/ai-chat.
func (h *Handler) GetMockChat(w http.ResponseWriter, r *http.Request) {
	h.getChat(w, r, h.chat.GetMockChat)
}

// SaveMockChat atende PUT /api/mocks/{id}/ai-chat.
func (h *Handler) SaveMockChat(w http.ResponseWriter, r *http.Request) {
	h.saveChat(w, r, h.chat.SaveMockChat)
}

// DeleteMockChat atende DELETE /api/mocks/{id}/ai-chat.
func (h *Handler) DeleteMockChat(w http.ResponseWriter, r *http.Request) {
	h.deleteChat(w, r, h.chat.DeleteMockChat)
}

func (h *Handler) getChat(w http.ResponseWriter, r *http.Request, readFn func(ctx context.Context, id string, fromMCP bool) (ai.AIChat, error)) {
	chat, err := readFn(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.AIChatFromDomain(chat))
}

// Ordem fixa: recusa MCP, leitura estrita até ai.MaxAIChatBodyBytes (mesmo se o
// dono não existir) e só então persistência/validação no serviço.
func (h *Handler) saveChat(w http.ResponseWriter, r *http.Request, saveFn func(ctx context.Context, id string, chat ai.AIChat, fromMCP bool) (ai.AIChat, error)) {
	fromMCP := handler.IsMCPRequest(r)
	if err := h.chat.CheckClient(r.Context(), fromMCP); err != nil {
		h.fail(w, r, err)
		return
	}
	var chat httpdto.AIChat
	if err := handler.DecodeLimit(w, r, &chat, ai.MaxAIChatBodyBytes); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	saved, err := saveFn(r.Context(), r.PathValue("id"), httpdto.AIChatToDomain(chat), fromMCP)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.AIChatFromDomain(saved))
}

func (h *Handler) deleteChat(w http.ResponseWriter, r *http.Request, deleteFn func(ctx context.Context, id string, fromMCP bool) error) {
	if err := deleteFn(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r)); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
