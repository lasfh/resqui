-- Schema da versão anterior à coleção sincronizada com o arquivo, copiado sem
-- mudança da constante schema de internal/store/store.go no commit 4e77b73
-- (sem as colunas source_*). O teste de migração da sincronização monta com ele
-- o banco de quem atualiza, para provar que o código novo o abre sem perda.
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
    -- coluna examples a cada abertura (migrarExemplosParaMocks).
    saved_examples TEXT NOT NULL DEFAULT '[]',
    position      INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_requests_collection ON requests(collection_id);
CREATE INDEX IF NOT EXISTS idx_requests_folder ON requests(folder_id);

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
    updated_at    TEXT NOT NULL
);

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
