package handler

import (
	"net/http"
	"strings"
)

// ClientHeader identifica chamadas que não vêm da interface web.
// Não é uma credencial (o MCP usa o mesmo token da API): serve para o código
// das ferramentas MCP sinalizar sua origem ao serviço, que restringe ações
// sensíveis (como marcar coleções como não confiáveis).
const ClientHeader = "X-Resqui-Client"

// ClientMCP é o valor de ClientHeader nas chamadas do servidor MCP.
const ClientMCP = "mcp"

// IsMCPRequest informa se a requisição veio do servidor MCP, comparando o
// header sem diferenciar maiúsculas e ignorando espaços nas bordas.
func IsMCPRequest(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get(ClientHeader)), ClientMCP)
}
