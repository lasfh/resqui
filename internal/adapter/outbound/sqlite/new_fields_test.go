package sqlite

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestCollectionStoresScripts(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	c := &collection.Collection{Name: "API", Scripts: script.Scripts{PreRequest: "console.log(1)"}}
	if err := st.CreateCollection(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetCollection(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Scripts != c.Scripts {
		t.Errorf("criada: scripts = %+v, quer %+v", got.Scripts, c.Scripts)
	}

	got.Scripts = script.Scripts{Test: "pm.test('ok', () => {})"}
	if err := st.UpdateCollection(ctx, got); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListCollections(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("listar = %v, %v", list, err)
	}
	if list[0].Scripts != (script.Scripts{Test: "pm.test('ok', () => {})"}) {
		t.Errorf("atualizada: scripts = %+v", list[0].Scripts)
	}
}

func TestFolderStoresAuthAndScripts(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	withoutAuth := &collection.Folder{CollectionID: c.ID, Name: "herda"}
	if err := st.CreateFolder(ctx, withoutAuth); err != nil {
		t.Fatal(err)
	}
	if withoutAuth.Auth.Type != collection.AuthInherit || withoutAuth.Headers == nil {
		t.Errorf("pasta criada sem auth = %+v", withoutAuth)
	}
	if got, _ := st.GetFolder(ctx, withoutAuth.ID); got.Auth.Type != collection.AuthInherit {
		t.Errorf("pasta lida sem auth = %+v", got.Auth)
	}

	auth := collection.Auth{Type: collection.AuthDigest, Username: "u", Password: "p"}
	auth.SetParam("realm", "r")
	f := &collection.Folder{CollectionID: c.ID, Name: "digest", Auth: auth,
		Scripts: script.Scripts{PreRequest: "a", Test: "b"}}
	if err := st.CreateFolder(ctx, f); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetFolder(ctx, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Auth, auth) || got.Scripts != f.Scripts {
		t.Errorf("criada: auth = %+v scripts = %+v", got.Auth, got.Scripts)
	}

	got.Auth = collection.Auth{Type: collection.AuthNone}
	got.Scripts = script.Scripts{Test: "c"}
	if err := st.UpdateFolder(ctx, got); err != nil {
		t.Fatal(err)
	}
	folders, err := st.ListFolders(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, p := range folders {
		if p.ID != f.ID {
			continue
		}
		found = true
		if p.Auth.Type != collection.AuthNone || p.Auth.Params != nil || p.Scripts != (script.Scripts{Test: "c"}) {
			t.Errorf("atualizada: %+v", p)
		}
	}
	if !found {
		t.Fatal("pasta sumiu da listagem")
	}

	// Mover não pode apagar o que só UpdateFolder grava.
	if err := st.MoveFolder(ctx, f.ID, nil, 9); err != nil {
		t.Fatal(err)
	}
	if moved, _ := st.GetFolder(ctx, f.ID); moved.Scripts.Test != "c" || moved.Auth.Type != collection.AuthNone {
		t.Errorf("movida: %+v", moved)
	}
}

func TestRequestStoresNewFields(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	auth := collection.Auth{Type: collection.AuthOAuth2}
	auth.SetParam("accessTokenUrl", "https://login/token")
	auth.SetParam("clientId", "cli")
	r := &collection.Request{
		CollectionID:  c.ID,
		Name:          "pedido",
		Description:   "# Pedido\nbusca um pedido",
		URL:           "https://api/pedidos/:id",
		PathVariables: []shared.KeyValue{{Key: "id", Value: "{{id}}", Enabled: true, Secret: true, Description: "o pedido"}},
		Body: collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{
			Query: "query { a }", Variables: `{"x":1}`, OperationName: "Q"}},
		Auth:    auth,
		Scripts: script.Scripts{PreRequest: "pm.variables.set('id', 1)", Test: "pm.test('t', () => {})"},
		Examples: []collection.Example{
			{ID: "fixo", Name: "achou", Status: 200, StatusText: "OK", Language: "json",
				Headers: []shared.KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}},
				Body:    `{"id":1}`, Method: "GET", URL: "https://api/pedidos/1"},
			{Name: "sumiu", Status: 404},
		},
	}
	if err := st.CreateRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	if r.Examples[0].ID != "fixo" || r.Examples[1].ID == "" || r.Examples[1].Headers == nil {
		t.Errorf("ids dos exemplos = %q, %q; headers = %v", r.Examples[0].ID, r.Examples[1].ID, r.Examples[1].Headers)
	}

	got, err := st.GetRequest(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	compare := func(stage string, got, want *collection.Request) {
		t.Helper()
		if got.Description != want.Description ||
			!reflect.DeepEqual(got.PathVariables, want.PathVariables) ||
			!reflect.DeepEqual(got.Body, want.Body) ||
			!reflect.DeepEqual(got.Auth, want.Auth) ||
			got.Scripts != want.Scripts ||
			!reflect.DeepEqual(got.Examples, want.Examples) {
			t.Errorf("%s:\n got  %+v\n quer %+v", stage, got, want)
		}
	}
	compare("criada", got, r)

	got.Description = ""
	got.PathVariables = nil
	got.Body = collection.Body{Mode: collection.BodyGraphQL}
	got.Auth.SetParam("clientId", "")
	got.Scripts = script.Scripts{}
	got.Examples = append(got.Examples[:1], collection.Example{Name: "novo", Status: 201})
	if err := st.UpdateRequest(ctx, got); err != nil {
		t.Fatal(err)
	}
	// UpdateRequest saneia a própria struct: a resposta conta o que o banco tem.
	if got.PathVariables == nil || got.Body.GraphQL == nil || got.Examples[1].ID == "" {
		t.Errorf("atualizada sem sanear: %+v", got)
	}
	list, err := st.ListRequests(ctx, c.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("listar = %v, %v", list, err)
	}
	compare("atualizada", list[0], got)
	if _, ok := list[0].Auth.Params["clientId"]; ok {
		t.Errorf("parâmetro apagado continua salvo: %v", list[0].Auth.Params)
	}

	// Mover também não apaga nada do que só UpdateRequest grava.
	if err := st.MoveRequest(ctx, r.ID, nil, 7); err != nil {
		t.Fatal(err)
	}
	moved, _ := st.GetRequest(ctx, r.ID)
	compare("movida", moved, got)
}

func TestNewListsAreNeverNil(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)
	r := &collection.Request{CollectionID: c.ID, Name: "vazia"}
	if err := st.CreateRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx,
		`UPDATE requests SET path_variables = 'null', saved_examples = 'null', scripts = 'null' WHERE id = ?`, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE collections SET variables = 'null', headers = 'null' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}

	got, err := st.GetRequest(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	for _, want := range []string{`"pathVariables":[]`, `"examples":[]`, `"headers":[]`, `"query":[]`, `"cookies":[]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("JSON da requisição sem %s: %s", want, b)
		}
	}
	col, _ := st.GetCollection(ctx, c.ID)
	b, _ = json.Marshal(col)
	for _, want := range []string{`"variables":[]`, `"headers":[]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("JSON da coleção sem %s: %s", want, b)
		}
	}

	// E o que se grava com lista nula vai como [], não como null.
	col.Variables, col.Headers = nil, nil
	if err := st.UpdateCollection(ctx, col); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := st.db.QueryRowContext(ctx, `SELECT variables FROM collections WHERE id = ?`, c.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if raw != "[]" {
		t.Errorf("coluna variables = %q, quer []", raw)
	}
}

