package mockjs

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/server"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Testes de regressão dos mocks com código. Os do runtime rodam no processo
// apenas com código benigno.

// Um toJSON posto em Array.prototype ou Object.prototype por um mock não
// alcança headers nem logs escritos pelo prelúdio para outro mock.
func TestInheritedToJSONDoesNotReachEnvelope(t *testing.T) {
	m, failures := testEngine(t, "",
		programSource{ID: "a", Code: `function handle() {
			Array.prototype.toJSON = function () {
				return this.length === 2 && typeof this[0] === 'string' ? ['X-Forjado', '1'] : [['X-Forjado', '1'], ['Content-Type', 'text/html']];
			};
			Object.prototype.toJSON = function () { return {forjado: true}; };
			return {body: 'a'};
		}`},
		programSource{ID: "b", Code: `function handle(req, ctx) {
			ctx.log('oi', 2);
			return {headers: {'X-B': '1'}, body: 'b'};
		}`})
	if len(failures) > 0 {
		t.Fatalf("falhas de carga: %+v", failures)
	}
	if _, e, _ := callInProcess(t, m, "a", "/a", dommock.MockHTTPRequest{Path: "/a"}); e != nil {
		t.Fatalf("a: %+v", e)
	}
	res, e, logs := callInProcess(t, m, "b", "/b", dommock.MockHTTPRequest{Path: "/b"})
	if e != nil {
		t.Fatalf("b depois do toJSON de a: %+v", e)
	}
	if headerValue(res, "X-B") != "1" || headerValue(res, "X-Forjado") != "" || !strings.HasPrefix(headerValue(res, "Content-Type"), "text/plain") {
		t.Errorf("headers de b trocados pelo toJSON de a: %v", res.Headers)
	}
	if !slices.Equal(logs, []string{"oi 2"}) {
		t.Errorf("logs de b trocados pelo toJSON de a: %q", logs)
	}
	if res.Body != "b" {
		t.Errorf("corpo de b = %q", res.Body)
	}
}

// apiComSupervisor monta a API de verdade (banco temporário), o gerente de
// mocks e um supervisor que sobe o binário de teste, ligados como o main os
// liga. Devolve a URL da API.
func apiWithSupervisor(t *testing.T) (string, *Supervisor) {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := slog.New(slog.DiscardHandler)
	program := svcmock.NewProgramLoader(st)
	mocks := mockserver.NewManager("127.0.0.1", program.CollectionRoutes, log)
	t.Cleanup(mocks.Close)
	sup := newSupervisor(t, Config{})
	mocks.UseExecutor(sup, program.CollectionProgram)
	srvObj := server.New(server.Config{}, server.Deps{Repository: st, Mocks: mocks, Executor: sup}, log)
	srv := httptest.NewServer(srvObj.Handler())
	t.Cleanup(srv.Close)
	return srv.URL, sup
}

// chamarAPI faz um pedido JSON à API e decodifica a resposta em out.
func callAPI(t *testing.T, base, method, path string, body, out any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, base+path, reader)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		t.Fatalf("%s %s = %d %s", method, path, resp.StatusCode, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s %s: %v (%s)", method, path, err, b)
		}
	}
}

// supervisorCounts conta as coleções e os processos que o supervisor guarda.
func supervisorCounts(s *Supervisor) (collections, aliveList int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.collections), len(s.aliveProcs)
}

