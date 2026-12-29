package script

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/variable"
)

// Testes dos escopos e precedência de variáveis da API pm.

// O gerador de variáveis dinâmicas do projeto atende a interface que o
// sandbox declara: é ele que New usa quando Options.Dynamic fica vazio.
var _ DynamicVars = (*variable.Generator)(nil)

// mutationsText descreve as mutações na ordem, uma por linha: escopo,
// operação, chave, valor tipado (em JSON) e o texto que o JavaScript calculou
// para gravar.
func mutationsText(m Mutations) string {
	var got []string
	for _, e := range []struct {
		name string
		ms   []Mutation
	}{{"environment", m.Environment}, {"globals", m.Globals}, {"collection", m.Collection}, {"local", m.Local}} {
		for _, x := range e.ms {
			v, _ := json.Marshal(x.Value)
			got = append(got, e.name+" "+x.Op+" "+x.Key+" "+string(v)+" «"+x.Text+"»")
		}
	}
	return strings.Join(got, "\n")
}

func TestVariables(t *testing.T) {
	in := testInput(`
		pm.test('precedência: ambiente vence coleção, que vence globais', () => {
			pm.expect(pm.variables.get('host')).to.equal('ambiente.exemplo.com');
			pm.expect(pm.variables.get('versao')).to.equal('v1'); pm.expect(pm.variables.get('soGlobal')).to.equal('g');
			pm.expect(pm.collectionVariables.get('host')).to.equal('colecao.exemplo.com'); pm.expect(pm.globals.get('host')).to.equal('global.exemplo.com');
		});
		pm.test('dados da iteração vencem o ambiente; local vence tudo', () => {
			pm.environment.set('usuario', 'do ambiente'); pm.expect(pm.variables.get('usuario')).to.equal('ana');
			pm.variables.set('usuario', 'local'); pm.expect(pm.variables.get('usuario')).to.equal('local');
			pm.expect(pm.iterationData.get('usuario')).to.equal('ana'); pm.expect(pm.environment.get('usuario')).to.equal('do ambiente');
		});
		pm.test('has, desligada não conta', () => {
			pm.expect(pm.environment.has('token')).to.be.true; pm.expect(pm.environment.has('desligada')).to.be.false;
			pm.expect(pm.environment.get('desligada')).to.be.undefined; pm.expect(pm.variables.has('nada')).to.be.false;
			pm.expect(pm.variables.has('versao')).to.be.true; pm.expect(pm.environment.has('versao')).to.be.false;
		});
		pm.test('set mantém o tipo dentro do script', () => {
			pm.environment.set('n', 5); pm.environment.set('b', false); pm.environment.set('o', {a: [1]}); pm.environment.set('nulo', null);
			pm.expect(pm.environment.get('n')).to.equal(5); pm.expect(pm.environment.get('b')).to.equal(false);
			pm.expect(pm.environment.get('o')).to.eql({a: [1]}); pm.expect(pm.environment.get('nulo')).to.equal(null);
			const o = {mesmo: true}; pm.variables.set('ref', o); pm.expect(pm.variables.get('ref')).to.equal(o);
		});
		pm.test('set com tipo explícito converte', () => {
			pm.variables.set('num', '42', 'number'); pm.expect(pm.variables.get('num')).to.equal(42);
			pm.variables.set('txt', 7, 'string'); pm.expect(pm.variables.get('txt')).to.equal('7');
			pm.variables.set('sim', 'x', 'boolean'); pm.expect(pm.variables.get('sim')).to.equal(true);
			pm.variables.set('lista', [1, 2], 'array'); pm.expect(pm.variables.get('lista')).to.eql([1, 2]);
			pm.variables.set('obj', {a: 1}, 'object'); pm.expect(pm.variables.get('obj')).to.eql({a: 1});
		});
		pm.test('função como valor é chamada a cada leitura', () => {
			let n = 0; pm.variables.set('contador', () => ++n);
			pm.expect(pm.variables.get('contador')).to.equal(2); pm.expect(pm.variables.get('contador')).to.equal(3);
			pm.expect(pm.variables.replaceIn('{{contador}}')).to.equal('4');
		});
		pm.test('replaceIn resolve por precedência, encadeado, e deixa o que não conhece', () => {
			pm.environment.set('url', 'https://{{host}}/{{versao}}');
			pm.expect(pm.variables.replaceIn('{{url}}/u/{{n}}?x={{naoExiste}}&o={{o}}')).to.equal('https://ambiente.exemplo.com/v1/u/5?x={{naoExiste}}&o=[object Object]');
			pm.expect(pm.environment.replaceIn('{{versao}}')).to.equal('{{versao}}'); // o ambiente sozinho não enxerga a coleção
			pm.expect(pm.variables.replaceIn({a: ['{{versao}}'], n: 1})).to.eql({a: ['v1'], n: 1});
			pm.expect(pm.variables.replaceIn(['{{versao}}', 2])).to.eql(['v1', 2]);
			pm.expect(pm.variables.replaceIn(42)).to.equal(42); pm.expect(pm.variables.replaceIn(null)).to.equal(null);
			// null vira o texto "null"; undefined vira texto vazio; os dois SÃO substituídos.
			pm.environment.set('indefinida', undefined);
			pm.expect(pm.variables.replaceIn('[{{nulo}}][{{indefinida}}][{{b}}]')).to.equal('[null][][false]');
			pm.environment.unset('indefinida');
			pm.variables.set('arr', [1, 2]); pm.expect(pm.variables.replaceIn('{{arr}}')).to.equal('1,2');
		});
		pm.test('replaceIn resolve de dentro para fora', () => {
			pm.variables.set('qual', 'versao'); pm.expect(pm.variables.replaceIn('{{{{qual}}}}')).to.equal('v1');
		});
		pm.test('referência circular não trava', () => {
			pm.variables.set('a1', '{{a2}}'); pm.variables.set('a2', '{{a1}}');
			pm.expect(pm.variables.replaceIn('{{a1}}')).to.match(/^\{\{a[12]\}\}$/);
		});
		pm.test('variáveis dinâmicas', () => {
			pm.expect(pm.variables.replaceIn('{{$guid}}')).to.match(/^[0-9a-f-]{36}$/);
			pm.expect(pm.variables.replaceIn('{{$guid}}')).to.not.equal(pm.variables.replaceIn('{{$guid}}'));
			pm.expect(Number(pm.variables.replaceIn('{{$timestamp}}'))).to.be.closeTo(Date.now() / 1000, 5);
			pm.expect(Number(pm.variables.replaceIn('{{$randomInt}}'))).to.be.within(0, 1000);
			pm.expect(pm.variables.replaceIn('{{$naoExiste}}')).to.equal('{{$naoExiste}}');
			pm.expect(pm.environment.replaceIn('{{$guid}}')).to.match(/^[0-9a-f-]{36}$/);
		});
		pm.test('variável do usuário vence a dinâmica de mesmo nome', () => {
			pm.variables.set('$guid', 'minha'); pm.expect(pm.variables.replaceIn('{{$guid}}')).to.equal('minha'); pm.variables.unset('$guid');
		});
		pm.test('toObject junta os escopos', () => {
			pm.expect(pm.variables.toObject()).to.include({host: 'ambiente.exemplo.com', versao: 'v1', soGlobal: 'g', usuario: 'local'});
			pm.expect(pm.environment.toObject()).to.not.have.property('desligada');
			pm.expect(pm.iterationData.toObject()).to.eql({usuario: 'ana'});
		});
		pm.test('toJSON', () => {
			pm.expect(pm.iterationData.toJSON()).to.eql({values: [{key: 'usuario', value: 'ana', type: 'any'}]});
			pm.expect(pm.environment.toJSON().name).to.equal('Homologação');
		});
		pm.test('unset tira as ligadas e deixa as desligadas; clear tira tudo', () => {
			pm.environment.unset('token'); pm.expect(pm.environment.has('token')).to.be.false;
			pm.environment.unset('desligada'); pm.expect(pm.environment.values.count()).to.be.above(0);
			pm.expect(pm.environment.values.filter((v) => v.key === 'desligada')).to.have.lengthOf(1);
			pm.globals.clear(); pm.expect(pm.globals.toObject()).to.eql({}); pm.expect(pm.variables.get('host')).to.equal('ambiente.exemplo.com');
		});
		pm.test('nome do ambiente', () => { pm.expect(pm.environment.name).to.equal('Homologação'); pm.expect(pm.globals.name).to.be.undefined; });
		pm.test('são VariableScope de verdade', () => {
			const sdk = require('postman-collection');
			pm.expect(pm.environment).to.be.instanceOf(sdk.VariableScope); pm.expect(pm.environment.values).to.be.instanceOf(sdk.VariableList);
			pm.expect(pm.environment.values.one('host')).to.be.instanceOf(sdk.Variable);
			const solto = new sdk.VariableScope([{key: 'a', value: 1}]); solto.set('b', 2);
			pm.expect(solto.toObject()).to.eql({a: 1, b: 2});
		});
		pm.collectionVariables.set('ultimoId', pm.response.json().id);
	`)
	in.Scopes.EnvironmentName = "Homologação"
	out := testEngine.Run(context.Background(), in)
	requireAllPassed(t, out, 16)

	// O que atravessa de volta é a lista de operações, na ordem, com o tipo
	// que o script deu ao valor e o texto que o JavaScript calculou para gravar.
	want := strings.Join([]string{
		`environment set usuario "do ambiente" «do ambiente»`,
		`environment set n 5 «5»`,
		`environment set b false «false»`,
		`environment set o {"a":[1]} «[object Object]»`,
		`environment set nulo null «null»`,
		`environment set url "https://{{host}}/{{versao}}" «https://{{host}}/{{versao}}»`,
		`environment set indefinida null «»`,
		`environment unset indefinida null «»`,
		`environment unset token null «»`,
		`environment unset desligada null «»`,
		`globals unset host null «»`,
		`globals unset soGlobal null «»`,
		`collection set ultimoId 7 «7»`,
		`local set usuario "local" «local»`,
		`local set ref {"mesmo":true} «[object Object]»`,
		`local set num 42 «42»`,
		`local set txt "7" «7»`,
		`local set sim true «true»`,
		`local set lista [1,2] «1,2»`,
		`local set obj {"a":1} «[object Object]»`,
		`local set contador 1 «1»`,
		`local set arr [1,2] «1,2»`,
		`local set qual "versao" «versao»`,
		`local set a1 "{{a2}}" «{{a2}}»`,
		`local set a2 "{{a1}}" «{{a1}}»`,
		`local set $guid "minha" «minha»`,
		`local unset $guid null «»`,
	}, "\n")
	if got := mutationsText(out.Mutations); got != want {
		t.Errorf("mutações:\n--- obtido ---\n%s\n--- esperado ---\n%s", got, want)
	}
}

