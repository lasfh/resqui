package dto

import (
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Detection é a resposta de POST /api/import/detect.
type Detection struct {
	Kind portable.Kind `json:"kind"`
	// Name é o nome que o próprio arquivo declara, para a interface confirmar o
	// que vai entrar antes de entrar.
	Name string `json:"name,omitempty"`
	// Message só vem no que não tem por onde entrar (formato v1 do Postman,
	// arquivo não reconhecido): é a frase do importer, que diz o que fazer.
	Message string `json:"message,omitempty"`
}

// CurlImport é a resposta de POST /api/import/curl: um rascunho, sem id nem
// coleção — quem chama decide onde ele mora.
type CurlImport struct {
	Request collection.Request `json:"request"`
	// Warnings dizem o que do comando não coube (arquivo local, opção sem
	// equivalente). Nunca citam valores, e nunca vêm nulos.
	Warnings []string `json:"warnings"`
}

// EnvironmentImport é a resposta de POST /api/collections/{id}/environments/import.
type EnvironmentImport struct {
	Environment *environment.Environment `json:"environment"`
	// Warnings e WarningDetails seguem a forma da importação de coleção: as
	// frases e os mesmos avisos com código.
	Warnings       []string           `json:"warnings"`
	WarningDetails []portable.Warning `json:"warningDetails"`
}

// GlobalsReport é o relato de POST /api/globals/import: o que a mesclagem fez
// com cada chave e o que a leitura do arquivo avisou.
type GlobalsReport struct {
	shared.MergeReport
	Warnings       []string           `json:"warnings"`
	WarningDetails []portable.Warning `json:"warningDetails"`
}

// GlobalsImport é a resposta de POST /api/globals/import.
type GlobalsImport struct {
	Globals environment.Globals `json:"globals"`
	Report  GlobalsReport       `json:"report"`
}

// ImportResult é o retorno da importação: além da coleção criada, informa de
// onde ela veio e o que do arquivo original não coube no modelo do resqui.
type ImportResult struct {
	Collection *collection.Collection `json:"collection"`
	// Source é "resqui", "postman" ou "openapi".
	Source   string `json:"source"`
	Folders  int    `json:"folders"`
	Requests int    `json:"requests"`
	// Warnings são só as frases, que a interface e o MCP já mostram;
	// WarningDetails são os mesmos avisos, na mesma ordem, com código e
	// caminho do item.
	Warnings       []string           `json:"warnings"`
	WarningDetails []portable.Warning `json:"warningDetails"`
}
