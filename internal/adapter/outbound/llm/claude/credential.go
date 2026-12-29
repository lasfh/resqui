package claude

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2/config"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Fontes de credencial na ordem de prioridade.
const (
	sourceSaved        = ai.AICredentialSaved
	sourceEnvAPIKey    = ai.AICredentialEnvAPIKey
	sourceEnvAuthToken = ai.AICredentialEnvAuthToken
	sourceProfile      = ai.AICredentialProfile
	sourceNone         = ai.AICredentialNone
)

// credential é a credencial resolvida para uma chamada. Mora só na memória
// da chamada: nunca é devolvida, logada nem posta numa mensagem.
type credential struct {
	source string
	// value é a chave ou o token, com fonte salva ou de variável.
	value string
	// profileName e profile são os do ant, com fonte perfil. O perfil vem
	// carregado sem o token: o SDK só o lê na primeira chamada. profileVersion
	// identifica o perfil e o arquivo de credenciais como estão em disco
	// agora (Client.profileOption).
	profileName    string
	profile        *config.Config
	profileVersion [sha256.Size]byte
	// reason é por que não há credencial, com fonte nenhuma.
	reason error
}

// errNoCredential é o motivo de quem não configurou nada.
var errNoCredential = i18n.New("nenhuma credencial da Anthropic: salve uma chave de API aqui, defina ANTHROPIC_API_KEY ou entre com ant auth login")

// resolve escolhe a credencial na ordem: chave salva, ANTHROPIC_API_KEY,
// ANTHROPIC_AUTH_TOKEN e perfil do ant em disco, sem chamar a rede.
func (c *Client) resolve(ctx context.Context) credential {
	if c.cfg.ReadKey != nil {
		key, err := c.cfg.ReadKey(ctx)
		if err != nil {
			// Falha fechado: cair para a variável do ambiente mandaria outra
			// credencial no lugar da que a pessoa escolheu salvar.
			c.cfg.Log.Error("falha ao ler a chave de API salva", "error", err)
			return credential{source: sourceNone, reason: i18n.New("não foi possível ler a chave de API salva no Resqui")}
		}
		if key != "" {
			return credential{source: sourceSaved, value: key}
		}
	}
	if v := c.cfg.Getenv("ANTHROPIC_API_KEY"); v != "" {
		return credential{source: sourceEnvAPIKey, value: v}
	}
	if v := c.cfg.Getenv("ANTHROPIC_AUTH_TOKEN"); v != "" {
		return credential{source: sourceEnvAuthToken, value: v}
	}
	if c.cfg.TestBaseURL != "" {
		// A renovação do token usa a base do cliente; com TestBaseURL o refresh
		// token seria enviado ao servidor de teste.
		return credential{source: sourceNone, reason: i18n.New("com o servidor de teste de RESQUI_ANTHROPIC_BASE_URL, o perfil do ant não é usado: salve uma chave de API ou defina ANTHROPIC_API_KEY")}
	}
	return c.antProfile()
}

// antProfile carrega o perfil do `ant auth login` — o de ANTHROPIC_PROFILE,
// senão o ativo (arquivo active_config), senão "default" —, lendo só o
// configs/<perfil>.json, que não tem segredo. O token fica para o SDK, na
// primeira chamada: achar o perfil não garante que ele vale, e só a chamada
// confirma.
func (c *Client) antProfile() credential {
	dir := c.cfg.Getenv("ANTHROPIC_CONFIG_DIR")
	if dir == "" {
		dir = config.DefaultDir()
	}
	if dir == "" {
		return credential{source: sourceNone, reason: errNoCredential}
	}
	name := c.cfg.Getenv("ANTHROPIC_PROFILE")
	explicit := name != ""
	if !explicit {
		name = "default"
		if data, err := os.ReadFile(filepath.Join(dir, "active_config")); err == nil {
			if active := strings.TrimSpace(string(data)); active != "" {
				name = active
			}
		}
	}
	// LoadProfile confere o nome e a forma do arquivo; o perfil que vale é o
	// que profileFromFileOnly relê, sem nada do ambiente.
	loaded, err := config.LoadProfile(dir, name)
	if err == nil {
		var cred credential
		if cred, err = profileFromFileOnly(dir, name, loaded); err == nil {
			return cred
		}
	}
	switch {
	case errors.Is(err, errProfileDependsOnEnv):
		c.cfg.Log.Warn("perfil do ant de federação sem token de identidade no arquivo; não usado", "profile", name)
		return credential{source: sourceNone, reason: i18n.Errorf("o perfil %q do ant depende de variáveis do ambiente para o token de identidade, e o Resqui só usa o que está no arquivo do perfil", name)}
	case !explicit && errors.Is(err, fs.ErrNotExist):
		// Quem nunca rodou o ant não tem perfil, e isso não é erro.
		return credential{source: sourceNone, reason: errNoCredential}
	default:
		// O SDK não cai para a fonte seguinte quando o perfil escolhido
		// falha, e o Resqui também não: a pessoa pediu aquele.
		c.cfg.Log.Warn("perfil do ant ilegível", "profile", name, "error", err)
		return credential{source: sourceNone, reason: i18n.Errorf("o perfil %q do ant não pôde ser lido: entre de novo com ant auth login", name)}
	}
}

