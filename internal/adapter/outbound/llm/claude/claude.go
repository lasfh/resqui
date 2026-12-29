package claude

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// DefaultMaxTokens é o teto de saída de uma geração (inclui o pensamento).
// Em streaming não vale o limite menor do SDK para chamadas síncronas.
const DefaultMaxTokens = 64000

// prodBaseURL vai explícita para ignorar eventual base_url do perfil do ant.
const prodBaseURL = "https://api.anthropic.com/"

// Config configura o cliente. Campo zero usa o padrão.
type Config struct {
	// ReadKey lê a chave salva no Resqui (keyring do SO com fallback no
	// SQLite) a cada uso, para refletir alterações imediatamente. nil = sem chave salva.
	ReadKey func(ctx context.Context) (string, error)
	// TestBaseURL redireciona chamadas para um servidor de teste em loopback
	// (RESQUI_ANTHROPIC_BASE_URL). New revalida o loopback e ignora valores
	// inválidos. Com ela definida, o perfil do ant nunca é usado para evitar
	// envio do refresh token ao servidor de teste.
	TestBaseURL string
	// Getenv lê variáveis da Anthropic. nil usa os.Getenv.
	Getenv func(key string) string
	// HTTPClient substitui o cliente HTTP padrão (que aplica prazo só ao
	// cabeçalho). Em qualquer caso, redirecionamentos são recusados.
	HTTPClient *http.Client
	// Log recebe avisos operacionais, nunca chave nem corpo. nil usa slog.Default().
	Log *slog.Logger
}

// Client fala com a API do Claude. Um só por processo; seguro para uso
// concorrente.
type Client struct {
	cfg    Config
	http   *http.Client
	models modelCache
	// profile guarda a opção do SDK do perfil do ant em uso, reaproveitada
	// entre chamadas (profileOption).
	profile cachedOption
	// now é o relógio do cache de modelos; os testes o trocam.
	now func() time.Time
}

// New monta o cliente. Não chama a rede nem lê a credencial: isso acontece a
// cada uso, para refletir a configuração do momento.
func New(cfg Config) *Client {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.TestBaseURL != "" && !validTestBaseURL(cfg.TestBaseURL) {
		// Segunda trava (além de cmd/resqui) para não enviar credenciais fora de loopback.
		cfg.Log.Warn("base de teste da API do Claude ignorada: só vale um endereço http(s) de loopback, sem credencial na URL")
		cfg.TestBaseURL = ""
	}
	if cfg.Getenv == nil {
		cfg.Getenv = os.Getenv
	}
	var hc *http.Client
	if cfg.HTTPClient == nil {
		hc = newHTTPClient()
	} else {
		// Uma cópia, para não mudar o cliente de quem o passou.
		clone := *cfg.HTTPClient
		hc = &clone
	}
	hc.CheckRedirect = noRedirect
	return &Client{cfg: cfg, http: hc, now: time.Now}
}

// TestEndpoint diz se o destino é o servidor de teste (Config.TestBaseURL), e
// não a API de produção: a tela avisa.
func (c *Client) TestEndpoint() bool { return c.cfg.TestBaseURL != "" }

// validTestBaseURL aceita apenas http(s) em 127.0.0.1, ::1 ou localhost,
// sem credencial na URL (comparação direta, sem resolução DNS).
func validTestBaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Opaque != "" {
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

// headerTimeout limita a espera pelo cabeçalho; não há Client.Timeout para
// não interromper fluxos de geração que duram minutos.
const headerTimeout = 2 * time.Minute

// newHTTPClient cria um transporte isolado do httpclient de coleções (não
// registra histórico nem usa jar de cookies).
func newHTTPClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = headerTimeout
	return &http.Client{Transport: t, CheckRedirect: noRedirect}
}

// errRedirect recusa respostas 3xx para evitar envio do contexto ou da
// chave a um Location inesperado.
var errRedirect = errors.New("redirecionamento recusado") //i18n:keep sentinela: classificar a troca por uma mensagem do catálogo

func noRedirect(*http.Request, []*http.Request) error { return errRedirect }

// baseOptions desativa defaults de ambiente (como ANTHROPIC_BASE_URL e
// ANTHROPIC_CUSTOM_HEADERS) e OpenTelemetry em toda chamada do SDK.
func baseOptions(client *http.Client) []option.RequestOption {
	return []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithoutOpenTelemetry(),
		option.WithHTTPClient(client),
	}
}

// sdk monta o cliente por chamada para refletir trocas de chave na hora;
// apenas a opção do perfil do ant é reaproveitada (profileOption).
func (c *Client) sdk(cred credential) anthropic.Client {
	opts := baseOptions(c.http)
	switch cred.source {
	case sourceSaved, sourceEnvAPIKey:
		opts = append(opts, option.WithAPIKey(cred.value))
	case sourceEnvAuthToken:
		opts = append(opts, option.WithAuthToken(cred.value))
	case sourceProfile:
		opts = append(opts, c.profileOption(cred))
	}
	base := prodBaseURL
	if c.cfg.TestBaseURL != "" {
		base = c.cfg.TestBaseURL
	}
	return anthropic.NewClient(append(opts, option.WithBaseURL(base))...)
}

// cachedOption é a opção option.WithConfig do perfil do ant em uso, com a
// versão do perfil em disco de que ela saiu.
type cachedOption struct {
	mu      sync.Mutex
	version [sha256.Size]byte
	option  option.RequestOption
}

// profileOption reutiliza WithConfig enquanto o perfil e o arquivo de
// credenciais não mudam em disco: o SDK serializa a renovação do refresh token
// (de uso único) por instância de WithConfig.
func (c *Client) profileOption(cred credential) option.RequestOption {
	c.profile.mu.Lock()
	defer c.profile.mu.Unlock()
	if c.profile.option == nil || c.profile.version != cred.profileVersion {
		c.profile.version, c.profile.option = cred.profileVersion, option.WithConfig(cred.profile)
	}
	return c.profile.option
}
