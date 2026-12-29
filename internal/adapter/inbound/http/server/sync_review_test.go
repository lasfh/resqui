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
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/script"
)

// Testes da revisão da coleção sincronizada: nenhuma rota fora da trava mexe
// no que é do arquivo, e o que é da pessoa atravessa uma sincronização que
// muda o documento.

// unguardedSyncedRoutes são as rotas que escrevem e que NÃO passam pela
// trava de somente leitura, cada uma com o motivo. Junto com guardedRoutes,
// cobre toda rota do pacote que não é GET: uma rota nova que escreve precisa
// entrar numa das duas listas — e quem a põe aqui decide, por escrito, que ela
// não mexe em pasta, requisição ou exemplo.
var unguardedSyncedRoutes = map[string]string{
	"POST /api/collections":                          "cria outra coleção",
	"PUT /api/collections/{id}":                      "trava própria: só nome, descrição e auth (collection.Service.Update)",
	"DELETE /api/collections/{id}":                   "apagar a coleção inteira continua permitido",
	"POST /api/collections/import":                   "cria outra coleção",
	"PATCH /api/collections/{id}/variables":          "variáveis são da pessoa",
	"POST /api/collections/{id}/trust":               "confiança é da pessoa",
	"POST /api/collections/{id}/run":                 "execução",
	"POST /api/collections/sync":                     "a própria sincronização",
	"DELETE /api/collections/{id}/source":            "desvincular",
	"POST /api/requests/{id}/run":                    "execução, inclusive com rascunho",
	"POST /api/requests/{id}/curl":                   "geração de código",
	"POST /api/requests/{id}/examples/{eid}/mock":    "cria um mock, cópia do exemplo",
	"POST /api/collections/{id}/flows":               "fluxos são da pessoa",
	"PUT /api/flows/{id}":                            "fluxos são da pessoa",
	"DELETE /api/flows/{id}":                         "fluxos são da pessoa",
	"POST /api/flows/{id}/run":                       "execução",
	"PUT /api/collections/{id}/mock":                 "mocks são da pessoa",
	"POST /api/collections/{id}/mocks":               "mocks são da pessoa",
	"PUT /api/mocks/{id}":                            "mocks são da pessoa",
	"DELETE /api/mocks/{id}":                         "mocks são da pessoa",
	"DELETE /api/collections/{id}/cookies":           "cookies são da pessoa",
	"POST /api/collections/{id}/cookies/remove":      "cookies são da pessoa",
	"POST /api/collections/{id}/environments":        "ambientes são da pessoa",
	"PUT /api/environments/{id}":                     "ambientes são da pessoa",
	"DELETE /api/environments/{id}":                  "ambientes são da pessoa",
	"PATCH /api/environments/{id}/variables":         "ambientes são da pessoa",
	"POST /api/collections/{id}/environments/import": "ambientes são da pessoa",
	"PUT /api/workspace":                             "bancada: rascunhos, não a requisição",
	"POST /api/files":                                "arquivo avulso, sem coleção",
	"POST /api/run":                                  "execução de rascunho",
	"POST /api/benchmark":                            "benchmark de requisição, não grava na árvore",
	"POST /api/grpc/reflect":                         "descobre serviços e métodos gRPC sem gravar na árvore",
	"DELETE /api/history":                            "histórico",
	"PUT /api/globals":                               "globais",
	"PATCH /api/globals/variables":                   "globais",
	"POST /api/globals/import":                       "globais",
	"POST /api/scripts/check":                        "só confere o script",
	"POST /api/oauth2/token/status":                  "tokens OAuth",
	"POST /api/oauth2/token":                         "tokens OAuth",
	"DELETE /api/oauth2/token":                       "tokens OAuth",
	"POST /api/oauth2/pending/{state}/paste":         "tokens OAuth",
	"POST /api/import/detect":                        "só detecta o formato",
	"POST /api/import/curl":                          "devolve um rascunho",
	"POST /api/codegen":                              "geração de código",
	// AI e mocks com código (routes/ai.go, routes/mock.go): nenhuma grava na árvore.
	"PUT /api/ai":        "configuração da IA, do aplicativo",
	"PUT /api/ai/key":    "chave da IA, do aplicativo",
	"DELETE /api/ai/key": "chave da IA, do aplicativo",
	"POST /api/ai/test":  "só confere a credencial da IA",
	"POST /api/collections/{id}/mocks/generate/preview": "prévia do que iria à IA, não grava",
	"POST /api/collections/{id}/mocks/generate":         "devolve um rascunho de mocks, não grava",
	"POST /api/requests/{id}/body/generate":             "gera rascunho de corpo pela spec com IA, não grava",
	"POST /api/collections/{id}/mocks/try":              "roda um manipulador avulso, não grava",
	"POST /api/collections/{id}/mock/state/reset":       "estado do mock, em memória",
	"DELETE /api/collections/{id}/mock/events":          "limpa o log ao vivo do mock, em memória",
	// Serviços em contêiner (routes/service.go): entidade à parte da árvore.
	"POST /api/collections/{id}/services": "serviços são da pessoa",
	"PUT /api/services/{id}":              "serviços são da pessoa",
	"DELETE /api/services/{id}":           "serviços são da pessoa",
	"POST /api/services/{id}/approve":     "serviços são da pessoa",
	"POST /api/services/{id}/start":       "liga o serviço, não grava na árvore",
	"POST /api/services/{id}/stop":        "desliga o serviço, não grava na árvore",
	"POST /api/services/{id}/restart":     "reinicia o contêiner, não grava",
	"POST /api/services/{id}/pull":        "baixa uma imagem, não grava",
	"POST /api/services/{id}/pull/cancel": "cancela o download, não grava",
	// Autenticação da interface e do WebSocket (routes/auth.go): não pertencem
	// a nenhuma coleção.
	"POST /api/auth/session":     "autenticação da interface, fora de coleção",
	"DELETE /api/auth/session":   "autenticação da interface, fora de coleção",
	"POST /api/auth/code":        "código descartável de abertura, fora de coleção",
	"POST /api/ws/ticket":        "ticket descartável do WebSocket, fora de coleção",
	"PUT /api/network":           "preferência de rede local do computador, fora de coleção",
	"PUT /api/network/transport": "configuração global de proxy e certificados TLS, fora de coleção",
	"PUT /api/update":            "preferência de verificação de atualizações do computador, fora de coleção",
	"POST /api/update/check":     "dispara verificação de nova versão, fora de coleção",
	// Histórico do chat de AI (routes/ai.go): fora da árvore e do arquivo.
	"PUT /api/services/{id}/ai-chat":    "conversa com a IA, da pessoa",
	"DELETE /api/services/{id}/ai-chat": "conversa com a IA, da pessoa",
	"PUT /api/mocks/{id}/ai-chat":       "conversa com a IA, da pessoa",
	"DELETE /api/mocks/{id}/ai-chat":    "conversa com a IA, da pessoa",
	// Configuração automática do MCP nos apps de AI (routes/mcpsetup.go).
	"POST /api/mcp/clients/{id}":   "configuração do MCP nos aplicativos de IA, fora de coleção",
	"DELETE /api/mcp/clients/{id}": "configuração do MCP nos aplicativos de IA, fora de coleção",
}

