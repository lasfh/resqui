package httpclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

// h3TestCert é o certificado autoassinado dos servidores de teste.
var h3TestCert = sync.OnceValue(func() tls.Certificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "teste.local"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
})

// h3Server é um servidor HTTP/3 local que conta as conexões abertas.
type h3Server struct {
	port      int
	url       string // https://IP:porta
	srv       *http3.Server
	socket    *net.UDPConn
	openConns atomic.Int64 // conexões vivas agora
	total     atomic.Int64 // conexões já aceitas
}

// startH3 sobe o servidor em ip ("127.0.0.1" ou "::1"), em porta escolhida
// pelo sistema.
func startH3(t *testing.T, ip string, h http.Handler) *h3Server {
	t.Helper()
	return serveH3(t, listenUDP(t, ip), h)
}

// serveH3 é o startH3 de quem já tem o soquete aberto.
func serveH3(t *testing.T, socket *net.UDPConn, h http.Handler) *h3Server {
	t.Helper()
	addr := socket.LocalAddr().(*net.UDPAddr)
	s := &h3Server{socket: socket, port: addr.Port, url: "https://" + addr.String()}
	s.srv = &http3.Server{
		Handler:   h,
		TLSConfig: http3.ConfigureTLSConfig(&tls.Config{Certificates: []tls.Certificate{h3TestCert()}}),
		ConnContext: func(ctx context.Context, c *quic.Conn) context.Context {
			s.total.Add(1)
			s.openConns.Add(1)
			context.AfterFunc(c.Context(), func() { s.openConns.Add(-1) })
			return ctx
		},
	}
	go s.srv.Serve(socket)
	t.Cleanup(func() { s.srv.Close() })
	return s
}

func listenUDP(t *testing.T, ip string) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(ip)})
	if err != nil {
		if strings.Contains(ip, ":") {
			t.Skipf("sem IPv6 nesta máquina: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func newTestH3Transport(t *testing.T) *h3Transport {
	t.Helper()
	tr := newH3Transport(true, nil, nil)
	t.Cleanup(tr.CloseIdleConnections)
	return tr
}

func getH3(tr http.RoundTripper, ctx context.Context, url string) (*http.Response, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp, string(body), err
}

func waitH3(t *testing.T, what string, limit time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("não aconteceu em %v: %s", limit, what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

var helloHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "olá por "+r.Proto) })

func TestH3SendsRequest(t *testing.T) {
	s := startH3(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Encoding", "gzip")
		fmt.Fprintf(w, "%s|%s|%s|%s", r.Proto, r.Host, r.Header.Get("Accept-Encoding"), body)
	}))
	tr := newTestH3Transport(t)
	req, _ := http.NewRequest(http.MethodPost, s.url+"/x", strings.NewReader("corpo"))
	req.Host = "outro.test"
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	// Sem Accept-Encoding inventado e sem descompressão: os dois são do runner.
	if got, want := string(body), "HTTP/3.0|outro.test||corpo"; got != want {
		t.Errorf("servidor viu %q, quer %q", got, want)
	}
	if resp.Uncompressed || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Error("o transporte mexeu na compressão")
	}
	if resp.Proto != "HTTP/3.0" || resp.TLS == nil || resp.TLS.NegotiatedProtocol != "h3" {
		t.Errorf("Proto = %q, TLS = %+v", resp.Proto, resp.TLS)
	}
}

type trackingBody struct {
	io.Reader
	closed atomic.Bool
}

func (c *trackingBody) Close() error { c.closed.Store(true); return nil }

func TestH3RejectsHTTPWithoutTouchingNetwork(t *testing.T) {
	tr := newTestH3Transport(t)
	body := &trackingBody{Reader: strings.NewReader("x")}
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:1/", body)
	_, err := tr.RoundTrip(req)
	if err == nil || err.Error() != "o HTTP/3 só funciona com https, e o endereço é http://127.0.0.1:1" {
		t.Errorf("err = %v", err)
	}
	if !body.closed.Load() {
		t.Error("o corpo do pedido ficou aberto")
	}
	if tr.stack != nil {
		t.Error("a recusa abriu o soquete UDP")
	}
}

