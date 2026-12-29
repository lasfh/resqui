package httpclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"os"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// O HTTP/3 vem da quic-go porque nem o net/http nem golang.org/x/net expõem
// HTTP/3 público. Não passa pela trava de listener.go (a API só escuta em TCP,
// não UDP) nem por HTTP_PROXY (túnel TCP não transporta QUIC).

// h3IdleTimeout é quanto tempo o transporte fica parado antes de fechar as
// conexões. É bem menor que os 90 s do TCP porque o UDP não avisa que o
// servidor morreu: depois de um restart sem despedida, um pedido na conexão
// guardada espera até quicMaxIdleTimeout por uma resposta que não vem, e reiniciar o
// servidor e reenviar é o que mais se faz com esta ferramenta. Quanto menor o
// prazo, mais raro cair nessa espera; abrir outra conexão custa uma ida e
// volta. O reaproveitamento continua valendo onde rende: pedidos em sequência,
// como numa execução de coleção.
const h3IdleTimeout = 2 * time.Second

// Os prazos do QUIC são os padrões da quic-go, escritos aqui para que uma
// atualização da biblioteca não mude em silêncio quanto a pessoa espera.
const (
	// h3HandshakeIdleTimeout é a espera por um servidor que não responde. O UDP não
	// tem "conexão recusada": porta fechada e servidor sem HTTP/3 só se
	// descobrem pelo silêncio.
	h3HandshakeIdleTimeout = 5 * time.Second
	// quicMaxIdleTimeout é quanto silêncio da rede derruba uma conexão pronta.
	quicMaxIdleTimeout = 30 * time.Second
	// quicKeepAlivePeriod mantém viva a conexão com resposta em andamento: sem ele, um SSE
	// calado ou um endpoint lento cairia em quicMaxIdleTimeout. Quem impede que uma
	// conexão parada fique pingando o dia inteiro é h3IdleTimeout.
	quicKeepAlivePeriod = 10 * time.Second
)

// A espera antes de tentar a outra família de endereços. 300 ms é a do
// net.Dialer. No loopback a resposta vem em poucos milissegundos ou não vem, e
// esperar 300 ms atrasaria toda conexão nova a um servidor só de 127.0.0.1
// chamado por localhost, que no TCP é recusado na hora.
const (
	happyEyeballsDelay         = 300 * time.Millisecond
	happyEyeballsLoopbackDelay = 30 * time.Millisecond
)

// h3Transport fala HTTP/3, e só ele: não cai para outra versão. Por cima do
// http3.Transport ele acrescenta o que falta para um processo que fica aberto o
// dia inteiro — conexão parada fecha sozinha — e erros que a pessoa entende.
type h3Transport struct {
	skipVerify bool
	rootCAs    *x509.CertPool
	clientCert *tls.Certificate
	// idleTimeout e handshakeTimeout são h3IdleTimeout e h3HandshakeIdleTimeout; ficam em campos
	// para o teste encurtar a espera sem mexer em estado do pacote.
	idleTimeout      time.Duration
	handshakeTimeout time.Duration
	// resolver resolve os nomes; nulo é o net.DefaultResolver. Existe para o
	// teste dar um DNS só dele.
	resolver *net.Resolver

	mu sync.Mutex
	// stack é nula até o primeiro pedido e volta a ser depois de um tempo
	// parado; o pedido seguinte monta outra.
	stack *h3Stack
	// inFlight conta os pedidos que ainda não devolveram o corpo.
	inFlight  int
	idleTimer *time.Timer
}

// newH3Transport monta o transporte sem tocar na rede: o soquete UDP nasce no
// primeiro pedido.
func newH3Transport(skipVerify bool, rootCAs *x509.CertPool, clientCert *tls.Certificate) *h3Transport {
	return &h3Transport{skipVerify: skipVerify, rootCAs: rootCAs, clientCert: clientCert, idleTimeout: h3IdleTimeout, handshakeTimeout: h3HandshakeIdleTimeout}
}

