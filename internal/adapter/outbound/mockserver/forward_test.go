package mockserver

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Testes do encaminhamento aos serviços em contêiner. O "serviço" é um
// httptest.Server com gerente falso e os pedidos passam pela porta real,
// porque o WebSocket precisa sequestrar a conexão.

// consoleLine é uma chamada de Connection.Record.
type consoleLine struct {
	method, path string
	status       int
	bytes        int64
}

// fakeServices implementa Services. targets diz o endereço (host:porta) do
// httptest de cada serviço; errs, o que Connect devolve em vez de
// conectar; dialErrs, o que o transporte devolve em vez de discar.
type fakeServices struct {
	list     []PortService
	listErr  error
	targets  map[string]string
	errs     map[string]error
	dialErrs map[string]error

	mu         sync.Mutex
	transports map[string]*http.Transport
	lines      []consoleLine
	recorded   chan consoleLine

	connected atomic.Int32
	released  atomic.Int32
}

func (f *fakeServices) List(context.Context, string) ([]PortService, error) {
	return f.list, f.listErr
}

func (f *fakeServices) Connect(_ context.Context, id string) (*Connection, error) {
	if e := f.errs[id]; e != nil {
		return nil, e
	}
	f.mu.Lock()
	tr := f.transports[id]
	if tr == nil {
		target, dialErr := f.targets[id], f.dialErrs[id]
		tr = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				if dialErr != nil {
					return nil, dialErr
				}
				var d net.Dialer
				return d.DialContext(ctx, "tcp", target)
			},
			Protocols:          http1Protocols(),
			DisableCompression: true,
		}
		f.transports[id] = tr
	}
	f.mu.Unlock()
	f.connected.Add(1)
	var once sync.Once
	return &Connection{
		Transport: tr,
		Release:   func() { once.Do(func() { f.released.Add(1) }) },
		Record: func(method, path string, status int, _ time.Duration, bytes int64) {
			l := consoleLine{method, path, status, bytes}
			f.mu.Lock()
			f.lines = append(f.lines, l)
			f.mu.Unlock()
			select {
			case f.recorded <- l:
			default:
			}
		},
	}, nil
}

func http1Protocols() *http.Protocols {
	p := new(http.Protocols)
	p.SetHTTP1(true)
	return p
}

func newFakeServices(t *testing.T, list ...PortService) *fakeServices {
	f := &fakeServices{list: list, targets: map[string]string{}, errs: map[string]error{},
		dialErrs: map[string]error{}, transports: map[string]*http.Transport{}, recorded: make(chan consoleLine, 64)}
	t.Cleanup(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, tr := range f.transports {
			tr.CloseIdleConnections()
		}
	})
	return f
}

// devServer é o servidor da pessoa: escreve o CORS e o cookie
// dele, conta os preflights que chegam e serve /eco, /sse, /ws e /fechar.
type devServer struct {
	srv        *httptest.Server
	preflights atomic.Int32
}

// requestEcho é o que /eco devolve: o que o servidor viu do pedido.
type requestEcho struct {
	Service, Path, RawPath, Query, Host string
	XFF, XFHost, XFProto, Cookie        string
	ResquiHeaders                       []string
}

func startDevServer(t *testing.T, name string) *devServer {
	t.Helper()
	d := &devServer{}
	d.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "http://localhost:5173")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set(MockHeader, "o-servico-mentindo")
		if r.Method == http.MethodOptions {
			d.preflights.Add(1)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch {
		case r.URL.Path == "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			for i := 0; ; i++ {
				if _, err := fmt.Fprintf(w, "data: %d\n\n", i); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					return
				case <-time.After(500 * time.Millisecond):
				}
			}
		case r.URL.Path == "/ws":
			c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
			if err != nil {
				return
			}
			defer c.CloseNow()
			for {
				msgType, data, err := c.Read(context.Background())
				if err != nil {
					return
				}
				if string(data) == "cair" {
					// O processo do serviço morreu (salvar o reinicia): a
					// conexão cai sem quadro de fechamento.
					return
				}
				if err := c.Write(context.Background(), msgType, data); err != nil {
					return
				}
			}
		case r.URL.Path == "/fechar":
			// Fecha a conexão sem responder nada: o 502 genérico.
			conn, _, err := http.NewResponseController(w).Hijack()
			if err == nil {
				conn.Close()
			}
		default:
			e := requestEcho{Service: name, Path: r.URL.Path, RawPath: r.URL.RawPath, Query: r.URL.RawQuery,
				Host: r.Host, XFF: r.Header.Get("X-Forwarded-For"), XFHost: r.Header.Get("X-Forwarded-Host"),
				XFProto: r.Header.Get("X-Forwarded-Proto"), Cookie: r.Header.Get("Cookie")}
			for k := range r.Header {
				if strings.HasPrefix(strings.ToLower(k), "x-resqui-") {
					e.ResquiHeaders = append(e.ResquiHeaders, k)
				}
			}
			w.Header().Set("Set-Cookie", "sessao=abc; Path=/; HttpOnly")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(e)
		}
	}))
	t.Cleanup(d.srv.Close)
	return d
}

func (d *devServer) addr() string { return strings.TrimPrefix(d.srv.URL, "http://") }

// portWithServices liga o mock da coleção c1 com os mocks dados e o gerente
// de serviços f numa porta livre, e devolve o gerente e a porta.
func portWithServices(t *testing.T, mocks []*dommock.Mock, f Services) (*Manager, int) {
	t.Helper()
	load := func(context.Context, string) ([]Route, error) { return RoutesOf(mocks), nil }
	m := NewManager("127.0.0.1", load, slog.New(slog.DiscardHandler))
	if f != nil {
		m.UseServices(f)
	}
	port := startOnFreePort(t, m)
	t.Cleanup(m.Close)
	return m, port
}

// freePort pede ao sistema uma porta livre. A configuração do mock não
// aceita porta 0, então a porta é escolhida aqui e passada a Apply — que
// pode perder a corrida para outro processo, por isso quem chama tenta de
// novo.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func startOnFreePort(t *testing.T, m *Manager) int {
	t.Helper()
	var lastErr error
	for range 20 {
		port := freePort(t)
		if lastErr = m.Apply(dommock.MockConfig{Enabled: true, CollectionID: "c1", Port: port}); lastErr == nil {
			return port
		}
	}
	t.Fatalf("não foi possível abrir porta para o mock: %v", lastErr)
	return 0
}

