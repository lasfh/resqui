package httpclient

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	crand "crypto/rand"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Confere byte a byte o que vai na rede lendo a requisição crua do socket,
// sem a canonização/decodificação de um http.Server.

// rawRequest é uma requisição como chegou no socket.
type rawRequest struct {
	line   string   // a linha de requisição, sem o CRLF
	fields []string // as linhas de header, na ordem e na caixa em que chegaram
	body   string
}

// header devolve os valores das linhas com o nome, na ordem.
func (p rawRequest) header(name string) []string {
	var out []string
	for _, l := range p.fields {
		k, v, _ := strings.Cut(l, ":")
		if strings.EqualFold(k, name) {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}

// target é o request-target da linha de requisição.
func (p rawRequest) target() string {
	parts := strings.SplitN(p.line, " ", 3)
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

// rawServer aceita conexões, guarda cada requisição como chegou e responde
// sempre a mesma coisa, fechando a conexão.
type rawServer struct {
	ln       net.Listener
	response string

	mu       sync.Mutex
	requests []rawRequest
}

func newRawServer(t *testing.T) *rawServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &rawServer{ln: ln, response: "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok"}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *rawServer) url() string { return "http://" + s.ln.Addr().String() }

func (s *rawServer) serve(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	r := textproto.NewReader(bufio.NewReader(c))
	line, err := r.ReadLine()
	if err != nil {
		return
	}
	p := rawRequest{line: line}
	length := 0
	for {
		l, err := r.ReadLine()
		if err != nil {
			return
		}
		if l == "" {
			break
		}
		p.fields = append(p.fields, l)
		if k, v, _ := strings.Cut(l, ":"); strings.EqualFold(k, "Content-Length") {
			length, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	if length > 0 {
		b := make([]byte, length)
		n, _ := io.ReadFull(r.R, b)
		p.body = string(b[:n])
	}
	s.mu.Lock()
	s.requests = append(s.requests, p)
	s.mu.Unlock()
	_, _ = c.Write([]byte(s.response))
}

func (s *rawServer) last(t *testing.T) rawRequest {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.requests) == 0 {
		t.Fatal("nenhuma requisição chegou")
	}
	return s.requests[len(s.requests)-1]
}

// O alvo da linha de requisição, byte a byte: ordem, repetidos, vazios, o que
// já veio codificado, reservados e o que nenhum servidor aceita cru.
func TestReviewRawRequestTarget(t *testing.T) {
	s := newRawServer(t)
	cases := []struct {
		name  string
		url   string
		query []shared.KeyValue
		want  string
	}{
		{"R1 ordem, flag e espaço", "/x?b=2&a=1&flag&vazio=&esp=a b&mais=a+b&pct=%2F", nil,
			"/x?b=2&a=1&flag&vazio=&esp=a%20b&mais=a+b&pct=%2F"},
		{"R1 com a lista no fim", "/x?b=2", []shared.KeyValue{kv("z", "1", true), kv("y", "c d", true), kv("l", "1", true), kv("l", "2", true)},
			"/x?b=2&z=1&y=c%20d&l=1&l=2"},
		{"reservados que a query aceita", "/x?q=a/b?c:d@e,f;g$h!i*j(k)[l]", nil, "/x?q=a/b?c:d@e,f;g$h!i*j(k)[l]"},
		{"já codificado e % solto", "/x?q=%41%2f%zz&r=100%", nil, "/x?q=%41%2f%25zz&r=100%25"},
		{"só a interrogação", "/x?", nil, "/x?"},
		{"vazios", "/x?&&a=&=v", nil, "/x?&&a=&=v"},
		{"repetidos na ordem", "/x?a=2&a=1&b&a=3", nil, "/x?a=2&a=1&b&a=3"},
		{"o que não vai cru", "/x?q=\"<>'{}|\\^`", nil, "/x?q=%22%3C%3E%27%7B%7D%7C%5C%5E%60"},
		{"não ASCII", "/x?q=ação", nil, "/x?q=a%C3%A7%C3%A3o"},
		{"igual dentro do valor", "/x?q=a=b=c", nil, "/x?q=a=b=c"},
		{"caminho não ASCII e com espaço", "/café x/[a]/a%2Fb", nil, "/caf%C3%A9%20x/[a]/a%2Fb"},
		{"fragmento não vai", "/x?a=1#f?g", nil, "/x?a=1"},
		{"separadores na lista", "/x", []shared.KeyValue{kv("k&=", "v#&=", true), kv("s", "a+b%20c", true)},
			"/x?k%26%3D=v%23%26=&s=a+b%20c"},
		{"lista troca o da URL no lugar", "/x?a=1&b=2&a=3", []shared.KeyValue{kv("a", "9", true)}, "/x?a=9&b=2"},
		{"lista sem valor mantém flag", "/x?flag&b=1", []shared.KeyValue{kv("flag", "", true)}, "/x?flag&b=1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := New().Run(context.Background(), Spec{Method: "GET", URL: s.url() + c.url, Query: c.query})
			if resp.Error != "" {
				t.Fatalf("erro: %s", resp.Error)
			}
			p := s.last(t)
			if p.target() != c.want {
				t.Errorf("alvo = %q\n  quer %q", p.target(), c.want)
			}
			// O retrato mostra o que foi para a rede.
			if !strings.HasSuffix(strings.SplitN(resp.Request.URL, "#", 2)[0], c.want) {
				t.Errorf("retrato = %q, quer terminando em %q", resp.Request.URL, c.want)
			}
		})
	}
}

// R2, R3, R8 e os headers padrão no socket: as duas linhas X-Dup na ordem
// escrita, o Host escrito, Accept e Accept-Encoding padrão, o formulário na
// ordem com espaço como %20.
func TestReviewRawHeadersAndBody(t *testing.T) {
	s := newRawServer(t)
	resp := New().Run(context.Background(), Spec{
		Method: "POST", URL: s.url() + "/f",
		InheritedHeaderLevels: [][]shared.KeyValue{
			{kv("X-Dup", "da-colecao", true), kv("X-Col", "c", true)},
		},
		Headers: []shared.KeyValue{kv("X-Dup", "2", true), kv("X-Dup", "1", true), kv("Host", "virtual.exemplo.test", true)},
		Body: collection.Body{Mode: collection.BodyForm, Fields: []collection.BodyField{
			field("z", "1", true), field("a", "x y", true), field("a", "~*()'!", true), field("desligado", "x", false),
		}},
	})
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	p := s.last(t)
	if p.line != "POST /f HTTP/1.1" {
		t.Errorf("linha = %q", p.line)
	}
	check := func(name string, want ...string) {
		t.Helper()
		if got := p.header(name); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%s = %q, quer %q", name, got, want)
		}
	}
	check("X-Dup", "2", "1")
	check("X-Col", "c")
	check("Host", "virtual.exemplo.test")
	check("Accept", "*/*")
	check("Accept-Encoding", "gzip, deflate")
	check("User-Agent", UserAgent())
	check("Content-Type", "application/x-www-form-urlencoded")
	want := "z=1&a=x%20y&a=~%2A%28%29%27%21"
	if p.body != want {
		t.Errorf("corpo = %q, quer %q", p.body, want)
	}
	check("Content-Length", strconv.Itoa(len(want)))
	if resp.Request.Body != want {
		t.Errorf("retrato do corpo = %q", resp.Request.Body)
	}
	if h := resp.Request.Headers["X-Dup"]; strings.Join(h, "|") != "2|1" {
		t.Errorf("retrato X-Dup = %q", h)
	}
}

// Uma dinâmica na URL sorteia UM valor: o que foi para a rede é o que o
// retrato mostra (antes a URL era expandida duas vezes).
func TestReviewDynamicInURLMatchesSnapshot(t *testing.T) {
	s := newRawServer(t)
	for range 3 {
		resp := New().Run(context.Background(), Spec{Method: "GET",
			URL:     s.url() + "/u/{{$guid}}?n={{$randomInt}}&{{chave}}={{$timestamp}}",
			Headers: []shared.KeyValue{kv("X-Id", "{{$guid}}", true)},
			Vars:    Vars{"chave": "t"}})
		if resp.Error != "" {
			t.Fatal(resp.Error)
		}
		p := s.last(t)
		if !strings.HasSuffix(resp.Request.URL, p.target()) || strings.Contains(p.target(), "{") || strings.Contains(p.target(), "%7B") {
			t.Errorf("retrato %q × enviado %q", resp.Request.URL, p.target())
		}
		if id := p.header("X-Id"); len(id) != 1 || len(id[0]) != 36 || http.Header(resp.Request.Headers).Get("X-Id") != id[0] {
			t.Errorf("X-Id = %q, retrato %q", id, http.Header(resp.Request.Headers).Get("X-Id"))
		}
	}
}

// Variáveis: recursão, autorreferência que não trava, valor com `{{`, nome
// com espaços nas pontas.
func TestReviewVariableExpansion(t *testing.T) {
	v := Vars{
		"a": "{{b}}", "b": "{{c}}", "c": "fim",
		"eu":     "<{{eu}}>",
		"chaves": "x{{nao_existe}}y",
		"abre":   "{{",
		"nome":   "ok",
	}
	cases := map[string]string{
		"{{a}}":      "fim",
		"{{chaves}}": "x{{nao_existe}}y",
		// A passada seguinte lê o texto inteiro de novo, como no Postman: o
		// `{{` que veio de um valor forma um marcador com o resto.
		"{{abre}}nome}}":  "ok",
		"{{ nome }}":      "ok",
		"{{nao}}-{{nao}}": "{{nao}}-{{nao}}",
	}
	for in, want := range cases {
		if got := v.Expand(in); got != want {
			t.Errorf("Expand(%q) = %q, quer %q", in, got, want)
		}
	}
	// Autorreferência para nas 19 passadas, sem travar nem crescer sem fim.
	done := make(chan string, 1)
	go func() { done <- v.Expand("{{eu}}") }()
	select {
	case got := <-done:
		if len(got) > 200 {
			t.Errorf("autorreferência cresceu demais: %d bytes", len(got))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("autorreferência travou")
	}
}

// Variáveis de caminho no socket: `:id` não casa com `:idTipo`, `:arq.json`,
// valor com barra, espaço, `?`, `#` e `%` vira UM segmento, o valor passa
// pela expansão, e `:` no host, na porta, no meio do segmento e na query não
// é variável.
func TestReviewPathVarsOnWire(t *testing.T) {
	s := newRawServer(t)
	resp := New().Run(context.Background(), Spec{Method: "GET",
		URL: s.url() + "/:id/:idTipo/:arq.json/x:y/:vazio/:desligada/:semlinha?p=:id#:id",
		PathVariables: []shared.KeyValue{
			kv("id", "velho", true), kv("id", "1/2 ?#%", true),
			kv("idTipo", "{{tipo}}", true), kv("arq", "rel", true),
			kv("vazio", "", true), kv("desligada", "x", false),
		},
		Vars: Vars{"tipo": "T"},
	})
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	want := "/1%2F2%20%3F%23%25/T/rel.json/x:y/:vazio/:desligada/:semlinha?p=:id"
	if got := s.last(t).target(); got != want {
		t.Errorf("alvo = %q\n  quer %q", got, want)
	}
}

// Bomba de gzip de verdade: 1 GiB de zeros em pouco mais de 1 MiB (membros
// gzip concatenados, que o leitor encadeia). O limite de 10 MiB é medido no
// corpo DECODIFICADO, e a memória alocada fica longe do tamanho expandido.
func TestReviewGzipBombDoesNotExhaustMemory(t *testing.T) {
	member := gzipString(t, string(make([]byte, 16<<20)))
	var bomb []byte
	for range 64 {
		bomb = append(bomb, member...)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(bomb)
	}))
	defer srv.Close()

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	resp := runOK(t, Spec{Method: "GET", URL: srv.URL})
	runtime.ReadMemStats(&after)

	if !resp.BodyTruncated || resp.Size != maxBodyBytes {
		t.Errorf("truncada = %v, tamanho = %d", resp.BodyTruncated, resp.Size)
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 256<<20 {
		t.Errorf("alocou %d MiB para uma resposta cortada em 10 MiB", alloc>>20)
	}
}

// Um corpo comprimido maior que o limite chega cortado no meio do stream: o
// que se descomprimiu vale, marcado como cortado, sem aviso de gzip quebrado.
func TestReviewTruncatedGzipInput(t *testing.T) {
	randomBytes := make([]byte, maxBodyBytes+512<<10)
	_, _ = crand.Read(randomBytes)
	text := []byte(base64.StdEncoding.EncodeToString(randomBytes)) // texto, mal comprimível
	var buf bytes.Buffer
	gw, _ := gzip.NewWriterLevel(&buf, gzip.NoCompression)
	_, _ = gw.Write(text)
	_ = gw.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()
	resp := runOK(t, Spec{Method: "GET", URL: srv.URL})
	if !resp.BodyTruncated || resp.Size == 0 || resp.Size > maxBodyBytes {
		t.Errorf("truncada = %v, tamanho = %d", resp.BodyTruncated, resp.Size)
	}
	if !strings.HasPrefix(string(text), resp.Body) {
		t.Error("o corpo cortado não é o começo do texto descomprimido")
	}
	if len(resp.Warnings) > 0 || resp.Script != nil {
		t.Errorf("corte não é gzip quebrado: %+v", resp.Warnings)
	}
}

// Content-Encoding em lista: gzip por cima de deflate é desfeito na ordem
// inversa; uma lista com algo desconhecido avisa e mostra os bytes.
func TestReviewLayeredEncodings(t *testing.T) {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, _ = zw.Write([]byte(`{"camadas":2}`))
	_ = zw.Close()
	layered := gzipString(t, z.String())
	for _, c := range []struct {
		ce, want string
		warns    bool
	}{
		{"deflate, gzip", `{"camadas":2}`, false},
		{"deflate, br", "", true},
		{"identity", "", false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Encoding", c.ce)
			w.Header().Set("Content-Type", "application/json")
			if c.ce == "identity" {
				_, _ = w.Write([]byte("cru"))
				return
			}
			_, _ = w.Write(layered)
		}))
		resp := runOK(t, Spec{Method: "GET", URL: srv.URL})
		srv.Close()
		if c.want != "" && resp.Body != c.want {
			t.Errorf("%s: corpo = %q", c.ce, resp.Body)
		}
		if c.ce == "identity" && resp.Body != "cru" {
			t.Errorf("identity: corpo = %q", resp.Body)
		}
		if warned := len(resp.Warnings) > 0; warned != c.warns {
			t.Errorf("%s: aviso = %v, quer %v", c.ce, warned, c.warns)
		}
	}
}

