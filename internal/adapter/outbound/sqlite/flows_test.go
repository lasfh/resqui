package sqlite

import (
	"errors"
	"testing"

	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestFlowCRUD(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	col := newCollection(t, st)

	f := &flow.Flow{
		CollectionID: col.ID,
		Name:         "  Login e consulta  ",
		Steps: []flow.FlowStep{
			{RequestID: "r1", Captures: []flow.FlowCapture{{Var: "token", Path: "dados.token"}}},
			{RequestID: "r2"},
		},
	}
	if err := st.CreateFlow(ctx, f); err != nil {
		t.Fatalf("criar fluxo: %v", err)
	}
	if f.Name != "Login e consulta" {
		t.Errorf("nome = %q, quer aparado", f.Name)
	}
	if f.Position != 1 {
		t.Errorf("posição = %d, quer 1", f.Position)
	}
	// O id do passo é dado aqui: quem monta o fluxo de fora não precisa inventá-lo.
	if f.Steps[0].ID == "" || f.Steps[0].ID == f.Steps[1].ID {
		t.Errorf("ids dos passos = %q e %q", f.Steps[0].ID, f.Steps[1].ID)
	}
	// Origem ausente vale como corpo, a de longe mais comum.
	if f.Steps[0].Captures[0].From != flow.CaptureBody {
		t.Errorf("origem da captura = %q", f.Steps[0].Captures[0].From)
	}

	read, err := st.GetFlow(ctx, f.ID)
	if err != nil {
		t.Fatalf("buscar fluxo: %v", err)
	}
	if len(read.Steps) != 2 || read.Steps[0].Captures[0].Var != "token" {
		t.Errorf("passos lidos = %+v", read.Steps)
	}

	firstID := read.Steps[0].ID
	read.Name = "Outro nome"
	read.Steps = append(read.Steps, flow.FlowStep{RequestID: "r3"})
	if err := st.UpdateFlow(ctx, read); err != nil {
		t.Fatalf("atualizar fluxo: %v", err)
	}
	// Passo que já tinha id o mantém: um relato antigo continua apontando para ele.
	if read.Steps[0].ID != firstID || read.Steps[2].ID == "" {
		t.Errorf("ids após atualizar = %+v", read.Steps)
	}

	flows, err := st.ListFlows(ctx, col.ID)
	if err != nil || len(flows) != 1 || flows[0].Name != "Outro nome" {
		t.Fatalf("listar fluxos = %+v, err = %v", flows, err)
	}

	if err := st.DeleteFlow(ctx, f.ID); err != nil {
		t.Fatalf("remover fluxo: %v", err)
	}
	if _, err := st.GetFlow(ctx, f.ID); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("erro após remoção = %v, quer ErrNotFound", err)
	}
}

func TestFlowDeletedWithCollection(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	col := newCollection(t, st)

	f := &flow.Flow{CollectionID: col.ID, Name: "Fluxo", Steps: []flow.FlowStep{{RequestID: "r1"}}}
	if err := st.CreateFlow(ctx, f); err != nil {
		t.Fatalf("criar fluxo: %v", err)
	}
	if err := st.DeleteCollection(ctx, col.ID); err != nil {
		t.Fatalf("remover coleção: %v", err)
	}
	if _, err := st.GetFlow(ctx, f.ID); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("o fluxo deveria sair junto com a coleção; err = %v", err)
	}
}

func TestFlowWithoutCollectionIsRejected(t *testing.T) {
	st := newStore(t)
	err := st.CreateFlow(t.Context(), &flow.Flow{CollectionID: "inexistente", Name: "x"})
	if !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("err = %v, quer ErrNotFound", err)
	}
}

func TestCaptureWithoutVarIsDiscarded(t *testing.T) {
	st := newStore(t)
	f := &flow.Flow{CollectionID: newCollection(t, st).ID, Name: "F", Steps: []flow.FlowStep{{
		RequestID: "r1",
		Captures:  []flow.FlowCapture{{Var: "  ", Path: "a"}, {Var: "id", Path: "b"}},
	}}}
	if err := st.CreateFlow(t.Context(), f); err != nil {
		t.Fatalf("criar fluxo: %v", err)
	}
	if len(f.Steps[0].Captures) != 1 || f.Steps[0].Captures[0].Var != "id" {
		t.Errorf("capturas = %+v", f.Steps[0].Captures)
	}
}
