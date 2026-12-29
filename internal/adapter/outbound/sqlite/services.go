package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Serviços em contêiner guardados por coleção. O estado em execução não mora
// aqui: é mantido em internal/adapter/outbound/containerservice.

// serviceCols serve ao SELECT e ao INSERT de mock_services: a ordem é a do
// scanService. Os arquivos do serviço moram em outra tabela.
const serviceCols = `id, collection_id, name, enabled, approved, position, path_prefix, spec, created_at, updated_at`

// serviceSpec é a coluna spec: o que não é identidade, chave de roteamento,
// marca ou arquivo. JSON, e não colunas, para um campo novo do serviço não
// pedir migração — e por isso com nomes próprios, e não a struct do modelo:
// mudar o JSON da API não pode mudar o que o banco já guardou.
type serviceSpec struct {
	Mode               string               `json:"mode"`
	Preset             string               `json:"preset,omitempty"`
	Image              string               `json:"image,omitempty"`
	Dockerfile         string               `json:"dockerfile,omitempty"`
	Install            []string             `json:"install,omitempty"`
	Command            []string             `json:"command,omitempty"`
	OverrideEntrypoint bool                 `json:"overrideEntrypoint,omitempty"`
	Port               int                  `json:"port"`
	StripPrefix        bool                 `json:"stripPrefix,omitempty"`
	CORS               string               `json:"cors"`
	Workdir            string               `json:"workdir"`
	Env                []service.ServiceEnv `json:"env,omitempty"`
	BuildNetwork       string               `json:"buildNetwork"`
	User               string               `json:"user,omitempty"`
	MemoryMiB          int                  `json:"memoryMiB"`
	CPUs               float64              `json:"cpus"`
	ReadyTimeoutSec    int                  `json:"readyTimeoutSec"`
	// AITargets guarda os alvos da última geração com IA gravada; nil em specs
	// anteriores equivale a nenhum alvo.
	AITargets []string `json:"aiTargets,omitempty"`
}

// specOf tira do serviço o que vai para a coluna spec.
func specOf(s *service.MockService) serviceSpec {
	return serviceSpec{
		Mode: s.Mode, Preset: s.Preset, Image: s.Image, Dockerfile: s.Dockerfile, Install: s.Install,
		Command: s.Command, OverrideEntrypoint: s.OverrideEntrypoint, Port: s.Port, StripPrefix: s.StripPrefix,
		CORS: s.CORS, Workdir: s.Workdir, Env: s.Env, BuildNetwork: s.BuildNetwork,
		User: s.User, MemoryMiB: s.MemoryMiB, CPUs: s.CPUs, ReadyTimeoutSec: s.ReadyTimeoutSec,
		AITargets: s.AITargets,
	}
}

// apply põe no serviço o que a coluna spec guardava: é o caminho de volta
// de specOf.
func (sp serviceSpec) apply(s *service.MockService) {
	s.Mode, s.Preset, s.Image, s.Dockerfile, s.Install = sp.Mode, sp.Preset, sp.Image, sp.Dockerfile, sp.Install
	s.Command, s.OverrideEntrypoint, s.Port, s.StripPrefix = sp.Command, sp.OverrideEntrypoint, sp.Port, sp.StripPrefix
	s.CORS, s.Workdir, s.Env, s.BuildNetwork = sp.CORS, sp.Workdir, sp.Env, sp.BuildNetwork
	s.User, s.MemoryMiB, s.CPUs, s.ReadyTimeoutSec = sp.User, sp.MemoryMiB, sp.CPUs, sp.ReadyTimeoutSec
	s.AITargets = sp.AITargets
}

// scanService lê uma linha de mock_services, nas colunas de serviceCols, e
// abre a coluna spec sobre o serviço. Os arquivos não vêm: quem os quer os lê
// à parte.
func scanService(sc interface{ Scan(...any) error }) (service.MockService, error) {
	var s service.MockService
	var spec, created, updated string
	if err := sc.Scan(&s.ID, &s.CollectionID, &s.Name, &s.Enabled, &s.Approved, &s.Position,
		&s.PathPrefix, &spec, &created, &updated); err != nil {
		return service.MockService{}, err
	}
	var sp serviceSpec
	decodeJSON(spec, &sp)
	sp.apply(&s)
	s.CreatedAt, s.UpdatedAt = parseTime(created), parseTime(updated)
	return s, nil
}

// txQuerier é o que a gravação de um serviço precisa: ler (teto e
// conflitos) e escrever na mesma transação. *sql.Tx serve, e é o que a
// importação também usa.
type txQuerier interface {
	execer
	reader
}

