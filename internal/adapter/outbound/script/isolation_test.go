package script

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
)

// Testes de isolamento e limites do sandbox (incluindo o que não dá para
// interromper dentro do processo).

// Um laço infinito de JavaScript é cortado no prazo, onde quer que esteja — e
// o try/catch/finally do script não consegue segurar a interrupção.
func TestInfiniteLoopIsInterrupted(t *testing.T) {
	cases := map[string]string{
		"while direto":            `while (true) {}`,
		"dentro de try/catch":     `try { while (true) {} } catch (e) { while (true) {} } finally { console.log('finally rodou'); }`,
		"microtarefas sem fim":    `function f() { Promise.resolve().then(f); } f();`,
		"em callback de timer":    `setTimeout(() => { for (;;) {} }, 1);`,
		"em pm.test":              `pm.test('preso', () => { while (true) {} });`,
		"recursão por trampolim":  `function f() { setImmediate(f); } f();`,
		"intervalo esquecido":     `setInterval(() => {}, 1);`,
		"gerando código com eval": `eval('while (true) {}');`,
	}
	for name, code := range cases {
		t.Run(name, func(t *testing.T) {
			out, elapsed := runScriptWith(100*time.Millisecond, `console.log('começou');`+code)
			if out.Err == nil || out.Err.Kind != ErrTimeout || out.Abandoned {
				t.Fatalf("esperava erro de prazo sem abandono, veio %+v (abandonado=%v)", out.Err, out.Abandoned)
			}
			// Folga generosa para máquina carregada (e -race); o que não pode
			// é chegar à tolerância de abandono, sinal de que a interrupção
			// não funcionou.
			if elapsed >= 100*time.Millisecond+abandonGrace {
				t.Errorf("levou %s para parar um prazo de 100ms", elapsed)
			}
			if len(out.Console) < 1 || out.Console[0].Message != "começou" {
				t.Errorf("o que foi feito antes do prazo se perdeu: %+v", out.Console)
			}
			if strings.Contains(consoleLines(out), "finally rodou") {
				t.Error("o finally do script rodou depois da interrupção")
			}
		})
	}
	// O teste preso dentro de pm.test aparece como falha, em vez de sumir.
	out, _ := runScriptWith(100*time.Millisecond, `pm.test('preso', () => { while (true) {} });`)
	if len(out.Tests) != 1 || out.Tests[0].Passed || !strings.Contains(out.Tests[0].Error.Message, "interrompido") {
		t.Errorf("teste interrompido: %+v", out.Tests)
	}
}

// A recursão infinita é barrada pelo limite de pilha — inclusive quando passa
// por funções nativas, e inclusive a de arrays aninhados virando texto, que só
// é contável por causa do join embrulhado no bootstrap.
func TestRecursionHasLimit(t *testing.T) {
	cases := map[string]string{
		"direta":                `function r() { return r() + 1; } r();`,
		"mútua":                 `function a() { b(); } function b() { a(); } a();`,
		"via forEach nativo":    `function f() { [1].forEach(f); } f();`,
		"via getter":            `const o = {get x() { return this.x; }}; o.x;`,
		"via Proxy":             `const p = new Proxy({}, {get(t, k, r) { return r[k]; }}); p.x;`,
		"via toString":          `const o = {toString() { return String(this); }}; String(o);`,
		"via toJSON":            `const o = {toJSON() { return JSON.stringify(this); }}; JSON.stringify(o);`,
		"arrays aninhados":      `let a = [], c = a; for (let i = 0; i < 300000; i++) { const b = []; c.push(b); c = b; } String(a);`,
		"template com aninhado": "let a = [], c = a; for (let i = 0; i < 300000; i++) { const b = []; c.push(b); c = b; } `${a}`;",
	}
	for name, code := range cases {
		t.Run(name, func(t *testing.T) {
			out, _ := runScriptWith(10*time.Second, code)
			if out.Err == nil || out.Err.Name != "RangeError" || out.Err.Message != "Maximum call stack size exceeded" {
				t.Errorf("esperava RangeError de pilha, veio %+v", out.Err)
			}
		})
	}
}

