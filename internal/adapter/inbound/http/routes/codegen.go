package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/codegen"

// registerCodegen registra as rotas de geração de código e do cURL de uma
// requisição salva.
func registerCodegen(mux RouteRegistrar, h *codegen.Handler) {
	mux.HandleFunc("POST /api/requests/{id}/curl", h.ExportCurl)

	mux.HandleFunc("GET /api/codegen/targets", h.Targets)
	mux.HandleFunc("POST /api/codegen", h.Generate)
}