// ListServices devolve os serviços de uma coleção, na ordem da tela. Sem
// withContent, os arquivos vêm sem o conteúdo e com o tamanho (Size): é a
// lista da barra lateral e do dto.MockPayload, e levaria até 8 MiB por serviço
// para ninguém ler. Coleção sem serviço (ou que não existe) é a lista vazia.
func (s *Repository) ListServices(ctx context.Context, collectionID string, withContent bool) ([]service.MockService, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+serviceCols+` FROM mock_services WHERE collection_id = ? ORDER BY position, name`, collectionID)
	if err != nil {
		return nil, i18n.Errorf("listar serviços: %w", err)
	}
	out := []service.MockService{}
	index := map[string]int{}
	for rows.Next() {
		svc, err := scanService(rows)
		if err != nil {
			rows.Close()
			return nil, i18n.Errorf("ler serviço: %w", err)
		}
		index[svc.ID] = len(out)
		out = append(out, svc)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, i18n.Errorf("listar serviços: %w", err)
	}
	rows.Close()
	if len(out) == 0 {
		return out, nil
	}

	contentExpr := `x''`
	if withContent {
		contentExpr = `f.content`
	}
	rows, err = s.db.QueryContext(ctx, `
		SELECT f.service_id, f.path, `+contentExpr+`, f.executable, length(f.content)
		FROM mock_service_files f JOIN mock_services s ON s.id = f.service_id
		WHERE s.collection_id = ? ORDER BY f.service_id, f.path`, collectionID)
	if err != nil {
		return nil, i18n.Errorf("listar arquivos dos serviços: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var f service.ServiceFile
		var raw []byte
		var size int
		if err := rows.Scan(&id, &f.Path, &raw, &f.Executable, &size); err != nil {
			return nil, i18n.Errorf("ler arquivo do serviço: %w", err)
		}
		if withContent {
			f.Content = string(raw)
		} else {
			f.Size = size
		}
		if i, ok := index[id]; ok {
			out[i].Files = append(out[i].Files, f)
		}
	}
	return out, rows.Err()
}

// GetService busca um serviço por id, com os arquivos inteiros.
func (s *Repository) GetService(ctx context.Context, id string) (service.MockService, error) {
	return getService(ctx, s.db, id)
}

