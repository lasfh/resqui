// Package mock implementa as regras do servidor mock por coleção e dos mocks
// com código (code.go). O serviço delega subida de porta, execução JS e
// serviços em contêiner para colaboradores opcionais vindos de
// internal/adapter/outbound/{mockserver,mockjs,containerservice}.
package mock

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
)

type mockRepo interface {
	ListMockConfigs(ctx context.Context) ([]dommock.MockConfig, error)
	ListCollections(ctx context.Context) ([]*collection.Collection, error)
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	GetMockConfig(ctx context.Context, collectionID string) (dommock.MockConfig, error)
	SaveMockConfig(ctx context.Context, cfg dommock.MockConfig) error
	ListMocks(ctx context.Context, collectionID string) ([]*dommock.Mock, error)
	ListMockSources(ctx context.Context, collectionID string) ([]dommock.MockSource, error)
	CreateMock(ctx context.Context, m *dommock.Mock) error
	GetMock(ctx context.Context, id string) (*dommock.Mock, error)
	UpdateMock(ctx context.Context, m *dommock.Mock) error
	DeleteMock(ctx context.Context, id string) error
	ListServices(ctx context.Context, collectionID string, withContent bool) ([]domsvc.MockService, error)
}

// mockManager é implementada por *mockserver.Manager.
type mockManager interface {
	Status(collectionID string) (bool, string)
	Apply(cfg dommock.MockConfig) error
}

// executor é implementada por *mockjs.Supervisor.
type executor interface {
	Try(ctx context.Context, req dommock.MockTryRequest) dommock.MockTryResult
	State(ctx context.Context, collectionID string) (state string, live bool, err error)
	Reset(ctx context.Context, prog mockserver.Program) error
	Stop(collectionID string)
}

// serviceManager é implementada por *containerservice.Manager.
type serviceManager interface {
	Status(serviceID string) domsvc.ServiceStatus
	OnPortStarted(collectionID string, viaUI bool)
	OnPortStopped(collectionID string)
	RemoveCollection(collectionID string)
}

var immutableFields = []string{"id", "collectionId", "createdAt", "updatedAt"}

// errCodeFromMCP impede agentes MCP de criar ou alterar mocks com código, que
// rodam código local na máquina do usuário.
var errCodeFromMCP = apperr.Fail(apperr.Forbidden,
	i18n.New("o cliente MCP não pode criar nem alterar mock com código"))

// Service implementa as regras dos servidores e rotas mock. Seguro para uso concorrente.
type Service struct {
	repo     mockRepo
	program  *ProgramLoader
	manager  mockManager
	executor executor
	services serviceManager
	log      *slog.Logger
}

// NewService cria o serviço. Colaboradores opcionais ausentes devem ser nil
// literal de interface (não ponteiro concreto nil).
func NewService(repo mockRepo, manager mockManager, executor executor, services serviceManager, log *slog.Logger) *Service {
	return &Service{
		repo: repo, program: NewProgramLoader(repo),
		manager: manager, executor: executor, services: services,
		log: log,
	}
}

func (s *Service) buildMockPayload(ctx context.Context, cfg dommock.MockConfig) dto.MockPayload {
	out := dto.MockPayload{MockConfig: cfg, Routes: []dto.MockRoute{}}
	if s.manager != nil {
		out.Running, out.URL = s.manager.Status(cfg.CollectionID)
	}
	out.Services = s.serviceSummaries(ctx, cfg.CollectionID)
	routes, err := s.program.CollectionRoutes(ctx, cfg.CollectionID)
	if err != nil {
		// A lista é informativa: falhar aqui não deve derrubar a configuração.
		s.log.WarnContext(ctx, "não foi possível listar as rotas do mock", "error", err)
		return out
	}
	for _, route := range routes {
		names := make([]string, 0, len(route.Mocks))
		for _, m := range route.Mocks {
			names = append(names, m.Name)
		}
		out.Routes = append(out.Routes,
			dto.MockRoute{Method: route.Method, Path: route.Path, Names: names})
	}
	return out
}

func (s *Service) serviceSummaries(ctx context.Context, collectionID string) []dto.ServiceSummary {
	out := []dto.ServiceSummary{}
	services, err := s.repo.ListServices(ctx, collectionID, false)
	if err != nil {
		// A lista é informativa, como as rotas: não derruba a configuração.
		s.log.WarnContext(ctx, "não foi possível listar os serviços do mock", "error", err)
		return out
	}
	for _, svc := range services {
		var st domsvc.ServiceStatus
		if s.services != nil {
			st = s.services.Status(svc.ID)
		} else {
			st = domsvc.ServiceStatus{ServiceID: svc.ID, State: domsvc.ServiceStateNoEngine,
				Reason: dommock.MockIsolationReasonNoEngine, Since: time.Now()}
		}
		out = append(out, dto.ServiceSummary{ID: svc.ID, Name: svc.Name, PathPrefix: svc.PathPrefix, Status: st})
	}
	return out
}

