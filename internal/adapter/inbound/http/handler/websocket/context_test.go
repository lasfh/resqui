package websocket

import (
	"context"
	"net/http"
	"testing"
	"time"

	svcwebsocket "github.com/lasfh/resqui/internal/application/websocket"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type requestMarker struct{}

// Garante que Proxy propaga o contexto do handshake (idioma e cancelamento).
func TestSessionPropagatesRequestContext(t *testing.T) {
	cancelCh := make(chan context.CancelFunc, 1)
	var marker any
	var locale i18n.Locale
	var before, after error
	svc := newFakeService(func(ctx context.Context, _ svcwebsocket.ConnControl) error {
		marker, locale, before = ctx.Value(requestMarker{}), i18n.FromContext(ctx), ctx.Err()
		// Quem abriu a conexão desiste: a sessão tem de ficar sabendo.
		(<-cancelCh)()
		select {
		case <-ctx.Done():
		case <-time.After(10 * time.Second):
		}
		after = ctx.Err()
		return nil
	})
	conn := dialWS(t, startServer(t, NewHandler(svc, discardLog, nil), func(r *http.Request) *http.Request {
		ctx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(r.Context(), i18n.Es), requestMarker{}, "do aperto de mão"))
		cancelCh <- cancel
		return r.WithContext(ctx)
	}), nil)
	svc.wait(t)
	_ = conn.CloseNow()

	if marker != "do aperto de mão" || locale != i18n.Es {
		t.Errorf("a sessão recebeu um contexto que não é o do pedido: marca %v, idioma %s", marker, locale)
	}
	if before != nil {
		t.Errorf("a sessão começou com o contexto já caído: %v", before)
	}
	if after == nil {
		t.Error("o contexto da sessão não cai com o pedido")
	}
}
