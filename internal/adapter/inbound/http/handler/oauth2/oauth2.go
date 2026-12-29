// Package oauth2 expõe os handlers HTTP para obter, acompanhar e esquecer
// tokens OAuth 2.0. /oauth2/callback fica fora de /api porque é chamado pelo
// provedor sem o token da API e é protegido apenas pelo state
// (internal/application/oauth2).
package oauth2

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"net"
	"net/http"
	"strconv"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	svcoauth2 "github.com/lasfh/resqui/internal/application/oauth2"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// OAuth2Service é o contrato do serviço consumido pelo handler.
type OAuth2Service interface {
	Status(ctx context.Context, c dto.OAuth2Payload, callbackURL string) (dto.TokenState, error)
	Token(ctx context.Context, c dto.OAuth2Payload, callbackURL string) (dto.AcquiredToken, error)
	Forget(ctx context.Context, c dto.OAuth2Payload) error
	Pending(ctx context.Context, state string) (dto.AuthorizationStatus, error)
	Paste(ctx context.Context, state, rawURL string) (dto.AuthorizationStatus, error)
	Callback(ctx context.Context, state, rawURL string) (svcoauth2.CallbackOutcome, error)
}

// Handler atende as rotas de OAuth 2.0.
type Handler struct {
	svc OAuth2Service
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc OAuth2Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// oauthCallbackURL monta a URL de callback com o IP e a porta da escuta TCP. Em
// loopback IPv4 força 127.0.0.1 para atender a RFC 8252 §7.3 (app nativo).
func oauthCallbackURL(r *http.Request) string {
	host := r.Host
	if tcp, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
		ip := tcp.IP.String()
		if tcp.IP.To4() != nil && (tcp.IP.IsLoopback() || tcp.IP.IsUnspecified()) {
			ip = "127.0.0.1"
		}
		host = net.JoinHostPort(ip, strconv.Itoa(tcp.Port))
	}
	return "http://" + host + "/oauth2/callback"
}

// Status atende POST /api/oauth2/token/status sem acessar a rede.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	var c dto.OAuth2Payload
	if err := handler.Decode(w, r, &c); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	state, err := h.svc.Status(r.Context(), c, oauthCallbackURL(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, state)
}

// Token atende POST /api/oauth2/token: retorna o token pronto ou a URL e o
// state do fluxo no navegador, usando oauthCallbackURL quando não há redirect_uri.
func (h *Handler) Token(w http.ResponseWriter, r *http.Request) {
	var c dto.OAuth2Payload
	if err := handler.Decode(w, r, &c); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	acquired, err := h.svc.Token(r.Context(), c, oauthCallbackURL(r))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, acquired)
}

// Forget atende DELETE /api/oauth2/token e apaga o token em cache para a configuração.
func (h *Handler) Forget(w http.ResponseWriter, r *http.Request) {
	var c dto.OAuth2Payload
	if err := handler.Decode(w, r, &c); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	if err := h.svc.Forget(r.Context(), c); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Pending atende GET /api/oauth2/pending/{state}.
func (h *Handler) Pending(w http.ResponseWriter, r *http.Request) {
	status, err := h.svc.Pending(r.Context(), r.PathValue("state"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, status)
}

// Paste atende POST /api/oauth2/pending/{state}/paste como alternativa ao callback automático.
func (h *Handler) Paste(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	status, err := h.svc.Paste(r.Context(), r.PathValue("state"), body.URL)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, status)
}

// Callback atende GET /oauth2/callback (fora de /api, protegido apenas pelo state).
// Responde uma página fixa com CSP restritiva sem ecoar parâmetros da URL
// (como error_description, que vem de terceiros).
func (h *Handler) Callback(w http.ResponseWriter, r *http.Request) {
	l := i18n.FromContext(r.Context())
	outcome, err := h.svc.Callback(r.Context(), r.URL.Query().Get("state"), r.URL.String())
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	switch outcome {
	case svcoauth2.OutcomeIncomplete:
		writeCallbackPage(w, l, http.StatusBadRequest, i18n.T(l, "Retorno incompleto"),
			i18n.T(l, "O provedor não mandou o código de autorização. Copie a URL desta página e cole-a no Resqui para concluir."))
	case svcoauth2.OutcomeFailed:
		writeCallbackPage(w, l, http.StatusBadGateway, i18n.T(l, "A autorização não foi concluída"),
			i18n.T(l, "O Resqui não conseguiu obter o token. Volte ao Resqui para ver o motivo."))
	case svcoauth2.OutcomeCompleted:
		writeCallbackPage(w, l, http.StatusOK, i18n.T(l, "Autorização concluída"),
			i18n.T(l, "O token foi guardado no Resqui. Pode fechar esta aba e voltar ao aplicativo."))
	default:
		// Trata desfechos desconhecidos como recusa (fail-closed).
		writeCallbackPage(w, l, http.StatusBadRequest, i18n.T(l, "Autorização não reconhecida"),
			i18n.T(l, "Este retorno não corresponde a nenhuma autorização em andamento, ou ela já foi usada ou expirou. Volte ao Resqui e peça o token de novo."))
	}
}

// writeCallbackPage escreve a página fixa de retorno com escape defensivo e CSP restritiva.
func writeCallbackPage(w http.ResponseWriter, l i18n.Locale, status int, title, text string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Language", string(l))
	h.Add("Vary", "Accept-Language")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="%s"><head><meta charset="utf-8"><title>Resqui — %s</title></head>
<body><h1>%s</h1><p>%s</p></body></html>
`, html.EscapeString(string(l)), html.EscapeString(title), html.EscapeString(title), html.EscapeString(text))
}
