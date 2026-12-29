package codegen

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// Testes adversariais de escape para cada alvo. Cada valor hostil termina com
// hostileMarker para detectar fechamento prematuro de literal; a verificação usa
// execução real, dublês ou parsers conforme disponível na máquina.

const hostileMarker = "ZZQ"

// maliciousValue não tem retorno de carro, que o cmd recusa (ver TestUnsupportedErrors).
const maliciousValue = `a'b"c\d $(id) ` + "`id`" + ` ${HOME} %s %d {{x}} */ ?> </script> \u000a \x41 \\ ;type=x @/etc/passwd <s !x #{z} {$y}` +
	"\n\tñ 😀 \u202E" + hostileMarker

// maliciousSingleLine é o que cabe num header: sem quebra de linha.
var maliciousSingleLine = strings.ReplaceAll(maliciousValue, "\n", " ")

// hostileFieldName é o maliciousValue como nome de campo de multipart: sem `=`,
// que o -F do curl lê como o fim do nome (o alvo recusa, ver TestUnsupportedErrors), e
// sem quebra de linha, que o mime/multipart do Go — o do Resqui — manda
// como %0A.
var hostileFieldName = strings.NewReplacer("=", "", "\n", " ").Replace(maliciousValue)

// hostileHeaderName é um nome de header válido (só caracteres de token) que um shell
// interpretaria.
const hostileHeaderName = "X-$HOME`id`'|&!#%^~*+."

// hostileFilePath e hostileBinaryPath são nomes de arquivo que o shell, o --form do
// curl e o item do HTTPie interpretariam. Sem barra invertida: no Windows ela
// é separador, e o nome do arquivo enviado seria outro.
const (
	hostileFilePath   = "dir com espaço/arq 'a' \"b\" $(id) `x` ;,=@ñ.txt"
	hostileBinaryPath = "dir com espaço/bin 'a' \"b\" $(id) `x`.bin"
)

var hostileFileContent = map[string]string{
	hostileFilePath:   "conteúdo do arquivo\n",
	hostileBinaryPath: "\x00\x01 binário\r\n",
}

// hostileCase é uma requisição de ataque e os alvos que podem recusá-la (com
// ErrUnsupported), sem que isso seja defeito.
type hostileCase struct {
	name      string
	req       Request
	mayReject []string
}

func hostileCases() []hostileCase {
	graphql, _ := json.Marshal(map[string]any{
		"query":     `query { a(x: "` + strings.ReplaceAll(maliciousSingleLine, `"`, `\"`) + `") }`,
		"variables": map[string]string{"v": maliciousValue},
	})
	return []hostileCase{
		{name: "raw", req: Request{
			Method: "PUT",
			URL:    "http://x.exemplo/p'$(id)`x`!;*/?q=" + url.QueryEscape(maliciousValue) + "&r='$HOME'",
			Headers: []Header{
				{Name: hostileHeaderName, Value: maliciousSingleLine},
				{Name: "X-Repetido", Value: "1"},
				{Name: "x-repetido", Value: "2"},
				{Name: "X-Vazio", Value: ""},
				{Name: "Content-Type", Value: "text/plain; charset=utf-8"},
			},
			Body: Body{Kind: BodyRaw, Raw: maliciousValue},
		}},
		{name: "urlencoded", req: Request{
			Method:  "POST",
			URL:     "http://x.exemplo/form",
			Headers: []Header{{Name: "X-H", Value: maliciousSingleLine}},
			Body: Body{Kind: BodyURLEncoded, Fields: []Field{
				{Name: maliciousValue, Value: maliciousValue},
				{Name: "a=b&c", Value: "1+2%3"},
				{Name: "", Value: "sem nome" + hostileMarker},
				{Name: "rep", Value: "1"},
				{Name: "rep", Value: "2"},
			}},
		}},
		{name: "multipart", req: Request{
			Method: "POST",
			URL:    "http://x.exemplo/up",
			Body: Body{Kind: BodyMultipart, Fields: []Field{
				{Name: hostileFieldName, Value: maliciousValue},
				{Name: "arroba", Value: "@/etc/passwd" + hostileMarker},
				{Name: "arquivo", IsFile: true, FilePath: hostileFilePath, ContentType: "text/plain"},
			}},
		}},
		{name: "multipart-tipado", req: Request{
			Method: "POST",
			URL:    "http://x.exemplo/up",
			Body: Body{Kind: BodyMultipart, Fields: []Field{
				{Name: "json", Value: `{"a":"b'c"}` + hostileMarker, ContentType: "application/json"},
			}},
		}, mayReject: []string{"php-curl", "httpie"}},
		{name: "binario", req: Request{
			Method:  "POST",
			URL:     "http://x.exemplo/bin",
			Headers: []Header{{Name: "Content-Type", Value: "application/octet-stream"}},
			Body:    Body{Kind: BodyBinary, BinaryPath: hostileBinaryPath},
		}},
		{name: "graphql", req: Request{
			Method:  "POST",
			URL:     "http://x.exemplo/graphql",
			Headers: []Header{{Name: "Content-Type", Value: "application/json"}},
			Body:    Body{Kind: BodyGraphQL, Raw: string(graphql)},
		}},
		{name: "purge", req: Request{
			Method:  "PURGE",
			URL:     "http://x.exemplo/cache?chave=" + url.QueryEscape(maliciousValue),
			Headers: []Header{{Name: "X-A", Value: "1"}, {Name: "X-A", Value: "2"}, {Name: "Accept", Value: "*/*"}},
		}},
	}
}

// generateHostile gera o código, aceitando a recusa só onde o caso a prevê.
func generateHostile(t *testing.T, target string, c hostileCase, opts Options) (string, bool) {
	t.Helper()
	out, err := Generate(target, c.req, opts)
	if err != nil {
		if strings.Contains(err.Error(), hostileMarker) {
			t.Fatalf("%s/%s: a mensagem de erro repete o valor", c.name, target)
		}
		if errors.Is(err, ErrUnsupported) && slices.Contains(c.mayReject, target) {
			return "", false
		}
		t.Fatalf("%s/%s: %v", c.name, target, err)
	}
	return out, true
}

// expectedHeaders são os headers que a requisição manda, na ordem: sem
// Content-Length e, no multipart, sem o Content-Type (o boundary é outro).
func expectedHeaders(req Request) []Header {
	var out []Header
	for _, h := range req.Headers {
		if strings.EqualFold(h.Name, "Content-Length") ||
			(strings.EqualFold(h.Name, "Content-Type") && req.Body.Kind == BodyMultipart) {
			continue
		}
		out = append(out, h)
	}
	return out
}

