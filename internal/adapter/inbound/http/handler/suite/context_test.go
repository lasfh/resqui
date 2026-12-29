package suite

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

type requestMarker struct{}

// Garante que Run propaga o contexto da requisição (idioma e cancelamento ao fechar a conexão).
func TestServiceCallPropagatesRequestContext(t *testing.T) {
	for name, body := range map[string]string{"sem corpo": "", "com corpo": `{"iterations":2}`} {
		t.Run(name, func(t *testing.T) {
			svc := &fakeSuiteService{events: runEvents()}
			h := NewHandler(svc, slog.New(slog.DiscardHandler))

			reqCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), requestMarker{}, name))
			defer cancel()
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)).WithContext(reqCtx)
			r.SetPathValue("id", "c1")
			rec := httptest.NewRecorder()
			h.Run(rec, r)

			if rec.Code != http.StatusOK || len(svc.contexts) != 1 {
				t.Fatalf("a rota respondeu %d, com %d chamada(s) ao serviço; quer 200 e uma", rec.Code, len(svc.contexts))
			}
			ctx := svc.contexts[0]
			if ctx.Value(requestMarker{}) != name || i18n.FromContext(ctx) != i18n.Es {
				t.Errorf("Run recebeu um contexto que não é o do pedido: sem a marca dele, ou com o idioma %s", i18n.FromContext(ctx))
			}
			if err := ctx.Err(); err != nil {
				t.Errorf("Run recebeu um contexto que já caiu (%v)", err)
			}
			cancel()
			if ctx.Err() == nil {
				t.Error("Run recebeu um contexto que não cai com o pedido")
			}
		})
	}
}

func TestObserverWritesInRequestLocale(t *testing.T) {
	want := map[i18n.Locale]string{
		i18n.PtBR: "a rodada parou na primeira falha, como pedido (stopOnFailure)",
		i18n.En:   "the collection run stopped at the first failure, as requested (stopOnFailure)",
		i18n.Es:   "la ejecución de colección se detuvo en el primer fallo, como se pidió (stopOnFailure)",
	}
	for locale, text := range want {
		svc := &fakeSuiteService{events: runEvents()}
		svc.events[len(svc.events)-1].Aborted = true
		h := NewHandler(svc, slog.New(slog.DiscardHandler))
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"stopOnFailure":true}`))
		r = r.WithContext(i18n.WithLocale(r.Context(), locale))
		rec := httptest.NewRecorder()
		h.Run(rec, r)
		if suffix := `,"aborted":true,"error":"` + text + `"}` + "\n\n"; !strings.HasSuffix(rec.Body.String(), suffix) {
			t.Errorf("%s: o fluxo termina em %q, quer %q", locale, rec.Body.String()[max(0, rec.Body.Len()-160):], suffix)
		}

		svc = &fakeSuiteService{events: runEvents()}
		svc.events[len(svc.events)-1].Aborted = true
		h = NewHandler(svc, slog.New(slog.DiscardHandler))
		r = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`))
		r = r.WithContext(i18n.WithLocale(r.Context(), locale))
		rec = httptest.NewRecorder()
		h.Run(rec, r)
		if suffix := `,"aborted":true}` + "\n\n"; !strings.HasSuffix(rec.Body.String(), suffix) {
			t.Errorf("%s, sem stopOnFailure: o fluxo termina em %q, quer %q", locale, rec.Body.String()[max(0, rec.Body.Len()-80):], suffix)
		}
	}
}
