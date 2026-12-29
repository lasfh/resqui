package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type callLog struct {
	failures map[string]error
	calls    []string
}

func (l *callLog) record(format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	l.calls = append(l.calls, call)
	method, _, _ := strings.Cut(call, " ")
	return l.failures[method]
}

type fakeRepo struct {
	*callLog
	collections []*collection.Collection
	services    []domsvc.MockService
	saved       *domsvc.MockService
}

func (r *fakeRepo) GetCollection(_ context.Context, id string) (*collection.Collection, error) {
	if err := r.record("repo.GetCollection %s", id); err != nil {
		return nil, err
	}
	for _, c := range r.collections {
		if c.ID == id {
			return c, nil
		}
	}
	return nil, shared.ErrNotFound
}

func (r *fakeRepo) ListServices(_ context.Context, collectionID string, withContent bool) ([]domsvc.MockService, error) {
	if err := r.record("repo.ListServices %s content=%t", collectionID, withContent); err != nil {
		return nil, err
	}
	var out []domsvc.MockService
	for _, s := range r.services {
		if s.CollectionID == collectionID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (r *fakeRepo) CreateService(_ context.Context, svc *domsvc.MockService) error {
	if err := r.record("repo.CreateService %s %q id=%q approved=%t", svc.CollectionID, svc.Name, svc.ID, svc.Approved); err != nil {
		return err
	}
	svc.ID = "novo"
	r.saved = svc
	return nil
}

func (r *fakeRepo) GetService(_ context.Context, id string) (domsvc.MockService, error) {
	if err := r.record("repo.GetService %s", id); err != nil {
		return domsvc.MockService{}, err
	}
	for _, s := range r.services {
		if s.ID == id {
			return s, nil
		}
	}
	return domsvc.MockService{}, shared.ErrNotFound
}

// Preserva Approved, Enabled e CollectionID do registro existente, como o banco.
func (r *fakeRepo) UpdateService(_ context.Context, svc *domsvc.MockService) error {
	if err := r.record("repo.UpdateService %s %q", svc.ID, svc.Name); err != nil {
		return err
	}
	for _, existing := range r.services {
		if existing.ID == svc.ID {
			svc.Approved, svc.Enabled, svc.CollectionID = existing.Approved, existing.Enabled, existing.CollectionID
			r.saved = svc
			return nil
		}
	}
	return shared.ErrNotFound
}

func (r *fakeRepo) DeleteService(_ context.Context, id string) error {
	return r.record("repo.DeleteService %s", id)
}

func (r *fakeRepo) SetServiceApproved(_ context.Context, id string, approved bool) error {
	return r.record("repo.SetServiceApproved %s %t", id, approved)
}

func (r *fakeRepo) SetServiceEnabled(_ context.Context, id string, enabled bool) error {
	return r.record("repo.SetServiceEnabled %s %t", id, enabled)
}

type fakeManager struct {
	*callLog
	statuses  map[string]domsvc.ServiceStatus
	presets   []domsvc.ServicePreset
	image     domsvc.ServiceImageInfo
	images    []string
	saved     *domsvc.MockService
	backlog   []domsvc.ServiceLogLine
	dropped   uint64
	reset     bool
	events    chan domsvc.ServiceEvent
	cancelled bool
}

func (m *fakeManager) Status(serviceID string) domsvc.ServiceStatus {
	if st, ok := m.statuses[serviceID]; ok {
		return st
	}
	return domsvc.ServiceStatus{ServiceID: serviceID, State: domsvc.ServiceStateStopped}
}

func (m *fakeManager) Saved(ctx context.Context, svc domsvc.MockService) {
	_ = m.record("manager.Saved %s ctxValid=%t", svc.ID, ctx.Err() == nil)
	m.saved = &svc
}

func (m *fakeManager) Approve(_ context.Context, serviceID string) error {
	return m.record("manager.Approve %s", serviceID)
}

func (m *fakeManager) Start(_ context.Context, serviceID string) error {
	return m.record("manager.Start %s", serviceID)
}

func (m *fakeManager) Stop(_ context.Context, serviceID string) error {
	return m.record("manager.Stop %s", serviceID)
}

func (m *fakeManager) Restart(_ context.Context, serviceID string) error {
	return m.record("manager.Restart %s", serviceID)
}

func (m *fakeManager) Delete(_ context.Context, serviceID string) error {
	return m.record("manager.Delete %s", serviceID)
}

func (m *fakeManager) Pull(ctx context.Context, serviceID, image string) error {
	return m.record("manager.Pull %s %s ctxValid=%t", serviceID, image, ctx.Err() == nil)
}

func (m *fakeManager) CancelPull(serviceID string) {
	_ = m.record("manager.CancelPull %s", serviceID)
}

func (m *fakeManager) Image(_ context.Context, ref string) (domsvc.ServiceImageInfo, error) {
	if err := m.record("manager.Image %s", ref); err != nil {
		return domsvc.ServiceImageInfo{}, err
	}
	return m.image, nil
}

func (m *fakeManager) LocalImages(context.Context) ([]string, error) {
	if err := m.record("manager.LocalImages"); err != nil {
		return nil, err
	}
	return m.images, nil
}

func (m *fakeManager) Presets() []domsvc.ServicePreset { return m.presets }

func (m *fakeManager) Subscribe(serviceID string, after uint64, locale i18n.Locale) (domsvc.ServiceStatus, []domsvc.ServiceLogLine, uint64, bool, <-chan domsvc.ServiceEvent, func()) {
	_ = m.record("manager.Subscribe %s after=%d locale=%s", serviceID, after, locale)
	return m.Status(serviceID), m.backlog, m.dropped, m.reset, m.events, func() { m.cancelled = true }
}

type fakeEngineError struct{ st mock.MockIsolationStatus }

func (e *fakeEngineError) Error() string { return "sem motor" }

func (e *fakeEngineError) EngineStatus() mock.MockIsolationStatus { return e.st }

type testFixture struct {
	*callLog
	repo    *fakeRepo
	manager *fakeManager
	log     bytes.Buffer
}

func newFixture() *testFixture {
	log := &callLog{failures: map[string]error{}}
	return &testFixture{
		callLog: log,
		repo: &fakeRepo{callLog: log,
			collections: []*collection.Collection{
				{ID: "c1", Name: "Loja"},
				{ID: "c2", Name: "Do agente", Origin: collection.OriginMCP},
			},
			services: []domsvc.MockService{
				testService("s1", "c1", "api", true),
				testService("s2", "c1", "importado", false),
				testService("s3", "c2", "do-agente", true),
			},
		},
		manager: &fakeManager{callLog: log, presets: []domsvc.ServicePreset{
			{ID: domsvc.ServicePresetNode, Name: "Node", Image: "node:lts-alpine", Port: 8080, MemoryMiB: 512, ReadyTimeoutSec: 30},
			{ID: domsvc.ServicePresetGo, Name: "Go", Image: "golang:1-alpine", Port: 8080, MemoryMiB: 1024, ReadyTimeoutSec: 120},
		}},
	}
}

func testService(id, collectionID, name string, approved bool) domsvc.MockService {
	return domsvc.MockService{
		ID: id, CollectionID: collectionID, Name: name, Approved: approved,
		Mode: domsvc.MockServiceModeImage, Image: "resqui-teste:1", Port: 8080, PathPrefix: "/" + name,
		Env: []domsvc.ServiceEnv{
			{Name: "API_KEY", Value: "s3gr3d0", Secret: true},
			{Name: "MODO", Value: "dev"},
		},
		Files: []domsvc.ServiceFile{{Path: "server.js", Content: "console.log('oi')\n"}},
	}
}

// Passa nil literal quando sem manager para não encaixotar ponteiro tipado nil.
func (f *testFixture) service() *Service {
	var manager serviceManager
	if f.manager != nil {
		manager = f.manager
	}
	return NewService(f.repo, manager, slog.New(slog.NewTextHandler(&f.log, &slog.HandlerOptions{Level: slog.LevelDebug})))
}

func (f *testFixture) assertCalls(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(f.calls, want) {
		t.Errorf("os dublês receberam\n  %s\nquer\n  %s", strings.Join(f.calls, "\n  "), strings.Join(want, "\n  "))
	}
}

func (f *testFixture) assertLog(t *testing.T, records int, want ...string) {
	t.Helper()
	if got := strings.Count(f.log.String(), "\n"); got != records {
		t.Errorf("%d registros no log, quer %d:\n%s", got, records, f.log.String())
	}
	for _, substr := range want {
		if !strings.Contains(f.log.String(), substr) {
			t.Errorf("o log não tem %q:\n%s", substr, f.log.String())
		}
	}
}

func assertFailure(t *testing.T, err error, kind apperr.Kind, msg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("sem erro; queria %q", msg)
	}
	if err.Error() != msg {
		t.Errorf("mensagem = %q, quer %q", err.Error(), msg)
	}
	if got := apperr.KindOf(err); got != kind {
		t.Errorf("tipo = %d, quer %d", got, kind)
	}
}

func assertActionError(t *testing.T, err error, state, reason string) *ActionError {
	t.Helper()
	var action *ActionError
	if !errors.As(err, &action) {
		t.Fatalf("erro = %v (%T), quer um ActionError", err, err)
	}
	if action.State != state || action.Reason(i18n.PtBR) != reason {
		t.Errorf("recusa = estado %q, motivo %q; quer %q e %q", action.State, action.Reason(i18n.PtBR), state, reason)
	}
	if got := apperr.KindOf(err); got != apperr.Conflict {
		t.Errorf("tipo = %d, quer conflito", got)
	}
	return action
}

var errDisk = errors.New("disco cheio")
