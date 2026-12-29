package server

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Dublês dos colaboradores para os testes da montagem. Todos registram chamadas
// em um diário comum para verificar roteamento e ordem. Interfaces grandes são
// embutidas como nil para que qualquer chamada inesperada falhe imediatamente.

type assemblyLog struct {
	mu       sync.Mutex
	chamadas []string
}

func (d *assemblyLog) anotar(format string, args ...any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.chamadas = append(d.chamadas, fmt.Sprintf(format, args...))
}

func (d *assemblyLog) tomar() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	calls := d.chamadas
	d.chamadas = nil
	return calls
}

type assemblyMocks struct {
	diario *assemblyLog
	mu     sync.Mutex
	noAr   map[string]bool
}

var _ MockManager = (*assemblyMocks)(nil)

func (m *assemblyMocks) Status(collectionID string) (bool, string) {
	m.diario.anotar("mocks.Estado(%s)", collectionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.noAr[collectionID] {
		return false, ""
	}
	return true, "http://mock.de.mentira"
}

func (m *assemblyMocks) Apply(cfg mock.MockConfig) error {
	m.diario.anotar("mocks.Aplicar(%s, ligado=%v)", cfg.CollectionID, cfg.Enabled)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.noAr == nil {
		m.noAr = map[string]bool{}
	}
	m.noAr[cfg.CollectionID] = cfg.Enabled
	return nil
}

type assemblyExecutor struct {
	MockExecutor
	diario *assemblyLog
}

func (e assemblyExecutor) Try(_ context.Context, req mock.MockTryRequest) mock.MockTryResult {
	e.diario.anotar("executor.Try(%s)", req.Path)
	return mock.MockTryResult{Logs: []string{"rodou no executor de mentira"}}
}

func (e assemblyExecutor) State(_ context.Context, collectionID string) (string, bool, error) {
	e.diario.anotar("executor.State(%s)", collectionID)
	return "", false, nil
}

func (e assemblyExecutor) Stop(collectionID string) {
	e.diario.anotar("executor.Stop(%s)", collectionID)
}

func (e assemblyExecutor) CheckSyntax(_ context.Context, codes []string) ([]*ai.MockSyntaxError, error) {
	e.diario.anotar("executor.CheckSyntax(%d)", len(codes))
	return make([]*ai.MockSyntaxError, len(codes)), nil
}

type assemblyServices struct {
	ServiceManager
	diario    *assemblyLog
	cancelada chan struct{}
}

func newAssemblyServices(d *assemblyLog) *assemblyServices {
	return &assemblyServices{diario: d, cancelada: make(chan struct{})}
}

func (s *assemblyServices) Status(serviceID string) service.ServiceStatus {
	return service.ServiceStatus{ServiceID: serviceID, State: service.ServiceStateStopped, Since: time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)}
}

func (s *assemblyServices) Saved(_ context.Context, svc service.MockService) {
	s.diario.anotar("servicos.Saved(%s)", svc.Name)
}

func (s *assemblyServices) OnPortStarted(collectionID string, fromUI bool) {
	s.diario.anotar("servicos.PortaLigada(%s, pelaTela=%v)", collectionID, fromUI)
}

func (s *assemblyServices) OnPortStopped(collectionID string) {
	s.diario.anotar("servicos.PortaDesligada(%s)", collectionID)
}

func (s *assemblyServices) RemoveCollection(collectionID string) {
	s.diario.anotar("servicos.RemoverDaColecao(%s)", collectionID)
}

func (s *assemblyServices) Presets() []service.ServicePreset {
	s.diario.anotar("servicos.Presets()")
	return []service.ServicePreset{{ID: service.ServicePresetNode, Name: "Node de mentira", Image: "node:lts-alpine", Port: 8080, MemoryMiB: 512}}
}

func (s *assemblyServices) Subscribe(serviceID string, _ uint64, _ i18n.Locale) (service.ServiceStatus, []service.ServiceLogLine, uint64, bool, <-chan service.ServiceEvent, func()) {
	s.diario.anotar("servicos.Subscribe(%s)", serviceID)
	var once sync.Once
	return s.Status(serviceID), nil, 0, false, make(chan service.ServiceEvent), func() { once.Do(func() { close(s.cancelada) }) }
}

type assemblyAI struct {
	AI
	diario *assemblyLog
	saida  string
}

func (i assemblyAI) Test(_ context.Context, cfg ai.AIProviderSettings) error {
	i.diario.anotar("ia.Test(%s)", cfg.Provider)
	return nil
}

func (i assemblyAI) CredentialSecrets(context.Context) []string { return nil }

func (i assemblyAI) Endpoint(ai.AIProviderSettings) llm.Endpoint {
	return llm.Endpoint{URL: "ia.de.mentira", Destination: ai.AIDestinationInternet}
}

func (i assemblyAI) Window(context.Context, ai.AIProviderSettings) llm.Window {
	return llm.Window{ContextTokens: 200_000}
}

func (i assemblyAI) Generate(_ context.Context, cfg ai.AIProviderSettings, _ llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error) {
	i.diario.anotar("ia.Generate(%s)", cfg.Provider)
	progress(llm.Progress{Stage: ai.MockGenerationSending})
	return llm.GenerateResult{Text: i.saida, Model: cfg.Model}, nil
}

// naOrdem diz se want aparece em calls na ordem dada (com itens extras no meio).
func naOrdem(calls []string, want ...string) bool {
	for _, w := range want {
		i := slices.Index(calls, w)
		if i < 0 {
			return false
		}
		calls = calls[i+1:]
	}
	return true
}
