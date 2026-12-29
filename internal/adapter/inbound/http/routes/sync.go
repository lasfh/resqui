package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/sync"

// registerSync registra as rotas da coleção sincronizada com um
// arquivo. As rotas que escrevem na árvore de uma coleção passam pela trava
// de somente leitura (SyncGuards), que recusa a sincronizada; as demais
// (variáveis, ambientes, fluxos, mocks, execução) continuam valendo para ela.
func registerSync(mux RouteRegistrar, h *sync.Handler) {
	mux.HandleFunc("POST /api/collections/sync", h.Sync)
	mux.HandleFunc("DELETE /api/collections/{id}/source", h.Unlink)
}