// noReuseClient não guarda conexão: as portas sobem e descem entre os
// testes, e uma conexão velha do pool falaria com um servidor que não existe.
func noReuseClient() *http.Client {
	return &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
}

func doRequest(t *testing.T, method, targetURL string, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, targetURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := noReuseClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, body
}

func readEcho(t *testing.T, body []byte) requestEcho {
	t.Helper()
	var e requestEcho
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatalf("o corpo não é o eco do serviço: %q (%v)", body, err)
	}
	return e
}

func TestPortRoutesBetweenMocksAndServices(t *testing.T) {
	api := startDevServer(t, "api")
	auth := startDevServer(t, "auth")
	f := newFakeServices(t,
		PortService{ID: "s1", Name: "api", Prefix: "/", CORS: service.MockServiceCORSResqui},
		PortService{ID: "s2", Name: "auth", Prefix: "/auth", StripPrefix: true, CORS: service.MockServiceCORSResqui},
	)
	f.targets["s1"], f.targets["s2"] = api.addr(), auth.addr()
	_, port := portWithServices(t, []*dommock.Mock{
		mk("pedidos fixos", "GET", "/pedidos", 200, `{"fixo":true}`),
		mk("callback fixo", "GET", "/auth/callback", 200, `{"fixo":true}`),
		mk("api", "GET", "/dup", 200, `{"mock":"api"}`),
	}, f)
	base := mockURL("http", port, "")

	cases := []struct {
		name, path, forced string
		want               string // "mock" ou o nome do serviço
		servicePath        string
	}{
		{"mock fixo responde por cima", "/pedidos", "", "mock", ""},
		{"forçado passa por cima do mock", "/pedidos", "api", "api", "/pedidos"},
		{"sem rota, a raiz", "/clientes/1", "", "api", "/clientes/1"},
		{"prefixo mais longo, sem o prefixo", "/auth/login", "", "auth", "/login"},
		{"forçado dentro do prefixo passa por cima do mock", "/auth/callback", "auth", "auth", "/callback"},
		{"o próprio prefixo vira a raiz", "/auth", "", "auth", "/"},
		{"segmento parecido fica com a raiz", "/authx", "", "api", "/authx"},
		{"mock com o nome do serviço vence o forçar", "/dup", "api", "mock", ""},
		{"forçado fora do prefixo não desvia do mock", "/pedidos", "auth", "mock", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := map[string]string{}
			if c.forced != "" {
				h[MockHeader] = c.forced
			}
			resp, body := doRequest(t, http.MethodGet, base+c.path, h)
			if c.want == "mock" {
				if strings.Contains(string(body), `"Service"`) {
					t.Fatalf("o mock fixo deveria responder, veio o serviço: %s", body)
				}
				return
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status %d: %s", resp.StatusCode, body)
			}
			e := readEcho(t, body)
			if e.Service != c.want || e.Path != c.servicePath {
				t.Errorf("foi a %q com o caminho %q; quer %q com %q", e.Service, e.Path, c.want, c.servicePath)
			}
			if got := resp.Header.Get(MockHeader); got != c.want {
				t.Errorf("X-Resqui-Mock = %q, quer %q", got, c.want)
			}
		})
	}
}

// A query e o caminho escapado chegam ao serviço como o cliente os mandou,
// também com o prefixo tirado.
func TestStripPrefixPreservesQueryAndEscapedPath(t *testing.T) {
	auth := startDevServer(t, "auth")
	f := newFakeServices(t, PortService{ID: "s2", Name: "auth", Prefix: "/auth", StripPrefix: true})
	f.targets["s2"] = auth.addr()
	_, port := portWithServices(t, nil, f)

	_, body := doRequest(t, http.MethodGet, mockURL("http", port, "/auth/a%2Fb/c?x=1&y=dois"), nil)
	e := readEcho(t, body)
	if e.Path != "/a/b/c" || e.RawPath != "/a%2Fb/c" || e.Query != "x=1&y=dois" {
		t.Errorf("o serviço viu caminho %q, cru %q, query %q", e.Path, e.RawPath, e.Query)
	}
}

