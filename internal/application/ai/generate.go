package ai

import (
	"context"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/application/mockgen"
	appsvc "github.com/lasfh/resqui/internal/application/service"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
)

// Geração de mocks com IA: prévia e geração usam o mesmo construtor de contexto
// (mockgen.Build) e o mesmo pedido (generationRequest), sem gravar nada no banco.

// MaxConcurrentGenerations limita gerações concorrentes para conter gasto e uso de
// conexões longas com os provedores.
const MaxConcurrentGenerations = 2

// Slots controla o limite de gerações em andamento por servidor.
// O valor zero é válido e seguro para uso concorrente.
type Slots struct {
	mu       sync.Mutex
	inFlight int
}

// NewSlots devolve um controlador com todas as vagas livres.
func NewSlots() *Slots { return &Slots{} }

// Acquire reserva uma vaga de geração e informa se conseguiu.
// Quem receber true deve chamar Release ao concluir.
func (s *Slots) Acquire() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inFlight >= MaxConcurrentGenerations {
		return false
	}
	s.inFlight++
	return true
}

// Release devolve uma vaga reservada por Acquire.
func (s *Slots) Release() {
	s.mu.Lock()
	s.inFlight--
	s.mu.Unlock()
}

// InFlight informa quantas gerações ocupam vaga no momento.
func (s *Slots) InFlight() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inFlight
}

// serviceManager é o subconjunto de *containerservice.Manager usado na geração de serviço.
type serviceManager interface {
	Presets() []domsvc.ServicePreset
	Status(serviceID string) domsvc.ServiceStatus
}

// executor é o subconjunto de *mockjs.Supervisor usado para checar sintaxe fora do processo.
type executor interface {
	CheckSyntax(ctx context.Context, codes []string) ([]*ai.MockSyntaxError, error)
}

// InvalidOutput indica que o provedor respondeu, mas a saída não passou na
// validação do rascunho. Como a geração já ocorreu, deve sair pelo evento error
// do fluxo, não como erro HTTP anterior à abertura.
type InvalidOutput struct {
	Reason *Error
}

func (e *InvalidOutput) Error() string { return e.Reason.Error() }

func (e *InvalidOutput) Unwrap() error { return e.Reason }

// AbortedError indica cancelamento pelo cliente durante a chamada ao provedor.
type AbortedError struct {
	Err error
}

func (e *AbortedError) Error() string { return e.Err.Error() }

func (e *AbortedError) Unwrap() error { return e.Err }

