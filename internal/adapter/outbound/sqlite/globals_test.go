package sqlite

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestGlobalsStartEmpty(t *testing.T) {
	st := newStore(t)
	g, err := st.GetGlobals(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if g.Variables == nil || len(g.Variables) != 0 || !g.UpdatedAt.IsZero() {
		t.Errorf("globais de banco novo = %+v", g)
	}
}

func TestSaveGlobalsReplacesList(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	first := []shared.KeyValue{{Key: "a", Value: "1", Enabled: true}, {Key: "s", Value: "x", Enabled: true, Secret: true}}
	saved, err := st.SaveGlobals(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	if saved.UpdatedAt.IsZero() {
		t.Error("SaveGlobals não preencheu a data")
	}
	g, _ := st.GetGlobals(ctx)
	if !slices.Equal(g.Variables, first) || g.UpdatedAt.IsZero() {
		t.Errorf("globais = %+v, quer %+v", g, first)
	}

	// Lista nula grava vazia, e a segunda gravação substitui a primeira.
	saved, err = st.SaveGlobals(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Variables == nil {
		t.Error("SaveGlobals devolveu lista nula")
	}
	g, _ = st.GetGlobals(ctx)
	if g.Variables == nil || len(g.Variables) != 0 {
		t.Errorf("globais depois de salvar nil = %+v", g)
	}
	var rows int
	if err := st.db.QueryRowContext(ctx, `SELECT count(*) FROM globals`).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("tabela globals com %d linhas (%v), quer 1", rows, err)
	}
}

func TestMergeGlobalsSetAndRemove(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	// Num banco sem linha nenhuma, a mesclagem cria a linha.
	m, err := st.MergeGlobalVariables(ctx, []shared.VariablePatch{{Key: "a", Value: "1"}, {Key: "b", Value: "2"}})
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != globalsName || len(m.Variables) != 2 || !slices.Equal(m.Report.Created, []string{"a", "b"}) {
		t.Errorf("primeira mescla = %+v", m)
	}

	m, err = st.MergeGlobalVariables(ctx, []shared.VariablePatch{{Key: "a", Remove: true}, {Key: "nunca", Remove: true}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Report.Removed, []string{"a"}) {
		t.Errorf("removidas = %v, quer [a]", m.Report.Removed)
	}
	g, _ := st.GetGlobals(ctx)
	if len(g.Variables) != 1 || g.Variables[0].Key != "b" {
		t.Errorf("globais depois da remoção = %+v", g.Variables)
	}

	// Remover a última deixa a lista vazia, não nula.
	if _, err := st.MergeGlobalVariables(ctx, []shared.VariablePatch{{Key: "b", Remove: true}}); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := st.db.QueryRowContext(ctx, `SELECT variables FROM globals WHERE id = 1`).Scan(&raw); err != nil || raw != "[]" {
		t.Errorf("coluna variables = %q (%v), quer []", raw, err)
	}
}

func TestMergeRemoveInCollectionAndEnvironment(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := &collection.Collection{Name: "c", Variables: []shared.KeyValue{{Key: "x", Value: "1", Enabled: true}, {Key: "y", Value: "2", Enabled: true}}}
	if err := st.CreateCollection(ctx, c); err != nil {
		t.Fatal(err)
	}
	e := &environment.Environment{CollectionID: c.ID, Name: "e", Variables: []shared.KeyValue{{Key: "x", Value: "1", Enabled: true}}}
	if err := st.CreateEnvironment(ctx, e); err != nil {
		t.Fatal(err)
	}

	if _, err := st.MergeCollectionVariables(ctx, c.ID, []shared.VariablePatch{{Key: "x", Remove: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MergeEnvironmentVariables(ctx, e.ID, []shared.VariablePatch{{Key: "x", Remove: true}}); err != nil {
		t.Fatal(err)
	}
	col, _ := st.GetCollection(ctx, c.ID)
	env, _ := st.GetEnvironment(ctx, e.ID)
	if len(col.Variables) != 1 || col.Variables[0].Key != "y" {
		t.Errorf("coleção = %+v", col.Variables)
	}
	if env.Variables == nil || len(env.Variables) != 0 {
		t.Errorf("ambiente = %+v", env.Variables)
	}
}

// Ler fora da transação perderia escritas concorrentes; rodar com -race.
func TestMergeGlobalsConcurrentDoesNotLoseWrites(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	const n = 40
	seed := make([]shared.KeyValue, 0, n)
	for i := range n {
		seed = append(seed, shared.KeyValue{Key: fmt.Sprintf("velha%d", i), Value: "v", Enabled: true})
	}
	if _, err := st.SaveGlobals(ctx, seed); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for i := range n {
		wg.Go(func() {
			_, err := st.MergeGlobalVariables(ctx, []shared.VariablePatch{{Key: fmt.Sprintf("nova%d", i), Value: "1"}})
			errs <- err
		})
		wg.Go(func() {
			_, err := st.MergeGlobalVariables(ctx, []shared.VariablePatch{{Key: fmt.Sprintf("velha%d", i), Remove: true}})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	g, _ := st.GetGlobals(ctx)
	if len(g.Variables) != n {
		t.Fatalf("ficaram %d globais, quer %d: %+v", len(g.Variables), n, g.Variables)
	}
	for i := range n {
		want := fmt.Sprintf("nova%d", i)
		if !slices.ContainsFunc(g.Variables, func(kv shared.KeyValue) bool { return kv.Key == want }) {
			t.Errorf("perdeu %s", want)
		}
	}
}
