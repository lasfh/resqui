package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

// Garante que arquivos de corpo e rascunho sobrevivem à limpeza na migração de schema anterior.
func TestPreviousDBWithFilesAndDraftsMigratesWithoutLoss(t *testing.T) {
	ctx := t.Context()
	prevSchema, err := os.ReadFile(filepath.Join("testdata", "schema_fases_1_2.sql"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "anterior.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(prevSchema)); err != nil {
		t.Fatalf("aplicar schema anterior: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o700); err != nil {
		t.Fatal(err)
	}
	files := []string{"arqmultipart", "arqbinario", "arqrascunho", "arqorfao"}
	for _, id := range files {
		if err := os.WriteFile(filepath.Join(dir, "files", id), []byte(id), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// O rascunho é o JSON que a versão anterior gravava: sem nenhum campo novo.
	rawWorkspace := `{"tabs":[{"id":"r2","draft":{"id":"r2","collectionId":"c1","folderId":null,"name":"bin editado",` +
		`"method":"PUT","url":"http://x","headers":null,"query":null,"cookies":null,` +
		`"body":{"mode":"binary","fileId":"arqrascunho"},"auth":{"type":"inherit"},"options":{},` +
		`"position":2,"createdAt":"","updatedAt":""},"section":"body"}],"activeTabId":"r2"}`
	const when = "2026-01-01T00:00:00Z"
	if _, err := db.Exec(`
		INSERT INTO collections (id, name, auth, created_at, updated_at) VALUES
			('c1', 'API', '{"type":"bearer","token":"t"}', ?1, ?1);
		INSERT INTO folders (id, collection_id, parent_id, name, position, created_at, updated_at) VALUES
			('f1', 'c1', NULL, 'raiz', 1, ?1, ?1),
			('f2', 'c1', 'f1', 'meio', 1, ?1, ?1),
			('f3', 'c1', 'f2', 'fundo', 1, ?1, ?1);
		INSERT INTO requests (id, collection_id, folder_id, name, method, url, body, position, created_at, updated_at) VALUES
			('r1', 'c1', 'f3', 'upload', 'POST', 'http://x/up',
			 '{"mode":"multipart","fields":[{"key":"a","type":"file","fileId":"arqmultipart","enabled":true}]}', 1, ?1, ?1),
			('r2', 'c1', NULL, 'bin', 'PUT', 'http://x', '{"mode":"binary","fileId":"arqbinario"}', 2, ?1, ?1);
		INSERT INTO files (id, name, size, created_at) VALUES
			('arqmultipart', 'a', 12, ?1), ('arqbinario', 'b', 10, ?1),
			('arqrascunho', 'c', 11, ?1), ('arqorfao', 'd', 8, ?1);
		INSERT INTO ui_state (key, value, updated_at) VALUES ('workspace', ?2, ?1);
		INSERT INTO mocks (id, collection_id, name, path, body, created_at, updated_at) VALUES
			('m1', 'c1', 'm', '/x', '{}', ?1, ?1);
		INSERT INTO flows (id, collection_id, name, steps, created_at, updated_at) VALUES
			('fl1', 'c1', 'fluxo', '[{"id":"s1","requestId":"r1"}]', ?1, ?1);
		INSERT INTO cookie_jar (collection_id, domain, path, name, value, updated_at) VALUES
			('c1', 'x', '/', 'sid', '1', ?1);
		INSERT INTO mock_servers (collection_id, enabled, port, updated_at) VALUES ('c1', 1, 18081, ?1);
	`, when, rawWorkspace); err != nil {
		t.Fatalf("semear banco anterior: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	for attempt := 1; attempt <= 2; attempt++ {
		st, err := Open(path)
		if err != nil {
			t.Fatalf("abrir (vez %d): %v", attempt, err)
		}
		chain, err := st.FolderChain(ctx, new("f3"))
		if err != nil || len(chain) != 3 {
			t.Fatalf("vez %d: cadeia = %v, %v", attempt, chain, err)
		}
		for _, p := range chain {
			// Pasta antiga não pode cortar a herança da coleção.
			if p.Auth.Type != collection.AuthInherit {
				t.Errorf("vez %d: pasta %s com auth %q", attempt, p.Name, p.Auth.Type)
			}
		}
		reqs, err := st.ListRequests(ctx, "c1")
		if err != nil || len(reqs) != 2 {
			t.Fatalf("vez %d: requisições = %v, %v", attempt, reqs, err)
		}
		ws, err := st.GetWorkspace(ctx)
		if err != nil || len(ws.Tabs) != 1 || ws.Tabs[0].Draft.Body.FileID != "arqrascunho" {
			t.Fatalf("vez %d: bancada = %+v, %v", attempt, ws, err)
		}
		mocks, _ := st.ListMocks(ctx, "c1")
		flows, _ := st.ListFlows(ctx, "c1")
		cookies, _ := st.ListJarCookies(ctx, "c1")
		cfg, _ := st.GetMockConfig(ctx, "c1")
		if len(mocks) != 1 || len(flows) != 1 || len(flows[0].Steps) != 1 || len(cookies) != 1 || cfg.Port != 18081 {
			t.Errorf("vez %d: mocks=%d fluxos=%v cookies=%d porta=%d", attempt, len(mocks), flows, len(cookies), cfg.Port)
		}
		for _, id := range files[:3] {
			if _, err := st.GetFile(ctx, id); err != nil {
				t.Errorf("vez %d: arquivo %s sumiu: %v", attempt, id, err)
			}
			if _, err := os.Stat(filepath.Join(dir, "files", id)); err != nil {
				t.Errorf("vez %d: conteúdo de %s sumiu do disco: %v", attempt, id, err)
			}
		}
		if _, err := st.GetFile(ctx, "arqorfao"); err != shared.ErrNotFound {
			t.Errorf("vez %d: o órfão continua registrado: %v", attempt, err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWorkspaceReturnsDraftWithoutNilLists(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	if _, err := st.db.ExecContext(ctx, `INSERT INTO ui_state (key, value, updated_at) VALUES ('workspace', ?, '')`,
		`{"tabs":[{"id":"draft:1","draft":{"name":"nova","method":"GET","url":"http://x","body":{"mode":"graphql"}}}]}`); err != nil {
		t.Fatal(err)
	}
	ws, err := st.GetWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(ws)
	for _, want := range []string{`"pathVariables":[]`, `"examples":[]`, `"headers":[]`, `"query":[]`, `"cookies":[]`, `"graphql":{"query":""}`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("bancada sem %s: %s", want, b)
		}
	}
}

// Só referências em body/rascunho seguram arquivos; citações em texto são órfãs.
func TestCleanOrphanFilesWithNewFields(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)
	save := func(name string) string {
		t.Helper()
		f, err := st.SaveFile(ctx, name, "text/plain", strings.NewReader(name))
		if err != nil {
			t.Fatal(err)
		}
		return f.ID
	}
	fromBody, fromDraft, mentioned := save("corpo"), save("rascunho"), save("citado")

	r := &collection.Request{
		CollectionID: c.ID, Name: "r",
		Body:          collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{{Key: "a", Type: collection.FieldFile, FileID: fromBody, ContentType: "text/plain", Enabled: true}}},
		PathVariables: []shared.KeyValue{{Key: "id", Value: mentioned, Enabled: true}},
		Scripts:       script.Scripts{PreRequest: "// " + mentioned},
		Description:   mentioned,
		Examples:      []collection.Example{{Name: "e", Body: `{"fileId":"` + mentioned + `"}`}},
	}
	if err := st.CreateRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	draft := *r
	draft.Body = collection.Body{Mode: collection.BodyBinary, FileID: fromDraft}
	if err := st.SaveWorkspace(ctx, workspace.Workspace{Tabs: []workspace.OpenTab{{ID: r.ID, Draft: draft}}}); err != nil {
		t.Fatal(err)
	}

	if err := st.CleanOrphanFiles(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{fromBody, fromDraft} {
		if _, err := st.GetFile(ctx, id); err != nil {
			t.Errorf("arquivo referenciado sumiu: %v", err)
		}
	}
	if _, err := st.GetFile(ctx, mentioned); err != shared.ErrNotFound {
		t.Errorf("arquivo só citado em texto continua: %v", err)
	}
}

func TestMergeGlobalsConcurrentFromEmptyTable(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	const n = 30
	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for i := range n {
		wg.Go(func() {
			_, err := st.MergeGlobalVariables(ctx, []shared.VariablePatch{{Key: fmt.Sprintf("k%d", i), Value: "v"}})
			errs <- err
		})
		// Remover o que ainda não existe, ao mesmo tempo, não atrapalha.
		wg.Go(func() {
			_, err := st.MergeGlobalVariables(ctx, []shared.VariablePatch{{Key: fmt.Sprintf("ausente%d", i), Remove: true}})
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
	g, err := st.GetGlobals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Variables) != n {
		t.Fatalf("ficaram %d globais, quer %d", len(g.Variables), n)
	}
	for i := range n {
		want := fmt.Sprintf("k%d", i)
		if !slices.ContainsFunc(g.Variables, func(kv shared.KeyValue) bool { return kv.Key == want && kv.Enabled }) {
			t.Errorf("perdeu %s", want)
		}
	}
	var rows int
	if err := st.db.QueryRowContext(ctx, `SELECT count(*) FROM globals`).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("globals com %d linhas (%v)", rows, err)
	}
}

func TestMergeRemoveKeepsDisabledAndRacesWithSet(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := &collection.Collection{Name: "c", Variables: []shared.KeyValue{
		{Key: "guardada", Value: "x", Enabled: false},
		{Key: "guardada", Value: "y", Enabled: true},
	}}
	for i := range 20 {
		c.Variables = append(c.Variables, shared.KeyValue{Key: fmt.Sprintf("velha%d", i), Value: "v", Enabled: true})
	}
	if err := st.CreateCollection(ctx, c); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if _, err := st.MergeCollectionVariables(ctx, c.ID, []shared.VariablePatch{{Key: fmt.Sprintf("velha%d", i), Remove: true}}); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := st.MergeCollectionVariables(ctx, c.ID, []shared.VariablePatch{{Key: fmt.Sprintf("nova%d", i), Value: "1"}}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	m, err := st.MergeCollectionVariables(ctx, c.ID, []shared.VariablePatch{{Key: "guardada", Remove: true}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Report.Removed, []string{"guardada"}) {
		t.Errorf("relato = %+v", m.Report)
	}
	got, _ := st.GetCollection(ctx, c.ID)
	// Sobram as vinte novas e a linha desligada de "guardada".
	if len(got.Variables) != 21 {
		t.Fatalf("ficaram %d variáveis: %+v", len(got.Variables), got.Variables)
	}
	if got.Variables[0] != (shared.KeyValue{Key: "guardada", Value: "x"}) {
		t.Errorf("a desligada não ficou no lugar: %+v", got.Variables[0])
	}

	// Coleção que não existe continua dando ErrNotFound, inclusive ao remover.
	if _, err := st.MergeCollectionVariables(ctx, "nao-existe", []shared.VariablePatch{{Key: "a", Remove: true}}); err != shared.ErrNotFound {
		t.Errorf("coleção inexistente = %v", err)
	}
}

func TestHistoryTrimsScriptTexts(t *testing.T) {
	huge := strings.Repeat("é", 100*1024)
	resp := &execution.Response{
		Tests: []script.TestResult{{Name: "curto", Passed: true}, {Name: huge, Error: huge}},
		Script: &script.ScriptReport{
			PreRequestError: huge, TestError: huge,
			Warnings: []string{"ok", huge},
			Changes:  []script.VariableRef{{Scope: "globals", Key: huge}},
		},
	}
	got := trimResponse(resp)

	texts := []string{got.Tests[1].Name, got.Tests[1].Error, got.Script.PreRequestError,
		got.Script.TestError, got.Script.Warnings[1], got.Script.Changes[0].Key}
	for i, s := range texts {
		if len(s) > maxHistoryScriptText {
			t.Errorf("texto %d guardou %d bytes, teto %d", i, len(s), maxHistoryScriptText)
		}
		if !strings.HasSuffix(s, truncationMark) || strings.ContainsRune(s, '�') ||
			!strings.HasPrefix(s, "é") {
			t.Errorf("texto %d sem marca de corte ou com caractere partido", i)
		}
	}
	if got.Tests[0].Name != "curto" || got.Script.Warnings[0] != "ok" {
		t.Errorf("cortou o que cabia: %q, %q", got.Tests[0].Name, got.Script.Warnings[0])
	}
	// A original sai intacta: é ela que quem executou ainda vai receber.
	if resp.Tests[1].Name != huge || resp.Script.Warnings[1] != huge ||
		resp.Script.Changes[0].Key != huge || resp.Script.TestError != huge {
		t.Error("trimResponse mexeu na resposta original")
	}
}

func TestTrimResponseHandlesEmptyLists(t *testing.T) {
	cases := []*execution.Response{
		nil,
		{},
		{Tests: []script.TestResult{}, Console: []script.ConsoleEntry{}, Script: &script.ScriptReport{}},
		{Console: []script.ConsoleEntry{{Message: ""}}, Script: &script.ScriptReport{Changes: []script.VariableRef{}, Warnings: []string{}}},
	}
	for i, c := range cases {
		got := trimResponse(c)
		if (c == nil) != (got == nil) {
			t.Errorf("caso %d: trimResponse(%v) = %v", i, c, got)
		}
	}
}

func TestDuplicateExampleIDGetsNewID(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)
	r := &collection.Request{CollectionID: c.ID, Name: "r", Examples: []collection.Example{
		{ID: "e1", Name: "a"}, {ID: "e1", Name: "b"}, {Name: "c"}, {ID: "e1", Name: "d"},
	}}
	if err := st.CreateRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetRequest(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range got.Examples {
		if e.ID == "" || seen[e.ID] {
			t.Fatalf("id vazio ou repetido: %+v", got.Examples)
		}
		seen[e.ID] = true
	}
	if got.Examples[0].ID != "e1" || got.Examples[0].Name != "a" {
		t.Errorf("o primeiro perdeu o id: %+v", got.Examples[0])
	}

	// No update vale o mesmo.
	got.Examples = append(got.Examples, collection.Example{ID: "e1", Name: "e"})
	if err := st.UpdateRequest(ctx, got); err != nil {
		t.Fatal(err)
	}
	if got.Examples[4].ID == "e1" {
		t.Error("UpdateRequest manteve o id repetido")
	}
}

func TestOversizedOAuthTokenRejectedWithoutLeak(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	if err := st.PutOAuthToken(ctx, "k", []byte("antigo")); err != nil {
		t.Fatal(err)
	}
	big := []byte(strings.Repeat("z", maxOAuthToken+1))
	err := st.PutOAuthToken(ctx, "k", big)
	if err == nil {
		t.Fatal("bloco acima do teto foi aceito")
	}
	if strings.Contains(err.Error(), "zzz") {
		t.Error("a mensagem de erro cita o conteúdo do token")
	}
	if tok, ok, _ := st.GetOAuthToken(ctx, "k"); !ok || string(tok) != "antigo" {
		t.Error("a recusa trocou o token anterior")
	}
	if err := st.PutOAuthToken(ctx, "k", big[:maxOAuthToken]); err != nil {
		t.Errorf("bloco no teto exato recusado: %v", err)
	}
}
