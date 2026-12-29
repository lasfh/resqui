package gemini

import (
	"context"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// resolvedCredential guarda a chave apenas em memória durante a chamada.
type resolvedCredential struct {
	source   string
	variable string
	value    string
	reason   error
}

var errNoKey = i18n.New("nenhuma chave do Gemini: salve uma chave de API aqui ou defina GEMINI_API_KEY (crie uma chave em aistudio.google.com)")

// resolveCredential segue a ordem: chave salva no Resqui (falha fechada em
// erro de leitura), GOOGLE_API_KEY e GEMINI_API_KEY.
func (c *Client) resolveCredential(ctx context.Context) resolvedCredential {
	if c.cfg.ReadKey != nil {
		key, err := c.cfg.ReadKey(ctx)
		if err != nil {
			// Falha fechado: cair para a variável do ambiente mandaria outra
			// chave no lugar da que a pessoa escolheu salvar.
			c.cfg.Log.Error("falha ao ler a chave de API salva do Gemini", "error", err)
			return resolvedCredential{source: ai.AICredentialNone, reason: i18n.New("não foi possível ler a chave de API salva no Resqui")}
		}
		if key != "" {
			return resolvedCredential{source: ai.AICredentialSaved, value: key}
		}
	}
	for _, envVar := range []string{googleAPIKeyEnvVar, geminiAPIKeyEnvVar} {
		if v := c.cfg.Getenv(envVar); v != "" {
			return resolvedCredential{source: ai.AICredentialEnvAPIKey, variable: envVar, value: v}
		}
	}
	return resolvedCredential{source: ai.AICredentialNone, reason: errNoKey}
}

// Credential informa a origem da credencial sem expor seu valor nem acessar a rede.
func (c *Client) Credential(ctx context.Context, _ ai.AIProviderSettings) ai.AICredential {
	cred := c.resolveCredential(ctx)
	out := ai.AICredential{Source: cred.source}
	switch cred.source {
	case ai.AICredentialSaved:
		out.Hint = ai.AIKeyHint(cred.value)
	case ai.AICredentialEnvAPIKey:
		out.Variable = cred.variable
	case ai.AICredentialNone:
		out.Detail = i18n.Localize(cred.reason, i18n.FromContext(ctx))
	}
	return out
}

// Secrets devolve todas as chaves conhecidas do Gemini (salva, GOOGLE_API_KEY e
// GEMINI_API_KEY, sem duplicatas) apenas para redação do contexto enviado.
func (c *Client) Secrets(ctx context.Context) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if c.cfg.ReadKey != nil {
		key, err := c.cfg.ReadKey(ctx)
		if err != nil {
			c.cfg.Log.Error("falha ao ler a chave de API salva do Gemini", "error", err)
		} else {
			add(key)
		}
	}
	add(c.cfg.Getenv(googleAPIKeyEnvVar))
	add(c.cfg.Getenv(geminiAPIKeyEnvVar))
	return out
}
