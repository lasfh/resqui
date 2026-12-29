package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Testes de importação/exportação com entradas de borda: preservação literal de
// IDs/parâmetros/variáveis, primeiro valor em query repetida, ordem das listas
// (incluindo itens desabilitados) e comportamento com cliente MCP.

func TestTransferLooksUpPathIDVerbatim(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "dev"})

	// variants devolve o id escrito de três jeitos que não são ele.
	variants := func(id string) map[string]string {
		t.Helper()
		upper := strings.ToUpper(id)
		if upper == id {
			t.Fatalf("o id %s não tem letra: o caso das maiúsculas não conferiria nada", id)
		}
		return map[string]string{"em maiúsculas": upper, "com espaço depois": id + "%20", "com espaço antes": "%20" + id}
	}
	notFound := func(title, method, path string, body []byte, want string) {
		t.Helper()
		resp, raw := transferFile(h, method, path, body)
		if errMsg := transferError(t, raw); resp.StatusCode != http.StatusNotFound || errMsg != want {
			t.Errorf("%s = %d %q, quer 404 %q", title, resp.StatusCode, errMsg, want)
		}
	}
	for name, id := range variants(col) {
		notFound("importar um ambiente com o id da coleção "+name, http.MethodPost, "/api/collections/"+id+"/environments/import",
			[]byte(postmanEnvironment), "buscar coleção: não encontrado")
		notFound("exportar a coleção com o id "+name, http.MethodGet, "/api/collections/"+id+"/export", nil, "buscar coleção: não encontrado")
		notFound("exportar para o Postman a coleção com o id "+name, http.MethodGet, "/api/collections/"+id+"/export?format=postman", nil,
			"buscar coleção: não encontrado")
	}
	for name, id := range variants(env) {
		notFound("exportar o ambiente com o id "+name, http.MethodGet, "/api/environments/"+id+"/export", nil, "buscar ambiente: não encontrado")
	}

	var envs []environment.Environment
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/environments", nil, &envs); code != http.StatusOK || len(envs) != 1 {
		t.Errorf("depois das importações recusadas a coleção tem %d ambiente(s) (status %d), quer só o que já tinha", len(envs), code)
	}
	for _, path := range []string{"/api/collections/" + col + "/export", "/api/collections/" + col + "/export?format=postman", "/api/environments/" + env + "/export"} {
		if resp, raw := transferFile(h, http.MethodGet, path, nil); resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s, com o id como ele é = %d %s", path, resp.StatusCode, raw)
		}
	}
}

