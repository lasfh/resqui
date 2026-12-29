package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/service"

// registerService registra as rotas dos serviços em contêiner.
func registerService(mux RouteRegistrar, h *service.Handler) {
	mux.HandleFunc("GET /api/services/presets", h.ListPresets)
	mux.HandleFunc("GET /api/services/image", h.InspectImage)
	mux.HandleFunc("GET /api/services/images", h.ListImages)
	mux.HandleFunc("GET /api/collections/{id}/services", h.List)
	mux.HandleFunc("POST /api/collections/{id}/services", h.Create)
	mux.HandleFunc("GET /api/services/{id}", h.Get)
	mux.HandleFunc("PUT /api/services/{id}", h.Update)
	mux.HandleFunc("DELETE /api/services/{id}", h.Delete)
	mux.HandleFunc("POST /api/services/{id}/approve", h.Approve)
	mux.HandleFunc("POST /api/services/{id}/start", h.Start)
	mux.HandleFunc("POST /api/services/{id}/stop", h.Stop)
	mux.HandleFunc("POST /api/services/{id}/restart", h.Restart)
	mux.HandleFunc("POST /api/services/{id}/pull", h.PullImage)
	mux.HandleFunc("POST /api/services/{id}/pull/cancel", h.CancelPull)
	mux.HandleFunc("GET /api/services/{id}/events", h.Events)
}
