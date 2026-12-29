package transfer

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

type requestMarker struct{}

// Garante que toda chamada ao serviço propaga o contexto da requisição
// (idioma e cancelamento).
func TestEveryServiceCallPropagatesRequestContext(t *testing.T) {
	cases := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		query  string
		body   string
		status int
		want   []string
	}{
		{"exportar a coleção", (*Handler).ExportCollection, http.MethodGet, "", "", http.StatusOK, []string{"ExportCollection"}},
		{"exportar a coleção para o Postman", (*Handler).ExportCollection, http.MethodGet, "format=postman", "", http.StatusOK, []string{"ExportCollection"}},
		{"importar a coleção", (*Handler).ImportCollection, http.MethodPost, "", sampleCollection, http.StatusCreated, []string{"ImportCollection"}},
		{"detectar", (*Handler).DetectImport, http.MethodPost, "", sampleCollection, http.StatusOK, []string{"DetectImport"}},
		{"ler um comando cURL", (*Handler).ImportCurl, http.MethodPost, "", sampleCurl, http.StatusOK, []string{"ImportCurl"}},
		{"importar um ambiente", (*Handler).ImportEnvironment, http.MethodPost, "", sampleEnv, http.StatusCreated, []string{"GetCollection", "ImportEnvironment"}},
		{"exportar um ambiente", (*Handler).ExportEnvironment, http.MethodGet, "", "", http.StatusOK, []string{"ExportEnvironment"}},
		{"importar as globais", (*Handler).ImportGlobals, http.MethodPost, "", sampleEnv, http.StatusOK, []string{"ImportGlobals"}},
		{"exportar as globais", (*Handler).ExportGlobals, http.MethodGet, "", "", http.StatusOK, []string{"ExportGlobals"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeTransferService{}
			h := NewHandler(svc, slog.New(slog.DiscardHandler))

			reqCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), requestMarker{}, c.name))
			defer cancel()
			r := httptest.NewRequest(c.method, "/?"+c.query, strings.NewReader(c.body)).WithContext(reqCtx)
			r.SetPathValue("id", "c1")
			rec := httptest.NewRecorder()
			c.serve(h, rec, r)

			if rec.Code != c.status {
				t.Fatalf("a rota respondeu %d %s", rec.Code, rec.Body.String())
			}
			if got := svc.methods(); !slices.Equal(got, c.want) {
				t.Fatalf("o serviço foi chamado em %q, quer %q", got, c.want)
			}
			for i, ctx := range svc.contexts {
				if ctx.Value(requestMarker{}) != c.name || i18n.FromContext(ctx) != i18n.Es {
					t.Errorf("%s recebeu um contexto que não é o do pedido: sem a marca dele, ou com o idioma %s", c.want[i], i18n.FromContext(ctx))
				}
				if err := ctx.Err(); err != nil {
					t.Errorf("%s recebeu um contexto que já caiu (%v)", c.want[i], err)
				}
			}
			cancel()
			for i, ctx := range svc.contexts {
				if ctx.Err() == nil {
					t.Errorf("%s recebeu um contexto que não cai com o pedido", c.want[i])
				}
			}
		})
	}
}