func (t *h3Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL != nil && req.URL.Scheme != "https" {
		// O contrato do RoundTripper manda fechar o corpo também no erro.
		closeRequestBody(req)
		// Não existe HTTP/3 sem TLS. O endereço vai na mensagem porque a recusa
		// também alcança o salto de um redirecionamento de https para http, e
		// aí a URL que a pessoa escreveu não é a que falhou.
		return nil, i18n.Errorf("o HTTP/3 só funciona com https, e o endereço é %s", req.URL.Scheme+"://"+req.URL.Host)
	}
	s, err := t.acquire()
	if err != nil {
		closeRequestBody(req)
		return nil, err
	}
	resp, err := s.h3.RoundTrip(req)
	if err != nil {
		t.release(req.Context().Err() != nil)
		return nil, explainH3Error(req.Context(), err)
	}
	resp.Body = &h3Body{ReadCloser: resp.Body, ctx: req.Context(), t: t}
	return resp, nil
}

func closeRequestBody(req *http.Request) {
	if req.Body != nil {
		req.Body.Close()
	}
}

// acquire conta mais um pedido e devolve a pilha em uso, montando-a se preciso.
func (t *h3Transport) acquire() (*h3Stack, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stack == nil {
		s, err := newH3Stack(t.skipVerify, t.rootCAs, t.clientCert, t.handshakeTimeout)
		if err != nil {
			return nil, err
		}
		s.resolver = t.resolver
		t.stack = s
	}
	t.inFlight++
	return t.stack, nil
}

// release desconta um pedido terminado e recomeça a contar o tempo parado.
//
// O pedido abandonado — cancelado, ou com o prazo estourado — leva junto, na
// hora, o que ficou parado. Quem desiste sem resposta não tem como saber se o
// servidor é lento ou se morreu sem se despedir, e o http3.Transport guardaria
// a conexão (e a discagem que ainda corre) para o pedido seguinte: reenviar
// cairia na mesma conexão morta, por até quicMaxIdleTimeout, com o servidor já de
// volta. No TCP o sistema avisa da queda; aqui, o que resta é não confiar no
// que ficou. O preço é um aperto de mão a mais depois de cancelar um endpoint
// que só era lento.
func (t *h3Transport) release(abandoned bool) {
	t.mu.Lock()
	t.inFlight--
	if t.idleTimer == nil {
		t.idleTimer = time.AfterFunc(t.idleTimeout, t.CloseIdleConnections)
	} else {
		t.idleTimer.Reset(t.idleTimeout)
	}
	t.mu.Unlock()
	if abandoned {
		t.CloseIdleConnections()
	}
}

// CloseIdleConnections fecha o que está parado. Sem pedido em andamento vai a
// pilha inteira, soquete incluído, e não só as conexões que o http3.Transport
// conhece: depois de um erro ele esquece a conexão sem fechá-la, e ela ficaria
// pingando sem ninguém para encerrá-la. Com algum pedido em andamento, só as
// conexões paradas fecham; o resto sai quando esse pedido terminar.
func (t *h3Transport) CloseIdleConnections() {
	t.mu.Lock()
	s := t.stack
	idle := t.inFlight == 0
	if idle {
		t.stack = nil
	}
	t.mu.Unlock()
	switch {
	case s == nil:
	case idle:
		s.close()
	default:
		s.h3.CloseIdleConnections()
	}
}

// h3Body avisa quando a pessoa terminou de ler a resposta: é o corpo aberto
// que segura a conexão.
type h3Body struct {
	io.ReadCloser
	ctx context.Context
	t   *h3Transport
	// once garante que fechar duas vezes desconta um pedido só.
	once sync.Once
}

func (c *h3Body) Read(b []byte) (int, error) {
	n, err := c.ReadCloser.Read(b)
	if err != nil && err != io.EOF {
		err = explainH3Error(c.ctx, err)
	}
	return n, err
}

