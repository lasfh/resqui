package script

import (
	"testing"
)

// Testes dos globais da plataforma (Buffer, atob/btoa, TextEncoder/TextDecoder,
// URL/URLSearchParams, crypto, structuredClone) e dos módulos Node simulados.

func TestBuffer(t *testing.T) {
	out := runScript(`
		pm.test('o idioma onipresente: base64 de credenciais', () => {
			pm.expect(Buffer.from('usuário:senha').toString('base64')).to.equal('dXN1w6FyaW86c2VuaGE=');
			pm.expect(Buffer.from('dXN1w6FyaW86c2VuaGE=', 'base64').toString()).to.equal('usuário:senha');
		});
		pm.test('codificações', () => {
			pm.expect(Buffer.from('ab').toString('hex')).to.equal('6162');
			pm.expect(Buffer.from('6162', 'hex').toString('utf8')).to.equal('ab');
			pm.expect(Buffer.from('é', 'latin1').length).to.equal(1);
			pm.expect(Buffer.from('a', 'utf16le').length).to.equal(2);
			pm.expect(Buffer.from('-_8', 'base64url').toString('base64')).to.equal('+/8=');
			pm.expect(Buffer.from('ab').toString('base64url')).to.equal('YWI');
		});
		pm.test('base64 tolerante como no Node', () => pm.expect(Buffer.from('YW Jj!', 'base64').toString()).to.equal('abc'));
		pm.test('é um Uint8Array', () => {
			const b = Buffer.from([1, 2, 3]);
			pm.expect(b).to.be.instanceOf(Uint8Array);
			pm.expect(Buffer.isBuffer(b)).to.be.true;
			pm.expect(Buffer.isBuffer(new Uint8Array(1))).to.be.false;
			pm.expect(b[1]).to.equal(2);
		});
		pm.test('alloc, concat, equals, compare, slice, byteLength, toJSON', () => {
			pm.expect(Buffer.alloc(3, 1).toString('hex')).to.equal('010101');
			pm.expect(Buffer.concat([Buffer.from('a'), Buffer.from('b')]).toString()).to.equal('ab');
			pm.expect(Buffer.from('a').equals(Buffer.from('a'))).to.be.true;
			pm.expect(Buffer.compare(Buffer.from('a'), Buffer.from('b'))).to.equal(-1);
			pm.expect(Buffer.from('abc').slice(1).toString()).to.equal('bc');
			pm.expect(Buffer.byteLength('é')).to.equal(2);
			pm.expect(Buffer.from([1]).toJSON()).to.eql({type: 'Buffer', data: [1]});
		});
		pm.test('codificação desconhecida', () => pm.expect(() => Buffer.from('a', 'ebcdic')).to.throw(/Unknown encoding/));
		pm.test('require("buffer").Buffer é o mesmo', () => pm.expect(require('buffer').Buffer).to.equal(Buffer));
	`)
	requireAllPassed(t, out, 7)
}

func TestAtobBtoaTextEncoder(t *testing.T) {
	out := runScript(`
		pm.test('btoa e atob como no navegador', () => {
			pm.expect(btoa('usuario:senha')).to.equal('dXN1YXJpbzpzZW5oYQ==');
			pm.expect(atob('dXN1YXJpbzpzZW5oYQ==')).to.equal('usuario:senha');
			pm.expect(atob('YQ')).to.equal('a');
			pm.expect(btoa('é')).to.equal('6Q==');
		});
		pm.test('btoa recusa fora do Latin1, atob recusa o que não é base64', () => {
			let e1, e2;
			try { btoa('€'); } catch (e) { e1 = e; }
			try { atob('não é base64!'); } catch (e) { e2 = e; }
			pm.expect(e1.name).to.equal('InvalidCharacterError');
			pm.expect(e2.name).to.equal('InvalidCharacterError');
		});
		pm.test('require("atob") e require("btoa")', () => pm.expect(require('btoa')(require('atob')('YQ=='))).to.equal('YQ=='));
		pm.test('TextEncoder e TextDecoder', () => {
			const b = new TextEncoder().encode('é☃');
			pm.expect(b).to.be.instanceOf(Uint8Array);
			pm.expect(Array.from(b)).to.eql([0xc3, 0xa9, 0xe2, 0x98, 0x83]);
			pm.expect(new TextDecoder().decode(b)).to.equal('é☃');
			pm.expect(new TextDecoder().decode(new Uint8Array([0xef, 0xbb, 0xbf, 0x61]))).to.equal('a');
			pm.expect(new TextDecoder().decode(new Uint8Array([0xff]))).to.equal('�');
			pm.expect(() => new TextDecoder('utf-8', {fatal: true}).decode(new Uint8Array([0xff]))).to.throw();
		});
	`)
	requireAllPassed(t, out, 4)
}

