package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	htransfer "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/transfer"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
)

// transferFile manda o corpo como veio (um arquivo, não um JSON da API) e
// devolve a resposta inteira, headers inclusive, com o corpo já lido.
func transferFile(h *harness, method, path string, body []byte) (*http.Response, []byte) {
	h.t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, rdr)
	if err != nil {
		h.t.Fatalf("montar requisição: %v", err)
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	if h.token != "" {
		req.Header.Set(middleware.TokenHeader, h.token)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	read, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatalf("ler resposta de %s %s: %v", method, path, err)
	}
	return resp, read
}

// decodeJSON lê um JSON de resposta, falhando o teste se não for JSON.
func decodeJSON(t *testing.T, body []byte, out any) {
	t.Helper()
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatalf("resposta não é o JSON esperado: %v\n%s", err, body)
	}
}

// headerWarnings lê o handler.WarningsHeader, conferindo que ele é ASCII e
// JSON.
func headerWarnings(t *testing.T, resp *http.Response) []portable.Warning {
	t.Helper()
	raw, ok := resp.Header[handler.WarningsHeader]
	if !ok {
		t.Fatalf("a resposta não trouxe %s", handler.WarningsHeader)
	}
	for _, c := range raw[0] {
		if c >= utf8.RuneSelf {
			t.Fatalf("%s tem caractere fora do ASCII: %q", handler.WarningsHeader, raw[0])
		}
	}
	var warnings []portable.Warning
	if err := json.Unmarshal([]byte(raw[0]), &warnings); err != nil {
		t.Fatalf("%s não é JSON: %v", handler.WarningsHeader, err)
	}
	return warnings
}

// postmanEnvironment é um arquivo de ambiente como o Postman o exporta: uma
// variável comum, uma secreta e uma desligada.
const postmanEnvironment = `{
	"id": "5a5f1c3e-0000-4000-8000-000000000001",
	"name": "Produção",
	"values": [
		{"key": "host", "value": "https://api.exemplo.com", "type": "default", "enabled": true},
		{"key": "token", "value": "s3gr3d0", "type": "secret", "enabled": true},
		{"key": "velha", "value": "x", "type": "default", "enabled": false}
	],
	"_postman_variable_scope": "environment",
	"_postman_exported_at": "2024-01-01T00:00:00.000Z",
	"_postman_exported_using": "Postman/10.0"
}`

// postmanGlobals é um arquivo de globais como o Postman o exporta: uma
// variável comum e uma secreta.
const postmanGlobals = `{
	"id": "5a5f1c3e-0000-4000-8000-000000000002",
	"name": "Globals",
	"values": [
		{"key": "host", "value": "https://novo.exemplo.com", "type": "default", "enabled": true},
		{"key": "chave", "value": "abc", "type": "secret", "enabled": true}
	],
	"_postman_variable_scope": "globals"
}`

