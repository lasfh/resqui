package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/benchmark"

// registerBenchmark registra a rota de mini benchmark / teste de carga.
func registerBenchmark(mux RouteRegistrar, h *benchmark.Handler) {
	mux.HandleFunc("POST /api/benchmark", h.Run)
}
