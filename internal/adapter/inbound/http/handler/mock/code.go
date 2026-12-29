package mock

import (
	"context"
	"errors"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// CodeService é o contrato do serviço para rotas exclusivas de mock com código.
type CodeService interface {
	CheckTryClient(ctx context.Context, fromMCP bool) error
	TryCode(ctx context.Context, collectionID string, body dommock.MockTryRequest, fromMCP bool) (dommock.MockTryResult, error)
	GetState(ctx context.Context, collectionID string) (dommock.MockState, error)
	ResetState(ctx context.Context, collectionID string, fromMCP bool) (dommock.MockState, error)
}

// TryCode atende POST /api/collections/{id}/mocks/try: executa um manipulador
// uma vez. Erros do código retornam em MockTryResult com 200; clientes MCP recebem 403.
func (h *Handler) TryCode(w http.ResponseWriter, r *http.Request) {
	// Recusa o cliente MCP antes de ler o corpo.
	fromMCP := handler.IsMCPRequest(r)
	if err := h.code.CheckTryClient(r.Context(), fromMCP); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	var body httpdto.MockTryRequest
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	result, err := h.code.TryCode(r.Context(), r.PathValue("id"), httpdto.MockTryRequestToDomain(body), fromMCP)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.MockTryResultFromDomain(result))
}

// GetState atende GET /api/collections/{id}/mock/state: devolve o estado do
// mock em execução (ou o inicial se não houver worker ativo).
func (h *Handler) GetState(w http.ResponseWriter, r *http.Request) {
	state, err := h.code.GetState(r.Context(), r.PathValue("id"))
	h.writeMockState(w, r, state, err)
}

// ResetState atende POST /api/collections/{id}/mock/state/reset: restaura o
// estado inicial do mock. Não lê corpo; clientes MCP recebem 403.
func (h *Handler) ResetState(w http.ResponseWriter, r *http.Request) {
	state, err := h.code.ResetState(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r))
	h.writeMockState(w, r, state, err)
}

// writeMockState responde MockState ou erro; em UnreadableStateError inclui o
// modo de sandbox para a interface exibir mesmo sem leitura válida.
func (h *Handler) writeMockState(w http.ResponseWriter, r *http.Request, state dommock.MockState, err error) {
	var unreadable *svcmock.UnreadableStateError
	switch {
	case err == nil:
		handler.WriteJSON(w, http.StatusOK, httpdto.MockStateFromDomain(state))
	case errors.As(err, &unreadable):
		l := handler.LocalizeResponse(w, r)
		handler.WriteJSON(w, handler.StatusFor(apperr.KindOf(err)), dto.UnreadableMockState{
			Error:   i18n.Localize(apperr.UnwrapMessage(err), l),
			Sandbox: unreadable.Sandbox,
		})
	default:
		handler.Fail(w, r, h.log, err)
	}
}
