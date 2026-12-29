package sqlite

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

// syncInput monta uma sincronização com uma pasta aninhada, para
// o casamento por caminho de nomes valer além do único nível do OpenAPI.
func syncInput(hash string, items ...transfer.ImportNode) *transfer.SyncInput {
	return &transfer.SyncInput{
		Key: "file:///api.yaml", Path: "api.yaml", Hash: hash,
		Collection: collection.Collection{Name: "API", Variables: []shared.KeyValue{{Key: "baseUrl", Value: "https://doc", Enabled: true}}},
		Items:      items,
	}
}

// req é o nó de uma requisição da sincronização: um GET em /<nome>, com a
// chave da operação dada.
func req(key, name string) transfer.ImportNode {
	return transfer.ImportNode{Request: &collection.Request{Name: name, Method: "GET", URL: "/" + name, SourceKey: key}}
}

// folderNode é o nó de uma pasta da sincronização, com os filhos dados.
func folderNode(name string, children ...transfer.ImportNode) transfer.ImportNode {
	return transfer.ImportNode{Folder: &collection.Folder{Name: name}, Children: children}
}

func TestSyncCollectionMovesSubfolderAndPreservesIDs(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	res, err := s.SyncCollection(ctx, syncInput("h1",
		folderNode("a", folderNode("b", req("GET /x", "x")), req("GET /y", "y"))))
	if err != nil || !res.Created {
		t.Fatalf("criar = %+v, %v", res, err)
	}
	col := res.Collection.ID
	before, _ := s.ListRequests(ctx, col)
	foldersBefore, _ := s.ListFolders(ctx, col)

	// "a" some; "b" sobe para a raiz como pasta nova (outro caminho), e as
	// duas requisições vão para lá. As requisições mudam de pasta antes de
	// "a" ser apagada — senão a cascata as levaria.
	res, err = s.SyncCollection(ctx, syncInput("h2",
		folderNode("c", req("GET /y", "y"), req("GET /x", "x"))))
	if err != nil {
		t.Fatal(err)
	}
	if res.RequestsRemoved != 0 || res.RequestsUpdated != 2 || res.FoldersAdded != 1 || res.FoldersRemoved != 2 {
		t.Errorf("relato = %+v", res)
	}
	after, _ := s.ListRequests(ctx, col)
	ids := func(rs []*collection.Request) []string {
		var out []string
		for _, r := range rs {
			out = append(out, r.ID)
		}
		slices.Sort(out)
		return out
	}
	if !slices.Equal(ids(before), ids(after)) {
		t.Errorf("ids mudaram: %v → %v", ids(before), ids(after))
	}
	folders, _ := s.ListFolders(ctx, col)
	if len(folders) != 1 || folders[0].Name != "c" || slices.ContainsFunc(foldersBefore, func(f *collection.Folder) bool { return f.ID == folders[0].ID }) {
		t.Errorf("pastas = %+v", folders)
	}
	for _, r := range after {
		if r.FolderID == nil || *r.FolderID != folders[0].ID {
			t.Errorf("%s ficou fora da pasta nova: %v", r.Name, r.FolderID)
		}
		if want := map[string]int{"y": 1, "x": 2}[r.Name]; r.Position != want {
			t.Errorf("%s na posição %d, quer %d", r.Name, r.Position, want)
		}
	}
}

