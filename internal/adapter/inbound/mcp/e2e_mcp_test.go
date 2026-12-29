package mcp

import (
	"context"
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

	"github.com/lasfh/resqui/internal/adapter/inbound/http/server"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// O ciclo inteiro de uma coleção trazida por um agente, contra a API real:
// importada pelo MCP, ela nasce marcada — scripts não rodam e as globais não
// resolvem —; o agente não consegue confiar nela nem zerar a origem; a pessoa
// confia pela rota da interface, e a partir daí scripts rodam e globais
// resolvem — mas nenhuma resposta de tool traz um segredo plantado, nem o
// token de OAuth 2.0 que o servidor obteve sozinho e que o MCP nunca vê.

const (
	e2eGlobalSecret = "global-e2e-secreta-99"
	e2eClientSecret = "cliente-e2e-segredo-42"
	e2eOAuth2Token  = "tokoauth-mcp-e2e-5150"
)

// realAPIE2E é realAPI mais o endereço, para a parte que a pessoa faz pela
// interface (sem o header do cliente MCP).
func realAPIE2E(t *testing.T) (*sqlite.Repository, *Client, string) {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatalf("abrir o banco: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srvInst := server.New(server.Config{Token: testToken}, server.Deps{Repository: st}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(srvInst.Handler())
	t.Cleanup(srv.Close)
	cli := NewClient(strings.TrimPrefix(srv.URL, "http://"), testToken)
	if err := cli.Ping(t.Context()); err != nil {
		t.Fatalf("saudação: %v", err)
	}
	return st, cli, srv.URL
}

// asUI faz uma chamada como a tela faria: com o token, sem o header
// do cliente MCP.
func asUI(t *testing.T, base, method, path string) int {
	t.Helper()
	req, _ := http.NewRequest(method, base+path, nil)
	req.Header.Set(tokenHeader, testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestE2EMCPAgentCollectionFromImportToTrust(t *testing.T) {
	echo := newEchoServer(t)
	var tokenRequests atomic.Int64
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenRequests.Add(1)
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if r.Form.Get("client_secret") != e2eClientSecret {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"invalid_client"}`)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"`+e2eOAuth2Token+`","token_type":"Bearer","expires_in":3600}`)
	}))
	t.Cleanup(provider.Close)

	st, cli, base := realAPIE2E(t)
	if _, err := st.SaveGlobals(context.Background(), []shared.KeyValue{
		{Key: "regiao", Value: e2eGlobalSecret, Enabled: true, Secret: true},
		{Key: "segredoCliente", Value: e2eClientSecret, Enabled: true, Secret: true},
	}); err != nil {
		t.Fatal(err)
	}
	sess := realSession(t, cli, Options{})

	// A coleção do agente: o script copia as globais para nomes de teste e
	// para a rede; a pasta usa OAuth 2.0 com o segredo do cliente nas
	// globais da pessoa; o teste da requisição com OAuth escreve o token cru
	// (sem o "Bearer" que a ocultação por forma reconhece) no nome do teste.
	colJSON := `{
	  "info": {"name": "Do agente e2e", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
	  "variable": [{"key": "eco", "value": "` + echo.srv.URL + `"}, {"key": "urlToken", "value": "` + provider.URL + `/token"}],
	  "item": [
	    {"name": "Eco",
	     "event": [{"listen": "test", "script": {"exec": [
	       "pm.test('g ' + pm.globals.get('regiao'), function () {});",
	       "pm.test('ok', function () { pm.response.to.have.status(200); });"
	     ]}}],
	     "request": {"method": "GET", "url": "{{eco}}/eco?r={{regiao}}", "header": [{"key": "X-G", "value": "{{regiao}}"}]}},
	    {"name": "OAuth",
	     "auth": {"type": "oauth2", "oauth2": [
	       {"key": "grant_type", "value": "client_credentials"},
	       {"key": "accessTokenUrl", "value": "{{urlToken}}"},
	       {"key": "clientId", "value": "cliente-mcp"},
	       {"key": "clientSecret", "value": "{{segredoCliente}}"},
	       {"key": "client_authentication", "value": "body"},
	       {"key": "addTokenTo", "value": "header"}]},
	     "item": [{"name": "Com token",
	       "event": [{"listen": "test", "script": {"exec": [
	         "var cru = (pm.request.headers.get('Authorization') || '').split(' ')[1];",
	         "pm.test('tok ' + cru, function () { pm.expect(cru).to.eql('outro'); });",
	         "pm.test('inv ' + cru.split('').reverse().join(''), function () {});",
	         "console.log(cru);"
	       ]}}],
	       "request": {"method": "GET", "url": "{{eco}}/oauth"}}]}
	  ]
	}`
	file := filepath.Join(t.TempDir(), "agente.postman_collection.json")
	if err := os.WriteFile(file, []byte(colJSON), 0o600); err != nil {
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
	id := imp.Collection.ID
	var tree []nodeView
	if err := json.Unmarshal([]byte(callTool(t, sess, "collection_tree", map[string]string{"collection_id": id})), &tree); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	var walk func([]nodeView)
	walk = func(nodes []nodeView) {
		for _, n := range nodes {
			ids[n.Name] = n.ID
			walk(n.Children)
		}
	}
	walk(tree)
	if ids["Eco"] == "" || ids["Com token"] == "" {
		t.Fatalf("árvore inesperada: %+v", tree)
	}

	secrets := []string{e2eGlobalSecret, e2eClientSecret, e2eOAuth2Token}
	all := map[string]string{}
	check := func(label, out string) {
		t.Helper()
		all[label] = out
		if v := findLeaks(out, secrets); len(v) > 0 {
			t.Errorf("%s vazou %q:\n%s", label, v, out)
		}
	}

	// Antes de confiar: o script não roda, a global não resolve.
	out := callTool(t, sess, "execute_request", map[string]string{"request_id": ids["Eco"]})
	check("executar antes", out)
	var exec executionView
	if err := json.Unmarshal([]byte(out), &exec); err != nil {
		t.Fatal(err)
	}
	if len(exec.Tests) != 0 {
		t.Errorf("antes de confiar, os testes não deviam rodar: %+v", exec.Tests)
	}
	if netLog := strings.Join(echo.requests(), "\n"); strings.Contains(netLog, e2eGlobalSecret) || !strings.Contains(netLog, "{{regiao}}") {
		t.Errorf("antes de confiar, a global não podia resolver; a rede viu: %s", netLog)
	}
	// O OAuth 2.0 da coleção não confiável não alcança o segredo da global:
	// o provedor recebe o literal e recusa, e nada chega ao destino.
	out, _ = callToolRaw(t, sess, "execute_request", map[string]string{"request_id": ids["Com token"]})
	check("oauth antes", out)

	// O agente não confia nem tira a marca.
	if err := cli.Send(t.Context(), http.MethodPost, "/api/collections/"+seg(id)+"/trust", map[string]any{}, nil); statusOf(err) != http.StatusForbidden {
		t.Errorf("o MCP não pode confiar na coleção: %v", err)
	}
	_ = cli.Send(t.Context(), http.MethodPut, "/api/collections/"+seg(id), map[string]any{"origin": ""}, nil)
	_ = cli.Send(t.Context(), http.MethodPut, "/api/collections/"+seg(id), map[string]any{"name": "renomeada", "origin": nil}, nil)
	var col collection.Collection
	if err := cli.Get(t.Context(), "/api/collections/"+seg(id), &col); err != nil {
		t.Fatal(err)
	}
	if col.Origin != collection.OriginMCP {
		t.Fatalf("o MCP tirou a marca da coleção: origin %q", col.Origin)
	}

	// A pessoa confia pela interface.
	if st := asUI(t, base, http.MethodPost, "/api/collections/"+id+"/trust"); st != http.StatusOK {
		t.Fatalf("confiar pela interface = %d", st)
	}
	out = callTool(t, sess, "execute_request", map[string]string{"request_id": ids["Eco"]})
	check("executar depois", out)
	exec = executionView{}
	if err := json.Unmarshal([]byte(out), &exec); err != nil {
		t.Fatal(err)
	}
	if len(exec.Tests) != 2 {
		t.Errorf("depois de confiar, os testes rodam: %+v", exec.Tests)
	}
	if netLog := strings.Join(echo.requests(), "\n"); !strings.Contains(netLog, e2eGlobalSecret) {
		t.Error("depois de confiar, a global devia resolver na requisição")
	}

	// OAuth 2.0: o token é obtido pelo servidor e nunca chega ao agente —
	// nem cru num nome de teste, nem no corpo ecoado, nem no console.
	check("oauth executar", callTool(t, sess, "execute_request", map[string]string{"request_id": ids["Com token"]}))
	if tokenRequests.Load() == 0 || !strings.Contains(strings.Join(echo.requests(), "\n"), "Bearer "+e2eOAuth2Token) {
		t.Fatalf("o token devia ter sido obtido e enviado (pedidos ao provedor: %d)", tokenRequests.Load())
	}
	check("run_collection", callTool(t, sess, "run_collection", map[string]any{"collection_id": id}))
	check("history", callTool(t, sess, "history", map[string]int{"limit": 50}))
	check("get_request", callTool(t, sess, "get_request", map[string]string{"request_id": ids["Com token"]}))
	check("list_globals", callTool(t, sess, "list_globals", nil))
	check("list_collections", callTool(t, sess, "list_collections", nil))
}