// trackMockPort só notifica subida quando a porta realmente subiu ou
// mudou, para que um PUT que altera apenas o seed não acorde serviços dormindo.
func (s *Service) trackMockPort(cfg dommock.MockConfig, wasRunning bool, prevPort int, viaMCP bool) {
	if s.services == nil {
		return
	}
	if !cfg.Enabled {
		s.services.OnPortStopped(cfg.CollectionID)
		return
	}
	if !wasRunning || cfg.Port != prevPort {
		s.services.OnPortStarted(cfg.CollectionID, !viaMCP)
	}
}

func (s *Service) ListServers(ctx context.Context) ([]dto.MockSummary, error) {
	cfgs, err := s.repo.ListMockConfigs(ctx)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("listar servidores mock"))
	}
	collections, err := s.repo.ListCollections(ctx)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("listar coleções"))
	}
	names := make(map[string]string, len(collections))
	for _, c := range collections {
		names[c.ID] = c.Name
	}

	out := make([]dto.MockSummary, 0, len(cfgs))
	for _, cfg := range cfgs {
		row := dto.MockSummary{MockConfig: cfg, CollectionName: names[cfg.CollectionID]}
		if s.manager != nil {
			row.Running, row.URL = s.manager.Status(cfg.CollectionID)
		}
		out = append(out, row)
	}
	return out, nil
}

func (s *Service) GetCollection(ctx context.Context, collectionID string) (dto.MockPayload, error) {
	cfg, err := s.GetConfig(ctx, collectionID)
	if err != nil {
		return dto.MockPayload{}, err
	}
	return s.buildMockPayload(ctx, cfg), nil
}

// GetConfig busca a configuração base do mock antes de ler o corpo do PUT.
func (s *Service) GetConfig(ctx context.Context, collectionID string) (dommock.MockConfig, error) {
	if _, err := s.repo.GetCollection(ctx, collectionID); err != nil {
		return dommock.MockConfig{}, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	cfg, err := s.repo.GetMockConfig(ctx, collectionID)
	if err != nil {
		return dommock.MockConfig{}, apperr.FromRepository(err, i18n.New("buscar configuração do mock"))
	}
	return cfg, nil
}

// UpdateCollection aplica cfg sobre current (sem reler do banco) e sobe/desliga
// a porta antes de persistir, evitando gravar como ligada uma porta ocupada.
func (s *Service) UpdateCollection(ctx context.Context, collectionID string, current, cfg dommock.MockConfig, viaMCP bool) (dto.MockPayload, error) {
	prevSeed, prevPort := current.Seed, current.Port
	// O seed alimenta ctx.state nos mocks com código; agentes MCP não podem alterá-lo.
	if cfg.Seed != prevSeed && viaMCP {
		return dto.MockPayload{}, apperr.Fail(apperr.Forbidden,
			i18n.New("o cliente MCP não pode alterar o estado inicial dos mocks"))
	}
	if (cfg.ProxyEnabled != current.ProxyEnabled || strings.TrimSpace(cfg.ProxyURL) != strings.TrimSpace(current.ProxyURL)) && viaMCP {
		return dto.MockPayload{}, apperr.Fail(apperr.Forbidden,
			i18n.New("o cliente MCP não pode alterar o proxy fallback do mock"))
	}
	if err := dommock.ValidateMockSeed(cfg.Seed); err != nil {
		return dto.MockPayload{}, apperr.Fail(apperr.InvalidInput, err)
	}
	if err := dommock.ValidateMockProxyURL(cfg.ProxyURL); err != nil {
		return dto.MockPayload{}, apperr.Fail(apperr.InvalidInput, err)
	}
	if cfg.ProxyEnabled && strings.TrimSpace(cfg.ProxyURL) == "" {
		return dto.MockPayload{}, apperr.Fail(apperr.InvalidInput,
			i18n.New("informe a URL de proxy do mock antes de ativar o fallback"))
	}
	cfg.CollectionID = collectionID
	cfg = cfg.Sanitized()

	if s.manager == nil {
		return dto.MockPayload{}, apperr.Fail(apperr.Unavailable, i18n.New("este processo não tem servidor mock"))
	}
	wasRunning, _ := s.manager.Status(collectionID)
	// Aplicar antes de gravar: uma porta ocupada não pode virar uma configuração
	// salva como ligada que nunca subiu.
	if err := s.manager.Apply(cfg); err != nil {
		return dto.MockPayload{}, apperr.Fail(apperr.Conflict, err)
	}
	if err := s.repo.SaveMockConfig(ctx, cfg); err != nil {
		return dto.MockPayload{}, apperr.FromRepository(err, i18n.New("salvar configuração do mock"))
	}
	s.trackMockPort(cfg, wasRunning, prevPort, viaMCP)
	if cfg.Seed != prevSeed {
		s.reloadCodeMocks(ctx, collectionID)
	}
	return s.buildMockPayload(ctx, cfg), nil
}

func (s *Service) List(ctx context.Context, collectionID string) ([]*dommock.Mock, error) {
	mocks, err := s.repo.ListMocks(ctx, collectionID)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("listar mocks"))
	}
	return mocks, nil
}

