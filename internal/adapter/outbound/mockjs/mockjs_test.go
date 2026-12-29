package mockjs

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Testes do supervisor com trabalhadores de verdade: o binário de teste
// reexecutado no papel de `resqui mock-worker` (ver TestMain).

func program(id string, sources ...mockserver.Source) mockserver.Program {
	return mockserver.Program{CollectionID: id, Trusted: true, Sources: sources}
}

func source(id, path, code string) mockserver.Source {
	return mockserver.Source{MockID: id, Method: "GET", Path: path, Code: code}
}

func getRequest(path string) dommock.MockHTTPRequest {
	return dommock.MockHTTPRequest{Method: "GET", Path: path}
}

const crud = `function handle(req, ctx) {
	if (req.method === 'POST') { ctx.state.n = (ctx.state.n || 0) + 1; return {status: 201, body: {n: ctx.state.n}} }
	return {body: {id: req.params.id, n: ctx.state.n || 0}};
}`

func TestWorkerPreservesStateAcrossRequests(t *testing.T) {
	s := newSupervisor(t, Config{})
	ctx := context.Background()
	prog := program("c1", source("m1", "/p/{{id}}", crud), source("m2", "/p", crud))
	for i := range 3 {
		res := s.Handle(ctx, prog, "m2", dommock.MockHTTPRequest{Method: "POST", Path: "/p"})
		if res.Error != nil || res.Response.Status != 201 || res.Response.Body != `{"n":`+string(rune('1'+i))+`}` {
			t.Fatalf("POST %d = %+v %+v", i, res.Response, res.Error)
		}
	}
	res := s.Handle(ctx, prog, "m1", getRequest("/p/42"))
	if res.Error != nil || res.Response.Body != `{"id":"42","n":3}` {
		t.Fatalf("GET = %+v %+v", res.Response, res.Error)
	}
	state, isAlive, err := s.State(ctx, "c1")
	if err != nil || !isAlive || state != `{"n":3}` {
		t.Errorf("State = %q %v %v", state, isAlive, err)
	}

	// Mudar o código recarrega, e o estado volta ao inicial.
	prog.Seed = `{"n":10}`
	if res := s.Handle(ctx, prog, "m1", getRequest("/p/1")); res.Error != nil || res.Response.Body != `{"id":"1","n":10}` {
		t.Errorf("depois de mudar o estado inicial = %+v %+v", res.Response, res.Error)
	}
	s.Handle(ctx, prog, "m2", dommock.MockHTTPRequest{Method: "POST", Path: "/p"})
	if err := s.Reset(ctx, prog); err != nil {
		t.Fatal(err)
	}
	if state, _, _ := s.State(ctx, "c1"); state != `{"n":10}` {
		t.Errorf("depois do Reset = %q", state)
	}

	// Stop encerra o trabalhador: o estado some, e o próximo pedido sobe outro.
	s.Stop("c1")
	if _, isAlive, _ := s.State(ctx, "c1"); isAlive {
		t.Error("State depois do Stop diz que há trabalhador")
	}
	if res := s.Handle(ctx, prog, "m1", getRequest("/p/1")); res.Error != nil || res.Response.Body != `{"id":"1","n":10}` {
		t.Errorf("depois do Stop = %+v %+v", res.Response, res.Error)
	}
}

// Cada coleção tem o seu trabalhador, e o estado de uma não vaza para outra.
func TestCollectionsDoNotShareWorker(t *testing.T) {
	s := newSupervisor(t, Config{})
	ctx := context.Background()
	a, b := program("a", source("m", "/p", crud)), program("b", source("m", "/p", crud))
	s.Handle(ctx, a, "m", dommock.MockHTTPRequest{Method: "POST", Path: "/p"})
	s.Handle(ctx, a, "m", dommock.MockHTTPRequest{Method: "POST", Path: "/p"})
	if res := s.Handle(ctx, b, "m", getRequest("/p")); res.Error != nil || res.Response.Body != `{"n":0}` {
		t.Errorf("coleção b = %+v %+v", res.Response, res.Error)
	}
}

