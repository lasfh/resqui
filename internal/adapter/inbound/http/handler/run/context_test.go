package run

import (
	"context"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestExecutionContextInheritsRequest(t *testing.T) {
	type key struct{}
	for _, body := range []string{`{"request":{"name":"Comum"}}`, `{"request":{"name":"Fluxo"},"stream":true}`} {
		ctx, cancel := context.WithCancel(context.WithValue(t.Context(), key{}, "do pedido"))
		canceled := false
		svc := &fakeRunService{onExecute: func(ctx context.Context) {
			cancel()
			select {
			case <-ctx.Done():
				canceled = true
			case <-time.After(10 * time.Second):
			}
		}}
		h := NewHandler(svc, slog.New(slog.DiscardHandler), handler.NewLifecycle())
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)).WithContext(ctx)
		h.AdHoc(httptest.NewRecorder(), r)
		if !canceled {
			t.Errorf("%s: a execução não caiu com o pedido", body)
		}
		if svc.execCtx.Value(key{}) != "do pedido" {
			t.Errorf("%s: o contexto da execução não é filho do contexto do pedido", body)
		}
	}
}

func TestSavedLookupFollowsRequestContext(t *testing.T) {
	type key struct{}
	for _, body := range []string{``, `{"stream":true}`} {
		ctx, cancel := context.WithCancel(context.WithValue(t.Context(), key{}, "do pedido"))
		svc := &fakeRunService{}
		h := NewHandler(svc, slog.New(slog.DiscardHandler), handler.NewLifecycle())
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)).WithContext(ctx)
		r.SetPathValue("id", "r1")
		rec := httptest.NewRecorder()
		h.Saved(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("%q: status = %d %s", body, rec.Code, rec.Body)
		}
		if svc.lookupCtx == nil || svc.lookupCtx.Value(key{}) != "do pedido" {
			t.Errorf("%q: o contexto da busca não é filho do contexto do pedido", body)
		}
		cancel()
		if svc.lookupCtx != nil && svc.lookupCtx.Err() == nil {
			t.Errorf("%q: o pedido caiu, e o contexto da busca continuou vivo", body)
		}
	}
}
