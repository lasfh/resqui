package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// globalsName é o que Mescla.Name diz quando a mesclagem foi nas globais: elas
// não têm nome próprio, e quem relata precisa dizer onde mexeu.
const globalsName = "Globais"

// upsertGlobals grava a linha única das globais, criando-a na primeira vez. A
// linha não é semeada na migração: um banco que nunca teve globais lê a lista
// vazia, e a primeira escrita a cria.
const upsertGlobals = `
	INSERT INTO globals (id, variables, updated_at) VALUES (1, ?, ?)
	ON CONFLICT (id) DO UPDATE SET variables = excluded.variables, updated_at = excluded.updated_at`

// GetGlobals devolve as variáveis globais. Sem nada gravado, a lista vem vazia
// e a data zerada — não é erro: toda instalação começa assim.
func (s *Repository) GetGlobals(ctx context.Context) (environment.Globals, error) {
	g, err := readGlobals(ctx, s.db)
	if err != nil {
		return environment.Globals{}, i18n.Errorf("buscar globais: %w", err)
	}
	return g, nil
}

// SaveGlobals substitui a lista inteira de variáveis globais. É a escrita da
// tela que edita a lista; quem muda uma chave por vez — um script, um agente —
// usa MergeGlobalVariables, para não apagar o que outro gravou no meio.
func (s *Repository) SaveGlobals(ctx context.Context, vars []shared.KeyValue) (environment.Globals, error) {
	now := time.Now().UTC()
	g := environment.Globals{Variables: nonNil(vars), UpdatedAt: shared.NewTimestamp(now)}
	if _, err := s.db.ExecContext(ctx, upsertGlobals, encodeJSON(g.Variables), now.Format(ts)); err != nil {
		return environment.Globals{}, i18n.Errorf("gravar globais: %w", err)
	}
	return g, nil
}

// MergeGlobalVariables define (ou, com Remove, apaga) variáveis globais sem
// tocar nas outras. Segue o molde de mergeVariables, e pelo mesmo motivo:
// ler, mesclar e gravar numa transação só, para que duas execuções de script
// gravando ao mesmo tempo não percam a escrita uma da outra.
func (s *Repository) MergeGlobalVariables(ctx context.Context, patches []shared.VariablePatch) (*shared.MergeResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, i18n.Errorf("definir globais: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	current, err := readGlobals(ctx, tx)
	if err != nil {
		return nil, i18n.Errorf("buscar globais: %w", err)
	}
	list, report := shared.MergeVariables(current.Variables, patches)
	list = nonNil(list)

	if _, err := tx.ExecContext(ctx, upsertGlobals, encodeJSON(list), time.Now().UTC().Format(ts)); err != nil {
		return nil, i18n.Errorf("gravar globais: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, i18n.Errorf("definir globais: %w", err)
	}
	return &shared.MergeResult{Name: globalsName, Variables: list, Report: report}, nil
}

// rowQuerier é o que readGlobals precisa: serve tanto ao banco quanto a uma
// transação aberta, para a mesclagem ler dentro da própria transação.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// readGlobals lê a linha única das globais. Sem linha — o banco que nunca teve
// globais — devolve a lista vazia e a data zerada, sem erro.
func readGlobals(ctx context.Context, q rowQuerier) (environment.Globals, error) {
	var raw, updated string
	err := q.QueryRowContext(ctx, `SELECT variables, updated_at FROM globals WHERE id = 1`).Scan(&raw, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return environment.Globals{Variables: []shared.KeyValue{}}, nil
	}
	if err != nil {
		return environment.Globals{}, err
	}
	var g environment.Globals
	decodeJSON(raw, &g.Variables)
	g.Variables = nonNil(g.Variables)
	g.UpdatedAt = parseTime(updated)
	return g, nil
}
