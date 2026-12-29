import assert from 'node:assert/strict'
import { describe, it } from 'node:test'
import { buscarNoTexto, fatiarLinhaComOcorrencias } from '../../src/lib/busca-na-resposta.ts'

describe('busca-na-resposta', () => {
  it('conta ocorrências respeitando sensibilidade a caixa', () => {
    const texto = 'Foo bar foo\nFOO baz'
    const ins = buscarNoTexto(texto, 'foo', false)
    assert.equal(ins.total, 3)
    assert.deepEqual([...ins.linhasComOcorrencia], [0, 1])

    const sens = buscarNoTexto(texto, 'foo', true)
    assert.equal(sens.total, 1)
    assert.equal(sens.ocorrencias[0].linha, 0)
    assert.equal(sens.ocorrencias[0].inicio, 8)
  })

  it('fatia a linha em trechos normais e destacados', () => {
    const linha = 'alpha beta alpha'
    const res = buscarNoTexto(linha, 'alpha', false)
    const trechos = fatiarLinhaComOcorrencias(linha, res.ocorrencias)
    assert.deepEqual(trechos, [
      { texto: 'alpha', destaque: true, ordem: 0 },
      { texto: ' beta ', destaque: false },
      { texto: 'alpha', destaque: true, ordem: 1 },
    ])
  })
})