func TestPlatformCrypto(t *testing.T) {
	out := runScript(`
		pm.test('randomUUID é v4', () => pm.expect(crypto.randomUUID()).to.match(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/));
		pm.test('getRandomValues preenche só a janela', () => {
			const b = new ArrayBuffer(16);
			const meio = new Uint8Array(b, 8, 8);
			pm.expect(crypto.getRandomValues(meio)).to.equal(meio);
			pm.expect(new Uint8Array(b, 0, 8).every((x) => x === 0)).to.be.true;
			pm.expect(meio.some((x) => x !== 0)).to.be.true;
		});
		pm.test('subtle.digest', async () => {
			const h = await crypto.subtle.digest('SHA-256', new TextEncoder().encode('abc'));
			pm.expect(Buffer.from(h).toString('hex')).to.equal('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
		});
		pm.test('subtle HMAC sign e verify', async () => {
			const chave = await crypto.subtle.importKey('raw', new TextEncoder().encode('key'), {name: 'HMAC', hash: 'SHA-256'}, false, ['sign', 'verify']);
			const dados = new TextEncoder().encode('The quick brown fox jumps over the lazy dog');
			const sig = await crypto.subtle.sign('HMAC', chave, dados);
			// Vetor de teste do HMAC-SHA256 (exemplo da Wikipédia, verificado com crypto/hmac).
			pm.expect(Buffer.from(sig).toString('hex')).to.equal('f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8');
			pm.expect(await crypto.subtle.verify('HMAC', chave, sig, dados)).to.be.true;
		});
		pm.test('o resto de subtle recusa com mensagem clara', async () => {
			let m; try { await crypto.subtle.encrypt(); } catch (e) { m = e.message; }
			pm.expect(m).to.include('não é suportado pelo Resqui');
		});
	`)
	requireAllPassed(t, out, 5)
}

func TestPlatformURL(t *testing.T) {
	out := runScript(`
		pm.test('URL', () => {
			const u = new URL('https://usr:pw@api.exemplo.com:8443/a/../b?x=1&y=dois#f');
			pm.expect(u.pathname).to.equal('/b'); pm.expect(u.port).to.equal('8443');
			pm.expect(u.origin).to.equal('https://api.exemplo.com:8443');
			pm.expect(u.searchParams.get('y')).to.equal('dois');
			u.searchParams.append('z', 'a b');
			// O href acompanha o searchParams (um dos defeitos do goja_nodejs).
			pm.expect(u.href).to.equal('https://usr:pw@api.exemplo.com:8443/b?x=1&y=dois&z=a+b#f');
			pm.expect(new URL('/c', 'https://h.com/a/b').href).to.equal('https://h.com/c');
			pm.expect(() => new URL('não é url')).to.throw(TypeError);
		});
		pm.test('URLSearchParams', () => {
			const p = new URLSearchParams('a=1&b=2&a=3');
			pm.expect(p.getAll('a')).to.eql(['1', '3']);
			p.delete('b'); p.set('c', 'ç');
			pm.expect(p.toString()).to.equal('a=1&a=3&c=%C3%A7');
			pm.expect(new URLSearchParams({x: '1'}).toString()).to.equal('x=1');
		});
	`)
	requireAllPassed(t, out, 2)
}

