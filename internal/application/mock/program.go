package mock

import (
	"context"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/domain/collection"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

type programRepo interface {
	ListMocks(ctx context.Context, collectionID string) ([]*dommock.Mock, error)
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	ListMockSources(ctx context.Context, collectionID string) ([]dommock.MockSource, error)
	GetMockConfig(ctx context.Context, collectionID string) (dommock.MockConfig, error)
}

// ProgramLoader lê do banco as rotas e o programa de mocks com código de uma coleção
// a cada pedido, permitindo que alterações valham imediatamente. Conhece apenas
// o repositório para evitar ciclo de montagem com mockserver.Manager.
type ProgramLoader struct {
	repo programRepo
}

// NewProgramLoader cria o leitor sobre repo.
func NewProgramLoader(repo programRepo) *ProgramLoader {
	return &ProgramLoader{repo: repo}
}

// CollectionRoutes monta as rotas servidas pelo mock. Devolve erros crus do
// repositório para o chamador decidir como embrulhar ou registrar.
func (p *ProgramLoader) CollectionRoutes(ctx context.Context, collectionID string) ([]mockserver.Route, error) {
	if collectionID == "" {
		return nil, nil
	}
	mocks, err := p.repo.ListMocks(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	return mockserver.RoutesOf(mocks), nil
}

// CollectionProgram monta o programa dos mocks com código ativos da coleção,
// devolvendo erros crus do repositório.
func (p *ProgramLoader) CollectionProgram(ctx context.Context, collectionID string) (mockserver.Program, error) {
	c, err := p.repo.GetCollection(ctx, collectionID)
	if err != nil {
		return mockserver.Program{}, err
	}
	// Evita carregar corpos dos mocks fixos nesta leitura feita a cada pedido.
	sources, err := p.repo.ListMockSources(ctx, collectionID)
	if err != nil {
		return mockserver.Program{}, err
	}
	cfg, err := p.repo.GetMockConfig(ctx, collectionID)
	if err != nil {
		return mockserver.Program{}, err
	}
	prog := mockserver.Program{CollectionID: collectionID, Trusted: c.Trusted(), Seed: cfg.Seed, Sources: make([]mockserver.Source, 0, len(sources))}
	for _, src := range sources {
		prog.Sources = append(prog.Sources, mockserver.Source{MockID: src.ID, Method: src.Method, Path: src.Path, Code: src.Code})
	}
	return prog, nil
}
