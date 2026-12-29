package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/history"

// registerHistory registra as rotas do histórico.
func registerHistory(mux RouteRegistrar, h *history.Handler) {
	mux.HandleFunc("GET /api/history", h.List)
	mux.HandleFunc("DELETE /api/history", h.Clear)
}
