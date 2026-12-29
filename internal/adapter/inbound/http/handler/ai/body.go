package ai

import (
	"errors"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	svcai "github.com/lasfh/resqui/internal/application/ai"
)

// GenerateBody atende POST /api/requests/{id}/body/generate: gera um rascunho
// de corpo OpenAPI/Swagger sem gravar na árvore.
func (h *Handler) GenerateBody(w http.ResponseWriter, r *http.Request) {
	// Recusa MCP antes de ler o corpo.
	fromMCP := handler.IsMCPRequest(r)
	if err := h.gen.CheckClient(r.Context(), fromMCP); err != nil {
		h.fail(w, r, err)
		return
	}
	var body httpdto.BodyGenerationRequest
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	res, err := h.gen.GenerateBody(r.Context(), r.PathValue("id"), httpdto.BodyGenerationRequestToDomain(body), fromMCP)
	if _, aborted := errors.AsType[*svcai.AbortedError](err); aborted {
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.BodyGenerationResultFromDomain(res))
}
