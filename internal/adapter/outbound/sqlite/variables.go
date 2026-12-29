package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// MergeCollectionVariables define variáveis na coleção sem tocar nas outras.
func (s *Repository) MergeCollectionVariables(ctx context.Context, id string, patches []shared.VariablePatch) (*shared.MergeResult, error) {
	return s.mergeVariables(ctx, collectionsTable, id, patches)
}

// MergeEnvironmentVariables define variáveis no ambiente sem tocar nas outras.
func (s *Repository) MergeEnvironmentVariables(ctx context.Context, id string, patches []shared.VariablePatch) (*shared.MergeResult, error) {
	return s.mergeVariables(ctx, environmentsTable, id, patches)
}

// As duas tabelas que guardam variáveis. São constantes porque o nome entra
// concatenado no SQL: nada vindo de fora chega aqui.
const (
	// collectionsTable é a das variáveis de uma coleção.
	collectionsTable = "collections"
	// environmentsTable é a das variáveis de um ambiente.
	environmentsTable = "environments"
)

// mergeVariables lê, mescla e grava dentro de uma transação.
//
// É o ponto do sistema onde ler-e-gravar precisa ser indivisível. Quem faz os
// dois passos de fora — buscando a lista, mudando uma chave e mandando a lista
// inteira de volta — abre uma janela entre as duas viagens, e uma segunda
// escrita que caia ali dentro é perdida sem deixar rastro: a última a gravar
// manda uma lista que nunca soube da outra.
func (s *Repository) mergeVariables(ctx context.Context, table, id string, patches []shared.VariablePatch) (*shared.MergeResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, i18n.Errorf("definir variáveis: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var name, raw string
	err = tx.QueryRowContext(ctx,
		`SELECT name, variables FROM `+table+` WHERE id = ?`, id).Scan(&name, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		return nil, i18n.Errorf("buscar variáveis: %w", err)
	}

	var current []shared.KeyValue
	decodeJSON(raw, &current)
	list, report := shared.MergeVariables(current, patches)
	// A coluna nunca recebe null: quem lê por fora do repositório (uma
	// exportação, uma consulta à mão) veria duas formas de dizer "nenhuma
	// variável".
	list = nonNil(list)

	if _, err := tx.ExecContext(ctx,
		`UPDATE `+table+` SET variables = ?, updated_at = ? WHERE id = ?`,
		encodeJSON(list), time.Now().UTC().Format(ts), id); err != nil {
		return nil, i18n.Errorf("gravar variáveis: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, i18n.Errorf("definir variáveis: %w", err)
	}
	return &shared.MergeResult{Name: name, Variables: list, Report: report}, nil
}
