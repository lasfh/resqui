package gemini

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

// productionBaseURL é fixa e ignora variáveis de URL não-Resqui.
const productionBaseURL = "https://generativelanguage.googleapis.com/v1beta"

// productionHost é o que a tela mostra como destino do Gemini.
const productionHost = "generativelanguage.googleapis.com"

// Variáveis de ambiente de credencial aceitas pelo cliente, na ordem oficial
// do SDK Google GenAI (GOOGLE_API_KEY tem precedência sobre GEMINI_API_KEY).
const (
	googleAPIKeyEnvVar = "GOOGLE_API_KEY"
	geminiAPIKeyEnvVar = "GEMINI_API_KEY"
	apiKeyHeader       = "x-goog-api-key"
)

// listTimeout é o prazo de listar os modelos e de testar a chave.
const listTimeout = 30 * time.Second

// Config configura o cliente; campo zero usa o padrão.
type Config struct {
	// ReadKey lê a chave salva no Resqui (keyring do SO com fallback no
	// SQLite) a cada uso. nil = sem chave salva.
	ReadKey func(ctx context.Context) (string, error)
	// TestBaseURL redireciona chamadas para um servidor de teste em loopback
	// (RESQUI_GEMINI_BASE_URL). New revalida o loopback e ignora valores inválidos.
	TestBaseURL string
	// Getenv lê apenas GOOGLE_API_KEY e GEMINI_API_KEY. nil usa os.Getenv.
	Getenv func(key string) string
	// HTTPClient contribui apenas com seu Transport, envolvido pelas travas
	// remotas de aihttp (sem redirecionamento, sem cookies, prazo e teto de cabeçalho).
	HTTPClient *http.Client
	// Log recebe avisos operacionais, nunca chave nem corpo. nil usa slog.Default().
	Log *slog.Logger
}

// Client fala com a API do Google Gemini; seguro para uso concorrente.
type Client struct {
	cfg            Config
	http           *http.Client
	models         modelCache
	now            func() time.Time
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
		cfg.Log.Warn("base de teste da API do Gemini ignorada: só vale um endereço http(s) de loopback, sem credencial na URL")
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

// validTestBaseURL aceita apenas URL http(s) com host literal de loopback
// (127.0.0.1, ::1 ou localhost), sem credencial, query nem fragmento.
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

// Endpoint é a API do Gemini, pela internet, ou o servidor de teste local.
func (c *Client) Endpoint(ai.AIProviderSettings) llm.Endpoint {
	if c.cfg.TestBaseURL != "" {
		return llm.Endpoint{URL: c.cfg.TestBaseURL, Destination: ai.AIDestinationInternet, Test: true}
	}
	return llm.Endpoint{URL: productionHost, Destination: ai.AIDestinationInternet}
}

func (c *Client) base() string {
	if c.cfg.TestBaseURL != "" {
		return c.cfg.TestBaseURL
	}
	return productionBaseURL
}

var _ llm.Provider = (*Client)(nil)
