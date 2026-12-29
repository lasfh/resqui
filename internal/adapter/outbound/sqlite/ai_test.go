package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	sqlite "modernc.org/sqlite"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

// Testes de configuração da IA e mocks com código; todas as chaves são fictícias.

func TestAISettingsDefaultWhenEmpty(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	cfg, err := st.GetAISettings(ctx)
	if err != nil || cfg != ai.DefaultAISettings() {
		t.Fatalf("GetAISettings = %+v, %v", cfg, err)
	}
	key, err := st.ReadAIKey(ctx)
	if err != nil || key != "" {
		t.Fatalf("ReadAIKey sem chave = %q, %v", key, err)
	}
}

func TestAISettingsSaveAndRejectInvalid(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	want := ai.AISettings{Model: "claude-sonnet-5-5", Effort: ai.AIEffortHigh}
	if _, err := st.SaveAISettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, err := st.GetAISettings(ctx); err != nil || got != want {
		t.Fatalf("depois de gravar = %+v, %v", got, err)
	}
	// Gravar de novo troca a linha única, não cria outra.
	want.Effort = ai.AIEffortLow
	if _, err := st.SaveAISettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.GetAISettings(ctx); got != want {
		t.Fatalf("depois de regravar = %+v", got)
	}
	if _, err := st.SaveAISettings(ctx, ai.AISettings{Model: "Modelo Ruim", Effort: "medium"}); err == nil {
		t.Error("modelo fora da forma foi gravado")
	}
	if got, _ := st.GetAISettings(ctx); got != want {
		t.Errorf("a recusa mexeu no que estava gravado: %+v", got)
	}
}