// Close fecha o corpo e desconta o pedido. Fechado com o contexto já encerrado,
// o pedido foi abandonado no meio da resposta (ver release).
func (c *h3Body) Close() error {
	err := c.ReadCloser.Close()
	c.once.Do(func() { c.t.release(c.ctx.Err() != nil) })
	return err
}

// h3Stack é o que se abre e se fecha junto: um soquete UDP, o QUIC sobre ele e
// o HTTP/3 sobre o QUIC. Um soquete serve a todos os servidores, porque o QUIC
// separa as conexões pelo identificador, e não pelo endereço.
type h3Stack struct {
	socket *net.UDPConn
	quic   *quic.Transport
	h3     *http3.Transport
	// resolver é o de h3Transport; nulo é o net.DefaultResolver.
	resolver *net.Resolver
}

// silenceBufferWarning desliga o aviso que a quic-go escreve no stderr quando o
// sistema não dá os 7 MiB de buffer UDP que ela pede, o normal num Linux sem
// ajuste. O aviso é para quem opera um servidor; aqui só sujaria o terminal, e
// a falta do buffer não muda nada no volume de um cliente de API. Quem definiu
// a variável, com qualquer valor, continua mandando.
var silenceBufferWarning = sync.OnceFunc(func() {
	const envVar = "QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING"
	if _, set := os.LookupEnv(envVar); !set {
		os.Setenv(envVar, "true")
	}
})

func newH3Stack(skipVerify bool, rootCAs *x509.CertPool, clientCert *tls.Certificate, handshakeTimeout time.Duration) (*h3Stack, error) {
	silenceBufferWarning()
	socket, err := net.ListenUDP("udp", nil)
	if err != nil {
		return nil, i18n.Errorf("abrir o soquete UDP do HTTP/3: %w", err)
	}
	tlsCfg := &tls.Config{InsecureSkipVerify: skipVerify, RootCAs: rootCAs}
	if clientCert != nil {
		tlsCfg.Certificates = []tls.Certificate{*clientCert}
	}
	s := &h3Stack{socket: socket, quic: &quic.Transport{Conn: socket}}
	s.h3 = &http3.Transport{
		// O runner escreve o Accept-Encoding e descomprime sozinho.
		DisableCompression: true,
		// InsecureSkipVerify é deliberado, pelo mesmo motivo de newTransport.
		// Sem ClientSessionCache não há retomada de sessão nem 0-RTT: um pedido
		// em 0-RTT pode ser repetido por quem o capturar.
		TLSClientConfig: tlsCfg,
		QUICConfig: &quic.Config{
			HandshakeIdleTimeout: handshakeTimeout,
			MaxIdleTimeout:       quicMaxIdleTimeout,
			KeepAlivePeriod:      quicKeepAlivePeriod,
		},
		Dial: s.dial,
	}
	return s, nil
}

// close encerra tudo, nesta ordem: o http3.Transport se despede dos
// servidores, o quic.Transport para de ler e o soquete, que é nosso, fecha. O
// Close do http3.Transport não toca nos dois últimos quando o discador é de
// fora.
func (s *h3Stack) close() {
	s.h3.Close()
	s.quic.Close()
	s.socket.Close()
}