// errProfileDependsOnEnv rejeita perfis de federação sem identity_token no
// arquivo, pois federação via variáveis de ambiente não é usada.
var errProfileDependsOnEnv = errors.New("perfil de federação sem identity_token no arquivo") //i18n:keep sentinela: antProfile a troca por uma mensagem do catálogo

// profileFromFileOnly relê configs/<perfil>.json sem os fallbacks de ambiente
// que config.LoadProfile aplica via os.LookupEnv (como ANTHROPIC_BASE_URL e
// workspace/org), e sempre zera BaseURL para manter renovação em produção.
func profileFromFileOnly(dir, name string, loaded *config.Config) (credential, error) {
	path := filepath.Join(dir, "configs", name+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return credential{}, err
	}
	var profile config.Config
	if err := json.Unmarshal(raw, &profile); err != nil {
		return credential{}, err
	}
	auth := profile.AuthenticationInfo
	if auth == nil || loaded.AuthenticationInfo == nil {
		return credential{}, errors.New("perfil sem authentication") //i18n:keep vai só para o log; a pessoa vê a mensagem do catálogo de antProfile
	}
	if auth.CredentialsPath == "" {
		auth.CredentialsPath = loaded.AuthenticationInfo.CredentialsPath
	}
	if auth.Type == config.AuthenticationTypeOIDCFederation && (auth.OIDCFederation == nil || auth.OIDCFederation.IdentityToken == nil) {
		return credential{}, errProfileDependsOnEnv
	}
	profile.BaseURL = ""

	// A versão é o conteúdo do perfil e o estado do arquivo de credenciais
	// (tamanho e data): muda quando a pessoa entra de novo ou quando o SDK
	// grava o token renovado. O conteúdo das credenciais não é lido aqui.
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00", dir, name, auth.CredentialsPath)
	h.Write(raw)
	if info, err := os.Stat(auth.CredentialsPath); err == nil {
		fmt.Fprintf(h, "\x00%d\x00%d", info.Size(), info.ModTime().UnixNano())
	}
	cred := credential{source: sourceProfile, profileName: name, profile: &profile}
	h.Sum(cred.profileVersion[:0])
	return cred, nil
}

// fingerprint identifica a credencial sem guardá-la: o cache de modelos é por
// credencial, e trocar a chave na aba da IA tem de valer na próxima lista.
func (cred credential) fingerprint() [sha256.Size]byte {
	return sha256.Sum256([]byte(cred.source + "\x00" + cred.value + "\x00" + cred.profileName))
}

// Credential descreve a origem da credencial sem expor seu valor nem chamar a API.
func (c *Client) Credential(ctx context.Context) ai.AICredential {
	cred := c.resolve(ctx)
	out := ai.AICredential{Source: cred.source}
	switch cred.source {
	case sourceSaved:
		out.Hint = ai.AIKeyHint(cred.value)
	case sourceEnvAPIKey:
		out.Variable = "ANTHROPIC_API_KEY"
	case sourceEnvAuthToken:
		out.Variable = "ANTHROPIC_AUTH_TOKEN"
	case sourceProfile:
		out.Profile = cred.profileName
	case sourceNone:
		out.Detail = i18n.Localize(cred.reason, i18n.FromContext(ctx))
	}
	return out
}

// CredentialSecrets devolve todas as credenciais Anthropic conhecidas pelo
// processo para ocultação no contexto enviado ao modelo (mockgen.Input.Secrets).
// Não chama a API; falhas de leitura são registradas sem o valor.
func (c *Client) CredentialSecrets(ctx context.Context) []string {
	var out []string
	if c.cfg.ReadKey != nil {
		key, err := c.cfg.ReadKey(ctx)
		if err != nil {
			c.cfg.Log.Error("falha ao ler a chave de API salva", "error", err)
		} else if key != "" {
			out = append(out, key)
		}
	}
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		if v := c.cfg.Getenv(name); v != "" {
			out = append(out, v)
		}
	}
	return out
}
