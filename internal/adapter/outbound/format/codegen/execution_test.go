package codegen

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Os testes deste arquivo rodam o código gerado de verdade — o comando curl
// no bash, o fetch no Node, o programa Go com `go run` — contra um servidor
// local, e conferem que chegou o que a requisição pedia. É a prova que os
// arquivos-ouro não dão: um escape errado num lugar que ninguém olhou.
// Pulam quando o programa não está instalado, e no modo -short.

// testFiles são os arquivos que os casos citam, com o conteúdo que o
// servidor tem de receber.
var testFiles = map[string]string{
	"fotos/minha foto.png": "\x89PNG conteúdo da foto",
	"relatorio.pdf":        "%PDF relatório",
	"dados.bin":            "\x00\x01\x02 binário\r\n",
	"c.txt":                "texto c",
	"d.png":                "imagem d",
}

// setupExecution cria os arquivos num diretório temporário e sobe o
// servidor que anota a última requisição recebida.
func setupExecution(t *testing.T) (dir string, srv *httptest.Server, last func() receivedRequest) {
	t.Helper()
	dir = t.TempDir()
	for name, content := range testFiles {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	received := make(chan receivedRequest, 1)
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := captureRequest(t, r)
		select {
		case received <- rec:
		default:
		}
		w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	last = func() receivedRequest {
		select {
		case rec := <-received:
			return rec
		case <-time.After(10 * time.Second):
			t.Fatal("o servidor não recebeu nada")
			return receivedRequest{}
		}
	}
	return dir, srv, last
}

// pointToServer troca o servidor da URL pelo de teste, mantendo caminho e query.
func pointToServer(t *testing.T, req Request, srv *httptest.Server) Request {
	t.Helper()
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatal(err)
	}
	req.URL = srv.URL + u.RequestURI()
	return req
}

func testFileContent(path string) string { return testFiles[path] }

// runnableCases são os casos que fazem sentido contra um servidor HTTP/1.1
// local (o caso "opcoes" pede HTTP/2 sem TLS, e o "http3" pede QUIC).
func runnableCases() []testCase {
	var out []testCase
	for _, c := range sampleCases() {
		if c.name != "opcoes" && c.name != "http11" && c.name != "http3" {
			out = append(out, c)
		}
	}
	return out
}

func requireTools(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("roda programas externos")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s não está instalado", tool)
		}
	}
}

func runInDir(t *testing.T, dir, program string, args ...string) {
	t.Helper()
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", program, err, out)
	}
}

func TestGeneratedCurlRunsInBash(t *testing.T) {
	requireTools(t, "bash", "curl")
	dir, srv, last := setupExecution(t)
	// O caso "tudo" tem campo de texto com tipo próprio, que vai num --form
	// com o valor entre aspas, e um valor hostil num --form-string.
	for _, c := range append(runnableCases(), fullCase()) {
		t.Run(c.name, func(t *testing.T) {
			req := pointToServer(t, c.req, srv)
			cmd, err := Generate("curl", req, c.opts)
			if err != nil {
				t.Fatal(err)
			}
			runInDir(t, dir, "bash", "-c", strings.Replace(cmd, "curl", "curl --silent --show-error --output /dev/null", 1))
			assertReceived(t, req, last(), testFileContent)
		})
	}
}

func TestGeneratedFetchRunsInNode(t *testing.T) {
	requireTools(t, "node")
	dir, srv, last := setupExecution(t)
	for _, c := range runnableCases() {
		// No Node não há <input type="file">, e o fetch não deixa mudar o Host.
		if c.req.Body.Kind == BodyMultipart || c.req.Body.Kind == BodyBinary || c.name == "get-com-corpo" {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			req := pointToServer(t, c.req, srv)
			code, err := Generate("javascript-fetch", req, c.opts)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, c.name+".mjs")
			if err := os.WriteFile(file, []byte(code), 0o644); err != nil {
				t.Fatal(err)
			}
			runInDir(t, dir, "node", file)
			rec := last()
			if c.name == "raw-sem-tipo" {
				// O fetch põe text/plain num corpo de texto sem tipo, e não
				// há como pedir que não ponha.
				rec.headers.Del("Content-Type")
			}
			// O valor de header fora do ASCII (o "çã" de raw-hostil) tem de
			// chegar em UTF-8, como o Resqui manda: é o que jsHeaderValue
			// garante, escrevendo os bytes.
			assertReceived(t, req, rec, testFileContent)
		})
	}
}

func TestGeneratedGoRuns(t *testing.T) {
	requireTools(t, "go")
	dir, srv, last := setupExecution(t)
	for _, name := range []string{"raw-hostil", "urlencoded", "multipart", "binario"} {
		c := findCase(t, name)
		t.Run(name, func(t *testing.T) {
			req := pointToServer(t, c.req, srv)
			code, err := Generate("go", req, c.opts)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, name+".go")
			if err := os.WriteFile(file, []byte(code), 0o644); err != nil {
				t.Fatal(err)
			}
			runInDir(t, dir, "go", "run", file)
			assertReceived(t, req, last(), testFileContent)
		})
	}
	t.Run("tudo", func(t *testing.T) {
		c := fullCase()
		c.opts.SkipTLSVerify, c.opts.HTTPVersion = false, ""
		req := pointToServer(t, c.req, srv)
		code, err := Generate("go", req, c.opts)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "tudo.go")
		if err := os.WriteFile(file, []byte(code), 0o644); err != nil {
			t.Fatal(err)
		}
		runInDir(t, dir, "go", "run", file)
		assertReceived(t, req, last(), testFileContent)
	})
}
