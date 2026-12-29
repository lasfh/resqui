package server

import (
	"net"
	"testing"
	"time"
)

type fixedAddr struct {
	net.Conn
	local net.Addr
}

func (a *fixedAddr) LocalAddr() net.Addr { return a.local }

func TestConnTrackingListenerCloseNonLoopback(t *testing.T) {
	t.Parallel()
	ln := &connTrackingListener{conns: make(map[*trackedConn]struct{})}

	loSrv, loCli := net.Pipe()
	defer loCli.Close()
	lanSrv, lanCli := net.Pipe()
	defer lanCli.Close()
	excSrv, excCli := net.Pipe()
	defer excCli.Close()

	tcLo := &trackedConn{Conn: &fixedAddr{Conn: loSrv, local: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 7378}}, owner: ln}
	tcLAN := &trackedConn{Conn: &fixedAddr{Conn: lanSrv, local: &net.TCPAddr{IP: net.ParseIP("192.168.0.10"), Port: 7378}}, owner: ln}
	tcExc := &trackedConn{Conn: &fixedAddr{Conn: excSrv, local: &net.TCPAddr{IP: net.ParseIP("192.168.0.10"), Port: 7378}}, owner: ln}
	ln.conns[tcLo] = struct{}{}
	ln.conns[tcLAN] = struct{}{}
	ln.conns[tcExc] = struct{}{}

	defer tcLo.Close()
	defer tcExc.Close()

	ln.closeNonLoopback(tcExc)

	// A conexão LAN (fora de exceto) deve estar fechada imediatamente.
	_ = lanCli.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	buf := make([]byte, 1)
	if _, err := lanCli.Read(buf); err == nil {
		t.Fatal("esperava conexão LAN fechada imediatamente")
	}

	// Loopback e exceto devem permanecer abertas no mapa.
	ln.mu.Lock()
	_, hasLo := ln.conns[tcLo]
	_, hasLAN := ln.conns[tcLAN]
	_, hasExc := ln.conns[tcExc]
	ln.mu.Unlock()
	if !hasLo {
		t.Error("conexão loopback não deveria ter sido fechada")
	}
	if hasLAN {
		t.Error("conexão LAN deveria ter sido removida após fechamento")
	}
	if !hasExc {
		t.Error("conexão marcada como exceto não deveria ter sido fechada por closeNonLoopback")
	}
}
