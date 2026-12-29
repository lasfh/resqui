package httpclient

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// connInfo recolhe o que o transporte revela durante a execução. Os ganchos do
// httptrace rodam na goroutine que abre a conexão, e não nesta — daí o mutex.
//
// Numa cadeia de redirecionamentos cada salto sobrescreve o anterior: o que
// interessa é a conexão por onde veio a resposta que está na tela.
type connInfo struct {
	mu       sync.Mutex
	local    string
	remote   string
	reused   bool
	tlsState *tls.ConnectionState
	marks    timingMarks
}

// timingMarks são os instantes das fases do salto atual. Cada salto de um
// redirecionamento começa do zero (GetConn), porque os tempos que a tela
// mostra são os da resposta que está nela.
type timingMarks struct {
	dnsStart, dnsDone     time.Time
	connStart, connDone   time.Time
	tlsStart, tlsDone     time.Time
	gotConn, wroteRequest time.Time
	firstByte             time.Time
	// isUDP marca a conexão QUIC, a do HTTP/3 (ver timings).
	isUDP bool
}

// clock marca o instante de cada fase. É uma variável para que um teste
// possa fixar o tempo se precisar.
var clock = time.Now

func (c *connInfo) mark(f func(m *timingMarks)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(&c.marks)
}

func (c *connInfo) trace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		// Cada salto começa do zero, e não só as fases do tempo: o retrato é o
		// da conexão que atende este salto. Sem isso, a falha de um salto (ou da
		// segunda tentativa que o transporte faz sozinho numa conexão que já
		// tinha fechado) sairia com o endereço, o "reaproveitada" e o TLS do
		// anterior — e um redirecionamento de https para http, com o TLS de
		// quem redirecionou.
		GetConn: func(string) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.marks = timingMarks{}
			c.local, c.remote, c.reused, c.tlsState = "", "", false, nil
		},
		DNSStart: func(httptrace.DNSStartInfo) {
			c.mark(func(m *timingMarks) { m.dnsStart = clock() })
		},
		DNSDone: func(httptrace.DNSDoneInfo) {
			c.mark(func(m *timingMarks) { m.dnsDone = clock() })
		},
		// Com IPv4 e IPv6 o discador tenta mais de um endereço; vale a primeira
		// tentativa e a conexão que deu certo.
		ConnectStart: func(network, _ string) {
			c.mark(func(m *timingMarks) {
				m.isUDP = strings.HasPrefix(network, "udp")
				if m.connStart.IsZero() {
					m.connStart = clock()
				}
			})
		},
		ConnectDone: func(_, _ string, err error) {
			if err != nil {
				return
			}
			c.mark(func(m *timingMarks) { m.connDone = clock() })
		},
		TLSHandshakeStart: func() {
			c.mark(func(m *timingMarks) { m.tlsStart = clock() })
		},
		WroteRequest: func(httptrace.WroteRequestInfo) {
			c.mark(func(m *timingMarks) { m.wroteRequest = clock() })
		},
		GotFirstResponseByte: func() {
			c.mark(func(m *timingMarks) { m.firstByte = clock() })
		},
		GotConn: func(info httptrace.GotConnInfo) {
			ready := clock()
			// Os endereços saem antes do mutex: descobrir o IP de saída de uma
			// conexão UDP é uma chamada ao sistema.
			var local, remote string
			if info.Conn != nil {
				a, b := info.Conn.LocalAddr(), info.Conn.RemoteAddr()
				if a != nil {
					local = localAddress(a, b)
				}
				if b != nil {
					remote = b.String()
				}
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			c.marks.gotConn = ready
			if local != "" {
				c.local = local
			}
			if remote != "" {
				c.remote = remote
			}
			c.reused = info.Reused
		},
		TLSHandshakeDone: func(state tls.ConnectionState, err error) {
			if err != nil {
				return
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			c.tlsState = &state
			c.marks.tlsDone = clock()
		},
	}
}

// localAddress é o endereço local como a tela o mostra. O soquete UDP do
// HTTP/3 é um só para todos os servidores e escuta em todas as interfaces, então
// o endereço dele é "[::]:porta", que não diz por onde o pedido saiu. O IP de
// saída vem de um soquete UDP conectado ao servidor: conectar em UDP só faz o
// sistema escolher a rota, e não manda pacote nenhum. A porta continua a do
// soquete do QUIC, que é a de verdade. Se a consulta falhar, fica como veio.
func localAddress(local, remote net.Addr) string {
	l, ok := local.(*net.UDPAddr)
	if !ok || !l.IP.IsUnspecified() {
		return local.String()
	}
	dst, ok := remote.(*net.UDPAddr)
	if !ok {
		return local.String()
	}
	route, err := net.DialUDP("udp", nil, dst)
	if err != nil {
		return local.String()
	}
	defer route.Close()
	out, ok := route.LocalAddr().(*net.UDPAddr)
	if !ok {
		return local.String()
	}
	return (&net.UDPAddr{IP: out.IP, Port: l.Port, Zone: out.Zone}).String()
}

