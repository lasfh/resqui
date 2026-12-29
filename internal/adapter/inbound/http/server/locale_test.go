package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// localeRequest é um jeito de dizer o idioma: o header, o ?lang= da URL, os
// dois ou nenhum.
type localeRequest struct {
	name   string
	header string // Accept-Language; vazio não manda o header
	lang   string // ?lang=; vazio não põe na URL
	want   i18n.Locale
}

// requestedLocales cobre as combinações de Accept-Language e ?lang= aceitas pela API.
var requestedLocales = []localeRequest{
	{"sem header", "", "", i18n.PtBR},
	{"navegador em português", "pt-BR,pt;q=0.9,en;q=0.8", "", i18n.PtBR},
	{"en", "en", "", i18n.En},
	{"es", "es", "", i18n.Es},
	{"fr cai no inglês", "fr", "", i18n.En},
	{"es-MX é espanhol", "es-MX", "", i18n.Es},
	{"q-values", "en;q=0.4, es;q=0.8", "", i18n.Es},
	{"?lang= sem header", "", "es", i18n.Es},
	{"?lang= vence o header", "en", "es", i18n.Es},
	{"?lang= de idioma não suportado", "es", "fr", i18n.En},
	{"?lang= regional", "", "es-AR", i18n.Es},
}

// withLang acrescenta o ?lang= ao caminho.
func withLang(path, lang string) string {
	if lang == "" {
		return path
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "lang=" + lang
}

// responseError lê o {"error": "..."} e confere o Content-Language.
func responseError(t *testing.T, resp *http.Response, want i18n.Locale) string {
	t.Helper()
	if got := resp.Header.Get("Content-Language"); got != string(want) {
		t.Errorf("Content-Language = %q, quer %q", got, want)
	}
	if !strings.Contains(strings.Join(resp.Header.Values("Vary"), ","), "Accept-Language") {
		t.Errorf("Vary = %q, sem Accept-Language", resp.Header.Values("Vary"))
	}
	return errorMessage(t, resp)
}

// errorMessage lê o {"error": "..."} da resposta.
func errorMessage(t *testing.T, resp *http.Response) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	data, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatalf("resposta não é o JSON de erro: %v\n%s", err, data)
	}
	return body.Error
}

// TestRejectionsUseRequestLocale verifica que recusas das camadas de proteção
// respeitam o idioma do pedido e mantêm pt-BR como padrão.
func TestRejectionsUseRequestLocale(t *testing.T) {
	h := newHarnessCom(t, Config{Token: "segredo-de-teste"}, paginaFalsa())

	messages := []struct {
		name   string
		doReq  func(p localeRequest) *http.Response
		status int
		texts  map[i18n.Locale]string
	}{
		{
			"token ausente",
			func(p localeRequest) *http.Response {
				return h.bruto(http.MethodGet, withLang("/api/collections", p.lang), localeHeader(p))
			},
			http.StatusUnauthorized,
			map[i18n.Locale]string{
				// O texto de antes: "...envie o header "+middleware.TokenHeader.
				i18n.PtBR: "token de acesso ausente ou inválido: envie o header " + middleware.TokenHeader,
				i18n.En:   "missing or invalid access token: send the X-Resqui-Token header",
				i18n.Es:   "falta el token de acceso o no es válido: envía el header X-Resqui-Token",
			},
		},
		{
			"host recusado",
			func(p localeRequest) *http.Response {
				req, err := http.NewRequest(http.MethodGet, h.srv.URL+withLang("/api/health", p.lang), nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Host = "rebind.evil.com"
				if p.header != "" {
					req.Header.Set("Accept-Language", p.header)
				}
				resp, err := h.srv.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = resp.Body.Close() })
				return resp
			},
			http.StatusMisdirectedRequest,
			map[i18n.Locale]string{
				i18n.PtBR: "host não reconhecido: rebind.evil.com (use localhost ou o endereço IP)",
				i18n.En:   "unrecognized host: rebind.evil.com (use localhost or the IP address)",
				i18n.Es:   "host no reconocido: rebind.evil.com (usa localhost o la dirección IP)",
			},
		},
		{
			"token inválido no login",
			func(p localeRequest) *http.Response {
				return h.bruto(http.MethodPost, withLang("/api/auth/session", p.lang), localeHeader(p))
			},
			http.StatusUnauthorized,
			map[i18n.Locale]string{
				i18n.PtBR: "token de acesso inválido",
				i18n.En:   "invalid access token",
				i18n.Es:   "token de acceso no válido",
			},
		},
	}
	for _, m := range messages {
		for _, p := range requestedLocales {
			t.Run(m.name+"/"+p.name, func(t *testing.T) {
				resp := m.doReq(p)
				if resp.StatusCode != m.status {
					t.Fatalf("status = %d, quer %d", resp.StatusCode, m.status)
				}
				if got := responseError(t, resp, p.want); got != m.texts[p.want] {
					t.Errorf("erro = %q, quer %q", got, m.texts[p.want])
				}
			})
		}
	}
}

// localeHeader é o Accept-Language do pedido, ou nenhum header quando ele
// não manda um.
func localeHeader(p localeRequest) map[string]string {
	if p.header == "" {
		return nil
	}
	return map[string]string{"Accept-Language": p.header}
}

// Testes unitários dos ajudantes de idioma e corpo ficam em
// internal/adapter/inbound/http/middleware e internal/adapter/inbound/http/handler.

// No modo -dev a interface vem do Vite, em outra origem, e manda o idioma em
// Accept-Language: o preflight tem de liberá-lo.
func TestDevCORSAllowsAcceptLanguage(t *testing.T) {
	h := newHarnessCom(t, Config{Token: "tok", AllowDevOrigins: true}, nil)
	resp := h.bruto(http.MethodOptions, "/api/collections", map[string]string{
		"Origin":                         "http://localhost:5173",
		"Access-Control-Request-Method":  "GET",
		"Access-Control-Request-Headers": "accept-language, x-resqui-token",
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight = %d, quer 204", resp.StatusCode)
	}
	allowed := strings.ToLower(resp.Header.Get("Access-Control-Allow-Headers"))
	for _, hdr := range []string{"accept-language", "x-resqui-token", "x-resqui-client", "content-type"} {
		if !strings.Contains(allowed, hdr) {
			t.Errorf("Access-Control-Allow-Headers = %q, sem %s", allowed, hdr)
		}
	}
}
