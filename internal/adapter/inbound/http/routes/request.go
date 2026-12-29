package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/request"

// registerRequest registra as rotas das requisições: o CRUD, mover e
// duplicar. As que escrevem na árvore da coleção passam pela trava de somente
// leitura (SyncGuards). Executar fica em run.go, e o cURL, com a geração de
// código.
func registerRequest(mux RouteRegistrar, h *request.Handler, guards SyncGuards) {
	mux.HandleFunc("POST /api/collections/{id}/requests", guards.Collection(h.Create))
	mux.HandleFunc("GET /api/requests/{id}", h.Get)
	mux.HandleFunc("PUT /api/requests/{id}", guards.Request(h.Update))
	mux.HandleFunc("DELETE /api/requests/{id}", guards.Request(h.Delete))
	mux.HandleFunc("POST /api/requests/{id}/move", guards.Request(h.Move))
	mux.HandleFunc("POST /api/requests/{id}/duplicate", guards.Request(h.Duplicate))
}
