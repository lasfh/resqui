package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

// workspaceTabs lê a resposta de GET ou PUT /api/workspace e devolve a
// bancada e o JSON cru de cada aba, para conferir quais chaves vieram.
func workspaceTabs(t *testing.T, origin string, raw []byte) (workspace.Workspace, []map[string]json.RawMessage) {
	t.Helper()
	var ws workspace.Workspace
	if err := json.Unmarshal(raw, &ws); err != nil {
		t.Fatalf("%s: %v %s", origin, err, raw)
	}
	var parsed struct {
		Tabs []map[string]json.RawMessage `json:"tabs"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("%s: %v", origin, err)
	}
	return ws, parsed.Tabs
}

// TestMixedWorkspaceRoundTrip: uma bancada com abas de requisição e de mock,
// misturadas, volta na mesma ordem, com o rascunho de cada mock, a marca de
// alterada e a aba ativa de mock; o PUT conta o mesmo que o GET.
func TestMixedWorkspaceRoundTrip(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Pedidos"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "listar", "method": "GET", "url": "https://exemplo.com"})
	mockID := h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "achado", "method": "GET", "path": "/pedidos/{{id}}"})

	body := map[string]any{
		"tabs": []map[string]any{
			{"id": req, "draft": map[string]any{"id": req, "collectionId": col, "name": "listar", "url": "https://exemplo.com/editada"}, "section": "headers", "dirty": true, "changed": []string{"url"}},
			{"id": "mock:" + mockID, "kind": "mock", "dirty": true, "mock": map[string]any{
				"id": mockID, "collectionId": col, "name": "achado", "method": "GET", "path": "/pedidos/{{id}}",
				"status": 404, "headers": []map[string]any{{"key": "X-A", "value": "1", "enabled": true}},
				"body": "{}", "contentType": "application/json", "delayMs": 0, "kind": "", "code": "", "enabled": true,
				"position": 0, "createdAt": "", "updatedAt": "",
			}},
			{"id": "draft:1", "draft": map[string]any{"id": "draft:1", "collectionId": col, "name": "nova", "method": "POST"}},
			{"id": "mock:novo:1", "kind": "mock", "mock": map[string]any{
				"id": "", "collectionId": col, "name": "Novo mock", "method": "POST", "path": "/pedidos",
				"status": 201, "headers": []any{}, "kind": "code", "code": "function handle(req, ctx) {\n  return { status: 201 }\n}\n", "enabled": true,
			}},
		},
		"activeTabId": "mock:novo:1",
	}
	code, put := h.rawSyncRequest(http.MethodPut, "/api/workspace", body, nil)
	if code != http.StatusOK {
		t.Fatalf("PUT = %d %s", code, put)
	}
	code, get := h.rawSyncRequest(http.MethodGet, "/api/workspace", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("GET = %d", code)
	}
	if !bytes.Equal(bytes.TrimSpace(put), bytes.TrimSpace(get)) {
		t.Errorf("PUT devolveu\n%s\nGET devolve\n%s", put, get)
	}

	ws, rawTabs := workspaceTabs(t, "GET", get)
	ids := make([]string, len(ws.Tabs))
	for i, tab := range ws.Tabs {
		ids[i] = tab.ID
	}
	if strings.Join(ids, ",") != req+",mock:"+mockID+",draft:1,mock:novo:1" || ws.ActiveTabID != "mock:novo:1" {
		t.Fatalf("abas = %v, ativa = %q", ids, ws.ActiveTabID)
	}
	if ws.Tabs[0].Draft.URL != "https://exemplo.com/editada" || ws.Tabs[0].Section != "headers" || !ws.Tabs[0].Dirty {
		t.Errorf("aba de requisição = %+v", ws.Tabs[0])
	}
	// As abas de requisição saem como sempre saíram: sem as chaves novas.
	for _, i := range []int{0, 2} {
		for _, key := range []string{"kind", "mock"} {
			if _, ok := rawTabs[i][key]; ok {
				t.Errorf("aba de requisição %s saiu com %q", ws.Tabs[i].ID, key)
			}
		}
	}
	saved := ws.Tabs[1]
	if saved.Kind != workspace.OpenTabKindMock || !saved.Dirty || saved.Mock == nil ||
		saved.Mock.Status != 404 || len(saved.Mock.Headers) != 1 || saved.Mock.Body != "{}" {
		t.Errorf("aba do mock salvo = %+v / %+v", saved, saved.Mock)
	}
	created := ws.Tabs[3]
	if created.Kind != workspace.OpenTabKindMock || created.Dirty || created.Mock == nil || !created.Mock.IsCode() ||
		!strings.Contains(created.Mock.Code, "status: 201") || created.Mock.CollectionID != col {
		t.Errorf("aba do mock novo = %+v / %+v", created, created.Mock)
	}

	// Gravar a bancada não mexe no mock salvo: o rascunho é só da aba.
	var onServer dommock.Mock
	h.do(http.MethodGet, "/api/mocks/"+mockID, nil, &onServer)
	if onServer.Status != 200 || len(onServer.Headers) != 0 {
		t.Errorf("o mock no servidor mudou com a bancada: %+v", onServer)
	}
}

// TestLegacyWorkspaceWithoutNewFields: a bancada que a interface de antes grava
// (sem kind nem mock) continua aceita e volta como sempre voltou.
func TestLegacyWorkspaceWithoutNewFields(t *testing.T) {
	h := newHarness(t)
	body := map[string]any{
		"tabs": []map[string]any{
			{"id": "r1", "draft": map[string]any{"id": "r1", "name": "listar", "url": "https://exemplo.com"}, "section": "body"},
			{"id": "draft:2", "draft": map[string]any{"id": "draft:2", "name": "nova"}},
		},
		"activeTabId": "draft:2",
	}
	code, put := h.rawSyncRequest(http.MethodPut, "/api/workspace", body, nil)
	if code != http.StatusOK {
		t.Fatalf("PUT = %d %s", code, put)
	}
	ws, rawTabs := workspaceTabs(t, "PUT", put)
	if len(ws.Tabs) != 2 || ws.Tabs[0].Section != "body" || ws.Tabs[1].Draft.Name != "nova" || ws.ActiveTabID != "draft:2" {
		t.Fatalf("bancada = %+v", ws)
	}
	for _, tab := range rawTabs {
		for _, key := range []string{"kind", "mock"} {
			if _, ok := tab[key]; ok {
				t.Errorf("a bancada antiga voltou com %q", key)
			}
		}
	}
}

// TestWorkspaceWithMalformedTabs: o que a interface não tem como reabrir sai
// (tipo desconhecido, aba de mock sem o mock); o que sobra numa aba de
// requisição sai também; lista nula vira vazia. Tipo errado é corpo ruim.
func TestWorkspaceWithMalformedTabs(t *testing.T) {
	h := newHarness(t)
	body := map[string]any{
		"tabs": []map[string]any{
			{"id": "r1", "draft": map[string]any{"name": "a"}, "mock": map[string]any{"name": "sobra"}},
			{"id": "fluxo:1", "kind": "fluxo", "draft": map[string]any{"name": "de uma versão nova"}},
			{"id": "mock:m1", "kind": "mock"},
			{"id": "mock:m2", "kind": "mock", "mock": map[string]any{"name": "m2", "headers": nil}, "draft": map[string]any{"name": "não vale"}},
		},
		"activeTabId": "fluxo:1",
	}
	code, put := h.rawSyncRequest(http.MethodPut, "/api/workspace", body, nil)
	if code != http.StatusOK {
		t.Fatalf("PUT = %d %s", code, put)
	}
	for origin, raw := range map[string][]byte{"PUT": put, "GET": h.cru(http.MethodGet, "/api/workspace")} {
		ws, rawTabs := workspaceTabs(t, origin, raw)
		if len(ws.Tabs) != 2 || ws.Tabs[0].ID != "r1" || ws.Tabs[1].ID != "mock:m2" {
			t.Fatalf("%s: abas = %+v", origin, ws.Tabs)
		}
		if _, ok := rawTabs[0]["mock"]; ok {
			t.Errorf("%s: a aba de requisição guardou o mock de sobra", origin)
		}
		if m := ws.Tabs[1].Mock; m == nil || m.Headers == nil || m.Name != "m2" {
			t.Errorf("%s: mock = %+v", origin, m)
		}
		if ws.Tabs[1].Draft.Name != "" {
			t.Errorf("%s: o rascunho de requisição da aba de mock deveria vir vazio: %+v", origin, ws.Tabs[1].Draft)
		}
		if strings.Contains(string(raw), `"headers":null`) {
			t.Errorf("%s: lista nula na bancada: %s", origin, raw)
		}
		// A ativa fica como veio: a interface cai na primeira quando ela não existe.
		if ws.ActiveTabID != "fluxo:1" {
			t.Errorf("%s: aba ativa = %q", origin, ws.ActiveTabID)
		}
	}

	invalid := map[string]map[string]any{
		"mock como texto":       {"id": "mock:m1", "kind": "mock", "mock": "achado"},
		"tipo como número":      {"id": "mock:m1", "kind": 1, "mock": map[string]any{}},
		"campo desconhecido":    {"id": "mock:m1", "kind": "mock", "mock": map[string]any{"rota": "/x"}},
		"data que não é data":   {"id": "mock:m1", "kind": "mock", "mock": map[string]any{"updatedAt": "ontem"}},
		"headers que não lista": {"id": "mock:m1", "kind": "mock", "mock": map[string]any{"headers": "X-A: 1"}},
	}
	for name, tab := range invalid {
		body := map[string]any{"tabs": []map[string]any{tab}, "activeTabId": ""}
		if code, raw := h.rawSyncRequest(http.MethodPut, "/api/workspace", body, nil); code != http.StatusBadRequest {
			t.Errorf("%s: PUT = %d %s, quer 400", name, code, raw)
		}
	}
	// Uma recusa não apaga a bancada que estava gravada.
	ws, _ := workspaceTabs(t, "GET depois das recusas", h.cru(http.MethodGet, "/api/workspace"))
	if len(ws.Tabs) != 2 {
		t.Errorf("a bancada mudou com um PUT recusado: %+v", ws.Tabs)
	}
}

// cru faz o pedido sem corpo e devolve a resposta crua, falhando o teste se
// ela não for 200.
func (h *harness) cru(method, path string) []byte {
	h.t.Helper()
	code, raw := h.rawSyncRequest(method, path, nil, nil)
	if code != http.StatusOK {
		h.t.Fatalf("%s %s = %d %s", method, path, code, raw)
	}
	return raw
}
