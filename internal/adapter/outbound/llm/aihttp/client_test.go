package aihttp

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeAPIKey é a credencial dos testes: inventada aqui, nunca lida do
// ambiente de quem roda go test.
const fakeAPIKey = "sk-teste-inventada-0123456789abcdef"

// testAddress é da faixa TEST-NET-1 (RFC 5737): não é roteado, e o teste
// prova que a recusa acontece antes de qualquer pacote.
const testAddress = "192.0.2.1:9"

// waitForGoroutines espera o número de goroutines voltar ao de antes. O
// transporte e o servidor de teste soltam as deles logo depois de fechados,
// mas não no mesmo instante.
func waitForGoroutines(t *testing.T, before int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		now := runtime.NumGoroutine()
		if now <= before {
			return
		}
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<16)
			n := runtime.Stack(buf, true)
			t.Fatalf("goroutines: %d antes, %d depois\n%s", before, now, buf[:n])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// getTransport devolve o *http.Transport de um cliente montado aqui.
func getTransport(t *testing.T, c *http.Client) *http.Transport {
	t.Helper()
	tr, ok := c.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transporte é %T, queria *http.Transport", c.Transport)
	}
	return tr
}

func TestLocalDialerRejectsNonLoopback(t *testing.T) {
	cases := []struct {
		addr   string
		accept bool
	}{
		{"127.0.0.1:11434", true},
		{"[::1]:1234", true},
		{"[::ffff:127.0.0.1]:80", true},
		{"127.0.1.1:80", true},
		{testAddress, false},
		{"[::ffff:192.0.2.1]:9", false},
		{"0.0.0.0:80", false},
		{"[::]:80", false},
		{"10.0.0.1:11434", false},
		{"localhost:80", false},
		{"", false},
	}
	for _, c := range cases {
		err := LoopbackOnly("tcp", c.addr, nil)
		if (err == nil) != c.accept {
			t.Errorf("LoopbackOnly(%q) = %v, aceita %v", c.addr, err, c.accept)
		}
		if err != nil && !errors.Is(err, ErrNotLoopback) {
			t.Errorf("LoopbackOnly(%q) = %v, não é ErrNotLoopback", c.addr, err)
		}
	}

	// O cliente inteiro: a recusa vem do discador, depois da resolução, e
	// sem esperar o prazo de conexão (o pacote nem sai).
	c := NewLocalClient(Options{})
	start := time.Now()
	resp, err := c.Get("http://" + testAddress + "/api/tags")
	if err == nil {
		resp.Body.Close()
		t.Fatal("o cliente local alcançou um endereço fora do loopback")
	}
	if !errors.Is(err, ErrNotLoopback) {
		t.Fatalf("erro = %v, queria ErrNotLoopback", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("a recusa levou %v: parece ter tentado conectar", d)
	}
}

func TestLocalClientReachesLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	c := NewLocalClient(Options{})
	defer c.CloseIdleConnections()

	port := srv.Listener.Addr().(*net.TCPAddr).Port
	for _, base := range []string{srv.URL, "http://localhost:" + itoa(port)} {
		resp, err := c.Get(base + "/api/version")
		if err != nil {
			t.Fatalf("GET %s: %v", base, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "ok" {
			t.Errorf("GET %s = %q", base, body)
		}
	}

	// ::1, quando a máquina tem IPv6 no loopback.
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Logf("sem IPv6 no loopback, ::1 não conferido: %v", err)
		return
	}
	srv6 := httptest.NewUnstartedServer(srv.Config.Handler)
	srv6.Listener.Close()
	srv6.Listener = ln
	srv6.Start()
	defer srv6.Close()
	resp, err := c.Get(srv6.URL + "/api/version")
	if err != nil {
		t.Fatalf("GET %s: %v", srv6.URL, err)
	}
	resp.Body.Close()
}

// itoa evita importar strconv só para isto.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func TestLocalClientNeverUsesProxy(t *testing.T) {
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied.Add(1)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer proxy.Close()
	for _, v := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		t.Setenv(v, proxy.URL)
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer target.Close()

	c := NewLocalClient(Options{})
	defer c.CloseIdleConnections()
	if getTransport(t, c).Proxy != nil {
		t.Fatal("o transporte local tem proxy")
	}
	resp, err := c.Get(target.URL + "/api/tags")
	if err != nil {
		t.Fatalf("GET no loopback: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d: o pedido foi parar no proxy", resp.StatusCode)
	}
	// Fora do loopback, com proxy, o pedido iria ao proxy (que é loopback e
	// passaria pelo discador); sem proxy, é recusado no discador.
	resp, err = c.Get("http://" + testAddress + "/api/tags")
	if err == nil {
		resp.Body.Close()
		t.Fatal("o pedido para fora do loopback passou")
	}
	if !errors.Is(err, ErrNotLoopback) {
		t.Errorf("erro = %v, queria ErrNotLoopback", err)
	}
	if n := proxied.Load(); n != 0 {
		t.Errorf("o proxy recebeu %d pedidos", n)
	}
}

