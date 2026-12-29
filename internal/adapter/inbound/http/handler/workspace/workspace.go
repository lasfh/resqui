// Package workspace expõe os handlers HTTP para ler e substituir o estado da
// bancada (/api/workspace).
package workspace

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	domws "github.com/lasfh/resqui/internal/domain/workspace"
)

// WorkspaceService é o contrato do serviço consumido pelo handler.
type WorkspaceService interface {
	Get(ctx context.Context) (domws.Workspace, error)
	Save(ctx context.Context, ws domws.Workspace) (domws.Workspace, error)
}

// Handler atende as rotas da bancada.
type Handler struct {
	svc WorkspaceService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc WorkspaceService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Get atende GET /api/workspace.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	ws, err := h.svc.Get(r.Context())
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.WorkspaceFromDomain(ws))
}

// Update atende PUT /api/workspace substituindo a bancada inteira.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	// Não carrega o estado anterior para evitar ressuscitar abas fechadas.
	var ws httpdto.Workspace
	if err := handler.Decode(w, r, &ws); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	saved, err := h.svc.Save(r.Context(), httpdto.WorkspaceToDomain(ws))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.WorkspaceFromDomain(saved))
}
