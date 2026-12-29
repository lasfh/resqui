package server

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/lasfh/resqui/internal/domain/i18n"
	domnet "github.com/lasfh/resqui/internal/domain/network"
	"github.com/lasfh/resqui/internal/infrastructure/loopback"
)

// requestConnKey carrega a net.Conn da conexão atual no contexto do pedido
// (injetada via http.Server.ConnContext).
type requestConnKey struct{}

// connTrackingListener rastreia todas as conexões TCP aceitas por um listener
// para que, ao desabilitar a exposição na rede, as conexões não-loopback
// (keep-alive, SSE, WebSocket) sejam encerradas imediatamente.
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
	if t, ok := ln.(*connTrackingListener); ok {
		return t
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

func (c *trackedConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return c.Close()
}

func (l *connTrackingListener) closeNonLoopback(except net.Conn) {
	if l == nil {
		return
	}
	l.mu.Lock()
	targets := make([]*trackedConn, 0, len(l.conns))
	for tc := range l.conns {
		if except != nil && (tc == except || tc.Conn == except) {
			continue
		}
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

// AllowLAN informa se o servidor está exportado na rede (escutando em todas as
// interfaces) em vez de restrito ao loopback.
func (s *Server) AllowLAN() bool { return s.allowLAN.Load() }

// Managed informa se esta instância é gerenciada por outro programa (como a
// extensão do VS Code), caso em que a exposição na rede fica bloqueada.
func (s *Server) Managed() bool { return s.cfg.Managed }

// LANAddresses devolve os endereços da máquina apenas para exibição na
// interface quando a exposição na rede está ligada.
func (s *Server) LANAddresses() []string {
	if !s.allowLAN.Load() {
		return nil
	}
	s.lanMu.Lock()
	discover := s.discoverNetworkIPs
	s.lanMu.Unlock()
	if discover == nil {
		discover = domnet.LocalNetworkIPs
	}
	ips := discover()
	if len(ips) == 0 {
		return nil
	}
	out := make([]string, len(ips))
	copy(out, ips)
	return out
}

// SetMainListener registra o listener principal aberto em loopback para
// que ApplyLAN possa trocá-lo dinamicamente entre 127.0.0.1:<porta> e :<porta>.
func (s *Server) SetMainListener(ln net.Listener) {
	var addr net.Addr
	if ln != nil {
		addr = ln.Addr()
	}
	s.SetListener(ln, addr, false)
}

// SetListener registra o listener inicial já aberto (em loopback ou em
// todas as interfaces), o endereço loopback correspondente e o estado inicial.
func (s *Server) SetListener(ln net.Listener, loopbackAddr net.Addr, allowLAN bool) {
	s.lanMu.Lock()
	defer s.lanMu.Unlock()
	s.activeLn = wrapTrackedListener(ln)
	if loopbackAddr != nil {
		s.primaryAddr = loopbackAddr
	} else if ln != nil {
		s.primaryAddr = ln.Addr()
	}
	s.allowLAN.Store(allowLAN)
}

// CloseListener garante o fechamento do listener ativo caso o processo encerre
// antes de chamar Serve (evitando vazamento de socket no defer).
func (s *Server) CloseListener() {
	s.lanMu.Lock()
	defer s.lanMu.Unlock()
	if !s.serving && s.activeLn != nil {
		_ = s.activeLn.Close()
		s.activeLn = nil
	}
}

// ApplyLAN troca dinamicamente a escuta entre loopback (127.0.0.1:<porta>) e
// todas as interfaces (:<porta>), sem reiniciar o processo. Ao desabilitar,
// fecha imediatamente todas as conexões abertas em interfaces não-loopback
// (exceto a conexão da própria requisição, encerrada via Connection: close).
func (s *Server) ApplyLAN(ctx context.Context, allow bool) error {
	s.lanMu.Lock()
	if s.closed {
		s.lanMu.Unlock()
		return http.ErrServerClosed
	}
	if s.allowLAN.Load() == allow {
		s.lanMu.Unlock()
		return nil
	}

	var oldLn *connTrackingListener
	if s.activeLn != nil && s.primaryAddr != nil {
		_, portStr, err := net.SplitHostPort(s.primaryAddr.String())
		if err != nil {
			s.lanMu.Unlock()
			return err
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 {
			s.lanMu.Unlock()
			return i18n.New("porta da escuta principal inválida")
		}

		newAddr := s.primaryAddr.String()
		if allow {
			newAddr = net.JoinHostPort("", portStr)
		}

		oldLn = s.activeLn
		oldAddr := oldLn.Addr().String()
		_ = oldLn.Close()

		newLn, err := openListener(allow, newAddr)
		if err != nil {
			// Tenta restaurar a escuta anterior se o bind novo falhar.
			if rbLn, rbErr := openListener(!allow, oldAddr); rbErr == nil {
				s.activeLn = wrapTrackedListener(rbLn)
			} else {
				s.activeLn = nil
				if s.log != nil {
					s.log.ErrorContext(ctx, "não foi possível restaurar a escuta anterior", "address", oldAddr, "error", rbErr)
				}
			}
			s.lanMu.Unlock()
			return err
		}
		s.activeLn = wrapTrackedListener(newLn)

		protect := s.primaryAddr
		if allow {
			protect = &net.TCPAddr{IP: net.IPv4zero, Port: port}
		}
		if err := s.runner.ProtectListener(protect); err != nil && s.log != nil {
			s.log.WarnContext(ctx, "não foi possível atualizar a trava de autoconexão", "error", err)
		}
	}

	s.allowLAN.Store(allow)
	cb := s.onLANChange
	s.lanMu.Unlock()

	if !allow && oldLn != nil {
		var current net.Conn
		if ctx != nil {
			current, _ = ctx.Value(requestConnKey{}).(net.Conn)
		}
		oldLn.closeNonLoopback(current)
	}
	if cb != nil {
		cb(allow)
	}
	return nil
}

// openListener escolhe entre socket wildcard (LAN) e loopback dual-stack
// (127.0.0.1 e [::1]), mantendo localhost acessível em IPv4 e IPv6.
func openListener(allowLAN bool, addr string) (net.Listener, error) {
	if allowLAN {
		return net.Listen("tcp", addr)
	}
	return loopback.Listen(addr)
}