func TestRemoteClientUsesEnvProxyAndVerifiedTLS(t *testing.T) {
	c := NewRemoteClient(Options{})
	tr := getTransport(t, c)
	if tr.Proxy == nil || reflect.ValueOf(tr.Proxy).Pointer() != reflect.ValueOf(http.ProxyFromEnvironment).Pointer() {
		t.Error("o transporte remoto não usa o proxy do ambiente")
	}
	if tr.TLSClientConfig != nil && tr.TLSClientConfig.InsecureSkipVerify {
		t.Error("o transporte remoto pula a verificação do TLS")
	}
	if c.Jar != nil || c.Timeout != 0 {
		t.Errorf("Jar = %v, Timeout = %v: queria sem jar e sem Client.Timeout", c.Jar, c.Timeout)
	}
}

func TestHeaderTimeoutsByType(t *testing.T) {
	cases := []struct {
		name    string
		c       *http.Client
		timeout time.Duration
	}{
		{"remoto padrão", NewRemoteClient(Options{}), DefaultRemoteHeaderTimeout},
		{"local padrão", NewLocalClient(Options{}), DefaultLocalHeaderTimeout},
		{"remoto sem prazo", NewRemoteClient(Options{HeaderTimeout: -1}), 0},
		{"local com prazo", NewLocalClient(Options{HeaderTimeout: time.Second}), time.Second},
	}
	for _, c := range cases {
		tr := getTransport(t, c.c)
		if tr.ResponseHeaderTimeout != c.timeout {
			t.Errorf("%s: ResponseHeaderTimeout = %v, queria %v", c.name, tr.ResponseHeaderTimeout, c.timeout)
		}
		if tr.MaxResponseHeaderBytes != MaxHeaderBytes {
			t.Errorf("%s: MaxResponseHeaderBytes = %d", c.name, tr.MaxResponseHeaderBytes)
		}
		if c.c.CheckRedirect == nil || c.c.Jar != nil || c.c.Timeout != 0 {
			t.Errorf("%s: sem a trava de redirecionamento, com jar ou com Client.Timeout", c.name)
		}
	}

	// O prazo vale de verdade: um servidor que segura o cabeçalho.
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	c := NewLocalClient(Options{HeaderTimeout: 100 * time.Millisecond})
	defer c.CloseIdleConnections()
	resp, err := c.Get(srv.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("o cabeçalho atrasado passou do prazo sem erro")
	}
}

func TestRedirectRejectedWithoutAuthorization(t *testing.T) {
	for _, kind := range []struct {
		name string
		c    *http.Client
	}{
		{"remoto", NewRemoteClient(Options{})},
		{"local", NewLocalClient(Options{})},
	} {
		t.Run(kind.name, func(t *testing.T) {
			var hits atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.Header.Get("Authorization") != "" {
					t.Error("o Authorization chegou ao destino do redirecionamento")
				}
			}))
			defer target.Close()
			// Mesmo host (127.0.0.1), outra porta: o caso em que até a regra
			// do Go mandaria a credencial junto.
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, target.URL+"/v1/responses", http.StatusTemporaryRedirect)
			}))
			defer origin.Close()
			defer kind.c.CloseIdleConnections()

			req, _ := http.NewRequest(http.MethodPost, origin.URL+"/v1/responses", strings.NewReader(`{"input":"contexto inventado"}`))
			req.Header.Set("Authorization", "Bearer "+fakeAPIKey)
			resp, err := kind.c.Do(req)
			if resp != nil {
				resp.Body.Close()
			}
			if !errors.Is(err, ErrRedirect) {
				t.Fatalf("erro = %v, queria ErrRedirect", err)
			}
			if strings.Contains(err.Error(), fakeAPIKey) {
				t.Error("a mensagem do erro traz a chave")
			}
			if n := hits.Load(); n != 0 {
				t.Errorf("o destino do redirecionamento recebeu %d pedidos", n)
			}
		})
	}
}

func TestHeaderTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Grande", strings.Repeat("a", 100<<10))
	}))
	defer srv.Close()
	normal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Medio", strings.Repeat("a", 16<<10))
	}))
	defer normal.Close()
	for _, c := range []*http.Client{NewRemoteClient(Options{}), NewLocalClient(Options{})} {
		resp, err := c.Get(srv.URL)
		if err == nil {
			resp.Body.Close()
			t.Error("cabeçalho de 100 KiB aceito")
		}
		resp, err = c.Get(normal.URL)
		if err != nil {
			t.Errorf("cabeçalho de 16 KiB recusado: %v", err)
		} else {
			resp.Body.Close()
		}
		c.CloseIdleConnections()
	}
}

func TestNoCookies(t *testing.T) {
	var withCookie atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.Cookies()) > 0 {
			withCookie.Add(1)
		}
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "inventada"})
	}))
	defer srv.Close()
	c := NewLocalClient(Options{})
	defer c.CloseIdleConnections()
	for range 2 {
		resp, err := c.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if withCookie.Load() != 0 {
		t.Error("o cliente devolveu o cookie que o servidor mandou")
	}
}

func TestInjectedTransportIsHardened(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	injected := srv.Client().Transport.(*http.Transport)
	injected.Proxy = http.ProxyFromEnvironment

	c := NewLocalClient(Options{Transport: injected})
	defer c.CloseIdleConnections()
	tr := getTransport(t, c)
	if tr == injected {
		t.Fatal("o transporte injetado foi usado sem clonar")
	}
	if tr.Proxy != nil || injected.Proxy == nil {
		t.Error("o clone não ficou sem proxy, ou o injetado foi mudado")
	}
	// TLS de loopback com a CA do servidor de teste: verificado, e passa.
	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatalf("GET %s: %v", srv.URL, err)
	}
	resp.Body.Close()
	// O discador de loopback vale também no clone.
	resp, err = c.Get("https://" + testAddress + "/")
	if err == nil {
		resp.Body.Close()
	}
	if !errors.Is(err, ErrNotLoopback) {
		t.Errorf("erro = %v, queria ErrNotLoopback", err)
	}

	// O remoto injetado continua sem pular a verificação, mesmo que o
	// transporte de fora peça.
	insecure := injected.Clone()
	insecure.TLSClientConfig.InsecureSkipVerify = true
	r := NewRemoteClient(Options{Transport: insecure})
	if getTransport(t, r).TLSClientConfig.InsecureSkipVerify {
		t.Error("o remoto aceitou InsecureSkipVerify do transporte injetado")
	}
}

// fakeRoundTripper é um dublê que não abre conexão: conta os pedidos.
type fakeRoundTripper struct{ requests atomic.Int32 }

func (f *fakeRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	f.requests.Add(1)
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}, Request: r}, nil
}

func TestInjectedLocalRoundTripperChecksHost(t *testing.T) {
	fake := &fakeRoundTripper{}
	c := NewLocalClient(Options{Transport: fake})
	for _, u := range []string{"http://127.0.0.1:11434/api/tags", "http://[::1]:1234/api/v1/models", "http://localhost:1/x"} {
		resp, err := c.Get(u)
		if err != nil {
			t.Fatalf("GET %s: %v", u, err)
		}
		resp.Body.Close()
	}
	for _, u := range []string{"http://exemplo.invalid/x", "http://127.1:80/x", "http://" + testAddress + "/x"} {
		resp, err := c.Get(u)
		if err == nil {
			resp.Body.Close()
			t.Errorf("GET %s passou", u)
		} else if !errors.Is(err, ErrNotLoopback) {
			t.Errorf("GET %s: %v, queria ErrNotLoopback", u, err)
		}
	}
	if n := fake.requests.Load(); n != 3 {
		t.Errorf("o dublê recebeu %d pedidos, queria 3", n)
	}
}

func TestIsDialError(t *testing.T) {
	// Uma porta que acabou de ser fechada: ninguém escuta nela.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	c := NewLocalClient(Options{})
	resp, err := c.Get("http://" + addr + "/api/version")
	if err == nil {
		resp.Body.Close()
		t.Fatal("conectou numa porta fechada")
	}
	if !IsDialError(err) {
		t.Errorf("IsDialError(%v) = false", err)
	}
	if errors.Is(err, ErrNotLoopback) {
		t.Error("porta fechada no loopback confundida com destino de fora")
	}
	if IsDialError(errors.New("outra coisa")) {
		t.Error("IsDialError aceitou um erro qualquer")
	}
}
