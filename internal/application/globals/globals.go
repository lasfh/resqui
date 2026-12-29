// Package globals implementa as regras das variáveis globais (registro único
// compartilhado por coleções confiáveis).
package globals

import (
	"context"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type globalsRepo interface {
	GetGlobals(ctx context.Context) (environment.Globals, error)
	SaveGlobals(ctx context.Context, vars []shared.KeyValue) (environment.Globals, error)
	MergeGlobalVariables(ctx context.Context, patches []shared.VariablePatch) (*shared.MergeResult, error)
}

// Service implementa as regras das variáveis globais.
type Service struct {
	repo globalsRepo
}

// NewService cria o serviço de variáveis globais sobre repo.
func NewService(repo globalsRepo) *Service {
	return &Service{repo: repo}
}

func (s *Service) Get(ctx context.Context) (environment.Globals, error) {
	g, err := s.repo.GetGlobals(ctx)
	if err != nil {
		return environment.Globals{}, apperr.FromRepository(err, i18n.New("buscar variáveis globais"))
	}
	return g, nil
}

// Update substitui a lista inteira quando "variables" está presente; caso
// contrário devolve o estado atual sem gravar.
func (s *Service) Update(ctx context.Context, payload dto.GlobalsPayload, present dto.PresentFields) (environment.Globals, error) {
	if !present.Has("variables") {
		return s.Get(ctx)
	}
	if payload.Variables == nil {
		payload.Variables = []shared.KeyValue{}
	}
	g, err := s.repo.SaveGlobals(ctx, payload.Variables)
	if err != nil {
		return environment.Globals{}, apperr.FromRepository(err, i18n.New("salvar variáveis globais"))
	}
	return g, nil
}

// PatchVariables atualiza apenas as chaves nomeadas em patches. Chamadas via MCP
// não podem remover a marca de segredo.
func (s *Service) PatchVariables(ctx context.Context, patches []shared.VariablePatch, fromMCP bool) (dto.VariablesMergeResponse, error) {
	if err := apperr.ValidateVariablePatch(patches, fromMCP); err != nil {
		return dto.VariablesMergeResponse{}, err
	}
	merged, err := s.repo.MergeGlobalVariables(ctx, patches)
	if err != nil {
		return dto.VariablesMergeResponse{}, apperr.FromRepository(err, i18n.New("definir variáveis"))
	}
	return dto.VariablesMergeResponse{
		// O nome exibido das globais é rótulo e sai traduzido no idioma do pedido.
		Name: i18n.Tc(ctx, "Globais"), Variables: merged.Variables, MergeReport: merged.Report,
	}, nil
}
