package httpclient

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// A trava de autoconexão impede que o Resqui abra conexão para a própria API.
//
// GET / traz o token da API embutido para o navegador, e o runner executa
// conteúdo de terceiros (coleções importadas, fluxos MCP, pm.sendRequest). Sem
// a trava, esse conteúdo leria o token, confiaria na própria coleção e
// acessaria credenciais de outras coleções.
//
// A conferência roda no discador, após a resolução DNS, em cada endereço e
// redirecionamento — bloqueando aliases e DNS que resolvem para o loopback.
// Dois atalhos também são fechados:
//   - conexões ociosas reaproveitadas conferem a trava a cada escrita
//     (guardedConn), pois o runner nasce antes de ProtectListener;
//   - pedidos via proxy (HTTP_PROXY/HTTPS_PROXY) na porta da API são
//     conferidos pela URL; nomes são recusados por causa de DNS rebinding.
//
// Só a porta da API é bloqueada (mocks e outros serviços locais seguem
// acessíveis). Não cobre proxies com regra de remapeamento para a porta da API,
// hairpinning no roteador nem outros processos locais. HTTP/3 usa UDP, onde a
// API não escuta.

// ErrSelfConnection é o erro de uma conexão recusada pela trava. Quem quiser
// reconhecê-lo usa errors.Is; a mensagem é a que a tela mostra.
var ErrSelfConnection = i18n.New("o Resqui não envia requisições para a própria API")

// selfConnectionError diz qual endereço foi recusado, para quem lê o erro entender
// que o problema é o destino, e não a rede.
type selfConnectionError struct {
	target string
	// viaProxy marca a recusa de um nome que iria por proxy: a trava não sabe
	// aonde ele chega, e a mensagem diz como seguir (conectar direto).
	viaProxy bool
}

func (e *selfConnectionError) Error() string { return e.explanation().Error() }

// Unwrap devolve a explicação como erro do i18n, com o mesmo texto: é por
// ela que i18n.Localize traduz a recusa inteira, inclusive quando ela chega
// embrulhada por quem não conhece este tipo (a busca de token do OAuth 2.0,
// que disca pelo OutboundTransport).
func (e *selfConnectionError) Unwrap() error { return e.explanation() }

// explanation é a frase inteira, uma mensagem só por caso: a ordem do destino
// dentro dela muda de um idioma para outro.
func (e *selfConnectionError) explanation() error {
	if e.viaProxy {
		return i18n.Errorf("o Resqui não envia requisições para a própria API (%s iria por um proxy na porta em que a API do Resqui escuta,"+
			" e quem resolve o nome é o proxy; para conectar direto, ponha o host em NO_PROXY)", e.target)
	}
	return i18n.Errorf("o Resqui não envia requisições para a própria API (%s é a porta em que a API do Resqui escuta)", e.target)
}

func (e *selfConnectionError) Is(target error) bool { return target == ErrSelfConnection }

// protectedListener é o endereço da API a proteger, já normalizado: IPv4 mapeado em IPv6
// vira IPv4 e a zona sai, para que a comparação seja de IP com IP.
type protectedListener struct {
	ip   netip.Addr
	port uint16
}

// listenerGuard guarda a escuta protegida. O endereço só é conhecido depois do
// net.Listen, e o Runner nasce antes; por isso ele pode ser definido depois,
// enquanto execuções já correm — daí o ponteiro atômico. Nula ou sem escuta, a
// trava fica desligada: é o caso da linha de comando, que não tem API.
type listenerGuard struct {
	current atomic.Pointer[protectedListener]
	// localAddrs lista os IPs das interfaces da máquina. Nulo usa as do sistema;
	// existe para o teste fixar a lista.
	localAddrs func() ([]netip.Addr, error)
	// envProxy é o proxy do ambiente. Nulo usa http.ProxyFromEnvironment, que
	// lê as variáveis uma vez por processo; existe para o teste dar um proxy
	// sem mexer no ambiente dos outros testes.
	envProxy func(*http.Request) (*url.URL, error)
}

