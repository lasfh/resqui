package httpclient

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/url"
	"sync"
)

// maxTransports é quantos transportes o Runner guarda ao mesmo tempo. Hoje a
// chave tem oito combinações e o teto nunca é atingido; ele existe porque a
// chave vai crescer com o que varia por requisição (proxy, certificado de
// cliente), e um transporte guardado por combinação, sem teto, seria um pool
// de conexões que só cresce enquanto o processo vive.
const maxTransports = 32

// transportKey é o que distingue um transporte de outro: tudo que muda a
// conexão em si. Autenticação não entra — o esquema embrulha o transporte a
// cada execução (Signer.Wrap), e as conexões continuam sendo do pool comum.
// O NTLM é a exceção que confirma a regra: ele autentica a conexão, e por isso
// abre um transporte particular por requisição, fora deste cache.
type transportKey struct {
	version      HTTPVersion
	insecure     bool
	proxyURL     string
	noProxy      string
	disableProxy bool
	caKey        string
	certKey      string
}

// transportCache guarda um transporte pronto por chave, para reaproveitar
// conexões entre execuções. O valor zero está pronto para uso.
type transportCache struct {
	mu    sync.Mutex
	items map[transportKey]*cachedTransport
	// clock é um contador de uso, e não a hora: só a ordem importa para
	// saber qual transporte está parado há mais tempo.
	clock uint64
}

type cachedTransport struct {
	tr       http.RoundTripper
	lastUsed uint64
}

// get devolve o transporte da chave, criando-o na primeira vez. Cheio, o
// cache descarta o usado há mais tempo e fecha as conexões ociosas dele; uma
// execução que ainda o estiver usando termina normalmente, porque só as
// conexões paradas são fechadas. Os transportes novos discam pela trava dada.
func (c *transportCache) get(res resolvedTransport, guard *listenerGuard) http.RoundTripper {
	k := res.key
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = make(map[transportKey]*cachedTransport)
	}
	c.clock++
	if g, ok := c.items[k]; ok {
		g.lastUsed = c.clock
		return g.tr
	}
	if len(c.items) >= maxTransports {
		var oldest transportKey
		var minUsed uint64
		first := true
		for key, g := range c.items {
			if first || g.lastUsed < minUsed {
				oldest, minUsed, first = key, g.lastUsed, false
			}
		}
		closeIdleConnections(c.items[oldest].tr)
		delete(c.items, oldest)
	}
	g := &cachedTransport{
		tr:       newTransportWithTLS(k.version, k.insecure, res.rootCAs, res.clientCert, res.proxyFn, guard),
		lastUsed: c.clock,
	}
	c.items[k] = g
	return g.tr
}

// newTransport mantém a assinatura simples para chamadas internas (ex.: OutboundTransport).
func newTransport(v HTTPVersion, skipVerify bool, guard *listenerGuard) http.RoundTripper {
	return newTransportWithTLS(v, skipVerify, nil, nil, guard.proxy, guard)
}

func newTransportWithTLS(
	v HTTPVersion,
	skipVerify bool,
	rootCAs *x509.CertPool,
	clientCert *tls.Certificate,
	proxyFn func(*http.Request) (*url.URL, error),
	guard *listenerGuard,
) http.RoundTripper {
	if v == HTTP2 {
		return newH2Transport(skipVerify, rootCAs, clientCert, guard)
	}
	if v == HTTP3 {
		return newH3Transport(skipVerify, rootCAs, clientCert)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = guard.dial
	tr.Proxy = proxyFn
	// O padrão do Go (MaxIdleConnsPerHost = 2) derruba conexões keep-alive
	// sob concorrência no benchmark e força handshakes/portas efêmeras a cada ciclo.
	tr.MaxIdleConns = max(tr.MaxIdleConns, 200)
	tr.MaxIdleConnsPerHost = max(tr.MaxIdleConnsPerHost, 100)
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	}
	if skipVerify {
		tr.TLSClientConfig.InsecureSkipVerify = true
	}
	if rootCAs != nil {
		tr.TLSClientConfig.RootCAs = rootCAs
	}
	if clientCert != nil {
		tr.TLSClientConfig.Certificates = []tls.Certificate{*clientCert}
	}
	if v == HTTP11 {
		tr.ForceAttemptHTTP2 = false
		tr.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
		tr.TLSClientConfig.NextProtos = []string{"http/1.1"}
	}
	return tr
}

// size diz quantos transportes estão guardados.
func (c *transportCache) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

// closeIdleConnections fecha as conexões paradas de um transporte que saiu do cache.
func closeIdleConnections(tr http.RoundTripper) {
	if f, ok := tr.(interface{ CloseIdleConnections() }); ok {
		f.CloseIdleConnections()
	}
}
