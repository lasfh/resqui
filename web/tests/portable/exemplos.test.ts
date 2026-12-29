import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  exemploComoResposta,
  exemploDaResposta,
  linguagemDoExemplo,
  motivoParaNaoSalvar,
  nomeSugerido,
} from '../../src/lib/api-examples.ts'
import type { ResponseModel } from '../../src/lib/types.ts'

function resposta(campos: Partial<ResponseModel> = {}): ResponseModel {
  return {
    status: 201,
    statusText: 'Created',
    headers: {
      'Content-Type': ['application/json; charset=utf-8'],
      'Set-Cookie': ['a=1', 'b=2'],
    },
    body: '{"id":42}',
    bodyBase64: false,
    size: 9,
    durationMs: 12,
    contentType: 'application/json; charset=utf-8',
    request: { method: 'POST', url: 'https://api.exemplo.test/pedidos', headers: {} },
    ...campos,
  }
}

test('nomeSugerido: status e texto, sem repetir o código', () => {
  assert.equal(nomeSugerido({ status: 201, statusText: 'Created' }), '201 Created')
  assert.equal(nomeSugerido({ status: 404, statusText: '' }), '404 Not Found')
  assert.equal(nomeSugerido({ status: 200, statusText: '200 OK' }), '200 OK')
  assert.equal(nomeSugerido({ status: 799, statusText: '' }), '799')
})

test('linguagemDoExemplo: a dica que o Postman grava', () => {
  assert.equal(linguagemDoExemplo('application/problem+json'), 'json')
  assert.equal(linguagemDoExemplo('text/html; charset=utf-8'), 'html')
  assert.equal(linguagemDoExemplo('application/xml'), 'xml')
  assert.equal(linguagemDoExemplo('text/plain'), 'text')
  assert.equal(linguagemDoExemplo(''), 'text')
})

test('exemploDaResposta: headers um por linha, corpo, retrato da requisição', () => {
  const { example, semCorpo, cortado } = exemploDaResposta(resposta(), '  Pedido criado  ')
  assert.equal(semCorpo, false)
  assert.equal(cortado, false)
  assert.deepEqual(example, {
    name: 'Pedido criado',
    status: 201,
    statusText: 'Created',
    headers: [
      { key: 'Content-Type', value: 'application/json; charset=utf-8', enabled: true },
      { key: 'Set-Cookie', value: 'a=1', enabled: true },
      { key: 'Set-Cookie', value: 'b=2', enabled: true },
    ],
    body: '{"id":42}',
    language: 'json',
    method: 'POST',
    url: 'https://api.exemplo.test/pedidos',
  })
  // Só campos do modelo: o servidor recusa o que não conhece.
  const permitidos = new Set(['name', 'status', 'statusText', 'headers', 'body', 'language', 'method', 'url'])
  for (const chave of Object.keys(example)) assert.ok(permitidos.has(chave), chave)
})

test('exemploDaResposta: nome vazio vira o sugerido; binário não guarda o corpo', () => {
  const { example, semCorpo, cortado } = exemploDaResposta(
    resposta({ bodyBase64: true, body: 'iVBORw0KGgo=', bodyTruncated: true, contentType: 'image/png' }),
    '   ',
  )
  assert.equal(example.name, '201 Created')
  assert.equal(semCorpo, true)
  assert.equal(cortado, true)
  assert.equal('body' in example, false)
  assert.equal(example.language, 'text')
})

test('motivoParaNaoSalvar: falha de rede, socket e fluxo não viram exemplo', () => {
  assert.equal(motivoParaNaoSalvar(resposta()), null)
  // Um 500 com erro anotado ainda é resposta.
  assert.equal(motivoParaNaoSalvar(resposta({ status: 500, error: 'x' })), null)
  assert.match(motivoParaNaoSalvar(resposta({ status: 0, error: 'dns' })) ?? '', /falhou/)
  assert.match(motivoParaNaoSalvar(resposta({ webSocket: true })) ?? '', /WebSocket/)
  assert.match(motivoParaNaoSalvar(resposta({ stream: true })) ?? '', /SSE/)
})

test('exemploComoResposta: volta a ser uma resposta que o painel sabe abrir', () => {
  const r = exemploComoResposta({
    id: 'ex-1',
    name: 'Erro',
    status: 404,
    headers: [
      { key: 'X-Um', value: '1', enabled: true },
      { key: 'X-Um', value: '2', enabled: true },
      { key: 'X-Desligado', value: 'n', enabled: false },
    ],
    body: 'ação',
    language: 'json',
  })
  assert.equal(r.status, 404)
  assert.equal(r.statusText, 'Not Found')
  assert.deepEqual(r.headers, { 'X-Um': ['1', '2'] })
  assert.equal(r.body, 'ação')
  assert.equal(r.size, 6) // bytes em UTF-8, não caracteres
  assert.equal(r.contentType, 'application/json')
  assert.equal(r.bodyBase64, false)
  assert.deepEqual(r.request, { method: '', url: '', headers: {} })
})

test('exemploComoResposta: o Content-Type do header vence a dica', () => {
  const r = exemploComoResposta({
    id: 'ex-2',
    name: 'Xml',
    status: 200,
    statusText: 'OK',
    headers: [{ key: 'content-type', value: 'application/soap+xml', enabled: true }],
    language: 'json',
    method: 'GET',
    url: 'https://x.test',
  })
  assert.equal(r.contentType, 'application/soap+xml')
  assert.equal(r.body, '')
  assert.equal(r.request.method, 'GET')
})