// O formato da exportação e a origem da importação são lidos da consulta
// como vieram: com espaço em volta, o formato não é nenhum dos dois que
// existem (400), e a origem não é a do servidor MCP — a coleção nasce
// confiável, como com qualquer outro valor. E o que vem repetido na consulta
// vale pelo primeiro: o formato, a origem e o nome do arquivo.
func TestTransferReadsQueryVerbatim(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	const formatErr = `formato de exportação desconhecido: use "resqui" ou "postman"`
	for _, query := range []string{"?format=%20postman", "?format=postman%20", "?format=%20resqui%20", "?format=+postman", "?format=postman%0A"} {
		resp, raw := transferFile(h, http.MethodGet, "/api/collections/"+col+"/export"+query, nil)
		if errMsg := transferError(t, raw); resp.StatusCode != http.StatusBadRequest || errMsg != formatErr {
			t.Errorf("exportar%s = %d %q, quer 400 %q", query, resp.StatusCode, errMsg, formatErr)
		}
	}

	mini := []byte(`{"format":"resqui/collection@2","name":"Da consulta","items":[]}`)
	for query, want := range map[string]string{
		"?origem=%20mcp":    "",
		"?origem=mcp%20":    "",
		"?origem=+mcp+":     "",
		"?origem=mcp%0A":    "",
		"?origem=mcp":       collection.OriginMCP,
		"?origem=%6D%63%70": collection.OriginMCP, // "mcp" escrito em percentual é o mesmo valor
		// Repetida, vale a primeira: o "origem=mcp" de depois não marca, e o
		// de antes não é desfeito.
		"?origem=x&origem=mcp": "",
		"?origem=mcp&origem=x": collection.OriginMCP,
	} {
		resp, raw := transferFile(h, http.MethodPost, "/api/collections/import"+query, mini)
		if resp.StatusCode != http.StatusCreated {
			t.Errorf("importar%s = %d %s", query, resp.StatusCode, raw)
			continue
		}
		var res dto.ImportResult
		decodeJSON(t, raw, &res)
		var saved collection.Collection
		if code := h.do(http.MethodGet, "/api/collections/"+res.Collection.ID, nil, &saved); code != http.StatusOK {
			t.Fatalf("GET da coleção importada = %d", code)
		}
		if res.Collection.Origin != want || saved.Origin != want {
			t.Errorf("importar%s: origem %q na resposta e %q gravada, quer %q", query, res.Collection.Origin, saved.Origin, want)
		}
	}

	// O formato repetido: o primeiro decide o arquivo que sai, e o que recusa.
	resp, raw := transferFile(h, http.MethodGet, "/api/collections/"+col+"/export?format=postman&format=insomnia", nil)
	if cd := resp.Header.Get("Content-Disposition"); resp.StatusCode != http.StatusOK || !strings.Contains(cd, `filename="Loja.postman_collection.json"`) {
		t.Errorf("exportar com format=postman e depois format=insomnia = %d %q (%s), quer o arquivo do Postman", resp.StatusCode, cd, raw)
	}
	resp, raw = transferFile(h, http.MethodGet, "/api/collections/"+col+"/export?format=insomnia&format=postman", nil)
	if errMsg := transferError(t, raw); resp.StatusCode != http.StatusBadRequest || errMsg != formatErr {
		t.Errorf("exportar com format=insomnia e depois format=postman = %d %q, quer 400 %q", resp.StatusCode, errMsg, formatErr)
	}

	// O nome do arquivo repetido: é pela extensão do primeiro que o JSON
	// quebrado é recusado com a linha e a coluna.
	broken := []byte("{\n  \"openapi\": \"3.0.0\",\n  \"paths\": {")
	for query, want := range map[string]string{
		"?arquivo=primeiro.json&arquivo=segundo.yaml": "o arquivo não é um JSON válido (linha 3, coluna 12): unexpected end of JSON input",
		"?arquivo=primeiro.yaml&arquivo=segundo.json": "o arquivo não é um JSON nem um YAML válido",
	} {
		resp, raw := transferFile(h, http.MethodPost, "/api/collections/import"+query, broken)
		if errMsg := transferError(t, raw); resp.StatusCode != http.StatusBadRequest || errMsg != want {
			t.Errorf("JSON quebrado%s = %d %q, quer 400 %q", query, resp.StatusCode, errMsg, want)
		}
	}
}

// As globais importadas ficam com a chave e o valor que o arquivo traz: duas
// chaves que só diferem na caixa são duas variáveis, e os espaços em volta do
// valor são dele.
func TestImportGlobalsKeepsKeyAndValueVerbatim(t *testing.T) {
	h := newHarness(t)
	file := []byte(`{"values":[{"key":"Host","value":"  com espaços  ","enabled":true},{"key":"host","value":"OUTRO","enabled":true}]}`)
	resp, raw := transferFile(h, http.MethodPost, "/api/globals/import", file)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("importar = %d: %s", resp.StatusCode, raw)
	}
	var out dto.GlobalsImport
	decodeJSON(t, raw, &out)
	if want := []string{"Host", "host"}; !slices.Equal(out.Report.Created, want) {
		t.Errorf("criadas = %q, quer %q", out.Report.Created, want)
	}
	var saved environment.Globals
	if code := h.do(http.MethodGet, "/api/globals", nil, &saved); code != http.StatusOK {
		t.Fatalf("GET /api/globals = %d", code)
	}
	want := []shared.KeyValue{{Key: "Host", Value: "  com espaços  ", Enabled: true}, {Key: "host", Value: "OUTRO", Enabled: true}}
	if !slices.Equal(saved.Variables, want) || !slices.Equal(out.Globals.Variables, want) {
		t.Errorf("globais gravadas = %+v\nna resposta      = %+v\nquer             = %+v", saved.Variables, out.Globals.Variables, want)
	}
}