// As fases somam no máximo o total; numa conexão reaproveitada só há espera
// e download; com HTTP/2 sobre TLS as fases também chegam.
func TestReviewConsistentTimings(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write([]byte(strings.Repeat("x", 64<<10)))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	r := New()
	for _, v := range []HTTPVersion{HTTPAuto, HTTP2, HTTP11} {
		for i := range 2 {
			resp := r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL,
				Options: Options{SkipTLSVerify: true, HTTPVersion: v}})
			if resp.Error != "" || resp.Timings == nil {
				t.Fatalf("%s #%d: erro %q, fases %v", v, i, resp.Error, resp.Timings)
			}
			f := resp.Timings
			sum := f.DNS + f.Connect + f.TLS + f.FirstByte + f.Download
			if sum > resp.DurationMS || f.FirstByte < 4 || f.DNS < 0 || f.Download < 0 {
				t.Errorf("%s #%d: fases %+v somam %.3f > total %.3f", v, i, *f, sum, resp.DurationMS)
			}
			if i == 0 && v != HTTP2 && f.TLS == 0 {
				t.Errorf("%s: a primeira conexão TLS não mediu o aperto de mão: %+v", v, *f)
			}
			if i == 1 && (f.DNS != 0 || f.Connect != 0 || f.TLS != 0) {
				t.Errorf("%s: conexão reaproveitada (reused=%v) com fases de conexão: %+v", v, resp.Network != nil && resp.Network.Reused, *f)
			}
		}
	}
}

