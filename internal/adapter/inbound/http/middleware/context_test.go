package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// logContexts é um slog.Handler que guarda o contexto com que cada registro
// chegou: é por ele que se vê se quem registrou usou a variante com contexto,
// e qual contexto entregou.
type logContexts struct {
	contexts []context.Context
}

func (c *logContexts) Enabled(context.Context, slog.Level) bool { return true }

func (c *logContexts) Handle(ctx context.Context, _ slog.Record) error {
	c.contexts = append(c.contexts, ctx)
	return nil
}

func (c *logContexts) WithAttrs([]slog.Attr) slog.Handler { return c }

func (c *logContexts) WithGroup(string) slog.Handler { return c }

// O registro de cada pedido leva o contexto do pedido — o que o Locale, mais
// de fora, deixou com o idioma —, e não um contexto de fundo.
func TestLoggingUsesRequestContext(t *testing.T) {
	var rec logContexts
	serve(Logging(slog.New(&rec)), withLocale(httptest.NewRequest(http.MethodGet, "/api/collections", nil), i18n.Es))
	if len(rec.contexts) != 1 {
		t.Fatalf("%d registros, quer 1", len(rec.contexts))
	}
	if l := i18n.FromContext(rec.contexts[0]); l != i18n.Es {
		t.Errorf("o registro chegou com o idioma %q no contexto, quer %q: não é o contexto do pedido", l, i18n.Es)
	}
}
