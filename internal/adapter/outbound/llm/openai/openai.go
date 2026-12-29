package openai

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// productionBaseURL é fixa e ignora OPENAI_BASE_URL.
const productionBaseURL = "https://api.openai.com/v1/"

// productionHost é o que a tela mostra como destino da OpenAI.
const productionHost = "api.openai.com"

// apiKeyEnvVar é a única variável de ambiente que o cliente lê.
const apiKeyEnvVar = "OPENAI_API_KEY"

// Config configura o cliente; campo zero usa o padrão.
type Config struct {
	// ReadKey lê a chave salva no Resqui (keyring do SO com fallback no
	// SQLite) a cada uso. nil = sem chave salva.
	ReadKey func(ctx context.Context) (string, error)
	// TestBaseURL redireciona chamadas para um servidor de teste em loopback
	// (RESQUI_OPENAI_BASE_URL). New revalida o loopback e ignora valores inválidos.
	TestBaseURL string
	// Getenv lê apenas OPENAI_API_KEY. nil usa os.Getenv.
	Getenv func(key string) string
	// HTTPClient contribui apenas com seu Transport, envolvido pelas travas
	// remotas de aihttp (sem redirecionamento, sem cookies, prazo e teto de cabeçalho).
	HTTPClient *http.Client
	// Log recebe avisos operacionais, nunca chave nem corpo. nil usa slog.Default().
	Log *slog.Logger
}

// Client fala com a API da OpenAI pelo SDK oficial; seguro para uso concorrente.
type Client struct {
	cfg    Config
	http   *http.Client
	models modelCache
	now    func() time.Time
	// timeouts e listTimeouts ficam na struct para os testes os encurtarem.
	timeouts       aihttp.Timeouts
	listTimeouts   aihttp.Timeouts
	heartbeat      time.Duration
	maxStreamBytes int64
	maxTextBytes   int
}

// New monta o cliente. Não chama a rede nem lê a credencial: isso acontece a
// cada uso, para refletir a configuração do momento.
func New(cfg Config) *Client {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.TestBaseURL != "" && !validTestBaseURL(cfg.TestBaseURL) {
		// cmd/resqui já confere, e esta é a segunda trava, no pacote que põe
		// a chave no pedido. O valor não vai para o log.
		cfg.Log.Warn("base de teste da API da OpenAI ignorada: só vale um endereço http(s) de loopback, sem credencial na URL")
		cfg.TestBaseURL = ""
	}
	if cfg.Getenv == nil {
		cfg.Getenv = os.Getenv
	}
	var base http.RoundTripper
	if cfg.HTTPClient != nil {
		base = cfg.HTTPClient.Transport
	}
	return &Client{
		cfg:            cfg,
		http:           aihttp.NewRemoteClient(aihttp.Options{Transport: base}),
		now:            time.Now,
		timeouts:       aihttp.RemoteTimeouts(),
		listTimeouts:   aihttp.Timeouts{FirstByte: listTimeout, Idle: listTimeout, Total: listTimeout},
		heartbeat:      aihttp.HeartbeatInterval,
		maxStreamBytes: aihttp.DefaultMaxStream,
		maxTextBytes:   aihttp.DefaultMaxText,
	}
}

// listTimeout é o prazo de listar os modelos e de testar a chave: um GET de
// alguns KiB, que a OpenAI responde em fração de segundo (0,2 s a 0,4 s
// medidos no 401). O SDK repete em falha de rede e em 5xx, e o prazo cobre
// as repetições: a aba não fica presa mais que isso.
const listTimeout = 30 * time.Second

// validTestBaseURL diz se a base de teste é uma URL http(s) de host de
// loopback — 127.0.0.1, ::1 ou localhost, comparados com a lista e não
// resolvidos —, sem usuário, senha, query nem fragmento. É a regra de
// RESQUI_ANTHROPIC_BASE_URL, a mesma de cmd/resqui.
func validTestBaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Opaque != "" ||
		u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	switch host := u.Hostname(); strings.ToLower(host) {
	case "localhost", "127.0.0.1":
		return true
	default:
		ip := net.ParseIP(host)
		return ip != nil && ip.Equal(net.IPv6loopback)
	}
}

// Endpoint é a API da OpenAI, pela internet, ou o servidor de teste, que a
// tela avisa. cfg.BaseURL não conta: o destino da OpenAI é fixo.
func (c *Client) Endpoint(ai.AIProviderSettings) llm.Endpoint {
	if c.cfg.TestBaseURL != "" {
		return llm.Endpoint{URL: c.cfg.TestBaseURL, Destination: ai.AIDestinationInternet, Test: true}
	}
	return llm.Endpoint{URL: productionHost, Destination: ai.AIDestinationInternet}
}

// base é a base das chamadas: a de produção, ou a de teste.
func (c *Client) base() string {
	if c.cfg.TestBaseURL != "" {
		return c.cfg.TestBaseURL
	}
	return productionBaseURL
}

var _ llm.Provider = (*Client)(nil)