// fileSnapshot é tudo o que é do arquivo numa coleção sincronizada, cru
// como a API devolve (datas inclusive): nome, descrição, auth e vínculo da
// coleção, a árvore, e cada pasta e requisição inteiras.
func (h *harness) fileSnapshot(col string) string {
	h.t.Helper()
	c := h.colecao(col)
	var b strings.Builder
	header, _ := json.Marshal(struct {
		Name, Description string
		Auth              collection.Auth
		Source            *collection.CollectionSource
	}{c.Name, c.Description, c.Auth, c.Source})
	b.Write(header)
	nodes, _ := h.arvore(col)
	treeJSON, _ := json.Marshal(nodes)
	b.Write(treeJSON)
	var walk func([]*collection.TreeNode)
	walk = func(list []*collection.TreeNode) {
		for _, n := range list {
			route := "/api/requests/"
			if n.Type == "folder" {
				route = "/api/folders/"
			}
			code, raw := h.rawSyncRequest(http.MethodGet, route+n.ID, nil, nil)
			if code != http.StatusOK {
				h.t.Fatalf("GET %s%s = %d", route, n.ID, code)
			}
			b.Write(raw)
			walk(n.Children)
		}
	}
	walk(nodes)
	return b.String()
}

// Toda rota que escreve está classificada, e nenhuma das livres mexe no que é
// do arquivo: cada uma roda contra a coleção sincronizada (com {} de corpo, e
// com os ids dela, de uma pasta, de uma requisição e de um exemplo dela), e
// depois de cada uma a coleção é, byte a byte, a mesma.
func TestNoUnguardedRouteModifiesSyncedFileData(t *testing.T) {
	guarded := map[string]bool{}
	for _, r := range guardedRoutes {
		guarded[r.method+" "+r.pattern] = true
	}
	var writes []registeredRoute
	for _, r := range packageRoutes(t) {
		if r.metodo == http.MethodGet {
			continue
		}
		_, unguarded := unguardedSyncedRoutes[r.String()]
		switch {
		case guarded[r.String()] && unguarded:
			t.Errorf("%s está nas duas listas", r)
		case !guarded[r.String()] && !unguarded:
			t.Errorf("%s escreve e não está classificada: entra em guardedRoutes (passa pela trava de somente leitura) ou em unguardedSyncedRoutes (com o motivo)", r)
		case unguarded:
			writes = append(writes, r)
		}
	}
	for route := range unguardedSyncedRoutes {
		if !slices.ContainsFunc(writes, func(r registeredRoute) bool { return r.String() == route }) {
			t.Errorf("unguardedSyncedRoutes tem %s, que não existe no código", route)
		}
	}

	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	col := res.Collection.ID
	// A execução que essas rotas disparam bate numa porta fechada, e não na rede.
	if code := h.do(http.MethodPatch, "/api/collections/"+col+"/variables", map[string]any{
		"variables": []map[string]string{{"key": "baseUrl", "value": "http://127.0.0.1:1"}},
	}, nil); code != http.StatusOK {
		t.Fatalf("PATCH variáveis = %d", code)
	}
	_, byName := h.arvore(col)
	listReq := h.requisicao(byName["Listar"].ID)
	ids := map[string]string{
		"collections": col, "folders": byName["pets"].ID, "requests": listReq.ID, "examples": listReq.Examples[0].ID,
		"environments": h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "e"}),
		"flows":        h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "f", "steps": []map[string]any{{"requestId": listReq.ID}}}),
		"mocks":        h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "m", "method": "GET", "path": "/x", "status": 200}),
	}
	skip := map[string]bool{
		"DELETE /api/collections/{id}":        true, // apaga tudo: vai por último, abaixo
		"DELETE /api/collections/{id}/source": true, // desvincula: TestUnlinkAllowsEditing
		"POST /api/collections/sync":          true, // é quem escreve
	}
	before := h.fileSnapshot(col)
	for _, r := range writes {
		if skip[r.String()] {
			continue
		}
		code, raw := h.rawSyncRequest(r.metodo, materializeRoute(r.padrao, ids), map[string]any{}, nil)
		if after := h.fileSnapshot(col); after != before {
			t.Errorf("%s (= %d %.120s) mexeu no que é do arquivo:\n%s\n%s", r, code, raw, before, after)
			before = after
		}
	}

	// Casos cruzados: rota de coleção comum com destino em pasta sincronizada.
	// Hoje a validação de pasta-pai impede apontar para outra coleção.
	plain := h.mustCreate("/api/collections", map[string]any{"name": "comum"})
	plainFolder := h.mustCreate("/api/collections/"+plain+"/folders", map[string]any{"name": "minha"})
	plainReq := h.mustCreate("/api/collections/"+plain+"/requests", map[string]any{"name": "minha", "method": "GET", "url": "http://127.0.0.1:1"})
	targetFolder := byName["pets"].ID
	// Cada corpo só com os campos que a rota conhece: um campo desconhecido
	// seria recusado antes, pelo motivo errado.
	crossCases := []struct {
		method, path string
		body         map[string]any
	}{
		{http.MethodPost, "/api/requests/" + plainReq + "/move", map[string]any{"parentId": targetFolder, "position": 1}},
		{http.MethodPost, "/api/folders/" + plainFolder + "/move", map[string]any{"parentId": targetFolder, "position": 1}},
		{http.MethodPost, "/api/collections/" + plain + "/requests", map[string]any{"name": "intrusa", "folderId": targetFolder}},
		{http.MethodPost, "/api/collections/" + plain + "/folders", map[string]any{"name": "intrusa", "parentId": targetFolder}},
	}
	for _, c := range crossCases {
		code, raw := h.rawSyncRequest(c.method, c.path, c.body, nil)
		if code < 400 {
			t.Errorf("%s %s com destino na sincronizada = %d %.200s, quer recusa", c.method, c.path, code, raw)
		}
		if after := h.fileSnapshot(col); after != before {
			t.Errorf("%s %s com destino na sincronizada mexeu no que é do arquivo:\n%s\n%s", c.method, c.path, before, after)
			before = after
		}
	}
	if r := h.requisicao(plainReq); r.CollectionID != plain || r.FolderID != nil {
		t.Errorf("a requisição comum saiu do lugar: coleção %s, pasta %v", r.CollectionID, r.FolderID)
	}

	if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
		t.Errorf("apagar a coleção sincronizada = %d", code)
	}
}

