package mcpsetup

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	dommcp "github.com/lasfh/resqui/internal/domain/mcpsetup"
)

type fakeStore struct {
	status dommcp.Status
	err    error
	lastID string
	lastRO bool
}

func (f *fakeStore) Inspect(context.Context) (dommcp.Status, error) {
	return f.status, f.err
}

func (f *fakeStore) Install(_ context.Context, clientID string, readOnly bool) (dommcp.Status, error) {
	f.lastID = clientID
	f.lastRO = readOnly
	return f.status, f.err
}

func (f *fakeStore) Uninstall(_ context.Context, clientID string) (dommcp.Status, error) {
	f.lastID = clientID
	return f.status, f.err
}

func TestServiceSecurityRulesAndErrors(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := t.Context()

	t.Run("bloqueia chamadas vindas de MCP", func(t *testing.T) {
		t.Parallel()
		svc := NewService(&fakeStore{}, false, log)
		if _, err := svc.Get(ctx, true); apperr.KindOf(err) != apperr.Forbidden {
			t.Errorf("Get(fromMCP) = %v, quer Forbidden", err)
		}
		if _, err := svc.Install(ctx, dommcp.ClientCursor, false, true); apperr.KindOf(err) != apperr.Forbidden {
			t.Errorf("Install(fromMCP) = %v, quer Forbidden", err)
		}
		if _, err := svc.Uninstall(ctx, dommcp.ClientCursor, true); apperr.KindOf(err) != apperr.Forbidden {
			t.Errorf("Uninstall(fromMCP) = %v, quer Forbidden", err)
		}
	})

	t.Run("recusa ID fora da lista fechada", func(t *testing.T) {
		t.Parallel()
		svc := NewService(&fakeStore{}, false, log)
		if _, err := svc.Install(ctx, "../../etc/passwd", false, false); apperr.KindOf(err) != apperr.InvalidInput {
			t.Errorf("Install inválido = %v, quer InvalidInput", err)
		}
		if _, err := svc.Uninstall(ctx, "outro", false); apperr.KindOf(err) != apperr.InvalidInput {
			t.Errorf("Uninstall inválido = %v, quer InvalidInput", err)
		}
	})

	t.Run("store nil fica indisponivel no Get e NotImplemented na escrita", func(t *testing.T) {
		t.Parallel()
		svc := NewService(nil, true, log)
		st, err := svc.Get(ctx, false)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if st.Available || !st.Managed || len(st.Clients) != 0 {
			t.Errorf("status inesperado: %+v", st)
		}
		if _, err := svc.Install(ctx, dommcp.ClientCursor, false, false); apperr.KindOf(err) != apperr.NotImplemented {
			t.Errorf("Install sem store = %v, quer NotImplemented", err)
		}
		if _, err := svc.Uninstall(ctx, dommcp.ClientCursor, false); apperr.KindOf(err) != apperr.NotImplemented {
			t.Errorf("Uninstall sem store = %v, quer NotImplemented", err)
		}
	})

	t.Run("mapeia ErrMalformedConfig para Conflict e erro generico para Internal", func(t *testing.T) {
		t.Parallel()
		svc := NewService(&fakeStore{err: dommcp.ErrMalformedConfig}, false, log)
		if _, err := svc.Install(ctx, dommcp.ClientVSCode, false, false); apperr.KindOf(err) != apperr.Conflict {
			t.Errorf("Install malformado = %v, quer Conflict", err)
		}
		if _, err := svc.Uninstall(ctx, dommcp.ClientVSCode, false); apperr.KindOf(err) != apperr.Conflict {
			t.Errorf("Uninstall malformado = %v, quer Conflict", err)
		}

		svc2 := NewService(&fakeStore{err: errors.New("disco cheio")}, false, log)
		if _, err := svc2.Install(ctx, dommcp.ClientVSCode, false, false); apperr.KindOf(err) != apperr.Internal {
			t.Errorf("Install erro interno = %v, quer Internal", err)
		}
	})

	t.Run("sucesso repassa parametros e marca managed", func(t *testing.T) {
		t.Parallel()
		fs := &fakeStore{status: dommcp.Status{Available: true, Command: "/bin/resqui"}}
		svc := NewService(fs, true, log)
		st, err := svc.Install(ctx, dommcp.ClientClaudeDesktop, true, false)
		if err != nil {
			t.Fatalf("Install: %v", err)
		}
		if fs.lastID != dommcp.ClientClaudeDesktop || !fs.lastRO || !st.Managed {
			t.Errorf("estado inesperado: id=%q ro=%v managed=%v", fs.lastID, fs.lastRO, st.Managed)
		}
	})
}
