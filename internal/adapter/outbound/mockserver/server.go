package mockserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	neturl "net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/infrastructure/loopback"
)

// MockHeader escolhe, por nome, qual mock responde quando a rota tem mais de
// um. Sem ele vale o primeiro da coleção. A resposta devolve o mesmo header
// dizendo quem respondeu, então o par serve para pedir e para conferir.
const MockHeader = "X-Resqui-Mock"

// Loader devolve as rotas da coleção que o mock deve servir. Fica como função
// para o servidor reler a coleção a cada chamada, e assim uma requisição salva
// valer na hora, sem religar o mock.
type Loader func(ctx context.Context, collectionID string) ([]Route, error)

// Manager mantém um servidor mock por coleção, cada um na sua porta, para que
// múltiplas coleções sejam servidas simultaneamente na raiz da própria porta.
type Manager struct {
	host string
	load Loader
	log  *slog.Logger
	// executor e program servem os mocks com código (executor.go); nil sem
	// UseExecutor, e então eles respondem 503.
	executor Executor
	program  LoadProgram
	// services são os serviços em contêiner da coleção (service.go); nil sem
	// UseServices, e então a porta responde como antes deles.
	services Services
	// timeouts são os prazos dos fluxos (flow.go); campo, e não constante,
	// para os testes não esperarem um keep-alive de 15 s.
	timeouts streamTimeouts
	// inspection mantém o ring buffer e os assinantes ao vivo do tráfego.
	inspection *inspectionRegistry

	mu sync.Mutex
	// proxyTransport é o transporte usado pelo proxy fallback (nil usa DefaultTransport).
	proxyTransport http.RoundTripper
	// allowLAN indica se os servidores mock escutam em todas as interfaces.
	allowLAN bool
	// servers é indexado pela coleção; só entra quem está no ar.
	servers map[string]*server
}

// NewManager cria o gerente. host é o mesmo em que a API escuta: um mock não
// pede token, e nascer numa interface mais aberta que a API seria surpresa ruim.
func NewManager(host string, load Loader, log *slog.Logger) *Manager {
	return &Manager{host: host, load: load, log: log, timeouts: defaultStreamTimeouts(), inspection: newInspectionRegistry(), servers: map[string]*server{}}
}

// SubscribeTraffic assina o inspetor ao vivo do mock da coleção.
func (m *Manager) SubscribeTraffic(collectionID string, after uint64) (backlog []dommock.MockTrafficEntry, dropped uint64, reset bool, ch <-chan dommock.MockTrafficEvent, cancel func()) {
	if m.inspection == nil {
		c := make(chan dommock.MockTrafficEvent)
		close(c)
		return nil, 0, false, c, func() {}
	}
	return m.inspection.subscribe(collectionID, after)
}

// ClearTraffic esvazia o buffer do inspetor ao vivo da coleção e avisa os assinantes.
func (m *Manager) ClearTraffic(collectionID string) {
	m.inspection.clear(collectionID)
}

// server é o mock de uma coleção, atendendo numa porta.
type server struct {
	collection string
	port       int
	http       *http.Server
	// done fecha quando a goroutine que atende termina, e é o que prova que a
	// porta foi devolvida ao sistema.
	done chan struct{}
	// base é o contexto de base dos pedidos deste servidor, e cancel o
	// cancela. É o que o desligar usa para o pedido ainda em voo não rodar
	// código depois de o executor encerrar a coleção (ver stopLocked). Os
	// dois são da coleção, e não da porta: a troca de porta os passa ao
	// servidor novo, e o desligar que vier depois dela alcança também o
	// pedido que ficou em voo no servidor da porta antiga.
	base   context.Context
	cancel context.CancelFunc
	// streamsDone fecha quando o Shutdown deste servidor começa
	// (RegisterOnShutdown), e é o que encerra os fluxos desta porta — também
	// na troca de porta, em que o contexto de base continua. O Shutdown não
	// fecha nem espera conexão sequestrada (WebSocket) e esperaria um SSE
	// até desistir, com a conexão ainda viva.
	streamsDone chan struct{}
	// portLife é cancelado junto com o fechamento de streamsDone: é o
	// mesmo sinal como contexto, para o pedido encaminhado a um serviço se
	// amarrar a ele com context.AfterFunc (forward.go), sem uma goroutine
	// por pedido.
	portLife  context.Context
	closePort context.CancelFunc
	// streams conta os fluxos em curso nesta porta, para parar esperá-los —
	// os dos mocks com código e os pedidos encaminhados aos serviços.
	streams activeStreams
	// lnMu protege a troca dinâmica da escuta (loopback ↔ todas as interfaces).
	lnMu     sync.Mutex
	activeLn *connTrackingListener
	closed   bool
	// proxyMu protege a configuração dinâmica de proxy fallback.
	proxyMu      sync.RWMutex
	proxyEnabled bool
	proxyURL     *neturl.URL
}

