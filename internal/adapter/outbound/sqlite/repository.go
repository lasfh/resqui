// Package sqlite implementa a persistência em SQLite do Resqui usando o driver
// em Go puro. OpenContext inicializa conexão, pragmas, migrações de schema e
// limpeza de arquivos órfãos; os stores por domínio compartilham o mesmo handle.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"

	_ "modernc.org/sqlite"
)

// Repository encapsula a conexão com o banco SQLite e o diretório adjacente de arquivos.
type Repository struct {
	db *sql.DB
	// path é o caminho do arquivo do banco, usado para derivar a pasta de arquivos enviados.
	path string
}

// Open abre (ou cria) o banco SQLite em path usando context.Background().
// Prefira OpenContext quando houver um contexto do chamador disponível.
func Open(path string) (*Repository, error) {
	return OpenContext(context.Background(), path)
}

// OpenContext abre (ou cria) o banco SQLite em path, aplica as migrações de
// schema e limpa arquivos enviados órfãos usando ctx.
func OpenContext(ctx context.Context, path string) (*Repository, error) {
	if err := createPrivateFile(path); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, i18n.Errorf("abrir banco: %w", err)
	}
	// O driver SQLite serializa escritas; manter uma única conexão aberta evita
	// erros "database is locked" sob modo WAL.
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, i18n.Errorf("conectar ao banco: %w", err)
	}
	s := &Repository{db: db, path: path}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.CleanOrphanFiles(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// createPrivateFile cria o arquivo de um banco novo legível só pelo dono.
//
// O banco guarda tokens, senhas e corpos de resposta em texto claro. Deixado
// para o SQLite criar, ele nasceria com o que a umask permitisse — em geral,
// legível por qualquer usuário da máquina. Os arquivos de WAL acompanham as
// permissões do banco, então fechar este fecha os três. Um banco que já existe
// não é tocado: as permissões dele são escolha de quem o pôs ali.
func createPrivateFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return i18n.Errorf("criar banco: %w", err)
	}
	return f.Close()
}

// Close encerra a conexão.
func (s *Repository) Close() error { return s.db.Close() }

