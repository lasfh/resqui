package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

// Coleção sincronizada com um arquivo. A atualização casa requisições por
// SourceKey e pastas por caminho de nomes para preservar IDs referenciados por
// abas, histórico e fluxos, tudo em uma única transação. Requisições removidas
// têm seus IDs guardados em source_removed_requests para restaurá-los caso a
// operação volte (ex.: troca de branch).

// SyncCollection cria ou atualiza a coleção sincronizada com o arquivo de
// in.Key. Devolve ErrSourceConflict quando Key e PreviousKey são de coleções
// diferentes, e ErrSourceNotLinked quando in.OnlyExisting não acha coleção
// nenhuma. Um erro no meio desfaz tudo.
func (s *Repository) SyncCollection(ctx context.Context, in *transfer.SyncInput) (transfer.SyncResult, error) {
	if in == nil || in.Key == "" {
		return transfer.SyncResult{}, i18n.New("sincronizar coleção: sem chave")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return transfer.SyncResult{}, i18n.Errorf("sincronizar coleção: %w", err)
	}
	// Depois do Commit, o Rollback não faz nada; antes dele, desfaz tudo.
	defer func() { _ = tx.Rollback() }()

	current, err := collectionByKey(ctx, tx, in.Key)
	if err != nil {
		return transfer.SyncResult{}, err
	}
	if in.PreviousKey != "" && in.PreviousKey != in.Key {
		prev, err := collectionByKey(ctx, tx, in.PreviousKey)
		if err != nil {
			return transfer.SyncResult{}, err
		}
		switch {
		case prev != nil && current != nil && prev.ID != current.ID:
			return transfer.SyncResult{}, shared.ErrSourceConflict
		case prev != nil:
			current = prev
		}
	}

	now := time.Now().UTC()
	source := &collection.CollectionSource{Key: in.Key, Path: in.Path, Hash: in.Hash, SyncedAt: shared.NewTimestamp(now)}
	var out transfer.SyncResult
	if current == nil && in.OnlyExisting {
		return transfer.SyncResult{}, shared.ErrSourceNotLinked
	}
	if current == nil {
		out, err = createSynced(ctx, tx, in, source, now)
	} else {
		if v := current.Source; v.Hash == in.Hash && v.Key == in.Key && v.Path == in.Path {
			// Nada a gravar: a transação, só de leitura, termina no Rollback.
			folders, requests := countNodes(in.Items)
			return transfer.SyncResult{Collection: current, Unchanged: true, RequestsTotal: requests, FoldersTotal: folders}, nil
		}
		out, err = updateSynced(ctx, tx, current, in, source, now)
	}
	if err != nil {
		return transfer.SyncResult{}, err
	}
	out.Collection, err = collectionByID(ctx, tx, out.Collection.ID)
	if err != nil {
		return transfer.SyncResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return transfer.SyncResult{}, i18n.Errorf("sincronizar coleção: %w", err)
	}
	return out, nil
}

// createSynced grava a coleção nova, como a importação comum grava, com
// o vínculo.
func createSynced(ctx context.Context, tx *sql.Tx, in *transfer.SyncInput, source *collection.CollectionSource, now time.Time) (transfer.SyncResult, error) {
	c := in.Collection
	c.Source = source
	if err := insertCollection(ctx, tx, &c, now); err != nil {
		return transfer.SyncResult{}, err
	}
	for i := range in.Environments {
		e := in.Environments[i]
		e.CollectionID = c.ID
		if err := insertEnvironment(ctx, tx, &e, now); err != nil {
			return transfer.SyncResult{}, err
		}
	}
	if err := importLevel(ctx, tx, c.ID, nil, in.Items, 1, map[string]string{}, now); err != nil {
		return transfer.SyncResult{}, err
	}
	folders, requests := countNodes(in.Items)
	out := transfer.SyncResult{
		Collection: &c, Created: true,
		RequestsAdded: requests, RequestsTotal: requests,
		FoldersAdded: folders, FoldersTotal: folders,
	}
	for _, v := range c.Variables {
		if v.Key != "" && !slices.Contains(out.VariablesAdded, v.Key) {
			out.VariablesAdded = append(out.VariablesAdded, v.Key)
		}
	}
	return out, nil
}

