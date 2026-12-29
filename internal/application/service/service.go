// Package service gerencia serviços em contêiner que rodam atrás da porta de
// mock da coleção (cadastro no banco; ciclo de vida em
// internal/adapter/outbound/containerservice).
//
// O cliente MCP é recusado em todas as operações (inclusive leituras):
// serviços executam código local e o console/variáveis podem conter segredos.
// A ordem é sempre: checagem MCP → presença do gerente → banco/gerente.
package service

import (
	"context"
	"errors"
	"log/slog"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type serviceRepo interface {
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	ListServices(ctx context.Context, collectionID string, withContent bool) ([]domsvc.MockService, error)
	CreateService(ctx context.Context, svc *domsvc.MockService) error
	GetService(ctx context.Context, id string) (domsvc.MockService, error)
	UpdateService(ctx context.Context, svc *domsvc.MockService) error
	DeleteService(ctx context.Context, id string) error
	SetServiceApproved(ctx context.Context, id string, approved bool) error
	SetServiceEnabled(ctx context.Context, id string, enabled bool) error
}

// serviceManager é implementado por internal/adapter/outbound/containerservice.
// Erros de ação viram ActionError; shared.ErrNotFound vira apperr.NotFound.
type serviceManager interface {
	Status(serviceID string) domsvc.ServiceStatus
	// Saved recebe context.WithoutCancel pois pode reiniciar em segundo plano.
	Saved(ctx context.Context, svc domsvc.MockService)
	Approve(ctx context.Context, serviceID string) error
	Start(ctx context.Context, serviceID string) error
	Stop(ctx context.Context, serviceID string) error
	Restart(ctx context.Context, serviceID string) error
	Delete(ctx context.Context, serviceID string) error
	// Pull recebe context.WithoutCancel: segue após a resposta até CancelPull.
	Pull(ctx context.Context, serviceID, image string) error
	CancelPull(serviceID string)
	Image(ctx context.Context, ref string) (domsvc.ServiceImageInfo, error)
	LocalImages(ctx context.Context) ([]string, error)
	Presets() []domsvc.ServicePreset
	// Subscribe assina console e estados; reset=true indica after maior que o
	// último Seq desta sessão (o cliente deve limpar o backlog local).
	Subscribe(serviceID string, after uint64, locale i18n.Locale) (status domsvc.ServiceStatus, backlog []domsvc.ServiceLogLine, dropped uint64, reset bool, ch <-chan domsvc.ServiceEvent, cancel func())
}

type engineError interface {
	EngineStatus() dommock.MockIsolationStatus
}

var errFromMCP = apperr.Fail(apperr.Forbidden,
	i18n.New("o cliente MCP não pode ver nem mexer nos serviços em contêiner"))

// ErrUnavailable indica ausência do gerente de serviços nesta compilação.
// Também é reutilizado pela geração de serviços com IA.
var ErrUnavailable = apperr.Fail(apperr.Unavailable,
	i18n.New("os serviços em contêiner não estão disponíveis nesta compilação"))

var errNotApproved = i18n.New("aprove o serviço antes de ligá-lo: ele veio de um arquivo importado")

var errUntrusted = i18n.New("esta coleção foi criada por um agente: serviços em contêiner não rodam nela")

// ActionError representa uma recusa de ação (Start/Stop/Restart/Pull) pelo
// estado atual do serviço, incluindo o estado e o motivo localizado.
type ActionError struct {
	Err     error
	State   string
	Message func(locale i18n.Locale) string
}

func (e *ActionError) Error() string { return e.Err.Error() }

func (e *ActionError) Unwrap() error { return e.Err }

func (e *ActionError) Reason(l i18n.Locale) string {
	if e.Message != nil {
		return e.Message(l)
	}
	return i18n.Localize(apperr.UnwrapMessage(e.Err), l)
}

// NoEngineError é retornado por InspectImage/ListImages quando não há motor de
// contêiner disponível, carregando o status para a UI.
type NoEngineError struct {
	Engine dommock.MockIsolationStatus
	Err    error
}

func (e *NoEngineError) Error() string { return e.Err.Error() }

func (e *NoEngineError) Unwrap() error { return e.Err }

// Service contém as regras de serviços em contêiner; seguro para uso concorrente.
type Service struct {
	repo    serviceRepo
	manager serviceManager
	log     *slog.Logger
}

// NewService devolve o serviço; manager pode ser nil (interface nil literal).
func NewService(repo serviceRepo, manager serviceManager, log *slog.Logger) *Service {
	return &Service{repo: repo, manager: manager, log: log}
}

// CheckClient recusa chamadas do cliente MCP antes da leitura do corpo.
func (s *Service) CheckClient(_ context.Context, viaMCP bool) error {
	if viaMCP {
		return errFromMCP
	}
	return nil
}

// CheckClientAndManager valida acesso MCP e disponibilidade do gerente.
func (s *Service) CheckClientAndManager(ctx context.Context, viaMCP bool) error {
	if err := s.CheckClient(ctx, viaMCP); err != nil {
		return err
	}
	if s.manager == nil {
		return ErrUnavailable
	}
	return nil
}

func (s *Service) ListPresets(ctx context.Context, viaMCP bool) ([]domsvc.ServicePreset, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return nil, err
	}
	return apperr.NonNilSlice(s.manager.Presets()), nil
}

