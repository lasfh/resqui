package codegen

import (
	"bufio"
	"errors"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestTargets(t *testing.T) {
	var ids []string
	for _, tgt := range Targets() {
		if tgt.Label == "" || tgt.Language == "" {
			t.Errorf("alvo %q sem rótulo ou linguagem", tgt.ID)
		}
		ids = append(ids, tgt.ID)
	}
	want := []string{"curl", "http", "javascript-fetch", "nodejs-axios", "python-requests",
		"go", "java-okhttp", "csharp-httpclient", "php-curl", "httpie"}
	if !slices.Equal(ids, want) {
		t.Errorf("alvos = %v, esperado %v", ids, want)
	}
	// Targets devolve uma cópia.
	Targets()[0].ID = "mexido"
	if Targets()[0].ID != "curl" {
		t.Error("mexer no retorno de Targets mudou a lista do pacote")
	}
}

// TestGenerateErrors confere as recusas de entrada, e que nenhuma mensagem
// repete o valor de um header ou do corpo.
func TestGenerateErrors(t *testing.T) {
	const secret = "segredo-123"
	ok := Request{Method: "GET", URL: "https://x.exemplo/"}
	with := func(f func(*Request)) Request {
		r := ok
		f(&r)
		return r
	}
	cases := []struct {
		name    string
		target  string
		req     Request
		opts    Options
		wantErr error
	}{
		{name: "alvo desconhecido", target: "cobol", req: ok, wantErr: ErrUnknownTarget},
		{name: "método inválido", req: with(func(r *Request) { r.Method = "GE T" })},
		{name: "URL em branco", req: with(func(r *Request) { r.URL = "  " })},
		{name: "URL com quebra", req: with(func(r *Request) { r.URL = "https://x/\r\nX: " + secret })},
		{name: "nome de header inválido", req: with(func(r *Request) { r.Headers = []Header{{Name: "X Y", Value: secret}} })},
		{name: "header com quebra", req: with(func(r *Request) { r.Headers = []Header{{Name: "X", Value: secret + "\r\nY: 1"}} })},
		{name: "UTF-8 inválido", req: with(func(r *Request) { r.Body = Body{Kind: BodyRaw, Raw: secret + "\xff"} })},
		{name: "tipo de corpo desconhecido", req: with(func(r *Request) { r.Body = Body{Kind: "xml"} })},
		{name: "tipo de corpo com quebra", req: with(func(r *Request) { r.Body = Body{Kind: BodyRaw, Raw: "x", ContentType: "a/b\r\nX: " + secret} })},
		{name: "HTTP/3 sem TLS", req: with(func(r *Request) { r.URL = "HTTP://x.exemplo/" }), opts: Options{HTTPVersion: HTTPVersion3}},
		{name: "shell desconhecido", req: ok, opts: Options{Shell: "fish"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			target := c.target
			if target == "" {
				target = "curl"
			}
			_, err := Generate(target, c.req, c.opts)
			if err == nil {
				t.Fatal("esperava erro")
			}
			if c.wantErr != nil && !errors.Is(err, c.wantErr) {
				t.Errorf("erro = %v, esperava %v", err, c.wantErr)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("a mensagem de erro repete o valor: %v", err)
			}
		})
	}
}

// TestCurlFixesLegacyExporterBugs cobre regressões de segurança e
// fidelidade do comando cURL gerado.
func TestCurlFixesLegacyExporterBugs(t *testing.T) {
	gen := func(req Request, opts Options) string {
		t.Helper()
		out, err := Generate("curl", req, opts)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	cases := []struct {
		name     string
		req      Request
		opts     Options
		has, not []string
	}{
		{
			name: "campo de texto com @ não lê arquivo",
			req: Request{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyMultipart, Fields: []Field{
				{Name: "a", Value: "@/etc/passwd"}, {Name: "b", Value: "<segredo.txt"}}}},
			has: []string{`--form-string 'a=@/etc/passwd'`, `--form-string 'b=<segredo.txt'`},
			not: []string{"--form 'a=", "-F"},
		},
		{
			name: "GET com corpo diz o método",
			req:  Request{Method: "GET", URL: "http://x/", Body: Body{Kind: BodyRaw, Raw: "{}"}},
			has:  []string{"--request GET"},
		},
		{
			name: "HEAD é --head",
			req:  Request{Method: "HEAD", URL: "http://x/"},
			has:  []string{"--head"},
			not:  []string{"--request"},
		},
		{
			name: "nome de campo urlencoded codificado",
			req: Request{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyURLEncoded, Fields: []Field{
				{Name: "a b&c=d", Value: "1&2"}}}},
			has: []string{`--data-urlencode 'a+b%26c%3Dd=1&2'`},
		},
		{
			name: "header vazio é enviado, não removido",
			req:  Request{URL: "http://x/", Headers: []Header{{Name: "X-Vazio"}}},
			has:  []string{`--header 'X-Vazio;'`},
		},
		{
			name: "POST com corpo não repete o método",
			req:  Request{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyRaw, Raw: "x", ContentType: "text/plain"}},
			not:  []string{"--request"},
		},
		{
			name: "corpo sem tipo não ganha o tipo de formulário do curl",
			req:  Request{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyRaw, Raw: "x"}},
			has:  []string{`--header 'Content-Type:'`},
		},
		{
			name: "colchetes na URL não viram sequência",
			req:  Request{URL: "http://x/?a[0]=1"},
			has:  []string{"--globoff"},
		},
		{
			name: "HTTP/2 sem TLS é com conhecimento prévio",
			req:  Request{URL: "http://x/"},
			opts: Options{HTTPVersion: HTTPVersion2},
			has:  []string{"--http2-prior-knowledge"},
		},
		{
			name: "HTTP/3 fixado não cai para outra versão",
			req:  Request{URL: "https://x/"},
			opts: Options{HTTPVersion: HTTPVersion3},
			has:  []string{"--http3-only"},
		},
		{
			name: "WebSocket não leva o HTTP/3 fixado",
			req:  Request{URL: "wss://x/"},
			opts: Options{HTTPVersion: HTTPVersion3},
			not:  []string{"--http3-only"},
		},
		{
			name: "WebSocket não leva o HTTP/2 fixado",
			req:  Request{URL: "WSS://x/"},
			opts: Options{HTTPVersion: HTTPVersion2},
			not:  []string{"--http2"},
		},
		{
			name: "WebSocket sem TLS não leva versão nem é recusado",
			req:  Request{URL: "ws://x/"},
			opts: Options{HTTPVersion: HTTPVersion3},
			not:  []string{"--http"},
		},
		{
			name: "formulário vazio não vira GET",
			req:  Request{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyURLEncoded}},
			has:  []string{"--request POST"},
		},
		{
			name: "Content-Length não é repetido",
			req:  Request{Method: "POST", URL: "http://x/", Headers: []Header{{Name: "Content-Length", Value: "999"}}, Body: Body{Kind: BodyRaw, Raw: "x", ContentType: "text/plain"}},
			not:  []string{"Content-Length"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out := gen(c.req, c.opts)
			for _, s := range c.has {
				if !strings.Contains(out, s) {
					t.Errorf("faltou %q em:\n%s", s, out)
				}
			}
			for _, s := range c.not {
				if strings.Contains(out, s) {
					t.Errorf("não devia ter %q em:\n%s", s, out)
				}
			}
		})
	}
}

