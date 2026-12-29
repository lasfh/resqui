package dto

import (
	"encoding/json"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// FlowRunPayload é o corpo de POST /api/flows/{id}/run. É o RunPayload sem a
// requisição: quais requisições rodam já está escrito no fluxo.
type FlowRunPayload struct {
	EnvironmentID string `json:"environmentId"`
	// Options sobrepõe as configurações salvas em todos os passos, campo a
	// campo e só nesta execução. Fica cru pelo mesmo motivo do RunPayload.
	Options json.RawMessage `json:"options"`
	// SaveHistory desliga o registro dos passos no histórico. Um fluxo de dez
	// passos rendem dez execuções, e nem sempre se quer todas guardadas.
	SaveHistory *bool `json:"saveHistory"`
	// Variables semeia o fluxo: valem como capturadas antes do primeiro passo,
	// e por isso sobrepõem a coleção e o ambiente. Serve para rodar o mesmo
	// caminho com outro id sem editar o fluxo.
	Variables []shared.KeyValue `json:"variables"`
	// UntilStepID encerra o fluxo neste passo, que roda como qualquer outro.
	// É o "executar até aqui" de quem abriu no meio do caminho uma requisição
	// que só funciona depois do login: em vez de rodar o fluxo inteiro para
	// chegar nela, roda-se o pedaço que a alimenta.
	UntilStepID string `json:"untilStepId"`
	// Request substitui a requisição salva do passo em UntilStepID pelo que
	// veio no corpo. É o rascunho da aba aberta: o botão precisa mandar o que
	// está na tela, como o Enviar já faz, senão executaria outra coisa.
	Request *collection.Request `json:"request"`
	// SkipScripts roda todos os passos sem script nenhum, como o do RunPayload.
	SkipScripts bool `json:"skipScripts"`
}
