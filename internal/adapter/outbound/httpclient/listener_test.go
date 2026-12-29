package httpclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/execution"
)

// fakeAPI faz o papel da API do Resqui: conta quem chegou até ela. Em todos
// os testes da trava o que importa é que esse contador fique em zero — a
// conexão não pode nem ser aberta.
func fakeAPI(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`<script>window.__RESQUI_TOKEN__="segredo-de-teste"</script>`))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// guardedRunner devolve um runner com a trava ligada na escuta da API falsa.
func guardedRunner(t *testing.T, api *httptest.Server) *Runner {
	t.Helper()
	r := New()
	if err := r.ProtectListener(api.Listener.Addr()); err != nil {
		t.Fatalf("ProtectListener: %v", err)
	}
	return r
}

func serverPort(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

// hasIPv6Loopback diz se a máquina tem ::1. Sem ele o sistema recusa o socket
// antes do discador perguntar à trava, e o erro é outro.
func hasIPv6Loopback() bool {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

// A decisão da trava, com o IP como ele chega ao discador: já resolvido, com
// as formas que o sistema pode entregar para o mesmo destino.
func TestGuardDecidesInDialer(t *testing.T) {
	localAddrs := func() ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("192.168.1.10"), netip.MustParseAddr("fe80::1")}, nil
	}
	noList := func() ([]netip.Addr, error) { return nil, errors.New("sem permissão") }
	cases := []struct {
		name       string
		listener   string
		target     string
		localAddrs func() ([]netip.Addr, error)
		block      bool
	}{
		{"loopback ipv4", "127.0.0.1:7378", "127.0.0.1:7378", localAddrs, true},
		{"outro ip do loopback", "127.0.0.1:7378", "127.0.0.2:7378", localAddrs, true},
		{"loopback ipv6", "127.0.0.1:7378", "[::1]:7378", localAddrs, true},
		{"não especificado ipv4", "127.0.0.1:7378", "0.0.0.0:7378", localAddrs, true},
		{"não especificado ipv6", "127.0.0.1:7378", "[::]:7378", localAddrs, true},
		{"ipv4 mapeado em ipv6", "127.0.0.1:7378", "[::ffff:127.0.0.1]:7378", localAddrs, true},
		{"ipv4 compatível com ipv6", "127.0.0.1:7378", "[::127.0.0.1]:7378", localAddrs, true},
		{"ipv4 compatível de fora", "127.0.0.1:7378", "[::203.0.113.5]:7378", localAddrs, false},
		{"loopback com escuta ipv6", "[::1]:7378", "127.0.0.1:7378", localAddrs, true},
		{"outra porta do loopback (mocks)", "127.0.0.1:7378", "127.0.0.1:7379", localAddrs, false},
		{"ip da rede com escuta no loopback", "127.0.0.1:7378", "192.168.1.10:7378", localAddrs, false},
		{"ip de fora na mesma porta", "127.0.0.1:7378", "203.0.113.5:7378", localAddrs, false},
		{"interface local com escuta 0.0.0.0", "0.0.0.0:7378", "192.168.1.10:7378", localAddrs, true},
		{"interface local mapeada com escuta ::", "[::]:7378", "[::ffff:192.168.1.10]:7378", localAddrs, true},
		{"link-local com zona com escuta ::", "[::]:7378", "[fe80::1%en0]:7378", localAddrs, true},
		{"vizinho com escuta 0.0.0.0", "0.0.0.0:7378", "192.168.1.11:7378", localAddrs, false},
		{"interface local em outra porta", "0.0.0.0:7378", "192.168.1.10:8080", localAddrs, false},
		{"sem lista de interfaces recusa a porta da API", "0.0.0.0:7378", "192.168.1.11:7378", noList, true},
		{"escuta num ip específico", "192.168.1.10:7378", "192.168.1.10:7378", localAddrs, true},
		{"outro ip com escuta específica", "192.168.1.10:7378", "192.168.1.11:7378", localAddrs, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := New()
			r.guard.localAddrs = c.localAddrs
			if err := r.ProtectListener(net.TCPAddrFromAddrPort(netip.MustParseAddrPort(c.listener))); err != nil {
				t.Fatal(err)
			}
			err := r.guard.control("tcp", c.target, nil)
			if c.block != (err != nil) {
				t.Fatalf("escuta %s, destino %s: erro %v, quer recusa=%v", c.listener, c.target, err, c.block)
			}
			if c.block && !errors.Is(err, ErrSelfConnection) {
				t.Errorf("a recusa não é ErrSelfConnection: %v", err)
			}
		})
	}
}