func TestUntrustedCollectionDoesNotRun(t *testing.T) {
	s := newSupervisor(t, Config{})
	prog := program("c1", source("m", "/", crud))
	prog.Trusted = false
	res := s.Handle(context.Background(), prog, "m", getRequest("/"))
	if res.Response != nil || res.Error == nil || res.Error.Kind != dommock.MockErrorUnavailable {
		t.Errorf("Handle = %+v", res)
	}
	s.mu.Lock()
	n := len(s.aliveProcs)
	s.mu.Unlock()
	if n != 0 {
		t.Errorf("%d trabalhadores subiram para uma coleção não confiável", n)
	}
}

// O teste avulso roda num trabalhador de um pedido só: não toca no estado
// do mock no ar e devolve o estado depois da chamada, os logs e a duração.
func TestTryDoesNotAffectLiveMock(t *testing.T) {
	s := newSupervisor(t, Config{})
	ctx := i18n.WithLocale(context.Background(), i18n.En)
	prog := program("c1", source("m", "/p", crud))
	s.Handle(ctx, prog, "m", dommock.MockHTTPRequest{Method: "POST", Path: "/p"})

	res := s.Try(ctx, dommock.MockTryRequest{Code: `function handle(req, ctx) { ctx.state.visto = req.params.id; ctx.log('oi', req.query);
		return {status: 200, body: 'x'.repeat(300 * 1024)} }`, Path: "/p/:id", Seed: `{"a":1}`,
		Request: dommock.MockHTTPRequest{Method: "GET", Path: "/p/7", Query: "q=1"}})
	if res.Error != nil || res.Response == nil || res.Response.Status != 200 || !res.Response.BodyTruncated ||
		len(res.Response.Body) != maxDisplayBody || res.State != `{"a":1,"visto":"7"}` || !slices.Equal(res.Logs, []string{`oi {"q":"1"}`}) {
		t.Errorf("Try = %+v (corpo de %d)", res, len(res.Response.Body))
	}
	if state, _, _ := s.State(ctx, "c1"); state != `{"n":1}` {
		t.Errorf("o estado do mock no ar mudou: %q", state)
	}

	cases := []struct {
		code, kind, substr string
	}{
		{"function handle( {", dommock.MockErrorSyntax, "SyntaxError"},
		{"function handle() { while (true) {} }", dommock.MockErrorTimeout, "1 s"},
		{"function handle() { return {status: 99} }", dommock.MockErrorInvalidResponse, "99"},
		{"function outra() {}", dommock.MockErrorRuntime, "handle"},
	}
	for _, c := range cases {
		res := s.Try(ctx, dommock.MockTryRequest{Code: c.code, Request: getRequest("/")})
		if res.Error == nil || res.Error.Kind != c.kind || !contains(res.Error.Message, c.substr) || res.State != "{}" || res.Logs == nil {
			t.Errorf("%q: %+v", c.code, res)
		}
	}
}

