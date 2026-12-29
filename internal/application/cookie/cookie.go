// Package cookie gerencia os cookies do jar de uma coleção.
// O jar é isolado por coleção; quem grava cookies é internal/application/run.
package cookie

import (
	"context"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type cookieRepo interface {
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	ListJarCookies(ctx context.Context, collectionID string) ([]execution.JarCookie, error)
	ClearJarCookies(ctx context.Context, collectionID string) error
	SaveJarCookies(ctx context.Context, collectionID string, save, remove []execution.JarCookie) error
}

// Service gerencia os cookies do jar de cada coleção.
type Service struct {
	repo cookieRepo
}

// NewService cria o serviço sobre repo.
func NewService(repo cookieRepo) *Service {
	return &Service{repo: repo}
}

// List devolve os cookies não vencidos da coleção, que precisa existir.
func (s *Service) List(ctx context.Context, collectionID string) ([]execution.JarCookie, error) {
	if _, err := s.repo.GetCollection(ctx, collectionID); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	cookies, err := s.repo.ListJarCookies(ctx, collectionID)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("listar cookies"))
	}
	return cookies, nil
}

// Clear esvazia o jar da coleção sem validar se ela existe.
func (s *Service) Clear(ctx context.Context, collectionID string) error {
	if err := s.repo.ClearJarCookies(ctx, collectionID); err != nil {
		return apperr.FromRepository(err, i18n.New("limpar cookies"))
	}
	return nil
}

// Remove apaga um cookie identificado por domínio, caminho e nome (domínio e
// nome são obrigatórios). Não falha se a coleção ou o cookie não existirem.
func (s *Service) Remove(ctx context.Context, collectionID string, target execution.JarCookie) error {
	if target.Name == "" || target.Domain == "" {
		return apperr.Fail(apperr.InvalidInput, i18n.New("informe o domínio e o nome do cookie"))
	}
	if err := s.repo.SaveJarCookies(ctx, collectionID, nil, []execution.JarCookie{target}); err != nil {
		return apperr.FromRepository(err, i18n.New("remover cookie"))
	}
	return nil
}
