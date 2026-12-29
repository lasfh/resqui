package collection

import "encoding/json"

// MaxContractBytes limita o tamanho do contrato de resposta guardado por
// requisição (128 KiB) para não inflar o banco em especificações gigantes.
const MaxContractBytes = 128 << 10

// ResponseContract descreve o contrato de resposta e o schema do corpo de
// requisição extraídos de uma operação OpenAPI 3.x ou Swagger 2.0.
type ResponseContract struct {
	Operation   string                      `json:"operation,omitempty"`
	Responses   map[string]ExpectedResponse `json:"responses,omitempty"`
	RequestBody *RequestBodyContract        `json:"requestBody,omitempty"`
}

// RequestBodyContract descreve o corpo esperado por uma operação OpenAPI 3.x
// ou Swagger 2.0 (descrição, obrigatoriedade e schemas/exemplos por media type).
type RequestBodyContract struct {
	Description  string                              `json:"description,omitempty"`
	Required     bool                                `json:"required,omitempty"`
	ContentTypes map[string]RequestMediaTypeContract `json:"contentTypes,omitempty"`
}

// RequestMediaTypeContract guarda o JSON Schema resolvido e eventuais exemplos
// declarados para um media type específico do corpo da requisição.
type RequestMediaTypeContract struct {
	Schema   json.RawMessage            `json:"schema,omitempty"`
	Example  json.RawMessage            `json:"example,omitempty"`
	Examples map[string]json.RawMessage `json:"examples,omitempty"`
}

// ExpectedResponse reúne os media types (com seus JSON Schemas já resolvidos)
// e headers obrigatórios esperados para um status HTTP.
type ExpectedResponse struct {
	ContentTypes    map[string]json.RawMessage `json:"contentTypes,omitempty"`
	RequiredHeaders []string                   `json:"requiredHeaders,omitempty"`
}

// HasData informa se o contrato guarda respostas ou especificação de corpo.
func (c *ResponseContract) HasData() bool {
	return c != nil && (len(c.Responses) > 0 || c.HasRequestBody())
}

// HasRequestBody informa se há ao menos um media type descrito para o corpo da requisição.
func (c *ResponseContract) HasRequestBody() bool {
	return c != nil && c.RequestBody != nil && len(c.RequestBody.ContentTypes) > 0
}
