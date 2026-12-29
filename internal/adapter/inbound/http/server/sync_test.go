package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	svcsync "github.com/lasfh/resqui/internal/application/sync"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

// Testes da coleção sincronizada com um arquivo (handler/sync e
// internal/application/sync): identidade estável entre versões, trava de
// somente leitura e preservação dos dados do usuário.

const petsDocV1 = `{
  "openapi": "3.0.3",
  "info": {"title": "Pets", "description": "API de pets", "version": "1"},
  "servers": [{"url": "https://api.exemplo.com"}],
  "tags": [{"name": "pets"}, {"name": "lojas"}],
  "components": {"securitySchemes": {"bearer": {"type": "http", "scheme": "bearer"}}},
  "security": [{"bearer": []}],
  "paths": {
    "/pets": {
      "get": {"tags": ["pets"], "summary": "Listar",
        "responses": {"200": {"description": "ok", "content": {"application/json": {"example": [{"id": 1}]}}}}},
      "post": {"tags": ["pets"], "summary": "Criar", "responses": {"201": {"description": "criado"}}}
    },
    "/pets/{id}": {
      "get": {"tags": ["pets"], "summary": "Buscar",
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "ok"}}}
    },
    "/lojas": {"get": {"tags": ["lojas"], "summary": "Lojas", "responses": {"200": {"description": "ok"}}}},
    "/saude": {"get": {"summary": "Saúde", "responses": {"200": {"description": "ok"}}}}
  }
}`

// petsDocV2 muda o documento de todos os jeitos que a sincronização precisa
// absorver: título novo; servidor com variável (uma chave nova); as tags em
// outra ordem; um resumo novo (List), uma operação que trocou de tag
// (Criar), um parâmetro de caminho renomeado (Buscar), uma operação nova
// (Trocar) e uma que saiu (Lojas).
const petsDocV2 = `{
  "openapi": "3.0.3",
  "info": {"title": "Pets v2", "description": "API de pets", "version": "2"},
  "servers": [{"url": "https://{regiao}.exemplo.com", "variables": {"regiao": {"default": "br"}}}],
  "tags": [{"name": "lojas"}, {"name": "pets"}],
  "components": {"securitySchemes": {"bearer": {"type": "http", "scheme": "bearer"}}},
  "security": [{"bearer": []}],
  "paths": {
    "/pets": {
      "get": {"tags": ["pets"], "summary": "Listar pets",
        "responses": {"200": {"description": "ok", "content": {"application/json": {"example": [{"id": 1}]}}}}},
      "post": {"tags": ["lojas"], "summary": "Criar", "responses": {"201": {"description": "criado"}}}
    },
    "/pets/{petId}": {
      "get": {"tags": ["pets"], "summary": "Buscar",
        "parameters": [{"name": "petId", "in": "path", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "ok"}}},
      "put": {"tags": ["pets"], "summary": "Trocar",
        "parameters": [{"name": "petId", "in": "path", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "ok"}}}
    },
    "/saude": {"get": {"summary": "Saúde", "responses": {"200": {"description": "ok"}}}}
  }
}`

const (
	petsKey  = "file:///projeto/api/pets.json"
	petsPath = "api/pets.json"
)

// rawSyncRequest faz uma chamada com headers à escolha e devolve status e corpo.
func (h *harness) rawSyncRequest(method, path string, body any, headers map[string]string) (int, []byte) {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			h.t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, reader)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// syncDoc manda o documento e devolve status e resposta.
func (h *harness) syncDoc(key, prevKey, path, content string) (int, dto.SyncResponse) {
	h.t.Helper()
	var out dto.SyncResponse
	body := map[string]string{"key": key, "path": path, "content": content}
	if prevKey != "" {
		body["previousKey"] = prevKey
	}
	code := h.do(http.MethodPost, "/api/collections/sync", body, &out)
	return code, out
}

// arvore lê a coleção (pastas e requisições) e indexa as requisições pelo nome.
func (h *harness) arvore(col string) ([]*collection.TreeNode, map[string]*collection.TreeNode) {
	h.t.Helper()
	var nodes []*collection.TreeNode
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/tree", nil, &nodes); code != http.StatusOK {
		h.t.Fatalf("árvore = %d", code)
	}
	byName := map[string]*collection.TreeNode{}
	var walk func([]*collection.TreeNode)
	walk = func(list []*collection.TreeNode) {
		for _, n := range list {
			byName[n.Name] = n
			walk(n.Children)
		}
	}
	walk(nodes)
	return nodes, byName
}

func (h *harness) requisicao(id string) collection.Request {
	h.t.Helper()
	var r collection.Request
	if code := h.do(http.MethodGet, "/api/requests/"+id, nil, &r); code != http.StatusOK {
		h.t.Fatalf("GET requisição %s = %d", id, code)
	}
	return r
}

func (h *harness) colecao(id string) collection.Collection {
	h.t.Helper()
	var c collection.Collection
	if code := h.do(http.MethodGet, "/api/collections/"+id, nil, &c); code != http.StatusOK {
		h.t.Fatalf("GET coleção %s = %d", id, code)
	}
	return c
}