// network monta o retrato da conexão. resp pode ser nulo: numa falha de rede o
// pouco que se descobriu antes do erro é justamente o que ajuda a entendê-la.
func (c *connInfo) network(resp *http.Response) *execution.Network {
	c.mu.Lock()
	defer c.mu.Unlock()

	out := execution.Network{LocalAddress: c.local, RemoteAddress: c.remote, Reused: c.reused}
	state := c.tlsState
	if resp != nil {
		out.HTTPVersion = formatHTTPVersion(resp.Proto)
		// Conexão reaproveitada não refaz o handshake, então o gancho não
		// dispara e o estado só chega por aqui.
		if resp.TLS != nil {
			state = resp.TLS
		}
	}
	if state != nil {
		out.TLSVersion = tls.VersionName(state.Version)
		out.TLSCipher = tls.CipherSuiteName(state.CipherSuite)
		if len(state.PeerCertificates) > 0 {
			cert := state.PeerCertificates[0]
			out.CertificateCN = certName(cert)
			out.IssuerCN = issuerName(cert)
			out.CertExpiresAt = shared.NewTimestamp(cert.NotAfter)
		}
	}
	if out.HTTPVersion == "" && out.LocalAddress == "" && out.RemoteAddress == "" && out.TLSVersion == "" {
		return nil
	}
	return &out
}

// timings reparte a execução nas fases do último salto. bodyDone é quando o
// corpo terminou de ser lido (zero quando não há o que medir, como num fluxo
// que segue aberto). Sem o primeiro byte não há medição a mostrar, e o
// resultado é nulo — uma tela com 0 ms afirmaria o que ninguém mediu.
//
// Fase que não aconteceu fica em zero: numa conexão reaproveitada só existem
// a espera e o download, e com HTTP/2 forçado o transporte não avisa do TLS. No
// HTTP/3 ele fica em zero mesmo avisado: o QUIC negocia o TLS dentro da conexão,
// o intervalo é um só, e contá-lo nas duas fases dobraria o tempo. Vale na
// conexão, como no curl e nos navegadores.
func (c *connInfo) timings(bodyDone time.Time) *execution.Timings {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.marks
	if m.firstByte.IsZero() {
		return nil
	}
	t := &execution.Timings{
		DNS:     elapsedMS(m.dnsStart, m.dnsDone),
		Connect: elapsedMS(m.connStart, m.connDone),
	}
	if !m.isUDP {
		t.TLS = elapsedMS(m.tlsStart, m.tlsDone)
	}
	// A espera conta do fim do envio; se o transporte não avisou do envio,
	// do momento em que a conexão ficou pronta.
	sent := m.wroteRequest
	if sent.IsZero() {
		sent = m.gotConn
	}
	t.FirstByte = elapsedMS(sent, m.firstByte)
	t.Download = elapsedMS(m.firstByte, bodyDone)
	return t
}

// elapsedMS em milissegundos, ou zero se um dos lados não foi marcado.
func elapsedMS(from, to time.Time) float64 {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return 0
	}
	return millis(to.Sub(from))
}

// formatHTTPVersion deixa legível o que o net/http chama de Proto. HTTP/2 e HTTP/3 não
// têm versão menor, e "HTTP/2.0" só confundiria quem for comparar com a opção
// escolhida na requisição. A tela compara com "HTTP/3" para explicar as fases do
// tempo.
func formatHTTPVersion(proto string) string {
	switch proto {
	case "HTTP/2.0":
		return "HTTP/2"
	case "HTTP/3.0":
		return "HTTP/3"
	}
	return proto
}

// issuerName devolve quem assinou o certificado. Sem common name vale a
// organização, que é onde várias autoridades põem o próprio nome.
func issuerName(cert *x509.Certificate) string {
	if cn := strings.TrimSpace(cert.Issuer.CommonName); cn != "" {
		return cn
	}
	if len(cert.Issuer.Organization) > 0 {
		return cert.Issuer.Organization[0]
	}
	return ""
}

// certName devolve o dono do certificado. Certificados modernos
// costumam vir sem common name, com os domínios só nos nomes alternativos.
func certName(cert *x509.Certificate) string {
	if cn := strings.TrimSpace(cert.Subject.CommonName); cn != "" {
		return cn
	}
	if len(cert.DNSNames) > 0 {
		return cert.DNSNames[0]
	}
	return ""
}
