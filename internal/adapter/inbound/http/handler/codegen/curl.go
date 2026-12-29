package codegen

import (
	"net/http"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
)

// ExportCurl atende a rota legada POST /api/requests/{id}/curl usando a mesma
// resolução e geração do alvo curl de POST /api/codegen.
func (h *Handler) ExportCurl(w http.ResponseWriter, r *http.Request) {
	// Busca antes de ler o corpo para devolver 404 mesmo com corpo inválido.
	saved, err := h.svc.GetRequest(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}

	// Corpo opcional: só lê quando Content-Length > 0.
	var payload dto.RunPayload
	if r.ContentLength > 0 {
		if err := handler.Decode(w, r, &payload); err != nil {
			handler.WriteInvalidBody(w, r, err)
			return
		}
	}
	exported, err := h.svc.ExportCurl(r.Context(), saved, payload)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, exported)
}
