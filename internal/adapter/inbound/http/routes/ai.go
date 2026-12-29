package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/ai"

// registerAI registra as rotas da AI: a configuração dos provedores, a
// geração de mocks e o histórico do chat de AI.
func registerAI(mux RouteRegistrar, h *ai.Handler) {
	mux.HandleFunc("GET /api/ai", h.Get)
	mux.HandleFunc("PUT /api/ai", h.Update)
	mux.HandleFunc("PUT /api/ai/key", h.SaveKey)
	mux.HandleFunc("DELETE /api/ai/key", h.DeleteKey)
	mux.HandleFunc("GET /api/ai/models", h.ListModels)
	mux.HandleFunc("POST /api/ai/test", h.Test)

	// Geração de mocks: a prévia não chama provedor de nuvem; a geração
	// responde em text/event-stream, e fechar a conexão a cancela.
	mux.HandleFunc("POST /api/collections/{id}/mocks/generate/preview", h.PreviewMockGeneration)
	mux.HandleFunc("POST /api/collections/{id}/mocks/generate", h.GenerateMocks)
	// Geração de rascunho do corpo de uma requisição a partir da spec OpenAPI/Swagger.
	mux.HandleFunc("POST /api/requests/{id}/body/generate", h.GenerateBody)

	// O histórico do chat de AI de um serviço e de um mock.
	mux.HandleFunc("GET /api/services/{id}/ai-chat", h.GetServiceChat)
	mux.HandleFunc("PUT /api/services/{id}/ai-chat", h.SaveServiceChat)
	mux.HandleFunc("DELETE /api/services/{id}/ai-chat", h.DeleteServiceChat)
	mux.HandleFunc("GET /api/mocks/{id}/ai-chat", h.GetMockChat)
	mux.HandleFunc("PUT /api/mocks/{id}/ai-chat", h.SaveMockChat)
	mux.HandleFunc("DELETE /api/mocks/{id}/ai-chat", h.DeleteMockChat)
}
