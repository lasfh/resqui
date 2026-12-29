import assert from 'node:assert/strict'
import { test } from 'node:test'
import './tsx.ts'

const j = await import('../../src/components/code-editor-janela.tsx')

test('deveJanelar: só texto grande e sem quebra de linha', () => {
  assert.equal(j.deveJanelar(5000, false), true)
  assert.equal(j.deveJanelar(5000, true), false)
  assert.equal(j.deveJanelar(j.LINHAS_SEM_JANELA, false), false)
})

test('calcularJanela: tudo sem janela; um trecho com folga com janela', () => {
  assert.deepEqual(j.calcularJanela(5000, false, 2000, 400, 20), { inicio: 0, fim: 5000 })
  const janela = j.calcularJanela(5000, true, 2000, 400, 20)
  // As 20 linhas à vista mais folga dos dois lados — longe das 5.000.
  assert.ok(janela.inicio < 2000 && janela.inicio >= 1900, JSON.stringify(janela))
  assert.ok(janela.fim > 2020 && janela.fim <= 2150, JSON.stringify(janela))
  // No topo e no fim, a janela não passa das bordas.
  assert.equal(j.calcularJanela(5000, true, 0, 400, 20).inicio, 0)
  assert.equal(j.calcularJanela(5000, true, 9000, 400, 20).fim, 5000)
  // Antes de medir, supõe uma altura generosa em vez de não desenhar nada.
  const semMedida = j.calcularJanela(5000, true, 0, 0, null)
  assert.ok(semMedida.fim > 50)
})

test('primeiraLinhaVisivel: anda de passo em passo', () => {
  assert.equal(j.primeiraLinhaVisivel(0, 12, 20), 0)
  assert.equal(j.primeiraLinhaVisivel(12 + 20 * 19, 12, 20), 0)
  assert.equal(j.primeiraLinhaVisivel(12 + 20 * 20, 12, 20), 20)
  assert.equal(j.primeiraLinhaVisivel(12 + 20 * 57, 12, 20), 40)
  assert.equal(j.primeiraLinhaVisivel(500, 12, 0), 0)
})

test('larguraDaCalha: cresce com os algarismos, com mínimo de dois', () => {
  assert.equal(j.larguraDaCalha(1), j.larguraDaCalha(99))
  assert.notEqual(j.larguraDaCalha(99), j.larguraDaCalha(100))
  assert.equal(j.larguraDaCalha(5000), '3.25rem')
})

test('errosPorLinha: agrupa por linha e leva o que sobra para a última', () => {
  const mapa = j.errosPorLinha(
    [
      { line: 3, column: 5, message: 'a' },
      { line: 3, message: 'b' },
      { line: 99, message: 'fora' },
      { line: 0, column: -2, message: 'zero' },
    ],
    10,
  )
  assert.deepEqual([...mapa.entries()], [
    [3, { coluna: 5, mensagem: 'a\nb' }],
    [10, { coluna: undefined, mensagem: 'fora' }],
    [1, { coluna: undefined, mensagem: 'zero' }],
  ])
  assert.equal(j.errosPorLinha(undefined, 10).size, 0)
})
