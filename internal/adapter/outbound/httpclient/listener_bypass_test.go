package httpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Regressão contra contornos à trava de autoconexão.

// countingListener é a API falsa que conta conexões, e não só pedidos: o que a
// trava promete é que a conexão nem abre.
type countingListener struct {
	*httptest.Server
	conns    atomic.Int64
	requests atomic.Int64
}

// newCountingListener sobe a API falsa no protocolo pedido: "http1", "h2c" (HTTP/2 em
// texto claro) ou "tls" (HTTP/1.1 e HTTP/2 por ALPN).
func newCountingListener(t *testing.T, protocol string) *countingListener {
	t.Helper()
	ln := &countingListener{}
	var h http.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		ln.requests.Add(1)
		_, _ = io.WriteString(w, `<script>window.__RESQUI_TOKEN__="segredo-de-teste"</script>`)
	})
	if protocol == "h2c" {
		h = h2c.NewHandler(h, &http2.Server{})
	}
	ln.Server = httptest.NewUnstartedServer(h)
	ln.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			ln.conns.Add(1)
		}
	}
	if protocol == "tls" {
		ln.EnableHTTP2 = true
		ln.StartTLS()
	} else {
		ln.Start()
	}
	t.Cleanup(ln.Close)
	return ln
}

// port é a porta da escuta, como texto.
func (ln *countingListener) port(t *testing.T) string {
	t.Helper()
	_, p, err := net.SplitHostPort(ln.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Uma conexão ociosa aberta antes de a trava valer não pode voltar do pool sem
// passar pela trava. Vale para HTTP/1.1, HTTP/2 por ALPN, HTTP/2 forçado e
// OutboundTransport (OAuth 2.0).
func TestGuardAppliesToExistingIdleConn(t *testing.T) {
	cases := []struct {
		name     string
		protocol string
		version  HTTPVersion
	}{
		{"http/1.1", "http1", HTTPAuto},
		{"http/1.1 forçado", "http1", HTTP11},
		{"http/2 por alpn", "tls", HTTPAuto},
		{"http/2 forçado sobre tls", "tls", HTTP2},
		{"h2c", "h2c", HTTP2},
	}
	for _, c := range cases {
		// GET o transporte repete sozinho numa conexão nova quando a
		// reaproveitada falha antes de escrever; POST com corpo vai pelo
		// caminho do erro da própria escrita. Os dois saem com o motivo.
		for _, method := range []string{"GET", "POST"} {
			t.Run(c.name+" "+method, func(t *testing.T) {
				api := newCountingListener(t, c.protocol)
				r := New()
				spec := Spec{Method: "GET", URL: api.URL, Options: Options{HTTPVersion: c.version, SkipTLSVerify: true, TimeoutSeconds: 5}}
				if resp := r.Run(context.Background(), spec); resp.Status != http.StatusOK {
					t.Fatalf("antes da trava: status %d erro %q", resp.Status, resp.Error)
				}
				if err := r.ProtectListener(api.Listener.Addr()); err != nil {
					t.Fatal(err)
				}
				spec.Method = method
				if method == "POST" {
					spec.Body = collection.Body{Mode: collection.BodyRaw, Raw: `{"name":"intrusa"}`}
				}
				resp := r.Run(context.Background(), spec)
				if resp.Error == "" {
					t.Fatalf("a conexão ociosa serviu de atalho: status %d", resp.Status)
				}
				if !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
					t.Errorf("erro %q, quer o da trava", resp.Error)
				}
				if n := api.requests.Load(); n != 1 {
					t.Fatalf("a API recebeu %d pedidos, quer só o de antes da trava", n)
				}
			})
		}
	}
	// O aperto de mão do WebSocket hoje não reaproveita a conexão ociosa (o
	// transporte abre outra para o upgrade, e ela passa pelo Control); fica
	// aqui para que um transporte que passe a reaproveitá-la não abra o atalho.
	t.Run("aperto de mão do websocket", func(t *testing.T) {
		api := newCountingListener(t, "http1")
		r := New()
		if resp := r.Run(context.Background(), Spec{Method: "GET", URL: api.URL, Options: Options{HTTPVersion: HTTP11}}); resp.Status != http.StatusOK {
			t.Fatalf("antes da trava: status %d erro %q", resp.Status, resp.Error)
		}
		if err := r.ProtectListener(api.Listener.Addr()); err != nil {
			t.Fatal(err)
		}
		session, resp, err := r.OpenSocket(context.Background(), Spec{URL: "ws" + strings.TrimPrefix(api.URL, "http")})
		if err == nil {
			session.Shutdown()
			t.Fatal("o socket abriu pela conexão ociosa")
		}
		if !errors.Is(err, ErrSelfConnection) || !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
			t.Errorf("erro %v / %q, quer o da trava", err, resp.Error)
		}
		if n := api.requests.Load(); n != 1 {
			t.Fatalf("a API recebeu %d pedidos", n)
		}
	})
	t.Run("transporte de saída", func(t *testing.T) {
		api := newCountingListener(t, "http1")
		r := New()
		client := &http.Client{Transport: r.OutboundTransport(), Timeout: 5 * time.Second}
		resp, err := client.Get(api.URL)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if err := r.ProtectListener(api.Listener.Addr()); err != nil {
			t.Fatal(err)
		}
		resp, err = client.Get(api.URL)
		if err == nil {
			resp.Body.Close()
			t.Fatal("o transporte de saída reaproveitou a conexão com a API")
		}
		if !errors.Is(err, ErrSelfConnection) {
			t.Errorf("erro %v, quer ErrSelfConnection", err)
		}
		if n := api.requests.Load(); n != 1 {
			t.Fatalf("a API recebeu %d pedidos", n)
		}
	})
}

