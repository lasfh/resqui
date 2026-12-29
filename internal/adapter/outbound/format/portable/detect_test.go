package portable

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

// TestDetectClassifiesEachFormat verifica a classificação de cada formato
// aceito ou recusado como tipo próprio.
func TestDetectClassifiesEachFormat(t *testing.T) {
	postman, err := os.ReadFile("../postman/testdata/exemplo.postman_collection.json")
	if err != nil {
		t.Fatal(err)
	}
	swagger, err := os.ReadFile("../openapi/testdata/exemplo.swagger.json")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		raw      string
		kind     Kind
		declName string
	}{
		{"export do postman", string(postman), KindPostmanCollection, "Loja API"},
		{"postman só com schema antigo", `{"info":{"name":"X","schema":"https://schema.getpostman.com/json/collection/v2.0.0/collection.json"},"item":[]}`, KindPostmanCollection, "X"},
		{"postman com o host novo do schema", `{"info":{"name":"X","schema":"https://schema.postman.com/json/collection/v2.1.0/collection.json"}}`, KindPostmanCollection, "X"},
		{"postman sem schema nem id", `{"info":{"name":"X"},"item":[]}`, KindPostmanCollection, "X"},
		{"envelope da api do postman", `{"collection":{"info":{"name":"Embrulhada","_postman_id":"1"},"item":[]}}`, KindPostmanCollection, "Embrulhada"},
		{"postman v1 de verdade", `{"id":"x","name":"Velha","order":["1"],"requests":[{"id":"1"}]}`, KindPostmanCollectionV1, "Velha"},
		{"postman v1 com info", `{"info":{"name":"Velha","_postman_id":"x"},"requests":[{"id":"1"}]}`, KindPostmanCollectionV1, "Velha"},
		{"ambiente do postman", `{"id":"e","name":"Produção","values":[{"key":"host","value":"x"}],"_postman_variable_scope":"environment"}`, KindPostmanEnvironment, "Produção"},
		{"ambiente antigo sem escopo", `{"name":"Dev","values":[{"key":"host","value":"x"}]}`, KindPostmanEnvironment, "Dev"},
		{"envelope de ambiente", `{"environment":{"name":"Prod","values":[{"key":"a","value":"1"}]}}`, KindPostmanEnvironment, "Prod"},
		{"globais do postman", `{"id":"g","name":"Globals","values":[],"_postman_variable_scope":"globals"}`, KindPostmanGlobals, "Globals"},
		{"swagger 2.0", string(swagger), KindOpenAPI, ""},
		{"openapi 3", `{"openapi":"3.1.0","info":{"title":"Loja"},"paths":{"/x":{}}}`, KindOpenAPI, "Loja"},
		{"openapi sem paths", `{"openapi":"3.0.0"}`, KindUnknown, ""},
		{"openapi em yaml com versão numérica", "swagger: 2.0\ninfo:\n  title: Y\npaths: {}\n", KindOpenAPI, "Y"},
		{"openapi em yaml com infinito", "openapi: 3.0.0\ninfo: {title: I}\npaths: {/a: {get: {parameters: [{schema: {maximum: .inf, default: .nan}}]}}}\n", KindOpenAPI, "I"},
		{"resqui versão 2", `{"format":"resqui/collection@2","name":"R","items":[]}`, KindResqui, "R"},
		{"resqui versão 1", `{"format":"resqui/collection@1","name":"R","items":[]}`, KindResqui, "R"},
		{"resqui de versão futura", `{"format":"resqui/collection@99","name":"R","items":[]}`, KindResqui, "R"},
		{"resqui antigo sem format", `{"name":"R","items":[]}`, KindResqui, "R"},
		{"format de outra ferramenta", `{"format":"outra/coisa","name":"R","items":[]}`, KindUnknown, ""},
		{"package.json", `{"name":"meu-pacote","version":"1.0.0","dependencies":{}}`, KindUnknown, ""},
		{"json qualquer", `{"foo":"bar"}`, KindUnknown, ""},
		{"objeto vazio", `{}`, KindUnknown, ""},
		{"lista no topo", `[1,2]`, KindUnknown, ""},
		{"texto no topo", `"oi"`, KindUnknown, ""},
		{"comando curl", "curl -X POST https://x.com -d '{}'", KindCurl, ""},
		{"curl com prompt e espaços", "  \n$ curl https://x.com", KindCurl, ""},
		{"curl em maiúsculas", "CURL https://x.com", KindCurl, ""},
		{"resqui com BOM", "\xEF\xBB\xBF" + `{"format":"resqui/collection@2","name":"B","items":[]}`, KindResqui, "B"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := Detect([]byte(tc.raw))
			if err != nil {
				t.Fatalf("Detect: %v", err)
			}
			if d.Kind != tc.kind {
				t.Errorf("kind = %q, quer %q", d.Kind, tc.kind)
			}
			if tc.declName != "" && d.Name != tc.declName {
				t.Errorf("nome = %q, quer %q", d.Name, tc.declName)
			}
			if d.Kind != KindCurl && d.Kind != KindUnknown && !json.Valid(d.Document) {
				t.Errorf("documento não é JSON: %q", d.Document)
			}
		})
	}
}

// TestDetectUnwrapsEnvelope garante que o conversor recebe a coleção de
// dentro do envelope da API do Postman, e não o envelope.
func TestDetectUnwrapsEnvelope(t *testing.T) {
	d, err := Detect([]byte(`{"collection":{"info":{"name":"E","_postman_id":"1"},"item":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(d.Document, &top); err != nil {
		t.Fatal(err)
	}
	if _, ok := top["info"]; !ok {
		t.Errorf("documento = %s, quer o conteúdo do envelope", d.Document)
	}
}

func TestDetectRejectsUnstructuredInput(t *testing.T) {
	for _, raw := range []string{"isto: [não é\nnem yaml nem json", "", "apenas texto solto"} {
		if _, err := Detect([]byte(raw)); !errors.Is(err, ErrNotStructured) {
			t.Errorf("Detect(%q) = %v, quer ErrNotStructured", raw, err)
		}
	}
}

func TestKindIsCollection(t *testing.T) {
	yes := []Kind{KindResqui, KindPostmanCollection, KindOpenAPI}
	no := []Kind{KindPostmanCollectionV1, KindPostmanEnvironment, KindPostmanGlobals, KindCurl, KindUnknown}
	for _, k := range yes {
		if !k.IsCollection() {
			t.Errorf("%q deveria ser coleção", k)
		}
	}
	for _, k := range no {
		if k.IsCollection() {
			t.Errorf("%q não deveria ser coleção", k)
		}
	}
}

// FuzzDetect: nenhum conteúdo derruba a detecção, e o documento devolvido,
// quando há, é sempre JSON.
func FuzzDetect(f *testing.F) {
	for _, seed := range []string{
		`{"format":"resqui/collection@2","name":"R","items":[]}`,
		`{"info":{"name":"X"},"item":[]}`,
		`{"collection":{"collection":{}}}`,
		`{"values":null,"_postman_variable_scope":"globals"}`,
		"openapi: 3.0.0\npaths: {}\n",
		"curl https://x",
		"\xEF\xBB\xBF[]",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		d, err := Detect(raw)
		if err != nil {
			return
		}
		if len(d.Document) > 0 && !json.Valid(d.Document) {
			t.Errorf("documento inválido para %q", raw)
		}
	})
}