func (s *server) setProxy(enabled bool, rawURL string) {
	if s == nil {
		return
	}
	ok, u := parseProxyURL(enabled, rawURL)
	s.proxyMu.Lock()
	s.proxyEnabled = ok
	s.proxyURL = u
	s.proxyMu.Unlock()
}

func (s *server) proxyConfig() (bool, *neturl.URL) {
	if s == nil {
		return false, nil
	}
	s.proxyMu.RLock()
	enabled, u := s.proxyEnabled, s.proxyURL
	s.proxyMu.RUnlock()
	return enabled, u
}

// connTrackingListener rastreia conexões TCP aceitas pelo servidor de mock
// para encerrar imediatamente conexões de rede (keep-alive/SSE/WS) quando a
// exposição na rede é desligada.
type connTrackingListener struct {
	net.Listener
	mu    sync.Mutex
	conns map[*trackedConn]struct{}
}

type trackedConn struct {
	net.Conn
	owner *connTrackingListener
	once  sync.Once
}

func wrapTrackedListener(ln net.Listener) *connTrackingListener {
	if ln == nil {
		return nil
	}
	return &connTrackingListener{
		Listener: ln,
		conns:    make(map[*trackedConn]struct{}),
	}
}

func (l *connTrackingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	tc := &trackedConn{Conn: c, owner: l}
	l.mu.Lock()
	l.conns[tc] = struct{}{}
	l.mu.Unlock()
	return tc, nil
}

func (c *trackedConn) Close() error {
	var err error
	c.once.Do(func() {
		c.owner.mu.Lock()
		delete(c.owner.conns, c)
		c.owner.mu.Unlock()
		err = c.Conn.Close()
	})
	return err
}

// CloseWrite preserva o meio-fechamento usado pelo proxy reverso de WebSocket.
func (c *trackedConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return c.Close()
}

func (l *connTrackingListener) closeNonLoopback() {
	if l == nil {
		return
	}
	l.mu.Lock()
	targets := make([]*trackedConn, 0, len(l.conns))
	for tc := range l.conns {
		if isLoopbackAddr(tc.LocalAddr()) {
			continue
		}
		targets = append(targets, tc)
	}
	l.mu.Unlock()
	for _, tc := range targets {
		_ = tc.Close()
	}
}

