// Package mcpsetup expõe os handlers HTTP para inspecionar e configurar o
// servidor MCP do Resqui nos aplicativos de IA instalados no computador.
package mcpsetup

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	dommcp "github.com/lasfh/resqui/internal/domain/mcpsetup"
)

// Service é o que este handler usa do caso de uso de configuração MCP.
type Service interface {
	Get(ctx context.Context, fromMCP bool) (dommcp.Status, error)
	Install(ctx context.Context, clientID string, readOnly, fromMCP bool) (dommcp.Status, error)
	Uninstall(ctx context.Context, clientID string, fromMCP bool) (dommcp.Status, error)
}

// Handler atende GET, POST e DELETE /api/mcp/clients*.
type Handler struct {
	svc Service
	log *slog.Logger
}

// NewHandler cria o handler HTTP sobre svc e o logger injetado.
func NewHandler(svc Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// List devolve o comando MCP do Resqui e o estado de todos os clientes suportados.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Get(r.Context(), handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, st)
}

// Install grava ou atualiza a entrada "resqui" no arquivo do cliente informado.
// Corpo vazio é aceito (usa readOnly=false).
func (h *Handler) Install(w http.ResponseWriter, r *http.Request) {
	var req dommcp.InstallRequest
	if err := handler.Decode(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	st, err := h.svc.Install(r.Context(), r.PathValue("id"), req.ReadOnly, handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, st)
}

// Uninstall remove a entrada "resqui" do arquivo do cliente informado.
func (h *Handler) Uninstall(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Uninstall(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, st)
}
