package collection

import (
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type Collection struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Auth        Auth              `json:"auth"`
	Headers     []shared.KeyValue `json:"headers"` // headers aplicados a todas as requisições
	Variables   []shared.KeyValue `json:"variables"`
	// Options são as opções de execução da coleção, base para suas requisições.
	Options RunOptions `json:"options"`
	// Scripts rodam em volta de toda requisição da coleção, antes dos scripts
	// das pastas e da própria requisição.
	Scripts script.Scripts `json:"scripts"`
	// Origin vazia é coleção confiável criada/importada pela UI. OriginMCP
	// bloqueia scripts e variáveis globais até aprovação explícita pela UI,
	// evitando que um agente exfiltre globais. Não entra na exportação.
	Origin string `json:"origin,omitempty"`
	// Source vincula a coleção ao arquivo de origem (somente leitura: alterável
	// apenas pela sincronização ou ao desvincular). Não usa Origin por ter sido
	// criada a partir de um arquivo do próprio usuário.
	Source    *CollectionSource `json:"source,omitempty"`
	CreatedAt shared.Timestamp  `json:"createdAt"`
	UpdatedAt shared.Timestamp  `json:"updatedAt"`
}

// CollectionSource é o vínculo de uma coleção sincronizada com o arquivo de
// origem.
type CollectionSource struct {
	// Key é a identidade opaca que quem sincroniza dá ao arquivo (a extensão
	// usa a URI dele). É por ela que a próxima sincronização acha a coleção.
	Key string `json:"key"`
	// Path é só o rótulo para a tela ("api/petstore.openapi.yaml"): o
	// servidor nunca lê o arquivo, o conteúdo chega sempre no pedido.
	Path string `json:"path"`
	// SyncedAt é quando a última sincronização gravou o conteúdo do arquivo.
	// A que acha o mesmo conteúdo não o muda: ela não grava nada.
	SyncedAt shared.Timestamp `json:"syncedAt"`
	// Hash resume o conteúdo da última sincronização, para a seguinte saber
	// que nada mudou sem regravar nada. Fica no banco e não sai no JSON: é
	// detalhe de quem sincroniza, e não diz nada a quem lê a coleção.
	Hash string `json:"-"`
}

// Tetos da chave e do rótulo do vínculo de sincronização.
const (
	MaxSourceKeyBytes  = 2048
	MaxSourcePathBytes = 1024
)

// ReadOnly diz se a coleção é somente leitura (sincronizada com um arquivo).
func (c Collection) ReadOnly() bool { return c.Source != nil }

// OriginMCP marca a coleção criada por um agente pelo servidor MCP.
const OriginMCP = "mcp"

// Trusted diz se a coleção pode rodar scripts e resolver globais. Qualquer
// origem desconhecida é tratada como não confiável por segurança.
func (c Collection) Trusted() bool { return c.Origin == "" }
