package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

// Ao sair do documento e voltar (ex.: troca de branch), a operação retoma o
// mesmo id para manter válidos os passos de fluxo e o histórico.
func TestSyncRemovedAndReturnedOperationReusesID(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	t.Cleanup(target.Close)
	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	col := res.Collection.ID
	_, before := h.arvore(col)
	stores, getPet := before["Lojas"].ID, before["Buscar"].ID
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "caminho",
		"steps": []map[string]any{{"requestId": stores}, {"requestId": getPet}}})
	draft := h.requisicao(stores)
	draft.URL = target.URL + "/lojas"
	if code := h.do(http.MethodPost, "/api/requests/"+stores+"/run", map[string]any{"request": draft}, nil); code != http.StatusOK {
		t.Fatalf("executar = %d", code)
	}

	// Na v2, Lojas sai do documento.
	code, res := h.syncDoc(petsKey, "", petsPath, petsDocV2)
	if code != http.StatusOK || res.Requests.Removed != 1 || len(res.OrphanFlowSteps) != 1 {
		t.Fatalf("v2 = %d %+v", code, res)
	}
	if code := h.do(http.MethodGet, "/api/requests/"+stores, nil, nil); code != http.StatusNotFound {
		t.Fatalf("GET da que saiu = %d, quer 404", code)
	}

	// De volta à v1: Lojas volta com o id de antes, e conta como nova.
	code, res = h.syncDoc(petsKey, "", petsPath, petsDocV1)
	if code != http.StatusOK || res.Requests != (dto.RequestCounts{Added: 1, Updated: 3, Removed: 1, Total: 5}) || len(res.OrphanFlowSteps) != 0 {
		t.Fatalf("v1 de novo = %d %+v", code, res)
	}
	if r := h.requisicao(stores); r.Name != "Lojas" || r.SourceKey != "GET /lojas" || r.CollectionID != col {
		t.Errorf("a que voltou = %+v", r)
	}
	if _, after := h.arvore(col); after["Lojas"] == nil || after["Lojas"].ID != stores || after["Buscar"].ID != getPet {
		t.Errorf("árvore depois da volta: Lojas %+v, quer id %s", after["Lojas"], stores)
	}
	var fl flow.Flow
	h.do(http.MethodGet, "/api/flows/"+flowID, nil, &fl)
	for _, p := range fl.Steps {
		h.requisicao(p.RequestID)
	}
	var history []execution.HistoryEntry
	h.do(http.MethodGet, "/api/history", nil, &history)
	if len(history) == 0 || history[0].RequestID == nil || *history[0].RequestID != stores {
		t.Fatalf("histórico = %+v", history)
	}
	h.requisicao(*history[0].RequestID)

	// O id lembrado não aparece em nada que a API devolve da coleção.
	for _, route := range []string{"/api/collections/" + col, "/api/collections/" + col + "/export"} {
		if code, raw := h.rawSyncRequest(http.MethodGet, route, nil, nil); code != http.StatusOK || strings.Contains(string(raw), "removed") {
			t.Errorf("GET %s = %d, com lembrança? %.200s", route, code, raw)
		}
	}
}

// Mesmo arquivo e conteúdo com outro rótulo (ex.: workspace reaberto na
// pasta-mãe) deve atualizar o caminho exibido pela trava de somente leitura.
func TestSyncChangesOnlyPath(t *testing.T) {
	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	col := res.Collection.ID
	const newPath = "projeto/api/pets.json"
	code, res := h.syncDoc(petsKey, "", newPath, petsDocV1)
	if code != http.StatusOK || res.Created || res.Unchanged || res.Collection.ID != col {
		t.Fatalf("trocar só o caminho = %d %+v", code, res)
	}
	if res.Collection.Source == nil || res.Collection.Source.Path != newPath || res.Collection.Source.Key != petsKey {
		t.Errorf("vínculo = %+v", res.Collection.Source)
	}
	if res.Requests != (dto.RequestCounts{Total: 5}) || res.Folders != (dto.FolderCounts{Total: 2}) {
		t.Errorf("contagens = %+v %+v, quer só os totais", res.Requests, res.Folders)
	}
	if c := h.colecao(col); c.Source == nil || c.Source.Path != newPath {
		t.Errorf("GET da coleção = %+v", c.Source)
	}
	_, byName := h.arvore(col)
	code, raw := h.rawSyncRequest(http.MethodPut, "/api/requests/"+byName["Buscar"].ID, map[string]string{"name": "x"}, nil)
	var apiErr struct{ Error string }
	_ = json.Unmarshal(raw, &apiErr)
	want := `a coleção "Pets" é sincronizada com ` + newPath + ` e é somente leitura`
	if code != http.StatusForbidden || !strings.HasPrefix(apiErr.Error, want) {
		t.Errorf("trava depois de trocar o caminho = %d %s, quer 403 com %q", code, raw, want)
	}
	if code, res := h.syncDoc(petsKey, "", newPath, petsDocV1); code != http.StatusOK || !res.Unchanged {
		t.Errorf("repetir com o caminho novo = %d unchanged=%v", code, res.Unchanged)
	}
}

// A bancada persiste changed como lista de strings sem validar os nomes.
func TestWorkspaceSavesChangedFields(t *testing.T) {
	h := newHarness(t)
	changed := []string{"url", "headers", "body", "nome-que-a-interface-inventar"}
	body := map[string]any{
		"activeTabId": "a",
		"tabs": []map[string]any{
			{"id": "a", "draft": map[string]any{"name": "A"}, "dirty": true, "changed": changed},
			{"id": "b", "draft": map[string]any{"name": "B"}},
		},
	}
	check := func(origin string, raw []byte) {
		t.Helper()
		var ws workspace.Workspace
		if err := json.Unmarshal(raw, &ws); err != nil {
			t.Fatalf("%s: %v %s", origin, err, raw)
		}
		if len(ws.Tabs) != 2 || !ws.Tabs[0].Dirty || !slices.Equal(ws.Tabs[0].Changed, changed) || ws.Tabs[1].Dirty || ws.Tabs[1].Changed != nil {
			t.Errorf("%s: abas = %+v", origin, ws.Tabs)
		}
		var rawTabs struct {
			Tabs []map[string]json.RawMessage `json:"tabs"`
		}
		_ = json.Unmarshal(raw, &rawTabs)
		if _, has := rawTabs.Tabs[1]["changed"]; has {
			t.Errorf("%s: a aba sem alteração saiu com changed: %s", origin, raw)
		}
	}
	code, raw := h.rawSyncRequest(http.MethodPut, "/api/workspace", body, nil)
	if code != http.StatusOK {
		t.Fatalf("PUT = %d %s", code, raw)
	}
	check("PUT", raw)
	code, raw = h.rawSyncRequest(http.MethodGet, "/api/workspace", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("GET = %d", code)
	}
	check("GET", raw)

	// Só o tipo é conferido: changed que não é lista de textos é corpo ruim.
	body["tabs"] = []map[string]any{{"id": "a", "draft": map[string]any{"name": "A"}, "dirty": true, "changed": "url"}}
	if code, raw := h.rawSyncRequest(http.MethodPut, "/api/workspace", body, nil); code != http.StatusBadRequest {
		t.Errorf("changed como texto = %d %s, quer 400", code, raw)
	}
}
