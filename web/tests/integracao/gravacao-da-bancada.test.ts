// O gravador da bancada só envia quando há diferença em relação ao último
// envio, evitando regravar rascunhos em mudanças efêmeras (ex.: "Testar").
import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Workspace } from '../../src/lib/types.ts'
import { gravadorDaBancada } from '../../src/hooks/workspace/bancada.ts'
import { requisicao } from '../lib/apoio.ts'

function bancada(ativa: string): Workspace {
  return { tabs: [{ id: 'req-1', draft: requisicao(), section: 'params' }], activeTabId: ativa }
}

/** Espera as promessas pendentes (a falha do envio) se resolverem. */
const esvaziar = () => new Promise((pronto) => setTimeout(pronto, 0))

test('gravadorDaBancada: o mesmo conteúdo não é regravado; outro é', async () => {
  const enviadas: string[] = []
  const gravar = gravadorDaBancada(async (b) => {
    enviadas.push(b.activeTabId)
  })
  gravar(bancada('req-1'))
  // Outro objeto com o mesmo conteúdo: é o que o provider monta a cada pausa.
  gravar(bancada('req-1'))
  gravar(bancada(''))
  gravar(bancada('req-1'))
  await esvaziar()
  assert.deepEqual(enviadas, ['req-1', '', 'req-1'])
})

test('gravadorDaBancada: depois de uma falha, o mesmo conteúdo é mandado de novo', async () => {
  const enviadas: string[] = []
  let falhar = true
  const gravar = gravadorDaBancada(async (b) => {
    enviadas.push(b.activeTabId)
    if (falhar) throw new Error('servidor fora do ar')
  })
  gravar(bancada('req-1'))
  await esvaziar()
  falhar = false
  gravar(bancada('req-1'))
  await esvaziar()
  gravar(bancada('req-1'))
  await esvaziar()
  assert.deepEqual(enviadas, ['req-1', 'req-1'])
})

test('gravadorDaBancada: a falha de um envio já superado não apaga a lembrança do mais novo', async () => {
  const enviadas: string[] = []
  let rejeitarPrimeiro: (motivo: Error) => void = () => {}
  const gravar = gravadorDaBancada((b) => {
    enviadas.push(b.activeTabId)
    if (enviadas.length === 1) return new Promise((_, rejeitar) => (rejeitarPrimeiro = rejeitar))
    return Promise.resolve()
  })
  gravar(bancada('a'))
  gravar(bancada('b'))
  rejeitarPrimeiro(new Error('falhou depois'))
  await esvaziar()
  gravar(bancada('b'))
  await esvaziar()
  assert.deepEqual(enviadas, ['a', 'b'])
})