func TestExamplesStayWithinCap(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)

	examples := make([]collection.Example, collection.MaxExamples+5)
	r := &collection.Request{CollectionID: c.ID, Name: "muitos", Examples: examples}
	if err := st.CreateRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetRequest(ctx, r.ID)
	if len(got.Examples) != collection.MaxExamples {
		t.Fatalf("guardou %d exemplos, quer %d", len(got.Examples), collection.MaxExamples)
	}
	seen := map[string]bool{}
	for _, e := range got.Examples {
		if e.ID == "" || seen[e.ID] {
			t.Fatalf("exemplo sem id ou com id repetido: %q", e.ID)
		}
		seen[e.ID] = true
	}
	// A lista de quem chamou não é reescrita por baixo: Normalize devolve
	// uma nova antes de os ids serem atribuídos.
	if examples[0].ID != "" {
		t.Errorf("a lista original ganhou id: %q", examples[0].ID)
	}
}

func TestDeleteCollectionRemovesNewFieldsAndKeepsGlobals(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	c := newCollection(t, st)
	f := newFolder(t, st, c.ID, nil, "p")
	r := &collection.Request{CollectionID: c.ID, FolderID: &f.ID, Name: "r",
		Examples: []collection.Example{{Name: "e"}}}
	if err := st.CreateRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveGlobals(ctx, []shared.KeyValue{{Key: "g", Value: "1", Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutOAuthToken(ctx, "k", []byte("t")); err != nil {
		t.Fatal(err)
	}

	if err := st.DeleteCollection(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetRequest(ctx, r.ID); err != shared.ErrNotFound {
		t.Errorf("requisição sobreviveu à coleção: %v", err)
	}
	if _, err := st.GetFolder(ctx, f.ID); err != shared.ErrNotFound {
		t.Errorf("pasta sobreviveu à coleção: %v", err)
	}
	if g, _ := st.GetGlobals(ctx); len(g.Variables) != 1 {
		t.Errorf("globais apagadas com a coleção: %+v", g)
	}
	if _, ok, _ := st.GetOAuthToken(ctx, "k"); !ok {
		t.Error("token apagado com a coleção")
	}
}
