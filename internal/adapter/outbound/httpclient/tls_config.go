package httpclient

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"golang.org/x/net/http/httpproxy"

	"github.com/lasfh/resqui/internal/domain/i18n"
	domnet "github.com/lasfh/resqui/internal/domain/network"
)

// ClientCertRule associa um certificado de cliente (mTLS) a um padrão de host.
type ClientCertRule = domnet.ClientCertRule

// TransportConfig define proxy, CA extra e certificados de cliente aplicados
// pelo Runner ao abrir conexões.
type TransportConfig struct {
	ProxyURL     string
	NoProxy      string
	DisableProxy bool
	ExtraCAFile  string
	ClientCerts  []ClientCertRule
}

type resolvedTransport struct {
	key        transportKey
	rootCAs    *x509.CertPool
	clientCert *tls.Certificate
	proxyFn    func(*http.Request) (*url.URL, error)
}

func (r *Runner) SetTransportProvider(fn func() TransportConfig) {
	if fn == nil {
		r.transportProvider.Store(nil)
		return
	}
	r.transportProvider.Store(&fn)
}

func (r *Runner) mergedTransportConfig(o Options) TransportConfig {
	var cfg TransportConfig
	if p := r.transportProvider.Load(); p != nil && *p != nil {
		cfg = (*p)()
	}
	if o.DisableProxy {
		cfg.DisableProxy = true
		cfg.ProxyURL = ""
	} else if strings.TrimSpace(o.ProxyURL) != "" {
		cfg.ProxyURL = strings.TrimSpace(o.ProxyURL)
		cfg.NoProxy = ""
	}
	if strings.TrimSpace(o.ExtraCAFile) != "" {
		cfg.ExtraCAFile = strings.TrimSpace(o.ExtraCAFile)
	}
	if len(o.ClientCerts) > 0 {
		cfg.ClientCerts = o.ClientCerts
	}
	return cfg
}

func (r *Runner) resolveTransport(o Options, targetHost string) (resolvedTransport, error) {
	cfg := r.mergedTransportConfig(o)
	key := transportKey{
		version:      o.HTTPVersion.normalize(),
		insecure:     o.SkipTLSVerify,
		proxyURL:     cfg.ProxyURL,
		noProxy:      cfg.NoProxy,
		disableProxy: cfg.DisableProxy,
	}
	if err := domnet.ValidateProxyURL(cfg.ProxyURL); err != nil {
		return resolvedTransport{}, err
	}
	rootCAs, caKey, err := LoadRootCAs(cfg.ExtraCAFile)
	if err != nil {
		return resolvedTransport{}, err
	}
	key.caKey = caKey

	var clientCert *tls.Certificate
	for _, rule := range cfg.ClientCerts {
		if !domnet.MatchHost(rule.Host, targetHost) {
			continue
		}
		cert, certKey, err := LoadClientCert(rule)
		if err != nil {
			return resolvedTransport{}, err
		}
		clientCert = &cert
		key.certKey = certKey
		break
	}

	proxyFn, err := BuildProxyFunc(cfg.ProxyURL, cfg.NoProxy, cfg.DisableProxy, &r.guard)
	if err != nil {
		return resolvedTransport{}, err
	}
	return resolvedTransport{
		key:        key,
		rootCAs:    rootCAs,
		clientCert: clientCert,
		proxyFn:    proxyFn,
	}, nil
}

// ValidateTransportConfig valida a URL de proxy e carrega CA extra e cada
// certificado de cliente para detectar erros imediatamente.
func ValidateTransportConfig(cfg TransportConfig) error {
	if err := domnet.ValidateProxyURL(cfg.ProxyURL); err != nil {
		return err
	}
	if _, _, err := LoadRootCAs(cfg.ExtraCAFile); err != nil {
		return err
	}
	for _, rule := range cfg.ClientCerts {
		if _, _, err := LoadClientCert(rule); err != nil {
			return err
		}
	}
	return nil
}

