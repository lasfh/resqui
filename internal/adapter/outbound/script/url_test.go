package script

import "testing"

// Testes da classe Url (pm.request.url): não interpreta variáveis nem :id.

func TestUrl(t *testing.T) {
	out := runScript(`
		const u = pm.request.url;
		pm.test('partes', () => {
			pm.expect(u.protocol).to.equal('https'); pm.expect(u.host).to.eql(['api', 'exemplo', 'com']);
			pm.expect(u.port).to.equal('8443'); pm.expect(u.path).to.eql(['v1', 'users', ':id', 'posts']); pm.expect(u.hash).to.equal('topo');
		});
		pm.test('getHost / getRemote', () => {
			pm.expect(u.getHost()).to.equal('api.exemplo.com'); pm.expect(u.getRemote()).to.equal('api.exemplo.com:8443');
			const sdk = require('postman-collection');
			pm.expect(new sdk.Url('https://a.com/x').getRemote(true)).to.equal('a.com:443');
			pm.expect(new sdk.Url('http://a.com/x').getRemote({forcePort: true})).to.equal('a.com:80');
		});
		pm.test('getPath sem valor mantém :id', () => pm.expect(u.getPath()).to.equal('/v1/users/:id/posts'));
		pm.test('variável de caminho foi descoberta', () => pm.expect(u.variables.has('id')).to.be.true);
		pm.test('getPath com valor resolve', () => {
			u.variables.one('id').set('42'); pm.expect(u.getPath()).to.equal('/v1/users/42/posts');
			pm.expect(u.getPath(true)).to.equal('/v1/users/:id/posts'); pm.expect(u.getPath({unresolved: true})).to.equal('/v1/users/:id/posts');
		});
		pm.test('variável de caminho com sufixo', () => {
			const sdk = require('postman-collection');
			const v = new sdk.Url('https://a.com/doc/:id.json'); v.variables.one('id').set('9');
			pm.expect(v.getPath()).to.equal('/doc/9.json');
		});
		pm.test('query repetida', () => {
			pm.expect(u.query.get('ativo')).to.equal('true'); pm.expect(u.query.count()).to.equal(3);
			pm.expect(u.getQueryString()).to.equal('ativo=true&tag=a&tag=b');
		});
		pm.test('toString remonta tudo', () => pm.expect(u.toString()).to.equal('https://api.exemplo.com:8443/v1/users/42/posts?ativo=true&tag=a&tag=b#topo'));
		pm.test('mexer na query', () => {
			u.query.add({key: 'pagina', value: '2'}); u.addQueryParams('ordem=desc&vazio'); u.removeQueryParams('tag');
			pm.expect(u.getPathWithQuery()).to.equal('/v1/users/42/posts?ativo=true&pagina=2&ordem=desc&vazio');
			u.addQueryParams([{key: 'x', value: '1'}]); u.removeQueryParams(['x', {key: 'vazio'}]);
			pm.expect(u.getQueryString()).to.equal('ativo=true&pagina=2&ordem=desc');
		});
		pm.test('parâmetro desligado some do texto; todos desligados, some o "?"', () => {
			const sdk = require('postman-collection');
			const v = new sdk.Url({host: 'a.com', query: [{key: 'x', value: '1', disabled: true}]});
			pm.expect(v.toString()).to.equal('a.com');
			pm.expect(new sdk.Url('a.com?').toString()).to.equal('a.com?');
		});
		pm.test('variáveis ficam como estão', () => {
			const sdk = require('postman-collection');
			const v = new sdk.Url('{{baseUrl}}/a/{{id}}?q={{termo}}&x=1');
			pm.expect(v.getHost()).to.equal('{{baseUrl}}'); pm.expect(v.toString()).to.equal('{{baseUrl}}/a/{{id}}?q={{termo}}&x=1');
			pm.expect(new sdk.Url('http://{{sub}}.exemplo.com/x').host).to.eql(['{{sub}}', 'exemplo', 'com']);
			pm.expect(new sdk.Url('http://{{a.b}}.exemplo.com/x').host).to.eql(['{{a.b}}', 'exemplo', 'com']);
			pm.expect(new sdk.Url('{{host}}:{{porta}}/x').port).to.equal('{{porta}}');
		});
		pm.test('protocolo não é inventado; forceProtocol põe http', () => {
			const sdk = require('postman-collection');
			pm.expect(new sdk.Url('localhost:3000/a').toString()).to.equal('localhost:3000/a');
			pm.expect(new sdk.Url('localhost:3000/a').toString(true)).to.equal('http://localhost:3000/a');
		});
		pm.test("'/' vira um segmento vazio", () => {
			const sdk = require('postman-collection');
			pm.expect(new sdk.Url('http://a.com/').path).to.eql(['']); pm.expect(new sdk.Url('http://a.com').path).to.be.undefined;
			pm.expect(new sdk.Url('http://a.com/').toString()).to.equal('http://a.com/');
		});
		pm.test('credenciais e IPv6', () => {
			const sdk = require('postman-collection');
			const v = new sdk.Url('https://ana:s3:nha@[::1]:8080/x');
			pm.expect(v.auth).to.eql({user: 'ana', password: 's3:nha'}); pm.expect(v.port).to.equal('8080'); pm.expect(v.getHost()).to.equal('[::1]');
			pm.expect(v.toString()).to.equal('https://ana:s3:nha@[::1]:8080/x');
		});
		pm.test('update, parse, isUrl, toJSON', () => {
			const sdk = require('postman-collection');
			const v = new sdk.Url('http://a.com/x');
			v.update('https://b.org/y?z=1'); pm.expect(v.toString()).to.equal('https://b.org/y?z=1');
			v.update({protocol: 'http', host: 'c.net', path: '/p/q', query: {k: 'v'}}); pm.expect(v.toString()).to.equal('http://c.net/p/q?k=v');
			pm.expect(sdk.Url.parse('http://a.com/x?y=1#z')).to.deep.include({protocol: 'http', host: ['a', 'com'], path: ['x'], hash: 'z'});
			pm.expect(sdk.Url.isUrl(v)).to.be.true; pm.expect(sdk.Url.isUrl('http://a')).to.be.false;
			pm.expect(v.toJSON()).to.deep.include({raw: 'http://c.net/p/q?k=v', protocol: 'http', host: ['c', 'net'], path: ['p', 'q']});
		});
		pm.test('getRaw foi descontinuado e lança', () => pm.expect(() => u.getRaw()).to.throw(/discontinued/));
		pm.test('atribuir texto a pm.request.url troca a URL', () => { pm.request.url = 'https://outra.com/z'; });
	`)
	requireAllPassed(t, out, 16)
}

