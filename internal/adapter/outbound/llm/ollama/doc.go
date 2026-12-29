// Package ollama implementa o cliente HTTP do Ollama local pela API nativa
// (/api/*), usando apenas a biblioteca padrão e o cliente local de
// internal/adapter/outbound/llm/aihttp.
//
// Principais garantias:
//   - Destino restrito a loopback (revalidado na configuração, na montagem da
//     URL e na discagem), sem proxy e sem seguir redirecionamento. OLLAMA_HOST
//     e OLLAMA_API_KEY são ignorados.
//   - Credencial sempre not-needed; nenhum pedido envia Authorization.
//   - Lista de modelos (GET /api/tags, com /api/show quando faltam capacidades
//     ou janela e GET /api/ps para status de carregamento) e teste (GET
//     /api/version e conferência do modelo). Modelos da nuvem do Ollama
//     (remote_host preenchido ou sufixo cloud) aparecem desabilitados e são
//     recusados para não vazar o contexto da máquina.
//   - Geração em streaming via POST /api/chat (NDJSON), com schema em format,
//     truncate e shift sempre falsos e num_ctx em degraus — a API /v1 corta o
//     contexto em silêncio e não é usada.
//
// O texto do raciocínio (message.thinking) nunca vai para tela nem log (apenas
// a contagem). O teste de integração em integration_test.go só roda quando
// RESQUI_TESTE_OLLAMA está definida.
package ollama