func isLoopbackAddr(addr net.Addr) bool {
	if addr == nil {
		return false
	}
	if tcpAddr, ok := addr.(*net.TCPAddr); ok && tcpAddr.IP != nil {
		return tcpAddr.IP.IsLoopback()
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		host = addr.String()
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// openMockListener usa loopback dual-stack (127.0.0.1 e [::1]) quando a
// exposição na rede está desligada e wildcard quando está ligada.
func openMockListener(allowLAN bool, addr string) (net.Listener, error) {
	if allowLAN {
		return net.Listen("tcp", addr)
	}
	return loopback.Listen(addr)
}

// Apply liga, desliga ou muda de porta o mock de uma coleção, sem tocar nos
// das outras. Devolve erro se a porta não puder ser aberta, para a interface
// poder dizer o motivo.
func (m *Manager) Apply(cfg dommock.MockConfig) error {
	cfg = cfg.Sanitized()
	if cfg.CollectionID == "" {
		return i18n.New("informe a coleção que o mock deve servir")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	current := m.servers[cfg.CollectionID]
	if !cfg.Enabled {
		m.stopLocked(cfg.CollectionID, true)
		// O trabalhador dos mocks com código vai junto: sem servidor, ninguém
		// mais o chama, e ele seguraria memória e um processo. O estado volta
		// ao inicial na próxima vez que o mock ligar.
		if m.executor != nil {
			m.executor.Stop(cfg.CollectionID)
		}
		return nil
	}
	// Já está no ar na porta pedida: as rotas são lidas a cada chamada e o proxy
	// fallback é atualizado na hora, então não há nada a reabrir.
	if current != nil && current.port == cfg.Port {
		current.setProxy(cfg.ProxyEnabled, cfg.ProxyURL)
		return nil
	}
	if owner := m.portOwner(cfg.Port, cfg.CollectionID); owner != "" {
		return i18n.Errorf("a porta %d já serve outra coleção", cfg.Port)
	}

	// Trocar de porta mantém o estado dos mocks com código: o pedido em voo
	// no servidor antigo termina normalmente, no mesmo trabalhador. O
	// contexto de base passa ao servidor novo, para um desligar depois da
	// troca cancelar também esse pedido. Os fluxos abertos (SSE e WebSocket)
	// na porta antiga terminam, com 1001 no WebSocket: deixados lá, ficariam
	// vivos numa porta que ninguém mais desliga, e o cliente reconecta na
	// nova.
	var base context.Context
	var cancel context.CancelFunc
	if current != nil {
		base, cancel = current.base, current.cancel
	} else {
		base, cancel = context.WithCancel(context.Background())
	}
	m.stopLocked(cfg.CollectionID, false)
	err := m.startLocked(cfg, base, cancel)
	switch {
	case err != nil && current != nil:
		// Tentar uma porta ocupada não pode custar o mock que já funcionava:
		// volta ao que estava e devolve o erro da tentativa.
		oldEnabled, oldURL := current.proxyConfig()
		oldRaw := ""
		if oldURL != nil {
			oldRaw = oldURL.String()
		}
		if back := m.startLocked(dommock.MockConfig{
			CollectionID: cfg.CollectionID, Enabled: true, Port: current.port,
			ProxyEnabled: oldEnabled, ProxyURL: oldRaw,
		}, base, cancel); back != nil {
			// Sem servidor nenhum no ar, nada mais desligaria o pedido que
			// ficou em voo na porta antiga.
			cancel()
			m.log.Error("o mock anterior não voltou depois de a troca falhar", "error", back)
		}
	case err != nil:
		cancel()
	}
	return err
}

// portOwner diz qual outra coleção já ocupa a porta, se alguma. A checagem
// existe para a mensagem ser útil: o sistema operacional recusaria o bind de
// qualquer jeito, mas dizendo apenas "address already in use".
func (m *Manager) portOwner(port int, except string) string {
	for id, s := range m.servers {
		if id != except && s.port == port {
			return id
		}
	}
	return ""
}

// Status diz se a coleção tem mock no ar, e onde ele atende.
func (m *Manager) Status(collectionID string) (bool, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.servers[collectionID]
	if s == nil {
		return false, ""
	}
	return true, "http://" + net.JoinHostPort(m.host, fmt.Sprint(s.port))
}

// Running lista as coleções com mock no ar.
func (m *Manager) Running() []dommock.MockConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]dommock.MockConfig, 0, len(m.servers))
	for id, s := range m.servers {
		out = append(out, dommock.MockConfig{CollectionID: id, Enabled: true, Port: s.port})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

// SetAllowLAN troca dinamicamente a escuta de todos os mocks ativos
// entre o host padrão (loopback) e todas as interfaces (:<porta>). Ao
// desligar, fecha imediatamente conexões abertas em interfaces não-loopback.
func (m *Manager) SetAllowLAN(allow bool) {
	var oldListeners []*connTrackingListener
	m.mu.Lock()
	if m.allowLAN == allow {
		m.mu.Unlock()
		return
	}
	m.allowLAN = allow
	bindHost := m.host
	if allow {
		bindHost = ""
	}

	for _, s := range m.servers {
		s.lnMu.Lock()
		if s.closed || s.activeLn == nil {
			s.lnMu.Unlock()
			continue
		}
		oldLn := s.activeLn
		oldAddr := oldLn.Addr().String()
		newAddr := net.JoinHostPort(bindHost, fmt.Sprint(s.port))
		_ = oldLn.Close()
		newLn, err := openMockListener(allow, newAddr)
		if err != nil {
			if m.log != nil {
				m.log.Warn("não foi possível reabrir a porta do mock na troca de rede", "address", newAddr, "collection", s.collection, "error", err)
			}
			if rbLn, rbErr := openMockListener(!allow, oldAddr); rbErr == nil {
				s.activeLn = wrapTrackedListener(rbLn)
			} else {
				s.activeLn = nil
			}
			s.lnMu.Unlock()
			continue
		}
		s.activeLn = wrapTrackedListener(newLn)
		if !allow {
			oldListeners = append(oldListeners, oldLn)
		}
		s.lnMu.Unlock()
	}
	m.mu.Unlock()

	for _, oldLn := range oldListeners {
		oldLn.closeNonLoopback()
	}
}

// startLocked põe no ar o servidor da coleção na porta de cfg. base é o
// contexto de base dos pedidos dele, e cancel o cancela (ver server).
func (m *Manager) startLocked(cfg dommock.MockConfig, base context.Context, cancel context.CancelFunc) error {
	bindHost := m.host
	if m.allowLAN {
		bindHost = ""
	}
	addr := net.JoinHostPort(bindHost, fmt.Sprint(cfg.Port))
	ln, err := openMockListener(m.allowLAN, addr)
	if err != nil {
		return i18n.Errorf("abrir a porta do mock em %s: %w", addr, err)
	}
	tracked := wrapTrackedListener(ln)

	s := &server{collection: cfg.CollectionID, port: cfg.Port, done: make(chan struct{}), base: base, cancel: cancel,
		streamsDone: make(chan struct{}), activeLn: tracked}
	s.setProxy(cfg.ProxyEnabled, cfg.ProxyURL)
	s.portLife, s.closePort = context.WithCancel(context.Background())
	var protos http.Protocols
	protos.SetHTTP1(true)
	protos.SetUnencryptedHTTP2(true)
	s.http = &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { m.serveOn(w, r, s.collection, s) }),
		BaseContext:       func(net.Listener) context.Context { return base },
		ReadHeaderTimeout: 10 * time.Second,
		// Habilita h2c junto com HTTP/1.1 para que clientes gRPC conectem na
		// mesma porta dos mocks e serviços HTTP/WebSocket/SSE.
		Protocols: &protos,
		// Os headers do pedido chegam inteiros ao manipulador de um mock com
		// código; o teto é o do sandbox (ver executor.go), bem abaixo do
		// 1 MiB padrão do net/http.
		MaxHeaderBytes: maxHeaderBytes,
	}
	// O Shutdown chama os RegisterOnShutdown antes de esperar as conexões;
	// o Once é só garantia contra um segundo Shutdown.
	var once sync.Once
	s.http.RegisterOnShutdown(func() {
		once.Do(func() {
			close(s.streamsDone)
			s.closePort()
		})
	})
	m.servers[cfg.CollectionID] = s

	go func() {
		defer close(s.done)
		cur := tracked
		for {
			err := s.http.Serve(cur)
			if errors.Is(err, http.ErrServerClosed) {
				return
			}
			s.lnMu.Lock()
			next := s.activeLn
			closed := s.closed
			s.lnMu.Unlock()
			if !closed && next != nil && next != cur {
				cur = next
				continue
			}
			if err != nil {
				m.log.Error("servidor mock parou", "error", err, "collection", s.collection)
			}
			return
		}
	}()
	m.log.Info("servidor mock no ar", "url", "http://"+net.JoinHostPort(m.host, fmt.Sprint(cfg.Port)), "collection", cfg.CollectionID)
	return nil
}