// TestHostileHTTP lê a mensagem com o net/http e compara headers (na ordem das
// linhas) e corpo byte a byte.
func TestHostileHTTP(t *testing.T) {
	for _, c := range hostileCases() {
		t.Run(c.name, func(t *testing.T) {
			out, _ := generateHostile(t, "http", c, Options{})
			r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(out)))
			if err != nil {
				t.Fatalf("http.ReadRequest: %v\n%s", err, out)
			}
			if r.Method != c.req.Method || r.Host != "x.exemplo" {
				t.Errorf("método %q, host %q", r.Method, r.Host)
			}
			u, _ := url.Parse(c.req.URL)
			if target, _ := url.Parse(r.RequestURI); target.Path != u.Path || target.Query().Encode() != u.Query().Encode() {
				t.Errorf("alvo = %q, esperado o caminho %q e a query %q", r.RequestURI, u.Path, u.RawQuery)
			}
			// As linhas de header na ordem em que estão no texto.
			var lines []Header
			head, _, _ := strings.Cut(out, "\r\n\r\n")
			for _, l := range strings.Split(head, "\r\n")[1:] {
				name, value, _ := strings.Cut(l, ": ")
				if name != "Host" && name != "Content-Length" && !(name == "Content-Type" && c.req.Body.Kind == BodyMultipart) {
					lines = append(lines, Header{name, value})
				}
			}
			want := expectedHeaders(c.req)
			if c.req.Body.Kind == BodyURLEncoded {
				want = append(want, Header{"Content-Type", formContentType})
			}
			if !slices.Equal(lines, want) {
				t.Errorf("headers =\n%q\nesperado\n%q", lines, want)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			switch c.req.Body.Kind {
			case BodyRaw, BodyGraphQL:
				if string(body) != c.req.Body.Raw {
					t.Errorf("corpo = %q", body)
				}
			case BodyURLEncoded:
				if got := queryPairs(t, string(body)); !slices.Equal(got, fieldsAsPairs(c.req.Body.Fields)) {
					t.Errorf("formulário = %q", got)
				}
			case BodyMultipart:
				_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
				if err != nil {
					t.Fatal(err)
				}
				mr := multipart.NewReader(strings.NewReader(out[strings.Index(out, "\r\n\r\n")+4:]), params["boundary"])
				for i, f := range c.req.Body.Fields {
					p, err := mr.NextRawPart()
					if err != nil {
						t.Fatalf("parte %d: %v", i, err)
					}
					value, _ := io.ReadAll(p)
					if p.FormName() != f.Name || p.Header.Get("Content-Type") != firstNonEmpty(f.ContentType, map[bool]string{true: "application/octet-stream"}[f.IsFile]) {
						t.Errorf("parte %d: nome %q, tipo %q", i, p.FormName(), p.Header.Get("Content-Type"))
					}
					if !f.IsFile && string(value) != f.Value {
						t.Errorf("parte %d: valor %q", i, value)
					}
					if f.IsFile && p.FileName() != baseName(f.FilePath) {
						t.Errorf("parte %d: arquivo %q", i, p.FileName())
					}
				}
			}
		})
	}
}

// TestHTTPRequestTargetEncodesUnsafeBytes: espaço, acento e aspas na
// query não podem ir crus para a linha de requisição, e o que já estava
// codificado fica igual.
func TestHTTPRequestTargetEncodesUnsafeBytes(t *testing.T) {
	out, err := Generate("http", Request{URL: `http://x/a b/çã?q=a b&r=çã&s="<x>"&t=%20&u=[0]`}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	line, _, _ := strings.Cut(out, "\r\n")
	if want := "GET /a%20b/%C3%A7%C3%A3?q=a%20b&r=%C3%A7%C3%A3&s=%22%3Cx%3E%22&t=%20&u=[0] HTTP/1.1"; line != want {
		t.Errorf("linha = %q\nesperado %q", line, want)
	}
	r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(out)))
	if err != nil {
		t.Fatal(err)
	}
	if q := r.URL.Query(); q.Get("q") != "a b" || q.Get("r") != "çã" || q.Get("s") != `"<x>"` || q.Get("t") != " " {
		t.Errorf("query lida = %v", q)
	}
}

// TestHTTPBoundaryWithSpaceIsQuoted: o boundary que veio no Content-Type
// é reaproveitado, entre aspas quando precisa; um inválido é trocado.
func TestHTTPBoundaryWithSpaceIsQuoted(t *testing.T) {
	for _, c := range []struct{ contentType, boundary string }{
		{`multipart/form-data; boundary="a b"`, "a b"},
		{`multipart/form-data; boundary="` + strings.Repeat("x", 71) + `"`, defaultBoundary},
		{`multipart/form-data; boundary="fim "`, defaultBoundary},
	} {
		req := Request{Method: "POST", URL: "http://x/", Headers: []Header{{Name: "Content-Type", Value: c.contentType}},
			Body: Body{Kind: BodyMultipart, Fields: []Field{{Name: "a", Value: "1"}}}}
		out, err := Generate("http", req, Options{})
		if err != nil {
			t.Fatal(err)
		}
		r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(out)))
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("%s: %v\n%s", c.contentType, err, out)
		}
		_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if params["boundary"] != c.boundary || r.FormValue("a") != "1" {
			t.Errorf("%s: boundary %q, a=%q", c.contentType, params["boundary"], r.FormValue("a"))
		}
	}
}

// queryPairs divide um formulário em pares, na ordem (url.ParseQuery
// perderia a ordem e juntaria os repetidos).
func queryPairs(t *testing.T, s string) []string {
	t.Helper()
	var out []string
	for pair := range strings.SplitSeq(s, "&") {
		k, v, _ := strings.Cut(pair, "=")
		k, err1 := url.QueryUnescape(k)
		v, err2 := url.QueryUnescape(v)
		if err1 != nil || err2 != nil {
			t.Fatalf("par inválido %q", pair)
		}
		out = append(out, k+"\x00"+v)
	}
	return out
}

func fieldsAsPairs(fields []Field) []string {
	var out []string
	for _, f := range fields {
		if !f.IsFile {
			out = append(out, f.Name+"\x00"+f.Value)
		}
	}
	return out
}