// TestUnsupportedErrors confere os casos em que um alvo não tem como escrever a
// requisição e diz isso, em vez de gerar código que manda outra coisa.
func TestUnsupportedErrors(t *testing.T) {
	multipartReq := func(f ...Field) Request {
		return Request{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyMultipart, Fields: f}}
	}
	cases := []struct {
		target string
		req    Request
		opts   Options
	}{
		{"curl", multipartReq(Field{Name: "a=b", Value: "1"}), Options{}},
		{"curl", multipartReq(Field{Name: "a", Value: "1", ContentType: "text/plain; charset=utf-8"}), Options{}},
		{"curl", Request{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyRaw, Raw: "a\rb"}}, Options{Shell: ShellCmd}},
		{"java-okhttp", Request{Method: "GET", URL: "http://x/", Body: Body{Kind: BodyRaw, Raw: "{}"}}, Options{}},
		{"javascript-fetch", Request{Method: "HEAD", URL: "http://x/", Body: Body{Kind: BodyRaw, Raw: "{}"}}, Options{}},
		{"php-curl", multipartReq(Field{Name: "a", Value: "1"}, Field{Name: "a", Value: "2"}), Options{}},
		{"php-curl", multipartReq(Field{Name: "a", Value: "1", ContentType: "text/plain"}), Options{}},
		{"httpie", multipartReq(Field{Name: "a", IsFile: true, FilePath: "x.png", FileName: "y.png"}), Options{}},
	}
	for _, c := range cases {
		if _, err := Generate(c.target, c.req, c.opts); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: erro = %v, esperava ErrUnsupported", c.target, err)
		}
	}
}

