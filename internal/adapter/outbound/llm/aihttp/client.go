package aihttp

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Prazos de cabeçalho (o silêncio do corpo é vigiado por Watch, pois não há
// Client.Timeout para não cortar fluxos longos).
const (
	// DefaultRemoteHeaderTimeout é o prazo para provedores remotos (mesmo valor de claude).
	DefaultRemoteHeaderTimeout = 2 * time.Minute
	// DefaultLocalHeaderTimeout cobre a carga do modelo e leitura do prompt em
	// servidores locais (o Ollama só envia o cabeçalho depois disso).
	DefaultLocalHeaderTimeout = 10 * time.Minute
)

// MaxHeaderBytes é o teto do cabeçalho de uma resposta. O padrão do Go é
// 10 MiB por pedido, e um servidor hostil na porta local poderia mandá-los a
// cada chamada; nenhum provedor manda mais que alguns KiB.
const MaxHeaderBytes = 64 << 10

// dialTimeout e keepAlive são os do transporte padrão do Go: ninguém
// aqui tem motivo para outro valor.
const (
	dialTimeout = 30 * time.Second
	keepAlive   = 30 * time.Second
)

// Options ajusta um cliente. Campo zero vale o padrão.
type Options struct {
	// HeaderTimeout é o prazo do cabeçalho da resposta. Zero é o padrão do
	// tipo de cliente (DefaultRemoteHeaderTimeout ou
	// DefaultLocalHeaderTimeout); negativo é sem prazo.
	HeaderTimeout time.Duration
	// Transport é o transporte de base, para os testes (o Config.HTTPClient
	// dos clientes: passe o Transport dele). nil é o próprio.
	//
	// Um *http.Transport é clonado e recebe todas as travas do tipo de
	// cliente — o local troca o proxy por nenhum e o discador pelo de
	// loopback —, e por isso o cliente de um httptest.Server serve sem perder
	// nada. Outro RoundTripper (um dublê que nem abre conexão) é usado como
	// veio, porque não há onde pôr as travas da conexão; no cliente local ele
	// é embrulhado por uma conferência do host de cada pedido, que recusa o
	// que não for de loopback.
	Transport http.RoundTripper
}

// ErrRedirect é a resposta 3xx, que nenhum cliente de IA segue. Nenhum
// provedor redireciona uma chamada da API; quem redireciona é outro servidor
// no caminho, e segui-lo mandaria o corpo inteiro (o contexto da coleção) a
// um destino que ninguém escolheu — e a credencial junto, quando o destino é
// o mesmo host com outra porta. http.Client.Do devolve o erro embrulhado num
// *url.Error, com a resposta 3xx já fechada: reconheça-o com errors.Is.
var ErrRedirect = i18n.New("o servidor de IA respondeu com um redirecionamento, que o Resqui não segue")

// NoRedirect é o CheckRedirect dos clientes daqui: recusa todo
// redirecionamento antes de mandar qualquer coisa ao Location.
func NoRedirect(*http.Request, []*http.Request) error { return ErrRedirect }

// ErrNotLoopback é a conexão recusada pelo cliente local porque o destino não
// é desta máquina. Chega embrulhado no erro de http.Client.Do; reconheça-o
// com errors.Is. O endereço vai na mensagem de quem embrulha.
var ErrNotLoopback = i18n.New("o destino não é desta máquina")

// NewRemoteClient monta o cliente de um destino na internet (a OpenAI): TLS
// verificado pela biblioteca padrão, proxy do ambiente como na Anthropic (o
// túnel CONNECT vê o host, não a chave nem o corpo), sem redirecionamento,
// sem cookies, sem Client.Timeout, com prazo de cabeçalho e cabeçalho de até
// MaxHeaderBytes.
func NewRemoteClient(opts Options) *http.Client {
	timeout := resolveHeaderTimeout(opts.HeaderTimeout, DefaultRemoteHeaderTimeout)
	var rt http.RoundTripper
	if t, ok := baseTransport(opts.Transport); ok {
		hardenTransport(t, timeout)
		rt = t
	} else {
		rt = opts.Transport
	}
	return &http.Client{Transport: rt, CheckRedirect: NoRedirect}
}

// NewLocalClient monta o cliente de um servidor desta máquina (LM Studio,
// Ollama): as travas do remoto, mais nenhum proxy — nem o do ambiente, que a
// extensão do VS Code passa inteiro ao servidor e que mandaria o contexto a
// outra máquina — e um discador que só conecta a IP de loopback
// (LoopbackOnly). A conferência no discador vê o IP depois de /etc/hosts e do
// DNS: um localhost apontado para fora é recusado sem mandar pacote.
//
// Não há conexão de antes da trava no pool: o transporte nasce com ela e é
// só deste cliente.
func NewLocalClient(opts Options) *http.Client {
	timeout := resolveHeaderTimeout(opts.HeaderTimeout, DefaultLocalHeaderTimeout)
	var rt http.RoundTripper
	if t, ok := baseTransport(opts.Transport); ok {
		hardenTransport(t, timeout)
		t.Proxy = nil
		d := &net.Dialer{Timeout: dialTimeout, KeepAlive: keepAlive, Control: LoopbackOnly}
		t.DialContext = d.DialContext
		// Um DialTLSContext, ou os campos antigos Dial e DialTLS de um
		// transporte injetado, passariam por fora do discador acima; o TLS do
		// loopback vai pelo DialContext, com o handshake feito pelo próprio
		// transporte.
		t.DialTLSContext = nil
		t.DialTLS = nil
		t.Dial = nil
		rt = t
	} else {
		rt = &loopbackOnlyRT{rt: opts.Transport}
	}
	return &http.Client{Transport: rt, CheckRedirect: NoRedirect}
}

// resolveHeaderTimeout resolve o zero (padrão) e o negativo (sem prazo).
func resolveHeaderTimeout(requested, fallback time.Duration) time.Duration {
	switch {
	case requested == 0:
		return fallback
	case requested < 0:
		return 0
	}
	return requested
}

// baseTransport devolve um *http.Transport próprio para receber as
// travas: um clone do injetado, ou do padrão do Go quando não há injetado. O
// clone é para não mudar o transporte de quem o passou. ok falso é um
// RoundTripper que não é *http.Transport.
func baseTransport(rt http.RoundTripper) (*http.Transport, bool) {
	if rt == nil {
		return http.DefaultTransport.(*http.Transport).Clone(), true
	}
	if t, ok := rt.(*http.Transport); ok {
		return t.Clone(), true
	}
	return nil, false
}

// hardenTransport põe num transporte as travas que valem para os dois tipos de
// cliente.
func hardenTransport(t *http.Transport, timeout time.Duration) {
	t.ResponseHeaderTimeout = timeout
	t.MaxResponseHeaderBytes = MaxHeaderBytes
	if t.TLSClientConfig != nil {
		// TLS sempre verificado, inclusive no transporte injetado: o
		// httptest.NewTLSServer passa a CA dele em RootCAs, não pula a
		// verificação.
		t.TLSClientConfig = t.TLSClientConfig.Clone()
		t.TLSClientConfig.InsecureSkipVerify = false
	}
}

// LoopbackOnly é o net.Dialer.Control do cliente local: valida o IP já
// resolvido antes do connect e recusa tudo fora de loopback (127.0.0.0/8, ::1
// e IPv4 mapeado em IPv6), seguindo o padrão de internal/adapter/outbound/httpclient.
// Aceita qualquer loopback (ex.: 127.0.1.1) após a lista exata de CheckLocalBase.
func LoopbackOnly(_, address string, _ syscall.RawConn) error {
	addr, err := netip.ParseAddrPort(address)
	if err != nil || !addr.Addr().Unmap().IsLoopback() {
		// O discador do Go sempre entrega IP e porta; outra coisa é motivo
		// para não discar, e não para deixar passar sem conferir.
		return i18n.Errorf("conectar a %q: %w", address, ErrNotLoopback)
	}
	return nil
}

// loopbackOnlyRT é o RoundTripper injetado de um cliente local que não é
// *http.Transport: sem discador para travar, confere o host escrito na URL de
// cada pedido, com a mesma lista exata da base local.
type loopbackOnlyRT struct{ rt http.RoundTripper }

func (s *loopbackOnlyRT) RoundTrip(req *http.Request) (*http.Response, error) {
	if !IsLoopbackHost(req.URL.Hostname()) {
		if req.Body != nil {
			// O contrato do RoundTripper: o corpo é fechado mesmo no erro.
			req.Body.Close()
		}
		return nil, i18n.Errorf("conectar a %q: %w", req.URL.Host, ErrNotLoopback)
	}
	return s.rt.RoundTrip(req)
}

// IsDialError identifica falha ao abrir conexão (porta fechada, DNS ou rede).
// Teste errors.Is(err, ErrNotLoopback) antes, pois também ocorre na discagem.
func IsDialError(err error) bool {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return true
	}
	var dns *net.DNSError
	return errors.As(err, &dns)
}