// schema cria as tabelas e os índices. Roda em toda abertura, e cada comando
// só cria o que falta (IF NOT EXISTS): a tabela que já existe não ganha por
// aqui a coluna nova, que entra por migrations.
const schema = `
CREATE TABLE IF NOT EXISTS collections (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    auth        TEXT NOT NULL DEFAULT '{"type":"none"}',
    headers     TEXT NOT NULL DEFAULT '[]',
    variables   TEXT NOT NULL DEFAULT '[]',
    options     TEXT NOT NULL DEFAULT '{}',
    scripts     TEXT NOT NULL DEFAULT '{}',
    -- origin vazio é a coleção da pessoa; 'mcp', a criada por um agente, em
    -- que scripts e globais ficam fechados até a pessoa confiar nela.
    origin      TEXT NOT NULL DEFAULT '',
    -- source_* é o vínculo com o arquivo de onde a coleção é sincronizada
    -- (collection.CollectionSource); source_key vazio é a coleção comum.
    source_key       TEXT NOT NULL DEFAULT '',
    source_path      TEXT NOT NULL DEFAULT '',
    source_hash      TEXT NOT NULL DEFAULT '',
    source_synced_at TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS folders (
    id            TEXT PRIMARY KEY,
    collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    parent_id     TEXT REFERENCES folders(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    description   TEXT NOT NULL DEFAULT '',
    headers       TEXT NOT NULL DEFAULT '[]',
    -- auth nasce herdando: é como toda pasta se comportava antes de poder ter
    -- a sua, e um padrão none cortaria a autenticação da coleção.
    auth          TEXT NOT NULL DEFAULT '{"type":"inherit"}',
    scripts       TEXT NOT NULL DEFAULT '{}',
    position      INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_folders_collection ON folders(collection_id);
CREATE INDEX IF NOT EXISTS idx_folders_parent ON folders(parent_id);

CREATE TABLE IF NOT EXISTS requests (
    id            TEXT PRIMARY KEY,
    collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    folder_id     TEXT REFERENCES folders(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    method        TEXT NOT NULL DEFAULT 'GET',
    url           TEXT NOT NULL DEFAULT '',
    headers       TEXT NOT NULL DEFAULT '[]',
    query         TEXT NOT NULL DEFAULT '[]',
    cookies       TEXT NOT NULL DEFAULT '[]',
    body          TEXT NOT NULL DEFAULT '{"mode":"none"}',
    auth          TEXT NOT NULL DEFAULT '{"type":"inherit"}',
    options       TEXT NOT NULL DEFAULT '{}',
    description   TEXT NOT NULL DEFAULT '',
    path_variables TEXT NOT NULL DEFAULT '[]',
    scripts       TEXT NOT NULL DEFAULT '{}',
    -- saved_examples, e não examples: uma migração antiga consome e apaga a
    -- coluna examples a cada abertura (migrateExamplesToMocks).
    saved_examples TEXT NOT NULL DEFAULT '[]',
    -- source_key é a operação do arquivo de onde a requisição veio, numa
    -- coleção sincronizada (collection.Request.SourceKey).
    source_key    TEXT NOT NULL DEFAULT '',
    -- contract guarda os schemas de resposta do OpenAPI/Swagger em JSON.
    contract      TEXT NOT NULL DEFAULT '',
    position      INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_requests_collection ON requests(collection_id);
CREATE INDEX IF NOT EXISTS idx_requests_folder ON requests(folder_id);

-- source_removed_requests guarda o id de requisições apagadas pela
-- sincronização para restaurá-lo se a operação voltar ao documento (ex.: ao
-- trocar de branch). Desvincular apaga as linhas; apagar a coleção as remove
-- por cascata. removed_at existe apenas para inspeção.
CREATE TABLE IF NOT EXISTS source_removed_requests (
    collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    source_key    TEXT NOT NULL,
    request_id    TEXT NOT NULL,
    removed_at    TEXT NOT NULL,
    PRIMARY KEY (collection_id, source_key)
);

CREATE TABLE IF NOT EXISTS environments (
    id            TEXT PRIMARY KEY,
    collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    variables     TEXT NOT NULL DEFAULT '[]',
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_environments_collection ON environments(collection_id);

-- mocks são as respostas prontas que a coleção serve no lugar da API.
CREATE TABLE IF NOT EXISTS mocks (
    id            TEXT PRIMARY KEY,
    collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    name          TEXT NOT NULL DEFAULT '',
    method        TEXT NOT NULL DEFAULT 'GET',
    path          TEXT NOT NULL DEFAULT '/',
    status        INTEGER NOT NULL DEFAULT 200,
    headers       TEXT NOT NULL DEFAULT '[]',
    body          TEXT NOT NULL DEFAULT '',
    content_type  TEXT NOT NULL DEFAULT 'application/json',
    delay_ms      INTEGER NOT NULL DEFAULT 0,
    -- kind vazio é a resposta fixa das colunas acima; 'code' é o manipulador
    -- em JavaScript (mock.Mock.Kind), executado no subprocesso local mock-worker.
    kind          TEXT NOT NULL DEFAULT '',
    code          TEXT NOT NULL DEFAULT '',
    enabled       INTEGER NOT NULL DEFAULT 1,
    position      INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_mocks_collection ON mocks(collection_id);

-- flows são sequências de requisições da coleção, executadas em ordem, com o
-- que uma responde alimentando as seguintes. Os passos ficam em JSON numa
-- coluna só: são uma lista ordenada que só faz sentido inteira, e uma tabela
-- à parte cobraria uma junção a cada leitura para nunca ser consultada
-- sozinha. O preço é que um passo aponta para uma requisição sem chave
-- estrangeira: apagada ela, o passo fica órfão e o fluxo diz isso ao rodar.
CREATE TABLE IF NOT EXISTS flows (
    id            TEXT PRIMARY KEY,
    collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    name          TEXT NOT NULL DEFAULT '',
    description   TEXT NOT NULL DEFAULT '',
    steps         TEXT NOT NULL DEFAULT '[]',
    position      INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_flows_collection ON flows(collection_id);

-- cookie_jar guarda os cookies que as respostas mandaram guardar, por coleção.
-- A chave é o trio domínio/caminho/nome, a identidade de um cookie no RFC 6265.
CREATE TABLE IF NOT EXISTS cookie_jar (
    collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    domain        TEXT NOT NULL,
    path          TEXT NOT NULL,
    name          TEXT NOT NULL,
    value         TEXT NOT NULL DEFAULT '',
    host_only     INTEGER NOT NULL DEFAULT 0,
    secure        INTEGER NOT NULL DEFAULT 0,
    http_only     INTEGER NOT NULL DEFAULT 0,
    same_site     TEXT NOT NULL DEFAULT '',
    -- expires vazio é cookie de sessão, sem validade combinada.
    expires    TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    PRIMARY KEY (collection_id, domain, path, name)
);

-- ui_state guarda estado da interface em JSON, uma linha por chave.
CREATE TABLE IF NOT EXISTS ui_state (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- mock_servers guarda o servidor mock de cada coleção: uma linha por coleção,
-- porque cada uma serve a sua API na sua porta. A cascata apaga a linha junto
-- com a coleção, para não sobrar configuração órfã apontando para o nada.
CREATE TABLE IF NOT EXISTS mock_servers (
    collection_id TEXT PRIMARY KEY REFERENCES collections(id) ON DELETE CASCADE,
    enabled       INTEGER NOT NULL DEFAULT 0,
    port          INTEGER NOT NULL,
    -- seed é o estado inicial dos mocks com código da coleção, em JSON;
    -- vazio vale {}.
    seed          TEXT NOT NULL DEFAULT '',
    -- proxy_* encaminha para um upstream quando nenhuma rota/serviço casa.
    proxy_enabled INTEGER NOT NULL DEFAULT 0,
    proxy_url     TEXT NOT NULL DEFAULT '',
    updated_at    TEXT NOT NULL
);

-- mock_services são os serviços em contêiner da coleção (service.MockService).
-- Nome e prefixo são únicos por coleção; spec guarda o restante em JSON para
-- evitar migrações a cada novo campo. approved nunca vem de arquivo importado.
CREATE TABLE IF NOT EXISTS mock_services (
    id            TEXT PRIMARY KEY,
    collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    enabled       INTEGER NOT NULL DEFAULT 0,
    approved      INTEGER NOT NULL DEFAULT 0,
    position      INTEGER NOT NULL DEFAULT 0,
    path_prefix   TEXT NOT NULL,
    spec          TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    UNIQUE (collection_id, name),
    UNIQUE (collection_id, path_prefix)
);

-- mock_service_files é o código do serviço, no banco e não em files/: a
-- limpeza da abertura (CleanOrphanFiles) apagaria de files/ o que não
-- estivesse num corpo de requisição, e assim o código viaja na transação da
-- importação.
CREATE TABLE IF NOT EXISTS mock_service_files (
    service_id TEXT NOT NULL REFERENCES mock_services(id) ON DELETE CASCADE,
    path       TEXT NOT NULL,
    content    BLOB NOT NULL,
    executable INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (service_id, path)
);

-- ai_chats é o histórico do chat de IA: uma linha por serviço OU mock, com as
-- entradas em JSON (ai.AIChat). Os índices únicos não são parciais porque NULL
-- não colide com NULL no SQLite, simplificando o ON CONFLICT do upsert.
CREATE TABLE IF NOT EXISTS ai_chats (
    id         INTEGER PRIMARY KEY,
    service_id TEXT REFERENCES mock_services(id) ON DELETE CASCADE,
    mock_id    TEXT REFERENCES mocks(id) ON DELETE CASCADE,
    entries    TEXT NOT NULL DEFAULT '[]',
    updated_at TEXT NOT NULL,
    CHECK ((service_id IS NULL) <> (mock_id IS NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_chats_service ON ai_chats(service_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_chats_mock ON ai_chats(mock_id);

-- files guarda os metadados dos arquivos enviados em requisições; o conteúdo
-- fica em disco, no diretório files/ ao lado do banco.
CREATE TABLE IF NOT EXISTS files (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    size         INTEGER NOT NULL DEFAULT 0,
    content_type TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS history (
    id          TEXT PRIMARY KEY,
    request_id  TEXT,
    name        TEXT NOT NULL DEFAULT '',
    method      TEXT NOT NULL,
    url         TEXT NOT NULL,
    status      INTEGER NOT NULL DEFAULT 0,
    duration_ms REAL    NOT NULL DEFAULT 0,
    size        INTEGER NOT NULL DEFAULT 0,
    response    TEXT NOT NULL DEFAULT 'null',
    created_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_history_created ON history(created_at DESC);

-- globals guarda as variáveis que valem para todas as coleções. Uma linha só,
-- e o CHECK garante: não há duas listas de globais para escolher.
CREATE TABLE IF NOT EXISTS globals (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    variables  TEXT NOT NULL DEFAULT '[]',
    updated_at TEXT NOT NULL
);

-- oauth_tokens guarda os tokens de OAuth 2.0 já obtidos, fora das colunas
-- auth: assim eles não viajam numa exportação nem voltam num GET da coleção ou
-- da requisição. O conteúdo é opaco para o banco — quem obtém o token decide a
-- chave e o formato.
CREATE TABLE IF NOT EXISTS oauth_tokens (
    key        TEXT PRIMARY KEY,
    token      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- ai_settings guarda modelo, esforço e provedor ativo da IA (linha única).
-- Sem linha valem os padrões (ai.DefaultAISettings).
CREATE TABLE IF NOT EXISTS ai_settings (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    model      TEXT NOT NULL,
    effort     TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- ai_credentials guarda a chave da Anthropic (fallback SQLite do keyring do
-- SO), só de escrita pela API e lida apenas via Repository.ReadAIKey.
CREATE TABLE IF NOT EXISTS ai_credentials (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    api_key    TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- ai_settings e ai_credentials mantêm o formato da Anthropic por compatibilidade
-- com versões anteriores. ai_providers guarda configuração dos demais provedores
-- (padrões em ai.DefaultAIProviderSettings); a validação da lista fica no Go.
CREATE TABLE IF NOT EXISTS ai_providers (
    provider   TEXT PRIMARY KEY,
    model      TEXT NOT NULL,
    effort     TEXT NOT NULL,
    base_url   TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);

-- ai_provider_keys guarda chaves/tokens dos demais provedores (fallback SQLite
-- do keyring do SO), com as mesmas regras de ai_credentials: lida apenas via
-- Repository.ReadAIProviderKey e escrita/apagada com secure_delete e checkpoint.
CREATE TABLE IF NOT EXISTS ai_provider_keys (
    provider   TEXT PRIMARY KEY,
    api_key    TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- db_meta guarda fatos deste arquivo de banco, uma linha por chave. Hoje, só
-- 'id': um id aleatório sorteado na primeira leitura (Repository.DatabaseID), que
-- marca as imagens que o Resqui constrói para os serviços. Morando dentro do
-- arquivo, ele é o mesmo por qualquer caminho que chegue a ele — com outra
-- caixa no macOS, por um link, depois de mudar a pasta de lugar.
CREATE TABLE IF NOT EXISTS db_meta (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    created_at TEXT NOT NULL
);
`

