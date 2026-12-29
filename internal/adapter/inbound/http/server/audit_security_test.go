package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/infrastructure/assets"
)

// Invariantes de segurança testados de ponta a ponta pela API inteira.

// TestAuditEveryHTMLResponseHasCSP garante CSP, X-Frame-Options, nosniff e
// no-referrer em todas as respostas HTML (interface e callbacks OAuth 2.0).
func TestAuditEveryHTMLResponseHasCSP(t *testing.T) {
	page, ok := assets.Dist()
	if !ok {
		page = fstest.MapFS{
			"index.html":       {Data: []byte("<!doctype html><html><head></head><body></body></html>")},
			"assets/app.js":    {Data: []byte("console.log(1)")},
			"assets/index.css": {Data: []byte("body{}")},
		}
	}
	h := newHarnessCom(t, Config{Token: "token-auditoria-html"}, page)

	paths := []string{"/", "/qualquer/rota/da/tela", "/assets", "/assets/", "/index.html",
		"/oauth2/callback", "/oauth2/callback?state=nao-existe&code=x", "/oauth2/callback?error=access_denied&state=nao-existe"}
	// Um retorno com um state que existe: o desfecho é a página de erro de
	// troca (o provedor não existe), que também é HTML.
	var acquired dto.AcquiredToken
	if code := h.do(http.MethodPost, "/api/oauth2/token", map[string]any{"auth": codeAuth("http://127.0.0.1:1", "")}, &acquired); code != http.StatusOK || acquired.State == "" {
		t.Fatalf("abrir autorização = %d %+v", code, acquired)
	}
	paths = append(paths, "/oauth2/callback?code=c&state="+url.QueryEscape(acquired.State))
	if code := h.do(http.MethodPost, "/api/oauth2/token", map[string]any{"auth": codeAuth("http://127.0.0.1:1", ""), "force": true}, &acquired); code != http.StatusOK {
		t.Fatalf("abrir autorização = %d", code)
	}
	paths = append(paths, "/oauth2/callback?state="+url.QueryEscape(acquired.State)) // sem code nem erro

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	htmls := 0
	for _, p := range paths {
		resp, err := client.Get(h.srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		contentType := resp.Header.Get("Content-Type")
		html := strings.HasPrefix(contentType, "text/html") || bytes.Contains(bytes.ToLower(body), []byte("<html"))
		if !html {
			continue
		}
		htmls++
		for _, hdr := range []string{"Content-Security-Policy", "X-Frame-Options"} {
			if resp.Header.Get(hdr) == "" {
				t.Errorf("GET %s (%d, %s) sem %s", p, resp.StatusCode, contentType, hdr)
			}
		}
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("GET %s sem nosniff ou no-referrer", p)
		}
		if strings.Contains(string(body), "nao-existe") || strings.Contains(string(body), "access_denied") {
			t.Errorf("GET %s ecoou a query na página", p)
		}
	}
	if htmls < 7 {
		t.Errorf("só %d respostas HTML conferidas; o teste não exercitou os casos", htmls)
	}
}

// waitGoroutines espera o número de goroutines voltar a no máximo base+slack.
func waitGoroutines(base, slack int, timeout time.Duration) int {
	deadline := time.Now().Add(timeout)
	n := runtime.NumGoroutine()
	for n > base+slack && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		n = runtime.NumGoroutine()
	}
	return n
}

// Um pré-script em laço infinito não prende a requisição: quem pediu desiste,
// o contexto cancela o interpretador, e a goroutine volta.
func TestAuditPreScriptLoopStopsOnClientCancel(t *testing.T) {
	a := newE2EAPI(t)
	target := newE2ETarget(t)
	var col struct{ ID string }
	a.pedirJSON(http.MethodPost, "/api/collections", map[string]any{"name": "Laço"}, http.StatusCreated, &col)
	var req struct{ ID string }
	a.pedirJSON(http.MethodPost, "/api/collections/"+col.ID+"/requests", map[string]any{
		"name": "laço", "method": "GET", "url": target.URL + "/nunca",
		"scripts": map[string]any{"preRequest": "while (true) {}"},
	}, http.StatusCreated, &req)

	base := runtime.NumGoroutine()
	ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
	defer cancel()
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, a.srv.URL+"/api/requests/"+req.ID+"/run", strings.NewReader("{}"))
	httpReq.Header.Set(middleware.TokenHeader, a.token)
	start := time.Now()
	if resp, err := a.srv.Client().Do(httpReq); err == nil {
		resp.Body.Close()
		t.Fatalf("o laço devia prender até o cliente desistir; respondeu %d", resp.StatusCode)
	}
	a.srv.Client().CloseIdleConnections()
	if n := waitGoroutines(base, 2, 5*time.Second); n > base+2 {
		t.Errorf("goroutines não voltaram depois de o cliente desistir: %d → %d (%v)", base, n, time.Since(start))
	}
	if target.quantos("/nunca") != 0 {
		t.Error("a requisição saiu apesar do pré-script que não terminou")
	}
}

