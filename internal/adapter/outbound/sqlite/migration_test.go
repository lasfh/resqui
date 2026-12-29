package sqlite

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// previousVersionDB cria um banco com testdata/schema_fases_1_2.sql populado.
func previousVersionDB(t *testing.T) string {
	t.Helper()
	prevSchema, err := os.ReadFile(filepath.Join("testdata", "schema_fases_1_2.sql"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "anterior.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(prevSchema)); err != nil {
		t.Fatalf("aplicar schema anterior: %v", err)
	}
	const when = "2026-01-01T00:00:00Z"
	if _, err := db.Exec(`
		INSERT INTO collections (id, name, auth, variables, options, created_at, updated_at) VALUES
			('c1', 'API', '{"type":"bearer","token":"{{tok}}"}', '[{"key":"tok","value":"abc","enabled":true}]',
			 '{"timeoutSeconds":7,"followRedirects":true,"httpVersion":"http2"}', ?1, ?1);
		INSERT INTO folders (id, collection_id, name, headers, position, created_at, updated_at) VALUES
			('f1', 'c1', 'v1', '[{"key":"X-Pasta","value":"p","enabled":true}]', 1, ?1, ?1);
		INSERT INTO requests (id, collection_id, folder_id, name, method, url, query, body, auth, position, created_at, updated_at) VALUES
			('r1', 'c1', 'f1', 'listar', 'POST', 'https://exemplo.com/users/:id',
			 '[{"key":"q","value":"1","enabled":true}]', '{"mode":"raw","raw":"{}"}', '{"type":"inherit"}', 1, ?1, ?1);
		INSERT INTO environments (id, collection_id, name, variables, created_at, updated_at) VALUES
			('e1', 'c1', 'prod', '[{"key":"host","value":"h","enabled":true}]', ?1, ?1);
		INSERT INTO history (id, request_id, name, method, url, status, response, created_at) VALUES
			('h1', 'r1', 'listar', 'POST', 'https://exemplo.com/users/1', 200, '{"status":200,"body":"ok"}', ?1);
	`, when); err != nil {
		t.Fatalf("semear banco anterior: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// Abre duas vezes para validar migração e idempotência.
func TestPreviousVersionDBOpensAndGainsNewColumns(t *testing.T) {
	ctx := t.Context()
	path := previousVersionDB(t)

	expected := map[string][]string{
		"collections":  {"scripts", "origin"},
		"folders":      {"auth", "scripts"},
		"requests":     {"description", "path_variables", "scripts", "saved_examples"},
		"globals":      {"id", "variables", "updated_at"},
		"oauth_tokens": {"key", "token", "updated_at"},
	}

	for i := range 2 {
		st, err := Open(path)
		if err != nil {
			t.Fatalf("abrir (vez %d): %v", i+1, err)
		}

		for table, cols := range expected {
			has, err := st.columnsOf(ctx, table)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range cols {
				if !slices.Contains(has, c) {
					t.Errorf("vez %d: %s sem a coluna %s (tem %v)", i+1, table, c, has)
				}
			}
		}

		col, err := st.GetCollection(ctx, "c1")
		if err != nil {
			t.Fatalf("coleção: %v", err)
		}
		if col.Auth.Token != "{{tok}}" || col.Options.TimeoutSeconds != 7 || len(col.Variables) != 1 {
			t.Errorf("vez %d: coleção perdeu dados: %+v", i+1, col)
		}

		folder, err := st.GetFolder(ctx, "f1")
		if err != nil {
			t.Fatalf("pasta: %v", err)
		}
		if len(folder.Headers) != 1 {
			t.Errorf("vez %d: pasta perdeu os headers: %+v", i+1, folder.Headers)
		}

		req, err := st.GetRequest(ctx, "r1")
		if err != nil {
			t.Fatalf("requisição: %v", err)
		}
		if req.URL != "https://exemplo.com/users/:id" || req.Method != "POST" ||
			req.Body.Raw != "{}" || len(req.Query) != 1 {
			t.Errorf("vez %d: requisição perdeu dados: %+v", i+1, req)
		}
		if req.PathVariables == nil || req.Examples == nil {
			t.Errorf("vez %d: listas novas nulas: pathVariables=%v examples=%v", i+1, req.PathVariables, req.Examples)
		}

		env, err := st.GetEnvironment(ctx, "e1")
		if err != nil || len(env.Variables) != 1 {
			t.Errorf("vez %d: ambiente = %+v, %v", i+1, env, err)
		}
		hist, err := st.ListHistory(ctx, 10)
		if err != nil || len(hist) != 1 || hist[0].Response == nil || hist[0].Response.Body != "ok" {
			t.Errorf("vez %d: histórico = %+v, %v", i+1, hist, err)
		}

		if i == 0 {
			// O que era padrão vem com o padrão da coluna.
			if folder.Auth.Type != collection.AuthInherit || !folder.Scripts.Empty() || !col.Scripts.Empty() {
				t.Errorf("pasta antiga = %+v, coleção scripts = %+v", folder, col.Scripts)
			}
			// Antes não havia como um agente criar coleção: a antiga é da
			// pessoa, e confiável.
			if !col.Trusted() {
				t.Errorf("coleção de banco antigo nasceu não confiável: origin=%q", col.Origin)
			}
			if len(req.PathVariables) != 0 || len(req.Examples) != 0 || req.Description != "" || !req.Scripts.Empty() {
				t.Errorf("requisição antiga com campos novos preenchidos: %+v", req)
			}
			g, err := st.GetGlobals(ctx)
			if err != nil || g.Variables == nil || len(g.Variables) != 0 {
				t.Errorf("globais de banco antigo = %+v, %v", g, err)
			}

			// Grava nas colunas novas pelos caminhos normais: a segunda
			// abertura tem de encontrar tudo.
			col.Scripts = script.Scripts{PreRequest: "pm.variables.set('a', 1)"}
			col.Origin = collection.OriginMCP
			if err := st.UpdateCollection(ctx, col); err != nil {
				t.Fatal(err)
			}
			folder.Auth = collection.Auth{Type: collection.AuthBasic, Username: "u"}
			if err := st.UpdateFolder(ctx, folder); err != nil {
				t.Fatal(err)
			}
			req.PathVariables = []shared.KeyValue{{Key: "id", Value: "42", Enabled: true}}
			req.Examples = []collection.Example{{Name: "ok", Status: 200, Body: "{}"}}
			req.Description = "lista os usuários"
			if err := st.UpdateRequest(ctx, req); err != nil {
				t.Fatal(err)
			}
			if _, err := st.SaveGlobals(ctx, []shared.KeyValue{{Key: "g", Value: "1", Enabled: true}}); err != nil {
				t.Fatal(err)
			}
			if err := st.PutOAuthToken(ctx, "k", []byte("t")); err != nil {
				t.Fatal(err)
			}
		} else {
			if col.Scripts.PreRequest == "" || folder.Auth.Type != collection.AuthBasic || folder.Auth.Username != "u" {
				t.Errorf("segunda abertura perdeu coleção/pasta: %+v / %+v", col.Scripts, folder.Auth)
			}
			if col.Origin != collection.OriginMCP {
				t.Errorf("segunda abertura perdeu a origem da coleção: %q", col.Origin)
			}
			// saved_examples não pode ter o destino da coluna examples, que
			// a migração dos mocks consome a cada abertura.
			if len(req.Examples) != 1 || req.Examples[0].Name != "ok" || req.Examples[0].ID == "" ||
				len(req.PathVariables) != 1 || req.Description != "lista os usuários" {
				t.Errorf("segunda abertura perdeu a requisição: %+v", req)
			}
			g, _ := st.GetGlobals(ctx)
			if len(g.Variables) != 1 {
				t.Errorf("segunda abertura perdeu as globais: %+v", g)
			}
			if tok, ok, err := st.GetOAuthToken(ctx, "k"); err != nil || !ok || string(tok) != "t" {
				t.Errorf("segunda abertura perdeu o token: ok=%v err=%v", ok, err)
			}
			mocks, err := st.ListMocks(ctx, "c1")
			if err != nil || len(mocks) != 0 {
				t.Errorf("exemplo salvo virou mock: %+v, %v", mocks, err)
			}
		}

		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// JSON inválido deve cair em inherit para não cortar a autenticação herdada.
func TestFolderWithInvalidJSONDefaultsToInheritAuth(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)
	f := newFolder(t, st, c.ID, nil, "p")

	for _, raw := range []string{`{}`, `null`, `quebrado`, `{"type":""}`} {
		if _, err := st.db.ExecContext(ctx, `UPDATE folders SET auth = ?, scripts = ?, headers = 'null' WHERE id = ?`,
			raw, raw, f.ID); err != nil {
			t.Fatal(err)
		}
		got, err := st.GetFolder(ctx, f.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Auth.Type != collection.AuthInherit || got.Headers == nil {
			t.Errorf("auth %q: pasta = %+v", raw, got)
		}
	}
}
