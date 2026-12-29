package codegen

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

// updateGolden reescreve os arquivos-ouro: `go test ./internal/codegen -update`.
// Depois de rodar, leia o diff — o arquivo-ouro só vale se alguém conferiu.
var updateGolden = flag.Bool("update", false, "reescreve os arquivos-ouro de testdata")

// hostileValue junta, num valor só, o que costuma quebrar um escape: as duas aspas,
// barra invertida, cifrão e crase (que o shell expandiria), quebra de linha,
// tab, retorno de carro, acento, emoji e um caractere de direção do Unicode
// (que esconde texto no editor).
const hostileValue = "a'b\"c\\d $HOME `id` $(id) !x\nlinha 2\tcol\r\nçã 😀 \u202Efim"

// testCase é uma requisição de exemplo, usada nos arquivos-ouro e nos testes que
// rodam o código gerado de verdade.
type testCase struct {
	name string
	req  Request
	opts Options
}

// sampleCases cobre cada tipo de corpo e as opções de execução.
func sampleCases() []testCase {
	return []testCase{
		{name: "get-simples", req: Request{
			Method: "GET",
			URL:    "https://api.exemplo.com/v1/itens?busca=a%20b&pagina=2",
			Headers: []Header{
				{Name: "Accept", Value: "application/json"},
				{Name: "Authorization", Value: "Bearer abc.def"},
			},
		}},
		{name: "head", req: Request{Method: "HEAD", URL: "https://api.exemplo.com/saude"}},
		{name: "raw-json", req: Request{
			Method: "POST",
			URL:    "https://api.exemplo.com/v1/itens",
			Headers: []Header{
				{Name: "Content-Type", Value: "application/json"},
				{Name: "X-Repetido", Value: "um"},
				{Name: "X-Repetido", Value: "dois"},
				{Name: "X-Vazio", Value: ""},
			},
			Body: Body{Kind: BodyRaw, Raw: "{\n  \"nome\": \"Zé\",\n  \"ativo\": true\n}"},
		}},
		{name: "raw-hostil", req: Request{
			Method:  "PUT",
			URL:     "https://api.exemplo.com/v1/itens/1?x='y'",
			Headers: []Header{{Name: "X-Hostil", Value: "a'b\"c\\d $HOME `id` çã"}},
			Body:    Body{Kind: BodyRaw, Raw: hostileValue, ContentType: "text/plain"},
		}},
		{name: "raw-sem-tipo", req: Request{
			Method: "PATCH",
			URL:    "https://api.exemplo.com/v1/itens/1",
			Body:   Body{Kind: BodyRaw, Raw: "@arquivo-que-nao-deve-ser-lido"},
		}},
		{name: "get-com-corpo", req: Request{
			Method:  "GET",
			URL:     "https://busca.exemplo.com/_search",
			Headers: []Header{{Name: "Content-Type", Value: "application/json"}},
			Body:    Body{Kind: BodyRaw, Raw: `{"query":{"match_all":{}}}`},
		}},
		{name: "urlencoded", req: Request{
			Method: "POST",
			URL:    "https://api.exemplo.com/login",
			Body: Body{Kind: BodyURLEncoded, Fields: []Field{
				{Name: "usuario", Value: "ana@exemplo.com"},
				{Name: "a b&c=d", Value: "1 2&3=4+5"},
				{Name: "usuario", Value: "repetido"},
				{Name: "ignorado", IsFile: true, FilePath: "x.bin"},
			}},
		}},
		{name: "multipart", req: Request{
			Method:  "POST",
			URL:     "https://api.exemplo.com/upload",
			Headers: []Header{{Name: "Content-Type", Value: "multipart/form-data; boundary=x"}},
			Body: Body{Kind: BodyMultipart, Fields: []Field{
				{Name: "descricao", Value: "@/etc/passwd"},
				{Name: "outro", Value: "<arquivo;type=text/html"},
				{Name: "foto", IsFile: true, FilePath: "fotos/minha foto.png", ContentType: "image/png"},
				{Name: "anexo", IsFile: true, FilePath: "relatorio.pdf", FileName: "final.pdf"},
			}},
		}},
		{name: "binario", req: Request{
			Method:  "PUT",
			URL:     "https://api.exemplo.com/arquivos/1",
			Headers: []Header{{Name: "Content-Type", Value: "application/octet-stream"}},
			Body:    Body{Kind: BodyBinary, BinaryPath: "dados.bin"},
		}},
		{name: "graphql", req: Request{
			Method: "POST",
			URL:    "https://api.exemplo.com/graphql",
			Body:   Body{Kind: BodyGraphQL, Raw: `{"query":"query { usuario(id: \"1\") { nome } }","variables":{}}`},
		}},
		{name: "opcoes", req: Request{
			Method:  "DELETE",
			URL:     "http://localhost:8080/v1/itens/1",
			Headers: []Header{{Name: "Host", Value: "api.interna"}},
		}, opts: Options{TimeoutSeconds: 30, FollowRedirects: true, SkipTLSVerify: true, HTTPVersion: HTTPVersion2}},
		{name: "http11", req: Request{Method: "GET", URL: "https://api.exemplo.com/"},
			opts: Options{HTTPVersion: HTTPVersion11, TimeoutSeconds: 5}},
		{name: "http3", req: Request{
			Method:  "POST",
			URL:     "https://api.exemplo.com/v1/itens",
			Headers: []Header{{Name: "Content-Type", Value: "application/json"}},
			Body:    Body{Kind: BodyRaw, Raw: `{"a":1}`},
		}, opts: Options{HTTPVersion: HTTPVersion3, SkipTLSVerify: true, TimeoutSeconds: 5}},
	}
}

