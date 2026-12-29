package script

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Testes de quem tenta quebrar o sandbox de propósito: o script é dado não
// confiável, e cada caso aqui é uma forma de um script hostil (ou só
// descuidado) estragar o resultado, travar quem chamou ou alcançar o host.

// Um script que polui os protótipos de que a coleta depende não apaga os
// resultados: antes de recolher, os embutidos voltam ao que eram ao fim do
// bootstrap. Antes desta proteção, um `Object.prototype.toJSON` fazia todo o
// resultado sair como lixo — testes e variáveis perdidos, e o erro relatado
// como falha interna do Resqui.
func TestCollectResistsPollutedPrototypes(t *testing.T) {
	cases := map[string]string{
		"toJSON em Object.prototype":      `Object.prototype.toJSON = function () { return 'x'; };`,
		"toJSON em Array.prototype":       `Array.prototype.toJSON = function () { return 'x'; };`,
		"sort trocado":                    `Array.prototype.sort = function () { throw new Error('não'); };`,
		"push e splice trocados":          `Array.prototype.push = Array.prototype.splice = function () { throw new Error('não'); };`,
		"Object.keys trocado":             `Object.keys = function () { throw new Error('não'); };`,
		"String global apagado":           `String = null; Object = null;`,
		"JSON.stringify trocado":          `JSON.stringify = function () { return '"mentira"'; };`,
		"slice de texto trocado":          `String.prototype.slice = function () { throw new Error('não'); };`,
		"setter disabled no protótipo":    `Object.defineProperty(Object.prototype, 'disabled', {set() { throw new Error('não'); }, configurable: true});`,
		"getter de índice no protótipo":   `Object.defineProperty(Array.prototype, '0', {get() { throw new Error('não'); }, set() { throw new Error('não'); }, configurable: true});`,
		"iterador de Array trocado":       `Array.prototype[Symbol.iterator] = function () { throw new Error('não'); };`,
		"Function.prototype.call trocado": `Function.prototype.call = function () { throw new Error('não'); };`,
	}
	for name, pollution := range cases {
		t.Run(name, func(t *testing.T) {
			out := runPreScript(`
				pm.test('antes', () => {});
				pm.environment.set('token', 'abc');
				pm.request.headers.add({key: 'X-Assinatura', value: 'sig'});
				tests['legado'] = true;
			` + pollution)
			if out.Err != nil {
				t.Fatalf("a coleta falhou: %+v", out.Err)
			}
			if len(out.Tests) != 2 || out.Tests[0].Name != "antes" || out.Tests[1].Name != "legado" {
				t.Errorf("testes: %+v", out.Tests)
			}
			if len(out.Mutations.Environment) != 1 || out.Mutations.Environment[0].Text != "abc" {
				t.Errorf("mutações: %+v", out.Mutations)
			}
			if out.Request == nil || !out.RequestChanged || out.Request.Header[len(out.Request.Header)-1].Key != "X-Assinatura" {
				t.Errorf("requisição: %+v (mudou=%v)", out.Request, out.RequestChanged)
			}
		})
	}

	// `tests` estragado não leva junto os resultados de pm.test.
	out := runScript(`pm.test('antes', () => {}); tests = new Proxy({}, {ownKeys() { throw new Error('x'); }});`)
	if out.Err == nil || out.Err.Kind != ErrRuntime || !strings.Contains(out.Err.Message, "tests[...]") {
		t.Errorf("erro: %+v", out.Err)
	}
	if len(out.Tests) != 1 || out.Tests[0].Name != "antes" {
		t.Errorf("os testes de pm.test se perderam: %+v", out.Tests)
	}

	// O que não dá para desfazer (o protótipo foi congelado depois de
	// adulterado) é acusado como erro do script, pelo nome — nunca como falha
	// interna do Resqui.
	out = runScript(`pm.test('antes', () => {}); Array.prototype.toJSON = () => 1; Object.freeze(Array.prototype);`)
	if out.Err == nil || out.Err.Kind != ErrRuntime || !strings.Contains(out.Err.Message, "congelou") {
		t.Errorf("erro: %+v", out.Err)
	}
}