// getService é o GetService sobre o banco ou sobre uma transação.
func getService(ctx context.Context, q reader, id string) (service.MockService, error) {
	svc, err := scanService(q.QueryRowContext(ctx, `SELECT `+serviceCols+` FROM mock_services WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return service.MockService{}, shared.ErrNotFound
	}
	if err != nil {
		return service.MockService{}, i18n.Errorf("buscar serviço: %w", err)
	}
	rows, err := q.QueryContext(ctx,
		`SELECT path, content, executable FROM mock_service_files WHERE service_id = ? ORDER BY path`, id)
	if err != nil {
		return service.MockService{}, i18n.Errorf("buscar arquivos do serviço: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var f service.ServiceFile
		var raw []byte
		if err := rows.Scan(&f.Path, &raw, &f.Executable); err != nil {
			return service.MockService{}, i18n.Errorf("ler arquivo do serviço: %w", err)
		}
		f.Content = string(raw)
		svc.Files = append(svc.Files, f)
	}
	if err := rows.Err(); err != nil {
		return service.MockService{}, i18n.Errorf("buscar arquivos do serviço: %w", err)
	}
	return svc, nil
}

// CreateService insere um serviço numa coleção, com os arquivos, numa
// transação: o saneamento e a validação do modelo, a coleção que existe
// (ErrNotFound), o teto da coleção (ErrServiceLimit) e o nome e o prefixo
// livres (ErrServiceConflict). Preenche id, posição (a seguinte, se vier
// zero) e datas. Approved e Enabled são gravados como vieram: quem decide
// que um serviço nasce aprovado é a API (a tela) — a importação os zera.
func (s *Repository) CreateService(ctx context.Context, svc *service.MockService) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return i18n.Errorf("criar serviço: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM collections WHERE id = ?`, svc.CollectionID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return shared.ErrNotFound
	}
	if err != nil {
		return i18n.Errorf("criar serviço: %w", err)
	}
	if err := insertService(ctx, tx, svc, time.Now().UTC()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return i18n.Errorf("criar serviço: %w", err)
	}
	return nil
}

// insertService é o INSERT de CreateService dentro de uma transação aberta,
// sem conferir a coleção: a importação, que acabou de criá-la, também o usa.
// Os tetos da coleção são conferidos aqui, e não só na API ou no
// portable.Validate, porque o banco não pode guardar o que o gerente não
// saberia rodar nem rotear.
func insertService(ctx context.Context, tx txQuerier, svc *service.MockService, now time.Time) error {
	*svc = svc.Sanitized()
	if err := svc.Validate(); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRowContext(ctx,
		`SELECT count(*) FROM mock_services WHERE collection_id = ?`, svc.CollectionID).Scan(&count); err != nil {
		return i18n.Errorf("criar serviço: %w", err)
	}
	if count >= service.MaxServicesPerCollection {
		return service.ErrServiceLimit
	}
	if err := checkServiceConflict(ctx, tx, svc.CollectionID, "", svc.Name, svc.PathPrefix); err != nil {
		return err
	}
	if svc.Position == 0 {
		var maxPos sql.NullInt64
		if err := tx.QueryRowContext(ctx,
			`SELECT MAX(position) FROM mock_services WHERE collection_id = ?`, svc.CollectionID).Scan(&maxPos); err != nil {
			return i18n.Errorf("criar serviço: %w", err)
		}
		svc.Position = int(maxPos.Int64) + 1
	}
	svc.ID = shared.NewID()
	svc.CreatedAt, svc.UpdatedAt = shared.NewTimestamp(now), shared.NewTimestamp(now)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO mock_services (`+serviceCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		svc.ID, svc.CollectionID, svc.Name, svc.Enabled, svc.Approved, svc.Position, svc.PathPrefix,
		encodeJSON(specOf(svc)), now.Format(ts), now.Format(ts)); err != nil {
		return serviceWriteError("criar serviço: %w", err)
	}
	return saveServiceFiles(ctx, tx, svc)
}

// UpdateService grava configuração, nome, prefixo e arquivos em transação.
// Approved, Enabled, CollectionID e CreatedAt são preservados do banco para
// que salvar código não desligue um serviço recém-iniciado (mudam apenas via
// SetServiceApproved e SetServiceEnabled). AITargets nil também é preservado.
func (s *Repository) UpdateService(ctx context.Context, svc *service.MockService) error {
	*svc = svc.Sanitized()
	if err := svc.Validate(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return i18n.Errorf("atualizar serviço: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var collectionID, created, savedSpec string
	var approved, enabled bool
	err = tx.QueryRowContext(ctx,
		`SELECT collection_id, approved, enabled, created_at, spec FROM mock_services WHERE id = ?`, svc.ID).Scan(&collectionID, &approved, &enabled, &created, &savedSpec)
	if errors.Is(err, sql.ErrNoRows) {
		return shared.ErrNotFound
	}
	if err != nil {
		return i18n.Errorf("atualizar serviço: %w", err)
	}
	if err := checkServiceConflict(ctx, tx, collectionID, svc.ID, svc.Name, svc.PathPrefix); err != nil {
		return err
	}
	// AITargets nil preserva os alvos anteriores (revisão sem alvos ou cliente
	// que desconhece o campo); lista não nula, mesmo vazia, substitui.
	if svc.AITargets == nil {
		var sp serviceSpec
		decodeJSON(savedSpec, &sp)
		svc.AITargets = sp.AITargets
	}
	now := time.Now().UTC()
	svc.CollectionID, svc.Approved, svc.Enabled, svc.CreatedAt = collectionID, approved, enabled, parseTime(created)
	svc.UpdatedAt = shared.NewTimestamp(now)
	if _, err := tx.ExecContext(ctx, `
		UPDATE mock_services SET name = ?, position = ?, path_prefix = ?, spec = ?, updated_at = ?
		WHERE id = ?`,
		svc.Name, svc.Position, svc.PathPrefix, encodeJSON(specOf(svc)), now.Format(ts), svc.ID); err != nil {
		return serviceWriteError("atualizar serviço: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM mock_service_files WHERE service_id = ?`, svc.ID); err != nil {
		return i18n.Errorf("atualizar serviço: %w", err)
	}
	if err := saveServiceFiles(ctx, tx, svc); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return i18n.Errorf("atualizar serviço: %w", err)
	}
	return nil
}

