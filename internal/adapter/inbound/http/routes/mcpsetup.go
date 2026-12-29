package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/mcpsetup"

// registerMCPSetup registra as rotas de configuração automática do servidor
// MCP nos aplicativos de AI instalados no computador.
func registerMCPSetup(mux RouteRegistrar, h *mcpsetup.Handler) {
	mux.HandleFunc("GET /api/mcp/clients", h.List)
	mux.HandleFunc("POST /api/mcp/clients/{id}", h.Install)
	mux.HandleFunc("DELETE /api/mcp/clients/{id}", h.Uninstall)
}
