package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/environment"

// registerEnvironment registra as rotas dos ambientes, sempre dentro de uma
// coleção, com o PATCH das variáveis.
func registerEnvironment(mux RouteRegistrar, h *environment.Handler) {
	mux.HandleFunc("GET /api/collections/{id}/environments", h.List)
	mux.HandleFunc("POST /api/collections/{id}/environments", h.Create)
	mux.HandleFunc("GET /api/environments/{id}", h.Get)
	mux.HandleFunc("PUT /api/environments/{id}", h.Update)
	mux.HandleFunc("DELETE /api/environments/{id}", h.Delete)
	mux.HandleFunc("PATCH /api/environments/{id}/variables", h.PatchVariables)
}