// A coleção importada guarda os mocks, os fluxos (com os passos) e os serviços
// inteiros e na ordem do arquivo, que é a da tela — e, nos mocks, a que decide
// qual responde quando dois atendem o mesmo caminho. O mock desligado entra
// como os outros, desligado. A exportação os devolve na mesma ordem, e os
// avisos dos serviços saem na ordem deles. Os ambientes não têm ordem
// própria: a lista da API e o arquivo exportado os trazem por nome.
func TestImportPreservesFileOrder(t *testing.T) {
	h := newHarness(t)
	file := []byte(`{"format":"resqui/collection@3","name":"Ordem",` +
		`"items":[{"type":"request","name":"primeira","method":"GET","url":"http://x/1"},{"type":"request","name":"segunda","method":"GET","url":"http://x/2"}],` +
		`"environments":[{"name":"b"},{"name":"a"},{"name":"c"}],` +
		`"mocks":[{"name":"c","method":"GET","path":"/x","status":200,"enabled":true},{"name":"a","method":"GET","path":"/x","status":201,"enabled":false},` +
		`{"name":"b","method":"GET","path":"/x","status":202,"enabled":true}],` +
		`"services":[{"name":"zeta","mode":"image","image":"redis:7","port":6379,"pathPrefix":"/z"},{"name":"alfa","mode":"image","image":"redis:7","port":6379,"pathPrefix":"/a"}],` +
		`"flows":[{"name":"z","steps":[{"request":"segunda"},{"request":"primeira"}]},{"name":"x","steps":[]},{"name":"y","steps":[{"request":"primeira"}]}]}`)
	resp, raw := transferFile(h, http.MethodPost, "/api/collections/import", file)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("importar = %d: %s", resp.StatusCode, raw)
	}
	var res dto.ImportResult
	decodeJSON(t, raw, &res)
	if len(res.Warnings) != 2 || !strings.Contains(res.Warnings[0], `"zeta"`) || !strings.Contains(res.Warnings[1], `"alfa"`) {
		t.Errorf("avisos = %q, quer o do serviço zeta e depois o do alfa", res.Warnings)
	}
	col := res.Collection.ID

	var mocks []mock.Mock
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/mocks", nil, &mocks); code != http.StatusOK {
		t.Fatalf("GET dos mocks = %d", code)
	}
	var names []string
	for _, m := range mocks {
		names = append(names, fmt.Sprintf("%s ligado=%t", m.Name, m.Enabled))
	}
	if want := []string{"c ligado=true", "a ligado=false", "b ligado=true"}; !slices.Equal(names, want) {
		t.Errorf("mocks gravados = %q, quer os do arquivo, na ordem dele: %q", names, want)
	}

	tree, _ := h.arvore(col)
	reqByID := map[string]string{}
	for _, node := range tree {
		reqByID[node.ID] = node.Name
	}
	var flows []flow.Flow
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/flows", nil, &flows); code != http.StatusOK {
		t.Fatalf("GET dos fluxos = %d", code)
	}
	names = nil
	for _, f := range flows {
		steps := make([]string, len(f.Steps))
		for i, p := range f.Steps {
			steps[i] = reqByID[p.RequestID]
		}
		names = append(names, f.Name+" "+strings.Join(steps, ","))
	}
	if want := []string{"z segunda,primeira", "x ", "y primeira"}; !slices.Equal(names, want) {
		t.Errorf("fluxos gravados, com os passos, na ordem %q, quer a do arquivo: %q", names, want)
	}

	// A exportação devolve as três listas na ordem em que foram gravadas, e
	// os ambientes, por nome.
	resp, raw = transferFile(h, http.MethodGet, "/api/collections/"+col+"/export", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("exportar = %d: %s", resp.StatusCode, raw)
	}
	var doc portable.Collection
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("o arquivo exportado não é JSON: %v\n%s", err, raw)
	}
	var fromFile [4][]string
	for _, m := range doc.Mocks {
		fromFile[0] = append(fromFile[0], fmt.Sprintf("%s ligado=%t", m.Name, m.Enabled))
	}
	for _, s := range doc.Services {
		fromFile[1] = append(fromFile[1], s.Name)
	}
	for _, f := range doc.Flows {
		steps := make([]string, len(f.Steps))
		for i, p := range f.Steps {
			steps[i] = p.Request
		}
		fromFile[2] = append(fromFile[2], f.Name+" "+strings.Join(steps, ","))
	}
	for _, e := range doc.Environments {
		fromFile[3] = append(fromFile[3], e.Name)
	}
	want := [4][]string{{"c ligado=true", "a ligado=false", "b ligado=true"}, {"zeta", "alfa"}, {"z segunda,primeira", "x ", "y primeira"}, {"a", "b", "c"}}
	for i, label := range []string{"mocks", "serviços", "fluxos", "ambientes"} {
		if !slices.Equal(fromFile[i], want[i]) {
			t.Errorf("%s exportados na ordem %q, quer %q", label, fromFile[i], want[i])
		}
	}
}

