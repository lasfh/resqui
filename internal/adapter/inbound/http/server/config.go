package server

import (
	"net"
	"strings"
)

// As proteções de acesso à API — token em header próprio, conferência do
// Host contra DNS rebinding e CORS restrito às origens de desenvolvimento —
// ficam em internal/adapter/inbound/http/middleware e são compostas em New.

// Config reúne a configuração das proteções de acesso à API.
type Config struct {
	// Token exigido em /api/*. Vazio desativa a verificação.
	Token string
	// AllowDevOrigins libera o CORS para o Vite; use apenas em desenvolvimento.
	AllowDevOrigins bool
	// ExtraHosts são nomes de host aceitos além dos loopback e IPs literais.
	ExtraHosts []string
	// FrameAncestors lista as fontes permitidas em frame-ancestors da CSP
	// (ex.: "vscode-webview:"). Vazio aplica frame-ancestors 'none' e
	// X-Frame-Options: DENY; com entradas, omite X-Frame-Options. Só deve
	// receber valores confiáveis (como -embed), sem espaços nem ";".
	FrameAncestors []string
	// Managed indica uma instância controlada por outro processo (ex.: a
	// extensão do VS Code), na qual liberar acesso na rede local é bloqueado.
	Managed bool
}

// IsLoopback diz se o endereço de escuta atende apenas à própria máquina.
func IsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.Trim(host, "[]")
	switch host {
	case "localhost":
		return true
	case "", "0.0.0.0", "::":
		// Endereço vazio ou curinga escuta em todas as interfaces.
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