// migrations atualiza bancos criados por versões anteriores: o CREATE TABLE
// acima só vale para arquivos novos. Cada comando roda em toda abertura, então
// repetir uma coluna existente é o caso normal, não erro.
//
// Índice sobre coluna nova entra aqui, e nunca no schema: o schema roda antes
// destas alterações, e num banco antigo a coluna ainda não existiria.
var migrations = []string{
	`ALTER TABLE requests ADD COLUMN options TEXT NOT NULL DEFAULT '{}'`,
	`ALTER TABLE collections ADD COLUMN options TEXT NOT NULL DEFAULT '{}'`,
	`ALTER TABLE requests ADD COLUMN cookies TEXT NOT NULL DEFAULT '[]'`,
	`ALTER TABLE collections ADD COLUMN scripts TEXT NOT NULL DEFAULT '{}'`,
	`ALTER TABLE folders ADD COLUMN auth TEXT NOT NULL DEFAULT '{"type":"inherit"}'`,
	`ALTER TABLE folders ADD COLUMN scripts TEXT NOT NULL DEFAULT '{}'`,
	`ALTER TABLE requests ADD COLUMN description TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE requests ADD COLUMN path_variables TEXT NOT NULL DEFAULT '[]'`,
	`ALTER TABLE requests ADD COLUMN scripts TEXT NOT NULL DEFAULT '{}'`,
	`ALTER TABLE requests ADD COLUMN saved_examples TEXT NOT NULL DEFAULT '[]'`,
	// Coleção de um banco antigo nasce confiável: foi a pessoa que a criou,
	// porque antes não havia outro jeito de criar uma.
	`ALTER TABLE collections ADD COLUMN origin TEXT NOT NULL DEFAULT ''`,
	// Coleção e requisição de um banco antigo nascem comuns: o vínculo com um
	// arquivo só existe para quem sincronizou depois desta versão.
	`ALTER TABLE collections ADD COLUMN source_key TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE collections ADD COLUMN source_path TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE collections ADD COLUMN source_hash TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE collections ADD COLUMN source_synced_at TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE requests ADD COLUMN source_key TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE requests ADD COLUMN contract TEXT NOT NULL DEFAULT ''`,
	// Uma coleção por arquivo: duas sincronizações simultâneas do mesmo
	// arquivo novo não podem criar duas. Parcial, porque a chave vazia é a de
	// toda coleção comum.
	`CREATE UNIQUE INDEX IF NOT EXISTS idx_collections_source_key ON collections(source_key) WHERE source_key <> ''`,
	// Mock de um banco antigo nasce como sempre foi, de resposta fixa, e a
	// coleção dele sem estado inicial.
	`ALTER TABLE mocks ADD COLUMN kind TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE mocks ADD COLUMN code TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE mock_servers ADD COLUMN seed TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE mock_servers ADD COLUMN proxy_enabled INTEGER NOT NULL DEFAULT 0`,
	`ALTER TABLE mock_servers ADD COLUMN proxy_url TEXT NOT NULL DEFAULT ''`,
	// O provedor de IA ativo mora na linha única de ai_settings. Banco antigo
	// nasce na Anthropic, que era o único provedor: quem atualiza continua
	// com o modelo e a chave que tinha.
	`ALTER TABLE ai_settings ADD COLUMN provider TEXT NOT NULL DEFAULT 'anthropic'`,
}

