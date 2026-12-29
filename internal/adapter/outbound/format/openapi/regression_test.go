package openapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
)

// Testes de regressão de casos de borda do importador OpenAPI/Swagger.

func importDoc(t *testing.T, raw string) (portable.Collection, []portable.Warning) {
	t.Helper()
	doc, warnings, err := Import([]byte(raw))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if warnings == nil {
		t.Fatal("os avisos nunca podem ser nil")
	}
	return doc, warnings
}

func nodeNames(items []portable.Node) []string {
	out := make([]string, 0, len(items))
	for _, n := range items {
		out = append(out, n.Name)
	}
	return out
}

func warningCodes(warnings []portable.Warning) []string {
	out := make([]string, 0, len(warnings))
	for _, w := range warnings {
		out = append(out, w.Code)
	}
	return out
}

// Escalares YAML sem aspas onde se espera texto não devem derrubar a importação.
func TestImportYAMLUnquotedScalars(t *testing.T) {
	doc, _ := importDoc(t, "swagger: 2.0\ninfo:\n  title: 1.0\n  version: 1.0\nhost: x\npaths:\n  /a:\n    get:\n      summary: 2024\n")
	if doc.Name != "1.0" {
		t.Errorf("o título numérico deveria virar texto como foi escrito: %q", doc.Name)
	}
	if nodeNames(doc.Items)[0] != "2024" {
		t.Errorf("itens = %v", nodeNames(doc.Items))
	}

	doc, _ = importDoc(t, `
openapi: 3.0.0
info: {title: T, version: 1}
servers:
  - url: https://x:{porta}/v1
    variables:
      porta: {default: 8443, enum: [8443, 443]}
paths:
  /a:
    get: {summary: A}
`)
	if port, _ := findVar(doc.Variables, "porta"); port != "8443" {
		t.Errorf("porta = %q", port)
	}
	if base, _ := findVar(doc.Variables, "baseUrl"); base != "https://x:{{porta}}/v1" {
		t.Errorf("baseUrl = %q", base)
	}
	if kv, _ := findKV(doc.Variables, "porta"); !strings.Contains(kv.Description, "8443, 443") {
		t.Errorf("o enum deveria estar na descrição: %+v", kv)
	}

	// Inteiro que o JSON não escreve assim fica como o texto escrito, e não
	// reinterpretado (um CEP com zero à esquerda não vira octal).
	doc, _ = importDoc(t, "openapi: 3.0.0\ninfo: {title: T}\nservers: [{url: \"https://x\"}]\npaths:\n  /a:\n    get:\n      summary: A\n      parameters:\n        - {name: cep, in: query, example: 01234}\n        - {name: mascara, in: query, example: 0x1F}\n        - {name: fator, in: query, example: 1.50}\n")
	q := find(t, doc.Items, "A").Query
	for i, want := range []string{"01234", "0x1F", "1.50"} {
		if q[i].Value != want {
			t.Errorf("%s = %q, quer %q", q[i].Key, q[i].Value, want)
		}
	}
}

// Preserva a ordem de caminhos, operações e propriedades e mantém datas YAML como texto.
func TestImportYAMLPreservesOrderAndText(t *testing.T) {
	doc, _ := importDoc(t, `
openapi: 3.0.0
info: {title: T, version: "1"}
servers: [{url: "https://x"}]
paths:
  /zebra:
    post:
      summary: Z-post
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                zeta: {type: string, example: z}
                nascimento: {type: string, format: date, example: 2024-01-31}
                alfa: {type: integer, example: 1}
    get: {summary: Z-get}
  /abelha:
    get: {summary: A}
`)
	if got := strings.Join(nodeNames(doc.Items), ","); got != "Z-post,Z-get,A" {
		t.Errorf("ordem = %s, quer a do arquivo", got)
	}
	body := find(t, doc.Items, "Z-post").Body.Raw
	if !strings.Contains(body, `"nascimento": "2024-01-31"`) {
		t.Errorf("a data deveria continuar como foi escrita:\n%s", body)
	}
	if strings.Index(body, "zeta") > strings.Index(body, "nascimento") ||
		strings.Index(body, "nascimento") > strings.Index(body, "alfa") {
		t.Errorf("as propriedades deveriam sair na ordem do schema:\n%s", body)
	}
}

