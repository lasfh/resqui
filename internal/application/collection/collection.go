// Package collection gerencia CRUD, árvore, variáveis e confiança de coleções.
//
// Coleções criadas via MCP nascem com Origin = "mcp" (não confiáveis): scripts
// não rodam e globais não são resolvidas até a pessoa confiar pela interface.
// O handler lê handler.ClientHeader (handler.ChamadaDoMCP) e repassa fromMCP;
// a trava protege contra ações do agente, não contra quem já possui o token.
package collection

import (
	"context"
	"log/slog"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/oauth2"
	"github.com/lasfh/resqui/internal/application/sync"
	domcol "github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type collectionRepo interface {
	ListCollections(ctx context.Context) ([]*domcol.Collection, error)
	CreateCollection(ctx context.Context, c *domcol.Collection) error
	GetCollection(ctx context.Context, id string) (*domcol.Collection, error)
	UpdateCollection(ctx context.Context, c *domcol.Collection) error
	DeleteCollection(ctx context.Context, id string) error
	DeleteOAuthTokensByPrefix(ctx context.Context, prefix string) (int64, error)
	ListFolders(ctx context.Context, collectionID string) ([]*domcol.Folder, error)
	ListRequests(ctx context.Context, collectionID string) ([]*domcol.Request, error)
	MergeCollectionVariables(ctx context.Context, id string, patches []shared.VariablePatch) (*shared.MergeResult, error)
}

// mockStopper é o subconjunto de internal/application/mock usado para
// derrubar recursos ativos quando uma coleção é removida.
type mockStopper interface {
	StopForCollection(ctx context.Context, collectionID string)
}

// immutableFields lista os campos JSON ignorados por apperr.ApplyPresentFields no PUT:
// origin tem regra própria em Update e source muda só via internal/application/sync.
var immutableFields = []string{"id", "origin", "source", "createdAt", "updatedAt"}

// Service coordena as operações de coleção. Seguro para uso concorrente.
type Service struct {
	repo  collectionRepo
	mocks mockStopper
	log   *slog.Logger
}

// NewService cria o serviço de coleções. mocks e repo são obrigatórios.
func NewService(repo collectionRepo, mocks mockStopper, log *slog.Logger) *Service {
	return &Service{repo: repo, mocks: mocks, log: log}
}

func isValidOrigin(origin string) bool {
	return origin == "" || origin == domcol.OriginMCP
}

// List devolve todas as coleções em ordem alfabética.
func (s *Service) List(ctx context.Context) ([]*domcol.Collection, error) {
	cs, err := s.repo.ListCollections(ctx)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("listar coleções"))
	}
	return cs, nil
}

// New devolve a coleção com opções padrão para servir de base ao decode do POST.
func (s *Service) New() domcol.Collection {
	return domcol.Collection{Options: domcol.DefaultRunOptions()}
}

// Create grava uma nova coleção. Chamadas MCP sempre nascem com Origin = "mcp".
func (s *Service) Create(ctx context.Context, c domcol.Collection, fromMCP bool) (*domcol.Collection, error) {
	if c.Name == "" {
		return nil, apperr.Fail(apperr.InvalidInput, i18n.New("o nome da coleção é obrigatório"))
	}
	if !isValidOrigin(c.Origin) {
		return nil, apperr.Fail(apperr.InvalidInput, i18n.New(`origin aceita só "" (confiável) ou "mcp"`))
	}
	if fromMCP {
		c.Origin = domcol.OriginMCP
	}
	// Source só nasce pela sincronização (internal/application/sync).
	c.Source = nil
	if err := s.repo.CreateCollection(ctx, &c); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("criar coleção"))
	}
	return &c, nil
}

