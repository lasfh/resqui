import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  aplicarPathVars,
  contarPathVars,
  nomesDoCaminho,
  normalizarPathVars,
  pathVarsDaURL,
  variavelDoSegmento,
} from '../../src/lib/path-vars.ts'
import type { KeyValue } from '../../src/lib/types.ts'

const linha = (key: string, value = '', extra: Partial<KeyValue> = {}): KeyValue => ({
  key,
  value,
  enabled: true,
  ...extra,
})

test('variavelDoSegmento segue a regra do SDK do Postman', async (t) => {
  // Espelha TestPathVariable (internal/adapter/outbound/format/postman).
  const casos: { segmento: string; esperado: { nome: string; sufixo: string } | null }[] = [
    { segmento: ':id', esperado: { nome: 'id', sufixo: '' } },
    { segmento: ':id.json', esperado: { nome: 'id', sufixo: '.json' } },
    { segmento: ':', esperado: null },
    { segmento: 'a:id', esperado: null },
    { segmento: ':id-name', esperado: { nome: 'id-name', sufixo: '' } },
    { segmento: ':v1.2.x', esperado: { nome: 'v1', sufixo: '.2.x' } },
    { segmento: ':.json', esperado: null },
    { segmento: 'id', esperado: null },
  ]
  for (const caso of casos) {
    await t.test(caso.segmento, () => {
      assert.deepEqual(variavelDoSegmento(caso.segmento), caso.esperado)
    })
  }
})

test('nomesDoCaminho só olha o caminho', async (t) => {
  const casos: { url: string; nomes: string[] }[] = [
    { url: 'https://api.test/pedidos/:id', nomes: ['id'] },
    // Prefixo comum não confunde: são duas variáveis.
    { url: 'https://api.test/u/:id/x/:idTipo', nomes: ['id', 'idTipo'] },
    { url: 'https://api.test/arquivos/:x.json', nomes: ['x'] },
    { url: '{{base}}/pedidos/:id', nomes: ['id'] },
    // Sem esquema: o primeiro pedaço é host, e a porta não é variável.
    { url: 'localhost:3000/users/:id', nomes: ['id'] },
    { url: '{{host}}:8080/users/:id', nomes: ['id'] },
    // Sem esquema e com barra no começo: tudo é caminho.
    { url: '/users/:id', nomes: ['id'] },
    { url: ':id/x', nomes: [] },
    // Query e fragmento não contam.
    { url: 'h/x/:a?b=:c&d=1#:e', nomes: ['a'] },
    { url: 'h/x/:a#/frag/:b', nomes: ['a'] },
    { url: 'h/x/:a#frag?q=:b', nomes: ['a'] },
    // Repetida conta uma vez, na posição da primeira.
    { url: 'h/:user/orders/:userId/:user/a:x', nomes: ['user', 'userId'] },
    // O caso de teste do Go, inteiro.
    {
      url: 'http://localhost:8080/users/:user/orders/:userId/:user/a:x?q=:z#:h',
      nomes: ['user', 'userId'],
    },
    // `:` dentro de {{...}} não é separador nem variável.
    { url: 'https://{{host:porta}}/x/{{a:b}}/:id', nomes: ['id'] },
    { url: '{{base/:falso}}/x/:id', nomes: ['id'] },
    { url: 'h/x/{{q?a}}/:id', nomes: ['id'] },
    // Barra invertida vale como barra; barras depois do protocolo não são caminho.
    { url: 'http:\\\\h\\a\\:id', nomes: ['id'] },
    { url: 'http:///:id', nomes: [] },
    { url: 'http:///h/:id', nomes: ['id'] },
    { url: '   https://h/:id', nomes: ['id'] },
    { url: '', nomes: [] },
    { url: 'https://h', nomes: [] },
    { url: 'https://h/', nomes: [] },
    // Um `{{` sem fechamento: dali em diante é texto comum.
    { url: 'https://h/{{a/:id', nomes: ['id'] },
  ]
  for (const caso of casos) {
    await t.test(caso.url || '(vazia)', () => {
      assert.deepEqual(nomesDoCaminho(caso.url), caso.nomes)
    })
  }
})

test('pathVarsDaURL cria as linhas na ordem da URL', () => {
  assert.deepEqual(pathVarsDaURL('h/u/:id/p/:pedido', []), [linha('id'), linha('pedido')])
  assert.deepEqual(pathVarsDaURL('h/u', []), [])
})

test('pathVarsDaURL preserva valor, descrição e segredo pelo nome', () => {
  const atuais = [
    linha('pedido', '7', { description: 'Número do pedido.' }),
    linha('id', '42', { secret: true }),
  ]
  // A ordem muda para a da URL; cada linha vem inteira.
  assert.deepEqual(pathVarsDaURL('h/u/:id/p/:pedido', atuais), [atuais[1], atuais[0]])
})

