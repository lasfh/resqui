// Package auth concentra os handlers HTTP de sessão da interface, código
// descartável de abertura no navegador e ticket de uso único do WebSocket.
//
// Nenhuma resposta deste pacote é cacheável (Cache-Control: no-store) e
// nenhum segredo (token mestre, sessão, código ou ticket) é escrito em log.
package auth

import (
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	svcauth "github.com/lasfh/resqui/internal/application/auth"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	// Constantes locais para não importar middleware (regra das camadas).
	tokenHeader       = "X-Resqui-Token"
	sessionCookieName = "resqui_session"
	sessionCookiePath = "/api"
	sessionMaxAge     = 24 * 60 * 60
)

// AuthService é o que este handler usa do serviço de sessões em memória.
type AuthService interface {
	AuthRequired() bool
	AuthenticateMaster(provided string) bool
	CreateSession(kind svcauth.SessionKind) (string, error)
	ValidateCookieSession(id string) bool
	ValidateHeaderSession(id string) bool
	RevokeSession(id string)
	IssueLoginCode() (string, error)
	ExchangeLoginCode(code string) (string, bool)
	IssueWSTicket() (string, error)
	AllowAttempt(clientKey string) bool
	RecordFailure(clientKey string)
}

// Handler atende as rotas de autenticação da interface e do WebSocket.
type Handler struct {
	svc AuthService
	log *slog.Logger
}

// NewHandler cria um handler HTTP sobre svc e o logger injetado.
func NewHandler(svc AuthService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

type statusResponse struct {
	AuthRequired  bool `json:"authRequired"`
	Authenticated bool `json:"authenticated"`
}

type createSessionRequest struct {
	Token string `json:"token"`
	Mode  string `json:"mode"`
}

type createSessionResponse struct {
	Authenticated bool   `json:"authenticated"`
	SessionToken  string `json:"sessionToken,omitempty"`
}

type codeResponse struct {
	Code string `json:"code"`
}

type ticketResponse struct {
	Ticket string `json:"ticket"`
}

// Status responde se a instância exige credencial e se o chamador atual já
// possui uma sessão ou token válido.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.svc.AuthRequired() {
		handler.WriteJSON(w, http.StatusOK, statusResponse{AuthRequired: false, Authenticated: true})
		return
	}
	authenticated := false
	if hdr := r.Header.Get(tokenHeader); hdr != "" {
		authenticated = h.svc.AuthenticateMaster(hdr) || h.svc.ValidateHeaderSession(hdr)
	} else if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		authenticated = h.svc.ValidateCookieSession(c.Value)
	}
	handler.WriteJSON(w, http.StatusOK, statusResponse{AuthRequired: true, Authenticated: authenticated})
}

// CreateSession troca o token mestre por uma sessão efêmera de interface.
//
// No modo padrão ("cookie"), grava um cookie HttpOnly; SameSite=Strict e não
// devolve o identificador no JSON. No modo "token" (usado pelo processo Node
// da extensão do VS Code), devolve um sessionToken efêmero de header.
func (h *Handler) CreateSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req createSessionRequest
	if r.Body != nil {
		if err := handler.Decode(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
			handler.WriteInvalidBody(w, r, err)
			return
		}
	}
	mode := req.Mode
	if mode == "" {
		mode = "cookie"
	}
	if mode != "cookie" && mode != "token" {
		handler.WriteLocalizedError(w, r, http.StatusBadRequest,
			i18n.New("modo de sessão inválido: use \"cookie\" ou \"token\""))
		return
	}
	if !h.svc.AuthRequired() {
		handler.WriteJSON(w, http.StatusOK, createSessionResponse{Authenticated: true})
		return
	}

	ip := clientIP(r)
	if !h.svc.AllowAttempt(ip) {
		w.Header().Set("Retry-After", "60")
		handler.WriteLocalizedError(w, r, http.StatusTooManyRequests,
			i18n.New("muitas tentativas de autenticação; aguarde um minuto"))
		return
	}

	// Somente o token mestre pode criar sessões: um cookie de navegador não
	// pode se auto-elevar para um sessionToken legível por JavaScript.
	candidate := req.Token
	if candidate == "" {
		candidate = r.Header.Get(tokenHeader)
	}
	if !h.svc.AuthenticateMaster(candidate) {
		h.svc.RecordFailure(ip)
		handler.WriteLocalizedError(w, r, http.StatusUnauthorized,
			i18n.New("token de acesso inválido"))
		return
	}

	kind := svcauth.KindCookie
	if mode == "token" {
		kind = svcauth.KindHeader
	}
	sid, err := h.svc.CreateSession(kind)
	if err != nil {
		h.log.ErrorContext(r.Context(), "não foi possível criar a sessão da interface", "error", err)
		handler.WriteLocalizedError(w, r, http.StatusInternalServerError,
			i18n.New("não foi possível criar a sessão"))
		return
	}
	if mode == "cookie" {
		setSessionCookie(w, r, sid)
		handler.WriteJSON(w, http.StatusOK, createSessionResponse{Authenticated: true})
		return
	}
	handler.WriteJSON(w, http.StatusOK, createSessionResponse{Authenticated: true, SessionToken: sid})
}