// serversDoc é o petsDocV1 com dois servidores (dois ambientes na
// criação) e uma credencial.
const serversDoc = `{
  "openapi": "3.0.3",
  "info": {"title": "Pets", "version": "1"},
  "servers": [{"url": "https://api.exemplo.com", "description": "Produção"}, {"url": "https://homolog.exemplo.com", "description": "Homologação"}],
  "components": {"securitySchemes": {"bearer": {"type": "http", "scheme": "bearer"}}},
  "security": [{"bearer": []}],
  "paths": {
    "/pets": {"get": {"tags": ["pets"], "summary": "Listar", "responses": {"200": {"description": "ok"}}}},
    "/lojas": {"get": {"tags": ["lojas"], "summary": "Lojas", "responses": {"200": {"description": "ok"}}}}
  }
}`

// O que é da pessoa atravessa uma sincronização que muda o documento: os
// valores das variáveis (inclusive os que um script gravou, e a chave que só
// o script criou), headers, scripts e opções da coleção, os ambientes (que não
// são recriados nem duplicados), mocks e fluxos.
func TestSyncPreservesUserOwnedData(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	t.Cleanup(target.Close)
	h := newHarness(t)
	code, res := h.syncDoc(petsKey, "", petsPath, serversDoc)
	if code != http.StatusCreated {
		t.Fatalf("criar = %d", code)
	}
	col := res.Collection.ID
	var envs []environment.Environment
	h.do(http.MethodGet, "/api/collections/"+col+"/environments", nil, &envs)
	if len(envs) != 2 {
		t.Fatalf("ambientes na criação = %d, quer 2", len(envs))
	}

	// Um script grava uma variável que o documento tem e cria uma que não tem.
	_, byName := h.arvore(col)
	listReq := h.requisicao(byName["Listar"].ID)
	draft := listReq
	draft.URL = target.URL + "/pets"
	draft.Scripts = script.Scripts{Test: `pm.collectionVariables.set("token", "do-script"); pm.collectionVariables.set("soDoScript", "s1");`}
	if code := h.do(http.MethodPost, "/api/requests/"+listReq.ID+"/run", map[string]any{"request": draft}, nil); code != http.StatusOK {
		t.Fatalf("executar rascunho = %d", code)
	}
	if code := h.do(http.MethodPut, "/api/collections/"+col, map[string]any{
		"headers": []map[string]any{{"key": "X-Meu", "value": "1", "enabled": true}},
		"scripts": map[string]string{"preRequest": "// meu"},
		"options": map[string]any{"timeoutSeconds": 7},
	}, nil); code != http.StatusOK {
		t.Fatalf("PUT coleção = %d", code)
	}
	if code := h.do(http.MethodPatch, "/api/environments/"+envs[0].ID+"/variables", map[string]any{
		"variables": []map[string]string{{"key": "baseUrl", "value": "http://ambiente-da-pessoa"}},
	}, nil); code != http.StatusOK {
		t.Fatalf("PATCH ambiente = %d", code)
	}
	userEnv := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "meu"})
	mockID := h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "m", "method": "GET", "path": "/x", "status": 200})
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "f", "steps": []map[string]any{{"requestId": listReq.ID}}})

	changed := strings.NewReplacer(`"title": "Pets"`, `"title": "Pets 2"`, `"summary": "Listar"`, `"summary": "Listar todos"`,
		`"https://homolog.exemplo.com", "description": "Homologação"`, `"https://teste.exemplo.com", "description": "Teste"`).Replace(serversDoc)
	code, res = h.syncDoc(petsKey, "", petsPath, changed)
	if code != http.StatusOK || res.Unchanged || res.Requests.Updated != 1 || res.Collection.Name != "Pets 2" {
		t.Fatalf("sincronizar o documento mudado = %d %+v %+v", code, res.Requests, res.Collection)
	}

	c := h.colecao(col)
	values := map[string]string{}
	for _, v := range c.Variables {
		values[v.Key] = v.Value
	}
	if values["token"] != "do-script" || values["soDoScript"] != "s1" || values["baseUrl"] != "https://api.exemplo.com" {
		t.Errorf("variáveis = %+v", c.Variables)
	}
	if len(c.Headers) != 1 || c.Headers[0].Key != "X-Meu" || c.Scripts.PreRequest != "// meu" || c.Options.TimeoutSeconds != 7 {
		t.Errorf("headers, scripts e opções da coleção = %+v %+v %+v", c.Headers, c.Scripts, c.Options)
	}
	var after []environment.Environment
	h.do(http.MethodGet, "/api/collections/"+col+"/environments", nil, &after)
	if len(after) != 3 {
		t.Errorf("ambientes depois = %d, quer os 3 de antes", len(after))
	}
	for _, e := range after {
		if e.ID == envs[0].ID && (len(e.Variables) == 0 || e.Variables[0].Value != "http://ambiente-da-pessoa") {
			t.Errorf("o ambiente da pessoa mudou: %+v", e.Variables)
		}
	}
	for _, route := range []string{"/api/environments/" + userEnv, "/api/mocks/" + mockID, "/api/flows/" + flowID} {
		if code := h.do(http.MethodGet, route, nil, nil); code != http.StatusOK {
			t.Errorf("GET %s = %d", route, code)
		}
	}
}

