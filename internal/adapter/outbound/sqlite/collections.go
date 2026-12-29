package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// ts é o formato em que as datas vão para as colunas de texto do banco.
const ts = time.RFC3339Nano

// parseTime lê uma data gravada no formato ts. A que não se lê — a coluna
// vazia, um banco mexido à mão — vira o Timestamp zero, e não um erro.
func parseTime(v string) shared.Timestamp {
	t, err := time.Parse(ts, v)
	if err != nil {
		return shared.Timestamp{}
	}
	return shared.NewTimestamp(t)
}

// CreateCollection insere uma coleção, preenchendo id e timestamps. A origem
// é gravada como veio: quem cria pelo MCP marca a sua.
func (s *Repository) CreateCollection(ctx context.Context, c *collection.Collection) error {
	return insertCollection(ctx, s.db, c, time.Now().UTC())
}

// insertCollection é o INSERT de CreateCollection, sobre o banco ou sobre a
// transação de uma importação.
func insertCollection(ctx context.Context, ex execer, c *collection.Collection, now time.Time) error {
	c.ID = shared.NewID()
	c.CreatedAt, c.UpdatedAt = shared.NewTimestamp(now), shared.NewTimestamp(now)
	if c.Auth.Type == "" {
		c.Auth.Type = collection.AuthNone
	}
	c.Headers, c.Variables = nonNil(c.Headers), nonNil(c.Variables)
	c.Options = c.Options.Sanitized()
	key, path, hash, syncedAt := sourceColumns(c.Source)
	_, err := ex.ExecContext(ctx, `
		INSERT INTO collections (`+collectionCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Name, c.Description, encodeJSON(c.Auth), encodeJSON(c.Headers),
		encodeJSON(c.Variables), encodeJSON(c.Options), encodeJSON(c.Scripts), c.Origin,
		key, path, hash, syncedAt,
		now.Format(ts), now.Format(ts))
	if err != nil {
		return i18n.Errorf("criar coleção: %w", err)
	}
	return nil
}

// sourceColumns são as colunas source_* de um vínculo; nil é a coleção
// comum, com as quatro vazias.
func sourceColumns(v *collection.CollectionSource) (key, path, hash, syncedAt string) {
	if v == nil {
		return "", "", "", ""
	}
	if !v.SyncedAt.IsZero() {
		syncedAt = v.SyncedAt.UTC().Format(ts)
	}
	return v.Key, v.Path, v.Hash, syncedAt
}

// scanCollection lê uma linha de collections, nas colunas de collectionCols,
// e devolve a coleção pronta: o vínculo com o arquivo quando há chave, as
// opções partindo dos padrões e as listas nunca nulas.
func scanCollection(sc interface{ Scan(...any) error }) (*collection.Collection, error) {
	var c collection.Collection
	var auth, headers, vars, options, scripts, created, updated string
	var key, path, hash, syncedAt string
	if err := sc.Scan(&c.ID, &c.Name, &c.Description, &auth, &headers, &vars, &options, &scripts, &c.Origin,
		&key, &path, &hash, &syncedAt, &created, &updated); err != nil {
		return nil, err
	}
	if key != "" {
		c.Source = &collection.CollectionSource{Key: key, Path: path, Hash: hash, SyncedAt: parseTime(syncedAt)}
	}
	decodeJSON(auth, &c.Auth)
	decodeJSON(headers, &c.Headers)
	decodeJSON(vars, &c.Variables)
	// Partir dos padrões faz a coleção de uma versão anterior — ou de antes de
	// um campo existir — chegar completa em vez de zerada.
	c.Options = collection.DefaultRunOptions()
	decodeJSON(options, &c.Options)
	c.Options = c.Options.Sanitized()
	decodeJSON(scripts, &c.Scripts)
	c.CreatedAt, c.UpdatedAt = parseTime(created), parseTime(updated)
	c.Headers, c.Variables = nonNil(c.Headers), nonNil(c.Variables)
	return &c, nil
}

// collectionCols serve ao SELECT e ao INSERT: a ordem é a do scanCollection.
const collectionCols = `id, name, description, auth, headers, variables, options, scripts, origin, source_key, source_path, source_hash, source_synced_at, created_at, updated_at`

// ListCollections devolve todas as coleções em ordem alfabética.
func (s *Repository) ListCollections(ctx context.Context) ([]*collection.Collection, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+collectionCols+` FROM collections ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, i18n.Errorf("listar coleções: %w", err)
	}
	defer rows.Close()

	out := []*collection.Collection{}
	for rows.Next() {
		c, err := scanCollection(rows)
		if err != nil {
			return nil, i18n.Errorf("ler coleção: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCollection busca uma coleção por id.
func (s *Repository) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+collectionCols+` FROM collections WHERE id = ?`, id)
	c, err := scanCollection(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		return nil, i18n.Errorf("buscar coleção: %w", err)
	}
	return c, nil
}

// UpdateCollection grava os campos editáveis da coleção, inclusive origin
// (zerá-lo é como o usuário confia numa coleção criada por agente). Source fica
// de fora: só SyncCollection e UnlinkCollection alteram o vínculo.
//
// Em coleções sincronizadas, name, description e auth são preservados no
// próprio UPDATE para evitar corrida com uma sincronização entre leitura e
// gravação.
func (s *Repository) UpdateCollection(ctx context.Context, c *collection.Collection) error {
	c.UpdatedAt = shared.NewTimestamp(time.Now().UTC())
	// Sanear o próprio campo, e não só o que é gravado, faz a resposta ao
	// cliente contar a mesma história que o banco.
	c.Options = c.Options.Sanitized()
	c.Headers, c.Variables = nonNil(c.Headers), nonNil(c.Variables)
	var key, name, description, auth string
	err := s.db.QueryRowContext(ctx, `
		UPDATE collections SET
			name        = CASE WHEN source_key = '' THEN ? ELSE name END,
			description = CASE WHEN source_key = '' THEN ? ELSE description END,
			auth        = CASE WHEN source_key = '' THEN ? ELSE auth END,
			headers = ?, variables = ?, options = ?, scripts = ?, origin = ?, updated_at = ?
		WHERE id = ?
		RETURNING source_key, name, description, auth`,
		c.Name, c.Description, encodeJSON(c.Auth), encodeJSON(c.Headers),
		encodeJSON(c.Variables), encodeJSON(c.Options), encodeJSON(c.Scripts), c.Origin,
		c.UpdatedAt.Format(ts), c.ID).Scan(&key, &name, &description, &auth)
	if errors.Is(err, sql.ErrNoRows) {
		return shared.ErrNotFound
	}
	if err != nil {
		return i18n.Errorf("atualizar coleção: %w", err)
	}
	if key != "" {
		c.Name, c.Description, c.Auth = name, description, collection.Auth{}
		decodeJSON(auth, &c.Auth)
	}
	return nil
}

// DeleteCollection remove a coleção e, por cascata, suas pastas e requisições.
func (s *Repository) DeleteCollection(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM collections WHERE id = ?`, id)
	if err != nil {
		return i18n.Errorf("remover coleção: %w", err)
	}
	return affectedOrNotFound(res)
}

// affectedOrNotFound devolve shared.ErrNotFound quando o comando não tocou em
// linha nenhuma.
func affectedOrNotFound(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return shared.ErrNotFound
	}
	return nil
}
