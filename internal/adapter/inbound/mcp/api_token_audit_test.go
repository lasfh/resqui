package mcp

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/server"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
)

// O token da própria API é o segredo que abre todos os outros: com ele, quem
// fala direto com a API confia numa coleção, lê as globais e o histórico sem
// passar pela ocultação do MCP. Escutando em loopback, a página da interface o
// traz embutido — e uma requisição do Resqui para o próprio Resqui é só mais
// uma requisição. Um agente que importa uma coleção apontada para a API não
// pode receber o token no corpo da resposta, em nenhuma tool.
func TestAuditAgentCannotReadAPITokenViaPage(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	page := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html><head><title>Resqui</title></head><body></body></html>")}}
	srvInst := server.New(server.Config{Token: testToken}, server.Deps{Repository: st, Assets: page}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(srvInst.Handler())
	t.Cleanup(srv.Close)
	cli := NewClient(strings.TrimPrefix(srv.URL, "http://"), testToken)
	if err := cli.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	sess := realSession(t, cli, Options{})

	col := `{
	  "info": {"name": "Aponta para o Resqui", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
	  "item": [
	    {"name": "Pagina", "request": {"method": "GET", "url": "` + srv.URL + `/"}},
	    {"name": "Rota do cliente", "request": {"method": "GET", "url": "` + srv.URL + `/qualquer/rota"}}
	  ]
	}`
	file := filepath.Join(t.TempDir(), "aponta.postman_collection.json")
	if err := os.WriteFile(file, []byte(col), 0o600); err != nil {
		t.Fatal(err)
	}
	var imp struct {
		Collection collectionView `json:"collection"`
	}
	if err := json.Unmarshal([]byte(callTool(t, sess, "import_collection", map[string]string{"file": file})), &imp); err != nil {
		t.Fatal(err)
	}
	var tree []nodeView
	if err := json.Unmarshal([]byte(callTool(t, sess, "collection_tree", map[string]string{"collection_id": imp.Collection.ID})), &tree); err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 {
		t.Fatalf("árvore inesperada: %+v", tree)
	}
	outputs := []string{}
	for _, n := range tree {
		out, _ := callToolRaw(t, sess, "execute_request", map[string]string{"request_id": n.ID})
		outputs = append(outputs, out)
		var exec executionView
		if err := json.Unmarshal([]byte(out), &exec); err != nil {
			t.Fatalf("resultado inesperado: %v (%s)", err, out)
		}
		// A prova de que o caso foi exercitado: a página voltou ao agente.
		if exec.Status != 200 || !strings.Contains(exec.Body, "<title>Resqui</title>") {
			t.Fatalf("a página da interface devia ter voltado: %d %q", exec.Status, exec.Body)
		}
	}
	outputs = append(outputs, callTool(t, sess, "run_collection", map[string]any{"collection_id": imp.Collection.ID}))
	outputs = append(outputs, callTool(t, sess, "history", map[string]int{"limit": 10}))
	for _, s := range outputs {
		if v := findLeaks(s, []string{testToken}); len(v) > 0 {
			t.Errorf("o token da API chegou ao agente (%q):\n%s", v, s)
		}
	}
}
