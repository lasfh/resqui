package transfer

import (
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
)

// SyncInput é tudo o que uma sincronização grava. Os nós de Items são do
// mesmo formato da importação; cada requisição traz a SourceKey da operação.
type SyncInput struct {
	// Key identifica o arquivo; PreviousKey, opcional, é a que ele tinha antes
	// de ser renomeado — achada uma coleção com ela, a chave dela passa a Key.
	Key, PreviousKey string
	// Path é o rótulo do arquivo para a tela.
	Path string
	// Hash resume o conteúdo: igual ao da última sincronização, nada é gravado.
	Hash string
	// Collection é a coleção que o documento descreve. Numa coleção que já
	// existe, só o nome, a descrição e a autenticação são do documento, e das
	// variáveis só entram as chaves que faltam; o resto (headers, scripts,
	// opções e os valores das variáveis) é da pessoa. Na criação, entra inteira.
	Collection collection.Collection
	// Environments entram só na criação, como na importação comum: depois são
	// da pessoa, e o documento não tem como dizer qual ambiente é qual.
	Environments []environment.Environment
	// Items é a raiz da árvore, na ordem do documento.
	Items []ImportNode
	// Unreadable diz se a operação de uma chave está no documento mas não se
	// lê nele (openapi.UnreadableOperations); nil quando todas se leem. Ela
	// não está em Items, e a requisição gravada com essa chave seria apagada
	// — perdendo o id por um documento que só está pela metade. Por isso a
	// sincronização inteira é recusada com ErrSourceOperationUnreadable, como
	// a de um documento ilegível. Uma operação ilegível que nunca foi gravada
	// (nova, ou de um caminho que aponta para outro arquivo) não recusa nada.
	Unreadable func(key string) bool
	// OnlyExisting proíbe a criação: sem coleção com Key nem com PreviousKey,
	// a sincronização é recusada com ErrSourceNotLinked e nada é gravado. É o
	// que a sincronização de fundo da extensão pede. Ela confere a lista antes
	// de mandar, mas entre a lista e o envio a pessoa pode apagar a coleção
	// pela tela, e sem esta recusa o envio a recriaria; a decisão fica na
	// mesma transação que procura a coleção, onde não há esse intervalo.
	OnlyExisting bool
}

// SyncResult conta o que a sincronização fez.
type SyncResult struct {
	// Collection é a coleção como ficou, com o vínculo.
	Collection *collection.Collection
	// Created diz que a coleção nasceu agora; Unchanged, que o conteúdo era o
	// da última sincronização e nada foi gravado.
	Created, Unchanged bool
	// RequestsUpdated conta só as requisições cujo conteúdo mudou de fato
	// (mudar de pasta conta; só a posição, não).
	RequestsAdded, RequestsUpdated, RequestsRemoved, RequestsTotal int
	FoldersAdded, FoldersRemoved, FoldersTotal                     int
	// VariablesAdded são as chaves que a coleção ganhou, na ordem do documento.
	VariablesAdded []string
	// OrphanFlowSteps são os fluxos que ficaram com passo apontando para uma
	// requisição que esta sincronização apagou. O passo não é mexido — o
	// fluxo é da pessoa, e ela decide —, mas precisa saber dele agora, e não
	// na próxima execução.
	OrphanFlowSteps []OrphanFlowSteps
}

// OrphanFlowSteps é um fluxo com passos órfãos e quantos são.
type OrphanFlowSteps struct {
	FlowID   string
	FlowName string
	Steps    int
}