// generationInput coleta no banco os dados para mockgen.Build. Ambientes,
// globais, token da API e credenciais entram apenas para redação de segredos.
func (s *Service) generationInput(ctx context.Context, collectionID string, genReq ai.MockGenerationRequest) (mockgen.Input, error) {
	col, err := s.repo.GetCollection(ctx, collectionID)
	if err != nil {
		return mockgen.Input{}, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	in := mockgen.Input{Collection: col, Request: genReq}
	if in.Folders, err = s.repo.ListFolders(ctx, collectionID); err != nil {
		return mockgen.Input{}, apperr.FromRepository(err, i18n.New("listar pastas"))
	}
	if in.Requests, err = s.repo.ListRequests(ctx, collectionID); err != nil {
		return mockgen.Input{}, apperr.FromRepository(err, i18n.New("listar requisições"))
	}
	if in.Mocks, err = s.repo.ListMocks(ctx, collectionID); err != nil {
		return mockgen.Input{}, apperr.FromRepository(err, i18n.New("listar mocks"))
	}
	cfg, err := s.repo.GetMockConfig(ctx, collectionID)
	if err != nil {
		return mockgen.Input{}, apperr.FromRepository(err, i18n.New("buscar configuração do mock"))
	}
	in.Seed = cfg.Seed
	if in.Environments, err = s.repo.ListEnvironments(ctx, collectionID); err != nil {
		return mockgen.Input{}, apperr.FromRepository(err, i18n.New("listar ambientes"))
	}
	globals, err := s.repo.GetGlobals(ctx)
	if err != nil {
		return mockgen.Input{}, apperr.FromRepository(err, i18n.New("buscar globais"))
	}
	in.Globals = globals.Variables
	if s.token != "" {
		in.Secrets = []string{s.token}
	}
	if s.client != nil {
		// Credenciais de todos os provedores entram na redação para evitar
		// vazamento caso tenham sido coladas em descrições ou exemplos.
		in.Secrets = append(in.Secrets, s.client.CredentialSecrets(ctx)...)
	}
	if err := s.serviceInput(ctx, collectionID, &in); err != nil {
		return mockgen.Input{}, err
	}
	in.LastResponses = s.lastResponses(ctx, collectionID, in)
	in.LastStreams = s.lastStreams(ctx, collectionID, in)
	return in, nil
}

// serviceInput carrega serviços, predefinições e o estado atual no destino
// serviço. O conteúdo dos arquivos só é lido em revisão (ServiceID preenchido).
func (s *Service) serviceInput(ctx context.Context, collectionID string, in *mockgen.Input) error {
	genSvc := in.Request.Service
	if genSvc == nil || s.services == nil {
		return nil
	}
	isRevision := genSvc.ServiceID != ""
	services, err := s.repo.ListServices(ctx, collectionID, isRevision)
	if err != nil {
		return apperr.FromRepository(err, i18n.New("listar serviços"))
	}
	in.Services = services
	in.Presets = s.services.Presets()
	if isRevision {
		for _, svc := range services {
			if svc.ID == genSvc.ServiceID {
				st := s.services.Status(svc.ID)
				in.ServiceStatus = &st
				break
			}
		}
	}
	return nil
}

// lastStreams lê a sessão em fluxo (SSE/WebSocket) mais recente dos alvos sem
// exemplo salvo. Falhas de histórico são registradas em log sem interromper a operação;
// os itens seguem crus porque a redação acontece em mockgen.Build.
func (s *Service) lastStreams(ctx context.Context, collectionID string, in mockgen.Input) map[string]mockgen.ReceivedStream {
	targets := mockgen.LastResponseTargets(in)
	if len(targets) == 0 {
		return nil
	}
	streams, err := s.repo.LastStreams(ctx, targets)
	if err != nil {
		if ctx.Err() == nil {
			s.log.WarnContext(ctx, "não foi possível ler as últimas sessões em fluxo do histórico para a geração de mocks", "collection", collectionID, "error", err)
		}
		return nil
	}
	out := make(map[string]mockgen.ReceivedStream, len(streams))
	for id, f := range streams {
		out[id] = mockgen.ReceivedStream{Method: f.Method, WebSocket: f.WebSocket, Events: f.Events, Messages: f.Messages, Secrets: f.Secrets}
	}
	return out
}

// lastResponses lê do histórico as últimas execution.ReceivedResponse dos
// alvos sem exemplo salvo. Falhas são registradas em log sem derrubar a operação.
func (s *Service) lastResponses(ctx context.Context, collectionID string, in mockgen.Input) map[string][]execution.ReceivedResponse {
	targets := mockgen.LastResponseTargets(in)
	if len(targets) == 0 {
		return nil
	}
	responses, err := s.repo.LastResponses(ctx, targets, mockgen.MaxLastResponses)
	if err != nil {
		// Não registra falha quando o cliente cancelou a requisição (ex.: prévia substituída).
		if ctx.Err() == nil {
			s.log.WarnContext(ctx, "não foi possível ler as últimas respostas do histórico para a geração de mocks", "collection", collectionID, "error", err)
		}
		return nil
	}
	return responses
}

func (s *Service) buildContext(ctx context.Context, collectionID string, genReq ai.MockGenerationRequest) (mockgen.Context, error) {
	if genReq.Service != nil && s.services == nil {
		return mockgen.Context{}, appsvc.ErrUnavailable
	}
	in, err := s.generationInput(ctx, collectionID, genReq)
	if err != nil {
		return mockgen.Context{}, err
	}
	genCtx, err := mockgen.Build(ctx, in)
	if err != nil {
		return mockgen.Context{}, apperr.Fail(apperr.InvalidInput, err)
	}
	return genCtx, nil
}

var errSettingsChanged = i18n.New("a configuração da IA mudou desde que esta janela a leu: confira o destino e tente de novo")

// generationSettings lê a configuração ativa uma única vez e valida se
// provedor e modelo ainda batem com o que a tela exibiu.
func (s *Service) generationSettings(ctx context.Context, genReq ai.MockGenerationRequest) (ai.AIProviderSettings, error) {
	cfg, err := s.repo.GetActiveAISettings(ctx)
	if err != nil {
		return ai.AIProviderSettings{}, apperr.FromRepository(err, i18n.New("buscar configuração da IA"))
	}
	if (genReq.Provider != "" && genReq.Provider != cfg.Provider) || (genReq.Model != "" && genReq.Model != cfg.Model) {
		return ai.AIProviderSettings{}, aiFailure(&llm.Error{Kind: ai.AIErrorChanged, Err: errSettingsChanged})
	}
	return cfg, nil
}

// generationRequest monta o mesmo pedido usado pela prévia (estimativa) e pela
// geração (envio). Modelo, esforço e MaxTokens ficam a cargo do despachante.
func generationRequest(ctx context.Context, genReq ai.MockGenerationRequest, genCtx mockgen.Context) llm.GenerateRequest {
	lang := mockgen.Language(ctx, genReq.Language)
	req := llm.GenerateRequest{
		System:  genCtx.SystemPrompt(),
		Context: genCtx.Text,
		Prompt:  mockgen.UserPrompt(lang, genReq.Prompt),
		Schema:  genCtx.OutputSchema(),
	}
	for _, t := range genReq.Turns {
		req.Turns = append(req.Turns, llm.Turn{Prompt: mockgen.UserPrompt(lang, t.Prompt), Output: t.Output})
	}
	return req
}

// localWindowTimeout limita a consulta da janela de um modelo local para não travar a prévia.
const localWindowTimeout = 3 * time.Second

// PreviewMockGeneration devolve o contexto, destino, estimativa de tokens e
// ajuste à janela sem chamar provedores de nuvem.
func (s *Service) PreviewMockGeneration(ctx context.Context, collectionID string, genReq ai.MockGenerationRequest, fromMCP bool) (ai.MockGenerationPreview, error) {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return ai.MockGenerationPreview{}, err
	}
	genCtx, err := s.buildContext(ctx, collectionID, genReq)
	if err != nil {
		return ai.MockGenerationPreview{}, err
	}
	cfg, err := s.generationSettings(ctx, genReq)
	if err != nil {
		return ai.MockGenerationPreview{}, err
	}
	prev := genCtx.Preview()
	prev.Provider, prev.Model = cfg.Provider, cfg.Model
	var window llm.Window
	if s.client == nil {
		prev.Endpoint, prev.Destination = destinationWithoutClient(cfg)
	} else {
		e := s.client.Endpoint(cfg)
		prev.Endpoint, prev.Destination = e.URL, e.Destination
		ctxWindow, cancel := ctx, context.CancelFunc(func() {})
		if ai.AIProviderIsLocal(cfg.Provider) {
			ctxWindow, cancel = context.WithTimeout(ctx, localWindowTimeout)
		}
		window = s.client.Window(ctxWindow, cfg)
		cancel()
	}
	conservative, optimistic := llm.EstimateTokens(llm.RequestBytes(generationRequest(ctx, genReq, genCtx)))
	prev.EstimatedTokens, prev.ContextWindow = conservative, window.ContextTokens
	prev.Fit = llm.Fit(conservative, optimistic, window)
	// Uma lista nova: append sobre a do contexto escreveria no vetor dele.
	warnings := make([]string, 0, len(prev.Warnings)+1)
	warnings = append(warnings, prev.Warnings...)
	if ai.AIProviderIsLocal(cfg.Provider) && cfg.Model != "" {
		warnings = append(warnings, localWindowWarnings(i18n.FromContext(ctx), cfg.Provider, prev.Fit, conservative, window.ContextTokens)...)
	}
	prev.Warnings = warnings
	return prev, nil
}