// migrate leva o banco à forma desta versão. Roda em toda abertura: o
// schema, as migrations e as migrações de dados, na ordem que cada uma pede,
// e nenhuma muda o banco que já passou por ela.
func (s *Repository) migrate(ctx context.Context) error {
	// Antes do schema: ele cria um índice sobre environments(collection_id),
	// coluna que só passa a existir depois desta migração.
	if err := s.migrateEnvironmentsToCollections(ctx); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return i18n.Errorf("aplicar schema: %w", err)
	}
	for _, stmt := range migrations {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil &&
			!strings.Contains(err.Error(), "duplicate column name") {
			return i18n.Errorf("migrar banco: %w", err)
		}
	}
	if err := s.migrateExamplesToMocks(ctx); err != nil {
		return err
	}
	if err := s.migrateMockNames(ctx); err != nil {
		return err
	}
	return s.migrateMockToCollections(ctx)
}

// migrateMockNames normaliza nomes vazios ou repetidos já gravados em mocks
// de bancos anteriores e cria o índice único por (collection_id, name).
func (s *Repository) migrateMockNames(ctx context.Context) error {
	var exists int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_mocks_collection_name'`).Scan(&exists)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return i18n.Errorf("migrar banco: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return i18n.Errorf("migrar banco: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	type row struct {
		id, collectionID, name, method, path string
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, collection_id, name, method, path FROM mocks ORDER BY collection_id, position, rowid`)
	if err != nil {
		return i18n.Errorf("migrar banco: %w", err)
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.collectionID, &r.name, &r.method, &r.path); err != nil {
			_ = rows.Close()
			return i18n.Errorf("migrar banco: %w", err)
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return i18n.Errorf("migrar banco: %w", err)
	}
	if err := rows.Close(); err != nil {
		return i18n.Errorf("migrar banco: %w", err)
	}

	used := make(map[string][]string)
	for _, r := range list {
		base := strings.TrimSpace(r.name)
		if base == "" {
			base = strings.TrimSpace(strings.ToUpper(strings.TrimSpace(r.method)) + " " + strings.TrimSpace(r.path))
		}
		free := dommock.UniqueName(base, used[r.collectionID])
		used[r.collectionID] = append(used[r.collectionID], free)
		if free != r.name {
			if _, err := tx.ExecContext(ctx, `UPDATE mocks SET name = ? WHERE id = ?`, free, r.id); err != nil {
				return i18n.Errorf("migrar banco: %w", err)
			}
		}
	}

	if _, err := tx.ExecContext(ctx,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_mocks_collection_name ON mocks(collection_id, name)`); err != nil {
		return i18n.Errorf("migrar banco: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return i18n.Errorf("migrar banco: %w", err)
	}
	return nil
}