// checkServiceConflict devolve ErrServiceConflict se outro serviço da coleção
// (que não excludeID) tem o mesmo nome ou o mesmo prefixo. As restrições UNIQUE
// da tabela dizem o mesmo, mas só depois de tentar, e com o texto do SQLite.
func checkServiceConflict(ctx context.Context, q reader, collectionID, excludeID, name, prefix string) error {
	var other int
	err := q.QueryRowContext(ctx, `
		SELECT 1 FROM mock_services WHERE collection_id = ? AND id <> ? AND (name = ? OR path_prefix = ?) LIMIT 1`,
		collectionID, excludeID, name, prefix).Scan(&other)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return i18n.Errorf("conferir serviços da coleção: %w", err)
	}
	return service.ErrServiceConflict
}

// serviceWriteError traduz a restrição UNIQUE que escapou da conferência (duas
// gravações ao mesmo tempo) em ErrServiceConflict, e embrulha o resto.
func serviceWriteError(format string, err error) error {
	if strings.Contains(err.Error(), "UNIQUE constraint failed: mock_services.") {
		return service.ErrServiceConflict
	}
	return i18n.Errorf(format, err)
}

// saveServiceFiles insere os arquivos do serviço. O conteúdo vai como BLOB: é
// texto conferido (UTF-8), mas o banco não precisa saber disso para guardá-lo.
func saveServiceFiles(ctx context.Context, ex execer, svc *service.MockService) error {
	for _, f := range svc.Files {
		if _, err := ex.ExecContext(ctx,
			`INSERT INTO mock_service_files (service_id, path, content, executable) VALUES (?, ?, ?, ?)`,
			svc.ID, f.Path, []byte(f.Content), f.Executable); err != nil {
			return i18n.Errorf("gravar arquivo do serviço: %w", err)
		}
	}
	return nil
}

// SetServiceApproved marca o serviço como aprovado (ou não). É o único
// caminho que muda a aprovação: só a API o chama, na rota que a tela usa
// depois de a pessoa ver o que o serviço roda.
func (s *Repository) SetServiceApproved(ctx context.Context, id string, approved bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE mock_services SET approved = ? WHERE id = ?`, approved, id)
	if err != nil {
		return i18n.Errorf("aprovar serviço: %w", err)
	}
	return affectedOrNotFound(res)
}

// SetServiceEnabled liga ou desliga o serviço sem mexer no resto: Iniciar,
// Parar e Aprovar não são edição, e não regravam os arquivos.
func (s *Repository) SetServiceEnabled(ctx context.Context, id string, enabled bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE mock_services SET enabled = ? WHERE id = ?`, enabled, id)
	if err != nil {
		return i18n.Errorf("ligar serviço: %w", err)
	}
	return affectedOrNotFound(res)
}

// ServiceIDs devolve o id de todos os serviços do banco, de todas as
// coleções. É o que a limpeza das imagens construídas usa para saber quais
// ficaram sem serviço.
func (s *Repository) ServiceIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM mock_services ORDER BY id`)
	if err != nil {
		return nil, i18n.Errorf("listar serviços: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, i18n.Errorf("listar serviços: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, i18n.Errorf("listar serviços: %w", err)
	}
	return ids, nil
}

// DatabaseID devolve o id aleatório deste banco (16 hex) persistido em db_meta.
// Usado no rótulo dev.resqui.banco das imagens construídas para não depender do
// caminho do arquivo (case-insensitivity no APFS, symlinks ou pasta movida).
// INSERT OR IGNORE garante o mesmo id em aberturas concorrentes.
func (s *Repository) DatabaseID(ctx context.Context) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM db_meta WHERE key = 'id'`).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", i18n.Errorf("ler o id do banco: %w", err)
	}
	// O Read do crypto/rand não devolve erro: se a entropia do SO estiver
	// quebrada, ele aborta o processo.
	var randBytes [8]byte
	_, _ = rand.Read(randBytes[:])
	if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO db_meta (key, value, created_at) VALUES ('id', ?, ?)`,
		hex.EncodeToString(randBytes[:]), time.Now().UTC().Format(ts)); err != nil {
		return "", i18n.Errorf("gravar o id do banco: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM db_meta WHERE key = 'id'`).Scan(&id); err != nil {
		return "", i18n.Errorf("ler o id do banco: %w", err)
	}
	return id, nil
}

// DeleteService remove o serviço e, por cascata, os arquivos. Parar os
// contêineres e apagar as imagens construídas é de quem chama (a API, pelo
// gerente dos serviços), antes daqui.
func (s *Repository) DeleteService(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM mock_services WHERE id = ?`, id)
	if err != nil {
		return i18n.Errorf("remover serviço: %w", err)
	}
	return affectedOrNotFound(res)
}
