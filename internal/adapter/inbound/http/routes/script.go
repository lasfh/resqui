package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/script"

// registerScript registra as rotas de scripts e variáveis dinâmicas: o que a
// interface consulta enquanto se edita.
func registerScript(mux RouteRegistrar, h *script.Handler) {
	mux.HandleFunc("POST /api/scripts/check", h.Check)
	mux.HandleFunc("GET /api/variables/dynamic", h.DynamicVariables)
}
