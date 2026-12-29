// Package workspace contém as regras da bancada (abas abertas na interface):
// ler a bancada salva (Get) e substituí-la por inteiro (Save).
package workspace

import (
	"context"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domws "github.com/lasfh/resqui/internal/domain/workspace"
)

type workspaceRepo interface {
	GetWorkspace(ctx context.Context) (domws.Workspace, error)
	SaveWorkspace(ctx context.Context, w domws.Workspace) error
}

// Service tem as regras da bancada.
type Service struct {
	repo workspaceRepo
}

// NewService devolve o serviço sobre o repositório.
func NewService(repo workspaceRepo) *Service {
	return &Service{repo: repo}
}

// Get devolve a bancada salva (vazia se ainda não houver linha no banco).
func (s *Service) Get(ctx context.Context) (domws.Workspace, error) {
	ws, err := s.repo.GetWorkspace(ctx)
	if err != nil {
		return domws.Workspace{}, apperr.FromRepository(err, i18n.New("buscar bancada"))
	}
	return ws, nil
}

// Save substitui a bancada inteira (sem mesclar) e devolve o estado relido.
func (s *Service) Save(ctx context.Context, ws domws.Workspace) (domws.Workspace, error) {
	if ws.Tabs == nil {
		ws.Tabs = []domws.OpenTab{}
	}
	if err := s.repo.SaveWorkspace(ctx, ws); err != nil {
		return domws.Workspace{}, apperr.FromRepository(err, i18n.New("salvar bancada"))
	}
	// Relê para devolver o mesmo estado normalizado que o GET seguinte.
	saved, err := s.repo.GetWorkspace(ctx)
	if err != nil {
		return domws.Workspace{}, apperr.FromRepository(err, i18n.New("buscar bancada"))
	}
	return saved, nil
}