// Sem serviço, a porta responde como antes deles: com UseServices(nil) e
// com um gerente que não lista nenhum, o 404 e o preflight saem iguais,
// byte a byte, ao de hoje.
func TestWithoutServicesPortBehavesAsBefore(t *testing.T) {
	mocks := []*dommock.Mock{mk("listar", "GET", "/pedidos", 200, "[]")}
	load := func(context.Context, string) ([]Route, error) { return RoutesOf(mocks), nil }
	withoutManager := NewManager("127.0.0.1", load, slog.New(slog.DiscardHandler))
	withEmptyManager := NewManager("127.0.0.1", load, slog.New(slog.DiscardHandler))
	withEmptyManager.UseServices(newFakeServices(t))

	const want404 = `{"error":"nenhum mock casa com GET /nada","origem":"resqui/mock","rotas":["GET /pedidos"]}` + "\n"
	for _, c := range []struct {
		name    string
		request func() *http.Request
		status  int
		body    string
		headers []string
	}{
		{"404", func() *http.Request { return httptest.NewRequest(http.MethodGet, "/nada", nil) },
			404, want404, []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Methods", "Access-Control-Allow-Headers", "Access-Control-Max-Age", "Content-Type"}},
		{"preflight", func() *http.Request {
			r := httptest.NewRequest(http.MethodOptions, "/nada", nil)
			r.Header.Set("Access-Control-Request-Method", "POST")
			return r
		}, 204, "", []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Methods", "Access-Control-Allow-Headers", "Access-Control-Max-Age"}},
		{"OPTIONS comum", func() *http.Request { return httptest.NewRequest(http.MethodOptions, "/pedidos", nil) },
			204, "", []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Methods", "Access-Control-Allow-Headers", "Access-Control-Max-Age"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			before, after := httptest.NewRecorder(), httptest.NewRecorder()
			withoutManager.serve(before, c.request(), "c1")
			withEmptyManager.serve(after, c.request(), "c1")
			for _, w := range []*httptest.ResponseRecorder{before, after} {
				if w.Code != c.status || w.Body.String() != c.body {
					t.Errorf("status %d corpo %q; quer %d %q", w.Code, w.Body.String(), c.status, c.body)
				}
				if len(w.Header()) != len(c.headers) {
					t.Errorf("headers %v; quer só %v", w.Header(), c.headers)
				}
				for _, h := range c.headers {
					if w.Header().Get(h) == "" {
						t.Errorf("faltou o header %s", h)
					}
				}
			}
			if fmt.Sprint(before.Header()) != fmt.Sprint(after.Header()) {
				t.Errorf("headers diferentes: sem gerente %v, com gerente vazio %v", before.Header(), after.Header())
			}
		})
	}
}

// Com serviços que não atendem o caminho, o 404 lista também eles, com o
// prefixo, no idioma do pedido.
func TestNotFoundListsServices(t *testing.T) {
	f := newFakeServices(t,
		PortService{ID: "s2", Name: "auth", Prefix: "/auth"},
		PortService{ID: "s3", Name: "pagamentos", Prefix: "/pagamentos"},
	)
	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) { return nil, nil }, slog.New(slog.DiscardHandler))
	m.UseServices(f)
	for _, c := range []struct {
		locale string
		want   []string
	}{
		{"", []string{"auth em /auth", "pagamentos em /pagamentos"}},
		{"en", []string{"auth at /auth", "pagamentos at /pagamentos"}},
		{"es", []string{"auth en /auth", "pagamentos en /pagamentos"}},
	} {
		r := httptest.NewRequest(http.MethodGet, "/nada", nil)
		if c.locale != "" {
			r.Header.Set("Accept-Language", c.locale)
		}
		w := httptest.NewRecorder()
		m.serve(w, r, "c1")
		var body struct {
			Services []string `json:"servicos"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 404 {
			t.Fatalf("status %d corpo %q (%v)", w.Code, w.Body.String(), err)
		}
		if fmt.Sprint(body.Services) != fmt.Sprint(c.want) {
			t.Errorf("idioma %q: servicos = %q, quer %q", c.locale, body.Services, c.want)
		}
		if f.connected.Load() != 0 {
			t.Errorf("o 404 não deveria conectar a serviço nenhum")
		}
	}
}

// O erro do List é o 500 de sempre, como o da leitura das rotas.
func TestErrorListingServices(t *testing.T) {
	f := newFakeServices(t)
	f.listErr = fmt.Errorf("banco fechado")
	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) { return nil, nil }, slog.New(slog.DiscardHandler))
	m.UseServices(f)
	w := httptest.NewRecorder()
	m.serve(w, httptest.NewRequest(http.MethodGet, "/x", nil), "c1")
	if w.Code != 500 || !strings.Contains(w.Body.String(), "banco fechado") || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("status %d corpo %q headers %v", w.Code, w.Body.String(), w.Header())
	}
}

func TestPreflightForStaticMockAndService(t *testing.T) {
	resqui := startDevServer(t, "resqui")
	owner := startDevServer(t, "dono")
	f := newFakeServices(t,
		PortService{ID: "s1", Name: "resqui", Prefix: "/r", CORS: service.MockServiceCORSResqui},
		PortService{ID: "s2", Name: "dono", Prefix: "/d", CORS: service.MockServiceCORSService},
	)
	f.targets["s1"], f.targets["s2"] = resqui.addr(), owner.addr()
	_, port := portWithServices(t, []*dommock.Mock{mk("fixo", "POST", "/d/fixo", 201, "{}")}, f)

	cases := []struct {
		name, path string
		wantACAO   string
		reaches    *devServer
	}{
		{"rota de mock leve, dentro do serviço que cuida do CORS", "/d/fixo", "*", nil},
		{"serviço com o Resqui cuidando", "/r/x", "*", nil},
		{"serviço que cuida do próprio CORS", "/d/x", "http://localhost:5173", owner},
		{"fora de todo serviço", "/nada", "*", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			beforeR, beforeO := resqui.preflights.Load(), owner.preflights.Load()
			resp, _ := doRequest(t, http.MethodOptions, mockURL("http", port, c.path), map[string]string{
				"Origin": "http://localhost:5173", "Access-Control-Request-Method": "POST",
			})
			if resp.StatusCode != http.StatusNoContent {
				t.Errorf("status %d", resp.StatusCode)
			}
			if got := resp.Header.Values("Access-Control-Allow-Origin"); len(got) != 1 || got[0] != c.wantACAO {
				t.Errorf("Access-Control-Allow-Origin = %q, quer só %q", got, c.wantACAO)
			}
			gotR, gotO := resqui.preflights.Load()-beforeR, owner.preflights.Load()-beforeO
			wantO := int32(0)
			if c.reaches == owner {
				wantO = 1
			}
			if gotR != 0 || gotO != wantO {
				t.Errorf("preflights que chegaram: resqui %d, dono %d; quer 0 e %d", gotR, gotO, wantO)
			}
		})
	}
}

func TestServiceCORSAndCookie(t *testing.T) {
	resqui := startDevServer(t, "resqui")
	owner := startDevServer(t, "dono")
	f := newFakeServices(t,
		PortService{ID: "s1", Name: "resqui", Prefix: "/r", StripPrefix: true, CORS: service.MockServiceCORSResqui},
		PortService{ID: "s2", Name: "dono", Prefix: "/d", StripPrefix: true, CORS: service.MockServiceCORSService},
	)
	f.targets["s1"], f.targets["s2"] = resqui.addr(), owner.addr()
	_, port := portWithServices(t, nil, f)

	t.Run("o Resqui cuida: um Access-Control-Allow-Origin só, o do Resqui", func(t *testing.T) {
		resp, _ := doRequest(t, http.MethodGet, mockURL("http", port, "/r/eco"), map[string]string{"Origin": "http://localhost:5173"})
		if got := resp.Header.Values("Access-Control-Allow-Origin"); len(got) != 1 || got[0] != "*" {
			t.Errorf("Access-Control-Allow-Origin = %q, quer [*]", got)
		}
		if got := resp.Header.Get("Access-Control-Allow-Credentials"); got != "" {
			t.Errorf("o Allow-Credentials do serviço deveria ter sido apagado, veio %q", got)
		}
		if got := resp.Header.Get("Access-Control-Max-Age"); got != "600" {
			t.Errorf("Access-Control-Max-Age = %q", got)
		}
		if got := resp.Header.Values("Set-Cookie"); len(got) != 1 || got[0] != "sessao=abc; Path=/; HttpOnly" {
			t.Errorf("Set-Cookie = %q", got)
		}
	})
	t.Run("o servidor cuida: o CORS dele, intacto, e nada do Resqui", func(t *testing.T) {
		resp, _ := doRequest(t, http.MethodGet, mockURL("http", port, "/d/eco"), map[string]string{"Origin": "http://localhost:5173"})
		if got := resp.Header.Values("Access-Control-Allow-Origin"); len(got) != 1 || got[0] != "http://localhost:5173" {
			t.Errorf("Access-Control-Allow-Origin = %q", got)
		}
		if got := resp.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
			t.Errorf("Access-Control-Allow-Credentials = %q", got)
		}
		if got := resp.Header.Get("Access-Control-Max-Age"); got != "" {
			t.Errorf("o Resqui não deveria escrever CORS nesse modo, veio Max-Age %q", got)
		}
		if got := resp.Header.Get("Set-Cookie"); got != "sessao=abc; Path=/; HttpOnly" {
			t.Errorf("Set-Cookie = %q", got)
		}
	})
}

func TestRequestAndResponseHeaders(t *testing.T) {
	api := startDevServer(t, "api")
	f := newFakeServices(t, PortService{ID: "s1", Name: "api", Prefix: "/"})
	f.targets["s1"] = api.addr()
	_, port := portWithServices(t, nil, f)

	resp, body := doRequest(t, http.MethodGet, mockURL("http", port, "/eco"), map[string]string{
		MockHeader:         "ninguem",
		"X-Resqui-Token":   "segredo",
		"X-Resqui-Client":  "mcp",
		"Cookie":           "sessao=1; outro=2",
		"X-Forwarded-For":  "10.9.9.9",
		"X-Forwarded-Host": "mentira.exemplo",
	})
	e := readEcho(t, body)
	if len(e.ResquiHeaders) != 0 {
		t.Errorf("os X-Resqui-* deveriam sair do pedido; o serviço viu %v", e.ResquiHeaders)
	}
	host := fmt.Sprintf("127.0.0.1:%d", port)
	if e.Host != host || e.XFHost != host || e.XFProto != "http" || e.XFF != "127.0.0.1" {
		t.Errorf("Host %q, X-Forwarded-Host %q, -Proto %q, -For %q; quer o da porta do mock e o cliente local", e.Host, e.XFHost, e.XFProto, e.XFF)
	}
	if e.Cookie != "sessao=1; outro=2" {
		t.Errorf("o Cookie passa inteiro; veio %q", e.Cookie)
	}
	if got := resp.Header.Values(MockHeader); len(got) != 1 || got[0] != "api" {
		t.Errorf("X-Resqui-Mock = %q, quer só [api]", got)
	}
}

func TestSSEThroughServiceArrivesImmediately(t *testing.T) {
	api := startDevServer(t, "api")
	f := newFakeServices(t, PortService{ID: "s1", Name: "api", Prefix: "/"})
	f.targets["s1"] = api.addr()
	_, port := portWithServices(t, nil, f)

	t0 := time.Now()
	resp, err := noReuseClient().Get(mockURL("http", port, "/sse"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	event := readEvent(t, bufio.NewReader(resp.Body))
	if d := time.Since(t0); d > 50*time.Millisecond {
		t.Errorf("o primeiro evento levou %v (quer < 50 ms)", d)
	}
	if event != "data: 0\n\n" || resp.Header.Get(MockHeader) != "api" {
		t.Errorf("evento %q, X-Resqui-Mock %q", event, resp.Header.Get(MockHeader))
	}
}

func TestWebSocketThroughService(t *testing.T) {
	api := startDevServer(t, "api")
	f := newFakeServices(t, PortService{ID: "s1", Name: "api", Prefix: "/"})
	f.targets["s1"] = api.addr()
	_, port := portWithServices(t, nil, f)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, mockURL("ws", port, "/ws"), &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://localhost:5173"}, "X-Resqui-Token": {"segredo"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols || resp.Header.Get(MockHeader) != "api" {
		t.Errorf("101: status %d, X-Resqui-Mock %q", resp.StatusCode, resp.Header.Get(MockHeader))
	}
	if got := resp.Header.Values("Access-Control-Allow-Origin"); len(got) != 1 || got[0] != "*" {
		t.Errorf("Access-Control-Allow-Origin no 101 = %q, quer [*]", got)
	}
	for _, msg := range []string{"oi", "de novo"} {
		if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
		if _, d, err := c.Read(ctx); err != nil || string(d) != msg {
			t.Fatalf("eco: %q %v", d, err)
		}
	}
	c.Close(websocket.StatusNormalClosure, "")

	// O WebSocket registra a linha do console ao fechar, com o 101 e os
	// bytes que o serviço mandou.
	select {
	case l := <-f.recorded:
		if l.method != "GET" || l.path != "/ws" || l.status != 101 || l.bytes == 0 {
			t.Errorf("linha do console %+v", l)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("o WebSocket fechou e nenhuma linha foi ao console")
	}
	waitReleased(t, f)
}

// waitReleased espera toda vaga reservada pelo Connect voltar.
func waitReleased(t *testing.T, f *fakeServices) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for f.released.Load() != f.connected.Load() {
		if time.Now().After(deadline) {
			t.Fatalf("vagas: %d reservadas, %d devolvidas", f.connected.Load(), f.released.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRecordsOneLinePerRequest(t *testing.T) {
	api := startDevServer(t, "api")
	f := newFakeServices(t, PortService{ID: "s1", Name: "api", Prefix: "/"})
	f.targets["s1"] = api.addr()
	_, port := portWithServices(t, nil, f)

	_, body := doRequest(t, http.MethodGet, mockURL("http", port, "/clientes?segredo=1"), nil)
	select {
	case l := <-f.recorded:
		if l.method != "GET" || l.path != "/clientes" || l.status != 200 || l.bytes != int64(len(body)) {
			t.Errorf("linha %+v; quer GET /clientes 200 com %d bytes", l, len(body))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nenhuma linha no console")
	}
	waitReleased(t, f)
}

// fakeMessage é o Message de um erro do gerente falso: o idioma no fim, para o
// teste ver que a porta o escolheu pelo Accept-Language.
func fakeMessage(prefix string) func(i18n.Locale) string {
	return func(l i18n.Locale) string { return prefix + " [" + string(l) + "]" }
}

func TestServiceErrorsInRequestLocale(t *testing.T) {
	api := startDevServer(t, "fecha")
	f := newFakeServices(t,
		PortService{ID: "recusa", Name: "recusa", Prefix: "/recusa", Port: 8080},
		PortService{ID: "lento", Name: "lento", Prefix: "/lento"},
		PortService{ID: "cheio", Name: "cheio", Prefix: "/cheio"},
		PortService{ID: "subindo", Name: "subindo", Prefix: "/subindo"},
		PortService{ID: "fecha", Name: "fecha", Prefix: "/fecha", StripPrefix: true},
		PortService{ID: "caiu", Name: "caiu", Prefix: "/caiu", CORS: service.MockServiceCORSService},
	)
	f.dialErrs["recusa"] = NewConnectionRefusedError("recusa", 8080)
	f.dialErrs["lento"] = NewConnectTimeoutError("lento", 5*time.Second)
	f.dialErrs["cheio"] = NewConnectionsExhaustedError("cheio", 256)
	f.dialErrs["caiu"] = NewConnectionDroppedError("caiu")
	f.errs["subindo"] = &ServiceError{Status: 503, RetryAfter: 2 * time.Second, State: service.ServiceStateStarting,
		Message: fakeMessage("iniciando")}
	f.targets["fecha"] = api.addr()
	_, port := portWithServices(t, nil, f)

	cases := []struct {
		path, locale string
		status       int
		retryAfter   string
		text, state  string
		noCORS       bool
	}{
		{"/recusa/x", "en", 502, "", "the service recusa did not accept the connection on port 8080 (does it listen on 0.0.0.0?)", "", false},
		{"/recusa/x", "", 502, "", "o serviço recusa não aceitou a conexão na porta 8080 (ele escuta em 0.0.0.0?)", "", false},
		{"/lento", "es-MX", 504, "", "el servicio lento no aceptó la conexión en 5 s", "", false},
		{"/cheio", "en-US", 503, "1", "the service cheio already has 256 open connections", "", false},
		{"/subindo", "es", 503, "2", "iniciando [es]", service.ServiceStateStarting, false},
		{"/fecha/fechar", "en", 502, "", "the service fecha did not respond: EOF", "", false},
		{"/caiu", "pt-BR", 502, "", "a ligação com o contêiner do serviço caiu caiu", "", true},
	}
	for _, c := range cases {
		t.Run(c.path+" "+c.locale, func(t *testing.T) {
			h := map[string]string{}
			if c.locale != "" {
				h["Accept-Language"] = c.locale
			}
			resp, body := doRequest(t, http.MethodGet, mockURL("http", port, c.path), h)
			var e struct {
				Error   string `json:"error"`
				Service string `json:"service"`
				State   string `json:"estado"`
				Origin  string `json:"origem"`
			}
			if err := json.Unmarshal(body, &e); err != nil {
				t.Fatalf("corpo %q: %v", body, err)
			}
			name := strings.Split(strings.TrimPrefix(c.path, "/"), "/")[0]
			if resp.StatusCode != c.status || e.Error != c.text || e.State != c.state || e.Service != name || e.Origin != "resqui/mock" {
				t.Errorf("status %d %+v; quer %d %q estado %q serviço %q", resp.StatusCode, e, c.status, c.text, c.state, name)
			}
			if got := resp.Header.Get("Retry-After"); got != c.retryAfter {
				t.Errorf("Retry-After = %q, quer %q", got, c.retryAfter)
			}
			if got := resp.Header.Get(MockHeader); got != name {
				t.Errorf("X-Resqui-Mock = %q, quer %q", got, name)
			}
			if acao := resp.Header.Get("Access-Control-Allow-Origin"); (acao == "*") == c.noCORS {
				t.Errorf("Access-Control-Allow-Origin = %q (o erro leva o CORS dos mocks só quando o Resqui cuida)", acao)
			}
		})
	}
	waitReleased(t, f)
}

// Desligar e trocar de porta encerram imediatamente SSE e WebSocket
// encaminhados (WebSocket sem quadro, 1006), sem esperar os 3 s do Shutdown.
func TestShutdownAndPortSwitchCloseForwardedConnections(t *testing.T) {
	for _, tc := range []string{"troca de porta", "desligar", "fechar o Resqui"} {
		t.Run(tc, func(t *testing.T) {
			api := startDevServer(t, "api")
			f := newFakeServices(t, PortService{ID: "s1", Name: "api", Prefix: "/"})
			f.targets["s1"] = api.addr()
			m, port := portWithServices(t, nil, f)

			resp, err := noReuseClient().Get(mockURL("http", port, "/sse"))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			br := bufio.NewReader(resp.Body)
			readEvent(t, br)
			sseEnd := make(chan time.Time, 1)
			go func() {
				for {
					if _, err := br.ReadString('\n'); err != nil {
						sseEnd <- time.Now()
						return
					}
				}
			}()

			ctx := context.Background()
			ws, _, err := websocket.Dial(ctx, mockURL("ws", port, "/ws"), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.CloseNow()
			if err := ws.Write(ctx, websocket.MessageText, []byte("oi")); err != nil {
				t.Fatal(err)
			}
			if _, d, err := ws.Read(ctx); err != nil || string(d) != "oi" {
				t.Fatalf("eco: %q %v", d, err)
			}
			wsEnd := make(chan error, 1)
			wsAt := make(chan time.Time, 1)
			go func() {
				_, _, err := ws.Read(ctx)
				wsAt <- time.Now()
				wsEnd <- err
			}()

			t0 := time.Now()
			switch tc {
			case "troca de porta":
				startOnFreePort(t, m)
			case "desligar":
				if err := m.Apply(dommock.MockConfig{CollectionID: "c1", Enabled: false}); err != nil {
					t.Fatal(err)
				}
			default:
				m.Close()
			}
			if d := time.Since(t0); d > time.Second {
				t.Errorf("%s levou %v com conexões encaminhadas abertas (o Shutdown não pode esperar 3 s)", tc, d)
			}
			const timeout = 100 * time.Millisecond
			select {
			case at := <-sseEnd:
				if d := at.Sub(t0); d > timeout {
					t.Errorf("o SSE terminou %v depois (quer < %v)", d, timeout)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("o SSE encaminhado continua vivo")
			}
			select {
			case at := <-wsAt:
				if d := at.Sub(t0); d > timeout {
					t.Errorf("o WebSocket caiu %v depois (quer < %v)", d, timeout)
				}
				if err := <-wsEnd; websocket.CloseStatus(err) != -1 {
					t.Errorf("o WebSocket encaminhado cai sem quadro (1006); veio %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("o WebSocket encaminhado continua vivo")
			}
			waitReleased(t, f)
		})
	}
}

// noTransportServices diz "conectado" sem transporte: um gerente com
// defeito, que a porta não pode deixar virar pânico.
type noTransportServices struct{ released atomic.Bool }

func (s *noTransportServices) List(context.Context, string) ([]PortService, error) {
	return []PortService{{ID: "s1", Name: "api", Prefix: "/"}}, nil
}

func (s *noTransportServices) Connect(context.Context, string) (*Connection, error) {
	return &Connection{Release: func() { s.released.Store(true) }}, nil
}

func TestConnectWithoutTransportReturnsServiceUnavailable(t *testing.T) {
	fake := &noTransportServices{}
	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) { return nil, nil }, slog.New(slog.DiscardHandler))
	m.UseServices(fake)
	w := httptest.NewRecorder()
	m.serve(w, httptest.NewRequest(http.MethodGet, "/x", nil), "c1")
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"service":"api"`) {
		t.Errorf("status %d corpo %q", w.Code, w.Body.String())
	}
	if !fake.released.Load() {
		t.Error("a vaga reservada deveria voltar")
	}
}

