package sqlite

import (
	"path/filepath"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/mock"
)

// createCollection cria uma coleção com o nome dado e devolve o id dela.
func createCollection(t *testing.T, st *Repository, name string) string {
	t.Helper()
	c := &collection.Collection{Name: name}
	if err := st.CreateCollection(t.Context(), c); err != nil {
		t.Fatalf("criar coleção: %v", err)
	}
	return c.ID
}

func TestMockConfigByCollection(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	a := createCollection(t, st, "Pedidos")
	b := createCollection(t, st, "Clientes")

	// Uma coleção sem mock configurado começa com a porta padrão.
	cfg, err := st.GetMockConfig(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Enabled || cfg.Port != mock.DefaultMockConfig().Port {
		t.Fatalf("configuração inicial inesperada: %+v", cfg)
	}

	cfg.Enabled = true
	if err := st.SaveMockConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	// A segunda coleção não herda a porta da primeira: a sugestão é a próxima
	// livre, senão ligar o segundo mock esbarraria no primeiro.
	other, err := st.GetMockConfig(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if other.Port != cfg.Port+1 {
		t.Errorf("porta sugerida = %d, queria %d", other.Port, cfg.Port+1)
	}
	other.Enabled = true
	if err := st.SaveMockConfig(ctx, other); err != nil {
		t.Fatal(err)
	}

	list, err := st.ListMockConfigs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Port >= list[1].Port {
		t.Fatalf("a lista devia trazer as duas, por porta: %+v", list)
	}

	// A configuração cai junto com a coleção, em vez de virar linha órfã.
	if err := st.DeleteCollection(ctx, a); err != nil {
		t.Fatal(err)
	}
	list, err = st.ListMockConfigs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].CollectionID != b {
		t.Errorf("sobrou configuração da coleção removida: %+v", list)
	}
}

func TestMockConfigRequiresCollection(t *testing.T) {
	st := newStore(t)
	if err := st.SaveMockConfig(t.Context(), mock.MockConfig{Port: 8081}); err == nil {
		t.Error("uma configuração de mock sem coleção não devia ser gravada")
	}
}

func TestMigrateSingleMockToCollection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "antigo.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("abrir: %v", err)
	}
	ctx := t.Context()
	collectionID := createCollection(t, st, "Pedidos")

	// Desfaz a migração para reproduzir o banco de antes: a linha antiga volta,
	// e a nova sai.
	if _, err := st.db.ExecContext(ctx, `
		INSERT INTO ui_state (key, value, updated_at) VALUES ('mock', ?, '2026-01-01T00:00:00Z')`,
		`{"enabled":true,"collectionId":"`+collectionID+`","port":9123}`); err != nil {
		t.Fatalf("plantar a configuração antiga: %v", err)
	}
	if _, err := st.db.ExecContext(ctx, `DELETE FROM mock_servers`); err != nil {
		t.Fatalf("limpar a tabela nova: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("fechar: %v", err)
	}

	st, err = Open(path)
	if err != nil {
		t.Fatalf("reabrir: %v", err)
	}
	defer st.Close()

	cfg, err := st.GetMockConfig(ctx, collectionID)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled || cfg.Port != 9123 {
		t.Errorf("o mock ligado devia sobreviver à migração: %+v", cfg)
	}

	// E a chave antiga some, senão a migração se repetiria a cada abertura,
	// ressuscitando o mock que o usuário desligou depois.
	var remaining int
	if err := st.db.QueryRowContext(ctx,
		`SELECT count(*) FROM ui_state WHERE key = 'mock'`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Error("a chave antiga devia ter sido apagada")
	}
}