func TestGuardDisabledAndInvalidAddress(t *testing.T) {
	r := New()
	if err := r.guard.control("tcp", "127.0.0.1:7378", nil); err != nil {
		t.Errorf("sem escuta definida a trava deveria ficar desligada: %v", err)
	}
	if err := r.ProtectListener(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}); err == nil {
		t.Error("porta zero deveria ser recusada: protegeria uma porta que ninguém usa")
	}
	if err := r.ProtectListener(&net.UnixAddr{Name: "/tmp/x", Net: "unix"}); err == nil {
		t.Error("endereço que não é IP e porta deveria ser recusado")
	}
	if err := r.ProtectListener(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 7378}); err != nil {
		t.Fatal(err)
	}
	if err := r.ProtectListener(nil); err != nil {
		t.Fatal(err)
	}
	if err := r.guard.control("tcp", "127.0.0.1:7378", nil); err != nil {
		t.Errorf("ProtectListener(nil) deveria desligar a trava: %v", err)
	}
	// Destino que o discador nunca entregaria não passa sem conferência.
	_ = r.ProtectListener(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 7378})
	if err := r.guard.control("tcp", "sem-porta", nil); err == nil {
		t.Error("destino ilegível deveria ser recusado com a trava ligada")
	}
}

// Todas as formas de escrever o endereço da API, por todos os transportes: a
// API não recebe nada, e o erro diz por quê.
func TestRunBlocksOwnListener(t *testing.T) {
	api, hits := fakeAPI(t)
	r := guardedRunner(t, api)
	port := serverPort(t, api)

	type hostForm struct {
		host string
		// direct: a forma chega ao discador em qualquer sistema e o erro tem de
		// ser o da trava. As outras (127.1, decimal) dependem do resolvedor:
		// o do sistema as aceita e cai na trava; o do Go não as resolve. Nos
		// dois casos a API não pode ser alcançada.
		direct bool
	}
	forms := []hostForm{
		{"127.0.0.1", true}, {"localhost", true}, {"0.0.0.0", true},
		{"[::ffff:127.0.0.1]", true}, {"127.0.0.2", true},
		{"127.1", false}, {"2130706433", false}, {"0x7f000001", false},
	}
	if hasIPv6Loopback() {
		forms = append(forms, hostForm{"[::1]", true}, hostForm{"[::]", true})
	}
	versions := []struct {
		scheme  string
		version HTTPVersion
	}{
		{"http", HTTPAuto}, {"http", HTTP11}, {"http", HTTP2},
		{"https", HTTPAuto}, {"https", HTTP2},
	}
	for _, f := range forms {
		for _, v := range versions {
			rawURL := fmt.Sprintf("%s://%s:%s/", v.scheme, f.host, port)
			resp := r.Run(context.Background(), Spec{Method: "GET", URL: rawURL,
				Options: Options{HTTPVersion: v.version, TimeoutSeconds: 5, SkipTLSVerify: true}})
			if resp.Error == "" {
				t.Errorf("%s (%s): a requisição passou, status %d", rawURL, v.version, resp.Status)
				continue
			}
			if !f.direct && v.version == HTTPAuto && v.scheme == "http" {
				t.Logf("%s: %s", rawURL, resp.Error)
			}
			if f.direct && !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
				t.Errorf("%s (%s): erro %q, quer o da trava", rawURL, v.version, resp.Error)
			}
			if strings.Contains(resp.Error, "segredo-de-teste") {
				t.Fatalf("%s: o corpo da API apareceu no erro", rawURL)
			}
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("a API recebeu %d requisições", n)
	}
}

// Um servidor de fora que redireciona para a API: o salto é discado pela
// mesma trava.
func TestRunBlocksRedirectToOwnListener(t *testing.T) {
	api, hits := fakeAPI(t)
	r := guardedRunner(t, api)
	for _, target := range []string{api.URL + "/", "http://localhost:" + serverPort(t, api) + "/api/collections"} {
		outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			http.Redirect(w, req, target, http.StatusFound)
		}))
		defer outside.Close()
		resp := r.Run(context.Background(), Spec{Method: "GET", URL: outside.URL,
			Options: Options{FollowRedirects: true, TimeoutSeconds: 5}})
		if !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
			t.Errorf("redirecionamento para %s: status %d erro %q, quer o da trava", target, resp.Status, resp.Error)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("a API recebeu %d requisições", n)
	}
}

