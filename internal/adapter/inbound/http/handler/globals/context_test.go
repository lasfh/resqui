package globals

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
		{"buscar", (*Handler).Get, http.MethodGet, "", []string{"Get"}},
		{"substituir", (*Handler).Update, http.MethodPut, `{"variables":[]}`, []string{"Update"}},
		{"definir variáveis", (*Handler).PatchVariables, http.MethodPatch, `{"variables":[{"key":"a","value":"1"}]}`, []string{"PatchVariables"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeService{recorder: &recorder{}}
			h := NewHandler(svc, slog.New(slog.DiscardHandler))

			reqCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), requestMarker{}, c.name))
			defer cancel()
			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body)).WithContext(reqCtx)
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
