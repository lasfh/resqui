package dto

import (
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// WSClientFrame é o que a interface manda pelo socket de controle.
type WSClientFrame struct {
	Type string `json:"type"` // start | send | end | close

	// start: a requisição a conectar, como no corpo de /run.
	Request       *collection.Request `json:"request"`
	CollectionID  string              `json:"collectionId"`
	EnvironmentID string              `json:"environmentId"`
	SaveHistory   *bool               `json:"saveHistory"`

	// send: o conteúdo a mandar para o servidor de destino.
	Data   string `json:"data"`
	Binary bool   `json:"binary"`

	// close: a despedida combinada.
	Code   int    `json:"code"`
	Reason string `json:"reason"`
}

// WSServerFrame é o que o resqui manda de volta para a interface.
type WSServerFrame struct {
	Type string `json:"type"` // open | message | closed | error
	// Response acompanha o `open` (o aperto de mão) e o `closed` (o resumo).
	Response *execution.Response  `json:"response,omitempty"`
	Message  *execution.WSMessage `json:"message,omitempty"`
	Error    string               `json:"error,omitempty"`
}
