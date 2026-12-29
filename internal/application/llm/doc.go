// Package llm define os contratos compartilhados entre as rotas de IA e os
// provedores (Anthropic, OpenAI, LM Studio e Ollama), sem depender de SDKs ou
// rede: tipos de geração e erro, interface Provider, Router (que despacha
// usando a configuração lida uma única vez por pedido) e estimativa de tokens.
package llm
