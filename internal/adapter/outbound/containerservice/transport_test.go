package containerservice

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// fakeTCPEngine implementa dial para apontar diretamente ao httptest.Server.
type fakeTCPEngine struct {
	engine
	addr string
}

func (m fakeTCPEngine) dial(ctx context.Context, _ int) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", m.addr)
}

func TestServiceTransportSelectsProtocol(t *testing.T) {
	t.Parallel()

	var protos http.Protocols
	protos.SetHTTP1(true)
	protos.SetUnencryptedHTTP2(true)

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Trailer", "X-Proto-Trailer")
		w.Header().Set("X-Proto-Major", strconv.Itoa(r.ProtoMajor))
		_, _ = io.WriteString(w, fmt.Sprintf("proto=%d", r.ProtoMajor))
		if r.ProtoMajor == 2 {
			w.Header().Set("X-Proto-Trailer", "h2c-ok")
		}
	}))
	srv.Config.Protocols = &protos
	srv.Start()
	t.Cleanup(srv.Close)

	tr := newTransport(fakeTCPEngine{addr: srv.Listener.Addr().String()}, 0, func() string { return "svc" }, 8080)
	t.Cleanup(tr.CloseIdleConnections)

	cases := []struct {
		name        string
		method      string
		contentType string
		wantProto   string
		trailer     string
	}{
		{
			name:        "get sem content-type usa http1",
			method:      http.MethodGet,
			contentType: "",
			wantProto:   "1",
		},
		{
			name:        "json usa http1",
			method:      http.MethodPost,
			contentType: "application/json",
			wantProto:   "1",
		},
		{
			name:        "grpc-web usa http1",
			method:      http.MethodPost,
			contentType: "application/grpc-web",
			wantProto:   "1",
		},
		{
			name:        "grpc puro usa h2c",
			method:      http.MethodPost,
			contentType: "application/grpc",
			wantProto:   "2",
			trailer:     "h2c-ok",
		},
		{
			name:        "grpc+proto usa h2c",
			method:      http.MethodPost,
			contentType: "application/grpc+proto",
			wantProto:   "2",
			trailer:     "h2c-ok",
		},
		{
			name:        "grpc com parametro usa h2c",
			method:      http.MethodPost,
			contentType: "application/grpc; charset=utf-8",
			wantProto:   "2",
			trailer:     "h2c-ok",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), tc.method, "http://servico/teste", nil)
			if err != nil {
				t.Fatalf("criar requisição: %v", err)
			}
			// Simula o comportamento do httputil.ReverseProxy, que força ProtoMajor=1
			// antes de chamar Transport.RoundTrip.
			req.ProtoMajor = 1
			req.ProtoMinor = 1
			req.Proto = "HTTP/1.1"
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			resp, err := tr.RoundTrip(req)
			if err != nil {
				t.Fatalf("round trip: %v", err)
			}
			defer resp.Body.Close()
			if _, err := io.ReadAll(resp.Body); err != nil {
				t.Fatalf("ler corpo: %v", err)
			}
			if got := resp.Header.Get("X-Proto-Major"); got != tc.wantProto {
				t.Errorf("ProtoMajor = %q, esperado %q", got, tc.wantProto)
			}
			if tc.trailer != "" {
				if got := resp.Trailer.Get("X-Proto-Trailer"); got != tc.trailer {
					t.Errorf("trailer X-Proto-Trailer = %q, esperado %q", got, tc.trailer)
				}
			}
		})
	}
}