// ProtectListener liga a trava de autoconexão para o endereço em que a API
// escuta — o ln.Addr() de depois do net.Listen, com a porta real. Pode ser
// chamado a qualquer momento, inclusive com execuções em andamento: vale para
// as conexões abertas daí em diante e também para as que já estão no pool,
// que conferem a trava a cada escrita. nil desliga a trava.
//
// Recusa, quando a porta é a da escuta: IP de loopback, IP não especificado
// (0.0.0.0, ::) e, se a escuta é em endereço não especificado, os IPs das
// interfaces da máquina; se é num IP específico, esse IP.
func (r *Runner) ProtectListener(addr net.Addr) error {
	if addr == nil {
		r.guard.current.Store(nil)
		return nil
	}
	ap, err := netip.ParseAddrPort(addr.String())
	if err != nil {
		return i18n.Errorf("proteger a escuta %s: %w", addr, err)
	}
	if ap.Port() == 0 {
		// Porta zero é a do pedido ao sistema, não a da escuta: a trava
		// protegeria uma porta que ninguém usa e deixaria a verdadeira aberta.
		return i18n.Errorf("proteger a escuta %s: a porta precisa ser a da escuta já aberta", addr)
	}
	r.guard.current.Store(&protectedListener{ip: normalizeIP(ap.Addr()), port: ap.Port()})
	return nil
}

// OutboundTransport devolve um transporte HTTP com a mesma trava do runner,
// para quem envia pedidos com URL vinda de coleção fora do runner — a busca e
// a renovação de token do OAuth 2.0, cuja URL de token é escrita na coleção.
//
// É um transporte novo, fora do cache das execuções, com pool próprio: quem o
// pede o guarda e reaproveita.
func (r *Runner) OutboundTransport() http.RoundTripper {
	return newTransport(HTTPAuto, false, &r.guard)
}

// control é o Control do discador: roda para cada endereço tentado, com o IP
// já resolvido, antes do connect. Recusar aqui é recusar a conexão inteira.
func (g *listenerGuard) control(_, address string, _ syscall.RawConn) error {
	if g.current.Load() == nil {
		return nil
	}
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		// O discador do Go sempre entrega IP e porta; outra coisa é motivo
		// para não discar, e não para deixar passar sem conferir.
		return i18n.Errorf("conferir o destino %q: %w", address, err)
	}
	return g.checkTarget(target)
}

// checkTarget aplica a regra a um IP e porta já conhecidos.
func (g *listenerGuard) checkTarget(target netip.AddrPort) error {
	ln := g.current.Load()
	if ln != nil && ln.blocks(target, g.interfaces) {
		return &selfConnectionError{target: target.String()}
	}
	return nil
}

// blocks decide se o destino é a própria escuta.
func (ln *protectedListener) blocks(target netip.AddrPort, localAddrs func() ([]netip.Addr, error)) bool {
	if target.Port() != ln.port {
		return false
	}
	ip := normalizeIP(target.Addr())
	// Conectar a 0.0.0.0 ou a :: é conectar à própria máquina; o loopback
	// inteiro (127.0.0.0/8 e ::1) também, qualquer que seja a escuta.
	if ip.IsLoopback() || ip.IsUnspecified() {
		return true
	}
	if !ln.ip.IsUnspecified() {
		return ip == ln.ip
	}
	ips, err := localAddrs()
	if err != nil {
		// Sem a lista não há como separar a máquina dos vizinhos, e a porta é
		// a da API: recusar é o lado seguro, e só afeta essa porta.
		return true
	}
	return slices.Contains(ips, ip)
}

// normalizeIP leva as formas de IPv6 que carregam um IPv4 ao IPv4 que elas
// carregam: a mapeada (::ffff:127.0.0.1) e a compatível, já obsoleta
// (::127.0.0.1). Os sistemas de hoje não entregam a compatível ao loopback,
// mas tratá-la como o IPv4 que ela diz ser custa só a porta da API, e não
// depende de como cada pilha de rede a interpreta. A zona sai: fe80::1%en0 e
// fe80::1%lo0 são comparadas pelo IP.
func normalizeIP(ip netip.Addr) netip.Addr {
	ip = ip.Unmap().WithZone("")
	if ip.Is6() && !ip.IsLoopback() && !ip.IsUnspecified() {
		b := ip.As16()
		if [12]byte(b[:12]) == [12]byte{} {
			return netip.AddrFrom4([4]byte(b[12:]))
		}
	}
	return ip
}

