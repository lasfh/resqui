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

// Testes adversariais: documentos montados para testar limites de tempo, pilha
// e memória na importação.

// timedImport falha o teste quando a importação passa do tempo dado.
func timedImport(t *testing.T, limit time.Duration, raw string) (portable.Collection, []portable.Warning, error) {
	t.Helper()
	if raceEnabled {
		limit *= 4
	}
	start := time.Now()
	doc, warnings, err := Import([]byte(raw))
	if d := time.Since(start); d > limit {
		t.Errorf("a importação levou %v (limite %v)", d, limit)
	}
	return doc, warnings, err
}

func TestImportCyclicSchemasTerminate(t *testing.T) {
	body := func(ref string) string {
		return fmt.Sprintf(`{"post":{"summary":%q,"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/%s"}}}}}}`, ref, ref)
	}
	raw := `{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],
	  "components":{"schemas":{
	    "RefA":{"$ref":"#/components/schemas/RefB"},
	    "RefB":{"$ref":"#/components/schemas/RefA"},
	    "Proprio":{"$ref":"#/components/schemas/Proprio"},
	    "AllOf":{"allOf":[{"$ref":"#/components/schemas/AllOf"},{"type":"object","properties":{"x":{"type":"string"}}}]},
	    "OneOf":{"oneOf":[{"$ref":"#/components/schemas/OneOf"}]},
	    "Lista":{"type":"array","items":{"$ref":"#/components/schemas/Lista"}},
	    "Arvore":{"type":"object","properties":{"nome":{"type":"string"},"filhos":{"type":"array","items":{"$ref":"#/components/schemas/Arvore"}},
	      "pai":{"$ref":"#/components/schemas/Arvore"}}},
	    "Mutuo1":{"type":"object","properties":{"m2":{"$ref":"#/components/schemas/Mutuo2"}}},
	    "Mutuo2":{"type":"object","properties":{"m1":{"$ref":"#/components/schemas/Mutuo1"}}},
	    "Raiz":{"$ref":"#"}}},
	  "paths":{` + strings.Join([]string{
		`"/a":` + body("RefA"), `"/p":` + body("Proprio"), `"/all":` + body("AllOf"),
		`"/one":` + body("OneOf"), `"/l":` + body("Lista"), `"/arv":` + body("Arvore"),
		`"/m":` + body("Mutuo1"), `"/r":` + body("Raiz"),
	}, ",") + `}}`

	doc, _, err := timedImport(t, 2*time.Second, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range doc.Items {
		if n.Body.Raw != "" && !json.Valid([]byte(n.Body.Raw)) {
			t.Errorf("%s: corpo inválido:\n%s", n.Name, n.Body.Raw)
		}
		if len(n.Body.Raw) > 64<<10 {
			t.Errorf("%s: corpo de %d bytes", n.Name, len(n.Body.Raw))
		}
	}
	if b := find(t, doc.Items, "AllOf").Body.Raw; !strings.Contains(b, `"x"`) {
		t.Errorf("o allOf recursivo deveria manter a parte que não é ciclo:\n%s", b)
	}
	if b := find(t, doc.Items, "Arvore").Body.Raw; !strings.Contains(b, `"nome"`) {
		t.Errorf("a árvore deveria trazer o primeiro nível:\n%s", b)
	}
}

// Parâmetros, respostas, path items e exemplos que apontam para si mesmos.
func TestImportCyclicRefsOutsideSchema(t *testing.T) {
	raw := `{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],
	  "components":{
	    "parameters":{"P":{"$ref":"#/components/parameters/P"}},
	    "responses":{"R":{"$ref":"#/components/responses/R"}},
	    "examples":{"E":{"$ref":"#/components/examples/E"}},
	    "requestBodies":{"B":{"$ref":"#/components/requestBodies/B"}}},
	  "paths":{
	    "/eu":{"$ref":"#/paths/~1eu"},
	    "/x":{"get":{"summary":"X","parameters":[{"$ref":"#/components/parameters/P"}],
	      "requestBody":{"$ref":"#/components/requestBodies/B"},
	      "responses":{"200":{"$ref":"#/components/responses/R"},
	        "201":{"description":"ok","content":{"application/json":{"examples":{"e":{"$ref":"#/components/examples/E"}}}}}}}}}}`
	doc, warnings, err := timedImport(t, time.Second, raw)
	if err != nil {
		t.Fatal(err)
	}
	x := find(t, doc.Items, "X")
	if len(x.Query) != 0 || len(x.Examples) != 0 || x.Body.Mode != collection.BodyNone {
		t.Errorf("X = %+v", x)
	}
	if _, ok := warningWithCode(warnings, CodeOperationInvalid, "/eu"); !ok {
		t.Errorf("o caminho que aponta para si deveria ser avisado: %+v", warnings)
	}
	if _, ok := warningWithCode(warnings, CodeOperationFieldInvalid, "X"); !ok {
		t.Errorf("o parâmetro que não leva a lugar nenhum deveria ser avisado: %+v", warnings)
	}
}

// Cem mil caminhos, cada um com um corpo do mesmo schema largo: o orçamento
// total segura o tamanho, e a importação termina em poucos segundos.
func TestImportManyPaths(t *testing.T) {
	if testing.Short() {
		t.Skip("documento grande")
	}
	var props []string
	for i := range 40 {
		props = append(props, fmt.Sprintf(`"campo%d":{"type":"string","example":"%s"}`, i, strings.Repeat("v", 40)))
	}
	var b strings.Builder
	fmt.Fprintf(&b, `{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],"components":{"schemas":{"S":{"type":"object","properties":{%s}}}},"paths":{`, strings.Join(props, ","))
	const total = 100_000
	for i := range total {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"/r%d/{id}":{"post":{"tags":["t%d"],"parameters":[{"name":"id","in":"path","example":%d}],"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/S"}}}}}}`, i, i%50, i)
	}
	b.WriteString("}}")

	doc, warnings, err := timedImport(t, 30*time.Second, b.String())
	if err != nil {
		t.Fatal(err)
	}
	folders, reqs := portable.CountNodes(doc.Items)
	if folders != 50 || reqs != total {
		t.Errorf("pastas = %d, requisições = %d", folders, reqs)
	}
	totalBytes := 0
	for _, p := range doc.Items {
		for _, n := range p.Children {
			totalBytes += len(n.Body.Raw)
		}
	}
	t.Logf("%d corpos somam %d bytes, %d avisos", total, totalBytes, len(warnings))
	if totalBytes > 64<<20 {
		t.Errorf("os corpos somam %d bytes", totalBytes)
	}
	if len(warnings) == 0 || warnings[0].Code != CodeBodyExampleTruncated || !strings.Contains(warnings[0].Message, "requisições foram afetadas") {
		t.Fatalf("o esgotamento do orçamento deveria abrir os avisos: %+v", warnings[:min(5, len(warnings))])
	}
	// Depois do esgotamento, os itens entram na conta do aviso do documento, e
	// não um por um: cem mil frases na resposta não ajudam ninguém.
	if len(warnings) > 100 {
		t.Errorf("%d avisos; os primeiros: %v", len(warnings), warningCodes(warnings[:10]))
	}
	// O valor curto do parâmetro não depende do orçamento: o id continua lá
	// até na última requisição, e não há aviso falso de "sem exemplo".
	last := doc.Items[len(doc.Items)-1].Children
	if pv := last[len(last)-1].PathVariables; len(pv) != 1 || pv[0].Value == "" {
		t.Errorf("variáveis de caminho da última = %+v", pv)
	}
	for _, w := range warnings {
		if w.Code == CodePathVariableEmpty {
			t.Fatalf("aviso falso de variável sem exemplo: %+v", w)
		}
	}
}

// Um valor longo que o orçamento cortou não é "falta de exemplo": a variável
// de caminho fica vazia sem o aviso de que o documento não trazia valor.
func TestImportTruncatedValueNotReportedAsMissingExample(t *testing.T) {
	large := strings.Repeat("x", 100<<10)
	var ops []string
	for i := range 200 {
		ops = append(ops, fmt.Sprintf(`"/r%d/{id}/v{versao}":{"get":{"summary":"R%d","parameters":[{"$ref":"#/components/parameters/Id"},{"name":"versao","in":"path","example":%q}]}}`, i, i, large))
	}
	raw := `{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],
	  "components":{"parameters":{"Id":{"name":"id","in":"path","example":"` + large + `"}}},"paths":{` + strings.Join(ops, ",") + `}}`
	doc, warnings := importDoc(t, raw)
	for _, w := range warnings {
		if w.Code == CodePathVariableEmpty {
			t.Fatalf("aviso falso de variável sem exemplo: %+v", w)
		}
	}
	if warnings[0].Code != CodeBodyExampleTruncated {
		t.Errorf("avisos = %v", warningCodes(warnings))
	}
	if r := find(t, doc.Items, "R199"); len(r.PathVariables) != 1 || r.PathVariables[0].Value != "" {
		t.Errorf("R199 = %+v", r.PathVariables)
	}
	if _, ok := findVar(doc.Variables, "versao"); !ok {
		t.Errorf("a variável da coleção deveria existir, mesmo vazia: %+v", doc.Variables)
	}
}

// Exemplo literal muito aninhado, citado em muitas operações: o custo é
// contado sem estourar a pilha, e o JSON escrito continua válido.
func TestImportDeepLiteralExample(t *testing.T) {
	deep := strings.Repeat(`{"a":`, MaxNesting-20) + "1" + strings.Repeat("}", MaxNesting-20)
	var ops []string
	for i := range 200 {
		ops = append(ops, fmt.Sprintf(`"/r%d":{"post":{"summary":"R%d","requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/F"}}}}}}`, i, i))
	}
	raw := `{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],"components":{"schemas":{"F":{"type":"object","example":` + deep + `}}},"paths":{` + strings.Join(ops, ",") + `}}`
	doc, _, err := timedImport(t, 5*time.Second, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range doc.Items {
		if n.Body.Raw != "" && !json.Valid([]byte(n.Body.Raw)) {
			t.Fatalf("%s: corpo inválido", n.Name)
		}
	}
}

// YAML hostil: âncora que se contém, aninhamento em bloco e em fluxo.
func TestImportHostileYAML(t *testing.T) {
	block := "openapi: 3.0.0\npaths:\n  /x:\n    get: {}\nx:\n"
	for i := range MaxNesting + 10 {
		block += strings.Repeat(" ", 2*(i+1)) + "- \n"
	}
	cases := map[string]string{
		"âncora que se contém":  "openapi: 3.0.0\npaths:\n  /x: &a\n    get: {summary: *a}\n",
		"aninhamento em bloco":  block,
		"aninhamento em fluxo":  "openapi: 3.0.0\npaths: {/x: {get: {}}}\nx: " + strings.Repeat("[", 100_000) + strings.Repeat("]", 100_000) + "\n",
		"chave de mescla de si": "openapi: 3.0.0\nbase: &b {<<: *b}\npaths: {/x: {get: {}}}\n",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			// O resultado pode ser erro ou não; o que conta é terminar, rápido.
			timedImport(t, 2*time.Second, raw)
		})
	}
}

// Valores YAML que o JSON não escreve — infinito, NaN — ficam como o texto
// escrito, e o documento continua importando.
func TestImportYAMLWithInfinity(t *testing.T) {
	doc, _ := importDoc(t, "openapi: 3.0.0\ninfo: {title: T}\nservers: [{url: 'https://x'}]\npaths:\n  /a:\n    post:\n      summary: A\n      parameters: [{name: q, in: query, schema: {type: number, maximum: .inf, default: .nan}}]\n      requestBody:\n        content:\n          application/json:\n            schema: {type: object, properties: {n: {type: number, example: -.inf}}}\n")
	a := find(t, doc.Items, "A")
	if q, _ := findKV(a.Query, "q"); q.Value != ".nan" {
		t.Errorf("q = %+v", q)
	}
	if !json.Valid([]byte(a.Body.Raw)) {
		t.Errorf("corpo inválido:\n%s", a.Body.Raw)
	}
}

// Api key em cookie como esquema da coleção: a autenticação da coleção não tem
// onde levá-la, então o cookie vai em cada requisição que herda.
func TestImportCollectionCookieAPIKeyGoesOnRequest(t *testing.T) {
	doc, warnings := importDoc(t, `{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],
	  "components":{"securitySchemes":{"sessao":{"type":"apiKey","in":"cookie","name":"SID"}}},
	  "security":[{"sessao":[]}],
	  "paths":{"/a":{"get":{"summary":"A"},"post":{"summary":"Aberta","security":[]}}}}`)
	a := find(t, doc.Items, "A")
	if a.Auth.Type != collection.AuthInherit {
		t.Errorf("auth = %+v", a.Auth)
	}
	if c, ok := findKV(a.Cookies, "SID"); !ok || c.Value != "{{apiKey}}" {
		t.Errorf("cookies = %+v", a.Cookies)
	}
	if open := find(t, doc.Items, "Aberta"); len(open.Cookies) != 0 {
		t.Errorf("a operação aberta não leva a credencial: %+v", open.Cookies)
	}
	if _, ok := warningWithCode(warnings, CodeCredentialsEmpty, ""); !ok {
		t.Errorf("avisos = %+v", warnings)
	}
}

// Variável de servidor chamada baseUrl não pode virar {{baseUrl}} dentro do
// próprio {{baseUrl}}.
func TestImportServerVarNamedBaseUrl(t *testing.T) {
	doc, warnings := importDoc(t, `{"openapi":"3.0.0","info":{"title":"T"},
	  "servers":[{"url":"{baseUrl}/v1","variables":{"baseUrl":{"default":"https://api.x"}}}],
	  "paths":{"/a":{"get":{"summary":"A"}}}}`)
	if base, _ := findVar(doc.Variables, "baseUrl"); base != "https://api.x/v1" {
		t.Errorf("baseUrl = %q", base)
	}
	if len(warnings) != 0 {
		t.Errorf("avisos = %+v", warnings)
	}
}

// A regra de path variable do Postman: o segmento começa com ':' e o nome vai
// até o primeiro '.'. O que o OpenAPI escreve fora dessa forma continua como
// variável da coleção, e nunca vira um ':' que o Postman leria diferente.
func TestImportPathVarsFollowPostmanRule(t *testing.T) {
	cases := []struct {
		path, url string
		vars      []string
	}{
		{"/u/{id}", "{{baseUrl}}/u/:id", []string{"id"}},
		{"/u/{id}.json", "{{baseUrl}}/u/:id.json", []string{"id"}},
		{"/u/{id}.{formato}", "{{baseUrl}}/u/:id.{{formato}}", []string{"id"}},
		{"/u/{ id }", "{{baseUrl}}/u/:id", []string{"id"}},
		{"/u/{user-id}/x", "{{baseUrl}}/u/:user-id/x", []string{"user-id"}},
		{"/u/a{id}", "{{baseUrl}}/u/a{{id}}", nil},
		{"/u/{a}{b}", "{{baseUrl}}/u/{{a}}{{b}}", nil},
		{"/v1/{nome}:cancelar", "{{baseUrl}}/v1/{{nome}}:cancelar", nil},
		{"/u/{id}/{id}", "{{baseUrl}}/u/:id/:id", []string{"id"}},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			raw := fmt.Sprintf(`{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],"paths":{%q:{"get":{"summary":"R"}}}}`, tc.path)
			doc, _ := importDoc(t, raw)
			r := find(t, doc.Items, "R")
			if r.URL != tc.url {
				t.Errorf("url = %q, quer %q", r.URL, tc.url)
			}
			var keys []string
			for _, pv := range r.PathVariables {
				keys = append(keys, pv.Key)
			}
			if strings.Join(keys, ",") != strings.Join(tc.vars, ",") {
				t.Errorf("variáveis = %v, quer %v", keys, tc.vars)
			}
		})
	}
}

// Campos de formulário seguem a ordem do schema (3.x) ou formData (2.0).
func TestImportFormFieldsPreserveDocumentOrder(t *testing.T) {
	fieldKeys := func(fields []collection.BodyField) string {
		var out []string
		for _, f := range fields {
			out = append(out, f.Key)
		}
		return strings.Join(out, ",")
	}
	doc, _ := importDoc(t, `{"openapi":"3.0.0","info":{"title":"T"},"servers":[{"url":"https://x"}],
	  "paths":{"/f":{"post":{"summary":"F","requestBody":{"content":{"application/x-www-form-urlencoded":{"schema":{
	    "type":"object","properties":{"zeta":{"type":"string"},"alfa":{"type":"string"},"meio":{"type":"integer"}}}}}}}}}}`)
	if got := fieldKeys(find(t, doc.Items, "F").Body.Fields); got != "zeta,alfa,meio" {
		t.Errorf("campos = %s", got)
	}
	doc, _ = importDoc(t, `{"swagger":"2.0","info":{"title":"T"},"host":"x","paths":{"/f":{"post":{"summary":"F","consumes":["multipart/form-data"],
	  "parameters":[{"name":"zeta","in":"formData","type":"string"},{"name":"arquivo","in":"formData","type":"file"},{"name":"alfa","in":"formData","type":"string"}]}}}}`)
	f := find(t, doc.Items, "F").Body
	if got := fieldKeys(f.Fields); got != "zeta,arquivo,alfa" || f.Mode != collection.BodyMultipart {
		t.Errorf("campos = %s, modo = %s", got, f.Mode)
	}
}
