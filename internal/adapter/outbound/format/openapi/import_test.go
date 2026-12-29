package openapi

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func loadOAS(t *testing.T, file string) (portable.Collection, []portable.Warning) {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatalf("ler fixture: %v", err)
	}
	doc, warnings, err := Import(raw)
	if err != nil {
		t.Fatalf("converter: %v", err)
	}
	return doc, warnings
}

// findVar devolve o valor de uma variável da coleção, e se ela existe.
func findVar(kvs []shared.KeyValue, name string) (string, bool) {
	for _, kv := range kvs {
		if kv.Key == name {
			return kv.Value, true
		}
	}
	return "", false
}

func findKV(kvs []shared.KeyValue, key string) (shared.KeyValue, bool) {
	for _, kv := range kvs {
		if kv.Key == key {
			return kv, true
		}
	}
	return shared.KeyValue{}, false
}

func TestConvertSwagger2Structure(t *testing.T) {
	doc, _ := loadOAS(t, "exemplo.swagger.json")

	if doc.Name != "API de Casos" || doc.Description != "Documentação dos casos." {
		t.Errorf("cabeçalho: %q / %q", doc.Name, doc.Description)
	}
	// host + basePath, preferindo https quando os dois esquemas são oferecidos.
	if base, _ := findVar(doc.Variables, "baseUrl"); base != "https://api.exemplo.com/v1" {
		t.Errorf("baseUrl = %q", base)
	}

	// A tag vira pasta, com a descrição declarada; o endpoint sem tag fica na raiz.
	folder := find(t, doc.Items, "Casos")
	if folder.Type != "folder" || folder.Description != "Tudo sobre casos." {
		t.Errorf("pasta da tag: %+v", folder)
	}
	if len(folder.Children) != 4 {
		t.Errorf("a pasta deveria ter as 4 operações de /casos, tem %d", len(folder.Children))
	}
	health := find(t, doc.Items, "Saúde da API")
	if health.Type != "request" || health.Method != "GET" {
		t.Errorf("operação sem tag deveria ficar na raiz: %+v", health)
	}
	// produces vira Accept, que é como se pede aquele tipo de resposta.
	if accept, ok := findKV(health.Headers, "Accept"); !ok || accept.Value != "text/plain" {
		t.Errorf("accept = %+v", health.Headers)
	}
}

func TestConvertSwagger2ParamsAndURL(t *testing.T) {
	doc, warnings := loadOAS(t, "exemplo.swagger.json")
	list := find(t, doc.Items, "Casos", "Listar casos")

	if list.URL != "{{baseUrl}}/casos" {
		t.Errorf("url = %q", list.URL)
	}
	// Parâmetro com default nasce ligado e preenchido; sem valor, desligado —
	// mas visível, que é a razão de importar a documentação.
	limit, ok := findKV(list.Query, "limit")
	if !ok || limit.Value != "10" || !limit.Enabled || limit.Description != "Registros por página" {
		t.Errorf("limit = %+v", limit)
	}
	if search, ok := findKV(list.Query, "search"); !ok || search.Value != "" || search.Enabled {
		t.Errorf("search = %+v", search)
	}
	if h, ok := findKV(list.Headers, "X-Requisicao"); !ok || !h.Enabled {
		t.Errorf("header obrigatório deveria nascer ligado: %+v", list.Headers)
	}

	// O parâmetro de caminho é declarado no nível do path e vale para os dois
	// métodos; vira variável de caminho da requisição, com a descrição dele, e
	// sem exemplo entra no aviso daquela requisição.
	update := find(t, doc.Items, "Casos", "Atualizar caso")
	if update.URL != "{{baseUrl}}/casos/:id" {
		t.Errorf("url com parâmetro de caminho = %q", update.URL)
	}
	if len(update.PathVariables) != 1 || update.PathVariables[0].Key != "id" ||
		update.PathVariables[0].Value != "" || update.PathVariables[0].Description != "ID do caso" {
		t.Errorf("variáveis de caminho = %+v", update.PathVariables)
	}
	if _, ok := findVar(doc.Variables, "id"); ok {
		t.Errorf("o parâmetro de caminho não deveria virar variável da coleção: %+v", doc.Variables)
	}
	if w, ok := warningWithCode(warnings, CodePathVariableEmpty, "Casos/Atualizar caso"); !ok || !strings.Contains(w.Message, ":id") {
		t.Errorf("faltou avisar sobre o parâmetro de caminho, com o caminho do item: %+v", warnings)
	}
}