// interfaces lista os IPs das interfaces da máquina. É consultada só quando a
// porta já bateu com a da API escutando em endereço não especificado, e a cada
// vez, porque os endereços mudam (rede trocada, VPN que sobe).
func (g *listenerGuard) interfaces() ([]netip.Addr, error) {
	if g.localAddrs != nil {
		return g.localAddrs()
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	ips := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if p, ok := netip.AddrFromSlice(ip); ok {
			ips = append(ips, normalizeIP(p))
		}
	}
	return ips, nil
}

// dial abre a conexão TCP de todos os transportes do runner, com os mesmos
// prazos do transporte padrão do Go. A conexão sai vigiada: volta a conferir
// a trava a cada escrita (ver guardedConn). Trava nula disca sem conferir.
func (g *listenerGuard) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	if g == nil {
		return d.DialContext(ctx, network, addr)
	}
	d.Control = g.control
	conn, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	tcp, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok {
		// Rede tcp sempre devolve *net.TCPAddr; sem ele não há o que vigiar,
		// e o Control já conferiu esta discagem.
		return conn, nil
	}
	return &guardedConn{Conn: conn, guard: g, target: tcp.AddrPort()}, nil
}

// guardedConn confere a trava antes de cada escrita. O Control do discador
// só vê conexões novas, e o transporte reaproveita as ociosas: uma conexão
// aberta para a escuta antes de a trava valer seria um atalho para a API pelo
// pool. Todo pedido começa escrevendo, então recusar a escrita é recusar o
// pedido — e fechar a conexão a tira do pool, para que o transporte, se tentar
// de novo, disque pela trava.
type guardedConn struct {
	net.Conn
	guard  *listenerGuard
	target netip.AddrPort
	// approved guarda a escuta já conferida contra este destino. A decisão só
	// muda quando a escuta muda, e assim cada escrita custa uma leitura
	// atômica — sem ela, uma escuta em 0.0.0.0 listaria as interfaces da
	// máquina a cada pedaço de um envio grande para um vizinho na mesma porta.
	approved atomic.Pointer[protectedListener]
	// rejected guarda a recusa depois que ela fecha a conexão. No HTTP/2 quem
	// primeiro relata o fim é a leitura, com "use of closed network
	// connection"; devolvendo a recusa também ali, a tela mostra o motivo.
	rejected atomic.Pointer[selfConnectionError]
}

func (c *guardedConn) Write(b []byte) (int, error) {
	if ln := c.guard.current.Load(); ln != nil && c.approved.Load() != ln {
		if ln.blocks(c.target, c.guard.interfaces) {
			err := &selfConnectionError{target: c.target.String()}
			c.rejected.Store(err)
			c.Conn.Close()
			return 0, err
		}
		c.approved.Store(ln)
	}
	return c.Conn.Write(b)
}

func (c *guardedConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if err != nil {
		if rejected := c.rejected.Load(); rejected != nil {
			return n, rejected
		}
	}
	return n, err
}

// proxy escolhe o proxy do pedido, como o transporte padrão, e confere o
// destino quando ele vai por um: a conexão é com o proxy, e quem disca o
// destino é ele (ver o comentário do topo).
func (g *listenerGuard) proxy(req *http.Request) (*url.URL, error) {
	choose := http.ProxyFromEnvironment
	if g != nil && g.envProxy != nil {
		choose = g.envProxy
	}
	p, err := choose(req)
	if err != nil || p == nil || g == nil {
		return p, err
	}
	if err := g.checkProxiedURL(req.URL); err != nil {
		return nil, err
	}
	return p, nil
}

// checkProxiedURL confere o destino escrito na URL de um pedido que vai por
// proxy. Fora da porta da API nada muda. Nela, IP escrito em qualquer forma
// passa pela regra de sempre, e nome é recusado: só o proxy sabe aonde ele
// chega.
func (g *listenerGuard) checkProxiedURL(u *url.URL) error {
	ln := g.current.Load()
	if ln == nil {
		return nil
	}
	port, ok := urlPort(u)
	if !ok {
		// O url.Parse só aceita dígitos na porta, mas não confere o teto: um
		// proxy que lesse 72914 módulo 65536 chegaria a outra porta. Sem uma
		// porta legível não há o que comparar, e o lado seguro é não enviar —
		// sem proxy, o discador recusaria a mesma porta.
		return i18n.Errorf("porta inválida na URL: %q", u.Port())
	}
	if port != ln.port {
		return nil
	}
	ips := literalIPs(u.Hostname())
	if len(ips) == 0 {
		return &selfConnectionError{target: u.Host, viaProxy: true}
	}
	for _, ip := range ips {
		if ln.blocks(netip.AddrPortFrom(ip, port), g.interfaces) {
			return &selfConnectionError{target: u.Host}
		}
	}
	return nil
}

