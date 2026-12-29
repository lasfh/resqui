package script

import (
	"strings"
	"testing"
)

// Testes da interface legada, console e require de lista fechada.

func TestLegacyInterface(t *testing.T) {
	out := runScript(`
		var corpo = JSON.parse(responseBody);
		tests["status é 200"] = responseCode.code === 200 && responseCode.name === "OK";
		tests["nome veio"] = corpo.nome === "Ana";
		tests["tempo razoável"] = responseTime < 100;
		tests["header antigo"] = postman.getResponseHeader("content-type").indexOf("json") > 0 && responseHeaders["Content-Type"] !== undefined;
		tests["isto falha"] = corpo.id === 8;
		tests["request legado"] = request.method === "GET" && request.url.indexOf("https://") === 0 && request.headers.accept === "application/json" && request.id === "req-1" && request.name === "Buscar usuário";
		tests["ambiente legado"] = environment.token === "t-123" && globals.soGlobal === "g" && data.usuario === "ana" && iteration === 0;
		tests["cookie legado"] = postman.getResponseCookie("sessao").value === "abc%20123" && pm.cookies.get("SESSAO") === "abc 123" && Array.isArray(responseCookies);
		postman.setEnvironmentVariable("contador", 3);
		postman.setGlobalVariable("obj", {a: 1});
		postman.clearEnvironmentVariable("token");
		tests["set converte para texto"] = postman.getEnvironmentVariable("contador") === "3" && environment.contador === "3" && postman.getEnvironmentVariable("token") === undefined;
		tests["xml2Json"] = (function () {
			var j = xml2Json('<?xml version="1.0"?><soap:Envelope xmlns:soap="http://s"><soap:Body><r id="1" ok="true"> texto </r><item>a</item><item>b</item><vazio/></soap:Body></soap:Envelope>');
			var b = j["soap:Envelope"]["soap:Body"];
			return j["soap:Envelope"].$["xmlns:soap"] === "http://s" && b.r._ === "texto" && b.r.$.id === "1" && b.item.join() === "a,b" && b.vazio === "";
		})();
		tests["xml2Json engole erro"] = xml2Json("<a><b></a>") === undefined;
		postman.setNextRequest("Próxima requisição");
		pm.test("pm.test e tests[] convivem", function () { pm.expect(pm.test.index()).to.equal(1); });
	`)
	requireTests(t, out, "pm.test e tests[] convivem=ok", "status é 200=ok", "nome veio=ok", "tempo razoável=ok", "header antigo=ok",
		"isto falha=FALHA", "request legado=ok", "ambiente legado=ok", "cookie legado=ok", "set converte para texto=ok",
		"xml2Json=ok", "xml2Json engole erro=ok")
	if len(out.Tests) > 5 {
		if e := out.Tests[5].Error; e == nil || e.Name != "AssertionError" || e.Message != "expected false to be truthy" {
			t.Errorf("erro do tests[] que falhou: %+v", e)
		}
	}
	if !out.Next.Defined || out.Next.Value == nil || *out.Next.Value != "Próxima requisição" {
		t.Errorf("setNextRequest: %+v", out.Next)
	}
	if got := out.Mutations.Globals; len(got) != 1 || got[0].Value != "[object Object]" {
		t.Errorf("setGlobalVariable com objeto deveria virar texto: %+v", got)
	}
	if got := out.Mutations.Environment; len(got) != 2 || got[0].Op != MutationSet || got[1].Op != MutationUnset || got[1].Key != "token" {
		t.Errorf("mutações do ambiente: %+v", got)
	}
}

// Escrever nos objetos legados environment/globals não persiste; limpar o
// escopo pelo postman.* sim. A diretiva "use sandbox2" é aceita e ignorada.
func TestLegacyOnlyPersistsViaPostman(t *testing.T) {
	out := runScript(`'use sandbox2';
		environment.solto = 'x';
		globals.solto = 'y';
		postman.clearGlobalVariables();
		tests['globais limpos'] = pm.globals.toObject().host === undefined && typeof tests === 'object';
	`)
	requireTests(t, out, "globais limpos=ok")
	if len(out.Mutations.Environment) != 0 {
		t.Errorf("escrita em environment legado persistiu: %+v", out.Mutations.Environment)
	}
	if len(out.Mutations.Globals) == 0 {
		t.Error("clearGlobalVariables não gerou mutação")
	}
}