// localWindowWarnings diferencia LM Studio e Ollama porque no LM Studio a janela
// é escolhida ao carregar o modelo, enquanto no Ollama é controlada por num_ctx.
func localWindowWarnings(l i18n.Locale, provider, fit string, conservative, window int) []string {
	lmstudio := provider == ai.AIProviderLMStudio
	switch fit {
	case ai.MockGenerationFitTooBig:
		return []string{i18n.T(l, "o pedido estimado (≈%d tokens) não cabe na janela do modelo (%d tokens): escolha menos alvos, desligue os corpos dos exemplos ou use um modelo com janela maior", conservative, window)}
	case ai.MockGenerationFitTight:
		if lmstudio {
			return []string{i18n.T(l, "o pedido estimado (≈%d tokens) e a resposta podem passar da janela do modelo (%d tokens): se a resposta vier cortada, escolha menos alvos ou carregue o modelo com uma janela maior", conservative, window)}
		}
		return []string{i18n.T(l, "o pedido estimado (≈%d tokens) e a resposta podem passar da janela do modelo (%d tokens): se a resposta vier cortada, escolha menos alvos ou use um modelo com janela maior", conservative, window)}
	case ai.MockGenerationFitUnknown:
		if lmstudio {
			return []string{i18n.T(l, "a janela de contexto do modelo não é conhecida (o modelo pode não estar carregado): se a resposta vier cortada, escolha menos alvos ou carregue o modelo com uma janela maior")}
		}
		return []string{i18n.T(l, "não foi possível saber a janela de contexto do modelo: se a resposta vier cortada, escolha menos alvos")}
	}
	return nil
}