// stopLocked desliga o mock da coleção. Espera a goroutine devolver a porta:
// sem isso, religar na mesma porta esbarra num "address already in use". E
// espera os fluxos da porta terminarem (ver stop).
//
// shutdown diz que o mock sai do ar de vez (desligar, apagar a coleção,
// fechar o Resqui), e não só de porta: o contexto de base dos pedidos é
// cancelado ANTES do Shutdown. O Shutdown desiste em 3 s e deixa no ar a
// conexão de um cliente que segura o corpo; quem chama encerra o trabalhador
// logo depois, e o pedido que terminasse de chegar recriaria a coleção no
// executor, com o código antigo e um trabalhador que ninguém mais encerraria.
// Com o contexto cancelado, o executor o recusa (mockjs.Supervisor). Na troca
// de porta o estado fica, e o pedido em voo termina normalmente — a não ser
// que o mock seja desligado antes de ele terminar: o contexto de base é o
// mesmo do servidor novo (ver Apply), e o desligar o cancela.
func (m *Manager) stopLocked(collectionID string, shutdown bool) {
	s := m.servers[collectionID]
	if s == nil {
		return
	}
	delete(m.servers, collectionID)
	if shutdown {
		s.cancel()
	}
	m.stop(s)
}

// stop desliga o servidor s, que já saiu do mapa. Os fluxos da porta acabam
// pelo RegisterOnShutdown (o WebSocket com 1001, o SSE terminando o corpo) e
// são esperados depois do Shutdown, por até stopStreamsWait: na saída
// do Resqui, sem a espera, o quadro 1001 correria com o fim do processo.
func (m *Manager) stop(s *server) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s.http.Shutdown(ctx)
	s.lnMu.Lock()
	s.closed = true
	s.activeLn = nil
	s.lnMu.Unlock()
	select {
	case <-s.done:
	case <-ctx.Done():
	}
	if !s.streams.wait(m.timeouts.stopWait) && m.log != nil {
		m.log.Warn("os fluxos do mock não terminaram a tempo", "collection", s.collection, "port", s.port)
	}
}

