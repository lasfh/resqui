package server

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
)

// Este arquivo é o percurso de ponta a ponta da prova de idioma: a API de
// verdade (repositório num diretório temporário, engine, scripts e runner
// reais, httptest), exercitada pelos caminhos que põem texto do servidor na
// tela, e os textos que ela escreveu, recolhidos em ordem.
//
// A referência do português (testdata/idioma_ponta_ptbr.json) é o que este
// percurso recolheu na árvore de antes da tradução (o commit 194d4cc): é
// assim que o teste prova que, em pt-BR, nada do que a pessoa lê mudou. O
// idioma vai só pelo header do pedido, que aquela árvore ignorava, e o
// percurso não chama o pacote i18n.

// screenText é um texto que a API escreveu para a pessoa ler, com o cenário
// e o campo de onde saiu.
type screenText struct {
	Where   string `json:"onde"`
	Message string `json:"texto"`
}

// runE2EJourney sobe a API e o servidor de destino, percorre os cenários
// com o Accept-Language dado (vazio: sem o header) e devolve o que a API
// escreveu, já normalizado (portas e ids trocados por marcadores).
func runE2EJourney(t *testing.T, locale string) []screenText {
	t.Helper()
	p := newE2EJourney(t, locale)
	p.scenarios()
	return p.texts
}

// e2eJourney guarda a API, o destino e o que foi recolhido.
type e2eJourney struct {
	t      *testing.T
	locale string
	api    *httptest.Server
	target *httptest.Server
	texts  []screenText
}

// newE2EJourney sobe a API de verdade para o percurso no idioma dado — com o
// prazo dos scripts curto e a trava de autoconexão ligada na escuta do httptest
// — e o servidor de destino das requisições do percurso.
func newE2EJourney(t *testing.T, locale string) *e2eJourney {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "ponta.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := slog.New(slog.DiscardHandler)
	// O mesmo engine de New, com o prazo dos scripts curto: o cenário do
	// script que não termina não pode custar os 30 s do padrão.
	app := montar(Config{}, Deps{Repository: st}, log, tempos{scripts: 300 * time.Millisecond})
	api := httptest.NewServer(app.Handler())
	t.Cleanup(api.Close)
	// A trava de autoconexão, como o main a liga: é ela que recusa o envio
	// para a própria API.
	if err := app.ProtectListener(api.Listener.Addr()); err != nil {
		t.Fatal(err)
	}

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid_client"}`)
		default:
			_, _ = io.WriteString(w, `{"ok":true}`)
		}
	}))
	t.Cleanup(target.Close)
	return &e2eJourney{t: t, locale: locale, api: api, target: target}
}

// request faz a chamada à API com o idioma do percurso.
func (p *e2eJourney) request(method, path string, body []byte) (int, http.Header, []byte) {
	p.t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, p.api.URL+path, reader)
	if err != nil {
		p.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if p.locale != "" {
		req.Header.Set("Accept-Language", p.locale)
	}
	resp, err := p.api.Client().Do(req)
	if err != nil {
		p.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		p.t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp.StatusCode, resp.Header, raw
}

// json serializa o corpo de um pedido.
func (p *e2eJourney) json(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		p.t.Fatal(err)
	}
	return b
}

// create faz um POST que tem de criar algo e devolve o id.
func (p *e2eJourney) create(path string, body any) string {
	p.t.Helper()
	status, _, raw := p.request(http.MethodPost, path, p.json(body))
	var out struct {
		ID string `json:"id"`
	}
	if status != http.StatusCreated || json.Unmarshal(raw, &out) != nil || out.ID == "" {
		p.t.Fatalf("POST %s = %d %s", path, status, raw)
	}
	return out.ID
}

// collect guarda um texto, normalizado.
func (p *e2eJourney) collect(where, text string) {
	p.texts = append(p.texts, screenText{Where: where, Message: p.normalize(text)})
}

var (
	// storeIDPattern casa um id gerado pelo repositório: 32 dígitos hexadecimais.
	storeIDPattern = regexp.MustCompile(`\b[0-9a-f]{32}\b`)
	// localPortPattern casa o endereço de uma das pontas do teste, com a porta que
	// muda a cada execução.
	localPortPattern = regexp.MustCompile(`127\.0\.0\.1:[0-9]{2,5}`)
)

// normalize troca o que muda a cada execução — a porta das duas pontas e os
// ids gerados — por marcadores, para o texto poder ser comparado com a
// referência.
func (p *e2eJourney) normalize(s string) string {
	s = storeIDPattern.ReplaceAllString(s, "<id>")
	return localPortPattern.ReplaceAllString(s, "127.0.0.1:<porta>")
}