// O caso que motivou o discador próprio: o servidor só em uma das famílias, e a
// URL com localhost.
func TestH3LocalhostBothFamilies(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::1"} {
		t.Run(ip, func(t *testing.T) {
			s := startH3(t, ip, helloHandler)
			started := time.Now()
			_, body, err := getH3(newTestH3Transport(t), t.Context(), fmt.Sprintf("https://localhost:%d/", s.port))
			if err != nil || body != "olá por HTTP/3.0" {
				t.Fatalf("corpo = %q, err = %v", body, err)
			}
			t.Logf("em %v", time.Since(started).Round(time.Millisecond))
			if d := time.Since(started); d > 2*time.Second {
				t.Errorf("levou %v: a outra família não foi tentada a tempo", d)
			}
		})
	}
}

// A disputa com a ordem fixada, sem depender do que o sistema responde para
// localhost.
func TestH3RaceDialFamilies(t *testing.T) {
	v4 := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 443}
	v6 := &net.UDPAddr{IP: net.ParseIP("2001:db8::1"), Port: 443}
	s := startH3(t, "127.0.0.1", helloHandler)
	real := s.socket.LocalAddr().(*net.UDPAddr)
	st, err := newH3Stack(true, nil, nil, h3HandshakeIdleTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer st.close()
	connect := func(ctx context.Context) (*quic.Conn, error) {
		return st.quic.Dial(ctx, real, &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"h3"}}, nil)
	}
	// A falha do sistema ao enviar chega da quic-go neste tipo, como erro
	// interno local: é a forma que a disputa precisa reconhecer como rede, e
	// não como resposta do servidor.
	noRoute := error(&quic.TransportError{ErrorCode: quic.InternalError, ErrorMessage: "sendmsg: network is unreachable"})
	silence := error(&quic.IdleTimeoutError{})
	refused := error(&quic.TransportError{ErrorCode: alertNoALPN, Remote: true})

	silent := func(ctx context.Context) (*quic.Conn, error) { <-ctx.Done(); return nil, ctx.Err() }
	delay := func(d time.Duration, f func(context.Context) (*quic.Conn, error)) func(context.Context) (*quic.Conn, error) {
		return func(ctx context.Context) (*quic.Conn, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(d):
				return f(ctx)
			}
		}
	}
	fail := func(e error) func(context.Context) (*quic.Conn, error) {
		return func(context.Context) (*quic.Conn, error) { return nil, e }
	}
	cases := []struct {
		name        string
		first, next func(context.Context) (*quic.Conn, error)
		wantErr     error
		min, max    time.Duration
		triedOther  bool
	}{
		{"a primeira responde", connect, silent, nil, 0, 250 * time.Millisecond, false},
		{"a primeira cala", silent, connect, nil, happyEyeballsDelay, 2 * time.Second, true},
		{"a primeira falha na hora", fail(noRoute), connect, nil, 0, 250 * time.Millisecond, true},
		// Quem só tem IPv4: o IPv6 falha na hora quando chega a vez dele, e
		// isso não pode derrubar o IPv4, que ainda está no aperto de mão.
		{"a outra falha na hora e a primeira ainda corre", delay(happyEyeballsDelay+150*time.Millisecond, connect), fail(noRoute), nil,
			happyEyeballsDelay, 2 * time.Second, true},
		{"as duas falham e o silêncio vence", fail(noRoute), fail(silence), silence, 0, 250 * time.Millisecond, true},
		{"o silêncio vem antes", fail(silence), fail(noRoute), silence, 0, 250 * time.Millisecond, true},
		{"o servidor recusou", fail(refused), connect, refused, 0, 250 * time.Millisecond, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var triedOther atomic.Bool
			started := time.Now()
			conn, err := raceDial(t.Context(), []*net.UDPAddr{v6, v4}, func(ctx context.Context, d *net.UDPAddr) (*quic.Conn, error) {
				if d == v6 {
					return c.first(ctx)
				}
				triedOther.Store(true)
				return c.next(ctx)
			})
			d := time.Since(started)
			if err != c.wantErr || (conn != nil) != (c.wantErr == nil) {
				t.Errorf("conn = %v, err = %v; quer err = %v", conn != nil, err, c.wantErr)
			}
			if d < c.min || d > c.max {
				t.Errorf("levou %v, quer entre %v e %v", d, c.min, c.max)
			}
			if triedOther.Load() != c.triedOther {
				t.Errorf("tentou a outra família = %v", triedOther.Load())
			}
		})
	}
}