// bashArgv roda o comando no bash com o programa trocado por um printf e
// devolve os argumentos que o programa receberia.
func bashArgv(t *testing.T, cmdLine, program string) []string {
	t.Helper()
	rest, ok := strings.CutPrefix(cmdLine, program+" ")
	if !ok {
		t.Fatalf("o comando não começa com %s: %q", program, cmdLine)
	}
	out, err := exec.Command("bash", "-c", "printf '%s\\0' "+rest).Output()
	if err != nil {
		t.Fatalf("bash: %v", err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// cmdArgv passa o comando pelo simulador do cmd e pela regra do runtime do C
// (shell_test.go) e devolve os argumentos, sem o programa.
func cmdArgv(t *testing.T, cmdLine string) []string {
	t.Helper()
	args := parseWindowsArgv(simulateCmd(t, strings.TrimSuffix(cmdLine, "\n")))
	return args[1:]
}

// powerShellArgv divide uma linha de comando do PowerShell em argumentos:
// palavras soltas, literais de aspa simples ou dupla (lidos por parsePowerShellLiteral)
// e a crase no fim da linha, que emenda a seguinte.
func powerShellArgv(t *testing.T, cmdLine string) []string {
	t.Helper()
	r := []rune(strings.TrimSuffix(cmdLine, "\n"))
	isSingle := func(c rune) bool { return strings.ContainsRune("'‘’‚‛", c) }
	isDouble := func(c rune) bool { return strings.ContainsRune("\"“”„", c) }
	var args []string
	for i := 0; i < len(r); {
		switch {
		case r[i] == ' ' || r[i] == '\n':
			i++
			continue
		case r[i] == '`' && i+1 < len(r) && r[i+1] == '\n':
			i += 2
			continue
		}
		start := i
		switch {
		case isSingle(r[i]):
			for i++; ; i++ {
				if i >= len(r) {
					t.Fatalf("aspa simples sem fechar em %q", cmdLine)
				}
				if isSingle(r[i]) {
					if i+1 < len(r) && isSingle(r[i+1]) {
						i++
						continue
					}
					break
				}
			}
			i++
			args = append(args, parsePowerShellLiteral(t, string(r[start:i])))
		case isDouble(r[i]):
			for i++; ; i++ {
				if i >= len(r) {
					t.Fatalf("aspa dupla sem fechar em %q", cmdLine)
				}
				if r[i] == '`' {
					i++
					continue
				}
				if isDouble(r[i]) {
					break
				}
			}
			i++
			args = append(args, parsePowerShellLiteral(t, string(r[start:i])))
		default:
			for i < len(r) && r[i] != ' ' && r[i] != '\n' {
				if isSingle(r[i]) || isDouble(r[i]) || strings.ContainsRune("$`@(){};|&<>#", r[i]) {
					t.Fatalf("palavra solta com %q, que o PowerShell interpretaria, em %q", r[i], cmdLine)
				}
				i++
			}
			args = append(args, string(r[start:i]))
		}
		if i < len(r) && r[i] != ' ' && r[i] != '\n' {
			t.Fatalf("literal colado a outra coisa em %q", cmdLine)
		}
	}
	return args[1:]
}

// TestHostileShellsAgree: o mesmo comando, escrito para bash, cmd e
// PowerShell, entrega ao programa exatamente os mesmos argumentos.
func TestHostileShellsAgree(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash não está instalado")
	}
	for _, c := range hostileCases() {
		for _, target := range []string{"curl", "httpie"} {
			t.Run(c.name+"/"+target, func(t *testing.T) {
				bash, ok := generateHostile(t, target, c, Options{})
				if !ok {
					return
				}
				program := map[string]string{"curl": "curl", "httpie": "http"}[target]
				want := bashArgv(t, bash, program)
				cmd, _ := generateHostile(t, target, c, Options{Shell: ShellCmd})
				if got := cmdArgv(t, cmd); !slices.Equal(got, want) {
					t.Errorf("cmd:\n%q\nbash:\n%q", got, want)
				}
				ps, _ := generateHostile(t, target, c, Options{Shell: ShellPowerShell})
				if got := powerShellArgv(t, ps); !slices.Equal(got, want) {
					t.Errorf("powershell:\n%q\nbash:\n%q", got, want)
				}
			})
		}
	}
}

// startHostileServer sobe o servidor de teste e cria os arquivos dos casos.
func startHostileServer(t *testing.T) (string, *httptest.Server, func() receivedRequest) {
	t.Helper()
	dir, srv, last := setupExecution(t)
	for name, content := range hostileFileContent {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, srv, last
}

func hostileContentOf(path string) string { return hostileFileContent[path] }

// assertHostile compara o recebido com a requisição, inclusive o alvo da
// linha de requisição, que assertReceived não olha. Com exactURI, o alvo
// tem de chegar byte a byte; sem, basta valer o mesmo caminho e a mesma query
// — o fetch passa a URL pelo analisador do WHATWG, que codifica `'` e `!`.
func assertHostile(t *testing.T, req Request, rec receivedRequest, exactURI bool) {
	t.Helper()
	assertReceived(t, req, rec, hostileContentOf)
	u, _ := url.Parse(req.URL)
	if exactURI && rec.uri != u.RequestURI() {
		t.Errorf("alvo = %q, esperado %q", rec.uri, u.RequestURI())
	}
	if got, err := url.ParseRequestURI(rec.uri); err != nil || got.Path != u.Path || got.Query().Encode() != u.Query().Encode() {
		t.Errorf("alvo = %q, que não vale o caminho %q e a query %q", rec.uri, u.Path, u.RawQuery)
	}
	if req.Body.Kind == BodyURLEncoded {
		if got := queryPairs(t, string(rec.body)); !slices.Equal(got, fieldsAsPairs(req.Body.Fields)) {
			t.Errorf("formulário (na ordem) = %q", got)
		}
	}
}

func TestHostileCurlRunsInBash(t *testing.T) {
	requireTools(t, "bash", "curl")
	dir, srv, last := startHostileServer(t)
	for _, c := range hostileCases() {
		t.Run(c.name, func(t *testing.T) {
			req := pointToServer(t, c.req, srv)
			cmd, ok := generateHostile(t, "curl", hostileCase{name: c.name, req: req, mayReject: c.mayReject}, Options{})
			if !ok {
				return
			}
			runInDir(t, dir, "bash", "-c", strings.Replace(cmd, "curl", "curl --silent --show-error --output /dev/null", 1))
			assertHostile(t, asCurlNamesParts(req), last(), true)
		})
	}
}

// asCurlNamesParts devolve a requisição com os nomes de campo e de
// arquivo do multipart como o servidor de teste os lê quando quem manda é o
// curl. O curl escreve o Content-Disposition pela regra do HTML5 (aspa como
// %22, barra crua), e o mime do Go, ao ler, toma `\\` como escape; o Resqui
// (pelo mime/multipart do Go) escreve `\"` e `\\`. A diferença é do curl e
// não do comando gerado — que os argumentos chegam intactos ao curl é o que
// TestHostileShellsAgree e TestCommandInBashArrivesIntact provam.
func asCurlNamesParts(req Request) Request {
	if req.Body.Kind != BodyMultipart {
		return req
	}
	unescape := func(s string) string {
		s = strings.ReplaceAll(s, `"`, "%22")
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			if s[i] == '\\' && i+1 < len(s) && strings.IndexByte(`()<>@,;:\"/[]?=`, s[i+1]) >= 0 {
				i++
			}
			b.WriteByte(s[i])
		}
		return b.String()
	}
	fields := slices.Clone(req.Body.Fields)
	for i, f := range fields {
		fields[i].Name = unescape(f.Name)
		if f.IsFile {
			fields[i].FileName = unescape(firstNonEmpty(f.FileName, baseName(f.FilePath)))
		}
	}
	req.Body.Fields = fields
	return req
}

func TestHostileFetchRunsInNode(t *testing.T) {
	requireTools(t, "node")
	dir, srv, last := startHostileServer(t)
	for _, c := range hostileCases() {
		if c.req.Body.Kind == BodyMultipart || c.req.Body.Kind == BodyBinary {
			continue // no Node não há <input type="file">
		}
		t.Run(c.name, func(t *testing.T) {
			req := pointToServer(t, c.req, srv)
			code, _ := generateHostile(t, "javascript-fetch", hostileCase{req: req}, Options{})
			file := filepath.Join(dir, "fetch-"+c.name+".mjs")
			if err := os.WriteFile(file, []byte(code), 0o644); err != nil {
				t.Fatal(err)
			}
			runInDir(t, dir, "node", file)
			assertHostile(t, req, last(), false)
		})
	}
}

func TestHostileGoCompilesAndRuns(t *testing.T) {
	fset := token.NewFileSet()
	// Um importador só para todos os casos: ele guarda os pacotes já lidos.
	imp := importer.ForCompiler(fset, "source", nil)
	for _, c := range hostileCases() {
		t.Run(c.name, func(t *testing.T) {
			out, _ := generateHostile(t, "go", c, Options{})
			f, err := parser.ParseFile(fset, c.name+".go", out, 0)
			if err != nil {
				t.Fatalf("não é Go válido: %v\n%s", err, out)
			}
			if testing.Short() {
				return
			}
			conf := types.Config{Importer: imp}
			if _, err := conf.Check("main", fset, []*ast.File{f}, nil); err != nil {
				t.Fatalf("não compila: %v\n%s", err, out)
			}
		})
	}
	requireTools(t, "go")
	dir, srv, last := startHostileServer(t)
	for _, c := range hostileCases() {
		if c.name != "raw" && c.name != "multipart" && c.name != "binario" {
			continue // go run é lento; estes três passam por todos os escapes
		}
		t.Run("roda/"+c.name, func(t *testing.T) {
			req := pointToServer(t, c.req, srv)
			code, _ := generateHostile(t, "go", hostileCase{req: req}, Options{})
			file := filepath.Join(dir, "hostil-"+c.name+".go")
			if err := os.WriteFile(file, []byte(code), 0o644); err != nil {
				t.Fatal(err)
			}
			runInDir(t, dir, "go", "run", file)
			assertHostile(t, req, last(), true)
		})
	}
}

// asLatin1 escreve os bytes do UTF-8 de s como caracteres de mesmo número:
// é como o Node e o fetch guardam um valor de header escrito com `\xHH`.
func asLatin1(s string) string {
	r := make([]rune, len(s))
	for i := range len(s) {
		r[i] = rune(s[i])
	}
	return string(r)
}

// O dublê do Axios e do form-data anota a configuração recebida.
const (
	axiosStub = `module.exports = { request(config) {
  const d = config.data;
  let data = null;
  if (typeof d === "string") data = { raw: d };
  else if (d instanceof URLSearchParams) data = { form: [...d.entries()] };
  else if (d && d.__partes) data = { partes: d.__partes };
  else if (d && d.path) data = { arquivo: d.path };
  process.stdout.write(JSON.stringify({ method: config.method, url: config.url,
    headers: Object.entries(config.headers || {}), data }) + "\n");
  return Promise.resolve({ data: "" });
} };
`
	formDataStub = `module.exports = class FormData {
  constructor() { this.__partes = []; }
  append(nome, valor, op) {
    this.__partes.push([nome, typeof valor === "string" ? valor : { arquivo: valor.path }, op || {}]);
  }
  getHeaders() { return {}; }
};
`
)

// unmarshalFirstLine decodifica a primeira linha da saída do dublê.
func unmarshalFirstLine(t *testing.T, out []byte, v any) {
	t.Helper()
	line, _, _ := bytes.Cut(out, []byte("\n"))
	if err := json.Unmarshal(line, v); err != nil {
		t.Fatalf("saída do dublê: %v\n%s", err, out)
	}
}

func TestHostileAxiosWithStub(t *testing.T) {
	requireTools(t, "node")
	dir := t.TempDir()
	for name, content := range map[string]string{
		"node_modules/axios/index.js":     axiosStub,
		"node_modules/form-data/index.js": formDataStub,
	} {
		writeFile(t, dir, name, content)
	}
	for name, content := range hostileFileContent {
		writeFile(t, dir, name, content)
	}
	for _, c := range hostileCases() {
		t.Run(c.name, func(t *testing.T) {
			code, _ := generateHostile(t, "nodejs-axios", c, Options{})
			writeFile(t, dir, c.name+".js", code)
			cmd := exec.Command("node", c.name+".js")
			cmd.Dir = dir
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("node: %v\n%s", err, code)
			}
			var got struct {
				Method  string
				URL     string
				Headers [][2]string
				Data    *struct {
					Raw     *string
					Form    [][2]string
					Partes  [][3]json.RawMessage
					Arquivo *string
				}
			}
			unmarshalFirstLine(t, out, &got)
			if got.Method != strings.ToLower(c.req.Method) || got.URL != c.req.URL {
				t.Errorf("método %q, url %q", got.Method, got.URL)
			}
			var want [][2]string
			for _, h := range mergeDuplicateHeaders(expectedHeaders(c.req)) {
				want = append(want, [2]string{h.Name, asLatin1(h.Value)})
			}
			withoutCT := slices.DeleteFunc(slices.Clone(got.Headers), func(h [2]string) bool {
				return h[0] == "Content-Type" && !slices.ContainsFunc(c.req.Headers, func(r Header) bool { return r.Name == "Content-Type" })
			})
			if !slices.Equal(withoutCT, want) {
				t.Errorf("headers = %q\nesperado %q", withoutCT, want)
			}
			assertStubBody(t, c.req, got.Data != nil && got.Data.Raw != nil, func() string { return *got.Data.Raw },
				func() [][2]string { return got.Data.Form }, func() string { return *got.Data.Arquivo })
			if c.req.Body.Kind == BodyMultipart {
				if len(got.Data.Partes) != len(c.req.Body.Fields) {
					t.Fatalf("partes = %s", got.Data.Partes)
				}
				for i, f := range c.req.Body.Fields {
					var name string
					json.Unmarshal(got.Data.Partes[i][0], &name)
					var value any
					json.Unmarshal(got.Data.Partes[i][1], &value)
					wantValue := any(f.Value)
					if f.IsFile {
						wantValue = map[string]any{"arquivo": f.FilePath}
					}
					if name != f.Name || fmt.Sprint(value) != fmt.Sprint(wantValue) {
						t.Errorf("parte %d = %q %v", i, name, value)
					}
				}
			}
		})
	}
}

// assertStubBody confere o corpo que um dublê anotou: texto, formulário
// em pares ou caminho do arquivo.
func assertStubBody(t *testing.T, req Request, hasRaw bool, raw func() string, form func() [][2]string, file func() string) {
	t.Helper()
	switch req.Body.Kind {
	case BodyRaw, BodyGraphQL:
		if !hasRaw || raw() != req.Body.Raw {
			t.Errorf("corpo cru diferente")
		}
	case BodyURLEncoded:
		var got []string
		for _, p := range form() {
			got = append(got, p[0]+"\x00"+p[1])
		}
		if !slices.Equal(got, fieldsAsPairs(req.Body.Fields)) {
			t.Errorf("formulário = %q", got)
		}
	case BodyBinary:
		if file() != req.Body.BinaryPath {
			t.Errorf("arquivo = %q", file())
		}
	}
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// requestsStub imita a parte do Requests que o código usa e, como o
// http.client, codifica em Latin-1 um str de header ou de corpo: um valor
// fora dele, escrito como str, falha aqui como falharia lá.
const requestsStub = `import json, sys

def _bytes(v):
    if isinstance(v, bytes):
        return v.decode("utf-8")
    return v.encode("latin-1").decode("utf-8")

def request(method, url, headers=None, data=None, files=None, **kw):
    out = {"method": method, "url": url, "kw": sorted(kw),
           "headers": [[k, _bytes(v)] for k, v in (headers or {}).items()]}
    if isinstance(data, (bytes, str)):
        out["raw"] = _bytes(data)
    elif isinstance(data, list):
        out["form"] = [[k, v] for k, v in data]
    elif data is not None:
        out["arquivo"] = data.name
    if files is not None:
        partes = []
        for nome, t in files:
            conteudo = t[1]
            if hasattr(conteudo, "read"):
                conteudo = {"arquivo": conteudo.name}
            partes.append([nome, t[0], conteudo, t[2] if len(t) > 2 else ""])
        out["partes"] = partes
    sys.stdout.write(json.dumps(out) + "\n")
    class R:
        text = ""
    return R()
`

func TestHostilePythonWithStub(t *testing.T) {
	requireTools(t, "python3")
	dir := t.TempDir()
	writeFile(t, dir, "duble/requests.py", requestsStub)
	for name, content := range hostileFileContent {
		writeFile(t, dir, name, content)
	}
	for _, c := range hostileCases() {
		t.Run(c.name, func(t *testing.T) {
			code, _ := generateHostile(t, "python-requests", c, Options{})
			writeFile(t, dir, c.name+".py", code)
			cmd := exec.Command("python3", "-I", "-c",
				"import sys; sys.path.insert(0, 'duble'); exec(compile(open(sys.argv[1], encoding='utf-8').read(), sys.argv[1], 'exec'))",
				c.name+".py")
			cmd.Dir = dir
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("python3: %v\n%s\n%s", err, stderr.String(), code)
			}
			var got struct {
				Method  string
				URL     string
				Headers [][2]string
				Raw     *string
				Form    [][2]string
				Arquivo string
				Partes  [][4]any
			}
			unmarshalFirstLine(t, out, &got)
			if got.Method != c.req.Method || got.URL != c.req.URL {
				t.Errorf("método %q, url %q", got.Method, got.URL)
			}
			var want [][2]string
			for _, h := range mergeDuplicateHeaders(expectedHeaders(c.req)) {
				want = append(want, [2]string{h.Name, h.Value})
			}
			withoutCT := slices.DeleteFunc(slices.Clone(got.Headers), func(h [2]string) bool {
				return h[0] == "Content-Type" && !slices.ContainsFunc(c.req.Headers, func(r Header) bool { return r.Name == "Content-Type" })
			})
			if !slices.Equal(withoutCT, want) {
				t.Errorf("headers = %q\nesperado %q", withoutCT, want)
			}
			assertStubBody(t, c.req, got.Raw != nil, func() string { return *got.Raw },
				func() [][2]string { return got.Form }, func() string { return got.Arquivo })
			if c.req.Body.Kind == BodyMultipart {
				if len(got.Partes) != len(c.req.Body.Fields) {
					t.Fatalf("partes = %v", got.Partes)
				}
				for i, f := range c.req.Body.Fields {
					p := got.Partes[i]
					wantValue, fileName := any(f.Value), any(nil)
					if f.IsFile {
						wantValue, fileName = map[string]any{"arquivo": f.FilePath}, f.FileName
						if fileName == "" {
							fileName = baseName(f.FilePath)
						}
					}
					if p[0] != f.Name || fmt.Sprint(p[1]) != fmt.Sprint(fileName) || fmt.Sprint(p[2]) != fmt.Sprint(wantValue) || p[3] != f.ContentType {
						t.Errorf("parte %d = %v", i, p)
					}
				}
			}
		})
	}
}

// okHttpStub imita a API do OkHttp que o código usa e anota cada valor, em
// hexadecimal do UTF-8. Compilar o trecho gerado contra ele prova que o Java
// é válido e que cada literal chega ao método certo com o valor certo.
const okHttpStub = `import java.io.File;
import java.util.*;
import java.util.concurrent.TimeUnit;

public class Gerado {
  static List<String> registro = new ArrayList<>();
  static void anotar(String... partes) {
    StringBuilder b = new StringBuilder();
    for (String p : partes) {
      if (b.length() > 0) b.append(' ');
      if (p == null) { b.append('-'); continue; }
      b.append('x');
      for (byte x : p.getBytes(java.nio.charset.StandardCharsets.UTF_8)) b.append(String.format("%02x", x));
    }
    registro.add(b.toString());
  }
  enum Protocol { HTTP_1_1, H2_PRIOR_KNOWLEDGE }
  static class MediaType { String t; static MediaType parse(String t) { MediaType m = new MediaType(); m.t = t; return m; } }
  static String tipo(MediaType m) { return m == null ? null : m.t; }
  static class RequestBody {
    static RequestBody create(String s, MediaType m) { anotar("corpo", s, tipo(m)); return new RequestBody(); }
    static RequestBody create(File f, MediaType m) { anotar("arquivo", f.getPath(), tipo(m)); return new RequestBody(); }
    static RequestBody create(byte[] b, MediaType m) { anotar("vazio"); return new RequestBody(); }
  }
  static class FormBody { static class Builder {
    Builder add(String n, String v) { anotar("campo", n, v); return this; }
    RequestBody build() { return new RequestBody(); }
  } }
  static class MultipartBody {
    static final MediaType FORM = MediaType.parse("multipart/form-data");
    static class Builder {
      Builder setType(MediaType m) { return this; }
      Builder addFormDataPart(String n, String v) { anotar("parte", n, v); return this; }
      Builder addFormDataPart(String n, String arquivo, RequestBody b) { anotar("parte-corpo", n, arquivo); return this; }
      RequestBody build() { return new RequestBody(); }
    }
  }
  static class Request { static class Builder {
    Builder url(String u) { anotar("url", u); return this; }
    Builder method(String m, RequestBody b) { anotar("metodo", m); return this; }
    Builder addHeader(String n, String v) { anotar("header", n, v); return this; }
    Request build() { return new Request(); }
  } }
  static class Response { Response body() { return this; } String string() { return ""; } }
  static class Call { Response execute() { return new Response(); } }
  static class OkHttpClient {
    OkHttpClient newBuilder() { return this; }
    OkHttpClient followRedirects(boolean b) { return this; }
    OkHttpClient followSslRedirects(boolean b) { return this; }
    OkHttpClient callTimeout(long n, TimeUnit u) { return this; }
    OkHttpClient protocols(List<Protocol> p) { return this; }
    OkHttpClient build() { return this; }
    Call newCall(Request r) { return new Call(); }
  }
`

func javaRecord(parts ...string) string {
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString("x" + hex.EncodeToString([]byte(p)))
	}
	return b.String()
}

