package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// secretValue é o valor que, em nenhuma circunstância, pode sair pelas tools: é
// disso que trata a integração inteira.
const secretValue = "s3nh4-de-producao"

// Os outros segredos chegam cada um por um só caminho, para o teste dizer qual
// defesa falhou: globalSecret é uma global marcada como secreta (nome comum);
// folderSecret é a authKey escrita à mão na auth hawk de uma pasta;
// capturedSecret é o valor que um fluxo capturou; quotedSecret é o que uma
// captura que falhou cita na mensagem, e ninguém mais conhece.
const (
	globalSecret   = "global-secreta-7731"
	folderSecret   = "chave-hawk-da-pasta-5521"
	capturedSecret = "sessao-capturada-0042"
	quotedSecret   = "valor-cru-que-so-a-captura-viu"
)

// allSecrets é o que nenhuma saída de tool pode conter.
var allSecrets = []string{secretValue, globalSecret, folderSecret, capturedSecret, quotedSecret}

const testToken = "token-da-api-local"

// fakeConfig ajusta a API de mentira para um caso.
type fakeConfig struct {
	// ignoreOrigin imita uma instância anterior à marca de origem: a
	// importação cria a coleção sem olhar o parâmetro origem.
	ignoreOrigin bool

	mu sync.Mutex
	// deleted são as coleções que alguém mandou apagar.
	deleted []string
	// importQuery é a query recebida pela rota de importação.
	importQuery url.Values
	// runBody é o corpo recebido pela rota da rodada.
	runBody map[string]any
}

