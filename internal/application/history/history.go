// Package history implementa leitura e limpeza do histórico de execuções.
package history

import (
	"context"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type historyRepo interface {
	ListHistory(ctx context.Context, limit int) ([]*execution.HistoryEntry, error)
	ClearHistory(ctx context.Context) error
}

// Service implementa as regras do histórico.
type Service struct {
	repo historyRepo
}

// NewService cria o serviço de histórico sobre repo.
func NewService(repo historyRepo) *Service {
	return &Service{repo: repo}
}

// List devolve até limit execuções mais recentes; padrão e teto ficam no repositório.
func (s *Service) List(ctx context.Context, limit int) ([]*execution.HistoryEntry, error) {
	entries, err := s.repo.ListHistory(ctx, limit)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("listar histórico"))
	}
	return entries, nil
}

func (s *Service) Clear(ctx context.Context) error {
	if err := s.repo.ClearHistory(ctx); err != nil {
		return apperr.FromRepository(err, i18n.New("limpar histórico"))
	}
	return nil
}