// TestServiceDroppedWebSocketDoesNotBlockShutdown: o serviço que cai com
// um WebSocket aberto (salvar reinicia o servidor) deixa a conexão do
// cliente meio-fechada — o ReverseProxy passa o fim adiante com CloseWrite e
// espera o cliente fechar o lado dele. Um cliente que não fecha (o roteiro
// de ponta a ponta usa um assim) não pode segurar o desligar nem a troca de
// porta pelos 2 s de espera dos fluxos: a porta que desliga fecha a conexão
// sequestrada.
func TestServiceDroppedWebSocketDoesNotBlockShutdown(t *testing.T) {
	for _, tc := range []string{"desligar", "troca de porta"} {
		t.Run(tc, func(t *testing.T) {
			api := startDevServer(t, "api")
			f := newFakeServices(t, PortService{ID: "s1", Name: "api", Prefix: "/"})
			f.targets["s1"] = api.addr()
			m, port := portWithServices(t, nil, f)

			ctx := context.Background()
			ws, _, err := websocket.Dial(ctx, mockURL("ws", port, "/ws"), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.CloseNow()
			if err := ws.Write(ctx, websocket.MessageText, []byte("cair")); err != nil {
				t.Fatal(err)
			}
			readDone := make(chan error, 1)
			go func() { _, _, err := ws.Read(ctx); readDone <- err }()
			select {
			case err := <-readDone:
				if websocket.CloseStatus(err) != -1 {
					t.Fatalf("o fim do serviço chega sem quadro (1006); veio %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("o fim do serviço não chegou ao cliente")
			}
			// O cliente não fecha o lado dele (nada de CloseNow até o fim).

			t0 := time.Now()
			if tc == "desligar" {
				if err := m.Apply(dommock.MockConfig{CollectionID: "c1", Enabled: false}); err != nil {
					t.Fatal(err)
				}
			} else {
				startOnFreePort(t, m)
			}
			if d := time.Since(t0); d > 500*time.Millisecond {
				t.Errorf("%s levou %v: o WebSocket meio-fechado segurou a espera dos fluxos", tc, d)
			}
			waitReleased(t, f)
		})
	}
}

// startingServices é o gerente de um serviço que está subindo: Connect
// espera (como espera o sleeping e o starting de verdade, até 10 s) até o
// contexto do pedido cair.
type startingServices struct{}

func (startingServices) List(context.Context, string) ([]PortService, error) {
	return []PortService{{ID: "s1", Name: "api", Prefix: "/"}}, nil
}

func (startingServices) Connect(ctx context.Context, _ string) (*Connection, error) {
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
	}
	return nil, &ServiceError{Status: http.StatusServiceUnavailable, State: service.ServiceStateStarting,
		Message: fakeMessage("iniciando")}
}

// clientResponse é o que o cliente viu de um pedido feito em segundo
// plano.
type clientResponse struct {
	resp *http.Response
	body []byte
	err  error
}

func fetchAsync(addr, locale string) <-chan clientResponse {
	done := make(chan clientResponse, 1)
	go func() {
		req, err := http.NewRequest(http.MethodGet, addr, nil)
		if err != nil {
			done <- clientResponse{err: err}
			return
		}
		req.Header.Set("Accept-Language", locale)
		resp, err := noReuseClient().Do(req)
		if err != nil {
			done <- clientResponse{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		done <- clientResponse{resp: resp, body: body, err: err}
	}()
	return done
}

// A porta que sai do ar com um pedido encaminhado ainda sem resposta devolve
// 503 no idioma do pedido, em vez de deixar o net/http fechar com 200 vazio.
func TestPortShutdownWithPendingRequestReturns503(t *testing.T) {
	cases := []struct {
		waitFor, action, locale string
		text, state             string
	}{
		{"o serviço responder", "desligar", "en", "the mock for this collection was turned off while the request was waiting", service.ServiceStateStopped},
		{"o serviço responder", "troca de porta", "", "a porta do mock desta coleção mudou enquanto o pedido esperava", ""},
		{"o serviço subir", "desligar", "pt-BR", "o mock desta coleção foi desligado enquanto o pedido esperava", service.ServiceStateStopped},
		{"o serviço subir", "troca de porta", "es", "el puerto del mock de esta colección cambió mientras la solicitud esperaba", ""},
		{"o serviço responder", "fechar o Resqui", "en", "the mock for this collection was turned off while the request was waiting", service.ServiceStateStopped},
	}
	for _, c := range cases {
		t.Run(c.waitFor+" e "+c.action, func(t *testing.T) {
			var services Services = startingServices{}
			var fakes *fakeServices
			if c.waitFor == "o serviço responder" {
				slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					select {
					case <-time.After(5 * time.Second):
					case <-r.Context().Done():
						return
					}
					_, _ = io.WriteString(w, "resposta do serviço")
				}))
				t.Cleanup(slow.Close)
				fakes = newFakeServices(t, PortService{ID: "s1", Name: "api", Prefix: "/"})
				fakes.targets["s1"] = strings.TrimPrefix(slow.URL, "http://")
				services = fakes
			}
			m, port := portWithServices(t, nil, services)

			done := fetchAsync(mockURL("http", port, "/long-poll"), c.locale)
			time.Sleep(200 * time.Millisecond)
			t0 := time.Now()
			switch c.action {
			case "desligar":
				if err := m.Apply(dommock.MockConfig{CollectionID: "c1", Enabled: false}); err != nil {
					t.Fatal(err)
				}
			case "troca de porta":
				startOnFreePort(t, m)
			default:
				m.Close()
			}
			var r clientResponse
			select {
			case r = <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("o cliente não recebeu resposta")
			}
			if d := time.Since(t0); d > time.Second {
				t.Errorf("a resposta levou %v depois de %s", d, c.action)
			}
			if r.err != nil {
				t.Fatalf("o cliente viu um erro em vez do 503: %v", r.err)
			}
			var e struct {
				Error   string `json:"error"`
				Service string `json:"service"`
				State   string `json:"estado"`
				Origin  string `json:"origem"`
			}
			if err := json.Unmarshal(r.body, &e); err != nil {
				t.Fatalf("status %d corpo %q: %v", r.resp.StatusCode, r.body, err)
			}
			if r.resp.StatusCode != http.StatusServiceUnavailable || e.Error != c.text || e.State != c.state ||
				e.Service != "api" || e.Origin != "resqui/mock" {
				t.Errorf("status %d %+v; quer 503 %q estado %q", r.resp.StatusCode, e, c.text, c.state)
			}
			if got := r.resp.Header.Get(MockHeader); got != "api" {
				t.Errorf("X-Resqui-Mock = %q", got)
			}
			if got := r.resp.Header.Get("Retry-After"); got != "" {
				t.Errorf("Retry-After = %q: repetir no mesmo endereço não adianta", got)
			}
			if fakes != nil {
				// A linha do console diz o 503 que a porta deu.
				select {
				case l := <-fakes.recorded:
					if l.status != http.StatusServiceUnavailable {
						t.Errorf("linha do console %+v; quer status 503", l)
					}
				case <-time.After(2 * time.Second):
					t.Error("nenhuma linha no console")
				}
				waitReleased(t, fakes)
			}
		})
	}
}

// O cliente que desiste de um pedido encaminhado não recebe nada, como
// antes: a linha do console sai sem status (a porta não respondeu em nome do
// serviço), e a porta continua servindo.
func TestCanceledClientReceivesNoResponse(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/agora" {
			_, _ = io.WriteString(w, "já")
			return
		}
		select {
		case <-time.After(5 * time.Second):
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)
	f := newFakeServices(t, PortService{ID: "s1", Name: "api", Prefix: "/"})
	f.targets["s1"] = strings.TrimPrefix(slow.URL, "http://")
	_, port := portWithServices(t, nil, f)

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mockURL("http", port, "/long-poll"), nil)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(200*time.Millisecond, cancel)
	if resp, err := noReuseClient().Do(req); err == nil {
		resp.Body.Close()
		t.Fatalf("o pedido cancelado pelo cliente teve resposta %d", resp.StatusCode)
	}
	select {
	case l := <-f.recorded:
		if l.status != 0 {
			t.Errorf("linha do console %+v; quer sem status (ninguém a quem responder)", l)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nenhuma linha no console")
	}
	if resp, body := doRequest(t, http.MethodGet, mockURL("http", port, "/agora"), nil); resp.StatusCode != 200 || string(body) != "já" {
		t.Errorf("depois da desistência: %d %q", resp.StatusCode, body)
	}
	waitReleased(t, f)
}

