package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// flowCols serve ao SELECT e ao INSERT: a ordem é a do scanFlow.
const flowCols = `id, collection_id, name, description, steps, position, created_at, updated_at`

// scanFlow lê uma linha de flows, nas colunas de flowCols. A lista de passos
// nunca volta nula.
func scanFlow(sc interface{ Scan(...any) error }) (*flow.Flow, error) {
	var f flow.Flow
	var steps, created, updated string
	if err := sc.Scan(&f.ID, &f.CollectionID, &f.Name, &f.Description, &steps,
		&f.Position, &created, &updated); err != nil {
		return nil, err
	}
	decodeJSON(steps, &f.Steps)
	if f.Steps == nil {
		f.Steps = []flow.FlowStep{}
	}
	f.CreatedAt, f.UpdatedAt = parseTime(created), parseTime(updated)
	return &f, nil
}

// assignStepIDs dá id a quem chegou sem um. O id é do passo e não da
// requisição, então quem monta o fluxo de fora — a API, um arquivo importado —
// não precisa inventá-lo; e quem já tem o seu o mantém, para o relato de uma
// execução antiga continuar apontando para o mesmo passo.
func assignStepIDs(steps []flow.FlowStep) []flow.FlowStep {
	for i := range steps {
		if steps[i].ID == "" {
			steps[i].ID = shared.NewID()
		}
	}
	return steps
}

// CreateFlow insere um fluxo numa coleção.
func (s *Repository) CreateFlow(ctx context.Context, f *flow.Flow) error {
	if _, err := s.GetCollection(ctx, f.CollectionID); err != nil {
		return err
	}
	if f.Position == 0 {
		f.Position = s.nextFlowPosition(ctx, f.CollectionID)
	}
	return insertFlow(ctx, s.db, f, time.Now().UTC())
}

// insertFlow é o INSERT de CreateFlow, sem conferir a coleção; a posição já
// vem decidida por quem chama.
func insertFlow(ctx context.Context, ex execer, f *flow.Flow, now time.Time) error {
	f.ID = shared.NewID()
	f.CreatedAt, f.UpdatedAt = shared.NewTimestamp(now), shared.NewTimestamp(now)
	nameFlow(ctx, f)
	*f = f.Sanitized()
	f.Steps = assignStepIDs(f.Steps)
	_, err := ex.ExecContext(ctx,
		`INSERT INTO flows (`+flowCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.CollectionID, f.Name, f.Description, encodeJSON(f.Steps), f.Position,
		now.Format(ts), now.Format(ts))
	if err != nil {
		return i18n.Errorf("criar fluxo: %w", err)
	}
	return nil
}

// ListFlows devolve os fluxos de uma coleção, na ordem em que são exibidos.
func (s *Repository) ListFlows(ctx context.Context, collectionID string) ([]*flow.Flow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+flowCols+` FROM flows WHERE collection_id = ? ORDER BY position, name COLLATE NOCASE`,
		collectionID)
	if err != nil {
		return nil, i18n.Errorf("listar fluxos: %w", err)
	}
	defer rows.Close()

	out := []*flow.Flow{}
	for rows.Next() {
		f, err := scanFlow(rows)
		if err != nil {
			return nil, i18n.Errorf("ler fluxo: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetFlow busca um fluxo por id.
func (s *Repository) GetFlow(ctx context.Context, id string) (*flow.Flow, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+flowCols+` FROM flows WHERE id = ?`, id)
	f, err := scanFlow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		return nil, i18n.Errorf("buscar fluxo: %w", err)
	}
	return f, nil
}

// UpdateFlow grava os campos editáveis do fluxo.
func (s *Repository) UpdateFlow(ctx context.Context, f *flow.Flow) error {
	f.UpdatedAt = shared.NewTimestamp(time.Now().UTC())
	nameFlow(ctx, f)
	*f = f.Sanitized()
	f.Steps = assignStepIDs(f.Steps)
	res, err := s.db.ExecContext(ctx, `
		UPDATE flows SET name = ?, description = ?, steps = ?, position = ?, updated_at = ?
		WHERE id = ?`,
		f.Name, f.Description, encodeJSON(f.Steps), f.Position, f.UpdatedAt.Format(ts), f.ID)
	if err != nil {
		return i18n.Errorf("atualizar fluxo: %w", err)
	}
	return affectedOrNotFound(res)
}

// DeleteFlow remove um fluxo.
func (s *Repository) DeleteFlow(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM flows WHERE id = ?`, id)
	if err != nil {
		return i18n.Errorf("remover fluxo: %w", err)
	}
	return affectedOrNotFound(res)
}

// nextFlowPosition devolve a posição seguinte à do último fluxo da
// coleção; 1 quando ela não tem nenhum (ou a consulta falha).
func (s *Repository) nextFlowPosition(ctx context.Context, collectionID string) int {
	var maxPos sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT MAX(position) FROM flows WHERE collection_id = ?`, collectionID).Scan(&maxPos)
	if err != nil || !maxPos.Valid {
		return 1
	}
	return int(maxPos.Int64) + 1
}

// nameFlow dá ao fluxo sem nome o nome padrão no idioma de quem o grava
// (o do contexto): ele aparece na lista de fluxos. Sanitized dá o mesmo nome
// em português a quem chega sem contexto.
func nameFlow(ctx context.Context, f *flow.Flow) {
	if strings.TrimSpace(f.Name) == "" {
		f.Name = i18n.Tc(ctx, "Fluxo")
	}
}