// A primeira sincronização cria a coleção, com o vínculo, as contagens e as
// variáveis que entraram — e o hash não sai no JSON. Repetir o mesmo conteúdo
// não grava nada: nem na coleção, nem na requisição, e não cria outra.
func TestSyncCreatesAndThenNoOps(t *testing.T) {
	h := newHarness(t)
	code, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	if code != http.StatusCreated || !res.Created || res.Unchanged {
		t.Fatalf("primeira sincronização = %d %+v", code, res)
	}
	c := res.Collection
	if c == nil || c.Source == nil || c.Source.Key != petsKey || c.Source.Path != petsPath || c.Source.SyncedAt.IsZero() {
		t.Fatalf("coleção sem o vínculo: %+v", c)
	}
	if c.Name != "Pets" || c.Description != "API de pets" || c.Auth.Type != collection.AuthBearer || c.Origin != "" {
		t.Errorf("coleção = %+v", c)
	}
	if res.Requests != (dto.RequestCounts{Added: 5, Total: 5}) || res.Folders != (dto.FolderCounts{Added: 2, Total: 2}) {
		t.Errorf("contagens = %+v %+v", res.Requests, res.Folders)
	}
	if !slices.Contains(res.VariablesAdded, "baseUrl") {
		t.Errorf("variablesAdded = %v", res.VariablesAdded)
	}
	// O hash fica no banco: não sai no JSON.
	raw, _ := json.Marshal(c)
	if strings.Contains(string(raw), "hash") {
		t.Errorf("o hash vazou no JSON: %s", raw)
	}

	_, byName := h.arvore(c.ID)
	getPet := h.requisicao(byName["Buscar"].ID)
	if getPet.SourceKey != "GET /pets/{}" || getPet.URL != "{{baseUrl}}/pets/:id" {
		t.Errorf("Buscar = %q %q", getPet.SourceKey, getPet.URL)
	}

	// Repetir o mesmo conteúdo não grava nada.
	code, res2 := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	if code != http.StatusOK || !res2.Unchanged || res2.Created {
		t.Fatalf("repetição = %d %+v", code, res2)
	}
	if res2.Collection.ID != c.ID || !res2.Collection.UpdatedAt.Equal(c.UpdatedAt.Time) ||
		!res2.Collection.Source.SyncedAt.Equal(c.Source.SyncedAt.Time) {
		t.Errorf("a repetição escreveu na coleção: %+v → %+v", c, res2.Collection)
	}
	if res2.Requests.Total != 5 || res2.Requests.Added+res2.Requests.Updated+res2.Requests.Removed != 0 {
		t.Errorf("contagens da repetição = %+v", res2.Requests)
	}
	if after := h.requisicao(getPet.ID); !after.UpdatedAt.Equal(getPet.UpdatedAt.Time) {
		t.Errorf("a repetição escreveu na requisição: %v → %v", getPet.UpdatedAt, after.UpdatedAt)
	}
	var list []collection.Collection
	h.do(http.MethodGet, "/api/collections", nil, &list)
	if len(list) != 1 {
		t.Errorf("coleções = %d, quer 1", len(list))
	}
}