// Cada tipo de JSON atravessa a fronteira nos dois sentidos sem mudar: o que
// o Go manda num escopo o script lê com o mesmo tipo, e o que o script grava
// volta com o tipo que ele deu.
func TestVariableTypesAcrossBoundary(t *testing.T) {
	in := testInput(`
		pm.test('o que veio do Go chega tipado', () => {
			pm.expect(pm.environment.get('texto')).to.equal('abc'); pm.expect(pm.environment.get('numero')).to.equal(1.5);
			pm.expect(pm.environment.get('inteiro')).to.equal(7); pm.expect(pm.environment.get('sim')).to.equal(true);
			pm.expect(pm.environment.get('nulo')).to.equal(null); pm.expect(pm.environment.get('lista')).to.eql([1, 'a', null]);
			pm.expect(pm.environment.get('objeto')).to.eql({a: {b: [true]}});
		});
		pm.test('a substituição converte pela regra do Postman', () => {
			pm.expect(pm.variables.replaceIn('{{texto}}|{{numero}}|{{inteiro}}|{{sim}}|{{nulo}}|{{lista}}|{{objeto}}')).to.equal('abc|1.5|7|true|null|1,a,|[object Object]');
		});
		for (const k of ['texto', 'numero', 'inteiro', 'sim', 'nulo', 'lista', 'objeto']) pm.globals.set(k, pm.environment.get(k));
		pm.globals.set('data', new Date(0)); pm.globals.set('grande', 10n); pm.globals.set('nan', NaN);
		const ciclo = {}; ciclo.eu = ciclo; pm.globals.set('ciclo', ciclo);
		pm.globals.set('simbolico', {toString() { return 'do meu jeito'; }});
	`)
	in.Scopes.Environment = []Variable{
		{Key: "texto", Value: "abc"}, {Key: "numero", Value: 1.5}, {Key: "inteiro", Value: 7}, {Key: "sim", Value: true},
		{Key: "nulo", Value: nil}, {Key: "lista", Value: []any{1, "a", nil}}, {Key: "objeto", Value: map[string]any{"a": map[string]any{"b": []any{true}}}},
	}
	out := testEngine.Run(context.Background(), in)
	requireAllPassed(t, out, 2)
	want := strings.Join([]string{
		`globals set texto "abc" «abc»`,
		`globals set numero 1.5 «1.5»`,
		`globals set inteiro 7 «7»`,
		`globals set sim true «true»`,
		`globals set nulo null «null»`,
		`globals set lista [1,"a",null] «1,a,»`,
		`globals set objeto {"a":{"b":[true]}} «[object Object]»`,
		`globals set data "1970-01-01T00:00:00.000Z" «` + "DATA" + `»`,
		`globals set grande "10" «10»`,
		`globals set nan null «NaN»`,
		// O que não serializa (um ciclo) volta como o texto que a substituição daria.
		`globals set ciclo "[object Object]" «[object Object]»`,
		`globals set simbolico {} «do meu jeito»`,
	}, "\n")
	got := mutationsText(out.Mutations)
	// O texto de uma data depende do fuso do processo; o que importa é que veio.
	for _, m := range out.Mutations.Globals {
		if m.Key == "data" {
			if !strings.Contains(m.Text, "1970") && !strings.Contains(m.Text, "1969") {
				t.Errorf("texto da data: %q", m.Text)
			}
			got = strings.Replace(got, "«"+m.Text+"»", "«DATA»", 1)
		}
	}
	if got != want {
		t.Errorf("mutações:\n--- obtido ---\n%s\n--- esperado ---\n%s", got, want)
	}
}

// A tupla de uma mutação é o formato do rastreador da SDK com um elemento a
// mais; ler e escrever têm que ser inversos, e o que não é uma operação
// conhecida é recusado.
func TestMutationJSON(t *testing.T) {
	for _, text := range []string{`["set","a",{"b":[1,2]},"[object Object]"]`, `["set","n",5,"5"]`, `["unset","a"]`} {
		var m Mutation
		if err := json.Unmarshal([]byte(text), &m); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		roundTrip, err := json.Marshal(m)
		if err != nil || string(roundTrip) != text {
			t.Errorf("ida e volta: %s virou %s (%v)", text, roundTrip, err)
		}
	}
	for _, bad := range []string{`["apagar","a"]`, `["set"]`, `{"op":"set"}`, `["set",5,1,"1"]`, `["set","a",1,2]`} {
		var m Mutation
		if err := json.Unmarshal([]byte(bad), &m); err == nil {
			t.Errorf("%s devia ser recusado; virou %+v", bad, m)
		}
	}
}