// Close desliga todos os mocks no ar, em paralelo: cada um pode esperar os
// seus fluxos, e em série a saída do Resqui somaria essas esperas.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	var wg sync.WaitGroup
	for id, s := range m.servers {
		delete(m.servers, id)
		s.cancel()
		wg.Go(func() { m.stop(s) })
	}
	wg.Wait()
}

// serve responde um pedido ao mock da coleção fora de um servidor no ar: é a
// entrada dos testes que chamam o manipulador com um gravador.
func (m *Manager) serve(w http.ResponseWriter, r *http.Request, collectionID string) {
	m.serveOn(w, r, collectionID, nil)
}

// serveOn responde um pedido ao mock da coleção. s é o servidor da porta que
// o recebeu, e nil quando o teste chama o manipulador direto, com gravador:
// é por ele que um fluxo sabe que a porta desligou.
//
// A ordem: serviço forçado pelo X-Resqui-Mock, mocks fixos e com código,
// serviço por prefixo, 404. O CORS liberado dos mocks é escrito só nos caminhos
// que o Resqui responde (mock, preflight, 404 e erros); o pedido encaminhado a
// um serviço sai sem ele, e quem decide o CORS é o forward (forward.go)
// — escrito antes, o do serviço somaria e o navegador recusaria os dois valores.
func (m *Manager) serveOn(w http.ResponseWriter, r *http.Request, collectionID string, s *server) {
	// O erro do mock vai para quem o consome — um front em desenvolvimento,
	// um curl —, e não para a interface do Resqui: o idioma é o que o pedido
	// declara. Sem Accept-Language, pt-BR, como sempre foi.
	locale := i18n.Match(r.Header.Get("Accept-Language"))
	if m.services == nil && r.Method == http.MethodOptions {
		// Sem serviços, o preflight não depende de nada da coleção e é
		// respondido antes de lê-la, como sempre foi.
		m.writePreflight(w)
		return
	}
	start := time.Now()
	isPreflight := r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
	var (
		capResp      *responseCapturer
		activeWriter http.ResponseWriter = w
		outcome                          = dommock.MockOutcomeNotFound
		matchedName  string
		reqBody      string
		reqTrunc     bool
		skipLog      = isPreflight
	)
	if m.inspection != nil && !isPreflight {
		capResp = &responseCapturer{ResponseWriter: w}
		activeWriter = capResp
		defer func() {
			if skipLog {
				return
			}
			status := capResp.status
			if status == 0 {
				status = http.StatusOK
			}
			if outcome == dommock.MockOutcomeMock && status >= 500 {
				outcome = dommock.MockOutcomeError
			}
			respBody, respTrunc := decompressInspectionBody(capResp.buf.Bytes(), capResp.Header(), maxInspectionBodyBytes, capResp.truncated)
			m.inspection.record(collectionID, dommock.MockTrafficEntry{
				Timestamp:       shared.NewTimestamp(start.UTC()),
				Method:          r.Method,
				Path:            r.URL.Path,
				Query:           r.URL.RawQuery,
				Status:          status,
				DurationMS:      float64(time.Since(start).Microseconds()) / 1000,
				Outcome:         outcome,
				MatchedName:     matchedName,
				RequestHeaders:  cloneHeaders(r.Header),
				RequestBody:     reqBody,
				ResponseHeaders: cloneHeaders(capResp.Header()),
				ResponseBody:    respBody,
				BodyTruncated:   reqTrunc || respTrunc,
			})
		}()
	}
	w = activeWriter

	routes, err := m.load(r.Context(), collectionID)
	if err != nil {
		outcome = dommock.MockOutcomeError
		writeCORS(w.Header())
		m.writeError(w, http.StatusInternalServerError,
			i18n.T(locale, "não foi possível ler a coleção servida pelo mock: %v", err), nil)
		return
	}
	var services []PortService
	if m.services != nil {
		if services, err = m.services.List(r.Context(), collectionID); err != nil {
			outcome = dommock.MockOutcomeError
			writeCORS(w.Header())
			m.writeError(w, http.StatusInternalServerError,
				i18n.T(locale, "não foi possível ler a coleção servida pelo mock: %v", err), nil)
			return
		}
	}

	if r.Method == http.MethodOptions {
		if svc, ok := optionsTarget(routes, services, r); ok {
			outcome = dommock.MockOutcomeService
			matchedName = svc.Name
			if capResp != nil {
				capResp.ignoreBody = true
			}
			m.forward(w, r, svc, locale, s)
			return
		}
		skipLog = true
		m.writePreflight(w)
		return
	}

	route := Match(routes, r.Method, r.URL.Path)
	if svc, ok := SelectService(services, r.URL.Path, r.Header.Get(MockHeader), routeNames(route)); ok {
		outcome = dommock.MockOutcomeService
		matchedName = svc.Name
		if capResp != nil {
			capResp.ignoreBody = true
		}
		m.forward(w, r, svc, locale, s)
		return
	}

	if m.inspection != nil && !isPreflight {
		reqBody, reqTrunc = readBodyPrefix(r, maxInspectionBodyBytes)
	}

	if route == nil {
		if proxyOK, proxyTarget := s.proxyConfig(); proxyOK && proxyTarget != nil {
			outcome = dommock.MockOutcomeProxied
			matchedName = "proxy"
			m.forwardProxyFallback(w, r, proxyTarget, locale, s)
			return
		}
		if isGRPCContentType(r.Header.Get("Content-Type")) {
			outcome = dommock.MockOutcomeNotFound
			writeGRPCError(w, grpcCodeUnimplemented, i18n.T(locale, "nenhum mock casa com %s %s", r.Method, r.URL.Path), "")
			return
		}
		// Liberado para qualquer origem: o mock existe para um front em
		// desenvolvimento consumi-lo.
		writeCORS(w.Header())
		outcome = dommock.MockOutcomeNotFound
		// List o que existe transforma um 404 numa dica: quase sempre o que
		// falta é um exemplo ligado, ou o caminho está escrito de outro jeito
		// — ou fora do prefixo de todos os serviços.
		m.writeNotFound(w, i18n.T(locale, "nenhum mock casa com %s %s", r.Method, r.URL.Path), routes, services, locale)
		return
	}

	// Liberado para qualquer origem: o mock existe para um front em
	// desenvolvimento consumi-lo. O mock com código muda a premissa de que
	// ele só devolve o que foi gravado à mão: por isso o manipulador roda num
	// trabalhador sem nada do Resqui (internal/adapter/outbound/mockjs), não recebe cookies e
	// não devolve Set-Cookie nem CORS próprio (ver executor.go). O serviço
	// em contêiner é outra conversa: é o servidor da própria pessoa, e o
	// forward passa o Set-Cookie dele.
	writeCORS(w.Header())
	chosen := pickMock(route.Mocks, r.Header.Get(MockHeader))
	matchedName = chosen.Name
	if chosen.IsCode() {
		outcome = dommock.MockOutcomeCode
		m.serveCode(w, r, collectionID, chosen, locale, s)
		return
	}
	outcome = dommock.MockOutcomeMock
	if chosen.DelayMS > 0 {
		select {
		case <-time.After(time.Duration(chosen.DelayMS) * time.Millisecond):
		case <-r.Context().Done():
			return
		}
	}

	for _, h := range chosen.Headers {
		// Os de enquadramento ficam com o net/http: um Content-Length gravado
		// à mão que não bate com o corpo trava o cliente.
		if h.Enabled && h.Key != "" && !FramingHeader(h.Key) {
			w.Header().Set(h.Key, h.Value)
		}
	}
	if w.Header().Get("Content-Type") == "" && chosen.ContentType != "" {
		w.Header().Set("Content-Type", chosen.ContentType)
	}
	w.Header().Set(MockHeader, chosen.Name)
	w.WriteHeader(chosen.Status)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(chosen.Body))
	}
}