// A requisição que continua no documento mantém o id — inclusive quando muda
// de tag (e de pasta) ou tem o parâmetro de caminho renomeado —, e com ele
// continuam valendo a aba aberta, o histórico e o passo de fluxo.
func TestSyncPreservesIdentity(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	t.Cleanup(target.Close)
	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	col := res.Collection.ID
	_, before := h.arvore(col)
	listID, createID, getPetID, storesID := before["Listar"].ID, before["Criar"].ID, before["Buscar"].ID, before["Lojas"].ID
	petsFolder, storesFolder := before["pets"].ID, before["lojas"].ID
	exampleBefore := h.requisicao(listID).Examples
	if len(exampleBefore) != 1 || exampleBefore[0].ID == "" {
		t.Fatalf("exemplos de Listar = %+v", exampleBefore)
	}

	// O que é da pessoa: valor de variável, aba aberta com rascunho mexido,
	// histórico e fluxo apontando para as requisições.
	if code := h.do(http.MethodPatch, "/api/collections/"+col+"/variables", map[string]any{
		"variables": []map[string]string{{"key": "baseUrl", "value": "http://meu.local"}, {"key": "token", "value": "segredo-da-pessoa"}},
	}, nil); code != http.StatusOK {
		t.Fatalf("PATCH variáveis = %d", code)
	}
	draft := h.requisicao(getPetID)
	draft.URL = target.URL + "/pets/7"
	if code := h.do(http.MethodPut, "/api/workspace", workspace.Workspace{
		Tabs: []workspace.OpenTab{{ID: getPetID, Draft: draft, Dirty: true}}, ActiveTabID: getPetID,
	}, nil); code != http.StatusOK {
		t.Fatalf("PUT workspace = %d", code)
	}
	if code := h.do(http.MethodPost, "/api/requests/"+getPetID+"/run", map[string]any{"request": draft}, nil); code != http.StatusOK {
		t.Fatalf("executar rascunho = %d", code)
	}
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "caminho",
		"steps": []map[string]any{{"requestId": getPetID}, {"requestId": storesID}, {"requestId": storesID}}})

	code, res := h.syncDoc(petsKey, "", petsPath, petsDocV2)
	if code != http.StatusOK || res.Created || res.Unchanged {
		t.Fatalf("segunda versão = %d %+v", code, res)
	}
	if res.Requests != (dto.RequestCounts{Added: 1, Updated: 3, Removed: 1, Total: 5}) {
		t.Errorf("requests = %+v, quer added 1 updated 3 removed 1 total 5", res.Requests)
	}
	if res.Folders != (dto.FolderCounts{Total: 2}) {
		t.Errorf("folders = %+v", res.Folders)
	}
	if !slices.Equal(res.VariablesAdded, []string{"regiao"}) {
		t.Errorf("variablesAdded = %v, quer [regiao]", res.VariablesAdded)
	}
	if len(res.OrphanFlowSteps) != 1 || res.OrphanFlowSteps[0] != (dto.OrphanFlowSteps{FlowID: flowID, FlowName: "caminho", Steps: 2}) {
		t.Errorf("orphanFlowSteps = %+v", res.OrphanFlowSteps)
	}
	if res.Collection.Name != "Pets v2" || res.Collection.ID != col {
		t.Errorf("coleção = %+v", res.Collection)
	}

	root, after := h.arvore(col)
	for name, id := range map[string]string{"Listar pets": listID, "Criar": createID, "Buscar": getPetID, "pets": petsFolder, "lojas": storesFolder} {
		if after[name] == nil || after[name].ID != id {
			t.Errorf("%s perdeu o id: %+v, quer %s", name, after[name], id)
		}
	}
	if _, kept := after["Lojas"]; kept {
		t.Error("a operação que saiu do documento continua na coleção")
	}
	if after["Trocar"] == nil {
		t.Fatal("a operação nova não entrou")
	}
	// A ordem é a do documento: as tags na ordem nova, a operação sem tag
	// depois das pastas, e dentro de cada pasta a ordem dos caminhos.
	var order []string
	for _, n := range root {
		order = append(order, n.Name)
		for _, f := range n.Children {
			order = append(order, "  "+f.Name)
		}
	}
	want := []string{"lojas", "  Criar", "pets", "  Listar pets", "  Buscar", "  Trocar", "Saúde"}
	if !slices.Equal(order, want) {
		t.Errorf("ordem = %q, quer %q", order, want)
	}
	for i, n := range root {
		if n.Position != i+1 {
			t.Errorf("%s na posição %d, quer %d", n.Name, n.Position, i+1)
		}
	}

	// Mudou de tag: mesmo id, pasta nova.
	if r := h.requisicao(createID); r.FolderID == nil || *r.FolderID != storesFolder {
		t.Errorf("Criar ficou na pasta %v, quer %s", r.FolderID, storesFolder)
	}
	// Parâmetro renomeado: mesmo id, URL nova.
	if r := h.requisicao(getPetID); r.URL != "{{baseUrl}}/pets/:petId" || r.SourceKey != "GET /pets/{}" {
		t.Errorf("Buscar = %q %q", r.URL, r.SourceKey)
	}
	// O exemplo de mesmo nome e status mantém o id.
	if ex := h.requisicao(listID).Examples; len(ex) != 1 || ex[0].ID != exampleBefore[0].ID {
		t.Errorf("exemplo de Listar = %+v, quer id %s", ex, exampleBefore[0].ID)
	}

	// As variáveis da pessoa continuam como ela deixou.
	c := h.colecao(col)
	values := map[string]string{}
	for _, v := range c.Variables {
		values[v.Key] = v.Value
	}
	if values["baseUrl"] != "http://meu.local" || values["token"] != "segredo-da-pessoa" || values["regiao"] != "br" {
		t.Errorf("variáveis = %+v", c.Variables)
	}

	// Aba, histórico e fluxo continuam apontando para requisições que existem.
	var ws workspace.Workspace
	h.do(http.MethodGet, "/api/workspace", nil, &ws)
	if len(ws.Tabs) != 1 || ws.Tabs[0].ID != getPetID || !ws.Tabs[0].Dirty {
		t.Errorf("workspace = %+v", ws)
	}
	h.requisicao(ws.Tabs[0].ID)
	var history []execution.HistoryEntry
	h.do(http.MethodGet, "/api/history", nil, &history)
	if len(history) == 0 || history[0].RequestID == nil || *history[0].RequestID != getPetID {
		t.Fatalf("histórico = %+v", history)
	}
	h.requisicao(*history[0].RequestID)
	var fl flow.Flow
	h.do(http.MethodGet, "/api/flows/"+flowID, nil, &fl)
	h.requisicao(fl.Steps[0].RequestID)
}

// Um documento que não se lê não muda nada: a coleção fica na última versão
// boa. E só o documento da API sincroniza: uma coleção do Postman é 422.
func TestSyncRejectsBadDocumentWithoutChangingCollection(t *testing.T) {
	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	col := res.Collection
	treeBefore, _ := json.Marshal(func() []*collection.TreeNode { n, _ := h.arvore(col.ID); return n }())

	cases := map[string]string{
		"JSON quebrado":      `{"openapi": "3.0.0", "paths": {`,
		"sem caminhos":       `{"openapi": "3.0.0", "info": {"title": "x", "version": "1"}, "paths": {}}`,
		"coleção Postman":    `{"info": {"name": "P", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"}, "item": []}`,
		"comando cURL":       `curl https://exemplo.com`,
		"YAML que não é API": "a: 1\nb: [1, 2]\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
				map[string]string{"key": petsKey, "path": petsPath, "content": content}, nil)
			var apiErr struct{ Error string }
			_ = json.Unmarshal(raw, &apiErr)
			if code != http.StatusUnprocessableEntity || apiErr.Error == "" {
				t.Errorf("= %d %s, quer 422 com mensagem", code, raw)
			}
		})
	}
	after := h.colecao(col.ID)
	if !after.UpdatedAt.Equal(col.UpdatedAt.Time) || after.Name != col.Name {
		t.Errorf("a coleção mudou: %+v → %+v", col, after)
	}
	treeAfter, _ := json.Marshal(func() []*collection.TreeNode { n, _ := h.arvore(col.ID); return n }())
	if !bytes.Equal(treeBefore, treeAfter) {
		t.Errorf("a árvore mudou:\n%s\n%s", treeBefore, treeAfter)
	}

	// A mensagem sai no idioma do pedido.
	code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
		map[string]string{"key": petsKey, "content": cases["coleção Postman"]}, map[string]string{"Accept-Language": "en"})
	if code != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "sync accepts only OpenAPI 3.x or Swagger 2.0 documents") {
		t.Errorf("422 em inglês = %d %s", code, raw)
	}
}

