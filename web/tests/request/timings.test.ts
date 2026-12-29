import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fasesDoTempo, temFases } from '../../src/lib/timings.ts'
import type { Timings } from '../../src/lib/types.ts'

const resumo = (timings: Timings | undefined, total: number) =>
  fasesDoTempo(timings, total).map((f) => [f.id, f.ms, f.inicio, f.largura, f.ausente])

test('fasesDoTempo põe as fases em cascata na escala do total', () => {
  const timings: Timings = { dns: 10, connect: 20, tls: 30, firstByte: 30, download: 10 }
  assert.deepEqual(resumo(timings, 100), [
    ['dns', 10, 0, 10, false],
    ['connect', 20, 10, 20, false],
    ['tls', 30, 30, 30, false],
    ['firstByte', 30, 60, 30, false],
    ['download', 10, 90, 10, false],
  ])
})

test('fasesDoTempo mostra o tempo que sobra como "Outros"', () => {
  const fases = fasesDoTempo({ firstByte: 40, download: 10 }, 200)
  const outros = fases.at(-1)
  assert.equal(outros?.id, 'outros')
  assert.equal(outros?.ms, 150)
  assert.equal(outros?.inicio, 25)
  assert.equal(outros?.largura, 75)
})

test('fasesDoTempo mantém a fase ausente na lista, sem barra', () => {
  // Conexão reaproveitada: só espera e download.
  const fases = fasesDoTempo({ firstByte: 30, download: 20 }, 50)
  assert.deepEqual(
    fases.map((f) => [f.id, f.ausente]),
    [
      ['dns', true],
      ['connect', true],
      ['tls', true],
      ['firstByte', false],
      ['download', false],
    ],
  )
  assert.equal(fases[3].inicio, 0)
  assert.equal(fases[4].inicio, 60)
})

test('fasesDoTempo não deixa barra passar da caixa quando a soma excede o total', () => {
  const fases = fasesDoTempo({ dns: 60, firstByte: 60 }, 100)
  const fim = Math.max(...fases.map((f) => f.inicio + f.largura))
  assert.equal(fim, 100)
  assert.ok(!fases.some((f) => f.id === 'outros'))
})

test('fasesDoTempo tolera valores que não são duração', () => {
  const lixo = { dns: -5, connect: Number.NaN, tls: 'x', download: 5 } as unknown as Timings
  assert.deepEqual(
    fasesDoTempo(lixo, Number.NaN).map((f) => [f.id, f.ms]),
    [
      ['dns', 0],
      ['connect', 0],
      ['tls', 0],
      ['firstByte', 0],
      ['download', 5],
    ],
  )
  // Sem nada: tudo ausente, sem divisão por zero.
  assert.ok(fasesDoTempo(undefined, 0).every((f) => f.ausente && f.largura === 0))
})

test('arredondamento não vira linha "Outros"', () => {
  assert.ok(!fasesDoTempo({ firstByte: 9.95 }, 10).some((f) => f.id === 'outros'))
})

test('temFases diz se há o que desenhar', () => {
  assert.equal(temFases(undefined), false)
  assert.equal(temFases({}), false)
  assert.equal(temFases({ dns: 0 }), false)
  assert.equal(temFases({ download: 0.2 }), true)
})
