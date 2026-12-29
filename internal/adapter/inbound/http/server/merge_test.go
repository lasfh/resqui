package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Regressões da regra de PUT em internal/application/apperr/put.go: campo
// ausente mantém o valor salvo; campo presente substitui por inteiro.

// putJSON manda o corpo cru (o teste controla o que está presente) e devolve
// o status, a resposta decodificada e os headers.
func (h *harness) putJSON(path, body string, out any) (int, http.Header) {
	h.t.Helper()
	req, err := http.NewRequest(http.MethodPut, h.srv.URL+path, strings.NewReader(body))
	if err != nil {
		h.t.Fatalf("montar requisição: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatalf("PUT %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if out != nil && resp.StatusCode < 300 {
		if err := json.Unmarshal(b, out); err != nil {
			h.t.Fatalf("decodificar resposta de PUT %s: %v (%s)", path, err, b)
		}
	}
	return resp.StatusCode, resp.Header
}

// newTestRequest cria uma coleção e uma requisição com o corpo dado.
func newTestRequest(h *harness, body map[string]any) (col, id string) {
	h.t.Helper()
	col = h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	id = h.mustCreate("/api/collections/"+col+"/requests", body)
	return col, id
}

// O PUT de uma requisição substitui por inteiro cada lista e cada subobjeto que
// veio no corpo — headers, parâmetros da auth, scripts, corpo GraphQL,
// variáveis de caminho, campos de multipart —: nada da linha apagada ou do
// campo ausente sobra na que ficou, e o banco conta o mesmo que a resposta.
func TestPutRequestReplacesListsAndSubobjects(t *testing.T) {
	cases := []struct {
		name   string
		create map[string]any
		put    string
		check  func(t *testing.T, r collection.Request)
	}{
		{
			// Apagar a primeira linha não pode herdar descrição/segredo na segunda.
			name: "lista sem a primeira linha não herda campos dela",
			create: map[string]any{"name": "r", "headers": []map[string]any{
				{"key": "A", "value": "1", "enabled": true, "description": "da A", "secret": true},
				{"key": "B", "value": "2", "enabled": true},
			}},
			put: `{"headers":[{"key":"B","value":"2","enabled":true}]}`,
			check: func(t *testing.T, r collection.Request) {
				if len(r.Headers) != 1 || r.Headers[0] != (shared.KeyValue{Key: "B", Value: "2", Enabled: true}) {
					t.Errorf("headers = %+v, quer só B, sem descrição nem segredo", r.Headers)
				}
			},
		},
		{
			// Chave retirada de auth.params não pode continuar gravada.
			name: "chave retirada de auth.params some",
			create: map[string]any{"name": "r", "auth": map[string]any{"type": "oauth1",
				"params": map[string]string{"consumerKey": "ck", "consumerSecret": "cs"}}},
			put: `{"auth":{"type":"oauth1","params":{"consumerKey":"ck"}}}`,
			check: func(t *testing.T, r collection.Request) {
				if _, ok := r.Auth.Params["consumerSecret"]; ok || r.Auth.Param("consumerKey") != "ck" {
					t.Errorf("params = %v, quer só consumerKey", r.Auth.Params)
				}
			},
		},
		{
			// O segredo de um tipo anterior não sobrevive à troca de tipo.
			name: "troca de tipo de auth leva os segredos do tipo anterior",
			create: map[string]any{"name": "r", "auth": map[string]any{"type": "awsv4",
				"params": map[string]string{"accessKey": "AKIA", "secretKey": "segredo"}}},
			put: `{"auth":{"type":"basic","username":"ana","password":"x"}}`,
			check: func(t *testing.T, r collection.Request) {
				if len(r.Auth.Params) != 0 || r.Auth.Type != collection.AuthBasic || r.Auth.Username != "ana" {
					t.Errorf("auth = %+v, quer basic sem params", r.Auth)
				}
			},
		},
		{
			// Fase de script ausente deve ser limpa.
			name: "fase de script ausente fica vazia",
			create: map[string]any{"name": "r", "scripts": map[string]string{
				"preRequest": "pm.variables.set('a', 1)", "test": "pm.test('t', () => {})"}},
			put: `{"scripts":{"test":"pm.test('t', () => {})"}}`,
			check: func(t *testing.T, r collection.Request) {
				if r.Scripts.PreRequest != "" || r.Scripts.Test == "" {
					t.Errorf("scripts = %+v, quer só o de teste", r.Scripts)
				}
			},
		},
		{
			// Variáveis GraphQL ausentes devem ser limpas.
			name: "variáveis de GraphQL ausentes somem",
			create: map[string]any{"name": "r", "body": map[string]any{"mode": "graphql",
				"graphql": map[string]string{"query": "{ a }", "variables": `{"id": 1}`}}},
			put: `{"body":{"mode":"graphql","graphql":{"query":"{ b }"}}}`,
			check: func(t *testing.T, r collection.Request) {
				if r.Body.GraphQL == nil || r.Body.GraphQL.Query != "{ b }" || r.Body.GraphQL.Variables != "" {
					t.Errorf("graphql = %+v, quer query nova sem variáveis", r.Body.GraphQL)
				}
			},
		},
		{
			name: "path variable apagada não deixa rastro na seguinte",
			create: map[string]any{"name": "r", "url": "/u/:a/:b", "pathVariables": []map[string]any{
				{"key": "a", "value": "1", "enabled": true, "description": "da a"},
				{"key": "b", "value": "2", "enabled": true},
			}},
			put: `{"url":"/u/:b","pathVariables":[{"key":"b","value":"2","enabled":true}]}`,
			check: func(t *testing.T, r collection.Request) {
				if len(r.PathVariables) != 1 || r.PathVariables[0].Description != "" {
					t.Errorf("pathVariables = %+v", r.PathVariables)
				}
			},
		},
		{
			name: "campo de multipart apagado não passa o tipo para o seguinte",
			create: map[string]any{"name": "r", "body": map[string]any{"mode": "multipart", "fields": []map[string]any{
				{"key": "a", "value": "1", "enabled": true, "contentType": "application/json"},
				{"key": "b", "value": "2", "enabled": true},
			}}},
			put: `{"body":{"mode":"multipart","fields":[{"key":"b","value":"2","enabled":true}]}}`,
			check: func(t *testing.T, r collection.Request) {
				if len(r.Body.Fields) != 1 || r.Body.Fields[0].ContentType != "" {
					t.Errorf("fields = %+v", r.Body.Fields)
				}
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			_, id := newTestRequest(h, c.create)
			var resp collection.Request
			if code, _ := h.putJSON("/api/requests/"+id, c.put, &resp); code != http.StatusOK {
				t.Fatalf("PUT = %d", code)
			}
			c.check(t, resp)
			// O banco conta o mesmo que a resposta.
			var read collection.Request
			h.do(http.MethodGet, "/api/requests/"+id, nil, &read)
			c.check(t, read)
		})
	}
}

// Um PUT só com o nome renomeia e não mexe em mais nada — antes, zerava as
// opções (o remendo para o "herdar" decodificava sobre opções vazias).
func TestPartialPutOnlyRenames(t *testing.T) {
	h := newHarness(t)
	_, id := newTestRequest(h, map[string]any{
		"name": "antigo", "method": "POST", "url": "https://exemplo.com",
		"headers": []map[string]any{{"key": "A", "value": "1", "enabled": true}},
		"auth":    map[string]any{"type": "bearer", "token": "t"},
		"scripts": map[string]string{"test": "pm.test('x', () => {})"},
		"options": map[string]any{"followRedirects": false, "timeoutSeconds": 5},
	})
	var resp collection.Request
	if code, _ := h.putJSON("/api/requests/"+id, `{"name":"novo"}`, &resp); code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	if resp.Name != "novo" || resp.Method != "POST" || resp.URL != "https://exemplo.com" ||
		len(resp.Headers) != 1 || resp.Auth.Token != "t" || resp.Scripts.Test == "" {
		t.Errorf("o PUT de renomear mexeu em outros campos: %+v", resp)
	}
	if resp.Options.FollowRedirects == nil || *resp.Options.FollowRedirects ||
		resp.Options.TimeoutSeconds == nil || *resp.Options.TimeoutSeconds != 5 {
		t.Errorf("o PUT de renomear zerou as opções: %+v", resp.Options)
	}
}

// Identidade e lugar na árvore não mudam por PUT, nem na resposta: antes a
// resposta ecoava o collectionId do corpo, que o banco nunca gravou.
func TestPutIgnoresIdentityAndTreePosition(t *testing.T) {
	h := newHarness(t)
	col, id := newTestRequest(h, map[string]any{"name": "r"})
	var resp collection.Request
	body := `{"id":"outro","collectionId":"outra","folderId":"x","position":99,"name":"r2"}`
	if code, _ := h.putJSON("/api/requests/"+id, body, &resp); code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	if resp.ID != id || resp.CollectionID != col || resp.FolderID != nil || resp.Position == 99 || resp.Name != "r2" {
		t.Errorf("resposta = id %q col %q pasta %v pos %d nome %q", resp.ID, resp.CollectionID, resp.FolderID, resp.Position, resp.Name)
	}
}

// O PUT com campo desconhecido, com um corpo que não é objeto ou com JSON pela
// metade é 400, e não muda a requisição.
func TestPutRejectsUnknownFieldAndNonObjectBody(t *testing.T) {
	h := newHarness(t)
	_, id := newTestRequest(h, map[string]any{"name": "r"})
	for _, body := range []string{`{"nome":"x"}`, `[1,2]`, `{"name":`} {
		if code, _ := h.putJSON("/api/requests/"+id, body, nil); code != http.StatusBadRequest {
			t.Errorf("PUT %s = %d, quer 400", body, code)
		}
	}
	var read collection.Request
	h.do(http.MethodGet, "/api/requests/"+id, nil, &read)
	if read.Name != "r" {
		t.Errorf("um PUT recusado mudou a requisição: %+v", read)
	}
}

// Exemplos além do teto são cortados pelo repositório; a API avisa no header.
func TestPutWarnsOnTruncatedExamples(t *testing.T) {
	h := newHarness(t)
	_, id := newTestRequest(h, map[string]any{"name": "r"})
	var examples []map[string]any
	for range collection.MaxExamples + 2 {
		examples = append(examples, map[string]any{"name": "e", "status": 200, "headers": []any{}})
	}
	examples[0]["body"] = strings.Repeat("x", collection.MaxExampleBodyBytes+1)
	b, _ := json.Marshal(map[string]any{"examples": examples})
	var resp collection.Request
	code, hdr := h.putJSON("/api/requests/"+id, string(b), &resp)
	if code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	if len(resp.Examples) != collection.MaxExamples || len(resp.Examples[0].Body) != collection.MaxExampleBodyBytes {
		t.Errorf("exemplos = %d, corpo = %d", len(resp.Examples), len(resp.Examples[0].Body))
	}
	var warnings []struct{ Code, Message string }
	if err := json.Unmarshal([]byte(hdr.Get(handler.WarningsHeader)), &warnings); err != nil || len(warnings) != 2 {
		t.Fatalf("avisos = %q (%v), quer dois", hdr.Get(handler.WarningsHeader), err)
	}
	// Sem exemplos no corpo, nada a avisar.
	code, hdr = h.putJSON("/api/requests/"+id, `{"name":"r"}`, nil)
	if code != http.StatusOK || hdr.Get(handler.WarningsHeader) != "" {
		t.Errorf("PUT sem exemplos = %d, header %q", code, hdr.Get(handler.WarningsHeader))
	}
}

// O PUT de uma pasta grava a auth, os scripts e os headers que vieram, por
// inteiro; a auth ausente fica como estava, e a de tipo vazio vira herdar.
func TestPutFolderAcceptsAndReplacesAuthAndScripts(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "p"})

	var f collection.Folder
	code, _ := h.putJSON("/api/folders/"+folder, `{"auth":{"type":"oauth1","params":{"consumerSecret":"cs"}},
		"scripts":{"preRequest":"1","test":"2"},"headers":[{"key":"A","value":"1","enabled":true,"secret":true},{"key":"B","value":"2","enabled":true}]}`, &f)
	if code != http.StatusOK || f.Auth.Type != "oauth1" || f.Scripts.PreRequest != "1" || len(f.Headers) != 2 {
		t.Fatalf("PUT = %d, pasta = %+v", code, f)
	}
	code, _ = h.putJSON("/api/folders/"+folder, `{"auth":{"type":"bearer","token":"t"},"scripts":{"test":"2"},
		"headers":[{"key":"B","value":"2","enabled":true}]}`, &f)
	if code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	var read collection.Folder
	h.do(http.MethodGet, "/api/folders/"+folder, nil, &read)
	if len(read.Auth.Params) != 0 || read.Auth.Token != "t" || read.Scripts.PreRequest != "" ||
		len(read.Headers) != 1 || read.Headers[0].Secret || read.Name != "p" {
		t.Errorf("pasta = %+v", read)
	}
	// Ausente, a auth fica; tipo vazio vira herdar, como no repositório.
	h.putJSON("/api/folders/"+folder, `{"name":"q"}`, &f)
	if f.Auth.Token != "t" || f.Name != "q" {
		t.Errorf("renomear mexeu na auth: %+v", f)
	}
	h.putJSON("/api/folders/"+folder, `{"auth":{}}`, &f)
	if f.Auth.Type != collection.AuthInherit {
		t.Errorf("auth vazia = %+v, quer inherit", f.Auth)
	}
}

