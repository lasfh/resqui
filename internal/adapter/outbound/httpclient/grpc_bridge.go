package httpclient

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// GRPCInvoker executa chamadas gRPC despachadas pelo Runner, preservando a
// resolução de variáveis, autenticação, TLS/mTLS e trava anti-SSRF.
type GRPCInvoker interface {
	Invoke(ctx context.Context, spec Spec) *execution.Response
}

// GRPCPrepared reúne o destino, metadados, payload e opções de uma chamada
// gRPC já com variáveis {{...}} e autenticação resolvidas.
type GRPCPrepared struct {
	Target   string
	UseTLS   bool
	Service  string
	Method   string
	Payload  string
	Metadata map[string][]string
	Sent     execution.ExecutedRequest
	Options  Options
	Files    map[string]File
}

// SetGRPCInvoker registra o executor gRPC utilizado pelo Runner.
func (r *Runner) SetGRPCInvoker(inv GRPCInvoker) {
	if inv == nil {
		r.grpcInvoker.Store(nil)
		return
	}
	r.grpcInvoker.Store(&inv)
}

// DialContext abre conexões TCP passando pela mesma trava anti-SSRF do HTTP.
func (r *Runner) DialContext(ctx context.Context, addr string) (net.Conn, error) {
	return r.guard.dial(ctx, "tcp", addr)
}

// ResolveTLSConfig constrói o tls.Config para gRPC/HTTP2 usando a CA extra,
// mTLS por host e SkipTLSVerify configurados no Runner.
func (r *Runner) ResolveTLSConfig(o Options, targetHost string) (*tls.Config, error) {
	host := targetHost
	if h, _, err := net.SplitHostPort(targetHost); err == nil {
		host = h
	}
	res, err := r.resolveTransport(o, host)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{
		InsecureSkipVerify: o.SkipTLSVerify,
		RootCAs:            res.rootCAs,
		ServerName:         host,
		NextProtos:         []string{"h2"},
	}
	if res.clientCert != nil {
		cfg.Certificates = []tls.Certificate{*res.clientCert}
	}
	return cfg, nil
}

// PrepareGRPC expande variáveis da Spec, resolve autenticação em cabeçalhos de
// metadata e normaliza o endereço grpc:// ou grpcs:// para host:porta.
func (r *Runner) PrepareGRPC(ctx context.Context, spec Spec) (GRPCPrepared, error) {
	e := specExpander(spec)
	rawURL := strings.TrimSpace(e.expand(spec.URL))
	if rawURL == "" {
		return GRPCPrepared{}, i18n.New("a URL não pode ficar em branco")
	}

	target, useTLS, err := normalizeGRPCAddress(rawURL)
	if err != nil {
		return GRPCPrepared{}, err
	}

	var service, method, payload string
	if g := spec.Body.GRPC; g != nil {
		service = strings.TrimSpace(e.expand(g.Service))
		method = strings.TrimSpace(e.expand(g.Method))
		payload = e.expand(g.Payload)
	}

	written := writtenHeaders(spec, e)
	lines, posAuth := completeHeaders(written, spec, e, "")

	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	reqURL := scheme + "://" + target
	if service != "" && method != "" {
		reqURL += "/" + service + "/" + method
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, nil)
	if err != nil {
		return GRPCPrepared{}, i18n.Errorf("montar requisição gRPC: %w", err)
	}
	req.Header = lines.toHTTP()

	authCfg := spec.Auth
	if authCfg.Type == collection.AuthInherit || authCfg.Type == "" {
		authCfg = spec.CollectionAuth
	}
	authCfg = e.expandAuth(authCfg)
	if signer, err := newAuthSigner(authCfg, spec.AuthOptions); err == nil {
		_, _ = applyAuth(signer, req, &lines, posAuth)
	} else {
		return GRPCPrepared{}, err
	}

	sent := execution.ExecutedRequest{
		Method:  "gRPC",
		URL:     rawURL,
		Headers: req.Header.Clone(),
		Body:    payload,
	}
	return GRPCPrepared{
		Target:   target,
		UseTLS:   useTLS,
		Service:  service,
		Method:   method,
		Payload:  payload,
		Metadata: req.Header.Clone(),
		Sent:     sent,
		Options:  spec.Options,
		Files:    spec.Files,
	}, nil
}

func normalizeGRPCAddress(raw string) (target string, useTLS bool, err error) {
	withScheme := raw
	if !strings.Contains(raw, "://") {
		withScheme = "grpc://" + raw
	}
	u, err := url.Parse(withScheme)
	if err != nil {
		return "", false, i18n.Errorf("URL gRPC inválida: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "grpc":
		useTLS = false
	case "grpcs":
		useTLS = true
	default:
		return "", false, i18n.Errorf("esquema gRPC inválido %q: use grpc:// ou grpcs://", u.Scheme)
	}
	host := u.Host
	if host == "" {
		return "", false, i18n.New("informe o host e a porta do servidor gRPC")
	}
	if _, _, splitErr := net.SplitHostPort(host); splitErr != nil {
		port := "80"
		if useTLS {
			port = "443"
		}
		host = net.JoinHostPort(strings.Trim(host, "[]"), port)
	}
	return host, useTLS, nil
}