// GenerateMocks executa a geração no provedor ativo e devolve o rascunho.
// progress pode ser chamado de outra goroutine (uma chamada por vez) e nunca
// após o retorno. Falhas antes da chamada saem como apperr/Error; saída inválida
// sai como InvalidOutput; cancelamento do contexto sai como AbortedError.
func (s *Service) GenerateMocks(ctx context.Context, collectionID string, genReq ai.MockGenerationRequest, fromMCP bool, progress func(llm.Progress)) (ai.MockGenerationResult, error) {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return ai.MockGenerationResult{}, err
	}
	genCtx, err := s.buildContext(ctx, collectionID, genReq)
	if err != nil {
		return ai.MockGenerationResult{}, err
	}
	if s.client == nil {
		return ai.MockGenerationResult{}, aiFailure(&llm.Error{Kind: ai.AIErrorUpstream, Err: ErrUnavailable})
	}
	cfg, err := s.generationSettings(ctx, genReq)
	if err != nil {
		return ai.MockGenerationResult{}, err
	}
	if !s.slots.Acquire() {
		return ai.MockGenerationResult{}, aiFailure(&llm.Error{Kind: ai.AIErrorBusy,
			Err: i18n.Errorf("já há %d gerações de mocks em andamento; espere uma terminar", MaxConcurrentGenerations)})
	}
	// Libera a vaga antes de entregar o resultado grande ao cliente para que um
	// consumidor lento não bloqueie outras gerações.
	release := sync.OnceFunc(s.slots.Release)
	defer release()

	req := generationRequest(ctx, genReq, genCtx)
	start := time.Now()
	output, err := s.client.Generate(ctx, cfg, req, progress)
	if ctx.Err() != nil {
		return ai.MockGenerationResult{}, &AbortedError{Err: ctx.Err()}
	}
	l := i18n.FromContext(ctx)
	if err != nil {
		release()
		s.log.WarnContext(ctx, "geração de mocks falhou", "collection", collectionID, "provider", cfg.Provider, "type", llm.KindOf(err))
		return ai.MockGenerationResult{}, aiFailure(err)
	}

	// Evita passar um ponteiro nil tipado na interface SyntaxChecker.
	var checker mockgen.SyntaxChecker
	if s.executor != nil {
		checker = s.executor
	}
	// Usa o Validate do contexto porque ele conhece o transporte de cada alvo
	// (por exemplo, para avisar WebSocket sem ctx.websocket(...)).
	result, err := genCtx.Validate(ctx, output.Text, checker)
	release()
	if err != nil {
		return ai.MockGenerationResult{}, &InvalidOutput{Reason: &Error{Err: apperr.Fail(ErrorKind(ai.AIErrorUpstream), err), Kind: ai.AIErrorUpstream}}
	}
	// Lista nova: append sobre genCtx.Warnings alteraria o slice dele e, sem
	// avisos, resultaria em null no JSON.
	warnings := make([]string, 0, len(genCtx.Warnings)+len(result.Warnings)+1)
	result.Warnings = append(append(warnings, genCtx.Warnings...), result.Warnings...)
	if ai.AIProviderIsLocal(cfg.Provider) {
		if genCtx.IsService() {
			result.Warnings = append(result.Warnings, i18n.T(l, "modelo local: confira os arquivos e o console do serviço"))
		} else {
			result.Warnings = append(result.Warnings, i18n.T(l, "modelo local: confira e teste cada mock"))
		}
	}
	result.Model, result.Usage = output.Model, output.Usage
	result.DurationMS = time.Since(start).Milliseconds()
	files := 0
	if result.Service != nil {
		files = len(result.Service.Files)
	}
	s.log.InfoContext(ctx, "mocks gerados", "collection", collectionID, "provider", cfg.Provider, "model", output.Model, "mocks", len(result.Mocks),
		"service_files", files, "input_tokens", output.Usage.InputTokens, "output_tokens", output.Usage.OutputTokens, "duration", time.Since(start))
	return result, nil
}
