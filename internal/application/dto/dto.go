package dto

import "strings"

// PresentFields registra quais nomes de campos JSON de topo vieram no corpo da requisição.
type PresentFields map[string]bool

// Has informa se o nome do campo apareceu no corpo, sem diferenciar maiúsculas
// de minúsculas, de forma consistente com encoding/json.
func (p PresentFields) Has(name string) bool {
	if p[name] {
		return true
	}
	for k := range p {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

// ErrorResponse é o corpo JSON padrão de erro devolvido pela API.
type ErrorResponse struct {
	Error string `json:"error"`
}
