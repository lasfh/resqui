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

// requestCols serve ao SELECT e ao INSERT: a ordem é a do scanRequest e a dos
// argumentos de CreateRequest. São 21 colunas — conferir a contagem de ? do
// INSERT ao mexer aqui, porque o erro só aparece ao criar a primeira.
const requestCols = `id, collection_id, folder_id, name, description, method, url, headers, query, path_variables, cookies, body, auth, options, scripts, saved_examples, source_key, contract, position, created_at, updated_at`

// scanRequest lê uma linha de requests, nas colunas de requestCols, e devolve
// a requisição normalizada; folder_id nulo é a requisição na raiz da coleção.
func scanRequest(sc interface{ Scan(...any) error }) (*collection.Request, error) {
	var r collection.Request
	var folder sql.NullString
	var headers, query, pathVars, cookies, body, auth, options, scripts, examples, contract, created, updated string
	if err := sc.Scan(&r.ID, &r.CollectionID, &folder, &r.Name, &r.Description, &r.Method, &r.URL,
		&headers, &query, &pathVars, &cookies, &body, &auth, &options, &scripts, &examples,
		&r.SourceKey, &contract, &r.Position, &created, &updated); err != nil {
		return nil, err
	}
	if folder.Valid {
		f := folder.String
		r.FolderID = &f
	}
	decodeJSON(headers, &r.Headers)
	decodeJSON(query, &r.Query)
	decodeJSON(pathVars, &r.PathVariables)
	decodeJSON(cookies, &r.Cookies)
	decodeJSON(body, &r.Body)
	decodeJSON(auth, &r.Auth)
	decodeJSON(options, &r.Options)
	decodeJSON(scripts, &r.Scripts)
	decodeJSON(examples, &r.Examples)
	if contract != "" {
		var rc collection.ResponseContract
		decodeJSON(contract, &rc)
		if rc.HasData() {
			r.Contract = &rc
		}
	}
	// Normalizar também na leitura cobre o registro gravado por uma versão
	// anterior, ou por fora do repositório: quem lê nunca recebe lista nula.
	r.Normalize()
	r.CreatedAt, r.UpdatedAt = parseTime(created), parseTime(updated)
	return &r, nil
}

// prepareForSave põe a requisição na forma que vai para o banco. Muda a
// própria struct, e não só o que é gravado, para a resposta a quem chamou
// contar a mesma história que o banco.
func prepareForSave(r *collection.Request) {
	r.Normalize()
	// Um exemplo precisa de id para ser apontado depois — editado, apagado,
	// promovido a mock —, e o que chega de uma importação ou da interface pode
	// não ter. Id repetido dentro da mesma requisição (um exemplo duplicado na
	// interface, um arquivo editado à mão) também ganha um novo: apontar para
	// ele acertaria dois de uma vez. Normalize devolve uma lista nova, então
	// escrever nela não mexe na de quem chamou.
	seen := make(map[string]bool, len(r.Examples))
	for i := range r.Examples {
		if r.Examples[i].ID == "" || seen[r.Examples[i].ID] {
			r.Examples[i].ID = shared.NewID()
		}
		seen[r.Examples[i].ID] = true
	}
}

// CreateRequest insere uma requisição. FolderID nulo a coloca na raiz da coleção.
func (s *Repository) CreateRequest(ctx context.Context, r *collection.Request) error {
	if err := s.assertParentValid(ctx, r.CollectionID, r.FolderID); err != nil {
		return err
	}
	if r.Position == 0 {
		r.Position = s.nextPosition(ctx, r.CollectionID, r.FolderID)
	}
	return insertRequest(ctx, s.db, r, time.Now().UTC())
}

// insertRequest é o INSERT de CreateRequest, sem as conferências que pedem
// leitura: pasta e posição já vêm decididas por quem chama.
func insertRequest(ctx context.Context, ex execer, r *collection.Request, now time.Time) error {
	r.ID = shared.NewID()
	return insertRequestWithID(ctx, ex, r, now)
}