// O envelope da sincronização é conferido antes de qualquer gravação: sem
// chave, sem conteúdo, com campo desconhecido, com a chave ou o caminho fora do
// teto, ou que não é objeto, é 400 e não cria coleção. E pelo MCP é 403: a
// coleção sincronizada nasce confiável.
func TestSyncRejectsBadEnvelope(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		name   string
		body   any
		status int
	}{
		{"sem chave", map[string]string{"content": petsDocV1}, http.StatusBadRequest},
		{"sem conteúdo", map[string]string{"key": petsKey, "content": "  "}, http.StatusBadRequest},
		{"campo desconhecido", map[string]string{"key": petsKey, "content": petsDocV1, "url": "x"}, http.StatusBadRequest},
		{"chave longa", map[string]string{"key": strings.Repeat("k", collection.MaxSourceKeyBytes+1), "content": petsDocV1}, http.StatusBadRequest},
		{"caminho longo", map[string]string{"key": petsKey, "path": strings.Repeat("p", collection.MaxSourcePathBytes+1), "content": petsDocV1}, http.StatusBadRequest},
		{"caminho com quebra de linha", map[string]string{"key": petsKey, "path": "a\nb", "content": petsDocV1}, http.StatusBadRequest},
		{"não é objeto", []int{1}, http.StatusBadRequest},
	}
	for _, c := range cases {
		if code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/sync", c.body, nil); code != c.status {
			t.Errorf("%s = %d %s, quer %d", c.name, code, raw, c.status)
		}
	}
	var list []collection.Collection
	h.do(http.MethodGet, "/api/collections", nil, &list)
	if len(list) != 0 {
		t.Errorf("pedido recusado criou coleção: %+v", list)
	}
	// Pelo MCP, não: a coleção sincronizada nasce confiável.
	if code, _ := h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
		map[string]string{"key": petsKey, "content": petsDocV1}, map[string]string{handler.ClientHeader: "mcp"}); code != http.StatusForbidden {
		t.Errorf("sincronizar pelo MCP = %d, quer 403", code)
	}
}

// Arquivo renomeado: a coleção da chave anterior passa à nova. E duas
// coleções diferentes nas duas chaves é conflito, sem juntar nada.
func TestSyncRenamedFile(t *testing.T) {
	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	col := res.Collection.ID

	const newKey = "file:///projeto/api/animais.json"
	code, res := h.syncDoc(newKey, petsKey, "api/animais.json", petsDocV1)
	if code != http.StatusOK || res.Created || res.Collection.ID != col ||
		res.Collection.Source.Key != newKey || res.Collection.Source.Path != "api/animais.json" {
		t.Fatalf("renomear = %d %+v", code, res)
	}
	// A chave anterior já não acha nada: sincronizar com ela cria outra.
	if code, res := h.syncDoc(petsKey, "", petsPath, petsDocV1); code != http.StatusCreated || res.Collection.ID == col {
		t.Fatalf("chave antiga depois de renomear = %d %+v", code, res)
	}
	// Agora as duas chaves têm coleção: 409, e as duas ficam.
	code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
		map[string]string{"key": newKey, "previousKey": petsKey, "content": petsDocV2}, nil)
	if code != http.StatusConflict || !strings.Contains(string(raw), "duas coleções diferentes") {
		t.Errorf("conflito = %d %s", code, raw)
	}
	var list []collection.Collection
	h.do(http.MethodGet, "/api/collections", nil, &list)
	if len(list) != 2 || list[0].Name != "Pets" || list[1].Name != "Pets" {
		t.Errorf("coleções depois do conflito = %+v", list)
	}
}