// fakeResqui responde como a API do Resqui, para o teste exercitar o
// servidor MCP inteiro sem banco nem rede de verdade.
func fakeResqui(t *testing.T, cfg *fakeConfig) *httptest.Server {
	t.Helper()
	if cfg == nil {
		cfg = &fakeConfig{}
	}
	mux := http.NewServeMux()

	respond := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(v); err != nil {
			t.Errorf("responder: %v", err)
		}
	}

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, map[string]string{"status": "ok", "service": "resqui"})
	})
	// As variáveis são guardadas de verdade, e a mesclagem é feita como a API
	// faz — do lado do servidor, numa chamada só.
	var mu sync.Mutex
	variables := map[string][]shared.KeyValue{
		"c1": {
			{Key: "baseUrl", Value: "", Enabled: true},
			{Key: "token", Value: secretValue, Enabled: true},
		},
		"e1":      {{Key: "token", Value: secretValue, Enabled: true}},
		"globals": {{Key: "mestre", Value: globalSecret, Enabled: true, Secret: true}},
	}
	names := map[string]string{"c1": "Pedidos", "e1": "staging"}

	merge := func(w http.ResponseWriter, r *http.Request, owner string) {
		var body struct {
			Variables []shared.VariablePatch `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("corpo do PATCH: %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		list, report := shared.MergeVariables(variables[owner], body.Variables)
		variables[owner] = list
		respond(w, struct {
			Name      string            `json:"name,omitempty"`
			Variables []shared.KeyValue `json:"variables"`
			shared.MergeReport
		}{Name: names[owner], Variables: list, MergeReport: report})
	}
	colMap := func() map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return map[string]any{
			"id": "c1", "name": names["c1"],
			"auth":      map[string]string{"type": "bearer", "token": "{{token}}"},
			"variables": variables["c1"],
			"headers":   []any{},
		}
	}

	mux.HandleFunc("GET /api/collections", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, []map[string]any{colMap()})
	})
	mux.HandleFunc("GET /api/collections/c1", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, colMap())
	})
	mux.HandleFunc("GET /api/globals", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		respond(w, map[string]any{"variables": variables["globals"]})
	})
	mux.HandleFunc("PATCH /api/globals/variables", func(w http.ResponseWriter, r *http.Request) {
		merge(w, r, "globals")
	})
	mux.HandleFunc("PATCH /api/collections/c1/variables", func(w http.ResponseWriter, r *http.Request) {
		merge(w, r, "c1")
	})
	mux.HandleFunc("PATCH /api/environments/e1/variables", func(w http.ResponseWriter, r *http.Request) {
		merge(w, r, "e1")
	})
	mux.HandleFunc("POST /api/collections/c1/environments", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("corpo do ambiente: %v", err)
		}
		body["id"], body["collectionId"] = "e2", "c1"
		respond(w, body)
	})
	mux.HandleFunc("GET /api/collections/c1/tree", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, []map[string]any{
			{"id": "f1", "type": "folder", "name": "Pedidos", "parentId": nil, "description": "Tudo de pedidos",
				"children": []map[string]any{
					{"id": "r1", "type": "request", "name": "Criar pedido", "method": "POST", "parentId": "f1"},
				}},
		})
	})
	mux.HandleFunc("GET /api/collections/c1/environments", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		respond(w, []map[string]any{{
			"id": "e1", "collectionId": "c1", "name": names["e1"], "variables": variables["e1"],
		}})
	})
	mux.HandleFunc("GET /api/environments/e1", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		respond(w, map[string]any{"id": "e1", "collectionId": "c1", "name": names["e1"], "variables": variables["e1"]})
	})
	mux.HandleFunc("GET /api/folders/f1", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, map[string]any{
			"id": "f1", "collectionId": "c1", "parentId": nil, "name": "Pedidos",
			// Um username num tipo que não o usa não pode sair.
			"auth": map[string]any{"type": "hawk", "username": "nao-devia-aparecer",
				"params": map[string]string{"authId": "id-publico", "authKey": folderSecret}},
		})
	})
	mux.HandleFunc("GET /api/requests/r1", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, map[string]any{
			"id": "r1", "collectionId": "c1", "folderId": "f1", "name": "Criar pedido", "method": "POST",
			"description": "Cria um pedido novo",
			"url":         "{{baseUrl}}/pedidos/:loja?api_key=" + secretValue,
			"headers": []map[string]any{
				{"key": "Accept", "value": "application/json", "enabled": true},
				{"key": "X-Api-Key", "value": secretValue, "enabled": true},
			},
			"pathVariables": []map[string]any{{"key": "loja", "value": "centro", "enabled": true}},
			"auth":          map[string]string{"type": "bearer", "token": "{{token}}"},
			"body":          map[string]any{"mode": "raw", "rawType": "json", "raw": `{"item":1}`},
			"scripts": map[string]string{
				"preRequest": `pm.environment.set("token", "` + secretValue + `");`,
				"test":       "pm.test(\"ok\", () => {});\nconsole.log(pm.environment.get(\"token\"));\n",
			},
			"examples": []map[string]any{{"id": "x1", "name": "Criado", "status": 201, "body": `{"token":"` + secretValue + `"}`}},
		})
	})
	mux.HandleFunc("POST /api/requests/r1/run", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("corpo da execução: %v", err)
		}
		if body["environmentId"] != "e1" {
			t.Errorf("o ambiente devia chegar à API, veio %q", body["environmentId"])
		}
		respond(w, responseWithSecrets())
	})
	mux.HandleFunc("GET /api/flows/fl1", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, map[string]any{
			"id": "fl1", "collectionId": "c1", "name": "Login",
			"steps": []map[string]any{{"id": "p1", "requestId": "r1", "captures": []map[string]any{{"var": "sessao"}}}},
		})
	})
	mux.HandleFunc("POST /api/flows/fl1/run", func(w http.ResponseWriter, _ *http.Request) {
		resp := responseWithSecrets()
		respond(w, map[string]any{
			"flowId": "fl1", "name": "Login", "durationMs": 30,
			"variables": map[string]string{"sessao": capturedSecret},
			"error":     "fluxo interrompido",
			"steps": []map[string]any{
				{
					"stepId": "p1", "requestId": "r1", "name": "Entrar", "response": resp,
					"captured": []map[string]any{{"var": "sessao", "value": capturedSecret, "from": "body"}},
				},
				{
					"stepId": "p2", "requestId": "r1", "name": "Trocar o código",
					"response": map[string]any{"status": 302, "body": "sessão " + capturedSecret,
						"tests": []map[string]any{{"name": "recebeu " + capturedSecret, "passed": true}}},
					"error": `captura "code": "` + quotedSecret + `" não traz o parâmetro code`,
				},
			},
		})
	})
	mux.HandleFunc("POST /api/collections/c1/run", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("corpo da rodada: %v", err)
		}
		cfg.mu.Lock()
		cfg.runBody = body
		cfg.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range runEvents() {
			b, err := json.Marshal(e)
			if err != nil {
				t.Errorf("evento: %v", err)
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e["type"], b); err != nil {
				t.Errorf("escrever evento: %v", err)
			}
		}
	})
	mux.HandleFunc("POST /api/collections/import", func(w http.ResponseWriter, r *http.Request) {
		cfg.mu.Lock()
		cfg.importQuery = r.URL.Query()
		cfg.mu.Unlock()
		origin := ""
		if !cfg.ignoreOrigin {
			origin = r.URL.Query().Get("origem")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(map[string]any{
			"collection": map[string]any{"id": "c9", "name": "Importada", "origin": origin,
				"auth": map[string]string{"type": "none"}},
			"source": "postman", "folders": 1, "requests": 2,
			"warnings":       []string{"o exemplo foi cortado"},
			"warningDetails": []map[string]string{{"code": "example.truncated", "path": "Pasta/Req", "message": "o exemplo foi cortado"}},
		}); err != nil {
			t.Errorf("responder: %v", err)
		}
	})
	mux.HandleFunc("DELETE /api/collections/{id}", func(w http.ResponseWriter, r *http.Request) {
		cfg.mu.Lock()
		cfg.deleted = append(cfg.deleted, r.PathValue("id"))
		cfg.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("PUT /api/collections/c1/mock", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("corpo do mock: %v", err)
		}
		respond(w, map[string]any{
			"enabled": body["enabled"], "collectionId": "c1", "port": 8081,
			"running": true, "url": "http://127.0.0.1:8081",
			"routes": []map[string]any{{"method": "GET", "path": "/pedidos", "names": []string{"lista"}}},
		})
	})
	mux.HandleFunc("GET /api/history", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, []map[string]any{{
			"id": "h1", "name": "Criar pedido", "method": "POST",
			// O token no caminho só se reconhece pelo valor.
			"url":    "https://api.exemplo.com/bot" + secretValue + "/pedidos?api_key=" + secretValue,
			"status": 201, "durationMs": 12.5, "createdAt": "2026-08-31T10:00:00Z",
		}})
	})

	// O token é conferido em tudo menos no health, como na API de verdade.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" && r.Header.Get(tokenHeader) != testToken {
			http.Error(w, `{"error":"token ausente"}`, http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// responseWithSecrets é uma execução em que o segredo está em todo lugar onde
// um script ou a rede conseguem pô-lo: na URL enviada (caminho e query), no
// header enviado, no nome e na mensagem de um teste, no console, no erro de
// script, nos avisos e no erro de rede.
func responseWithSecrets() map[string]any {
	return map[string]any{
		"status": 201, "statusText": "201 Created", "durationMs": 12.5, "size": 9,
		"contentType": "application/json",
		"headers":     map[string][]string{"Set-Cookie": {"sessao=" + secretValue}, "X-Eco": {"recebi " + secretValue}},
		"body":        `{"id":42}`,
		"timings":     map[string]float64{"dns": 1, "connect": 2, "tls": 3, "firstByte": 4, "download": 5},
		"error":       `Post "https://api.exemplo.com/bot` + secretValue + `/x": conexão recusada`,
		"request": map[string]any{
			"method": "POST", "url": "https://api.exemplo.com/bot" + secretValue + "/pedidos?api_key=" + secretValue,
			"headers": map[string][]string{"Authorization": {"Bearer " + secretValue}},
			"body":    `{"senha":"` + secretValue + `"}`,
		},
		"tests": []map[string]any{
			{"name": "token=" + secretValue, "passed": false, "error": "esperava " + globalSecret + " e veio outra", "phase": "test"},
			{"name": "status 201", "passed": true, "phase": "test"},
			{"name": "pulado", "passed": false, "skipped": true},
		},
		"console": []map[string]any{{"level": "log", "message": "o token é " + secretValue}},
		"script": map[string]any{
			"testError":         "Error: " + folderSecret,
			"testErrorAt":       map[string]any{"level": "request", "name": "Criar pedido", "line": 2, "column": 7},
			"changes":           []map[string]any{{"scope": "environment", "key": "token"}, {"scope": "globals", "key": "velho", "unset": true}},
			"warnings":          []string{"pm.environment.set sem ambiente: " + secretValue},
			"durationMs":        3.5,
			"preRequestError":   "",
			"preRequestErrorAt": nil,
		},
		"warnings": []string{"codificação desconhecida em " + secretValue},
	}
}

// runEvents é uma rodada de duas iterações com o segredo nos lugares
// que um script alcança.
func runEvents() []map[string]any {
	item := map[string]any{"id": "r1", "name": "Criar pedido", "method": "POST", "path": []string{"Pedidos"}}
	reqEvent := func(i int) map[string]any {
		return map[string]any{
			"type": "request", "iteration": i, "position": 0, "item": item,
			"response": map[string]any{"status": 201, "statusText": "Created", "durationMs": 10, "size": 9,
				"method": "POST", "url": "https://api.exemplo.com/bot" + secretValue + "/pedidos"},
			"tests": []map[string]any{
				{"name": "token=" + secretValue, "passed": false, "error": "esperava " + globalSecret},
				{"name": "status", "passed": true},
			},
			"console": []map[string]any{{"level": "log", "message": secretValue}},
			"script":  map[string]any{"changes": []map[string]any{{"scope": "collection", "key": "token"}}},
		}
	}
	failure := map[string]any{"iteration": 0, "item": map[string]any{"id": "r1", "name": "Criar pedido"},
		"source": "assertion", "test": "token=" + secretValue, "message": "esperava " + globalSecret}
	return []map[string]any{
		{"type": "start", "collection": map[string]any{"id": "c1", "name": "Pedidos"}, "iterations": 2, "plan": []any{item}},
		{"type": "iteration", "iteration": 0, "iterations": 2},
		{"type": "progress", "iteration": 0, "position": 0, "item": item},
		reqEvent(0),
		{"type": "iteration", "iteration": 1, "iterations": 2},
		reqEvent(1),
		{"type": "done", "aborted": true, "error": "parou na falha de " + folderSecret, "summary": map[string]any{
			"iterations":        map[string]int{"total": 2, "failed": 0},
			"requests":          map[string]int{"total": 2, "failed": 0},
			"prerequestScripts": map[string]int{"total": 2, "failed": 0},
			"testScripts":       map[string]int{"total": 2, "failed": 0},
			"assertions":        map[string]int{"total": 4, "failed": 2, "skipped": 0},
			"durationMs":        25, "responseAverageMs": 10, "responseMinMs": 10, "responseMaxMs": 10,
			"bytesReceived": 18,
			"failures":      []any{failure, failure},
		}},
	}
}

// newSession liga um cliente MCP ao servidor por um transporte em memória.
func newSession(t *testing.T, opts Options) *mcp.ClientSession {
	t.Helper()
	return newSessionWith(t, opts, nil)
}

// newSessionWith é newSession com a API de mentira ajustada por cfg.
func newSessionWith(t *testing.T, opts Options, cfg *fakeConfig) *mcp.ClientSession {
	t.Helper()
	api := fakeResqui(t, cfg)
	cli := NewClient(strings.TrimPrefix(api.URL, "http://"), testToken)

	ctx := t.Context()
	if err := cli.Ping(ctx); err != nil {
		t.Fatalf("saudação: %v", err)
	}

	srvTransport, cliTransport := mcp.NewInMemoryTransports()
	go func() {
		if err := BuildServer(cli, opts).Run(ctx, srvTransport); err != nil && ctx.Err() == nil {
			t.Errorf("servidor MCP: %v", err)
		}
	}()

	sess, err := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil).
		Connect(ctx, cliTransport, nil)
	if err != nil {
		t.Fatalf("conectar: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess
}

// callTool executa uma tool e devolve o texto do resultado.
func callTool(t *testing.T, sess *mcp.ClientSession, name string, args any) string {
	t.Helper()
	res, err := sess.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("chamar %s: %v", name, err)
	}
	if res.IsError {
		t.Fatalf("%s devolveu erro: %s", name, resultText(t, res))
	}
	return resultText(t, res)
}

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	var sb strings.Builder
	for _, c := range res.Content {
		if txt, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(txt.Text)
		}
	}
	return sb.String()
}

// TestNoToolLeaksCredential é o teste que sustenta a integração inteira: se
// o segredo puder ser lido por aqui, mandar o agente executar a requisição
// salva deixa de ser mais seguro do que entregar o token a ele.
//
// A API de mentira põe os segredos em cada superfície sensível: parâmetro de
// auth, código de script, linha de console, nome e mensagem de teste, erro de
// script, global secreta, segmento de caminho resolvido, valor capturado e
// mensagem de captura.
func TestNoToolLeaksCredential(t *testing.T) { assertNoToolLeaksCredential(t, Options{}) }

// assertNoToolLeaksCredential é o corpo de TestNoToolLeaksCredential, com as
// opções do servidor como parâmetro: a ocultação não pode depender do idioma,
// e o mesmo roteiro roda em cada um (TestRedactionDoesNotDependOnLocale).
func assertNoToolLeaksCredential(t *testing.T, opts Options) {
	t.Helper()
	sess := newSession(t, opts)
	file := filepath.Join(t.TempDir(), "colecao.json")
	if err := os.WriteFile(file, []byte(`{"info":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	outputs := map[string]string{
		"list_collections":  callTool(t, sess, "list_collections", nil),
		"collection_tree":   callTool(t, sess, "collection_tree", map[string]string{"collection_id": "c1"}),
		"list_environments": callTool(t, sess, "list_environments", map[string]string{"collection_id": "c1"}),
		"list_globals":      callTool(t, sess, "list_globals", nil),
		"get_request":       callTool(t, sess, "get_request", map[string]string{"request_id": "r1"}),
		"execute_request":   callTool(t, sess, "execute_request", map[string]string{"request_id": "r1", "environment_id": "e1"}),
		"execute_flow":      callTool(t, sess, "execute_flow", map[string]string{"flow_id": "fl1"}),
		"run_collection":    callTool(t, sess, "run_collection", map[string]any{"collection_id": "c1", "environment_id": "e1"}),
		"history":           callTool(t, sess, "history", nil),
		"import_collection": callTool(t, sess, "import_collection", map[string]string{"file": file}),
		"set_variables":     callTool(t, sess, "set_variables", map[string]any{"global": true, "variables": map[string]string{"mestre": "outra-global-1234"}}),
	}
	for name, out := range outputs {
		for _, s := range append(allSecrets, "outra-global-1234", "nao-devia-aparecer") {
			if strings.Contains(out, s) {
				t.Errorf("%s vazou %q: %s", name, s, out)
			}
		}
	}

	// Vazar não é o mesmo que esconder tudo: o que não é segredo tem de chegar.
	if !strings.Contains(outputs["list_collections"], `"token"`) {
		t.Error("os nomes das variáveis deviam aparecer, mesmo sem os valores")
	}
	if !strings.Contains(outputs["get_request"], "{{baseUrl}}/pedidos/:loja") {
		t.Error("a URL salva devia aparecer como está escrita")
	}
	if !strings.Contains(outputs["get_request"], "{{token}}") {
		t.Error("a referência à variável devia aparecer, para o agente entender a autenticação")
	}
	if !strings.Contains(outputs["list_globals"], `"mestre"`) {
		t.Error("o nome da global devia aparecer")
	}
}

func TestExecuteReturnsResponseWithoutSentBody(t *testing.T) {
	sess := newSession(t, Options{})
	out := callTool(t, sess, "execute_request",
		map[string]string{"request_id": "r1", "environment_id": "e1"})

	var exec executionView
	if err := json.Unmarshal([]byte(out), &exec); err != nil {
		t.Fatalf("resultado não é o esperado: %v (%s)", err, out)
	}
	if exec.Status != 201 || exec.Body != `{"id":42}` {
		t.Errorf("a resposta devia chegar inteira: %+v", exec)
	}
	if exec.Sent.Method != "POST" || strings.Contains(exec.Sent.URL, secretValue) {
		t.Errorf("o envio devia voltar identificado e sem segredo: %+v", exec.Sent)
	}
	if strings.Contains(out, `"senha"`) {
		t.Error("o corpo enviado não devia voltar: numa requisição de login ele é a senha")
	}
}

func TestLargeBodyIsTruncated(t *testing.T) {
	sess := newSession(t, Options{BodyLimit: 4})
	out := callTool(t, sess, "execute_request", map[string]string{"request_id": "r1", "environment_id": "e1"})

	var exec executionView
	if err := json.Unmarshal([]byte(out), &exec); err != nil {
		t.Fatalf("resultado não é o esperado: %v", err)
	}
	if !exec.Truncated || !strings.Contains(exec.Body, "truncado") {
		t.Errorf("o corpo devia ser cortado no limite: %+v", exec)
	}
}

func TestReadOnlyOmitsMutatingTools(t *testing.T) {
	sess := newSession(t, Options{ReadOnly: true})
	res, err := sess.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("listar tools: %v", err)
	}
	names := map[string]bool{}
	for _, tool := range res.Tools {
		names[tool.Name] = true
	}
	for _, forbidden := range []string{
		"execute_request", "execute_flow", "run_collection", "import_collection", "create_mock",
		"configure_mock", "set_variables", "create_environment",
	} {
		if names[forbidden] {
			t.Errorf("%s não devia existir em modo somente leitura", forbidden)
		}
	}
	for _, expected := range []string{"list_collections", "collection_tree", "get_request", "history", "list_globals"} {
		if !names[expected] {
			t.Errorf("%s devia continuar disponível", expected)
		}
	}
}

func TestConfigureMockReturnsURLAndRoutes(t *testing.T) {
	sess := newSession(t, Options{})
	out := callTool(t, sess, "configure_mock", map[string]any{"enabled": true, "collection_id": "c1"})
	if !strings.Contains(out, "http://127.0.0.1:8081") || !strings.Contains(out, "/pedidos") {
		t.Errorf("o mock devia devolver a base e as rotas: %s", out)
	}
}

func TestPingRejectsOtherService(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"service":"outra-coisa"}`)); err != nil {
			t.Errorf("escrever: %v", err)
		}
	}))
	defer other.Close()

	err := NewClient(strings.TrimPrefix(other.URL, "http://"), "").Ping(context.Background())
	if err == nil || !strings.Contains(err.Error(), "não é o Resqui") {
		t.Fatalf("a saudação devia recusar outro serviço, veio %v", err)
	}
}

func TestSetVariablesOnCollection(t *testing.T) {
	sess := newSession(t, Options{})

	out := callTool(t, sess, "set_variables", map[string]any{
		"collection_id": "c1",
		"variables":     map[string]string{"baseUrl": "https://staging.exemplo.com"},
	})
	var report variablesView
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("resultado inesperado: %v (%s)", err, out)
	}
	if !strings.Contains(report.Scope, "Pedidos") {
		t.Errorf("o relato devia dizer onde mexeu: %q", report.Scope)
	}
	if strings.Join(report.Filled, ",") != "baseUrl" {
		t.Errorf("baseUrl estava vazia e devia contar como preenchida: %+v", report)
	}
	if strings.Join(report.Variables, ",") != "baseUrl,token" {
		t.Errorf("a variável não nomeada devia sobreviver: %v", report.Variables)
	}
	if strings.Contains(out, "staging.exemplo.com") {
		t.Error("o relato não devia repetir os valores")
	}

	// A gravação chegou mesmo à API, e não parou no relatório.
	if !strings.Contains(callTool(t, sess, "list_collections", nil), `"baseUrl"`) {
		t.Error("a coleção devia continuar listando baseUrl")
	}
}

func TestSetVariablesOverwriteReported(t *testing.T) {
	sess := newSession(t, Options{})
	out := callTool(t, sess, "set_variables", map[string]any{
		"environment_id": "e1",
		"variables":      map[string]string{"token": "outro-valor"},
	})
	var report variablesView
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("resultado inesperado: %v (%s)", err, out)
	}
	if !strings.Contains(report.Scope, "staging") {
		t.Errorf("o relato devia nomear o ambiente: %q", report.Scope)
	}
	// Trocar uma credencial que já tinha valor é o que precisa ficar visível.
	if strings.Join(report.Overwritten, ",") != "token" {
		t.Errorf("a troca devia ser relatada como sobrescrita: %+v", report)
	}
	if strings.Contains(out, secretValue) || strings.Contains(out, "outro-valor") {
		t.Error("nem o valor antigo nem o novo deviam aparecer")
	}
}

func TestSetVariablesRequiresTarget(t *testing.T) {
	sess := newSession(t, Options{})
	res, err := sess.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "set_variables", Arguments: map[string]any{"variables": map[string]string{"a": "1"}},
	})
	if err != nil {
		t.Fatalf("chamar: %v", err)
	}
	if !res.IsError || !strings.Contains(resultText(t, res), "coleção ou o ambiente") {
		t.Errorf("sem destino, a tool devia recusar com uma explicação: %s", resultText(t, res))
	}

	// Global junto com coleção é ambíguo: recusa em vez de escolher um.
	res, err = sess.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "set_variables", Arguments: map[string]any{"global": true, "collection_id": "c1", "variables": map[string]string{"a": "1"}},
	})
	if err != nil {
		t.Fatalf("chamar: %v", err)
	}
	if !res.IsError {
		t.Errorf("sem destino, a tool devia recusar com uma explicação: %s", resultText(t, res))
	}
}

func TestCreateEnvironment(t *testing.T) {
	sess := newSession(t, Options{})
	out := callTool(t, sess, "create_environment", map[string]any{
		"collection_id": "c1", "name": "producao",
		"variables": map[string]string{"baseUrl": "https://api.exemplo.com", "token": "prod-123"},
	})
	var created environmentView
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("resultado inesperado: %v (%s)", err, out)
	}
	if created.ID == "" || created.Name != "producao" {
		t.Errorf("o ambiente devia voltar identificado: %+v", created)
	}
	if strings.Join(created.Variables, ",") != "baseUrl,token" {
		t.Errorf("as variáveis iniciais deviam aparecer pelos nomes: %v", created.Variables)
	}
	if strings.Contains(out, "prod-123") {
		t.Error("o valor não devia voltar, nem no ambiente recém-criado")
	}
}

// Um id vem do agente, e o agente repete o que leu — inclusive o que uma
// resposta de API mal-intencionada sugeriu. Ele ocupa um segmento da rota e não
// pode virar outra rota: `../history` no lugar de uma coleção alcançaria um
// endpoint que a tool nunca se propôs a chamar.
func TestIDDoesNotEscapeRouteSegment(t *testing.T) {
	sess := newSession(t, Options{})

	cases := map[string]map[string]string{
		"collection_tree":   {"collection_id": "c1/../../history?x="},
		"list_environments": {"collection_id": "../collections?x="},
		"list_mocks":        {"collection_id": ".."},
		"get_request":       {"request_id": "../collections/c1/tree#"},
	}
	for name, args := range cases {
		res, err := sess.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("chamar %s: %v", name, err)
		}
		if !res.IsError {
			t.Errorf("%s aceitou %v e alcançou outra rota: %s", name, args, resultText(t, res))
		}
	}

	// Um id comum continua funcionando.
	if out := callTool(t, sess, "collection_tree", map[string]string{"collection_id": "c1"}); !strings.Contains(out, "Criar pedido") {
		t.Errorf("a árvore de um id válido deveria vir: %s", out)
	}
}

// Os testes de um script voltam com nome, veredito e mensagem; o console
// volta só contado; das variáveis alteradas, escopo e nome.
func TestExecuteReportsTestsWithoutConsole(t *testing.T) {
	sess := newSession(t, Options{})
	out := callTool(t, sess, "execute_request", map[string]string{"request_id": "r1", "environment_id": "e1"})

	var exec executionView
	if err := json.Unmarshal([]byte(out), &exec); err != nil {
		t.Fatalf("resultado inesperado: %v (%s)", err, out)
	}
	if len(exec.Tests) != 3 {
		t.Fatalf("os três testes deviam voltar: %+v", exec.Tests)
	}
	want := []testView{
		{Name: "token=" + redactedMark, Result: "failed", Message: "esperava " + redactedMark + " e veio outra", Phase: "test"},
		{Name: "status 201", Result: "passed", Phase: "test"},
		{Name: "pulado", Result: "skipped"},
	}
	for i, q := range want {
		if exec.Tests[i] != q {
			t.Errorf("teste %d = %+v, queria %+v", i, exec.Tests[i], q)
		}
	}
	if exec.ConsoleLines != 1 || strings.Contains(out, "o token é") {
		t.Errorf("o console devia vir só contado: %d linhas, saída %s", exec.ConsoleLines, out)
	}
	if exec.Script == nil || len(exec.Script.ChangedVariables) != 2 ||
		exec.Script.ChangedVariables[0] != (changedVariableView{Scope: "environment", Name: "token"}) ||
		!exec.Script.ChangedVariables[1].Unset {
		t.Errorf("as variáveis alteradas deviam vir por escopo e nome: %+v", exec.Script)
	}
	if exec.Script.TestErrorAt == nil || exec.Script.TestErrorAt.Line != 2 || exec.Script.TestErrorAt.Column != 7 {
		t.Errorf("a posição do erro de script devia vir: %+v", exec.Script.TestErrorAt)
	}
	if exec.Timings == nil || exec.Timings.DNS != 1 || exec.Timings.Download != 5 {
		t.Errorf("as fases de tempo deviam vir: %+v", exec.Timings)
	}
	if len(exec.Warnings) != 1 || !strings.Contains(exec.Warnings[0], "codificação desconhecida") {
		t.Errorf("os avisos da resposta deviam vir ocultados: %v", exec.Warnings)
	}
	if exec.Headers["X-Eco"][0] != "recebi "+redactedMark {
		t.Errorf("um header comum que ecoa a credencial devia sair pela ocultação por valor: %v", exec.Headers)
	}
}

// get_request mostra que há scripts, não o código; dos exemplos, nome e
// status; as variáveis de caminho e a descrição; a URL sem a api key literal.
func TestGetRequestShowsScriptsWithoutCode(t *testing.T) {
	sess := newSession(t, Options{})
	out := callTool(t, sess, "get_request", map[string]string{"request_id": "r1"})
	var req requestView
	if err := json.Unmarshal([]byte(out), &req); err != nil {
		t.Fatalf("resultado inesperado: %v (%s)", err, out)
	}
	if req.Scripts == nil || req.Scripts.PreRequest == nil || req.Scripts.PreRequest.Lines != 1 ||
		req.Scripts.Test == nil || req.Scripts.Test.Lines != 2 {
		t.Errorf("a presença e o tamanho dos scripts deviam vir: %+v", req.Scripts)
	}
	if strings.Contains(out, "pm.environment") || strings.Contains(out, "console.log") {
		t.Errorf("o código dos scripts não devia vir: %s", out)
	}
	if len(req.Examples) != 1 || req.Examples[0] != (exampleView{Name: "Criado", Status: 201}) {
		t.Errorf("os exemplos deviam vir só por nome e status: %+v", req.Examples)
	}
	if len(req.PathVariables) != 1 || req.PathVariables[0].Value != "centro" {
		t.Errorf("as variáveis de caminho deviam vir: %+v", req.PathVariables)
	}
	if req.Description != "Cria um pedido novo" {
		t.Errorf("a descrição devia vir: %q", req.Description)
	}
	if req.URL != "{{baseUrl}}/pedidos/:loja?api_key="+redactedMark {
		t.Errorf("a URL devia passar por redactURL: %q", req.URL)
	}
}

// execute_flow: os testes de cada passo voltam; a captura que falhou não
// cita o valor que viu; o corpo do passo que falhou sai sem o valor capturado.
func TestExecuteFlowRedactsCaptures(t *testing.T) {
	sess := newSession(t, Options{})
	out := callTool(t, sess, "execute_flow", map[string]string{"flow_id": "fl1"})
	var report flowRunView
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("resultado inesperado: %v (%s)", err, out)
	}
	if len(report.Steps) != 2 {
		t.Fatalf("os dois passos deviam vir: %+v", report.Steps)
	}
	if got := report.Steps[1].Error; got != `captura "code": "`+redactedMark+`" não traz o parâmetro code` {
		t.Errorf("a captura devia ser nomeada sem o valor citado: %q", got)
	}
	if report.Steps[1].Body != "sessão "+redactedMark {
		t.Errorf("o corpo do passo que falhou devia sair sem o valor capturado: %q", report.Steps[1].Body)
	}
	if len(report.Steps[0].Tests) != 3 || report.Steps[1].Tests[0].Name != "recebeu "+redactedMark {
		t.Errorf("os testes de cada passo deviam vir ocultados: %+v", report.Steps)
	}
	if strings.Join(report.CapturedVariables, ",") != "sessao" {
		t.Errorf("as capturadas deviam vir por nome: %v", report.CapturedVariables)
	}
}

func TestRunCollectionReturnsSummary(t *testing.T) {
	cfg := &fakeConfig{}
	sess := newSessionWith(t, Options{}, cfg)
	dataFile := filepath.Join(t.TempDir(), "linhas.csv")
	if err := os.WriteFile(dataFile, []byte("id\n1\n2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := callTool(t, sess, "run_collection", map[string]any{
		"collection_id": "c1", "environment_id": "e1", "requests": []string{"r1"},
		"iterations": 2, "delay_ms": 5, "stop_on_failure": true, "data_file": dataFile,
	})

	cfg.mu.Lock()
	body := cfg.runBody
	cfg.mu.Unlock()
	if body["environmentId"] != "e1" || body["iterations"] != float64(2) || body["delayMs"] != float64(5) ||
		body["stopOnFailure"] != true || body["stopOnError"] != nil {
		t.Errorf("o pedido da rodada devia seguir o contrato: %v", body)
	}
	if ids, _ := body["requestIds"].([]any); len(ids) != 1 || ids[0] != "r1" {
		t.Errorf("as requisições escolhidas deviam ir na ordem: %v", body["requestIds"])
	}
	if d, _ := body["data"].(map[string]any); d["format"] != "csv" || d["content"] != "id\n1\n2\n" {
		t.Errorf("o arquivo de dados devia ir com o formato: %v", body["data"])
	}
	if _, askedBodies := body["saveResponses"]; askedBodies {
		t.Error("a rodada do agente não devia pedir as respostas inteiras")
	}

	var r runView
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("resultado inesperado: %v (%s)", err, out)
	}
	if r.Collection != "Pedidos" || r.Summary.Iterations != 2 || r.Summary.Assertions.Total != 4 || r.Summary.Assertions.Failed != 2 {
		t.Errorf("o resumo devia trazer os contadores: %+v", r)
	}
	if len(r.Requests) != 2 || r.Requests[1].Iteration != 1 || r.Requests[0].PassedTests != 1 || r.Requests[0].FailedTests != 1 {
		t.Errorf("uma linha por requisição executada: %+v", r.Requests)
	}
	if len(r.Failures) != 2 || r.Failures[0].Test != "token="+redactedMark || r.Failures[0].Message != "esperava "+redactedMark ||
		r.Failures[0].Source != "assertion" {
		t.Errorf("as falhas deviam vir com teste e mensagem ocultados: %+v", r.Failures)
	}
	if !r.Aborted || r.Error != "parou na falha de "+redactedMark {
		t.Errorf("a interrupção devia aparecer, com o erro ocultado: %v %q", r.Aborted, r.Error)
	}
	if len(r.ChangedVariables) != 1 || r.ChangedVariables[0].Name != "token" || r.ConsoleLines != 2 {
		t.Errorf("variáveis por nome e console só contado: %+v", r)
	}
	if strings.Contains(out, `"body"`) || strings.Contains(out, `"console"`) {
		t.Errorf("a rodada não devia trazer corpo nem console: %s", out)
	}
}

func TestImportCollectionMarksOrigin(t *testing.T) {
	cfg := &fakeConfig{}
	sess := newSessionWith(t, Options{}, cfg)
	file := filepath.Join(t.TempDir(), "api.postman_collection.json")
	if err := os.WriteFile(file, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := callTool(t, sess, "import_collection", map[string]string{"file": file})

	cfg.mu.Lock()
	q := cfg.importQuery
	cfg.mu.Unlock()
	if q.Get("origem") != collection.OriginMCP {
		t.Errorf("a importação devia pedir a marca de origem: %v", q)
	}
	if q.Get("arquivo") != "api.postman_collection.json" {
		t.Errorf("só o nome do arquivo devia ir, sem a pasta: %v", q)
	}
	var r struct {
		Collection collectionView `json:"collection"`
		Warnings   []warningView  `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("resultado inesperado: %v (%s)", err, out)
	}
	if r.Collection.Origin != collection.OriginMCP {
		t.Errorf("a coleção devia voltar marcada: %+v", r.Collection)
	}
	if len(r.Warnings) != 1 || r.Warnings[0] != (warningView{Code: "example.truncated", Path: "Pasta/Req", Message: "o exemplo foi cortado"}) {
		t.Errorf("os avisos deviam vir com código e caminho: %+v", r.Warnings)
	}
	cfg.mu.Lock()
	defer cfg.mu.Unlock()
	if len(cfg.deleted) != 0 {
		t.Errorf("nada devia ser apagado: %v", cfg.deleted)
	}
}

