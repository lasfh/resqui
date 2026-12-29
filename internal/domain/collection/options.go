package collection

import "strings"

// Versões do HTTP aceitas pelo transporte. HTTPVersionAuto negocia via ALPN
// (HTTP/1.1 ou HTTP/2); HTTP/3 só é usado quando escolhido explicitamente.
const (
	HTTPVersionAuto = "auto"
	HTTPVersion11   = "http1.1"
	HTTPVersion2    = "http2"
	HTTPVersion3    = "http3"
)

// RunOptions são as opções de execução de uma coleção, aplicadas a todas as
// requisições dentro dela. Ficam guardadas no banco, e não no navegador, para
// valerem de qualquer lugar de onde a interface for aberta.
type RunOptions struct {
	TimeoutSeconds  int    `json:"timeoutSeconds"`
	FollowRedirects bool   `json:"followRedirects"`
	SkipTLSVerify   bool   `json:"skipTlsVerify"`
	HTTPVersion     string `json:"httpVersion"`
	// CookieJar liga o guarda-cookies da coleção: o que as respostas mandarem
	// guardar volta sozinho nas próximas execuções. Nasce desligado — enviar
	// algo que não está escrito na tela é surpresa, e quem quiser essa
	// comodidade precisa pedir por ela.
	CookieJar bool `json:"cookieJar"`
	// ProxyURL sobrescreve o proxy global para esta coleção/requisição.
	ProxyURL string `json:"proxyUrl,omitempty"`
	// DisableProxy força conexão direta ignorando proxy global e do ambiente.
	DisableProxy bool `json:"disableProxy,omitempty"`
	// SkipContractValidation desliga a validação automática do contrato OpenAPI.
	SkipContractValidation bool `json:"skipContractValidation,omitempty"`
}

// DefaultRunOptions são as opções de uma coleção que nunca teve as suas
// ajustadas, e também as de uma execução avulsa, sem coleção nenhuma.
func DefaultRunOptions() RunOptions {
	return RunOptions{TimeoutSeconds: 30, FollowRedirects: true, HTTPVersion: HTTPVersionAuto}
}

// Sanitized corrige valores fora de faixa antes de guardá-los, para que um
// cliente distraído não deixe as configurações num estado inexplicável.
func (o RunOptions) Sanitized() RunOptions {
	if o.TimeoutSeconds < 1 || o.TimeoutSeconds > 600 {
		o.TimeoutSeconds = DefaultRunOptions().TimeoutSeconds
	}
	switch o.HTTPVersion {
	case HTTPVersion11, HTTPVersion2, HTTPVersion3:
	default:
		o.HTTPVersion = HTTPVersionAuto
	}
	o.ProxyURL = strings.TrimSpace(o.ProxyURL)
	return o
}

// Merge devolve estas opções com o que a requisição sobrescreveu para si.
// Campo nulo na requisição mantém o valor da coleção.
func (o RunOptions) Merge(over RequestOptions) RunOptions {
	if over.TimeoutSeconds != nil {
		o.TimeoutSeconds = *over.TimeoutSeconds
	}
	if over.FollowRedirects != nil {
		o.FollowRedirects = *over.FollowRedirects
	}
	if over.SkipTLSVerify != nil {
		o.SkipTLSVerify = *over.SkipTLSVerify
	}
	if over.HTTPVersion != nil {
		o.HTTPVersion = *over.HTTPVersion
	}
	if over.CookieJar != nil {
		o.CookieJar = *over.CookieJar
	}
	if over.ProxyURL != nil {
		o.ProxyURL = strings.TrimSpace(*over.ProxyURL)
	}
	if over.DisableProxy != nil {
		o.DisableProxy = *over.DisableProxy
	}
	if over.SkipContractValidation != nil {
		o.SkipContractValidation = *over.SkipContractValidation
	}
	return o
}

// RequestOptions sobrescreve, apenas naquela requisição, as opções de execução
// da coleção. Cada campo é ponteiro porque nulo tem significado próprio —
// "usar o valor da coleção" — e não se confunde com um zero escolhido de
// propósito.
type RequestOptions struct {
	TimeoutSeconds         *int    `json:"timeoutSeconds,omitempty"`
	FollowRedirects        *bool   `json:"followRedirects,omitempty"`
	SkipTLSVerify          *bool   `json:"skipTlsVerify,omitempty"`
	HTTPVersion            *string `json:"httpVersion,omitempty"`
	CookieJar              *bool   `json:"cookieJar,omitempty"`
	ProxyURL               *string `json:"proxyUrl,omitempty"`
	DisableProxy           *bool   `json:"disableProxy,omitempty"`
	SkipContractValidation *bool   `json:"skipContractValidation,omitempty"`
}
