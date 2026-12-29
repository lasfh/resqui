package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
)

func TestGenerateBodyHTTPIntegration(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Comum"})
	reqWithoutSpec := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name":   "Sem Spec",
		"method": "POST",
		"url":    "http://127.0.0.1:1/itens",
	})

	// 1. Cliente MCP é recusado com 403.
	code, raw := h.rawSyncRequest(http.MethodPost, "/api/requests/"+reqWithoutSpec+"/body/generate", map[string]any{}, map[string]string{
		handler.ClientHeader: handler.ClientMCP,
	})
	if code != http.StatusForbidden {
		t.Fatalf("MCP status = %d, queria 403: %s", code, string(raw))
	}

	// 2. Requisição sem spec OpenAPI de corpo responde 400.
	code, raw = h.rawSyncRequest(http.MethodPost, "/api/requests/"+reqWithoutSpec+"/body/generate", map[string]any{}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("sem spec status = %d, queria 400: %s", code, string(raw))
	}

	// 3. Coleção sincronizada com OpenAPI 3.0 extrai requestBody; sem cliente AI configurado, rota responde 502 upstream.
	spec := `{
		"openapi": "3.0.3",
		"info": {"title": "Pedidos", "version": "1.0.0"},
		"paths": {
			"/pedidos": {
				"post": {
					"summary": "Criar",
					"requestBody": {
						"required": true,
						"content": {
							"application/json": {
								"schema": {"type": "object", "required": ["sku"], "properties": {"sku": {"type": "string"}}}
							}
						}
					},
					"responses": {"201": {"description": "ok"}}
				}
			}
		}
	}`
	code, raw = h.rawSyncRequest(http.MethodPost, "/api/collections/sync", map[string]any{
		"key":     "file:///pedidos.json",
		"path":    "pedidos.json",
		"content": spec,
	}, nil)
	if code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("sync status = %d: %s", code, string(raw))
	}
	var syncResp struct {
		Collection struct {
			ID string `json:"id"`
		} `json:"collection"`
	}
	if err := json.Unmarshal(raw, &syncResp); err != nil {
		t.Fatal(err)
	}
	var tree []*collection.TreeNode
	if code := h.do(http.MethodGet, "/api/collections/"+syncResp.Collection.ID+"/tree", nil, &tree); code != http.StatusOK || len(tree) != 1 {
		t.Fatalf("tree status = %d, nós = %d", code, len(tree))
	}
	reqID := tree[0].ID

	var reqResp collection.Request
	if code := h.do(http.MethodGet, "/api/requests/"+reqID, nil, &reqResp); code != http.StatusOK {
		t.Fatalf("get request status = %d", code)
	}
	if !reqResp.Contract.HasRequestBody() {
		t.Fatalf("requisição sincronizada deveria trazer contract.requestBody: %+v", reqResp.Contract)
	}

	code, raw = h.rawSyncRequest(http.MethodPost, "/api/requests/"+reqID+"/body/generate", map[string]any{}, nil)
	var errResp ai.AIError
	_ = json.Unmarshal(raw, &errResp)
	if code != http.StatusBadGateway || errResp.Kind != ai.AIErrorUpstream {
		t.Fatalf("sem cliente IA status = %d corpo = %s, queria 502 upstream", code, string(raw))
	}
}