// "create": false é a sincronização de fundo da extensão: atualiza a coleção
// que existe (pela chave ou pela anterior) e, sem coleção, responde 404 sem
// criar nada — a que a pessoa apagou ou desvinculou não volta sozinha.
func TestSyncWithCreateFalseDoesNotRecreateDeleted(t *testing.T) {
	h := newHarness(t)
	withoutCreate := func(key, prevKey, content string, locale string) (int, []byte) {
		body := map[string]any{"key": key, "path": petsPath, "content": content, "create": false}
		if prevKey != "" {
			body["previousKey"] = prevKey
		}
		return h.rawSyncRequest(http.MethodPost, "/api/collections/sync", body, map[string]string{"Accept-Language": locale})
	}
	count := func() int {
		var list []collection.Collection
		h.do(http.MethodGet, "/api/collections", nil, &list)
		return len(list)
	}

	if code, raw := withoutCreate(petsKey, "", petsDocV1, "en"); code != http.StatusNotFound ||
		!strings.Contains(string(raw), "no collection is synced with this file") {
		t.Fatalf("sem coleção = %d %s", code, raw)
	}
	if n := count(); n != 0 {
		t.Fatalf("a recusa criou %d coleção(ões)", n)
	}

	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	col := res.Collection.ID
	var out dto.SyncResponse
	code, raw := withoutCreate(petsKey, "", petsDocV2, "pt-BR")
	if err := json.Unmarshal(raw, &out); err != nil || code != http.StatusOK || out.Created || out.Collection.ID != col || out.Collection.Name != "Pets v2" {
		t.Fatalf("atualizar sem criar = %d %s", code, raw)
	}
	const newKey = "file:///projeto/api/animais.json"
	code, raw = withoutCreate(newKey, petsKey, petsDocV2, "pt-BR")
	if err := json.Unmarshal(raw, &out); err != nil || code != http.StatusOK || out.Collection.ID != col || out.Collection.Source.Key != newKey {
		t.Fatalf("renomear sem criar = %d %s", code, raw)
	}

	// Desvinculada e depois apagada pela tela: o fundo não recria nenhuma.
	if code := h.do(http.MethodDelete, "/api/collections/"+col+"/source", nil, nil); code != http.StatusOK {
		t.Fatalf("desvincular = %d", code)
	}
	if code, raw := withoutCreate(newKey, "", petsDocV1, "es"); code != http.StatusNotFound ||
		!strings.Contains(string(raw), "ninguna colección está sincronizada con este archivo") {
		t.Errorf("desvinculada = %d %s", code, raw)
	}
	if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
		t.Fatalf("apagar = %d", code)
	}
	if code, raw := withoutCreate(newKey, "", petsDocV1, "pt-BR"); code != http.StatusNotFound ||
		!strings.Contains(string(raw), "nenhuma coleção está sincronizada com este arquivo") {
		t.Errorf("apagada = %d %s", code, raw)
	}
	if n := count(); n != 0 {
		t.Errorf("sobraram %d coleção(ões)", n)
	}
	// "create": true, ou o campo ausente, cria como sempre.
	code, _ = h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
		map[string]any{"key": newKey, "path": petsPath, "content": petsDocV1, "create": true}, nil)
	if code != http.StatusCreated {
		t.Errorf("create true = %d", code)
	}
}

// guardedRoute é uma rota que escreve na árvore da coleção.
type guardedRoute struct {
	method, pattern string
	body            any
}

// guardedRoutes são TODAS as rotas que a coleção sincronizada recusa, na
// ordem em que podem rodar numa coleção comum (as que apagam por último). O
// teste confere esta lista contra o código: rota nova embrulhada pela trava
// sem entrar aqui reprova.
var guardedRoutes = []guardedRoute{
	{"POST", "/api/collections/{id}/folders", map[string]any{"name": "nova"}},
	{"PUT", "/api/folders/{id}", map[string]any{"name": "outra"}},
	{"POST", "/api/folders/{id}/move", map[string]any{"parentId": nil, "position": 9}},
	{"POST", "/api/collections/{id}/requests", map[string]any{"name": "nova"}},
	{"PUT", "/api/requests/{id}", map[string]any{"name": "outra"}},
	{"POST", "/api/requests/{id}/move", map[string]any{"parentId": nil, "position": 9}},
	{"POST", "/api/requests/{id}/duplicate", nil},
	{"POST", "/api/requests/{id}/examples", map[string]any{"name": "novo", "status": 201}},
	{"PUT", "/api/requests/{id}/examples/{eid}", map[string]any{"name": "outro", "status": 202}},
	{"DELETE", "/api/requests/{id}/examples/{eid}", nil},
	{"DELETE", "/api/requests/{id}", nil},
	{"DELETE", "/api/folders/{id}", nil},
}