// TestGeneratedGoCompiles confere que o programa Go de cada caso é Go válido e,
// fora do modo -short, que passa pela checagem de tipos contra a biblioteca
// padrão (e, no HTTP/3, a quic-go) de verdade — um import sobrando ou faltando
// não compila.
func TestGeneratedGoCompiles(t *testing.T) {
	fset := token.NewFileSet()
	var imp types.Importer
	if !testing.Short() {
		imp = importer.ForCompiler(fset, "source", nil)
	}
	// O caso http3 de sampleCases() ignora o certificado; o transporte de quem o
	// verifica é escrito por outro ramo do gerador, e só passa por aqui.
	http3Verified := testCase{name: "http3-verificado", req: Request{Method: "GET", URL: "https://x.exemplo/"},
		opts: Options{HTTPVersion: HTTPVersion3}}
	for _, c := range append(sampleCases(), fullCase(), http3Verified) {
		t.Run(c.name, func(t *testing.T) {
			out, err := Generate("go", c.req, c.opts)
			if err != nil {
				t.Fatal(err)
			}
			f, err := parser.ParseFile(fset, c.name+".go", out, 0)
			if err != nil {
				t.Fatalf("não é Go válido: %v\n%s", err, out)
			}
			if imp == nil {
				return
			}
			conf := types.Config{Importer: imp}
			if _, err := conf.Check("main", fset, []*ast.File{f}, nil); err != nil {
				t.Fatalf("não compila: %v\n%s", err, out)
			}
		})
	}
}

// fullCase junta num multipart os quatro tipos de campo e todas as opções,
// para o programa Go importar o máximo de pacotes.
func fullCase() testCase {
	return testCase{name: "tudo", req: Request{
		Method:  "POST",
		URL:     "https://x.exemplo/",
		Headers: []Header{{Name: "Host", Value: "y"}},
		Body: Body{Kind: BodyMultipart, Fields: []Field{
			{Name: "a", Value: hostileValue},
			{Name: "b", Value: "{}", ContentType: "application/json"},
			{Name: "c", IsFile: true, FilePath: "c.txt"},
			{Name: "d", IsFile: true, FilePath: "d.png", ContentType: "image/png"},
		}},
	}, opts: Options{TimeoutSeconds: 1, SkipTLSVerify: true, HTTPVersion: HTTPVersion11}}
}

// TestGeneratedHTTPIsValidMessage lê a mensagem do alvo http com o leitor do
// próprio net/http e confere método, alvo, headers e corpo.
func TestGeneratedHTTPIsValidMessage(t *testing.T) {
	for _, c := range sampleCases() {
		t.Run(c.name, func(t *testing.T) {
			out, err := Generate("http", c.req, c.opts)
			if err != nil {
				t.Fatal(err)
			}
			r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(out)))
			if err != nil {
				t.Fatalf("http.ReadRequest: %v\n%s", err, out)
			}
			if r.Method != c.req.Method {
				t.Errorf("método = %q", r.Method)
			}
			u, _ := url.Parse(c.req.URL)
			if r.RequestURI != u.RequestURI() {
				t.Errorf("alvo = %q, esperado %q", r.RequestURI, u.RequestURI())
			}
			if host, ok := headerValue(c.req.Headers, "Host"); ok {
				if r.Host != host {
					t.Errorf("Host = %q, esperado %q", r.Host, host)
				}
			} else if r.Host != u.Host {
				t.Errorf("Host = %q, esperado %q", r.Host, u.Host)
			}
			if c.req.Body.Kind == BodyMultipart || c.req.Body.Kind == BodyBinary {
				return // o conteúdo dos arquivos não está na mensagem
			}
			assertReceived(t, c.req, captureRequest(t, r), nil)
		})
	}
}