// syncState é o estado de uma atualização: o que estava gravado, indexado
// pelo que casa, e o que já foi aproveitado.
type syncState struct {
	tx           *sql.Tx
	collectionID string
	now          time.Time

	// foldersByPath são as pastas gravadas pelo caminho de nomes da raiz
	// até elas; requestsByKey, as requisições pela chave da operação.
	// Cada lista está na ordem da árvore, e a primeira ainda livre é a que
	// casa — duas gêmeas gravadas ficam com uma casada e a outra apagada.
	foldersByPath map[string][]*collection.Folder
	requestsByKey map[string][]*collection.Request
	usedFolders   map[string]bool
	usedRequests  map[string]bool

	out transfer.SyncResult
}

// updateSynced aplica o documento novo sobre a coleção gravada.
func updateSynced(ctx context.Context, tx *sql.Tx, current *collection.Collection, in *transfer.SyncInput, source *collection.CollectionSource, now time.Time) (transfer.SyncResult, error) {
	folders, err := listFolders(ctx, tx, current.ID)
	if err != nil {
		return transfer.SyncResult{}, err
	}
	requests, err := listRequests(ctx, tx, current.ID)
	if err != nil {
		return transfer.SyncResult{}, err
	}
	sc := &syncState{
		tx: tx, collectionID: current.ID, now: now,
		foldersByPath: folderPaths(folders),
		requestsByKey: map[string][]*collection.Request{},
		usedFolders:   map[string]bool{},
		usedRequests:  map[string]bool{},
	}
	for _, r := range requests {
		if r.SourceKey == "" {
			continue
		}
		if in.Unreadable != nil && in.Unreadable(r.SourceKey) {
			return transfer.SyncResult{}, shared.ErrSourceOperationUnreadable
		}
		sc.requestsByKey[r.SourceKey] = append(sc.requestsByKey[r.SourceKey], r)
	}

	// Primeiro o que fica e o que entra — inclusive levar cada requisição para
	// a pasta nova dela. Só depois o que sai: apagar uma pasta apaga em
	// cascata o que ainda estiver dentro, e uma requisição que só mudou de
	// tag perderia o id se a pasta antiga sumisse antes de ela sair de lá.
	if err := sc.level(ctx, nil, nil, in.Items, 1); err != nil {
		return transfer.SyncResult{}, err
	}

	removed := map[string]bool{}
	for _, r := range requests {
		if sc.usedRequests[r.ID] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM requests WHERE id = ?`, r.ID); err != nil {
			return transfer.SyncResult{}, i18n.Errorf("remover requisição: %w", err)
		}
		if err := sc.rememberRemovedRequest(ctx, r); err != nil {
			return transfer.SyncResult{}, err
		}
		removed[r.ID] = true
		sc.out.RequestsRemoved++
	}
	for _, f := range folders {
		if sc.usedFolders[f.ID] {
			continue
		}
		// A subpasta de uma pasta apagada já foi junto, pela cascata; o
		// DELETE dela não acha nada, e tudo bem.
		if _, err := tx.ExecContext(ctx, `DELETE FROM folders WHERE id = ?`, f.ID); err != nil {
			return transfer.SyncResult{}, i18n.Errorf("remover pasta: %w", err)
		}
		sc.out.FoldersRemoved++
	}

	variables, added := appendVariables(current.Variables, in.Collection.Variables)
	sc.out.VariablesAdded = added
	auth := in.Collection.Auth
	if auth.Type == "" {
		auth.Type = collection.AuthNone
	}
	key, path, hash, syncedAt := sourceColumns(source)
	if _, err := tx.ExecContext(ctx, `
		UPDATE collections SET name = ?, description = ?, auth = ?, variables = ?,
			source_key = ?, source_path = ?, source_hash = ?, source_synced_at = ?, updated_at = ?
		WHERE id = ?`,
		in.Collection.Name, in.Collection.Description, encodeJSON(auth), encodeJSON(variables),
		key, path, hash, syncedAt, now.Format(ts), current.ID); err != nil {
		return transfer.SyncResult{}, i18n.Errorf("atualizar coleção: %w", err)
	}

	if len(removed) > 0 {
		orphans, err := orphanSteps(ctx, tx, current.ID, removed)
		if err != nil {
			return transfer.SyncResult{}, err
		}
		sc.out.OrphanFlowSteps = orphans
	}
	sc.out.FoldersTotal, sc.out.RequestsTotal = countNodes(in.Items)
	sc.out.Collection = current
	return sc.out, nil
}

// level aplica um nível da árvore nova sob a pasta parent (nil é a raiz). A
// posição é o índice do nó entre os irmãos, como na importação.
func (sc *syncState) level(ctx context.Context, parent *string, path []string, nodes []transfer.ImportNode, depth int) error {
	if depth > maxImportDepth {
		return i18n.Errorf("importar itens: pastas aninhadas além de %d níveis", maxImportDepth)
	}
	for i, node := range nodes {
		position := i + 1
		switch {
		case node.Folder != nil && node.Request == nil:
			names := append(slices.Clip(path), node.Folder.Name)
			id, err := sc.folder(ctx, node.Folder, parent, names, position)
			if err != nil {
				return err
			}
			if err := sc.level(ctx, &id, names, node.Children, depth+1); err != nil {
				return err
			}
		case node.Request != nil && node.Folder == nil:
			if err := sc.request(ctx, node.Request, parent, position); err != nil {
				return err
			}
		default:
			return i18n.Errorf("importar itens: o nó %d precisa ser pasta ou requisição, e só uma delas", i+1)
		}
	}
	return nil
}

// folder casa a pasta nova pelo caminho de nomes e a atualiza no lugar, ou a
// insere. Devolve o id que ela tem no banco.
func (sc *syncState) folder(ctx context.Context, next *collection.Folder, parent *string, names []string, position int) (string, error) {
	next.CollectionID, next.ParentID, next.Position = sc.collectionID, parent, position
	next.Normalize()
	saved := firstFree(sc.foldersByPath[joinPath(names)], func(f *collection.Folder) bool { return sc.usedFolders[f.ID] })
	if saved == nil {
		if err := insertFolder(ctx, sc.tx, next, sc.now); err != nil {
			return "", err
		}
		sc.out.FoldersAdded++
		return next.ID, nil
	}
	sc.usedFolders[saved.ID] = true
	next.ID, next.CreatedAt, next.UpdatedAt = saved.ID, saved.CreatedAt, saved.UpdatedAt
	if folderContent(saved) == folderContent(next) && saved.Position == position {
		return saved.ID, nil
	}
	next.UpdatedAt = shared.NewTimestamp(sc.now)
	if _, err := sc.tx.ExecContext(ctx, `
		UPDATE folders SET name = ?, description = ?, headers = ?, auth = ?, scripts = ?,
			parent_id = ?, position = ?, updated_at = ?
		WHERE id = ?`,
		next.Name, next.Description, encodeJSON(next.Headers), encodeJSON(next.Auth), encodeJSON(next.Scripts),
		nullable(parent), position, sc.now.Format(ts), saved.ID); err != nil {
		return "", i18n.Errorf("atualizar pasta: %w", err)
	}
	return saved.ID, nil
}

// request casa a requisição nova pela chave da operação e a atualiza no
// lugar — mesmo id, ainda que tenha mudado de pasta —, ou a insere.
func (sc *syncState) request(ctx context.Context, next *collection.Request, parent *string, position int) error {
	next.CollectionID, next.FolderID, next.Position = sc.collectionID, parent, position
	var saved *collection.Request
	if next.SourceKey != "" {
		saved = firstFree(sc.requestsByKey[next.SourceKey], func(r *collection.Request) bool { return sc.usedRequests[r.ID] })
	}
	if saved == nil {
		id, err := sc.removedRequestID(ctx, next.SourceKey)
		if err != nil {
			return err
		}
		if id == "" {
			err = insertRequest(ctx, sc.tx, next, sc.now)
		} else {
			next.ID = id
			err = insertRequestWithID(ctx, sc.tx, next, sc.now)
		}
		if err != nil {
			return err
		}
		// A que voltou também conta como nova: para o documento, ela entrou.
		sc.out.RequestsAdded++
		return nil
	}
	sc.usedRequests[saved.ID] = true
	next.ID, next.CreatedAt, next.UpdatedAt = saved.ID, saved.CreatedAt, saved.UpdatedAt
	next.Examples = preserveExampleIDs(saved.Examples, next.Examples)
	prepareForSave(next)

	if requestContent(saved) == requestContent(next) {
		if saved.Position == position {
			return nil
		}
		// Só a posição andou (entrou ou saiu uma irmã antes dela): não é
		// mudança da requisição, e a data dela fica.
		if _, err := sc.tx.ExecContext(ctx, `UPDATE requests SET position = ? WHERE id = ?`, position, saved.ID); err != nil {
			return i18n.Errorf("atualizar requisição: %w", err)
		}
		return nil
	}
	next.UpdatedAt = shared.NewTimestamp(sc.now)
	contractJSON := ""
	if next.Contract.HasData() {
		contractJSON = encodeJSON(next.Contract)
	}
	if _, err := sc.tx.ExecContext(ctx, `
		UPDATE requests SET folder_id = ?, name = ?, description = ?, method = ?, url = ?, headers = ?, query = ?,
			path_variables = ?, cookies = ?, body = ?, auth = ?, options = ?, scripts = ?,
			saved_examples = ?, source_key = ?, contract = ?, position = ?, updated_at = ?
		WHERE id = ?`,
		nullable(parent), next.Name, next.Description, next.Method, next.URL, encodeJSON(next.Headers), encodeJSON(next.Query),
		encodeJSON(next.PathVariables), encodeJSON(next.Cookies), encodeJSON(next.Body), encodeJSON(next.Auth),
		encodeJSON(next.Options), encodeJSON(next.Scripts), encodeJSON(next.Examples), next.SourceKey, contractJSON,
		position, sc.now.Format(ts), saved.ID); err != nil {
		return i18n.Errorf("atualizar requisição: %w", err)
	}
	sc.out.RequestsUpdated++
	return nil
}

// removedRequestID devolve o id que a requisição da chave tinha quando a operação
// saiu do documento numa sincronização anterior, e gasta a lembrança; "" sem
// lembrança, ou quando o id já é de outra requisição. Este último caso não
// deveria acontecer (o id só volta por aqui, e a lembrança sai junto), mas
// se acontecer a operação nasce com id novo: inserir com um id em uso
// derrubaria a sincronização inteira por uma lembrança vencida.
func (sc *syncState) removedRequestID(ctx context.Context, key string) (string, error) {
	if key == "" {
		return "", nil
	}
	var id string
	err := sc.tx.QueryRowContext(ctx,
		`SELECT request_id FROM source_removed_requests WHERE collection_id = ? AND source_key = ?`,
		sc.collectionID, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", i18n.Errorf("buscar requisição: %w", err)
	}
	if _, err := sc.tx.ExecContext(ctx,
		`DELETE FROM source_removed_requests WHERE collection_id = ? AND source_key = ?`, sc.collectionID, key); err != nil {
		return "", i18n.Errorf("criar requisição: %w", err)
	}
	var inUse int
	if err := sc.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM requests WHERE id = ?`, id).Scan(&inUse); err != nil {
		return "", i18n.Errorf("buscar requisição: %w", err)
	}
	if inUse > 0 {
		return "", nil
	}
	return id, nil
}