// As duas famílias completam o aperto de mão: a perdedora fecha.
func TestH3RaceLoserCloses(t *testing.T) {
	s := startH3(t, "127.0.0.1", helloHandler)
	real := s.socket.LocalAddr().(*net.UDPAddr)
	st, err := newH3Stack(true, nil, nil, h3HandshakeIdleTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer st.close()
	var ready sync.WaitGroup
	ready.Add(2)
	conn, err := raceDial(t.Context(), []*net.UDPAddr{{IP: net.IPv6loopback}, {IP: net.IPv4(127, 0, 0, 1)}},
		func(ctx context.Context, _ *net.UDPAddr) (*quic.Conn, error) {
			c, err := st.quic.Dial(context.WithoutCancel(ctx), real, &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"h3"}}, nil)
			ready.Done()
			ready.Wait()
			return c, err
		})
	if err != nil {
		t.Fatal(err)
	}
	waitH3(t, "sobrar só a vencedora", 2*time.Second, func() bool { return s.total.Load() == 2 && s.openConns.Load() == 1 })
	if conn.Context().Err() != nil {
		t.Error("a vencedora fechou")
	}
}

func TestH3TraceHooks(t *testing.T) {
	s := startH3(t, "127.0.0.1", helloHandler)
	tr := newTestH3Transport(t)
	var mu sync.Mutex
	var order []string
	var tlsState tls.ConnectionState
	record := func(n string) { mu.Lock(); defer mu.Unlock(); order = append(order, n) }
	trace := &httptrace.ClientTrace{
		GetConn:      func(string) { record("GetConn") },
		DNSStart:     func(httptrace.DNSStartInfo) { record("DNSStart") },
		DNSDone:      func(httptrace.DNSDoneInfo) { record("DNSDone") },
		ConnectStart: func(network, _ string) { record("ConnectStart(" + network + ")") },
		ConnectDone: func(_, _ string, err error) {
			// A família que perde a disputa termina cancelada, a qualquer
			// momento; a que vale é a que conectou.
			if err == nil {
				record("ConnectDone")
			}
		},
		TLSHandshakeStart: func() { record("TLSHandshakeStart") },
		TLSHandshakeDone: func(e tls.ConnectionState, _ error) {
			record("TLSHandshakeDone")
			mu.Lock()
			tlsState = e
			mu.Unlock()
		},
		GotConn:              func(i httptrace.GotConnInfo) { record(fmt.Sprintf("GotConn(%v)", i.Reused)) },
		WroteRequest:         func(httptrace.WroteRequestInfo) { record("WroteRequest") },
		GotFirstResponseByte: func() { record("GotFirstResponseByte") },
	}
	ctx := httptrace.WithClientTrace(t.Context(), trace)
	// Com o IP escrito há um destino só, e a ordem é exata: a conexão e o
	// aperto de mão do TLS cobrem o mesmo intervalo.
	for i, want := range [][]string{
		{"GetConn", "TLSHandshakeStart", "ConnectStart(udp)", "ConnectDone", "TLSHandshakeDone", "GotConn(false)", "WroteRequest", "GotFirstResponseByte"},
		{"GetConn", "GotConn(true)", "WroteRequest", "GotFirstResponseByte"},
	} {
		resp, _, err := getH3(tr, ctx, s.url)
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		if !slices.Equal(order, want) {
			t.Errorf("pedido %d: ganchos = %v\nquer %v", i, order, want)
		}
		if tlsState.Version != tls.VersionTLS13 || len(tlsState.PeerCertificates) == 0 {
			t.Errorf("estado do TLS vazio no gancho: %+v", tlsState)
		}
		order = nil
		mu.Unlock()
		if resp.TLS.DidResume {
			t.Error("retomou sessão sem ClientSessionCache")
		}
	}
	// Outra conexão ao mesmo servidor também não retoma a sessão.
	tr.CloseIdleConnections()
	resp, _, err := getH3(tr, t.Context(), s.url)
	if err != nil {
		t.Fatal(err)
	}
	if resp.TLS.DidResume || s.total.Load() != 2 {
		t.Errorf("DidResume = %v, conexões = %d", resp.TLS.DidResume, s.total.Load())
	}

	// Com nome, o DNS é resolvido antes de qualquer tentativa de conexão. A
	// ordem entre as duas famílias não é conferida: depende do sistema.
	tr.CloseIdleConnections()
	mu.Lock()
	order = nil
	mu.Unlock()
	if _, _, err := getH3(tr, ctx, fmt.Sprintf("https://localhost:%d/", s.port)); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	dnsIdx, connIdx := slices.Index(order, "DNSDone"), slices.Index(order, "ConnectStart(udp)")
	if slices.Index(order, "DNSStart") != 1 || dnsIdx != 2 || connIdx < dnsIdx {
		t.Errorf("com nome: ganchos = %v", order)
	}
}

