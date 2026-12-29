package openai

import (
	"context"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// resolvedCredential é a chave resolvida para uma chamada. Mora só na memória
// da chamada: nunca é devolvida, logada nem posta numa mensagem.
type resolvedCredential struct {
	// source é ai.AICredentialSaved, EnvAPIKey ou None.
	source string
	// value é a chave, com source salva ou de variável.
	value string
	// reason é por que não há chave, com source nenhuma.
	reason error
}

// errNoKey é o motivo de quem não configurou nada. Diz o que a pessoa mais
// erra: a assinatura do ChatGPT não dá acesso à API.
var errNoKey = i18n.New("nenhuma chave da OpenAI: salve uma chave de API aqui ou defina OPENAI_API_KEY (a assinatura do ChatGPT não inclui a API: crie uma chave em platform.openai.com)")

// resolveCredential busca a chave salva no Resqui ou OPENAI_API_KEY, sem
// chamar a API.
func (c *Client) resolveCredential(ctx context.Context) resolvedCredential {
	if c.cfg.ReadKey != nil {
		key, err := c.cfg.ReadKey(ctx)
		if err != nil {
			// Falha fechado: cair para a variável do ambiente mandaria outra
			// chave no lugar da que a pessoa escolheu salvar.
			c.cfg.Log.Error("falha ao ler a chave de API salva da OpenAI", "error", err)
			return resolvedCredential{source: ai.AICredentialNone, reason: i18n.New("não foi possível ler a chave de API salva no Resqui")}
		}
		if key != "" {
			return resolvedCredential{source: ai.AICredentialSaved, value: key}
		}
	}
	if v := c.cfg.Getenv(apiKeyEnvVar); v != "" {
		return resolvedCredential{source: ai.AICredentialEnvAPIKey, value: v}
	}
	return resolvedCredential{source: ai.AICredentialNone, reason: errNoKey}
}

// Credential diz de onde viria a chave, sem o valor dela e sem chamar a
// OpenAI: com a chave salva, Hint é o final dela; com a do ambiente,
// Variable diz qual; sem chave, Detail diz por quê, no idioma de ctx.
func (c *Client) Credential(ctx context.Context, _ ai.AIProviderSettings) ai.AICredential {
	cred := c.resolveCredential(ctx)
	out := ai.AICredential{Source: cred.source}
	switch cred.source {
	case ai.AICredentialSaved:
		out.Hint = ai.AIKeyHint(cred.value)
	case ai.AICredentialEnvAPIKey:
		out.Variable = apiKeyEnvVar
	case ai.AICredentialNone:
		out.Detail = i18n.Localize(cred.reason, i18n.FromContext(ctx))
	}
	return out
}

// Secrets devolve as chaves da OpenAI que este processo conhece — a salva no
// Resqui e OPENAI_API_KEY, as que estiverem definidas —, para a ocultação do
// contexto de uma geração: vão as duas, e não só a que está em uso, porque
// as duas são da pessoa. Não chama a OpenAI. Uma falha ao ler a salva fica no
// log, sem o valor, e a lista vai sem ela.
func (c *Client) Secrets(ctx context.Context) []string {
	var out []string
	if c.cfg.ReadKey != nil {
		key, err := c.cfg.ReadKey(ctx)
		if err != nil {
			c.cfg.Log.Error("falha ao ler a chave de API salva da OpenAI", "error", err)
		} else if key != "" {
			out = append(out, key)
		}
	}
	if v := c.cfg.Getenv(apiKeyEnvVar); v != "" {
		out = append(out, v)
	}
	return out
}