// TestHostileJavaWithStub compila todos os casos num programa só (cada um num
// método) e confere, na ordem, as anotações que importam.
func TestHostileJavaWithStub(t *testing.T) {
	requireTools(t, "java")
	var program strings.Builder
	program.WriteString(okHttpStub)
	var expectedAll [][]string
	cases := hostileCases()
	for i, c := range cases {
		code, _ := generateHostile(t, "java-okhttp", c, Options{})
		fmt.Fprintf(&program, "  static void caso%d() throws Exception {\n%s  }\n", i, code)

		req := c.req
		want := []string{"MARCO " + c.name}
		switch req.Body.Kind {
		case BodyRaw, BodyGraphQL:
			ct, _ := headerValue(req.Headers, "Content-Type")
			want = append(want, javaRecord("corpo", req.Body.Raw, ct))
		case BodyURLEncoded:
			for _, f := range req.Body.Fields {
				want = append(want, javaRecord("campo", f.Name, f.Value))
			}
		case BodyMultipart:
			for _, f := range req.Body.Fields {
				switch {
				case f.IsFile:
					want = append(want, javaRecord("arquivo", f.FilePath, firstNonEmpty(f.ContentType, "application/octet-stream")),
						javaRecord("parte-corpo", f.Name, baseName(f.FilePath)))
				case f.ContentType != "":
					want = append(want, javaRecord("corpo", f.Value, f.ContentType), javaRecord("parte-corpo", f.Name)+" -")
				default:
					want = append(want, javaRecord("parte", f.Name, f.Value))
				}
			}
		case BodyBinary:
			ct, _ := headerValue(req.Headers, "Content-Type")
			want = append(want, javaRecord("arquivo", req.Body.BinaryPath, ct))
		}
		want = append(want, javaRecord("url", req.URL), javaRecord("metodo", req.Method))
		for _, h := range expectedHeaders(req) {
			if req.Body.Kind != BodyNone && strings.EqualFold(h.Name, "Content-Type") {
				continue
			}
			want = append(want, javaRecord("header", h.Name, h.Value))
		}
		expectedAll = append(expectedAll, want)
	}
	program.WriteString("  public static void main(String[] a) throws Exception {\n")
	for i, c := range cases {
		fmt.Fprintf(&program, "    registro.add(%q);\n    caso%d();\n", "MARCO "+c.name, i)
	}
	program.WriteString("    for (String r : registro) System.out.println(r);\n  }\n}\n")

	dir := t.TempDir()
	writeFile(t, dir, "Gerado.java", program.String())
	cmd := exec.Command("java", "Gerado.java")
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if strings.Contains(stderr.String(), "Unable to locate a Java Runtime") {
			t.Skip("java não está instalado")
		}
		t.Fatalf("java: %v\n%s", err, stderr.String())
	}
	var lines []string
	for l := range strings.SplitSeq(string(out), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	// Cada caso: as anotações esperadas aparecem, nesta ordem, entre o seu
	// marco e o próximo.
	for i, want := range expectedAll {
		start := slices.Index(lines, want[0])
		end := len(lines)
		if i+1 < len(expectedAll) {
			end = slices.Index(lines, expectedAll[i+1][0])
		}
		if start < 0 || end < start {
			t.Fatalf("marco de %s não encontrado", cases[i].name)
		}
		slice := lines[start+1 : end]
		j := 0
		for _, w := range want[1:] {
			for j < len(slice) && slice[j] != w {
				j++
			}
			if j == len(slice) {
				t.Errorf("%s: faltou a anotação %q em %q", cases[i].name, w, slice)
				break
			}
		}
	}
}

