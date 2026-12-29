// Package globals contém os handlers HTTP das variáveis globais.
package globals

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// GlobalsService é o contrato consumido pelo handler de globais.
type GlobalsService interface {
	Get(ctx context.Context) (environment.Globals, error)
	Update(ctx context.Context, body dto.GlobalsPayload, present dto.PresentFields) (environment.Globals, error)
	PatchVariables(ctx context.Context, vars []shared.VariablePatch, fromMCP bool) (dto.VariablesMergeResponse, error)
}

// Handler atende as rotas das variáveis globais.
type Handler struct {
	svc GlobalsService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc GlobalsService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Get atende GET /api/globals.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	g, err := h.svc.Get(r.Context())
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.GlobalsFromDomain(g))
}

// Update atende PUT /api/globals usando handler.DecodeJSONFields para que o
// serviço ignore a atualização quando "variables" estiver ausente.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	var body dto.GlobalsPayload
	present, err := handler.DecodeJSONFields(w, r, &body)
	if err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	g, err := h.svc.Update(r.Context(), body, present)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.GlobalsFromDomain(g))
}

// PatchVariables atende PATCH /api/globals/variables.
func (h *Handler) PatchVariables(w http.ResponseWriter, r *http.Request) {
	var body dto.VariablesPatchPayload
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	resp, err := h.svc.PatchVariables(r.Context(), body.Variables, handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, resp)
}
