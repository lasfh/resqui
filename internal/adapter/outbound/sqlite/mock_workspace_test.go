package sqlite

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

// writeRawWorkspace põe na linha da bancada o texto dado, como se fosse de
// outra versão ou editado à mão.
func writeRawWorkspace(t *testing.T, st *Repository, value string) {
	t.Helper()
	if _, err := st.db.ExecContext(t.Context(),
		`INSERT INTO ui_state (key, value, updated_at) VALUES ('workspace', ?, '')
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, value); err != nil {
		t.Fatal(err)
	}
}

// tabIDs é a ordem das abas, para comparar de uma vez.
func tabIDs(w workspace.Workspace) string {
	ids := make([]string, len(w.Tabs))
	for i, a := range w.Tabs {
		ids[i] = a.ID
	}
	return strings.Join(ids, ",")
}

func TestWorkspaceWithMockTabOnRead(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	writeRawWorkspace(t, st, `{"tabs":[
		{"id":"r1","draft":{"name":"listar","headers":null}},
		{"id":"mock:m1","kind":"mock","mock":{"id":"m1","name":"achado","method":"GET","path":"/a","headers":null},"dirty":true},
		{"id":"x","kind":"fluxo","draft":{"name":"de uma versão nova"}},
		{"id":"mock:m2","kind":"mock"},
		{"id":"mock:novo:3","kind":"mock","mock":{"name":"novo","path":"/b"},"draft":{"name":"lixo","body":{"mode":"binary","fileId":"arq"}}}
	],"activeTabId":"mock:m1"}`)

	ws, err := st.GetWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := tabIDs(ws); got != "r1,mock:m1,mock:novo:3" {
		t.Fatalf("abas = %s", got)
	}
	if ws.ActiveTabID != "mock:m1" {
		t.Errorf("aba ativa = %q", ws.ActiveTabID)
	}
	if ws.Tabs[0].Kind != "" || ws.Tabs[0].Mock != nil || ws.Tabs[0].Draft.Headers == nil {
		t.Errorf("aba de requisição = %+v", ws.Tabs[0])
	}
	m := ws.Tabs[1]
	if m.Kind != workspace.OpenTabKindMock || m.Mock == nil || m.Mock.Headers == nil || !m.Dirty || m.Mock.Name != "achado" {
		t.Errorf("aba de mock = %+v", m)
	}
	if ws.Tabs[2].Draft.Name != "" || len(ws.Tabs[2].Draft.Body.FileIDs()) != 0 {
		t.Errorf("o rascunho de requisição de uma aba de mock deveria vir vazio: %+v", ws.Tabs[2].Draft)
	}
	b, _ := json.Marshal(ws)
	if strings.Contains(string(b), `"headers":null`) {
		t.Errorf("bancada com lista nula: %s", b)
	}
}

func TestWorkspaceWithMockTabOnSave(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	ws := workspace.Workspace{
		Tabs: []workspace.OpenTab{
			{ID: "mock:novo:1", Kind: workspace.OpenTabKindMock, Mock: &mock.Mock{Name: "novo", Path: "/x", Kind: "", Code: "sobra do tipo código"}},
			{ID: "draft:1", Draft: collection.Request{Name: "nova"}},
			{ID: "y", Kind: "desconhecido"},
		},
		ActiveTabID: "mock:novo:1",
	}
	if err := st.SaveWorkspace(ctx, ws); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := st.db.QueryRowContext(ctx, `SELECT value FROM ui_state WHERE key = 'workspace'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, `"headers":null`) || strings.Contains(raw, `desconhecido`) {
		t.Errorf("o banco recebeu a bancada sem sanear: %s", raw)
	}
	read, err := st.GetWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := tabIDs(read); got != "mock:novo:1,draft:1" {
		t.Fatalf("abas = %s", got)
	}
	// O rascunho é da pessoa: o código de um mock que voltou a ser de
	// resposta fixa fica, para ela poder voltar ao código sem perdê-lo.
	if read.Tabs[0].Mock.Code != "sobra do tipo código" {
		t.Errorf("o rascunho do mock perdeu o código: %+v", read.Tabs[0].Mock)
	}
	put, _ := json.Marshal(ws.Tabs[:2])
	get, _ := json.Marshal(read.Tabs)
	if string(put) != string(get) {
		t.Errorf("as abas que valem contam coisas diferentes:\nPUT %s\nGET %s", put, get)
	}
}

// Só o rascunho de requisição prende arquivo; referência em aba de mock não impede limpeza.
func TestCleanOrphanFilesWithMockTab(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	save := func(name string) string {
		t.Helper()
		f, err := st.SaveFile(ctx, name, "text/plain", strings.NewReader(name))
		if err != nil {
			t.Fatal(err)
		}
		return f.ID
	}
	fromRequest, fromMockTab := save("requisicao"), save("mock")
	writeRawWorkspace(t, st, `{"tabs":[
		{"id":"draft:1","draft":{"name":"envio","body":{"mode":"binary","fileId":"`+fromRequest+`"}}},
		{"id":"mock:m1","kind":"mock","mock":{"name":"m"},"draft":{"body":{"mode":"binary","fileId":"`+fromMockTab+`"}}}
	],"activeTabId":"draft:1"}`)

	if err := st.CleanOrphanFiles(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFile(ctx, fromRequest); err != nil {
		t.Errorf("o arquivo do rascunho de requisição sumiu: %v", err)
	}
	if _, err := st.GetFile(ctx, fromMockTab); err != shared.ErrNotFound {
		t.Errorf("o arquivo citado na aba de mock continua: %v", err)
	}
}
