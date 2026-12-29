// Package claude implementa o cliente da API do Claude no Resqui e é o único
// pacote que importa github.com/anthropics/anthropic-sdk-go/v2. Nenhum tipo do
// SDK vaza daqui: os tipos de geração vêm de internal/application/llm (com
// apelidos locais) e Client.AsProvider adapta o cliente a llm.Provider.
//
// Ordem de credenciais: chave salva no Resqui (keyring do SO com fallback no
// SQLite), ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN e perfil do `ant auth login`
// em disco. O SDK é sempre montado sem defaults de ambiente nem OpenTelemetry,
// com cliente HTTP próprio que recusa redirecionamentos, e o destino é sempre a
// API de produção — salvo Config.TestBaseURL em loopback, nunca usada com o
// perfil do ant. Do perfil vale apenas o arquivo (sem base_url nem variáveis
// do ambiente), e a renovação de token é serializada e enviada só à produção.
//
// A chave e o corpo enviado (contexto da coleção) nunca entram em logs nem em
// mensagens de erro; DumpRequest do SDK não é usado. Os testes usam apenas
// httptest e nunca leem credenciais do ambiente.
package claude
