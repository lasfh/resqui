package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/globals"

// registerGlobals registra as rotas das variáveis globais, que valem para
// todas as coleções.
func registerGlobals(mux RouteRegistrar, h *globals.Handler) {
	mux.HandleFunc("GET /api/globals", h.Get)
	mux.HandleFunc("PUT /api/globals", h.Update)
	mux.HandleFunc("PATCH /api/globals/variables", h.PatchVariables)
}
