package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/adapter/outbound/format/portable.
func init() {
	i18n.Register(i18n.En, map[string]string{
		"ler a coleção do Resqui: %w":         "read the Resqui collection: %w",
		"a coleção do arquivo não tem nome":   "the collection in the file has no name",
		"formato de arquivo desconhecido: %q": "unknown file format: %q",
		"o arquivo é de uma versão mais nova do Resqui (formato %s); atualize o Resqui para importá-lo": "the file is from a newer version of Resqui (format %s); update Resqui to import it",
		"a árvore do arquivo passa de %d níveis de pastas":                                              "the file tree exceeds %d folder levels",
		"tipo de item desconhecido em %q: %q":                                                           "unknown item type in %q: %q",
		"no mock %q: %w":                                                                                "in mock %q: %w",
		"Em %q, só os primeiros %d de %d exemplos foram guardados e %d corpo(s) de exemplo foram cortados em %d KiB.": "In %q, only the first %d of %d examples were kept; example bodies truncated to %[5]d KiB: %[4]d.",
		"Em %q, só os primeiros %d de %d exemplos foram guardados.":                                                   "In %q, only the first %d of %d examples were kept.",
		"Em %q, %d corpo(s) de exemplo foram cortados em %d KiB.":                                                     "In %q, example bodies truncated to %[3]d KiB: %[2]d.",
		"o arquivo não é um JSON nem um YAML válido":                                                                  "the file is not valid JSON or YAML",
		"o YAML não descreve um documento":                                                                            "the YAML does not describe a document",
		// Serviços em contêiner.
		"o arquivo traz %d serviços; uma coleção tem no máximo %d":                         "the file has %d services; a collection has at most %d",
		"no serviço %d do arquivo (%q): %w":                                                "in service %d of the file (%q): %w",
		"dois serviços do arquivo se chamam %q":                                            "two services in the file are named %q",
		"dois mocks do arquivo se chamam %q":                                               "two mocks in the file are named %q",
		"os serviços %q e %q do arquivo atendem o mesmo prefixo %q":                        "services %q and %q in the file serve the same prefix %q",
		"O serviço %q chegou desligado: confira o que ele roda e aprove-o antes de ligar.": "The service %q arrived turned off: check what it runs and approve it before turning it on.",
		"O serviço %q chegou desligado, com %d variável(is) secreta(s) sem valor: preencha-as, confira o que ele roda e aprove-o antes de ligar.": "The service %q arrived turned off, with %d secret variable(s) without a value: fill them in, check what it runs and approve it before turning it on.",
	})
	i18n.Register(i18n.Es, map[string]string{
		"ler a coleção do Resqui: %w":         "leer la colección de Resqui: %w",
		"a coleção do arquivo não tem nome":   "la colección del archivo no tiene nombre",
		"formato de arquivo desconhecido: %q": "formato de archivo desconocido: %q",
		"o arquivo é de uma versão mais nova do Resqui (formato %s); atualize o Resqui para importá-lo": "el archivo es de una versión más reciente de Resqui (formato %s); actualiza Resqui para importarlo",
		"a árvore do arquivo passa de %d níveis de pastas":                                              "el árbol del archivo supera los %d niveles de carpetas",
		"tipo de item desconhecido em %q: %q":                                                           "tipo de elemento desconocido en %q: %q",
		"no mock %q: %w":                                                                                "en el mock %q: %w",
		"Em %q, só os primeiros %d de %d exemplos foram guardados e %d corpo(s) de exemplo foram cortados em %d KiB.": "En %q, solo se guardaron los primeros %d de %d ejemplos; cuerpos de ejemplo truncados a %[5]d KiB: %[4]d.",
		"Em %q, só os primeiros %d de %d exemplos foram guardados.":                                                   "En %q, solo se guardaron los primeros %d de %d ejemplos.",
		"Em %q, %d corpo(s) de exemplo foram cortados em %d KiB.":                                                     "En %q, cuerpos de ejemplo truncados a %[3]d KiB: %[2]d.",
		"o arquivo não é um JSON nem um YAML válido":                                                                  "el archivo no es un JSON ni un YAML válido",
		"o YAML não descreve um documento":                                                                            "el YAML no describe un documento",
		// Serviços em contêiner.
		"o arquivo traz %d serviços; uma coleção tem no máximo %d":                         "el archivo trae %d servicios; una colección tiene como máximo %d",
		"no serviço %d do arquivo (%q): %w":                                                "en el servicio %d del archivo (%q): %w",
		"dois serviços do arquivo se chamam %q":                                            "dos servicios del archivo se llaman %q",
		"dois mocks do arquivo se chamam %q":                                               "dos mocks del archivo se llaman %q",
		"os serviços %q e %q do arquivo atendem o mesmo prefixo %q":                        "los servicios %q y %q del archivo atienden el mismo prefijo %q",
		"O serviço %q chegou desligado: confira o que ele roda e aprove-o antes de ligar.": "El servicio %q llegó apagado: revisa lo que ejecuta y apruébalo antes de encenderlo.",
		"O serviço %q chegou desligado, com %d variável(is) secreta(s) sem valor: preencha-as, confira o que ele roda e aprove-o antes de ligar.": "El servicio %q llegó apagado, con %d variable(s) secreta(s) sin valor: complétalas, revisa lo que ejecuta y apruébalo antes de encenderlo.",
	})
}
