package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/run"

// registerRun registra as rotas que executam uma requisição: a salva e a
// avulsa.
func registerRun(mux RouteRegistrar, h *run.Handler) {
	mux.HandleFunc("POST /api/requests/{id}/run", h.Saved)
	mux.HandleFunc("POST /api/run", h.AdHoc)
}