func TestConvertSwagger2Bodies(t *testing.T) {
	doc, _ := loadOAS(t, "exemplo.swagger.json")

	// formData com arquivo vira multipart, e o campo de arquivo fica esperando
	// a escolha do arquivo.
	create := find(t, doc.Items, "Casos", "Cadastrar caso")
	if create.Body.Mode != collection.BodyMultipart || len(create.Body.Fields) != 2 {
		t.Fatalf("corpo = %+v", create.Body)
	}
	for _, field := range create.Body.Fields {
		if field.Key == "arquivo" && field.Type != collection.FieldFile {
			t.Errorf("campo de arquivo = %+v", field)
		}
	}

	// O corpo em JSON é gerado a partir do schema, seguindo os $ref e parando
	// no ciclo de dto.Pessoa -> chefe -> dto.Pessoa.
	update := find(t, doc.Items, "Casos", "Atualizar caso")
	if update.Body.Mode != collection.BodyRaw || update.Body.RawType != "json" {
		t.Fatalf("corpo = %+v", update.Body)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(update.Body.Raw), &body); err != nil {
		t.Fatalf("o corpo gerado deveria ser JSON válido: %v\n%s", err, update.Body.Raw)
	}
	if body["numero"] != "0001" {
		t.Errorf("o exemplo do schema deveria ter sido usado: %v", body["numero"])
	}
	if body["aberto_em"] != "2024-01-01T00:00:00Z" {
		t.Errorf("date-time = %v", body["aberto_em"])
	}
	person, ok := body["responsavel"].(map[string]any)
	if !ok {
		t.Fatalf("responsavel = %v", body["responsavel"])
	}
	if _, hasBoss := person["chefe"]; !hasBoss {
		t.Errorf("o schema recursivo deveria parar no ciclo, sem sumir: %v", person)
	}
}

func TestConvertSwagger2Auth(t *testing.T) {
	doc, warnings := loadOAS(t, "exemplo.swagger.json")

	if doc.Auth == nil || doc.Auth.Type != collection.AuthAPIKey ||
		doc.Auth.Key != "Authorization" || doc.Auth.APIValue != "{{apiKey}}" {
		t.Fatalf("auth da coleção = %+v", doc.Auth)
	}
	if _, ok := findVar(doc.Variables, "apiKey"); !ok {
		t.Errorf("a credencial deveria virar variável: %+v", doc.Variables)
	}
	if !hasWarning(warnings, "credenciais") {
		t.Errorf("faltou avisar sobre as credenciais vazias: %v", warnings)
	}

	if list := find(t, doc.Items, "Casos", "Listar casos"); list.Auth.Type != collection.AuthInherit {
		t.Errorf("a operação com o esquema padrão deveria herdar: %+v", list.Auth)
	}
	// `security: []` é a forma de dizer que o endpoint é aberto.
	del := find(t, doc.Items, "Casos", "Excluir caso")
	if del.Auth.Type != collection.AuthNone {
		t.Errorf("auth = %+v", del.Auth)
	}
	// O header da credencial já vai pela autenticação; repeti-lo mandaria dois.
	if _, ok := findKV(del.Headers, "Authorization"); ok {
		t.Errorf("Authorization não deveria virar header: %+v", del.Headers)
	}
}

func TestConvertOpenAPI3Servers(t *testing.T) {
	doc, warnings := loadOAS(t, "exemplo.openapi.json")

	// A variável do servidor vira variável do resqui, com o default declarado:
	// trocar a região é trocar um valor, sem reescrever a URL.
	if base, _ := findVar(doc.Variables, "baseUrl"); base != "https://{{regiao}}.api.exemplo.com/v2" {
		t.Errorf("baseUrl = %q", base)
	}
	if region, ok := findVar(doc.Variables, "regiao"); !ok || region != "br" {
		t.Errorf("regiao = %q", region)
	}
	if len(doc.Environments) != 2 {
		t.Fatalf("cada servidor deveria virar um ambiente: %+v", doc.Environments)
	}
	if doc.Environments[1].Name != "Homologação" {
		t.Errorf("ambiente = %+v", doc.Environments[1])
	}
	if val, _ := findVar(doc.Environments[1].Variables, "baseUrl"); val != "https://homolog.api.exemplo.com/v2" {
		t.Errorf("baseUrl do ambiente = %q", val)
	}
	if !hasWarning(warnings, "servidores") {
		t.Errorf("faltou avisar sobre os ambientes criados: %v", warnings)
	}
}

func TestConvertOpenAPI3RefsAndBodies(t *testing.T) {
	doc, _ := loadOAS(t, "exemplo.openapi.json")

	list := find(t, doc.Items, "Pedidos", "Listar pedidos")
	// Parâmetro por $ref, com o default do schema.
	if page, ok := findKV(list.Query, "pagina"); !ok || page.Value != "1" {
		t.Errorf("parâmetro por $ref = %+v", list.Query)
	}
	if status, ok := findKV(list.Query, "status"); !ok || status.Value != "novo" {
		t.Errorf("o primeiro enum deveria virar valor: %+v", status)
	}

	// requestBody por $ref, com allOf e $ref aninhados no schema.
	create := find(t, doc.Items, "Pedidos", "Criar pedido")
	if create.Body.Mode != collection.BodyRaw || create.Body.RawType != "json" {
		t.Fatalf("corpo = %+v", create.Body)
	}
	var order map[string]any
	if err := json.Unmarshal([]byte(create.Body.Raw), &order); err != nil {
		t.Fatalf("corpo inválido: %v\n%s", err, create.Body.Raw)
	}
	if order["id"] != "00000000-0000-0000-0000-000000000000" || order["status"] != "novo" {
		t.Errorf("corpo = %v", order)
	}
	items, ok := order["itens"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("itens = %v", order["itens"])
	}
	item, ok := items[0].(map[string]any)
	if !ok || item["qtd"] != float64(1) || item["sku"] != "" {
		t.Errorf("o allOf deveria juntar as duas partes: %v", items[0])
	}
}

