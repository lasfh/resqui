import assert from 'node:assert/strict'
import { describe, it } from 'node:test'
import {
  entradaParaMockDraft,
  entradaParaRequisicaoDraft,
  filtrarTrafegoMock,
} from '../../src/lib/mock-inspecao.ts'
import { eventoDeTrafegoMock } from '../../src/lib/api-mock-events.ts'
import type { MockTrafficEntry } from '../../src/lib/types.ts'

const exemplo: MockTrafficEntry = {
  seq: 7,
  timestamp: '2026-12-25T12:00:00Z',
  method: 'POST',
  path: '/orders',
  query: 'dryRun=true',
  status: 201,
  durationMs: 12.4,
  outcome: 'proxied',
  matchedName: 'proxy',
  requestHeaders: {
    'Content-Type': ['application/json'],
    'Accept-Encoding': ['gzip, deflate, br'],
    Host: ['127.0.0.1:8081'],
    'X-Trace': ['abc'],
  },
  requestBody: '{"item":"book"}',
  responseHeaders: {
    'Content-Type': ['application/json; charset=utf-8'],
    'Content-Encoding': ['gzip'],
    'Access-Control-Allow-Origin': ['*'],
    'X-Custom': ['ok'],
  },
  responseBody: '{"id":42}',
}

describe('mock-inspecao', () => {
  it('filtra por outcome e por termo textual', () => {
    const lista = [
      exemplo,
      { ...exemplo, seq: 8, method: 'GET', path: '/health', query: '', status: 404, outcome: 'not_found' as const },
    ]
    assert.equal(filtrarTrafegoMock(lista, '', 'all').length, 2)
    assert.equal(filtrarTrafegoMock(lista, '', 'proxied').length, 1)
    assert.equal(filtrarTrafegoMock(lista, 'dryrun', 'all').length, 1)
    assert.equal(filtrarTrafegoMock(lista, '404', 'all').length, 1)
  })

  it('converte entrada em rascunho de mock descartando headers de transporte', () => {
    const draft = entradaParaMockDraft('col-1', exemplo)
    assert.equal(draft.collectionId, 'col-1')
    assert.equal(draft.method, 'POST')
    assert.equal(draft.path, '/orders')
    assert.equal(draft.status, 201)
    assert.equal(draft.contentType, 'application/json')
    assert.equal(draft.body, '{"id":42}')
    assert.deepEqual(draft.headers, [{ key: 'X-Custom', value: 'ok', enabled: true }])
  })

  it('converte entrada em rascunho de requisição com URL completa e corpo JSON', () => {
    const req = entradaParaRequisicaoDraft(exemplo, 'http://127.0.0.1:8081/')
    assert.equal(req.url, 'http://127.0.0.1:8081/orders?dryRun=true')
    assert.equal(req.method, 'POST')
    assert.equal(req.body?.mode, 'raw')
    assert.equal(req.body?.rawType, 'json')
    assert.equal(req.body?.raw, '{"item":"book"}')
    assert.ok(req.headers?.some((h) => h.key === 'X-Trace' && h.value === 'abc'))
    assert.ok(!req.headers?.some((h) => h.key.toLowerCase() === 'host'))
    assert.ok(!req.headers?.some((h) => h.key.toLowerCase() === 'accept-encoding'))
  })

  it('converte eventos SSE de tráfego', () => {
    assert.deepEqual(eventoDeTrafegoMock('cleared', '{}'), { event: 'cleared' })
    assert.deepEqual(eventoDeTrafegoMock('reset', '{}'), { event: 'reset' })
    assert.deepEqual(eventoDeTrafegoMock('dropped', '{"n":3}'), { event: 'dropped', data: { n: 3 } })
    const ev = eventoDeTrafegoMock('entry', JSON.stringify(exemplo))
    assert.equal(ev?.event, 'entry')
    assert.equal(eventoDeTrafegoMock('entry', 'invalido'), null)
  })
})