// Os arquivos de ambiente e de globais levam todas as variáveis, na ordem em
// que estão gravadas: a desligada vai junto, marcada como desligada, e quem
// importa o arquivo de volta a recebe.
func TestExportsIncludeDisabledVariables(t *testing.T) {
	h := newHarness(t)
	vars := []map[string]any{
		{"key": "host", "value": "https://api.exemplo.com", "enabled": true},
		{"key": "velha", "value": "x", "enabled": false},
		{"key": "token", "value": "s3gr3d0", "enabled": true, "secret": true},
		{"key": "secreta-e-desligada", "value": "y", "enabled": false, "secret": true},
	}
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "Produção", "variables": vars})
	if code := h.do(http.MethodPut, "/api/globals", map[string]any{"variables": vars}, nil); code != http.StatusOK {
		t.Fatalf("PUT /api/globals = %d", code)
	}
	want := []string{"host ligada=true tipo=default", "velha ligada=false tipo=default", "token ligada=true tipo=secret", "secreta-e-desligada ligada=false tipo=secret"}
	for label, path := range map[string]string{"ambiente": "/api/environments/" + env + "/export", "globais": "/api/globals/export"} {
		resp, raw := transferFile(h, http.MethodGet, path, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("exportar %s = %d: %s", label, resp.StatusCode, raw)
		}
		var file struct {
			Values []struct {
				Key     string `json:"key"`
				Type    string `json:"type"`
				Enabled bool   `json:"enabled"`
			} `json:"values"`
		}
		decodeJSON(t, raw, &file)
		var got []string
		for _, v := range file.Values {
			got = append(got, fmt.Sprintf("%s ligada=%t tipo=%s", v.Key, v.Enabled, v.Type))
		}
		if !slices.Equal(got, want) {
			t.Errorf("o arquivo de %s leva %q\nquer %q", label, got, want)
		}
	}
}