// A URL pode chegar do Go decomposta: o texto, a lista completa de parâmetros
// de consulta e os valores das variáveis de caminho. É assim que o script
// enxerga o valor de `:id` que o usuário preencheu na interface.
func TestDecomposedURLFromGo(t *testing.T) {
	in := preInput(`
		const u = pm.request.url;
		pm.test('o valor da variável de caminho chegou', () => { pm.expect(u.variables.get('id')).to.equal('{{userId}}'); pm.expect(u.getPath()).to.equal('/v1/users/{{userId}}/x/:outra'); });
		pm.test('a variável que o Go não mandou ainda é descoberta no caminho', () => pm.expect(u.variables.has('outra')).to.be.true);
		pm.test('a lista de query que veio vale no lugar da do texto', () => {
			pm.expect(u.query.count()).to.equal(2); pm.expect(u.query.one('desligado').disabled).to.be.true;
			pm.expect(u.toString()).to.equal('https://a.com/v1/users/{{userId}}/x/:outra?ligado=1');
		});
	`)
	in.Request.URL = URL{
		Raw:      "https://a.com/v1/users/:id/x/:outra?ligado=1",
		Query:    []Param{{Key: ptr("ligado"), Value: ptr("1")}, {Key: ptr("desligado"), Value: ptr("2"), Disabled: true}},
		Variable: []Variable{{Key: "id", Value: "{{userId}}"}},
	}
	out := testEngine.Run(t.Context(), in)
	requireAllPassed(t, out, 3)
	if out.RequestChanged {
		t.Error("o script só leu a requisição; RequestChanged devia ser falso")
	}
	if got := out.Request.URL.Raw; got != "https://a.com/v1/users/{{userId}}/x/:outra?ligado=1" {
		t.Errorf("Raw na volta: %s", got)
	}
	if len(out.Request.URL.Query) != 2 || !out.Request.URL.Query[1].Disabled || len(out.Request.URL.Variable) != 2 {
		t.Errorf("a URL não voltou decomposta: %+v", out.Request.URL)
	}
}
