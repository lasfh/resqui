// Package redact define a política de ocultação de segredos usada pelo MCP
// (internal/adapter/inbound/mcp) e pela geração de mocks com IA
// (internal/application/mockgen). Na dúvida, oculta.
//
//   - Por nome (redact.go, auth.go): oculta valores de chaves sensíveis,
//     preservando valores compostos apenas por {{referências}}.
//   - Por valor (redactor.go, collect.go): Redactor troca segredos conhecidos em
//     nove formas (cru, percent-encoding, base64, string JSON).
//   - Por forma (xml.go, text.go): regras adicionais usadas apenas pela geração
//     de mocks (XML, pares YAML/.ini/.env, headers em curl, esquemas de
//     Authorization e chaves Anthropic/OpenAI).
//
// O chamador escolhe a marca de substituição (MCP usa •••; mockgen usa Placeholder).
package redact
