package dto

import "github.com/lasfh/resqui/internal/domain/collection"

// SyncRequest é o corpo de POST /api/collections/sync.
type SyncRequest struct {
	// Key identifica o arquivo (a extensão usa a URI dele); PreviousKey,
	// opcional, é a de antes de ele ser renomeado.
	Key         string `json:"key"`
	PreviousKey string `json:"previousKey"`
	// Path é o rótulo do arquivo para a tela.
	Path string `json:"path"`
	// Content é o documento, em JSON ou YAML.
	Content string `json:"content"`
	// Create em false proíbe criar a coleção: sem coleção com key nem com
	// previousKey, a resposta é 404 e nada é gravado. Ausente vale true. É o
	// que a extensão manda nas sincronizações que faz sozinha, para nunca
	// recriar a coleção que a pessoa apagou ou desvinculou (só o comando,
	// pedido por ela, cria).
	Create *bool `json:"create"`
}

// SyncResponse é a resposta de POST /api/collections/sync.
type SyncResponse struct {
	Collection      *collection.Collection `json:"collection"`
	Created         bool                   `json:"created"`
	Unchanged       bool                   `json:"unchanged"`
	Requests        RequestCounts          `json:"requests"`
	Folders         FolderCounts           `json:"folders"`
	VariablesAdded  []string               `json:"variablesAdded"`
	OrphanFlowSteps []OrphanFlowSteps      `json:"orphanFlowSteps"`
	// Warnings são os avisos da conversão, no idioma do pedido, como na
	// importação comum.
	Warnings []string `json:"warnings"`
}

// RequestCounts conta o que a sincronização fez com as requisições da
// coleção: as que entraram, as que mudaram de conteúdo, as que saíram e
// quantas ficaram.
type RequestCounts struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Removed int `json:"removed"`
	Total   int `json:"total"`
}

// FolderCounts conta o que a sincronização fez com as pastas da coleção:
// as que entraram, as que saíram e quantas ficaram.
type FolderCounts struct {
	Added   int `json:"added"`
	Removed int `json:"removed"`
	Total   int `json:"total"`
}

// OrphanFlowSteps é um fluxo que ficou com passos apontando para uma
// requisição que a sincronização apagou, e quantos são. O passo não é
// mexido: o fluxo é da pessoa, e a resposta só a avisa.
type OrphanFlowSteps struct {
	FlowID   string `json:"flowId"`
	FlowName string `json:"flowName"`
	Steps    int    `json:"steps"`
}
