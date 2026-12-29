package dto

import "github.com/lasfh/resqui/internal/domain/shared"

// GlobalsPayload é o corpo do PUT das variáveis globais. UpdatedAt é aceito e
// ignorado: quem devolve o objeto que leu manda a data junto, e ela é do
// servidor.
type GlobalsPayload struct {
	Variables []shared.KeyValue `json:"variables"`
	UpdatedAt shared.Timestamp  `json:"updatedAt"`
}