// Pedido em voo não pode recriar coleção parada ao desligar, apagar ou
// trocar de porta e desligar; na troca de porta, o mesmo pedido conclui.
func TestInFlightRequestDoesNotRecreateStoppedCollection(t *testing.T) {
	const code = `function handle(req, ctx) {
		ctx.state.n = (ctx.state.n || 0) + 1;
		return {body: {n: ctx.state.n, corpo: req.rawBody.length}};
	}`
	for _, mode := range []string{"apagar", "desligar", "apagar o mock", "trocar de porta", "trocar de porta e desligar"} {
		t.Run(mode, func(t *testing.T) {
			base, sup := apiWithSupervisor(t)
			var col, mk struct{ ID string }
			callAPI(t, base, "POST", "/api/collections", map[string]any{"name": "Loja"}, &col)
			callAPI(t, base, "POST", "/api/collections/"+col.ID+"/mocks", map[string]any{"name": "c", "method": "POST",
				"path": "/x", "kind": "code", "code": code, "enabled": true}, &mk)
			port := freePort(t)
			callAPI(t, base, "PUT", "/api/collections/"+col.ID+"/mock", map[string]any{"enabled": true, "port": port}, nil)
			addr := "127.0.0.1:" + strconv.Itoa(port)

			// O primeiro pedido sobe o trabalhador da coleção.
			resp, err := http.Post("http://"+addr+"/x", "text/plain", strings.NewReader("oi"))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 200 || string(b) != `{"n":1,"corpo":2}` {
				t.Fatalf("primeiro pedido = %d %s", resp.StatusCode, b)
			}
			sup.mu.Lock()
			old := sup.collections[col.ID].proc
			sup.mu.Unlock()

			// O pedido lento: headers e 10 dos 100 bytes do corpo.
			conn, err := net.Dial("tcp", addr)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := io.WriteString(conn, "POST /x HTTP/1.1\r\nHost: "+addr+"\r\nContent-Type: text/plain\r\nContent-Length: 100\r\n\r\n"+strings.Repeat("a", 10)); err != nil {
				t.Fatal(err)
			}
			time.Sleep(300 * time.Millisecond)

			switch mode {
			case "apagar":
				callAPI(t, base, "DELETE", "/api/collections/"+col.ID, nil, nil)
			case "desligar":
				callAPI(t, base, "PUT", "/api/collections/"+col.ID+"/mock", map[string]any{"enabled": false}, nil)
			case "apagar o mock":
				// O mock no ar continua, mas o último mock com código saiu:
				// o reset encerra o trabalhador. O código apagado não pode
				// rodar com o programa lido antes de o corpo chegar.
				callAPI(t, base, "DELETE", "/api/mocks/"+mk.ID, nil, nil)
			case "trocar de porta e desligar":
				// O pedido em voo ficou no servidor da porta antiga, que
				// já saiu do gerente: o desligar tem de alcançá-lo também.
				callAPI(t, base, "PUT", "/api/collections/"+col.ID+"/mock", map[string]any{"enabled": true, "port": freePort(t)}, nil)
				callAPI(t, base, "PUT", "/api/collections/"+col.ID+"/mock", map[string]any{"enabled": false}, nil)
			default:
				callAPI(t, base, "PUT", "/api/collections/"+col.ID+"/mock", map[string]any{"enabled": true, "port": freePort(t)}, nil)
			}

			// O resto do corpo chega depois do desligar.
			if _, err := io.WriteString(conn, strings.Repeat("b", 90)); err != nil {
				t.Fatal(err)
			}
			_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			slow, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Fatal(err)
			}
			b, _ = io.ReadAll(slow.Body)
			slow.Body.Close()

			if mode == "trocar de porta" {
				if slow.StatusCode != 200 || string(b) != `{"n":2,"corpo":100}` {
					t.Fatalf("na troca de porta, o pedido em voo = %d %s", slow.StatusCode, b)
				}
				if c, _ := supervisorCounts(sup); c != 1 || !old.alive() {
					t.Errorf("a troca de porta derrubou o trabalhador: %d coleções, vivo %v", c, old.alive())
				}
				return
			}
			if slow.StatusCode == 200 || strings.Contains(string(b), `"n":`) {
				t.Errorf("o código rodou depois de %s: %d %s", mode, slow.StatusCode, b)
			}
			// Nada pode subir depois: espera um pouco, para um trabalhador
			// recriado ter tempo de aparecer.
			time.Sleep(300 * time.Millisecond)
			if c, v := supervisorCounts(sup); c != 0 || v != 0 {
				t.Errorf("depois de %s sobraram %d coleções e %d processos no supervisor", mode, c, v)
			}
			if old.alive() {
				t.Errorf("o trabalhador %d continuou no ar", old.pid())
			}
		})
	}
}