// Uma conexão vigiada para outro destino segue escrevendo com a trava ligada,
// e a decisão é guardada por escuta: trocar a escuta faz conferir de novo.
func TestGuardedConnOnlyBlocksProtectedListener(t *testing.T) {
	neighbor := newCountingListener(t, "http1")
	api := newCountingListener(t, "http1")
	r := guardedRunner(t, api.Server)
	spec := Spec{Method: "GET", URL: neighbor.URL, Options: Options{TimeoutSeconds: 5}}
	for range 3 {
		if resp := r.Run(context.Background(), spec); resp.Status != http.StatusOK {
			t.Fatalf("vizinho: status %d erro %q", resp.Status, resp.Error)
		}
	}
	if n := neighbor.conns.Load(); n != 1 {
		t.Errorf("o vizinho viu %d conexões, quer 1 (reaproveitada)", n)
	}
	// Agora a escuta protegida passa a ser a do vizinho: a conexão ociosa
	// para ele deixa de valer.
	if err := r.ProtectListener(neighbor.Listener.Addr()); err != nil {
		t.Fatal(err)
	}
	if resp := r.Run(context.Background(), spec); !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
		t.Fatalf("depois de trocar a escuta: status %d erro %q", resp.Status, resp.Error)
	}
	if n := neighbor.requests.Load(); n != 3 {
		t.Fatalf("o vizinho recebeu %d pedidos, quer 3", n)
	}
}

