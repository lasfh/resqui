package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// mockCols serve ao SELECT e ao INSERT: a ordem é a do scanMock.
const mockCols = `id, collection_id, name, method, path, status, headers, body, content_type, delay_ms, kind, code, enabled, position, created_at, updated_at`

// scanMock lê uma linha de mocks, nas colunas de mockCols. A lista de headers
// nunca volta nula.
func scanMock(sc interface{ Scan(...any) error }) (*mock.Mock, error) {
	var m mock.Mock
	var headers, created, updated string
	if err := sc.Scan(&m.ID, &m.CollectionID, &m.Name, &m.Method, &m.Path, &m.Status,
		&headers, &m.Body, &m.ContentType, &m.DelayMS, &m.Kind, &m.Code, &m.Enabled, &m.Position,
		&created, &updated); err != nil {
		return nil, err
	}
	decodeJSON(headers, &m.Headers)
	if m.Headers == nil {
		m.Headers = []shared.KeyValue{}
	}
	m.CreatedAt, m.UpdatedAt = parseTime(created), parseTime(updated)
	return &m, nil
}

// CreateMock insere um mock numa coleção.
func (s *Repository) CreateMock(ctx context.Context, m *mock.Mock) error {
	if _, err := s.GetCollection(ctx, m.CollectionID); err != nil {
		return err
	}
	if m.Position == 0 {
		m.Position = s.nextMockPosition(ctx, m.CollectionID)
	}
	return insertMock(ctx, s.db, m, time.Now().UTC())
}

// readerExecer é o que *sql.DB e *sql.Tx têm em comum para conferir conflitos
// e gravar na mesma conexão/transação.
type readerExecer interface {
	execer
	reader
}

// insertMock é o INSERT de CreateMock, sem conferir a coleção; a posição já
// vem decidida por quem chama. O nome, a unicidade na coleção, o tipo e o teto
// do código são conferidos aqui também, e não só na API: a importação chega
// por outro caminho, e o banco não pode guardar um mock que o servidor não
// saberia servir nem selecionar por X-Resqui-Mock.
func insertMock(ctx context.Context, q readerExecer, m *mock.Mock, now time.Time) error {
	if err := m.Validate(); err != nil {
		return err
	}
	*m = m.Sanitized()
	if err := checkMockConflict(ctx, q, m.CollectionID, "", m.Name); err != nil {
		return err
	}
	m.ID = shared.NewID()
	m.CreatedAt, m.UpdatedAt = shared.NewTimestamp(now), shared.NewTimestamp(now)
	_, err := q.ExecContext(ctx,
		`INSERT INTO mocks (`+mockCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.CollectionID, m.Name, m.Method, m.Path, m.Status, encodeJSON(m.Headers),
		m.Body, m.ContentType, m.DelayMS, m.Kind, m.Code, m.Enabled, m.Position,
		now.Format(ts), now.Format(ts))
	if err != nil {
		return mockWriteError("criar mock: %w", err)
	}
	return nil
}