func TestImportJSONPreservesOperationOrder(t *testing.T) {
	doc, _ := importDoc(t, `{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],
	  "paths":{"/b":{"delete":{"summary":"apagar"},"get":{"summary":"ler"}},"/a":{"put":{"summary":"trocar"}}}}`)
	if got := strings.Join(nodeNames(doc.Items), ","); got != "apagar,ler,trocar" {
		t.Errorf("ordem = %s", got)
	}
}

// Operações com campos de tipo inesperado geram aviso em vez de sumir.
func TestImportMalformedOperationWarns(t *testing.T) {
	doc, warnings := importDoc(t, `{
	  "openapi":"3.0.0","info":{"title":"T","version":"1"},
	  "servers":[{"url":"https://x"}],
	  "paths":{
	    "/boa":{"get":{"summary":"Boa"}},
	    "/tag-texto":{"get":{"summary":"TagTexto","tags":"Pasta"}},
	    "/obrigatorio-texto":{"get":{"summary":"Req","parameters":[{"name":"q","in":"query","required":"true"}]}},
	    "/params-errados":{"get":{"summary":"Params","parameters":"q","responses":[]}},
	    "/param-sem-nome":{"get":{"summary":"SemNome","parameters":[{"in":"query"},{"name":"ok","in":"query"}]}},
	    "/nao-objeto":{"get":"isto não é uma operação"},
	    "/caminho-texto":"nada"
	  }}`)

	// O texto no lugar da lista de tags e o "true" entre aspas são o que o
	// autor quis dizer: entram sem aviso.
	if find(t, doc.Items, "Pasta", "TagTexto").Type != portable.TypeRequest {
		t.Error("a tag em texto deveria ter virado pasta")
	}
	if q, ok := findKV(find(t, doc.Items, "Req").Query, "q"); !ok || !q.Enabled {
		t.Errorf("required \"true\" deveria ligar a linha: %+v", q)
	}

	// O que não dá para ler é ignorado com aviso, e a requisição continua lá.
	find(t, doc.Items, "Params")
	if w, ok := warningWithCode(warnings, CodeOperationFieldInvalid, "Params"); !ok ||
		!strings.Contains(w.Message, "parameters") || !strings.Contains(w.Message, "responses") ||
		!strings.Contains(w.Message, "GET /params-errados") {
		t.Errorf("aviso de campos inválidos = %+v", warnings)
	}
	if q := find(t, doc.Items, "SemNome").Query; len(q) != 1 || q[0].Key != "ok" {
		t.Errorf("query = %+v", q)
	}
	if _, ok := warningWithCode(warnings, CodeOperationFieldInvalid, "SemNome"); !ok {
		t.Errorf("o parâmetro sem nome deveria ser avisado: %+v", warnings)
	}
	if _, ok := warningWithCode(warnings, CodeOperationInvalid, "GET /nao-objeto"); !ok {
		t.Errorf("a operação que não é objeto deveria ser avisada: %+v", warnings)
	}
	if _, ok := warningWithCode(warnings, CodeOperationInvalid, "/caminho-texto"); !ok {
		t.Errorf("o caminho que não é objeto deveria ser avisado: %+v", warnings)
	}
}

