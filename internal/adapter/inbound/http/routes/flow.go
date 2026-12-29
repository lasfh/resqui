package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/flow"

// registerFlow registra as rotas dos fluxos: requisições encadeadas, sempre
// dentro de uma coleção.
func registerFlow(mux RouteRegistrar, h *flow.Handler) {
	mux.HandleFunc("GET /api/collections/{id}/flows", h.List)
	mux.HandleFunc("POST /api/collections/{id}/flows", h.Create)
	mux.HandleFunc("GET /api/flows/{id}", h.Get)
	mux.HandleFunc("PUT /api/flows/{id}", h.Update)
	mux.HandleFunc("DELETE /api/flows/{id}", h.Delete)
	mux.HandleFunc("POST /api/flows/{id}/run", h.Run)
}