// textKeys são os campos JSON em que a API escreve para a pessoa ler.
var textKeys = map[string]bool{
	"error": true, "message": true, "preRequestError": true, "testError": true,
	"warnings": true, "name": true, "description": true, "reason": true, "raw": true,
	"title": true,
}

// collectJSON percorre um JSON e guarda os textos dos campos de
// textKeys, em ordem de chave (o mapa do Go não tem ordem).
func (p *e2eJourney) collectJSON(where string, status int, raw []byte) {
	p.collect(where+" status", fmt.Sprint(status))
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		p.collect(where+" corpo", string(raw))
		return
	}
	p.walk(where, "", v, false)
}

// walk percorre um valor JSON, em ordem de chave, e recolhe os textos dos
// campos de textKeys.
func (p *e2eJourney) walk(where, key string, v any, isText bool) {
	switch v := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			p.walk(where, k, v[k], textKeys[k])
		}
	case []any:
		for _, item := range v {
			p.walk(where, key, item, isText)
		}
	case string:
		if isText && v != "" {
			p.collect(where+" "+key, v)
		}
	}
}

// collectSSE lê um fluxo de eventos e recolhe o JSON de cada um.
func (p *e2eJourney) collectSSE(where string, status int, raw []byte) {
	p.collect(where+" status", fmt.Sprint(status))
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 1<<20), 8<<20)
	event := ""
	for scanner.Scan() {
		field, value, _ := strings.Cut(scanner.Text(), ": ")
		switch field {
		case "event":
			event = value
		case "data":
			var v any
			if json.Unmarshal([]byte(value), &v) == nil {
				p.walk(where+" "+event, "", v, false)
			}
		}
	}
}

// collectHTML guarda o texto de uma página, sem as marcas.
func (p *e2eJourney) collectHTML(where string, status int, raw []byte) {
	p.collect(where+" status", fmt.Sprint(status))
	noStyle := regexp.MustCompile(`(?s)<style.*?</style>`).ReplaceAllString(string(raw), " ")
	text := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(noStyle, " ")
	p.collect(where+" texto", strings.Join(strings.Fields(text), " "))
	if m := regexp.MustCompile(`<html lang="([^"]*)"`).FindStringSubmatch(string(raw)); m != nil {
		p.collect(where+" lang", m[1])
	}
}

// runRequest manda uma requisição avulsa para /api/run e recolhe a resposta.
func (p *e2eJourney) runRequest(where string, req map[string]any) {
	status, _, raw := p.request(http.MethodPost, "/api/run", p.json(map[string]any{"request": req}))
	p.collectJSON(where, status, raw)
}