// O cache de transportes não mistura configurações: depois de uma execução
// que pula a verificação do certificado, a seguinte que verifica não pode
// reaproveitar a conexão já aberta sem verificar.
func TestReviewCacheSeparatesTLSVerification(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	r := New()
	for _, v := range []HTTPVersion{HTTPAuto, HTTP11, HTTP2} {
		if resp := r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL,
			Options: Options{SkipTLSVerify: true, HTTPVersion: v}}); resp.Error != "" {
			t.Fatalf("%s inseguro: %s", v, resp.Error)
		}
		resp := r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Options: Options{HTTPVersion: v}})
		if resp.Error == "" || !strings.Contains(resp.Error, "certificate") {
			t.Errorf("%s: a execução que verifica passou pela conexão insegura: status %d, erro %q", v, resp.Status, resp.Error)
		}
	}
	if n := r.transports.size(); n != 6 {
		t.Errorf("transportes guardados = %d, quer 6 (3 versões × 2)", n)
	}
}

// Digest e NTLM reenviam o corpo inteiro a cada ida (GetBody): um multipart
// com arquivo chega igual na ida que leva a credencial.
func TestReviewMultipartFileRetry(t *testing.T) {
	file := File{Name: "foto.png", ContentType: "image/png", Content: bytes.Repeat([]byte{0x89, 'P', 'N', 'G', 0}, 40<<10)}
	body := collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
		field("nome", "ana", true),
		{Key: "foto", Type: "file", FileID: "f1", Enabled: true},
	}}
	check := func(t *testing.T, received string) {
		t.Helper()
		if !strings.Contains(received, `name="nome"`) || !strings.Contains(received, string(file.Content)) {
			t.Errorf("o corpo da ida autenticada não tem o multipart inteiro (%d bytes)", len(received))
		}
	}

	t.Run("digest", func(t *testing.T) {
		s := &digestServer{username: "ana", password: "s", realm: "r", nonces: map[string]bool{}}
		srv := httptest.NewServer(s)
		defer srv.Close()
		resp := New().Run(context.Background(), Spec{Method: "POST", URL: srv.URL + "/up", Body: body,
			Files: map[string]File{"f1": file},
			Auth:  collection.Auth{Type: collection.AuthDigest, Username: "ana", Password: "s"}})
		if resp.Error != "" || resp.Status != http.StatusOK {
			t.Fatalf("status %d, erro %q", resp.Status, resp.Error)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.bodies) != 1 {
			t.Fatalf("corpos = %d", len(s.bodies))
		}
		check(t, s.bodies[0])
	})
	t.Run("ntlm", func(t *testing.T) {
		s := &ntlmServer{username: "ana", password: "s", challenges: map[string][]byte{}}
		srv := httptest.NewServer(s)
		defer srv.Close()
		resp := New().Run(context.Background(), Spec{Method: "POST", URL: srv.URL + "/up", Body: body,
			Files: map[string]File{"f1": file},
			Auth:  collection.Auth{Type: collection.AuthNTLM, Username: "ana", Password: "s"}})
		if resp.Error != "" || resp.Status != http.StatusOK {
			t.Fatalf("status %d, erro %q", resp.Status, resp.Error)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		check(t, s.body)
	})
}

