package importer

import (
	"errors"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// As recusas e os erros de conteúdo continuam com o mesmo Error(), continuam
// reconhecidos pelo tipo e saem no idioma pedido por i18n.Localize — que é o
// que a API e a linha de comando chamam.
func TestRefusalsLocalized(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want map[i18n.Locale]string
	}{
		{"ambiente com nome", `{"name":"Dev","values":[],"_postman_variable_scope":"environment"}`, map[i18n.Locale]string{
			i18n.PtBR: `este arquivo é um ambiente do Postman ("Dev"), não uma coleção: importe-o dentro de uma coleção, na lista de ambientes dela`,
			i18n.En:   `this file is a Postman environment ("Dev"), not a collection: import it inside a collection, in its list of environments`,
			i18n.Es:   `este archivo es un entorno de Postman ("Dev"), no una colección: impórtalo dentro de una colección, en su lista de entornos`,
		}},
		{"globais", `{"values":[],"_postman_variable_scope":"globals"}`, map[i18n.Locale]string{
			i18n.PtBR: "este arquivo traz as variáveis globais do Postman, não uma coleção: importe-o nas variáveis globais",
			i18n.En:   "this file holds Postman global variables, not a collection: import it into the global variables",
			i18n.Es:   "este archivo contiene las variables globales de Postman, no una colección: impórtalo en las variables globales",
		}},
		{"cURL", `curl https://example.com`, map[i18n.Locale]string{
			i18n.PtBR: "isto é um comando cURL, não uma coleção: use a importação de cURL, que cria uma requisição a partir dele",
			i18n.En:   "this is a cURL command, not a collection: use the cURL import, which creates a request from it",
			i18n.Es:   "esto es un comando cURL, no una colección: usa la importación de cURL, que crea una solicitud a partir de él",
		}},
		{"vazio", "   ", map[i18n.Locale]string{
			i18n.PtBR: "o arquivo está vazio",
			i18n.En:   "the file is empty",
			i18n.Es:   "el archivo está vacío",
		}},
	}
	for _, tc := range cases {
		_, err := Load([]byte(tc.raw))
		if err == nil || !IsContentError(err) {
			t.Fatalf("%s: err = %v", tc.name, err)
		}
		if err.Error() != tc.want[i18n.PtBR] {
			t.Errorf("%s: Error() mudou: %q", tc.name, err.Error())
		}
		for l, want := range tc.want {
			if got := i18n.Localize(err, l); got != want {
				t.Errorf("%s em %s:\n got %q\nquer %q", tc.name, l, got, want)
			}
		}
	}

	_, err := Load([]byte(`{"name":"Dev","values":[],"_postman_variable_scope":"environment"}`))
	var refusalErr *NotCollectionError
	if !errors.As(err, &refusalErr) || refusalErr.Kind != portable.KindPostmanEnvironment {
		t.Errorf("a recusa perdeu o tipo: %#v", err)
	}
}

// Os avisos do resultado são do portable: saem no idioma pedido por
// portable.Localize, com o código e o caminho de sempre.
func TestResultWarningsLocalized(t *testing.T) {
	r, err := Load([]byte(`{"info":{"name":"C","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[42]}`))
	if err != nil {
		t.Fatal(err)
	}
	ws := portable.Localize(r.Warnings, i18n.Es)
	if len(ws) != 1 || ws[0].Code != "item.invalid" || ws[0].Path != "item 1" ||
		ws[0].Message != `En "item 1", el elemento no se pudo leer y se ignoró.` {
		t.Errorf("avisos = %+v", ws)
	}
	if r.Warnings[0].Message != `Em "item 1", o item não pôde ser lido e foi ignorado.` {
		t.Errorf("o português mudou: %q", r.Warnings[0].Message)
	}
}

// O que os conversores inventam e gravam — o nome da requisição e do exemplo
// sem nome, o da API sem título — sai no idioma de quem importa; o nome do
// arquivo continua vencendo o nome inventado, em todo idioma. LoadNamed é o
// pt-BR de sempre.
func TestGeneratedNamesUseImporterLocale(t *testing.T) {
	postman := []byte(`{"info": {"name": "C", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
		"item": [{"request": {"method": "GET", "url": "http://h.test/a"}, "response": [{"code": 200, "body": "x"}]}]}`)
	untitled := []byte("openapi: 3.0.0\npaths:\n  /a:\n    get: {}\n")
	want := map[i18n.Locale][3]string{
		i18n.PtBR: {"requisição sem nome", "Exemplo 1", "API sem nome"},
		i18n.En:   {"unnamed request", "Example 1", "Unnamed API"},
		i18n.Es:   {"solicitud sin nombre", "Ejemplo 1", "API sin nombre"},
	}
	for l, names := range want {
		r, err := LoadNamedLocalized(postman, "", l)
		if err != nil {
			t.Fatal(err)
		}
		req := r.Collection.Items[0]
		if req.Name != names[0] || len(req.Examples) != 1 || req.Examples[0].Name != names[1] {
			t.Errorf("%s: requisição %q, exemplos %+v; quer %q e %q", l, req.Name, req.Examples, names[0], names[1])
		}
		if r, err := LoadNamedLocalized(untitled, "", l); err != nil || r.Collection.Name != names[2] {
			t.Errorf("%s: API sem título = %q, err = %v; quer %q", l, r.Collection.Name, err, names[2])
		}
		if r, err := LoadNamedLocalized(untitled, "docs/pets.yaml", l); err != nil || r.Collection.Name != "pets" {
			t.Errorf("%s: com o nome do arquivo = %q, err = %v", l, r.Collection.Name, err)
		}
	}
	if r, _ := LoadNamed(postman, ""); r.Collection.Items[0].Name != "requisição sem nome" {
		t.Errorf("LoadNamed: %q", r.Collection.Items[0].Name)
	}
}