// migrateMockToCollections leva a configuração única do servidor mock — que
// vivia em ui_state, uma coleção por vez — para a tabela que guarda uma por
// coleção. Quem já tinha um mock ligado continua com ele ligado, na mesma
// porta; o resto das coleções começa sem configuração nenhuma.
func (s *Repository) migrateMockToCollections(ctx context.Context) error {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM ui_state WHERE key = 'mock'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return i18n.Errorf("ler a configuração antiga do mock: %w", err)
	}

	old := dommock.DefaultMockConfig()
	decodeJSON(raw, &old)
	// A linha some de qualquer jeito: sem coleção, ou com uma que já não
	// existe, não há o que migrar, e deixá-la ali faria a migração se repetir.
	if old.CollectionID != "" {
		if _, err := s.db.ExecContext(ctx, `
			INSERT INTO mock_servers (collection_id, enabled, port, updated_at)
			SELECT id, ?, ?, ? FROM collections WHERE id = ?
			ON CONFLICT (collection_id) DO NOTHING`,
			old.Enabled, old.Port, time.Now().UTC().Format(ts), old.CollectionID); err != nil {
			return i18n.Errorf("migrar a configuração do mock: %w", err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM ui_state WHERE key = 'mock'`); err != nil {
		return i18n.Errorf("limpar a configuração antiga do mock: %w", err)
	}
	return nil
}

// migrateExamplesToMocks tira as respostas de exemplo de dentro das
// requisições e as promove a mocks da coleção. Cada exemplo vira um mock com o
// método e o caminho da requisição de onde saiu; depois a coluna some, para não
// restar duas fontes para a mesma coisa.
func (s *Repository) migrateExamplesToMocks(ctx context.Context) error {
	cols, err := s.columnsOf(ctx, "requests")
	if err != nil {
		return err
	}
	if !slices.Contains(cols, "examples") {
		return nil
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT collection_id, name, method, url, examples FROM requests ORDER BY position`)
	if err != nil {
		return i18n.Errorf("migrar exemplos: %w", err)
	}
	type example struct {
		Name        string            `json:"name"`
		Status      int               `json:"status"`
		Headers     []shared.KeyValue `json:"headers"`
		Body        string            `json:"body"`
		ContentType string            `json:"contentType"`
		DelayMS     int               `json:"delayMs"`
		Enabled     bool              `json:"enabled"`
	}
	var created []*dommock.Mock
	namesByCollection := map[string][]string{}
	for rows.Next() {
		var collectionID, name, method, url, raw string
		if err := rows.Scan(&collectionID, &name, &method, &url, &raw); err != nil {
			rows.Close()
			return i18n.Errorf("migrar exemplos: %w", err)
		}
		var examples []example
		decodeJSON(raw, &examples)
		for _, e := range examples {
			title := name
			if e.Name != "" {
				title = name + " — " + e.Name
			}
			title = dommock.UniqueName(title, namesByCollection[collectionID])
			namesByCollection[collectionID] = append(namesByCollection[collectionID], title)
			created = append(created, &dommock.Mock{
				CollectionID: collectionID, Name: title, Method: method,
				Path: dommock.PathFromURL(url), Status: e.Status, Headers: e.Headers,
				Body: e.Body, ContentType: e.ContentType, DelayMS: e.DelayMS, Enabled: e.Enabled,
			})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return i18n.Errorf("migrar exemplos: %w", err)
	}
	rows.Close()

	for _, m := range created {
		if err := s.CreateMock(ctx, m); err != nil {
			return i18n.Errorf("migrar exemplos: %w", err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `ALTER TABLE requests DROP COLUMN examples`); err != nil {
		return i18n.Errorf("migrar exemplos: %w", err)
	}
	return nil
}

// migrateEnvironmentsToCollections leva os ambientes que eram globais para dentro
// das coleções. Cada ambiente antigo vira uma cópia em toda coleção existente:
// antes qualquer uma podia usá-lo, e assim nenhuma perde o que tinha. Um
// ambiente num banco sem coleção nenhuma não tem para onde ir e se perde — só
// acontece num banco onde nunca houve requisição, já que toda requisição exige
// uma coleção.
func (s *Repository) migrateEnvironmentsToCollections(ctx context.Context) error {
	cols, err := s.columnsOf(ctx, "environments")
	if err != nil {
		return err
	}
	// Sem tabela, o banco é novo e o schema já a cria no formato certo; com a
	// coluna, a migração já rodou.
	if len(cols) == 0 || slices.Contains(cols, "collection_id") {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return i18n.Errorf("migrar ambientes: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	steps := []string{
		`ALTER TABLE environments RENAME TO environments_globais`,
		// O schema recria environments já no formato novo, sem duplicar a DDL.
		schema,
		// randomblob(16) em hexadecimal tem o mesmo formato de NewID().
		`INSERT INTO environments (id, collection_id, name, variables, created_at, updated_at)
		 SELECT lower(hex(randomblob(16))), c.id, e.name, e.variables, e.created_at, e.updated_at
		 FROM environments_globais e CROSS JOIN collections c`,
		`DROP TABLE environments_globais`,
	}
	for _, step := range steps {
		if _, err := tx.ExecContext(ctx, step); err != nil {
			return i18n.Errorf("migrar ambientes: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return i18n.Errorf("migrar ambientes: %w", err)
	}
	return nil
}

// columnsOf lista as colunas de uma tabela. Uma tabela que não existe devolve
// a lista vazia, e não erro: é assim que se distingue um banco novo.
func (s *Repository) columnsOf(ctx context.Context, table string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, i18n.Errorf("inspecionar %s: %w", table, err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, i18n.Errorf("inspecionar %s: %w", table, err)
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// execer é o que *sql.DB e *sql.Tx têm em comum e o que um INSERT precisa.
// Os inserts recebem um dos dois para servirem tanto à criação avulsa quanto à
// importação, que grava tudo numa transação só.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// reader é o que *sql.DB e *sql.Tx têm em comum para ler listas. Existe pela
// sincronização: com uma conexão só (SetMaxOpenConns(1)), ler por s.db com
// uma transação aberta esperaria para sempre pela conexão que a própria
// transação segura — dentro dela, tudo passa pelo tx.
type reader interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// nonNil troca a lista nula pela vazia antes de gravar ou devolver. O JSON de
// uma lista nula é null, e um cliente que percorre o campo — a interface, um
// script, quem importa — teria de tratar dois jeitos de dizer "nada".
func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// encodeJSON serializa v para armazenamento; nunca falha para os tipos do modelo.
func encodeJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

// decodeJSON popula dst a partir de src, ignorando conteúdo inválido
// para que um registro corrompido não derrube a listagem inteira.
func decodeJSON(src string, dst any) {
	if src == "" {
		return
	}
	_ = json.Unmarshal([]byte(src), dst)
}
