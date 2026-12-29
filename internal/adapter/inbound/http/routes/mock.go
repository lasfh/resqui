package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/mock"

// registerMock registra as rotas do servidor mock: um por coleção, e os mocks
// que cada uma serve; e depois as que só existem para o mock com código — o
// teste e o estado.
func registerMock(mux RouteRegistrar, h *mock.Handler) {
	mux.HandleFunc("GET /api/mock", h.ListServers)
	mux.HandleFunc("GET /api/collections/{id}/mock", h.GetCollection)
	mux.HandleFunc("PUT /api/collections/{id}/mock", h.UpdateCollection)
	mux.HandleFunc("GET /api/collections/{id}/mocks", h.List)
	mux.HandleFunc("POST /api/collections/{id}/mocks", h.Create)
	mux.HandleFunc("GET /api/mocks/{id}", h.GetByID)
	mux.HandleFunc("PUT /api/mocks/{id}", h.UpdateByID)
	mux.HandleFunc("DELETE /api/mocks/{id}", h.Delete)

	mux.HandleFunc("POST /api/collections/{id}/mocks/try", h.TryCode)
	mux.HandleFunc("GET /api/collections/{id}/mock/state", h.GetState)
	mux.HandleFunc("POST /api/collections/{id}/mock/state/reset", h.ResetState)
	mux.HandleFunc("GET /api/collections/{id}/mock/events", h.Events)
	mux.HandleFunc("DELETE /api/collections/{id}/mock/events", h.ClearEvents)
}