// rememberRemovedRequest guarda o id da requisição apagada pela chave da operação,
// para removedRequestID devolvê-lo quando a operação voltar. A saída mais recente
// da mesma chave substitui a anterior.
func (sc *syncState) rememberRemovedRequest(ctx context.Context, r *collection.Request) error {
	if r.SourceKey == "" {
		return nil
	}
	if _, err := sc.tx.ExecContext(ctx, `
		INSERT INTO source_removed_requests (collection_id, source_key, request_id, removed_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(collection_id, source_key) DO UPDATE SET request_id = excluded.request_id, removed_at = excluded.removed_at`,
		sc.collectionID, r.SourceKey, r.ID, sc.now.Format(ts)); err != nil {
		return i18n.Errorf("remover requisição: %w", err)
	}
	return nil
}

// firstFree devolve o primeiro item da lista que ainda não foi usado.
func firstFree[T any](list []T, used func(T) bool) T {
	for _, item := range list {
		if !used(item) {
			return item
		}
	}
	var zero T
	return zero
}

// preserveExampleIDs dá a cada exemplo novo o id do gravado de mesmo
// nome e status, para o exemplo que a interface aponta pelo id continuar
// valendo depois da sincronização. Cada id gravado é aproveitado uma vez só.
func preserveExampleIDs(saved, next []collection.Example) []collection.Example {
	out := slices.Clone(next)
	used := map[string]bool{}
	for i := range out {
		out[i].ID = ""
		for _, g := range saved {
			if g.ID != "" && !used[g.ID] && g.Name == out[i].Name && g.Status == out[i].Status {
				out[i].ID = g.ID
				used[g.ID] = true
				break
			}
		}
	}
	return out
}

