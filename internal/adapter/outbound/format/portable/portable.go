// Package portable define o formato de arquivo do Resqui (resqui/collection@N)
// e a árvore em memória usada pelos conversores (Postman, OpenAPI) antes da
// gravação. A árvore é aninhada e não carrega ids internos: na importação cada
// nó recebe id novo, preservando a ordem do array.
package portable

import (
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Version é a versão mais nova suportada. A 2 adicionou scripts, auth de pasta,
// path variables, GraphQL e novos tipos de auth; a 3 adicionou Services, para
// que leitores antigos recusem o arquivo em vez de descartar serviços em silêncio.
const Version = 3

// FormatPrefix é o começo de todo valor de format; o número depois do @ é a
// versão.
const FormatPrefix = "resqui/collection@"

// Format é o valor de format que a exportação escreve quando a coleção não tem
// serviço — e o que os conversores (Postman, OpenAPI) dão ao que produzem, que
// nunca tem. Ficar na 2 sem serviço é o que deixa um Resqui anterior continuar
// lendo o arquivo de quem atualizou: só a coleção que ele não saberia
// importar inteira sobe de versão.
const Format = "resqui/collection@2"

// FormatServices é o valor de format da coleção que leva serviços em
// contêiner: um Resqui anterior o recusa com "versão mais nova do Resqui", em
// vez de perder o serviço em silêncio.
const FormatServices = "resqui/collection@3"

// Tipos de nó da árvore. Um tipo só serve de pasta e de requisição, e este
// campo diz qual: é o que deixa a ordem entre os dois ser a do array.
const (
	TypeFolder  = "folder"
	TypeRequest = "request"
)

// Collection é o documento completo de exportação.
type Collection struct {
	Format      string            `json:"format"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Auth        *collection.Auth  `json:"auth,omitempty"`
	Headers     []shared.KeyValue `json:"headers,omitempty"`
	Variables   []shared.KeyValue `json:"variables,omitempty"`
	// Options são as opções de execução da coleção; ausentes, valem os padrões.
	Options *collection.RunOptions `json:"options,omitempty"`
	// Scripts da coleção, que rodam antes e depois de toda requisição dela.
	Scripts script.Scripts `json:"scripts,omitzero"`
	// Environments viajam com a coleção: sem eles o arquivo traria {{variáveis}}
	// que nada define do outro lado.
	Environments []Environment `json:"environments,omitempty"`
	// Mocks são as respostas prontas da coleção, e viajam com ela pelo mesmo
	// motivo: sem elas o servidor mock do outro lado não teria o que servir.
	Mocks []Mock `json:"mocks,omitempty"`
	// MockSeed é o estado inicial dos mocks com código (texto JSON de um
	// objeto). Viaja junto deles: sem ele, um GET do outro lado não acharia o
	// que o POST daqui encontra. Ausente quando a coleção não tem estado inicial.
	MockSeed string `json:"mockSeed,omitempty"`
	// Services são os serviços em contêiner da coleção. Só existem no
	// formato 3 (FormatServices); ausentes, o arquivo é idêntico ao formato 2.
	Services []Service `json:"services,omitempty"`
	// Flows são os caminhos encadeados da coleção. Também viajam com ela: um
	// fluxo é feito das requisições que estão logo abaixo, em Items.
	Flows []Flow `json:"flows,omitempty"`
	Items []Node `json:"items"`
}

// Node é uma pasta ou requisição no arquivo exportado. A hierarquia é
// aninhada, então o arquivo não depende dos ids internos do banco. Os campos
// que só valem para requisição ficam vazios numa pasta, e vice-versa.
type Node struct {
	Type        string            `json:"type"` // folder | request
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Headers     []shared.KeyValue `json:"headers,omitempty"`
	Method      string            `json:"method,omitempty"`
	URL         string            `json:"url,omitempty"`
	Query       []shared.KeyValue `json:"query,omitempty"`
	// PathVariables dão valor aos segmentos `:nome` da URL.
	PathVariables []shared.KeyValue `json:"pathVariables,omitempty"`
	Cookies       []shared.KeyValue `json:"cookies,omitempty"`
	Body          *collection.Body  `json:"body,omitempty"`
	// Auth vale para requisição e, desde a versão 2, para pasta. Ausente, é
	// inherit nas duas.
	Auth    *collection.Auth `json:"auth,omitempty"`
	Scripts script.Scripts   `json:"scripts,omitzero"`
	// Options só aparece quando a requisição sobrescreve alguma opção de execução.
	Options *collection.RequestOptions `json:"options,omitempty"`
	// Examples são as respostas guardadas com a requisição, sem id: o id é
	// interno, e do outro lado cada exemplo ganha um novo.
	Examples []collection.Example `json:"examples,omitempty"`
	Children []Node               `json:"children,omitempty"`
	// SourceKey identifica a operação de origem do conversor OpenAPI (ex.:
	// "GET /pets/{}") para sincronizar atualizações do mesmo arquivo. Fica fora
	// do JSON para não vazar vínculo local nem permitir casamento forjado.
	SourceKey string `json:"-"`
	// Contract guarda o contrato de resposta extraído do OpenAPI/Swagger.
	Contract *collection.ResponseContract `json:"contract,omitempty"`
}

// Flow é um fluxo no arquivo exportado. Os passos apontam para as requisições
// pelo caminho na árvore — "Auth/Login" —, e não pelo id: o arquivo não
// carrega ids internos, e do outro lado as requisições nascem com ids novos.
type Flow struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Steps       []FlowStep `json:"steps"`
}

// FlowStep é um passo de fluxo no arquivo exportado.
type FlowStep struct {
	// Request é o caminho da requisição dentro da coleção (ver RequestPaths).
	Request         string             `json:"request"`
	Name            string             `json:"name,omitempty"`
	Disabled        bool               `json:"disabled,omitempty"`
	ContinueOnError bool               `json:"continueOnError,omitempty"`
	DelayMS         int                `json:"delayMs,omitempty"`
	Captures        []flow.FlowCapture `json:"captures,omitempty"`
}

// Mock é um mock no arquivo exportado, sem os ids internos.
type Mock struct {
	Name        string            `json:"name"`
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	Status      int               `json:"status"`
	Headers     []shared.KeyValue `json:"headers,omitempty"`
	Body        string            `json:"body,omitempty"`
	ContentType string            `json:"contentType,omitempty"`
	DelayMS     int               `json:"delayMs,omitempty"`
	// Kind e Code são os do mock com código (mock.Mock); ausentes, é resposta fixa.
	Kind    string `json:"kind,omitempty"`
	Code    string `json:"code,omitempty"`
	Enabled bool   `json:"enabled"`
}

// Service é um serviço em contêiner no arquivo exportado: service.MockService
// sem ids, coleção, datas, posição, ligado e aprovado. A aprovação nunca viaja:
// ele sempre chega desligado e não aprovado (ToService). Tipo próprio para que
// mudanças no modelo interno não quebrem arquivos já exportados.
type Service struct {
	Name               string        `json:"name"`
	Mode               string        `json:"mode"`
	Preset             string        `json:"preset,omitempty"`
	Image              string        `json:"image,omitempty"`
	Dockerfile         string        `json:"dockerfile,omitempty"`
	Install            []string      `json:"install,omitempty"`
	Command            []string      `json:"command,omitempty"`
	OverrideEntrypoint bool          `json:"overrideEntrypoint,omitempty"`
	Port               int           `json:"port"`
	PathPrefix         string        `json:"pathPrefix"`
	StripPrefix        bool          `json:"stripPrefix,omitempty"`
	CORS               string        `json:"cors"`
	Workdir            string        `json:"workdir"`
	Env                []ServiceEnv  `json:"env,omitempty"`
	BuildNetwork       string        `json:"buildNetwork"`
	User               string        `json:"user,omitempty"`
	MemoryMiB          int           `json:"memoryMiB"`
	CPUs               float64       `json:"cpus"`
	ReadyTimeoutSec    int           `json:"readyTimeoutSec"`
	Files              []ServiceFile `json:"files,omitempty"`
}

// ServiceEnv é uma variável do serviço no arquivo. A secreta sai sem o valor:
// o arquivo é feito para ser passado adiante, e a senha do banco de quem
// exportou não pode ir junto. Do outro lado ela chega vazia, e a importação
// avisa (ServiceWarnings).
type ServiceEnv struct {
	Name   string `json:"name"`
	Value  string `json:"value,omitempty"`
	Secret bool   `json:"secret,omitempty"`
}

// ServiceFile é um arquivo do código do serviço no arquivo exportado, com o
// conteúdo inteiro (texto UTF-8).
type ServiceFile struct {
	Path       string `json:"path"`
	Content    string `json:"content"`
	Executable bool   `json:"executable,omitempty"`
}

// Environment é um ambiente no arquivo exportado, sem os ids internos.
type Environment struct {
	Name      string            `json:"name"`
	Variables []shared.KeyValue `json:"variables,omitempty"`
}

// CountNodes soma pastas e requisições de uma árvore portátil. É o número que
// a importação devolve, contado sobre o arquivo e não sobre o banco.
func CountNodes(items []Node) (folders, requests int) {
	for _, item := range items {
		if item.Type == TypeFolder {
			folders++
			f, r := CountNodes(item.Children)
			folders, requests = folders+f, requests+r
			continue
		}
		requests++
	}
	return folders, requests
}
