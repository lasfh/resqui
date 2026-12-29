package auth

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	svcauth "github.com/lasfh/resqui/internal/application/auth"
)

func newTestHandler(master string) (*Handler, *svcauth.Service) {
	svc := svcauth.NewService(master)
	return NewHandler(svc, slog.New(slog.DiscardHandler)), svc
}

func TestStatus(t *testing.T) {
	t.Parallel()

	t.Run("sem token exigido", func(t *testing.T) {
		t.Parallel()
		h, _ := newTestHandler("")
		rec := httptest.NewRecorder()
		h.Status(rec, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status=%d cache=%q", rec.Code, rec.Header().Get("Cache-Control"))
		}
		var out statusResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.AuthRequired || !out.Authenticated {
			t.Errorf("resposta = %+v, quer {false true}", out)
		}
	})

	t.Run("com token exigido", func(t *testing.T) {
		t.Parallel()
		h, svc := newTestHandler("mestre")
		cook, _ := svc.CreateSession(svcauth.KindCookie)
		hdr, _ := svc.CreateSession(svcauth.KindHeader)

		cases := []struct {
			name   string
			cookie string
			header string
			want   bool
		}{
			{name: "anonimo", want: false},
			{name: "cookie valido", cookie: cook, want: true},
			{name: "cookie no header nao vale", header: cook, want: false},
			{name: "header session valido", header: hdr, want: true},
			{name: "master no header valido", header: "mestre", want: true},
			{name: "header ruim nao cai para cookie", cookie: cook, header: "errado", want: false},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
				if c.cookie != "" {
					req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: c.cookie})
				}
				if c.header != "" {
					req.Header.Set(tokenHeader, c.header)
				}
				rec := httptest.NewRecorder()
				h.Status(rec, req)
				var out statusResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
					t.Fatal(err)
				}
				if !out.AuthRequired || out.Authenticated != c.want {
					t.Errorf("resposta = %+v, quer authenticated=%v", out, c.want)
				}
			})
		}
	})
}

func TestCreateAndDeleteSession(t *testing.T) {
	t.Parallel()

	h, svc := newTestHandler("mestre-123")

	// Cookie mode grava HttpOnly; SameSite=Strict e não devolve o sid no JSON.
	req := httptest.NewRequest(http.MethodPost, "/api/auth/session", strings.NewReader(`{"token":"mestre-123"}`))
	req.RemoteAddr = "127.0.0.1:4567"
	rec := httptest.NewRecorder()
	h.CreateSession(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cookie mode = %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d, quer 1", len(cookies))
	}
	c := cookies[0]
	if c.Name != sessionCookieName || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != sessionCookiePath {
		t.Errorf("atributos inesperados do cookie: %+v", c)
	}
	if strings.Contains(rec.Body.String(), c.Value) {
		t.Error("session id de cookie não pode aparecer no corpo JSON")
	}

	// Token mode devolve sessionToken e só aceita o token mestre (cookie não eleva).
	req = httptest.NewRequest(http.MethodPost, "/api/auth/session", strings.NewReader(`{"mode":"token"}`))
	req.AddCookie(c)
	req.RemoteAddr = "127.0.0.1:4567"
	rec = httptest.NewRecorder()
	h.CreateSession(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("cookie não pode gerar sessionToken: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/auth/session", strings.NewReader(`{"mode":"token"}`))
	req.Header.Set(tokenHeader, "mestre-123")
	req.RemoteAddr = "127.0.0.1:4567"
	rec = httptest.NewRecorder()
	h.CreateSession(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("token mode = %d %s", rec.Code, rec.Body.String())
	}
	var out createSessionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.SessionToken == "" || out.SessionToken == "mestre-123" || !svc.ValidateHeaderSession(out.SessionToken) {
		t.Errorf("sessionToken inválido: %+v", out)
	}

	// Modo desconhecido responde 400.
	req = httptest.NewRequest(http.MethodPost, "/api/auth/session", strings.NewReader(`{"mode":"query"}`))
	rec = httptest.NewRecorder()
	h.CreateSession(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("modo inválido = %d, quer 400", rec.Code)
	}

	// DeleteSession revoga e expira o cookie.
	req = httptest.NewRequest(http.MethodDelete, "/api/auth/session", nil)
	req.AddCookie(c)
	req.Header.Set(tokenHeader, out.SessionToken)
	rec = httptest.NewRecorder()
	h.DeleteSession(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DeleteSession = %d, quer 204", rec.Code)
	}
	if svc.ValidateCookieSession(c.Value) || svc.ValidateHeaderSession(out.SessionToken) {
		t.Error("sessões deveriam ter sido revogadas")
	}
	if got := rec.Result().Cookies(); len(got) != 1 || got[0].MaxAge != -1 {
		t.Errorf("cookie deveria ser limpo: %+v", got)
	}
}

func TestCreateLoginCodeAndCallback(t *testing.T) {
	t.Parallel()

	h, svc := newTestHandler("mestre")
	hdrSession, _ := svc.CreateSession(svcauth.KindHeader)

	// Sessão de UI não pode emitir login code.
	req := httptest.NewRequest(http.MethodPost, "/api/auth/code", nil)
	req.Header.Set(tokenHeader, hdrSession)
	rec := httptest.NewRecorder()
	h.CreateLoginCode(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("sessão de UI deveria levar 403 em /api/auth/code: %d", rec.Code)
	}

	// Token mestre emite o código.
	req = httptest.NewRequest(http.MethodPost, "/api/auth/code", nil)
	req.Header.Set(tokenHeader, "mestre")
	rec = httptest.NewRecorder()
	h.CreateLoginCode(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("CreateLoginCode = %d %s", rec.Code, rec.Body.String())
	}
	var cr codeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &cr); err != nil || cr.Code == "" {
		t.Fatalf("code inválido: %q %v", rec.Body.String(), err)
	}

	// Callback troca código por cookie HttpOnly e redireciona 303 /.
	req = httptest.NewRequest(http.MethodGet, "/auth/callback?code="+cr.Code, nil)
	req.RemoteAddr = "127.0.0.1:9999"
	rec = httptest.NewRecorder()
	h.Callback(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("Callback = %d Location=%q", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !svc.ValidateCookieSession(cookies[0].Value) {
		t.Fatalf("Callback não criou cookie válido: %+v", cookies)
	}

	// Replay do mesmo código falha com 400 e CSP estrita.
	req = httptest.NewRequest(http.MethodGet, "/auth/callback?code="+cr.Code, nil)
	req.RemoteAddr = "127.0.0.1:9999"
	rec = httptest.NewRecorder()
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("replay Callback = %d, quer 400", rec.Code)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); csp != "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'" {
		t.Errorf("CSP inesperada: %q", csp)
	}
}
