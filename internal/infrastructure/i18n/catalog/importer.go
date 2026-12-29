package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/adapter/outbound/format/importer.
func init() {
	i18n.Register(i18n.En, map[string]string{
		"importar o arquivo: falha interna do conversor: %v":       "import the file: internal converter error: %v",
		"o arquivo passa de %d MiB, o limite da importação":        "the file is over %d MiB, the import limit",
		"o arquivo está vazio":                                     "the file is empty",
		"o arquivo passa de %d níveis de aninhamento":              "the file exceeds %d nesting levels",
		"o arquivo não é um JSON válido: %w":                       "the file is not valid JSON: %w",
		"o arquivo não é um JSON válido (linha %d, coluna %d): %w": "the file is not valid JSON (line %d, column %d): %w",
		"este arquivo é um ambiente do Postman (%q), não uma coleção: importe-o dentro de uma coleção, na lista de ambientes dela":                   "this file is a Postman environment (%q), not a collection: import it inside a collection, in its list of environments",
		"este arquivo é um ambiente do Postman, não uma coleção: importe-o dentro de uma coleção, na lista de ambientes dela":                        "this file is a Postman environment, not a collection: import it inside a collection, in its list of environments",
		"este arquivo traz as variáveis globais do Postman, não uma coleção: importe-o nas variáveis globais":                                        "this file holds Postman global variables, not a collection: import it into the global variables",
		"esta é uma coleção no formato antigo (v1) do Postman (%q), que o Resqui não lê: no Postman, exporte-a novamente escolhendo Collection v2.1": "this is a collection in the old Postman format (v1) (%q), which Resqui does not read: in Postman, export it again choosing Collection v2.1",
		"esta é uma coleção no formato antigo (v1) do Postman, que o Resqui não lê: no Postman, exporte-a novamente escolhendo Collection v2.1":      "this is a collection in the old Postman format (v1), which Resqui does not read: in Postman, export it again choosing Collection v2.1",
		"isto é um comando cURL, não uma coleção: use a importação de cURL, que cria uma requisição a partir dele":                                   "this is a cURL command, not a collection: use the cURL import, which creates a request from it",
		"arquivo não reconhecido: esperava uma coleção do Resqui, um export do Postman (Collection v2.1) ou um documento OpenAPI/Swagger":            "unrecognized file: expected a Resqui collection, a Postman export (Collection v2.1) or an OpenAPI/Swagger document",
	})
	i18n.Register(i18n.Es, map[string]string{
		"importar o arquivo: falha interna do conversor: %v":       "importar el archivo: error interno del conversor: %v",
		"o arquivo passa de %d MiB, o limite da importação":        "el archivo supera los %d MiB, el límite de la importación",
		"o arquivo está vazio":                                     "el archivo está vacío",
		"o arquivo passa de %d níveis de aninhamento":              "el archivo supera los %d niveles de anidamiento",
		"o arquivo não é um JSON válido: %w":                       "el archivo no es un JSON válido: %w",
		"o arquivo não é um JSON válido (linha %d, coluna %d): %w": "el archivo no es un JSON válido (línea %d, columna %d): %w",
		"este arquivo é um ambiente do Postman (%q), não uma coleção: importe-o dentro de uma coleção, na lista de ambientes dela":                   "este archivo es un entorno de Postman (%q), no una colección: impórtalo dentro de una colección, en su lista de entornos",
		"este arquivo é um ambiente do Postman, não uma coleção: importe-o dentro de uma coleção, na lista de ambientes dela":                        "este archivo es un entorno de Postman, no una colección: impórtalo dentro de una colección, en su lista de entornos",
		"este arquivo traz as variáveis globais do Postman, não uma coleção: importe-o nas variáveis globais":                                        "este archivo contiene las variables globales de Postman, no una colección: impórtalo en las variables globales",
		"esta é uma coleção no formato antigo (v1) do Postman (%q), que o Resqui não lê: no Postman, exporte-a novamente escolhendo Collection v2.1": "esta es una colección en el formato antiguo (v1) de Postman (%q), que Resqui no lee: en Postman, vuelve a exportarla eligiendo Collection v2.1",
		"esta é uma coleção no formato antigo (v1) do Postman, que o Resqui não lê: no Postman, exporte-a novamente escolhendo Collection v2.1":      "esta es una colección en el formato antiguo (v1) de Postman, que Resqui no lee: en Postman, vuelve a exportarla eligiendo Collection v2.1",
		"isto é um comando cURL, não uma coleção: use a importação de cURL, que cria uma requisição a partir dele":                                   "esto es un comando cURL, no una colección: usa la importación de cURL, que crea una solicitud a partir de él",
		"arquivo não reconhecido: esperava uma coleção do Resqui, um export do Postman (Collection v2.1) ou um documento OpenAPI/Swagger":            "archivo no reconocido: se esperaba una colección de Resqui, una exportación de Postman (Collection v2.1) o un documento OpenAPI/Swagger",
	})
}
