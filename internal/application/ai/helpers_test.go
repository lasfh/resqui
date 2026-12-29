package ai

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type callLog struct {
	errs  map[string]error
	calls []string
	ctxs  []context.Context
}

var noContext context.Context

func (r *callLog) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	r.ctxs = append(r.ctxs, ctx)
	method, _, _ := strings.Cut(call, " ")
	err := r.errs[method]
	if n, ok := err.(*onCall); ok {
		n.seen++
		if n.seen < n.at {
			return nil
		}
		return n.err
	}
	return err
}

// onCall falha a partir da chamada de número at (1-based).
type onCall struct {
	at   int
	err  error
	seen int
}

func (n *onCall) Error() string { return n.err.Error() }

type fakeRepo struct {
	*callLog
	active       string
	settings     map[string]ai.AIProviderSettings
	tokenRemoved bool
	collection   *collection.Collection
	folders      []*collection.Folder
	requests     []*collection.Request
	mocks        []*mock.Mock
	environments []*environment.Environment
	services     []domsvc.MockService
	seed         string
	globals      []shared.KeyValue
	responses    map[string][]execution.ReceivedResponse
	streams      map[string]execution.ReceivedStream
	chats        map[string]ai.AIChat
	// savedChat substitui o chat recebido quando não é nil, simulando o que o repositório persistiu.
	savedChat *ai.AIChat
}

func (r *fakeRepo) GetActiveAIProvider(ctx context.Context) (string, error) {
	if err := r.record(ctx, "repo.GetActiveAIProvider"); err != nil {
		return "", err
	}
	return r.active, nil
}

func (r *fakeRepo) SetActiveAIProvider(ctx context.Context, provider string) error {
	if err := r.record(ctx, "repo.SetActiveAIProvider %s", provider); err != nil {
		return err
	}
	r.active = provider
	return nil
}

func (r *fakeRepo) config(provider string) ai.AIProviderSettings {
	if cfg, ok := r.settings[provider]; ok {
		return cfg
	}
	return ai.DefaultAIProviderSettings(provider)
}

func (r *fakeRepo) GetAIProviderSettings(ctx context.Context, provider string) (ai.AIProviderSettings, error) {
	if err := r.record(ctx, "repo.GetAIProviderSettings %s", provider); err != nil {
		return ai.AIProviderSettings{}, err
	}
	return r.config(provider), nil
}

func (r *fakeRepo) SaveAIProviderSettings(ctx context.Context, cfg ai.AIProviderSettings) (ai.AIProviderSettings, bool, error) {
	if err := r.record(ctx, "repo.SaveAIProviderSettings %s modelo=%q esforço=%q base=%q", cfg.Provider, cfg.Model, cfg.Effort, cfg.BaseURL); err != nil {
		return ai.AIProviderSettings{}, false, err
	}
	r.settings[cfg.Provider] = cfg
	return cfg, r.tokenRemoved, nil
}

// SaveAIProviderKey registra apenas o tamanho para não expor a chave no log de chamadas.
func (r *fakeRepo) SaveAIProviderKey(ctx context.Context, provider, key string) error {
	return r.record(ctx, "repo.SaveAIProviderKey %s (%d bytes)", provider, len(key))
}

func (r *fakeRepo) DeleteAIProviderKey(ctx context.Context, provider string) error {
	return r.record(ctx, "repo.DeleteAIProviderKey %s", provider)
}

func (r *fakeRepo) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	if err := r.record(ctx, "repo.GetCollection %s", id); err != nil {
		return nil, err
	}
	if r.collection == nil || r.collection.ID != id {
		return nil, shared.ErrNotFound
	}
	return r.collection, nil
}

func (r *fakeRepo) ListFolders(ctx context.Context, collectionID string) ([]*collection.Folder, error) {
	if err := r.record(ctx, "repo.ListFolders %s", collectionID); err != nil {
		return nil, err
	}
	return r.folders, nil
}

func (r *fakeRepo) ListRequests(ctx context.Context, collectionID string) ([]*collection.Request, error) {
	if err := r.record(ctx, "repo.ListRequests %s", collectionID); err != nil {
		return nil, err
	}
	return r.requests, nil
}

func (r *fakeRepo) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	if err := r.record(ctx, "repo.GetRequest %s", id); err != nil {
		return nil, err
	}
	for _, req := range r.requests {
		if req != nil && req.ID == id {
			return req, nil
		}
	}
	return nil, shared.ErrNotFound
}