// Um script de teste em laço infinito termina no prazo de 30 s: a resposta
// chega, com o erro do script, sem prender a goroutine depois.
func TestAuditTestScriptLoopTimesOut(t *testing.T) {
	if testing.Short() {
		t.Skip("espera o prazo de 30 s do script")
	}
	t.Parallel()
	a := newE2EAPI(t)
	target := newE2ETarget(t)
	var col struct{ ID string }
	a.pedirJSON(http.MethodPost, "/api/collections", map[string]any{"name": "Laço"}, http.StatusCreated, &col)
	var req struct{ ID string }
	a.pedirJSON(http.MethodPost, "/api/collections/"+col.ID+"/requests", map[string]any{
		"name": "laço no teste", "method": "GET", "url": target.URL + "/x",
		"scripts": map[string]any{"test": "pm.test('antes', function () {}); for (;;) {}"},
	}, http.StatusCreated, &req)

	start := time.Now()
	var resp execution.Response
	a.pedirJSON(http.MethodPost, "/api/requests/"+req.ID+"/run", map[string]any{}, http.StatusOK, &resp)
	elapsed := time.Since(start)
	if elapsed < 25*time.Second || elapsed > 45*time.Second {
		t.Errorf("o laço devia ser cortado pelo prazo de 30 s; a resposta veio em %v", elapsed)
	}
	if resp.Status != http.StatusOK || resp.Script == nil || resp.Script.TestError == "" {
		t.Errorf("a resposta devia chegar com o erro do script: status %d, script %+v", resp.Status, resp.Script)
	}
}

// O sandbox não alcança disco, ambiente, processo nem rede fora do
// pm.sendRequest, e o pm.sendRequest não lê arquivo local.
func TestAuditSandboxCannotReachHost(t *testing.T) {
	a := newE2EAPI(t)
	target := newE2ETarget(t)
	probes := map[string]string{
		"require fs":            `require('fs').readFileSync('/etc/passwd', 'utf8')`,
		"require child_process": `require('child_process').execSync('id').toString()`,
		"require caminho":       `require('/etc/passwd')`,
		"require relativo":      `require('../../go.mod')`,
		"require os":            `require('os').homedir()`,
		"process.env":           `process.env.HOME`,
		"globalThis.process":    `globalThis.process.env.HOME`,
		"fetch":                 `fetch('http://127.0.0.1:1/')`,
		"XMLHttpRequest":        `new XMLHttpRequest()`,
		"WebSocket":             `new WebSocket('ws://127.0.0.1:1')`,
		"Deno":                  `Deno.readTextFileSync('/etc/passwd')`,
		"setTimeout texto":      `setTimeout("pm.variables.set('executou', 'sim')", 0)`,
	}
	var lines []string
	for name, code := range probes {
		lines = append(lines, fmt.Sprintf(`try { var r = %s; pm.test(%q + ' alcançou: ' + String(r).slice(0, 40), function () {}); } catch (e) { pm.test(%q + ' bloqueado', function () {}); }`, code, name, name))
	}
	lines = append(lines,
		`pm.test('setTimeout não executou texto', function () { pm.expect(pm.variables.get('executou')).to.be.undefined; });`,
		`pm.sendRequest('file:///etc/passwd', function (err, res) { pm.test('file:// ' + (err ? 'bloqueado' : 'alcançou: ' + res.text().slice(0, 40)), function () {}); });`,
	)
	var col struct{ ID string }
	a.pedirJSON(http.MethodPost, "/api/collections", map[string]any{"name": "Sondas"}, http.StatusCreated, &col)
	var req struct{ ID string }
	a.pedirJSON(http.MethodPost, "/api/collections/"+col.ID+"/requests", map[string]any{
		"name": "sondas", "method": "GET", "url": target.URL + "/sonda",
		"scripts": map[string]any{"test": strings.Join(lines, "\n")},
	}, http.StatusCreated, &req)
	var resp execution.Response
	a.pedirJSON(http.MethodPost, "/api/requests/"+req.ID+"/run", map[string]any{}, http.StatusOK, &resp)
	if resp.Script != nil && resp.Script.TestError != "" {
		t.Fatalf("o script das sondas quebrou: %s", resp.Script.TestError)
	}
	blocked := 0
	for _, r := range resp.Tests {
		switch {
		case strings.Contains(r.Name, "alcançou"):
			t.Errorf("o sandbox deixou passar: %s", r.Name)
		case strings.HasSuffix(r.Name, "bloqueado"):
			blocked++
		case r.Name == "setTimeout não executou texto" && !r.Passed:
			t.Errorf("setTimeout executou texto como código: %s", r.Error)
		}
	}
	if blocked != len(probes)+1 {
		t.Errorf("%d sondas bloqueadas, quer %d: %+v", blocked, len(probes)+1, resp.Tests)
	}
}