func TestHTTPMultipartWithoutFile(t *testing.T) {
	req := Request{Method: "POST", URL: "http://x.exemplo/up", Body: Body{Kind: BodyMultipart, Fields: []Field{
		{Name: `nome "com" aspas`, Value: "valor\r\ncom quebra"},
		{Name: "json", Value: `{"a":1}`, ContentType: "application/json"},
		{Name: "fronteira", Value: "--" + defaultBoundary},
	}}}
	out, err := Generate("http", req, Options{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(out)))
	if err != nil {
		t.Fatalf("http.ReadRequest: %v\n%s", err, out)
	}
	assertReceived(t, req, captureRequest(t, r), nil)
}

// FuzzGenerate: nenhuma entrada derruba um gerador, e o alvo go, quando
// aceita a entrada, sempre devolve Go válido (o go/format interno garante;
// um erro dele seria defeito do gerador).
func FuzzGenerate(f *testing.F) {
	f.Add("POST", "https://x/", "X-A", "v", "raw", "a", "corpo", "", 0)
	f.Add("GET", "http://x/?a[1]", "Host", "", "multipart", "f=", hostileValue, "a.png", 1)
	f.Add("PUT", "x", "A", "\u202E", "urlencoded", "", "$(id)", "", 2)
	f.Fuzz(func(t *testing.T, method, rawURL, hName, hValue, kind, field, value, file string, shellIdx int) {
		req := Request{
			Method:  method,
			URL:     rawURL,
			Headers: []Header{{Name: hName, Value: hValue}},
			Body: Body{Kind: kind, Raw: value, Fields: []Field{
				{Name: field, Value: value},
				{Name: field, IsFile: file != "", FilePath: file, ContentType: hValue},
			}, BinaryPath: file},
		}
		opts := Options{Shell: []string{ShellBash, ShellCmd, ShellPowerShell}[uint(shellIdx)%3]}
		for _, target := range Targets() {
			out, err := Generate(target.ID, req, opts)
			if err != nil {
				if strings.Contains(err.Error(), "o código Go gerado não é válido") {
					t.Fatalf("Go inválido: %v", err)
				}
				continue
			}
			if out == "" {
				t.Fatalf("%s: saída vazia sem erro", target.ID)
			}
			// A mensagem do alvo http, quando aceita, é HTTP/1.1 que o
			// net/http lê — e, sem arquivo, com o corpo inteiro.
			if target.ID == "http" {
				r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(out)))
				if err != nil {
					t.Fatalf("http.ReadRequest: %v\n%q", err, out)
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("ler o corpo: %v", err)
				}
				if (kind == BodyRaw || kind == BodyGraphQL) && string(body) != value {
					t.Fatalf("corpo = %q, esperado %q", body, value)
				}
			}
		}
	})
}

// receivedRequest é o que um servidor de teste viu chegar.
type receivedRequest struct {
	method  string
	uri     string
	headers http.Header
	body    []byte
	form    url.Values
	parts   []receivedPart
}

type receivedPart struct {
	name, fileName, contentType, content string
}

