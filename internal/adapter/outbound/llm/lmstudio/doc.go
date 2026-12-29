// Package lmstudio implementa o cliente HTTP do LM Studio local usando apenas
// a biblioteca padrão e o cliente local de internal/adapter/outbound/llm/aihttp.
//
// Principais garantias:
//   - Destino restrito a loopback (revalidado na configuração, na montagem da
//     URL e na discagem), sem proxy e sem seguir redirecionamento. Endereço de
//     loopback não garante dados apenas locais caso o LM Link esteja ativo.
//   - Credencial opcional salva no Resqui (keyring do SO com fallback no
//     SQLite); LM_API_TOKEN é ignorado. Sem token, usa not-needed. Trocar o
//     endereço apaga o token salvo para não enviá-lo a outro servidor.
//   - Lista de modelos e teste via GET /api/v1/models (LM Studio 0.4.0+), só
//     modelos de tipo llm, com a janela da instância carregada.
//   - Geração em streaming via POST /v1/chat/completions (único endpoint que
//     aplica json_schema strict), após confirmar que o modelo existe e é llm —
//     um ID inexistente recebe 200 de outro modelo. Respostas cuja soma de
//     entrada e saída exceda a janela da instância são recusadas como
//     truncated, pois o LM Studio descarta parte da conversa sem retornar erro.
//
// O token e o texto do raciocínio nunca entram em logs nem em mensagens de
// erro. O teste de integration_test.go roda contra um LM Studio local apenas
// quando RESQUI_TESTE_LMSTUDIO está definida.
package lmstudio
