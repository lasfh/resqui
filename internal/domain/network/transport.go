package network

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// MaxClientCertRules limita quantas regras de certificado de cliente podem ser
// gravadas em config.json.
const MaxClientCertRules = 64

// MaxProxyURLBytes limita o tamanho da URL de proxy.
const MaxProxyURLBytes = 2048

// MaxCertPathBytes limita o tamanho do caminho de um arquivo PEM.
const MaxCertPathBytes = 4096

// ClientCertRule associa um certificado de cliente (mTLS) a um padrão de host
// (exato, wildcard `*.exemplo.com`, ou vazio/`*` para qualquer host).
type ClientCertRule struct {
	Host       string `json:"host"`
	CertFile   string `json:"certFile"`
	KeyFile    string `json:"keyFile"`
	Passphrase string `json:"passphrase,omitempty"`
}

// TransportSettings reúne as configurações globais de proxy, CA extra e mTLS
// salvas no config.json do computador.
type TransportSettings struct {
	ProxyURL    string           `json:"proxyUrl,omitempty"`
	NoProxy     string           `json:"noProxy,omitempty"`
	ExtraCAFile string           `json:"extraCaFile,omitempty"`
	ClientCerts []ClientCertRule `json:"clientCerts,omitempty"`
}

// Sanitized normaliza espaços em branco sem remover senhas.
func (s TransportSettings) Sanitized() TransportSettings {
	s.ProxyURL = strings.TrimSpace(s.ProxyURL)
	s.NoProxy = strings.TrimSpace(s.NoProxy)
	s.ExtraCAFile = strings.TrimSpace(s.ExtraCAFile)
	if len(s.ClientCerts) > 0 {
		out := make([]ClientCertRule, len(s.ClientCerts))
		for i, c := range s.ClientCerts {
			c.Host = strings.ToLower(strings.TrimSpace(c.Host))
			c.CertFile = strings.TrimSpace(c.CertFile)
			c.KeyFile = strings.TrimSpace(c.KeyFile)
			out[i] = c
		}
		s.ClientCerts = out
	}
	return s
}

// Validate valida sintaxe e limites das configurações de transporte. A leitura
// efetiva dos arquivos PEM fica na camada de transporte.
func (s TransportSettings) Validate() error {
	if err := ValidateProxyURL(s.ProxyURL); err != nil {
		return err
	}
	if !safeText(s.NoProxy, MaxProxyURLBytes) {
		return i18n.New("a lista noProxy é inválida ou grande demais")
	}
	if !safeText(s.ExtraCAFile, MaxCertPathBytes) {
		return i18n.New("o caminho da CA customizada é inválido ou grande demais")
	}
	if len(s.ClientCerts) > MaxClientCertRules {
		return i18n.Errorf("o número de certificados de cliente passa de %d", MaxClientCertRules)
	}
	for i, rule := range s.ClientCerts {
		if !safeText(rule.Host, 512) {
			return i18n.Errorf("o host da regra de certificado %d é inválido", i+1)
		}
		if strings.TrimSpace(rule.CertFile) == "" || strings.TrimSpace(rule.KeyFile) == "" {
			return i18n.Errorf("a regra de certificado %d precisa informar certFile e keyFile", i+1)
		}
		if !safeText(rule.CertFile, MaxCertPathBytes) || !safeText(rule.KeyFile, MaxCertPathBytes) {
			return i18n.Errorf("o caminho do certificado ou da chave na regra %d é inválido", i+1)
		}
	}
	return nil
}

// ValidateProxyURL valida uma URL de proxy (vazia é permitida).
func ValidateProxyURL(raw string) error {
	if !utf8.ValidString(raw) || strings.ContainsFunc(raw, unicode.IsControl) {
		return i18n.New("a URL de proxy precisa ser texto sem caracteres de controle")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if len(raw) > MaxProxyURLBytes {
		return i18n.Errorf("a URL de proxy passa de %d bytes", MaxProxyURLBytes)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return i18n.Errorf("URL de proxy inválida: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return i18n.New("a URL de proxy deve usar http://, https://, socks5:// ou socks5h://")
	}
	if u.Host == "" {
		return i18n.New("a URL de proxy deve informar o host")
	}
	return nil
}

// MatchHost verifica se host casa com pattern (vazio/`*`, exato ou wildcard `*.dominio`).
func MatchHost(pattern, host string) bool {
	p := strings.ToLower(strings.TrimSpace(pattern))
	h := strings.ToLower(strings.TrimSpace(host))
	if p == "" || p == "*" {
		return true
	}
	if h == "" {
		return false
	}
	if strings.HasPrefix(p, "*.") {
		suffix := p[1:] // ".dominio.tld"
		return len(h) > len(suffix) && strings.HasSuffix(h, suffix)
	}
	return h == p
}

func safeText(s string, maxBytes int) bool {
	return len(s) <= maxBytes && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}