// dial abre a conexão QUIC. O contexto é o do primeiro pedido ao servidor sem
// o cancelamento dele: traz os ganchos do httptrace, e a discagem sobrevive a
// quem desistiu, porque outros pedidos podem estar esperando por ela.
//
// Os ganchos contam o que acontece: cada endereço tentado é uma conexão
// (ConnectStart e ConnectDone, com a rede "udp"), e o aperto de mão do TLS
// corre dentro dela, do começo ao fim. São o mesmo intervalo, porque no QUIC
// conectar e apertar a mão são a mesma ida e volta; quem soma as fases
// (connInfo.timings) conta esse intervalo uma vez só.
func (s *h3Stack) dial(ctx context.Context, addr string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
	targets, err := udpTargets(ctx, s.resolver, addr)
	if err != nil {
		return nil, err
	}
	trace := httptrace.ContextClientTrace(ctx)
	if trace != nil && trace.TLSHandshakeStart != nil {
		trace.TLSHandshakeStart()
	}
	conn, err := raceDial(ctx, targets, func(ctx context.Context, d *net.UDPAddr) (*quic.Conn, error) {
		if trace != nil && trace.ConnectStart != nil {
			trace.ConnectStart("udp", d.String())
		}
		// Dial, e não DialEarly: ele só volta com o aperto de mão completo, que
		// é o que decide a disputa.
		conn, err := s.quic.Dial(ctx, d, tlsCfg, cfg)
		if trace != nil && trace.ConnectDone != nil {
			trace.ConnectDone("udp", d.String(), err)
		}
		return conn, err
	})
	if err != nil {
		err = explainH3DialError(err, addr)
	}
	if trace != nil && trace.TLSHandshakeDone != nil {
		var state tls.ConnectionState
		if conn != nil {
			state = conn.ConnectionState().TLS
		}
		trace.TLSHandshakeDone(state, err)
	}
	return conn, err
}