// extractLiterals percorre o código e devolve os literais de string — lidos pela
// regra da linguagem e já juntados quando estão concatenados com op — e o
// código que sobra fora deles.
func extractLiterals(t *testing.T, code, quotes, op string, parse func(*testing.T, string) string) ([]string, string) {
	t.Helper()
	var values []string
	var outside strings.Builder
	concat := false
	for i := 0; i < len(code); {
		if strings.IndexByte(quotes, code[i]) < 0 {
			outside.WriteByte(code[i])
			i++
			continue
		}
		j := i + 1
		for ; j < len(code) && code[j] != code[i]; j++ {
			if code[j] == '\\' {
				j++
			}
		}
		if j >= len(code) {
			t.Fatalf("literal sem fechar a partir de %q", code[i:min(i+40, len(code))])
		}
		value := parse(t, code[i:j+1])
		if concat {
			values[len(values)-1] += value
		} else {
			values = append(values, value)
		}
		i = j + 1
		// O que vem até o próximo literal é só o operador? Então ele continua
		// este.
		rest := strings.TrimLeft(code[i:], " \t\n")
		concat = strings.HasPrefix(rest, op) && strings.IndexByte(quotes, strings.TrimLeft(rest[len(op):], " \t\n")[0]) >= 0
	}
	return values, outside.String()
}

