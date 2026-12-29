package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/network"

// registerNetwork registra as rotas de acesso na rede local e de transporte
// (proxy, CA customizada e mTLS).
func registerNetwork(mux RouteRegistrar, h *network.Handler) {
	mux.HandleFunc("GET /api/network", h.Get)
	mux.HandleFunc("PUT /api/network", h.Set)
	mux.HandleFunc("GET /api/network/transport", h.GetTransport)
	mux.HandleFunc("PUT /api/network/transport", h.SetTransport)
}
