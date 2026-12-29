package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// fileCols serve ao SELECT e ao INSERT de files: os metadados de um arquivo
// enviado. O conteúdo fica em disco (filesDir).
const fileCols = `id, name, size, content_type, created_at`

// filesDir é onde o conteúdo dos arquivos fica, ao lado do banco.
func (s *Repository) filesDir() string { return filepath.Join(filepath.Dir(s.path), "files") }

// filePath é onde fica o conteúdo do arquivo id: o nome em disco é o id.
func (s *Repository) filePath(id string) string { return filepath.Join(s.filesDir(), id) }

// SaveFile grava o conteúdo em disco e os metadados no banco. Lê no máximo
// MaxFileBytes; passando disso, nada é gravado e devolve ErrFileTooLarge.
func (s *Repository) SaveFile(ctx context.Context, name, contentType string, r io.Reader) (*environment.UploadedFile, error) {
	if err := os.MkdirAll(s.filesDir(), 0o700); err != nil {
		return nil, i18n.Errorf("preparar diretório de arquivos: %w", err)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	f := &environment.UploadedFile{ID: shared.NewID(), Name: name, ContentType: contentType}
	dest := s.filePath(f.ID)
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, i18n.Errorf("criar arquivo: %w", err)
	}
	// Um byte a mais que o limite denuncia o arquivo grande demais.
	written, err := io.Copy(out, io.LimitReader(r, shared.MaxFileBytes+1))
	cerr := out.Close()
	if err == nil && cerr != nil {
		err = cerr
	}
	if err == nil && written > shared.MaxFileBytes {
		err = shared.ErrFileTooLarge
	}
	if err != nil {
		_ = os.Remove(dest)
		if errors.Is(err, shared.ErrFileTooLarge) {
			return nil, err
		}
		return nil, i18n.Errorf("gravar arquivo: %w", err)
	}

	f.Size = written
	now := time.Now().UTC()
	f.CreatedAt = shared.NewTimestamp(now)
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO files (`+fileCols+`) VALUES (?, ?, ?, ?, ?)`,
		f.ID, f.Name, f.Size, f.ContentType, now.Format(ts)); err != nil {
		_ = os.Remove(dest)
		return nil, i18n.Errorf("registrar arquivo: %w", err)
	}
	return f, nil
}

// GetFile busca os metadados de um arquivo.
func (s *Repository) GetFile(ctx context.Context, id string) (*environment.UploadedFile, error) {
	var f environment.UploadedFile
	var created string
	err := s.db.QueryRowContext(ctx, `SELECT `+fileCols+` FROM files WHERE id = ?`, id).
		Scan(&f.ID, &f.Name, &f.Size, &f.ContentType, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		return nil, i18n.Errorf("buscar arquivo: %w", err)
	}
	f.CreatedAt = parseTime(created)
	return &f, nil
}

// ReadFile devolve os metadados e o conteúdo de um arquivo.
func (s *Repository) ReadFile(ctx context.Context, id string) (*environment.UploadedFile, []byte, error) {
	f, err := s.GetFile(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	content, err := os.ReadFile(s.filePath(id))
	if errors.Is(err, os.ErrNotExist) {
		// O registro sobreviveu ao conteúdo: para quem chamou é o mesmo que sumir.
		return nil, nil, shared.ErrNotFound
	}
	if err != nil {
		return nil, nil, i18n.Errorf("ler arquivo %q: %w", f.Name, err)
	}
	return f, content, nil
}

// CleanOrphanFiles apaga arquivos não referenciados na abertura do banco,
// incluindo os anexados em rascunhos de abas abertas. Qualquer novo campo que
// guarde fileId fora de body precisa entrar nesta varredura.
func (s *Repository) CleanOrphanFiles(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT body FROM requests`)
	if err != nil {
		return i18n.Errorf("varrer corpos: %w", err)
	}
	defer rows.Close()

	used := map[string]bool{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return i18n.Errorf("varrer corpos: %w", err)
		}
		var body collection.Body
		decodeJSON(raw, &body)
		for _, id := range body.FileIDs() {
			used[id] = true
		}
	}
	if err := rows.Err(); err != nil {
		return i18n.Errorf("varrer corpos: %w", err)
	}

	ws, err := s.GetWorkspace(ctx)
	if err != nil {
		return i18n.Errorf("varrer rascunhos: %w", err)
	}
	for _, tab := range ws.Tabs {
		for _, id := range tab.Draft.Body.FileIDs() {
			used[id] = true
		}
	}

	ids, err := s.fileIDs(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if used[id] {
			continue
		}
		if err := os.Remove(s.filePath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return i18n.Errorf("remover arquivo órfão: %w", err)
		}
		if _, err := s.db.ExecContext(ctx, `DELETE FROM files WHERE id = ?`, id); err != nil {
			return i18n.Errorf("remover registro de arquivo órfão: %w", err)
		}
	}
	return nil
}

// fileIDs lista o id de todo arquivo registrado no banco, para
// CleanOrphanFiles separar os que ninguém referencia.
func (s *Repository) fileIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM files`)
	if err != nil {
		return nil, i18n.Errorf("listar arquivos: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, i18n.Errorf("listar arquivos: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