// requestContent é o que o documento diz de uma requisição, para saber
// se ela mudou de fato. Ficam de fora a identidade, a posição e as datas.
func requestContent(r *collection.Request) string {
	return encodeJSON(struct {
		FolderID                                  *string
		Name, Description, Method, URL, SourceKey string
		Headers, Query, PathVariables, Cookies    []shared.KeyValue
		Body                                      collection.Body
		Auth                                      collection.Auth
		Options                                   collection.RequestOptions
		Scripts                                   script.Scripts
		Examples                                  []collection.Example
		Contract                                  *collection.ResponseContract
	}{
		r.FolderID, r.Name, r.Description, r.Method, r.URL, r.SourceKey,
		r.Headers, r.Query, r.PathVariables, r.Cookies, r.Body, r.Auth, r.Options, r.Scripts, r.Examples, r.Contract,
	})
}

// folderContent é o requestContent da pasta.
func folderContent(f *collection.Folder) string {
	return encodeJSON(struct {
		ParentID          *string
		Name, Description string
		Headers           []shared.KeyValue
		Auth              collection.Auth
		Scripts           script.Scripts
	}{f.ParentID, f.Name, f.Description, f.Headers, f.Auth, f.Scripts})
}

// appendVariables devolve as variáveis atuais com as do documento cujas
// chaves faltam, no fim. Valor que a pessoa preencheu nunca é sobrescrito, e
// chave que saiu do documento nunca é apagada: as variáveis são dela.
func appendVariables(current, fromDoc []shared.KeyValue) ([]shared.KeyValue, []string) {
	out := slices.Clone(nonNil(current))
	existing := map[string]bool{}
	for _, v := range out {
		existing[v.Key] = true
	}
	var added []string
	for _, v := range fromDoc {
		if v.Key == "" || existing[v.Key] {
			continue
		}
		existing[v.Key] = true
		out = append(out, v)
		added = append(added, v.Key)
	}
	return out, added
}

