package middleware

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// testSecret é o token dos testes; não vale fora daqui.
const testSecret = "segredo-de-teste"

// O token protege as rotas de /api/: vale pelo header ou, sem header, pelo
// ?token=; sem ele, ou com outro, a resposta é 401 e o pedido não chega à
// rota.
func TestAuthRequiresTokenOnAPI(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		header string
		allow  bool
	}{
		{"sem token", http.MethodGet, "/api/collections", "", false},
		{"token errado", http.MethodGet, "/api/collections", "outro", false},
		{"token que só começa igual", http.MethodGet, "/api/collections", testSecret + "x", false},
		{"execução sem token", http.MethodPost, "/api/run", "", false},
		{"token errado na query", http.MethodGet, "/api/collections?token=outro", "", false},
		// O header, quando vem, é o que vale: a query certa não o conserta.
		{"header errado e query certa", http.MethodGet, "/api/collections?token=" + testSecret, "outro", false},
		{"token certo", http.MethodGet, "/api/collections", testSecret, true},
		{"token na query", http.MethodGet, "/api/collections?token=" + testSecret, "", true},
		{"health é livre", http.MethodGet, "/api/health", "", true},
		// Só o caminho exato: o que começa por ele, ou fica abaixo dele, é
		// rota da API como as outras.
		{"o que só começa por /api/health", http.MethodGet, "/api/healthz", "", false},
		{"abaixo de /api/health", http.MethodGet, "/api/health/x", "", false},
		// Fora de /api/ cada rota tem a proteção própria.
		{"a interface", http.MethodGet, "/", "", true},
		{"o retorno do OAuth 2.0", http.MethodGet, "/oauth2/callback?state=x", "", true},
		// O preflight não leva header nenhum; quem o responde é o CORS.
		{"OPTIONS", http.MethodOptions, "/api/collections", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(c.method, c.path, nil)
			if c.header != "" {
				r.Header.Set(TokenHeader, c.header)
			}
			rec, inner := serve(Auth(testSecret), r)
			if c.allow {
				if inner.calls != 1 || rec.Code != http.StatusOK {
					t.Errorf("foi recusado: status %d", rec.Code)
				}
				return
			}
			if inner.calls != 0 {
				t.Error("o pedido sem o token chegou à rota")
			}
			want := "token de acesso ausente ou inválido: envie o header X-Resqui-Token"
			if got := responseError(t, rec, http.StatusUnauthorized, i18n.PtBR); got != want {
				t.Errorf("erro = %q, quer %q", got, want)
			}
		})
	}
}

// Continua sendo possível rodar sem token, para redes isoladas: com o token
// vazio a verificação fica desligada.
func TestAuthWithoutConfiguredTokenAllowsAll(t *testing.T) {
	for _, path := range []string{"/api/collections", "/api/run", "/api/collections?token=qualquer"} {
		rec, inner := serve(Auth(""), httptest.NewRequest(http.MethodGet, path, nil))
		if inner.calls != 1 || rec.Code != http.StatusOK {
			t.Errorf("%s = %d, quer 200", path, rec.Code)
		}
	}
}

func TestAuthRejectsInRequestLocale(t *testing.T) {
	texts := map[i18n.Locale]string{
		i18n.PtBR: "token de acesso ausente ou inválido: envie o header " + TokenHeader,
		i18n.En:   "missing or invalid access token: send the X-Resqui-Token header",
		i18n.Es:   "falta el token de acceso o no es válido: envía el header X-Resqui-Token",
	}
	for _, l := range locales {
		rec, _ := serve(Auth(testSecret), withLocale(httptest.NewRequest(http.MethodGet, "/api/collections", nil), l))
		if got := responseError(t, rec, http.StatusUnauthorized, l); got != texts[l] {
			t.Errorf("em %s = %q, quer %q", l, got, texts[l])
		}
	}
}

