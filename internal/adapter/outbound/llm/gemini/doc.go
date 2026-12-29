// Package gemini implementa o cliente da API do Google Gemini no Resqui
// diretamente sobre net/http e internal/adapter/outbound/llm/aihttp, sem
// dependências externas.
//
// Principais garantias:
//   - Credencial: chave salva no Resqui (keyring do SO com fallback no
//     SQLite), GOOGLE_API_KEY ou GEMINI_API_KEY via Getenv injetado. A chave
//     vai apenas no header x-goog-api-key (nunca na query string ?key=).
//   - Destino fixo em https://generativelanguage.googleapis.com/v1beta, salvo
//     Config.TestBaseURL em loopback; redirecionamentos são recusados.
//   - Lista de modelos (GET /models, sob demanda) filtrada por nome e suporte
//     a generateContent, com paginação limitada; janela obtida do cache ou da
//     tabela estática de modelos conhecidos, sem rede.
//   - Geração em streaming via POST /models/{model}:streamGenerateContent?alt=sse
//     com responseJsonSchema preservando a ordem das chaves, prompt de sistema
//     em systemInstruction e fallback automático em 400 caso o modelo recuse
//     includeThoughts ou thinkingConfig.
//
// A chave, o raciocínio e o contexto da coleção nunca entram em logs nem em
// erros. Os testes usam apenas httptest e nunca leem credenciais do ambiente.
package gemini