// Testa variações de escrita do destino pelo discador: nenhuma pode abrir
// conexão com a API. As que o Go resolve diretamente caem na trava em qualquer
// sistema; as que dependem do resolvedor do SO só exigem que a API não veja
// conexão.
func TestRunTargetHostForms(t *testing.T) {
	api := newCountingListener(t, "http1")
	r := guardedRunner(t, api.Server)
	port := api.port(t)
	direct := []string{
		"LOCALHOST", "localhost.", "LocalHost", "[0:0:0:0:0:ffff:7f00:1]", "[::ffff:7f00:1]",
		"a@127.0.0.1", "usuario:senha@localhost",
	}
	if hasIPv6Loopback() {
		// O IPv4 compatível (::127.0.0.1) a pilha não entrega ao loopback;
		// a trava o recusa mesmo assim (normalizeIP), antes do connect.
		direct = append(direct, "[0::1]", "[0:0:0:0:0:0:0:1]", "[::127.0.0.1]")
	}
	for _, host := range direct {
		u := fmt.Sprintf("http://%s:%s/api/collections?token=SEGREDO-DA-URL", host, port)
		resp := r.Run(context.Background(), Spec{Method: "GET", URL: u, Options: Options{TimeoutSeconds: 5}})
		if !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
			t.Errorf("%s: status %d erro %q, quer o da trava", host, resp.Status, resp.Error)
		}
		// A mensagem diz o IP e a porta, e nada da URL: nem a query, nem o
		// usuário e a senha.
		for _, secret := range []string{"SEGREDO-DA-URL", "senha", "/api/collections"} {
			if strings.Contains(resp.Error, secret) {
				t.Errorf("%s: a mensagem da recusa traz %q: %q", host, secret, resp.Error)
			}
		}
	}
	for _, host := range []string{"127.000.000.001", "0", "0x7f.1", "0177.0.0.1", "127.0.0.1."} {
		resp := r.Run(context.Background(), Spec{Method: "GET", URL: "http://" + host + ":" + port + "/", Options: Options{TimeoutSeconds: 2}})
		if resp.Error == "" {
			t.Errorf("%s: a requisição passou, status %d", host, resp.Status)
		}
	}
	// Porta com zeros à esquerda: o discador a lê como decimal.
	for _, p := range []string{"0" + port, "000" + port} {
		resp := r.Run(context.Background(), Spec{Method: "GET", URL: "http://127.0.0.1:" + p + "/", Options: Options{TimeoutSeconds: 5}})
		if !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
			t.Errorf("porta %s: status %d erro %q, quer o da trava", p, resp.Status, resp.Error)
		}
	}
	// Os IPs das interfaces da máquina: com a API no 127.0.0.1 eles não
	// alcançam a escuta, com ou sem trava.
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.IsLinkLocalUnicast() {
				continue
			}
			ip, _ := netip.AddrFromSlice(ipn.IP)
			u := "http://" + net.JoinHostPort(ip.Unmap().String(), port) + "/"
			_ = r.Run(context.Background(), Spec{Method: "GET", URL: u, Options: Options{TimeoutSeconds: 2}})
		}
	}
	if n := api.conns.Load(); n != 0 {
		t.Fatalf("a API viu %d conexões", n)
	}
}

// O header Host não decide nada: o que vale é para onde a conexão vai. Um
// pedido a outro servidor com o Host da API passa; um pedido à API com o Host
// de fora é recusado.
func TestGuardIgnoresHostHeader(t *testing.T) {
	api := newCountingListener(t, "http1")
	r := guardedRunner(t, api.Server)
	neighbor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = io.WriteString(w, "host="+req.Host)
	}))
	defer neighbor.Close()
	apiHost := "127.0.0.1:" + api.port(t)
	resp := r.Run(context.Background(), Spec{Method: "GET", URL: neighbor.URL,
		Headers: []shared.KeyValue{kv("Host", apiHost, true)}, Options: Options{TimeoutSeconds: 5}})
	if resp.Error != "" || resp.Body != "host="+apiHost {
		t.Errorf("vizinho com o Host da API: erro %q corpo %q", resp.Error, resp.Body)
	}
	resp = r.Run(context.Background(), Spec{Method: "GET", URL: api.URL,
		Headers: []shared.KeyValue{kv("Host", "api.exemplo.com", true)}, Options: Options{TimeoutSeconds: 5}})
	if !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
		t.Errorf("API com Host de fora: status %d erro %q", resp.Status, resp.Error)
	}
	if n := api.conns.Load(); n != 0 {
		t.Fatalf("a API viu %d conexões", n)
	}
}

// Redirecionamento de um servidor de fora para a API, com cada código, com e
// sem troca de método, e numa cadeia de dois saltos.
func TestRunRedirectsToOwnListener(t *testing.T) {
	api := newCountingListener(t, "http1")
	r := guardedRunner(t, api.Server)
	target := "http://localhost:" + api.port(t) + "/api/collections"
	for _, code := range []int{301, 302, 303, 307, 308} {
		for _, method := range []string{"GET", "POST"} {
			for _, hops := range []int{1, 2} {
				final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					http.Redirect(w, req, target, code)
				}))
				start := final
				if hops == 2 {
					start = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
						http.Redirect(w, req, final.URL+"/meio", code)
					}))
				}
				resp := r.Run(context.Background(), Spec{Method: method, URL: start.URL,
					Body:    collection.Body{Mode: collection.BodyRaw, Raw: "corpo"},
					Options: Options{FollowRedirects: true, TimeoutSeconds: 5}})
				if !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
					t.Errorf("%d %s em %d salto(s): status %d erro %q", code, method, hops, resp.Status, resp.Error)
				}
				start.Close()
				final.Close()
			}
		}
	}
	if n := api.conns.Load(); n != 0 {
		t.Fatalf("a API viu %d conexões", n)
	}
}

