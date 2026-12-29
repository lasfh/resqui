package script

import (
	"strings"
	"testing"
)

// Testes de pm.test, pm.expect e pm.info.

func TestPmTest(t *testing.T) {
	out := runScript(`
		pm.test('síncrono passa', () => {});
		pm.test('síncrono falha', () => { pm.expect({a: 1}).to.eql({a: 2}); });
		pm.test('lança erro comum', () => { throw new TypeError('quebrou'); });
		pm.test.skip('pulado');
		pm.test('callback passa', (done) => setTimeout(done, 10));
		pm.test('callback falha', (done) => setTimeout(() => done(new Error('via done')), 5));
		pm.test('async passa', async () => { await new Promise((r) => setTimeout(r, 5)); pm.expect(1).to.equal(1); });
		pm.test('async falha depois do await', async () => { await null; pm.expect(1).to.equal(2); });
		pm.test('done nunca chamado', (done) => {});
		pm.test('sem função conta como passou');
		pm.test('encadeia', () => {}).test('encadeado', () => {});
		pm.test('index conta os anteriores', () => pm.expect(pm.test.index()).to.equal(13));
		pm.test('lança texto', () => { throw 'só um texto'; });
		pm.test('lança objeto sem mensagem', () => { throw {codigo: 7}; });
		pm.test(42, () => {});
		pm.test('devolve pm', () => pm.expect(pm.test('interno', () => {})).to.equal(pm));
	`)
	requireTests(t, out, "síncrono passa=ok", "síncrono falha=FALHA", "lança erro comum=FALHA", "pulado=pulado",
		"callback passa=ok", "callback falha=FALHA", "async passa=ok", "async falha depois do await=FALHA",
		"done nunca chamado=FALHA", "sem função conta como passou=ok", "encadeia=ok", "encadeado=ok", "index conta os anteriores=ok",
		"lança texto=FALHA", "lança objeto sem mensagem=FALHA", "42=ok", "devolve pm=ok", "interno=ok")
	byName := map[string]TestResult{}
	for _, r := range out.Tests {
		byName[r.Name] = r
	}
	if e := byName["síncrono falha"].Error; e == nil || e.Name != "AssertionError" || e.Message != "expected { a: 1 } to deeply equal { a: 2 }" || e.Actual != "{a: 1}" || e.Expected != "{a: 2}" {
		t.Errorf("erro de asserção: %+v", e)
	}
	if e := byName["lança erro comum"].Error; e == nil || e.Name != "TypeError" || e.Message != "quebrou" {
		t.Errorf("erro comum: %+v", e)
	}
	if e := byName["callback falha"].Error; e == nil || e.Message != "via done" {
		t.Errorf("erro via done: %+v", e)
	}
	if e := byName["async falha depois do await"].Error; e == nil || e.Message != "expected 1 to equal 2" {
		t.Errorf("DIVERGÊNCIA D1: a asserção depois do await devia reprovar o teste: %+v", e)
	}
	if e := byName["done nunca chamado"].Error; e == nil || !strings.Contains(e.Message, "done() não foi chamado") {
		t.Errorf("DIVERGÊNCIA D2: o teste que nunca termina devia aparecer como falha explicada: %+v", e)
	}
	if e := byName["lança texto"].Error; e == nil || e.Name != "Error" || e.Message != "só um texto" {
		t.Errorf("throw de texto: %+v", e)
	}
	if e := byName["lança objeto sem mensagem"].Error; e == nil || e.Message != "[object Object]" {
		t.Errorf("throw de objeto: %+v", e)
	}
	if !byName["callback passa"].Async || !byName["async passa"].Async || byName["síncrono passa"].Async {
		t.Errorf("marcação de assíncrono errada")
	}
	if !byName["pulado"].Skipped || byName["pulado"].Index != 3 {
		t.Errorf("teste pulado: %+v", byName["pulado"])
	}
	// A ordem do relato é a de criação, mesmo quando os testes terminam fora de ordem.
	for i, r := range out.Tests {
		if r.Index != i {
			t.Errorf("teste %q está na posição %d com índice %d", r.Name, i, r.Index)
		}
	}
}

func TestPmExpect(t *testing.T) {
	out := runScript(`
		pm.test('estilo BDD completo', () => {
			pm.expect({a: 1, b: [1, 2, {c: 3}]}).to.deep.equal({a: 1, b: [1, 2, {c: 3}]});
			pm.expect({a: {b: [{c: 7}]}}).to.have.nested.property('a.b[0].c', 7);
			pm.expect([1, 2, 3]).to.include(2).and.to.have.lengthOf(3);
			pm.expect('hello world').to.match(/^hello/);
			pm.expect(5).to.be.above(3).and.below(10).and.to.be.oneOf([4, 5, 6]);
			pm.expect(() => { throw new TypeError('boom'); }).to.throw(TypeError, /boom/);
			pm.expect(pm.response.json()).to.have.all.keys('id', 'nome', 'tags', 'perfil');
		});
		pm.test('require("chai") não é suportado', () => {
			pm.expect(() => require('chai')).to.throw(/não é suportado pelo Resqui/);
		});
		pm.test('propriedade errada é acusada', () => {
			pm.expect(() => pm.expect(true).to.be.tru).to.throw(/Invalid assertion property: tru/);
		});
		pm.test('mensagem personalizada', () => {
			let m; try { pm.expect(1, 'o contador').to.equal(2); } catch (e) { m = e.message; }
			pm.expect(m).to.equal('o contador: expected 1 to equal 2');
		});
	`)
	requireAllPassed(t, out, 4)
}

func TestBootstrapCompiles(t *testing.T) {
	if _, err := bootstrapProgram(); err != nil {
		t.Errorf("o bootstrap não compila: %v", err)
	}
}

func TestPmInfo(t *testing.T) {
	in := testInput(`
		pm.test('pm.info', () => {
			pm.expect(pm.info.eventName).to.equal('test'); pm.expect(pm.info.requestName).to.equal('Buscar usuário');
			pm.expect(pm.info.iteration).to.equal(2); pm.expect(pm.info.iterationCount).to.equal(5); pm.expect(pm.info.requestId).to.equal('req-1');
		});
		pm.test('pm.info é somente leitura', () => { pm.info.eventName = 'x'; pm.expect(pm.info.eventName).to.equal('test'); });
		pm.test('as propriedades de pm são somente leitura, mas pm aceita extras', () => {
			const antes = pm.request; pm.request = null; pm.expect(pm.request).to.equal(antes);
			pm.meuAjudante = () => 7; pm.expect(pm.meuAjudante()).to.equal(7);
		});
		pm.test('o que o Resqui não tem é undefined, como no Newman', () => {
			for (const n of ['datasets', 'state', 'mock', 'message']) pm.expect(pm[n], n).to.be.undefined;
		});
	`)
	in.Info.Iteration, in.Info.IterationCount = 2, 5
	requireAllPassed(t, testEngine.Run(t.Context(), in), 4)

	out := runPreScript(`pm.test('em pré-requisição', () => { pm.expect(pm.info.eventName).to.equal('prerequest'); pm.expect(pm.response).to.be.undefined; pm.expect('response' in pm).to.be.false; });`)
	requireAllPassed(t, out, 1)
}
