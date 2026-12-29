// Package environment implementa as regras dos conjuntos nomeados de variáveis
// de uma coleção (CRUD e PATCH das chaves informadas).
package environment

import (
	"context"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	domenv "github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type environmentRepo interface {
	ListEnvironments(ctx context.Context, collectionID string) ([]*domenv.Environment, error)
	CreateEnvironment(ctx context.Context, e *domenv.Environment) error
	GetEnvironment(ctx context.Context, id string) (*domenv.Environment, error)
	UpdateEnvironment(ctx context.Context, e *domenv.Environment) error
	DeleteEnvironment(ctx context.Context, id string) error
	MergeEnvironmentVariables(ctx context.Context, id string, patches []shared.VariablePatch) (*shared.MergeResult, error)
}

// immutableFields são os campos (nome JSON) imutáveis num PUT para não mover o ambiente
// de coleção nem alterar sua identidade/datas.
var immutableFields = []string{"id", "collectionId", "createdAt", "updatedAt"}

// Service implementa as regras dos ambientes.
type Service struct {
	repo environmentRepo
}

// NewService cria o serviço de ambientes sobre repo.
func NewService(repo environmentRepo) *Service {
	return &Service{repo: repo}
}

// List devolve os ambientes da coleção; retorna lista vazia se ela não existir.
func (s *Service) List(ctx context.Context, collectionID string) ([]*domenv.Environment, error) {
	envs, err := s.repo.ListEnvironments(ctx, collectionID)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("listar ambientes"))
	}
	return envs, nil
}

// Create cria um ambiente na coleção informada (sempre pela rota).
func (s *Service) Create(ctx context.Context, collectionID string, e domenv.Environment) (*domenv.Environment, error) {
	if e.Name == "" {
		return nil, apperr.Fail(apperr.InvalidInput, i18n.New("o nome do ambiente é obrigatório"))
	}
	e.CollectionID = collectionID // a coleção vem sempre da rota
	if err := s.repo.CreateEnvironment(ctx, &e); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("criar ambiente"))
	}
	return &e, nil
}

func (s *Service) Get(ctx context.Context, id string) (*domenv.Environment, error) {
	e, err := s.repo.GetEnvironment(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar ambiente"))
	}
	return e, nil
}

// Update aplica as chaves presentes em incoming sobre current, sem reler do banco:
// preserva a semântica de última escrita vence com o registro lido antes do
// corpo (e mantém o 404 na gravação se o ambiente tiver sido apagado).
func (s *Service) Update(ctx context.Context, current *domenv.Environment, incoming domenv.Environment, present dto.PresentFields) (*domenv.Environment, error) {
	apperr.ApplyPresentFields(current, incoming, present, immutableFields)
	if current.Variables == nil {
		// "variables": null é a lista vazia, e não um null gravado no banco.
		current.Variables = []shared.KeyValue{}
	}
	if err := s.repo.UpdateEnvironment(ctx, current); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("atualizar ambiente"))
	}
	return current, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.repo.DeleteEnvironment(ctx, id); err != nil {
		return apperr.FromRepository(err, i18n.New("remover ambiente"))
	}
	return nil
}

// PatchVariables atualiza apenas as chaves nomeadas em patches. Chamadas via MCP
// não podem remover a marca de segredo.
func (s *Service) PatchVariables(ctx context.Context, id string, patches []shared.VariablePatch, fromMCP bool) (dto.VariablesMergeResponse, error) {
	if err := apperr.ValidateVariablePatch(patches, fromMCP); err != nil {
		return dto.VariablesMergeResponse{}, err
	}
	merged, err := s.repo.MergeEnvironmentVariables(ctx, id, patches)
	if err != nil {
		return dto.VariablesMergeResponse{}, apperr.FromRepository(err, i18n.New("definir variáveis"))
	}
	return dto.VariablesMergeResponse{
		Name: merged.Name, Variables: merged.Variables, MergeReport: merged.Report,
	}, nil
}
