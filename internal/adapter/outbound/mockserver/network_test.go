package mockserver

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	dommock "github.com/lasfh/resqui/internal/domain/mock"
	domnet "github.com/lasfh/resqui/internal/domain/network"
)

func TestManagerSwitchesListenerToLAN(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) {
		return []Route{{Method: http.MethodGet, Path: "/ping", Mocks: []dommock.Mock{{
			Name: "ok", Status: http.StatusOK, Body: "pong",
		}}}}, nil
	}, log)
	t.Cleanup(m.Close)

	port := freePort(t)
	if err := m.Apply(dommock.MockConfig{CollectionID: "c1", Enabled: true, Port: port}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	m.mu.Lock()
	s := m.servers["c1"]
	m.mu.Unlock()
	if s == nil {
		t.Fatal("servidor mock não subiu")
	}

	activeIP := func() net.IP {
		s.lnMu.Lock()
		defer s.lnMu.Unlock()
		if s.activeLn == nil {
			return nil
		}
		tcpAddr, ok := s.activeLn.Addr().(*net.TCPAddr)
		if !ok {
			t.Fatalf("endereço inesperado: %T", s.activeLn.Addr())
		}
		return tcpAddr.IP
	}
	cli := &http.Client{Timeout: 5 * time.Second}
	addr := fmt.Sprintf("http://127.0.0.1:%d/ping", port)
	fetch := func() string {
		t.Helper()
		resp, err := cli.Get(addr)
		if err != nil {
			t.Fatalf("GET %s erro = %v", addr, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d", addr, resp.StatusCode)
		}
		return string(b)
	}

	if ip := activeIP(); ip == nil || !ip.IsLoopback() {
		t.Fatalf("escuta inicial do mock = %v, quer loopback", ip)
	}
	if got := fetch(); got != "pong" {
		t.Fatalf("corpo inicial = %q, quer pong", got)
	}

	m.SetAllowLAN(true)
	if ip := activeIP(); ip == nil || !ip.IsUnspecified() {
		t.Fatalf("após ligar rede local, esperava wildcard (0.0.0.0/::), obtido %v", ip)
	}
	if got := fetch(); got != "pong" {
		t.Fatalf("corpo após ligar rede local = %q, quer pong", got)
	}

	// Regressão: conexão Keep-Alive de rede deve cair imediatamente ao desligar.
	var lanIP string
	for _, ip := range domnet.LocalNetworkIPs() {
		if parsed := net.ParseIP(ip); parsed != nil && parsed.To4() != nil {
			lanIP = ip
			break
		}
	}
	var kaConn net.Conn
	var kaReader *bufio.Reader
	if lanIP != "" {
		lanAddr := net.JoinHostPort(lanIP, fmt.Sprint(port))
		c, err := net.DialTimeout("tcp", lanAddr, 2*time.Second)
		if err != nil {
			t.Logf("aviso: conexão LAN no mock em %s indisponível neste ambiente (%v); validando via TestConnTrackingListenerCloseNonLoopback", lanAddr, err)
		} else {
			_ = c.SetDeadline(time.Now().Add(2 * time.Second))
			kaReaderTmp := bufio.NewReader(c)
			_, _ = fmt.Fprintf(c, "GET /ping HTTP/1.1\r\nHost: %s\r\nConnection: keep-alive\r\n\r\n", lanAddr)
			resp1, err := http.ReadResponse(kaReaderTmp, nil)
			if err != nil {
				_ = c.Close()
				t.Logf("aviso: leitura Keep-Alive LAN no mock em %s falhou (firewall local?): %v", lanAddr, err)
			} else {
				if resp1.StatusCode != http.StatusOK {
					_ = resp1.Body.Close()
					_ = c.Close()
					t.Fatalf("Keep-Alive LAN no mock #1 = %d, quer 200", resp1.StatusCode)
				}
				_, _ = io.Copy(io.Discard, resp1.Body)
				_ = resp1.Body.Close()
				_ = c.SetDeadline(time.Time{})
				kaConn = c
				kaReader = kaReaderTmp
				defer kaConn.Close()
			}
		}
	}

	m.SetAllowLAN(false)
	if ip := activeIP(); ip == nil || !ip.IsLoopback() {
		t.Fatalf("após desligar rede local, esperava loopback, obtido %v", ip)
	}
	if got := fetch(); got != "pong" {
		t.Fatalf("corpo após desligar rede local = %q, quer pong", got)
	}
	if lanIP != "" && kaConn != nil {
		lanAddr := net.JoinHostPort(lanIP, fmt.Sprint(port))
		if c2, err := net.DialTimeout("tcp", lanAddr, 500*time.Millisecond); err == nil {
			_ = c2.Close()
			t.Fatalf("nova conexão LAN no mock em %s ainda foi aceita após desligar", lanAddr)
		}
		_ = kaConn.SetDeadline(time.Now().Add(500 * time.Millisecond))
		_, writeErr := fmt.Fprintf(kaConn, "GET /ping HTTP/1.1\r\nHost: %s\r\nConnection: keep-alive\r\n\r\n", lanAddr)
		if writeErr == nil {
			if resp2, readErr := http.ReadResponse(kaReader, nil); readErr == nil {
				resp2.Body.Close()
				t.Fatalf("conexão Keep-Alive LAN no mock continuou respondendo %d após desligar", resp2.StatusCode)
			}
		}
	}
}

type fixedAddrConn struct {
	net.Conn
	local net.Addr
}

func (a *fixedAddrConn) LocalAddr() net.Addr { return a.local }

func TestConnTrackingListenerCloseNonLoopback(t *testing.T) {
	t.Parallel()
	ln := &connTrackingListener{conns: make(map[*trackedConn]struct{})}

	loSrv, loCli := net.Pipe()
	defer loCli.Close()
	lanSrv, lanCli := net.Pipe()
	defer lanCli.Close()

	tcLo := &trackedConn{Conn: &fixedAddrConn{Conn: loSrv, local: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8080}}, owner: ln}
	tcLAN := &trackedConn{Conn: &fixedAddrConn{Conn: lanSrv, local: &net.TCPAddr{IP: net.ParseIP("192.168.0.10"), Port: 8080}}, owner: ln}
	ln.conns[tcLo] = struct{}{}
	ln.conns[tcLAN] = struct{}{}
	defer tcLo.Close()

	ln.closeNonLoopback()

	_ = lanCli.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	buf := make([]byte, 1)
	if _, err := lanCli.Read(buf); err == nil {
		t.Fatal("esperava conexão LAN do mock fechada imediatamente")
	}

	ln.mu.Lock()
	_, hasLo := ln.conns[tcLo]
	_, hasLAN := ln.conns[tcLAN]
	ln.mu.Unlock()
	if !hasLo || hasLAN {
		t.Fatalf("estado inesperado após closeNonLoopback: hasLo=%v hasLAN=%v", hasLo, hasLAN)
	}
}