func (r *fakeRepo) ListMocks(ctx context.Context, collectionID string) ([]*mock.Mock, error) {
	if err := r.record(ctx, "repo.ListMocks %s", collectionID); err != nil {
		return nil, err
	}
	return r.mocks, nil
}

func (r *fakeRepo) GetMockConfig(ctx context.Context, collectionID string) (mock.MockConfig, error) {
	if err := r.record(ctx, "repo.GetMockConfig %s", collectionID); err != nil {
		return mock.MockConfig{}, err
	}
	return mock.MockConfig{CollectionID: collectionID, Seed: r.seed}, nil
}

func (r *fakeRepo) ListEnvironments(ctx context.Context, collectionID string) ([]*environment.Environment, error) {
	if err := r.record(ctx, "repo.ListEnvironments %s", collectionID); err != nil {
		return nil, err
	}
	return r.environments, nil
}

func (r *fakeRepo) GetGlobals(ctx context.Context) (environment.Globals, error) {
	if err := r.record(ctx, "repo.GetGlobals"); err != nil {
		return environment.Globals{}, err
	}
	return environment.Globals{Variables: r.globals}, nil
}

func (r *fakeRepo) ListServices(ctx context.Context, collectionID string, withContent bool) ([]domsvc.MockService, error) {
	if err := r.record(ctx, "repo.ListServices %s conteúdo=%t", collectionID, withContent); err != nil {
		return nil, err
	}
	return r.services, nil
}

func (r *fakeRepo) LastResponses(ctx context.Context, targets map[string]string, limit int) (map[string][]execution.ReceivedResponse, error) {
	if err := r.record(ctx, "repo.LastResponses %s limite=%d", sortedTargets(targets), limit); err != nil {
		return nil, err
	}
	return r.responses, nil
}

func (r *fakeRepo) LastStreams(ctx context.Context, targets map[string]string) (map[string]execution.ReceivedStream, error) {
	if err := r.record(ctx, "repo.LastStreams %s", sortedTargets(targets)); err != nil {
		return nil, err
	}
	return r.streams, nil
}

func sortedTargets(targets map[string]string) string {
	parts := make([]string, 0, len(targets))
	for _, id := range slices.Sorted(maps.Keys(targets)) {
		parts = append(parts, id+"="+targets[id])
	}
	return "[" + strings.Join(parts, " ") + "]"
}

func (r *fakeRepo) GetActiveAISettings(ctx context.Context) (ai.AIProviderSettings, error) {
	if err := r.record(ctx, "repo.GetActiveAISettings"); err != nil {
		return ai.AIProviderSettings{}, err
	}
	return r.config(r.active), nil
}

func (r *fakeRepo) getChat(owner string) (ai.AIChat, error) {
	chat, ok := r.chats[owner]
	if !ok {
		return ai.AIChat{}, shared.ErrNotFound
	}
	return chat, nil
}

func (r *fakeRepo) saveChat(owner string, chat ai.AIChat) (ai.AIChat, error) {
	if _, ok := r.chats[owner]; !ok {
		return ai.AIChat{}, shared.ErrNotFound
	}
	if r.savedChat != nil {
		chat = *r.savedChat
	}
	r.chats[owner] = chat
	return chat, nil
}

func (r *fakeRepo) deleteChat(owner string) error {
	if _, ok := r.chats[owner]; !ok {
		return shared.ErrNotFound
	}
	r.chats[owner] = ai.AIChat{Entries: []ai.AIChatEntry{}}
	return nil
}

func (r *fakeRepo) GetServiceAIChat(ctx context.Context, serviceID string) (ai.AIChat, error) {
	if err := r.record(ctx, "repo.GetServiceAIChat %s", serviceID); err != nil {
		return ai.AIChat{}, err
	}
	return r.getChat("serviço " + serviceID)
}

func (r *fakeRepo) SaveServiceAIChat(ctx context.Context, serviceID string, chat ai.AIChat) (ai.AIChat, error) {
	if err := r.record(ctx, "repo.SaveServiceAIChat %s %q", serviceID, entryIDs(chat)); err != nil {
		return ai.AIChat{}, err
	}
	return r.saveChat("serviço "+serviceID, chat)
}

func (r *fakeRepo) DeleteServiceAIChat(ctx context.Context, serviceID string) error {
	if err := r.record(ctx, "repo.DeleteServiceAIChat %s", serviceID); err != nil {
		return err
	}
	return r.deleteChat("serviço " + serviceID)
}

