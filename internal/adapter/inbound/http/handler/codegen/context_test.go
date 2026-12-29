package codegen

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

func TestEveryServiceCallCarriesRequestContext(t *testing.T) {
	cases := []struct {
		name   string
		handle func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		want   []string
	}{
		{"listar os alvos", (*Handler).Targets, http.MethodGet, "", []string{"Targets"}},
		{"gerar o código", (*Handler).Generate, http.MethodPost, `{"target":"curl","requestId":"r1"}`, []string{"Generate"}},
		{"exportar para cURL, sem corpo", (*Handler).ExportCurl, http.MethodPost, "", []string{"GetRequest", "ExportCurl"}},
		{"exportar para cURL, com corpo", (*Handler).ExportCurl, http.MethodPost, `{"environmentId":"e1"}`, []string{"GetRequest", "ExportCurl"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeService{}
			h := NewHandler(svc, slog.New(slog.DiscardHandler))

			reqCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), requestMarker{}, c.name))
			defer cancel()
			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body)).WithContext(reqCtx)
			r.SetPathValue("id", "r1")
			rr := httptest.NewRecorder()
			c.handle(h, rr, r)

			if rr.Code != http.StatusOK {
				t.Fatalf("a rota respondeu %d %s", rr.Code, rr.Body.String())
			}
			if !slices.Equal(svc.seen, c.want) {
				t.Fatalf("o serviço foi chamado em %q, quer %q", svc.seen, c.want)
			}
			for i, ctx := range svc.contexts {
				if ctx.Value(requestMarker{}) != c.name || i18n.FromContext(ctx) != i18n.Es {
					t.Errorf("%s recebeu um contexto que não é o do pedido: sem a marca dele, ou com o idioma %s", svc.seen[i], i18n.FromContext(ctx))
				}
				if err := ctx.Err(); err != nil {
					t.Errorf("%s recebeu um contexto que já caiu (%v)", svc.seen[i], err)
				}
			}
			cancel()
			for i, ctx := range svc.contexts {
				if ctx.Err() == nil {
					t.Errorf("%s recebeu um contexto que não cai com o pedido", svc.seen[i])
				}
			}
		})
	}
}
