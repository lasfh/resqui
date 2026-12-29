import assert from 'node:assert/strict'
import { describe, it } from 'node:test'
import { avaliarJsonPath } from '../../src/lib/jsonpath.ts'

const dados = {
  store: {
    books: [
      { title: 'Clean Code', price: 40, available: true },
      { title: 'Refactoring', price: 55, available: false },
      { title: 'DDIA', price: 60, available: true },
    ],
  },
}

describe('jsonpath', () => {
  it('acessa propriedades, índices negativos, wildcards e slices', () => {
    const r1 = avaliarJsonPath(dados, '$.store.books[*].title')
    assert.equal(r1.ok, true)
    if (r1.ok) assert.deepEqual(r1.itens, ['Clean Code', 'Refactoring', 'DDIA'])

    const r2 = avaliarJsonPath(dados, '$.store.books[-1].title')
    assert.equal(r2.ok, true)
    if (r2.ok) assert.deepEqual(r2.itens, ['DDIA'])

    const r3 = avaliarJsonPath(dados, '$.store.books[0:2].title')
    assert.equal(r3.ok, true)
    if (r3.ok) assert.deepEqual(r3.itens, ['Clean Code', 'Refactoring'])
  })

  it('suporta descida recursiva e filtros', () => {
    const rec = avaliarJsonPath(dados, '$..price')
    assert.equal(rec.ok, true)
    if (rec.ok) assert.deepEqual(rec.itens, [40, 55, 60])

    const caros = avaliarJsonPath(dados, '$.store.books[?(@.price >= 55)].title')
    assert.equal(caros.ok, true)
    if (caros.ok) assert.deepEqual(caros.itens, ['Refactoring', 'DDIA'])

    const disp = avaliarJsonPath(dados, '$.store.books[?(@.available == true)].title')
    assert.equal(disp.ok, true)
    if (disp.ok) assert.deepEqual(disp.itens, ['Clean Code', 'DDIA'])

    const existe = avaliarJsonPath(dados, '$.store.books[?(@.available)].title')
    assert.equal(existe.ok, true)
    if (existe.ok) assert.deepEqual(existe.itens, ['Clean Code', 'DDIA'])
  })

  it('rejeita expressões inválidas', () => {
    const r1 = avaliarJsonPath(dados, 'store.books')
    assert.equal(r1.ok, false)
    if (!r1.ok) assert.equal(r1.codigo, 'inicio')
    const r2 = avaliarJsonPath(dados, '$.store.books[abc]')
    assert.equal(r2.ok, false)
    if (!r2.ok) assert.equal(r2.codigo, 'indice')
    const r3 = avaliarJsonPath(dados, '$.store[0')
    assert.equal(r3.ok, false)
    if (!r3.ok) assert.equal(r3.codigo, 'colchete')
  })
})