// portWithTimeouts é o portWithServices com os tempos dos fluxos ajustados
// antes de a porta subir (o manipulador os lê a cada pedido).
func portWithTimeouts(t *testing.T, f Services, adjust func(*streamTimeouts)) (*Manager, int) {
	t.Helper()
	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) { return nil, nil }, slog.New(slog.DiscardHandler))
	adjust(&m.timeouts)
	m.UseServices(f)
	port := startOnFreePort(t, m)
	t.Cleanup(m.Close)
	return m, port
}

// Um WebSocket meio-fechado (CloseWrite após queda do serviço) fecha após o
// prazo configurado quando o cliente não fecha o lado dele, liberando a vaga
// e a goroutine mesmo com a porta ainda no ar.
func TestHalfClosedWebSocketClosesAfterTimeout(t *testing.T) {
	const timeout = 300 * time.Millisecond
	api := startDevServer(t, "api")
	f := newFakeServices(t, PortService{ID: "s1", Name: "api", Prefix: "/"})
	f.targets["s1"] = api.addr()
	_, port := portWithTimeouts(t, f, func(tp *streamTimeouts) { tp.halfClose = timeout })

	// Um cliente cru, que lê o fim do serviço e não fecha nada: é o
	// comportamento que o prazo existe para cortar.
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	br := rawHandshake(t, conn)
	writeRawFrame(t, conn, "cair")

	// O fim do serviço chega como EOF (o CloseWrite), sem quadro.
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.Copy(io.Discard, br); err != nil {
		t.Fatalf("o fim do serviço não chegou como EOF: %v", err)
	}
	t0 := time.Now()
	deadline := t0.Add(timeout + 2*time.Second)
	for f.released.Load() != f.connected.Load() {
		if time.Now().After(deadline) {
			t.Fatalf("a vaga não voltou %v depois do fim do serviço", time.Since(t0))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if d := time.Since(t0); d < timeout/2 {
		t.Errorf("a conexão fechou %v depois do fim do serviço: o cliente tem %v para terminar", d, timeout)
	}
	select {
	case l := <-f.recorded:
		if l.status != http.StatusSwitchingProtocols {
			t.Errorf("linha do console %+v; quer 101", l)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nenhuma linha no console")
	}
	// A conexão do cliente foi fechada pela porta: escrever acaba em erro.
	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	var writeErr error
	for range 50 {
		if _, writeErr = conn.Write([]byte{0x89, 0x80, 0, 0, 0, 0}); writeErr != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if writeErr == nil {
		t.Error("a conexão do cliente continua aberta depois do prazo")
	}
}

// rawHandshake faz o aperto de mão do WebSocket à mão em conn e devolve o
// leitor posicionado depois do 101.
func rawHandshake(t *testing.T, conn net.Conn) *bufio.Reader {
	t.Helper()
	_, err := io.WriteString(conn, "GET /ws HTTP/1.1\r\nHost: 127.0.0.1\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n")
	if err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("aperto de mão: %d", resp.StatusCode)
	}
	return br
}

// writeRawFrame manda um quadro de texto mascarado (máscara zero: o
// cliente tem de mascarar, mas a chave pode ser qualquer uma).
func writeRawFrame(t *testing.T, conn net.Conn, text string) {
	t.Helper()
	frame := append([]byte{0x81, 0x80 | byte(len(text)), 0, 0, 0, 0}, text...)
	if _, err := conn.Write(frame); err != nil {
		t.Fatal(err)
	}
}

// O prazo do meio-fechamento e o fechamento da conexão sequestrada pelo
// contexto valem só para o WebSocket cujo serviço acabou: um WebSocket
// saudável, falando nos dois sentidos por mais que o prazo, um SSE longo e
// a resposta lenta de um pedido comum seguem inteiros — inclusive enquanto
// o prazo de outro WebSocket, meio-fechado, vence ao lado.
func TestHalfCloseTimeoutDoesNotCutLiveConnections(t *testing.T) {
	const timeout = 50 * time.Millisecond
	api := startDevServer(t, "api")
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		for i := range 8 {
			if _, err := fmt.Fprintf(w, "pedaço %d\n", i); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(40 * time.Millisecond)
		}
	}))
	t.Cleanup(slow.Close)
	f := newFakeServices(t,
		PortService{ID: "s1", Name: "api", Prefix: "/"},
		PortService{ID: "s2", Name: "lento", Prefix: "/lento"},
	)
	f.targets["s1"] = api.addr()
	f.targets["s2"] = strings.TrimPrefix(slow.URL, "http://")
	_, port := portWithTimeouts(t, f, func(tp *streamTimeouts) { tp.halfClose = timeout })

	// Um WebSocket meio-fechado ao lado: o prazo dele vence enquanto os
	// outros estão no meio.
	raw, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	rawHandshake(t, raw)

	var wg sync.WaitGroup
	wg.Go(func() {
		resp, err := noReuseClient().Get(mockURL("http", port, "/lento"))
		if err != nil {
			t.Errorf("pedido comum lento: %v", err)
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || strings.Count(string(body), "pedaço") != 8 {
			t.Errorf("pedido comum lento cortado: %q %v", body, err)
		}
	})
	wg.Go(func() {
		resp, err := noReuseClient().Get(mockURL("http", port, "/sse"))
		if err != nil {
			t.Errorf("SSE: %v", err)
			return
		}
		defer resp.Body.Close()
		br := bufio.NewReader(resp.Body)
		// Três eventos, um a cada 500 ms: dez vezes o prazo.
		for i := range 3 {
			var b strings.Builder
			for {
				line, err := br.ReadString('\n')
				b.WriteString(line)
				if err != nil {
					t.Errorf("SSE cortado no evento %d: %v", i, err)
					return
				}
				if line == "\n" {
					break
				}
			}
			if want := fmt.Sprintf("data: %d\n\n", i); b.String() != want {
				t.Errorf("evento %q, quer %q", b.String(), want)
			}
		}
	})
	wg.Go(func() {
		ctx := context.Background()
		ws, _, err := websocket.Dial(ctx, mockURL("ws", port, "/ws"), nil)
		if err != nil {
			t.Errorf("WebSocket: %v", err)
			return
		}
		defer ws.CloseNow()
		for i := range 10 {
			msg := fmt.Sprintf("mensagem %d", i)
			if err := ws.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
				t.Errorf("WebSocket saudável cortado na ida %d: %v", i, err)
				return
			}
			if _, d, err := ws.Read(ctx); err != nil || string(d) != msg {
				t.Errorf("WebSocket saudável cortado na volta %d: %q %v", i, d, err)
				return
			}
			time.Sleep(30 * time.Millisecond)
		}
		ws.Close(websocket.StatusNormalClosure, "")
	})
	// O meio-fechado: o serviço cai e o cliente cru não fecha.
	writeRawFrame(t, raw, "cair")
	wg.Wait()
	waitReleased(t, f)
}

