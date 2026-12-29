package loopback

import (
	"errors"
	"net"
	"testing"
	"time"
)

func ipv6LoopbackAvailable(t *testing.T) bool {
	t.Helper()
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

func verifyEcho(t *testing.T, ln net.Listener, addr string) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		_ = conn.Close()
		done <- nil
	}()
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("discar %s: %v", addr, err)
	}
	_ = c.Close()
	if err := <-done; err != nil {
		t.Fatalf("accept para %s: %v", addr, err)
	}
}

func TestListenDualStackLoopback(t *testing.T) {
	t.Parallel()
	hasIPv6 := ipv6LoopbackAvailable(t)

	cases := []struct {
		name     string
		addr     string
		ipv6Only bool
		primary  string
	}{
		{name: "ipv4 loopback", addr: "127.0.0.1:0", primary: "127.0.0.1"},
		{name: "localhost", addr: "localhost:0", primary: "127.0.0.1"},
		{name: "ipv6 loopback", addr: "[::1]:0", ipv6Only: true, primary: "::1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.ipv6Only && !hasIPv6 {
				t.Skip("IPv6 loopback indisponível neste ambiente")
			}
			ln, err := Listen(tc.addr)
			if err != nil {
				t.Fatalf("Listen(%q): %v", tc.addr, err)
			}
			defer ln.Close()

			host, port, err := net.SplitHostPort(ln.Addr().String())
			if err != nil {
				t.Fatalf("SplitHostPort(%q): %v", ln.Addr(), err)
			}
			if host != tc.primary {
				t.Errorf("host primário = %q, esperado %q", host, tc.primary)
			}

			verifyEcho(t, ln, net.JoinHostPort("127.0.0.1", port))
			if hasIPv6 {
				verifyEcho(t, ln, net.JoinHostPort("::1", port))
			}

			if err := ln.Close(); err != nil {
				t.Fatalf("Close(): %v", err)
			}
			if _, err := ln.Accept(); !errors.Is(err, net.ErrClosed) {
				t.Fatalf("Accept após Close = %v, esperado net.ErrClosed", err)
			}
			// A porta inteira precisa estar livre imediatamente após Close.
			reopened, err := net.Listen("tcp", net.JoinHostPort("", port))
			if err != nil {
				t.Fatalf("reabrir porta %s após Close: %v", port, err)
			}
			_ = reopened.Close()
		})
	}
}

func TestListenPassthroughWildcard(t *testing.T) {
	t.Parallel()
	ln, err := Listen(":0")
	if err != nil {
		t.Fatalf("Listen(:0): %v", err)
	}
	defer ln.Close()
	if _, ok := ln.(*multiListener); ok {
		t.Fatal("Listen(:0) não deveria usar multiListener")
	}
}
