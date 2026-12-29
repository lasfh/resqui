package transfer

import (
	"net/http"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
)

// ExportCollection atende GET /api/collections/{id}/export no formato Resqui
// (padrão) ou Postman (?format=postman, com avisos em handler.WarningsHeader).
func (h *Handler) ExportCollection(w http.ResponseWriter, r *http.Request) {
	exported, err := h.svc.ExportCollection(r.Context(), r.PathValue("id"), r.URL.Query().Get("format"), handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}

	// Formato Resqui retorna o documento direto e não leva header de avisos.
	if exported.Document != nil {
		w.Header().Set("Content-Disposition", AttachmentDisposition(exported.Filename))
		w.Header().Set("Cache-Control", "no-store")
		handler.WriteJSON(w, http.StatusOK, exported.Document)
		return
	}

	handler.WriteWarnings(w, r, exported.Warnings)
	serveFile(w, exported.Filename, exported.Content)
}

// ImportCollection atende POST /api/collections/import (201). Aceita ?arquivo=
// (nome base para título/diagnóstico) e ?origem=mcp (além de handler.ClientHeader).
func (h *Handler) ImportCollection(w http.ResponseWriter, r *http.Request) {
	raw, ok := readFile(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	imported, err := h.svc.ImportCollection(r.Context(), raw, query.Get("arquivo"), query.Get("origem"), handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusCreated, imported)
}
