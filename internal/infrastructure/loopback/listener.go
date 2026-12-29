// Package loopback abre sockets restritos à própria máquina em IPv4
// (127.0.0.1) e IPv6 ([::1]) ao mesmo tempo, permitindo que localhost funcione
// por ambas as pilhas sem expor a porta na rede local.
package loopback

import (
	"errors"
	"net"
	"strings"
	"sync"
)

// Listen abre um listener TCP. Quando addr aponta para um host de loopback
// ("127.0.0.1", "localhost" ou "::1"), tenta escutar nas duas famílias
// (tcp4 e tcp6) na mesma porta sem expor em interfaces externas. Se a família
// secundária não estiver disponível (ex.: host sem IPv6), devolve apenas a
// primária. Para qualquer outro endereço, delega diretamente para net.Listen.
func Listen(addr string) (net.Listener, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return net.Listen("tcp", addr)
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost":
		return listenDual("tcp4", "127.0.0.1", "tcp6", "::1", port)
	case "::1":
		return listenDual("tcp6", "::1", "tcp4", "127.0.0.1", port)
	default:
		return net.Listen("tcp", addr)
	}
}

func listenDual(primaryNet, primaryHost, secondaryNet, secondaryHost, port string) (net.Listener, error) {
	lnPrimary, err := net.Listen(primaryNet, net.JoinHostPort(primaryHost, port))
	if err != nil {
		return nil, err
	}
	_, realPort, err := net.SplitHostPort(lnPrimary.Addr().String())
	if err != nil {
		return lnPrimary, nil
	}
	lnSecondary, err := net.Listen(secondaryNet, net.JoinHostPort(secondaryHost, realPort))
	if err != nil {
		// IPv6 desabilitado no sistema ou porta ocupada na família secundária
		// não impede o servidor de subir na família primária.
		return lnPrimary, nil
	}
	return newMultiListener(lnPrimary, lnSecondary), nil
}

type acceptResult struct {
	conn net.Conn
	err  error
}

// multiListener multiplexa dois net.Listener (IPv4 e IPv6 loopback) como um
// único net.Listener. Close encerra os dois sockets e aguarda as goroutines
// para evitar "address already in use" na troca dinâmica entre loopback e LAN.
type multiListener struct {
	primary   net.Listener
	listeners []net.Listener
	ch        chan acceptResult
	done      chan struct{}
	wg        sync.WaitGroup
	closeOnce sync.Once
	closeErr  error
}

func newMultiListener(primary, secondary net.Listener) *multiListener {
	m := &multiListener{
		primary:   primary,
		listeners: []net.Listener{primary, secondary},
		ch:        make(chan acceptResult),
		done:      make(chan struct{}),
	}
	for _, ln := range m.listeners {
		m.wg.Add(1)
		go m.accept(ln)
	}
	return m
}

func (m *multiListener) accept(ln net.Listener) {
	defer m.wg.Done()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			select {
			case m.ch <- acceptResult{err: err}:
			case <-m.done:
				return
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
		select {
		case m.ch <- acceptResult{conn: conn}:
		case <-m.done:
			_ = conn.Close()
			return
		}
	}
}

func (m *multiListener) Accept() (net.Conn, error) {
	select {
	case <-m.done:
		return nil, net.ErrClosed
	case res := <-m.ch:
		return res.conn, res.err
	}
}

func (m *multiListener) Close() error {
	m.closeOnce.Do(func() {
		close(m.done)
		for _, ln := range m.listeners {
			if err := ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) && m.closeErr == nil {
				m.closeErr = err
			}
		}
		m.wg.Wait()
	})
	return m.closeErr
}

func (m *multiListener) Addr() net.Addr {
	return m.primary.Addr()
}
