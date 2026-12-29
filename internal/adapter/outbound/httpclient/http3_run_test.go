package httpclient

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
	"golang.org/x/net/dns/dnsmessage"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// newH3Runner é um Runner cujos transportes de HTTP/3 desistem do aperto de mão
// em handshakeTimeout, e não em 5 s. O campo só pode mudar antes do primeiro pedido.
func newH3Runner(t *testing.T, handshakeTimeout time.Duration) *Runner {
	t.Helper()
	r := New()
	for _, insecure := range []bool{true, false} {
		tr := r.transport(Options{HTTPVersion: HTTP3, SkipTLSVerify: insecure}).(*h3Transport)
		tr.handshakeTimeout = handshakeTimeout
		t.Cleanup(tr.CloseIdleConnections)
	}
	return r
}

// h3Options aceita o certificado autoassinado dos servidores de teste.
var h3Options = Options{HTTPVersion: HTTP3, SkipTLSVerify: true, FollowRedirects: true}

func TestRunHTTP3(t *testing.T) {
	// Vem por canal, e não por variável: o detector de corrida não vê ordem
	// entre goroutines que só conversam por UDP.
	type seen struct {
		receivedRequest
		proto, remote string
	}
	seenCh := make(chan seen, 1)
	s := startH3(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seenCh <- seen{proto: r.Proto, remote: r.RemoteAddr, receivedRequest: receivedRequest{method: r.Method, path: r.URL.Path,
			rawQuery: r.URL.RawQuery, host: r.Host, header: r.Header.Clone(), body: string(b)}}
		time.Sleep(5 * time.Millisecond)
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, "criado")
	}))
	spec := Spec{
		Method: "post", URL: s.url + "/itens?b=2",
		Query:   []shared.KeyValue{kv("a", "{{v}}", true)},
		Headers: []shared.KeyValue{kv("Host", "api.exemplo", true), kv("X-Meu", "1", true)},
		Body:    collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{"v":"{{v}}"}`},
		Vars:    Vars{"v": "x"},
		Options: h3Options,
	}
	r := newH3Runner(t, h3HandshakeIdleTimeout)

	for i, fresh := range []bool{true, false} {
		resp := r.Run(t.Context(), spec)
		if resp.Error != "" || resp.Status != http.StatusCreated || resp.StatusText != "Created" || resp.Body != "criado" {
			t.Fatalf("#%d: status %d %q, corpo %q, erro %q", i, resp.Status, resp.StatusText, resp.Body, resp.Error)
		}
		got := <-seenCh
		if got.proto != "HTTP/3.0" {
			t.Errorf("#%d: o servidor viu %q", i, got.proto)
		}
		if got.method != "POST" || got.path != "/itens" || got.rawQuery != "b=2&a=x" || got.body != `{"v":"x"}` ||
			got.host != "api.exemplo" || got.header.Get("X-Meu") != "1" || !strings.HasPrefix(got.header.Get("Content-Type"), "application/json") {
			t.Errorf("#%d: o servidor recebeu %+v", i, got)
		}

		n := resp.Network
		if n == nil || resp.Timings == nil {
			t.Fatalf("#%d: rede = %+v, fases = %+v", i, n, resp.Timings)
		}
		if n.HTTPVersion != "HTTP/3" || n.TLSVersion != "TLS 1.3" || n.TLSCipher == "" || n.CertificateCN != "teste.local" {
			t.Errorf("#%d: rede = %+v", i, n)
		}
		// O endereço local é o que o servidor viu chegar: o IP de saída com a
		// porta do soquete do QUIC, e não "[::]".
		if n.LocalAddress != got.remote || n.RemoteAddress != s.socket.LocalAddr().String() {
			t.Errorf("#%d: local = %q, remoto = %q; o servidor viu %q", i, n.LocalAddress, n.RemoteAddress, got.remote)
		}

		f := resp.Timings
		if n.Reused == fresh || (f.Connect > 0) != fresh || f.DNS != 0 || f.TLS != 0 || f.FirstByte < 4 {
			t.Errorf("#%d: reused = %v, fases = %+v", i, n.Reused, *f)
		}
		if sum := f.DNS + f.Connect + f.TLS + f.FirstByte + f.Download; sum > resp.DurationMS {
			t.Errorf("#%d: fases %+v somam %.3f > total %.3f", i, *f, sum, resp.DurationMS)
		}
	}
}

// slowDNS é um servidor de DNS local que demora para responder que todo nome
// é 127.0.0.1 (e que não tem IPv6), e o resolvedor do próprio Go apontado para
// ele. É o resolvedor de costume no Linux; no macOS o padrão é o do sistema,
// e por isso o teste precisa pedi-lo.
func slowDNS(t *testing.T, delay time.Duration) *net.Resolver {
	t.Helper()
	socket := listenUDP(t, "127.0.0.1")
	go func() {
		b := make([]byte, 1500)
		for {
			n, from, err := socket.ReadFrom(b)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(b[:n]) != nil || len(m.Questions) == 0 {
				continue
			}
			go func() {
				time.Sleep(delay)
				m.Response, m.RecursionAvailable, m.Additionals = true, true, nil
				if q := m.Questions[0]; q.Type == dnsmessage.TypeA {
					m.Answers = []dnsmessage.Resource{{
						Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class, TTL: 1},
						Body:   &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}},
					}}
				}
				if r, err := m.Pack(); err == nil {
					socket.WriteTo(r, from)
				}
			}()
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "udp", socket.LocalAddr().String())
	}}
}

// O resolvedor do próprio Go abre uma conexão UDP com o servidor de DNS. Ela
// não é a conexão do pedido: anunciada como se fosse, o tempo da consulta
// entraria na fase do DNS e de novo na da conexão.
func TestRunHTTP3DNSDoesNotCountInConnect(t *testing.T) {
	const delay = 150 * time.Millisecond
	s := startH3(t, "127.0.0.1", helloHandler)
	r := newH3Runner(t, h3HandshakeIdleTimeout)
	r.transport(h3Options).(*h3Transport).resolver = slowDNS(t, delay)

	resp := r.Run(t.Context(), Spec{Method: "GET", URL: fmt.Sprintf("https://lento.test:%d/", s.port), Options: h3Options})
	if resp.Error != "" || resp.Timings == nil {
		t.Fatalf("erro %q, fases %+v", resp.Error, resp.Timings)
	}
	f := resp.Timings
	if f.DNS < 100 || f.Connect <= 0 {
		t.Errorf("fases = %+v: a consulta ao DNS de teste não foi medida, ou a conexão não foi", *f)
	}
	if sum := f.DNS + f.Connect + f.TLS + f.FirstByte + f.Download; sum > resp.DurationMS {
		t.Errorf("fases %+v somam %.1f > total %.1f: o DNS entrou na conexão", *f, sum, resp.DurationMS)
	}
}

// As fases são as do último salto: num redirecionamento para o mesmo servidor
// a resposta final vem pela conexão já aberta, sem fase de conexão nem de TLS,
// e o que marca a conexão como QUIC recomeça junto.
func TestRunHTTP3LastHopTimings(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ir", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/fim", http.StatusFound) })
	mux.Handle("/fim", helloHandler)
	s := startH3(t, "127.0.0.1", mux)

	resp := newH3Runner(t, h3HandshakeIdleTimeout).Run(t.Context(), Spec{Method: "GET", URL: s.url + "/ir", Options: h3Options})
	if resp.Error != "" || resp.Body != "olá por HTTP/3.0" || resp.Network == nil || resp.Timings == nil {
		t.Fatalf("corpo %q, erro %q, rede %+v, fases %+v", resp.Body, resp.Error, resp.Network, resp.Timings)
	}
	if f := resp.Timings; !resp.Network.Reused || f.DNS != 0 || f.Connect != 0 || f.TLS != 0 {
		t.Errorf("reused = %v, fases = %+v: são as do primeiro salto", resp.Network.Reused, *f)
	}
	if n := resp.Network; n.HTTPVersion != "HTTP/3" || n.TLSVersion != "TLS 1.3" {
		t.Errorf("rede = %+v", *n)
	}
}

// Só o endereço UDP sem IP é trocado; o que não dá para descobrir fica como
// veio.
func TestLocalAddress(t *testing.T) {
	socket := &net.UDPAddr{IP: net.IPv6unspecified, Port: 4433}
	cases := []struct {
		name          string
		local, remote net.Addr
		want          string
	}{
		{"TCP", &net.TCPAddr{IP: net.IPv6unspecified, Port: 80}, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}, "[::]:80"},
		{"UDP sem IP", socket, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}, "127.0.0.1:4433"},
		{"UDP com IP", &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 9}, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}, "10.0.0.1:9"},
		{"sem o remoto", socket, nil, "[::]:4433"},
	}
	for _, c := range cases {
		if got := localAddress(c.local, c.remote); got != c.want {
			t.Errorf("%s: %q, quer %q", c.name, got, c.want)
		}
	}
}

// Um servidor só de TCP não vira HTTP/2 nem HTTP/1.1, e o erro diz o que
// houve: "tempo limite" culparia a opção da pessoa, que nem estourou.
func TestRunHTTP3DoesNotFallBack(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()

	opts := h3Options
	opts.TimeoutSeconds = 30
	resp := newH3Runner(t, 300*time.Millisecond).Run(t.Context(), Spec{Method: "GET", URL: srv.URL, Options: opts})
	want := "sem resposta em HTTP/3 de " + srv.Listener.Addr().String() + ": o servidor não fala HTTP/3 ou a rede bloqueia UDP"
	if resp.Error != want {
		t.Errorf("erro = %q\nquer  %q", resp.Error, want)
	}
	if hits.Load() != 0 {
		t.Errorf("o pedido chegou por TCP %d vezes", hits.Load())
	}
}

// tcpAndUDPOnSamePort abre as duas escutas em 127.0.0.1. A porta é a que o
// sistema deu ao TCP; no UDP ela pode estar ocupada, e aí se tenta outra.
func tcpAndUDPOnSamePort(t *testing.T) (net.Listener, *net.UDPConn) {
	t.Helper()
	var lastErr error
	for range 20 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		socket, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
		if err == nil {
			t.Cleanup(func() { socket.Close() })
			return ln, socket
		}
		ln.Close()
		lastErr = err
	}
	t.Fatalf("nenhuma porta livre nos dois protocolos: %v", lastErr)
	return nil, nil
}

// O servidor anuncia o HTTP/3 pelo Alt-Svc e o atende na mesma porta; mesmo
// assim a automática fica no TCP, na primeira ida e na seguinte.
func TestRunAutoDoesNotUseHTTP3(t *testing.T) {
	ln, socket := tcpAndUDPOnSamePort(t)
	tcpSrv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Alt-Svc", fmt.Sprintf(`h3=":%d"; ma=3600`, ln.Addr().(*net.TCPAddr).Port))
		io.WriteString(w, r.Proto)
	}))
	tcpSrv.Listener.Close()
	tcpSrv.Listener = ln
	tcpSrv.EnableHTTP2 = true
	tcpSrv.StartTLS()
	defer tcpSrv.Close()
	udpSrv := serveH3(t, socket, helloHandler)

	r := newH3Runner(t, h3HandshakeIdleTimeout)
	for range 2 {
		resp := r.Run(t.Context(), Spec{Method: "GET", URL: tcpSrv.URL, Options: Options{SkipTLSVerify: true}})
		if resp.Error != "" || resp.Body != "HTTP/2.0" {
			t.Errorf("automática: corpo %q, erro %q", resp.Body, resp.Error)
		}
	}
	if n := udpSrv.total.Load(); n != 0 {
		t.Errorf("a automática abriu %d conexões HTTP/3", n)
	}
	// A mesma URL com a versão fixa prova que o HTTP/3 estava lá para ser usado.
	if resp := r.Run(t.Context(), Spec{Method: "GET", URL: tcpSrv.URL, Options: h3Options}); resp.Body != "olá por HTTP/3.0" {
		t.Errorf("fixa: corpo %q, erro %q", resp.Body, resp.Error)
	}
}

func TestRunHTTP3RequiresHTTPS(t *testing.T) {
	var hits atomic.Int64
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer plain.Close()
	secure := startH3(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/destino", http.StatusFound)
	}))

	want := "o HTTP/3 só funciona com https, e o endereço é " + plain.URL
	for name, url := range map[string]string{
		"http":                    plain.URL + "/x",
		"sem esquema":             strings.TrimPrefix(plain.URL, "http://"),
		"redirecionado para http": secure.url,
	} {
		started := time.Now()
		resp := newH3Runner(t, h3HandshakeIdleTimeout).Run(t.Context(), Spec{Method: "GET", URL: url, Options: h3Options})
		if resp.Error != want {
			t.Errorf("%s: erro = %q\nquer %q", name, resp.Error, want)
		}
		if d := time.Since(started); d > 2*time.Second {
			t.Errorf("%s: levou %v; a recusa é na hora", name, d)
		}
	}
	if hits.Load() != 0 {
		t.Errorf("o servidor de http foi chamado %d vezes", hits.Load())
	}
}

// Quem verifica o certificado vê o erro do TLS, sem o código do QUIC na
// frente, e não pega carona na conexão aberta sem verificar.
func TestRunHTTP3VerifiesCertificate(t *testing.T) {
	var hits atomic.Int64
	s := startH3(t, "127.0.0.1", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	r := newH3Runner(t, h3HandshakeIdleTimeout)
	if resp := r.Run(t.Context(), Spec{Method: "GET", URL: s.url, Options: h3Options}); resp.Error != "" {
		t.Fatalf("sem verificar: %s", resp.Error)
	}
	resp := r.Run(t.Context(), Spec{Method: "GET", URL: s.url, Options: Options{HTTPVersion: HTTP3}})
	if !strings.HasPrefix(resp.Error, "tls: failed to verify certificate: x509:") || strings.Contains(resp.Error, "CRYPTO_ERROR") {
		t.Errorf("erro = %q", resp.Error)
	}
	if hits.Load() != 1 {
		t.Errorf("o servidor atendeu %d pedidos, quer só o que não verifica", hits.Load())
	}
	if n := r.transports.size(); n != 2 {
		t.Errorf("transportes guardados = %d, quer 2", n)
	}
}

// reactingCollector chama onEvent a cada evento, para o teste responder a ele com
// o fluxo ainda aberto.
type reactingCollector struct {
	sseCollector
	onEvent func(n int)
}

func (c *reactingCollector) Event(e execution.SSEEvent) error {
	err := c.sseCollector.Event(e)
	c.onEvent(len(c.events))
	return err
}

func TestRunHTTP3SSEStream(t *testing.T) {
	received := make(chan struct{}, 1)
	exited := make(chan struct{}, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/dois", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: 1\n\n")
		w.(http.Flusher).Flush()
		// O segundo só sai depois de o primeiro ter chegado: sem entrega ao
		// vivo, o fluxo pararia aqui.
		select {
		case <-received:
			io.WriteString(w, "data: 2\n\n")
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("/aberto", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: 1\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		exited <- struct{}{}
	})
	s := startH3(t, "127.0.0.1", mux)
	r := newH3Runner(t, h3HandshakeIdleTimeout)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	c := &reactingCollector{onEvent: func(n int) {
		if n == 1 {
			received <- struct{}{}
		}
	}}
	resp := r.Run(ctx, Spec{Method: "GET", URL: s.url + "/dois", Stream: c, Options: h3Options})
	if resp.Error != "" || !resp.Stream || resp.EventCount != 2 || len(c.events) != 2 || c.events[1].Data != "2" {
		t.Errorf("fluxo = %v, %d eventos (%+v), erro %q", resp.Stream, resp.EventCount, c.events, resp.Error)
	}
	if c.started == nil || c.started.Network == nil || c.started.Network.HTTPVersion != "HTTP/3" {
		t.Errorf("começo do fluxo = %+v", c.started)
	}

	// Quem desiste no meio não vê erro, e o servidor fica sabendo.
	ctx, abort := context.WithCancel(t.Context())
	defer abort()
	c = &reactingCollector{onEvent: func(int) { abort() }}
	resp = r.Run(ctx, Spec{Method: "GET", URL: s.url + "/aberto", Stream: c, Options: h3Options})
	if resp.Error != "" || resp.EventCount != 1 {
		t.Errorf("desistência: %d eventos, erro %q", resp.EventCount, resp.Error)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Error("o servidor não soube da desistência")
	}
}

func TestRunHTTP3Timeout(t *testing.T) {
	s := startH3(t, "127.0.0.1", http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	opts := h3Options
	opts.TimeoutSeconds = 1
	resp := newH3Runner(t, h3HandshakeIdleTimeout).Run(t.Context(), Spec{Method: "GET", URL: s.url, Options: opts})
	if resp.Error != "tempo limite excedido" {
		t.Errorf("erro = %q", resp.Error)
	}
}

// O Digest conversa por cima de qualquer transporte: o desafio e a resposta
// vão pela mesma conexão HTTP/3, com o corpo de novo.
func TestRunHTTP3Digest(t *testing.T) {
	d := &digestServer{username: "ana", password: "s3nha", realm: "api@resqui", nonces: map[string]bool{}}
	s := startH3(t, "127.0.0.1", d)
	resp := newH3Runner(t, h3HandshakeIdleTimeout).Run(t.Context(), Spec{
		Method: "POST", URL: s.url + "/dados?x=1",
		Body:    collection.Body{Mode: collection.BodyRaw, RawType: "text", Raw: "corpo que volta"},
		Auth:    collection.Auth{Type: collection.AuthDigest, Username: "ana", Password: "s3nha"},
		Options: h3Options,
	})
	if resp.Error != "" || resp.Status != http.StatusOK {
		t.Fatalf("status %d, erro %q", resp.Status, resp.Error)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.requests != 2 || len(d.bodies) != 1 || d.bodies[0] != "corpo que volta" || s.total.Load() != 1 {
		t.Errorf("idas = %d, corpos = %q, conexões = %d", d.requests, d.bodies, s.total.Load())
	}
}

// O NTLM autentica a conexão do HTTP/1.1. Com HTTP/3 a pessoa lê o que trocar,
// antes de qualquer pacote sair.
func TestRunHTTP3NTLMExplains(t *testing.T) {
	s := startH3(t, "127.0.0.1", helloHandler)
	resp := newH3Runner(t, h3HandshakeIdleTimeout).Run(t.Context(), Spec{
		Method: "GET", URL: s.url, Options: h3Options,
		Auth: collection.Auth{Type: collection.AuthNTLM, Username: "ana", Password: "s"},
	})
	if want := "autenticar com NTLM: só funciona sobre HTTP/1.1; troque a versão do HTTP da requisição"; resp.Error != want {
		t.Errorf("erro = %q\nquer  %q", resp.Error, want)
	}
	if n := s.total.Load(); n != 0 {
		t.Errorf("abriu %d conexões", n)
	}
}

func TestRunHTTP3InLocale(t *testing.T) {
	// Um servidor QUIC que não atende o que o Resqui pede.
	otherQUIC := func(protos []string, version quic.Version) string {
		socket := listenUDP(t, "127.0.0.1")
		ln, err := quic.Listen(socket, &tls.Config{Certificates: []tls.Certificate{h3TestCert()}, NextProtos: protos},
			&quic.Config{Versions: []quic.Version{version}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		return socket.LocalAddr().String()
	}
	silent := listenUDP(t, "127.0.0.1").LocalAddr().String()
	aborts := startH3(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "começo")
		w.(http.Flusher).Flush()
		// O RESET do QUIC descarta o que ainda não foi lido: a pausa deixa o
		// cabeçalho chegar, para a falha ser a da leitura do corpo.
		time.Sleep(100 * time.Millisecond)
		panic(http.ErrAbortHandler)
	}))

	cases := []struct{ name, url, en, es string }{
		{"sem https", "http://localhost:8080/x",
			"HTTP/3 only works over https, and the address is http://localhost:8080",
			"HTTP/3 solo funciona con https, y la dirección es http://localhost:8080"},
		{"sem resposta", "https://" + silent,
			"no HTTP/3 response from " + silent + ": the server does not speak HTTP/3 or the network blocks UDP",
			"sin respuesta en HTTP/3 de " + silent + ": el servidor no habla HTTP/3 o la red bloquea UDP"},
		{"sem h3 no ALPN", "https://" + otherQUIC([]string{"outro"}, quic.Version1),
			`the server did not negotiate HTTP/3 (it did not accept ALPN "h3")`,
			`el servidor no negoció HTTP/3 (no aceptó el ALPN "h3")`},
		{"sem QUIC v1", "https://" + otherQUIC([]string{"h3"}, quic.Version2),
			"the server does not speak QUIC version 1, the one Resqui uses for HTTP/3",
			"el servidor no habla la versión 1 de QUIC, la que Resqui usa en HTTP/3"},
		{"resposta interrompida", aborts.url,
			"failed to read the response body: the server interrupted the HTTP/3 response (H3_INTERNAL_ERROR)",
			"error al leer el cuerpo de la respuesta: el servidor interrumpió la respuesta en HTTP/3 (H3_INTERNAL_ERROR)"},
	}
	r := newH3Runner(t, 300*time.Millisecond)
	for _, c := range cases {
		for locale, want := range map[i18n.Locale]string{i18n.En: c.en, i18n.Es: c.es} {
			resp := r.Run(i18n.WithLocale(t.Context(), locale), Spec{Method: "GET", URL: c.url, Options: h3Options})
			if resp.Error != want {
				t.Errorf("%s, %s: erro = %q\nquer %q", c.name, locale, resp.Error, want)
			}
		}
	}

	// As quedas de uma conexão pronta, que por aqui levariam 30 s para
	// acontecer: vale o erro que o transporte devolve.
	drops := []struct {
		err    error
		en, es string
	}{
		{&quic.IdleTimeoutError{}, "the HTTP/3 connection stopped responding", "la conexión HTTP/3 dejó de responder"},
		{&http3.Error{Remote: true, ErrorCode: http3.ErrCodeNoError},
			"the server closed the HTTP/3 connection (H3_NO_ERROR)", "el servidor cerró la conexión HTTP/3 (H3_NO_ERROR)"},
		{&quic.TransportError{Remote: true, ErrorCode: quic.InternalError},
			"the HTTP/3 connection failed: INTERNAL_ERROR (remote)", "la conexión HTTP/3 falló: INTERNAL_ERROR (remote)"},
	}
	for _, d := range drops {
		err := explainH3Error(t.Context(), d.err)
		if en, es := i18n.Localize(err, i18n.En), i18n.Localize(err, i18n.Es); en != d.en || es != d.es {
			t.Errorf("%T: en = %q, es = %q\nquer %q e %q", d.err, en, es, d.en, d.es)
		}
	}
}