// LoadRootCAs carrega o pool do sistema e anexa os certificados PEM de
// extraCAFile quando informado. Devolve também uma impressão digital do arquivo
// para invalidar o cache de transporte quando o arquivo mudar em disco.
func LoadRootCAs(extraCAFile string) (*x509.CertPool, string, error) {
	extraCAFile = strings.TrimSpace(extraCAFile)
	if extraCAFile == "" {
		return nil, "", nil
	}
	data, fp, err := readFileWithFingerprint(extraCAFile)
	if err != nil {
		return nil, "", i18n.Errorf("ler CA customizada %q: %w", extraCAFile, err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(data) {
		return nil, "", i18n.Errorf("nenhum certificado PEM válido encontrado em %q", extraCAFile)
	}
	return pool, fp, nil
}

// LoadClientCert lê o par certificado/chave PEM, suportando chave privada PEM
// legada criptografada quando Passphrase é informada.
func LoadClientCert(rule ClientCertRule) (tls.Certificate, string, error) {
	certData, certFP, err := readFileWithFingerprint(rule.CertFile)
	if err != nil {
		return tls.Certificate{}, "", i18n.Errorf("ler certificado de cliente %q: %w", rule.CertFile, err)
	}
	keyData, keyFP, err := readFileWithFingerprint(rule.KeyFile)
	if err != nil {
		return tls.Certificate{}, "", i18n.Errorf("ler chave privada de cliente %q: %w", rule.KeyFile, err)
	}
	keyData, err = decryptPEMKeyIfNeeded(keyData, rule.Passphrase)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	cert, err := tls.X509KeyPair(certData, keyData)
	if err != nil {
		return tls.Certificate{}, "", i18n.Errorf("par certificado/chave inválido (%s): %w", rule.CertFile, err)
	}
	return cert, certFP + "|" + keyFP, nil
}

func decryptPEMKeyIfNeeded(keyPEM []byte, passphrase string) ([]byte, error) {
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		return keyPEM, nil
	}
	//lint:ignore SA1019 chaves PEM legadas criptografadas ainda aparecem em pipelines mTLS.
	if !x509.IsEncryptedPEMBlock(block) {
		return keyPEM, nil
	}
	if passphrase == "" {
		return nil, i18n.New("a chave privada do certificado de cliente está criptografada: informe a senha")
	}
	//lint:ignore SA1019 chaves PEM legadas criptografadas ainda aparecem em pipelines mTLS.
	dec, err := x509.DecryptPEMBlock(block, []byte(passphrase))
	if err != nil {
		return nil, i18n.New("não foi possível descriptografar a chave privada do certificado de cliente (senha incorreta?)")
	}
	return pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: dec}), nil
}

func readFileWithFingerprint(path string) ([]byte, string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, "", err
	}
	if info.IsDir() {
		return nil, "", i18n.New("o caminho aponta para um diretório")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	fp := fmt.Sprintf("%s|%d|%d", path, info.Size(), info.ModTime().UnixNano())
	return data, fp, nil
}

// BuildProxyFunc monta a função Proxy do transporte mantendo sempre a trava
// anti-SSRF quando o pedido passa por um proxy.
func BuildProxyFunc(proxyURL, noProxy string, disableProxy bool, guard *listenerGuard) (func(*http.Request) (*url.URL, error), error) {
	if disableProxy {
		return nil, nil
	}
	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL == "" {
		return guard.proxy, nil
	}
	if err := domnet.ValidateProxyURL(proxyURL); err != nil {
		return nil, err
	}
	hp := httpproxy.Config{
		HTTPProxy:  proxyURL,
		HTTPSProxy: proxyURL,
		NoProxy:    noProxy,
	}
	lookup := hp.ProxyFunc()
	return func(req *http.Request) (*url.URL, error) {
		p, err := lookup(req.URL)
		if err != nil || p == nil || guard == nil {
			return p, err
		}
		if err := guard.checkProxiedURL(req.URL); err != nil {
			return nil, err
		}
		return p, nil
	}, nil
}