// testProxy faz o papel de um proxy local de depuração que resolve tudo
// para a própria máquina: encaminha para a API qualquer pedido na porta dela,
// seja qual for o host da URL. É o pior caso — e o de um proxy local de
// verdade com 127.1, 0.0.0.0 ou um nome que o DNS aponte para o loopback. Só
// o 203.0.113.0/24 (TEST-NET-3, o "IP de fora" dos testes) não é encaminhado.
func testProxy(t *testing.T, api *countingListener) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var received atomic.Int64
	direct := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 5 * time.Second}
	port := api.port(t)
	p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		received.Add(1)
		if req.URL.Port() != port || strings.HasPrefix(req.URL.Hostname(), "203.0.113.") {
			_, _ = io.WriteString(w, "proxy:"+req.URL.Host)
			return
		}
		resp, err := direct.Get(api.URL + req.URL.RequestURI())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(p.Close)
	return p, &received
}

// Com proxy, quem disca é o proxy; na porta da API o destino precisa ser
// conferido na URL (TestGuardWithEnvProxy cobre as variáveis de ambiente).
func TestGuardWithProxy(t *testing.T) {
	api := newCountingListener(t, "http1")
	proxy, received := testProxy(t, api)
	pu, _ := url.Parse(proxy.URL)
	r := guardedRunner(t, api.Server)
	r.guard.envProxy = http.ProxyURL(pu)
	port := api.port(t)
	n, _ := strconv.Atoi(port)
	for _, host := range []string{
		"127.1", "0.0.0.0", "0", "localhost.", "LOCALHOST", "api-do-resqui.test", "2130706433", "0x7f000001",
		"0x7F.0.0.1", "0177.0.0.1", "0127.0.0.1", "127.000.000.001", "127.0.0.1.", "[::127.0.0.1]",
		"[0:0:0:0:0:ffff:7f00:1]", "1.2.3.4.5", "xn--rsqui-bva.test",
	} {
		u := "http://" + host + ":" + port + "/"
		resp := r.Run(context.Background(), Spec{Method: "GET", URL: u, Options: Options{TimeoutSeconds: 5}})
		if !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
			t.Errorf("%s pelo proxy: status %d erro %q, quer o da trava", host, resp.Status, resp.Error)
		}
	}
	// HTTPS por proxy é um CONNECT para o mesmo destino: a conferência é a
	// mesma, antes de o túnel abrir.
	for _, u := range []string{"https://api-do-resqui.test:" + port + "/", "https://127.1:" + port + "/"} {
		resp := r.Run(context.Background(), Spec{Method: "GET", URL: u, Options: Options{TimeoutSeconds: 5, SkipTLSVerify: true}})
		if !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
			t.Errorf("%s pelo proxy: status %d erro %q, quer o da trava", u, resp.Status, resp.Error)
		}
	}
	// Uma porta além do teto: um proxy que a lesse módulo 65536 chegaria à da
	// API.
	resp := r.Run(context.Background(), Spec{Method: "GET", URL: "http://127.1:" + strconv.Itoa(n+65536) + "/", Options: Options{TimeoutSeconds: 5}})
	if resp.Error == "" {
		t.Errorf("porta além do teto pelo proxy: status %d", resp.Status)
	}
	// O que segue passando pelo proxy: um nome em outra porta e um IP de
	// fora na porta da API.
	for _, u := range []string{"http://api.exemplo.test:8081/x", "http://203.0.113.7:" + port + "/"} {
		resp := r.Run(context.Background(), Spec{Method: "GET", URL: u, Options: Options{TimeoutSeconds: 5}})
		if resp.Error != "" || !strings.HasPrefix(resp.Body, "proxy:") {
			t.Errorf("%s pelo proxy: erro %q corpo %q", u, resp.Error, resp.Body)
		}
	}
	if received.Load() != 2 {
		t.Errorf("o proxy recebeu %d pedidos, quer só os 2 permitidos", received.Load())
	}
	if n := api.conns.Load(); n != 0 {
		t.Fatalf("a API viu %d conexões pelo proxy", n)
	}
	// O proxy na própria porta da API é recusado pelo discador.
	r2 := guardedRunner(t, api.Server)
	au, _ := url.Parse(api.URL)
	r2.guard.envProxy = http.ProxyURL(au)
	if resp := r2.Run(context.Background(), Spec{Method: "GET", URL: "http://api.exemplo.test/", Options: Options{TimeoutSeconds: 5}}); !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
		t.Errorf("proxy na porta da API: status %d erro %q", resp.Status, resp.Error)
	}
	if n := api.conns.Load(); n != 0 {
		t.Fatalf("a API viu %d conexões", n)
	}
}

