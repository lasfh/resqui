package sqlite

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
)

func TestOAuthTokensRoundTrip(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	if tok, ok, err := st.GetOAuthToken(ctx, "nada"); err != nil || ok || tok != nil {
		t.Errorf("token inexistente = %v, %v, %v", tok, ok, err)
	}

	// Bytes que não são UTF-8 voltam idênticos: o bloco é opaco.
	opaque := []byte{0x00, 0xff, 0xfe, 'a', 0x80}
	if err := st.PutOAuthToken(ctx, "k1", opaque); err != nil {
		t.Fatal(err)
	}
	tok, ok, err := st.GetOAuthToken(ctx, "k1")
	if err != nil || !ok || !bytes.Equal(tok, opaque) {
		t.Errorf("k1 = %v, %v, %v", tok, ok, err)
	}

	// Gravar de novo troca; vazio é um token vazio, não ausência.
	if err := st.PutOAuthToken(ctx, "k1", nil); err != nil {
		t.Fatal(err)
	}
	if tok, ok, _ := st.GetOAuthToken(ctx, "k1"); !ok || tok == nil || len(tok) != 0 {
		t.Errorf("k1 depois de trocar por vazio = %v, %v", tok, ok)
	}

	if err := st.PutOAuthToken(ctx, "", []byte("x")); err == nil {
		t.Error("chave vazia foi aceita")
	}

	if err := st.PutOAuthToken(ctx, "k2", []byte("dois")); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteOAuthToken(ctx, "k1"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteOAuthToken(ctx, "k1"); err != nil {
		t.Errorf("apagar de novo deu erro: %v", err)
	}
	if _, ok, _ := st.GetOAuthToken(ctx, "k1"); ok {
		t.Error("k1 sobreviveu ao delete")
	}
	if _, ok, _ := st.GetOAuthToken(ctx, "k2"); !ok {
		t.Error("o delete de k1 levou k2")
	}

	if err := st.ClearOAuthTokens(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.GetOAuthToken(ctx, "k2"); ok {
		t.Error("k2 sobreviveu ao clear")
	}
}

func TestOAuthTokenNotExposedInListings(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	c := &collection.Collection{Name: "c", Auth: collection.Auth{Type: collection.AuthOAuth2}}
	c.Auth.SetParam("clientId", "cli")
	if err := st.CreateCollection(ctx, c); err != nil {
		t.Fatal(err)
	}
	f := newFolder(t, st, c.ID, nil, "p")
	r := &collection.Request{CollectionID: c.ID, FolderID: &f.ID, Name: "r", Auth: collection.Auth{Type: collection.AuthOAuth2}}
	if err := st.CreateRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	e := &environment.Environment{CollectionID: c.ID, Name: "e"}
	if err := st.CreateEnvironment(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := st.AddHistory(ctx, &execution.HistoryEntry{Method: "GET", URL: "http://x", Response: &execution.Response{Status: 200}}); err != nil {
		t.Fatal(err)
	}

	const marker = "tok-que-nao-pode-vazar-8c1f"
	if err := st.PutOAuthToken(ctx, c.ID+"/config", []byte(`{"access_token":"`+marker+`"}`)); err != nil {
		t.Fatal(err)
	}

	var outputs []any
	add := func(v any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		outputs = append(outputs, v)
	}
	add(st.ListCollections(ctx))
	add(st.GetCollection(ctx, c.ID))
	add(st.ListFolders(ctx, c.ID))
	add(st.GetFolder(ctx, f.ID))
	add(st.FolderChain(ctx, &f.ID))
	add(st.ListRequests(ctx, c.ID))
	add(st.GetRequest(ctx, r.ID))
	add(st.ListEnvironments(ctx, c.ID))
	add(st.ListHistory(ctx, 100))
	add(st.GetGlobals(ctx))
	add(st.GetWorkspace(ctx))

	for i, v := range outputs {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), marker) {
			// Não imprime o JSON: o teste existe para o token não aparecer.
			t.Errorf("saída %d contém o token", i)
		}
	}
}