// Os construtores de bytes alocam de uma vez o que o tamanho pedir, numa
// função nativa que o prazo não interrompe: têm teto, como repeat e fill. O
// uso legítimo continua igual — instanceof, extends, estáticos, constructor.
func TestTypedArrayCap(t *testing.T) {
	out, elapsed := runScriptWith(5*time.Second, `
		const barra = (f) => { try { f(); return 'passou'; } catch (e) { return e.name + ': ' + e.message; } };
		pm.test('alocações gigantes são barradas', () => {
			for (const f of [() => new Uint8Array(2e9), () => new ArrayBuffer(3e9), () => new Float64Array(3e8),
				() => new Uint32Array({length: 1e9}), () => Buffer.alloc(2e9), () => new BigUint64Array(1e9)]) {
				pm.expect(barra(f)).to.match(/^RangeError: /);
			}
		});
		pm.test('uso legítimo continua igual', () => {
			const a = new Uint8Array(1024);
			pm.expect(a).to.be.instanceOf(Uint8Array);
			pm.expect(a.constructor === Uint8Array).to.be.true;
			pm.expect(Uint8Array.from([1, 2, 3])).to.eql(new Uint8Array([1, 2, 3]));
			pm.expect(Uint8Array.BYTES_PER_ELEMENT).to.equal(1);
			pm.expect(Float64Array.name).to.equal('Float64Array');
			pm.expect(ArrayBuffer.isView(a)).to.be.true;
			pm.expect(new ArrayBuffer(8)).to.be.instanceOf(ArrayBuffer);
			pm.expect(new Uint8Array(new ArrayBuffer(16), 4, 8).length).to.equal(8);
			pm.expect(Buffer.from('oi')).to.be.instanceOf(Uint8Array);
			class Meu extends Uint8Array {}
			pm.expect(new Meu(4)).to.be.instanceOf(Uint8Array);
			pm.expect(new Meu(4).subarray(1).length).to.equal(3);
			pm.expect(() => Uint8Array(4)).to.throw(TypeError);
		});
	`)
	requireAllPassed(t, out, 2)
	if elapsed > 2*time.Second {
		t.Errorf("a recusa levou %s: alguma alocação aconteceu", elapsed)
	}
}

// Formas hostis de não terminar que TestInfiniteLoopIsInterrupted não cobre:
// todas param dentro do prazo, com erro claro, sem abandono.
func TestHostileFormsStopWithinTimeout(t *testing.T) {
	cases := map[string]string{
		"console.log em laço":                `while (true) console.log('x');`,
		"console.log e clear em laço":        `for (;;) { console.log('x'.repeat(1000)); console.clear(); }`,
		"await em laço":                      `for (;;) await null;`,
		"promise viva por intervalo":         `await new Promise(() => { setInterval(() => {}, 5); });`,
		"temporizador que se reagenda":       `(function f() { setTimeout(f, 0); })();`,
		"replaceIn em laço":                  `pm.variables.set('a', '{{b}}'); pm.variables.set('b', 'x'); for (;;) pm.variables.replaceIn('{{a}}{{a}}');`,
		"getter que nunca retorna na coleta": `Object.defineProperty(pm.request, 'method', {get() { for (;;) {} }});`,
	}
	const timeout = 300 * time.Millisecond
	for name, code := range cases {
		t.Run(name, func(t *testing.T) {
			in := preInput(code)
			in.Timeout = timeout
			started := time.Now()
			out := testEngine.Run(context.Background(), in)
			elapsed := time.Since(started)
			if out.Err == nil || out.Abandoned {
				t.Fatalf("esperava erro sem abandono, veio %+v (abandonado=%v)", out.Err, out.Abandoned)
			}
			if out.Err.Message == "" {
				t.Error("erro sem mensagem")
			}
			if elapsed >= timeout+abandonGrace {
				t.Errorf("levou %s para parar um prazo de %s", elapsed, timeout)
			}
		})
	}
}

