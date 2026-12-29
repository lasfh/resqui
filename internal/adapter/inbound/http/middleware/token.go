package middleware

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// TokenHeader carrega o token de acesso (mestre ou sessão efêmera de header).
// Um header próprio evita CSRF por completo: o navegador não o envia sozinho,
// e um pedido cross-origin com header customizado exige preflight, que é negado.
const TokenHeader = "X-Resqui-Token"

// TokenQuery permite usar a API de scripts e curl sem montar headers.
// Só aceita o token mestre, nunca sessões efêmeras de interface.
const TokenQuery = "token"

// SessionCookie é o nome do cookie HttpOnly; SameSite=Strict da interface web.
const SessionCookie = "resqui_session"

// ClientHeader é exigido em requisições HTTP autenticadas por cookie para
// reforçar a defesa contra CSRF além de SameSite=Strict.
const ClientHeader = "X-Resqui-Client"

// WSTicketQuery carrega o ticket descartável de uso único no aperto de mão de
// /api/ws em clientes que não usam cookie (iframe do VS Code).
const WSTicketQuery = "ticket"

// SessionValidator valida sessões efêmeras e tickets descartáveis sem acoplar
// o middleware ao pacote concreto de autenticação.
type SessionValidator interface {
	ValidateCookieSession(id string) bool
	ValidateHeaderSession(id string) bool
	ConsumeWSTicket(ticket string) bool
}

// NewToken gera um token de acesso aleatório: 24 bytes (192 bits) do
// crypto/rand, em base64 de URL sem preenchimento.
func NewToken() string {
	b := make([]byte, 24)
	// O Read do crypto/rand não devolve erro: se a entropia do SO estiver
	// quebrada, ele aborta o processo, que é o que se quer de um segredo.
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Auth exige o token mestre nas rotas da API. Mantido para chamadas simples e
// testes que não usam sessões efêmeras.
func Auth(token string) func(http.Handler) http.Handler {
	return AuthWithSessions(token, nil)
}

// AuthWithSessions exige credencial válida nas rotas protegidas de /api/.
//
// Ficam livres: /api/health (monitoramento), GET /api/auth/status (descoberta
// de sessão pela tela de desbloqueio) e POST /api/auth/session (login). O que
// está fora de /api/ passa direto porque cada rota tem proteção própria.
func AuthWithSessions(token string, sessions SessionValidator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if token == "" || isPublicRoute(r) {
				next.ServeHTTP(w, r)
				return
			}
			if !isAuthenticated(r, token, sessions) {
				handler.WriteLocalizedError(w, r, http.StatusUnauthorized,
					i18n.Errorf("token de acesso ausente ou inválido: envie o header %s", TokenHeader))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isPublicRoute(r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/api/") || r.Method == http.MethodOptions {
		return true
	}
	if r.URL.Path == "/api/health" {
		return true
	}
	if r.URL.Path == "/api/auth/status" && r.Method == http.MethodGet {
		return true
	}
	if r.URL.Path == "/api/auth/session" && r.Method == http.MethodPost {
		return true
	}
	return false
}

func isAuthenticated(r *http.Request, token string, sessions SessionValidator) bool {
	// Se o header veio, ele decide sozinho: header inválido não cai para query ou cookie.
	if hdr := r.Header.Get(TokenHeader); hdr != "" {
		if constantTimeEqual(hdr, token) {
			return true
		}
		return sessions != nil && sessions.ValidateHeaderSession(hdr)
	}
	if r.URL.Path == "/api/ws" {
		if ticket := r.URL.Query().Get(WSTicketQuery); ticket != "" {
			return sessions != nil && sessions.ConsumeWSTicket(ticket)
		}
	}
	// Query ?token= aceita exclusivamente o token mestre (scripts e curl).
	if q := r.URL.Query().Get(TokenQuery); q != "" {
		return constantTimeEqual(q, token)
	}
	c, err := r.Cookie(SessionCookie)
	if err != nil || c.Value == "" || sessions == nil || !sessions.ValidateCookieSession(c.Value) {
		return false
	}
	if r.URL.Path == "/api/ws" {
		// O navegador não envia headers customizados no WebSocket; a proteção
		// de origem fica no websocket.Accept do handler.
		return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	}
	// Defesa CSRF em profundidade: força preflight em chamadas cross-origin.
	return r.Header.Get(ClientHeader) == "1"
}

func constantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// ValidToken diz se o pedido traz o token de acesso: no header TokenHeader
// ou, quando o header não veio, no ?token= da URL.
//
// Sem token configurado (token vazio) nenhum pedido é válido. Desligar a
// verificação é decisão de quem chama, tomada antes: Auth deixa passar. Assim,
// quem esquecer de conferir fecha o acesso, em vez de abri-lo.
func ValidToken(r *http.Request, token string) bool {
	if token == "" {
		return false
	}
	provided := r.Header.Get(TokenHeader)
	if provided == "" {
		provided = r.URL.Query().Get(TokenQuery)
	}
	return constantTimeEqual(provided, token)
}
