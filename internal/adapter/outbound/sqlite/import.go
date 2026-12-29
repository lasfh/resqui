package sqlite

import (
	"context"
	"time"

	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

// Importação transacional de uma coleção completa. O repositório recebe os
// modelos de domínio já convertidos (p. ex. via internal/adapter/outbound/format/importer)
// e grava tudo em uma única transação para não deixar coleções parciais.

// maxImportDepth é a maior profundidade de pastas que ImportCollection aceita.
// O leitor do arquivo já limita a sua; este teto é a defesa do próprio
// repositório contra uma árvore montada por outro caminho, e é o mesmo que
// FolderChain usa para subir a árvore.
const maxImportDepth = 64

// ImportCollection grava uma importação inteira numa transação: coleção,
// ambientes, mocks, serviços, árvore de pastas e requisições e, por último,
// os fluxos.
// Ou tudo entra, ou nada: um erro no meio desfaz o que já tinha sido gravado.
// Cada entidade passa pelo mesmo saneamento dos Create* avulsos (listas não
// nulas, exemplos com id, opções saneadas, passos com id).
func (s *Repository) ImportCollection(ctx context.Context, imp *transfer.Import) (transfer.ImportResult, error) {
	if imp == nil || imp.Collection == nil {
		return transfer.ImportResult{}, i18n.New("importar coleção: sem coleção")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return transfer.ImportResult{}, i18n.Errorf("importar coleção: %w", err)
	}
	// Depois do Commit, o Rollback não faz nada; antes dele, desfaz tudo.
	defer func() { _ = tx.Rollback() }()

	// Uma data só para a importação inteira: foi tudo criado no mesmo ato.
	now := time.Now().UTC()
	if err := insertCollection(ctx, tx, imp.Collection, now); err != nil {
		return transfer.ImportResult{}, err
	}
	collectionID := imp.Collection.ID

	for i := range imp.Environments {
		e := &imp.Environments[i]
		e.CollectionID = collectionID
		if err := insertEnvironment(ctx, tx, e, now); err != nil {
			return transfer.ImportResult{}, err
		}
	}
	for i := range imp.Mocks {
		m := &imp.Mocks[i]
		m.CollectionID, m.Position = collectionID, i+1
		if err := insertMock(ctx, tx, m, now); err != nil {
			return transfer.ImportResult{}, err
		}
	}
	if err := mock.ValidateMockCodeTotal(mock.CodeBytes(mockPointers(imp.Mocks))); err != nil {
		return transfer.ImportResult{}, err
	}
	if imp.MockSeed != "" {
		if err := saveInitialSeed(ctx, tx, collectionID, imp.MockSeed, now); err != nil {
			return transfer.ImportResult{}, err
		}
	}
	// Os serviços entram na mesma transação, sempre desligados e não aprovados;
	// insertService revalida modelo, limites e conflitos.
	for i := range imp.Services {
		svc := &imp.Services[i]
		svc.CollectionID, svc.Position = collectionID, i+1
		svc.Enabled, svc.Approved = false, false
		if err := insertService(ctx, tx, svc, now); err != nil {
			return transfer.ImportResult{}, err
		}
	}

	byRef := map[string]string{}
	if err := importLevel(ctx, tx, collectionID, nil, imp.Items, 1, byRef, now); err != nil {
		return transfer.ImportResult{}, err
	}

	var out transfer.ImportResult
	for i, fl := range imp.Flows {
		if fl.Flow == nil {
			return transfer.ImportResult{}, i18n.Errorf("importar fluxo %d: sem fluxo", i+1)
		}
		f := fl.Flow
		f.CollectionID, f.Position = collectionID, i+1
		f.Steps = make([]flow.FlowStep, 0, len(fl.Steps))
		for _, p := range fl.Steps {
			id, ok := byRef[p.RequestRef]
			if !ok || p.RequestRef == "" {
				out.MissingSteps = append(out.MissingSteps, transfer.MissingFlowStep{Flow: f.Name, RequestRef: p.RequestRef})
				continue
			}
			step := p.FlowStep
			step.RequestID = id
			f.Steps = append(f.Steps, step)
		}
		if err := insertFlow(ctx, tx, f, now); err != nil {
			return transfer.ImportResult{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return transfer.ImportResult{}, i18n.Errorf("importar coleção: %w", err)
	}
	return out, nil
}

// importLevel grava os nós de um nível e desce nas pastas. byRef recebe o
// id de cada requisição pela Ref dela; a primeira de cada Ref fica.
func importLevel(ctx context.Context, ex execer, collectionID string, parent *string, nodes []transfer.ImportNode, depth int, byRef map[string]string, now time.Time) error {
	if depth > maxImportDepth {
		return i18n.Errorf("importar itens: pastas aninhadas além de %d níveis", maxImportDepth)
	}
	for i, node := range nodes {
		switch {
		case node.Folder != nil && node.Request == nil:
			f := node.Folder
			f.CollectionID, f.ParentID, f.Position = collectionID, parent, i+1
			if err := insertFolder(ctx, ex, f, now); err != nil {
				return err
			}
			id := f.ID
			if err := importLevel(ctx, ex, collectionID, &id, node.Children, depth+1, byRef, now); err != nil {
				return err
			}
		case node.Request != nil && node.Folder == nil:
			r := node.Request
			r.CollectionID, r.FolderID, r.Position = collectionID, parent, i+1
			if err := insertRequest(ctx, ex, r, now); err != nil {
				return err
			}
			if _, seen := byRef[node.Ref]; node.Ref != "" && !seen {
				byRef[node.Ref] = r.ID
			}
		default:
			// Quem monta a árvore converte cada nó de um tipo conhecido; um nó
			// sem nada, ou com as duas coisas, é defeito de quem chamou.
			return i18n.Errorf("importar itens: o nó %d precisa ser pasta ou requisição, e só uma delas", i+1)
		}
	}
	return nil
}

// mockPointers converte a slice para o formato esperado por mock.CodeBytes.
func mockPointers(mocks []mock.Mock) []*mock.Mock {
	out := make([]*mock.Mock, len(mocks))
	for i := range mocks {
		out[i] = &mocks[i]
	}
	return out
}