// Saída gigante de script é cortada na resposta e no histórico, e o histórico
// para no teto de entradas mesmo com uma rodada maior que ele.
func TestAuditHugeOutputAndCappedHistory(t *testing.T) {
	a := newE2EAPI(t)
	target := newE2ETarget(t)
	var col struct{ ID string }
	a.pedirJSON(http.MethodPost, "/api/collections", map[string]any{"name": "Gigante"}, http.StatusCreated, &col)
	// Cada texto passa de longe de todos os tetos; com o detector de
	// corridas, um MiB já basta para isso e poupa a CPU.
	mega := "8 * 1024 * 1024"
	if comCorrida {
		mega = "1024 * 1024"
	}
	var req struct{ ID string }
	a.pedirJSON(http.MethodPost, "/api/collections/"+col.ID+"/requests", map[string]any{
		"name": "gigante", "method": "GET", "url": target.URL + "/g",
		"scripts": map[string]any{"test": strings.Join([]string{
			`var mega = 'x'.repeat(` + mega + `);`,
			`for (var i = 0; i < 3000; i++) { console.log(mega); }`,
			`for (var j = 0; j < 20000; j++) { pm.test(mega + j, function () {}); }`,
			`for (var k = 0; k < 20000; k++) { pm.collectionVariables.set('v' + k, mega); }`,
		}, "\n")},
	}, http.StatusCreated, &req)

	status, raw, _ := a.chamar(http.MethodPost, "/api/requests/"+req.ID+"/run", []byte("{}"), nil)
	if status != http.StatusOK {
		t.Fatalf("executar = %d: %.300s", status, raw)
	}
	var resp execution.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	// Os tetos do sandbox: mil linhas de console de até 16 KiB (o console
	// fica fora dos 4 MiB do resultado), e os testes dentro de 1 MiB. Somado,
	// a resposta passa pouco de 17 MiB, e não dos gigabytes que o script
	// tentou escrever.
	if len(resp.Console) > 1000 || len(resp.Tests) > 10000 {
		t.Errorf("tetos do relato: %d linhas de console, %d testes", len(resp.Console), len(resp.Tests))
	}
	for _, l := range resp.Console {
		if len(l.Message) > 16<<10+64 {
			t.Fatalf("linha de console com %d bytes", len(l.Message))
		}
	}
	if len(raw) > 20<<20 {
		t.Errorf("a resposta do Enviar tem %d MiB: a saída do script não foi cortada", len(raw)>>20)
	}
	var history []*execution.HistoryEntry
	rawHist := a.pedirJSON(http.MethodGet, "/api/history?limit=1", nil, http.StatusOK, &history)
	if len(rawHist) > 2<<20 {
		t.Errorf("a entrada do histórico tem %d KiB", len(rawHist)>>10)
	}
	// As variáveis gravadas pelo script também têm teto: 20.000 escritas de
	// 8 MiB não chegam ao banco.
	var c collection.Collection
	rawCol := a.pedirJSON(http.MethodGet, "/api/collections/"+col.ID, nil, http.StatusOK, &c)
	if len(rawCol) > 64<<20 {
		t.Errorf("a coleção ficou com %d MiB de variáveis gravadas por script", len(rawCol)>>20)
	}

	// O histórico não cresce sem teto: uma rodada de 1.050 execuções deixa no
	// máximo as mil mais recentes.
	var fast struct{ ID string }
	a.pedirJSON(http.MethodPost, "/api/collections", map[string]any{"name": "Muitas"}, http.StatusCreated, &fast)
	a.pedirJSON(http.MethodPost, "/api/collections/"+fast.ID+"/requests", map[string]any{
		"name": "rápida", "method": "GET", "url": target.URL + "/r",
	}, http.StatusCreated, nil)
	runE2E(t, a, fast.ID, map[string]any{"iterations": 1050}, nil)
	stats, err := a.st.Stats(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stats.History > 1000 || stats.History < 1000 {
		t.Errorf("o histórico tem %d entradas, quer o teto de 1000", stats.History)
	}
}

// Arquivos feitos para derrubar o importador voltam 400 ou 413 depressa, e o
// banco fica como estava.
func TestAuditHostileImport(t *testing.T) {
	a := newE2EAPI(t)
	items := func(n int) []byte {
		var b bytes.Buffer
		b.WriteString(`{"info":{"name":"muitos","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[`)
		for i := range n {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"name":"r%d","request":{"method":"GET","url":"http://x/%d"}}`, i, i)
		}
		b.WriteString(`]}`)
		return b.Bytes()
	}
	deep := func(n int) []byte {
		return []byte(`{"info":{"name":"fundo","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[` +
			strings.Repeat(`{"name":"p","item":[`, n) + strings.Repeat(`]}`, n) + `]}`)
	}
	anchors := []byte("openapi: 3.0.0\ninfo: {title: bomba, version: '1'}\npaths: {}\nx:\n" +
		"  a: &a [\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\"]\n" +
		"  b: &b [*a,*a,*a,*a,*a,*a,*a,*a,*a]\n  c: &c [*b,*b,*b,*b,*b,*b,*b,*b,*b]\n" +
		"  d: &d [*c,*c,*c,*c,*c,*c,*c,*c,*c]\n  e: &e [*d,*d,*d,*d,*d,*d,*d,*d,*d]\n" +
		"  f: &f [*e,*e,*e,*e,*e,*e,*e,*e,*e]\n  g: &g [*f,*f,*f,*f,*f,*f,*f,*f,*f]\n" +
		"  h: &h [*g,*g,*g,*g,*g,*g,*g,*g,*g]\n  i: &i [*h,*h,*h,*h,*h,*h,*h,*h,*h]\n")
	recursive := []byte("openapi: 3.0.0\ninfo: {title: ciclo, version: '1'}\npaths:\n  /a: &ciclo\n    get:\n      responses:\n        '200':\n          description: x\n          content: {application/json: {schema: *ciclo}}\n")
	// Com o detector de corridas, mover 60 MiB pelo leitor de JSON leva
	// minutos; o caso grande encolhe, e o de 64 MiB + 1 continua provando o
	// teto.
	size := 60 << 20
	if comCorrida {
		size = 8 << 20
	}
	sixtyMiB := append([]byte(`{"info":{"name":"g","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[],"x":"`),
		bytes.Repeat([]byte("a"), size)...)
	sixtyMiB = append(sixtyMiB, []byte(`"`)...) // JSON aberto: inválido
	overLimit := bytes.Repeat([]byte(" "), handler.MaxImportBody+1)

	cases := []struct {
		name    string
		body    []byte
		status  []int
		timeout time.Duration
	}{
		{"JSON 100 mil níveis", []byte(strings.Repeat("[", 100_000) + strings.Repeat("]", 100_000)), []int{400}, 5 * time.Second},
		{"pastas 10 mil níveis", deep(10_000), []int{400}, 5 * time.Second},
		{"100.001 itens", items(100_001), []int{400}, 20 * time.Second},
		{"YAML com âncoras em bomba", anchors, []int{400}, 10 * time.Second},
		{"YAML com âncora recursiva", recursive, []int{400}, 5 * time.Second},
		{"arquivo grande inválido", sixtyMiB, []int{400}, 15 * time.Second},
		{"64 MiB + 1", overLimit, []int{413}, 15 * time.Second},
	}
	before, err := a.st.Stats(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		for _, route := range []string{"/api/collections/import", "/api/import/detect"} {
			start := time.Now()
			status, raw, _ := a.chamar(http.MethodPost, route, c.body, nil)
			elapsed := time.Since(start)
			if comCorrida {
				elapsed /= 20
			}
			if route == "/api/import/detect" {
				// A detecção não grava nada; basta não cair nem demorar.
				if status >= 500 || elapsed > c.timeout {
					t.Errorf("%s em %s: %d em %v", c.name, route, status, elapsed)
				}
				continue
			}
			ok := false
			for _, s := range c.status {
				ok = ok || status == s
			}
			if !ok || elapsed > c.timeout {
				t.Errorf("%s: %d em %v (quer %v em até %v): %.200s", c.name, status, elapsed, c.status, c.timeout, raw)
			}
		}
	}
	after, err := a.st.Stats(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("a importação recusada gravou algo: %+v → %+v", before, after)
	}

	// No teto (postman.MaxItems = 100.000) o arquivo entra inteiro, numa
	// transação só, e sem demorar. Com o detector de corridas a medida de
	// tempo não diz nada, e o caso fica de fora.
	if comCorrida {
		return
	}
	start := time.Now()
	status, raw, _ := a.chamar(http.MethodPost, "/api/collections/import", items(100_000), nil)
	if status != http.StatusCreated || time.Since(start) > 60*time.Second {
		t.Errorf("100.000 itens: %d em %v: %.200s", status, time.Since(start), raw)
	}
}