// scenarios são os caminhos que põem texto do servidor na tela.
func (p *e2eJourney) scenarios() {
	target := p.target.URL
	closed := "http://127.0.0.1:1/"

	// Entrada que a API recusa.
	status, _, raw := p.request(http.MethodPost, "/api/collections", []byte(`{`))
	p.collectJSON("corpo inválido", status, raw)
	status, _, raw = p.request(http.MethodGet, "/api/requests/"+strings.Repeat("0", 32), nil)
	p.collectJSON("não encontrado", status, raw)
	oversized := `{"request":{"name":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}}`
	status, _, raw = p.request(http.MethodPost, "/api/run", []byte(oversized))
	p.collectJSON("corpo grande demais", status, raw)

	// Importação.
	status, _, raw = p.request(http.MethodPost, "/api/collections/import",
		[]byte(`{"name":"Env","values":[{"key":"k","value":"v"}],"_postman_variable_scope":"environment"}`))
	p.collectJSON("importar ambiente como coleção", status, raw)
	status, _, raw = p.request(http.MethodPost, "/api/collections/import", []byte("garbage"))
	p.collectJSON("importar arquivo ilegível", status, raw)
	status, _, raw = p.request(http.MethodPost, "/api/import/detect", []byte("garbage"))
	p.collectJSON("detectar arquivo ilegível", status, raw)
	status, _, raw = p.request(http.MethodPost, "/api/import/detect",
		[]byte(`{"id": "x", "name": "Old", "order": [], "requests": [{"id": "r", "url": "http://h.test", "method": "GET"}]}`))
	p.collectJSON("detectar coleção v1", status, raw)
	status, _, raw = p.request(http.MethodPost, "/api/import/detect", []byte("curl http://h.test"))
	p.collectJSON("detectar cURL", status, raw)
	p.importPostman()
	p.importOpenAPI()
	status, _, raw = p.request(http.MethodPost, "/api/import/curl",
		p.json(map[string]any{"command": "curl --frobnicate --compressed -H 'Content-Length: 3' -b cookies.txt " + target + "/a"}))
	p.collectJSON("importar cURL", status, raw)

	// Execução.
	p.runRequest("erro de rede", map[string]any{"name": "Net", "method": "GET", "url": closed})
	p.runRequest("script de pré-requisição com erro", map[string]any{"name": "Pre", "method": "GET", "url": target,
		"scripts": map[string]any{"preRequest": "throw new Error('boom')"}})
	p.runRequest("script de teste com erro", map[string]any{"name": "Test", "method": "GET", "url": target,
		"scripts": map[string]any{"test": "pm.test('equal', function () { pm.expect(1).to.equal(2) });\nnope();"}})
	p.runRequest("script que estoura o prazo", map[string]any{"name": "Loop", "method": "GET", "url": target,
		"scripts": map[string]any{"preRequest": "while (true) {}"}})
	p.runRequest("autoconexão recusada", map[string]any{"name": "Self", "method": "GET", "url": p.api.URL + "/api/health"})
	p.runRequest("auth mal configurada", map[string]any{"name": "Hawk", "method": "GET", "url": target,
		"auth": map[string]any{"type": "hawk", "params": map[string]string{}}})
	p.runRequest("variável de caminho", map[string]any{"name": "Path", "method": "GET", "url": target + "/items/:id",
		"pathVariables": []map[string]any{{"key": "id", "value": "7", "enabled": true}}})
	status, _, raw = p.request(http.MethodPost, "/api/scripts/check", p.json(map[string]any{"code": "var = ;"}))
	p.collectJSON("verificar script", status, raw)

	// Coleção, rodada e fluxo.
	col := p.create("/api/collections", map[string]any{"name": "Delta"})
	failing := p.create("/api/collections/"+col+"/requests", map[string]any{"name": "Fails", "method": "GET", "url": target,
		"scripts": map[string]any{"test": "pm.test('equal', function () { pm.expect(1).to.equal(2) });"}})
	echo := p.create("/api/collections/"+col+"/requests", map[string]any{"name": "Echo", "method": "GET", "url": target})
	status, _, raw = p.request(http.MethodPost, "/api/collections/"+col+"/run", p.json(map[string]any{"stopOnFailure": true}))
	p.collectSSE("rodada parada na falha", status, raw)
	netCol := p.create("/api/collections", map[string]any{"name": "Epsilon"})
	p.create("/api/collections/"+netCol+"/requests", map[string]any{"name": "Down", "method": "GET", "url": closed})
	p.create("/api/collections/"+netCol+"/requests", map[string]any{"name": "Up", "method": "GET", "url": target})
	status, _, raw = p.request(http.MethodPost, "/api/collections/"+netCol+"/run", p.json(map[string]any{"stopOnError": true}))
	p.collectSSE("rodada parada no erro", status, raw)
	status, _, raw = p.request(http.MethodPost, "/api/collections/"+col+"/run", p.json(map[string]any{"folderId": strings.Repeat("0", 32)}))
	p.collectJSON("rodada com pasta que não existe", status, raw)

	flowID := p.create("/api/collections/"+col+"/flows", map[string]any{"name": "", "steps": []map[string]any{
		{"requestId": echo, "captures": []map[string]any{{"var": "x", "from": "header", "path": "X-None"}}},
		{"requestId": failing},
	}})
	status, _, raw = p.request(http.MethodGet, "/api/flows/"+flowID, nil)
	p.collectJSON("fluxo sem nome", status, raw)
	status, _, raw = p.request(http.MethodPost, "/api/flows/"+flowID+"/run", p.json(map[string]any{}))
	p.collectJSON("fluxo com captura que falha", status, raw)

	status, _, raw = p.request(http.MethodPost, "/api/requests/"+echo+"/duplicate", nil)
	p.collectJSON("duplicar requisição", status, raw)
	status, _, raw = p.request(http.MethodPatch, "/api/globals/variables",
		p.json(map[string]any{"variables": []map[string]any{{"key": "k", "value": "v"}}}))
	p.collectJSON("definir globais", status, raw)

	// Exportação de um nome que não serve de nome de arquivo: o arquivo
	// baixado leva um nome padrão.
	dots := p.create("/api/collections", map[string]any{"name": "..."})
	status, header, _ := p.request(http.MethodGet, "/api/collections/"+dots+"/export?format=postman", nil)
	p.collect("exportar coleção sem nome de arquivo status", fmt.Sprint(status))
	p.collect("exportar coleção sem nome de arquivo arquivo", header.Get("Content-Disposition"))
	status, header, _ = p.request(http.MethodGet, "/api/collections/"+dots+"/export", nil)
	p.collect("exportar coleção do Resqui sem nome de arquivo status", fmt.Sprint(status))
	p.collect("exportar coleção do Resqui sem nome de arquivo arquivo", header.Get("Content-Disposition"))
	env := p.create("/api/collections/"+dots+"/environments", map[string]any{"name": "..."})
	status, header, _ = p.request(http.MethodGet, "/api/environments/"+env+"/export", nil)
	p.collect("exportar ambiente sem nome de arquivo status", fmt.Sprint(status))
	p.collect("exportar ambiente sem nome de arquivo arquivo", header.Get("Content-Disposition"))

	// Geração de código.
	draft := func(extra map[string]any) map[string]any {
		r := map[string]any{"name": "Code", "method": "GET", "url": target + "/c"}
		maps.Copy(r, extra)
		return r
	}
	generate := func(where, codeTarget string, d map[string]any) {
		status, _, raw := p.request(http.MethodPost, "/api/codegen", p.json(map[string]any{"target": codeTarget, "draft": d}))
		p.collectJSON(where, status, raw)
		var out struct {
			Code string `json:"code"`
		}
		if json.Unmarshal(raw, &out) == nil && out.Code != "" {
			p.collect(where+" code", out.Code)
		}
	}
	generate("código com alvo desconhecido", "cobol", draft(nil))
	generate("código com alvo que recusa", "java-okhttp", draft(map[string]any{"body": map[string]any{"mode": "raw", "raw": "x"}}))
	generate("código com certificado ignorado", "java-okhttp", draft(map[string]any{"options": map[string]any{"skipTlsVerify": true}}))
	generate("código com HTTP/2", "python-requests", draft(map[string]any{"options": map[string]any{"httpVersion": "http2"}}))
	generate("código com HTTP/2 no Axios", "nodejs-axios", draft(map[string]any{"options": map[string]any{"httpVersion": "http2"}}))
	generate("código com corpo de arquivo sem arquivo", "http", draft(map[string]any{"method": "POST", "body": map[string]any{"mode": "binary"}}))
	generate("código com corpo de arquivo no fetch", "javascript-fetch", draft(map[string]any{"method": "POST", "body": map[string]any{"mode": "binary"}}))

	// OAuth 2.0.
	noToken := map[string]any{"auth": map[string]any{"type": "oauth2", "params": map[string]string{
		"grant_type": "client_credentials", "accessTokenUrl": target + "/token", "clientId": "c", "clientSecret": "s",
	}}}
	status, _, raw = p.request(http.MethodPost, "/api/oauth2/token/status", p.json(noToken))
	p.collectJSON("OAuth 2.0 situação", status, raw)
	status, _, raw = p.request(http.MethodPost, "/api/oauth2/token", p.json(noToken))
	p.collectJSON("OAuth 2.0 recusado pelo provedor", status, raw)
	status, _, raw = p.request(http.MethodPost, "/api/oauth2/token",
		p.json(map[string]any{"auth": map[string]any{"type": "oauth2", "params": map[string]string{"grant_type": "client_credentials"}}}))
	p.collectJSON("OAuth 2.0 mal configurado", status, raw)
	status, _, raw = p.request(http.MethodGet, "/api/oauth2/pending/nada", nil)
	p.collectJSON("OAuth 2.0 autorização que não existe", status, raw)
	status, _, raw = p.request(http.MethodGet, "/oauth2/callback?state=nada&code=c", nil)
	p.collectHTML("OAuth 2.0 página de retorno", status, raw)

	// O histórico relê o que foi executado; a ordem entre execuções do mesmo
	// instante não é garantida, por isso os textos vão ordenados.
	before := len(p.texts)
	status, _, raw = p.request(http.MethodGet, "/api/history?limit=500", nil)
	p.collectJSON("histórico", status, raw)
	slices.SortFunc(p.texts[before:], func(a, b screenText) int {
		return cmp.Or(strings.Compare(a.Message, b.Message), strings.Compare(a.Where, b.Where))
	})
}

