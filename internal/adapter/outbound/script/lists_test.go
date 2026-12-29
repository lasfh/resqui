package script

import "testing"

// Testes das listas da API pm (HeaderList e QueryParam/PropertyList).

func TestHeaderList(t *testing.T) {
	out := runScript(`
		const h = pm.request.headers;
		pm.test('get ignora maiúsculas e devolve o valor', () => pm.expect(h.get('accept')).to.equal('application/json'));
		pm.test('get do que não existe é undefined', () => pm.expect(h.get('nope')).to.be.undefined);
		pm.test('has', () => pm.expect(h.has('ACCEPT') && !h.has('Nope') && h.has('Accept', 'application/json') && !h.has('Accept', 'x')).to.be.true);
		pm.test('one devolve o último dos repetidos', () => pm.expect(h.one('x-trace').value).to.equal('2'));
		pm.test('count e all', () => { pm.expect(h.count()).to.equal(4); pm.expect(h.all()).to.have.lengthOf(4); pm.expect(h.all()).to.not.equal(h.members); });
		pm.test('add com objeto e com texto', () => {
			h.add({key: 'X-Novo', value: 'n'}); h.add('X-Linha: valor com: dois pontos');
			pm.expect(h.get('x-novo')).to.equal('n'); pm.expect(h.get('X-Linha')).to.equal('valor com: dois pontos');
		});
		pm.test('add ignora null, undefined e NaN', () => { const n = h.count(); h.add(null); h.add(undefined); h.add(NaN); pm.expect(h.count()).to.equal(n); });
		pm.test('upsert atualiza ou cria', () => {
			pm.expect(h.upsert({key: 'Accept', value: 'text/plain'})).to.equal(false);
			pm.expect(h.upsert({key: 'X-Criado', value: '1'})).to.equal(true);
			pm.expect(h.upsert(null)).to.equal(null);
			pm.expect(h.get('Accept')).to.equal('text/plain');
			// A chave do item passa a ser a que veio no upsert, como na SDK.
			h.upsert({key: 'x-criado', value: '2'}); pm.expect(h.one('X-Criado').key).to.equal('x-criado');
		});
		pm.test('remove por nome, sem ligar para maiúsculas', () => { h.remove('X-TRACE'); pm.expect(h.has('x-trace')).to.be.false; });
		pm.test('remove por função e por instância', () => {
			h.add({key: 'X-Tmp', value: '1'}); h.add({key: 'X-Tmp2', value: '2'});
			h.remove((x) => x.key === 'X-Tmp'); h.remove(h.one('x-tmp2'));
			pm.expect(h.has('x-tmp') || h.has('x-tmp2')).to.be.false;
		});
		pm.test('each recebe os itens', () => { const nomes = []; h.each((x) => nomes.push(x.key)); pm.expect(nomes).to.include('X-Novo'); });
		pm.test('toObject em minúsculas, sem os desligados', () => {
			const o = h.toObject(true);
			pm.expect(o).to.include({accept: 'text/plain', 'x-novo': 'n'}); pm.expect(o).to.not.have.property('x-off');
			pm.expect(h.toObject(true, true)).to.have.property('Accept');
		});
		pm.test('filter/map/find/reduce/indexOf/idx', () => {
			pm.expect(h.filter((x) => x.disabled).length).to.equal(1);
			pm.expect(h.filter({key: 'Accept'})).to.have.lengthOf(1);
			pm.expect(h.map((x) => x.key)).to.include('Accept');
			pm.expect(h.map('key')).to.include('Accept');
			pm.expect(h.find((x) => x.key === 'X-Novo').value).to.equal('n');
			pm.expect(h.find({key: 'X-Novo'}).value).to.equal('n');
			pm.expect(h.reduce((n, x) => n + 1, 0)).to.equal(h.count());
			pm.expect(h.indexOf('accept')).to.equal(0); pm.expect(h.idx(0).key).to.equal('Accept');
		});
		pm.test('append, prepend, insert e insertAfter', () => {
			const sdk = require('postman-collection');
			const l = new sdk.HeaderList(null, [{key: 'B', value: '2'}]);
			const a = new sdk.Header({key: 'A', value: '1'}), c = new sdk.Header({key: 'C', value: '3'}), d = new sdk.Header({key: 'D', value: '4'});
			l.prepend(a); l.append(d); l.insert(c, d);
			pm.expect(l.map('key').join()).to.equal('A,B,C,D');
			l.insertAfter(d, a); pm.expect(l.map('key').join()).to.equal('A,D,B,C');
		});
		pm.test('clear, populate, repopulate e assimilate', () => {
			const sdk = require('postman-collection');
			const l = new sdk.HeaderList(null, [{key: 'A', value: '1'}]);
			l.populate([{key: 'B', value: '2'}]); pm.expect(l.count()).to.equal(2);
			l.populate('C: 3\r\nD: 4'); pm.expect(l.get('d')).to.equal('4');
			l.repopulate({E: '5', F: '6'}); pm.expect(l.map('key').join()).to.equal('E,F');
			l.assimilate([{key: 'E', value: 'novo'}, {key: 'G', value: '7'}], true);
			pm.expect(l.toObject()).to.eql({e: 'novo', g: '7'});
			l.clear(); pm.expect(l.count()).to.equal(0);
		});
		pm.test('toString é o bloco de headers', () => pm.expect(h.toString()).to.include('Accept: text/plain\r\n'));
		pm.test('Header: toString, valueOf, criação por texto', () => {
			const sdk = require('postman-collection');
			const x = new sdk.Header('Content-Type: text/html');
			pm.expect(String(x)).to.equal('Content-Type: text/html'); pm.expect(x.valueOf()).to.equal('text/html');
			pm.expect(x == 'text/html').to.be.true;
			pm.expect(sdk.Header.parse('A: 1\nB: 2')).to.eql([{key: 'A', value: '1'}, {key: 'B', value: '2'}]);
			pm.expect(sdk.Header.isHeader(x)).to.be.true;
		});
		pm.test('é uma classe de verdade', () => {
			const sdk = require('postman-collection');
			pm.expect(h).to.be.instanceOf(sdk.HeaderList); pm.expect(h).to.be.instanceOf(sdk.PropertyList);
			pm.expect(h.one('accept')).to.be.instanceOf(sdk.Header);
			pm.expect(JSON.parse(JSON.stringify(h))[0]).to.eql({key: 'Accept', value: 'text/plain'});
			pm.expect(Object.keys(h)).to.eql(['members']);
			pm.expect(sdk.PropertyList.isPropertyList(h)).to.be.true;
		});
	`)
	requireAllPassed(t, out, 18)
}

