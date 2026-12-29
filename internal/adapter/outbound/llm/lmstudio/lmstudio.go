package lmstudio

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Config configura o cliente; campo zero usa o padrão. O endereço vem a cada
// chamada em ai.AIProviderSettings.BaseURL.
type Config struct {
	// ReadKey lê o token salvo no Resqui (keyring do SO com fallback no
	// SQLite) a cada uso. nil = sem token salvo.
	ReadKey func(ctx context.Context) (string, error)
	// Getenv existe apenas para os testes comprovarem que variáveis como
	// LM_API_TOKEN são ignoradas. nil usa os.Getenv.
	Getenv func(key string) string
	// HTTPClient contribui apenas com seu Transport, envolvido pelas travas
	// locais de aihttp (sem proxy, loopback na discagem, sem redirecionamento).
	HTTPClient *http.Client
	// Log recebe avisos operacionais, nunca token nem corpo. nil usa slog.Default().
	Log *slog.Logger
}

// Client fala com o servidor local do LM Studio. Um só por processo; seguro
// para uso concorrente: depois de New, nada nele muda.
type Client struct {
	cfg  Config
	http *http.Client

	// Prazos ficam na struct (e não em Config) para os testes os encurtarem.
	timeouts  aihttp.Timeouts // a geração
	quick     time.Duration   // listar, testar e conferir o modelo antes de gerar
	heartbeat time.Duration   // o batimento da etapa waiting
	overhead  int             // a folga de tokens do modelo de chat (ver modelOverhead)
}

// New monta o cliente. Não chama a rede nem lê o token: isso acontece a cada
// uso, para refletir a configuração do momento.
func New(cfg Config) *Client {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Getenv == nil {
		cfg.Getenv = os.Getenv
	}
	var opts aihttp.Options
	if cfg.HTTPClient != nil {
		opts.Transport = cfg.HTTPClient.Transport
	}
	return &Client{
		cfg:       cfg,
		http:      aihttp.NewLocalClient(opts),
		timeouts:  aihttp.LocalTimeouts(),
		quick:     aihttp.DefaultLocalQuick,
		heartbeat: aihttp.HeartbeatInterval,
		overhead:  modelOverhead,
	}
}

// Credential diz de onde viria a credencial, sem chamar ninguém: o token
// salvo (com o final dele em Hint) ou, sem ele, not-needed — o LM Studio só
// pede token com a autenticação ligada no aplicativo. Uma falha ao ler o
// token salvo é none: mandar sem ele, quando a pessoa salvou um, seria
// ignorar a escolha dela.
func (c *Client) Credential(ctx context.Context, _ ai.AIProviderSettings) ai.AICredential {
	token, err := c.token(ctx)
	if err != nil {
		return ai.AICredential{Source: ai.AICredentialNone, Detail: i18n.Localize(err, i18n.FromContext(ctx))}
	}
	if token != "" {
		return ai.AICredential{Source: ai.AICredentialSaved, Hint: ai.AIKeyHint(token)}
	}
	return ai.AICredential{Source: ai.AICredentialNotNeeded}
}

// Endpoint é o endereço da configuração, conferido de novo, nesta máquina
// (llm.LocalEndpoint).
func (c *Client) Endpoint(cfg ai.AIProviderSettings) llm.Endpoint {
	return llm.LocalEndpoint(cfg)
}

// Secrets devolve o token salvo, se houver, para a ocultação do contexto de
// uma geração. Não chama ninguém; uma falha ao ler fica no log, sem o valor.
func (c *Client) Secrets(ctx context.Context) []string {
	token, err := c.token(ctx)
	if err != nil || token == "" {
		return nil
	}
	return []string{token}
}

// errReadToken é a falha ao ler o token salvo. A causa (do banco) fica no log:
// ela não diz nada que a pessoa possa resolver na tela.
var errReadToken = i18n.New("não foi possível ler o token do LM Studio salvo no Resqui")

// token lê o token salvo; "" é não ter um. É lido a cada uso, e nunca do
// ambiente.
func (c *Client) token(ctx context.Context) (string, error) {
	if c.cfg.ReadKey == nil {
		return "", nil
	}
	token, err := c.cfg.ReadKey(ctx)
	if err != nil {
		c.cfg.Log.Error("falha ao ler o token salvo do LM Studio", "error", err)
		return "", errReadToken
	}
	return token, nil
}

// base normaliza e revalida o endereço local (segunda trava após a gravação;
// a terceira é o discador loopback). A normalização mantém paridade com o
// endereço exibido por llm.LocalEndpoint. O erro nunca repete o valor.
func (c *Client) base(cfg ai.AIProviderSettings) (string, error) {
	base, err := ai.NormalizeAILocalBaseURL(cfg.BaseURL)
	if err == nil && base == "" {
		base = ai.DefaultLMStudioBaseURL
	}
	if err == nil {
		_, err = aihttp.CheckLocalBase(base)
	}
	if err != nil {
		c.cfg.Log.Warn("endereço do LM Studio fora da regra; nada foi chamado")
		return "", &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("conferir o endereço do LM Studio: %w", aihttp.ErrLocalBase)}
	}
	return base, nil
}

// newRequest monta uma chamada ao servidor: a rota é sempre uma constante deste
// pacote (aihttp.LocalURL recusa outra coisa), e o token, quando há, vai só
// no header.
func (c *Client) newRequest(ctx context.Context, method, base, path, token string, body []byte) (*http.Request, error) {
	u, err := aihttp.LocalURL(base, path)
	if err != nil {
		return nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("conferir o endereço do LM Studio: %w", err)}
	}
	var req *http.Request
	if body == nil {
		req, err = http.NewRequestWithContext(ctx, method, u, nil)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	}
	if err != nil {
		return nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("conferir o endereço do LM Studio: %w", aihttp.ErrLocalBase)}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req, nil
}

// O cliente é um llm.Provider: se a interface mudar, a compilação avisa aqui.
var _ llm.Provider = (*Client)(nil)
