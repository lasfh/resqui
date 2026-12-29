// Package script expõe os handlers HTTP de validação de sintaxe de scripts e
// listagem de variáveis dinâmicas.
package script

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
)

// ScriptService é o contrato do serviço consumido pelo handler.
type ScriptService interface {
	Check(ctx context.Context, code string) (dto.CheckResult, error)
	DynamicVariables(ctx context.Context) ([]string, error)
}

// Handler atende as rotas de scripts e variáveis dinâmicas.
type Handler struct {
	svc ScriptService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc ScriptService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Check atende POST /api/scripts/check: valida sintaxe sem executar. Erros de
// sintaxe retornam 200 com ok=false; apenas scripts acima do teto do sandbox
// retornam 413.
func (h *Handler) Check(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	result, err := h.svc.Check(r.Context(), body.Code)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, result)
}

// DynamicVariables atende GET /api/variables/dynamic com as variáveis
// dinâmicas suportadas pela expansão ({{$guid}}, {{$timestamp}}...).
func (h *Handler) DynamicVariables(w http.ResponseWriter, r *http.Request) {
	names, err := h.svc.DynamicVariables(r.Context())
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string][]string{"names": names})
}