// captureRequest lê uma requisição inteira — corpo, formulário e partes do
// multipart na ordem em que chegaram.
func captureRequest(t *testing.T, r *http.Request) receivedRequest {
	t.Helper()
	// Errorf e não Fatalf: esta função também roda no handler do servidor
	// de teste, fora da goroutine do teste.
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Errorf("ler o corpo: %v", err)
	}
	rec := receivedRequest{method: r.Method, uri: r.RequestURI, headers: r.Header, body: body}
	mediaType, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch mediaType {
	case "application/x-www-form-urlencoded":
		rec.form, err = url.ParseQuery(string(body))
		if err != nil {
			t.Errorf("formulário inválido: %v", err)
		}
	case "multipart/form-data":
		mr := multipart.NewReader(strings.NewReader(string(body)), params["boundary"])
		for {
			p, err := mr.NextRawPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Errorf("multipart inválido: %v", err)
				break
			}
			content, _ := io.ReadAll(p)
			rec.parts = append(rec.parts, receivedPart{
				name: p.FormName(), fileName: p.FileName(), contentType: p.Header.Get("Content-Type"), content: string(content),
			})
		}
	}
	return rec
}

// assertReceived compara o que chegou com o que a requisição pede.
// contentOf dá o conteúdo de cada caminho de arquivo, quando o teste os criou.
func assertReceived(t *testing.T, req Request, rec receivedRequest, contentOf func(string) string) {
	t.Helper()
	method := firstNonEmpty(req.Method, "GET")
	if rec.method != method {
		t.Errorf("método = %q, esperado %q", rec.method, method)
	}
	// Cada header pedido chega com todos os valores, na ordem.
	requested := map[string][]string{}
	var names []string
	for _, h := range req.Headers {
		name := http.CanonicalHeaderKey(h.Name)
		if name == "Host" || name == "Content-Length" || (name == "Content-Type" && req.Body.Kind == BodyMultipart) {
			continue
		}
		if _, ok := requested[name]; !ok {
			names = append(names, name)
		}
		requested[name] = append(requested[name], h.Value)
	}
	for _, name := range names {
		got := rec.headers.Values(name)
		// Valores repetidos podem chegar numa linha só, separados por vírgula.
		if !slices.Equal(got, requested[name]) && strings.Join(got, ", ") != strings.Join(requested[name], ", ") {
			t.Errorf("header %s = %q, esperado %q", name, got, requested[name])
		}
	}
	if contentOf == nil {
		contentOf = func(string) string { return "" }
	}

	switch req.Body.Kind {
	case BodyRaw, BodyGraphQL:
		if string(rec.body) != req.Body.Raw {
			t.Errorf("corpo = %q, esperado %q", rec.body, req.Body.Raw)
		}
		_, hasCT := headerValue(req.Headers, "Content-Type")
		if !hasCT && req.Body.ContentType == "" && req.Body.Kind == BodyRaw && rec.headers.Get("Content-Type") != "" {
			t.Errorf("Content-Type = %q, esperava nenhum", rec.headers.Get("Content-Type"))
		}
	case BodyURLEncoded:
		want := url.Values{}
		for _, f := range req.Body.Fields {
			if !f.IsFile {
				want[f.Name] = append(want[f.Name], f.Value)
			}
		}
		if rec.form.Encode() != want.Encode() {
			t.Errorf("formulário = %v, esperado %v", rec.form, want)
		}
	case BodyMultipart:
		var want []receivedPart
		for _, f := range req.Body.Fields {
			p := receivedPart{name: f.Name, contentType: f.ContentType, content: f.Value}
			if f.IsFile {
				p.fileName = firstNonEmpty(f.FileName, baseName(f.FilePath))
				p.content = contentOf(f.FilePath)
			}
			want = append(want, p)
		}
		if len(rec.parts) != len(want) {
			t.Fatalf("partes = %+v, esperado %+v", rec.parts, want)
		}
		for i, p := range rec.parts {
			w := want[i]
			if p.name != w.name || p.fileName != w.fileName || p.content != w.content {
				t.Errorf("parte %d = %+v, esperado %+v", i, p, w)
			}
			// Sem tipo pedido, cada biblioteca escolhe o seu para arquivo.
			if w.contentType != "" && p.contentType != w.contentType {
				t.Errorf("parte %d: tipo = %q, esperado %q", i, p.contentType, w.contentType)
			}
		}
	case BodyBinary:
		if got := string(rec.body); got != contentOf(req.Body.BinaryPath) {
			t.Errorf("corpo = %q, esperado o conteúdo do arquivo", got)
		}
	}
}
