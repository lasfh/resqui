package dto

import "github.com/lasfh/resqui/internal/domain/shared"

// VariablesPatchPayload é o corpo de PATCH .../variables (coleção, ambiente e globais),
// que mescla apenas as chaves informadas em transação sem exigir reenvio da lista inteira.
type VariablesPatchPayload struct {
	Variables []shared.VariablePatch `json:"variables"`
}

// VariablesMergeResponse devolve como a lista ficou e o que mudou em cada chave.
type VariablesMergeResponse struct {
	Name      string            `json:"name"`
	Variables []shared.KeyValue `json:"variables"`
	shared.MergeReport
}
