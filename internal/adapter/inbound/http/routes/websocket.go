package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/websocket"

// registerWebsocket registra a sessão de WebSocket: a interface conecta aqui
// e o resqui liga no destino.
func registerWebsocket(mux RouteRegistrar, h *websocket.Handler) {
	mux.HandleFunc("GET /api/ws", h.Proxy)
}
