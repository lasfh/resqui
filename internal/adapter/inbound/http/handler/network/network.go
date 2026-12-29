// Package network expõe os handlers HTTP de consulta e alteração da exposição
// na rede.
package network

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	domnet "github.com/lasfh/resqui/internal/domain/network"
)

// NetworkService é o que este handler usa do serviço de acesso na rede.
type NetworkService interface {
	Get(ctx context.Context) domnet.Status
	Set(ctx context.Context, allowLAN, fromMCP bool) (domnet.Status, error)
	GetTransport(ctx context.Context, fromMCP bool) (domnet.TransportSettings, error)
	SetTransport(ctx context.Context, cfg domnet.TransportSettings, fromMCP bool) (domnet.TransportSettings, error)
}

// Handler atende GET e PUT /api/network.
type Handler struct {
	svc NetworkService
	log *slog.Logger
}

// NewHandler cria um handler HTTP sobre svc e o logger injetado.
func NewHandler(svc NetworkService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Get devolve o estado efetivo da exposição na rede.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	handler.WriteJSON(w, http.StatusOK, h.svc.Get(r.Context()))
}

// Set atualiza a exposição na rede. O handler só traduz os dados HTTP e delega
// as verificações (MCP e modo gerenciado) ao serviço.
func (h *Handler) Set(w http.ResponseWriter, r *http.Request) {
	var req domnet.Settings
	if err := handler.Decode(w, r, &req); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	status, err := h.svc.Set(r.Context(), req.AllowLAN, handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	if !req.AllowLAN {
		// Fecha esta conexão após a resposta para que, mesmo se a opção for
		// desligada por uma aba aberta via IP de rede, ela não fique viva.
		w.Header().Set("Connection", "close")
	}
	handler.WriteJSON(w, http.StatusOK, status)
}

// GetTransport devolve as configurações globais de proxy, CA extra e mTLS.
func (h *Handler) GetTransport(w http.ResponseWriter, r *http.Request) {
	cfg, err := h.svc.GetTransport(r.Context(), handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, cfg)
}

// SetTransport valida e salva as configurações globais de proxy, CA extra e mTLS.
func (h *Handler) SetTransport(w http.ResponseWriter, r *http.Request) {
	var req domnet.TransportSettings
	if err := handler.Decode(w, r, &req); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	cfg, err := h.svc.SetTransport(r.Context(), req, handler.IsMCPRequest(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, cfg)
}
