// Package mockgen monta o contexto enviado ao modelo na geração de mocks ou
// serviços com IA e valida a resposta recebida, sem acessar rede ou banco.
// Os provedores ficam em internal/adapter/outbound/llm/... via
// internal/application/llm.
//
// Build é o único construtor do bloco <collection_context> (mesmo texto para
// prévia e envio, com redação via internal/domain/redact). SystemPrompt e
// ServiceSystemPrompt são estáveis para preservar o cache de prompt;
// sync_test.go garante que os nomes de fluxo citados existem em
// internal/adapter/outbound/mockjs/preludio.js. Validate e Context.Validate
// tratam a saída do modelo como entrada não confiável.
package mockgen