func TestAIKeyWriteOnlyInSettings(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	const key = "sk-ant-inventada-para-o-teste-0001"
	if err := st.SaveAIKey(ctx, key); err != nil {
		t.Fatal(err)
	}
	if got, err := st.ReadAIKey(ctx); err != nil || got != key {
		t.Fatalf("ReadAIKey = %q, %v", got, err)
	}
	// A configuração não traz a chave junto.
	cfg, _ := st.GetAISettings(ctx)
	if strings.Contains(cfg.Model+cfg.Effort, key) {
		t.Error("a configuração trouxe a chave")
	}
	// Chave fora da forma é recusada sem repetir o valor, e a anterior fica.
	err := st.SaveAIKey(ctx, "chave com espaço inventada")
	if err == nil || strings.Contains(err.Error(), "inventada") {
		t.Errorf("recusa = %v", err)
	}
	if got, _ := st.ReadAIKey(ctx); got != key {
		t.Errorf("a recusa trocou a chave: %q", got)
	}
	if err := st.DeleteAIKey(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.ReadAIKey(ctx); got != "" {
		t.Errorf("depois de apagar = %q", got)
	}
	// Apagar de novo não é erro.
	if err := st.DeleteAIKey(ctx); err != nil {
		t.Errorf("apagar sem chave = %v", err)
	}
}

func TestCodeMockRoundTrip(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	col := createCollection(t, st, "Loja")
	m := &mock.Mock{CollectionID: col, Name: "listar", Method: "GET", Path: "/produtos",
		Kind: mock.MockKindCode, Code: "function handle(req, ctx) { return {body: ctx.state.produtos} }", Enabled: true}
	if err := st.CreateMock(ctx, m); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetMock(ctx, m.ID)
	if err != nil || got.Kind != mock.MockKindCode || got.Code != m.Code {
		t.Fatalf("GetMock = %+v, %v", got, err)
	}

	// Virar resposta fixa leva o código embora (mock.Mock.Sanitized).
	got.Kind = ""
	if err := st.UpdateMock(ctx, got); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListMocks(ctx, col)
	if err != nil || len(list) != 1 || list[0].Kind != "" || list[0].Code != "" {
		t.Fatalf("ListMocks = %+v, %v", list, err)
	}

	// O banco recusa o que o servidor não saberia servir.
	bad := []*mock.Mock{
		{CollectionID: col, Kind: "script"},
		{CollectionID: col, Kind: mock.MockKindCode, Code: strings.Repeat("a", mock.MaxMockCodeBytes+1)},
	}
	for _, r := range bad {
		if err := st.CreateMock(ctx, r); err == nil {
			t.Errorf("CreateMock aceitou %q com %d bytes", r.Kind, len(r.Code))
		}
	}
	list[0].Kind = "outro"
	if err := st.UpdateMock(ctx, list[0]); err == nil {
		t.Error("UpdateMock aceitou tipo desconhecido")
	}
}

func TestMockSeedInConfig(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	col := createCollection(t, st, "Loja")
	cfg, err := st.GetMockConfig(ctx, col)
	if err != nil || cfg.Seed != "" {
		t.Fatalf("sem configuração: %+v, %v", cfg, err)
	}
	cfg.Seed = `{"produtos":[]}`
	if err := st.SaveMockConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetMockConfig(ctx, col)
	if err != nil || got.Seed != cfg.Seed {
		t.Fatalf("GetMockConfig = %+v, %v", got, err)
	}
	// A visão geral não carrega o estado inicial.
	list, err := st.ListMockConfigs(ctx)
	if err != nil || len(list) != 1 || list[0].Seed != "" {
		t.Fatalf("ListMockConfigs = %+v, %v", list, err)
	}
	got.Seed = "[1,2]"
	if err := st.SaveMockConfig(ctx, got); err == nil {
		t.Error("estado inicial que não é objeto foi gravado")
	}
	if after, _ := st.GetMockConfig(ctx, col); after.Seed != cfg.Seed {
		t.Errorf("a recusa mexeu no estado inicial: %q", after.Seed)
	}
}

func TestImportSavesCodeAndSeed(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	// Uma coleção que já reservou a porta padrão: a importada fica com a
	// seguinte, como GetMockConfig sugeriria.
	other := createCollection(t, st, "Outra")
	if err := st.SaveMockConfig(ctx, mock.MockConfig{CollectionID: other, Port: mock.DefaultMockConfig().Port}); err != nil {
		t.Fatal(err)
	}

	imp := &transfer.Import{
		Collection: &collection.Collection{Name: "Importada"},
		Mocks: []mock.Mock{{Name: "criar", Method: "POST", Path: "/produtos",
			Kind: mock.MockKindCode, Code: "function handle(){ return {status: 201} }", Enabled: true}},
		MockSeed: `{"produtos":[]}`,
	}
	if _, err := st.ImportCollection(ctx, imp); err != nil {
		t.Fatal(err)
	}
	col := imp.Collection.ID
	mocks, err := st.ListMocks(ctx, col)
	if err != nil || len(mocks) != 1 || !mocks[0].IsCode() || mocks[0].Code == "" {
		t.Fatalf("mocks importados = %+v, %v", mocks, err)
	}
	cfg, err := st.GetMockConfig(ctx, col)
	if err != nil || cfg.Seed != imp.MockSeed || cfg.Enabled || cfg.Port != mock.DefaultMockConfig().Port+1 {
		t.Fatalf("configuração importada = %+v, %v", cfg, err)
	}

	// Sem estado inicial, a importação não cria configuração de mock.
	without := &transfer.Import{Collection: &collection.Collection{Name: "Sem estado"}}
	if _, err := st.ImportCollection(ctx, without); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mock_servers WHERE collection_id = ?`, without.Collection.ID).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("linhas de mock_servers da coleção sem estado = %d, %v", rows, err)
	}
}

// Recusa a importação inteira se a soma de código exceder mock.MaxMockCodeTotalBytes.
func TestImportRejectsCodeAboveCollectionCap(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	big := strings.Repeat("a", mock.MaxMockCodeBytes)
	var mocks []mock.Mock
	for i := range mock.MaxMockCodeTotalBytes/mock.MaxMockCodeBytes + 1 {
		mocks = append(mocks, mock.Mock{Name: fmt.Sprintf("m-%d", i), Kind: mock.MockKindCode, Code: big})
	}
	imp := &transfer.Import{Collection: &collection.Collection{Name: "Pesada"}, Mocks: mocks}
	if _, err := st.ImportCollection(ctx, imp); err == nil {
		t.Fatal("importação acima do teto da coleção foi gravada")
	}
	cols, err := st.ListCollections(ctx)
	if err != nil || len(cols) != 0 {
		t.Errorf("sobrou coleção da importação recusada: %+v, %v", cols, err)
	}
	bad := &transfer.Import{Collection: &collection.Collection{Name: "Estado ruim"}, MockSeed: "[]"}
	if _, err := st.ImportCollection(ctx, bad); err == nil {
		t.Error("importação com estado inicial que não é objeto foi gravada")
	}
}

func TestDatabaseBeforeCodeMocksMigratesWithoutLoss(t *testing.T) {
	ctx := t.Context()
	prevSchema, err := os.ReadFile(filepath.Join("testdata", "schema_antes_dos_mocks_com_codigo.sql"))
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
		INSERT INTO collections (id, name, created_at, updated_at) VALUES ('c1', 'API', ?1, ?1);
		INSERT INTO mocks (id, collection_id, name, method, path, status, body, created_at, updated_at) VALUES
			('m1', 'c1', 'achado', 'GET', '/pedidos/{{id}}', 200, '{"id":1}', ?1, ?1);
		INSERT INTO mock_servers (collection_id, enabled, port, updated_at) VALUES ('c1', 1, 18081, ?1);
	`, when); err != nil {
		t.Fatalf("semear banco anterior: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	expected := map[string][]string{
		"mocks":          {"kind", "code"},
		"mock_servers":   {"seed"},
		"ai_settings":    {"id", "model", "effort", "updated_at"},
		"ai_credentials": {"id", "api_key", "updated_at"},
	}
	for i := range 2 {
		st, err := Open(path)
		if err != nil {
			t.Fatalf("abrir (vez %d): %v", i+1, err)
		}
		for table, cols := range expected {
			has, err := st.columnsOf(ctx, table)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range cols {
				if !slices.Contains(has, c) {
					t.Errorf("vez %d: %s sem a coluna %s (tem %v)", i+1, table, c, has)
				}
			}
		}
		m, err := st.GetMock(ctx, "m1")
		if err != nil || m.Body != `{"id":1}` || m.Path != "/pedidos/{{id}}" {
			t.Fatalf("vez %d: mock antigo = %+v, %v", i+1, m, err)
		}
		cfg, err := st.GetMockConfig(ctx, "c1")
		if err != nil || !cfg.Enabled || cfg.Port != 18081 {
			t.Fatalf("vez %d: configuração antiga = %+v, %v", i+1, cfg, err)
		}
		if aiCfg, err := st.GetAISettings(ctx); err != nil || aiCfg != ai.DefaultAISettings() {
			t.Errorf("vez %d: configuração da IA = %+v, %v", i+1, aiCfg, err)
		}
		if i == 0 {
			// O mock antigo é de resposta fixa, e a coleção não tem estado inicial.
			if m.Kind != "" || m.Code != "" || cfg.Seed != "" {
				t.Errorf("campos novos preenchidos num banco antigo: %+v, %+v", m, cfg)
			}
			// O que se grava nas colunas novas atravessa a segunda abertura.
			m.Kind, m.Code = mock.MockKindCode, "function handle(){}"
			if err := st.UpdateMock(ctx, m); err != nil {
				t.Fatal(err)
			}
			cfg.Seed = `{"a":1}`
			if err := st.SaveMockConfig(ctx, cfg); err != nil {
				t.Fatal(err)
			}
		} else {
			if !m.IsCode() || cfg.Seed != `{"a":1}` {
				t.Errorf("a segunda abertura perdeu o que foi gravado: %+v, %+v", m, cfg)
			}
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// Remover ou trocar a chave não pode deixar bytes antigos no banco nem no WAL.
func TestDeletedOrReplacedKeyIsScrubbedFromFile(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(context.Context, *Repository) error
	}{
		{"removida", func(ctx context.Context, s *Repository) error { return s.DeleteAIKey(ctx) }},
		{"trocada", func(ctx context.Context, s *Repository) error {
			return s.SaveAIKey(ctx, "sk-ant-api03-OUTRA-chave-inventada-de-tamanho-diferente-0000")
		}},
	}
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "resqui.db")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			// Outras escritas antes e depois, para a chave não ficar sozinha
			// numa página que só ela usa.
			if _, err := s.SaveAISettings(ctx, ai.DefaultAISettings()); err != nil {
				t.Fatal(err)
			}
			key := "sk-ant-api03-INVENTADA-PARA-O-TESTE-DO-ARQUIVO-9z8y7x"
			if err := s.SaveAIKey(ctx, key); err != nil {
				t.Fatal(err)
			}
			if err := cs.mutate(ctx, s); err != nil {
				t.Fatal(err)
			}
			if _, err := s.SaveAISettings(ctx, ai.DefaultAISettings()); err != nil {
				t.Fatal(err)
			}
			find := func() []string {
				var where []string
				for _, name := range []string{"resqui.db", "resqui.db-wal"} {
					b, err := os.ReadFile(filepath.Join(dir, name))
					if err == nil && strings.Contains(string(b), key[13:]) {
						where = append(where, name)
					}
				}
				return where
			}
			if where := find(); len(where) > 0 {
				t.Errorf("com o banco aberto, a chave antiga está em %v", where)
			}
			// O secure_delete volta ao que era: as outras escritas não pagam
			// por ele.
			var secure int
			if err := s.db.QueryRowContext(ctx, `PRAGMA secure_delete`).Scan(&secure); err != nil || secure != 0 {
				t.Errorf("secure_delete depois = %d, %v", secure, err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if where := find(); len(where) > 0 {
				t.Errorf("com o banco fechado, a chave antiga está em %v", where)
			}
		})
	}
}

// O SQLite interpreta PRAGMA secure_delete = 2 como booleano (ON); restaurar
// precisa usar o nome FAST para preservar o modo exato.
func TestSecureDeleteRestoresExactValue(t *testing.T) {
	cases := []struct {
		name  string
		value int
	}{{"OFF", 0}, {"ON", 1}, {"FAST", 2}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newStore(t)
			ctx := t.Context()
			// O banco tem uma conexão só: o pragma vale para a que a escrita
			// da chave vai usar.
			if _, err := s.db.ExecContext(ctx, `PRAGMA secure_delete = `+c.name); err != nil {
				t.Fatal(err)
			}
			read := func() int {
				t.Helper()
				var v int
				if err := s.db.QueryRowContext(ctx, `PRAGMA secure_delete`).Scan(&v); err != nil {
					t.Fatal(err)
				}
				return v
			}
			if v := read(); v != c.value {
				t.Fatalf("o SQLite não aceitou %s: secure_delete = %d", c.name, v)
			}
			if err := s.SaveAIKey(ctx, "sk-ant-api03-INVENTADA-PARA-O-PRAGMA-0000"); err != nil {
				t.Fatal(err)
			}
			if v := read(); v != c.value {
				t.Errorf("depois de salvar a chave, secure_delete = %d, quer %d", v, c.value)
			}
			if err := s.DeleteAIKey(ctx); err != nil {
				t.Fatal(err)
			}
			if v := read(); v != c.value {
				t.Errorf("depois de apagar a chave, secure_delete = %d, quer %d", v, c.value)
			}
		})
	}
}