func TestH3SelfExplainingErrors(t *testing.T) {
	// Um servidor QUIC que não é o de HTTP/3: outro ALPN, ou outra versão.
	otherQUIC := func(t *testing.T, protos []string, cfg *quic.Config) string {
		c := listenUDP(t, "127.0.0.1")
		ln, err := quic.Listen(c, &tls.Config{Certificates: []tls.Certificate{h3TestCert()}, NextProtos: protos}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		return "https://" + c.LocalAddr().String()
	}
	cases := []struct {
		name   string
		url    func(t *testing.T) string
		secure bool
		want   string
	}{
		{"porta que não fala QUIC", func(t *testing.T) string {
			return "https://" + listenUDP(t, "127.0.0.1").LocalAddr().String()
		}, false, "sem resposta em HTTP/3 de 127.0.0.1:%PORTA%: o servidor não fala HTTP/3 ou a rede bloqueia UDP"},
		{"QUIC sem h3", func(t *testing.T) string { return otherQUIC(t, []string{"outro"}, nil) }, false,
			`o servidor não negociou HTTP/3 (não aceitou o ALPN "h3")`},
		{"QUIC de outra versão", func(t *testing.T) string {
			return otherQUIC(t, []string{"h3"}, &quic.Config{Versions: []quic.Version{quic.Version2}})
		}, false, "o servidor não fala a versão 1 do QUIC, a que o Resqui usa no HTTP/3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			url := c.url(t)
			started := time.Now()
			tr := newTestH3Transport(t)
			tr.handshakeTimeout = 300 * time.Millisecond // o silêncio é o mesmo em 5 s
			_, _, err := getH3(tr, t.Context(), url)
			want := strings.ReplaceAll(c.want, "%PORTA%", url[strings.LastIndex(url, ":")+1:])
			if err == nil || err.Error() != want {
				t.Errorf("err = %v\nquer %s", err, want)
			}
			t.Logf("em %v: %v", time.Since(started).Round(time.Millisecond), err)
		})
	}

	t.Run("certificado recusado", func(t *testing.T) {
		s := startH3(t, "127.0.0.1", helloHandler)
		tr := newH3Transport(false, nil, nil)
		defer tr.CloseIdleConnections()
		_, _, err := getH3(tr, t.Context(), s.url)
		if _, ok := errors.AsType[*tls.CertificateVerificationError](err); !ok {
			t.Fatalf("err = %T: %v", err, err)
		}
		if !strings.HasPrefix(err.Error(), "tls: failed to verify certificate: x509:") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("nome que não resolve", func(t *testing.T) {
		_, _, err := getH3(newTestH3Transport(t), t.Context(), "https://nao-existe.invalid/")
		if _, ok := errors.AsType[*net.DNSError](err); !ok {
			t.Errorf("err = %T: %v", err, err)
		}
	})
}

// O alerta que vem do servidor sai com o texto que o crypto/tls usa por TCP.
func TestH3RemoteTLSError(t *testing.T) {
	err := explainQUICError(&quic.TransportError{Remote: true, ErrorCode: 0x100 + 116})
	if got, want := err.Error(), "remote error: tls: certificate required"; got != want {
		t.Errorf("got %q, quer %q", got, want)
	}
}

func TestH3DropMidResponse(t *testing.T) {
	started := make(chan struct{}, 4)
	mayAbort := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/meio", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "começo")
		w.(http.Flusher).Flush()
		started <- struct{}{}
		<-r.Context().Done()
	})
	mux.HandleFunc("/aborta", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "começo")
		w.(http.Flusher).Flush()
		// O RESET do QUIC descarta o que ainda não foi lido: sem esperar, o
		// cliente às vezes nem veria o cabeçalho.
		<-mayAbort
		panic(http.ErrAbortHandler)
	})

	read := func(t *testing.T, tr http.RoundTripper, url string, after func()) error {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		resp, err := tr.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		after()
		_, err = io.ReadAll(resp.Body)
		return err
	}

	t.Run("o handler aborta", func(t *testing.T) {
		s := startH3(t, "127.0.0.1", mux)
		err := read(t, newTestH3Transport(t), s.url+"/aborta", func() { close(mayAbort) })
		if err == nil || !strings.HasPrefix(err.Error(), "o servidor interrompeu a resposta em HTTP/3 (H3_") {
			t.Errorf("err = %v", err)
		}
		t.Log(err)
	})
	t.Run("o servidor fecha", func(t *testing.T) {
		s := startH3(t, "127.0.0.1", mux)
		err := read(t, newTestH3Transport(t), s.url+"/meio", func() { <-started; go s.srv.Close() })
		if err == nil || !strings.HasPrefix(err.Error(), "o servidor fechou a conexão HTTP/3 (H3_") {
			t.Errorf("err = %v", err)
		}
		t.Log(err)
	})
	t.Run("o servidor some", func(t *testing.T) {
		s := startH3(t, "127.0.0.1", mux)
		tr := newTestH3Transport(t)
		st, err := tr.acquire()
		if err != nil {
			t.Fatal(err)
		}
		defer tr.release(false)
		// O prazo de verdade é de 30 s; o teste não precisa esperar por ele.
		st.h3.QUICConfig.MaxIdleTimeout = time.Second
		err = read(t, tr, s.url+"/meio", func() { <-started; s.socket.Close() })
		if err == nil || err.Error() != "a conexão HTTP/3 parou de responder" {
			t.Errorf("err = %v", err)
		}
	})
}