// orphanSteps conta, por fluxo, os passos que apontam para uma requisição
// de removed.
func orphanSteps(ctx context.Context, q reader, collectionID string, removed map[string]bool) ([]transfer.OrphanFlowSteps, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+flowCols+` FROM flows WHERE collection_id = ? ORDER BY position, name COLLATE NOCASE`, collectionID)
	if err != nil {
		return nil, i18n.Errorf("listar fluxos: %w", err)
	}
	defer rows.Close()
	var out []transfer.OrphanFlowSteps
	for rows.Next() {
		f, err := scanFlow(rows)
		if err != nil {
			return nil, i18n.Errorf("ler fluxo: %w", err)
		}
		n := 0
		for _, p := range f.Steps {
			if removed[p.RequestID] {
				n++
			}
		}
		if n > 0 {
			out = append(out, transfer.OrphanFlowSteps{FlowID: f.ID, FlowName: f.Name, Steps: n})
		}
	}
	return out, rows.Err()
}

// folderPaths indexa as pastas pelo caminho de nomes da raiz até elas.
// Uma pasta cujo pai sumiu conta como raiz, como na árvore da tela.
func folderPaths(folders []*collection.Folder) map[string][]*collection.Folder {
	byID := make(map[string]*collection.Folder, len(folders))
	for _, f := range folders {
		byID[f.ID] = f
	}
	out := map[string][]*collection.Folder{}
	for _, f := range folders {
		names := []string{f.Name}
		// O limite de passos protege de um ciclo que o banco não deveria ter.
		for id, steps := f.ParentID, 0; id != nil && steps <= len(folders); steps++ {
			p, ok := byID[*id]
			if !ok {
				break
			}
			names = append(names, p.Name)
			id = p.ParentID
		}
		slices.Reverse(names)
		key := joinPath(names)
		out[key] = append(out[key], f)
	}
	return out
}