// A mensagem da recusa por proxy explica o que fazer, e a de um nome não traz
// o caminho nem a query da URL.
func TestProxyRejectionMessage(t *testing.T) {
	api := newCountingListener(t, "http1")
	proxy, _ := testProxy(t, api)
	pu, _ := url.Parse(proxy.URL)
	r := guardedRunner(t, api.Server)
	r.guard.envProxy = http.ProxyURL(pu)
	resp := r.Run(context.Background(), Spec{Method: "GET",
		URL: "http://usuario:senha@api.exemplo.test:" + api.port(t) + "/api/collections?token=SEGREDO", Options: Options{TimeoutSeconds: 5}})
	if !strings.Contains(resp.Error, "NO_PROXY") || !strings.Contains(resp.Error, "api.exemplo.test:"+api.port(t)) {
		t.Errorf("mensagem %q, quer o destino e a saída por NO_PROXY", resp.Error)
	}
	for _, secret := range []string{"senha", "SEGREDO", "/api/collections"} {
		if strings.Contains(resp.Error, secret) {
			t.Errorf("a mensagem traz %q: %q", secret, resp.Error)
		}
	}
}

// O proxy do ambiente de verdade, num processo filho: o net/http lê as
// variáveis uma vez por processo, e mudá-las aqui não valeria — nem deve vazar
// para os outros testes. O filho roda só este teste, com o proxy e a API dele
// mesmo, uma vez por variável:
//
//   - HTTP_PROXY: as formas que o net/http manda pelo proxy (127.1, 0.0.0.0,
//     "localhost.", LOCALHOST, um nome, a decimal) são recusadas na porta da
//     API, e o proxy continua valendo para as outras portas;
//   - ALL_PROXY sozinho: o net/http não o lê (só HTTP_PROXY, HTTPS_PROXY e
//     NO_PROXY), então nada vai ao proxy, e o discador recusa o que chega a ele.
func TestGuardWithEnvProxy(t *testing.T) {
	mode := os.Getenv("RESQUI_TESTE_PROXY_FILHO")
	if mode == "" {
		for _, m := range []string{"HTTP_PROXY", "ALL_PROXY"} {
			cmd := exec.Command(os.Args[0], "-test.run=^TestGuardWithEnvProxy$", "-test.count=1")
			cmd.Env = append(os.Environ(), "RESQUI_TESTE_PROXY_FILHO="+m)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("processo filho com %s: %v\n%s", m, err, out)
			}
		}
		return
	}
	api := newCountingListener(t, "http1")
	proxy, received := testProxy(t, api)
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	t.Setenv(mode, proxy.URL)
	t.Setenv(strings.ToLower(mode), proxy.URL)
	r := guardedRunner(t, api.Server)
	port := api.port(t)
	for _, host := range []string{"127.1", "0.0.0.0", "localhost.", "LOCALHOST", "api-do-resqui.test", "2130706433"} {
		resp := r.Run(context.Background(), Spec{Method: "GET", URL: "http://" + host + ":" + port + "/", Options: Options{TimeoutSeconds: 5}})
		if resp.Error == "" {
			t.Errorf("%s com %s: a requisição passou, status %d", host, mode, resp.Status)
		}
		if mode == "HTTP_PROXY" && !strings.Contains(resp.Error, ErrSelfConnection.Error()) {
			t.Errorf("%s pelo HTTP_PROXY: status %d erro %q", host, resp.Status, resp.Error)
		}
	}
	resp := r.Run(context.Background(), Spec{Method: "GET", URL: "http://api.exemplo.test:8081/", Options: Options{TimeoutSeconds: 5}})
	want := int64(0)
	if mode == "HTTP_PROXY" {
		want = 1
		if resp.Body != "proxy:api.exemplo.test:8081" {
			t.Errorf("o HTTP_PROXY deveria valer para outra porta: erro %q corpo %q", resp.Error, resp.Body)
		}
	}
	if received.Load() != want || api.conns.Load() != 0 {
		t.Fatalf("com %s: proxy recebeu %d (quer %d), API viu %d conexões", mode, received.Load(), want, api.conns.Load())
	}
}