func TestH3IdleConnectionCloses(t *testing.T) {
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.Handle("/", helloHandler)
	mux.HandleFunc("/aberto", func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		<-release
		io.WriteString(w, "fim")
	})
	s := startH3(t, "127.0.0.1", mux)
	idleSrv := startH3(t, "127.0.0.1", helloHandler)
	tr := newTestH3Transport(t)
	tr.idleTimeout = 200 * time.Millisecond

	// (i) parada, fecha, e o soquete vai junto.
	if _, _, err := getH3(tr, t.Context(), s.url); err != nil {
		t.Fatal(err)
	}
	if s.openConns.Load() != 1 {
		t.Fatalf("abertas = %d logo depois do pedido", s.openConns.Load())
	}
	waitH3(t, "fechar a conexão parada", 2*time.Second, func() bool { return s.openConns.Load() == 0 })
	tr.mu.Lock()
	if tr.stack != nil {
		t.Error("a pilha ficou montada")
	}
	tr.mu.Unlock()

	// (ii) um corpo aberto segura a conexão dele, e só a dele.
	req, _ := http.NewRequest(http.MethodGet, s.url+"/aberto", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := getH3(tr, t.Context(), idleSrv.url); err != nil {
		t.Fatal(err)
	}
	waitH3(t, "fechar a conexão parada ao outro servidor", 2*time.Second, func() bool { return idleSrv.openConns.Load() == 0 })
	time.Sleep(3 * tr.idleTimeout)
	if s.openConns.Load() != 1 {
		t.Fatal("a conexão com o corpo aberto fechou")
	}
	close(release)
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "fim" {
		t.Fatalf("corpo = %q, err = %v", body, err)
	}
	resp.Body.Close()
	resp.Body.Close() // fechar duas vezes não desconta duas
	waitH3(t, "fechar depois do corpo", 2*time.Second, func() bool { return s.openConns.Load() == 0 })

	// (iii) o pedido seguinte abre outra.
	if _, _, err := getH3(tr, t.Context(), s.url); err != nil {
		t.Fatal(err)
	}
	if s.total.Load() != 3 || tr.inFlight != 0 {
		t.Errorf("conexões = %d, em andamento = %d", s.total.Load(), tr.inFlight)
	}
}

