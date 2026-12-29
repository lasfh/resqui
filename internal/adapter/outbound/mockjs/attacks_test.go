package mockjs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/mock"
)

// Ataques contra o trabalhador real: nenhum pode derrubar o processo do Resqui.
func TestAttacksStayContainedInWorker(t *testing.T) {
	cases := []struct {
		name, code string
		// tipos aceitos para o erro: a morte por memória e o kill pelo
		// prazo dependem de qual chega primeiro numa máquina lenta (-race).
		kinds []string
		// sobrevive diz se o trabalhador segue vivo (o Interrupt resolve) e
		// o estado continua: "sim", "não" ou "talvez" (quando depende de
		// quem chega primeiro, o vigia de memória ou o Interrupt).
		survives string
	}{
		{"laço infinito", `while (true) {}`, []string{mock.MockErrorTimeout}, "sim"},
		{"laço em finally", `try { while (true) {} } finally { while (true) {} }`, []string{mock.MockErrorTimeout}, "sim"},
		{"alocação sem fim", `const a = []; while (true) a.push(new Array(1 << 20).fill(1))`,
			[]string{mock.MockErrorMemory, mock.MockErrorTimeout}, "talvez"},
		{"corda achatada", `let s = 'ab'; for (let i = 0; i < 31; i++) s += s; s.indexOf('z')`,
			[]string{mock.MockErrorMemory, mock.MockErrorTimeout, mock.MockErrorUnavailable}, "talvez"},
		{"new RegExp aninhada", `new RegExp('('.repeat(1e6) + 'a' + ')'.repeat(1e6))`,
			[]string{mock.MockErrorMemory, mock.MockErrorTimeout, mock.MockErrorUnavailable, mock.MockErrorRuntime}, "talvez"},
		{"bind encadeado", `let f = function () {}; for (let i = 0; i < 1e5; i++) f = f.bind(null); f()`,
			[]string{mock.MockErrorMemory, mock.MockErrorTimeout, mock.MockErrorUnavailable}, "talvez"},
		{"array aninhado no toLocaleString", `let a = []; for (let i = 0; i < 1e6; i++) a = [a]; a.toLocaleString()`,
			[]string{mock.MockErrorMemory, mock.MockErrorTimeout, mock.MockErrorUnavailable, mock.MockErrorRuntime}, "talvez"},
		{"recursão", `(function f() { return f() })()`, []string{mock.MockErrorRuntime}, "sim"},
		{"regex catastrófica", `/(a+)+$/.test('a'.repeat(40) + '!')`, []string{mock.MockErrorRuntime, mock.MockErrorTimeout}, "sim"},
		{"saída gigante", `return {body: 'x'.repeat(5 << 20)}`, []string{mock.MockErrorInvalidResponse}, "sim"},
		{"saída gigante em JSON", `return {body: {s: 'x'.repeat(5 << 20)}}`, []string{mock.MockErrorInvalidResponse}, "sim"},
		{"corda no corpo", `let s = 'x'; for (let i = 0; i < 40; i++) s += s; return {body: s}`, []string{mock.MockErrorInvalidResponse}, "sim"},
		{"corda no header", `let s = 'x'; for (let i = 0; i < 40; i++) s += s; return {headers: {a: s}}`, []string{mock.MockErrorInvalidResponse}, "sim"},
		{"corda no status", `let s = 'x'; for (let i = 0; i < 40; i++) s += s; return {status: s}`, []string{mock.MockErrorInvalidResponse}, "sim"},
		{"corda lançada", `let s = 'x'; for (let i = 0; i < 40; i++) s += s; throw s`, []string{mock.MockErrorRuntime}, "sim"},
		{"corda no log", `let s = 'x'; for (let i = 0; i < 40; i++) s += s; ctx.log(s, {s}); return {}`, nil, "sim"},
		{"require", `require('fs')`, []string{mock.MockErrorRuntime}, "sim"},
		{"fetch", `fetch('http://127.0.0.1/')`, []string{mock.MockErrorRuntime}, "sim"},
		{"process", `process.env`, []string{mock.MockErrorRuntime}, "sim"},
		// setTimeout para no teto de temporizadores e não sobrevive à resposta.
		{"um milhão de setTimeout", `for (let i = 0; i < 1e6; i++) setTimeout(() => {}, 1)`, []string{mock.MockErrorRuntime}, "sim"},
		{"um milhão de setInterval", `for (let i = 0; i < 1e6; i++) setInterval(() => {}, 0)`, []string{mock.MockErrorRuntime}, "sim"},
		{"import", `return import('fs')`, []string{mock.MockErrorRuntime, mock.MockErrorSyntax}, "sim"},
		{"promessa pendente", `return new Promise(() => {})`, []string{mock.MockErrorRuntime}, "sim"},
		// O parser do goja leria do disco o arquivo de um sourceMappingURL;
		// /dev/zero travaria o trabalhador. O código compila sem ler nada, e
		// o eval também.
		{"mapa de fonte", "eval('1\\n//# sourceMappingURL=/dev/zero');\n//# sourceMappingURL=/dev/zero", nil, "sim"},
	}
	s := newSupervisor(t, Config{Log: discard})
	s.pause = 0
	// Sem recuo e sem disjuntor: aqui o assunto é cada ataque, não a pausa.
	s.backoffs = []time.Duration{0}
	ctx := context.Background()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id := "c-" + c.name
			prog := program(id,
				source("ataque", "/ataque", "function handle(req, ctx) { "+c.code+"\n; return {} }"),
				source("conta", "/conta", crud))
			// O estado do mock antes do ataque.
			if res := s.Handle(ctx, prog, "conta", mock.MockHTTPRequest{Method: "POST", Path: "/conta"}); res.Error != nil {
				t.Fatalf("antes: %+v", res.Error)
			}
			startTime := time.Now()
			res := s.Handle(ctx, prog, "ataque", getRequest("/ataque"))
			duration := time.Since(startTime)
			if c.kinds == nil {
				if res.Error != nil {
					t.Fatalf("erro = %+v", res.Error)
				}
			} else if res.Error == nil || !containsKind(c.kinds, res.Error.Kind) {
				t.Fatalf("ataque = %+v %+v (quer %v)", res.Response, res.Error, c.kinds)
			}
			if duration > callTimeout+parentGrace+2*time.Second {
				t.Errorf("o ataque levou %v", duration)
			}
			// O trabalhador volta, e o estado sobrevive só se ele não morreu.
			after := s.Handle(ctx, prog, "conta", getRequest("/conta"))
			want := map[string]bool{`{"n":0}`: c.survives != "sim", `{"n":1}`: c.survives != "não"}
			if after.Error != nil || !want[after.Response.Body] {
				t.Errorf("depois do ataque = %+v %+v (sobrevive: %s)", after.Response, after.Error, c.survives)
			}
			t.Logf("%s: %v em %v", c.name, errorKind(res.Error), duration.Round(time.Millisecond))
			s.Stop(id)
		})
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	t.Logf("memória deste processo depois dos ataques: %d MiB", m.Sys>>20)
}

