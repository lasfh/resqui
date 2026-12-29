// Package flow implementa as regras dos fluxos (requisições encadeadas). Cada
// passo passa por internal/application/run e pelo engine, com as variáveis
// capturadas do passo anterior injetadas em Locals. O encadeamento em si fica
// em internal/domain/flow.
package flow

import (
	"context"
	"errors"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/application/run"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type flowRepo interface {
	ListFlows(ctx context.Context, collectionID string) ([]*flow.Flow, error)
	CreateFlow(ctx context.Context, f *flow.Flow) error
	GetFlow(ctx context.Context, id string) (*flow.Flow, error)
	UpdateFlow(ctx context.Context, f *flow.Flow) error
	DeleteFlow(ctx context.Context, id string) error
	GetRequest(ctx context.Context, id string) (*collection.Request, error)
}

// runExecutor é implementada por *run.Service.
type runExecutor interface {
	ParseInput(ctx context.Context, req *collection.Request, payload dto.RunPayload) (*run.PreparedRun, error)
	Execute(ctx context.Context, in engine.Input) (*engine.Result, error)
	SaveCookies(ctx context.Context, p *run.PreparedRun)
	SaveVariables(ctx context.Context, p *run.PreparedRun, mutations []engine.Mutation)
	RecordHistory(ctx context.Context, req *collection.Request, resp *execution.Response, method string)
}

type fileResolver interface {
	Resolve(ctx context.Context, body collection.Body) (map[string]httpclient.File, error)
}

type counter interface {
	Add(delta int64) int64
}

// immutableFields são os campos (nome JSON) imutáveis num PUT; steps é substituído por
// inteiro para que remover o primeiro passo não desloque capturas para o seguinte.
var immutableFields = []string{"id", "collectionId", "createdAt", "updatedAt"}

// Service implementa as regras dos fluxos. Seguro para uso concorrente.
type Service struct {
	repo  flowRepo
	exec  runExecutor
	files fileResolver
	runs  counter
}

// NewService cria o serviço de fluxos sobre seus colaboradores.
func NewService(repo flowRepo, exec runExecutor, files fileResolver, runs counter) *Service {
	return &Service{repo: repo, exec: exec, files: files, runs: runs}
}

// List devolve os fluxos da coleção; retorna lista vazia se ela não existir.
func (s *Service) List(ctx context.Context, collectionID string) ([]*flow.Flow, error) {
	flows, err := s.repo.ListFlows(ctx, collectionID)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("listar fluxos"))
	}
	return flows, nil
}

// Create cria um fluxo na coleção da rota após validar os passos.
func (s *Service) Create(ctx context.Context, collectionID string, f flow.Flow) (*flow.Flow, error) {
	f.CollectionID = collectionID // a coleção vem sempre da rota
	if err := s.validateSteps(ctx, f.CollectionID, f.Steps); err != nil {
		return nil, err
	}
	if err := s.repo.CreateFlow(ctx, &f); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("criar fluxo"))
	}
	return &f, nil
}

func (s *Service) Get(ctx context.Context, id string) (*flow.Flow, error) {
	f, err := s.repo.GetFlow(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar fluxo"))
	}
	return f, nil
}

// Update aplica as chaves presentes em incoming sobre current (sem reler do banco),
// mantendo a semântica de última escrita vence com o registro lido antes do
// corpo, e revalida os passos resultantes.
func (s *Service) Update(ctx context.Context, current *flow.Flow, incoming flow.Flow, present dto.PresentFields) (*flow.Flow, error) {
	apperr.ApplyPresentFields(current, incoming, present, immutableFields)
	if err := s.validateSteps(ctx, current.CollectionID, current.Steps); err != nil {
		return nil, err
	}
	if err := s.repo.UpdateFlow(ctx, current); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("atualizar fluxo"))
	}
	return current, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.repo.DeleteFlow(ctx, id); err != nil {
		return apperr.FromRepository(err, i18n.New("remover fluxo"))
	}
	return nil
}

// validateSteps rejeita passos inválidos ao salvar para evitar falhas no meio
// de uma execução com requisições já disparadas.
func (s *Service) validateSteps(ctx context.Context, collectionID string, steps []flow.FlowStep) error {
	for i, step := range steps {
		if step.RequestID == "" {
			return apperr.Fail(apperr.InvalidInput,
				i18n.Errorf("escolha a requisição do passo %d", i+1))
		}
		req, err := s.repo.GetRequest(ctx, step.RequestID)
		if errors.Is(err, shared.ErrNotFound) {
			return apperr.Fail(apperr.InvalidInput,
				i18n.Errorf("o passo %d aponta para uma requisição que não existe", i+1))
		}
		if err != nil {
			return apperr.FromRepository(err, i18n.New("buscar requisição do passo"))
		}
		// Passos de outra coleção rodariam com heranças de auth/variáveis erradas.
		if req.CollectionID != collectionID {
			return apperr.Fail(apperr.InvalidInput,
				i18n.Errorf("o passo %d usa uma requisição de outra coleção", i+1))
		}
	}
	return nil
}

