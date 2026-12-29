package websocket

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	svcwebsocket "github.com/lasfh/resqui/internal/application/websocket"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type fakeWebsocketService struct {
	session func(ctx context.Context, control svcwebsocket.ConnControl) error
	calls   atomic.Int32
	done    chan struct{}
	once    sync.Once
}

func newFakeService(session func(ctx context.Context, control svcwebsocket.ConnControl) error) *fakeWebsocketService {
	return &fakeWebsocketService{session: session, done: make(chan struct{})}
}

func (s *fakeWebsocketService) Proxy(ctx context.Context, control svcwebsocket.ConnControl) error {
	s.calls.Add(1)
	defer s.once.Do(func() { close(s.done) })
	return s.session(ctx, control)
}

func (s *fakeWebsocketService) wait(t *testing.T) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(10 * time.Second):
		t.Fatal("a sessão do serviço não voltou")
	}
}

var discardLog = slog.New(slog.DiscardHandler)

func startServer(t *testing.T, h *Handler, before func(*http.Request) *http.Request) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if before != nil {
			r = before(r)
		}
		h.Proxy(w, r)
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func dialWS(t *testing.T, addr string, opts *websocket.DialOptions) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(t.Context(), addr, opts)
	if err != nil {
		t.Fatalf("conectar no socket de controle: %v", err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

func deadlineCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func readFrame(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	msgType, data, err := conn.Read(deadlineCtx(t))
	if err != nil {
		t.Fatalf("ler do socket de controle: %v", err)
	}
	if msgType != websocket.MessageText {
		t.Errorf("o quadro veio como %v, quer texto", msgType)
	}
	return string(data)
}

const (
	normalClose = `1000 ""`
	noClose     = "caiu sem despedida"
)

func readClose(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	ctx := deadlineCtx(t)
	_, data, err := conn.Read(ctx)
	if err == nil {
		t.Fatalf("veio mais um quadro (%s); quer o fim da conexão", data)
	}
	if ctx.Err() != nil {
		t.Fatalf("a conexão não acabou: %v", err)
	}
	if closeErr, ok := errors.AsType[websocket.CloseError](err); ok {
		return fmt.Sprintf("%d %q", int(closeErr.Code), closeErr.Reason)
	}
	return noClose
}

func sendFrame(t *testing.T, conn *websocket.Conn, frame string) {
	t.Helper()
	if err := conn.Write(deadlineCtx(t), websocket.MessageText, []byte(frame)); err != nil {
		t.Fatalf("escrever no socket de controle: %v", err)
	}
}