// Com salvamento automático, o arquivo pode ser gravado no meio da edição com
// uma operação vazia (ex.: "get:"). Na sincronização, isso responde 422 em vez
// de apagar a requisição e quebrar IDs de fluxo/histórico.
func TestSyncDoesNotDeleteUnreadableOperation(t *testing.T) {
	const doc = "openapi: 3.0.3\ninfo: {title: Pets, version: '1'}\npaths:\n" +
		"  /pets:\n    get:\n      tags: [pets]\n      summary: Listar\n      responses: {'200': {description: ok}}\n" +
		"  /pets/{id}:\n    get:\n      tags: [pets]\n      summary: Buscar\n" +
		"      parameters: [{name: id, in: path, required: true, schema: {type: string}}]\n" +
		"      responses: {'200': {description: ok}}\n"
	const getOp = "    get:\n      tags: [pets]\n      summary: Buscar\n" +
		"      parameters: [{name: id, in: path, required: true, schema: {type: string}}]\n" +
		"      responses: {'200': {description: ok}}\n"
	h := newHarness(t)
	code, res := h.syncDoc(petsKey, "", "api/pets.yaml", doc)
	if code != http.StatusCreated {
		t.Fatalf("criar = %d", code)
	}
	col := res.Collection.ID
	_, byName := h.arvore(col)
	getPetID := byName["Buscar"].ID
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "f", "steps": []map[string]any{{"requestId": getPetID}}})
	before := h.fileSnapshot(col)

	// No meio da edição: a operação de Buscar ficou sem nada, e List mudou.
	halfEdited := strings.Replace(strings.Replace(doc, getOp, "    get:\n", 1), "summary: Listar", "summary: Listar todos", 1)
	for locale, want := range map[string]string{
		"":   "a sincronização não lê GET /pets/{id} no documento (não é um objeto, ou aponta para outro arquivo): corrija o arquivo; a coleção continua na última versão válida",
		"en": "sync cannot read GET /pets/{id} in the document (it is not an object, or it points to another file): fix the file; the collection stays at the last valid version",
	} {
		headers := map[string]string{}
		if locale != "" {
			headers["Accept-Language"] = locale
		}
		code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
			map[string]string{"key": petsKey, "path": "api/pets.yaml", "content": halfEdited}, headers)
		var apiErr struct{ Error string }
		_ = json.Unmarshal(raw, &apiErr)
		if code != http.StatusUnprocessableEntity || apiErr.Error != want {
			t.Errorf("%q: documento pela metade = %d %q, quer 422 %q", locale, code, apiErr.Error, want)
		}
	}
	if after := h.fileSnapshot(col); after != before {
		t.Errorf("a recusa mudou a coleção:\n%s\n%s", before, after)
	}

	// Terminada a edição, a requisição é a mesma — e o fluxo continua valendo.
	code, res = h.syncDoc(petsKey, "", "api/pets.yaml", strings.Replace(doc, "summary: Listar", "summary: Listar todos", 1))
	if code != http.StatusOK || res.Requests != (dto.RequestCounts{Updated: 1, Total: 2}) {
		t.Fatalf("edição terminada = %d %+v", code, res.Requests)
	}
	if _, byName := h.arvore(col); byName["Buscar"] == nil || byName["Buscar"].ID != getPetID {
		t.Errorf("Buscar trocou de id: %+v, quer %s", byName["Buscar"], getPetID)
	}
	if len(res.OrphanFlowSteps) != 0 {
		t.Errorf("fluxo %s ficou com passo órfão: %+v", flowID, res.OrphanFlowSteps)
	}

	// Uma operação nova ainda sem nada não recusa: não há requisição a perder.
	code, res = h.syncDoc(petsKey, "", "api/pets.yaml", doc+"  /novo:\n    post:\n")
	if code != http.StatusOK || res.Requests != (dto.RequestCounts{Updated: 1, Total: 2}) || len(res.Warnings) == 0 {
		t.Errorf("operação nova ilegível = %d %+v %v", code, res.Requests, res.Warnings)
	}
	// Nem na criação, que é como a importação comum.
	if code, res := h.syncDoc("file:///outro.yaml", "", "outro.yaml", halfEdited); code != http.StatusCreated || res.Requests.Total != 1 {
		t.Errorf("criar com operação ilegível = %d %+v", code, res.Requests)
	}
}