func TestStructuredClone(t *testing.T) {
	out := runScript(`
		pm.test('clona fundo, com Map, Set, Date e ciclo', () => {
			const o = {a: [1, {b: 2}], d: new Date(0), m: new Map([[1, 2]]), s: new Set([1])};
			o.eu = o;
			const c = structuredClone(o);
			pm.expect(c).to.not.equal(o);
			pm.expect(c.a[1]).to.eql({b: 2}); pm.expect(c.a[1]).to.not.equal(o.a[1]);
			pm.expect(c.d.getTime()).to.equal(0); pm.expect(c.m.get(1)).to.equal(2); pm.expect(c.s.has(1)).to.be.true;
			pm.expect(c.eu).to.equal(c);
		});
		pm.test('função não é clonável', () => pm.expect(() => structuredClone(() => 1)).to.throw());
	`)
	requireAllPassed(t, out, 2)
}

func TestNodeModules(t *testing.T) {
	out := runScript(`
		pm.test('xml2js.parseString', (done) => {
			require('xml2js').parseString('<r a="1"><i>x</i><i>y</i></r>', (err, res) => {
				try {
					pm.expect(err).to.equal(null);
					pm.expect(res.r.$.a).to.equal('1');
					pm.expect(res.r.i).to.eql(['x', 'y']);
					done();
				} catch (e) { done(e); }
			});
		});
		pm.test('xml2js com explicitArray false e erro de análise', (done) => {
			const x = require('xml2js');
			x.parseString('<r><i>x</i></r>', {explicitArray: false}, (err, res) => {
				pm.expect(res.r.i).to.equal('x');
				x.parseString('<r><i></r>', (err2) => { try { pm.expect(err2).to.be.instanceOf(Error); done(); } catch (e) { done(e); } });
			});
		});
		pm.test('csv-parse/lib/sync', () => {
			const parse = require('csv-parse/lib/sync');
			pm.expect(parse('a,b\n1,"x,y"\n')).to.eql([['a', 'b'], ['1', 'x,y']]);
			pm.expect(parse('a,b\n1,2\n', {columns: true})).to.eql([{a: '1', b: '2'}]);
			pm.expect(parse('a;b\n1;2', {delimiter: ';', columns: true, cast: true})).to.eql([{a: 1, b: 2}]);
		});
		pm.test('util', () => {
			const util = require('util');
			pm.expect(util.format('%s=%d %j', 'a', 5, {b: 1})).to.equal('a=5 {"b":1}');
			pm.expect(util.isDeepStrictEqual({a: [1]}, {a: [1]})).to.be.true;
			pm.expect(util.inspect({a: 1})).to.include('a');
		});
		pm.test('path', () => {
			const path = require('path');
			pm.expect(path.join('/a', 'b', '../c')).to.equal('/a/c');
			pm.expect(path.basename('/x/y.json', '.json')).to.equal('y');
			pm.expect(path.extname('a.tar.gz')).to.equal('.gz');
		});
		pm.test('events', () => {
			const EventEmitter = require('events');
			const e = new EventEmitter(); let n = 0;
			e.on('x', (v) => { n += v; }); e.once('x', (v) => { n += 10 * v; });
			e.emit('x', 1); e.emit('x', 1);
			pm.expect(n).to.equal(12);
		});
		pm.test('assert', () => {
			const assert = require('assert');
			assert.strictEqual(1, 1); assert.deepStrictEqual({a: [1]}, {a: [1]}); assert.ok(true);
			pm.expect(() => assert.strictEqual(1, 2)).to.throw();
			pm.expect(() => assert.throws(() => { throw new TypeError('x'); }, TypeError)).to.not.throw();
		});
		pm.test('querystring e url', () => {
			const qs = require('querystring');
			pm.expect(qs.parse('a=1&a=2&b=%C3%A7')).to.eql({a: ['1', '2'], b: 'ç'});
			pm.expect(qs.stringify({a: [1, 2], b: 'ç'})).to.equal('a=1&a=2&b=%C3%A7');
			const url = require('url');
			pm.expect(url.parse('https://h.com:81/p?q=1').port).to.equal('81');
			pm.expect(url.parse('https://h.com/p?q=1', true).query.q).to.equal('1');
			pm.expect(new url.URL('https://h.com/x').pathname).to.equal('/x');
		});
	`)
	requireAllPassed(t, out, 8)
}
