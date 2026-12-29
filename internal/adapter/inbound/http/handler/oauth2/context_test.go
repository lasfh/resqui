package oauth2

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

// Garante que todas as chamadas ao serviço propagam o contexto da requisição
// (idioma e cancelamento).
func TestEveryServiceCallPropagatesRequestContext(t *testing.T) {
	cases := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		target string
		body   string
		want   []string
	}{
		{"estado", (*Handler).Status, http.MethodPost, "/", `{}`, []string{"Status"}},
		{"obter o token", (*Handler).Token, http.MethodPost, "/", `{}`, []string{"Token"}},
		{"esquecer", (*Handler).Forget, http.MethodDelete, "/", `{}`, []string{"Forget"}},
		{"consultar a pendência", (*Handler).Pending, http.MethodGet, "/", "", []string{"Pending"}},
		{"colar", (*Handler).Paste, http.MethodPost, "/", `{"url":"x"}`, []string{"Paste"}},
		{"o retorno do provedor", (*Handler).Callback, http.MethodGet, "/oauth2/callback?state=s1&code=c", "", []string{"Callback"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeOAuth2Service{recorder: &recorder{}}
			h := NewHandler(svc, slog.New(slog.DiscardHandler))

			reqCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), requestMarker{}, c.name))
			defer cancel()
			r := httptest.NewRequest(c.method, c.target, strings.NewReader(c.body)).WithContext(reqCtx)
			r.SetPathValue("state", "s1")
			rec := httptest.NewRecorder()
			c.serve(h, rec, r)

			if rec.Code >= 500 {
				t.Fatalf("a rota respondeu %d %s", rec.Code, rec.Body.String())
			}
			methods := make([]string, len(svc.calls))
			for i, call := range svc.calls {
				methods[i], _, _ = strings.Cut(call, " ")
			}
			if !slices.Equal(methods, c.want) {
				t.Fatalf("o serviço foi chamado em %q, quer %q", methods, c.want)
			}
			for i, ctx := range svc.received {
				if ctx.Value(requestMarker{}) != c.name || i18n.FromContext(ctx) != i18n.Es {
					t.Errorf("%s recebeu um contexto que não é o do pedido: sem a marca dele, ou com o idioma %s", methods[i], i18n.FromContext(ctx))
				}
				if err := ctx.Err(); err != nil {
					t.Errorf("%s recebeu um contexto que já caiu (%v)", methods[i], err)
				}
			}
			cancel()
			for i, ctx := range svc.received {
				if ctx.Err() == nil {
					t.Errorf("%s recebeu um contexto que não cai com o pedido", methods[i])
				}
			}
		})
	}
}

// Garante que a página de retorno usa o idioma do contexto (posto pelo
// middleware), ignorando o Accept-Language cru da requisição.
func TestCallbackPageUsesRequestContextLocale(t *testing.T) {
	svc := &fakeOAuth2Service{recorder: &recorder{}}
	h := NewHandler(svc, slog.New(slog.DiscardHandler))
	r := httptest.NewRequest(http.MethodGet, "/oauth2/callback?state=s1", nil)
	r.Header.Set("Accept-Language", "es")
	r = r.WithContext(i18n.WithLocale(r.Context(), i18n.En))
	rec := httptest.NewRecorder()
	h.Callback(rec, r)

	if got := rec.Result().Header.Get("Content-Language"); got != "en" {
		t.Errorf("Content-Language = %q, quer en", got)
	}
	if !strings.Contains(rec.Body.String(), `<html lang="en">`) || !strings.Contains(rec.Body.String(), "<h1>Authorization not recognized</h1>") {
		t.Errorf("página = %s", rec.Body.String())
	}
	if len(svc.received) != 1 || i18n.FromContext(svc.received[0]) != i18n.En {
		t.Errorf("o serviço não recebeu o contexto do pedido, com o idioma dele")
	}
}
