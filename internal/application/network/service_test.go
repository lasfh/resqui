package network

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
)

type fakePreference struct {
	allow bool
	err   error
}

func (f *fakePreference) AllowLAN() bool { return f.allow }
func (f *fakePreference) SetAllowLAN(allow bool) error {
	if f.err != nil {
		return f.err
	}
	f.allow = allow
	return nil
}

type fakeApplier struct {
	allow    bool
	managed  bool
	addrs    []string
	applyErr error
	calls    []bool
}

func (f *fakeApplier) AllowLAN() bool { return f.allow }
func (f *fakeApplier) Managed() bool  { return f.managed }
func (f *fakeApplier) LANAddresses() []string {
	if !f.allow {
		return nil
	}
	return f.addrs
}
func (f *fakeApplier) ApplyLAN(_ context.Context, allow bool) error {
	f.calls = append(f.calls, allow)
	if f.applyErr != nil {
		return f.applyErr
	}
	f.allow = allow
	return nil
}

func TestServiceGet(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	cases := []struct {
		name      string
		pref      Preference
		applier   Applier
		wantAllow bool
		wantAvail bool
		wantMgd   bool
		wantAddrs []string
	}{
		{
			name:      "sem dependencias",
			wantAddrs: []string{},
		},
		{
			name:      "gerenciado fica indisponivel",
			pref:      &fakePreference{},
			applier:   &fakeApplier{managed: true},
			wantMgd:   true,
			wantAddrs: []string{},
		},
		{
			name:      "disponivel e desligado",
			pref:      &fakePreference{},
			applier:   &fakeApplier{addrs: []string{"192.168.1.10"}},
			wantAvail: true,
			wantAddrs: []string{},
		},
		{
			name:      "disponivel e ligado",
			pref:      &fakePreference{allow: true},
			applier:   &fakeApplier{allow: true, addrs: []string{"192.168.1.10"}},
			wantAllow: true,
			wantAvail: true,
			wantAddrs: []string{"192.168.1.10"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			svc := NewService(c.pref, c.applier, log)
			got := svc.Get(context.Background())
			if got.AllowLAN != c.wantAllow || got.Available != c.wantAvail || got.Managed != c.wantMgd || !slices.Equal(got.Addresses, c.wantAddrs) {
				t.Errorf("Get() = %+v, quer allow=%v avail=%v mgd=%v addrs=%v",
					got, c.wantAllow, c.wantAvail, c.wantMgd, c.wantAddrs)
			}
		})
	}
}

func TestServiceSet(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("recusa MCP", func(t *testing.T) {
		t.Parallel()
		svc := NewService(&fakePreference{}, &fakeApplier{}, log)
		_, err := svc.Set(context.Background(), true, true)
		var appErr *apperr.Error
		if !errors.As(err, &appErr) || appErr.Kind != apperr.Forbidden {
			t.Fatalf("erro = %v, quer Forbidden", err)
		}
	})

	t.Run("recusa modo gerenciado", func(t *testing.T) {
		t.Parallel()
		svc := NewService(&fakePreference{}, &fakeApplier{managed: true}, log)
		_, err := svc.Set(context.Background(), true, false)
		var appErr *apperr.Error
		if !errors.As(err, &appErr) || appErr.Kind != apperr.Forbidden {
			t.Fatalf("erro = %v, quer Forbidden", err)
		}
	})

	t.Run("recusa sem preferencia ou applier", func(t *testing.T) {
		t.Parallel()
		svc := NewService(nil, nil, log)
		_, err := svc.Set(context.Background(), true, false)
		var appErr *apperr.Error
		if !errors.As(err, &appErr) || appErr.Kind != apperr.NotImplemented {
			t.Fatalf("erro = %v, quer NotImplemented", err)
		}
	})

	t.Run("aplica e salva com sucesso", func(t *testing.T) {
		t.Parallel()
		pref := &fakePreference{}
		applier := &fakeApplier{addrs: []string{"192.168.1.25"}}
		svc := NewService(pref, applier, log)
		st, err := svc.Set(context.Background(), true, false)
		if err != nil {
			t.Fatalf("Set() erro = %v", err)
		}
		if !st.AllowLAN || !pref.allow || !slices.Equal(st.Addresses, []string{"192.168.1.25"}) {
			t.Errorf("estado inesperado: %+v (pref=%v)", st, pref.allow)
		}
	})

	t.Run("nao persiste quando ApplyLAN falha", func(t *testing.T) {
		t.Parallel()
		pref := &fakePreference{}
		applier := &fakeApplier{applyErr: errors.New("bind falhou")}
		svc := NewService(pref, applier, log)
		if _, err := svc.Set(context.Background(), true, false); err == nil {
			t.Fatal("esperava erro quando ApplyLAN falha")
		}
		if pref.allow {
			t.Error("não deveria gravar preferência após falha ao aplicar")
		}
	})

	t.Run("reverte ApplyLAN quando salvar falha", func(t *testing.T) {
		t.Parallel()
		pref := &fakePreference{err: errors.New("disco cheio")}
		applier := &fakeApplier{allow: false}
		svc := NewService(pref, applier, log)
		if _, err := svc.Set(context.Background(), true, false); err == nil {
			t.Fatal("esperava erro quando SetAllowLAN falha")
		}
		if applier.allow {
			t.Error("deveria ter revertido ApplyLAN para false")
		}
		if !slices.Equal(applier.calls, []bool{true, false}) {
			t.Errorf("chamadas em ApplyLAN = %v, quer [true false]", applier.calls)
		}
	})
}
