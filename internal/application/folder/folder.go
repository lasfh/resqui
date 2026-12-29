// Package folder implementa as regras das pastas na árvore de uma coleção.
package folder

import (
	"context"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type folderRepo interface {
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	CreateFolder(ctx context.Context, f *collection.Folder) error
	GetFolder(ctx context.Context, id string) (*collection.Folder, error)
	UpdateFolder(ctx context.Context, f *collection.Folder) error
	DeleteFolder(ctx context.Context, id string) error
	MoveFolder(ctx context.Context, id string, parentID *string, position int) error
}

// immutableFields são os campos (nome JSON) imutáveis num PUT; coleção, pai e posição
// mudam apenas via Move (que valida ciclo e coleção).
var immutableFields = []string{"id", "collectionId", "parentId", "position", "createdAt", "updatedAt"}

// Service implementa as regras das pastas.
type Service struct {
	repo folderRepo
}

// NewService cria o serviço de pastas sobre repo.
func NewService(repo folderRepo) *Service {
	return &Service{repo: repo}
}

// GetCollection busca a coleção alvo antes de ler o corpo de Create.
func (s *Service) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	c, err := s.repo.GetCollection(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	return c, nil
}

// Create cria uma pasta em col (sem relê-la do banco), ignorando
// collectionId vindo no corpo.
func (s *Service) Create(ctx context.Context, col *collection.Collection, f collection.Folder) (*collection.Folder, error) {
	if f.Name == "" {
		return nil, apperr.Fail(apperr.InvalidInput, i18n.New("o nome da pasta é obrigatório"))
	}
	f.CollectionID = col.ID // a coleção é a da rota; a que vier no corpo é ignorada
	if err := s.repo.CreateFolder(ctx, &f); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("criar pasta"))
	}
	return &f, nil
}

func (s *Service) Get(ctx context.Context, id string) (*collection.Folder, error) {
	f, err := s.repo.GetFolder(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar pasta"))
	}
	return f, nil
}

// Update aplica as chaves presentes em incoming sobre current (sem reler do banco),
// mantendo a semântica de última escrita vence com o registro lido antes do corpo.
func (s *Service) Update(ctx context.Context, current *collection.Folder, incoming collection.Folder, present dto.PresentFields) (*collection.Folder, error) {
	apperr.ApplyPresentFields(current, incoming, present, immutableFields)
	if err := s.repo.UpdateFolder(ctx, current); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("atualizar pasta"))
	}
	return current, nil
}

// Delete remove a pasta e, por cascata, seu conteúdo.
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.repo.DeleteFolder(ctx, id); err != nil {
		return apperr.FromRepository(err, i18n.New("remover pasta"))
	}
	return nil
}

// Move reposiciona a pasta (parentID nil move para a raiz) e a relê. A
// validação de ciclo e coleção fica no repositório.
func (s *Service) Move(ctx context.Context, id string, parentID *string, position int) (*collection.Folder, error) {
	if err := s.repo.MoveFolder(ctx, id, parentID, position); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("mover pasta"))
	}
	f, err := s.repo.GetFolder(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar pasta"))
	}
	return f, nil
}