// Get devolve a coleção pelo id.
func (s *Service) Get(ctx context.Context, id string) (*domcol.Collection, error) {
	c, err := s.repo.GetCollection(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	return c, nil
}

// Update aplica um PUT parcial sobre current (buscada antes da leitura do corpo)
// sem relê-la do banco, preservando a semântica de trava e última escrita vence.
func (s *Service) Update(ctx context.Context, current *domcol.Collection, incoming domcol.Collection, present dto.PresentFields, fromMCP bool) (*domcol.Collection, error) {
	before := *current
	apperr.ApplyPresentFields(current, incoming, present, immutableFields)
	// Em coleção sincronizada, nome, descrição e auth vêm do arquivo; repetir
	// os valores atuais passa porque a interface envia o objeto inteiro.
	if sync.MutatesSyncedFields(&before, current) {
		if err := sync.ReadOnlyLock(&before); err != nil {
			return nil, err
		}
	}
	// origin só muda quando presente e nunca via MCP (confiar é decisão da pessoa).
	if present.Has("origin") && !fromMCP {
		if !isValidOrigin(incoming.Origin) {
			return nil, apperr.Fail(apperr.InvalidInput, i18n.New(`origin aceita só "" (confiável) ou "mcp"`))
		}
		current.Origin = incoming.Origin
	}
	if err := s.repo.UpdateCollection(ctx, current); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("atualizar coleção"))
	}
	return current, nil
}

// Delete remove a coleção, encerra o mock/serviços dela e limpa tokens OAuth 2.0 órfãos.
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.repo.DeleteCollection(ctx, id); err != nil {
		return apperr.FromRepository(err, i18n.New("remover coleção"))
	}
	// Encerra servidor, trabalhador de mock JS e contêineres para não prender portas.
	s.mocks.StopForCollection(ctx, id)
	// Usa WithoutCancel porque a coleção já foi apagada; falhar aqui só registra aviso.
	detached := context.WithoutCancel(ctx)
	if _, err := s.repo.DeleteOAuthTokensByPrefix(detached, oauth2.NormalizeTokenPrefix(id)); err != nil {
		s.log.WarnContext(detached, "não foi possível apagar os tokens da coleção removida", "collection", id, "error", err)
	}
	return nil
}

// Tree devolve a hierarquia de pastas e requisições da coleção.
func (s *Service) Tree(ctx context.Context, id string) ([]*domcol.TreeNode, error) {
	if _, err := s.repo.GetCollection(ctx, id); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	folders, err := s.repo.ListFolders(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("listar pastas"))
	}
	requests, err := s.repo.ListRequests(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("listar requisições"))
	}
	return domcol.BuildTree(folders, requests), nil
}

// PatchVariables aplica alterações parciais nas variáveis da coleção sem
// permitir que clientes MCP removam a marca de segredo.
func (s *Service) PatchVariables(ctx context.Context, id string, patches []shared.VariablePatch, fromMCP bool) (dto.VariablesMergeResponse, error) {
	if err := apperr.ValidateVariablePatch(patches, fromMCP); err != nil {
		return dto.VariablesMergeResponse{}, err
	}
	merged, err := s.repo.MergeCollectionVariables(ctx, id, patches)
	if err != nil {
		return dto.VariablesMergeResponse{}, apperr.FromRepository(err, i18n.New("definir variáveis"))
	}
	return dto.VariablesMergeResponse{
		Name: merged.Name, Variables: merged.Variables, MergeReport: merged.Report,
	}, nil
}

// Trust remove a marca de origem não confiável da coleção.
// Recusa chamadas do MCP antes de consultar o banco.
func (s *Service) Trust(ctx context.Context, id string, fromMCP bool) (*domcol.Collection, error) {
	if fromMCP {
		return nil, apperr.Fail(apperr.Forbidden,
			i18n.New("só a pessoa, pela interface, pode confiar numa coleção criada por um agente"))
	}
	c, err := s.repo.GetCollection(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	if c.Origin != "" {
		c.Origin = ""
		if err := s.repo.UpdateCollection(ctx, c); err != nil {
			return nil, apperr.FromRepository(err, i18n.New("confiar na coleção"))
		}
	}
	return c, nil
}
