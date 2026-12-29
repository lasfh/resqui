package sqlite

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

// newStore abre um banco novo num diretório temporário do teste e o fecha no
// fim.
func newStore(t *testing.T) *Repository {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// newCollection cria uma coleção de nome fixo e a devolve, já com o id e as
// datas que o banco deu.
func newCollection(t *testing.T, st *Repository) *collection.Collection {
	t.Helper()
	c := &collection.Collection{Name: "Coleção"}
	if err := st.CreateCollection(t.Context(), c); err != nil {
		t.Fatalf("criar coleção: %v", err)
	}
	return c
}

// newFolder cria uma pasta na coleção, dentro de parent (nil é a raiz), e a
// devolve.
func newFolder(t *testing.T, st *Repository, collectionID string, parent *string, name string) *collection.Folder {
	t.Helper()
	f := &collection.Folder{CollectionID: collectionID, ParentID: parent, Name: name}
	if err := st.CreateFolder(t.Context(), f); err != nil {
		t.Fatalf("criar pasta %s: %v", name, err)
	}
	return f
}

func TestCollectionCRUD(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	c := &collection.Collection{
		Name:      "API de Testes",
		Variables: []shared.KeyValue{{Key: "host", Value: "x", Enabled: true}},
	}
	if err := st.CreateCollection(ctx, c); err != nil {
		t.Fatalf("criar: %v", err)
	}
	if c.ID == "" || c.CreatedAt.IsZero() {
		t.Fatal("id e timestamps deveriam ser preenchidos")
	}
	if c.Auth.Type != collection.AuthNone {
		t.Errorf("auth padrão = %q, quer none", c.Auth.Type)
	}

	got, err := st.GetCollection(ctx, c.ID)
	if err != nil {
		t.Fatalf("buscar: %v", err)
	}
	if got.Name != c.Name || len(got.Variables) != 1 || got.Variables[0].Key != "host" {
		t.Errorf("coleção lida difere: %+v", got)
	}

	got.Name = "Renomeada"
	if err := st.UpdateCollection(ctx, got); err != nil {
		t.Fatalf("atualizar: %v", err)
	}
	again, _ := st.GetCollection(ctx, c.ID)
	if again.Name != "Renomeada" {
		t.Errorf("nome = %q", again.Name)
	}

	if err := st.DeleteCollection(ctx, c.ID); err != nil {
		t.Fatalf("remover: %v", err)
	}
	if _, err := st.GetCollection(ctx, c.ID); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("depois de remover, erro = %v, quer ErrNotFound", err)
	}
}

