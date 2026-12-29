package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/cookie"

// registerCookie registra as rotas dos cookies guardados pelo jar, sempre
// dentro de uma coleção.
func registerCookie(mux RouteRegistrar, h *cookie.Handler) {
	mux.HandleFunc("GET /api/collections/{id}/cookies", h.List)
	mux.HandleFunc("DELETE /api/collections/{id}/cookies", h.Clear)
	mux.HandleFunc("POST /api/collections/{id}/cookies/remove", h.Remove)
}