// Run executa f (sem reler do banco). Falhas em passos ficam no relato; erro
// retornado aqui ocorre apenas na validação inicial antes do primeiro passo.
func (s *Service) Run(ctx context.Context, f *flow.Flow, payload dto.FlowRunPayload) (*flow.FlowRun, error) {
	if len(f.Steps) == 0 {
		return nil, apperr.Fail(apperr.InvalidInput, i18n.New("este fluxo não tem nenhum passo"))
	}
	if payload.UntilStepID != "" {
		steps, err := sliceUntilStep(f.Steps, payload.UntilStepID)
		if err != nil {
			return nil, err
		}
		f.Steps = steps
	}

	initial := map[string]string{}
	for _, kv := range payload.Variables {
		if kv.Key != "" {
			initial[kv.Key] = kv.Value
		}
	}

	report := flow.Execute(ctx, f, initial,
		func(ctx context.Context, step flow.FlowStep, vars map[string]string) (flow.Result, error) {
			return s.runStep(ctx, f, step, vars, payload)
		})
	return report, nil
}

// sliceUntilStep corta a lista de passos incluindo o passo de destino.
func sliceUntilStep(steps []flow.FlowStep, stepID string) ([]flow.FlowStep, error) {
	for i, p := range steps {
		if p.ID == stepID {
			return steps[:i+1], nil
		}
	}
	return nil, apperr.Fail(apperr.InvalidInput, i18n.New("o passo informado não é deste fluxo"))
}

func (s *Service) runStep(ctx context.Context, f *flow.Flow, step flow.FlowStep,
	vars map[string]string, payload dto.FlowRunPayload,
) (flow.Result, error) {
	req, err := s.repo.GetRequest(ctx, step.RequestID)
	if errors.Is(err, shared.ErrNotFound) {
		// Passos não têm FK para requisições; a requisição pode ter sido apagada.
		return flow.Result{}, i18n.New("a requisição deste passo não existe mais")
	}
	if err != nil {
		return flow.Result{}, i18n.Errorf("buscar a requisição do passo: %w", err)
	}
	if req.CollectionID != f.CollectionID {
		return flow.Result{Name: req.Name}, i18n.New("a requisição deste passo é de outra coleção")
	}

	// O rascunho se aplica apenas ao passo alvo; outras ocorrências da mesma
	// requisição rodam a versão salva.
	if payload.Request != nil && step.ID == payload.UntilStepID {
		draft := *payload.Request
		draft.ID, draft.CollectionID, draft.FolderID = req.ID, req.CollectionID, req.FolderID
		req = &draft
	}

	p, err := s.exec.ParseInput(ctx, req, dto.RunPayload{
		CollectionID:  f.CollectionID,
		EnvironmentID: payload.EnvironmentID,
		Options:       payload.Options,
		SkipScripts:   payload.SkipScripts,
	})
	if err != nil {
		return flow.Result{Name: req.Name}, err
	}
	// Escopo local tem precedência sobre coleção e ambiente.
	p.In.Locals = vars

	files, err := s.files.Resolve(ctx, req.Body)
	if err != nil {
		return flow.Result{Name: req.Name}, i18n.Errorf("carregar os arquivos do corpo: %w", err)
	}
	p.In.Files = files

	res, err := s.exec.Execute(ctx, p.In)
	if err != nil {
		return flow.Result{Name: req.Name}, run.MapEngineError(err)
	}
	resp := res.Response
	s.runs.Add(int64(res.Sent))

	s.exec.SaveCookies(ctx, p)
	s.exec.SaveVariables(ctx, p, res.Mutations)
	if payload.SaveHistory == nil || *payload.SaveHistory {
		record := *req
		record.Name = step.TitleIn(req.Name, i18n.FromContext(ctx))
		s.exec.RecordHistory(ctx, &record, resp, resp.Request.Method)
	}
	// Erro no pré-script impede o envio e interrompe o fluxo; falha em pm.test não.
	if resp.Script != nil && resp.Script.PreRequestError != "" {
		return flow.Result{Name: req.Name, Response: resp},
			i18n.Errorf("o script de pré-requisição falhou: %s", resp.Script.PreRequestError)
	}
	return flow.Result{Name: req.Name, Response: resp, Skipped: res.Skipped}, nil
}
