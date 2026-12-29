package sqlite

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// folderCols serve ao SELECT e ao INSERT: a ordem é a do scanFolder.
const folderCols = `id, collection_id, parent_id, name, description, headers, auth, scripts, position, created_at, updated_at`

// scanFolder lê uma linha de folders, nas colunas de folderCols, e devolve a
// pasta normalizada; parent_id nulo é a pasta na raiz da coleção.
func scanFolder(sc interface{ Scan(...any) error }) (*collection.Folder, error) {
	var f collection.Folder
	var parent sql.NullString
	var headers, auth, scripts, created, updated string
	if err := sc.Scan(&f.ID, &f.CollectionID, &parent, &f.Name, &f.Description,
		&headers, &auth, &scripts, &f.Position, &created, &updated); err != nil {
		return nil, err
	}
	if parent.Valid {
		p := parent.String
		f.ParentID = &p
	}
	decodeJSON(headers, &f.Headers)
	decodeJSON(auth, &f.Auth)
	decodeJSON(scripts, &f.Scripts)
	// Uma pasta gravada antes de a autenticação existir chega com o padrão da
	// coluna, inherit; um JSON ilegível chegaria sem tipo, e Normalize devolve
	// a ela o mesmo comportamento.
	f.Normalize()
	f.CreatedAt, f.UpdatedAt = parseTime(created), parseTime(updated)
	return &f, nil
}

// CreateFolder insere uma pasta. ParentID nulo cria na raiz da coleção.
func (s *Repository) CreateFolder(ctx context.Context, f *collection.Folder) error {
	if err := s.assertParentValid(ctx, f.CollectionID, f.ParentID); err != nil {
		return err
	}
	if f.Position == 0 {
		f.Position = s.nextPosition(ctx, f.CollectionID, f.ParentID)
	}
	return insertFolder(ctx, s.db, f, time.Now().UTC())
}

// insertFolder é o INSERT de CreateFolder, sem as conferências que pedem
// leitura: pai e posição já vêm decididos por quem chama.
func insertFolder(ctx context.Context, ex execer, f *collection.Folder, now time.Time) error {
	f.ID = shared.NewID()
	f.CreatedAt, f.UpdatedAt = shared.NewTimestamp(now), shared.NewTimestamp(now)
	f.Normalize()
	_, err := ex.ExecContext(ctx, `
		INSERT INTO folders (`+folderCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.CollectionID, nullable(f.ParentID), f.Name, f.Description,
		encodeJSON(f.Headers), encodeJSON(f.Auth), encodeJSON(f.Scripts),
		f.Position, now.Format(ts), now.Format(ts))
	if err != nil {
		return i18n.Errorf("criar pasta: %w", err)
	}
	return nil
}

// GetFolder busca uma pasta por id.
func (s *Repository) GetFolder(ctx context.Context, id string) (*collection.Folder, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+folderCols+` FROM folders WHERE id = ?`, id)
	f, err := scanFolder(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		return nil, i18n.Errorf("buscar pasta: %w", err)
	}
	return f, nil
}

