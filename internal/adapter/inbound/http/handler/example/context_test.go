package example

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
		{"guardar", (*Handler).Create, http.MethodPost, `{"name":"ok","status":200}`, []string{"GetRequest", "Create"}},
		{"trocar", (*Handler).Update, http.MethodPut, `{"name":"ok","status":200}`, []string{"GetRequest", "CheckExample", "Update"}},
		{"apagar", (*Handler).Delete, http.MethodDelete, "", []string{"Delete"}},
		{"criar o mock", (*Handler).CreateMock, http.MethodPost, "", []string{"CreateMock"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeService{}
			h := NewHandler(svc, slog.New(slog.DiscardHandler))

			reqCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), requestMarker{}, c.name))
			defer cancel()
			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body)).WithContext(reqCtx)
			r.SetPathValue("id", "r1")
			r.SetPathValue("eid", "e1")
			rr := httptest.NewRecorder()
			c.handle(h, rr, r)

			if rr.Code >= 400 {
				t.Fatalf("a rota respondeu %d %s", rr.Code, rr.Body.String())
			}
			methods := make([]string, len(svc.calls))
			for i, call := range svc.calls {
				methods[i], _, _ = strings.Cut(call, " ")
			}
			if !slices.Equal(methods, c.want) {
				t.Fatalf("o serviço foi chamado em %q, quer %q", methods, c.want)
			}
			for i, ctx := range svc.contexts {
				if ctx.Value(requestMarker{}) != c.name || i18n.FromContext(ctx) != i18n.Es {
					t.Errorf("%s recebeu um contexto que não é o do pedido: sem a marca dele, ou com o idioma %s", methods[i], i18n.FromContext(ctx))
				}
				if err := ctx.Err(); err != nil {
					t.Errorf("%s recebeu um contexto que já caiu (%v)", methods[i], err)
				}
			}
			cancel()
			for i, ctx := range svc.contexts {
				if ctx.Err() == nil {
					t.Errorf("%s recebeu um contexto que não cai com o pedido", methods[i])
				}
			}
		})
	}
}

func TestWarningsSummaryUsesRequestLocale(t *testing.T) {
	summaries := map[i18n.Locale]string{
		i18n.PtBR: `mais 1 aviso(s) n\u00e3o couberam na resposta.`,
		i18n.En:   `Warnings that did not fit in the response: 1.`,
		i18n.Es:   `Advertencias que no cupieron en la respuesta: 1.`,
	}
	for locale, want := range summaries {
		svc := &fakeService{warnings: manyWarnings()}
		h := NewHandler(svc, slog.New(slog.DiscardHandler))
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"ok","status":200}`))
		r = r.WithContext(i18n.WithLocale(r.Context(), locale))
		r.SetPathValue("id", "r1")
		rr := httptest.NewRecorder()
		h.Create(rr, r)
		if got := rr.Result().Header.Get("X-Resqui-Warnings"); rr.Code != http.StatusCreated || !strings.HasSuffix(got, `"message":"`+want+`"}]`) {
			t.Errorf("%s: %d, header de avisos termina em %q, quer o resumo %q", locale, rr.Code, got[max(0, len(got)-120):], want)
		}
	}
}