// importPostman importa uma coleção com avisos e com itens sem nome, e
// recolhe os avisos e os nomes que a árvore ganhou.
func (p *e2eJourney) importPostman() {
	col := `{
	  "info": {"name": "Alpha", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
	  "event": [{"listen": "prerequest", "script": {"exec": ["pm.require('npm:lodash')"]}}],
	  "item": [
	    {"request": {"method": "POST", "url": "http://h.test/a", "body": {"mode": "file", "file": {}}}},
	    {"item": [{"name": "Beta", "request": {"method": "GET", "url": "http://h.test/b"},
	               "event": [{"listen": "custom", "script": {"exec": ["1"]}}]}]},
	    {"name": "Gamma", "request": {"method": "GET", "url": "http://h.test/c"},
	     "response": [{"code": 200, "body": "x"}, {"name": "Named", "code": 201, "body": "y"}]},
	    "not an item"
	  ]
	}`
	status, _, raw := p.request(http.MethodPost, "/api/collections/import", []byte(col))
	p.collectJSON("importar coleção do Postman", status, raw)
	p.collectTree("importar coleção do Postman", raw)
}

// importOpenAPI importa um documento sem título, com dois servidores sem
// descrição e um corpo de exemplo, e recolhe o que a conversão inventou.
func (p *e2eJourney) importOpenAPI() {
	doc := `{
	  "openapi": "3.0.0", "info": {"version": "1"},
	  "servers": [
	    {"url": "https://{env}.h.test", "variables": {"env": {"default": "a", "enum": ["a", "b"]}}},
	    {"url": "https://c.h.test"}
	  ],
	  "paths": {"/u/{id}": {"post": {
	    "parameters": [{"name": "id", "in": "path", "required": true}],
	    "requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {
	      "mail": {"type": "string", "format": "email"},
	      "site": {"type": "string", "format": "uri"},
	      "extra": {"type": "object", "additionalProperties": {"type": "string"}}
	    }}}}}
	  }}}
	}`
	status, _, raw := p.request(http.MethodPost, "/api/collections/import", []byte(doc))
	p.collectJSON("importar OpenAPI", status, raw)
	p.collectTree("importar OpenAPI", raw)
}

