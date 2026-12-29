package script

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

// Sentinela de recursos ES suportados por esta versão do goja. O teste avisa
// se a matriz de suporte mudar ao atualizar a dependência.
type esCase struct {
	name   string
	script string
	has    bool
}

var esCases = []esCase{
	// --- ES2015 ---
	{"let/const com escopo de bloco", `let a = 1; { let a = 2; const b = 3; } __r = a === 1 && typeof b === 'undefined'`, true},
	{"arrow function e this léxico", `var o = {v: 7, f() { return [1].map(() => this.v)[0]; }}; __r = o.f() === 7`, true},
	{"classes, herança, super, static", `class A { constructor(x) { this.x = x; } get dobro() { return this.x * 2; } static de(x) { return new this(x); } } class B extends A { dobro2() { return super.dobro; } } __r = B.de(4).dobro2() === 8 && B.de(1) instanceof A`, true},
	{"template literal e tagged template", "var n = 2; var t = (s, ...v) => s.raw.join('|') + v.join(); __r = `a${n + 1}b` === 'a3b' && t`x${1}y${2}z` === 'x|y|z1,2' && String.raw`\\n` === '\\\\n'", true},
	{"destructuring com padrão e resto", `var {a, b: {c = 5} = {}, ...resto} = {a: 1, d: 4, e: 5}; var [x, , y = 9, ...z] = [1, 2, undefined, 4, 5]; __r = a === 1 && c === 5 && resto.e === 5 && x === 1 && y === 9 && z.length === 2`, true},
	{"spread em chamada, array e objeto", `var f = (...n) => n.length; __r = f(...[1, 2], 3) === 3 && [...'ab', ...[1]].length === 3 && ({...{a: 1}, b: 2}).a === 1`, true},
	{"parâmetros padrão e rest", `function f(a, b = a + 1, ...c) { return a + b + c.length; } __r = f(1) === 3 && f(1, 1, 0, 0) === 4`, true},
	{"for-of e iteradores", `var s = 0; for (const [k, v] of new Map([[1, 2], [3, 4]])) s += k * v; __r = s === 14`, true},
	{"generators", `function* g() { var x = yield 1; yield x * 2; return 9; } var it = g(); __r = it.next().value === 1 && it.next(5).value === 10 && it.next().done === true && [...(function* () { yield* [1, 2]; })()].length === 2`, true},
	{"Map, Set, WeakMap, WeakSet", `var k = {}; __r = new Map([[k, 1]]).get(k) === 1 && new Set([1, 1, 2]).size === 2 && new WeakMap([[k, 2]]).get(k) === 2 && new WeakSet([k]).has(k)`, true},
	{"Symbol e Symbol.iterator", `var o = {*[Symbol.iterator]() { yield 1; yield 2; }}; __r = [...o].join() === '1,2' && Symbol('d').description === 'd' && Symbol.for('x') === Symbol.for('x')`, true},
	{"Promise (then/catch/finally/all/race)", `Promise.all([1, Promise.resolve(2)]).then(v => Promise.race([Promise.reject(new Error('e')), 1]).catch(e => v.concat(e.message))).finally(() => {}).then(v => { __r = v.join() === '1,2,e'; })`, true},
	{"Proxy e Reflect", `var p = new Proxy({}, {get: (t, k) => k === 'x' ? 42 : Reflect.get(t, k), has: () => true}); __r = p.x === 42 && 'qualquer' in p && Reflect.ownKeys({a: 1}).length === 1`, true},
	{"typed arrays, ArrayBuffer, DataView", `var b = new ArrayBuffer(8); new DataView(b).setUint16(0, 258); __r = new Uint8Array(b)[0] === 1 && new Uint8Array(b)[1] === 2 && Float64Array.BYTES_PER_ELEMENT === 8`, true},
	{"Object.assign/entries/values/fromEntries", `__r = Object.entries({a: 1}).join() === 'a,1' && Object.values({a: 1})[0] === 1 && Object.fromEntries([['a', 1]]).a === 1 && Object.assign({}, {a: 1}).a === 1`, true},
	{"propriedades computadas e métodos abreviados", `var k = 'x'; var o = {[k + '1']: 1, k, m() { return 2; }}; __r = o.x1 === 1 && o.k === 'x' && o.m() === 2`, true},
	{"literais binário, octal e separador numérico", `__r = 0b101 === 5 && 0o17 === 15 && 1_000_000 === 1e6`, true},
	// --- ES2016–ES2019 ---
	{"operador ** e Array.includes", `__r = 2 ** 10 === 1024 && [1, NaN].includes(NaN)`, true},
	{"async/await", `(async () => { var v = await new Promise(r => r(5)); try { await Promise.reject(new Error('x')); } catch (e) { __r = v === 5 && e.message === 'x'; } })()`, true},
	{"async generator e for await", `(async () => { async function* g() { yield 1; yield 2; } var s = 0; for await (const v of g()) s += v; __r = s === 3; })()`, false},
	{"for await sobre iterável assíncrono escrito à mão", `(async () => { var it = {[Symbol.asyncIterator]() { var i = 0; return {next: () => Promise.resolve({value: ++i, done: i > 2})}; }}; var s = 0; for await (const v of it) s += v; __r = s === 3; })()`, true},
	{"object rest/spread", `var {a, ...r} = {a: 1, b: 2}; __r = r.b === 2 && !('a' in r)`, true},
	{"String padStart/padEnd/trimStart/trimEnd", `__r = '5'.padStart(3, '0') === '005' && 'a'.padEnd(2, '-') === 'a-' && ' a '.trimStart() === 'a ' && ' a '.trimEnd() === ' a'`, true},
	{"Array flat/flatMap", `__r = [1, [2, [3]]].flat(Infinity).join() === '1,2,3' && [1, 2].flatMap(x => [x, x]).length === 4`, true},
	{"catch sem parâmetro", `try { throw 1; } catch { __r = true; }`, true},
	{"Promise.allSettled e Promise.any", `Promise.allSettled([Promise.reject(1), 2]).then(r => Promise.any([Promise.reject(1), 3]).then(v => { __r = r[0].status === 'rejected' && r[1].value === 2 && v === 3; }))`, true},
	{"AggregateError", `__r = new AggregateError([new Error('a')], 'm').errors.length === 1`, true},
	// --- ES2020–ES2022 ---
	{"optional chaining", `var o = {a: {f() { return 1; }}}; __r = o?.a?.f?.() === 1 && o.x?.y.z === undefined && o.x?.[0] === undefined`, true},
	{"nullish coalescing", `__r = (null ?? 'p') === 'p' && (0 ?? 'p') === 0 && ('' ?? 'p') === ''`, true},
	{"atribuição lógica (||= &&= ??=)", `var a = null, b = 1, c = 0; a ??= 5; b &&= 7; c ||= 9; __r = a === 5 && b === 7 && c === 9`, true},
	{"BigInt", `__r = 2n ** 64n === 18446744073709551616n && typeof 1n === 'bigint' && BigInt('9007199254740993') + 1n === 9007199254740994n && BigInt.asUintN(8, 257n) === 1n`, true},
	{"globalThis", `__r = globalThis === this && typeof globalThis.Object === 'function'`, true},
	{"String matchAll e replaceAll", `__r = [...'a1b2'.matchAll(/\d/g)].length === 2 && 'a-b-c'.replaceAll('-', '+') === 'a+b+c'`, true},
	{"campos de classe públicos e estáticos", `class A { x = 1; static y = 2; } __r = new A().x === 1 && A.y === 2`, true},
	{"campos e métodos privados (#x)", `class A { #x = 3; #m() { return this.#x; } v() { return this.#m(); } static tem(o) { return #x in o; } } __r = new A().v() === 3 && A.tem(new A()) && !A.tem({})`, true},
	{"bloco static de classe", `class A { static v; static { A.v = 4; } } __r = A.v === 4`, true},
	{"Array.at e String.at", `__r = [1, 2, 3].at(-1) === 3 && 'abc'.at(-1) === 'c'`, true},
	{"Object.hasOwn", `__r = Object.hasOwn({a: 1}, 'a') && !Object.hasOwn({}, 'toString')`, true},
	{"Error.cause", `__r = new Error('m', {cause: 'c'}).cause === 'c'`, true},
	{"await no nível do topo (script puro)", `__r = (await Promise.resolve(1)) === 1`, false},
	// --- ES2023+ ---
	{"Array findLast/findLastIndex", `__r = [1, 2, 3].findLast(x => x < 3) === 2 && [1, 2].findLastIndex(x => x > 5) === -1`, true},
	{"Array toSorted/toReversed/with/toSpliced", `var a = [3, 1, 2]; __r = a.toSorted().join() === '1,2,3' && a.toReversed()[0] === 2 && a.with(0, 9)[0] === 9 && a[0] === 3 && a.toSpliced(0, 1).length === 2`, true},
	{"Object.groupBy e Map.groupBy", `__r = Object.groupBy([1, 2, 3], x => x % 2 ? 'i' : 'p').i.length === 2 && Map.groupBy([1, 2], x => x % 2).get(1)[0] === 1`, true},
	{"Promise.withResolvers", `var w = Promise.withResolvers(); w.promise.then(v => { __r = v === 1; }); w.resolve(1)`, true},
	{"métodos de Set (union/intersection)", `__r = new Set([1, 2]).union(new Set([2, 3])).size === 3 && new Set([1, 2]).intersection(new Set([2, 3])).has(2)`, true},
	{"iterator helpers (map/filter/toArray)", `__r = [1, 2, 3].values().map(x => x * 2).filter(x => x > 2).toArray().join() === '4,6'`, true},
	{"Array.fromAsync", `Array.fromAsync([Promise.resolve(1), 2]).then(a => { __r = a.join() === '1,2'; })`, false},
	{"String isWellFormed/toWellFormed", `__r = 'a'.isWellFormed() && '\uD800'.toWellFormed() === '\uFFFD'`, true},
	{"structuredClone", `__r = structuredClone({a: [1]}).a[0] === 1`, false},
	{"WeakRef e FinalizationRegistry", `__r = new WeakRef({}).deref() !== null && typeof FinalizationRegistry === 'function'`, false},
	{"using / Symbol.dispose", `{ using x = {[Symbol.dispose]() { __r = true; }}; }`, false},
	// --- RegExp ---
	{"RegExp grupos nomeados", `var m = /(?<ano>\d{4})-(?<mes>\d{2})/.exec('2024-05'); __r = m.groups.ano === '2024' && '2024-05'.replace(/(?<a>\d+)-(?<m>\d+)/, '$<m>/$<a>') === '05/2024'`, true},
	{"RegExp lookbehind", `__r = /(?<=\$)\d+/.exec('custa $42')[0] === '42' && /(?<!\$)\b\d+/.exec('$1 e 7')[0] === '7'`, true},
	{"RegExp lookahead e backreference", `__r = /a(?=b)/.test('ab') && /(a)\1/.test('aa') && !/a(?!b)/.test('ab')`, true},
	{"RegExp flag s (dotAll)", `__r = /a.b/s.test('a\nb') && /a.b/s.dotAll === true`, true},
	{"RegExp flag y (sticky)", `var r = /a/y; r.lastIndex = 1; __r = r.test('ba') && !/a/y.test('ba')`, true},
	{"RegExp flag u e \\p{...}", `__r = /\p{Lu}/u.test('É') && /^.$/u.test('😀') && /\u{1F600}/u.test('😀')`, true},
	{"RegExp flag d (índices)", `__r = /b/d.exec('abc').indices[0][0] === 1`, false},
	{"RegExp flag v (conjuntos)", `__r = /[\p{L}--[a-z]]/v.test('A')`, false},
	// --- Intl e datas ---
	{"Intl", `__r = typeof Intl === 'object' && new Intl.NumberFormat('pt-BR').format(1234.5) === '1.234,5'`, false},
	{"Date ISO e UTC", `var d = new Date('2024-02-29T12:00:00Z'); __r = d.toISOString() === '2024-02-29T12:00:00.000Z' && d.getUTCDay() === 4 && Date.UTC(2024, 0, 1) === 1704067200000 && new Date(2024, 0, 31).getMonth() === 0`, true},
	{"Date.parse de formatos não ISO", `__r = !isNaN(Date.parse('Thu, 29 Feb 2024 12:00:00 GMT')) && !isNaN(Date.parse('Feb 29, 2024 12:00:00')) && !isNaN(Date.parse('2024/02/29'))`, true},
	{"toLocaleString com locale e opções", `__r = new Date(Date.UTC(2024, 0, 15)).toLocaleDateString('pt-BR', {timeZone: 'UTC'}) === '15/01/2024' && (1234.5).toLocaleString('pt-BR') === '1.234,5'`, false},
	{"String.localeCompare e normalize", `__r = 'a'.localeCompare('b') < 0 && 'é'.normalize('NFD').length === 2`, true},
	// --- O que o Postman oferece como global e o goja não traz ---
	{"JSON", `__r = JSON.stringify(JSON.parse('{"a":[1,{"b":null}]}'), null, 1).indexOf('\n') > 0 && JSON.stringify({d: new Date(0)}) === '{"d":"1970-01-01T00:00:00.000Z"}'`, true},
	{"eval e new Function", `__r = eval('1 + 1') === 2 && new Function('a', 'b', 'return a * b')(3, 4) === 12`, true},
	{"getter/setter e defineProperty", `var o = {get x() { return 1; }, set y(v) { this._y = v; }}; o.y = 2; __r = o.x === 1 && o._y === 2 && Object.getOwnPropertyDescriptor(o, 'x').get !== undefined`, true},
	{"escape/unescape e encodeURIComponent", `__r = escape('ä b') === '%E4%20b' && unescape('%E4') === 'ä' && encodeURIComponent('a b&ç') === 'a%20b%26%C3%A7'`, true},
	{"console", `__r = typeof console === 'object'`, false},
	{"setTimeout/setInterval/setImmediate", `__r = typeof setTimeout === 'function' && typeof setInterval === 'function' && typeof setImmediate === 'function'`, false},
	{"queueMicrotask", `queueMicrotask(() => { __r = true; })`, false},
	{"atob/btoa", `__r = btoa('a') === 'YQ==' && atob('YQ==') === 'a'`, false},
	{"TextEncoder/TextDecoder", `__r = new TextDecoder().decode(new TextEncoder().encode('é')) === 'é'`, false},
	{"URL e URLSearchParams", `__r = new URL('https://a.b/c?d=1').searchParams.get('d') === '1'`, false},
	{"crypto.getRandomValues", `__r = crypto.getRandomValues(new Uint8Array(4)).length === 4`, false},
	{"Buffer", `__r = Buffer.from('a').toString('base64') === 'YQ=='`, false},
	{"require / process / fetch", `__r = typeof require !== 'undefined' || typeof process !== 'undefined' || typeof fetch !== 'undefined'`, false},
	{"Error.captureStackTrace (V8)", `__r = typeof Error.captureStackTrace === 'function'`, false},
	{"SharedArrayBuffer e Atomics", `__r = typeof SharedArrayBuffer === 'function' && typeof Atomics === 'object'`, false},
	{"Error.stack", `try { null.x; } catch (e) { __r = typeof e.stack === 'string' && e.stack.indexOf('TypeError') === 0; }`, true},
	{"import() dinâmico", `import('x').catch(() => {}); __r = true`, false},
}

