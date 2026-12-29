package openapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
)

func TestOperationKeyStripsParamNames(t *testing.T) {
	cases := []struct{ method, path, want string }{
		{"get", "/pets", "GET /pets"},
		{"get", "/pets/{id}", "GET /pets/{}"},
		{"Delete", "/lojas/{loja}/pets/{petId}", "DELETE /lojas/{}/pets/{}"},
		{"get", "/arquivos/{nome}.json", "GET /arquivos/{}.json"},
		{"get", "/{a}{b}", "GET /{}{}"},
		// Chave sem fecho não é parâmetro: fica como está.
		{"get", "/aberta/{x", "GET /aberta/{x"},
		{"get", "/", "GET /"},
	}
	for _, tc := range cases {
		if got := OperationKey(tc.method, tc.path); got != tc.want {
			t.Errorf("OperationKey(%q, %q) = %q, quer %q", tc.method, tc.path, got, tc.want)
		}
	}
}

// Cada requisição convertida leva a chave da operação; duas operações com a
// mesma chave (o que o OpenAPI proíbe, mas aparece) ficam com chaves
// distintas, na ordem do documento.
func TestImportAssignsOperationKeyToEachRequest(t *testing.T) {
	doc := `{"openapi": "3.0.0", "info": {"title": "x", "version": "1"}, "paths": {
	  "/pets/{id}": {"get": {"tags": ["pets"], "summary": "um"}, "put": {"summary": "troca"}},
	  "/pets/{petId}": {"get": {"tags": ["pets"], "summary": "gêmea"}}
	}}`
	col, _, err := Import([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	var walk func([]portable.Node)
	walk = func(nodes []portable.Node) {
		for _, n := range nodes {
			if n.Type == portable.TypeRequest {
				keys[n.Name] = n.SourceKey
			}
			walk(n.Children)
		}
	}
	walk(col.Items)
	want := map[string]string{"um": "GET /pets/{}", "troca": "PUT /pets/{}", "gêmea": "GET /pets/{} #2"}
	for name, key := range want {
		if keys[name] != key {
			t.Errorf("%s = %q, quer %q", name, keys[name], key)
		}
	}
	// A chave não sai na árvore portátil serializada.
	b, _ := json.Marshal(col)
	if strings.Contains(string(b), "/pets/{}") || strings.Contains(strings.ToLower(string(b)), "sourcekey") {
		t.Errorf("a chave da operação saiu no JSON portátil: %s", b)
	}
}

// A operação ou o caminho que não se lê no documento — não é objeto, ou é um
// $ref para outro arquivo — é reconhecido pela chave, com o sufixo " #n" e
// com os nomes dos parâmetros apagados; a operação legível não.
func TestUnreadableOperationsMatchesUnreadable(t *testing.T) {
	doc := `{"openapi": "3.0.0", "info": {"title": "x", "version": "1"}, "paths": {
	  "/pets/{id}": {"get": null, "put": {"summary": "troca"}},
	  "/lojas/{loja}": 5,
	  "/externo": {"$ref": "outro.yaml#/paths/x"},
	  "/com espaco": null,
	  "/ok": {"get": {"summary": "ok"}}
	}}`
	_, warnings, err := Import([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	isUnreadable := UnreadableOperations(warnings)
	if isUnreadable == nil {
		t.Fatal("nenhuma operação ilegível reconhecida")
	}
	cases := map[string]bool{
		"GET /pets/{}":        true,
		"GET /pets/{} #2":     true,
		"PUT /pets/{}":        false,
		"GET /lojas/{}":       true,
		"DELETE /lojas/{}":    true,
		"GET /externo":        true,
		"POST /com espaco":    true,
		"GET /ok":             false,
		"GET /pets":           false,
		"GET /lojas/{}/itens": false,
	}
	for key, want := range cases {
		if got := isUnreadable(key); got != want {
			t.Errorf("%q = %v, quer %v", key, got, want)
		}
	}

	_, warnings, err = Import([]byte(`{"openapi": "3.0.0", "info": {"title": "x", "version": "1"}, "paths": {"/ok": {"get": {}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if UnreadableOperations(warnings) != nil {
		t.Error("documento todo legível devolveu um conferente")
	}
}