// joinPath junta os nomes com um separador que nome de tag não tem.
func joinPath(names []string) string { return strings.Join(names, "\x00") }

// countNodes soma pastas e requisições de uma árvore a gravar.
func countNodes(nodes []transfer.ImportNode) (folders, requests int) {
	for _, node := range nodes {
		if node.Folder != nil {
			folders++
			p, r := countNodes(node.Children)
			folders, requests = folders+p, requests+r
		} else if node.Request != nil {
			requests++
		}
	}
	return folders, requests
}

// collectionByKey busca, dentro da transação, a coleção sincronizada com o
// arquivo de key; nil quando não há.
func collectionByKey(ctx context.Context, q reader, key string) (*collection.Collection, error) {
	c, err := scanCollection(q.QueryRowContext(ctx, `SELECT `+collectionCols+` FROM collections WHERE source_key = ?`, key))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, i18n.Errorf("buscar coleção: %w", err)
	}
	return c, nil
}

// collectionByID é o GetCollection de dentro de uma transação.
func collectionByID(ctx context.Context, q reader, id string) (*collection.Collection, error) {
	c, err := scanCollection(q.QueryRowContext(ctx, `SELECT `+collectionCols+` FROM collections WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		return nil, i18n.Errorf("buscar coleção: %w", err)
	}
	return c, nil
}

// listFolders é o ListFolders de dentro de uma transação.
func listFolders(ctx context.Context, q reader, collectionID string) ([]*collection.Folder, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+folderCols+` FROM folders WHERE collection_id = ? ORDER BY position, name COLLATE NOCASE`, collectionID)
	if err != nil {
		return nil, i18n.Errorf("listar pastas: %w", err)
	}
	defer rows.Close()
	var out []*collection.Folder
	for rows.Next() {
		f, err := scanFolder(rows)
		if err != nil {
			return nil, i18n.Errorf("ler pasta: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// listRequests é o ListRequests de dentro de uma transação.
func listRequests(ctx context.Context, q reader, collectionID string) ([]*collection.Request, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+requestCols+` FROM requests WHERE collection_id = ? ORDER BY position, name COLLATE NOCASE`, collectionID)
	if err != nil {
		return nil, i18n.Errorf("listar requisições: %w", err)
	}
	defer rows.Close()
	var out []*collection.Request
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, i18n.Errorf("ler requisição: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UnlinkCollection desfaz o vínculo da coleção com o arquivo: ela vira uma
// coleção comum, editável, que deixa de acompanhar o arquivo — e as
// requisições perdem a chave da operação, que só servia à sincronização. Numa
// coleção que já é comum não grava nada. ErrNotFound se o id não existe.
func (s *Repository) UnlinkCollection(ctx context.Context, id string) (*collection.Collection, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, i18n.Errorf("desvincular coleção: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	c, err := collectionByID(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if c.Source == nil {
		return c, nil
	}
	now := time.Now().UTC().Format(ts)
	if _, err := tx.ExecContext(ctx, `
		UPDATE collections SET source_key = '', source_path = '', source_hash = '', source_synced_at = '', updated_at = ?
		WHERE id = ?`, now, id); err != nil {
		return nil, i18n.Errorf("desvincular coleção: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE requests SET source_key = '' WHERE collection_id = ?`, id); err != nil {
		return nil, i18n.Errorf("desvincular coleção: %w", err)
	}
	// O id lembrado de uma operação que saiu também é da sincronização: a
	// coleção desvinculada não sincroniza mais, e abrir o arquivo de novo
	// cria outra coleção, que não herda nada desta.
	if _, err := tx.ExecContext(ctx, `DELETE FROM source_removed_requests WHERE collection_id = ?`, id); err != nil {
		return nil, i18n.Errorf("desvincular coleção: %w", err)
	}
	c, err = collectionByID(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, i18n.Errorf("desvincular coleção: %w", err)
	}
	return c, nil
}