// O servidor MCP é atendido como os outros clientes nas seis rotas da
// transferência que não são da coleção inteira: detectar, ler um comando
// cURL, e importar e exportar ambientes e globais. O header dele não recusa
// nem muda nada nelas — só a importação e a exportação de uma coleção olham
// quem chama.
func TestTransferServesMCPClientLikeOthers(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "dev"})
	mcpHeaders := map[string]string{handler.ClientHeader: handler.ClientMCP}
	for _, c := range []struct {
		name, method, path, body string
		status                   int
	}{
		{"detectar", http.MethodPost, "/api/import/detect", postmanEnvironment, http.StatusOK},
		{"ler um comando cURL", http.MethodPost, "/api/import/curl", `{"command":"curl https://api.exemplo.com"}`, http.StatusOK},
		{"importar um ambiente", http.MethodPost, "/api/collections/" + col + "/environments/import", postmanEnvironment, http.StatusCreated},
		{"exportar um ambiente", http.MethodGet, "/api/environments/" + env + "/export", "", http.StatusOK},
		{"importar as globais", http.MethodPost, "/api/globals/import", postmanGlobals, http.StatusOK},
		{"exportar as globais", http.MethodGet, "/api/globals/export", "", http.StatusOK},
	} {
		status, raw := h.rawHTTPRequestBytes(c.method, c.path, []byte(c.body), mcpHeaders)
		if status != c.status {
			t.Errorf("%s, pelo MCP = %d %s, quer %d", c.name, status, raw, c.status)
		}
		// E quem não diz quem é recebe o mesmo status.
		noHeader, fromAnyone := h.rawHTTPRequestBytes(c.method, c.path, []byte(c.body), nil)
		if noHeader != c.status || len(fromAnyone) == 0 {
			t.Errorf("%s, sem o header = %d %s, quer %d", c.name, noHeader, fromAnyone, c.status)
		}
	}
	// As duas importações de ambiente valeram: a coleção tem o que já tinha e
	// os dois novos.
	var envs []environment.Environment
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/environments", nil, &envs); code != http.StatusOK || len(envs) != 3 {
		t.Errorf("a coleção ficou com %d ambiente(s) (status %d), quer 3", len(envs), code)
	}
}

// A importação de um ambiente e a exportação valem em qualquer coleção: na
// sincronizada com um arquivo — a trava dela é da árvore; os ambientes
// continuam sendo da pessoa, e exportar não escreve nada — e na trazida por
// um agente, que só não é confiável para rodar scripts. Vale para a interface
// e para o servidor MCP.
func TestTransferWorksOnSyncedAndAgentCollections(t *testing.T) {
	h := newHarness(t)
	code, synced := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	if code != http.StatusCreated || synced.Collection == nil || synced.Collection.Source == nil {
		t.Fatalf("sincronizar = %d %+v", code, synced)
	}
	mcpHeaders := map[string]string{handler.ClientHeader: handler.ClientMCP}
	status, raw := h.rawHTTPRequestBytes(http.MethodPost, "/api/collections/import", []byte(`{"format":"resqui/collection@2","name":"Do agente","items":[]}`), mcpHeaders)
	var res dto.ImportResult
	decodeJSON(t, raw, &res)
	if status != http.StatusCreated || res.Collection == nil || res.Collection.Origin != collection.OriginMCP {
		t.Fatalf("importar pelo MCP = %d %s", status, raw)
	}

	for label, col := range map[string]string{"sincronizada": synced.Collection.ID, "do agente": res.Collection.ID} {
		for who, headers := range map[string]map[string]string{"a interface": nil, "o MCP": mcpHeaders} {
			if status, raw := h.rawHTTPRequestBytes(http.MethodPost, "/api/collections/"+col+"/environments/import", []byte(postmanEnvironment), headers); status != http.StatusCreated {
				t.Errorf("importar um ambiente na coleção %s, por %s = %d %s, quer 201", label, who, status, raw)
			}
			for _, query := range []string{"", "?format=postman"} {
				if status, raw := h.rawHTTPRequestBytes(http.MethodGet, "/api/collections/"+col+"/export"+query, nil, headers); status != http.StatusOK || !json.Valid(raw) {
					t.Errorf("exportar%s a coleção %s, por %s = %d %s, quer 200 com o arquivo", query, label, who, status, raw)
				}
			}
		}
		// Os dois ambientes importados ficaram na coleção, e ela continua a
		// mesma: a sincronizada com o vínculo, a do agente com a marca.
		var envs []environment.Environment
		if code := h.do(http.MethodGet, "/api/collections/"+col+"/environments", nil, &envs); code != http.StatusOK || len(envs) != 2 {
			t.Errorf("a coleção %s ficou com %d ambiente(s) (status %d), quer 2", label, len(envs), code)
		}
	}
	if c := h.colecao(synced.Collection.ID); c.Source == nil || c.Source.Key != petsKey {
		t.Errorf("a sincronizada perdeu o vínculo: %+v", c.Source)
	}
	if c := h.colecao(res.Collection.ID); c.Origin != collection.OriginMCP {
		t.Errorf("a do agente ficou com a origem %q", c.Origin)
	}
}