// requiredLiteralValues são os textos que precisam aparecer, cada um
// inteiro, num literal do código gerado.
func requiredLiteralValues(req Request, header func(Header) string) []string {
	var out []string
	for _, h := range expectedHeaders(req) {
		if req.Body.Kind != BodyNone && strings.EqualFold(h.Name, "Content-Type") {
			continue
		}
		out = append(out, header(h))
	}
	switch req.Body.Kind {
	case BodyRaw, BodyGraphQL:
		out = append(out, req.Body.Raw)
	case BodyMultipart:
		for _, f := range req.Body.Fields {
			if f.IsFile {
				out = append(out, f.Name, f.FilePath)
			} else {
				out = append(out, f.Name, f.Value)
			}
		}
	case BodyBinary:
		out = append(out, req.Body.BinaryPath)
	}
	return append(out, req.URL, req.Method)
}

// TestHostileCSharpAndPHP: sem interpretador na máquina, o código de C# e de PHP
// é lido por leitores feitos da especificação (literals_test.go). Nenhum
// pedaço de valor pode sobrar fora de um literal, e cada valor tem de estar
// inteiro num deles.
func TestHostileCSharpAndPHP(t *testing.T) {
	for _, c := range hostileCases() {
		t.Run(c.name+"/csharp", func(t *testing.T) {
			out, _ := generateHostile(t, "csharp-httpclient", c, Options{})
			values, outside := extractLiterals(t, out, `"`, "+", parseCSharpLiteral)
			if strings.Contains(outside, hostileMarker) {
				t.Fatalf("um valor escapou do literal:\n%s", out)
			}
			want := requiredLiteralValues(c.req, func(h Header) string { return h.Value })
			if c.req.Body.Kind == BodyURLEncoded {
				for _, f := range c.req.Body.Fields {
					want = append(want, f.Name, f.Value)
				}
			}
			for _, w := range want {
				if !slices.Contains(values, w) {
					t.Errorf("nenhum literal vale %q", w)
				}
			}
		})
		t.Run(c.name+"/php", func(t *testing.T) {
			out, ok := generateHostile(t, "php-curl", c, Options{})
			if !ok {
				return
			}
			values, outside := extractLiterals(t, out, `"'`, ".", parsePHPLiteral)
			if strings.Contains(outside, hostileMarker) {
				t.Fatalf("um valor escapou do literal:\n%s", out)
			}
			for _, w := range requiredLiteralValues(c.req, func(h Header) string {
				if h.Value == "" {
					return h.Name + ";"
				}
				return h.Name + ": " + h.Value
			}) {
				if !slices.Contains(values, w) {
					t.Errorf("nenhum literal vale %q", w)
				}
			}
			if c.req.Body.Kind == BodyURLEncoded && !slices.ContainsFunc(values, func(v string) bool {
				return strings.Contains(v, "&") && slices.Equal(queryPairs(t, v), fieldsAsPairs(c.req.Body.Fields))
			}) {
				t.Error("nenhum literal é o formulário, na ordem")
			}
		})
	}
}