// Muitas execuções com os esquemas que conversam (Digest, NTLM com o
// transporte particular dele) e com os de uma ida não deixam goroutine nem
// conexão para trás depois que as ociosas são fechadas.
func TestReviewNoGoroutineLeak(t *testing.T) {
	sd := &digestServer{username: "ana", password: "s", realm: "r", nonces: map[string]bool{}}
	dig := httptest.NewServer(sd)
	sn := &ntlmServer{username: "ana", password: "s", challenges: map[string][]byte{}}
	ntlm := httptest.NewServer(sn)
	simple := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(gzipString(t, "ok"))
	}))
	before := runtime.NumGoroutine()

	r := New()
	for range 15 {
		for _, s := range []Spec{
			{Method: "GET", URL: dig.URL, Auth: collection.Auth{Type: collection.AuthDigest, Username: "ana", Password: "s"}},
			{Method: "GET", URL: ntlm.URL, Auth: collection.Auth{Type: collection.AuthNTLM, Username: "ana", Password: "s"}},
			{Method: "GET", URL: simple.URL, Auth: collection.Auth{Type: collection.AuthBearer, Token: "t"}},
			{Method: "GET", URL: simple.URL, Options: Options{HTTPVersion: HTTP11}},
		} {
			if resp := r.Run(context.Background(), s); resp.Error != "" || resp.Status != http.StatusOK {
				t.Fatalf("%s: status %d, erro %q", s.URL, resp.Status, resp.Error)
			}
		}
	}
	r.transports.mu.Lock()
	for _, g := range r.transports.items {
		closeIdleConnections(g.tr)
	}
	r.transports.mu.Unlock()
	dig.Close()
	ntlm.Close()
	simple.Close()

	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > before+2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+2 {
		buf := make([]byte, 1<<16)
		t.Errorf("goroutines: %d antes, %d depois\n%s", before, n, buf[:runtime.Stack(buf, true)])
	}
}

