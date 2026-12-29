package mock

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// callLog registra chamadas de todos os dublês em ordem para verificar a sequência.
type callLog struct {
	failures map[string]error // chave "dublê.Método"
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
	configs     map[string]dommock.MockConfig
	mocks       []*dommock.Mock
	services    []domsvc.MockService
	saved       *dommock.Mock
	savedCfg    *dommock.MockConfig
}

func (r *fakeRepo) ListMockConfigs(context.Context) ([]dommock.MockConfig, error) {
	if err := r.record("repo.ListMockConfigs"); err != nil {
		return nil, err
	}
	out := []dommock.MockConfig{}
	for _, cfg := range r.configs {
		cfg.Seed = ""
		out = append(out, cfg)
	}
	slices.SortFunc(out, func(a, b dommock.MockConfig) int { return a.Port - b.Port })
	return out, nil
}

func (r *fakeRepo) ListCollections(context.Context) ([]*collection.Collection, error) {
	if err := r.record("repo.ListCollections"); err != nil {
		return nil, err
	}
	return r.collections, nil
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

func (r *fakeRepo) GetMockConfig(_ context.Context, collectionID string) (dommock.MockConfig, error) {
	if err := r.record("repo.GetMockConfig %s", collectionID); err != nil {
		return dommock.MockConfig{}, err
	}
	if cfg, ok := r.configs[collectionID]; ok {
		return cfg, nil
	}
	return dommock.MockConfig{CollectionID: collectionID, Port: 8081}, nil
}

func (r *fakeRepo) SaveMockConfig(_ context.Context, cfg dommock.MockConfig) error {
	if err := r.record("repo.SaveMockConfig %s enabled=%t port=%d seed=%s", cfg.CollectionID, cfg.Enabled, cfg.Port, cfg.Seed); err != nil {
		return err
	}
	r.savedCfg = &cfg
	if r.configs == nil {
		r.configs = map[string]dommock.MockConfig{}
	}
	r.configs[cfg.CollectionID] = cfg
	return nil
}

func (r *fakeRepo) ListMocks(_ context.Context, collectionID string) ([]*dommock.Mock, error) {
	if err := r.record("repo.ListMocks %s", collectionID); err != nil {
		return nil, err
	}
	out := []*dommock.Mock{}
	for _, m := range r.mocks {
		if m.CollectionID == collectionID {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *fakeRepo) ListMockSources(_ context.Context, collectionID string) ([]dommock.MockSource, error) {
	if err := r.record("repo.ListMockSources %s", collectionID); err != nil {
		return nil, err
	}
	out := []dommock.MockSource{}
	for _, m := range r.mocks {
		if m.CollectionID == collectionID && m.IsCode() && m.Enabled {
			out = append(out, dommock.MockSource{ID: m.ID, Method: m.Method, Path: m.Path, Code: m.Code})
		}
	}
	return out, nil
}

func (r *fakeRepo) CreateMock(_ context.Context, m *dommock.Mock) error {
	if err := r.record("repo.CreateMock %s %q", m.CollectionID, m.Name); err != nil {
		return err
	}
	if !slices.ContainsFunc(r.collections, func(c *collection.Collection) bool { return c.ID == m.CollectionID }) {
		return shared.ErrNotFound
	}
	m.ID = "novo"
	r.saved = m
	r.mocks = append(r.mocks, m)
	return nil
}

func (r *fakeRepo) GetMock(_ context.Context, id string) (*dommock.Mock, error) {
	if err := r.record("repo.GetMock %s", id); err != nil {
		return nil, err
	}
	for _, m := range r.mocks {
		if m.ID == id {
			cp := *m
			return &cp, nil
		}
	}
	return nil, shared.ErrNotFound
}

func (r *fakeRepo) UpdateMock(_ context.Context, m *dommock.Mock) error {
	if err := r.record("repo.UpdateMock %s", m.ID); err != nil {
		return err
	}
	r.saved = m
	return nil
}

func (r *fakeRepo) DeleteMock(_ context.Context, id string) error {
	if err := r.record("repo.DeleteMock %s", id); err != nil {
		return err
	}
	i := slices.IndexFunc(r.mocks, func(m *dommock.Mock) bool { return m.ID == id })
	if i < 0 {
		return shared.ErrNotFound
	}
	r.mocks = slices.Delete(r.mocks, i, i+1)
	return nil
}

func (r *fakeRepo) ListServices(_ context.Context, collectionID string, withContent bool) ([]domsvc.MockService, error) {
	if err := r.record("repo.ListServices %s content=%t", collectionID, withContent); err != nil {
		return nil, err
	}
	out := []domsvc.MockService{}
	for _, s := range r.services {
		if s.CollectionID == collectionID {
			out = append(out, s)
		}
	}
	return out, nil
}

type fakeManager struct {
	*callLog
	running map[string]string
	applied *dommock.MockConfig
}

func (m *fakeManager) Status(collectionID string) (bool, string) {
	_ = m.record("manager.Status %s", collectionID)
	url, ok := m.running[collectionID]
	return ok, url
}

func (m *fakeManager) Apply(cfg dommock.MockConfig) error {
	if err := m.record("manager.Apply %s enabled=%t port=%d", cfg.CollectionID, cfg.Enabled, cfg.Port); err != nil {
		return err
	}
	m.applied = &cfg
	if m.running == nil {
		m.running = map[string]string{}
	}
	if cfg.Enabled {
		m.running[cfg.CollectionID] = fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
	} else {
		delete(m.running, cfg.CollectionID)
	}
	return nil
}

type fakeExecutor struct {
	*callLog
	state    string
	live     bool
	tried    *dommock.MockTryRequest
	reloaded *mockserver.Program
}

func (e *fakeExecutor) Try(ctx context.Context, req dommock.MockTryRequest) dommock.MockTryResult {
	_ = e.record("executor.Try %s ctxValid=%t", req.Path, ctx.Err() == nil)
	e.tried = &req
	return dommock.MockTryResult{Response: &dommock.MockHTTPResponse{Status: 201, Body: "do executor"}}
}

func (e *fakeExecutor) State(_ context.Context, collectionID string) (string, bool, error) {
	if err := e.record("executor.State %s", collectionID); err != nil {
		return "", e.live, err
	}
	return e.state, e.live, nil
}

func (e *fakeExecutor) Reset(ctx context.Context, prog mockserver.Program) error {
	if err := e.record("executor.Reset %s seed=%s sources=%d ctxValid=%t", prog.CollectionID, prog.Seed, len(prog.Sources), ctx.Err() == nil); err != nil {
		return err
	}
	e.reloaded = &prog
	return nil
}

func (e *fakeExecutor) Stop(collectionID string) {
	_ = e.record("executor.Stop %s", collectionID)
}

type isolatedExecutor struct {
	*fakeExecutor
	isolation string
}

func (e isolatedExecutor) Isolation() string { return e.isolation }

type fakeServices struct {
	*callLog
	statuses map[string]string
}

func (s *fakeServices) Status(serviceID string) domsvc.ServiceStatus {
	_ = s.record("services.Status %s", serviceID)
	state, ok := s.statuses[serviceID]
	if !ok {
		state = domsvc.ServiceStateStopped
	}
	return domsvc.ServiceStatus{ServiceID: serviceID, State: state}
}

func (s *fakeServices) OnPortStarted(collectionID string, viaUI bool) {
	_ = s.record("services.OnPortStarted %s viaUI=%t", collectionID, viaUI)
}

func (s *fakeServices) OnPortStopped(collectionID string) {
	_ = s.record("services.OnPortStopped %s", collectionID)
}

func (s *fakeServices) RemoveCollection(collectionID string) {
	_ = s.record("services.RemoveCollection %s", collectionID)
}

type testFixture struct {
	*callLog
	repo     *fakeRepo
	manager  *fakeManager
	executor executor
	services *fakeServices
	log      bytes.Buffer
}

func newFixture() *testFixture {
	log := &callLog{failures: map[string]error{}}
	return &testFixture{
		callLog: log,
		repo: &fakeRepo{callLog: log, collections: []*collection.Collection{
			{ID: "c1", Name: "Loja"},
			{ID: "c2", Name: "Do agente", Origin: collection.OriginMCP},
		}},
		manager:  &fakeManager{callLog: log},
		executor: &fakeExecutor{callLog: log},
		services: &fakeServices{callLog: log},
	}
}

// service evita passar ponteiro tipado nil em interfaces opcionais.
func (f *testFixture) service() *Service {
	var (
		manager  mockManager
		services serviceManager
	)
	if f.manager != nil {
		manager = f.manager
	}
	if f.services != nil {
		services = f.services
	}
	return NewService(f.repo, manager, f.executor, services, slog.New(slog.NewTextHandler(&f.log, nil)))
}

func (f *testFixture) resetCalls() { f.calls = nil }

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

var errDisk = errors.New("disco cheio")

func isRecent(t time.Time) bool {
	return !t.IsZero() && time.Since(t) < time.Minute
}

const sampleCode = "function handle(req, ctx) { return {status: 201} }"

func fixedMock(id, name string) *dommock.Mock {
	return &dommock.Mock{ID: id, CollectionID: "c1", Name: name, Method: "GET", Path: "/" + name, Status: 200, Enabled: true, Headers: []shared.KeyValue{}}
}

func codeMock(id, name string) *dommock.Mock {
	m := fixedMock(id, name)
	m.Kind, m.Code = dommock.MockKindCode, sampleCode
	return m
}