// O http3.Transport esquece, sem fechar, a conexão em que um pedido falhou. O
// nosso a fecha junto com o resto.
func TestH3ForgottenConnectionAlsoCloses(t *testing.T) {
	s := startH3(t, "127.0.0.1", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	tr := newTestH3Transport(t)
	tr.idleTimeout = 300 * time.Millisecond
	st, err := tr.acquire()
	if err != nil {
		t.Fatal(err)
	}
	var conn *quic.Conn
	dial := st.h3.Dial
	st.h3.Dial = func(ctx context.Context, addr string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
		c, err := dial(ctx, addr, tlsCfg, cfg)
		conn = c
		return c, err
	}
	if _, _, err := getH3(tr, t.Context(), s.url); err == nil {
		t.Fatal("quer erro")
	}
	st.h3.CloseIdleConnections()
	if conn.Context().Err() != nil {
		t.Log("a biblioteca passou a fechar a conexão do pedido que falhou")
	}
	tr.release(false)
	waitH3(t, "fechar a conexão esquecida", 2*time.Second, func() bool { return conn.Context().Err() != nil })
}

// O ping segura a conexão de uma resposta calada por mais tempo que o prazo de
// ociosidade do QUIC.
func TestH3SilentResponseStaysAlive(t *testing.T) {
	s := startH3(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		time.Sleep(2500 * time.Millisecond)
		io.WriteString(w, "fim")
	}))
	tr := newTestH3Transport(t)
	tr.idleTimeout = 100 * time.Millisecond
	st, err := tr.acquire()
	if err != nil {
		t.Fatal(err)
	}
	// A quic-go pinga na metade do prazo quando ele é menor que o dobro de
	// quicKeepAlivePeriod; o que se confere é que o ping existe.
	st.h3.QUICConfig.MaxIdleTimeout = time.Second
	tr.release(false)
	if _, body, err := getH3(tr, t.Context(), s.url); err != nil || body != "fim" {
		t.Errorf("corpo = %q, err = %v", body, err)
	}
}

func TestH3CancellationAndTimeout(t *testing.T) {
	exited := make(chan struct{}, 4)
	mux := http.NewServeMux()
	mux.Handle("/", helloHandler)
	mux.HandleFunc("/lento", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done(); exited <- struct{}{} })
	mux.HandleFunc("/sse", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: 1\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		exited <- struct{}{}
	})
	s := startH3(t, "127.0.0.1", mux)
	tr := newTestH3Transport(t)

	// Prazo com a resposta pendente.
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, _, err := getH3(tr, ctx, s.url+"/lento"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("prazo: err = %v", err)
	}
	<-exited

	// SSE cancelado no meio.
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"/sse", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 64)
	if n, err := resp.Body.Read(b); string(b[:n]) != "data: 1\n\n" || err != nil {
		t.Fatalf("leu %q, %v", b[:n], err)
	}
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, err := resp.Body.Read(b); !errors.Is(err, context.Canceled) {
		t.Errorf("SSE: err = %v", err)
	}
	resp.Body.Close()
	<-exited

	// Cada abandono largou a conexão dele (ver release): o pedido seguinte abre
	// outra, e é atendido.
	if _, body, err := getH3(tr, t.Context(), s.url); err != nil || body == "" {
		t.Errorf("depois: %q, %v", body, err)
	}
	if s.total.Load() != 3 {
		t.Errorf("conexões = %d, quer 3: uma por abandono e a do pedido final", s.total.Load())
	}
}