func TestConvertOpenAPI3AuthPerOperation(t *testing.T) {
	doc, _ := loadOAS(t, "exemplo.openapi.json")

	// A exigência global vira a autenticação da coleção...
	if doc.Auth == nil || doc.Auth.Type != collection.AuthBearer ||
		doc.Auth.Token != "{{bearerauth_token}}" {
		t.Fatalf("auth da coleção = %+v", doc.Auth)
	}
	if list := find(t, doc.Items, "Pedidos", "Listar pedidos"); list.Auth.Type != collection.AuthInherit {
		t.Errorf("auth = %+v", list.Auth)
	}

	// ...e a operação que exige outro esquema traz o seu.
	upload := find(t, doc.Items, "Anexos", "Enviar anexo")
	if upload.Auth.Type != collection.AuthAPIKey || upload.Auth.In != "query" ||
		upload.Auth.Key != "api_key" || upload.Auth.APIValue != "{{chavenaquery_apiKey}}" {
		t.Errorf("auth da operação = %+v", upload.Auth)
	}

	// Parâmetro de caminho com exemplo não vira pendência: vira variável de
	// caminho da requisição, já com o valor.
	if upload.URL != "{{baseUrl}}/pedidos/:id/anexos" {
		t.Errorf("url = %q", upload.URL)
	}
	if len(upload.PathVariables) != 1 || upload.PathVariables[0].Value != "42" {
		t.Errorf("o exemplo do parâmetro deveria virar o valor da variável de caminho: %+v", upload.PathVariables)
	}
	// Parâmetro em cookie vai para os cookies, e não para os headers.
	if _, ok := findKV(upload.Cookies, "sid"); !ok {
		t.Errorf("cookies = %+v", upload.Cookies)
	}

	// multipart com propriedade binária vira campo de arquivo.
	if upload.Body.Mode != collection.BodyMultipart {
		t.Fatalf("corpo = %+v", upload.Body)
	}
	for _, field := range upload.Body.Fields {
		if field.Key == "arquivo" && field.Type != collection.FieldFile {
			t.Errorf("campo binário = %+v", field)
		}
	}

	// Operação obsoleta continua importada, mas dizendo o que é.
	download := find(t, doc.Items, "Anexos", "Baixar anexo (obsoleto)")
	if accept, ok := findKV(download.Headers, "Accept"); !ok || accept.Value != "application/pdf" {
		t.Errorf("accept = %+v", download.Headers)
	}
}

func TestConvertOpenAPIMissingServerWarns(t *testing.T) {
	// É o caso do swagger gerado pelo swaggo sem host: só resta dizer que a
	// URL base precisa ser preenchida.
	doc, warnings, err := Import([]byte(`{
		"swagger":"2.0","info":{"title":"X"},"basePath":"/",
		"paths":{"/casos":{"get":{"summary":"Listar"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if base, _ := findVar(doc.Variables, "baseUrl"); base != "" {
		t.Errorf("baseUrl = %q", base)
	}
	if !hasWarning(warnings, "não informa o servidor") {
		t.Errorf("avisos = %v", warnings)
	}
	if len(warnings) == 0 || warnings[0].Code != CodeServerMissing {
		t.Errorf("o aviso deveria vir com o código %q: %+v", CodeServerMissing, warnings)
	}
	if url := find(t, doc.Items, "Listar").URL; !strings.HasPrefix(url, "{{baseUrl}}") {
		t.Errorf("url = %q", url)
	}
}

// find localiza um nó pelo caminho de nomes, ex.: "Pedidos", "Criar pedido".
func find(t *testing.T, items []portable.Node, path ...string) portable.Node {
	t.Helper()
	for _, item := range items {
		if item.Name != path[0] {
			continue
		}
		if len(path) == 1 {
			return item
		}
		return find(t, item.Children, path[1:]...)
	}
	t.Fatalf("nó não encontrado: %s", strings.Join(path, " / "))
	return portable.Node{}
}

// warningWithCode acha o aviso de um código num item.
func warningWithCode(warnings []portable.Warning, code, path string) (portable.Warning, bool) {
	for _, w := range warnings {
		if w.Code == code && w.Path == path {
			return w, true
		}
	}
	return portable.Warning{}, false
}

func hasWarning(warnings []portable.Warning, substr string) bool {
	for _, w := range warnings {
		if strings.Contains(w.Message, substr) {
			return true
		}
	}
	return false
}
