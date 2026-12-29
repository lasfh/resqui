// Package ai implementa configuração dos provedores de IA, geração de mocks
// (generate.go), geração de corpo (body.go) e histórico de chat (chat.go).
// Todas as operações recusam o cliente MCP, nunca retornam a chave salva e
// leem a configuração do provedor uma única vez por pedido.
package ai

import (
	"context"
	"log/slog"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
)

type aiRepo interface {
	GetActiveAIProvider(ctx context.Context) (string, error)
	SetActiveAIProvider(ctx context.Context, provider string) error
	GetAIProviderSettings(ctx context.Context, provider string) (ai.AIProviderSettings, error)
	SaveAIProviderSettings(ctx context.Context, cfg ai.AIProviderSettings) (saved ai.AIProviderSettings, tokenRemoved bool, err error)
	SaveAIProviderKey(ctx context.Context, provider, key string) error
	DeleteAIProviderKey(ctx context.Context, provider string) error

	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	GetRequest(ctx context.Context, id string) (*collection.Request, error)
	ListFolders(ctx context.Context, collectionID string) ([]*collection.Folder, error)
	ListRequests(ctx context.Context, collectionID string) ([]*collection.Request, error)
	ListMocks(ctx context.Context, collectionID string) ([]*mock.Mock, error)
	GetMockConfig(ctx context.Context, collectionID string) (mock.MockConfig, error)
	ListEnvironments(ctx context.Context, collectionID string) ([]*environment.Environment, error)
	GetGlobals(ctx context.Context) (environment.Globals, error)
	ListServices(ctx context.Context, collectionID string, withContent bool) ([]domsvc.MockService, error)
	LastResponses(ctx context.Context, targets map[string]string, limit int) (map[string][]execution.ReceivedResponse, error)
	LastStreams(ctx context.Context, targets map[string]string) (map[string]execution.ReceivedStream, error)
	GetActiveAISettings(ctx context.Context) (ai.AIProviderSettings, error)

	GetServiceAIChat(ctx context.Context, serviceID string) (ai.AIChat, error)
	SaveServiceAIChat(ctx context.Context, serviceID string, chat ai.AIChat) (ai.AIChat, error)
	DeleteServiceAIChat(ctx context.Context, serviceID string) error
	GetMockAIChat(ctx context.Context, mockID string) (ai.AIChat, error)
	SaveMockAIChat(ctx context.Context, mockID string, chat ai.AIChat) (ai.AIChat, error)
	DeleteMockAIChat(ctx context.Context, mockID string) error
}

