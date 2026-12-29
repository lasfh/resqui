package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

type logContexts struct {
	contexts []context.Context
}

func (c *logContexts) Enabled(context.Context, slog.Level) bool { return true }

func (c *logContexts) Handle(ctx context.Context, _ slog.Record) error {
	c.contexts = append(c.contexts, ctx)
	return nil
}

func (c *logContexts) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *logContexts) WithGroup(string) slog.Handler      { return c }

// Fail registra o 500 com o contexto do pedido (ou Background se r for nil).
func TestFailLogsWithRequestContext(t *testing.T) {
	failure := errors.New("disco cheio")

	var rec logContexts
	Fail(httptest.NewRecorder(), newRequest(http.MethodGet, "", i18n.Es), slog.New(&rec), failure)
	if len(rec.contexts) != 1 {
		t.Fatalf("%d registros no log, quer 1", len(rec.contexts))
	}
	if l := i18n.FromContext(rec.contexts[0]); l != i18n.Es {
		t.Errorf("o registro chegou com o idioma %q no contexto, quer %q: não é o contexto do pedido", l, i18n.Es)
	}

	rec = logContexts{}
	Fail(httptest.NewRecorder(), nil, slog.New(&rec), failure)
	if len(rec.contexts) != 1 || rec.contexts[0] == nil {
		t.Fatalf("sem pedido: contextos = %v, quer um registro com o contexto de fundo", rec.contexts)
	}
}