// parseHTTPieItem separa um item do HTTPie como o tokenize e o __call__ de
// httpie/cli/argtypes.py (HTTPie 3): `\` antes de um caractere de separador o
// torna literal; antes de qualquer outro, fica com ele; o separador é o
// primeiro que aparece fora de escape, e o mais longo dentre os que começam
// na mesma posição.
func parseHTTPieItem(t *testing.T, s string) (key, sep, value string) {
	t.Helper()
	type chunk struct {
		text    string
		escaped bool
	}
	chunks := []chunk{{}}
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			switch {
			case i+1 < len(s) && strings.IndexByte(httpieSeparators, s[i+1]) >= 0:
				chunks = append(chunks, chunk{s[i+1 : i+2], true}, chunk{})
				i++
			case i+1 < len(s):
				chunks[len(chunks)-1].text += s[i : i+2]
				i++
			default:
				chunks[len(chunks)-1].text += `\`
			}
			continue
		}
		chunks[len(chunks)-1].text += s[i : i+1]
	}
	join := func(ps []chunk) string {
		var b strings.Builder
		for _, p := range ps {
			b.WriteString(p.text)
		}
		return b.String()
	}
	separators := []string{":", ";", "=", "@", "==", ":=", "=@", ":@", ":=@", "==@"}
	for i, p := range chunks {
		if p.escaped {
			continue
		}
		pos := -1
		for _, sp := range separators {
			if k := strings.Index(p.text, sp); k >= 0 && (pos < 0 || k < pos || (k == pos && len(sp) > len(sep))) {
				pos, sep = k, sp
			}
		}
		if pos >= 0 {
			return join(chunks[:i]) + p.text[:pos], sep, p.text[pos+len(sep):] + join(chunks[i+1:])
		}
	}
	t.Fatalf("item sem separador: %q", s)
	return
}

// TestHostileHTTPie lê os argumentos do comando (pelo bash) como o HTTPie os
// leria e confere método, URL, headers, campos e corpo.
func TestHostileHTTPie(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash não está instalado")
	}
	for _, c := range hostileCases() {
		t.Run(c.name, func(t *testing.T) {
			out, ok := generateHostile(t, "httpie", c, Options{})
			if !ok {
				return
			}
			args := bashArgv(t, out, "http")
			var raw *string
			for len(args) > 0 && strings.HasPrefix(args[0], "--") {
				if v, ok := strings.CutPrefix(args[0], "--raw="); ok {
					raw = &v
				}
				args = args[1:]
			}
			if len(args) < 2 || args[0] != c.req.Method || args[1] != c.req.URL {
				t.Fatalf("método e URL: %q", args)
			}
			var headers []Header
			var fields []string
			var files []string
			for _, item := range args[2:] {
				key, sep, value := parseHTTPieItem(t, item)
				switch sep {
				case ":":
					headers = append(headers, Header{key, value})
				case ";":
					if value != "" {
						t.Errorf("header vazio com valor: %q", item)
					}
					headers = append(headers, Header{key, ""})
				case "=":
					fields = append(fields, key+"\x00"+value)
				case "@":
					files = append(files, key+"\x00"+value)
				default:
					t.Errorf("o item %q foi lido com o separador %q", item, sep)
				}
			}
			// O Content-Type que o gerador acrescenta (porque o HTTPie
			// poria outro) não está nos headers pedidos.
			if !slices.ContainsFunc(c.req.Headers, func(h Header) bool { return h.Name == "Content-Type" }) {
				headers = slices.DeleteFunc(headers, func(h Header) bool { return h.Name == "Content-Type" })
			}
			if want := expectedHeaders(c.req); !slices.Equal(headers, want) {
				t.Errorf("headers = %q\nesperado %q", headers, want)
			}
			switch c.req.Body.Kind {
			case BodyRaw, BodyGraphQL:
				if raw == nil || *raw != c.req.Body.Raw {
					t.Errorf("--raw diferente")
				}
			case BodyURLEncoded:
				if !slices.Equal(fields, fieldsAsPairs(c.req.Body.Fields)) {
					t.Errorf("campos = %q", fields)
				}
			case BodyMultipart:
				var wantFiles []string
				for _, f := range c.req.Body.Fields {
					if f.IsFile {
						wantFiles = append(wantFiles, f.Name+"\x00"+f.FilePath+map[bool]string{true: ";type=" + f.ContentType}[f.ContentType != ""])
					}
				}
				if !slices.Equal(fields, fieldsAsPairs(c.req.Body.Fields)) || !slices.Equal(files, wantFiles) {
					t.Errorf("campos = %q, arquivos = %q", fields, files)
				}
			case BodyBinary:
				if !slices.Equal(files, []string{"\x00" + c.req.Body.BinaryPath}) {
					t.Errorf("arquivo = %q", files)
				}
			}
		})
	}
}

// TestHTTPieBackslash: a barra do texto vai crua (o HTTPie não a trata
// como escape de si mesma), e a barra que o HTTPie juntaria ao escape de um
// separador é recusada.
func TestHTTPieBackslash(t *testing.T) {
	req := Request{URL: "http://x/", Headers: []Header{{Name: "X", Value: `C:\pasta\arq`}}}
	out, err := Generate("httpie", req, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `'X:C\:\pasta\arq'`) {
		t.Errorf("saída = %s", out)
	}
	for _, value := range []string{`a\=b`, `a\:b`, `a\@`, `a\;`} {
		req := Request{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyURLEncoded, Fields: []Field{{Name: "n", Value: value}}}}
		if _, err := Generate("httpie", req, Options{}); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%q: erro = %v, esperava ErrUnsupported", value, err)
		}
	}
	// A barra no fim do nome encostaria no separador.
	req = Request{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyURLEncoded, Fields: []Field{{Name: `n\`, Value: "v"}}}}
	if _, err := Generate("httpie", req, Options{}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("barra no fim do nome: erro = %v", err)
	}
}

// TestHTTPieBodyStartingWithDash: o corpo vai em `--raw=...`, numa palavra
// só, e não é lido como outra opção.
func TestHTTPieBodyStartingWithDash(t *testing.T) {
	out, err := Generate("httpie", Request{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyRaw, Raw: "--verify=no", ContentType: "text/plain"}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "http '--raw=--verify=no' POST") {
		t.Errorf("saída = %s", out)
	}
	if _, err := Generate("httpie", Request{Method: "M-SEARCH", URL: "http://x/"}, Options{}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("método com hífen: erro = %v", err)
	}
}

// TestCurlFileNamedDash: `@-` é a entrada padrão no curl; um arquivo
// chamado `-` vai como `./-`.
func TestCurlFileNamedDash(t *testing.T) {
	for _, req := range []Request{
		{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyBinary, BinaryPath: "-"}},
		{Method: "POST", URL: "http://x/", Body: Body{Kind: BodyMultipart, Fields: []Field{{Name: "f", IsFile: true, FilePath: "-"}}}},
	} {
		out, err := Generate("curl", req, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "@-") || !strings.Contains(out, "@./-") {
			t.Errorf("saída = %s", out)
		}
	}
}

// TestEmptyRawIsNotBody: o modo raw vazio é corpo nenhum — o GET comum
// não é recusado pelo OkHttp nem pelo fetch, e o curl não ganha --request.
func TestEmptyRawIsNotBody(t *testing.T) {
	req := Request{Method: "GET", URL: "http://x/", Body: Body{Kind: BodyRaw, ContentType: "application/json"}}
	for _, target := range Targets() {
		out, err := Generate(target.ID, req, Options{})
		if err != nil {
			t.Errorf("%s: %v", target.ID, err)
		}
		if target.ID == "curl" && strings.Contains(out, "--request") {
			t.Errorf("curl: %s", out)
		}
	}
}

// TestContentTypeWithoutBody: sem corpo, o Content-Type pedido não some calado.
func TestContentTypeWithoutBody(t *testing.T) {
	req := Request{Method: "GET", URL: "http://x/", Headers: []Header{{Name: "Content-Type", Value: "application/json"}}}
	java, err := Generate("java-okhttp", req, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(java, `.addHeader("Content-Type", "application/json")`) {
		t.Errorf("java:\n%s", java)
	}
	cs, err := Generate("csharp-httpclient", req, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cs, "// O HttpClient só manda Content-Type junto de um corpo.") {
		t.Errorf("c#:\n%s", cs)
	}
}

// TestHeaderWithControlChar: além da quebra de linha, os outros
// controles (menos o tab) são recusados — o net/http do Resqui não os manda.
func TestHeaderWithControlChar(t *testing.T) {
	for _, v := range []string{"a\x01b", "a\x7fb", "a\x1bb"} {
		if _, err := Generate("curl", Request{URL: "http://x/", Headers: []Header{{Name: "X", Value: v}}}, Options{}); err == nil {
			t.Errorf("%q: esperava erro", v)
		}
	}
	if _, err := Generate("curl", Request{URL: "http://x/", Headers: []Header{{Name: "X", Value: "a\tb"}}}, Options{}); err != nil {
		t.Errorf("tab: %v", err)
	}
}

// TestFetchRejectsForbiddenMethods: CONNECT, TRACE e TRACK o fetch não manda.
func TestFetchRejectsForbiddenMethods(t *testing.T) {
	for _, m := range []string{"CONNECT", "TRACE", "TRACK"} {
		if _, err := Generate("javascript-fetch", Request{Method: m, URL: "http://x/"}, Options{}); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: erro = %v", m, err)
		}
	}
}

// TestNonASCIIHeaderValue: JavaScript e Python mandam os bytes do UTF-8,
// e o literal continua sendo lido como o valor certo.
func TestNonASCIIHeaderValue(t *testing.T) {
	if got := jsHeaderValue(`São "P" 😀`); got != `'S\xC3\xA3o "P" \xF0\x9F\x98\x80'` {
		t.Errorf("js = %s", got)
	}
	if got := pyHeaderValue("São"); got != `"São".encode("utf-8")` {
		t.Errorf("py = %s", got)
	}
	if got := jsHeaderValue("ascii"); got != `"ascii"` {
		t.Errorf("js ascii = %s", got)
	}
	if !utf8.ValidString(jsHeaderValue("\u202E")) {
		t.Error("UTF-8 inválido")
	}
}