// Um header escrito com valor vazio não apaga o padrão: o Content-Type do
// corpo e o User-Agent continuam indo, como antes da troca para a lista
// ordenada (o http.Header antigo tratava "" como ausente).
func TestReviewEmptyHeaderDoesNotEraseDefault(t *testing.T) {
	s := newRawServer(t)
	resp := New().Run(context.Background(), Spec{Method: "POST", URL: s.url(),
		Headers: []shared.KeyValue{kv("Content-Type", "{{ct}}", true), kv("User-Agent", "", true), kv("Accept", " ", true)},
		Vars:    Vars{"ct": ""},
		Body:    collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{"a":1} // c`},
	})
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	p := s.last(t)
	if ct := p.header("Content-Type"); len(ct) != 1 || ct[0] != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if ua := p.header("User-Agent"); len(ua) != 1 || ua[0] != UserAgent() {
		t.Errorf("User-Agent = %q", ua)
	}
	if a := p.header("Accept"); len(a) != 1 || a[0] != "*/*" {
		t.Errorf("Accept = %q", a)
	}
	if p.body != `{"a":1} ` {
		t.Errorf("corpo = %q", p.body)
	}
}

// A api key de query vale com `in` em qualquer caixa e com espaços, como em
// internal/adapter/outbound/auth; se effectiveAuthType e resolveSpecURL divergirem,
// a credencial some sem erro.
func TestReviewQueryAPIKeyCaseInsensitive(t *testing.T) {
	s := newRawServer(t)
	for _, in := range []string{"query", "Query", " QUERY "} {
		resp := New().Run(context.Background(), Spec{Method: "GET", URL: s.url() + "/x?a=1",
			Auth: collection.Auth{Type: collection.AuthAPIKey, Key: "k", APIValue: "v+1", In: in}})
		if resp.Error != "" {
			t.Fatal(resp.Error)
		}
		if got := s.last(t).target(); got != "/x?a=1&k=v%2B1" {
			t.Errorf("in=%q: alvo = %q", in, got)
		}
	}
}