// As leituras de IPv4 que um resolvedor pode fazer de um host escrito.
func TestLiteralIPs(t *testing.T) {
	cases := []struct {
		host string
		want []string
	}{
		{"127.0.0.1", []string{"127.0.0.1"}},
		{"127.1", []string{"127.0.0.1"}},
		{"127.0.1", []string{"127.0.0.1"}},
		{"2130706433", []string{"127.0.0.1"}},
		{"0x7f000001", []string{"127.0.0.1"}},
		{"0X7F.0x0.0.1", []string{"127.0.0.1"}},
		{"0x", []string{"0.0.0.0"}},
		{"0177.0.0.1", []string{"127.0.0.1", "177.0.0.1"}},
		{"0127.0.0.1", []string{"87.0.0.1", "127.0.0.1"}},
		{"127.0.0.1.", []string{"127.0.0.1"}},
		{"::1", []string{"::1"}},
		{"fe80::1%lo0", []string{"fe80::1%lo0"}},
		{"256.0.0.1", nil},
		{"1.2.3.4.5", nil},
		{"127..1", nil},
		{"localhost", nil},
		{"08.0.0.1", []string{"8.0.0.1"}},
		{"4294967296", nil},
		{"", nil},
	}
	for _, c := range cases {
		var got []string
		for _, ip := range literalIPs(c.host) {
			got = append(got, ip.String())
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("literalIPs(%q) = %v, quer %v", c.host, got, c.want)
		}
	}
}

// IPv4 compatível (::127.0.0.1) conta como o IPv4 que carrega; ::1 e :: não
// mudam.
func TestNormalizeIP(t *testing.T) {
	for in, want := range map[string]string{
		"::127.0.0.1": "127.0.0.1", "::ffff:127.0.0.1": "127.0.0.1", "::1": "::1", "::": "::",
		"fe80::1%en0": "fe80::1", "2001:db8::1": "2001:db8::1", "10.0.0.1": "10.0.0.1",
	} {
		if got := normalizeIP(netip.MustParseAddr(in)).String(); got != want {
			t.Errorf("normalizeIP(%s) = %s, quer %s", in, got, want)
		}
	}
}

// Recusar não deixa goroutine nem conexão para trás: a discagem recusada não
// cria conexão, e a conexão vigiada que recusa a escrita é fechada.
func TestGuardDoesNotLeakGoroutines(t *testing.T) {
	api := newCountingListener(t, "http1")
	r := guardedRunner(t, api.Server)
	run := func() {
		for range 30 {
			_ = r.Run(context.Background(), Spec{Method: "GET", URL: api.URL, Options: Options{TimeoutSeconds: 5}})
		}
	}
	run() // aquece o transporte e o que o runtime cria uma vez só
	before := runtime.NumGoroutine()
	run()
	// Também pelo caminho da conexão vigiada: ociosa de antes da trava.
	_ = r.ProtectListener(nil)
	_ = r.Run(context.Background(), Spec{Method: "GET", URL: api.URL, Options: Options{TimeoutSeconds: 5}})
	_ = r.ProtectListener(api.Listener.Addr())
	run()
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > before+2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before+2 {
		t.Fatalf("goroutines: %d antes, %d depois", before, after)
	}
	if n := api.requests.Load(); n != 1 {
		t.Fatalf("a API recebeu %d pedidos, quer só o de quando a trava estava desligada", n)
	}
}