// udpTargets resolve o endereço e devolve o primeiro IP de cada família, a do
// primeiro resultado na frente — a preferência é do sistema.
func udpTargets(ctx context.Context, r *net.Resolver, addr string) ([]*net.UDPAddr, error) {
	if r == nil {
		r = net.DefaultResolver
	}
	host, service, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if service == "" {
		// "https://host:/" tem a porta vazia, e o net/http a lê como a padrão.
		service = "443"
	}
	port, err := r.LookupPort(ctx, "udp", service)
	if err != nil {
		return nil, err
	}
	ips, err := lookupIPs(ctx, r, host)
	if err != nil {
		return nil, err
	}
	var targets []*net.UDPAddr
	for _, ip := range ips {
		d := &net.UDPAddr{IP: loopbackIfUnspecified(ip.IP), Port: port, Zone: ip.Zone}
		if len(targets) == 0 {
			targets = append(targets, d)
		} else if isIPv4(d) != isIPv4(targets[0]) {
			return append(targets, d), nil
		}
	}
	if len(targets) == 0 {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return targets, nil
}

func isIPv4(d *net.UDPAddr) bool { return d.IP.To4() != nil }

// loopbackIfUnspecified troca o endereço não especificado (0.0.0.0, ::) pelo loopback da
// mesma família. Como destino ele quer dizer "esta máquina", e é o que muito
// servidor de desenvolvimento imprime ao subir ("ouvindo em 0.0.0.0:8443"). No
// TCP quem faz a troca é o net.Dialer, ao conectar; o envio por um soquete UDP
// não conectado não passa por ela, e o sistema o recusa.
func loopbackIfUnspecified(ip net.IP) net.IP {
	switch {
	case !ip.IsUnspecified():
		return ip
	case ip.To4() != nil:
		return net.IPv4(127, 0, 0, 1)
	default:
		return net.IPv6loopback
	}
}

// lookupIPs acha os IPs de host e avisa o httptrace da consulta. O resolvedor
// recebe o contexto sem os valores do pedido, e quem avisa do DNS é esta função:
// com o contexto inteiro, o resolvedor do próprio Go (o de costume no Linux)
// anunciaria como conexão do pedido a que ele mesmo abre com o servidor de DNS,
// e o tempo da consulta entraria também na fase da conexão. O net.Dialer esconde
// esses ganchos durante a resolução pelo mesmo motivo; aqui, o jeito de
// escondê-los é não entregá-los.
func lookupIPs(ctx context.Context, r *net.Resolver, host string) ([]net.IPAddr, error) {
	trace := httptrace.ContextClientTrace(ctx)
	// IP escrito não é consulta, e o net/http também não a anuncia.
	if _, err := netip.ParseAddr(host); err == nil {
		trace = nil
	}
	if trace != nil && trace.DNSStart != nil {
		trace.DNSStart(httptrace.DNSStartInfo{Host: host})
	}
	ips, err := r.LookupIPAddr(valuelessContext{ctx}, host)
	if trace != nil && trace.DNSDone != nil {
		trace.DNSDone(httptrace.DNSDoneInfo{Addrs: ips, Err: err})
	}
	return ips, err
}

// valuelessContext é um contexto com o cancelamento e o prazo do original, e sem os
// valores dele.
type valuelessContext struct{ context.Context }

func (valuelessContext) Value(any) any { return nil }

type udpDialFunc func(context.Context, *net.UDPAddr) (*quic.Conn, error)

// raceDial tenta as duas famílias de endereço como o net.Dialer faz no TCP: a
// segunda começa se a primeira falhar ou demorar, e vale a que completar antes.
// Sem isso, "localhost" com o servidor só em uma das famílias falharia depois
// de cinco segundos de silêncio.
//
// Um servidor que respondeu, mesmo recusando, encerra a disputa: é a resposta
// dele que a pessoa precisa ver, e não o silêncio do outro endereço.
func raceDial(ctx context.Context, targets []*net.UDPAddr, dial udpDialFunc) (*quic.Conn, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	type dialResult struct {
		conn *quic.Conn
		err  error
	}
	results := make(chan dialResult)
	start := func(d *net.UDPAddr) {
		go func() {
			conn, err := dial(ctx, d)
			select {
			case results <- dialResult{conn, err}:
			case <-ctx.Done():
				// A outra família ganhou, ou a discagem foi abandonada.
				if conn != nil {
					conn.CloseWithError(quic.ApplicationErrorCode(http3.ErrCodeNoError), "")
				}
			}
		}()
	}

	start(targets[0])
	remaining := targets[1:]
	pending := 1
	delay := happyEyeballsDelay
	if targets[0].IP.IsLoopback() {
		delay = happyEyeballsLoopbackDelay
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()

	next := func() {
		if len(remaining) > 0 {
			start(remaining[0])
			remaining = remaining[1:]
			pending++
		}
	}
	var failure error
	for {
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-timer.C:
			next()
		case r := <-results:
			pending--
			if r.err == nil {
				return r.conn, nil
			}
			if !isNoResponse(r.err) && serverResponded(r.err) {
				return nil, r.err
			}
			// O silêncio explica mais que "sem rota": quem tem só IPv4 vê a
			// segunda falha em todo endereço IPv6.
			if failure == nil || isNoResponse(r.err) {
				failure = r.err
			}
			next()
			if pending == 0 {
				return nil, failure
			}
		}
	}
}

// isNoResponse diz se a discagem terminou no silêncio do outro lado.
func isNoResponse(err error) bool {
	_, idle := errors.AsType[*quic.IdleTimeoutError](err)
	_, handshake := errors.AsType[*quic.HandshakeTimeoutError](err)
	return idle || handshake
}

// serverResponded diz se a falha veio de uma conversa com o servidor, e não
// da rede até ele. O erro de transporte só conta quando veio do servidor ou do
// TLS: a quic-go embrulha no mesmo tipo, como erro interno local, a falha do
// sistema ao enviar (sem rota até aquele endereço), que é justamente o caso em
// que a outra família precisa ter a sua vez — quem só tem IPv4 vê essa falha em
// todo endereço IPv6.
func serverResponded(err error) bool {
	t, ok := errors.AsType[*quic.TransportError](err)
	transport := ok && (t.Remote || t.ErrorCode.IsCryptoError())
	_, version := errors.AsType[*quic.VersionNegotiationError](err)
	_, app := errors.AsType[*quic.ApplicationError](err)
	return transport || version || app
}

// alertNoALPN é o alerta no_application_protocol do TLS (RFC 7301) no código
// de erro do QUIC, que soma 0x100 a ele (RFC 9001, seção 4.8).
const alertNoALPN quic.TransportErrorCode = 0x100 + 120

// explainH3DialError traduz a falha do aperto de mão. Fica no discador porque
// só aqui o mesmo tipo de erro tem este sentido: silêncio antes da conexão é
// servidor sem HTTP/3, e no meio da resposta é conexão que caiu. As mensagens
// não embrulham o erro da quic-go, para explainH3Error não as traduzir de novo.
func explainH3DialError(err error, addr string) error {
	if isNoResponse(err) {
		return i18n.Errorf("sem resposta em HTTP/3 de %s: o servidor não fala HTTP/3 ou a rede bloqueia UDP", addr)
	}
	if _, ok := errors.AsType[*quic.VersionNegotiationError](err); ok {
		return i18n.New("o servidor não fala a versão 1 do QUIC, a que o Resqui usa no HTTP/3")
	}
	if e, ok := errors.AsType[*quic.TransportError](err); ok {
		return explainQUICError(e)
	}
	return err
}

// explainQUICError traduz o erro do transporte QUIC. O do TLS sai limpo, com o
// texto que a pessoa veria por TCP, sem o código do QUIC na frente.
func explainQUICError(e *quic.TransportError) error {
	if e.ErrorCode == alertNoALPN {
		return i18n.New(`o servidor não negociou HTTP/3 (não aceitou o ALPN "h3")`)
	}
	if !e.ErrorCode.IsCryptoError() {
		if !e.Remote && e.ErrorCode == quic.InternalError && e.ErrorMessage != "" {
			// É a falha do sistema ao enviar (sem rota, por exemplo), que a
			// quic-go embrulha como erro interno dela: o texto do sistema diz
			// o que houve, e "INTERNAL_ERROR" na frente sugeriria um defeito
			// do Resqui ou do servidor.
			return i18n.Errorf("a conexão HTTP/3 falhou: %v", e.ErrorMessage)
		}
		return i18n.Errorf("a conexão HTTP/3 falhou: %v", e)
	}
	// Num erro local a quic-go guarda o erro do crypto/tls dentro do dela, ao
	// lado de net.ErrClosed; devolver o original preserva errors.As.
	for _, cause := range e.Unwrap() {
		if cause != nil && cause != net.ErrClosed {
			return cause
		}
	}
	msg := e.ErrorMessage
	if msg == "" {
		msg = e.ErrorCode.Message()
	}
	if e.Remote {
		// O prefixo é o do crypto/tls para um alerta vindo do servidor.
		msg = "remote error: " + msg
	}
	return errors.New(msg)
}

// explainH3Error traduz a falha de uma conexão que já estava pronta, na espera
// da resposta ou na leitura do corpo.
func explainH3Error(ctx context.Context, err error) error {
	// Quem cancelou foi o Resqui: o erro da biblioteca conta que o fluxo foi
	// encerrado daqui, e por TCP a pessoa veria o do contexto.
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if isNoResponse(err) {
		return i18n.New("a conexão HTTP/3 parou de responder")
	}
	if e, ok := errors.AsType[*quic.StatelessResetError](err); ok {
		return i18n.Errorf("o servidor fechou a conexão HTTP/3 (%v)", e)
	}
	if e, ok := errors.AsType[*http3.Error](err); ok && e.Remote {
		if _, isStream := errors.AsType[*quic.StreamError](err); isStream {
			return i18n.Errorf("o servidor interrompeu a resposta em HTTP/3 (%v)", e)
		}
		return i18n.Errorf("o servidor fechou a conexão HTTP/3 (%v)", e)
	}
	if e, ok := errors.AsType[*quic.TransportError](err); ok {
		return explainQUICError(e)
	}
	return err
}