// TestDetectIdentifiesFileKind cobre cada tipo que a interface trata, e a
// frase que acompanha só o que não tem por onde entrar.
func TestDetectIdentifiesFileKind(t *testing.T) {
	postmanCol, err := os.ReadFile("../../../outbound/format/postman/testdata/exemplo.postman_collection.json")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	cases := []struct {
		name, body string
		kind       portable.Kind
		declName   string
		hasMessage bool
	}{
		{"coleção do Postman", string(postmanCol), portable.KindPostmanCollection, "Loja API", false},
		{"ambiente do Postman", postmanEnvironment, portable.KindPostmanEnvironment, "Produção", false},
		{"globais do Postman", postmanGlobals, portable.KindPostmanGlobals, "Globals", false},
		{"coleção do Resqui", `{"format":"resqui/collection@2","name":"R","items":[]}`, portable.KindResqui, "R", false},
		{"openapi", `{"openapi":"3.0.0","info":{"title":"Pets"},"paths":{}}`, portable.KindOpenAPI, "Pets", false},
		{"cURL", "curl https://api.exemplo.com/x", portable.KindCurl, "", false},
		{"cURL com prompt e caminho", "$ /usr/bin/curl -s https://api.exemplo.com/x", portable.KindCurl, "", false},
		{"coleção v1 do Postman", `{"id":"1","name":"Velha","order":[],"requests":[]}`, portable.KindPostmanCollectionV1, "Velha", true},
		{"JSON qualquer", `{"foo":"bar"}`, portable.KindUnknown, "", true},
		{"texto qualquer", "isto não é arquivo: [", portable.KindUnknown, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp, body := transferFile(h, http.MethodPost, "/api/import/detect", []byte(c.body))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d: %s", resp.StatusCode, body)
			}
			var d dto.Detection
			decodeJSON(t, body, &d)
			if d.Kind != c.kind || d.Name != c.declName {
				t.Errorf("detecção = %+v, quer kind %q e nome %q", d, c.kind, c.declName)
			}
			if (d.Message != "") != c.hasMessage {
				t.Errorf("frase = %q; esperava frase: %v", d.Message, c.hasMessage)
			}
		})
	}

	t.Run("corpo vazio", func(t *testing.T) {
		if resp, _ := transferFile(h, http.MethodPost, "/api/import/detect", []byte("  \n")); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("status = %d, quer 400", resp.StatusCode)
		}
	})
	t.Run("v1 traz a frase da importação", func(t *testing.T) {
		_, body := transferFile(h, http.MethodPost, "/api/import/detect", []byte(`{"id":"1","name":"Velha","order":[],"requests":[]}`))
		var d dto.Detection
		decodeJSON(t, body, &d)
		if !strings.Contains(d.Message, "v2.1") {
			t.Errorf("a frase deveria dizer como exportar de novo: %q", d.Message)
		}
	})
}

// TestImportCurlReturnsDraft: o comando vira requisição sem gravar nada,
// e o @arquivo vira aviso em vez de leitura do disco.
func TestImportCurlReturnsDraft(t *testing.T) {
	h := newHarness(t)
	var out dto.CurlImport
	code := h.do(http.MethodPost, "/api/import/curl", map[string]any{
		"command": `curl -X PUT 'https://api.exemplo.com/itens/1' -H 'X-Um: 1' -d @/etc/passwd`,
	}, &out)
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if out.Request.Method != http.MethodPut || out.Request.URL != "https://api.exemplo.com/itens/1" {
		t.Errorf("rascunho = %s %s", out.Request.Method, out.Request.URL)
	}
	if out.Request.ID != "" || out.Request.CollectionID != "" {
		t.Errorf("o rascunho não tem id nem coleção: %+v", out.Request)
	}
	if len(out.Warnings) == 0 {
		t.Error("o @arquivo deveria virar aviso")
	}

	// Sem avisos, a lista vem vazia e não nula.
	var clean map[string]any
	h.do(http.MethodPost, "/api/import/curl", map[string]any{"command": "curl https://api.exemplo.com"}, &clean)
	if warnings, ok := clean["warnings"].([]any); !ok || len(warnings) != 0 {
		t.Errorf("warnings = %#v, quer []", clean["warnings"])
	}

	cases := []struct {
		name   string
		body   any
		status int
	}{
		{"não é cURL", map[string]any{"command": "ls -la"}, http.StatusBadRequest},
		{"comando vazio", map[string]any{"command": "  "}, http.StatusBadRequest},
		{"sem URL", map[string]any{"command": "curl -X GET"}, http.StatusBadRequest},
		{"campo desconhecido", map[string]any{"command": "curl https://x", "outro": 1}, http.StatusBadRequest},
		{"grande demais", map[string]any{"command": "curl https://x -d '" + strings.Repeat("a", 2<<20) + "'"}, http.StatusRequestEntityTooLarge},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if code := h.do(http.MethodPost, "/api/import/curl", c.body, nil); code != c.status {
				t.Errorf("status = %d, quer %d", code, c.status)
			}
		})
	}
}

