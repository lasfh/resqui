import assert from 'node:assert/strict'
import { test } from 'node:test'
import { normalizarQuery, queryDaURL, splitUrlQuery, urlComQuery } from '../../src/lib/query.ts'
import type { KeyValue } from '../../src/lib/types.ts'

const ligada = (key: string, value: string, extra: Partial<KeyValue> = {}): KeyValue => ({
  key,
  value,
  enabled: true,
  ...extra,
})
const desligada = (key: string, value: string): KeyValue => ({ key, value, enabled: false })

test('splitUrlQuery corta no primeiro ponto de interrogação', async (t) => {
  const casos: { url: string; base: string; query: string }[] = [
    { url: 'https://x.test/a', base: 'https://x.test/a', query: '' },
    { url: 'https://x.test/a?b=1', base: 'https://x.test/a', query: 'b=1' },
    { url: 'https://x.test/a?', base: 'https://x.test/a', query: '' },
    { url: '{{base}}/x?a=1&b={{v}}', base: '{{base}}/x', query: 'a=1&b={{v}}' },
    // O segundo `?` já é valor.
    { url: 'h/x?a=1?b=2', base: 'h/x', query: 'a=1?b=2' },
    { url: '', base: '', query: '' },
  ]
  for (const caso of casos) {
    await t.test(caso.url || '(vazia)', () => {
      assert.deepEqual(splitUrlQuery(caso.url), { base: caso.base, query: caso.query })
    })
  }
})

test('queryDaURL lê os pares na ordem, sem decodificar nem resolver variável', () => {
  assert.deepEqual(queryDaURL('{{base}}/x?a=1&b={{v}}&c=%20d&flag', []), [
    ligada('a', '1'),
    ligada('b', '{{v}}'),
    // O que a pessoa escreveu codificado continua como ela escreveu.
    ligada('c', '%20d'),
    ligada('flag', ''),
  ])
})

test('queryDaURL sem query devolve só as linhas desligadas', () => {
  assert.deepEqual(queryDaURL('https://x.test/a', []), [])
  assert.deepEqual(queryDaURL('https://x.test/a', [ligada('a', '1'), desligada('b', '2')]), [
    desligada('b', '2'),
  ])
})

test('queryDaURL mantém as linhas desligadas onde estão', () => {
  const atuais = [desligada('off1', '0'), ligada('a', '1'), desligada('off2', '0'), ligada('b', '2')]

  assert.deepEqual(queryDaURL('h/x?a=9&b=8&c=7', atuais), [
    desligada('off1', '0'),
    ligada('a', '9'),
    desligada('off2', '0'),
    ligada('b', '8'),
    ligada('c', '7'),
  ])
})

test('queryDaURL preserva a descrição da linha cujo valor foi editado', () => {
  const atuais = [ligada('pagina', '1', { description: 'Começa em 1.' }), ligada('limite', '20')]

  assert.deepEqual(queryDaURL('h/x?pagina=2&limite=20', atuais), [
    ligada('pagina', '2', { description: 'Começa em 1.' }),
    ligada('limite', '20'),
  ])
})

test('queryDaURL remove a linha ligada que saiu da URL', () => {
  const atuais = [ligada('a', '1'), ligada('b', '2'), desligada('c', '3')]
  assert.deepEqual(queryDaURL('h/x?a=1', atuais), [ligada('a', '1'), desligada('c', '3')])
})

test('queryDaURL casa as linhas pela posição, e não pelo nome', () => {
  // Renomear o parâmetro na URL renomeia a linha, em vez de criar outra.
  const atuais = [ligada('pagina', '1', { description: 'd' })]
  assert.deepEqual(queryDaURL('h/x?page=1', atuais), [ligada('page', '1', { description: 'd' })])
})

test('urlComQuery reescreve a query só com as linhas ligadas e com nome', () => {
  const linhas = [ligada('a', '1'), desligada('b', '2'), ligada('', 'sem nome'), ligada('c', '{{v}}')]
  assert.equal(urlComQuery('{{base}}/x?velho=1', linhas), '{{base}}/x?a=1&c={{v}}')
  assert.equal(urlComQuery('h/x?velho=1', []), 'h/x')
  assert.equal(urlComQuery('h/x', [desligada('a', '1')]), 'h/x')
  // O caminho não é interpretado: um `:id` nele não é assunto daqui.
  assert.equal(urlComQuery('h/users/:id?x=1', [ligada('y', '2')]), 'h/users/:id?y=2')
})

test('URL e lista andam juntas: ir e voltar não muda nada', () => {
  const url = '{{base}}/pedidos?status=aberto&pagina=2&q=a%20b'
  const linhas = queryDaURL(url, [])
  assert.equal(urlComQuery(url, linhas), url)
  assert.deepEqual(queryDaURL(urlComQuery(url, linhas), linhas), linhas)
})

test('normalizarQuery põe URL e lista de acordo ao abrir', async (t) => {
  await t.test('a query da URL vence a lista', () => {
    const req = normalizarQuery({ url: 'h/x?a=1', query: [ligada('velho', '0'), desligada('off', '0')] })
    assert.equal(req.url, 'h/x?a=1')
    assert.deepEqual(req.query, [ligada('a', '1'), desligada('off', '0')])
  })

  await t.test('sem query na URL, a lista vai para ela', () => {
    // É o caso de uma requisição importada do Postman só com a lista.
    const req = normalizarQuery({ url: 'h/x', query: [ligada('a', '1'), desligada('b', '2')] })
    assert.equal(req.url, 'h/x?a=1')
    assert.deepEqual(req.query, [ligada('a', '1'), desligada('b', '2')])
  })

  await t.test('sem query em lugar nenhum, nada muda', () => {
    const req = normalizarQuery({ url: 'h/x', query: [] })
    assert.deepEqual(req, { url: 'h/x', query: [] })
  })

  await t.test('lista ausente vira lista vazia', () => {
    const req = normalizarQuery({ url: 'h/x' } as { url: string; query: KeyValue[] })
    assert.deepEqual(req.query, [])
  })

  await t.test('os outros campos da requisição passam intactos', () => {
    const req = normalizarQuery({ url: 'h/x?a=1', query: [], name: 'n', method: 'GET' })
    assert.equal(req.name, 'n')
    assert.equal(req.method, 'GET')
  })
})