func (r *fakeRepo) GetMockAIChat(ctx context.Context, mockID string) (ai.AIChat, error) {
	if err := r.record(ctx, "repo.GetMockAIChat %s", mockID); err != nil {
		return ai.AIChat{}, err
	}
	return r.getChat("mock " + mockID)
}

func (r *fakeRepo) SaveMockAIChat(ctx context.Context, mockID string, chat ai.AIChat) (ai.AIChat, error) {
	if err := r.record(ctx, "repo.SaveMockAIChat %s %q", mockID, entryIDs(chat)); err != nil {
		return ai.AIChat{}, err
	}
	return r.saveChat("mock "+mockID, chat)
}

func (r *fakeRepo) DeleteMockAIChat(ctx context.Context, mockID string) error {
	if err := r.record(ctx, "repo.DeleteMockAIChat %s", mockID); err != nil {
		return err
	}
	return r.deleteChat("mock " + mockID)
}

func entryIDs(chat ai.AIChat) []string {
	ids := make([]string, len(chat.Entries))
	for i, e := range chat.Entries {
		ids[i] = e.ID
	}
	return ids
}

type fakeClient struct {
	*callLog
	window       llm.Window
	secrets      []string
	generate     func(ctx context.Context, cfg ai.AIProviderSettings, req llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error)
	settings     []ai.AIProviderSettings
	requests     []llm.GenerateRequest
	withDeadline []bool
}

const defaultOutput = `{"mocks":[{"target":"T1","name":"Eco","code":"function handle(req, ctx) { return {status: 200}; }"}],"state":"","notes":"ok"}`

func (c *fakeClient) Credential(ctx context.Context, cfg ai.AIProviderSettings) ai.AICredential {
	_ = c.record(ctx, "cliente.Credential %s", cfg.Provider)
	c.settings = append(c.settings, cfg)
	return ai.AICredential{Source: ai.AICredentialSaved, Hint: "…" + cfg.Provider}
}

func (c *fakeClient) Endpoint(cfg ai.AIProviderSettings) llm.Endpoint {
	_ = c.record(noContext, "cliente.Endpoint %s", cfg.Provider)
	c.settings = append(c.settings, cfg)
	if ai.AIProviderIsLocal(cfg.Provider) {
		return llm.Endpoint{URL: cfg.BaseURL, Destination: ai.AIDestinationThisMachine}
	}
	return llm.Endpoint{URL: cfg.Provider + ".example", Destination: ai.AIDestinationInternet, Test: true}
}

func (c *fakeClient) Models(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	_ = c.record(ctx, "cliente.Models %s", cfg.Provider)
	c.settings = append(c.settings, cfg)
	return ai.AIModelList{Provider: cfg.Provider, Live: true, Models: []ai.AIModel{{ID: "vivo", Name: "Vivo"}}}
}

func (c *fakeClient) KnownModels(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	_ = c.record(ctx, "cliente.KnownModels %s", cfg.Provider)
	c.settings = append(c.settings, cfg)
	return ai.AIModelList{Provider: cfg.Provider, Models: []ai.AIModel{{ID: "guardado", Name: "Guardado"}}}
}

func (c *fakeClient) Test(ctx context.Context, cfg ai.AIProviderSettings) error {
	c.settings = append(c.settings, cfg)
	return c.record(ctx, "cliente.Test %s", cfg.Provider)
}

func (c *fakeClient) Window(ctx context.Context, cfg ai.AIProviderSettings) llm.Window {
	_, hasDeadline := ctx.Deadline()
	_ = c.record(ctx, "cliente.Window %s prazo=%t", cfg.Provider, hasDeadline)
	c.settings = append(c.settings, cfg)
	c.withDeadline = append(c.withDeadline, hasDeadline)
	return c.window
}

func (c *fakeClient) Generate(ctx context.Context, cfg ai.AIProviderSettings, req llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error) {
	c.settings = append(c.settings, cfg)
	c.requests = append(c.requests, req)
	if err := c.record(ctx, "cliente.Generate %s modelo=%q", cfg.Provider, cfg.Model); err != nil {
		return llm.GenerateResult{}, err
	}
	if c.generate != nil {
		return c.generate(ctx, cfg, req, progress)
	}
	return llm.GenerateResult{Text: defaultOutput, Model: cfg.Model}, nil
}

func (c *fakeClient) CredentialSecrets(ctx context.Context) []string {
	_ = c.record(ctx, "cliente.CredentialSecrets")
	return c.secrets
}

type fakeExecutor struct {
	*callLog
	syntaxErr *ai.MockSyntaxError
}