// O servidor morre sem se despedir e outro sobe na mesma porta, como num
// restart com kill -9. O pedido que cai na conexão guardada fica sem resposta;
// quem desiste dele e reenvia tem de alcançar o servidor novo na hora, e não
// voltar à conexão morta.
func TestH3ServerRestartAfterHardKill(t *testing.T) {
	s := startH3(t, "127.0.0.1", helloHandler)
	tr := newTestH3Transport(t)
	tr.idleTimeout = time.Minute // a conexão fica guardada: quem a larga é o abandono
	if _, _, err := getH3(tr, t.Context(), s.url); err != nil {
		t.Fatal(err)
	}
	addr := s.socket.LocalAddr().(*net.UDPAddr)
	s.socket.Close() // sem CONNECTION_CLOSE: o cliente não fica sabendo
	nextSocket, err := net.ListenUDP("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nextSocket.Close() })
	serveH3(t, nextSocket, helloHandler)

	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, _, err := getH3(tr, ctx, s.url); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("na conexão morta: err = %v, quer o prazo", err)
	}
	started := time.Now()
	_, body, err := getH3(tr, t.Context(), s.url)
	if err != nil || body != "olá por HTTP/3.0" {
		t.Fatalf("reenvio: corpo = %q, err = %v", body, err)
	}
	if d := time.Since(started); d > 2*time.Second {
		t.Errorf("o reenvio levou %v: voltou à conexão morta", d)
	}
}

// A discagem sobrevive a quem desistiu dela. Sem largá-la no abandono, o
// pedido seguinte ao mesmo servidor receberia o erro dela, velho, sem tocar na
// rede — com o servidor já no ar.
func TestH3AbandonedDialLeavesNoStaleError(t *testing.T) {
	silent := listenUDP(t, "127.0.0.1")
	addr := silent.LocalAddr().(*net.UDPAddr)
	url := "https://" + addr.String()
	tr := newTestH3Transport(t)
	tr.handshakeTimeout = 400 * time.Millisecond
	tr.idleTimeout = time.Minute

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, _, err := getH3(tr, ctx, url); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("na porta muda: err = %v, quer o prazo", err)
	}
	// O servidor sobe depois de a discagem abandonada ter tido tempo de falhar.
	time.Sleep(tr.handshakeTimeout + 200*time.Millisecond)
	silent.Close()
	nextSocket, err := net.ListenUDP("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nextSocket.Close() })
	serveH3(t, nextSocket, helloHandler)
	if _, body, err := getH3(tr, t.Context(), url); err != nil || body != "olá por HTTP/3.0" {
		t.Errorf("com o servidor no ar: corpo = %q, err = %v", body, err)
	}
}

// 0.0.0.0 e :: como destino são "esta máquina", como no TCP.
func TestH3UnspecifiedAddressIsLoopback(t *testing.T) {
	socket, err := net.ListenUDP("udp", nil) // todas as interfaces, nas duas famílias
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { socket.Close() })
	s := serveH3(t, socket, helloHandler)
	for _, host := range []string{"0.0.0.0", "[::]"} {
		t.Run(host, func(t *testing.T) {
			if host == "[::]" {
				listenUDP(t, "::1") // pula onde não há IPv6
			}
			_, body, err := getH3(newTestH3Transport(t), t.Context(), fmt.Sprintf("https://%s:%d/", host, s.port))
			if err != nil || body != "olá por HTTP/3.0" {
				t.Errorf("corpo = %q, err = %v", body, err)
			}
		})
	}
}

func TestH3Targets(t *testing.T) {
	cases := []struct{ addr, want string }{
		{"127.0.0.1:8443", "127.0.0.1:8443"},
		// A porta vazia de "https://host:/" é a padrão, como no net/http.
		{"127.0.0.1:", "127.0.0.1:443"},
		{"0.0.0.0:8443", "127.0.0.1:8443"},
		{"[::]:8443", "[::1]:8443"},
		{"[::1]:https", "[::1]:443"},
	}
	for _, c := range cases {
		targets, err := udpTargets(t.Context(), nil, c.addr)
		if err != nil || len(targets) != 1 || targets[0].String() != c.want {
			t.Errorf("%s: destinos = %v, err = %v; quer %s", c.addr, targets, err, c.want)
		}
	}
}