func TestSyncCollectionRollsBackOnMidFailure(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	res, err := s.SyncCollection(ctx, syncInput("h1", folderNode("p", req("GET /x", "x")), req("GET /y", "y")))
	if err != nil {
		t.Fatal(err)
	}
	col := res.Collection.ID
	// O nó vazio no fim só é recusado depois de "x" ter mudado e "z" entrado.
	_, err = s.SyncCollection(ctx, syncInput("h2",
		folderNode("p", transfer.ImportNode{Request: &collection.Request{Name: "x mudada", SourceKey: "GET /x"}}, req("GET /z", "z")),
		transfer.ImportNode{}))
	if err == nil {
		t.Fatal("o nó vazio passou")
	}
	rs, _ := s.ListRequests(ctx, col)
	var names []string
	for _, r := range rs {
		names = append(names, r.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"x", "y"}) {
		t.Errorf("requisições depois da falha = %v", names)
	}
	c, _ := s.GetCollection(ctx, col)
	if c.Source == nil || c.Source.Hash != "h1" {
		t.Errorf("vínculo depois da falha = %+v", c.Source)
	}
	// E a mesma versão boa repetida continua "sem mudança".
	if res, err := s.SyncCollection(ctx, syncInput("h1")); err != nil || !res.Unchanged {
		t.Errorf("repetir a versão boa = %+v, %v", res, err)
	}
}

func TestUpdateCollectionPreservesSource(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	res, err := s.SyncCollection(ctx, syncInput("h1", req("GET /x", "x")))
	if err != nil {
		t.Fatal(err)
	}
	fresh := &collection.Collection{ID: res.Collection.ID, Name: "outra"}
	if err := s.UpdateCollection(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	c, _ := s.GetCollection(ctx, res.Collection.ID)
	if c.Source == nil || c.Source.Key != "file:///api.yaml" || c.Source.Path != "api.yaml" || c.Source.Hash != "h1" || c.Source.SyncedAt.IsZero() {
		t.Errorf("vínculo depois do UpdateCollection = %+v", c.Source)
	}
	r, _ := s.ListRequests(ctx, c.ID)
	r[0].Name = "renomeada"
	r[0].SourceKey = ""
	if err := s.UpdateRequest(ctx, r[0]); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.GetRequest(ctx, r[0].ID); after.SourceKey != "GET /x" {
		t.Errorf("UpdateRequest apagou a chave da operação: %q", after.SourceKey)
	}
}

// Regressão: um PUT concorrente com uma sincronização não pode reverter
// nome, descrição e auth atualizados pelo arquivo.
func TestUpdateCollectionDoesNotRevertSync(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	res, err := s.SyncCollection(ctx, syncInput("h1", req("GET /x", "x")))
	if err != nil {
		t.Fatal(err)
	}
	read, _ := s.GetCollection(ctx, res.Collection.ID) // o PUT leu

	next := syncInput("h2", req("GET /x", "x"))
	next.Collection.Name, next.Collection.Description = "API v2", "nova"
	next.Collection.Auth = collection.Auth{Type: collection.AuthBearer, Token: "{{token}}"}
	if _, err := s.SyncCollection(ctx, next); err != nil {
		t.Fatal(err)
	}

	read.Headers = []shared.KeyValue{{Key: "X-Meu", Value: "1", Enabled: true}}
	if err := s.UpdateCollection(ctx, read); err != nil { // o PUT grava
		t.Fatal(err)
	}
	c, _ := s.GetCollection(ctx, res.Collection.ID)
	if c.Name != "API v2" || c.Description != "nova" || c.Auth.Type != collection.AuthBearer || c.Auth.Token != "{{token}}" {
		t.Errorf("o PUT desfez a sincronização: %q %q %+v", c.Name, c.Description, c.Auth)
	}
	if len(c.Headers) != 1 || c.Headers[0].Key != "X-Meu" {
		t.Errorf("os headers da pessoa não entraram: %+v", c.Headers)
	}
	// A resposta do PUT conta o que ficou no banco.
	if read.Name != "API v2" || read.Auth.Type != collection.AuthBearer {
		t.Errorf("UpdateCollection devolveu a cópia velha: %q %+v", read.Name, read.Auth)
	}
	if again, err := s.SyncCollection(ctx, next); err != nil || !again.Unchanged || again.Collection.Name != "API v2" {
		t.Errorf("sincronizar de novo = %+v, %v", again, err)
	}

	regular := &collection.Collection{Name: "comum"}
	if err := s.CreateCollection(ctx, regular); err != nil {
		t.Fatal(err)
	}
	regular.Name, regular.Auth = "renomeada", collection.Auth{Type: collection.AuthBasic, Username: "u"}
	if err := s.UpdateCollection(ctx, regular); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.GetCollection(ctx, regular.ID); c.Name != "renomeada" || c.Auth.Type != collection.AuthBasic {
		t.Errorf("coleção comum = %q %+v", c.Name, c.Auth)
	}
	if err := s.UpdateCollection(ctx, &collection.Collection{ID: "nao-existe"}); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("id desconhecido = %v, quer ErrNotFound", err)
	}
}