// InspectImage consulta a imagem no motor ou devolve NoEngineError se indisponível.
func (s *Service) InspectImage(ctx context.Context, ref string, viaMCP bool) (domsvc.ServiceImageInfo, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return domsvc.ServiceImageInfo{}, err
	}
	if err := domsvc.ValidateServiceImageRef(ref); err != nil {
		return domsvc.ServiceImageInfo{}, apperr.Fail(apperr.InvalidInput, err)
	}
	info, err := s.manager.Image(ctx, ref)
	if err != nil {
		return domsvc.ServiceImageInfo{}, wrapEngineFailure(err)
	}
	return info, nil
}

// ListImages lista imagens locais (repo:tag) ou devolve NoEngineError.
func (s *Service) ListImages(ctx context.Context, viaMCP bool) ([]string, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return nil, err
	}
	images, err := s.manager.LocalImages(ctx)
	if err != nil {
		return nil, wrapEngineFailure(err)
	}
	return apperr.NonNilSlice(images), nil
}

func wrapEngineFailure(err error) error {
	var eng engineError
	switch {
	case errors.As(err, &eng):
		return &NoEngineError{Engine: eng.EngineStatus(), Err: err}
	case errors.Is(err, errors.ErrUnsupported):
		return &NoEngineError{Engine: dommock.MockIsolationStatus{Reason: dommock.MockIsolationReasonNoEngine}, Err: err}
	default:
		return apperr.Fail(apperr.Internal, i18n.Errorf("consultar o motor de contêiner: %w", err))
	}
}

// List devolve os serviços da coleção sem conteúdo de arquivos nem valores secretos.
func (s *Service) List(ctx context.Context, collectionID string, viaMCP bool) ([]dto.ServiceWithStatus, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return nil, err
	}
	if _, err := s.repo.GetCollection(ctx, collectionID); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	services, err := s.repo.ListServices(ctx, collectionID, false)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("listar serviços"))
	}
	out := make([]dto.ServiceWithStatus, 0, len(services))
	for _, svc := range services {
		out = append(out, dto.ServiceWithStatus{Service: withoutSecrets(svc), Status: s.manager.Status(svc.ID)})
	}
	return out, nil
}

// withoutSecrets devolve uma cópia com os valores secretos esvaziados.
func withoutSecrets(svc domsvc.MockService) domsvc.MockService {
	if len(svc.Env) == 0 {
		return svc
	}
	env := make([]domsvc.ServiceEnv, len(svc.Env))
	for i, e := range svc.Env {
		if e.Secret {
			e.Value = ""
		}
		env[i] = e
	}
	svc.Env = env
	return svc
}

// Create cria um serviço já aprovado (importações gravam pelo repositório com approved=false).
func (s *Service) Create(ctx context.Context, collectionID string, svc domsvc.MockService, viaMCP bool) (dto.ServiceWithStatus, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return dto.ServiceWithStatus{}, err
	}
	svc.ID = ""
	svc.CollectionID = collectionID
	svc.Approved = true
	if err := s.validateService(&svc); err != nil {
		return dto.ServiceWithStatus{}, err
	}
	if err := s.repo.CreateService(ctx, &svc); err != nil {
		return dto.ServiceWithStatus{}, apperr.FromRepository(err, i18n.New("criar serviço"))
	}
	s.manager.Saved(context.WithoutCancel(ctx), svc)
	return dto.ServiceWithStatus{Service: svc, Status: s.manager.Status(svc.ID)}, nil
}

func (s *Service) Get(ctx context.Context, id string, viaMCP bool) (dto.ServiceWithStatus, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return dto.ServiceWithStatus{}, err
	}
	svc, err := s.getService(ctx, id)
	if err != nil {
		return dto.ServiceWithStatus{}, err
	}
	return dto.ServiceWithStatus{Service: svc, Status: s.manager.Status(svc.ID)}, nil
}

