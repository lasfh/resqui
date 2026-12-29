package ollama

import (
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

// Config configura o cliente; campo zero usa o padrão. O Ollama local não usa
// chave; o endereço vem em ai.AIProviderSettings.BaseURL.
type Config struct {
	// Getenv existe apenas para os testes comprovarem que OLLAMA_HOST e
	// OLLAMA_API_KEY são ignoradas. nil usa os.Getenv.
	Getenv func(key string) string
	// HTTPClient contribui apenas com seu Transport, envolvido pelas travas
	// locais de aihttp (sem proxy, loopback na discagem, sem redirecionamento).
	HTTPClient *http.Client
	// Log recebe avisos operacionais, nunca corpo nem raciocínio. nil usa slog.Default().
	Log *slog.Logger
}

// Client fala com o servidor local do Ollama. Um só por processo; seguro
// para uso concorrente: nada aqui muda depois de New.
type Client struct {
	cfg  Config
	http *http.Client

	// Prazos ficam na struct para os testes os encurtarem.
	timeouts     aihttp.Timeouts // a geração
	shortTimeout time.Duration   // listar, testar, conferir o modelo
	heartbeat    time.Duration   // o batimento da etapa de espera
}

// New monta o cliente. Não chama a rede: isso acontece a cada uso, com a
// configuração do momento.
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
		cfg:          cfg,
		http:         aihttp.NewLocalClient(opts),
		timeouts:     aihttp.LocalTimeouts(),
		shortTimeout: aihttp.DefaultLocalQuick,
		heartbeat:    aihttp.HeartbeatInterval,
	}
}

// Credential é sempre not-needed: o Ollama local não confere chave, e a tela
// não pede uma.
func (c *Client) Credential(context.Context, ai.AIProviderSettings) ai.AICredential {
	return ai.AICredential{Source: ai.AICredentialNotNeeded}
}

// Endpoint é o endereço da configuração, conferido de novo, nesta máquina
// (llm.LocalEndpoint).
func (c *Client) Endpoint(cfg ai.AIProviderSettings) llm.Endpoint {
	return llm.LocalEndpoint(cfg)
}

// Secrets não tem o que devolver: o Ollama local não guarda segredo.
func (c *Client) Secrets(context.Context) []string { return nil }

// base normaliza e revalida o endereço local (segunda trava após a gravação;
// LocalURL e o discador loopback completam a proteção). Não repete o valor no erro.
func base(cfg ai.AIProviderSettings) (string, error) {
	b, err := ai.NormalizeAILocalBaseURL(cfg.BaseURL)
	if err != nil {
		return "", &llm.Error{Kind: ai.AIErrorUpstream, Err: errInvalidAddress}
	}
	if b == "" {
		b = ai.DefaultOllamaBaseURL
	}
	if _, err := aihttp.CheckLocalBase(b); err != nil {
		return "", &llm.Error{Kind: ai.AIErrorUpstream, Err: errInvalidAddress}
	}
	return b, nil
}

var errInvalidAddress = i18n.New("o endereço do Ollama na configuração não é desta máquina: corrija-o na aba IA")

var _ llm.Provider = (*Client)(nil)