// Com o cliente ainda enviando o corpo, desligar a porta encerra a leitura
// imediatamente para não esperar o fim do upload nem o timeout do Shutdown.
func TestSlowUploadDoesNotBlockShutdown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, "recebi")
	}))
	t.Cleanup(srv.Close)
	f := newFakeServices(t, PortService{ID: "s1", Name: "api", Prefix: "/"})
	f.targets["s1"] = strings.TrimPrefix(srv.URL, "http://")
	m, port := portWithServices(t, nil, f)

	// 120 KiB a 1 KiB a cada 50 ms: 6 s de envio, abaixo dos 256 KiB que o
	// net/http descartaria depois do manipulador.
	pr, pw := io.Pipe()
	t.Cleanup(func() { pw.CloseWithError(io.ErrClosedPipe) })
	go func() {
		for range 120 {
			if _, err := pw.Write([]byte(strings.Repeat("a", 1024))); err != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		pw.Close()
	}()
	done := make(chan string, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodPost, mockURL("http", port, "/upload"), pr)
		resp, err := noReuseClient().Do(req)
		if err != nil {
			done <- "erro: " + err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		done <- resp.Status + " " + string(b)
	}()
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	if err := m.Apply(dommock.MockConfig{CollectionID: "c1", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	stoppedIn := time.Since(start)
	select {
	case r := <-done:
		arrivedIn := time.Since(start)
		t.Logf("desligar em %v; o cliente recebeu em %v: %s", stoppedIn, arrivedIn, r)
		if !strings.HasPrefix(r, "503") || !strings.Contains(r, "desligado") {
			t.Errorf("o upload cortado recebeu %s; queria o 503 da porta desligada", r)
		}
		if stoppedIn > 2*time.Second || arrivedIn > 2*time.Second {
			t.Errorf("o upload segurou o desligar: desligou em %v, o 503 chegou em %v", stoppedIn, arrivedIn)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("o cliente do upload não recebeu nada")
	}
	waitReleased(t, f)
}