// DeleteSession revoga a sessão atual (cookie e/ou header) e limpa o cookie.
func (h *Handler) DeleteSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		h.svc.RevokeSession(c.Value)
	}
	if hdr := r.Header.Get(tokenHeader); hdr != "" && !h.svc.AuthenticateMaster(hdr) {
		h.svc.RevokeSession(hdr)
	}
	clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// CreateLoginCode emite um código descartável de uso único para abrir a
// interface no navegador sem expor o token mestre na URL. Restrito ao token
// mestre (uma sessão de UI não pode emitir novos códigos).
func (h *Handler) CreateLoginCode(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.svc.AuthRequired() && !h.svc.AuthenticateMaster(r.Header.Get(tokenHeader)) {
		handler.WriteLocalizedError(w, r, http.StatusForbidden,
			i18n.New("apenas o token mestre pode gerar um código de abertura"))
		return
	}
	code, err := h.svc.IssueLoginCode()
	if err != nil {
		h.log.ErrorContext(r.Context(), "não foi possível gerar o código de abertura", "error", err)
		handler.WriteLocalizedError(w, r, http.StatusInternalServerError,
			i18n.New("não foi possível gerar o código de abertura"))
		return
	}
	handler.WriteJSON(w, http.StatusOK, codeResponse{Code: code})
}

// CreateWSTicket emite um ticket descartável de uso único para o handshake de
// /api/ws em clientes que não usam cookie (iframe do VS Code).
func (h *Handler) CreateWSTicket(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ticket, err := h.svc.IssueWSTicket()
	if err != nil {
		h.log.ErrorContext(r.Context(), "não foi possível gerar o ticket do WebSocket", "error", err)
		handler.WriteLocalizedError(w, r, http.StatusInternalServerError,
			i18n.New("não foi possível gerar o ticket do WebSocket"))
		return
	}
	handler.WriteJSON(w, http.StatusOK, ticketResponse{Ticket: ticket})
}

// Callback troca o código descartável de ?code= por um cookie HttpOnly e
// redireciona com 303 para "/", removendo o código da barra de endereços.
func (h *Handler) Callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.svc.AuthRequired() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	l := i18n.FromContext(r.Context())
	ip := clientIP(r)
	if !h.svc.AllowAttempt(ip) {
		w.Header().Set("Retry-After", "60")
		renderErrorPage(w, l, http.StatusTooManyRequests,
			i18n.T(l, "Muitas tentativas de acesso"),
			i18n.T(l, "Aguarde um minuto e abra o Resqui novamente."),
			i18n.T(l, "Ir para a tela de acesso"))
		return
	}

	sid, ok := h.svc.ExchangeLoginCode(r.URL.Query().Get("code"))
	if !ok {
		h.svc.RecordFailure(ip)
		renderErrorPage(w, l, http.StatusBadRequest,
			i18n.T(l, "Link de acesso inválido ou expirado"),
			i18n.T(l, "Este link já foi usado ou expirou. Abra a interface pelo aplicativo ou informe o token de acesso."),
			i18n.T(l, "Ir para a tela de acesso"))
		return
	}
	setSessionCookie(w, r, sid)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, sid string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sid,
		Path:     sessionCookiePath,
		MaxAge:   sessionMaxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     sessionCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// renderErrorPage devolve uma página HTML estática mínima no mesmo padrão de
// segurança do retorno de OAuth 2.0 (sem scripts, estilos externos ou moldura).
func renderErrorPage(w http.ResponseWriter, l i18n.Locale, status int, title, text, action string) {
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
<body><h1>%s</h1><p>%s</p><p><a href="/">%s</a></p></body></html>
`, html.EscapeString(string(l)), html.EscapeString(title), html.EscapeString(title), html.EscapeString(text), html.EscapeString(action))
}