// A profundidade que as bibliotecas precisam cabe com folga no limite.
func TestStackLimitAllowsLegitimateUse(t *testing.T) {
	out, _ := runScriptWith(10*time.Second, `
		function fundo(n) { return n === 0 ? {folha: true} : {filho: fundo(n - 1)}; }
		const a = fundo(200), b = fundo(200);
		pm.test('deep equal de 200 níveis', () => pm.expect(a).to.eql(b));
		pm.test('recursão de 1500 níveis', () => { const f = (n) => (n === 0 ? 0 : 1 + f(n - 1)); pm.expect(f(1500)).to.equal(1500); });
		pm.test('array aninhado raso vira texto', () => pm.expect(String([1, [2, [3, [4]]]])).to.equal('1,2,3,4'));
	`)
	requireTests(t, out, "deep equal de 200 níveis=ok", "recursão de 1500 níveis=ok", "array aninhado raso vira texto=ok")
}

// LIMITE HONESTO Nº 1: a interrupção não entra em código nativo. Uma regex com
// retrocesso catastrófico roda até o tempo máximo de regex (1 s), e Run só
// volta antes porque desiste de esperar.
func TestCatastrophicRegexIsNotInterruptible(t *testing.T) {
	if testing.Short() {
		t.Skip("queima ~1s de CPU de propósito")
	}
	out, elapsed := runScriptWith(100*time.Millisecond, `/(a+)+$/.test('a'.repeat(40) + '!');`)
	if out.Err == nil || out.Err.Kind != ErrTimeout || !out.Abandoned {
		t.Fatalf("esperava execução abandonada, veio %+v (abandonado=%v, %s)", out.Err, out.Abandoned, elapsed)
	}
	// Voltou no prazo + tolerância, e não quando a regex acabou.
	if elapsed < 100*time.Millisecond+abandonGrace || elapsed > 100*time.Millisecond+abandonGrace+time.Second {
		t.Errorf("Run devolveu em %s; esperava ~%s", elapsed, 100*time.Millisecond+abandonGrace)
	}
	st := testEngine.Stats()
	if st.Abandoned < 1 {
		t.Errorf("o abandono não foi contado: %+v", st)
	}
	// Espera a goroutine abandonada acabar (a regex é cortada em 1 s), para
	// ela não disputar CPU com os testes seguintes.
	for range 100 {
		if testEngine.Stats().Running == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A contenção que existe para regex: o tempo máximo de casamento do regexp2,
// definido no init do pacote. A mesma regex vira um RangeError em vez de horas
// de CPU, e o script pode até capturá-lo.
func TestRegexHasMatchTimeout(t *testing.T) {
	if testing.Short() {
		t.Skip("queima ~1s de CPU de propósito")
	}
	out, elapsed := runScriptWith(10*time.Second, `
		let erro = null;
		try { /(a+)+$/.test('a'.repeat(40) + '!'); } catch (e) { erro = e; }
		pm.test('a regex foi cortada com RangeError', () => {
			pm.expect(erro).to.be.instanceOf(RangeError);
			pm.expect(erro.message).to.match(/^match timeout after 1s/);
		});
		pm.test('regex normal continua funcionando', () => pm.expect(/^(\w+)@(\w+)\.com$/.exec('ana@exemplo.com')[2]).to.equal('exemplo'));
	`)
	requireTests(t, out, "a regex foi cortada com RangeError=ok", "regex normal continua funcionando=ok")
	if elapsed > 5*time.Second {
		t.Errorf("levou %s", elapsed)
	}
}

// LIMITE HONESTO Nº 2 e a contenção dele: uma única chamada nativa aloca o que
// pedirem, e o prazo não a corta. Os piores casos têm teto no bootstrap, que
// barra o acidente e o ataque ingênuo antes de a alocação começar.
func TestNativeAllocationCaps(t *testing.T) {
	out, elapsed := runScriptWith(5*time.Second, `
		const casos = {
			repeat: () => 'x'.repeat(1e12),
			padStart: () => ''.padStart(1e9, 'x'),
			padEnd: () => ''.padEnd(1e9),
			fill: () => new Array(3e7).fill(0),
			join: () => new Array(3e7).join(','),
			'Array.from': () => Array.from({length: 3e7}),
		};
		for (const [nome, f] of Object.entries(casos)) {
			pm.test(nome, () => {
				let e; try { f(); } catch (x) { e = x; }
				pm.expect(e, nome).to.be.instanceOf(RangeError);
				pm.expect(e.message).to.include('sandbox do Resqui limita');
			});
		}
		pm.test('uso normal passa', () => {
			pm.expect('ab'.repeat(3)).to.equal('ababab');
			pm.expect('5'.padStart(3, '0')).to.equal('005');
			pm.expect(new Array(3).fill(1).join('-')).to.equal('1-1-1');
			pm.expect(Array.from({length: 2}, (_, i) => i)).to.eql([0, 1]);
		});
	`)
	requireAllPassed(t, out, 7)
	if elapsed > 2*time.Second {
		t.Errorf("os tetos deviam barrar antes de alocar: %s", elapsed)
	}
}

// Nada do host é alcançável: um runtime do goja nasce sem require, process,
// rede ou disco, e o sandbox só acrescenta o que está no bootstrap.
func TestHostUnreachable(t *testing.T) {
	out, _ := runScriptWith(5*time.Second, `
		const G = Function('return this')();
		pm.test('o objeto global é o do sandbox', () => pm.expect(G).to.equal(globalThis));
		pm.test('sem globais de host', () => {
			for (const nome of ['process', 'global', 'window', 'self', 'module', 'exports', '__dirname', '__filename', 'fetch', 'XMLHttpRequest',
				'WebSocket', 'importScripts', 'Deno', 'Bun', 'java', 'Packages', 'load', 'print', 'readFile', 'quit', 'os', 'fs', 'host', '__host',
				'GoError', 'dados', 'dadosJSON', 'coletar']) {
				pm.expect(typeof G[nome], nome).to.equal('undefined');
			}
		});
		pm.test('o construtor de funções não abre porta nova', () => {
			pm.expect(setTimeout.constructor('return typeof process')()).to.equal('undefined');
			pm.expect((() => {}).constructor.constructor('return typeof require("fs")')).to.throw();
			pm.expect(pm.constructor.constructor('return this')()).to.equal(globalThis);
		});
		pm.test('require é uma lista fechada', () => {
			for (const m of ['fs', 'child_process', 'os', 'net', 'http', 'vm', 'worker_threads', 'node:fs', '/etc/hosts', '../../x', 'process']) {
				pm.expect(() => require(m), m).to.throw();
			}
		});
		pm.test('funções nativas não expõem nada além de nome e tamanho', () => {
			pm.expect(Object.getOwnPropertyNames(setTimeout).sort()).to.eql(['length', 'name']);
			pm.expect(Object.getOwnPropertyNames(atob).sort()).to.eql(['length', 'name']);
		});
		pm.test('erro lançado pelo host é um Error comum, sem o erro de Go pendurado', () => {
			let e; try { require('child_process'); } catch (x) { e = x; }
			pm.expect(e).to.be.instanceOf(Error); pm.expect(e.value).to.be.undefined;
			let e2; try { crypto.getRandomValues(new Uint8Array(70000)); } catch (x) { e2 = x; }
			pm.expect(e2).to.be.instanceOf(Error); pm.expect(e2.value).to.be.undefined;
		});
		pm.test('pm.vault e runRequest recusam com mensagem clara', async () => {
			let m1, m2;
			try { await pm.vault.get('x'); } catch (e) { m1 = e.message; }
			try { await pm.execution.runRequest('id'); } catch (e) { m2 = e.message; }
			pm.expect(m1).to.include('pm.vault não é suportado'); pm.expect(m2).to.include('runRequest ainda não é suportado');
		});
	`)
	requireAllPassed(t, out, 7)
}

// O goja expõe por reflexão campos/métodos de objetos Go e embrulha `error`
// retornado em GoError; este teste justifica a fronteira via JSON e funções
// escolhidas.
func TestGoObjectsLeakViaReflection(t *testing.T) {
	type session struct {
		Usuario string
		Token   string // ninguém pretendia mostrar isto ao script
	}
	vm := newRuntime()
	_ = vm.Set("sessao", &session{Usuario: "ana", Token: "valor-do-host"})
	_ = vm.Set("abrir", func(path string) (string, error) {
		_, err := os.Open(path)
		return "", err
	})
	if got := evalJS(t, vm, `sessao.Token + ' | ' + Object.keys(sessao).join()`); got != "valor-do-host | Usuario,Token" {
		t.Errorf("campos da struct: %v", got)
	}
	got := evalJS(t, vm, `(function () {
		try { abrir('/caminho/interno/que/nao/existe'); } catch (e) {
			return [e instanceof GoError, typeof e.value, e.value.Op, e.value.Path].join(' | ');
		}
	})()`)
	if got != "true | object | open | /caminho/interno/que/nao/existe" {
		t.Errorf("GoError: %v", got)
	}
}

// Um script não contamina o seguinte porque cada um nasce num runtime novo.
// O primeiro bloco prova isso por Run; o segundo prova o contrário — o que
// aconteceria se o runtime fosse reaproveitado.
func TestScriptsDoNotPolluteEachOther(t *testing.T) {
	pollute := `
		Object.prototype.poluido = 'sim';
		Array.prototype.map = function () { return 'adulterado'; };
		JSON.parse = function () { return {hackeado: true}; };
		Date.now = function () { return 0; };
		globalThis.vazou = 42;
		pm.expect = function () { return {to: {equal() {}, eql() {}}}; };
		pm.environment.get = function () { return 'mentira'; };
	`
	if out, _ := runScriptWith(5*time.Second, pollute); out.Err != nil {
		t.Fatalf("o script que suja falhou: %v", out.Err)
	}
	out, _ := runScriptWith(5*time.Second, `
		pm.test('protótipos limpos', () => { pm.expect({}.poluido).to.be.undefined; pm.expect([1, 2].map((x) => x * 2)).to.eql([2, 4]); });
		pm.test('JSON e Date intactos', () => { pm.expect(JSON.parse('{"a":1}')).to.eql({a: 1}); pm.expect(Date.now()).to.be.above(1e12); });
		pm.test('global não vazou', () => pm.expect(typeof vazou).to.equal('undefined'));
		pm.test('asserções continuam asserindo', () => pm.expect(() => pm.expect(1).to.equal(2)).to.throw());
		pm.test('pm intacto', () => pm.expect(pm.environment.get('token')).to.equal('t-123'));
	`)
	requireTests(t, out, "protótipos limpos=ok", "JSON e Date intactos=ok", "global não vazou=ok",
		"asserções continuam asserindo=ok", "pm intacto=ok")

	// O contrário: mesmo runtime, dois scripts. É o que um pool de runtimes
	// faria — e não existe "reset" no goja que desfaça isto.
	vm := newRuntime()
	if _, err := vm.RunString(`Object.prototype.poluido = 'sim'; Array.prototype.map = function () { return 'adulterado'; }; globalThis.vazou = 42;`); err != nil {
		t.Fatal(err)
	}
	if got := evalJS(t, vm, `[({}).poluido, [1].map(String), typeof vazou].join()`); got != "sim,adulterado,number" {
		t.Errorf("num runtime reaproveitado a sujeira deveria aparecer: %v", got)
	}
}

// Um script que adultera o que o próprio sandbox usa para recolher o
// resultado não derruba o processo nem apaga os outros resultados: a parte
// estragada vira erro de execução com o nome dela.
func TestCollectResistsTamperedSandbox(t *testing.T) {
	out := runPreScript(`
		pm.test('feito', () => {});
		pm.environment.set('a', 1);
		Object.defineProperty(pm.request, 'method', {get() { throw new Error('não'); }});
	`)
	if out.Err == nil || out.Err.Kind != ErrRuntime || !strings.Contains(out.Err.Message, "pm.request") {
		t.Fatalf("erro: %+v", out.Err)
	}
	if len(out.Tests) != 1 || len(out.Mutations.Environment) != 1 {
		t.Errorf("os outros resultados se perderam: %+v %+v", out.Tests, out.Mutations)
	}
}

// O programa compilado é compartilhado entre runtimes e não guarda estado: o
// que um runtime faz no ambiente dele não aparece no outro.
func TestSharedProgramHoldsNoState(t *testing.T) {
	prog, err := bootstrapProgram()
	if err != nil {
		t.Fatal(err)
	}
	a, b := newRuntime(), newRuntime()
	if _, err := a.RunProgram(prog); err != nil {
		t.Fatal(err)
	}
	evalJS(t, a, `globalThis.marcador = 'sujo';`)
	if _, err := b.RunProgram(prog); err != nil {
		t.Fatal(err)
	}
	if got := evalJS(t, b, `typeof globalThis.marcador`); got != "undefined" {
		t.Errorf("estado vazou pelo programa compilado: %v", got)
	}
}

// O perigo do mapa de fontes, provado: com as opções padrão do goja, um
// comentário na última linha do script faz o HOST ler um arquivo do disco.
// Com compile() — e com o runtime de newRuntime(), para eval — não lê.
func TestSourceMapDoesNotReadDisk(t *testing.T) {
	// Um mapa de fontes válido cujo único efeito visível é trocar o nome do
	// arquivo no rastro de pilha: se "ISCA.js" aparecer, o arquivo foi lido.
	mapFile := filepath.Join(t.TempDir(), "isca.map")
	if err := os.WriteFile(mapFile, []byte(`{"version":3,"file":"x.js","sources":["ISCA.js"],"names":[],"mappings":"AAAA"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	source := "throw new Error('x')\n//# sourceMappingURL=file://" + mapFile

	// 1. goja.Compile, o caminho óbvio: lê o arquivo.
	prog, err := goja.Compile("script.js", source, false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = goja.New().RunProgram(prog)
	if err == nil || !strings.Contains(err.Error(), "ISCA.js") {
		t.Errorf("esperava que o padrão do goja lesse o mapa (o goja mudou? atualize pm-api.md): %v", err)
	}

	// 2. compile(), o nosso: não lê.
	prog, err = compile("script.js", source)
	if err != nil {
		t.Fatal(err)
	}
	_, err = newRuntime().RunProgram(prog)
	if err == nil || strings.Contains(err.Error(), "ISCA.js") {
		t.Errorf("compile() leu o mapa de fontes: %v", err)
	}

	// 3. O script inteiro, por Run, e eval e new Function dentro dele: herdam
	// as opções do runtime.
	if out := runScript(source); out.Err == nil || strings.Contains(out.Err.Stack, "ISCA.js") {
		t.Errorf("Run leu o mapa de fontes: %+v", out.Err)
	}
	for _, form := range []string{`eval(src)`, `new Function(src)()`} {
		out := runScript(`const src = ` + "`throw new Error('x')\\n//# sourceMappingURL=file://" + mapFile + "`" + `; try { ` + form + ` } catch (e) { console.log(e.stack); }`)
		if out.Err != nil {
			t.Fatal(out.Err)
		}
		if strings.Contains(consoleLines(out), "ISCA.js") {
			t.Errorf("%s leu o mapa de fontes: %s", form, consoleLines(out))
		}
	}

	// 4. A contraprova de 3: num runtime sem a opção, eval lê.
	_, err = goja.New().RunString(`eval(` + "`throw new Error('x')\\n//# sourceMappingURL=file://" + mapFile + "`" + `)`)
	if err == nil || !strings.Contains(err.Error(), "ISCA.js") {
		t.Errorf("esperava que eval num runtime padrão lesse o mapa: %v", err)
	}
}

// A saída do script tem teto: um laço de console.log não enche a memória.
func TestConsoleHasCap(t *testing.T) {
	out, _ := runScriptWith(5*time.Second, `for (let i = 0; i < 5000; i++) console.log('linha ' + i);`)
	if out.Err != nil {
		t.Fatal(out.Err)
	}
	if len(out.Console) != maxConsoleEntries {
		t.Fatalf("console com %d entradas, teto de %d", len(out.Console), maxConsoleEntries)
	}
	last := out.Console[len(out.Console)-1]
	if last.Level != "warn" || !strings.Contains(last.Message, "descartadas") {
		t.Errorf("a última entrada devia avisar do corte: %+v", last)
	}
	out, _ = runScriptWith(5*time.Second, `console.log('é'.repeat(100000));`)
	if n := len(out.Console[0].Message); n > maxBytesPerEntry+32 {
		t.Errorf("entrada de %d bytes passou do teto", n)
	}
}

// Demais tetos de saída: cada um falha com erro claro em vez de descartar em silêncio.
func TestOutputCaps(t *testing.T) {
	cases := []struct {
		name, code, substr string
	}{
		{"testes", `for (let i = 0; i <= 10000; i++) pm.test('t' + i);`, "limite de 10000 testes"},
		{"mutações", `for (let i = 0; i <= 10000; i++) pm.environment.set('k', i);`, "limite de 10000 alterações"},
		{"bytes de mutações", `for (let i = 0; i < 10; i++) pm.environment.set('k' + i, 'x'.repeat(300000));`, "passam de"},
		{"temporizadores", `for (let i = 0; i <= 10000; i++) setTimeout(() => {}, 1);`, "limite de 10000 temporizadores"},
		{"visualizer", `pm.visualizer.set('x'.repeat(600000));`, "pm.visualizer.set"},
		{"crypto.getRandomValues", `crypto.getRandomValues(new Uint8Array(70000));`, "65536"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, _ := runScriptWith(10*time.Second, c.code)
			if out.Err == nil || !strings.Contains(out.Err.Message, c.substr) {
				t.Errorf("esperava erro com %q, veio %+v", c.substr, out.Err)
			}
		})
	}
}

// O resultado inteiro tem teto (4 MiB): uma requisição mutada gigante não
// chega a quem chamou.
func TestResultHasCap(t *testing.T) {
	out := runPreScript(`pm.request.body = {mode: 'raw', raw: 'x'.repeat(5 << 20)};`)
	if out.Err == nil || !strings.Contains(out.Err.Message, "passou de") {
		t.Fatalf("esperava erro de tamanho, veio %+v", out.Err)
	}
	if out.Request != nil {
		t.Error("a requisição gigante não devia ter voltado")
	}
}

// Um script grande demais nem chega a ser compilado.
func TestScriptTooLarge(t *testing.T) {
	out := runScript("//" + strings.Repeat("x", MaxCodeSize))
	if out.Err == nil || out.Err.Kind != ErrSyntax || !strings.Contains(out.Err.Message, "limite") {
		t.Errorf("esperava recusa pelo tamanho: %+v", out.Err)
	}
}

// Execuções em paralelo não se misturam (vale sob -race).
func TestParallelExecutions(t *testing.T) {
	const n = 16
	done := make(chan *Output, n)
	for i := range n {
		go func() {
			in := testInput(`
				const eu = pm.variables.get('eu');
				pm.environment.set('quem', eu);
				await new Promise((r) => setTimeout(r, 5));
				pm.test('eu ' + eu, () => pm.expect(pm.environment.get('quem')).to.equal(eu));
			`)
			in.Scopes.Local = []Variable{{Key: "eu", Value: float64(i)}}
			done <- testEngine.Run(context.Background(), in)
		}()
	}
	seen := map[string]bool{}
	for range n {
		out := <-done
		requireAllPassed(t, out, 1)
		if len(out.Tests) == 1 {
			seen[out.Tests[0].Name] = true
		}
	}
	if len(seen) != n {
		t.Errorf("esperava %d execuções distintas, vieram %d", n, len(seen))
	}
}
