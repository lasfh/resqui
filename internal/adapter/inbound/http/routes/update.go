package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/update"

// registerUpdate registra as rotas de verificação de novas versões.
func registerUpdate(mux RouteRegistrar, h *update.Handler) {
	mux.HandleFunc("GET /api/update", h.Get)
	mux.HandleFunc("PUT /api/update", h.Set)
	mux.HandleFunc("POST /api/update/check", h.Check)
}