// ListMocks devolve os mocks de uma coleção, na ordem em que são exibidos.
func (s *Repository) ListMocks(ctx context.Context, collectionID string) ([]*mock.Mock, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+mockCols+` FROM mocks WHERE collection_id = ? ORDER BY position, name COLLATE NOCASE`,
		collectionID)
	if err != nil {
		return nil, i18n.Errorf("listar mocks: %w", err)
	}
	defer rows.Close()

	out := []*mock.Mock{}
	for rows.Next() {
		m, err := scanMock(rows)
		if err != nil {
			return nil, i18n.Errorf("ler mock: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ListMockSources devolve apenas os mocks com código habilitados (id, método,
// caminho e código), evitando carregar corpos potencialmente grandes de mocks
// fixos na conexão única do SQLite (usado por internal/application/mock).
func (s *Repository) ListMockSources(ctx context.Context, collectionID string) ([]mock.MockSource, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, method, path, code FROM mocks
		WHERE collection_id = ? AND kind = ? AND enabled
		ORDER BY position, name COLLATE NOCASE`,
		collectionID, mock.MockKindCode)
	if err != nil {
		return nil, i18n.Errorf("listar mocks: %w", err)
	}
	defer rows.Close()

	out := []mock.MockSource{}
	for rows.Next() {
		var f mock.MockSource
		if err := rows.Scan(&f.ID, &f.Method, &f.Path, &f.Code); err != nil {
			return nil, i18n.Errorf("ler mock: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetMock busca um mock por id.
func (s *Repository) GetMock(ctx context.Context, id string) (*mock.Mock, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+mockCols+` FROM mocks WHERE id = ?`, id)
	m, err := scanMock(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		return nil, i18n.Errorf("buscar mock: %w", err)
	}
	return m, nil
}

// UpdateMock grava os campos editáveis do mock.
func (s *Repository) UpdateMock(ctx context.Context, m *mock.Mock) error {
	if err := m.Validate(); err != nil {
		return err
	}
	*m = m.Sanitized()
	var collectionID string
	err := s.db.QueryRowContext(ctx, `SELECT collection_id FROM mocks WHERE id = ?`, m.ID).Scan(&collectionID)
	if errors.Is(err, sql.ErrNoRows) {
		return shared.ErrNotFound
	}
	if err != nil {
		return i18n.Errorf("atualizar mock: %w", err)
	}
	if err := checkMockConflict(ctx, s.db, collectionID, m.ID, m.Name); err != nil {
		return err
	}
	m.UpdatedAt = shared.NewTimestamp(time.Now().UTC())
	res, err := s.db.ExecContext(ctx, `
		UPDATE mocks SET name = ?, method = ?, path = ?, status = ?, headers = ?, body = ?,
			content_type = ?, delay_ms = ?, kind = ?, code = ?, enabled = ?, position = ?, updated_at = ?
		WHERE id = ?`,
		m.Name, m.Method, m.Path, m.Status, encodeJSON(m.Headers), m.Body,
		m.ContentType, m.DelayMS, m.Kind, m.Code, m.Enabled, m.Position, m.UpdatedAt.Format(ts), m.ID)
	if err != nil {
		return mockWriteError("atualizar mock: %w", err)
	}
	return affectedOrNotFound(res)
}

// checkMockConflict devolve ErrMockConflict se outro mock da coleção
// (que não excludeID) já usa o mesmo nome aparado.
func checkMockConflict(ctx context.Context, q reader, collectionID, excludeID, name string) error {
	var other int
	err := q.QueryRowContext(ctx,
		`SELECT 1 FROM mocks WHERE collection_id = ? AND id <> ? AND name = ? LIMIT 1`,
		collectionID, excludeID, name).Scan(&other)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return i18n.Errorf("conferir mocks da coleção: %w", err)
	}
	return mock.ErrMockConflict
}

// mockWriteError traduz a violação do índice UNIQUE que escapou da
// conferência (duas gravações simultâneas) em ErrMockConflict.
func mockWriteError(format string, err error) error {
	if strings.Contains(err.Error(), "UNIQUE constraint failed: mocks.") {
		return mock.ErrMockConflict
	}
	return i18n.Errorf(format, err)
}

// DeleteMock remove um mock.
func (s *Repository) DeleteMock(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM mocks WHERE id = ?`, id)
	if err != nil {
		return i18n.Errorf("remover mock: %w", err)
	}
	return affectedOrNotFound(res)
}

// nextMockPosition devolve a posição seguinte à do último mock da
// coleção; 1 quando ela não tem nenhum (ou a consulta falha).
func (s *Repository) nextMockPosition(ctx context.Context, collectionID string) int {
	var maxPos sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT MAX(position) FROM mocks WHERE collection_id = ?`, collectionID).Scan(&maxPos)
	if err != nil || !maxPos.Valid {
		return 1
	}
	return int(maxPos.Int64) + 1
}

// Configuração do servidor mock, uma por coleção.
//
// Cada coleção serve a sua API na sua porta, e por isso a configuração vive
// numa linha por coleção, e não numa chave única de estado da interface. Sem
// linha, a coleção nunca teve mock configurado: a porta sugerida é a primeira
// livre, para ligar o segundo mock não esbarrar na porta do primeiro.

// GetMockConfig lê a configuração do mock de uma coleção.
func (s *Repository) GetMockConfig(ctx context.Context, collectionID string) (mock.MockConfig, error) {
	cfg := mock.MockConfig{CollectionID: collectionID}
	err := s.db.QueryRowContext(ctx,
		`SELECT enabled, port, seed, proxy_enabled, proxy_url FROM mock_servers WHERE collection_id = ?`, collectionID).
		Scan(&cfg.Enabled, &cfg.Port, &cfg.Seed, &cfg.ProxyEnabled, &cfg.ProxyURL)
	if errors.Is(err, sql.ErrNoRows) {
		port, err := suggestedPort(ctx, s.db)
		if err != nil {
			return mock.MockConfig{}, err
		}
		cfg.Port = port
		return cfg, nil
	}
	if err != nil {
		return mock.MockConfig{}, i18n.Errorf("buscar configuração do mock: %w", err)
	}
	return cfg.Sanitized(), nil
}

// ListMockConfigs lista as coleções que têm mock configurado. O estado
// inicial (Seed) fica de fora: a lista serve à visão geral e à subida dos
// mocks, e levaria até 1 MiB por coleção para ninguém ler. Quem precisa dele
// lê a coleção pedida com GetMockConfig.
func (s *Repository) ListMockConfigs(ctx context.Context) ([]mock.MockConfig, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT collection_id, enabled, port, proxy_enabled, proxy_url FROM mock_servers ORDER BY port`)
	if err != nil {
		return nil, i18n.Errorf("listar configurações do mock: %w", err)
	}
	defer rows.Close()

	out := []mock.MockConfig{}
	for rows.Next() {
		var cfg mock.MockConfig
		if err := rows.Scan(&cfg.CollectionID, &cfg.Enabled, &cfg.Port, &cfg.ProxyEnabled, &cfg.ProxyURL); err != nil {
			return nil, i18n.Errorf("ler configuração do mock: %w", err)
		}
		out = append(out, cfg.Sanitized())
	}
	return out, rows.Err()
}

// SaveMockConfig grava a configuração do mock da coleção (incluindo seed);
// valida seed (mock.ValidateMockSeed) e proxyURL antes de persistir.
func (s *Repository) SaveMockConfig(ctx context.Context, cfg mock.MockConfig) error {
	cfg = cfg.Sanitized()
	if cfg.CollectionID == "" {
		return i18n.Errorf("configuração de mock sem coleção")
	}
	if err := mock.ValidateMockSeed(cfg.Seed); err != nil {
		return err
	}
	if err := mock.ValidateMockProxyURL(cfg.ProxyURL); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO mock_servers (collection_id, enabled, port, seed, proxy_enabled, proxy_url, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (collection_id) DO UPDATE SET
			enabled = excluded.enabled, port = excluded.port, seed = excluded.seed,
			proxy_enabled = excluded.proxy_enabled, proxy_url = excluded.proxy_url,
			updated_at = excluded.updated_at`,
		cfg.CollectionID, cfg.Enabled, cfg.Port, cfg.Seed, cfg.ProxyEnabled, cfg.ProxyURL, time.Now().UTC().Format(ts))
	if err != nil {
		return i18n.Errorf("salvar configuração do mock: %w", err)
	}
	return nil
}

// suggestedPort é a primeira porta a partir da padrão que nenhuma outra coleção
// reservou. É sugestão, não garantia: quem manda é o sistema operacional na
// hora de abrir, e outro programa pode estar ali. Recebe o banco ou uma
// transação aberta: com uma conexão só, consultar o banco de dentro de uma
// transação esperaria por ela para sempre.
func suggestedPort(ctx context.Context, q rowsQuerier) (int, error) {
	rows, err := q.QueryContext(ctx, `SELECT port FROM mock_servers`)
	if err != nil {
		return 0, i18n.Errorf("buscar portas em uso: %w", err)
	}
	defer rows.Close()

	used := map[int]bool{}
	for rows.Next() {
		var port int
		if err := rows.Scan(&port); err != nil {
			return 0, i18n.Errorf("ler porta em uso: %w", err)
		}
		used[port] = true
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}

	port := mock.DefaultMockConfig().Port
	for used[port] && port < 65535 {
		port++
	}
	return port, nil
}

// rowsQuerier é o que suggestedPort precisa: serve ao banco e a uma transação.
type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// saveInitialSeed grava o estado inicial de uma coleção recém-importada,
// numa linha nova de mock_servers com o mock desligado e a porta sugerida —
// a mesma que GetMockConfig sugeriria. Só a importação chama: a coleção é
// nova, então não há linha a preservar.
func saveInitialSeed(ctx context.Context, tx *sql.Tx, collectionID, seed string, now time.Time) error {
	if err := mock.ValidateMockSeed(seed); err != nil {
		return err
	}
	port, err := suggestedPort(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO mock_servers (collection_id, enabled, port, seed, updated_at) VALUES (?, 0, ?, ?, ?)`,
		collectionID, port, seed, now.Format(ts)); err != nil {
		return i18n.Errorf("salvar configuração do mock: %w", err)
	}
	return nil
}