// insertRequestWithID é o insertRequest que grava com o id que r já
// traz. Serve só à sincronização, para a operação que volta ao documento
// retomar o id que tinha; quem chama garante que nenhuma requisição o usa.
func insertRequestWithID(ctx context.Context, ex execer, r *collection.Request, now time.Time) error {
	r.CreatedAt, r.UpdatedAt = shared.NewTimestamp(now), shared.NewTimestamp(now)
	if r.Method == "" {
		r.Method = "GET"
	}
	prepareForSave(r)
	contractJSON := ""
	if r.Contract.HasData() {
		contractJSON = encodeJSON(r.Contract)
	}
	_, err := ex.ExecContext(ctx, `
		INSERT INTO requests (`+requestCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.CollectionID, nullable(r.FolderID), r.Name, r.Description, r.Method, r.URL,
		encodeJSON(r.Headers), encodeJSON(r.Query), encodeJSON(r.PathVariables), encodeJSON(r.Cookies),
		encodeJSON(r.Body), encodeJSON(r.Auth), encodeJSON(r.Options),
		encodeJSON(r.Scripts), encodeJSON(r.Examples), r.SourceKey, contractJSON,
		r.Position, now.Format(ts), now.Format(ts))
	if err != nil {
		return i18n.Errorf("criar requisição: %w", err)
	}
	return nil
}

// GetRequest busca uma requisição por id.
func (s *Repository) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+requestCols+` FROM requests WHERE id = ?`, id)
	r, err := scanRequest(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		return nil, i18n.Errorf("buscar requisição: %w", err)
	}
	return r, nil
}

// ListRequests devolve todas as requisições de uma coleção.
func (s *Repository) ListRequests(ctx context.Context, collectionID string) ([]*collection.Request, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+requestCols+` FROM requests WHERE collection_id = ? ORDER BY position, name COLLATE NOCASE`, collectionID)
	if err != nil {
		return nil, i18n.Errorf("listar requisições: %w", err)
	}
	defer rows.Close()

	out := []*collection.Request{}
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, i18n.Errorf("ler requisição: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpdateRequest grava todos os campos editáveis da requisição. A chave da
// operação (SourceKey) fica como está: só a sincronização a escreve.
func (s *Repository) UpdateRequest(ctx context.Context, r *collection.Request) error {
	r.UpdatedAt = shared.NewTimestamp(time.Now().UTC())
	prepareForSave(r)
	res, err := s.db.ExecContext(ctx, `
		UPDATE requests SET name = ?, description = ?, method = ?, url = ?, headers = ?, query = ?,
			path_variables = ?, cookies = ?, body = ?, auth = ?, options = ?, scripts = ?,
			saved_examples = ?, updated_at = ?
		WHERE id = ?`,
		r.Name, r.Description, r.Method, r.URL, encodeJSON(r.Headers), encodeJSON(r.Query),
		encodeJSON(r.PathVariables), encodeJSON(r.Cookies), encodeJSON(r.Body), encodeJSON(r.Auth),
		encodeJSON(r.Options), encodeJSON(r.Scripts), encodeJSON(r.Examples),
		r.UpdatedAt.Format(ts), r.ID)
	if err != nil {
		return i18n.Errorf("atualizar requisição: %w", err)
	}
	return affectedOrNotFound(res)
}

// MoveRequest reposiciona uma requisição em outra pasta (ou na raiz),
// reordenando os irmãos do nível de destino em transação.
func (s *Repository) MoveRequest(ctx context.Context, id string, folderID *string, position int) error {
	r, err := s.GetRequest(ctx, id)
	if err != nil {
		return err
	}
	if err := s.assertParentValid(ctx, r.CollectionID, folderID); err != nil {
		return err
	}
	if err := s.moveInLevel(ctx, r.CollectionID, id, "request", folderID, position); err != nil {
		return i18n.Errorf("mover requisição: %w", err)
	}
	return nil
}

// DeleteRequest remove uma requisição.
func (s *Repository) DeleteRequest(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM requests WHERE id = ?`, id)
	if err != nil {
		return i18n.Errorf("remover requisição: %w", err)
	}
	return affectedOrNotFound(res)
}

// FolderChain devolve as pastas do caminho da raiz até folderID, nessa ordem.
// Serve para acumular headers herdados na execução.
func (s *Repository) FolderChain(ctx context.Context, folderID *string) ([]*collection.Folder, error) {
	chain := []*collection.Folder{}
	cur := folderID
	// O limite protege contra ciclos que tenham entrado no banco por outra via.
	for i := 0; cur != nil && i < 64; i++ {
		f, err := s.GetFolder(ctx, *cur)
		if err != nil {
			return nil, err
		}
		chain = append([]*collection.Folder{f}, chain...)
		cur = f.ParentID
	}
	return chain, nil
}