// ValidToken confere o token do pedido; sem token configurado nenhum pedido
// é válido, para quem esquecer de conferir antes fechar o acesso, e não
// abri-lo.
func TestValidToken(t *testing.T) {
	buildReq := func(header, query string) *http.Request {
		path := "/"
		if query != "" {
			path += "?" + TokenQuery + "=" + query
		}
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if header != "" {
			r.Header.Set(TokenHeader, header)
		}
		return r
	}
	cases := []struct {
		name          string
		header, query string
		token         string
		want          bool
	}{
		{"header certo", "tok-abc", "", "tok-abc", true},
		{"query certa", "", "tok-abc", "tok-abc", true},
		{"header errado", "outro", "", "tok-abc", false},
		{"header errado com a query certa", "outro", "tok-abc", "tok-abc", false},
		{"sem nada", "", "", "tok-abc", false},
		{"prefixo do token", "tok", "", "tok-abc", false},
		{"sem token configurado e sem nada no pedido", "", "", "", false},
		{"sem token configurado e com token no pedido", "tok-abc", "", "", false},
	}
	for _, c := range cases {
		if got := ValidToken(buildReq(c.header, c.query), c.token); got != c.want {
			t.Errorf("%s: ValidToken = %v, quer %v", c.name, got, c.want)
		}
	}
	if TokenHeader != "X-Resqui-Token" || TokenQuery != "token" {
		t.Errorf("o header ou o parâmetro do token mudou: %q, %q", TokenHeader, TokenQuery)
	}
}

// O token gerado tem 192 bits em base64 de URL sem preenchimento (cabe numa
// URL e num atributo HTML como está), e não se repete.
func TestNewToken(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		token := NewToken()
		raw, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil || len(raw) != 24 || len(token) != 32 {
			t.Fatalf("token %q: %d bytes, %v", token, len(raw), err)
		}
		if seen[token] {
			t.Fatalf("o token %q se repetiu", token)
		}
		seen[token] = true
	}
}

type fakeSessions struct {
	cookies map[string]bool
	headers map[string]bool
	tickets map[string]bool
}

func (s *fakeSessions) ValidateCookieSession(id string) bool { return s.cookies[id] }
func (s *fakeSessions) ValidateHeaderSession(id string) bool { return s.headers[id] }
func (s *fakeSessions) ConsumeWSTicket(ticket string) bool {
	if !s.tickets[ticket] {
		return false
	}
	delete(s.tickets, ticket)
	return true
}

func TestAuthWithSessions(t *testing.T) {
	validator := &fakeSessions{
		cookies: map[string]bool{"cook-1": true},
		headers: map[string]bool{"hdr-1": true},
		tickets: map[string]bool{"tkt-1": true},
	}

	cases := []struct {
		name    string
		method  string
		path    string
		headers map[string]string
		cookie  string
		allow   bool
	}{
		{"status livre", http.MethodGet, "/api/auth/status", nil, "", true},
		{"criar sessão livre", http.MethodPost, "/api/auth/session", nil, "", true},
		{"deletar sessão exige auth", http.MethodDelete, "/api/auth/session", nil, "", false},
		{"header session válido", http.MethodGet, "/api/collections", map[string]string{TokenHeader: "hdr-1"}, "", true},
		{"header session inválido não cai no cookie", http.MethodGet, "/api/collections", map[string]string{TokenHeader: "ruim", ClientHeader: "1"}, "cook-1", false},
		{"cookie session não vale no header", http.MethodGet, "/api/collections", map[string]string{TokenHeader: "cook-1"}, "", false},
		{"header session não vale na query token", http.MethodGet, "/api/collections?token=hdr-1", nil, "", false},
		{"cookie session sem X-Resqui-Client é recusado", http.MethodGet, "/api/collections", nil, "cook-1", false},
		{"cookie session com X-Resqui-Client=1 passa", http.MethodGet, "/api/collections", map[string]string{ClientHeader: "1"}, "cook-1", true},
		{"cookie session no WS exige Upgrade", http.MethodGet, "/api/ws", nil, "cook-1", false},
		{"cookie session no WS com Upgrade passa", http.MethodGet, "/api/ws", map[string]string{"Upgrade": "websocket"}, "cook-1", true},
		{"ticket válido no WS passa uma vez", http.MethodGet, "/api/ws?ticket=tkt-1", nil, "", true},
		{"replay de ticket no WS é recusado", http.MethodGet, "/api/ws?ticket=tkt-1", nil, "", false},
		{"ticket fora de /api/ws é recusado", http.MethodGet, "/api/collections?ticket=tkt-1", nil, "", false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(c.method, c.path, nil)
			for k, v := range c.headers {
				r.Header.Set(k, v)
			}
			if c.cookie != "" {
				r.AddCookie(&http.Cookie{Name: SessionCookie, Value: c.cookie})
			}
			rec, inner := serve(AuthWithSessions(testSecret, validator), r)
			if c.allow && (inner.calls != 1 || rec.Code != http.StatusOK) {
				t.Errorf("esperava passar: status=%d chamadas=%d", rec.Code, inner.calls)
			}
			if !c.allow && (inner.calls != 0 || rec.Code != http.StatusUnauthorized) {
				t.Errorf("esperava 401: status=%d chamadas=%d", rec.Code, inner.calls)
			}
		})
	}
}