// Update grava o serviço inteiro e o reinicia em segundo plano se necessário.
// Approved e CollectionID são preservados pelo repositório.
func (s *Service) Update(ctx context.Context, id string, svc domsvc.MockService, viaMCP bool) (dto.ServiceWithStatus, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return dto.ServiceWithStatus{}, err
	}
	svc.ID = id
	if err := s.validateService(&svc); err != nil {
		return dto.ServiceWithStatus{}, err
	}
	if err := s.repo.UpdateService(ctx, &svc); err != nil {
		return dto.ServiceWithStatus{}, apperr.FromRepository(err, i18n.New("atualizar serviço"))
	}
	s.manager.Saved(context.WithoutCancel(ctx), svc)
	return dto.ServiceWithStatus{Service: svc, Status: s.manager.Status(svc.ID)}, nil
}

func (s *Service) validateService(svc *domsvc.MockService) error {
	s.applyPresetDefaults(svc)
	*svc = svc.Sanitized()
	if err := svc.Validate(); err != nil {
		return apperr.Fail(apperr.InvalidInput, err)
	}
	return nil
}

// Preenche memória e timeout da predefinição quando zerados (ex.: Go precisa de mais tempo).
func (s *Service) applyPresetDefaults(svc *domsvc.MockService) {
	if svc.MemoryMiB != 0 && svc.ReadyTimeoutSec != 0 {
		return
	}
	if svc.Mode != "" && svc.Mode != domsvc.MockServiceModePreset {
		return
	}
	for _, p := range s.manager.Presets() {
		if p.ID != svc.Preset {
			continue
		}
		if svc.MemoryMiB == 0 {
			svc.MemoryMiB = p.MemoryMiB
		}
		if svc.ReadyTimeoutSec == 0 {
			svc.ReadyTimeoutSec = p.ReadyTimeoutSec
		}
		return
	}
}

func (s *Service) getService(ctx context.Context, id string) (domsvc.MockService, error) {
	svc, err := s.repo.GetService(ctx, id)
	if err != nil {
		return domsvc.MockService{}, apperr.FromRepository(err, i18n.New("buscar serviço"))
	}
	return svc, nil
}

// Delete para o serviço no gerente e remove o registro mesmo se o motor falhar.
func (s *Service) Delete(ctx context.Context, id string, viaMCP bool) error {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return err
	}
	svc, err := s.getService(ctx, id)
	if err != nil {
		return err
	}
	if err := s.manager.Delete(ctx, svc.ID); err != nil {
		s.log.WarnContext(ctx, "não foi possível parar o serviço removido", "service", svc.ID, "error", err)
	}
	if err := s.repo.DeleteService(ctx, svc.ID); err != nil {
		return apperr.FromRepository(err, i18n.New("remover serviço"))
	}
	return nil
}

// Approve aprova e liga o serviço; não falha se a porta estiver desligada ou a
// coleção não for confiável (o estado devolvido explica o motivo).
func (s *Service) Approve(ctx context.Context, id string, viaMCP bool) (dto.ServiceStateResponse, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return dto.ServiceStateResponse{}, err
	}
	svc, err := s.getService(ctx, id)
	if err != nil {
		return dto.ServiceStateResponse{}, err
	}
	if err := s.repo.SetServiceApproved(ctx, svc.ID, true); err != nil {
		return dto.ServiceStateResponse{}, apperr.FromRepository(err, i18n.New("aprovar serviço"))
	}
	if err := s.repo.SetServiceEnabled(ctx, svc.ID, true); err != nil {
		return dto.ServiceStateResponse{}, apperr.FromRepository(err, i18n.New("ligar serviço"))
	}
	if err := s.manager.Approve(ctx, svc.ID); err != nil {
		s.log.DebugContext(ctx, "o serviço aprovado não subiu", "service", svc.ID, "error", err)
	}
	return dto.ServiceStateResponse{Status: s.manager.Status(svc.ID)}, nil
}

// Start liga e inicia o serviço após validar aprovação e confiança da coleção.
// Com a porta do mock desligada, grava enabled=true e devolve estado port-off.
func (s *Service) Start(ctx context.Context, id string, viaMCP bool) (dto.ServiceStateResponse, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return dto.ServiceStateResponse{}, err
	}
	svc, err := s.startableService(ctx, id)
	if err != nil {
		return dto.ServiceStateResponse{}, err
	}
	if err := s.repo.SetServiceEnabled(ctx, svc.ID, true); err != nil {
		return dto.ServiceStateResponse{}, apperr.FromRepository(err, i18n.New("ligar serviço"))
	}
	return s.actionResponse(svc.ID, s.manager.Start(ctx, svc.ID))
}

func (s *Service) Stop(ctx context.Context, id string, viaMCP bool) (dto.ServiceStateResponse, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return dto.ServiceStateResponse{}, err
	}
	svc, err := s.getService(ctx, id)
	if err != nil {
		return dto.ServiceStateResponse{}, err
	}
	if err := s.repo.SetServiceEnabled(ctx, svc.ID, false); err != nil {
		return dto.ServiceStateResponse{}, apperr.FromRepository(err, i18n.New("desligar serviço"))
	}
	return s.actionResponse(svc.ID, s.manager.Stop(ctx, svc.ID))
}