func TestConsole(t *testing.T) {
	out := runScript(`
		console.log('texto', 42, true, null, undefined, {a: 1, 'b-c': [1, 'x']}, [1, [2]]);
		console.warn(new Error('ops'), function nomeada() {}, new Map([[1, 'a']]), new Set([1]), new Date(0), /x/g, 10n);
		const ciclo = {nome: 'c'}; ciclo.eu = ciclo; console.error(ciclo);
		console.info(pm.response.headers.one('content-type'));
		console.debug('%s não é formatado', 'isto');
		// Métodos extras do console são aceitos como no-op ou log.
		console.table([1]); console.dir({}); console.trace('t'); console.assert(true); console.group('g'); console.groupEnd(); console.time('x'); console.timeEnd('x'); console.count();
	`)
	if out.Err != nil {
		t.Fatal(out.Err)
	}
	want := []string{
		`log: texto 42 true null undefined {a: 1, "b-c": [1, "x"]} [1, [2]]`,
		`warn: Error: ops [Function: nomeada] Map(1) {1 => "a"} Set(1) {1} 1970-01-01T00:00:00.000Z /x/g 10n`,
		`error: {nome: "c", eu: [Circular]}`,
		`info: Header {key: "Content-Type", value: "application/json; charset=utf-8"}`,
		`debug: %s não é formatado isto`,
	}
	if len(out.Console) < len(want) {
		t.Fatalf("console: %d entradas, esperava pelo menos %d: %+v", len(out.Console), len(want), out.Console)
	}
	for i, w := range want {
		if got := out.Console[i].Level + ": " + out.Console[i].Message; got != w {
			t.Errorf("console[%d]:\n got: %s\nwant: %s", i, got, w)
		}
	}
	// console.clear apaga o que veio antes, como no aplicativo.
	out = runScript(`console.log('a'); console.clear(); console.log('b');`)
	if got := consoleLines(out); got != "b" {
		t.Errorf("clear: %q", got)
	}
}

func TestRequire(t *testing.T) {
	out := runScript(`
		const erro = (m) => { try { require(m); return 'carregou'; } catch (e) { return e.message; } };
		pm.test('módulos do Postman que o Resqui não tem dizem isso', () => {
			pm.expect(erro('cheerio')).to.equal("o módulo 'cheerio' do sandbox do Postman ainda não é suportado pelo Resqui");
			pm.expect(erro('fs')).to.include('ainda não é suportado pelo Resqui');
			for (const m of ['chai', 'lodash', 'crypto-js', 'moment', 'ajv', 'tv4']) {
				pm.expect(erro(m), m).to.include('ainda não é suportado pelo Resqui');
			}
		});
		pm.test('o resto não existe, com mensagem clara', () => {
			pm.expect(erro('child_process')).to.include("módulo 'child_process' não encontrado");
			pm.expect(erro('./local')).to.include('não carrega pacotes externos nem arquivos');
		});
		pm.test('pm.require recusa com o nome do pacote', () => {
			pm.expect(() => pm.require('@time/pacote')).to.throw(/pm.require não é suportado pelo Resqui: o pacote '@time\/pacote'/);
		});
		pm.test('globais sem suporte explicam', () => {
			pm.expect(() => _).to.throw('_ não é suportado pelo Resqui');
			pm.expect(() => CryptoJS).to.throw('CryptoJS não é suportado pelo Resqui');
			pm.expect(() => tv4).to.throw('tv4 não é suportado pelo Resqui');
			pm.expect(() => moment).to.throw('moment não é suportado pelo Resqui');
			pm.expect(() => cheerio.load('<a>')).to.throw('cheerio não é suportado pelo Resqui');
			pm.expect(() => Backbone.Model).to.throw('Backbone não é suportado pelo Resqui');
		});
		pm.test('a lista inteira carrega', () => {
			for (const m of ['uuid', 'xml2js', 'csv-parse/lib/sync', 'atob', 'btoa',
				'buffer', 'url', 'querystring', 'util', 'path', 'events', 'assert', 'postman-collection', 'node:util']) {
				pm.expect(require(m), m).to.not.equal(undefined);
			}
		});
		pm.test('dois require devolvem o mesmo objeto', () => {
			pm.expect(require('util')).to.equal(require('util'));
			pm.expect(require('assert')).to.equal(require('assert'));
		});
		pm.test('uuid é função com v4', () => {
			const uuid = require('uuid');
			pm.expect(uuid()).to.match(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
			pm.expect(uuid.v4()).to.not.equal(uuid.v4());
		});
		pm.test('postman-collection entrega as classes de pm', () => {
			const sdk = require('postman-collection');
			pm.expect(pm.request).to.be.instanceOf(sdk.Request);
			pm.expect(pm.response.headers).to.be.instanceOf(sdk.HeaderList);
			pm.expect(new sdk.Url('https://a.b/c?d=1').getQueryString()).to.equal('d=1');
		});
	`)
	requireAllPassed(t, out, 8)
	if strings.Contains(consoleLines(out), "TypeError") {
		t.Error("um módulo inexistente virou TypeError solto")
	}
}
