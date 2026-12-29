import assert from 'node:assert/strict'
import { test } from 'node:test'
import { camposDaURL, normalizarQuery } from '../../src/lib/query.ts'
import type { KeyValue } from '../../src/lib/types.ts'

const linha = (key: string, value = '', extra: Partial<KeyValue> = {}): KeyValue => ({
  key,
  value,
  enabled: true,
  ...extra,
})

test('camposDaURL atualiza a query e as variáveis de caminho juntas', () => {
  const req = { query: [linha('a', '1')], pathVariables: [linha('id', '42')] }
  assert.deepEqual(camposDaURL('h/u/:idPedido?a=2&b=3', req), {
    url: 'h/u/:idPedido?a=2&b=3',
    query: [linha('a', '2'), linha('b', '3')],
    // Só um nome mudou: o valor vai junto.
    pathVariables: [linha('idPedido', '42')],
  })
})

test('camposDaURL aceita requisição sem as listas', () => {
  const req = {} as { query: KeyValue[] }
  assert.deepEqual(camposDaURL('h/:id', req), {
    url: 'h/:id',
    query: [],
    pathVariables: [linha('id')],
  })
})

test('normalizarQuery também acerta as variáveis de caminho ao abrir', async (t) => {
  await t.test('URL com :id e sem a lista ganha a linha', () => {
    const req = normalizarQuery({ url: 'h/u/:id?x=1', query: [] })
    assert.deepEqual(req.pathVariables, [linha('id')])
    assert.deepEqual(req.query, [linha('x', '1')])
  })

  await t.test('lista que bate com a URL fica como veio', () => {
    const vars = [linha('id', '42', { description: 'd' })]
    const req = normalizarQuery({ url: 'h/u/:id', query: [], pathVariables: vars })
    assert.equal(req.pathVariables, vars)
  })

  await t.test('sem variável no caminho, o campo não aparece do nada', () => {
    const req = normalizarQuery({ url: 'h/x', query: [] })
    assert.deepEqual(req, { url: 'h/x', query: [] })
  })
})
