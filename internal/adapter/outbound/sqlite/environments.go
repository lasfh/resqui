package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// envCols serve ao SELECT e ao INSERT: a ordem é a do scanEnv.
const envCols = `id, collection_id, name, variables, created_at, updated_at`

// scanEnv lê uma linha de environments, nas colunas de envCols. A lista de
// variáveis nunca volta nula.
func scanEnv(sc interface{ Scan(...any) error }) (*environment.Environment, error) {
	var e environment.Environment
	var vars, created, updated string
	if err := sc.Scan(&e.ID, &e.CollectionID, &e.Name, &vars, &created, &updated); err != nil {
		return nil, err
	}
	decodeJSON(vars, &e.Variables)
	if e.Variables == nil {
		e.Variables = []shared.KeyValue{}
	}
	e.CreatedAt, e.UpdatedAt = parseTime(created), parseTime(updated)
	return &e, nil
}

// CreateEnvironment insere um ambiente dentro de uma coleção.
func (s *Repository) CreateEnvironment(ctx context.Context, e *environment.Environment) error {
	if _, err := s.GetCollection(ctx, e.CollectionID); err != nil {
		return err
	}
	return insertEnvironment(ctx, s.db, e, time.Now().UTC())
}

// insertEnvironment é o INSERT de CreateEnvironment, sem conferir a coleção.
func insertEnvironment(ctx context.Context, ex execer, e *environment.Environment, now time.Time) error {
	e.ID = shared.NewID()
	e.CreatedAt, e.UpdatedAt = shared.NewTimestamp(now), shared.NewTimestamp(now)
	e.Variables = nonNil(e.Variables)
	_, err := ex.ExecContext(ctx,
		`INSERT INTO environments (`+envCols+`) VALUES (?, ?, ?, ?, ?, ?)`,
		e.ID, e.CollectionID, e.Name, encodeJSON(e.Variables), now.Format(ts), now.Format(ts))
	if err != nil {
		return i18n.Errorf("criar ambiente: %w", err)
	}
	return nil
}

// ListEnvironments devolve os ambientes de uma coleção.
func (s *Repository) ListEnvironments(ctx context.Context, collectionID string) ([]*environment.Environment, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+envCols+` FROM environments WHERE collection_id = ? ORDER BY name COLLATE NOCASE`,
		collectionID)
	if err != nil {
		return nil, i18n.Errorf("listar ambientes: %w", err)
	}
	defer rows.Close()

	out := []*environment.Environment{}
	for rows.Next() {
		e, err := scanEnv(rows)
		if err != nil {
			return nil, i18n.Errorf("ler ambiente: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// GetEnvironment busca um ambiente por id.
func (s *Repository) GetEnvironment(ctx context.Context, id string) (*environment.Environment, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+envCols+` FROM environments WHERE id = ?`, id)
	e, err := scanEnv(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		return nil, i18n.Errorf("buscar ambiente: %w", err)
	}
	return e, nil
}

// UpdateEnvironment grava nome e variáveis.
func (s *Repository) UpdateEnvironment(ctx context.Context, e *environment.Environment) error {
	e.UpdatedAt = shared.NewTimestamp(time.Now().UTC())
	res, err := s.db.ExecContext(ctx,
		`UPDATE environments SET name = ?, variables = ?, updated_at = ? WHERE id = ?`,
		e.Name, encodeJSON(e.Variables), e.UpdatedAt.Format(ts), e.ID)
	if err != nil {
		return i18n.Errorf("atualizar ambiente: %w", err)
	}
	return affectedOrNotFound(res)
}

// DeleteEnvironment remove um ambiente.
func (s *Repository) DeleteEnvironment(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM environments WHERE id = ?`, id)
	if err != nil {
		return i18n.Errorf("remover ambiente: %w", err)
	}
	return affectedOrNotFound(res)
}
