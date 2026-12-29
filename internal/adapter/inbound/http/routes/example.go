package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/example"

// registerExample registra as rotas dos exemplos de uma requisição. As que
// mexem na lista de exemplos passam pela trava de somente leitura (SyncGuards).
func registerExample(mux RouteRegistrar, h *example.Handler, guards SyncGuards) {
	mux.HandleFunc("POST /api/requests/{id}/examples", guards.Request(h.Create))
	mux.HandleFunc("PUT /api/requests/{id}/examples/{eid}", guards.Request(h.Update))
	mux.HandleFunc("DELETE /api/requests/{id}/examples/{eid}", guards.Request(h.Delete))
	mux.HandleFunc("POST /api/requests/{id}/examples/{eid}/mock", h.CreateMock)
}