// collectTree relê a coleção importada — ela, os ambientes, a árvore e cada
// requisição — para recolher os nomes, descrições e corpos que a conversão
// gravou.
func (p *e2eJourney) collectTree(where string, imported []byte) {
	var res struct {
		Collection struct {
			ID string `json:"id"`
		} `json:"collection"`
	}
	if json.Unmarshal(imported, &res) != nil || res.Collection.ID == "" {
		p.t.Fatalf("%s: a importação não devolveu a coleção: %s", where, imported)
	}
	col := "/api/collections/" + res.Collection.ID
	status, _, raw := p.request(http.MethodGet, col, nil)
	p.collectJSON(where+" coleção", status, raw)
	status, _, raw = p.request(http.MethodGet, col+"/environments", nil)
	p.collectJSON(where+" ambientes", status, raw)
	status, _, raw = p.request(http.MethodGet, col+"/tree", nil)
	p.collectJSON(where+" árvore", status, raw)
	var nodes []treeNode
	_ = json.Unmarshal(raw, &nodes)
	p.collectRequests(where, nodes)
}

// treeNode é o pouco da árvore que o percurso precisa para achar as
// requisições.
type treeNode struct {
	ID       string     `json:"id"`
	Type     string     `json:"type"`
	Children []treeNode `json:"children"`
}

// collectRequests relê cada requisição da árvore, em ordem.
func (p *e2eJourney) collectRequests(where string, nodes []treeNode) {
	for _, n := range nodes {
		if n.Type == "request" {
			status, _, raw := p.request(http.MethodGet, "/api/requests/"+n.ID, nil)
			p.collectJSON(where+" requisição", status, raw)
		}
		p.collectRequests(where, n.Children)
	}
}

// TestE2EJourneyWritesReference grava o que o percurso recolhe no
// arquivo de RESQUI_PONTA_REFERENCIA, com o Accept-Language de
// RESQUI_PONTA_IDIOMA (vazio: sem o header). Foi assim que a referência do
// português saiu da árvore de antes da tradução, e é como se relê, à mão, o
// que sai em cada idioma. Sem a variável, não faz nada.
func TestE2EJourneyWritesReference(t *testing.T) {
	dest := os.Getenv("RESQUI_PONTA_REFERENCIA")
	if dest == "" {
		t.Skip("RESQUI_PONTA_REFERENCIA vazia: nada a gravar")
	}
	b, err := json.MarshalIndent(runE2EJourney(t, os.Getenv("RESQUI_PONTA_IDIOMA")), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