// Comentários em JSON: o que está dentro de string fica, inclusive `//`, `/*`
// e aspas escapadas; o que está num comentário some, inclusive aspas.
func TestReviewJSONCommentsEdgeCases(t *testing.T) {
	cases := map[string]string{
		`{"u":"http://x/*y*/"} // fim`:          `{"u":"http://x/*y*/"} `,
		`{"a":"\"//\""/* c "q" */,"b":1}`:       `{"a":"\"//\"","b":1}`,
		`{"a":"x\\"//c` + "\n}":                 `{"a":"x\\"` + "\n}",
		"// \"aspas no comentário\r\n{\"a\":1}": "\r\n{\"a\":1}",
		`{"a": 1 / 2}`:                          `{"a": 1 / 2}`,
		`{"a":"sem fim // nao e comentario`:     `{"a":"sem fim // nao e comentario`,
		"{/* várias\nlinhas */\"a\":1}":         `{"a":1}`,
		`{"a":1} /* sem fim`:                    `{"a":1} `,
		`{"a":"/"}/`:                            `{"a":"/"}/`,
		`{"emoji":"🙂//"} //🙂`:                   `{"emoji":"🙂//"} `,
	}
	for in, want := range cases {
		if got := stripJSONComments(in); got != want {
			t.Errorf("stripJSONComments(%q)\n  = %q\n  quer %q", in, got, want)
		}
	}
}