// O PUT de um ambiente substitui a lista de variáveis por inteiro, e não o muda
// de coleção.
func TestPutEnvironmentReplacesVariables(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "dev", "variables": []map[string]any{
		{"key": "a", "value": "1", "enabled": true, "secret": true, "description": "da a"},
		{"key": "b", "value": "2", "enabled": true},
	}})
	var e environment.Environment
	if code, _ := h.putJSON("/api/environments/"+env, `{"variables":[{"key":"b","value":"2","enabled":true}]}`, &e); code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	if e.Name != "dev" || len(e.Variables) != 1 || e.Variables[0].Secret || e.Variables[0].Description != "" {
		t.Errorf("ambiente = %+v", e)
	}
	if code, _ := h.putJSON("/api/environments/"+env, `{"collectionId":"outra","name":"prod"}`, &e); code != http.StatusOK ||
		e.CollectionID != col || e.Name != "prod" || len(e.Variables) != 1 {
		t.Errorf("PUT = %d, ambiente = %+v", code, e)
	}
}

// O PUT de uma coleção: as variáveis e a auth que vieram substituem as
// gravadas, renomear não mexe no resto, e a origem só muda quando a interface a
// manda — ausente fica como está, inválida é 400, e o MCP nunca a zera.
func TestPutCollection(t *testing.T) {
	h, st := harnessComStore(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo",
		"variables": []map[string]any{{"key": "a", "value": "1", "enabled": true, "secret": true}, {"key": "b", "value": "2", "enabled": true}},
		"auth":      map[string]any{"type": "oauth2", "params": map[string]string{"clientSecret": "cs", "clientId": "id"}}})

	var c collection.Collection
	h.putJSON("/api/collections/"+col, `{"variables":[{"key":"b","value":"2","enabled":true}],"auth":{"type":"oauth2","params":{"clientId":"id"}}}`, &c)
	if len(c.Variables) != 1 || c.Variables[0].Secret || len(c.Auth.Params) != 1 {
		t.Errorf("coleção = %+v", c)
	}
	// Renomear não mexe em variáveis, auth nem opções.
	h.putJSON("/api/collections/"+col, `{"name":"Outra"}`, &c)
	if c.Name != "Outra" || len(c.Variables) != 1 || c.Auth.Param("clientId") != "id" || c.Options != collection.DefaultRunOptions() {
		t.Errorf("renomear mexeu no resto: %+v", c)
	}

	// Origem: ausente não mexe; vinda da interface, muda; vinda do MCP, nunca.
	marked, _ := st.GetCollection(t.Context(), col)
	marked.Origin = collection.OriginMCP
	if err := st.UpdateCollection(t.Context(), marked); err != nil {
		t.Fatal(err)
	}
	h.putJSON("/api/collections/"+col, `{"name":"Outra"}`, &c)
	if c.Origin != collection.OriginMCP {
		t.Errorf("PUT sem origin confiou na coleção: %q", c.Origin)
	}

	req, _ := http.NewRequest(http.MethodPut, h.srv.URL+"/api/collections/"+col, strings.NewReader(`{"origin":""}`))
	req.Header.Set(handler.ClientHeader, handler.ClientMCP)
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if read, _ := st.GetCollection(t.Context(), col); read.Origin != collection.OriginMCP {
		t.Errorf("o MCP conseguiu zerar a origem: %q", read.Origin)
	}

	if code, _ := h.putJSON("/api/collections/"+col, `{"origin":"outra"}`, nil); code != http.StatusBadRequest {
		t.Errorf("origin inválida = %d, quer 400", code)
	}
	var trusted collection.Collection
	h.putJSON("/api/collections/"+col, `{"origin":""}`, &trusted)
	if read, _ := st.GetCollection(t.Context(), col); read.Origin != "" || trusted.Origin != "" {
		t.Errorf("a interface não conseguiu confiar na coleção: %q", read.Origin)
	}
	// E não volta a ser não confiável por um PUT que não fala dela.
	h.putJSON("/api/collections/"+col, `{"description":"x"}`, &c)
	if read, _ := st.GetCollection(t.Context(), col); read.Origin != "" {
		t.Errorf("a coleção deixou de ser confiável sem ninguém pedir: %q", read.Origin)
	}
}

