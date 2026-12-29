package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/transfer"

// registerTransfer registra as rotas de importação e de exportação: a
// coleção inteira, detectar o que um arquivo é, ler um comando cURL, e os
// ambientes e as globais do Postman. As de código gerado e as de exemplos
// ficam com os recursos delas (codegen.go e example.go).
func registerTransfer(mux RouteRegistrar, h *transfer.Handler) {
	mux.HandleFunc("GET /api/collections/{id}/export", h.ExportCollection)
	mux.HandleFunc("POST /api/collections/import", h.ImportCollection)

	mux.HandleFunc("POST /api/import/detect", h.DetectImport)
	mux.HandleFunc("POST /api/import/curl", h.ImportCurl)
	mux.HandleFunc("POST /api/collections/{id}/environments/import", h.ImportEnvironment)
	mux.HandleFunc("GET /api/environments/{id}/export", h.ExportEnvironment)
	mux.HandleFunc("POST /api/globals/import", h.ImportGlobals)
	mux.HandleFunc("GET /api/globals/export", h.ExportGlobals)
}