func TestCheckSyntax(t *testing.T) {
	s := newSupervisor(t, Config{})
	errs, err := s.CheckSyntax(context.Background(), []string{
		"function handle() { return {} }",
		"function handle() {\n  return {\n",
		strings.Repeat("x", dommock.MaxMockCodeBytes+1),
		"while (true) {} function handle() {}",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 4 || errs[0] != nil || errs[3] != nil {
		t.Fatalf("erros = %+v", errs)
	}
	if errs[1] == nil || errs[1].Line < 2 || !contains(errs[1].Message, "SyntaxError") {
		t.Errorf("sintaxe = %+v", errs[1])
	}
	if errs[2] == nil || !contains(errs[2].Message, "64 KiB") {
		t.Errorf("grande = %+v", errs[2])
	}
}

// O trabalhador de outra versão falha fechado: nenhum código roda, e o
// motivo diz para reiniciar.
func TestWrongVersionFailsClosed(t *testing.T) {
	s := newSupervisor(t, Config{Command: testCommand("outra")})
	res := s.Handle(context.Background(), program("c1", source("m", "/", crud)), "m", getRequest("/"))
	if res.Error == nil || res.Error.Kind != dommock.MockErrorUnavailable || !contains(res.Error.Message, "outra versão") ||
		!contains(res.Error.Message, "reinicie o Resqui") {
		t.Errorf("Handle = %+v", res.Error)
	}
	if _, err := s.CheckSyntax(context.Background(), []string{"x"}); err == nil {
		t.Error("CheckSyntax com trabalhador de outra versão deu certo")
	}
}

func TestSilentWorkerFailsClosed(t *testing.T) {
	s := newSupervisor(t, Config{WithoutSystemSandbox: true, Command: func() *exec.Cmd {
		return exec.Command(os.Args[0], "calado")
	}})
	startTime := time.Now()
	res := s.Handle(context.Background(), program("c1", source("m", "/", crud)), "m", getRequest("/"))
	if res.Error == nil || res.Error.Kind != dommock.MockErrorUnavailable || !contains(res.Error.Message, "aperto de mão") {
		t.Errorf("Handle = %+v", res.Error)
	}
	if d := time.Since(startTime); d > handshakeTimeout+time.Second {
		t.Errorf("levou %v", d)
	}
}

// O ambiente do trabalhador é vazio: nem o token do Resqui nem uma chave da
// Anthropic que esteja no ambiente de quem o sobe chegam a ele — nem pelo
// sandbox-exec, no macOS.
func TestWorkerEnvironmentIsEmpty(t *testing.T) {
	t.Setenv("RESQUI_TOKEN", "token-inventado-para-o-teste")
	t.Setenv("ANTHROPIC_API_KEY", "chave-inventada-para-o-teste")
	cmds := map[string]*exec.Cmd{"direto": exec.Command(os.Args[0], "sonda-ambiente")}
	if hasSystemSandbox {
		wrapped, err := wrapInSandbox(exec.Command(os.Args[0], "sonda-ambiente"))
		if err != nil {
			t.Fatal(err)
		}
		cmds["sandbox"] = wrapped
	}
	for name, cmd := range cmds {
		prepareCommand(cmd)
		outBuf, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var env []string
		if err := json.Unmarshal(outBuf, &env); err != nil {
			t.Fatalf("%s: %v %s", name, err, outBuf)
		}
		if len(env) != 0 {
			t.Errorf("%s: ambiente do trabalhador = %q", name, env)
		}
		if cmd.Dir != os.TempDir() {
			t.Errorf("%s: diretório = %q", name, cmd.Dir)
		}
	}
}

// Close encerra todos os trabalhadores; depois dele, nada sobe.
func TestCloseStopsAll(t *testing.T) {
	s := newSupervisor(t, Config{})
	ctx := context.Background()
	var procs []*process
	for _, id := range []string{"a", "b", "c"} {
		if res := s.Handle(ctx, program(id, source("m", "/", crud)), "m", getRequest("/")); res.Error != nil {
			t.Fatal(res.Error)
		}
		s.mu.Lock()
		procs = append(procs, s.collections[id].proc)
		s.mu.Unlock()
	}
	s.Close()
	for i, p := range procs {
		if p.alive() {
			t.Errorf("trabalhador %d continua vivo", i)
		}
	}
	if res := s.Handle(ctx, program("d", source("m", "/", crud)), "m", getRequest("/")); res.Error == nil || res.Error.Kind != dommock.MockErrorUnavailable {
		t.Errorf("Handle depois do Close = %+v", res)
	}
}

// No máximo maxWorkers coleções têm trabalhador; desligar ou ficar sem
// mock com código libera a vaga.
func TestWorkerLimit(t *testing.T) {
	s := newSupervisor(t, Config{WithoutSystemSandbox: true})
	ctx := context.Background()
	if res := s.Handle(ctx, program("a", source("m", "/", crud)), "m", getRequest("/")); res.Error != nil {
		t.Fatal(res.Error)
	}
	cap := maxWorkers
	for i := 1; i < cap; i++ {
		if res := s.Handle(ctx, program(string(rune('a'+i)), source("m", "/", crud)), "m", getRequest("/")); res.Error != nil {
			t.Fatal(res.Error)
		}
	}
	res := s.Handle(ctx, program("z", source("m", "/", crud)), "m", getRequest("/"))
	if res.Error == nil || res.Error.Kind != dommock.MockErrorUnavailable || !contains(res.Error.Message, strconv.Itoa(cap)+" coleções") {
		t.Errorf("coleção além do teto = %+v", res.Error)
	}
	s.Stop("a")
	if res := s.Handle(ctx, program("z", source("m", "/", crud)), "m", getRequest("/")); res.Error != nil {
		t.Errorf("depois de liberar a vaga = %+v", res.Error)
	}
	// Uma coleção que ficou sem mock com código ligado (o Reset que a API
	// chama quando o último é apagado ou desligado) também libera a vaga,
	// mesmo com o servidor de mock dela ainda no ar.
	if err := s.Reset(ctx, program("b")); err != nil {
		t.Fatal(err)
	}
	if res := s.Handle(ctx, program("y", source("m", "/", crud)), "m", getRequest("/")); res.Error != nil {
		t.Errorf("depois de a coleção b ficar sem código = %+v", res.Error)
	}
}

// A fila tem teto: com o trabalhador ocupado, quem passa de maxQueued
// recebe "ocupado" na hora, e quem espera demais também.
func TestQueueFull(t *testing.T) {
	s := newSupervisor(t, Config{WithoutSystemSandbox: true})
	ctx := context.Background()
	prog := program("c1", source("m", "/", crud))
	s.Handle(ctx, prog, "m", getRequest("/"))
	s.mu.Lock()
	c := s.collections["c1"]
	s.mu.Unlock()
	<-c.turn // ocupa o trabalhador
	c.queue.Store(maxQueued)
	res := s.Handle(ctx, prog, "m", getRequest("/"))
	if res.Error == nil || !contains(res.Error.Message, "ocupado") || res.RetryAfter <= 0 {
		t.Errorf("fila cheia = %+v", res)
	}
	c.queue.Store(0)
	shortCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if res := s.Handle(shortCtx, prog, "m", getRequest("/")); res.Error == nil || !contains(res.Error.Message, "ocupado") {
		t.Errorf("espera cancelada = %+v", res)
	}
	c.releaseTurn()
}

// Medidas: a latência de um pedido pelo trabalhador no ar e o tempo de
// subida (processo + aperto de mão), com e sem o Seatbelt. Saem no -v.
func TestLatencyAndStartup(t *testing.T) {
	if testing.Short() {
		t.Skip("medida")
	}
	for _, noSandbox := range []bool{true, false} {
		if !noSandbox && !hasSystemSandbox {
			continue
		}
		s := newSupervisor(t, Config{WithoutSystemSandbox: noSandbox})
		var startups []time.Duration
		for range 10 {
			startTime := time.Now()
			p, err := s.spawn()
			if err != nil {
				t.Fatal(err)
			}
			startups = append(startups, time.Since(startTime))
			s.shutdown(p)
		}
		ctx := context.Background()
		prog := program("c1", source("m", "/p/{{id}}", crud))
		s.Handle(ctx, prog, "m", getRequest("/p/1"))
		var calls []time.Duration
		for range 500 {
			startTime := time.Now()
			if res := s.Handle(ctx, prog, "m", getRequest("/p/1")); res.Error != nil {
				t.Fatal(res.Error)
			}
			calls = append(calls, time.Since(startTime))
		}
		slices.Sort(startups)
		slices.Sort(calls)
		t.Logf("seatbelt=%v: subida p50 %v (mín %v, máx %v); pedido p50 %v, p99 %v",
			!noSandbox && s.isolation.Load() == 1, startups[len(startups)/2], startups[0], startups[len(startups)-1],
			calls[len(calls)/2], calls[len(calls)*99/100])
	}
}

// O Handle devolve resposta conferida (status, headers filtrados e corpo).
func TestHandleReturnsValidatedResponse(t *testing.T) {
	s := newSupervisor(t, Config{})
	prog := program("c1", source("m", "/", `function handle() { return {status: 418, headers: {"Set-Cookie": "a=1", "X-Ok": "1"}, body: "chá"} }`))
	res := s.Handle(context.Background(), prog, "m", getRequest("/"))
	if res.Error != nil || res.Response.Status != http.StatusTeapot || res.Response.Body != "chá" ||
		!slices.Equal(res.Response.Headers, [][2]string{{"X-Ok", "1"}, {"Content-Type", "text/plain; charset=utf-8"}}) {
		t.Errorf("Handle = %+v %+v", res.Response, res.Error)
	}
}

// Um corpo dentro do teto de 4 MiB cabe na linha do protocolo (8 MiB) mesmo
// quando é HTML: com o escape de HTML do encoding/json, cada <, > e & virava
// seis bytes, e uma página de 3 MiB passava da linha e virava "resposta
// inválida".
func TestHTMLBodyAtLimitFitsLine(t *testing.T) {
	s := newSupervisor(t, Config{Log: discard})
	ctx := context.Background()
	prog := program("c1", source("m", "/", `function handle() {
		return {headers: {'Content-Type': 'text/html'}, body: '<p>&amp;</p>'.repeat(330000)} }`))
	res := s.Handle(ctx, prog, "m", getRequest("/"))
	if res.Error != nil || res.Response == nil || len(res.Response.Body) != 12*330000 {
		t.Fatalf("Handle = %+v", res.Error)
	}
	// E o pedido de 1 MiB, que vai do pai ao trabalhador, também.
	body := strings.Repeat("<&>", dommock.MaxMockRequestBodyBytes/3)
	echo := program("c2", source("m", "/", `function handle(req) { return {body: String(req.rawBody.length)} }`))
	res = s.Handle(ctx, echo, "m", dommock.MockHTTPRequest{Method: "POST", Path: "/", Body: body,
		Headers: [][2]string{{"Content-Type", "application/x-www-form-urlencoded"}}})
	if res.Error != nil || res.Response.Body != strconv.Itoa(len(body)) {
		t.Fatalf("eco = %+v %+v", res.Response, res.Error)
	}
}

// O pai não confia no trabalhador: um filho adulterado (ver mentir, em
// main_test.go) que manda linha gigante, JSON quebrado, id de outro pedido
// ou tipo errado é morto, e o pedido recebe o erro; status, corpo e atraso
// fora da faixa viram resposta inválida; headers proibidos, com quebra de
// linha ou grandes demais e logs acima dos tetos não passam.
func TestParentDoesNotTrustWorker(t *testing.T) {
	cases := []struct {
		scenario, kind string
		dies           bool
	}{
		{"linha-gigante", dommock.MockErrorUnavailable, true},
		{"json-quebrado", dommock.MockErrorUnavailable, true},
		{"id-errado", dommock.MockErrorTimeout, true},
		{"tipo-errado", dommock.MockErrorUnavailable, true},
		{"status-999", dommock.MockErrorInvalidResponse, false},
		{"corpo-grande", dommock.MockErrorInvalidResponse, false},
		{"atraso-negativo", dommock.MockErrorInvalidResponse, false},
		{"erro-hostil", dommock.MockErrorRuntime, false},
		{"hostil", "", false},
	}
	for _, c := range cases {
		t.Run(c.scenario, func(t *testing.T) {
			s := newSupervisor(t, Config{Log: discard, WithoutSystemSandbox: true, Command: func() *exec.Cmd {
				return exec.Command(os.Args[0], "mentiroso", c.scenario)
			}})
			ctx := context.Background()
			startTime := time.Now()
			res := s.Handle(ctx, program("c1", source("m", "/", crud)), "m", getRequest("/"))
			if d := time.Since(startTime); d > callTimeout+parentGrace+time.Second {
				t.Errorf("levou %v", d)
			}
			s.mu.Lock()
			proc := s.collections["c1"].proc
			s.mu.Unlock()
			if c.dies != (proc == nil) {
				t.Errorf("trabalhador no ar depois = %v, quer morto = %v", proc != nil, c.dies)
			}
			if c.kind != "" {
				if res.Response != nil || res.Error == nil || res.Error.Kind != c.kind {
					t.Fatalf("Handle = %+v %+v, quer %s", res.Response, res.Error, c.kind)
				}
				if len(res.Error.Message) > maxMessage || res.Error.Line != 0 || res.Error.Column != 0 {
					t.Errorf("erro sem teto: %d bytes, linha %d, coluna %d", len(res.Error.Message), res.Error.Line, res.Error.Column)
				}
				return
			}
			if res.Error != nil {
				t.Fatalf("Handle = %+v", res.Error)
			}
			want := [][2]string{{"X-Ok", "sim"}, {"Content-Type", "text/plain; charset=utf-8"}}
			if !slices.Equal(res.Response.Headers, want) {
				t.Errorf("headers = %q", res.Response.Headers)
			}
			if len(res.Logs) != maxLogs {
				t.Errorf("%d logs, quer %d", len(res.Logs), maxLogs)
			}
			for _, l := range res.Logs {
				if len(l) > maxLogBytes || !utf8.ValidString(l) {
					t.Fatalf("log sem teto: %d bytes, UTF-8 válido %v", len(l), utf8.ValidString(l))
				}
			}
			// O estado que não é JSON não sai.
			if _, _, err := s.State(ctx, "c1"); err == nil {
				t.Error("State aceitou um estado que não é JSON")
			}
		})
	}
}

// discard é um logger que não escreve nada, para os testes que provocam
// avisos de propósito.
var discard = slog.New(slog.NewTextHandler(io.Discard, nil))
