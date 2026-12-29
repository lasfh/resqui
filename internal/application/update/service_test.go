package update

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	domupdate "github.com/lasfh/resqui/internal/domain/update"
)

type fakePreference struct {
	mu      sync.Mutex
	enabled bool
	saveErr error
}

func (f *fakePreference) UpdateCheckEnabled() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.enabled
}

func (f *fakePreference) SetUpdateCheckEnabled(enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	f.enabled = enabled
	return nil
}

type fakeFetcher struct {
	mu      sync.Mutex
	release domupdate.Release
	err     error
	calls   atomic.Int32
}

func (f *fakeFetcher) FetchLatest(_ context.Context) (domupdate.Release, error) {
	f.calls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.release, f.err
}

func TestServiceCheckAndToggle(t *testing.T) {
	t.Parallel()
	pref := &fakePreference{enabled: true}
	fetcher := &fakeFetcher{release: domupdate.Release{Version: "0.2.0", URL: "https://github.com/lasfh/resqui/releases/tag/v0.2.0"}}
	svc := NewService("v0.1.0", false, pref, fetcher, slog.New(slog.DiscardHandler))

	st := svc.Status(context.Background())
	if !st.Available || !st.Enabled || st.UpdateAvailable || st.CurrentVersion != "0.1.0" {
		t.Fatalf("status inicial inesperado: %+v", st)
	}

	st, err := svc.CheckNow(context.Background(), false)
	if err != nil {
		t.Fatalf("CheckNow: %v", err)
	}
	if !st.UpdateAvailable || st.LatestVersion != "0.2.0" || st.CheckedAt == nil {
		t.Fatalf("status após CheckNow inesperado: %+v", st)
	}
	if ver, url, ok := svc.AvailableUpdate(); !ok || ver != "0.2.0" || url == "" {
		t.Fatalf("AvailableUpdate() = (%q, %q, %v)", ver, url, ok)
	}

	// Desligar esconde o aviso na UI e na bandeja.
	st, err = svc.SetEnabled(context.Background(), false, false)
	if err != nil {
		t.Fatalf("SetEnabled(false): %v", err)
	}
	if st.Enabled || st.UpdateAvailable {
		t.Fatalf("status após desligar inesperado: %+v", st)
	}
	if _, _, ok := svc.AvailableUpdate(); ok {
		t.Fatal("esperava AvailableUpdate() = false quando desligado")
	}

	// Versão igual não sinaliza atualização.
	fetcher.mu.Lock()
	fetcher.release = domupdate.Release{Version: "0.1.0", URL: "https://github.com/lasfh/resqui/releases/tag/v0.1.0"}
	fetcher.mu.Unlock()
	if _, err := svc.SetEnabled(context.Background(), true, false); err != nil {
		t.Fatalf("SetEnabled(true): %v", err)
	}
	st, err = svc.CheckNow(context.Background(), false)
	if err != nil {
		t.Fatalf("CheckNow versão igual: %v", err)
	}
	if st.UpdateAvailable {
		t.Fatalf("não esperava atualização para a mesma versão: %+v", st)
	}

	// Erro do fetcher vira mensagem segura em LastError.
	fetcher.mu.Lock()
	fetcher.err = errors.New("boom")
	fetcher.mu.Unlock()
	st, err = svc.CheckNow(context.Background(), false)
	if err != nil {
		t.Fatalf("CheckNow com falha de rede não deve retornar erro HTTP: %v", err)
	}
	if st.LastError == "" {
		t.Fatal("esperava LastError preenchido")
	}
}

func TestServiceRestrictions(t *testing.T) {
	t.Parallel()
	pref := &fakePreference{enabled: true}
	fetcher := &fakeFetcher{}

	svc := NewService("0.1.0", false, pref, fetcher, slog.New(slog.DiscardHandler))
	if _, err := svc.SetEnabled(context.Background(), false, true); apperr.KindOf(err) != apperr.Forbidden {
		t.Errorf("MCP em SetEnabled: %v", err)
	}
	if _, err := svc.CheckNow(context.Background(), true); apperr.KindOf(err) != apperr.Forbidden {
		t.Errorf("MCP em CheckNow: %v", err)
	}

	managed := NewService("0.1.0", true, pref, fetcher, slog.New(slog.DiscardHandler))
	if st := managed.Status(context.Background()); st.Available || !st.Managed || st.Enabled {
		t.Errorf("status gerenciado inesperado: %+v", st)
	}
	if _, err := managed.SetEnabled(context.Background(), true, false); apperr.KindOf(err) != apperr.Forbidden {
		t.Errorf("managed em SetEnabled: %v", err)
	}
	if _, err := managed.CheckNow(context.Background(), false); apperr.KindOf(err) != apperr.Forbidden {
		t.Errorf("managed em CheckNow: %v", err)
	}

	disabled := NewService("0.1.0", false, nil, nil, slog.New(slog.DiscardHandler))
	if _, err := disabled.SetEnabled(context.Background(), true, false); apperr.KindOf(err) != apperr.NotImplemented {
		t.Errorf("sem deps em SetEnabled: %v", err)
	}
	if _, err := disabled.CheckNow(context.Background(), false); apperr.KindOf(err) != apperr.NotImplemented {
		t.Errorf("sem deps em CheckNow: %v", err)
	}
}

func TestServiceStartRespectsContextAndWake(t *testing.T) {
	t.Parallel()
	pref := &fakePreference{enabled: false}
	fetcher := &fakeFetcher{release: domupdate.Release{Version: "0.2.0", URL: "https://github.com/lasfh/resqui/releases/tag/v0.2.0"}}
	svc := NewService("0.1.0", false, pref, fetcher, slog.New(slog.DiscardHandler))
	svc.initialDelay = 10 * time.Millisecond
	svc.interval = time.Hour

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	time.Sleep(35 * time.Millisecond)
	if fetcher.calls.Load() != 0 {
		t.Fatalf("não deveria consultar com preferência desligada, calls=%d", fetcher.calls.Load())
	}

	if _, err := svc.SetEnabled(context.Background(), true, false); err != nil {
		t.Fatalf("SetEnabled(true): %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for fetcher.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if fetcher.calls.Load() != 1 {
		t.Fatalf("esperava 1 consulta após wake, obteve %d", fetcher.calls.Load())
	}
}
