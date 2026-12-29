package collection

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
		{"listar", (*Handler).List, http.MethodGet, "", []string{"List"}},
		{"criar", (*Handler).Create, http.MethodPost, `{"name":"Loja"}`, []string{"New", "Create"}},
		{"buscar", (*Handler).Get, http.MethodGet, "", []string{"Get"}},
		{"atualizar", (*Handler).Update, http.MethodPut, `{"name":"Outra"}`, []string{"Get", "Update"}},
		{"remover", (*Handler).Delete, http.MethodDelete, "", []string{"Delete"}},
		{"árvore", (*Handler).Tree, http.MethodGet, "", []string{"Tree"}},
		{"definir variáveis", (*Handler).PatchVariables, http.MethodPatch, `{"variables":[{"key":"a","value":"1"}]}`, []string{"PatchVariables"}},
		{"confiar", (*Handler).Trust, http.MethodPost, "", []string{"Trust"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeService{recorder: &recorder{}}
			h := NewHandler(svc, slog.New(slog.DiscardHandler))

			reqCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), requestMarker{}, c.name))
			defer cancel()
			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body)).WithContext(reqCtx)
			r.SetPathValue("id", "c1")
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
			var contexts []context.Context
			for i, ctx := range svc.contexts {
				if ctx == nil {
					if methods[i] != "New" {
						t.Errorf("%s chegou sem contexto", methods[i])
					}
					continue
				}
				contexts = append(contexts, ctx)
				if ctx.Value(requestMarker{}) != c.name || i18n.FromContext(ctx) != i18n.Es {
					t.Errorf("%s recebeu um contexto que não é o do pedido: sem a marca dele, ou com o idioma %s", methods[i], i18n.FromContext(ctx))
				}
				if err := ctx.Err(); err != nil {
					t.Errorf("%s recebeu um contexto que já caiu (%v)", methods[i], err)
				}
			}
			cancel()
			for _, ctx := range contexts {
				if ctx.Err() == nil {
					t.Error("o serviço recebeu um contexto que não cai com o pedido")
				}
			}
		})
	}
}
