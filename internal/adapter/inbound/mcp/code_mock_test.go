package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lasfh/resqui/internal/domain/mock"
)

// O mock com código aparece pelo MCP com type "code", sem status,
// Content-Type nem corpo — que não valem para ele e descreveriam outra
// resposta — e sem o código. O mock fixo continua como antes.
func TestCodeMockInMCPView(t *testing.T) {
	const code = "function handle(req, ctx) { return {status: 201, body: {n: 11}}; } // CODIGO-SECRETO"
	mocks := []*mock.Mock{
		{ID: "m1", Name: "fixo", Method: "GET", Path: "/fixo", Status: 202, ContentType: "application/json", Body: `["a"]`, Enabled: true},
		// Criado com código: status e Content-Type gravados com o padrão.
		{ID: "m2", Name: "bom", Method: "GET", Path: "/bom", Status: 200, ContentType: "application/json", Kind: mock.MockKindCode, Code: code, Enabled: true},
		// Convertido de fixo: o corpo antigo ficou gravado.
		{ID: "m3", Name: "conv", Method: "POST", Path: "/conv", Status: 200, ContentType: "text/plain", Body: "corpo-velho", Kind: mock.MockKindCode, Code: code, DelayMS: 50},
	}
	mux := http.NewServeMux()
	respond := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, map[string]string{"status": "ok", "service": "resqui"})
	})
	mux.HandleFunc("GET /api/collections/c1/mocks", func(w http.ResponseWriter, _ *http.Request) { respond(w, mocks) })
	mux.HandleFunc("POST /api/collections/c1/mocks", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		respond(w, mocks[1])
	})
	api := httptest.NewServer(mux)
	t.Cleanup(api.Close)
	cli := NewClient(strings.TrimPrefix(api.URL, "http://"), testToken)
	if err := cli.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	srvTransport, cliTransport := mcp.NewInMemoryTransports()
	go func() { _ = BuildServer(cli, Options{}).Run(t.Context(), srvTransport) }()
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil).Connect(t.Context(), cliTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sess.Close() })

	out := callTool(t, sess, "list_mocks", map[string]string{"collection_id": "c1"})
	if strings.Contains(out, "CODIGO-SECRETO") || strings.Contains(out, "function handle") {
		t.Fatalf("o código vazou: %s", out)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 3 {
		t.Fatalf("list_mocks = %s (%v)", out, err)
	}
	fixed, good, conv := list[0], list[1], list[2]
	if _, has := fixed["type"]; has || fixed["status"] != float64(202) || fixed["contentType"] != "application/json" || fixed["body"] != `["a"]` {
		t.Errorf("mock fixo = %v", fixed)
	}
	for _, m := range []map[string]any{good, conv} {
		if m["type"] != "code" {
			t.Errorf("%v sem type code", m)
		}
		for _, field := range []string{"status", "contentType", "body", "codigo", "code"} {
			if _, has := m[field]; has {
				t.Errorf("mock com código traz %q: %v", field, m)
			}
		}
	}
	if conv["delayMs"] != float64(50) || conv["method"] != "POST" || conv["path"] != "/conv" || good["enabled"] != true || conv["enabled"] != false {
		t.Errorf("os outros campos mudaram: %v %v", good, conv)
	}

	created := callTool(t, sess, "create_mock", map[string]any{"collection_id": "c1", "name": "bom", "method": "GET", "path": "/bom"})
	var m map[string]any
	if err := json.Unmarshal([]byte(created), &m); err != nil || m["type"] != "code" || m["status"] != nil || strings.Contains(created, "CODIGO-SECRETO") {
		t.Errorf("create_mock = %s", created)
	}
}
