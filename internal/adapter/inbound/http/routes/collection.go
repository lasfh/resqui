package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/collection"

// registerCollection registra as rotas das coleções: o CRUD, a árvore, o
// PATCH das variáveis e a confiança.
func registerCollection(mux RouteRegistrar, h *collection.Handler) {
	mux.HandleFunc("GET /api/collections", h.List)
	mux.HandleFunc("POST /api/collections", h.Create)
	mux.HandleFunc("GET /api/collections/{id}", h.Get)
	mux.HandleFunc("PUT /api/collections/{id}", h.Update) // trava própria: só nome, descrição e auth
	mux.HandleFunc("DELETE /api/collections/{id}", h.Delete)
	mux.HandleFunc("GET /api/collections/{id}/tree", h.Tree)
	mux.HandleFunc("PATCH /api/collections/{id}/variables", h.PatchVariables)
	mux.HandleFunc("POST /api/collections/{id}/trust", h.Trust)
}
