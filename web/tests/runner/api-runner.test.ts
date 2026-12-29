import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ApiError } from '../../src/lib/api.ts'
import { eventoDaRodada, lerRodada } from '../../src/lib/api-runner.ts'
import type { RunnerEvent } from '../../src/lib/runner-types.ts'

/** Uma resposta cujo corpo chega nos pedaços dados, e pode falhar no fim. */
function resposta(pedacos: string[], falha?: unknown): Response {
  const codificador = new TextEncoder()
  let proximo = 0
  return new Response(
    new ReadableStream<Uint8Array>({
      pull(controle) {
        if (proximo < pedacos.length) controle.enqueue(codificador.encode(pedacos[proximo++]))
        else if (falha !== undefined) controle.error(falha)
        else controle.close()
      },
    }),
  )
}

const bloco = (nome: string, dados: unknown) => `event: ${nome}\ndata: ${JSON.stringify(dados)}\n\n`

const inicio = {
  type: 'start',
  collection: { id: 'c', name: 'Loja' },
  iterations: 1,
  plan: [{ id: 'a', name: 'Entrar', method: 'POST', path: ['Loja', 'Entrar'] }],
}
const fim = { type: 'done', summary: { failures: [] } }

test('lerRodada entrega os eventos do contrato e diz que o done chegou', async () => {
  const vistos: RunnerEvent[] = []
  const terminou = await lerRodada(
    resposta([bloco('start', inicio), ': ping\n\n', bloco('aviso', { type: 'aviso' }), bloco('done', fim)]),
    (e) => vistos.push(e),
  )
  assert.equal(terminou, true)
  assert.deepEqual(
    vistos.map((e) => e.type),
    ['start', 'done'],
  )
})

test('lerRodada devolve falso quando a conexão acaba sem o done', async () => {
  const vistos: RunnerEvent[] = []
  const terminou = await lerRodada(resposta([bloco('start', inicio)]), (e) => vistos.push(e))
  assert.equal(terminou, false)
  assert.equal(vistos.length, 1)
})

test('lerRodada deixa subir a interrupção, com o que já chegou entregue', async () => {
  const interrompido = new DOMException('interrompido', 'AbortError')
  const vistos: RunnerEvent[] = []
  await assert.rejects(
    lerRodada(resposta([bloco('start', inicio)], interrompido), (e) => vistos.push(e)),
    (err) => err === interrompido,
  )
  assert.equal(vistos.length, 1)
})

test('eventoDaRodada usa o type do JSON e, sem ele, o nome do evento', () => {
  assert.equal(eventoDaRodada('', JSON.stringify(inicio))?.type, 'start')
  assert.equal(eventoDaRodada('done', JSON.stringify({ summary: {} }))?.type, 'done')
  // O type do JSON vence o nome do envelope.
  assert.equal(eventoDaRodada('outro', JSON.stringify({ type: 'iteration', iteration: 0 }))?.type, 'iteration')
  assert.equal(eventoDaRodada('desconhecido', '{}'), null)
  assert.equal(eventoDaRodada('start', '[1,2]'), null)
  assert.equal(eventoDaRodada('start', 'null'), null)
})

test('eventoDaRodada recusa um JSON que não se lê, em vez de perder um resultado calado', () => {
  assert.throws(
    () => eventoDaRodada('request', '{"type":"request",'),
    (err) => err instanceof ApiError && /Não foi possível ler a resposta do servidor/.test(err.message),
  )
})