// URL base relativa (ex.: swaggo sem host) gera aviso.
func TestImportRelativeBaseURLWarns(t *testing.T) {
	cases := map[string]string{
		"basePath sem host": `{"swagger":"2.0","info":{"title":"X"},"basePath":"/api/v1","paths":{"/casos":{"get":{"summary":"Listar"}}}}`,
		"servidor relativo": `{"openapi":"3.0.0","info":{"title":"X"},"servers":[{"url":"/api/v3"}],"paths":{"/casos":{"get":{"summary":"Listar"}}}}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			doc, warnings := importDoc(t, raw)
			base, _ := findVar(doc.Variables, "baseUrl")
			if !strings.HasPrefix(base, "/api/") {
				t.Errorf("baseUrl = %q", base)
			}
			if len(warnings) == 0 || warnings[0].Code != CodeServerRelative || !strings.Contains(warnings[0].Message, base) {
				t.Errorf("avisos = %+v", warnings)
			}
		})
	}
	// Com o servidor completo, nenhum aviso de servidor.
	_, warnings := importDoc(t, `{"openapi":"3.0.0","info":{"title":"X"},"servers":[{"url":"https://{h}/v1","variables":{"h":{"default":"api.x"}}}],"paths":{"/c":{"get":{}}}}`)
	if len(warnings) != 0 {
		t.Errorf("avisos = %+v", warnings)
	}
}

// Parâmetros de caminho homônimos não devem colidir numa variável da coleção.
func TestImportPathVarsDoNotCollide(t *testing.T) {
	doc, warnings := importDoc(t, `{
	  "openapi":"3.0.3","info":{"title":"D","version":"1"},
	  "servers":[{"url":"https://x"}],
	  "paths":{
	    "/usuarios/{id}":{"get":{"summary":"U","parameters":[{"name":"id","in":"path","required":true,"description":"id do usuário","schema":{"type":"integer"},"example":7}]}},
	    "/pedidos/{id}":{"get":{"summary":"P","parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"string"},"example":"abc"}]}},
	    "/semdecl/{coisa}":{"get":{"summary":"S"}},
	    "/arquivos/{nome}.json":{"get":{"summary":"J","parameters":[{"name":"nome","in":"path","schema":{"type":"string","default":"rel"}}]}},
	    "/v{versao}/x":{"get":{"summary":"V","parameters":[{"name":"versao","in":"path","example":2}]}}
	  }}`)

	u, p := find(t, doc.Items, "U"), find(t, doc.Items, "P")
	if u.URL != "{{baseUrl}}/usuarios/:id" || len(u.PathVariables) != 1 ||
		u.PathVariables[0].Value != "7" || u.PathVariables[0].Description != "id do usuário" {
		t.Errorf("U = %q %+v", u.URL, u.PathVariables)
	}
	if len(p.PathVariables) != 1 || p.PathVariables[0].Value != "abc" {
		t.Errorf("P = %+v", p.PathVariables)
	}

	// Um {coisa} sem parâmetro declarado vira variável de caminho vazia, com aviso.
	s := find(t, doc.Items, "S")
	if s.URL != "{{baseUrl}}/semdecl/:coisa" || len(s.PathVariables) != 1 || s.PathVariables[0].Key != "coisa" {
		t.Errorf("S = %q %+v", s.URL, s.PathVariables)
	}
	if _, ok := warningWithCode(warnings, CodePathVariableEmpty, "S"); !ok {
		t.Errorf("avisos = %+v", warnings)
	}

	// O nome vai até o ponto, como no Postman.
	if j := find(t, doc.Items, "J"); j.URL != "{{baseUrl}}/arquivos/:nome.json" || j.PathVariables[0].Value != "rel" {
		t.Errorf("J = %q %+v", j.URL, j.PathVariables)
	}

	// No meio de um trecho, continua sendo variável da coleção.
	if v := find(t, doc.Items, "V"); v.URL != "{{baseUrl}}/v{{versao}}/x" || len(v.PathVariables) != 0 {
		t.Errorf("V = %q %+v", v.URL, v.PathVariables)
	}
	if ver, _ := findVar(doc.Variables, "versao"); ver != "2" {
		t.Errorf("versao = %q", ver)
	}
}

// Preserva descrição da operação e exemplos de resposta.
func TestImportDescriptionAndResponseExamples(t *testing.T) {
	doc, _ := importDoc(t, `{
	  "openapi":"3.0.3","info":{"title":"D","version":"1"},
	  "servers":[{"url":"https://x"}],
	  "components":{"examples":{"Ana":{"summary":"Pessoa Ana","value":{"nome":"Ana"}}},
	    "responses":{"NaoAchou":{"description":"não achou","content":{"application/problem+json":{"example":{"title":"nf"}}}}}},
	  "paths":{
	    "/usuarios":{"description":"Do caminho.","get":{"summary":"U","description":"Lista os usuários.",
	        "responses":{
	          "200":{"description":"ok","content":{"application/json":{
	              "examples":{"um":{"value":{"id":7}},"ana":{"$ref":"#/components/examples/Ana"},"fora":{"externalValue":"https://x/e.json"}}}}},
	          "404":{"$ref":"#/components/responses/NaoAchou"},
	          "5XX":{"description":"falhou","content":{"text/plain":{"example":"erro"}}}}},
	      "post":{"summary":"Criar"}}
	  }}`)
	u := find(t, doc.Items, "U")
	if u.Description != "Lista os usuários." {
		t.Errorf("descrição = %q", u.Description)
	}
	if c := find(t, doc.Items, "Criar"); c.Description != "Do caminho." {
		t.Errorf("sem descrição própria, vale a do caminho: %q", c.Description)
	}

	if len(u.Examples) != 4 {
		t.Fatalf("exemplos = %+v", u.Examples)
	}
	want := []struct {
		name   string
		status int
		body   string
		lang   string
	}{
		{"um", 200, `"id": 7`, "json"},
		{"Pessoa Ana", 200, `"nome": "Ana"`, "json"},
		{"404 não achou", 404, `"title": "nf"`, "json"},
		{"5XX falhou", 500, "erro", "text"},
	}
	for i, exp := range want {
		e := u.Examples[i]
		if e.Name != exp.name || e.Status != exp.status || !strings.Contains(e.Body, exp.body) || e.Language != exp.lang ||
			e.Method != "GET" || e.URL != "{{baseUrl}}/usuarios" || e.ID != "" {
			t.Errorf("exemplo %d = %+v", i, e)
		}
	}
	if ct, ok := findKV(u.Examples[2].Headers, "Content-Type"); !ok || ct.Value != "application/problem+json" {
		t.Errorf("headers = %+v", u.Examples[2].Headers)
	}

	// Swagger 2.0: examples por tipo de mídia na resposta.
	doc, _ = importDoc(t, `{"swagger":"2.0","info":{"title":"X"},"host":"x","paths":{"/c":{"get":{"summary":"C",
	  "responses":{"200":{"description":"ok","examples":{"application/json":[{"id":1}]}}}}}}}`)
	if ex := find(t, doc.Items, "C").Examples; len(ex) != 1 || ex[0].Status != 200 || !strings.Contains(ex[0].Body, `"id": 1`) {
		t.Errorf("exemplos = %+v", ex)
	}
}

// Cadeia de schemas com $ref não pode amplificar o corpo sem limite.
func TestImportExampleHasBudget(t *testing.T) {
	var schemas []string
	for i := range 7 {
		props := make([]string, 0, 10)
		for j := range 10 {
			if i == 6 {
				props = append(props, fmt.Sprintf(`"p%d":{"type":"string"}`, j))
			} else {
				props = append(props, fmt.Sprintf(`"p%d":{"$ref":"#/components/schemas/S%d"}`, j, i+1))
			}
		}
		schemas = append(schemas, fmt.Sprintf(`"S%d":{"type":"object","properties":{%s}}`, i, strings.Join(props, ",")))
	}
	var ops []string
	for i := range 50 {
		ops = append(ops, fmt.Sprintf(`"/r%d":{"post":{"summary":"R%d","requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/S0"}}}}}}`, i, i))
	}
	raw := fmt.Sprintf(`{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],"components":{"schemas":{%s}},"paths":{%s}}`,
		strings.Join(schemas, ","), strings.Join(ops, ","))

	start := time.Now()
	doc, warnings := importDoc(t, raw)
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("a importação levou %v", d)
	}
	total := 0
	for _, n := range doc.Items {
		if !json.Valid([]byte(n.Body.Raw)) {
			t.Fatalf("o corpo cortado tem de continuar sendo JSON válido: %.200s", n.Body.Raw)
		}
		total += len(n.Body.Raw)
	}
	t.Logf("50 corpos somam %d bytes; o primeiro tem %d", total, len(find(t, doc.Items, "R0").Body.Raw))
	// 50 corpos de no máximo bodyBudget nós: poucos MB, e não 1,4 GB (50 × 27 MB).
	if total > 4<<20 {
		t.Errorf("os corpos somam %d bytes", total)
	}
	if _, ok := warningWithCode(warnings, CodeBodyExampleTruncated, "R0"); !ok {
		t.Errorf("o corte deveria ser avisado: %v", warningCodes(warnings))
	}
	if n := find(t, doc.Items, "R0"); len(n.Body.Raw) > 64<<10 {
		t.Errorf("um corpo tem %d bytes", len(n.Body.Raw))
	}
}

// Exemplos grandes referenciados via $ref também consomem o orçamento total.
func TestImportBudgetAppliesToDocumentExamples(t *testing.T) {
	large := strings.Repeat("x", 100<<10)
	var ops []string
	for i := range 400 {
		ops = append(ops, fmt.Sprintf(`"/r%d":{"get":{"summary":"R%d","parameters":[{"$ref":"#/components/parameters/P"}]}}`, i, i))
	}
	raw := fmt.Sprintf(`{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],
	  "components":{"parameters":{"P":{"name":"p","in":"query","example":%q}}},"paths":{%s}}`, large, strings.Join(ops, ","))
	doc, warnings := importDoc(t, raw)
	total := 0
	for _, n := range doc.Items {
		total += len(n.Query[0].Value)
	}
	if total > 10<<20 || total == 0 {
		t.Errorf("os valores somam %d bytes", total)
	}
	if len(warnings) == 0 || warnings[0].Code != CodeBodyExampleTruncated || warnings[0].Path != "" {
		t.Errorf("avisos = %+v", warnings)
	}
}

// Um schema pequeno, referenciado em muitas operações, é gerado igual em
// todas, sem corte: a memória por $ref não pode mudar o resultado.
func TestImportRefMemoDoesNotAlterBody(t *testing.T) {
	doc, warnings := importDoc(t, `{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],
	  "components":{"schemas":{"P":{"type":"object","properties":{"a":{"type":"string"},"b":{"$ref":"#/components/schemas/Q"}}},
	    "Q":{"type":"object","properties":{"c":{"type":"integer"}}}}},
	  "paths":{"/1":{"post":{"summary":"1","requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/P"}}}}}},
	           "/2":{"post":{"summary":"2","requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/P"}}}}}}}}`)
	one, two := find(t, doc.Items, "1").Body.Raw, find(t, doc.Items, "2").Body.Raw
	if one != two || !strings.Contains(one, `"c": 0`) {
		t.Errorf("corpos:\n%s\n%s", one, two)
	}
	if len(warnings) != 0 {
		t.Errorf("avisos = %+v", warnings)
	}
}

// Suporte a examples por $ref, readOnly, const e examples (OpenAPI 3.1).
func TestImportExamplesByRefAndSchemaKeywords(t *testing.T) {
	doc, _ := importDoc(t, `{
	  "openapi":"3.1.0","info":{"title":"T","version":"1"},
	  "servers":[{"url":"https://x"}],
	  "components":{
	    "examples":{"Novo":{"value":{"nome":"Ana"}}},
	    "schemas":{"Pessoa":{"type":"object","required":["nome"],"properties":{
	       "zid":{"type":"string","format":"uuid","readOnly":true},
	       "nome":{"type":["string","null"],"examples":["Bia"]},
	       "tipo":{"const":"pf"},
	       "idade":{"type":"integer","minimum":18}}}}},
	  "paths":{"/pessoas":{"post":{"summary":"Criar",
	    "parameters":[{"name":"filtro","in":"query","content":{"application/json":{"schema":{"type":"object"},"example":{"a":1}}}},
	                  {"name":"ids","in":"query","schema":{"type":"array","items":{"type":"integer"}},"example":[1,2]},
	                  {"name":"cores","in":"query","style":"pipeDelimited","explode":false,"example":["a","b"]}],
	    "requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Pessoa"},"examples":{"novo":{"$ref":"#/components/examples/Novo"}}}}}},
	   "put":{"summary":"Trocar","requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Pessoa"}}}}}}}}`)

	create := find(t, doc.Items, "Criar")
	if !strings.Contains(create.Body.Raw, `"nome": "Ana"`) {
		t.Errorf("o exemplo por $ref deveria ter sido seguido:\n%s", create.Body.Raw)
	}
	if f, _ := findKV(create.Query, "filtro"); f.Value != `{"a":1}` {
		t.Errorf("parâmetro com content = %+v", f)
	}
	var ids []string
	for _, q := range create.Query {
		if q.Key == "ids" {
			ids = append(ids, q.Value)
		}
	}
	if strings.Join(ids, ",") != "1,2" || len(ids) != 2 {
		t.Errorf("a lista em query deveria explodir em uma linha por item: %v", ids)
	}
	if c, _ := findKV(create.Query, "cores"); c.Value != "a|b" {
		t.Errorf("pipeDelimited = %+v", c)
	}

	replace := find(t, doc.Items, "Trocar").Body.Raw
	var body map[string]any
	if err := json.Unmarshal([]byte(replace), &body); err != nil {
		t.Fatal(err)
	}
	if _, has := body["zid"]; has {
		t.Errorf("readOnly não entra no corpo de envio: %v", body)
	}
	if body["nome"] != "Bia" || body["tipo"] != "pf" || body["idade"] != float64(0) {
		t.Errorf("corpo = %v", body)
	}
}

// requestBody com vários tipos: um vira o corpo, os outros entram no aviso.
func TestImportMultipleBodyTypesWarns(t *testing.T) {
	doc, warnings := importDoc(t, `{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],
	  "paths":{"/x":{"post":{"summary":"X","requestBody":{"content":{
	    "application/xml":{"example":"<a/>"},"application/json":{"example":{"a":1}},"text/csv":{"example":"a,b"}}}}}}}`)
	if b := find(t, doc.Items, "X").Body; b.RawType != "json" {
		t.Errorf("corpo = %+v", b)
	}
	w, ok := warningWithCode(warnings, CodeBodyContentTypes, "X")
	if !ok || !strings.Contains(w.Message, "application/xml, text/csv") {
		t.Errorf("avisos = %+v", warnings)
	}
}

// Esquemas de segurança mapeiam para auth; sem credencial criada, não há aviso dela.
func TestImportSecuritySchemes(t *testing.T) {
	doc, warnings := importDoc(t, `{
	  "openapi":"3.1.0","info":{"title":"T"},"servers":[{"url":"https://x"}],
	  "components":{"securitySchemes":{
	    "oauth":{"type":"oauth2","flows":{
	      "authorizationCode":{"authorizationUrl":"https://x/auth","tokenUrl":"https://x/token","refreshUrl":"https://x/refresh","scopes":{"ler":"Ler"}},
	      "clientCredentials":{"tokenUrl":"https://x/token","scopes":{}}}},
	    "dig":{"type":"http","scheme":"digest"},
	    "mtls":{"type":"mutualTLS"},
	    "oidc":{"type":"openIdConnect","openIdConnectUrl":"https://x/.well-known/openid-configuration"}}},
	  "security":[{"oauth":["ler","escrever"]}],
	  "paths":{"/a":{
	    "get":{"summary":"A"},
	    "post":{"summary":"B","security":[{"dig":[]}]},
	    "put":{"summary":"C","security":[{"mtls":[]}]},
	    "patch":{"summary":"D","security":[{"oidc":["openid"]}]},
	    "delete":{"summary":"E","security":[{"dig":[],"oauth":[]}]}}}}`)

	a := doc.Auth
	if a == nil || a.Type != collection.AuthOAuth2 || a.Param("grant_type") != "authorization_code" ||
		a.Param("authUrl") != "https://x/auth" || a.Param("accessTokenUrl") != "https://x/token" ||
		a.Param("refreshTokenUrl") != "https://x/refresh" || a.Param("scope") != "ler escrever" ||
		a.Param("clientId") != "{{oauth_clientId}}" {
		t.Errorf("auth da coleção = %+v", a)
	}
	if find(t, doc.Items, "A").Auth.Type != collection.AuthInherit {
		t.Error("A deveria herdar")
	}
	if b := find(t, doc.Items, "B").Auth; b.Type != collection.AuthDigest || b.Username != "{{dig_usuario}}" {
		t.Errorf("digest = %+v", b)
	}
	if c := find(t, doc.Items, "C").Auth; c.Type != collection.AuthNone {
		t.Errorf("mutualTLS = %+v", c)
	}
	if d := find(t, doc.Items, "D").Auth; d.Type != collection.AuthOAuth2 || d.Param("scope") != "openid" {
		t.Errorf("openIdConnect = %+v", d)
	}
	for _, code := range []string{CodeCredentialsEmpty, CodeOAuthFlows, CodeOAuthUnsupported} {
		if !strings.Contains(strings.Join(warningCodes(warnings), " "), code) {
			t.Errorf("faltou o aviso %s: %v", code, warningCodes(warnings))
		}
	}
	if _, ok := warningWithCode(warnings, CodeSecurityPartial, "E"); !ok {
		t.Errorf("a exigência de dois esquemas juntos deveria ser avisada: %+v", warnings)
	}

	// Só mutualTLS: nenhuma variável de credencial, então nenhum aviso dela.
	_, warnings = importDoc(t, `{"openapi":"3.1.0","info":{"title":"T"},"servers":[{"url":"https://x"}],
	  "components":{"securitySchemes":{"mtls":{"type":"mutualTLS"}}},"security":[{"mtls":[]}],"paths":{"/a":{"get":{}}}}`)
	if got := warningCodes(warnings); len(got) != 1 || got[0] != CodeOAuthUnsupported {
		t.Errorf("avisos = %v", got)
	}

	// Swagger 2.0: flow e as URLs soltas no esquema.
	doc, _ = importDoc(t, `{"swagger":"2.0","info":{"title":"T"},"host":"x",
	  "securityDefinitions":{"o":{"type":"oauth2","flow":"application","tokenUrl":"https://x/token"}},
	  "security":[{"o":[]}],"paths":{"/a":{"get":{}}}}`)
	if doc.Auth.Param("grant_type") != "client_credentials" || doc.Auth.Param("accessTokenUrl") != "https://x/token" {
		t.Errorf("auth = %+v", doc.Auth)
	}
}

// Documento hostil: âncoras que se multiplicam e aninhamento sem fim terminam
// em erro, rápido, em vez de esgotar a memória ou a pilha.
func TestImportRejectsHostileDocument(t *testing.T) {
	laughs := "a: &a [\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\"]\n"
	prev := "a"
	for _, letter := range []string{"b", "c", "d", "e", "f", "g", "h", "i"} {
		laughs += fmt.Sprintf("%s: &%s [*%s,*%s,*%s,*%s,*%s,*%s,*%s,*%s,*%s]\n", letter, letter,
			prev, prev, prev, prev, prev, prev, prev, prev, prev)
		prev = letter
	}
	laughs += "openapi: 3.0.0\npaths:\n  /x:\n    get: {}\n"
	deep := `{"openapi":"3.0.0","paths":{"/x":{"get":{}}},"x":` + strings.Repeat("[", MaxNesting+10) + strings.Repeat("]", MaxNesting+10) + "}"

	for name, raw := range map[string]string{"âncoras": laughs, "aninhamento": deep} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			if _, _, err := Import([]byte(raw)); err == nil {
				t.Error("deveria recusar")
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("levou %v", d)
			}
		})
	}
}

// FuzzImport: nenhum documento derruba o leitor de OpenAPI, e o que ele aceita
// só tem nós de tipo conhecido e avisos com código.
func FuzzImport(f *testing.F) {
	for _, seed := range []string{
		`{"openapi":"3.0.0","info":{"title":"T"},"paths":{"/x/{id}":{"get":{"parameters":[{"name":"id","in":"path"}]}}}}`,
		"swagger: 2.0\nbasePath: /v1\npaths:\n  /a:\n    post:\n      parameters: [{name: b, in: body, schema: {$ref: '#/definitions/A'}}]\ndefinitions:\n  A: {properties: {a: {$ref: '#/definitions/A'}}}\n",
		`{"openapi":"3.1.0","paths":{"/a":{"get":{"responses":{"200":{"content":{"application/json":{"examples":{"x":{"$ref":"#/paths"}}}}}}}}}}`,
		`{"openapi":"3","components":{"securitySchemes":{"o":{"type":"oauth2","flows":{"implicit":{}}}}},"security":[{"o":["a"]}],"paths":{"/{a}.{b}/v{c}":{"get":{"tags":"t"}}}}`,
		"openapi: 3.0.0\nx: &a {b: 1}\npaths:\n  /a:\n    <<: *a\n    get: {summary: 1.0}\n",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		doc, warnings, err := Import(raw)
		if err != nil {
			return
		}
		if warnings == nil {
			t.Fatal("avisos nil")
		}
		for _, w := range warnings {
			if w.Code == "" || w.Message == "" {
				t.Fatalf("aviso sem código ou frase: %+v", w)
			}
		}
		var check func([]portable.Node)
		check = func(nodes []portable.Node) {
			for _, n := range nodes {
				if n.Type != portable.TypeFolder && n.Type != portable.TypeRequest {
					t.Fatalf("nó de tipo %q", n.Type)
				}
				check(n.Children)
			}
		}
		check(doc.Items)
	})
}
