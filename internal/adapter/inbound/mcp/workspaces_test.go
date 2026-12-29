package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeInstanceSource struct {
	list []InstanceInfo
}

func (f *fakeInstanceSource) List() []InstanceInfo {
	return f.list
}

func startAPIWithCollection(t *testing.T, id, name, token string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"service":"resqui","status":"ok"}`))
		case "/api/collections":
			if r.Header.Get(tokenHeader) != token {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": id, "name": name, "variables": []any{}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestWorkspacesListAndSelect(t *testing.T) {
	srvA := startAPIWithCollection(t, "col-a", "Projeto A", "tok-a")
	srvB := startAPIWithCollection(t, "col-b", "Projeto B", "tok-b")
	addrA := strings.TrimPrefix(srvA.URL, "http://")
	addrB := strings.TrimPrefix(srvB.URL, "http://")

	src := &fakeInstanceSource{list: []InstanceInfo{
		{ID: "pid-101", Kind: "vscode", Addr: addrA, Token: "tok-a", Workspaces: []string{"/work/a"}},
		{ID: "pid-202", Kind: "vscode", Addr: addrB, Token: "tok-b", Workspaces: []string{"/work/b"}},
	}}

	cli := NewClient(addrA, "tok-a")
	srv := BuildServer(cli, Options{ReadOnly: true, Instances: src})
	t1, t2 := mcp.NewInMemoryTransports()
	ctx := t.Context()
	go func() { _ = srv.Run(ctx, t1) }()
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1.0"}, nil).Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer sess.Close()

	// list_workspaces não pode vazar token nem endereço.
	list := callTool(t, sess, "list_workspaces", nil)
	if strings.Contains(list, "tok-a") || strings.Contains(list, "tok-b") || strings.Contains(list, addrA) {
		t.Fatalf("list_workspaces vazou dados internos: %s", list)
	}
	if !strings.Contains(list, `"pid-101"`) || !strings.Contains(list, `"active":true`) {
		t.Fatalf("list_workspaces inesperado: %s", list)
	}

	if got := callTool(t, sess, "list_collections", nil); !strings.Contains(got, "Projeto A") {
		t.Fatalf("esperava Projeto A antes da troca, obteve %s", got)
	}

	// Troca por caminho do workspace.
	callTool(t, sess, "select_workspace", map[string]any{"workspace": "/work/b/subpasta"})
	if got := callTool(t, sess, "list_collections", nil); !strings.Contains(got, "Projeto B") {
		t.Fatalf("esperava Projeto B após troca por workspace, obteve %s", got)
	}

	// Troca de volta por id.
	callTool(t, sess, "select_workspace", map[string]any{"id": "pid-101"})
	if got := callTool(t, sess, "list_collections", nil); !strings.Contains(got, "Projeto A") {
		t.Fatalf("esperava Projeto A após troca por id, obteve %s", got)
	}

	// Erros claros para entrada ausente e id inexistente.
	if _, errFlag := callToolRaw(t, sess, "select_workspace", map[string]any{}); !errFlag {
		t.Fatalf("esperava erro sem id nem workspace")
	}
	if _, errFlag := callToolRaw(t, sess, "select_workspace", map[string]any{"id": "pid-999"}); !errFlag {
		t.Fatalf("esperava erro para id inexistente")
	}
}