func TestDatabaseBeforeSyncMigratesWithoutLoss(t *testing.T) {
	ctx := t.Context()
	prevSchema, err := os.ReadFile(filepath.Join("testdata", "schema_antes_da_sincronizacao.sql"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "anterior.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(prevSchema)); err != nil {
		t.Fatalf("aplicar schema anterior: %v", err)
	}
	const when = "2026-01-01T00:00:00Z"
	if _, err := db.Exec(`
		INSERT INTO collections (id, name, variables, origin, created_at, updated_at) VALUES
			('c1', 'API', '[{"key":"tok","value":"abc","enabled":true}]', 'mcp', ?1, ?1);
		INSERT INTO requests (id, collection_id, name, method, url, saved_examples, position, created_at, updated_at) VALUES
			('r1', 'c1', 'listar', 'POST', 'https://exemplo.com', '[{"id":"e1","name":"ok","status":200}]', 1, ?1, ?1);
	`, when); err != nil {
		t.Fatalf("semear banco anterior: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	for attempt := range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatalf("abrir (vez %d): %v", attempt+1, err)
		}
		for table, cols := range map[string][]string{
			"collections": {"source_key", "source_path", "source_hash", "source_synced_at"},
			"requests":    {"source_key"},
			// A tabela nova chega pelo schema, que roda em toda abertura.
			"source_removed_requests": {"collection_id", "source_key", "request_id", "removed_at"},
		} {
			has, _ := s.columnsOf(ctx, table)
			for _, c := range cols {
				if !slices.Contains(has, c) {
					t.Errorf("vez %d: %s sem %s", attempt+1, table, c)
				}
			}
		}
		c, err := s.GetCollection(ctx, "c1")
		if err != nil || c.Source != nil || c.Origin != collection.OriginMCP || len(c.Variables) != 1 {
			t.Errorf("vez %d: coleção antiga = %+v, %v", attempt+1, c, err)
		}
		r, err := s.GetRequest(ctx, "r1")
		if err != nil || r.SourceKey != "" || r.URL != "https://exemplo.com" || len(r.Examples) != 1 || r.Examples[0].ID != "e1" {
			t.Errorf("vez %d: requisição antiga = %+v, %v", attempt+1, r, err)
		}
		if attempt == 0 {
			res, err := s.SyncCollection(ctx, syncInput("h1", req("GET /x", "x")))
			if err != nil {
				t.Fatalf("sincronizar no banco migrado: %v", err)
			}
			// No banco migrado, a operação que sai e volta também retoma o id.
			x := idsByKey(t, s, res.Collection.ID)["GET /x"]
			for _, in := range []*transfer.SyncInput{syncInput("h0"), syncInput("h1", req("GET /x", "x"))} {
				if _, err := s.SyncCollection(ctx, in); err != nil {
					t.Fatalf("sair e voltar no banco migrado: %v", err)
				}
			}
			if got := idsByKey(t, s, res.Collection.ID)["GET /x"]; got != x {
				t.Errorf("no banco migrado, GET /x voltou com %s, quer %s", got, x)
			}
		} else {
			list, _ := s.ListCollections(ctx)
			synced := 0
			for _, c := range list {
				if c.Source != nil && c.Source.Key == "file:///api.yaml" && c.Source.Hash == "h1" {
					synced++
				}
			}
			if synced != 1 {
				t.Errorf("segunda abertura: %d coleções sincronizadas, quer 1", synced)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSourceKeyIsUnique(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	source := &collection.CollectionSource{Key: "k", Path: "p"}
	if err := s.CreateCollection(ctx, &collection.Collection{Name: "a", Source: source}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateCollection(ctx, &collection.Collection{Name: "b", Source: source}); err == nil {
		t.Error("duas coleções com a mesma chave de arquivo")
	}
	// Coleções comuns (chave vazia) continuam quantas forem.
	for range 2 {
		if err := s.CreateCollection(ctx, &collection.Collection{Name: "comum"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSyncCollectionRefusesToDeleteUnreadableOperation(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	res, err := s.SyncCollection(ctx, syncInput("h1", folderNode("p", req("GET /x", "x"), req("GET /y", "y"))))
	if err != nil {
		t.Fatal(err)
	}
	col := res.Collection.ID
	before, _ := s.ListRequests(ctx, col)

	mid := syncInput("h2", folderNode("p", req("GET /x", "x mudada")))
	mid.Unreadable = func(key string) bool { return key == "GET /y" }
	if _, err := s.SyncCollection(ctx, mid); !errors.Is(err, shared.ErrSourceOperationUnreadable) {
		t.Fatalf("sincronizar com GET /y ilegível = %v, quer ErrSourceOperationUnreadable", err)
	}
	after, _ := s.ListRequests(ctx, col)
	if len(after) != 2 || after[0].Name != before[0].Name || after[1].ID != before[1].ID {
		t.Errorf("a recusa mudou as requisições: %+v", after)
	}
	if c, _ := s.GetCollection(ctx, col); c.Source == nil || c.Source.Hash != "h1" {
		t.Errorf("vínculo depois da recusa = %+v", c.Source)
	}

	// Ilegível só uma operação que não está gravada: segue normalmente.
	next := syncInput("h3", folderNode("p", req("GET /x", "x"), req("GET /y", "y")))
	next.Unreadable = func(key string) bool { return key == "GET /nova" }
	if res, err := s.SyncCollection(ctx, next); err != nil || res.Unchanged {
		t.Errorf("ilegível não gravada = %+v, %v", res, err)
	}
}

func TestSyncCollectionOnlyExistingDoesNotRecreateDeleted(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	existingOnly := func(hash string) *transfer.SyncInput {
		in := syncInput(hash, req("GET /x", "x"))
		in.OnlyExisting = true
		return in
	}
	if _, err := s.SyncCollection(ctx, existingOnly("h1")); !errors.Is(err, shared.ErrSourceNotLinked) {
		t.Fatalf("sem coleção = %v, quer ErrSourceNotLinked", err)
	}
	if cols, _ := s.ListCollections(ctx); len(cols) != 0 {
		t.Fatalf("a recusa criou %d coleção(ões)", len(cols))
	}

	res, err := s.SyncCollection(ctx, syncInput("h1", req("GET /x", "x")))
	if err != nil || !res.Created {
		t.Fatalf("criar = %+v, %v", res, err)
	}
	col := res.Collection.ID
	if res, err = s.SyncCollection(ctx, existingOnly("h2")); err != nil || res.Created || res.Collection.ID != col {
		t.Fatalf("atualizar sem criar = %+v, %v", res, err)
	}
	renamed := existingOnly("h2")
	renamed.Key, renamed.PreviousKey = "file:///novo.yaml", "file:///api.yaml"
	if res, err = s.SyncCollection(ctx, renamed); err != nil || res.Collection.ID != col || res.Collection.Source.Key != "file:///novo.yaml" {
		t.Fatalf("renomear sem criar = %+v, %v", res, err)
	}

	if err := s.DeleteCollection(ctx, col); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncCollection(ctx, existingOnly("h3")); !errors.Is(err, shared.ErrSourceNotLinked) {
		t.Errorf("depois de apagar = %v, quer ErrSourceNotLinked", err)
	}
	if cols, _ := s.ListCollections(ctx); len(cols) != 0 {
		t.Errorf("a coleção apagada voltou: %d", len(cols))
	}
}