// TestImportPostmanEnvironment cria um ambiente novo na coleção, com as
// marcas de ligado e de segredo que o arquivo trazia.
func TestImportPostmanEnvironment(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})

	resp, body := transferFile(h, http.MethodPost, "/api/collections/"+col+"/environments/import", []byte(postmanEnvironment))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d: %s", resp.StatusCode, body)
	}
	var out dto.EnvironmentImport
	decodeJSON(t, body, &out)
	env := out.Environment
	if env == nil || env.ID == "" || env.CollectionID != col || env.Name != "Produção" {
		t.Fatalf("ambiente = %+v", env)
	}
	if len(env.Variables) != 3 || !env.Variables[1].Secret || env.Variables[2].Enabled {
		t.Errorf("variáveis = %+v", env.Variables)
	}
	if out.Warnings == nil || out.WarningDetails == nil {
		t.Error("as listas de avisos vêm vazias, nunca nulas")
	}

	var list []*environment.Environment
	h.do(http.MethodGet, "/api/collections/"+col+"/environments", nil, &list)
	if len(list) != 1 || list[0].ID != env.ID {
		t.Errorf("ambientes da coleção = %+v", list)
	}

	cases := []struct {
		name, col, body string
		status          int
	}{
		{"coleção que não existe", "nada", postmanEnvironment, http.StatusNotFound},
		{"arquivo de globais", col, postmanGlobals, http.StatusBadRequest},
		{"JSON quebrado", col, `{"values": [`, http.StatusBadRequest},
		{"sem values", col, `{"name":"x"}`, http.StatusBadRequest},
		{"vazio", col, "", http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if resp, body := transferFile(h, http.MethodPost, "/api/collections/"+c.col+"/environments/import", []byte(c.body)); resp.StatusCode != c.status {
				t.Errorf("status = %d, quer %d: %s", resp.StatusCode, c.status, body)
			}
		})
	}
}

// TestImportGlobalsMergesAndReports: a segunda importação sobrescreve o que
// mudou, cria o que não havia e não apaga o que o arquivo não menciona.
func TestImportGlobalsMergesAndReports(t *testing.T) {
	h := newHarness(t)
	first := `{"name":"Globals","_postman_variable_scope":"globals","values":[
		{"key":"host","value":"https://velho.exemplo.com","enabled":true},
		{"key":"fica","value":"1","enabled":true}]}`
	if resp, body := transferFile(h, http.MethodPost, "/api/globals/import", []byte(first)); resp.StatusCode != http.StatusOK {
		t.Fatalf("primeira importação = %d: %s", resp.StatusCode, body)
	}

	resp, body := transferFile(h, http.MethodPost, "/api/globals/import", []byte(postmanGlobals))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %s", resp.StatusCode, body)
	}
	var out dto.GlobalsImport
	decodeJSON(t, body, &out)
	if strings.Join(out.Report.Overwritten, ",") != "host" || strings.Join(out.Report.Created, ",") != "chave" {
		t.Errorf("relato = %+v", out.Report.MergeReport)
	}
	keys := []string{}
	for _, v := range out.Globals.Variables {
		keys = append(keys, v.Key)
	}
	if strings.Join(keys, ",") != "host,fica,chave" {
		t.Errorf("globais = %v, quer host,fica,chave", keys)
	}
	// A marca de segredo entra na mesma escrita do valor, sem aviso de perda.
	if v := out.Globals.Variables[2]; !v.Secret {
		t.Errorf("a variável secret deveria entrar marcada: %+v", v)
	}
	if out.Globals.Variables[0].Secret {
		t.Error("a variável default não deveria entrar marcada")
	}
	for _, a := range out.Report.WarningDetails {
		if a.Code == "variable.secret-not-kept" {
			t.Errorf("o aviso de marca perdida não existe mais: %+v", a)
		}
	}

	// Um arquivo que traz como default uma global marcada aqui não tira a
	// marca: importar não pode fazer um segredo aparecer na tela.
	reimport := `{"name":"Globals","_postman_variable_scope":"globals","values":[
		{"key":"chave","value":"outro","type":"default","enabled":true}]}`
	resp, body = transferFile(h, http.MethodPost, "/api/globals/import", []byte(reimport))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reimportação = %d: %s", resp.StatusCode, body)
	}
	// Variável nova: decodeJSON sobre a anterior reaproveitaria a linha, e
	// uma marca perdida (que nem vem no JSON) passaria despercebida.
	var after dto.GlobalsImport
	decodeJSON(t, body, &after)
	if v := after.Globals.Variables[2]; v.Key != "chave" || !v.Secret || v.Value != "outro" {
		t.Errorf("a marca deveria ficar e o valor mudar: %+v", v)
	}

	for _, c := range []struct{ name, body string }{
		{"arquivo de ambiente", postmanEnvironment},
		{"lixo", "{"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if resp, _ := transferFile(h, http.MethodPost, "/api/globals/import", []byte(c.body)); resp.StatusCode != http.StatusBadRequest {
				t.Errorf("status = %d, quer 400", resp.StatusCode)
			}
		})
	}
}