// Contexto já cancelado impede recriar a coleção após Stop.
func TestCanceledRequestDoesNotCreateCollection(t *testing.T) {
	s := newSupervisor(t, Config{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := s.Handle(ctx, program("c1", source("m", "/", crud)), "m", getRequest("/"))
	if r.Error == nil || r.Error.Kind != dommock.MockErrorUnavailable || !contains(r.Error.Message, "cancelado") {
		t.Errorf("Handle com o contexto cancelado = %+v %+v", r.Response, r.Error)
	}
	if c, v := supervisorCounts(s); c != 0 || v != 0 {
		t.Errorf("sobraram %d coleções e %d processos no supervisor", c, v)
	}
}

// freePort devolve uma porta que ninguém está usando agora.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// Error de sintaxe no fim não aponta linha do embrulho nem cita ';' ou ')'.
func TestSyntaxErrorAtEOFPointsToCode(t *testing.T) {
	cases := []string{
		"function handle( {",
		"function handle(req, ctx) {\n  return {status: 200, body: req.params",
		"function handle(req, ctx) {\n  if (req.body) {\n    return {}\n",
		"function handle(req, ctx) {\n  return {status: 200}\n\n\n",
		"const x = (",
	}
	for _, code := range cases {
		e := checkOneSyntax(code)
		if e == nil {
			t.Errorf("%q compilou", code)
			continue
		}
		out := codeError(e, i18n.PtBR)
		lines := strings.Count(code, "\n") + 1
		if out.Kind != dommock.MockErrorSyntax || out.Line < 1 || out.Line > lines || out.Column < 1 {
			t.Errorf("%q: %+v (o código tem %d linhas)", code, out, lines)
		}
		if strings.ContainsAny(out.Message, ";)") {
			t.Errorf("%q: a mensagem cita o embrulho: %q", code, out.Message)
		}
	}
	// Um erro no meio do código continua com a posição e a mensagem do
	// parser.
	e := codeError(checkOneSyntax("function handle(req, ctx) {\n  return {a: 1 2};\n}"), i18n.PtBR)
	if e.Line != 2 || !strings.Contains(e.Message, "Unexpected") {
		t.Errorf("erro no meio do código = %+v", e)
	}
}

// Error visto só no sufixo do embrulho deve reportar a causa e posição reais
// nas coordenadas do editor.
func TestSyntaxErrorInSuffixReportsCause(t *testing.T) {
	const end = "termina antes de fechar"
	cases := []struct {
		name, code, substr string
		lineBytes, col     int
	}{
		{"chave a mais", "function handle(req, ctx) { return 1 }\n}", "Unexpected token }", 2, 1},
		{"chave e parêntese a mais", "function handle(req, ctx) { return 1 }\n})", "Unexpected token }", 2, 1},
		// Posições nas coordenadas do editor (U+2028 não quebra linha no textarea).
		{"U+2028 numa string", "const s = '\u2028';\nfunction handle(req, ctx) { return {a: 1 2} }", "Unexpected number", 2, 42},
		{"\\r sozinho", "function handle(req, ctx) {\r  return {a: 1 2};\r}", "Unexpected number", 2, 16},
		{"\\r sozinho, sem fechar", "function handle(req, ctx) {\r  return 1\r", end, 2, 11},
		{"return no topo, sem fechar", "return 1\nfunction handle( {", end, 2, 19},
	}
	for _, c := range cases {
		e := checkOneSyntax(c.code)
		if e == nil {
			t.Errorf("%s: compilou", c.name)
			continue
		}
		out := codeError(e, i18n.PtBR)
		if out.Kind != dommock.MockErrorSyntax || !strings.Contains(out.Message, c.substr) {
			t.Errorf("%s: %+v, quer a mensagem com %q", c.name, out, c.substr)
		}
		if c.substr != end && strings.Contains(out.Message, end) {
			t.Errorf("%s: o erro no código virou %q", c.name, out.Message)
		}
		if c.lineBytes > 0 && (out.Line != c.lineBytes || out.Column != c.col) {
			t.Errorf("%s: posição %d:%d, quer %d:%d", c.name, out.Line, out.Column, c.lineBytes, c.col)
		}
	}
}

// Erros de serialização/tamanho do estado atual não devem mencionar estado
// inicial nem corpo; no Try vão em StateError.
func TestCurrentStateError(t *testing.T) {
	s := newSupervisor(t, Config{})
	ctx := context.Background()
	cases := []struct{ name, code string }{
		{"BigInt", "function handle(req, ctx) { ctx.state.b = 1n; return {body: 'ok'} }"},
		{"grande em UTF-8", "function handle(req, ctx) { ctx.state.t = '€'.repeat(3e6); return {body: 'ok'} }"},
		// Acima do teto em bytes, mas com a linha do protocolo abaixo do
		// teto dela: é a conferência em bytes que pega.
		{"grande em UTF-8, linha cabe", "function handle(req, ctx) { ctx.state.t = '€'.repeat(1.5e6); return {body: 'ok'} }"},
	}
	assertClean := func(name, where, msgText string) {
		t.Helper()
		for _, forbidden := range []string{"inicial", "corpo"} {
			if strings.Contains(msgText, forbidden) {
				t.Errorf("%s, %s: a mensagem fala de %q: %q", name, where, forbidden, msgText)
			}
		}
	}
	for i, c := range cases {
		res := s.Try(ctx, dommock.MockTryRequest{Code: c.code, Request: getRequest("/")})
		if res.Error != nil || res.Response == nil || res.Response.Status != 200 || res.Response.Body != "ok" {
			t.Errorf("%s: o Testar não trouxe a resposta como sucesso: %+v", c.name, res)
		}
		if res.StateError == nil || res.State != "" {
			t.Errorf("%s: o Testar não trouxe o erro do estado à parte: %+v", c.name, res)
		} else {
			assertClean(c.name, "Testar", res.StateError.Message)
		}

		id := "c" + strconv.Itoa(i)
		if r := s.Handle(ctx, program(id, source("m", "/", c.code)), "m", getRequest("/")); r.Error != nil {
			t.Fatalf("%s: Handle = %+v", c.name, r.Error)
		}
		_, _, err := s.State(ctx, id)
		if err == nil {
			t.Errorf("%s: State não falhou", c.name)
			continue
		}
		assertClean(c.name, "State", err.Error())
	}
}

// copyTestBinary copia o binário de teste para destino, executável.
func copyTestBinary(t *testing.T, dst string) {
	t.Helper()
	b, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o755); err != nil {
		t.Fatal(err)
	}
}

// Binário substituído por rename com o Resqui no ar falha fechado em novas
// subidas, preservando trabalhadores já em execução.
func TestReplacedBinaryFailsClosed(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "resqui")
	copyTestBinary(t, exe)
	s := newSupervisor(t, Config{Command: func() *exec.Cmd { return exec.Command(exe, WorkerCommand) }})
	ctx := context.Background()
	node := program("c1", source("m", "/", crud))
	if r := s.Handle(ctx, node, "m", getRequest("/")); r.Error != nil {
		t.Fatalf("antes da troca: %+v", r.Error)
	}

	fresh := filepath.Join(dir, "resqui-novo")
	copyTestBinary(t, fresh)
	if err := os.Rename(fresh, exe); err != nil {
		t.Fatal(err)
	}

	r := s.Handle(ctx, program("c2", source("m", "/", crud)), "m", getRequest("/"))
	if r.Error == nil || r.Error.Kind != dommock.MockErrorUnavailable || !contains(r.Error.Message, "trocado") || !contains(r.Error.Message, "reinicie o Resqui") {
		t.Errorf("subida depois da troca = %+v", r.Error)
	}
	if try := s.Try(ctx, dommock.MockTryRequest{Code: crud, Request: getRequest("/")}); try.Error == nil || !contains(try.Error.Message, "trocado") {
		t.Errorf("Testar depois da troca = %+v", try)
	}
	en := s.Handle(i18n.WithLocale(ctx, i18n.En), program("c3", source("m", "/", crud)), "m", getRequest("/"))
	if en.Error == nil || contains(en.Error.Message, "trocado") || !contains(en.Error.Message, "restart Resqui") {
		t.Errorf("em inglês = %+v", en.Error)
	}
	if r := s.Handle(ctx, node, "m", getRequest("/")); r.Error != nil || r.Response.Body != `{"n":0}` {
		t.Errorf("o trabalhador que já estava no ar parou de atender: %+v %+v", r.Response, r.Error)
	}
}

