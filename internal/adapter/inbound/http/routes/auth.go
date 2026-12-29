package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/auth"

// registerAuth registra as rotas de sessão da interface, código descartável
// de abertura e ticket de uso único do WebSocket.
func registerAuth(mux RouteRegistrar, h *auth.Handler) {
	mux.HandleFunc("GET /api/auth/status", h.Status)
	mux.HandleFunc("POST /api/auth/session", h.CreateSession)
	mux.HandleFunc("DELETE /api/auth/session", h.DeleteSession)
	mux.HandleFunc("POST /api/auth/code", h.CreateLoginCode)
	mux.HandleFunc("POST /api/ws/ticket", h.CreateWSTicket)
	mux.HandleFunc("GET /auth/callback", h.Callback)
}