// ListFolders devolve todas as pastas de uma coleção, ordenadas por posição.
func (s *Repository) ListFolders(ctx context.Context, collectionID string) ([]*collection.Folder, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+folderCols+` FROM folders WHERE collection_id = ? ORDER BY position, name COLLATE NOCASE`, collectionID)
	if err != nil {
		return nil, i18n.Errorf("listar pastas: %w", err)
	}
	defer rows.Close()

	out := []*collection.Folder{}
	for rows.Next() {
		f, err := scanFolder(rows)
		if err != nil {
			return nil, i18n.Errorf("ler pasta: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// UpdateFolder grava os campos editáveis da pasta: nome, descrição, headers,
// autenticação e scripts. Coleção, pai e posição mudam só por MoveFolder, que
// confere ciclo e coleção antes.
func (s *Repository) UpdateFolder(ctx context.Context, f *collection.Folder) error {
	f.UpdatedAt = shared.NewTimestamp(time.Now().UTC())
	f.Normalize()
	res, err := s.db.ExecContext(ctx, `
		UPDATE folders SET name = ?, description = ?, headers = ?, auth = ?, scripts = ?, updated_at = ?
		WHERE id = ?`,
		f.Name, f.Description, encodeJSON(f.Headers), encodeJSON(f.Auth), encodeJSON(f.Scripts),
		f.UpdatedAt.Format(ts), f.ID)
	if err != nil {
		return i18n.Errorf("atualizar pasta: %w", err)
	}
	return affectedOrNotFound(res)
}

// MoveFolder reposiciona uma pasta sob outro pai (ou na raiz, com parentID nulo),
// reordenando os irmãos do nível de destino em transação.
func (s *Repository) MoveFolder(ctx context.Context, id string, parentID *string, position int) error {
	f, err := s.GetFolder(ctx, id)
	if err != nil {
		return err
	}
	if parentID != nil {
		if *parentID == id {
			return shared.ErrCycle
		}
		descendants, err := s.descendantFolderIDs(ctx, id)
		if err != nil {
			return err
		}
		if _, ok := descendants[*parentID]; ok {
			return shared.ErrCycle
		}
		if err := s.assertParentValid(ctx, f.CollectionID, parentID); err != nil {
			return err
		}
	}
	if err := s.moveInLevel(ctx, f.CollectionID, id, "folder", parentID, position); err != nil {
		return i18n.Errorf("mover pasta: %w", err)
	}
	return nil
}

type levelSibling struct {
	id       string
	kind     string // "folder" | "request"
	name     string
	position int
}

// moveInLevel insere o item em targetParentID na posição solicitada (1-based)
// e renumera sequencialmente os irmãos do nível em uma única transação.
// Quando não há outros irmãos no destino, mantém o position literal informado.
func (s *Repository) moveInLevel(ctx context.Context, collectionID, itemID, itemKind string, targetParentID *string, position int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	parentVal := nullable(targetParentID)
	siblings, err := listSiblingsTx(ctx, tx, collectionID, parentVal, itemID, itemKind)
	if err != nil {
		return err
	}

	now := time.Now().UTC().Format(ts)
	if len(siblings) == 0 {
		res, err := updateMovedItemTx(ctx, tx, itemID, itemKind, parentVal, position, now)
		if err != nil {
			return err
		}
		if err := affectedOrNotFound(res); err != nil {
			return err
		}
		return tx.Commit()
	}

	// Mantém a mesma ordem de exibição de collection.BuildTree ao resolver empates.
	slices.SortStableFunc(siblings, func(a, b levelSibling) int {
		if a.position != b.position {
			return cmp.Compare(a.position, b.position)
		}
		if a.kind != b.kind {
			if a.kind == "folder" {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.name, b.name)
	})

	slot := min(max(position-1, 0), len(siblings))

	ordered := make([]levelSibling, 0, len(siblings)+1)
	ordered = append(ordered, siblings[:slot]...)
	ordered = append(ordered, levelSibling{id: itemID, kind: itemKind, position: -1})
	ordered = append(ordered, siblings[slot:]...)

	for i, item := range ordered {
		newPos := i + 1
		if item.id == itemID && item.kind == itemKind {
			res, err := updateMovedItemTx(ctx, tx, itemID, itemKind, parentVal, newPos, now)
			if err != nil {
				return err
			}
			if err := affectedOrNotFound(res); err != nil {
				return err
			}
			continue
		}
		if item.position == newPos {
			continue
		}
		if item.kind == "folder" {
			if _, err := tx.ExecContext(ctx, `UPDATE folders SET position = ? WHERE id = ?`, newPos, item.id); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE requests SET position = ? WHERE id = ?`, newPos, item.id); err != nil {
				return err
			}
		}
	}

	return tx.Commit()
}

func listSiblingsTx(ctx context.Context, tx *sql.Tx, collectionID string, parentVal any, excludeID, excludeKind string) ([]levelSibling, error) {
	var out []levelSibling

	folderRows, err := tx.QueryContext(ctx, `SELECT id, name, position FROM folders WHERE collection_id = ? AND parent_id IS ?`, collectionID, parentVal)
	if err != nil {
		return nil, err
	}
	for folderRows.Next() {
		var it levelSibling
		if err := folderRows.Scan(&it.id, &it.name, &it.position); err != nil {
			_ = folderRows.Close()
			return nil, err
		}
		if excludeKind == "folder" && it.id == excludeID {
			continue
		}
		it.kind = "folder"
		out = append(out, it)
	}
	if err := folderRows.Err(); err != nil {
		_ = folderRows.Close()
		return nil, err
	}
	_ = folderRows.Close()

	reqRows, err := tx.QueryContext(ctx, `SELECT id, name, position FROM requests WHERE collection_id = ? AND folder_id IS ?`, collectionID, parentVal)
	if err != nil {
		return nil, err
	}
	for reqRows.Next() {
		var it levelSibling
		if err := reqRows.Scan(&it.id, &it.name, &it.position); err != nil {
			_ = reqRows.Close()
			return nil, err
		}
		if excludeKind == "request" && it.id == excludeID {
			continue
		}
		it.kind = "request"
		out = append(out, it)
	}
	if err := reqRows.Err(); err != nil {
		_ = reqRows.Close()
		return nil, err
	}
	_ = reqRows.Close()

	return out, nil
}

func updateMovedItemTx(ctx context.Context, tx *sql.Tx, id, kind string, parentVal any, position int, now string) (sql.Result, error) {
	if kind == "folder" {
		return tx.ExecContext(ctx, `UPDATE folders SET parent_id = ?, position = ?, updated_at = ? WHERE id = ?`,
			parentVal, position, now, id)
	}
	return tx.ExecContext(ctx, `UPDATE requests SET folder_id = ?, position = ?, updated_at = ? WHERE id = ?`,
		parentVal, position, now, id)
}

// DeleteFolder remove a pasta e todo o seu conteúdo por cascata.
func (s *Repository) DeleteFolder(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM folders WHERE id = ?`, id)
	if err != nil {
		return i18n.Errorf("remover pasta: %w", err)
	}
	return affectedOrNotFound(res)
}

// descendantFolderIDs devolve o conjunto de ids abaixo de root, sem incluí-lo.
func (s *Repository) descendantFolderIDs(ctx context.Context, root string) (map[string]struct{}, error) {
	rows, err := s.db.QueryContext(ctx, `
		WITH RECURSIVE sub(id) AS (
			SELECT id FROM folders WHERE parent_id = ?
			UNION ALL
			SELECT f.id FROM folders f JOIN sub ON f.parent_id = sub.id
		)
		SELECT id FROM sub`, root)
	if err != nil {
		return nil, i18n.Errorf("percorrer subárvore: %w", err)
	}
	defer rows.Close()

	out := map[string]struct{}{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = struct{}{}
	}
	return out, rows.Err()
}

// assertParentValid garante que a pasta-pai existe e pertence à mesma coleção.
func (s *Repository) assertParentValid(ctx context.Context, collectionID string, parentID *string) error {
	if parentID == nil {
		return nil
	}
	parent, err := s.GetFolder(ctx, *parentID)
	if err != nil {
		return err
	}
	if parent.CollectionID != collectionID {
		return i18n.Errorf("pasta-pai pertence a outra coleção")
	}
	return nil
}

// nextPosition devolve a próxima posição livre dentro de um nível da árvore.
func (s *Repository) nextPosition(ctx context.Context, collectionID string, parentID *string) int {
	var max sql.NullInt64
	q := `SELECT MAX(position) FROM (
			SELECT position FROM folders WHERE collection_id = ? AND parent_id IS ?
			UNION ALL
			SELECT position FROM requests WHERE collection_id = ? AND folder_id IS ?)`
	p := nullable(parentID)
	if err := s.db.QueryRowContext(ctx, q, collectionID, p, collectionID, p).Scan(&max); err != nil {
		return 1
	}
	return int(max.Int64) + 1
}

// nullable devolve o texto apontado, ou nil — o NULL do banco — quando não há
// ponteiro: é como um id opcional (a pasta-pai, a requisição de uma execução)
// vai para a coluna.
func nullable(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}