// aiClient é o subconjunto de *llm.Router consumido pelo serviço.
type aiClient interface {
	Credential(ctx context.Context, cfg ai.AIProviderSettings) ai.AICredential
	Endpoint(cfg ai.AIProviderSettings) llm.Endpoint
	Models(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList
	KnownModels(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList
	Test(ctx context.Context, cfg ai.AIProviderSettings) error
	Window(ctx context.Context, cfg ai.AIProviderSettings) llm.Window
	Generate(ctx context.Context, cfg ai.AIProviderSettings, req llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error)
	// CredentialSecrets devolve os segredos de todos os provedores apenas para
	// redação do contexto; nunca saem do processo.
	CredentialSecrets(ctx context.Context) []string
}

// ErrUnavailable indica que o servidor foi montado sem cliente de IA.
var ErrUnavailable = i18n.New("a integração com a IA não está disponível neste servidor")

var errFromMCP = apperr.Fail(apperr.Forbidden,
	i18n.New("o cliente MCP não pode usar a integração com a IA"))

// Error representa uma falha da IA com seu tipo (constantes ai.AIError*),
// permitindo ao handler responder com o corpo estruturado ai.AIError.
type Error struct {
	Err  error
	Kind string
}

func (e *Error) Error() string { return e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }

// Reason devolve a mensagem da falha traduzida no idioma l.
func (e *Error) Reason(l i18n.Locale) string {
	return i18n.Localize(apperr.UnwrapMessage(e.Err), l)
}

// ErrorKind mapeia o tipo de erro da IA para apperr.Kind (409, 422, 429 ou 502).
func ErrorKind(kind string) apperr.Kind {
	switch kind {
	case ai.AIErrorNoCredential, ai.AIErrorChanged:
		return apperr.Conflict
	case ai.AIErrorContext:
		return apperr.Unprocessable
	case ai.AIErrorBusy:
		return apperr.TooManyRequests
	default:
		return apperr.ExternalFailure
	}
}

func aiFailure(err error) *Error {
	kind := llm.KindOf(err)
	return &Error{Err: apperr.Fail(ErrorKind(kind), err), Kind: kind}
}

// Service coordena configuração dos provedores, geração de mocks e histórico de
// chat. Seguro para uso concorrente.
type Service struct {
	repo     aiRepo
	client   aiClient
	executor executor
	// services é nil quando o processo não tem suporte a contêineres; nesse
	// caso, a geração de serviço responde service.ErrUnavailable.
	services serviceManager
	slots    *Slots
	// token entra apenas na redação do contexto enviado ao provedor.
	token string
	log   *slog.Logger
}

// NewService cria o serviço de IA. Os colaboradores opcionais (client,
// executor, services) devem ser passados como nil de interface quando ausentes,
// nunca como ponteiro nil tipado.
func NewService(repo aiRepo, client aiClient, executor executor, services serviceManager, slots *Slots, token string, log *slog.Logger) *Service {
	return &Service{repo: repo, client: client, executor: executor, services: services, slots: slots, token: token, log: log}
}

// CheckClient recusa chamadas vindas do cliente MCP. Rotas com corpo a
// chamam antes da leitura; toda operação também a repete como primeira checagem.
func (s *Service) CheckClient(_ context.Context, fromMCP bool) error {
	if fromMCP {
		return errFromMCP
	}
	return nil
}

func (s *Service) aiStatus(ctx context.Context) (ai.AIStatus, error) {
	active, err := s.repo.GetActiveAIProvider(ctx)
	if err != nil {
		return ai.AIStatus{}, err
	}
	st := ai.AIStatus{Provider: active, Providers: make([]ai.AIProviderStatus, 0, len(ai.AIProviders()))}
	for _, p := range ai.AIProviders() {
		cfg, err := s.repo.GetAIProviderSettings(ctx, p)
		if err != nil {
			return ai.AIStatus{}, err
		}
		ps := s.providerStatus(ctx, cfg)
		st.Providers = append(st.Providers, ps)
		if p == active {
			st.Credential, st.Model, st.Effort = ps.Credential, ps.Model, ps.Effort
			st.TestEndpoint, st.BaseURL, st.Endpoint, st.Destination = ps.TestEndpoint, ps.BaseURL, ps.Endpoint, ps.Destination
			st.EffortSupported, st.Local = ps.EffortSupported, ps.Local
		}
	}
	return st, nil
}

func (s *Service) providerStatus(ctx context.Context, cfg ai.AIProviderSettings) ai.AIProviderStatus {
	ps := ai.AIProviderStatus{
		ID: cfg.Provider, Model: cfg.Model, Effort: cfg.Effort, BaseURL: cfg.BaseURL,
		EffortSupported: ai.AIProviderHasEffort(cfg.Provider), Local: ai.AIProviderIsLocal(cfg.Provider),
		KeyAllowed: ai.AIProviderKeyAllowed(cfg.Provider), KeyRequired: ai.AIProviderKeyRequired(cfg.Provider),
	}
	if s.client == nil {
		ps.Credential = ai.AICredential{Source: ai.AICredentialNone, Detail: i18n.Localize(ErrUnavailable, i18n.FromContext(ctx))}
		ps.Endpoint, ps.Destination = destinationWithoutClient(cfg)
		return ps
	}
	ps.Credential = s.client.Credential(ctx, cfg)
	e := s.client.Endpoint(cfg)
	ps.Endpoint, ps.Destination, ps.TestEndpoint = e.URL, e.Destination, e.Test
	return ps
}

func destinationWithoutClient(cfg ai.AIProviderSettings) (endpoint, destination string) {
	if ai.AIProviderIsLocal(cfg.Provider) {
		return cfg.BaseURL, ai.AIDestinationThisMachine
	}
	return "", ai.AIDestinationInternet
}

func (s *Service) statusWithToken(ctx context.Context, tokenRemoved bool) (ai.AIStatus, error) {
	st, err := s.aiStatus(ctx)
	if err != nil {
		return ai.AIStatus{}, apperr.FromRepository(err, i18n.New("buscar configuração da IA"))
	}
	st.TokenRemoved = tokenRemoved
	return st, nil
}

// Get devolve a configuração da IA (ai.AIStatus), sem a chave.
func (s *Service) Get(ctx context.Context, fromMCP bool) (ai.AIStatus, error) {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return ai.AIStatus{}, err
	}
	return s.statusWithToken(ctx, false)
}

func (s *Service) queryProvider(ctx context.Context, p string) (ai.AIProviderSettings, error) {
	if p == "" {
		active, err := s.repo.GetActiveAIProvider(ctx)
		if err != nil {
			return ai.AIProviderSettings{}, apperr.FromRepository(err, i18n.New("buscar configuração da IA"))
		}
		p = active
	}
	if err := ai.ValidateAIProvider(p); err != nil {
		return ai.AIProviderSettings{}, apperr.Fail(apperr.InvalidInput, err)
	}
	cfg, err := s.repo.GetAIProviderSettings(ctx, p)
	if err != nil {
		return ai.AIProviderSettings{}, apperr.FromRepository(err, i18n.New("buscar configuração da IA"))
	}
	return cfg, nil
}

// Update atualiza a configuração dos provedores. Com Provider informado, altera
// aquele provedor e o torna ativo; sem, altera o ativo. Trocar o endereço do
// LM Studio apaga o token salvo e sinaliza TokenRemoved na resposta.
func (s *Service) Update(ctx context.Context, body ai.AISettingsUpdate, fromMCP bool) (ai.AIStatus, error) {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return ai.AIStatus{}, err
	}
	var target string
	if body.Provider != nil {
		if err := ai.ValidateAIProvider(*body.Provider); err != nil {
			return ai.AIStatus{}, apperr.Fail(apperr.InvalidInput, err)
		}
		target = *body.Provider
	} else {
		active, err := s.repo.GetActiveAIProvider(ctx)
		if err != nil {
			return ai.AIStatus{}, apperr.FromRepository(err, i18n.New("buscar configuração da IA"))
		}
		target = active
	}
	removed := false
	if body.Model != nil || body.Effort != nil || body.BaseURL != nil {
		current, err := s.repo.GetAIProviderSettings(ctx, target)
		if err != nil {
			return ai.AIStatus{}, apperr.FromRepository(err, i18n.New("buscar configuração da IA"))
		}
		next, err := body.ApplyTo(current)
		if err != nil {
			return ai.AIStatus{}, apperr.Fail(apperr.InvalidInput, err)
		}
		if _, removed, err = s.repo.SaveAIProviderSettings(ctx, next); err != nil {
			return ai.AIStatus{}, apperr.FromRepository(err, i18n.New("gravar configuração da IA"))
		}
	}
	if body.Provider != nil {
		if err := s.repo.SetActiveAIProvider(ctx, target); err != nil {
			return ai.AIStatus{}, apperr.FromRepository(err, i18n.New("gravar configuração da IA"))
		}
	}
	return s.statusWithToken(ctx, removed)
}