// urlPort é a porta do destino, com a padrão do esquema quando a URL não
// traz uma. Zeros à esquerda valem como decimal, que é como o discador lê.
func urlPort(u *url.URL) (uint16, bool) {
	p := u.Port()
	if p == "" {
		switch strings.ToLower(u.Scheme) {
		case "https", "wss":
			return 443, true
		default:
			return 80, true
		}
	}
	n, err := strconv.ParseUint(p, 10, 16)
	if err != nil || n == 0 {
		return 0, false
	}
	return uint16(n), true
}

// literalIPs devolve os IPs que o host pode significar quando é um IP
// escrito, e nada quando é um nome. Além das formas canônicas, entram as que
// os resolvedores aceitam por herança do inet_aton e que o navegador também lê
// (127.1, 2130706433, 0x7f000001, 0177.0.0.1): o proxy pode resolver qualquer
// uma delas para o loopback. Como os resolvedores divergem sobre o zero à
// esquerda — octal para o inet_aton, decimal para outros —, as duas leituras
// entram, e basta uma ser recusada.
func literalIPs(host string) []netip.Addr {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}
	}
	var ips []netip.Addr
	for _, octal := range []bool{true, false} {
		if ip, ok := parseLooseIPv4(host, octal); ok && !slices.Contains(ips, ip) {
			ips = append(ips, ip)
		}
	}
	return ips
}

// parseLooseIPv4 lê um IPv4 como o inet_aton e o analisador de URL do WHATWG: de
// uma a quatro partes separadas por ponto (um ponto final é ignorado), cada
// uma decimal, hexadecimal (0x) ou, com octal ligado, octal (zero à
// esquerda); a última parte preenche os bytes que sobram.
func parseLooseIPv4(host string, octal bool) (netip.Addr, bool) {
	host = strings.TrimSuffix(host, ".")
	parts := strings.Split(host, ".")
	if host == "" || len(parts) > 4 {
		return netip.Addr{}, false
	}
	nums := make([]uint64, len(parts))
	for i, p := range parts {
		base := 10
		switch {
		case len(p) >= 2 && (p[:2] == "0x" || p[:2] == "0X"):
			base, p = 16, p[2:]
			if p == "" {
				p = "0"
			}
		case octal && len(p) > 1 && p[0] == '0':
			base = 8
		}
		if p == "" {
			return netip.Addr{}, false
		}
		n, err := strconv.ParseUint(p, base, 32)
		if err != nil {
			return netip.Addr{}, false
		}
		nums[i] = n
	}
	last := nums[len(nums)-1]
	if last >= 1<<(8*(5-len(nums))) {
		return netip.Addr{}, false
	}
	v := last
	for i, n := range nums[:len(nums)-1] {
		if n > 255 {
			return netip.Addr{}, false
		}
		v |= n << (8 * (3 - i))
	}
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}), true
}

// dialTLS é o discador do HTTP/2 forçado sobre TLS. Sem ele o http2.Transport
// discaria com um net.Dialer próprio, por fora da trava. As duas conferências
// do fim são as que o http2.Transport faz quando disca sozinho: sem elas um
// servidor só de HTTP/1.1 viraria um erro de protocolo confuso, em vez de dizer
// que não fala HTTP/2.
func (g *listenerGuard) dialTLS(ctx context.Context, network, addr string, cfg *tls.Config) (net.Conn, error) {
	raw, err := g.dial(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	conn := tls.Client(raw, cfg)
	if err := conn.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	state := conn.ConnectionState()
	if state.NegotiatedProtocol != "h2" {
		conn.Close()
		return nil, i18n.Errorf("o servidor não negociou HTTP/2 (ALPN %q)", state.NegotiatedProtocol)
	}
	if !state.NegotiatedProtocolIsMutual {
		conn.Close()
		return nil, i18n.New("o servidor não negociou HTTP/2 de comum acordo")
	}
	return conn, nil
}
