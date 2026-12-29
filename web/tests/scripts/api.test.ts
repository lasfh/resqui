import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { apiScripts } from '../../src/lib/api-scripts.ts'
import { ApiError } from '../../src/lib/api.ts'

const fetchOriginal = globalThis.fetch

afterEach(() => {
  globalThis.fetch = fetchOriginal
})

/** Troca o fetch por um que guarda a chamada e devolve a resposta dada. */
function simular(resposta: Response): { url?: string; init?: RequestInit } {
  const chamada: { url?: string; init?: RequestInit } = {}
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    chamada.url = url
    chamada.init = init
    return resposta
  }) as typeof fetch
  return chamada
}

const json = (corpo: unknown, status = 200) =>
  new Response(JSON.stringify(corpo), { status, headers: { 'Content-Type': 'application/json' } })

test('check manda o código no corpo e devolve o resultado como veio', async () => {
  const chamada = simular(json({ ok: false, error: { name: 'SyntaxError', message: 'x', line: 2, column: 4 } }))
  const sinal = new AbortController().signal
  const resultado = await apiScripts.check('pm.test(', sinal)

  assert.equal(chamada.url, '/api/scripts/check')
  assert.equal(chamada.init?.method, 'POST')
  assert.deepEqual(JSON.parse(String(chamada.init?.body)), { code: 'pm.test(' })
  assert.equal(chamada.init?.signal, sinal)
  assert.deepEqual(resultado, { ok: false, error: { name: 'SyntaxError', message: 'x', line: 2, column: 4 } })
})

test('check transforma a recusa do servidor em ApiError com a mensagem dele', async () => {
  simular(json({ error: 'script grande demais' }, 413))
  await assert.rejects(apiScripts.check('x'), (err: unknown) => {
    assert.ok(err instanceof ApiError)
    assert.equal(err.status, 413)
    assert.equal(err.message, 'script grande demais')
    return true
  })
})