// TestExportEnvironmentAndGlobals: os arquivos saem no formato do Postman, com o
// nome que o Postman dá, e voltam a ser reconhecidos pela detecção.
func TestExportEnvironmentAndGlobals(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{
		"name":      "Homologação/../x",
		"variables": []map[string]any{{"key": "host", "value": "https://h", "enabled": true, "secret": true}},
	})
	transferFile(h, http.MethodPost, "/api/globals/import", []byte(postmanGlobals))

	cases := []struct {
		name, route, file string
		kind              portable.Kind
	}{
		{"ambiente", "/api/environments/" + env + "/export", "Homologação_.._x.postman_environment.json", portable.KindPostmanEnvironment},
		{"globais", "/api/globals/export", "globais.postman_globals.json", portable.KindPostmanGlobals},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp, body := transferFile(h, http.MethodGet, c.route, nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d: %s", resp.StatusCode, body)
			}
			if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, "filename*=UTF-8''"+encodedNameURL(c.file)) {
				t.Errorf("Content-Disposition = %q, quer o nome %q", cd, c.file)
			}
			_, det := transferFile(h, http.MethodPost, "/api/import/detect", body)
			var d dto.Detection
			decodeJSON(t, det, &d)
			if d.Kind != c.kind {
				t.Errorf("o arquivo exportado é detectado como %q, quer %q", d.Kind, c.kind)
			}
		})
	}

	if resp, _ := transferFile(h, http.MethodGet, "/api/environments/nada/export", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("ambiente inexistente = %d, quer 404", resp.StatusCode)
	}
}

// encodedNameURL escreve o nome como o filename* o codifica, para comparar.
func encodedNameURL(name string) string {
	cd := htransfer.AttachmentDisposition(name)
	return cd[strings.Index(cd, "''")+2:]
}

// TestExportCollectionToPostman: o arquivo sai na Collection v2.1, os avisos
// de perda vêm no header, e a reimportação reconhece o formato.
func TestExportCollectionToPostman(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":    "Loja",
		"headers": []map[string]any{{"key": "X-Colecao", "value": "c", "enabled": true}},
	})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "listar", "method": "GET", "url": "https://api.exemplo.com/itens",
	})
	h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "local"})

	resp, body := transferFile(h, http.MethodGet, "/api/collections/"+col+"/export?format=postman", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %s", resp.StatusCode, body)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, `filename="Loja.postman_collection.json"`) {
		t.Errorf("Content-Disposition = %q", cd)
	}
	warnings := headerWarnings(t, resp)
	if len(warnings) == 0 {
		t.Error("headers herdados e ambientes deveriam gerar avisos de perda")
	}
	var doc map[string]any
	decodeJSON(t, body, &doc)
	if info, _ := doc["info"].(map[string]any); info["schema"] == nil {
		t.Errorf("sem info.schema: %s", body)
	}

	var res dto.ImportResult
	if resp, body := transferFile(h, http.MethodPost, "/api/collections/import", body); resp.StatusCode != http.StatusCreated {
		t.Fatalf("reimportar = %d: %s", resp.StatusCode, body)
	} else {
		decodeJSON(t, body, &res)
	}
	if res.Source != "postman" || res.Requests != 1 {
		t.Errorf("reimportação = %+v", res)
	}

	// O formato do Resqui continua o padrão, e não leva o header de avisos.
	resp, _ = transferFile(h, http.MethodGet, "/api/collections/"+col+"/export", nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get(handler.WarningsHeader) != "" {
		t.Errorf("exportação padrão = %d, avisos %q", resp.StatusCode, resp.Header.Get(handler.WarningsHeader))
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, "Loja.resqui.json") {
		t.Errorf("Content-Disposition = %q", cd)
	}

	for _, c := range []struct {
		name, route string
		status      int
	}{
		{"formato desconhecido", "/api/collections/" + col + "/export?format=insomnia", http.StatusBadRequest},
		{"coleção que não existe", "/api/collections/nada/export?format=postman", http.StatusNotFound},
	} {
		t.Run(c.name, func(t *testing.T) {
			if resp, _ := transferFile(h, http.MethodGet, c.route, nil); resp.StatusCode != c.status {
				t.Errorf("status = %d, quer %d", resp.StatusCode, c.status)
			}
		})
	}
}

