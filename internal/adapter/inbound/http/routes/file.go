package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/file"

// registerFile registra as rotas dos arquivos enviados no corpo das
// requisições.
func registerFile(mux RouteRegistrar, h *file.Handler) {
	mux.HandleFunc("POST /api/files", h.Upload)
	mux.HandleFunc("GET /api/files/{id}", h.Get)
}
