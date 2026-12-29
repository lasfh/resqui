package server

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
)

func TestImportOpenAPIViaRoute(t *testing.T) {
	raw, err := os.ReadFile("../../../outbound/format/openapi/testdata/exemplo.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)

	var out dto.ImportResult
	if code := h.doRaw(http.MethodPost, "/api/collections/import", raw, &out); code != http.StatusCreated {
		t.Fatalf("import = %d", code)
	}
	if out.Source != "openapi" {
		t.Errorf("source = %q", out.Source)
	}
	if out.Folders != 2 || out.Requests != 4 {
		t.Errorf("pastas=%d requisições=%d", out.Folders, out.Requests)
	}

	var envs []*environment.Environment
	h.do(http.MethodGet, "/api/collections/"+out.Collection.ID+"/environments", nil, &envs)
	if len(envs) != 2 {
		t.Errorf("os ambientes dos servidores deveriam ter sido criados: %+v", envs)
	}

	var tree []*collection.TreeNode
	h.do(http.MethodGet, "/api/collections/"+out.Collection.ID+"/tree", nil, &tree)
	if len(tree) != 2 || tree[0].Name != "Pedidos" {
		t.Errorf("árvore = %+v", tree)
	}
}

func TestImportOpenAPIInYAML(t *testing.T) {
	doc := `
openapi: "3.0.0"
info:
  title: API em YAML
paths:
  /ping:
    get:
      summary: Ping
      responses:
        "200":
          description: OK
`
	h := newHarness(t)
	var out dto.ImportResult
	if code := h.doRaw(http.MethodPost, "/api/collections/import", []byte(doc), &out); code != http.StatusCreated {
		t.Fatalf("import = %d", code)
	}
	if out.Source != "openapi" || out.Collection.Name != "API em YAML" || out.Requests != 1 {
		t.Errorf("resultado = %+v", out)
	}
}

// Com YAML aceito na detecção, arquivos ilegíveis continuam sendo recusados.
func TestImportFileNeitherJSONNorYAML(t *testing.T) {
	h := newHarness(t)
	if code := h.doRaw(http.MethodPost, "/api/collections/import",
		[]byte("isto: [não é\nnem yaml nem json"), nil); code != http.StatusBadRequest {
		t.Errorf("import = %d, quer 400", code)
	}
}

// Arquivos reconhecidos que não são coleção devem responder 400 sem criar
// coleção vazia no banco.
func TestImportRejectsNonCollection(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"ambiente do postman",
			`{"id":"e1","name":"Produção","values":[{"key":"host","value":"x","enabled":true}],"_postman_variable_scope":"environment"}`,
			"ambiente do Postman"},
		{"globais do postman",
			`{"id":"g1","name":"Globals","values":[],"_postman_variable_scope":"globals"}`,
			"globais do Postman"},
		{"postman v1", `{"id":"x","name":"Velha","order":["1"],"requests":[{"id":"1"}]}`, "v1"},
		{"comando curl", "curl -X POST https://api.exemplo.com/pedidos -d '{}'", "cURL"},
		{"versão mais nova do formato", `{"format":"resqui/collection@99","name":"X","items":[]}`, "versão mais nova"},
		{"tipo de item desconhecido",
			`{"format":"resqui/collection@2","name":"Quebrada","items":[{"type":"coisa","name":"x"}]}`,
			"tipo de item desconhecido"},
	}
	h := newHarness(t)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var errResp struct {
				Error string `json:"error"`
			}
			if code := h.doRaw(http.MethodPost, "/api/collections/import", []byte(c.body), &errResp); code != http.StatusBadRequest {
				t.Fatalf("status = %d, quer 400", code)
			}
			if !strings.Contains(errResp.Error, c.want) {
				t.Errorf("erro = %q, quer conter %q", errResp.Error, c.want)
			}
		})
	}
	var cols []*collection.Collection
	h.do(http.MethodGet, "/api/collections", nil, &cols)
	if len(cols) != 0 {
		t.Errorf("nenhuma coleção deveria ter sido criada, há %d", len(cols))
	}
}