func containsKind(kinds []string, kind string) bool {
	for _, t := range kinds {
		if t == kind {
			return true
		}
	}
	return false
}

func errorKind(e *mock.MockCodeError) string {
	if e == nil {
		return "sem erro"
	}
	return e.Kind
}

// O trabalhador deve sair quando stdin fecha mesmo preso em chamada nativa
// (ex.: Resqui morto por kill -9).
func TestWorkerExitsWhenInputClosesMidCall(t *testing.T) {
	cmd := testCommand()()
	prepareCommand(cmd)
	p, err := startProcess(cmd, testVersion)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.shutdown)
	code := `function handle() { let a = []; for (let i = 0; i < 1e5; i++) a = [a]; JSON.stringify(a); return {} }`
	if r, err := p.request(parentMessage{T: msgLoad, Sources: []programSource{{ID: "m", Code: code}}}, loadTimeout); err != nil || len(r.Erros) > 0 {
		t.Fatalf("carregar: %v %+v", err, r)
	}
	// A chamada vai sem esperar a resposta: a entrada fecha com o
	// trabalhador dentro do stringify.
	line, _ := json.Marshal(parentMessage{T: msgCall, ID: 99, Mock: "m", Req: `{"method":"GET","path":"/"}`, Con: 1})
	if _, err := p.stdin.Write(append(line, '\n')); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	select {
	case l := <-p.lines:
		t.Fatalf("a chamada terminou antes de a entrada fechar (o teste não prova nada): %s", l)
	default:
	}
	closedAt := time.Now()
	_ = p.stdin.Close()
	select {
	case <-p.done:
	case <-time.After(2 * time.Second):
		t.Fatal("o trabalhador continuou vivo 2 s depois de a entrada fechar")
	}
	// Saída 0 é a do fim da entrada; o vigia de memória sairia com 3.
	if p.exitCode != 0 {
		t.Errorf("saída %d, quer 0 (fim da entrada)", p.exitCode)
	}
	t.Logf("saiu %v depois de a entrada fechar", time.Since(closedAt).Round(time.Millisecond))
}