// Restart reinicia o serviço sem alterar enabled.
func (s *Service) Restart(ctx context.Context, id string, viaMCP bool) (dto.ServiceStateResponse, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return dto.ServiceStateResponse{}, err
	}
	svc, err := s.startableService(ctx, id)
	if err != nil {
		return dto.ServiceStateResponse{}, err
	}
	return s.actionResponse(svc.ID, s.manager.Restart(ctx, svc.ID))
}

func (s *Service) startableService(ctx context.Context, id string) (domsvc.MockService, error) {
	svc, err := s.getService(ctx, id)
	if err != nil {
		return domsvc.MockService{}, err
	}
	if !svc.Approved {
		return domsvc.MockService{}, &ActionError{Err: apperr.Fail(apperr.Conflict, errNotApproved), State: domsvc.ServiceStateNeedsApproval}
	}
	col, err := s.repo.GetCollection(ctx, svc.CollectionID)
	if err != nil {
		return domsvc.MockService{}, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	if !col.Trusted() {
		return domsvc.MockService{}, &ActionError{Err: apperr.Fail(apperr.Conflict, errUntrusted), State: domsvc.ServiceStateUntrusted}
	}
	return svc, nil
}

// PullImage dispara o download da imagem em segundo plano (pedido, needs-image ou serviço).
func (s *Service) PullImage(ctx context.Context, id string, req dto.PullRequest, viaMCP bool) (dto.ServiceStateResponse, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return dto.ServiceStateResponse{}, err
	}
	svc, err := s.getService(ctx, id)
	if err != nil {
		return dto.ServiceStateResponse{}, err
	}
	image := req.Image
	if image == "" {
		if st := s.manager.Status(svc.ID); st.State == domsvc.ServiceStateNeedsImage {
			image = st.Image
		}
	}
	if image == "" {
		image = svc.Image
	}
	if err := domsvc.ValidateServiceImageRef(image); err != nil {
		return dto.ServiceStateResponse{}, apperr.Fail(apperr.InvalidInput, err)
	}
	if err := s.manager.Pull(context.WithoutCancel(ctx), svc.ID, image); err != nil {
		return dto.ServiceStateResponse{}, s.actionError(svc.ID, err)
	}
	return dto.ServiceStateResponse{Status: s.manager.Status(svc.ID)}, nil
}

func (s *Service) CancelPull(ctx context.Context, id string, viaMCP bool) (dto.ServiceStateResponse, error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return dto.ServiceStateResponse{}, err
	}
	svc, err := s.getService(ctx, id)
	if err != nil {
		return dto.ServiceStateResponse{}, err
	}
	s.manager.CancelPull(svc.ID)
	return dto.ServiceStateResponse{Status: s.manager.Status(svc.ID)}, nil
}

func (s *Service) actionResponse(serviceID string, err error) (dto.ServiceStateResponse, error) {
	if err != nil {
		return dto.ServiceStateResponse{}, s.actionError(serviceID, err)
	}
	return dto.ServiceStateResponse{Status: s.manager.Status(serviceID)}, nil
}

type serviceErrorDetail interface {
	error
	ServiceErrorDetail() (string, func(i18n.Locale) string)
}

func (s *Service) actionError(serviceID string, err error) error {
	if errors.Is(err, shared.ErrNotFound) {
		return apperr.FromRepository(err, i18n.New("buscar serviço"))
	}
	action := &ActionError{Err: apperr.Fail(apperr.Conflict, err)}
	if detail, ok := errors.AsType[serviceErrorDetail](err); ok {
		action.State, action.Message = detail.ServiceErrorDetail()
	}
	action.State = s.stateOr(serviceID, action.State)
	return action
}

func (s *Service) stateOr(serviceID, state string) string {
	if state != "" {
		return state
	}
	return s.manager.Status(serviceID).State
}

// Subscribe assina estado e console do serviço a partir de after (0 = início do anel).
// O chamador deve invocar cancel quando terminar; em erro nada foi assinado.
func (s *Service) Subscribe(ctx context.Context, id string, after uint64, locale i18n.Locale, viaMCP bool) (status domsvc.ServiceStatus, backlog []domsvc.ServiceLogLine, dropped uint64, reset bool, events <-chan domsvc.ServiceEvent, cancel func(), err error) {
	if err := s.CheckClientAndManager(ctx, viaMCP); err != nil {
		return domsvc.ServiceStatus{}, nil, 0, false, nil, nil, err
	}
	svc, err := s.getService(ctx, id)
	if err != nil {
		return domsvc.ServiceStatus{}, nil, 0, false, nil, nil, err
	}
	status, backlog, dropped, reset, events, cancel = s.manager.Subscribe(svc.ID, after, locale)
	return status, backlog, dropped, reset, events, cancel, nil
}