func TestEmptyListsAreNotNil(t *testing.T) {
	// O frontend depende de arrays JSON, não de null.
	st := newStore(t)
	cs, err := st.ListCollections(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if cs == nil {
		t.Error("ListCollections deveria devolver slice vazio, não nil")
	}
}

func TestNestedFolders(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	root := newFolder(t, st, c.ID, nil, "raiz")
	child := newFolder(t, st, c.ID, &root.ID, "filha")
	grandchild := newFolder(t, st, c.ID, &child.ID, "neta")

	if child.ParentID == nil || *child.ParentID != root.ID {
		t.Error("pai da filha incorreto")
	}
	chain, err := st.FolderChain(ctx, &grandchild.ID)
	if err != nil {
		t.Fatalf("cadeia: %v", err)
	}
	if len(chain) != 3 || chain[0].ID != root.ID || chain[2].ID != grandchild.ID {
		t.Fatalf("cadeia deveria ir da raiz à neta, veio %d itens", len(chain))
	}
}

func TestMoveFolderPreventsCycle(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	root := newFolder(t, st, c.ID, nil, "raiz")
	child := newFolder(t, st, c.ID, &root.ID, "filha")
	grandchild := newFolder(t, st, c.ID, &child.ID, "neta")

	if err := st.MoveFolder(ctx, root.ID, &root.ID, 1); !errors.Is(err, shared.ErrCycle) {
		t.Errorf("mover para si mesma: erro = %v, quer ErrCycle", err)
	}
	if err := st.MoveFolder(ctx, root.ID, &grandchild.ID, 1); !errors.Is(err, shared.ErrCycle) {
		t.Errorf("mover para descendente: erro = %v, quer ErrCycle", err)
	}
	if err := st.MoveFolder(ctx, grandchild.ID, nil, 1); err != nil {
		t.Errorf("mover para a raiz deveria funcionar: %v", err)
	}
	moved, _ := st.GetFolder(ctx, grandchild.ID)
	if moved.ParentID != nil {
		t.Error("neta deveria estar na raiz")
	}
}

func TestParentFolderFromOtherCollectionRejected(t *testing.T) {
	st := newStore(t)
	a := newCollection(t, st)
	b := &collection.Collection{Name: "Outra"}
	if err := st.CreateCollection(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	folderA := newFolder(t, st, a.ID, nil, "de-a")

	err := st.CreateFolder(t.Context(), &collection.Folder{
		CollectionID: b.ID, ParentID: &folderA.ID, Name: "invasora",
	})
	if err == nil {
		t.Error("deveria rejeitar pasta-pai de outra coleção")
	}
}

func TestDeleteCollectionCleansDescendants(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)
	f := newFolder(t, st, c.ID, nil, "pasta")
	sub := newFolder(t, st, c.ID, &f.ID, "sub")

	req := &collection.Request{CollectionID: c.ID, FolderID: &sub.ID, Name: "r", URL: "http://x"}
	if err := st.CreateRequest(ctx, req); err != nil {
		t.Fatal(err)
	}

	if err := st.DeleteCollection(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	folders, _ := st.ListFolders(ctx, c.ID)
	requests, _ := st.ListRequests(ctx, c.ID)
	if len(folders) != 0 || len(requests) != 0 {
		t.Errorf("cascata falhou: %d pastas, %d requisições", len(folders), len(requests))
	}
}

func TestDeleteFolderCleansSubtree(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)
	f := newFolder(t, st, c.ID, nil, "pasta")
	sub := newFolder(t, st, c.ID, &f.ID, "sub")
	req := &collection.Request{CollectionID: c.ID, FolderID: &sub.ID, Name: "r"}
	if err := st.CreateRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	rootReq := &collection.Request{CollectionID: c.ID, Name: "na-raiz"}
	if err := st.CreateRequest(ctx, rootReq); err != nil {
		t.Fatal(err)
	}

	if err := st.DeleteFolder(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFolder(ctx, sub.ID); !errors.Is(err, shared.ErrNotFound) {
		t.Error("subpasta deveria ter sido removida")
	}
	if _, err := st.GetRequest(ctx, req.ID); !errors.Is(err, shared.ErrNotFound) {
		t.Error("requisição dentro da subpasta deveria ter sido removida")
	}
	if _, err := st.GetRequest(ctx, rootReq.ID); err != nil {
		t.Error("requisição na raiz não deveria ser afetada")
	}
}

func TestRequestPersistsBodyAndAuth(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	req := &collection.Request{
		CollectionID: c.ID, Name: "criar usuário", Method: "POST", URL: "{{host}}/users",
		Headers: []shared.KeyValue{{Key: "X-A", Value: "1", Enabled: true}},
		Query:   []shared.KeyValue{{Key: "dry", Value: "true", Enabled: false}},
		Body:    collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{"a":1}`},
		Auth:    collection.Auth{Type: collection.AuthBearer, Token: "{{tok}}"},
	}
	if err := st.CreateRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetRequest(ctx, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Body.Raw != `{"a":1}` || got.Body.RawType != "json" {
		t.Errorf("corpo não persistiu: %+v", got.Body)
	}
	if got.Auth.Type != collection.AuthBearer || got.Auth.Token != "{{tok}}" {
		t.Errorf("auth não persistiu: %+v", got.Auth)
	}
	if len(got.Query) != 1 || got.Query[0].Enabled {
		t.Errorf("query desabilitada deveria persistir como desabilitada: %+v", got.Query)
	}
}

func TestRequestCookiesPersist(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	req := &collection.Request{CollectionID: c.ID, Name: "com cookies", Method: "GET", URL: "https://exemplo.com"}
	if err := st.CreateRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	// Requisição sem cookies devolve lista vazia, e não nula: o frontend edita
	// a lista direto, sem precisar tratar a ausência dela.
	empty, err := st.GetRequest(ctx, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Cookies == nil {
		t.Error("cookies deveriam vir como lista vazia")
	}

	req.Cookies = []shared.KeyValue{
		{Key: "sessao", Value: "{{tok}}", Enabled: true},
		{Key: "tema", Value: "escuro", Enabled: false},
	}
	if err := st.UpdateRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetRequest(ctx, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Cookies) != 2 || got.Cookies[0].Value != "{{tok}}" || got.Cookies[1].Enabled {
		t.Errorf("cookies não persistiram: %+v", got.Cookies)
	}
}

func TestJarSavesListsAndClearsCookies(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	now := time.Now().UTC()
	err := st.SaveJarCookies(ctx, c.ID, []execution.JarCookie{
		{Domain: "exemplo.com", Path: "/", Name: "sessao", Value: "abc", HostOnly: true, HTTPOnly: true},
		{Domain: "exemplo.com", Path: "/v1", Name: "sessao", Value: "outro"},
		{Domain: "exemplo.com", Path: "/", Name: "vencido", Value: "x",
			Expires: shared.NewTimestamp(now.Add(-time.Hour))},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	saved, err := st.ListJarCookies(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Mesmo nome em caminhos diferentes são dois cookies; o vencido não volta.
	if len(saved) != 2 {
		t.Fatalf("cookies guardados = %+v, quer 2", saved)
	}
	if !saved[0].HTTPOnly || saved[0].Path != "/" {
		t.Errorf("atributos não persistiram: %+v", saved[0])
	}

	// Gravar de novo o mesmo trio atualiza o valor em vez de duplicar.
	if err := st.SaveJarCookies(ctx, c.ID, []execution.JarCookie{
		{Domain: "exemplo.com", Path: "/", Name: "sessao", Value: "novo", HostOnly: true},
	}, []execution.JarCookie{{Domain: "exemplo.com", Path: "/v1", Name: "sessao"}}); err != nil {
		t.Fatal(err)
	}
	saved, err = st.ListJarCookies(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].Value != "novo" {
		t.Fatalf("depois do delta: %+v", saved)
	}

	if err := st.ClearJarCookies(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if saved, err = st.ListJarCookies(ctx, c.ID); err != nil || len(saved) != 0 {
		t.Errorf("o jar deveria estar vazio: %+v, %v", saved, err)
	}
}

func TestDeleteCollectionRemovesJar(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	if err := st.SaveJarCookies(ctx, c.ID, []execution.JarCookie{
		{Domain: "exemplo.com", Path: "/", Name: "sessao", Value: "abc"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteCollection(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.db.QueryRowContext(ctx, `SELECT count(*) FROM cookie_jar`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("o jar deveria ter ido junto com a coleção, sobraram %d", n)
	}
}

func TestCollectionOptionsPersist(t *testing.T) {
	for _, version := range []string{collection.HTTPVersion2, collection.HTTPVersion3} {
		t.Run(version, func(t *testing.T) { testCollectionOptions(t, version) })
	}
}

// testCollectionOptions grava as opções com a versão do HTTP dada, fecha o
// banco e o reabre: o que foi gravado volta igual. Depois confere que o valor
// fora de faixa — o prazo negativo, a versão que não existe — é saneado na
// gravação: o objeto de quem chamou já volta com o padrão.
func testCollectionOptions(t *testing.T, version string) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	c := &collection.Collection{Name: "Coleção", Options: collection.DefaultRunOptions()}
	if err := st.CreateCollection(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Options.HTTPVersion = version
	c.Options.TimeoutSeconds = 7
	if err := st.UpdateCollection(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Reabrir prova que a preferência sobrevive ao processo — que é o ponto de
	// guardá-la aqui, e não no navegador.
	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	got, err := st.GetCollection(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Options != (collection.RunOptions{TimeoutSeconds: 7, FollowRedirects: true, HTTPVersion: version}) {
		t.Errorf("opções da coleção não sobreviveram: %+v", got.Options)
	}

	// Valor fora de faixa não fica no banco nem no objeto devolvido.
	got.Options.TimeoutSeconds = -1
	got.Options.HTTPVersion = "http9"
	if err := st.UpdateCollection(ctx, got); err != nil {
		t.Fatal(err)
	}
	if got.Options.TimeoutSeconds != collection.DefaultRunOptions().TimeoutSeconds ||
		got.Options.HTTPVersion != collection.HTTPVersionAuto {
		t.Errorf("valores inválidos deveriam ser saneados: %+v", got.Options)
	}
}

func TestRequestOptionsPersist(t *testing.T) {
	for _, version := range []string{collection.HTTPVersion2, collection.HTTPVersion3} {
		t.Run(version, func(t *testing.T) { testRequestOptions(t, version) })
	}
}

// testRequestOptions grava uma requisição que sobrescreve a versão do
// HTTP e o prazo: os dois voltam, e o que não foi informado volta nulo, que é
// "herdar da coleção". Gravar as opções vazias devolve tudo à herança.
func testRequestOptions(t *testing.T, version string) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	timeout := 5
	req := &collection.Request{
		CollectionID: c.ID, Name: "com opções", Method: "GET", URL: "https://exemplo.com",
		Options: collection.RequestOptions{HTTPVersion: &version, TimeoutSeconds: &timeout},
	}
	if err := st.CreateRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetRequest(ctx, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Options.HTTPVersion == nil || *got.Options.HTTPVersion != version ||
		got.Options.TimeoutSeconds == nil || *got.Options.TimeoutSeconds != 5 {
		t.Errorf("opções não persistiram: %+v", got.Options)
	}
	// O que não foi sobrescrito continua nulo — é assim que a execução sabe herdar.
	if got.Options.FollowRedirects != nil || got.Options.SkipTLSVerify != nil {
		t.Errorf("campos não informados deveriam voltar nulos: %+v", got.Options)
	}

	got.Options = collection.RequestOptions{}
	if err := st.UpdateRequest(ctx, got); err != nil {
		t.Fatal(err)
	}
	cleared, err := st.GetRequest(ctx, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Options != (collection.RequestOptions{}) {
		t.Errorf("as opções deveriam poder voltar a herdar: %+v", cleared.Options)
	}
}

func TestMigrationAddsOptionsColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "antigo.db")

	oldDB, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	// O schema de antes: requests sem a coluna options.
	if _, err := oldDB.Exec(`
		CREATE TABLE collections (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
			auth TEXT NOT NULL DEFAULT '{"type":"none"}', headers TEXT NOT NULL DEFAULT '[]',
			variables TEXT NOT NULL DEFAULT '[]', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		CREATE TABLE requests (
			id TEXT PRIMARY KEY, collection_id TEXT NOT NULL, folder_id TEXT,
			name TEXT NOT NULL, method TEXT NOT NULL DEFAULT 'GET', url TEXT NOT NULL DEFAULT '',
			headers TEXT NOT NULL DEFAULT '[]', query TEXT NOT NULL DEFAULT '[]',
			body TEXT NOT NULL DEFAULT '{"mode":"none"}', auth TEXT NOT NULL DEFAULT '{"type":"inherit"}',
			position INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		INSERT INTO collections (id, name, created_at, updated_at) VALUES ('c1', 'antiga', '2024-01-01T00:00:00Z', '2024-01-01T00:00:00Z');
		INSERT INTO requests (id, collection_id, name, url, created_at, updated_at) VALUES ('r1', 'c1', 'antiga', 'https://exemplo.com', '2024-01-01T00:00:00Z', '2024-01-01T00:00:00Z');
	`); err != nil {
		t.Fatalf("montar banco antigo: %v", err)
	}
	if err := oldDB.Close(); err != nil {
		t.Fatal(err)
	}

	// Abrir duas vezes: a segunda prova que repetir a migração não quebra.
	for i := range 2 {
		st, err := Open(path)
		if err != nil {
			t.Fatalf("abrir banco antigo (tentativa %d): %v", i+1, err)
		}
		got, err := st.GetRequest(t.Context(), "r1")
		if err != nil {
			t.Fatalf("ler requisição migrada: %v", err)
		}
		if got.Options != (collection.RequestOptions{}) {
			t.Errorf("requisição antiga deveria herdar tudo: %+v", got.Options)
		}
		col, err := st.GetCollection(t.Context(), "c1")
		if err != nil {
			t.Fatalf("ler coleção migrada: %v", err)
		}
		if col.Options != collection.DefaultRunOptions() {
			t.Errorf("coleção antiga deveria ficar com os padrões: %+v", col.Options)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRequestDefaults(t *testing.T) {
	st := newStore(t)
	c := newCollection(t, st)
	req := &collection.Request{CollectionID: c.ID, Name: "sem nada"}
	if err := st.CreateRequest(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if req.Method != "GET" || req.Body.Mode != collection.BodyNone || req.Auth.Type != collection.AuthInherit {
		t.Errorf("padrões incorretos: método=%q corpo=%q auth=%q", req.Method, req.Body.Mode, req.Auth.Type)
	}
}

func TestAutoPositionDoesNotCollide(t *testing.T) {
	// Pastas e requisições dividem o mesmo espaço de ordenação por nível.
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	f := newFolder(t, st, c.ID, nil, "primeira")
	r := &collection.Request{CollectionID: c.ID, Name: "segunda"}
	if err := st.CreateRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	if f.Position == r.Position {
		t.Errorf("posições colidiram: pasta=%d requisição=%d", f.Position, r.Position)
	}
}

func TestHistoryTruncatesLargeBody(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	big := make([]byte, maxHistoryBody+1000)
	for i := range big {
		big[i] = 'a'
	}
	resp := &execution.Response{Status: 200, Body: string(big)}
	h := &execution.HistoryEntry{Method: "GET", URL: "http://x", Status: 200, Response: resp}
	if err := st.AddHistory(ctx, h); err != nil {
		t.Fatal(err)
	}
	if len(resp.Body) != maxHistoryBody+1000 {
		t.Error("a resposta original não deveria ser alterada pela gravação")
	}

	entries, err := st.ListHistory(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("esperava 1 entrada, veio %d", len(entries))
	}
	if len(entries[0].Response.Body) != maxHistoryBody {
		t.Errorf("corpo guardado = %d bytes, quer %d", len(entries[0].Response.Body), maxHistoryBody)
	}
	// Sem a marca, quem relê não distingue o corte de uma resposta quebrada.
	if !entries[0].Response.BodyTruncated {
		t.Error("o corpo cortado deveria vir marcado")
	}
}

func TestHistoryTruncatesOnRuneBoundary(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	// O "é" ocupa dois bytes e cai exatamente em cima do limite.
	text := strings.Repeat("a", maxHistoryBody-1) + "é" + strings.Repeat("b", 100)
	resp := &execution.Response{Status: 200, Body: text,
		Request: execution.ExecutedRequest{Method: "POST", URL: "http://x", Body: text}}
	if err := st.AddHistory(ctx, &execution.HistoryEntry{Method: "POST", URL: "http://x", Response: resp}); err != nil {
		t.Fatal(err)
	}
	entries, err := st.ListHistory(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	saved := entries[0].Response
	if saved.Body != strings.Repeat("a", maxHistoryBody-1) {
		t.Errorf("o corte deveria parar antes do caractere partido; guardou %d bytes, terminando em %q",
			len(saved.Body), saved.Body[len(saved.Body)-4:])
	}
	if !strings.HasSuffix(saved.Request.Body, truncationMark) ||
		len(saved.Request.Body) > maxHistoryBody+len(truncationMark) {
		t.Errorf("o corpo enviado deveria ser cortado e dizer isso; guardou %d bytes", len(saved.Request.Body))
	}

	// Um corpo pequeno passa intacto e sem marca.
	if err := st.AddHistory(ctx, &execution.HistoryEntry{Method: "GET", URL: "http://y",
		Response: &execution.Response{Status: 200, Body: "ok"}}); err != nil {
		t.Fatal(err)
	}
	entries, _ = st.ListHistory(ctx, 1)
	if entries[0].Response.Body != "ok" || entries[0].Response.BodyTruncated {
		t.Errorf("corpo pequeno não deveria ser tocado: %+v", entries[0].Response)
	}
}

func TestHistoryTruncatesBase64InWholeBlocks(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	binary := base64.StdEncoding.EncodeToString(make([]byte, maxHistoryBody))
	err := st.AddHistory(ctx, &execution.HistoryEntry{Method: "GET", URL: "http://x",
		Response: &execution.Response{Status: 200, Body: binary, BodyBase64: true}})
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := st.ListHistory(ctx, 1)
	saved := entries[0].Response
	if !saved.BodyTruncated || len(saved.Body) > maxHistoryBody {
		t.Fatalf("truncado = %v, %d bytes", saved.BodyTruncated, len(saved.Body))
	}
	if _, err := base64.StdEncoding.DecodeString(saved.Body); err != nil {
		t.Errorf("o que sobrou do binário deveria continuar decodificável: %v", err)
	}
}

func TestHistoryLimitsEventsAndMessagesBySize(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	chunk := strings.Repeat("x", maxHistoryStream/4)
	var events []execution.SSEEvent
	var messages []execution.WSMessage
	for i := 1; i <= 10; i++ {
		events = append(events, execution.SSEEvent{Index: i, Data: chunk})
		messages = append(messages, execution.WSMessage{Index: i, Direction: execution.WSReceived, Data: chunk})
	}
	err := st.AddHistory(ctx, &execution.HistoryEntry{Method: "GET", URL: "http://x",
		Response: &execution.Response{Status: 200, Events: events, EventCount: 10,
			Messages: messages, MessageCount: 10}})
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := st.ListHistory(ctx, 1)
	saved := entries[0].Response
	if len(saved.Events) != 4 || len(saved.Messages) != 4 {
		t.Errorf("guardou %d eventos e %d mensagens, quer 4 de cada", len(saved.Events), len(saved.Messages))
	}
	// O total de verdade continua lá, para a tela dizer que houve mais.
	if saved.EventCount != 10 || saved.MessageCount != 10 {
		t.Errorf("totais = %d e %d, quer 10", saved.EventCount, saved.MessageCount)
	}
}

func TestHistoryKeepsOnlyMostRecent(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	// O histórico já cheio, semeado de uma vez: gravar mil execuções uma a uma
	// só deixaria o teste lento sem provar nada a mais.
	if _, err := st.db.ExecContext(ctx, `
		WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i + 1 < ?)
		INSERT INTO history (id, method, url, created_at)
		SELECT 'antiga-' || i, 'GET', 'http://antiga/' || i, printf('2020-01-01T00:00:00.%09dZ', i) FROM n`,
		maxHistoryEntries); err != nil {
		t.Fatal(err)
	}

	const added = 5
	for i := range added {
		if err := st.AddHistory(ctx, &execution.HistoryEntry{Method: "GET", URL: fmt.Sprintf("http://nova/%d", i)}); err != nil {
			t.Fatal(err)
		}
	}

	var total, oldCount int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM history`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != maxHistoryEntries {
		t.Errorf("ficaram %d execuções, quer %d", total, maxHistoryEntries)
	}
	// Saem as mais antigas, uma para cada nova que entrou.
	if err := st.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM history WHERE id IN ('antiga-0', 'antiga-4')`).Scan(&oldCount); err != nil {
		t.Fatal(err)
	}
	if oldCount != 0 {
		t.Error("as execuções mais antigas deveriam ter saído")
	}
	var remaining int
	if err := st.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM history WHERE id = 'antiga-5'`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Error("só o excedente deveria sair: a sexta mais antiga ainda cabe")
	}
	entries, _ := st.ListHistory(ctx, 1)
	if entries[0].URL != fmt.Sprintf("http://nova/%d", added-1) {
		t.Errorf("a mais recente = %s", entries[0].URL)
	}
}

func TestHistoryOrderAndClear(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	for _, u := range []string{"http://a", "http://b", "http://c"} {
		if err := st.AddHistory(ctx, &execution.HistoryEntry{Method: "GET", URL: u}); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := st.ListHistory(ctx, 10)
	if len(entries) != 3 || entries[0].URL != "http://c" {
		t.Errorf("histórico deveria vir do mais recente ao mais antigo: %+v", entries)
	}
	if err := st.ClearHistory(ctx); err != nil {
		t.Fatal(err)
	}
	entries, _ = st.ListHistory(ctx, 10)
	if len(entries) != 0 {
		t.Errorf("histórico deveria ficar vazio, veio %d", len(entries))
	}
}

func TestEnvironmentCRUD(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	e := &environment.Environment{CollectionID: c.ID, Name: "prod",
		Variables: []shared.KeyValue{{Key: "host", Value: "p", Enabled: true}}}
	if err := st.CreateEnvironment(ctx, e); err != nil {
		t.Fatal(err)
	}
	e.Variables = append(e.Variables, shared.KeyValue{Key: "tok", Value: "t", Enabled: true})
	if err := st.UpdateEnvironment(ctx, e); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetEnvironment(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Variables) != 2 {
		t.Errorf("variáveis = %d, quer 2", len(got.Variables))
	}
	if err := st.DeleteEnvironment(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetEnvironment(ctx, e.ID); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("erro = %v, quer ErrNotFound", err)
	}
}

func TestEnvironmentsBelongToCollection(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	a, b := newCollection(t, st), newCollection(t, st)

	for _, c := range []*collection.Collection{a, b} {
		if err := st.CreateEnvironment(ctx, &environment.Environment{CollectionID: c.ID, Name: "prod"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CreateEnvironment(ctx, &environment.Environment{CollectionID: a.ID, Name: "homolog"}); err != nil {
		t.Fatal(err)
	}

	envsA, err := st.ListEnvironments(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(envsA) != 2 {
		t.Errorf("a coleção A deveria ver só os seus 2 ambientes, viu %d", len(envsA))
	}

	// Ambiente em coleção inexistente não entra.
	err = st.CreateEnvironment(ctx, &environment.Environment{CollectionID: "nao-existe", Name: "x"})
	if !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("criar em coleção inexistente: erro = %v, quer ErrNotFound", err)
	}

	// Remover a coleção leva junto os ambientes dela.
	if err := st.DeleteCollection(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if rest, err := st.ListEnvironments(ctx, a.ID); err != nil || len(rest) != 0 {
		t.Errorf("ambientes deveriam cair com a coleção: %d, erro %v", len(rest), err)
	}
	if envsB, err := st.ListEnvironments(ctx, b.ID); err != nil || len(envsB) != 1 {
		t.Errorf("a outra coleção não deveria ser afetada: %d, erro %v", len(envsB), err)
	}
}

func TestMigrationDistributesGlobalEnvironments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "global.db")

	oldDB, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := oldDB.Exec(`
		CREATE TABLE collections (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
			auth TEXT NOT NULL DEFAULT '{"type":"none"}', headers TEXT NOT NULL DEFAULT '[]',
			variables TEXT NOT NULL DEFAULT '[]', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		CREATE TABLE environments (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, variables TEXT NOT NULL DEFAULT '[]',
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		INSERT INTO collections (id, name, created_at, updated_at) VALUES
			('c1', 'API A', '2024-01-01T00:00:00Z', '2024-01-01T00:00:00Z'),
			('c2', 'API B', '2024-01-01T00:00:00Z', '2024-01-01T00:00:00Z');
		INSERT INTO environments (id, name, variables, created_at, updated_at) VALUES
			('e1', 'prod', '[{"key":"host","value":"p","enabled":true}]', '2024-01-01T00:00:00Z', '2024-01-01T00:00:00Z'),
			('e2', 'local', '[]', '2024-01-01T00:00:00Z', '2024-01-01T00:00:00Z');
	`); err != nil {
		t.Fatalf("montar banco antigo: %v", err)
	}
	if err := oldDB.Close(); err != nil {
		t.Fatal(err)
	}

	// Abrir duas vezes: a segunda prova que a migração não roda de novo.
	for i := range 2 {
		st, err := Open(path)
		if err != nil {
			t.Fatalf("abrir banco antigo (tentativa %d): %v", i+1, err)
		}
		for _, col := range []string{"c1", "c2"} {
			envs, err := st.ListEnvironments(t.Context(), col)
			if err != nil {
				t.Fatalf("listar ambientes de %s: %v", col, err)
			}
			if len(envs) != 2 {
				t.Fatalf("%s deveria ter as 2 cópias, tem %d", col, len(envs))
			}
			// Ordenados por nome: local, prod.
			if envs[0].Name != "local" || envs[1].Name != "prod" {
				t.Errorf("%s: nomes não vieram %+v", col, envs)
			}
			if len(envs[1].Variables) != 1 || envs[1].Variables[0].Key != "host" {
				t.Errorf("%s: variáveis não vieram junto: %+v", col, envs[1].Variables)
			}
			if envs[0].CollectionID != col {
				t.Errorf("%s: ambiente ficou na coleção errada: %q", col, envs[0].CollectionID)
			}
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOperationsOnMissingID(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	cases := map[string]error{
		"coleção":    st.DeleteCollection(ctx, "nao-existe"),
		"pasta":      st.DeleteFolder(ctx, "nao-existe"),
		"requisição": st.DeleteRequest(ctx, "nao-existe"),
		"ambiente":   st.DeleteEnvironment(ctx, "nao-existe"),
	}
	for name, err := range cases {
		if !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("remover %s inexistente: erro = %v, quer ErrNotFound", name, err)
		}
	}
}

func TestUploadedFiles(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := newCollection(t, st)

	saved, err := st.SaveFile(ctx, "foto.png", "image/png", strings.NewReader("PNG!"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Size != 4 || saved.ContentType != "image/png" {
		t.Errorf("metadados do arquivo: %+v", saved)
	}
	if _, content, err := st.ReadFile(ctx, saved.ID); err != nil || string(content) != "PNG!" {
		t.Errorf("conteúdo = %q, erro %v", content, err)
	}

	// Sem tipo declarado, cai no genérico.
	untyped, err := st.SaveFile(ctx, "x.bin", "", strings.NewReader("."))
	if err != nil {
		t.Fatal(err)
	}
	if untyped.ContentType != "application/octet-stream" {
		t.Errorf("content-type padrão = %q", untyped.ContentType)
	}

	// Uma requisição referencia só o primeiro; o outro está órfão.
	req := &collection.Request{CollectionID: c.ID, Name: "envio", URL: "http://x",
		Body: collection.Body{Mode: collection.BodyBinary, FileID: saved.ID}}
	if err := st.CreateRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// A varredura roda na abertura.
	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, _, err := st.ReadFile(ctx, saved.ID); err != nil {
		t.Errorf("arquivo em uso não deveria ter sido varrido: %v", err)
	}
	if _, err := st.GetFile(ctx, untyped.ID); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("arquivo órfão deveria ter sido removido, erro = %v", err)
	}
	if _, err := os.Stat(st.filePath(untyped.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("o conteúdo do órfão deveria ter saído do disco: %v", err)
	}
}

func TestDraftFileSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	bodyFile, err := st.SaveFile(ctx, "foto.png", "image/png", strings.NewReader("PNG!"))
	if err != nil {
		t.Fatal(err)
	}
	fieldFile, err := st.SaveFile(ctx, "anexo.pdf", "application/pdf", strings.NewReader("PDF!"))
	if err != nil {
		t.Fatal(err)
	}
	orphanFile, err := st.SaveFile(ctx, "solto.bin", "", strings.NewReader("."))
	if err != nil {
		t.Fatal(err)
	}

	err = st.SaveWorkspace(ctx, workspace.Workspace{Tabs: []workspace.OpenTab{
		{ID: "draft:1", Draft: collection.Request{Name: "binário",
			Body: collection.Body{Mode: collection.BodyBinary, FileID: bodyFile.ID}}},
		{ID: "draft:2", Draft: collection.Request{Name: "formulário",
			Body: collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
				{Key: "anexo", Type: collection.FieldFile, FileID: fieldFile.ID, Enabled: true},
			}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	for _, f := range []*environment.UploadedFile{bodyFile, fieldFile} {
		if _, _, err := st.ReadFile(ctx, f.ID); err != nil {
			t.Errorf("%s, anexado a um rascunho aberto, não deveria ter sido varrido: %v", f.Name, err)
		}
	}
	// O que nenhuma aba nem requisição usa continua sendo órfão.
	if _, err := st.GetFile(ctx, orphanFile.ID); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("arquivo sem dono deveria ter sido removido, erro = %v", err)
	}
}

// Arquivos acima de shared.MaxFileBytes não devem deixar registro nem arquivo parcial em disco.
func TestOversizedFileIsRejected(t *testing.T) {
	st := newStore(t)
	_, err := st.SaveFile(t.Context(), "grande.bin", "",
		strings.NewReader(strings.Repeat("x", shared.MaxFileBytes+1)))
	if !errors.Is(err, shared.ErrFileTooLarge) {
		t.Fatalf("erro = %v, quer ErrFileTooLarge", err)
	}
	// Nenhum arquivo ficou registrado no banco.
	entries, err := st.fileIDs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("o arquivo recusado não deveria ter sido registrado: %v", entries)
	}
	// E o que foi copiado até o limite estourar saiu do disco: sem isso cada
	// envio recusado deixaria 32 MiB ao lado do banco.
	leftovers, err := os.ReadDir(st.filesDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Errorf("o arquivo recusado deixou %d entrada(s) no diretório de arquivos", len(leftovers))
	}
}

func TestMigrationPromotesExamplesToMocks(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "exemplos.db")

	// Um banco no formato anterior: requests com a coluna examples.
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := newCollection(t, st)
	if _, err := st.db.ExecContext(ctx,
		`ALTER TABLE requests ADD COLUMN examples TEXT NOT NULL DEFAULT '[]'`); err != nil {
		t.Fatal(err)
	}
	req := &collection.Request{CollectionID: c.ID, Name: "ver pedido", Method: "GET",
		URL: "{{base_url}}/pedidos/{{id}}?campos=todos"}
	if err := st.CreateRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	examples := `[
		{"name":"achado","status":200,"body":"{\"id\":42}","contentType":"application/json",
		 "headers":[{"key":"X-Total","value":"1","enabled":true}],"delayMs":150,"enabled":true},
		{"name":"sumiu","status":404,"body":"{}","enabled":false}
	]`
	if _, err := st.db.ExecContext(ctx,
		`UPDATE requests SET examples = ? WHERE id = ?`, examples, req.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Abrir duas vezes: a segunda prova que a migração não roda de novo.
	for i := range 2 {
		st, err := Open(path)
		if err != nil {
			t.Fatalf("abrir banco antigo (tentativa %d): %v", i+1, err)
		}
		mocks, err := st.ListMocks(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(mocks) != 2 {
			t.Fatalf("os dois exemplos deveriam ter virado mocks: %d", len(mocks))
		}
		found := mocks[0]
		if found.Name != "ver pedido — achado" {
			t.Errorf("o nome deveria dizer de onde veio: %q", found.Name)
		}
		// O caminho sai da URL, sem host e sem query.
		if found.Path != "/pedidos/{{id}}" {
			t.Errorf("caminho = %q", found.Path)
		}
		if found.Method != "GET" || found.Status != 200 || found.DelayMS != 150 {
			t.Errorf("campos não vieram: %+v", found)
		}
		if len(found.Headers) != 1 || found.Headers[0].Key != "X-Total" {
			t.Errorf("headers não vieram: %+v", found.Headers)
		}
		// O exemplo desligado continua desligado, e não some.
		if mocks[1].Enabled {
			t.Errorf("o exemplo desligado deveria ter chegado desligado: %+v", mocks[1])
		}

		// A coluna sai: duas fontes para a mesma coisa é o que se quer evitar.
		cols, err := st.columnsOf(ctx, "requests")
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(cols, "examples") {
			t.Error("a coluna examples deveria ter sido removida")
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// Banco novo nasce com permissão 0600 (incl. WAL/SHM); banco existente preserva suas permissões.
func TestNewDatabaseHasPrivatePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permissões de arquivo do Unix")
	}
	path := filepath.Join(t.TempDir(), "novo.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	// Uma escrita, para o WAL existir.
	newCollection(t, st)

	for _, suffix := range []string{"", "-wal", "-shm"} {
		info, err := os.Stat(path + suffix)
		if err != nil {
			t.Fatalf("%s: %v", suffix, err)
		}
		if m := info.Mode().Perm(); m != 0o600 {
			t.Errorf("banco%s = %o, quer 600", suffix, m)
		}
	}

	existing := filepath.Join(t.TempDir(), "antigo.db")
	if err := os.WriteFile(existing, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	st2, err := Open(existing)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st2.Close() })
	info, err := os.Stat(existing)
	if err != nil {
		t.Fatal(err)
	}
	if m := info.Mode().Perm(); m != 0o644 {
		t.Errorf("banco que já existia = %o, deveria continuar 644", m)
	}
}

func TestMoveReordersSiblingsAndRoot(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	nameOrder := func(parentID *string) []string {
		t.Helper()
		folders, err := st.ListFolders(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		reqs, err := st.ListRequests(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		tree := collection.BuildTree(folders, reqs)
		var nodes []*collection.TreeNode
		if parentID == nil {
			nodes = tree
		} else {
			for _, n := range tree {
				if n.Type == "folder" && n.ID == *parentID {
					nodes = n.Children
					break
				}
			}
		}
		names := make([]string, 0, len(nodes))
		for _, n := range nodes {
			names = append(names, n.Name)
		}
		return names
	}

	createReq := func(folderID *string, name string, pos int) *collection.Request {
		t.Helper()
		r := &collection.Request{CollectionID: c.ID, FolderID: folderID, Name: name, Method: "GET", URL: "https://ex", Position: pos}
		if err := st.CreateRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
		return r
	}

	folderA := newFolder(t, st, c.ID, nil, "PastaA")
	sub := newFolder(t, st, c.ID, &folderA.ID, "Sub")
	r1 := createReq(&folderA.ID, "R1", 0)
	r2 := createReq(&folderA.ID, "R2", 0)
	r3 := createReq(&folderA.ID, "R3", 0)
	rSub := createReq(&sub.ID, "RSub", 0)

	// Reordena requisições dentro da mesma pasta (última -> primeira, antes de R1).
	if err := st.MoveRequest(ctx, r3.ID, &folderA.ID, 2); err != nil {
		t.Fatal(err)
	}
	if got, want := nameOrder(&folderA.ID), []string{"Sub", "R3", "R1", "R2"}; !slices.Equal(got, want) {
		t.Fatalf("ordem após mover R3 para pos 2 = %v, quer %v", got, want)
	}

	// Mistura pasta e requisição: R3 vai para antes de Sub (pos 1).
	if err := st.MoveRequest(ctx, r3.ID, &folderA.ID, 1); err != nil {
		t.Fatal(err)
	}
	if got, want := nameOrder(&folderA.ID), []string{"R3", "Sub", "R1", "R2"}; !slices.Equal(got, want) {
		t.Fatalf("ordem após mover R3 para pos 1 = %v, quer %v", got, want)
	}

	// Primeira -> última.
	if err := st.MoveRequest(ctx, r3.ID, &folderA.ID, 4); err != nil {
		t.Fatal(err)
	}
	if got, want := nameOrder(&folderA.ID), []string{"Sub", "R1", "R2", "R3"}; !slices.Equal(got, want) {
		t.Fatalf("ordem após mover R3 para pos 4 = %v, quer %v", got, want)
	}

	// Mover de subpasta para a raiz no início e no fim.
	if err := st.MoveRequest(ctx, rSub.ID, nil, 1); err != nil {
		t.Fatal(err)
	}
	if moved, err := st.GetRequest(ctx, rSub.ID); err != nil || moved.FolderID != nil {
		t.Fatalf("RSub deveria estar na raiz: %+v (%v)", moved, err)
	}
	if got, want := nameOrder(nil), []string{"RSub", "PastaA"}; !slices.Equal(got, want) {
		t.Fatalf("raiz após mover RSub para início = %v, quer %v", got, want)
	}

	if err := st.MoveFolder(ctx, sub.ID, nil, 1); err != nil {
		t.Fatal(err)
	}
	if moved, err := st.GetFolder(ctx, sub.ID); err != nil || moved.ParentID != nil {
		t.Fatalf("Sub deveria estar na raiz: %+v (%v)", moved, err)
	}
	if got, want := nameOrder(nil), []string{"Sub", "RSub", "PastaA"}; !slices.Equal(got, want) {
		t.Fatalf("raiz após mover Sub para início = %v, quer %v", got, want)
	}

	// Cura posições empatadas (todas iguais a 1) dentro de uma pasta.
	tied := newFolder(t, st, c.ID, nil, "Empate")
	eA := createReq(&tied.ID, "A", 1)
	eB := createReq(&tied.ID, "B", 1)
	eC := createReq(&tied.ID, "C", 1)
	if err := st.MoveRequest(ctx, eC.ID, &tied.ID, 1); err != nil {
		t.Fatal(err)
	}
	if got, want := nameOrder(&tied.ID), []string{"C", "A", "B"}; !slices.Equal(got, want) {
		t.Fatalf("ordem após desempatar = %v, quer %v (ids=%s,%s,%s)", got, want, eA.ID, eB.ID, eC.ID)
	}

	// Pasta vazia preserva posição explícita.
	empty := newFolder(t, st, c.ID, nil, "Vazia")
	if err := st.MoveRequest(ctx, r1.ID, &empty.ID, 7); err != nil {
		t.Fatal(err)
	}
	if moved, _ := st.GetRequest(ctx, r1.ID); moved.Position != 7 {
		t.Fatalf("pasta vazia: position = %d, quer 7", moved.Position)
	}
	_ = r2
}