// Um estado que passa do teto não sai pelo State, e o Reset o volta ao
// inicial.
func TestOversizedState(t *testing.T) {
	s := newSupervisor(t, Config{})
	ctx := context.Background()
	prog := program("c1", source("m", "/", `function handle(req, ctx) {
		ctx.state.lixo = []; for (let i = 0; i < 5; i++) ctx.state.lixo.push('x'.repeat(1 << 20)); return {} }`))
	prog.Seed = `{"a":1}`
	if res := s.Handle(ctx, prog, "m", getRequest("/")); res.Error != nil {
		t.Fatal(res.Error)
	}
	if _, isAlive, err := s.State(ctx, "c1"); err == nil || !isAlive || !contains(err.Error(), "4 MiB") {
		t.Errorf("State = %v %v", isAlive, err)
	}
	if err := s.Reset(ctx, prog); err != nil {
		t.Fatal(err)
	}
	if state, _, err := s.State(ctx, "c1"); err != nil || state != `{"a":1}` {
		t.Errorf("depois do Reset = %q %v", state, err)
	}
}

// O disjuntor: mortes demais no último minuto pausam o mock (503 com
// Retry-After), sem subir trabalhador; mudar o código ou o Reset o fecham.
func TestCircuitBreaker(t *testing.T) {
	s := newSupervisor(t, Config{Log: discard, WithoutSystemSandbox: true})
	s.backoffs = []time.Duration{0}
	ctx := context.Background()
	killer := `function handle() { let s = 'ab'; for (let i = 0; i < 29; i++) s += s; s.indexOf('z'); return {} }`
	prog := program("c1", source("m", "/", killer))
	for i := range deathsToPause {
		res := s.Handle(ctx, prog, "m", getRequest("/"))
		if res.Error == nil || res.Error.Kind == mock.MockErrorUnavailable && contains(res.Error.Message, "pausado") {
			t.Fatalf("morte %d = %+v", i, res.Error)
		}
	}
	res := s.Handle(ctx, prog, "m", getRequest("/"))
	if res.Error == nil || !contains(res.Error.Message, "pausado por 30 s") || res.RetryAfter <= 0 {
		t.Fatalf("depois de %d mortes = %+v", deathsToPause, res)
	}
	s.mu.Lock()
	aliveList := len(s.aliveProcs)
	s.mu.Unlock()
	if aliveList != 0 {
		t.Errorf("%d trabalhadores no ar com o disjuntor aberto", aliveList)
	}
	// O código mudou: o disjuntor fecha.
	fresh := program("c1", source("m", "/", crud))
	if res := s.Handle(ctx, fresh, "m", getRequest("/")); res.Error != nil {
		t.Errorf("com o código novo = %+v", res.Error)
	}
	// E o Reset também (o "Reiniciar" da pessoa).
	for range deathsToPause {
		s.Handle(ctx, prog, "m", getRequest("/"))
	}
	if res := s.Handle(ctx, prog, "m", getRequest("/")); res.Error == nil || !contains(res.Error.Message, "pausado") {
		t.Fatalf("segunda pausa = %+v", res.Error)
	}
	if err := s.Reset(ctx, prog); err != nil {
		t.Fatal(err)
	}
	if res := s.Handle(ctx, prog, "m", getRequest("/")); res.Error != nil && contains(res.Error.Message, "pausado") {
		t.Errorf("depois do Reset = %+v", res.Error)
	}
}

