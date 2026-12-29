package collection

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	domcol "github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type callerMarker struct{}

type callLog struct {
	failures map[string]error
	calls    []string
	contexts []string
}

func (r *callLog) record(format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	method, _, _ := strings.Cut(call, " ")
	return r.failures[method]
}

func (r *callLog) observeCtx(ctx context.Context, call string) {
	state := "vale"
	if ctx.Err() != nil {
		state = "caiu"
	}
	if ctx.Value(callerMarker{}) == nil {
		state += ", e não saiu do contexto de quem pediu"
	}
	r.contexts = append(r.contexts, call+": "+state)
}

var createdAt = shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

var storedOptions = domcol.RunOptions{TimeoutSeconds: 45, HTTPVersion: domcol.HTTPVersion2, CookieJar: true}

func savedCollection() *domcol.Collection {
	return &domcol.Collection{
		ID: "c1", Name: "Loja", Description: "A API da loja",
		Auth:      domcol.Auth{Type: "bearer", Token: "t"},
		Headers:   []shared.KeyValue{{Key: "X-Loja", Value: "1", Enabled: true}},
		Variables: []shared.KeyValue{{Key: "base", Value: "http://x", Enabled: true, Secret: true}},
		Options:   storedOptions,
		Scripts:   script.Scripts{PreRequest: "a()", Test: "b()"},
		CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

func sourceLink() *domcol.CollectionSource {
	return &domcol.CollectionSource{Key: "file:///loja.json", Path: "api/loja.json", SyncedAt: createdAt}
}

func sampleFolders() []*domcol.Folder {
	return []*domcol.Folder{{ID: "p1", CollectionID: "c1", Name: "Pasta", Position: 1}}
}

func sampleRequests() []*domcol.Request {
	return []*domcol.Request{
		{ID: "r1", CollectionID: "c1", FolderID: new("p1"), Name: "Buscar", Method: "GET", Position: 1},
		{ID: "r2", CollectionID: "c1", Name: "Criar", Method: "POST", Position: 2},
	}
}

type fakeRepo struct {
	*callLog
	existing *domcol.Collection
	written  *domcol.Collection
}

func (r *fakeRepo) current() *domcol.Collection {
	if r.existing == nil {
		return savedCollection()
	}
	cp := *r.existing
	return &cp
}

func (r *fakeRepo) ListCollections(ctx context.Context) ([]*domcol.Collection, error) {
	r.observeCtx(ctx, "repo.ListCollections")
	if err := r.record("repo.ListCollections"); err != nil {
		return nil, err
	}
	return []*domcol.Collection{r.current()}, nil
}

func (r *fakeRepo) CreateCollection(ctx context.Context, c *domcol.Collection) error {
	r.observeCtx(ctx, "repo.CreateCollection")
	if err := r.record("repo.CreateCollection %q origin=%q", c.Name, c.Origin); err != nil {
		return err
	}
	c.ID = "nova"
	r.written = c
	return nil
}

func (r *fakeRepo) GetCollection(ctx context.Context, id string) (*domcol.Collection, error) {
	r.observeCtx(ctx, "repo.GetCollection")
	if err := r.record("repo.GetCollection %s", id); err != nil {
		return nil, err
	}
	c := r.current()
	if c.ID != id {
		return nil, shared.ErrNotFound
	}
	return c, nil
}

func (r *fakeRepo) UpdateCollection(ctx context.Context, c *domcol.Collection) error {
	r.observeCtx(ctx, "repo.UpdateCollection")
	if err := r.record("repo.UpdateCollection %s origin=%q", c.ID, c.Origin); err != nil {
		return err
	}
	r.written = c
	return nil
}

func (r *fakeRepo) DeleteCollection(ctx context.Context, id string) error {
	r.observeCtx(ctx, "repo.DeleteCollection")
	return r.record("repo.DeleteCollection %s", id)
}

func (r *fakeRepo) DeleteOAuthTokensByPrefix(ctx context.Context, prefix string) (int64, error) {
	r.observeCtx(ctx, "repo.DeleteOAuthTokensByPrefix")
	if err := r.record("repo.DeleteOAuthTokensByPrefix %s", prefix); err != nil {
		return 0, err
	}
	return 2, nil
}

func (r *fakeRepo) ListFolders(ctx context.Context, collectionID string) ([]*domcol.Folder, error) {
	r.observeCtx(ctx, "repo.ListFolders")
	if err := r.record("repo.ListFolders %s", collectionID); err != nil {
		return nil, err
	}
	return sampleFolders(), nil
}

func (r *fakeRepo) ListRequests(ctx context.Context, collectionID string) ([]*domcol.Request, error) {
	r.observeCtx(ctx, "repo.ListRequests")
	if err := r.record("repo.ListRequests %s", collectionID); err != nil {
		return nil, err
	}
	return sampleRequests(), nil
}

func (r *fakeRepo) MergeCollectionVariables(ctx context.Context, id string, patches []shared.VariablePatch) (*shared.MergeResult, error) {
	r.observeCtx(ctx, "repo.MesclarVariaveisColecao")
	keys := make([]string, len(patches))
	for i, v := range patches {
		keys[i] = v.Key
	}
	if err := r.record("repo.MesclarVariaveisColecao %s %q", id, keys); err != nil {
		return nil, err
	}
	return &shared.MergeResult{
		Name:      "Loja",
		Variables: []shared.KeyValue{{Key: "token", Value: "abc", Enabled: true}},
		Report:    shared.MergeReport{Created: keys},
	}, nil
}

type fakeMocks struct {
	*callLog
}

func (m *fakeMocks) StopForCollection(ctx context.Context, collectionID string) {
	m.observeCtx(ctx, "mocks.EncerrarDaColecao")
	_ = m.record("mocks.EncerrarDaColecao %s", collectionID)
}

type logRecorder struct {
	*callLog
	lines *[]string
}

func (d logRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (d logRecorder) Handle(ctx context.Context, r slog.Record) error {
	d.observeCtx(ctx, "log")
	line := r.Level.String() + " " + r.Message
	r.Attrs(func(a slog.Attr) bool {
		line += fmt.Sprintf(" %s=%v", a.Key, a.Value)
		return true
	})
	*d.lines = append(*d.lines, line)
	return nil
}

func (d logRecorder) WithAttrs([]slog.Attr) slog.Handler { return d }

func (d logRecorder) WithGroup(string) slog.Handler { return d }

type fixture struct {
	*callLog
	repo *fakeRepo
	svc  *Service
	log  []string
}

func newFixture(failures map[string]error) *fixture {
	f := &fixture{callLog: &callLog{failures: failures}}
	f.repo = &fakeRepo{callLog: f.callLog}
	f.svc = NewService(f.repo, &fakeMocks{callLog: f.callLog}, slog.New(logRecorder{callLog: f.callLog, lines: &f.log}))
	return f
}

func callerCtx(t *testing.T) context.Context {
	t.Helper()
	return context.WithValue(t.Context(), callerMarker{}, t.Name())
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
