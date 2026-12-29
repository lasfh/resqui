import assert from 'node:assert/strict'
import { describe, it } from 'node:test'
import { compararRespostas, diffDeCabecalhos } from '../../src/lib/diff-de-resposta.ts'

describe('diff-de-resposta', () => {
  it('detecta headers adicionados, removidos e alterados sem ligar para caixa', () => {
    const diffs = diffDeCabecalhos(
      { 'Content-Type': ['application/json'], 'X-Old': ['1'], 'X-Same': ['ok'] },
      { 'content-type': ['text/plain'], 'X-New': ['2'], 'X-Same': ['ok'] },
    )
    const porNome = Object.fromEntries(diffs.map((d) => [d.nome.toLowerCase(), d.tipo]))
    assert.equal(porNome['content-type'], 'alterado')
    assert.equal(porNome['x-old'], 'removido')
    assert.equal(porNome['x-new'], 'adicionado')
    assert.equal(porNome['x-same'], 'igual')
  })

  it('normaliza JSON antes de calcular o diff do corpo', () => {
    const res = compararRespostas(
      { status: 200, contentType: 'application/json', body: '{"a":1,"b":2}' },
      { status: 200, contentType: 'application/json', body: '{\n  "a": 1,\n  "b": 2\n}' },
    )
    assert.equal(res.identicas, true)

    const diff = compararRespostas(
      { status: 200, contentType: 'application/json', body: '{"a":1}' },
      { status: 201, contentType: 'application/json', body: '{"a":2}' },
    )
    assert.equal(diff.identicas, false)
    assert.equal(diff.statusMudou, true)
    assert.equal(diff.corpo.grandeDemais, false)
    if (!diff.corpo.grandeDemais) {
      assert.equal(diff.corpo.mais, 1)
      assert.equal(diff.corpo.menos, 1)
    }
  })
})
