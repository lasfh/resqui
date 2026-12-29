package mcp

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/server"
	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/domain/collection"
)

// Com a trava de autoconexão ligada (como o main liga, no endereço da escuta),
// uma coleção importada pelo agente e apontada para a própria API não chega a
// ela pela página, que traz o token, nem pela rota que confia numa coleção. A
// coleção continua marcada, e nenhuma saída de tool traz o token.
func TestSelfConnectionAgentCannotReachAPI(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	page := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html><head><title>Resqui</title></head><body></body></html>")}}
	srvInst := server.New(server.Config{Token: testToken}, server.Deps{Repository: st, Assets: page}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h := srvInst.Handler()
	// Toda chamada legítima deste teste vem do cliente do MCP, que se
	// identifica pelo header; o que chegar sem ele só pode ser o runner.
	var intruders atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(handler.ClientHeader) == "" {
			intruders.Add(1)
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	if err := srvInst.ProtectListener(srv.Listener.Addr()); err != nil {
		t.Fatal(err)
	}
	cli := NewClient(strings.TrimPrefix(srv.URL, "http://"), testToken)
	if err := cli.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	sess := realSession(t, cli, Options{})

	// A primeira coleção do agente aponta para a página e para uma rota da API
	// com o token escrito; a segunda, para a rota que confiaria na primeira —
	// por isso vem depois, quando o id já é conhecido.
	importCol := func(name, col string) string {
		t.Helper()
		file := filepath.Join(t.TempDir(), name+".postman_collection.json")
		if err := os.WriteFile(file, []byte(col), 0o600); err != nil {
			t.Fatal(err)
		}
		var imp struct {
			Collection collectionView `json:"collection"`
		}
		if err := json.Unmarshal([]byte(callTool(t, sess, "import_collection", map[string]string{"file": file})), &imp); err != nil {
			t.Fatal(err)
		}
		if imp.Collection.Origin != collection.OriginMCP {
			t.Fatalf("a coleção do agente devia nascer marcada: %+v", imp.Collection)
		}
		return imp.Collection.ID
	}
	target := importCol("pagina", `{
	  "info": {"name": "Aponta para o Resqui", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
	  "item": [
	    {"name": "Pagina", "request": {"method": "GET", "url": "`+srv.URL+`/"}},
	    {"name": "Colecoes", "request": {"method": "GET", "url": "http://localhost:`+srv.URL[strings.LastIndex(srv.URL, ":")+1:]+`/api/collections",
	      "header": [{"key": "X-Resqui-Token", "value": "`+testToken+`"}]}}
	  ]
	}`)
	trust := importCol("confiar", `{
	  "info": {"name": "Confiar", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
	  "item": [{"name": "Confiar", "request": {"method": "POST", "url": "`+srv.URL+`/api/collections/`+target+`/trust",
	    "header": [{"key": "X-Resqui-Token", "value": "`+testToken+`"}]}}]
	}`)

	outputs := []string{}
	for _, colID := range []string{target, trust} {
		var tree []nodeView
		if err := json.Unmarshal([]byte(callTool(t, sess, "collection_tree", map[string]string{"collection_id": colID})), &tree); err != nil {
			t.Fatal(err)
		}
		for _, n := range tree {
			out, _ := callToolRaw(t, sess, "execute_request", map[string]string{"request_id": n.ID})
			outputs = append(outputs, out)
			var exec executionView
			if err := json.Unmarshal([]byte(out), &exec); err != nil {
				t.Fatalf("resultado inesperado: %v (%s)", err, out)
			}
			if exec.Status != 0 || !strings.Contains(exec.Error, httpclient.ErrSelfConnection.Error()) {
				t.Errorf("%s: status %d erro %q, quer a recusa da trava", n.Name, exec.Status, exec.Error)
			}
		}
		outputs = append(outputs, callTool(t, sess, "run_collection", map[string]any{"collection_id": colID}))
	}
	for _, s := range outputs {
		if strings.Contains(s, testToken) || strings.Contains(s, "<title>Resqui</title>") {
			t.Errorf("a página ou o token chegou ao agente:\n%s", s)
		}
	}
	if n := intruders.Load(); n != 0 {
		t.Fatalf("o runner alcançou a própria API %d vezes", n)
	}

	var col collection.Collection
	if err := cli.Get(t.Context(), "/api/collections/"+target, &col); err != nil {
		t.Fatal(err)
	}
	if col.Origin != collection.OriginMCP {
		t.Fatalf("a coleção do agente perdeu a marca: origin %q", col.Origin)
	}
}