func (e *fakeExecutor) CheckSyntax(ctx context.Context, codes []string) ([]*ai.MockSyntaxError, error) {
	if err := e.record(ctx, "executor.CheckSyntax %d", len(codes)); err != nil {
		return nil, err
	}
	out := make([]*ai.MockSyntaxError, len(codes))
	if len(out) > 0 {
		out[0] = e.syntaxErr
	}
	return out, nil
}

type fakeManager struct {
	*callLog
	presets  []domsvc.ServicePreset
	statuses map[string]domsvc.ServiceStatus
}

func (g *fakeManager) Presets() []domsvc.ServicePreset {
	_ = g.record(noContext, "gerente.Presets")
	return g.presets
}

func (g *fakeManager) Status(serviceID string) domsvc.ServiceStatus {
	_ = g.record(noContext, "gerente.Status %s", serviceID)
	if st, ok := g.statuses[serviceID]; ok {
		return st
	}
	return domsvc.ServiceStatus{ServiceID: serviceID, State: domsvc.ServiceStateStopped}
}

type fixture struct {
	*callLog
	repo     *fakeRepo
	client   *fakeClient
	executor *fakeExecutor
	manager  *fakeManager
	slots    *Slots
	token    string
	log      bytes.Buffer
}

func newFixture() *fixture {
	reg := &callLog{errs: map[string]error{}}
	return &fixture{
		callLog: reg,
		repo: &fakeRepo{callLog: reg,
			active:     ai.AIProviderAnthropic,
			settings:   map[string]ai.AIProviderSettings{},
			collection: &collection.Collection{ID: "c1", Name: "Loja"},
			requests:   []*collection.Request{{ID: "r1", CollectionID: "c1", Name: "Buscar", Method: "GET", URL: "/produtos"}},
			services: []domsvc.MockService{{ID: "s1", CollectionID: "c1", Name: "api", Mode: domsvc.MockServiceModePreset,
				Preset: domsvc.ServicePresetNode, Image: "node:lts-alpine", Port: 8080, PathPrefix: "/api",
				Files: []domsvc.ServiceFile{{Path: "server.js", Content: "console.log('oi')\n"}}}},
			chats: map[string]ai.AIChat{
				"serviço s1": {Entries: []ai.AIChatEntry{}},
				"mock m1":    {Entries: []ai.AIChatEntry{}},
			},
		},
		client:   &fakeClient{callLog: reg},
		executor: &fakeExecutor{callLog: reg},
		manager: &fakeManager{callLog: reg, presets: []domsvc.ServicePreset{
			{ID: domsvc.ServicePresetNode, Name: "Node.js", Image: "node:lts-alpine", Port: 8080},
		}},
		slots: NewSlots(),
		token: "token-da-api",
	}
}

// service converte colaboradores ausentes em nil literal de interface.
func (c *fixture) service() *Service {
	var (
		client   aiClient
		executor executor
		manager  serviceManager
	)
	if c.client != nil {
		client = c.client
	}
	if c.executor != nil {
		executor = c.executor
	}
	if c.manager != nil {
		manager = c.manager
	}
	return NewService(c.repo, client, executor, manager, c.slots, c.token,
		slog.New(slog.NewTextHandler(&c.log, &slog.HandlerOptions{Level: slog.LevelDebug})))
}

func defaultRequest() ai.MockGenerationRequest {
	return ai.MockGenerationRequest{Prompt: "CRUD de produtos", RequestIDs: []string{"r1"}}
}

func (c *fixture) assertCalls(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(c.calls, want) {
		t.Errorf("os dublês receberam\n  %s\nquer\n  %s", strings.Join(c.calls, "\n  "), strings.Join(want, "\n  "))
	}
}

func (c *fixture) assertLog(t *testing.T, records int, want ...string) {
	t.Helper()
	if got := strings.Count(c.log.String(), "\n"); got != records {
		t.Errorf("%d registros no log, quer %d:\n%s", got, records, c.log.String())
	}
	for _, snippet := range want {
		if !strings.Contains(c.log.String(), snippet) {
			t.Errorf("o log não tem %q:\n%s", snippet, c.log.String())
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

func assertAIError(t *testing.T, err error, aiKind string, kind apperr.Kind, msg string) *Error {
	t.Helper()
	aiErr, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("erro = %v (%T), quer um Error da IA", err, err)
	}
	if aiErr.Kind != aiKind {
		t.Errorf("tipo da IA = %q, quer %q", aiErr.Kind, aiKind)
	}
	assertFailure(t, err, kind, msg)
	return aiErr
}

var errDisk = errors.New("disco cheio")
