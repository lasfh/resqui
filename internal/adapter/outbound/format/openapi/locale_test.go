package openapi

import (
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// Os avisos da importação saem em português no Message, como sempre, e no
// idioma pedido por portable.Localize — os do documento, os de um item e os
// de um esquema de segurança, inclusive no plural.
func TestImportWarningsLocalized(t *testing.T) {
	doc := []byte(`{
		"openapi": "3.0.3",
		"info": {"title": "T", "version": "1"},
		"components": {"securitySchemes": {"mtls": {"type": "mutualTLS"}}},
		"security": [{"mtls": []}],
		"webhooks": {"a": {}, "b": {}},
		"paths": {"/u/{id}": {"get": {"summary": "Buscar", "parameters": [{"name": "id", "in": "path", "required": true}]}}}
	}`)
	_, ws, err := Import(doc)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		code string
		want map[i18n.Locale]string
	}{
		{CodeServerMissing, map[i18n.Locale]string{
			i18n.PtBR: "O documento não informa o servidor da API: defina {{baseUrl}} nas variáveis da coleção ou em um ambiente.",
			i18n.En:   "The document does not state the API server: set {{baseUrl}} in the collection variables or in an environment.",
			i18n.Es:   "El documento no indica el servidor de la API: define {{baseUrl}} en las variables de la colección o en un entorno.",
		}},
		{CodeWebhooksDropped, map[i18n.Locale]string{
			i18n.PtBR: "2 webhooks não foram importados: são chamadas que a API faz, e não que ela recebe.",
			i18n.En:   "2 webhooks were not imported: webhooks are calls the API makes, not calls it receives.",
			i18n.Es:   "No se importaron 2 webhooks: son llamadas que hace la API, no que recibe.",
		}},
		{CodeOAuthUnsupported, map[i18n.Locale]string{
			i18n.PtBR: "O esquema mtls exige certificado de cliente (mutualTLS), que a importação não configura.",
			i18n.En:   "The mtls scheme requires a client certificate (mutualTLS), which the import does not set up.",
			i18n.Es:   "El esquema mtls exige certificado de cliente (mutualTLS), que la importación no configura.",
		}},
		{CodePathVariableEmpty, map[i18n.Locale]string{
			i18n.PtBR: "A variável de caminho :id não tem exemplo no documento: preencha o valor nas variáveis de caminho da requisição antes de enviar.",
			i18n.En:   "The path variable :id has no example in the document: fill in the value in the request path variables before sending.",
			i18n.Es:   "La variable de ruta :id no tiene ejemplo en el documento: completa el valor en las variables de ruta de la solicitud antes de enviar.",
		}},
	}
	for _, tc := range cases {
		found := false
		for _, w := range ws {
			if w.Code != tc.code {
				continue
			}
			found = true
			if w.Message != tc.want[i18n.PtBR] {
				t.Errorf("%s: o português mudou: %q", tc.code, w.Message)
			}
			for l, want := range tc.want {
				if got := w.Localized(l).Message; got != want {
					t.Errorf("%s em %s:\n got %q\nquer %q", tc.code, l, got, want)
				}
			}
			break
		}
		if !found {
			t.Errorf("sem aviso %s em %+v", tc.code, ws)
		}
	}
	// A lista inteira traduzida mantém códigos e caminhos.
	for i, w := range portable.Localize(ws, i18n.En) {
		if w.Code != ws[i].Code || w.Path != ws[i].Path {
			t.Errorf("aviso %d mudou de código ou caminho: %+v", i, w)
		}
	}
}

// Os erros do documento continuam com o mesmo Error() e saem traduzidos.
func TestDocumentErrorsLocalized(t *testing.T) {
	_, _, err := Import([]byte(`{"openapi": "3.0.3", "info": {"title": "T"}, "paths": {}}`))
	if err == nil {
		t.Fatal("sem erro")
	}
	want := map[i18n.Locale]string{
		i18n.PtBR: `o documento OpenAPI não descreve nenhum caminho em "paths"`,
		i18n.En:   `the OpenAPI document does not describe any path in "paths"`,
		i18n.Es:   `el documento OpenAPI no describe ninguna ruta en "paths"`,
	}
	if err.Error() != want[i18n.PtBR] {
		t.Errorf("Error() mudou: %q", err)
	}
	for l, expected := range want {
		if got := i18n.Localize(err, l); got != expected {
			t.Errorf("%s: %q", l, got)
		}
	}
}

// A lista de campos inválidos de uma operação mistura nomes do documento, que
// não se traduzem, com a frase do Resqui para o parameters do caminho, que se
// traduz: o aviso sai inteiro no idioma pedido, e o português não muda.
func TestInvalidFieldsLocalized(t *testing.T) {
	_, ws, err := Import([]byte(`{
	  "openapi": "3.0.0", "info": {"title": "T"}, "servers": [{"url": "https://x"}],
	  "paths": {"/a": {"parameters": [{"in": "query"}], "get": {"summary": "A", "tags": {}, "parameters": [{"in": "query"}]}},
	            "/b": {"parameters": "x", "get": {"summary": "B"}}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[i18n.Locale]string{
		"A": {
			i18n.PtBR: "A operação GET /a tem campos com tipo inesperado (tags, parameters do caminho[0], parameters[0]), que foram ignorados.",
			i18n.En:   "The operation GET /a has fields with an unexpected type (tags, path-level parameters[0], parameters[0]), which were ignored.",
			i18n.Es:   "La operación GET /a tiene campos con tipo inesperado (tags, parameters de la ruta[0], parameters[0]), que se ignoraron.",
		},
		"B": {
			i18n.PtBR: "A operação GET /b tem campos com tipo inesperado (parameters do caminho), que foram ignorados.",
			i18n.En:   "The operation GET /b has fields with an unexpected type (path-level parameters), which were ignored.",
			i18n.Es:   "La operación GET /b tiene campos con tipo inesperado (parameters de la ruta), que se ignoraron.",
		},
	}
	seen := 0
	for _, w := range ws {
		if w.Code != CodeOperationFieldInvalid {
			continue
		}
		expected, ok := want[w.Path]
		if !ok {
			t.Fatalf("aviso inesperado: %+v", w)
		}
		seen++
		for l, text := range expected {
			if got := w.Localized(l).Message; got != text {
				t.Errorf("%s em %s:\n got %q\nquer %q", w.Path, l, got, text)
			}
		}
	}
	if seen != len(want) {
		t.Errorf("avisos de campo inválido = %d, quer %d: %+v", seen, len(want), ws)
	}
}
