package mockserver

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	dommock "github.com/lasfh/resqui/internal/domain/mock"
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

func TestMockLoopbackAcceptsIPv4AndIPv6(t *testing.T) {
	if !ipv6LoopbackAvailable(t) {
		t.Skip("IPv6 loopback indisponível neste ambiente")
	}

	routes := []Route{
		{
			Method: http.MethodGet,
			Path:   "/ping",
			Mocks: []dommock.Mock{
				{Name: "pong", Status: http.StatusOK, ContentType: "text/plain", Body: "pong"},
			},
		},
	}
	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) {
		return routes, nil
	}, slog.New(slog.DiscardHandler))
	t.Cleanup(m.Close)

	port := freePort(t)
	if err := m.Apply(dommock.MockConfig{CollectionID: "col-v6", Enabled: true, Port: port}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	cli := &http.Client{Timeout: 3 * time.Second}
	check := func(phase string) {
		t.Helper()
		for _, url := range []string{
			fmt.Sprintf("http://127.0.0.1:%d/ping", port),
			fmt.Sprintf("http://[::1]:%d/ping", port),
		} {
			resp, err := cli.Get(url)
			if err != nil {
				t.Fatalf("%s GET %s: %v", phase, url, err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "pong" {
				t.Fatalf("%s GET %s = (%d, %q)", phase, url, resp.StatusCode, body)
			}
		}
	}

	check("inicial loopback")
	m.SetAllowLAN(true)
	check("rede local ligada")
	m.SetAllowLAN(false)
	check("apos desligar rede local")
}
