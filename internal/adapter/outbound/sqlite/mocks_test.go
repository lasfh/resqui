package sqlite

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

// Traz só mocks com código habilitados, evitando carregar corpos grandes de mocks fixos.
func TestListMockSourcesOnlyEnabledCodeMocks(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := t.Context()
	col := &collection.Collection{Name: "Loja"}
	if err := st.CreateCollection(ctx, col); err != nil {
		t.Fatal(err)
	}
	create := func(m mock.Mock) string {
		t.Helper()
		m.CollectionID = col.ID
		if err := st.CreateMock(ctx, &m); err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	second := create(mock.Mock{Name: "b", Method: "POST", Path: "/b", Kind: mock.MockKindCode, Code: "function handle(){}", Enabled: true, Position: 2})
	create(mock.Mock{Name: "fixo", Method: "GET", Path: "/f", Body: strings.Repeat("x", 1<<20), Enabled: true, Position: 1})
	create(mock.Mock{Name: "desligado", Method: "GET", Path: "/d", Kind: mock.MockKindCode, Code: "x", Enabled: false, Position: 1})
	first := create(mock.Mock{Name: "a", Method: "GET", Path: "/a/{{id}}", Kind: mock.MockKindCode, Code: "function handle(){ return {} }", Enabled: true, Position: 1})

	sources, err := st.ListMockSources(ctx, col.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []mock.MockSource{
		{ID: first, Method: "GET", Path: "/a/{{id}}", Code: "function handle(){ return {} }"},
		{ID: second, Method: "POST", Path: "/b", Code: "function handle(){}"},
	}
	if len(sources) != len(want) {
		t.Fatalf("fontes = %+v", sources)
	}
	for i := range want {
		if sources[i] != want[i] {
			t.Errorf("fonte %d = %+v, quer %+v", i, sources[i], want[i])
		}
	}
	if empty, err := st.ListMockSources(ctx, "nao-existe"); err != nil || empty == nil || len(empty) != 0 {
		t.Errorf("coleção sem mocks = %v, %v", empty, err)
	}
}

func TestMockNamesUniqueAndRequired(t *testing.T) {
	t.Parallel()

	st, err := Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := t.Context()

	col1 := &collection.Collection{Name: "Loja"}
	col2 := &collection.Collection{Name: "Outra"}
	if err := st.CreateCollection(ctx, col1); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateCollection(ctx, col2); err != nil {
		t.Fatal(err)
	}

	if err := st.CreateMock(ctx, &mock.Mock{CollectionID: col1.ID, Name: "   ", Method: "GET", Path: "/a"}); err == nil {
		t.Fatal("CreateMock aceitou nome vazio")
	}

	m1 := &mock.Mock{CollectionID: col1.ID, Name: "  listar  ", Method: "GET", Path: "/a"}
	m2 := &mock.Mock{CollectionID: col1.ID, Name: "detalhe", Method: "GET", Path: "/a/{{id}}"}
	if err := st.CreateMock(ctx, m1); err != nil {
		t.Fatal(err)
	}
	if m1.Name != "listar" {
		t.Errorf("Name após CreateMock = %q, quer %q", m1.Name, "listar")
	}
	if err := st.CreateMock(ctx, m2); err != nil {
		t.Fatal(err)
	}

	if err := st.CreateMock(ctx, &mock.Mock{CollectionID: col1.ID, Name: " listar ", Method: "GET", Path: "/b"}); !errors.Is(err, mock.ErrMockConflict) {
		t.Errorf("CreateMock duplicado = %v, quer ErrMockConflict", err)
	}

	// Mesmo nome em outra coleção é permitido.
	if err := st.CreateMock(ctx, &mock.Mock{CollectionID: col2.ID, Name: "listar", Method: "GET", Path: "/a"}); err != nil {
		t.Errorf("mesmo nome em outra coleção falhou: %v", err)
	}

	// UpdateMock mantendo o próprio nome funciona; trocando para nome de outro mock recusa.
	m1.Path = "/a2"
	if err := st.UpdateMock(ctx, m1); err != nil {
		t.Errorf("UpdateMock mantendo o próprio nome falhou: %v", err)
	}
	m1.Name = " detalhe "
	if err := st.UpdateMock(ctx, m1); !errors.Is(err, mock.ErrMockConflict) {
		t.Errorf("UpdateMock duplicado = %v, quer ErrMockConflict", err)
	}

	// ImportCollection também recusa nomes repetidos.
	imp := &transfer.Import{
		Collection: &collection.Collection{Name: "Importada"},
		Mocks: []mock.Mock{
			{Name: "dup", Method: "GET", Path: "/1"},
			{Name: " dup ", Method: "GET", Path: "/2"},
		},
	}
	if _, err := st.ImportCollection(ctx, imp); !errors.Is(err, mock.ErrMockConflict) {
		t.Errorf("ImportCollection duplicado = %v, quer ErrMockConflict", err)
	}
}

func TestMigrateDuplicateAndEmptyMockNames(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "legado.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	const when = "2026-01-01T00:00:00Z"
	if _, err := db.Exec(`
		CREATE TABLE collections (id TEXT PRIMARY KEY, name TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		CREATE TABLE mocks (
			id TEXT PRIMARY KEY,
			collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
			name TEXT NOT NULL DEFAULT '',
			method TEXT NOT NULL DEFAULT 'GET',
			path TEXT NOT NULL DEFAULT '/',
			status INTEGER NOT NULL DEFAULT 200,
			headers TEXT NOT NULL DEFAULT '[]',
			body TEXT NOT NULL DEFAULT '',
			content_type TEXT NOT NULL DEFAULT 'application/json',
			delay_ms INTEGER NOT NULL DEFAULT 0,
			kind TEXT NOT NULL DEFAULT '',
			code TEXT NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			position INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
		INSERT INTO collections (id, name, created_at, updated_at) VALUES ('c1', 'API', ?1, ?1);
		INSERT INTO mocks (id, collection_id, name, method, path, position, created_at, updated_at) VALUES
			('m1', 'c1', 'Novo mock', 'GET', '/a', 1, ?1, ?1),
			('m2', 'c1', 'Novo mock', 'GET', '/b', 2, ?1, ?1),
			('m3', 'c1', '   ', 'POST', '/c', 3, ?1, ?1);
	`, when); err != nil {
		_ = db.Close()
		t.Fatalf("semear banco legado: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Abre duas vezes para validar idempotência da migração.
	for attempt := range 2 {
		st, err := Open(path)
		if err != nil {
			t.Fatalf("Open tentativa %d: %v", attempt+1, err)
		}
		list, err := st.ListMocks(ctx, "c1")
		if err != nil {
			_ = st.Close()
			t.Fatal(err)
		}
		want := []string{"Novo mock", "Novo mock 2", "POST /c"}
		if len(list) != len(want) {
			_ = st.Close()
			t.Fatalf("tentativa %d: got %d mocks, quer %d", attempt+1, len(list), len(want))
		}
		for i, name := range want {
			if list[i].Name != name {
				t.Errorf("tentativa %d: mock[%d].Name = %q, quer %q", attempt+1, i, list[i].Name, name)
			}
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