// Um milhão de temporizadores não chega a existir: o teto (10.000) é acusado
// com a mensagem dele. Os dez mil que couberam continuam pendentes e seguram
// o script até o prazo, como no Postman (a execução só acaba quando os
// pendentes acabam) — mas o erro relatado é o do teto, e não o do prazo.
func TestMillionTimers(t *testing.T) {
	const timeout = 300 * time.Millisecond
	out, elapsed := runScriptWith(timeout, `for (let i = 0; i < 1e6; i++) setTimeout(() => {}, 1e6);`)
	if out.Err == nil || out.Err.Kind != ErrRuntime || !strings.Contains(out.Err.Message, "limite de 10000 temporizadores") ||
		!strings.Contains(out.Err.Message, "pendentes mantiveram o script rodando") {
		t.Fatalf("erro: %+v", out.Err)
	}
	if elapsed >= timeout+abandonGrace {
		t.Errorf("levou %s", elapsed)
	}
}

// pm.sendRequest em laço, contra um servidor que demora: o teto de 50 é
// acusado, e as requisições penduradas são canceladas pelo prazo.
func TestSendRequestLoopAgainstSlowServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()
	engine := New(Options{Sender: &httpSender{}, Dynamic: &testGenerator{}})
	in := testInput(`for (;;) pm.sendRequest('` + srv.URL + `', () => {});`)
	in.Timeout = 300 * time.Millisecond
	started := time.Now()
	out := engine.Run(context.Background(), in)
	if out.Err == nil || !strings.Contains(out.Err.Message, "limite de 50 requisições") {
		t.Fatalf("erro: %+v", out.Err)
	}
	if d := time.Since(started); d > time.Second {
		t.Errorf("as requisições penduradas seguraram o script por %s", d)
	}
}

// Nenhum objeto de Go chega ao script: tudo que as funções do host devolvem
// — erros inclusive — é valor comum de JavaScript, e o construtor de função
// alcançado por qualquer caminho só enxerga o global do próprio sandbox.
func TestNoHostLeakViaIndirectPath(t *testing.T) {
	out := runScript(`
		const G = globalThis;
		const caminhos = [
			() => atob.constructor('return this')(),
			() => setTimeout.constructor('return this')(),
			() => pm.test.constructor('return this')(),
			() => crypto.getRandomValues.constructor('return this')(),
			() => (async () => {}).constructor('return this')(),
			() => Object.getPrototypeOf(function* () {}).constructor('return this')().next().value,
			() => eval('this'),
			() => (0, eval)('this'),
		];
		pm.test('todo construtor de função devolve o global do sandbox', () => {
			for (const c of caminhos) { const g = c(); if (g instanceof Promise) continue; pm.expect(g).to.equal(G); }
		});
		pm.test('erros do host são Error comuns, sem valor de Go', () => {
			const erros = [];
			const pega = (f) => { try { f(); } catch (e) { erros.push(e); } };
			pega(() => crypto.getRandomValues(new Float32Array(1)));
			pega(() => new TextDecoder('ebcdic'));
			pega(() => Buffer.from('x').toString('rot13'));
			pega(() => require('xml2js').parseString('<a', (e) => { throw e; }));
			pega(() => require('csv-parse/lib/sync')('a', {delimiter: 'ab'}));
			pega(() => setTimeout('código em texto'));
			pm.expect(erros.length).to.be.above(3);
			for (const e of erros) {
				pm.expect(e).to.be.instanceOf(Error);
				pm.expect(Object.getOwnPropertyNames(e).filter((k) => k !== 'stack' && k !== 'message' && k !== 'name')).to.eql([]);
				pm.expect(e.value).to.be.undefined;
			}
		});
		pm.test('o que o host devolve é dado comum', () => {
			pm.expect(Object.getPrototypeOf(new TextEncoder().encode('é').buffer)).to.equal(ArrayBuffer.prototype);
			pm.expect(typeof crypto.randomUUID()).to.equal('string');
			pm.expect(typeof xml2Json('<a>1</a>')).to.equal('object');
			pm.expect(Object.getPrototypeOf(xml2Json('<a>1</a>'))).to.equal(Object.prototype);
		});
		pm.test('sem ambiente, disco nem relógio próprio do host', () => {
			for (const n of ['process', 'require.cache', 'module', 'Deno', 'Bun', '__filename']) {
				pm.expect(eval('typeof ' + n.split('.')[0] === 'require' ? 'require.cache' : 'typeof ' + n)).to.not.equal('object');
			}
			pm.expect(require.cache).to.be.undefined;
			pm.expect(require.resolve).to.be.undefined;
		});
	`)
	requireAllPassed(t, out, 4)
}