// A falha do sistema ao enviar sai com o texto do sistema, sem o código do
// QUIC na frente, e a de protocolo continua com ele.
func TestH3LocalSendFailureWithoutJargon(t *testing.T) {
	noRoute := &quic.TransportError{ErrorCode: quic.InternalError, ErrorMessage: "write udp [::]:5000->[fe80::1]:443: sendmsg: no route to host"}
	if got, want := explainQUICError(noRoute).Error(), "a conexão HTTP/3 falhou: write udp [::]:5000->[fe80::1]:443: sendmsg: no route to host"; got != want {
		t.Errorf("got %q\nquer %q", got, want)
	}
	protocol := &quic.TransportError{ErrorCode: quic.FlowControlError, Remote: true, ErrorMessage: "limite"}
	if got := explainQUICError(protocol).Error(); !strings.Contains(got, "FLOW_CONTROL_ERROR") {
		t.Errorf("got %q: o código do erro de protocolo sumiu", got)
	}
}

func TestH3CancelDuringDial(t *testing.T) {
	silent := listenUDP(t, "127.0.0.1")
	tr := newTestH3Transport(t)
	tr.idleTimeout = 100 * time.Millisecond
	before := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	started := time.Now()
	_, _, err := getH3(tr, ctx, "https://"+silent.LocalAddr().String())
	if !errors.Is(err, context.Canceled) || time.Since(started) > time.Second {
		t.Errorf("err = %v em %v", err, time.Since(started))
	}
	during := runtime.NumGoroutine()
	waitH3(t, "a discagem abandonada terminar", 2*time.Second, func() bool { return runtime.NumGoroutine() <= before })
	t.Logf("goroutines: %d antes, %d logo depois de cancelar, %d no fim (%v)", before, during, runtime.NumGoroutine(), time.Since(started).Round(time.Millisecond))
}

func TestH3ConcurrentRequests(t *testing.T) {
	var servers []*h3Server
	for range 4 {
		servers = append(servers, startH3(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			w.Write(body)
		})))
	}
	tr := newTestH3Transport(t)
	tr.idleTimeout = time.Millisecond // o fechamento corre junto com os pedidos
	var wg sync.WaitGroup
	for i := range 200 {
		wg.Go(func() {
			want := strings.Repeat(fmt.Sprint(i), 5000)
			resp, err := tr.RoundTrip(must(http.NewRequest(http.MethodPost, servers[i%4].url, strings.NewReader(want))))
			if err != nil {
				t.Error(err)
				return
			}
			defer resp.Body.Close()
			if got, err := io.ReadAll(resp.Body); err != nil || string(got) != want {
				t.Errorf("pedido %d: %d bytes, %v", i, len(got), err)
			}
		})
		if i%40 == 0 {
			time.Sleep(3 * time.Millisecond)
		}
	}
	wg.Wait()
	for _, s := range servers {
		waitH3(t, "fechar tudo no fim", 3*time.Second, func() bool { return s.openConns.Load() == 0 })
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tr.inFlight != 0 {
		t.Errorf("em andamento = %d", tr.inFlight)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// Um transporte abandonado sem ninguém o fechar solta tudo sozinho.
func TestH3AbandonedDoesNotLeak(t *testing.T) {
	s := startH3(t, "127.0.0.1", helloHandler)
	abandon := func(n int) {
		for range n {
			tr := newH3Transport(true, nil, nil)
			tr.idleTimeout = 300 * time.Millisecond
			if _, _, err := getH3(tr, t.Context(), s.url); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Uma volta antes de contar, para as goroutines fixas do servidor nascerem.
	abandon(1)
	waitH3(t, "a primeira conexão fechar", 3*time.Second, func() bool { return s.openConns.Load() == 0 })
	time.Sleep(100 * time.Millisecond)
	before := runtime.NumGoroutine()
	abandon(5)
	during := runtime.NumGoroutine()
	waitH3(t, "as goroutines voltarem ao começo", 3*time.Second, func() bool { return runtime.NumGoroutine() <= before })
	t.Logf("goroutines (cliente e servidor): %d antes, %d com 5 transportes parados, %d no fim", before, during, runtime.NumGoroutine())
}

func TestH3SilencesBufferWarning(t *testing.T) {
	silenceBufferWarning()
	if v := os.Getenv("QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING"); v == "" {
		t.Error("a variável não foi definida")
	}
}
