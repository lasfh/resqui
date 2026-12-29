import assert from 'node:assert/strict'
import { describe, it } from 'node:test'
import {
  aplicarCorpoGerado,
  mediaTypesDaSpec,
  schemaDaMidiaFormatado,
  temSpecDeCorpo,
} from '../../src/lib/gerar-corpo-ia.ts'
import type { RequestModel, ResponseContract } from '../../src/lib/types.ts'

const contratoExemplo: ResponseContract = {
  operation: 'POST /pedidos',
  requestBody: {
    required: true,
    contentTypes: {
      'text/plain': { schema: { type: 'string' } },
      'application/xml': { schema: { type: 'object' } },
      'application/json': { schema: { type: 'object', properties: { sku: { type: 'string' } } } },
    },
  },
}

const requisicaoBase: RequestModel = {
  id: 'r1',
  collectionId: 'c1',
  folderId: null,
  name: 'Criar pedido',
  method: 'POST',
  url: 'https://api.exemplo.com/pedidos',
  headers: [{ key: 'Authorization', value: 'Bearer {{token}}', enabled: true }],
  query: [],
  cookies: [],
  body: { mode: 'none' },
  auth: { type: 'inherit' },
  options: {},
  position: 0,
  createdAt: '',
  updatedAt: '',
}

describe('gerar-corpo-ia', () => {
  it('ordena media types priorizando JSON, XML e texto', () => {
    assert.deepEqual(mediaTypesDaSpec(contratoExemplo), [
      'application/json',
      'application/xml',
      'text/plain',
    ])
    assert.equal(temSpecDeCorpo(contratoExemplo), true)
    assert.equal(temSpecDeCorpo(undefined), false)
    assert.equal(temSpecDeCorpo({ operation: 'GET /ok', responses: {} }), false)
  })

  it('formata schema do media type selecionado', () => {
    const out = schemaDaMidiaFormatado(contratoExemplo, 'application/json')
    assert.ok(out.includes('\n  "properties":'))
    assert.equal(schemaDaMidiaFormatado(contratoExemplo, 'text/csv'), '')
  })

  it('aplica corpo JSON padrão sem duplicar Content-Type', () => {
    const patch = aplicarCorpoGerado(requisicaoBase, {
      body: { mode: 'raw', rawType: 'json', raw: '{"sku":"A1"}' },
      mediaType: 'application/json',
      model: 'm',
      usage: { inputTokens: 1, outputTokens: 1, cacheReadTokens: 0, cacheCreationTokens: 0 },
      durationMs: 10,
    })
    assert.equal(patch.body?.raw, '{"sku":"A1"}')
    assert.equal(patch.headers, undefined)
  })

  it('define Content-Type para media type customizado', () => {
    const patch = aplicarCorpoGerado(requisicaoBase, {
      body: { mode: 'raw', rawType: 'json', raw: '{"data":{}}' },
      mediaType: 'application/vnd.api+json',
      model: 'm',
      usage: { inputTokens: 1, outputTokens: 1, cacheReadTokens: 0, cacheCreationTokens: 0 },
      durationMs: 10,
    })
    assert.equal(patch.headers?.length, 2)
    assert.deepEqual(patch.headers?.[1], {
      key: 'Content-Type',
      value: 'application/vnd.api+json',
      enabled: true,
    })
  })
})
