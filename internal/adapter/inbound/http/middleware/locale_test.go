package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// localeCase é um jeito de dizer o idioma: o header, o ?lang= da URL, os
// dois ou nenhum.
type localeCase struct {
	name   string
	header string // Accept-Language; vazio não manda o header
	lang   string // ?lang=; vazio não põe na URL
	want   i18n.Locale
}

// localeCases cobre a regra de escolha do idioma, do jeito que ela chega à
// API.
var localeCases = []localeCase{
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

// requestWith monta o pedido de um jeito de dizer o idioma.
func requestWith(p localeCase) *http.Request {
	path := "/api/ws"
	if p.lang != "" {
		path += "?" + LangQueryParam + "=" + p.lang
	}
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if p.header != "" {
		r.Header.Set("Accept-Language", p.header)
	}
	return r
}

// O idioma chega ao contexto do pedido, para quem está dentro dele (o
// handler, o serviço, o executor) usar i18n.FromContext; o pedido passa
// sempre.
func TestLocaleSetsRequestContext(t *testing.T) {
	for _, p := range localeCases {
		t.Run(p.name, func(t *testing.T) {
			rec, inner := serve(Locale, requestWith(p))
			if inner.calls != 1 || rec.Code != http.StatusOK {
				t.Fatalf("o pedido não passou: %d chamadas, status %d", inner.calls, rec.Code)
			}
			if got := i18n.FromContext(inner.req.Context()); got != p.want {
				t.Errorf("idioma no contexto = %q, quer %q", got, p.want)
			}
			if got := requestLocale(requestWith(p)); got != p.want {
				t.Errorf("requestLocale = %q, quer %q", got, p.want)
			}
		})
	}
	if LangQueryParam != "lang" {
		t.Errorf("o parâmetro de idioma mudou: %q", LangQueryParam)
	}
}

// Um header repetido vale como a lista das linhas unidas.
func TestLocaleWithRepeatedHeader(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Add("Accept-Language", "fr")
	r.Header.Add("Accept-Language", "es;q=0.5")
	if got := requestLocale(r); got != i18n.Es {
		t.Errorf("requestLocale = %q, quer %q", got, i18n.Es)
	}
}

// testBody é o destino da leitura no teste do corpo.
type testBody struct {
	Name string `json:"nome"`
}

// decodeBodyWithLocale é um handler mínimo com o mesmo caminho das rotas, atrás
// do Locale: lê o corpo e, se falhar, responde o corpo inválido.
func decodeBodyWithLocale() http.Handler {
	return Locale(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c testBody
		if err := handler.Decode(w, r, &c); err != nil {
			handler.WriteInvalidBody(w, r, err)
			return
		}
		handler.WriteJSON(w, http.StatusOK, c)
	}))
}

// As recusas do corpo saem no idioma que o pedido escolheu, por qualquer um
// dos jeitos de escolher: é o Locale que leva o idioma até a resposta de
// erro da rota.
func TestInvalidBodyInRequestLocale(t *testing.T) {
	oversized := `{"nome":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`
	cases := []struct {
		name   string
		body   string
		status int
		texts  map[i18n.Locale]string
	}{
		{
			"malformado", `{"nome":`, http.StatusBadRequest,
			map[i18n.Locale]string{
				// A causa vem do encoding/json e fica em inglês nas três.
				i18n.PtBR: "corpo inválido: unexpected EOF",
				i18n.En:   "invalid body: unexpected EOF",
				i18n.Es:   "cuerpo no válido: unexpected EOF",
			},
		},
		{
			"campo desconhecido", `{"outro":1}`, http.StatusBadRequest,
			map[i18n.Locale]string{
				i18n.PtBR: `corpo inválido: json: unknown field "outro"`,
				i18n.En:   `invalid body: json: unknown field "outro"`,
				i18n.Es:   `cuerpo no válido: json: unknown field "outro"`,
			},
		},
		{
			"grande demais", oversized, http.StatusRequestEntityTooLarge,
			map[i18n.Locale]string{
				i18n.PtBR: "o corpo passa do limite de 5 MiB",
				i18n.En:   "the body exceeds the 5 MiB limit",
				i18n.Es:   "el cuerpo supera el límite de 5 MiB",
			},
		},
	}
	for _, c := range cases {
		for _, p := range localeCases {
			t.Run(c.name+"/"+p.name, func(t *testing.T) {
				target := "/api/x"
				if p.lang != "" {
					target += "?" + LangQueryParam + "=" + p.lang
				}
				r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(c.body))
				if p.header != "" {
					r.Header.Set("Accept-Language", p.header)
				}
				rec := httptest.NewRecorder()
				decodeBodyWithLocale().ServeHTTP(rec, r)
				if got := responseError(t, rec, c.status, p.want); got != c.texts[p.want] {
					t.Errorf("erro = %q, quer %q", got, c.texts[p.want])
				}
			})
		}
	}
}
