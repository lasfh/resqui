package sqlite

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/transfer"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

func TestErrorsInThreeLanguages(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)
	root := newFolder(t, st, c.ID, nil, "raiz")
	other := &collection.Collection{Name: "Outra"}
	if err := st.CreateCollection(ctx, other); err != nil {
		t.Fatal(err)
	}

	_, notFoundErr := st.GetCollection(ctx, "nao-existe")
	cycleErr := st.MoveFolder(ctx, root.ID, &root.ID, 1)
	otherParentErr := st.CreateFolder(ctx, &collection.Folder{CollectionID: other.ID, ParentID: &root.ID, Name: "x"})
	_, emptyNodeErr := st.ImportCollection(ctx, &transfer.Import{
		Collection: &collection.Collection{Name: "Importada"},
		Items:      []transfer.ImportNode{{}},
	})
	emptyKeyErr := st.PutOAuthToken(ctx, "", []byte("t"))
	tooLargeErr := st.PutOAuthToken(ctx, "k", make([]byte, maxOAuthToken+1))

	closed, err := Open(filepath.Join(t.TempDir(), "fechado.db"))
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	_, dbErr := closed.ListCollections(ctx)

	cases := []struct {
		name       string
		err        error
		sentinel   error
		pt, en, es string
	}{
		{"não encontrado", notFoundErr, shared.ErrNotFound,
			"não encontrado", "not found", "no encontrado"},
		{"ciclo", cycleErr, shared.ErrCycle,
			"movimento criaria um ciclo na árvore",
			"the move would create a cycle in the tree",
			"el movimiento crearía un ciclo en el árbol"},
		{"pasta-pai de outra coleção", otherParentErr, nil,
			"pasta-pai pertence a outra coleção",
			"the parent folder belongs to another collection",
			"la carpeta superior pertenece a otra colección"},
		{"nó vazio na importação", emptyNodeErr, nil,
			"importar itens: o nó 1 precisa ser pasta ou requisição, e só uma delas",
			"import items: node 1 must be a folder or a request, and only one of them",
			"importar los elementos: el nodo 1 tiene que ser carpeta o solicitud, y solo una de ellas"},
		{"token sem chave", emptyKeyErr, nil,
			"gravar token: chave vazia", "save token: empty key", "guardar el token: clave vacía"},
		{"token grande demais", tooLargeErr, nil,
			"gravar token: 1048577 bytes passam do limite de 1048576",
			"save token: 1048577 bytes exceed the 1048576 limit",
			"guardar el token: 1048577 bytes superan el límite de 1048576"},
		{"arquivo grande demais", shared.ErrFileTooLarge, shared.ErrFileTooLarge,
			"o arquivo passa de 32 MiB", "the file exceeds 32 MiB", "el archivo supera los 32 MiB"},
		{"erro do banco", dbErr, nil,
			"listar coleções: sql: database is closed",
			"list collections: sql: database is closed",
			"listar las colecciones: sql: database is closed"},
	}
	for _, tc := range cases {
		if tc.err == nil {
			t.Errorf("%s: deveria falhar", tc.name)
			continue
		}
		if tc.sentinel != nil && !errors.Is(tc.err, tc.sentinel) {
			t.Errorf("%s: errors.Is deixou de achar a sentinela", tc.name)
		}
		if got := tc.err.Error(); got != tc.pt {
			t.Errorf("%s: Error() = %q, quer %q", tc.name, got, tc.pt)
		}
		for l, want := range map[i18n.Locale]string{i18n.PtBR: tc.pt, i18n.En: tc.en, i18n.Es: tc.es} {
			if got := i18n.Localize(tc.err, l); got != want {
				t.Errorf("%s em %s: %q, quer %q", tc.name, l, got, want)
			}
		}
	}
}

func TestHistoryTruncationMarkByLocale(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	big := strings.Repeat("a", maxHistoryBody+10)
	name := strings.Repeat("n", maxHistoryScriptText+10)
	resp := &execution.Response{Status: 200, Body: "ok",
		Request: execution.ExecutedRequest{Method: "POST", URL: "http://x", Body: big},
		Tests:   []script.TestResult{{Name: name, Passed: true}, {Name: "curto", Passed: true}},
		Script:  &script.ScriptReport{TestError: name, Warnings: []string{name}},
	}
	if err := st.AddHistory(ctx, &execution.HistoryEntry{Method: "POST", URL: "http://x", Response: resp}); err != nil {
		t.Fatal(err)
	}
	want := map[i18n.Locale]string{
		i18n.PtBR: "\n… (cortado no histórico)",
		i18n.En:   "\n… (truncated in history)",
		i18n.Es:   "\n… (truncado en el historial)",
	}
	for l, mark := range want {
		entries, err := st.ListHistory(i18n.WithLocale(ctx, l), 10)
		if err != nil {
			t.Fatal(err)
		}
		r := entries[0].Response
		for fieldName, text := range map[string]string{
			"corpo enviado": r.Request.Body, "nome do teste": r.Tests[0].Name,
			"erro da fase": r.Script.TestError, "aviso": r.Script.Warnings[0],
		} {
			if !strings.HasSuffix(text, mark) || strings.Count(text, "…") != 1 {
				t.Errorf("%s em %s: termina em %q", fieldName, l, text[max(0, len(text)-40):])
			}
		}
		if r.Tests[1].Name != "curto" {
			t.Errorf("%s: o que não foi cortado mudou: %q", l, r.Tests[1].Name)
		}
	}
	// O que está gravado continua em português: lido sem idioma, é o de antes.
	entries, err := st.ListHistory(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(entries[0].Response.Request.Body, truncationMark) {
		t.Error("a leitura em outro idioma mudou o que está gravado")
	}
}