test('pathVarsDaURL tira as linhas que saíram da URL', () => {
  const atuais = [linha('id', '42'), linha('pedido', '7'), linha('item', '1')]
  assert.deepEqual(pathVarsDaURL('h/u/:id', atuais), [linha('id', '42')])
  assert.deepEqual(pathVarsDaURL('h/u', atuais), [])
})

test('pathVarsDaURL não perde o valor quando só um nome mudou', async (t) => {
  await t.test('digitando o nome até o fim', () => {
    let atuais = [linha('id', '42', { description: 'd' })]
    for (const url of ['h/u/:idT', 'h/u/:idTi', 'h/u/:idTipo']) {
      atuais = pathVarsDaURL(url, atuais)
    }
    assert.deepEqual(atuais, [linha('idTipo', '42', { description: 'd' })])
  })

  await t.test('ao lado de outra que ficou', () => {
    const atuais = [linha('a', '1'), linha('b', '2')]
    assert.deepEqual(pathVarsDaURL('h/:a/:c', atuais), [linha('a', '1'), linha('c', '2')])
  })

  await t.test('com dois nomes trocados não há como saber quem virou quem', () => {
    const atuais = [linha('a', '1'), linha('b', '2')]
    assert.deepEqual(pathVarsDaURL('h/:x/:y', atuais), [linha('x'), linha('y')])
  })

  await t.test('acrescentar um nome não rouba o valor de ninguém', () => {
    const atuais = [linha('a', '1')]
    assert.deepEqual(pathVarsDaURL('h/:a/:b', atuais), [linha('a', '1'), linha('b')])
  })
})

test('pathVarsDaURL devolve a mesma lista quando nada mudou', () => {
  const atuais = [linha('id', '42')]
  assert.equal(pathVarsDaURL('h/u/:id?x=1', atuais), atuais)
  const vazia: KeyValue[] = []
  assert.equal(pathVarsDaURL('h/u', vazia), vazia)
})

test('pathVarsDaURL junta linhas repetidas pela primeira', () => {
  const atuais = [linha('id', '1'), linha('id', '2')]
  assert.deepEqual(pathVarsDaURL('h/:id', atuais), [linha('id', '1')])
})

test('aplicarPathVars troca o segmento e mantém o resto da URL', async (t) => {
  const vars = [linha('id', '42'), linha('x', 'arq'), linha('vazia', ''), linha('off', '9', { enabled: false })]
  const casos: { url: string; esperado: string }[] = [
    { url: 'https://h/u/:id', esperado: 'https://h/u/42' },
    { url: 'https://h/u/:id?q=:id#:id', esperado: 'https://h/u/42?q=:id#:id' },
    { url: '{{base}}/a/:x.json', esperado: '{{base}}/a/arq.json' },
    { url: 'localhost:3000/:id/:id', esperado: 'localhost:3000/42/42' },
    // Sem valor ou desligada, o marcador vai como está.
    { url: 'h/:vazia/:off/:outra', esperado: 'h/:vazia/:off/:outra' },
    { url: 'h/a:id/:idTipo', esperado: 'h/a:id/:idTipo' },
    { url: 'https://{{h:id}}/:id', esperado: 'https://{{h:id}}/42' },
  ]
  for (const caso of casos) {
    await t.test(caso.url, () => assert.equal(aplicarPathVars(caso.url, vars), caso.esperado))
  }
})

test('aplicarPathVars não codifica o valor', () => {
  // A prévia ainda resolve as {{variáveis}}; quem codifica é a execução.
  assert.equal(aplicarPathVars('h/:id', [linha('id', '{{id}}')]), 'h/{{id}}')
  assert.equal(aplicarPathVars('h/:id', [linha('id', 'a b')]), 'h/a b')
})

test('normalizarPathVars só escreve o campo quando há o que escrever', () => {
  const sem = { url: 'h/x' }
  assert.equal(normalizarPathVars(sem), sem)

  assert.deepEqual(normalizarPathVars({ url: 'h/:id' }), {
    url: 'h/:id',
    pathVariables: [linha('id')],
  })

  const certa = { url: 'h/:id', pathVariables: [linha('id', '1')] }
  assert.equal(normalizarPathVars(certa), certa)

  // A URL vence: a linha que não está nela sai.
  assert.deepEqual(normalizarPathVars({ url: 'h/x', pathVariables: [linha('id', '1')] }), {
    url: 'h/x',
    pathVariables: [],
  })
})

test('contarPathVars conta as ligadas com valor', () => {
  assert.equal(contarPathVars(undefined), 0)
  assert.equal(
    contarPathVars([linha('a', '1'), linha('b', ''), linha('c', '3', { enabled: false })]),
    1,
  )
})
