package sqlite

import (
	"context"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Stats conta as entidades guardadas.
func (s *Repository) Stats(ctx context.Context) (shared.Stats, error) {
	var out shared.Stats
	// Uma consulta só evita quatro idas ao banco a cada atualização do menu.
	err := s.db.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM collections),
		       (SELECT COUNT(*) FROM folders),
		       (SELECT COUNT(*) FROM requests),
		       (SELECT COUNT(*) FROM history)`).
		Scan(&out.Collections, &out.Folders, &out.Requests, &out.History)
	if err != nil {
		return shared.Stats{}, i18n.Errorf("contar entidades: %w", err)
	}
	return out, nil
}