// guardedRoutePattern casa os envoltórios da trava de somente leitura em
// internal/adapter/inbound/http/routes (routes.SyncGuards).
var guardedRoutePattern = regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+ /[^"]*)", guards\.(?:Collection|Folder|Request)\(`)

// A trava em volta do handler é lida, com cada um dos três envoltórios, e só
// ela: a rota sem envoltório, a embrulhada por outra coisa e a que guarda o
// envoltório numa variável ficam de fora — e então a lista do teste não bate
// com o código, que é o aviso.
func TestGuardedRoutePatternMatchesOnlyGuard(t *testing.T) {
	source := `
	mux.HandleFunc("GET /api/folders/{id}", h.Get)
	mux.HandleFunc("PUT /api/folders/{id}", guards.Folder(h.Update))
	mux.HandleFunc("POST /api/collections/{id}/requests", guards.Collection(h.Create))
	mux.HandleFunc("DELETE /api/requests/{id}/examples/{eid}", guards.Request(h.Delete))
	mux.HandleFunc("GET /api/requests/{id}", h.Get)
	mux.HandleFunc("DELETE /api/folders/{id}", outraCoisa(h.Delete))
	mux.HandleFunc("POST /api/folders/{id}/move", guards.Other(h.Move))
	mux.HandleFunc("PUT /api/requests/{id}", embrulhado)
`
	var matched []string
	for _, m := range guardedRoutePattern.FindAllStringSubmatch(source, -1) {
		matched = append(matched, m[1])
	}
	want := []string{
		"PUT /api/folders/{id}", "POST /api/collections/{id}/requests", "DELETE /api/requests/{id}/examples/{eid}",
	}
	if !slices.Equal(matched, want) {
		t.Errorf("rotas travadas lidas = %q\nquer %q", matched, want)
	}
}

// wrappedRoutes varre este pacote e internal/adapter/inbound/http/routes
// buscando rotas protegidas pela trava de somente leitura.
func wrappedRoutes(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, glob := range []string{"*.go", filepath.Join("..", "routes", "*.go")} {
		found, err := filepath.Glob(glob)
		if err != nil {
			t.Fatal(err)
		}
		// Um diretório que mudou de lugar não pode deixar o teste passar sem
		// as rotas dele.
		if len(found) == 0 {
			t.Fatalf("nenhum arquivo em %s: a leitura das rotas quebrou", glob)
		}
		files = append(files, found...)
	}
	var out []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range guardedRoutePattern.FindAllStringSubmatch(string(source), -1) {
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return out
}

// Toda rota que escreve na árvore de uma coleção está embrulhada pela trava no
// código — a lista do teste é a do código — e, na coleção sincronizada,
// responde 403 sem mudar nada; o PUT da coleção só recusa o que é do arquivo.
// Na coleção comum, inclusive a importada do mesmo documento, as mesmas rotas
// continuam valendo.
func TestSyncedCollectionRejectsAllTreeWrites(t *testing.T) {
	var inTest []string
	for _, r := range guardedRoutes {
		inTest = append(inTest, r.method+" "+r.pattern)
	}
	slices.Sort(inTest)
	if inCode := wrappedRoutes(t); !slices.Equal(inCode, inTest) {
		t.Fatalf("rotas travadas no código:\n%q\nno teste:\n%q", inCode, inTest)
	}

	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	syncedID := res.Collection.ID
	// A mesma API, importada pela via comum: nada disto a afeta.
	var imported dto.ImportResult
	if code := h.doRaw(http.MethodPost, "/api/collections/import", []byte(petsDocV1), &imported); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	plainID := imported.Collection.ID
	if imported.Collection.Source != nil {
		t.Fatalf("a importação comum nasceu sincronizada: %+v", imported.Collection.Source)
	}

	idsFor := func(col string) map[string]string {
		_, byName := h.arvore(col)
		listReq := h.requisicao(byName["Listar"].ID)
		if listReq.SourceKey != "" && col == plainID {
			t.Errorf("requisição importada com chave de operação: %q", listReq.SourceKey)
		}
		return map[string]string{
			"collections": col, "folders": byName["lojas"].ID, "requests": listReq.ID, "examples": listReq.Examples[0].ID,
		}
	}
	treeJSON := func(col string) string {
		n, _ := h.arvore(col)
		b, _ := json.Marshal(n)
		return string(b)
	}

	before := treeJSON(syncedID)
	ids := idsFor(syncedID)
	want := `a coleção "Pets" é sincronizada com api/pets.json e é somente leitura: altere o arquivo de origem ou desvincule a coleção`
	for _, r := range guardedRoutes {
		t.Run("sincronizada "+r.method+" "+r.pattern, func(t *testing.T) {
			code, raw := h.rawSyncRequest(r.method, materializeRoute(r.pattern, ids), r.body, nil)
			var apiErr struct{ Error string }
			_ = json.Unmarshal(raw, &apiErr)
			if code != http.StatusForbidden || apiErr.Error != want {
				t.Errorf("= %d %s, quer 403 %q", code, raw, want)
			}
		})
	}
	// O PUT da coleção só recusa o que é do arquivo.
	for field, value := range map[string]any{
		"name": "Outro", "description": "outra", "auth": map[string]any{"type": "basic", "username": "u"},
	} {
		if code, raw := h.rawSyncRequest(http.MethodPut, "/api/collections/"+syncedID, map[string]any{field: value}, nil); code != http.StatusForbidden {
			t.Errorf("PUT coleção mudando %s = %d %s, quer 403", field, code, raw)
		}
	}
	if after := treeJSON(syncedID); after != before {
		t.Errorf("a árvore mudou com as recusas:\n%s\n%s", before, after)
	}

	// Na coleção comum as mesmas rotas continuam valendo.
	ids = idsFor(plainID)
	for _, r := range guardedRoutes {
		if code, raw := h.rawSyncRequest(r.method, materializeRoute(r.pattern, ids), r.body, nil); code >= 300 {
			t.Errorf("comum %s %s = %d %s", r.method, r.pattern, code, raw)
		}
	}
	if code, _ := h.rawSyncRequest(http.MethodPut, "/api/collections/"+plainID, map[string]any{"name": "Renomeada"}, nil); code != http.StatusOK {
		t.Errorf("PUT coleção comum = %d", code)
	}
}

// O que é da pessoa continua editável na coleção sincronizada: variáveis,
// ambientes, fluxos, mocks, execução com rascunho, os headers e scripts da
// coleção, exportar e apagar a coleção.
func TestSyncedCollectionAllowsUserDataEdits(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	t.Cleanup(target.Close)
	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	col := res.Collection
	_, byName := h.arvore(col.ID)
	listReq := h.requisicao(byName["Listar"].ID)
	draft := listReq
	draft.URL = target.URL + "/pets"
	draft.Name = "mexido só para o envio"

	cases := []struct {
		method, path string
		body         any
		status       int
	}{
		{"PATCH", "/api/collections/" + col.ID + "/variables", map[string]any{"variables": []map[string]string{{"key": "baseUrl", "value": "http://x"}}}, 200},
		{"POST", "/api/collections/" + col.ID + "/environments", map[string]any{"name": "local"}, 201},
		{"POST", "/api/collections/" + col.ID + "/flows", map[string]any{"name": "f", "steps": []map[string]any{{"requestId": listReq.ID}}}, 201},
		{"POST", "/api/collections/" + col.ID + "/mocks", map[string]any{"name": "m", "method": "GET", "path": "/x", "status": 200}, 201},
		{"POST", "/api/requests/" + listReq.ID + "/examples/" + listReq.Examples[0].ID + "/mock", nil, 201},
		{"POST", "/api/requests/" + listReq.ID + "/run", map[string]any{"request": draft}, 200},
		{"POST", "/api/collections/" + col.ID + "/trust", nil, 200},
		{"PUT", "/api/collections/" + col.ID, map[string]any{"headers": []map[string]any{{"key": "X-Meu", "value": "1", "enabled": true}}, "scripts": map[string]string{"preRequest": "1"}}, 200},
		// O objeto inteiro de volta, com os mesmos nome, descrição e auth.
		{"PUT", "/api/collections/" + col.ID, map[string]any{"name": col.Name, "description": col.Description, "auth": col.Auth}, 200},
		{"GET", "/api/collections/" + col.ID + "/export", nil, 200},
	}
	for _, c := range cases {
		if code, raw := h.rawSyncRequest(c.method, c.path, c.body, nil); code != c.status {
			t.Errorf("%s %s = %d %s, quer %d", c.method, c.path, code, raw, c.status)
		}
	}
	// O envio com rascunho não gravou nada na requisição.
	if after := h.requisicao(listReq.ID); after.Name != "Listar" || after.URL != listReq.URL {
		t.Errorf("o envio gravou o rascunho: %+v", after)
	}
	c := h.colecao(col.ID)
	if c.Source == nil || len(c.Headers) != 1 || c.Scripts.PreRequest != "1" {
		t.Errorf("coleção depois do PUT permitido = %+v", c)
	}
	if code := h.do(http.MethodDelete, "/api/collections/"+col.ID, nil, nil); code != http.StatusNoContent {
		t.Errorf("apagar a coleção sincronizada = %d", code)
	}
}

// A recusa da trava de somente leitura sai no idioma do pedido, com o nome da
// coleção e o caminho do arquivo.
func TestReadOnlyGuardInThreeLocales(t *testing.T) {
	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	_, byName := h.arvore(res.Collection.ID)
	path := "/api/requests/" + byName["Buscar"].ID
	cases := map[string]string{
		"":      `a coleção "Pets" é sincronizada com api/pets.json e é somente leitura: altere o arquivo de origem ou desvincule a coleção`,
		"pt-BR": `a coleção "Pets" é sincronizada com api/pets.json e é somente leitura: altere o arquivo de origem ou desvincule a coleção`,
		"en":    `the collection "Pets" is synced with api/pets.json and is read-only: edit the source file or unlink the collection`,
		"es":    `la colección "Pets" está sincronizada con api/pets.json y es de solo lectura: modifica el archivo de origen o desvincula la colección`,
	}
	for locale, want := range cases {
		headers := map[string]string{}
		if locale != "" {
			headers["Accept-Language"] = locale
		}
		code, raw := h.rawSyncRequest(http.MethodPut, path, map[string]string{"name": "x"}, headers)
		var apiErr struct{ Error string }
		_ = json.Unmarshal(raw, &apiErr)
		if code != http.StatusForbidden || apiErr.Error != want {
			t.Errorf("%q = %d %q, quer %q", locale, code, apiErr.Error, want)
		}
	}
}

// Desvincular devolve a coleção à edição comum: sem source, sem chave de
// operação nas requisições, e a próxima sincronização do arquivo cria outra.
func TestUnlinkAllowsEditing(t *testing.T) {
	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	col := res.Collection.ID
	_, byName := h.arvore(col)
	getPetID := byName["Buscar"].ID

	var c collection.Collection
	if code := h.do(http.MethodDelete, "/api/collections/"+col+"/source", nil, &c); code != http.StatusOK || c.Source != nil || c.ID != col {
		t.Fatalf("desvincular = %d %+v", code, c)
	}
	if code := h.do(http.MethodDelete, "/api/collections/"+col+"/source", nil, &c); code != http.StatusOK || c.Source != nil {
		t.Errorf("desvincular de novo = %d %+v", code, c)
	}
	if code := h.do(http.MethodDelete, "/api/collections/nao-existe/source", nil, nil); code != http.StatusNotFound {
		t.Errorf("desvincular id desconhecido = %d", code)
	}
	if r := h.requisicao(getPetID); r.SourceKey != "" {
		t.Errorf("a requisição ficou com a chave: %q", r.SourceKey)
	}
	if code, raw := h.rawSyncRequest(http.MethodPut, "/api/requests/"+getPetID, map[string]string{"name": "Minha"}, nil); code != http.StatusOK {
		t.Errorf("PUT depois de desvincular = %d %s", code, raw)
	}
	if code, raw := h.rawSyncRequest(http.MethodPut, "/api/collections/"+col, map[string]string{"name": "Minha API"}, nil); code != http.StatusOK {
		t.Errorf("PUT coleção depois de desvincular = %d %s", code, raw)
	}
	if code, res := h.syncDoc(petsKey, "", petsPath, petsDocV1); code != http.StatusCreated || res.Collection.ID == col {
		t.Errorf("sincronizar depois de desvincular = %d %+v", code, res.Collection)
	}
}

// Nenhum cliente liga o vínculo ou a chave da operação pelas rotas comuns, e
// nenhum dos dois sai num arquivo exportado.
func TestSourceLinkNotAcceptedViaNormalRoutesOrExported(t *testing.T) {
	h := newHarness(t)
	var c collection.Collection
	h.do(http.MethodPost, "/api/collections", map[string]any{"name": "C", "source": map[string]string{"key": "k", "path": "p"}}, &c)
	if c.Source != nil || h.colecao(c.ID).Source != nil {
		t.Fatalf("POST ligou o vínculo: %+v", c.Source)
	}
	if code, _ := h.rawSyncRequest(http.MethodPut, "/api/collections/"+c.ID, map[string]any{"source": map[string]string{"key": "k"}}, nil); code != http.StatusOK || h.colecao(c.ID).Source != nil {
		t.Errorf("PUT ligou o vínculo: %d", code)
	}
	var r collection.Request
	h.do(http.MethodPost, "/api/collections/"+c.ID+"/requests", map[string]any{"name": "r", "sourceKey": "GET /x"}, &r)
	if r.SourceKey != "" || h.requisicao(r.ID).SourceKey != "" {
		t.Errorf("POST gravou a chave: %q", r.SourceKey)
	}
	h.rawSyncRequest(http.MethodPut, "/api/requests/"+r.ID, map[string]any{"sourceKey": "GET /x"}, nil)
	if h.requisicao(r.ID).SourceKey != "" {
		t.Error("PUT gravou a chave")
	}

	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	for _, format := range []string{"resqui", "postman"} {
		code, raw := h.rawSyncRequest(http.MethodGet, "/api/collections/"+res.Collection.ID+"/export?format="+format, nil, nil)
		if code != http.StatusOK {
			t.Fatalf("exportar %s = %d", format, code)
		}
		for _, forbidden := range []string{"sourceKey", "GET /pets/{}", petsKey, `"source"`} {
			if strings.Contains(string(raw), forbidden) {
				t.Errorf("exportação %s leva %q", format, forbidden)
			}
		}
	}
}

// O documento hostil chega pelo caminho da sincronização como chega pela
// importação: recusado, sem derrubar o processo e sem gravar nada.
func TestSyncHostileDocument(t *testing.T) {
	h := newHarness(t)
	var bomb strings.Builder
	bomb.WriteString("openapi: 3.0.0\ninfo: {title: x, version: '1'}\na: &a [\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\"]\n")
	prev := "a"
	for i := range 12 {
		name := string(rune('b' + i))
		bomb.WriteString(name + ": &" + name + " [*" + prev + ",*" + prev + ",*" + prev + ",*" + prev + ",*" + prev + ",*" + prev + ",*" + prev + ",*" + prev + ",*" + prev + "]\n")
		prev = name
	}
	bomb.WriteString("paths:\n  /x:\n    get:\n      summary: *" + prev + "\n      responses: {'200': {description: ok}}\n")
	code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
		map[string]string{"key": "bomba", "content": bomb.String()}, nil)
	// 9^13 nós se expandida: o leitor recusa o excesso de apelidos.
	if code != http.StatusUnprocessableEntity {
		t.Errorf("bomba de YAML = %d %.300s, quer 422", code, raw)
	}

	huge := strings.Repeat("x", svcsync.MaxDocumentBytes+1)
	if code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
		map[string]string{"key": "enorme", "content": huge}, nil); code != http.StatusRequestEntityTooLarge {
		t.Errorf("documento enorme = %d %.200s", code, raw)
	}
	deep := `{"openapi":"3.0.0","info":{"title":"x","version":"1"},"paths":{"/x":{"get":{"x":` +
		strings.Repeat("[", 10000) + strings.Repeat("]", 10000) + `}}}}`
	if code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
		map[string]string{"key": "profundo", "content": deep}, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("documento profundo = %d %.200s", code, raw)
	}
	var list []collection.Collection
	h.do(http.MethodGet, "/api/collections", nil, &list)
	if len(list) != 0 {
		t.Errorf("documento recusado criou coleção: %+v", list)
	}
}

// Sincronizações simultâneas do mesmo arquivo (a extensão ao subir, um
// segundo editor) criam uma coleção só, e as outras a encontram.
func TestConcurrentSyncsSameKey(t *testing.T) {
	h := newHarness(t)
	const n = 8
	var wg sync.WaitGroup
	codes := make([]int, n)
	ids := make([]string, n)
	for i := range n {
		wg.Go(func() {
			doc := petsDocV1
			if i%2 == 1 {
				doc = petsDocV2
			}
			b, _ := json.Marshal(map[string]string{"key": petsKey, "path": petsPath, "content": doc})
			resp, err := h.srv.Client().Post(h.srv.URL+"/api/collections/sync", "application/json", bytes.NewReader(b))
			if err != nil {
				t.Error(err)
				return
			}
			defer resp.Body.Close()
			var out dto.SyncResponse
			_ = json.NewDecoder(resp.Body).Decode(&out)
			codes[i] = resp.StatusCode
			if out.Collection != nil {
				ids[i] = out.Collection.ID
			}
		})
	}
	wg.Wait()
	created := 0
	for i, code := range codes {
		switch code {
		case http.StatusCreated:
			created++
		case http.StatusOK:
		default:
			t.Errorf("sincronização %d = %d", i, code)
		}
		if ids[i] != ids[0] {
			t.Errorf("sincronização %d caiu noutra coleção: %s ≠ %s", i, ids[i], ids[0])
		}
	}
	if created != 1 {
		t.Errorf("%d criações, quer 1", created)
	}
	var list []collection.Collection
	h.do(http.MethodGet, "/api/collections", nil, &list)
	if len(list) != 1 {
		t.Errorf("coleções = %d, quer 1", len(list))
	}
}