// New devolve os valores padrão sobre os quais o corpo de criação é decodificado.
func (s *Service) New() dommock.Mock {
	return dommock.Mock{Status: 200, Enabled: true, Path: "/"}
}

// Create grava um novo mock na coleção da rota, validando trava MCP e limites de código.
func (s *Service) Create(ctx context.Context, collectionID string, m dommock.Mock, viaMCP bool) (*dommock.Mock, error) {
	if (m.IsCode() || m.Code != "") && viaMCP {
		return nil, errCodeFromMCP
	}
	m.CollectionID = collectionID // a coleção vem sempre da rota
	if err := s.validateMockCode(ctx, &m); err != nil {
		return nil, err
	}
	if err := s.repo.CreateMock(ctx, &m); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("criar mock"))
	}
	if m.IsCode() {
		s.reloadCodeMocks(ctx, m.CollectionID)
	}
	return &m, nil
}

func (s *Service) GetByID(ctx context.Context, id string) (*dommock.Mock, error) {
	m, err := s.repo.GetMock(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar mock"))
	}
	return m, nil
}

// CheckEdit bloqueia agentes MCP em qualquer campo de mocks com código
// (até ligar/renomear expõe código revisado pela pessoa).
func (s *Service) CheckEdit(_ context.Context, m *dommock.Mock, viaMCP bool) error {
	if m.IsCode() && viaMCP {
		return errCodeFromMCP
	}
	return nil
}

// UpdateByID aplica as chaves presentes em next sobre current (sem reler do banco),
// mantendo a semântica de última escrita vence com o registro lido antes do corpo.
func (s *Service) UpdateByID(ctx context.Context, current *dommock.Mock, next dommock.Mock, present dto.PresentFields, viaMCP bool) (*dommock.Mock, error) {
	if err := s.CheckEdit(ctx, current, viaMCP); err != nil {
		return nil, err
	}
	before := *current
	apperr.ApplyPresentFields(current, next, present, immutableFields)
	// Nem transforma um mock de resposta fixa em código.
	if (current.Kind != before.Kind || current.Code != before.Code) && viaMCP {
		return nil, errCodeFromMCP
	}
	if err := s.validateMockCode(ctx, current); err != nil {
		return nil, err
	}
	if err := s.repo.UpdateMock(ctx, current); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("atualizar mock"))
	}
	if current.IsCode() || before.IsCode() {
		s.reloadCodeMocks(ctx, current.CollectionID)
	}
	return current, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	// Lê antes para saber se é preciso recarregar; ausência será tratada no DeleteMock.
	before, _ := s.repo.GetMock(ctx, id)
	if err := s.repo.DeleteMock(ctx, id); err != nil {
		return apperr.FromRepository(err, i18n.New("remover mock"))
	}
	if before != nil && before.IsCode() {
		s.reloadCodeMocks(ctx, before.CollectionID)
	}
	return nil
}

func (s *Service) validateMockCode(ctx context.Context, m *dommock.Mock) error {
	if err := m.Validate(); err != nil {
		return apperr.Fail(apperr.InvalidInput, err)
	}
	if !m.IsCode() {
		return nil
	}
	mocks, err := s.repo.ListMocks(ctx, m.CollectionID)
	if err != nil {
		return apperr.FromRepository(err, i18n.New("listar mocks"))
	}
	total := len(m.Code)
	for _, other := range mocks {
		if other.ID != m.ID && other.IsCode() {
			total += len(other.Code)
		}
	}
	if err := dommock.ValidateMockCodeTotal(total); err != nil {
		return apperr.Fail(apperr.InvalidInput, err)
	}
	return nil
}