// cancelOnWrite guarda o cancel que a função SQL teste_cancelar_escrita
// chama. Um gatilho do teste roda essa função no meio da escrita da chave: é
// o jeito de cancelar o ctx exatamente durante ela, sem depender de tempo.
var cancelOnWrite struct {
	sync.Mutex
	cancel context.CancelFunc
}

// init registra a função SQL teste_cancelar_escrita, que cancela o contexto
// guardado em cancelOnWrite.
func init() {
	// Vale para as conexões abertas depois daqui: todas as dos testes.
	sqlite.MustRegisterScalarFunction("teste_cancelar_escrita", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		cancelOnWrite.Lock()
		defer cancelOnWrite.Unlock()
		if cancelOnWrite.cancel != nil {
			cancelOnWrite.cancel()
		}
		return int64(0), nil
	})
}

// Mesmo com ctx cancelado durante a escrita (erro do driver após commit),
// o checkpoint precisa rodar para não deixar a chave antiga no arquivo.
func TestKeyIsScrubbedWhenContextCanceledDuringWrite(t *testing.T) {
	cases := []struct {
		name, trigger string
		mutate        func(context.Context, *Repository) error
	}{
		{"removida", "BEFORE DELETE", func(ctx context.Context, s *Repository) error { return s.DeleteAIKey(ctx) }},
		{"trocada", "BEFORE INSERT", func(ctx context.Context, s *Repository) error {
			return s.SaveAIKey(ctx, "sk-ant-api03-OUTRA-inventada-para-o-cancelamento-0000")
		}},
	}
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			// O cancelamento interrompe a escrita só se chegar antes do fim
			// dela; quando chega, a escrita não valeu e não há o que conferir.
			// Tenta de novo até a escrita valer com o ctx já cancelado.
			for attempt := 1; attempt <= 20; attempt++ {
				if cancelAndCheck(t, cs.trigger, cs.mutate) {
					return
				}
			}
			t.Skip("a escrita foi interrompida em todas as tentativas")
		})
	}
}