// A lista de query diferencia maiúsculas e aceita repetição: é a mesma
// PropertyList com outras regras, ditadas pelo tipo dos itens.
func TestQueryList(t *testing.T) {
	out := runScript(`
		const q = pm.request.url.query;
		pm.test('chaves repetidas viram array em toObject', () => pm.expect(q.toObject()).to.eql({ativo: 'true', tag: ['a', 'b']}));
		pm.test('a busca diferencia maiúsculas', () => { pm.expect(q.has('Ativo')).to.be.false; pm.expect(q.get('ativo')).to.equal('true'); });
		pm.test('one devolve o último', () => pm.expect(q.one('tag').value).to.equal('b'));
		pm.test('toObject mantém a grafia das chaves', () => { q.add({key: 'Maiuscula', value: '1'}); pm.expect(q.toObject()).to.have.property('Maiuscula'); });
		pm.test('add com texto', () => { q.add('pagina=2'); pm.expect(q.get('pagina')).to.equal('2'); });
		pm.test('parâmetro sem valor: null; com igual: vazio', () => {
			const sdk = require('postman-collection');
			pm.expect(sdk.QueryParam.parse('a&b=&c=1')).to.eql([{key: 'a', value: null}, {key: 'b', value: ''}, {key: 'c', value: '1'}]);
			pm.expect(sdk.QueryParam.unparse([{key: 'a', value: null}, {key: 'b', value: ''}, {key: 'c', value: '1'}])).to.equal('a&b=&c=1');
			pm.expect(new sdk.QueryParam({key: 'x', value: null}).valueOf()).to.equal('');
		});
		pm.test('unparse só codifica o que quebraria a query, e nunca dentro de {{}}', () => {
			const sdk = require('postman-collection');
			pm.expect(sdk.QueryParam.unparse([{key: 'a&b', value: 'c#d=e'}, {key: 'k=1', value: '{{v&x}}'}])).to.equal('a%26b=c%23d=e&k%3D1={{v&x}}');
			pm.expect(sdk.QueryParam.unparse([{key: 'x', value: '1', disabled: true}, {key: 'y', value: '2'}])).to.equal('y=2');
			pm.expect(sdk.QueryParam.unparse({a: '1', b: '2'})).to.equal('a=1&b=2');
		});
	`)
	requireAllPassed(t, out, 7)
}
