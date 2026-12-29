package websocket

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	svcwebsocket "github.com/lasfh/resqui/internal/application/websocket"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type logEntry struct {
	ctx context.Context
	r   slog.Record
}

type logCapture struct {
	mu      sync.Mutex
	entries []logEntry
}

func (g *logCapture) Enabled(context.Context, slog.Level) bool { return true }

func (g *logCapture) Handle(ctx context.Context, r slog.Record) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.entries = append(g.entries, logEntry{ctx, r})
	return nil
}

func (g *logCapture) WithAttrs([]slog.Attr) slog.Handler { return g }

func (g *logCapture) WithGroup(string) slog.Handler { return g }

func (g *logCapture) snapshot() []logEntry {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]logEntry(nil), g.entries...)
}

func TestRejectedHandshakeIsLogged(t *testing.T) {
	var log logCapture
	svc := newFakeService(func(context.Context, svcwebsocket.ConnControl) error { return nil })
	addr := startServer(t, NewHandler(svc, slog.New(&log), nil), func(r *http.Request) *http.Request {
		return r.WithContext(context.WithValue(r.Context(), requestMarker{}, "do aperto de mão"))
	})
	_, resp, err := websocket.Dial(t.Context(), addr, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{"http://site-qualquer.example"}}})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("origem de outro site = %v (%v), quer 403", resp, err)
	}

	entries := log.snapshot()
	if len(entries) != 1 {
		t.Fatalf("%d registros no log, quer 1: %+v", len(entries), entries)
	}
	entry := entries[0]
	if entry.r.Level != slog.LevelDebug || entry.r.Message != "aperto de mão do socket de controle recusado" {
		t.Errorf("registro = %s %q, quer o de depuração do aperto de mão recusado", entry.r.Level, entry.r.Message)
	}
	cause := ""
	entry.r.Attrs(func(a slog.Attr) bool {
		if a.Key == "error" {
			cause = a.Value.String()
		}
		return true
	})
	if !strings.Contains(cause, `request Origin "site-qualquer.example" is not authorized`) || entry.r.NumAttrs() != 1 {
		t.Errorf("o registro leva %d campos e a causa %q; quer só o erro, com a origem recusada", entry.r.NumAttrs(), cause)
	}
	if entry.ctx.Value(requestMarker{}) != "do aperto de mão" {
		t.Error("o registro não foi feito com o contexto do pedido")
	}
}

func TestSessionDoesNotLog(t *testing.T) {
	sessions := map[string]func(ctx context.Context, control svcwebsocket.ConnControl) error{
		"a sessão que corre bem": func(ctx context.Context, control svcwebsocket.ConnControl) error {
			_ = control.Write(ctx, dto.WSServerFrame{Type: "open"})
			control.Close()
			return nil
		},
		"a recusa de entrada": func(context.Context, svcwebsocket.ConnControl) error {
			return i18n.New("informe a requisição a conectar")
		},
		"a recusa com tipo de falha do servidor": func(context.Context, svcwebsocket.ConnControl) error {
			return apperr.FromRepository(errors.New("disco cheio"), i18n.New("buscar coleção"))
		},
		"o erro que ninguém classificou": func(context.Context, svcwebsocket.ConnControl) error {
			return errors.New("o engine quebrou")
		},
	}
	for name, session := range sessions {
		t.Run(name, func(t *testing.T) {
			var log logCapture
			svc := newFakeService(session)
			conn := dialWS(t, startServer(t, NewHandler(svc, slog.New(&log), nil), nil), nil)
			readFrame(t, conn)
			if closeMsg := readClose(t, conn); closeMsg != normalClose {
				t.Errorf("fim = %v, quer o fechamento normal", closeMsg)
			}
			svc.wait(t)
			if entries := log.snapshot(); len(entries) != 0 {
				t.Errorf("%d registros no log, quer nenhum: %q", len(entries), entries[0].r.Message)
			}
		})
	}
}