// cancelAndCheck faz uma tentativa: diz se a escrita valeu (e então
// conferiu o arquivo e o secure_delete).
func cancelAndCheck(t *testing.T, trigger string, mutate func(context.Context, *Repository) error) bool {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	bg := t.Context()
	if _, err := s.SaveAISettings(bg, ai.DefaultAISettings()); err != nil {
		t.Fatal(err)
	}
	key := "sk-ant-api03-INVENTADA-PARA-O-CANCELAMENTO-NA-ESCRITA-5t6y"
	if err := s.SaveAIKey(bg, key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(bg, `PRAGMA secure_delete = FAST`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(bg, `CREATE TEMP TRIGGER cancelar_na_escrita `+trigger+
		` ON ai_credentials BEGIN SELECT teste_cancelar_escrita(); END`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	cancelOnWrite.Lock()
	cancelOnWrite.cancel = cancel
	cancelOnWrite.Unlock()
	mutateErr := mutate(ctx, s)
	cancelOnWrite.Lock()
	cancelOnWrite.cancel = nil
	cancelOnWrite.Unlock()
	if ctx.Err() == nil {
		t.Fatalf("o gatilho não cancelou o ctx (err = %v)", mutateErr)
	}
	saved, readErr := s.ReadAIKey(bg)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if saved == key {
		return false
	}
	for _, name := range []string{"resqui.db", "resqui.db-wal"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err == nil && strings.Contains(string(b), key[13:]) {
			t.Errorf("a escrita valeu (erro devolvido: %v), e a chave antiga ficou em %s", mutateErr, name)
		}
	}
	var v int
	if err := s.db.QueryRowContext(bg, `PRAGMA secure_delete`).Scan(&v); err != nil || v != 2 {
		t.Errorf("secure_delete depois = %d, %v; quer 2 (FAST)", v, err)
	}
	return true
}