// Importar e executar equivale a execução avulsa; com globais e scripts a
// coleção do agente leria o que é da pessoa. Uma instância que não marca a
// origem não pode ficar com a coleção.
func TestImportCollectionRollsBackWhenAPIUnmarked(t *testing.T) {
	cfg := &fakeConfig{ignoreOrigin: true}
	sess := newSessionWith(t, Options{}, cfg)
	file := filepath.Join(t.TempDir(), "api.json")
	if err := os.WriteFile(file, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := sess.CallTool(t.Context(), &mcp.CallToolParams{Name: "import_collection", Arguments: map[string]string{"file": file}})
	if err != nil {
		t.Fatalf("chamar: %v", err)
	}
	if !res.IsError || !strings.Contains(resultText(t, res), "desfeita") {
		t.Errorf("a importação sem marca devia ser recusada: %s", resultText(t, res))
	}
	cfg.mu.Lock()
	defer cfg.mu.Unlock()
	if strings.Join(cfg.deleted, ",") != "c9" {
		t.Errorf("a coleção criada sem marca devia ser apagada: %v", cfg.deleted)
	}
}

func TestSetVariablesRemoves(t *testing.T) {
	sess := newSession(t, Options{})
	out := callTool(t, sess, "set_variables", map[string]any{
		"collection_id": "c1", "remove": []string{"token"},
	})
	var report variablesView
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("resultado inesperado: %v (%s)", err, out)
	}
	if strings.Join(report.Removed, ",") != "token" || strings.Join(report.Variables, ",") != "baseUrl" {
		t.Errorf("a remoção devia ser relatada e a lista ficar sem a variável: %+v", report)
	}
}

