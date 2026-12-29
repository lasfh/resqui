package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

// workspaceKey é a chave da linha que guarda as abas abertas.
const workspaceKey = "workspace"

// GetWorkspace lê a bancada guardada. Sem nada salvo, devolve uma vazia.
func (s *Repository) GetWorkspace(ctx context.Context) (workspace.Workspace, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM ui_state WHERE key = ?`, workspaceKey).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return workspace.Workspace{Tabs: []workspace.OpenTab{}}, nil
	}
	if err != nil {
		return workspace.Workspace{}, i18n.Errorf("buscar bancada: %w", err)
	}
	out := workspace.Workspace{Tabs: []workspace.OpenTab{}}
	decodeJSON(value, &out)
	// O rascunho é uma requisição como as salvas e recebe o mesmo saneamento
	// na leitura. Sem ele, uma bancada gravada antes de existirem path
	// variables e exemplos voltaria com `null` nessas listas — e a aba
	// reaberta quebraria justamente onde a requisição salva não quebra. O
	// rascunho de uma aba de mock recebe o mesmo, e a aba que a interface não
	// tem como reabrir (tipo desconhecido, mock sem o mock) sai da lista.
	out.Normalize()
	return out, nil
}

// SaveWorkspace grava a bancada normalizando os rascunhos no lugar. Abas
// inválidas (workspace.OpenTab.Normalize) não são gravadas, mas permanecem na
// cópia do chamador — por isso a API responde ao PUT com a releitura.
func (s *Repository) SaveWorkspace(ctx context.Context, w workspace.Workspace) error {
	w.Normalize()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO ui_state (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		workspaceKey, encodeJSON(w), time.Now().UTC().Format(ts))
	if err != nil {
		return i18n.Errorf("salvar bancada: %w", err)
	}
	return nil
}