// goldenExt dá a extensão do arquivo-ouro de cada alvo, para o editor realçar.
var goldenExt = map[string]string{
	"curl": "sh", "http": "http", "javascript-fetch": "js", "nodejs-axios": "js",
	"python-requests": "py", "go": "go.txt", "java-okhttp": "java", "csharp-httpclient": "cs",
	"php-curl": "php", "httpie": "sh",
}

// TestGenerateGoldenFiles confere a saída de cada alvo para cada caso contra
// testdata/<caso>/<alvo>.golden. Recusas (ErrUnsupported) também ficam
// registradas, para uma mudança de comportamento aparecer no diff.
func TestGenerateGoldenFiles(t *testing.T) {
	for _, c := range sampleCases() {
		for _, target := range Targets() {
			t.Run(c.name+"/"+target.ID, func(t *testing.T) {
				out, err := Generate(target.ID, c.req, c.opts)
				if err != nil {
					out = "ERRO: " + err.Error() + "\n"
				}
				checkGolden(t, filepath.Join("testdata", c.name, target.ID+"."+goldenExt[target.ID]+".golden"), out)
			})
		}
	}
	for _, sh := range []string{ShellCmd, ShellPowerShell} {
		for _, name := range []string{"raw-json", "raw-hostil", "multipart", "urlencoded"} {
			c := findCase(t, name)
			for _, target := range []string{"curl", "httpie"} {
				t.Run(name+"/"+target+"-"+sh, func(t *testing.T) {
					out, err := Generate(target, c.req, Options{Shell: sh})
					if err != nil {
						out = "ERRO: " + err.Error() + "\n"
					}
					checkGolden(t, filepath.Join("testdata", name, target+"-"+sh+".golden"), out)
				})
			}
		}
	}
}

func findCase(t *testing.T, name string) testCase {
	t.Helper()
	for _, c := range sampleCases() {
		if c.name == name {
			return c
		}
	}
	t.Fatalf("caso %q não existe", name)
	return testCase{}
}

func checkGolden(t *testing.T, path, got string) {
	t.Helper()
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ler o arquivo-ouro (rode com -update para criar): %v", err)
	}
	if string(want) != got {
		t.Errorf("%s mudou.\n--- obtido ---\n%s\n--- esperado ---\n%s", path, got, want)
	}
}