// pickMock pega o mock pedido pelo nome, ou o primeiro da rota.
func pickMock(mocks []dommock.Mock, name string) dommock.Mock {
	if name != "" {
		for _, mk := range mocks {
			if mk.Name == name {
				return mk
			}
		}
	}
	return mocks[0]
}

// routeNames devolve os nomes dos mocks da rota, ou nil sem rota.
func routeNames(route *Route) []string {
	if route == nil {
		return nil
	}
	names := make([]string, 0, len(route.Mocks))
	for _, mk := range route.Mocks {
		names = append(names, mk.Name)
	}
	return names
}

// optionsTarget decide se um OPTIONS vai ao serviço. O preflight (com
// Access-Control-Request-Method) é do Resqui quando a rota pedida é de um
// mock fixo ou com código, quando nenhum serviço a atende e quando o serviço
// deixa o CORS com o Resqui; só vai ao serviço no modo "meu servidor cuida",
// que é o que deixa um front com credentials: 'include' funcionar. O
// navegador não manda o X-Resqui-Mock no preflight, então ele não força
// nada aqui. Um OPTIONS comum é um pedido como os outros: vai ao serviço
// pela mesma regra, e o que não for dele continua com o 204 de sempre.
func optionsTarget(routes []Route, services []PortService, r *http.Request) (PortService, bool) {
	if len(services) == 0 {
		return PortService{}, false
	}
	if method := r.Header.Get("Access-Control-Request-Method"); method != "" {
		if Match(routes, method, r.URL.Path) != nil {
			return PortService{}, false
		}
		svc, ok := SelectService(services, r.URL.Path, "", nil)
		if !ok || resquiHandlesCORS(svc) {
			return PortService{}, false
		}
		return svc, true
	}
	route := Match(routes, r.Method, r.URL.Path)
	return SelectService(services, r.URL.Path, r.Header.Get(MockHeader), routeNames(route))
}