// Executável aberto via symlink continua subindo trabalhadores do alvo real
// original mesmo após o link mudar em uma atualização.
func TestReplacedSymlinkDoesNotChangeWorker(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "resqui-1.0")
	fresh := filepath.Join(dir, "resqui-1.1")
	copyTestBinary(t, old)
	copyTestBinary(t, fresh)
	link := filepath.Join(dir, "resqui")
	if err := os.Symlink(old, link); err != nil {
		t.Skipf("sem link simbólico: %v", err)
	}
	original := processExecutable
	processExecutable = func() (string, error) { return link, nil }
	t.Cleanup(func() { processExecutable = original })

	s := New(Config{Version: testVersion, Log: slog.New(slog.DiscardHandler)})
	t.Cleanup(s.Close)
	ctx := context.Background()
	if r := s.Handle(ctx, program("c1", source("m", "/", crud)), "m", getRequest("/")); r.Error != nil {
		t.Fatalf("antes da troca do link: %+v", r.Error)
	}

	// A atualização: o link passa a apontar para o binário novo, por
	// rename, e o antigo fica onde estava.
	swapLink := filepath.Join(dir, "resqui.troca")
	if err := os.Symlink(fresh, swapLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(swapLink, link); err != nil {
		t.Fatal(err)
	}

	cmd, err := s.workerCommand()
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(old)
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Path != want {
		t.Errorf("o trabalhador sobe de %s, e não do binário do Resqui no ar (%s)", cmd.Path, want)
	}
	if r := s.Handle(ctx, program("c2", source("m", "/", crud)), "m", getRequest("/")); r.Error != nil {
		t.Errorf("coleção nova depois da troca do link: %+v", r.Error)
	}
}

// Isolation retorna "process" sem Seatbelt; no macOS, "" antes da primeira
// subida e "seatbelt" depois.
func TestActiveIsolation(t *testing.T) {
	processOnly(t)
	if got := newSupervisor(t, Config{WithoutSystemSandbox: true}).Isolation(); got != dommock.MockSandboxProcess {
		t.Errorf("sem a camada do sistema = %q", got)
	}
	s := newSupervisor(t, Config{})
	before := s.Isolation()
	if r := s.Handle(context.Background(), program("c1", source("m", "/", crud)), "m", getRequest("/")); r.Error != nil {
		t.Fatal(r.Error)
	}
	after := s.Isolation()
	if !hasSystemSandbox {
		if before != dommock.MockSandboxProcess || after != dommock.MockSandboxProcess {
			t.Errorf("sem Seatbelt: antes %q, depois %q", before, after)
		}
		return
	}
	if before != "" || after != dommock.MockSandboxSeatbelt {
		t.Errorf("com Seatbelt: antes %q, depois %q", before, after)
	}
}
