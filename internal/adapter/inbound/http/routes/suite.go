package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/suite"

// registerSuite registra a rota da rodada de coleção.
func registerSuite(mux RouteRegistrar, h *suite.Handler) {
	mux.HandleFunc("POST /api/collections/{id}/run", h.Run)
}
