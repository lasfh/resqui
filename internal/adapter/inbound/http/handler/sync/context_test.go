package sync

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestRequestContextPropagatesToService(t *testing.T) {
	cases := []struct {
		name      string
		serve     func(*Handler, http.ResponseWriter, *http.Request)
		method    string
		body      string
		wantCalls []string
	}{
		{
			"sincronizar", (*Handler).Sync, http.MethodPost, `{"key":"k","content":"doc"}`,
			[]string{"ConferirCliente peloMCP=false", `Sync key="k" previousKey="" path="" content="doc" create=ausente peloMCP=false`},
		},
		{"desvincular", (*Handler).Unlink, http.MethodDelete, "", []string{"Unlink c1"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			svc := &fakeSyncService{}
			h := NewHandler(svc, slog.New(slog.DiscardHandler))
			r := httptest.NewRequestWithContext(ctx, c.method, "/", strings.NewReader(c.body))
			r.SetPathValue("id", "c1")
			c.serve(h, httptest.NewRecorder(), r)

			if !slices.Equal(svc.calls, c.wantCalls) {
				t.Fatalf("o serviço recebeu %q, quer %q", svc.calls, c.wantCalls)
			}
			for i, received := range svc.contexts {
				if !errors.Is(received.Err(), context.Canceled) {
					t.Errorf("%s: o contexto chegou sem o cancelamento do pedido", svc.calls[i])
				}
			}
		})
	}
}