// SaveKey grava a chave do provedor informado (padrão: Anthropic, nunca o ativo)
// e devolve a configuração atual sem o valor da chave.
func (s *Service) SaveKey(ctx context.Context, body ai.AIKeyUpdate, fromMCP bool) (ai.AIStatus, error) {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return ai.AIStatus{}, err
	}
	p := body.Provider
	if p == "" {
		p = ai.AIProviderAnthropic
	}
	if err := ai.ValidateAIKeyProvider(p); err != nil {
		return ai.AIStatus{}, apperr.Fail(apperr.InvalidInput, err)
	}
	if err := ai.ValidateAIKey(body.APIKey); err != nil {
		return ai.AIStatus{}, apperr.Fail(apperr.InvalidInput, err)
	}
	if err := s.repo.SaveAIProviderKey(ctx, p, body.APIKey); err != nil {
		return ai.AIStatus{}, apperr.FromRepository(err, i18n.New("gravar chave de API"))
	}
	return s.statusWithToken(ctx, false)
}

// DeleteKey apaga a chave salva do provedor p (padrão: Anthropic).
func (s *Service) DeleteKey(ctx context.Context, p string, fromMCP bool) (ai.AIStatus, error) {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return ai.AIStatus{}, err
	}
	if p == "" {
		p = ai.AIProviderAnthropic
	}
	if err := ai.ValidateAIKeyProvider(p); err != nil {
		return ai.AIStatus{}, apperr.Fail(apperr.InvalidInput, err)
	}
	if err := s.repo.DeleteAIProviderKey(ctx, p); err != nil {
		return ai.AIStatus{}, apperr.FromRepository(err, i18n.New("apagar chave de API"))
	}
	return s.statusWithToken(ctx, false)
}

// ListModels devolve os modelos do provedor p (padrão: ativo). Sem live,
// provedores de nuvem não são chamados e locais usam prazo curto; com live,
// consulta o provedor e guarda a lista. Nunca falha por erro do provedor.
func (s *Service) ListModels(ctx context.Context, p string, live, fromMCP bool) (ai.AIModelList, error) {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return ai.AIModelList{}, err
	}
	cfg, err := s.queryProvider(ctx, p)
	if err != nil {
		return ai.AIModelList{}, err
	}
	if s.client == nil {
		return ai.AIModelList{
			Provider: cfg.Provider, Models: ai.AIFallbackModelsFor(cfg.Provider),
			Detail: i18n.Localize(ErrUnavailable, i18n.FromContext(ctx)),
		}, nil
	}
	if live {
		return s.client.Models(ctx, cfg), nil
	}
	return s.client.KnownModels(ctx, cfg), nil
}

// Test verifica credencial e destino do provedor p (padrão: ativo).
func (s *Service) Test(ctx context.Context, p string, fromMCP bool) (ai.AITestResult, error) {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return ai.AITestResult{}, err
	}
	cfg, err := s.queryProvider(ctx, p)
	if err != nil {
		return ai.AITestResult{}, err
	}
	if s.client == nil {
		return ai.AITestResult{}, aiFailure(&llm.Error{Kind: ai.AIErrorUpstream, Err: ErrUnavailable})
	}
	if err := s.client.Test(ctx, cfg); err != nil {
		return ai.AITestResult{}, aiFailure(err)
	}
	return ai.AITestResult{OK: true}, nil
}