// writePreflight responde o OPTIONS em nome do mock: 204 com o CORS
// liberado.
func (m *Manager) writePreflight(w http.ResponseWriter) {
	writeCORS(w.Header())
	w.WriteHeader(http.StatusNoContent)
}

func (m *Manager) writeError(w http.ResponseWriter, status int, message string, routes []Route) {
	m.writeJSONError(w, status, errorBody(message, routes))
}

// writeNotFound é o 404 da porta: as rotas dos mocks e, quando a coleção
// tem serviços ligados, também eles com o prefixo — o 404 é uma dica. Sem
// serviço, sai o corpo de sempre, byte a byte.
func (m *Manager) writeNotFound(w http.ResponseWriter, message string, routes []Route, services []PortService, locale i18n.Locale) {
	body := errorBody(message, routes)
	if len(services) > 0 {
		list := make([]string, 0, len(services))
		for _, s := range services {
			list = append(list, i18n.T(locale, "%s em %s", s.Name, cleanPrefix(s.Prefix)))
		}
		body["servicos"] = list
	}
	m.writeJSONError(w, http.StatusNotFound, body)
}

func errorBody(message string, routes []Route) map[string]any {
	available := make([]string, 0, len(routes))
	for _, r := range routes {
		available = append(available, r.Method+" "+r.Path)
	}
	return map[string]any{
		"error":  message,
		"rotas":  available,
		"origem": "resqui/mock",
	}
}

func (m *Manager) writeJSONError(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