// Um script cujo nome coincide com o do bootstrap não faz a posição do erro
// apontar uma linha nossa.
func TestScriptNameDoesNotCollideWithBootstrap(t *testing.T) {
	for _, name := range []string{bootstrapName} {
		in := testInput("\n\nnull.x;")
		in.Name = name
		out := testEngine.Run(context.Background(), in)
		if out.Err == nil || out.Err.Line != 3 {
			t.Errorf("%s: erro %+v", name, out.Err)
		}
	}
}

// Cinquenta execuções em paralelo, misturando os caminhos que tocam
// goroutines (temporizadores, pm.sendRequest, prazo estourado), não se
// misturam nem correm (vale sob -race), e ao fim não sobra goroutine presa.
func TestFiftyParallelNoLeakedGoroutines(t *testing.T) {
	srv := echoServer(t)
	engine := New(Options{Sender: &httpSender{}, Dynamic: &testGenerator{}})
	before := runtime.NumGoroutine()

	const n = 50
	var wg sync.WaitGroup
	errs := make(chan string, n)
	for i := range n {
		wg.Go(func() {
			code := `
				const eu = pm.variables.get('eu');
				pm.environment.set('quem', eu);
				await new Promise((r) => setTimeout(r, 2));
				const r = await pm.sendRequest('` + srv.URL + `/eco?eu=' + eu);
				pm.test('eu ' + eu, () => { pm.expect(pm.environment.get('quem')).to.equal(eu); pm.expect(r.code).to.equal(200); });
			`
			if i%10 == 0 {
				code = `pm.test('preso ' + pm.variables.get('eu'), () => {}); while (true) {}`
			}
			in := testInput(code)
			in.Timeout = 3 * time.Second
			if i%10 == 0 {
				// O prazo conta desde a criação do runtime. Com a máquina
				// carregada (cinquenta execuções em paralelo, sob -race, ao lado
				// dos testes dos outros pacotes), 100 ms venciam antes de o script
				// chegar ao pm.test, e o teste falhava sem defeito nenhum. Dois
				// segundos deixam folga e continuam provando a interrupção.
				in.Timeout = 2 * time.Second
			}
			in.Scopes.Local = []Variable{{Key: "eu", Value: float64(i)}}
			out := engine.Run(context.Background(), in)
			switch {
			case i%10 == 0 && (out.Err == nil || out.Err.Kind != ErrTimeout || len(out.Tests) != 1):
				errs <- "execução presa: " + out.Err.Error()
			case i%10 != 0 && (out.Err != nil || len(out.Tests) != 1 || !out.Tests[0].Passed):
				errs <- "execução comum falhou"
			}
		})
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	if s := engine.Stats(); s.Running != 0 || s.Abandoned != 0 || s.Runs != n {
		t.Errorf("contadores: %+v", s)
	}

	// As goroutines de cada execução (a do script, o vigia, as de envio) já
	// terminaram; as do cliente HTTP ociosas fecham com o servidor.
	srv.CloseClientConnections()
	http.DefaultClient.CloseIdleConnections()
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before {
		buf := make([]byte, 1<<16)
		t.Errorf("sobraram %d goroutines:\n%s", after-before, buf[:runtime.Stack(buf, true)])
	}
}

// Nenhum log do Engine traz o código do script, o valor de uma variável ou o
// texto de um erro do script — é onde moram os segredos do usuário.
func TestLogsContainNoSecrets(t *testing.T) {
	var buf strings.Builder
	var mu sync.Mutex
	log := slog.New(slog.NewTextHandler(syncWriter{&mu, &buf}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	engine := New(Options{Logger: log, Dynamic: &testGenerator{}})
	codes := []string{
		`const s = 'SEGREDO-NO-CODIGO'; pm.environment.set('k', pm.environment.get('token'));`,
		`throw new Error('SEGREDO-NO-ERRO ' + pm.environment.get('token'));`,
		`console.log(pm.environment.get('token')); while (true) {}`,
		`for (let i = 0; i < 2000; i++) console.log('SEGREDO-NO-CONSOLE');`,
		`pm.test('SEGREDO-NO-TESTE', () => { throw new Error(pm.environment.get('token')); });`,
	}
	for _, c := range codes {
		in := testInput(c)
		in.Name = "script"
		in.Timeout = 200 * time.Millisecond
		in.Scopes.Environment = []Variable{{Key: "token", Value: "SEGREDO-NA-VARIAVEL"}}
		engine.Run(context.Background(), in)
	}
	// Falha interna: um valor que não serializa, vindo de quem chama.
	in := testInput(`1`)
	in.Scopes.Local = []Variable{{Key: "canal", Value: make(chan int)}}
	if out := engine.Run(context.Background(), in); out.Err == nil || out.Err.Kind != ErrInternal {
		t.Errorf("esperava falha interna: %+v", out.Err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(buf.String(), "script executado") || !strings.Contains(buf.String(), "interrompido pelo prazo") {
		t.Fatalf("os logs esperados não apareceram:\n%s", buf.String())
	}
	if strings.Contains(buf.String(), "SEGREDO") {
		t.Errorf("um log trouxe conteúdo do script:\n%s", buf.String())
	}
}

type syncWriter struct {
	mu *sync.Mutex
	b  *strings.Builder
}

func (e syncWriter) Write(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.b.Write(p)
}

// Casos restantes de conformidade com a API pm.
func TestRemainingConformance(t *testing.T) {
	out := runScript(`
		pm.test('skipRequest não existe depois da resposta', () => {
			pm.expect(pm.execution.skipRequest).to.be.undefined;
			pm.expect(() => pm.execution.skipRequest()).to.throw(TypeError);
		});
		pm.test('clearEnvironmentVariables legado limpa o ambiente', () => {
			postman.clearEnvironmentVariables();
			pm.expect(pm.environment.get('token')).to.be.undefined;
			pm.expect(environment.token).to.be.undefined;
		});
		pm.test('removeHeader com e sem diferenciar maiúsculas', () => {
			pm.request.removeHeader('accept');
			pm.expect(pm.request.headers.has('Accept')).to.be.true;
			pm.request.removeHeader('accept', {ignoreCase: true});
			pm.expect(pm.request.headers.has('Accept')).to.be.false;
		});
		pm.test('set com tipo converte na entrada e na saída', () => {
			pm.variables.set('n', '5', 'number');
			pm.expect(pm.variables.get('n')).to.equal(5);
			pm.variables.set('o', {a: 1}, 'object');
			pm.expect(pm.variables.get('o')).to.eql({a: 1});
		});
		pm.test('unauthorised é apelido de unauthorized', () => {
			pm.expect(() => pm.response.to.be.unauthorised).to.throw("expected response to have status reason 'UNAUTHORIZED' but got 'OK'");
		});
	`)
	requireAllPassed(t, out, 5)
	if len(out.Mutations.Environment) == 0 || out.Mutations.Environment[0].Op != MutationUnset {
		t.Errorf("clearEnvironmentVariables não voltou como unset: %+v", out.Mutations.Environment)
	}
}
