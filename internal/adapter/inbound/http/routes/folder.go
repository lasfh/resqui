package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/folder"

// registerFolder registra as rotas das pastas. As que escrevem na árvore da
// coleção passam pela trava de somente leitura (SyncGuards).
func registerFolder(mux RouteRegistrar, h *folder.Handler, guards SyncGuards) {
	mux.HandleFunc("POST /api/collections/{id}/folders", guards.Collection(h.Create))
	mux.HandleFunc("GET /api/folders/{id}", h.Get)
	mux.HandleFunc("PUT /api/folders/{id}", guards.Folder(h.Update))
	mux.HandleFunc("DELETE /api/folders/{id}", guards.Folder(h.Delete))
	mux.HandleFunc("POST /api/folders/{id}/move", guards.Folder(h.Move))
}
