// Package cookie contém os handlers HTTP do cookie jar de uma coleção.
package cookie

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// CookieService é o contrato consumido pelo handler de cookies.
type CookieService interface {
	List(ctx context.Context, collectionID string) ([]execution.JarCookie, error)
	Clear(ctx context.Context, collectionID string) error
	Remove(ctx context.Context, collectionID string, target execution.JarCookie) error
}

// Handler atende as rotas dos cookies guardados.
type Handler struct {
	svc CookieService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc CookieService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// List atende GET /api/collections/{id}/cookies.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	cookies, err := h.svc.List(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.JarCookiesFromDomain(cookies))
}

// Clear atende DELETE /api/collections/{id}/cookies.
func (h *Handler) Clear(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Clear(r.Context(), r.PathValue("id")); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Remove atende POST /api/collections/{id}/cookies/remove. Usa POST com corpo
// JSON porque paths como "/" ou "/api/v1" não cabem em um segmento de rota.
func (h *Handler) Remove(w http.ResponseWriter, r *http.Request) {
	var target httpdto.JarCookie
	if err := handler.Decode(w, r, &target); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	domainTarget := execution.JarCookie{
		Domain: target.Domain, Path: target.Path, Name: target.Name,
		Value: target.Value, HostOnly: target.HostOnly, Secure: target.Secure, HTTPOnly: target.HTTPOnly,
		SameSite: target.SameSite, Expires: target.Expires, UpdatedAt: target.UpdatedAt,
	}
	if err := h.svc.Remove(r.Context(), r.PathValue("id"), domainTarget); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
