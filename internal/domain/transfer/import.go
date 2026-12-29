// Package transfer define modelos de domínio para importação de coleções e sincronização de arquivos.
package transfer

import (
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Import é tudo o que uma importação grava. Os ponteiros e as listas são de
// quem chama, e o repositório os completa no lugar: depois de gravar, cada
// coleção, pasta, requisição, ambiente, mock, serviço e fluxo tem o id e as
// datas que ganhou — é o que a resposta ao cliente precisa. Se a gravação
// falha, nada foi para o banco, mas os ids já preenchidos ficam: descarte a
// importação inteira.
type Import struct {
	// Collection é a coleção a criar. Origin é gravada como veio: o MCP marca
	// a sua, a interface deixa vazia (confiável).
	Collection *collection.Collection
	// Environments e Mocks vão para a coleção nova; o id da coleção é
	// preenchido aqui. A posição de cada mock é a ordem na lista.
	Environments []environment.Environment
	Mocks        []mock.Mock
	// MockSeed é o estado inicial dos mocks com código da coleção, em JSON
	// (MockConfig.Seed). Vazio não grava configuração de mock nenhuma.
	MockSeed string
	// Services chegam sempre desligados e não aprovados por serem código de terceiros.
	Services []service.MockService
	// Items é a raiz da árvore, na ordem da tela.
	Items []ImportNode
	// Flows vêm depois da árvore, porque apontam para requisições dela.
	Flows []ImportFlow
}

// ImportNode é um nó da árvore importada: exatamente um de Folder e Request.
// Coleção, pai e posição são preenchidos aqui — a posição é o índice do nó
// entre os irmãos, o que preserva pastas e requisições intercaladas como no
// arquivo.
type ImportNode struct {
	Folder  *collection.Folder
	Request *collection.Request
	// Ref é como os passos de fluxo desta importação apontam para a
	// requisição — no formato portátil, o caminho "pasta/sub/nome". Quem chama
	// escolhe; o repositório só compara. Entre duas requisições com a mesma
	// Ref vale a primeira na ordem da árvore, para a mesma importação cair
	// sempre na mesma gêmea. Vazia, nenhum passo a alcança. Ignorada em pasta.
	Ref string
	// Children são os nós dentro da pasta, na ordem da tela.
	Children []ImportNode
}

// ImportFlow é um fluxo importado. Os passos vêm em Steps, e não em
// Flow.Steps (que é ignorado): o arquivo aponta a requisição por Ref, e o id
// dela só existe depois que a árvore foi gravada.
type ImportFlow struct {
	Flow  *flow.Flow
	Steps []ImportFlowStep
}

// ImportFlowStep é um passo de fluxo com a requisição apontada por Ref. O
// RequestID do passo embutido é preenchido aqui.
type ImportFlowStep struct {
	flow.FlowStep
	RequestRef string
}

// ImportResult conta o que a importação não conseguiu gravar como veio.
type ImportResult struct {
	// MissingSteps são os passos descartados porque nenhuma requisição da
	// árvore tinha a Ref deles. O fluxo é gravado sem eles, e quem importou
	// precisa saber que ele chegou incompleto, em vez de descobrir na primeira
	// execução.
	MissingSteps []MissingFlowStep
}

// MissingFlowStep é um passo descartado: o fluxo onde estava e a Ref que não
// achou requisição.
type MissingFlowStep struct {
	Flow       string
	RequestRef string
}