// TestImportMarksMCPOrigin: só origem=mcp marca a coleção; qualquer outro
// valor é ignorado e ela nasce confiável.
func TestImportMarksMCPOrigin(t *testing.T) {
	h := newHarness(t)
	doc := []byte(`{"format":"resqui/collection@2","name":"Do agente","items":[]}`)
	cases := []struct {
		query, origin string
	}{
		{"?origem=mcp", collection.OriginMCP},
		{"?origem=MCP", ""},
		{"?origem=qualquer", ""},
		{"", ""},
	}
	for _, c := range cases {
		t.Run("query "+c.query, func(t *testing.T) {
			resp, body := transferFile(h, http.MethodPost, "/api/collections/import"+c.query, doc)
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("status = %d: %s", resp.StatusCode, body)
			}
			var res dto.ImportResult
			decodeJSON(t, body, &res)
			var saved collection.Collection
			h.do(http.MethodGet, "/api/collections/"+res.Collection.ID, nil, &saved)
			if saved.Origin != c.origin || res.Collection.Origin != c.origin {
				t.Errorf("origem gravada = %q (resposta %q), quer %q", saved.Origin, res.Collection.Origin, c.origin)
			}
		})
	}
}

// TestImportUsesFilename: um OpenAPI sem título recebe o nome do
// arquivo, e do caminho informado só o nome base conta.
func TestImportUsesFilename(t *testing.T) {
	h := newHarness(t)
	doc := []byte(`{"openapi":"3.0.0","info":{"version":"1"},"paths":{"/pets":{"get":{"responses":{"200":{"description":"ok"}}}}}}`)
	resp, body := transferFile(h, http.MethodPost, "/api/collections/import?arquivo="+
		"C%3A%5Cpastas%5Csecretas%2Fpets.openapi.json", doc)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d: %s", resp.StatusCode, body)
	}
	var res dto.ImportResult
	decodeJSON(t, body, &res)
	if res.Collection.Name != "pets.openapi" {
		t.Errorf("nome = %q, quer pets.openapi", res.Collection.Name)
	}
}

// TestImportWarnsMissingFlowStep: a gravação numa transação religa os
// passos pelo caminho, e o passo que aponta para o nada vira aviso com código.
func TestImportWarnsMissingFlowStep(t *testing.T) {
	h := newHarness(t)
	var res dto.ImportResult
	code := h.do(http.MethodPost, "/api/collections/import", map[string]any{
		"format": portable.Format, "name": "Fluxos",
		"items": []map[string]any{
			{"type": "folder", "name": "Auth", "children": []map[string]any{
				{"type": "request", "name": "Login", "method": "POST", "url": "http://x/login"},
			}},
		},
		"flows": []map[string]any{{"name": "Entrar", "steps": []map[string]any{
			{"request": "Auth/Login"}, {"request": "Auth/Sumiu"},
		}}},
	}, &res)
	if code != http.StatusCreated {
		t.Fatalf("status = %d", code)
	}
	if len(res.WarningDetails) != 1 || res.WarningDetails[0].Code != portable.CodeFlowStepMissing ||
		res.WarningDetails[0].Path != "Auth/Sumiu" || len(res.Warnings) != 1 {
		t.Errorf("avisos = %+v", res.WarningDetails)
	}
	var flows []*flow.Flow
	h.do(http.MethodGet, "/api/collections/"+res.Collection.ID+"/flows", nil, &flows)
	if len(flows) != 1 || len(flows[0].Steps) != 1 || flows[0].Steps[0].RequestID == "" {
		t.Errorf("fluxo = %+v", flows)
	}
}
