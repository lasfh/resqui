package suiteengine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/domain/collection"
	domscript "github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// Apoio para testes de rodada: servidor de eco, construtores e engine real.

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func kv(k, v string) shared.KeyValue { return shared.KeyValue{Key: k, Value: v, Enabled: true} }

// realEngine monta o engine como a aplicação o monta. scriptTimeout zero usa
// o prazo padrão do sandbox.
func realEngine(scriptTimeout time.Duration) *engine.Engine {
	gen := &variable.Generator{}
	scripts := Instrument(script.New(script.Options{
		Logger: discardLogger(), Timeout: scriptTimeout,
		Sender: engine.ScriptHost{}, Cookies: engine.ScriptHost{}, Dynamic: gen,
	}))
	return engine.New(httpclient.New(), engine.Options{Scripts: scripts, Logger: discardLogger(), Dynamic: gen})
}

// receivedReq é uma requisição que o servidor recebeu.
type receivedReq struct {
	Method, Path, Query string
	Header              http.Header
	Body                string
	At                  time.Time
}

// echoServer registra as requisições recebidas em ordem.
type echoServer struct {
	*httptest.Server
	mu       sync.Mutex
	received []receivedReq
}

func newEchoServer(t *testing.T) *echoServer {
	t.Helper()
	s := &echoServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/echo", s.echo)
	mux.HandleFunc("/status/{codigo}", func(w http.ResponseWriter, r *http.Request) {
		c, _ := strconv.Atoi(r.PathValue("codigo"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(c)
		fmt.Fprintf(w, `{"status":%d}`, c)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"token":"abc123"}`)
	})
	mux.HandleFunc("/cookies/set", func(w http.ResponseWriter, r *http.Request) {
		for k, v := range r.URL.Query() {
			http.SetCookie(w, &http.Cookie{Name: k, Value: v[0], Path: "/"})
		}
		got := map[string]string{}
		for _, c := range r.Cookies() {
			got[c.Name] = c.Value
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"cookies": got})
	})
	mux.HandleFunc("/redirect/{n}", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.PathValue("n"))
		if n <= 0 {
			http.Redirect(w, r, "/echo", http.StatusFound)
			return
		}
		http.Redirect(w, r, "/redirect/"+strconv.Itoa(n-1), http.StatusFound)
	})
	mux.HandleFunc("/redirect-to", func(w http.ResponseWriter, r *http.Request) {
		st, _ := strconv.Atoi(r.URL.Query().Get("status"))
		if c := r.URL.Query().Get("cookie"); c != "" {
			name, value, _ := strings.Cut(c, "=")
			http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/"})
		}
		w.Header().Set("Location", r.URL.Query().Get("url"))
		w.WriteHeader(st)
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		ms, _ := strconv.Atoi(r.URL.Query().Get("ms"))
		select {
		case <-time.After(time.Duration(ms) * time.Millisecond):
		case <-r.Context().Done():
		}
		_, _ = io.WriteString(w, "ok")
	})
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		s.mu.Lock()
		s.received = append(s.received, receivedReq{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Header: r.Header.Clone(), Body: string(body), At: time.Now()})
		s.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *echoServer) echo(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	headers := map[string]string{}
	for k, v := range r.Header {
		headers[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	cookies := map[string]string{}
	for _, c := range r.Cookies() {
		cookies[c.Name] = c.Value
	}
	var parsed any
	if json.Unmarshal(body, &parsed) != nil {
		parsed = nil
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"method": r.Method, "path": r.URL.Path, "query": r.URL.Query(), "headers": headers,
		"body": string(body), "json": parsed, "cookies": cookies,
	})
}

// requests devolve as chegadas até agora.
func (s *echoServer) requests() []receivedReq {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]receivedReq(nil), s.received...)
}

// queryValues devolve, na ordem de chegada, o parâmetro de query name.
func (s *echoServer) queryValues(name string) []string {
	var out []string
	for _, c := range s.requests() {
		q, _ := parseQuery(c.Query)
		out = append(out, q[name])
	}
	return out
}

func parseQuery(raw string) (map[string]string, error) {
	out := map[string]string{}
	for _, pair := range strings.Split(raw, "&") {
		if pair == "" {
			continue
		}
		k, v, _ := strings.Cut(pair, "=")
		out[k] = v
	}
	return out, nil
}

// closedPortURL devolve uma URL num endereço em que ninguém escuta.
func closedPortURL(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return "http://" + addr
}

// ---- construtores ----

// newReq cria uma requisição; o id é o próprio nome, salvo quando já há outro.
func newReq(name, method, url string) *collection.Request {
	return &collection.Request{ID: name, Name: name, Method: method, URL: url, Options: collection.RequestOptions{}}
}

func withTest(r *collection.Request, code string) *collection.Request {
	r.Scripts.Test = code
	return r
}

func withPre(r *collection.Request, code string) *collection.Request {
	r.Scripts.PreRequest = code
	return r
}

func reqNode(r *collection.Request) Node { return Node{Request: r} }

func folderNode(name string, scripts domscript.Scripts, children ...Node) Node {
	return Node{Folder: &collection.Folder{ID: name, Name: name, Auth: collection.Auth{Type: collection.AuthInherit}, Scripts: scripts}, Children: children}
}

// newCollection cria a coleção com {{base}} apontando para o servidor.
func newCollection(base string, scripts domscript.Scripts) *collection.Collection {
	return &collection.Collection{
		ID: "col", Name: "Exemplo", Options: collection.DefaultRunOptions(), Scripts: scripts,
		Auth: collection.Auth{Type: collection.AuthNone}, Variables: []shared.KeyValue{kv("base", base)},
	}
}

// traceScript é o script que acrescenta texto à variável de coleção trace.
func traceScript(x string) string {
	return fmt.Sprintf("pm.collectionVariables.set('trace', (pm.collectionVariables.get('trace') || '') + %s);", x)
}

// runSuite executa a rodada guardando os eventos; KeepVariables sempre ligado
// para os testes lerem os valores finais.
func runSuite(t *testing.T, e Executor, cfg Config) (*Outcome, []Event) {
	t.Helper()
	return runSuiteCtx(t, context.Background(), e, cfg)
}

func runSuiteCtx(t *testing.T, ctx context.Context, e Executor, cfg Config) (*Outcome, []Event) {
	t.Helper()
	cfg.KeepVariables = true
	var events []Event
	out, err := Run(ctx, e, cfg, ObserverFunc(func(ev Event) { events = append(events, ev) }))
	if err != nil {
		t.Fatal(err)
	}
	return out, events
}

// finalVar devolve o valor final de uma variável num escopo.
func finalVar(out *Outcome, scope, key string) (string, bool) {
	var list []shared.KeyValue
	switch scope {
	case engine.ScopeGlobals:
		list = out.Variables.Globals
	case engine.ScopeCollection:
		list = out.Variables.Collection
	case engine.ScopeEnvironment:
		list = out.Variables.Environment
	}
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Key == key && list[i].Enabled {
			return list[i].Value, true
		}
	}
	return "", false
}

// counts escreve o resumo no formato "executados/falhos" dos cenários.
type counts struct {
	iterations, requests, pre, tests, assertions string
}

func readCounts(s Summary) counts {
	c := func(x Counter) string { return fmt.Sprintf("%d/%d", x.Total, x.Failed) }
	return counts{
		iterations: c(s.Iterations), requests: c(s.Requests), pre: c(s.PrerequestScripts), tests: c(s.TestScripts),
		assertions: fmt.Sprintf("%d/%d", s.Assertions.Total, s.Assertions.Failed),
	}
}

func assertCounts(t *testing.T, s Summary, want counts) {
	t.Helper()
	got := readCounts(s)
	fields := []struct{ name, got, want string }{
		{"iterações", got.iterations, want.iterations}, {"requisições", got.requests, want.requests},
		{"scripts pre-request", got.pre, want.pre}, {"scripts de teste", got.tests, want.tests},
		{"asserções", got.assertions, want.assertions},
	}
	for _, f := range fields {
		if f.want != "" && f.got != f.want {
			t.Errorf("%s = %s, quer %s", f.name, f.got, f.want)
		}
	}
	if t.Failed() {
		for _, f := range s.Failures {
			t.Logf("falha: %+v", f)
		}
	}
}

// requestOrder devolve os nomes dos itens dos eventos request, na ordem.
func requestOrder(events []Event) string {
	var names []string
	for _, e := range events {
		if e.Type == EventRequest {
			names = append(names, e.Item.Name)
		}
	}
	return strings.Join(names, ",")
}
