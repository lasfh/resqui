// Package openai implementa o cliente da API da OpenAI no Resqui e é o único
// pacote que importa github.com/openai/openai-go/v4. O SDK é sempre montado
// manualmente sem defaults de ambiente, sobre o cliente HTTP remoto de
// internal/adapter/outbound/llm/aihttp; nenhum erro bruto do SDK vaza daqui
// (ele guarda a requisição com o Authorization).
//
// Principais garantias:
//   - Credencial: chave salva no Resqui (keyring do SO com fallback no
//     SQLite) ou OPENAI_API_KEY via Getenv injetado. OPENAI_BASE_URL,
//     OPENAI_ORG_ID, OPENAI_PROJECT_ID, OPENAI_ADMIN_KEY,
//     OPENAI_WEBHOOK_SECRET e OPENAI_CUSTOM_HEADERS são ignoradas. Proxy de
//     ambiente é respeitado.
//   - Destino fixo em https://api.openai.com/v1/, salvo Config.TestBaseURL em
//     loopback; redirecionamentos são recusados.
//   - Lista de modelos (GET /v1/models, sob demanda) filtrada por nome; janela
//     obtida da tabela estática de modelos conhecidos, sem rede.
//   - Geração em streaming via POST /v1/responses com store: false e
//     strict: true explícitos, prompt de sistema como mensagem developer e
//     fallback automático sem resumo/raciocínio em caso de 400 antes do fluxo.
//
// A chave e o contexto da coleção nunca entram em logs nem em erros. Os testes
// usam apenas httptest e nunca leem credenciais do ambiente.
package openai