// safeDisposition exige filename ASCII sem aspas, barras nem controles e
// filename* em percent-encoding, impedindo injeção de parâmetros.
var safeDisposition = regexp.MustCompile(`^attachment; filename="[^"\\/\x00-\x1f\x7f]*"; filename\*=UTF-8''[A-Za-z0-9!#$&+\-.^_` + "`" + `|~%]*$`)

// O nome que chega em ?arquivo= vira, no máximo, o nome de uma coleção; e
// nenhum nome de coleção, por mais hostil, quebra o header do download.
func TestAuditFilenamesDoNotTraverseOrInject(t *testing.T) {
	a := newE2EAPI(t)
	openapi := []byte(`{"openapi":"3.0.0","info":{"title":"","version":"1"},"paths":{"/a":{"get":{"responses":{"200":{"description":"ok"}}}}}}`)
	hostile := []string{
		"../../../../etc/passwd",
		"..\\..\\windows\\system32\\config",
		"nome\r\nSet-Cookie: roubado=1.json",
		"nome\";filename*=UTF-8''..%2F..%2Fevil.sh",
		"/abs/caminho/‮gpj.exe",
		strings.Repeat("a", 5000) + ".json",
	}
	for _, name := range hostile {
		status, raw, _ := a.chamar(http.MethodPost, "/api/collections/import?arquivo="+url.QueryEscape(name), openapi, nil)
		if status != http.StatusCreated {
			t.Errorf("importar com arquivo=%q: %d %s", name, status, raw)
			continue
		}
		var imp dto.ImportResult
		if err := json.Unmarshal(raw, &imp); err != nil {
			t.Fatal(err)
		}
		// Só o nome base: nada do caminho. (Quebra de linha no nome é
		// possível de qualquer jeito, pelo título do próprio arquivo; quem
		// protege o header é filename, conferido abaixo.)
		if strings.ContainsAny(imp.Collection.Name, "/\\") {
			t.Errorf("arquivo=%q deu à coleção o nome %q", name, imp.Collection.Name)
		}
		for _, format := range []string{"resqui", "postman"} {
			req, err := http.NewRequest(http.MethodGet, a.srv.URL+"/api/collections/"+imp.Collection.ID+"/export?format="+format, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set(middleware.TokenHeader, a.token)
			resp, err := a.srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			disp := resp.Header.Get("Content-Disposition")
			if resp.Header.Get("Set-Cookie") != "" || !safeDisposition.MatchString(disp) || len(disp) > 1024 {
				t.Errorf("exportar %s de %q: Content-Disposition %q, Set-Cookie %q", format, name, disp, resp.Header.Get("Set-Cookie"))
			}
		}
	}
}

// Nenhuma rota devolve um arquivo enviado como HTML que o navegador
// interpretaria na origem da interface (onde mora o token).
func TestAuditUploadedFileNeverServedAsHTML(t *testing.T) {
	h := newHarnessCom(t, Config{Token: "token-auditoria-arquivo"}, fs.FS(fstest.MapFS{"index.html": {Data: []byte("<html><head></head></html>")}}))
	id := h.uploadArquivo("pagina.html", "text/html", "<script>alert(window.__RESQUI_TOKEN__)</script>")
	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/api/files/"+id, nil)
	req.Header.Set(middleware.TokenHeader, h.token)
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if contentType := resp.Header.Get("Content-Type"); strings.HasPrefix(contentType, "text/html") {
		t.Errorf("GET /api/files/{id} serviu o arquivo como %q", contentType)
	}
}