// Confiar numa coleção criada por um agente é da pessoa, pela interface: pelo
// MCP é 403; pela interface a origem é zerada; e a coleção que não existe é
// 404.
func TestTrustCollection(t *testing.T) {
	h, st := harnessComStore(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	marked, _ := st.GetCollection(t.Context(), col)
	marked.Origin = collection.OriginMCP
	if err := st.UpdateCollection(t.Context(), marked); err != nil {
		t.Fatal(err)
	}

	// O MCP não confia na coleção que escreveu.
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/api/collections/"+col+"/trust", nil)
	req.Header.Set(handler.ClientHeader, "MCP")
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("trust pelo MCP = %d, quer 403", resp.StatusCode)
	}

	var c collection.Collection
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/trust", nil, &c); code != http.StatusOK || c.Origin != "" {
		t.Errorf("trust = %d, origem %q", code, c.Origin)
	}
	if read, _ := st.GetCollection(t.Context(), col); !read.Trusted() {
		t.Errorf("a coleção continua não confiável")
	}
	if code := h.do(http.MethodPost, "/api/collections/nao-existe/trust", nil, nil); code != http.StatusNotFound {
		t.Errorf("trust de coleção inexistente = %d", code)
	}
}

// A resposta do PUT /workspace é o que o GET seguinte devolve.
func TestPutWorkspaceMatchesGet(t *testing.T) {
	h := newHarness(t)
	var put, get json.RawMessage
	h.do(http.MethodPut, "/api/workspace", map[string]any{
		"tabs": []map[string]any{{"id": "draft:1", "draft": map[string]any{"id": "draft:1", "name": "n",
			"body": map[string]any{"mode": "graphql"}}}},
		"activeTabId": "draft:1",
	}, &put)
	h.do(http.MethodGet, "/api/workspace", nil, &get)
	if !bytes.Equal(bytes.TrimSpace(put), bytes.TrimSpace(get)) {
		t.Errorf("PUT devolveu\n%s\nGET devolve\n%s", put, get)
	}
}

// Fluxo: apagar o primeiro passo não deixa as capturas e o nome dele no
// segundo — com a decodificação por índice, deixava.
func TestPutFlowReplacesSteps(t *testing.T) {
	h := newHarness(t)
	col, a := newTestRequest(h, map[string]any{"name": "a"})
	b := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "b"})
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "f", "steps": []map[string]any{
		{"requestId": a, "name": "login", "continueOnError": true, "captures": []map[string]any{{"var": "token", "from": "body", "path": "token"}}},
		{"requestId": b},
	}})
	body, _ := json.Marshal(map[string]any{"steps": []map[string]any{{"requestId": b}}})
	var f flow.Flow
	if code, _ := h.putJSON("/api/flows/"+flowID, string(body), &f); code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	if len(f.Steps) != 1 || f.Steps[0].Name != "" || f.Steps[0].ContinueOnError || len(f.Steps[0].Captures) != 0 || f.Name != "f" {
		t.Errorf("fluxo = %+v", f)
	}
}