// Sob o Seatbelt, o trabalhador não lê arquivo do usuário, não lista a
// HOME, não escreve, não abre soquete e não executa outro programa — e o
// fuso horário continua o da máquina. Sem o perfil, a mesma sonda consegue
// tudo: é o controle de que a sonda funciona.
func TestSeatbeltDeniesDiskNetworkAndExec(t *testing.T) {
	if !hasSystemSandbox {
		t.Skip("sem sandbox do sistema nesta plataforma")
	}
	filePath := filepath.Join(t.TempDir(), "segredo.txt")
	if err := os.WriteFile(filePath, []byte("segredo"), 0o600); err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	target := strings.TrimPrefix(srv.URL, "http://")
	_, tzOffset := time.Now().Zone()

	probe := func(sandbox bool) map[string]string {
		cmd := exec.Command(os.Args[0], "sonda-so", filePath, home, target)
		if sandbox {
			if cmd, err = wrapInSandbox(cmd); err != nil {
				t.Fatal(err)
			}
		}
		prepareCommand(cmd)
		outBuf, err := cmd.Output()
		if err != nil {
			t.Fatalf("sonda (sandbox=%v): %v", sandbox, err)
		}
		var res map[string]string
		if err := json.Unmarshal(outBuf, &res); err != nil {
			t.Fatalf("sonda: %v %s", err, outBuf)
		}
		return res
	}
	without, with := probe(false), probe(true)
	for _, k := range []string{"ler", "listar", "escrever", "rede", "exec"} {
		if without[k] != "ok" {
			t.Errorf("sem o perfil, %s = %s (a sonda não funciona)", k, without[k])
		}
		if !strings.HasPrefix(with[k], "negado") {
			t.Errorf("sob o perfil, %s = %s", k, with[k])
		}
	}
	if with["fuso"] != fmt.Sprint(tzOffset) || without["fuso"] != fmt.Sprint(tzOffset) {
		t.Errorf("fuso: máquina %d, sem perfil %s, com perfil %s", tzOffset, without["fuso"], with["fuso"])
	}
	t.Logf("sob o perfil: %v", with)
}

// No supervisor de verdade, o trabalhador sobe sob o Seatbelt. Os casos em
// que ele falta estão em system_darwin_test.go.
func TestSeatbeltBestEffort(t *testing.T) {
	if !hasSystemSandbox {
		t.Skip("sem sandbox do sistema nesta plataforma")
	}
	processOnly(t)
	s := newSupervisor(t, Config{})
	if res := s.Handle(context.Background(), program("c1", source("m", "/", crud)), "m", getRequest("/")); res.Error != nil {
		t.Fatal(res.Error)
	}
	if s.isolation.Load() != isolationActive {
		t.Errorf("isolamento = %d, quer ativo", s.isolation.Load())
	}
	// Um comando que não existe: a subida sob o perfil falha, e a sem perfil
	// também — o supervisor falha fechado, com o motivo, e não culpa o
	// Seatbelt: a próxima subida volta a tentar com ele.
	badSup := newSupervisor(t, Config{Log: discard, Command: func() *exec.Cmd {
		return exec.Command(filepath.Join(t.TempDir(), "nao-existe"), WorkerCommand)
	}})
	res := badSup.Handle(context.Background(), program("c1", source("m", "/", crud)), "m", getRequest("/"))
	if res.Error == nil || res.Error.Kind != mock.MockErrorUnavailable || badSup.isolation.Load() != isolationUnknown {
		t.Errorf("Handle = %+v, isolamento %d", res.Error, badSup.isolation.Load())
	}
}
