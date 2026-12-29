package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/workspace"

// registerWorkspace registra as rotas da bancada de trabalho: as abas abertas
// na interface.
func registerWorkspace(mux RouteRegistrar, h *workspace.Handler) {
	mux.HandleFunc("GET /api/workspace", h.Get)
	mux.HandleFunc("PUT /api/workspace", h.Update)
}