func TestESFeatures(t *testing.T) {
	var missing, extra []string
	for _, c := range esCases {
		// Runtime CRU de propósito: a pergunta é o que o goja traz, não o que
		// o sandbox acrescenta por cima.
		vm := newRuntime()
		has := false
		if _, err := vm.RunString(c.script); err == nil {
			// Segunda chamada: quando ela começa, as promises da primeira já
			// foram resolvidas.
			if v, err := vm.RunString(`__r`); err == nil && v.Export() == true {
				has = true
			}
		}
		switch {
		case c.has && !has:
			missing = append(missing, c.name)
		case !c.has && has:
			extra = append(extra, c.name)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 {
		t.Errorf("o documento diz que o goja TEM, mas a medição diz que não:\n  - %s", strings.Join(missing, "\n  - "))
	}
	if len(extra) > 0 {
		t.Errorf("o documento diz que o goja NÃO tem, mas agora tem (atualize pm-api.md):\n  - %s", strings.Join(extra, "\n  - "))
	}
}

// O await no nível do topo não existe num script comum do goja, mas o mesmo
// código embrulhado numa função assíncrona funciona — e é exatamente o
// embrulho que o Postman usa. Este teste prova a contingência.
func TestTopLevelAwaitWithWrapper(t *testing.T) {
	vm := newRuntime()
	code := `const v = await Promise.resolve(41); globalThis.__r = v + 1; return 'retorno no topo também vale';`
	if _, err := vm.RunString("(async () => {" + code + "\n})().then(v => { globalThis.__ret = v; })"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(evalJS(t, vm, `__r + ' / ' + __ret`)); got != "42 / retorno no topo também vale" {
		t.Errorf("veio %q", got)
	}
}

// evalJS roda js num runtime cru e devolve o valor exportado.
func evalJS(t *testing.T, vm *goja.Runtime, js string) any {
	t.Helper()
	v, err := vm.RunString(js)
	if err != nil {
		t.Fatalf("script falhou: %v\n--- script ---\n%s", err, js)
	}
	return v.Export()
}
