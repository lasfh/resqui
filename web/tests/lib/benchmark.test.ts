import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  corpoDoBenchmark,
  eventoDoBenchmark,
  formatarRelatorioBenchmark,
  lerBenchmark,
  problemaDoBenchmark,
} from '../../src/lib/api-benchmark.ts'
import type { BenchmarkConfig, BenchmarkEvent, BenchmarkSnapshot } from '../../src/lib/benchmark-types.ts'
import type { RequestModel } from '../../src/lib/types.ts'

const reqBase = (id: string, url = 'https://api.exemplo.com/users'): RequestModel => ({
  id,
  collectionId: 'col-1',
  folderId: null,
  name: 'Listar usuários',
  method: 'GET',
  url,
  headers: [],
  query: [],
  pathVariables: [],
  cookies: [],
  body: { mode: 'none' },
  auth: { type: 'inherit' },
  scripts: { preRequest: '', test: '' },
  options: {},
  position: 0,
  createdAt: '',
  updatedAt: '',
})

const cfgReq: BenchmarkConfig = {
  mode: 'requests',
  requests: 100,
  durationSeconds: 10,
  concurrency: 10,
  warmup: 5,
}

test('corpoDoBenchmark omite requestId para rascunho local e envia para salva', () => {
  const rascunho = corpoDoBenchmark({ requestId: 'draft:1', draft: reqBase('draft:1') }, cfgReq, 'env-1')
  assert.equal(rascunho.requestId, undefined)
  assert.equal(rascunho.request?.id, undefined)
  assert.equal(rascunho.collectionId, 'col-1')
  assert.equal(rascunho.environmentId, 'env-1')
  assert.equal(rascunho.durationSeconds, 0)

  const salva = corpoDoBenchmark({ requestId: 'req-42', draft: reqBase('req-42') }, { ...cfgReq, mode: 'duration' })
  assert.equal(salva.requestId, 'req-42')
  assert.equal(salva.requests, 0)
  assert.equal(salva.durationSeconds, 10)
})

test('problemaDoBenchmark valida URL, WebSocket e limites', () => {
  assert.equal(problemaDoBenchmark(cfgReq, 'https://api.exemplo.com'), null)
  assert.deepEqual(problemaDoBenchmark(cfgReq, '   '), { tipo: 'semUrl' })
  assert.deepEqual(problemaDoBenchmark(cfgReq, 'wss://api.exemplo.com/ws'), { tipo: 'webSocket' })
  assert.deepEqual(problemaDoBenchmark({ ...cfgReq, requests: 0 }, 'https://a.com'), {
    tipo: 'requests',
    min: 1,
    max: 5000,
  })
  assert.deepEqual(problemaDoBenchmark({ ...cfgReq, mode: 'duration', durationSeconds: 121 }, 'https://a.com'), {
    tipo: 'durationSeconds',
    min: 1,
    max: 120,
  })
  assert.deepEqual(problemaDoBenchmark({ ...cfgReq, concurrency: 101 }, 'https://a.com'), {
    tipo: 'concurrency',
    min: 1,
    max: 100,
  })
  assert.deepEqual(problemaDoBenchmark({ ...cfgReq, warmup: -1 }, 'https://a.com'), {
    tipo: 'warmup',
    min: 0,
    max: 100,
  })
})

test('eventoDoBenchmark e lerBenchmark processam fluxo SSE', async () => {
  assert.equal(eventoDoBenchmark('ping', '{"type":"outro"}'), null)
  assert.throws(() => eventoDoBenchmark('progress', '{invalido'))

  const sse = [
    'event: start\ndata: {"type":"start","config":{"mode":"requests","requests":2,"durationSeconds":0,"concurrency":1,"warmup":0},"target":{"method":"GET","url":"https://a.com"}}\n\n',
    'event: done\ndata: {"type":"done","config":{"mode":"requests","requests":2,"durationSeconds":0,"concurrency":1,"warmup":0},"target":{"method":"GET","url":"https://a.com"},"snapshot":{"completed":2,"target":2,"warmupCompleted":0,"warmupTarget":0,"succeeded":2,"failed":0,"networkErrors":0,"elapsedMs":100,"durationTargetMs":0,"rps":20,"totalBytes":64,"bytesPerSec":640,"latency":{"minMs":10,"avgMs":12,"p50Ms":12,"p75Ms":13,"p90Ms":14,"p95Ms":14,"p99Ms":14,"maxMs":14},"statusCodes":{"200":2},"topErrors":[],"histogram":[],"timeline":[]}}\n\n',
  ].join('')

  const res = new Response(sse, { headers: { 'Content-Type': 'text/event-stream' } })
  const recebidos: BenchmarkEvent[] = []
  const terminou = await lerBenchmark(res, (ev) => recebidos.push(ev))
  assert.equal(terminou, true)
  assert.deepEqual(recebidos.map((e) => e.type), ['start', 'done'])
})

test('formatarRelatorioBenchmark gera resumo Markdown legível', () => {
  const snap: BenchmarkSnapshot = {
    completed: 100,
    target: 100,
    warmupCompleted: 5,
    warmupTarget: 5,
    succeeded: 98,
    failed: 2,
    networkErrors: 1,
    elapsedMs: 2500,
    durationTargetMs: 0,
    rps: 40,
    totalBytes: 10240,
    bytesPerSec: 4096,
    latency: { minMs: 5, avgMs: 12, p50Ms: 10, p75Ms: 15, p90Ms: 20, p95Ms: 25, p99Ms: 40, maxMs: 60 },
    statusCodes: { '200': 98, '500': 1 },
    topErrors: [{ message: 'timeout', count: 1 }],
    histogram: [],
    timeline: [],
  }
  const md = formatarRelatorioBenchmark({ method: 'GET', url: 'https://api.exemplo.com' }, cfgReq, snap)
  assert.match(md, /# Benchmark: GET https:\/\/api\.exemplo\.com/)
  assert.match(md, /40\.00 req\/s/)
  assert.match(md, /98\.0% sucesso/)
  assert.match(md, /p95 25/)
  assert.match(md, /200: 98, 500: 1/)
  assert.match(md, /1× timeout/)
})