// GraphQL: a operação vai como JSON com `<`, `>` e `&` legíveis (as
// variáveis compactadas, como o JSON.stringify do Postman as deixa); variáveis
// com {{x}} resolvidas antes de interpretar; variáveis que não são objeto são
// erro antes de sair, e a mensagem não repete nada do texto (que pode ter um
// segredo resolvido dentro).
func TestReviewGraphQL(t *testing.T) {
	s := newRawServer(t)
	resp := New().Run(context.Background(), Spec{Method: "POST", URL: s.url() + "/gql",
		Body: collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{
			Query:     "query Q($id: ID!) { user(id: $id) { a<b && c> } } # {{nome}}",
			Variables: `{"id": {{id}}, "s": "{{nome}}"}`,
		}},
		Vars: Vars{"id": "42", "nome": "ana"}})
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	p := s.last(t)
	want := `{"query":"query Q($id: ID!) { user(id: $id) { a<b && c> } } # ana","variables":{"id":42,"s":"ana"}}`
	if p.body != want {
		t.Errorf("corpo = %s\n  quer %s", p.body, want)
	}
	if ct := p.header("Content-Type"); len(ct) != 1 || ct[0] != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}

	for _, vars := range []string{`{"t": {{tok}}}`, `[{{tok}}]`, `"{{tok}}"`, `{{tok}}`} {
		before := len(s.requests)
		resp := New().Run(context.Background(), Spec{Method: "POST", URL: s.url(),
			Body: collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{Query: "{a}", Variables: vars}},
			Vars: Vars{"tok": "zsegredo"}})
		if resp.Error == "" {
			t.Errorf("%s: deveria ser erro", vars)
		}
		if strings.Contains(resp.Error, "z") || strings.Contains(resp.Error, "segredo") {
			t.Errorf("%s: a mensagem repete o texto resolvido: %q", vars, resp.Error)
		}
		s.mu.Lock()
		if len(s.requests) != before {
			t.Errorf("%s: a requisição saiu mesmo com variáveis inválidas", vars)
		}
		s.mu.Unlock()
	}
}

// Um fluxo SSE comprimido pequeno que vira um evento sem fim (linhas `data:`
// sem a linha em branco) para no teto de um evento, em vez de crescer a
// memória; e os eventos guardados para o histórico têm teto somado.
func TestReviewStreamEventAndStoredLimits(t *testing.T) {
	line := "data: " + strings.Repeat("x", 1000) + "\n"
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	for range (maxSSEEventBytes / len(line)) + 100 {
		_, _ = gw.Write([]byte(line))
	}
	_ = gw.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()
	c := &sseCollector{}
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Stream: c})
	if !strings.Contains(resp.Error, "10 MiB") {
		t.Errorf("erro = %q", resp.Error)
	}
	if len(c.events) != 0 {
		t.Errorf("eventos = %d", len(c.events))
	}

	// 40 eventos de 1 MiB: todos entregues, só os que cabem no teto guardados.
	large := "data: " + strings.Repeat("y", 1<<20-16) + "\n\n"
	srv2 := sseServer(t, strings.Repeat(large, 40))
	c2 := &sseCollector{}
	resp = New().Run(context.Background(), Spec{Method: "GET", URL: srv2.URL, Stream: c2})
	if resp.Error != "" || len(c2.events) != 40 || resp.EventCount != 40 {
		t.Fatalf("erro %q, entregues %d, contados %d", resp.Error, len(c2.events), resp.EventCount)
	}
	sum := 0
	for _, e := range resp.Events {
		sum += len(e.Data)
	}
	if sum > maxSSEStoredBytes || len(resp.Events) == 0 || len(resp.Events) >= 40 {
		t.Errorf("guardados %d eventos, %d bytes", len(resp.Events), sum)
	}
}