func TestImportReturnsWarningsWithCode(t *testing.T) {
	raw, err := os.ReadFile("../../../outbound/format/postman/testdata/exemplo.postman_collection.json")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	var res dto.ImportResult
	if code := h.doRaw(http.MethodPost, "/api/collections/import", raw, &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	if len(res.Warnings) == 0 || len(res.Warnings) != len(res.WarningDetails) {
		t.Fatalf("avisos = %v, detalhes = %+v", res.Warnings, res.WarningDetails)
	}
	for i, d := range res.WarningDetails {
		if d.Code == "" || d.Message != res.Warnings[i] {
			t.Errorf("detalhe %d = %+v, frase = %q", i, d, res.Warnings[i])
		}
	}

	// Sem aviso nenhum, as duas listas vêm vazias, e não nulas.
	var clean map[string]any
	h.doRaw(http.MethodPost, "/api/collections/import",
		[]byte(`{"format":"resqui/collection@2","name":"Limpa","items":[]}`), &clean)
	for _, field := range []string{"warnings", "warningDetails"} {
		if list, ok := clean[field].([]any); !ok || len(list) != 0 {
			t.Errorf("%s = %#v, quer []", field, clean[field])
		}
	}
}

// Duas requisições com mesmo nome e pasta compartilham caminho; o passo de
// fluxo deve sempre apontar para a primeira do arquivo.
func TestImportFlowWithDuplicateNamesIsDeterministic(t *testing.T) {
	h := newHarness(t)
	body := []byte(`{"format":"resqui/collection@2","name":"Gêmeas","items":[
	  {"type":"request","name":"Criar","method":"POST","url":"http://x/primeira"},
	  {"type":"request","name":"Criar","method":"POST","url":"http://x/segunda"}],
	  "flows":[{"name":"F","steps":[{"request":"Criar"}]}]}`)
	for i := range 15 {
		var res dto.ImportResult
		if code := h.doRaw(http.MethodPost, "/api/collections/import", body, &res); code != http.StatusCreated {
			t.Fatalf("importar = %d", code)
		}
		var flows []*flow.Flow
		h.do(http.MethodGet, "/api/collections/"+res.Collection.ID+"/flows", nil, &flows)
		if len(flows) != 1 || len(flows[0].Steps) != 1 {
			t.Fatalf("fluxos = %+v", flows)
		}
		var req collection.Request
		h.do(http.MethodGet, "/api/requests/"+flows[0].Steps[0].RequestID, nil, &req)
		if req.URL != "http://x/primeira" {
			t.Fatalf("importação %d: o passo caiu em %q", i, req.URL)
		}
	}
}

// Confere ida e volta de variáveis de caminho, descrição e exemplos de resposta.
func TestImportOpenAPICarriesNewFields(t *testing.T) {
	h := newHarness(t)
	raw := []byte(`{"openapi":"3.0.3","info":{"title":"Loja"},"servers":[{"url":"https://api.loja.test"}],
	  "paths":{"/pedidos/{id}":{"get":{"summary":"Buscar pedido","description":"Busca um pedido pelo id.",
	    "parameters":[{"name":"id","in":"path","required":true,"description":"id do pedido","example":"42"}],
	    "responses":{"200":{"description":"ok","content":{"application/json":{"example":{"id":"42"}}}}}}}}}`)
	var res dto.ImportResult
	if code := h.doRaw(http.MethodPost, "/api/collections/import", raw, &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	var doc portable.Collection
	h.do(http.MethodGet, "/api/collections/"+res.Collection.ID+"/export", nil, &doc)
	if len(doc.Items) != 1 {
		t.Fatalf("itens = %+v", doc.Items)
	}
	r := doc.Items[0]
	if r.URL != "{{baseUrl}}/pedidos/:id" || len(r.PathVariables) != 1 || r.PathVariables[0].Value != "42" ||
		r.PathVariables[0].Description != "id do pedido" {
		t.Errorf("url = %q, variáveis de caminho = %+v", r.URL, r.PathVariables)
	}
	if r.Description != "Busca um pedido pelo id." {
		t.Errorf("descrição = %q", r.Description)
	}
	if len(r.Examples) != 1 || r.Examples[0].Status != 200 || !strings.Contains(r.Examples[0].Body, `"id": "42"`) || r.Examples[0].ID != "" {
		t.Errorf("exemplos = %+v", r.Examples)
	}
}