func TestSocketBlocksOwnListener(t *testing.T) {
	api, hits := fakeAPI(t)
	r := guardedRunner(t, api)
	for _, rawURL := range []string{
		"ws://127.0.0.1:" + serverPort(t, api) + "/api/ws",
		"wss://localhost:" + serverPort(t, api) + "/",
		api.URL, // http vira ws: o mesmo destino
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		session, resp, err := r.OpenSocket(ctx, Spec{URL: rawURL})
		cancel()
		if err == nil {
			session.Shutdown()
			t.Fatalf("%s: o socket abriu", rawURL)
		}
		if !errors.Is(err, ErrSelfConnection) || !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
			t.Errorf("%s: erro %v / %q, quer o da trava", rawURL, err, resp.Error)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("a API recebeu %d requisições", n)
	}
}

// Um fluxo SSE é uma execução como outra: a conexão nem abre.
func TestRunWithStreamBlocksOwnListener(t *testing.T) {
	api, hits := fakeAPI(t)
	resp := guardedRunner(t, api).Run(context.Background(), Spec{Method: "GET", URL: api.URL,
		Stream: &noopStream{}, Options: Options{TimeoutSeconds: 5}})
	if !strings.Contains(resp.Error, ErrSelfConnection.Error()) || hits.Load() != 0 {
		t.Fatalf("erro %q, visitas %d", resp.Error, hits.Load())
	}
}

// noopStream é um Stream que não espera nada: a trava corta antes.
type noopStream struct{}

func (noopStream) Started(*execution.Response) error { return nil }
func (noopStream) Event(execution.SSEEvent) error    { return nil }

func TestOutboundTransportHasGuard(t *testing.T) {
	api, hits := fakeAPI(t)
	r := guardedRunner(t, api)
	client := &http.Client{Transport: r.OutboundTransport(), Timeout: 5 * time.Second}
	resp, err := client.Get("http://localhost:" + serverPort(t, api) + "/")
	if err == nil {
		resp.Body.Close()
		t.Fatal("o transporte de saída alcançou a API")
	}
	if !errors.Is(err, ErrSelfConnection) {
		t.Errorf("erro %v, quer ErrSelfConnection", err)
	}
	if hits.Load() != 0 {
		t.Fatal("a API recebeu a requisição")
	}
}

// Com a trava ligada, o resto da máquina segue alcançável: outro serviço no
// mesmo host, em outra porta (é onde o servidor de mocks escuta), por todos os
// transportes — e o redirecionamento para ele também.
func TestGuardAllowsOtherLocalPorts(t *testing.T) {
	api, _ := fakeAPI(t)
	r := guardedRunner(t, api)
	neighbor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("vizinho"))
	}))
	defer neighbor.Close()
	port := serverPort(t, neighbor)
	for _, rawURL := range []string{neighbor.URL, "http://localhost:" + port} {
		for _, v := range []HTTPVersion{HTTPAuto, HTTP11} {
			resp := r.Run(context.Background(), Spec{Method: "GET", URL: rawURL, Options: Options{HTTPVersion: v, TimeoutSeconds: 5}})
			if resp.Error != "" || resp.Body != "vizinho" {
				t.Errorf("%s (%s): erro %q corpo %q", rawURL, v, resp.Error, resp.Body)
			}
		}
	}
	tlsSrv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("tls"))
	}))
	tlsSrv.EnableHTTP2 = true
	tlsSrv.StartTLS()
	defer tlsSrv.Close()
	if resp := r.Run(context.Background(), Spec{Method: "GET", URL: tlsSrv.URL,
		Options: Options{HTTPVersion: HTTP2, SkipTLSVerify: true, TimeoutSeconds: 5}}); resp.Error != "" || resp.Body != "tls" {
		t.Errorf("HTTP/2 sobre TLS para outra porta: erro %q corpo %q", resp.Error, resp.Body)
	}
	client := &http.Client{Transport: r.OutboundTransport(), Timeout: 5 * time.Second}
	resp, err := client.Get(neighbor.URL)
	if err != nil {
		t.Fatalf("transporte de saída para outra porta: %v", err)
	}
	resp.Body.Close()
}

// A escuta pode ser definida com execuções em andamento (o runner nasce antes
// do listener): com -race, ligar, desligar e discar ao mesmo tempo não corre.
func TestProtectListenerConcurrent(t *testing.T) {
	api, _ := fakeAPI(t)
	neighbor := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer neighbor.Close()
	r := New()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for range 20 {
				if i%2 == 0 {
					_ = r.ProtectListener(api.Listener.Addr())
					_ = r.ProtectListener(nil)
				} else {
					_ = r.Run(context.Background(), Spec{Method: "GET", URL: neighbor.URL})
				}
			}
		})
	}
	wg.Wait()
	_ = r.ProtectListener(api.Listener.Addr())
	if resp := r.Run(context.Background(), Spec{Method: "GET", URL: api.URL}); !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
		t.Fatalf("depois da corrida a trava deveria valer: %q", resp.Error)
	}
}