func TestSetVariablesGlobals(t *testing.T) {
	sess := newSession(t, Options{})
	out := callTool(t, sess, "set_variables", map[string]any{
		"global": true, "variables": map[string]string{"regiao": "sa-east-1"},
	})
	var report variablesView
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("resultado inesperado: %v (%s)", err, out)
	}
	if report.Scope != "globais" || strings.Join(report.Created, ",") != "regiao" ||
		strings.Join(report.Variables, ",") != "mestre,regiao" {
		t.Errorf("a global devia ser criada e relatada por nome: %+v", report)
	}
	if strings.Contains(out, "sa-east-1") {
		t.Error("o valor não devia voltar")
	}
}

// collection_tree usa visão própria para que campo novo no TreeNode não saia sem revisão.
func TestTreeIsOwnView(t *testing.T) {
	sess := newSession(t, Options{})
	out := callTool(t, sess, "collection_tree", map[string]string{"collection_id": "c1"})
	var nodes []map[string]any
	if err := json.Unmarshal([]byte(out), &nodes); err != nil {
		t.Fatalf("resultado inesperado: %v (%s)", err, out)
	}
	allowed := map[string]bool{"id": true, "type": true, "name": true, "method": true, "description": true, "children": true}
	var check func(nodes []map[string]any)
	check = func(nodes []map[string]any) {
		for _, n := range nodes {
			for key := range n {
				if !allowed[key] {
					t.Errorf("o nó tem o campo %q, fora da visão", key)
				}
			}
			if children, ok := n["children"].([]any); ok {
				var sub []map[string]any
				for _, f := range children {
					sub = append(sub, f.(map[string]any))
				}
				check(sub)
			}
		}
	}
	check(nodes)
	if !strings.Contains(out, `"type":"folder"`) || !strings.Contains(out, `"type":"request"`) {
		t.Errorf("os tipos deviam vir no vocabulário das visões: %s", out)
	}
}