// O delta do jar acompanha cada mexida, venha do script (por URL) ou do
// servidor: apagar o que veio do banco entra em apagar; gravar de novo tira
// de apagar e põe em gravar; o servidor sobrescreve o que o script gravou.
func TestReviewJarByURLAndDeltaConsistent(t *testing.T) {
	jar := NewJar([]execution.JarCookie{
		{Domain: "exemplo.test", Path: "/", Name: "pai", Value: "1"},
		{Domain: "api.exemplo.test", Path: "/", Name: "s", Value: "banco", HostOnly: true},
	})
	check := func(step, wantUpsert, wantRemove string) {
		t.Helper()
		u, d := jar.Changes()
		names := func(cs []execution.JarCookie) string {
			var out []string
			for _, c := range cs {
				out = append(out, c.Name+"="+c.Value)
			}
			slices.Sort(out)
			return strings.Join(out, ",")
		}
		if names(u) != wantUpsert || names(d) != wantRemove {
			t.Errorf("%s: gravar=%q apagar=%q; quer %q e %q", step, names(u), names(d), wantUpsert, wantRemove)
		}
	}
	// O cookie do domínio pai vale no subdomínio, e é apagado por ele.
	if got, _ := jar.CookiesFor("https://api.exemplo.test/"); len(got) != 2 {
		t.Fatalf("CookiesFor = %+v", got)
	}
	if err := jar.RemoveCookie("https://api.exemplo.test/x", "s"); err != nil {
		t.Fatal(err)
	}
	check("remove", "", "s=")
	if err := jar.SetCookie("https://api.exemplo.test/", execution.JarCookie{Name: "s", Value: "script", Path: "/"}); err != nil {
		t.Fatal(err)
	}
	check("set de novo", "s=script", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "s", Value: "servidor", Path: "/"})
		_, _ = w.Write([]byte(r.Header.Get("Cookie")))
	}))
	defer srv.Close()
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Jar: jar})
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	// O servidor é 127.0.0.1: nada do exemplo.test vai para ele.
	if resp.Body != "" {
		t.Errorf("cookies de outro domínio foram enviados: %q", resp.Body)
	}
	if got, _ := jar.CookiesFor(srv.URL); len(got) != 1 || got[0].Value != "servidor" {
		t.Errorf("CookiesFor(servidor) = %+v", got)
	}
	check("servidor", "s=script,s=servidor", "")
	if err := jar.ClearCookies("api.exemplo.test"); err != nil {
		t.Fatal(err)
	}
	check("clear", "s=servidor", "pai=,s=")
}

// Um esquema sem credencial a mandar (bearer sem token, basic sem usuário e
// senha, api key sem nome) não apaga o Authorization escrito à mão — era o
// comportamento do applyAuth antigo, que só escrevia quando tinha o quê.
func TestReviewEmptySchemeDoesNotEraseWrittenAuth(t *testing.T) {
	s := newRawServer(t)
	for _, a := range []collection.Auth{
		{Type: collection.AuthBearer},
		{Type: collection.AuthBasic},
		{Type: collection.AuthAPIKey, APIValue: "v"},
		{Type: collection.AuthNone},
		{Type: collection.AuthInherit},
	} {
		spec := Spec{Method: "GET", URL: s.url(), Auth: a,
			Headers: []shared.KeyValue{kv("Authorization", "Custom abc", true)}}
		resp := New().Run(context.Background(), spec)
		if resp.Error != "" {
			t.Fatalf("%s: %s", a.Type, resp.Error)
		}
		if got := s.last(t).header("Authorization"); len(got) != 1 || got[0] != "Custom abc" {
			t.Errorf("%s: Authorization = %q", a.Type, got)
		}
		r, err := New().Resolve(context.Background(), spec)
		if err != nil {
			t.Fatal(err)
		}
		if v, _ := headerList(r.Headers).get("Authorization"); v != "Custom abc" {
			t.Errorf("%s: retrato Authorization = %q", a.Type, v)
		}
	}
}
