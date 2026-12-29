// O protocolo de uma requisição (lib/protocolo.ts): como ele é lido do que
// está escrito nela, o que a troca pelo seletor muda — e o que ela não pode
// perder —, e a sigla que vai no selo da aba.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  PROTOCOLOS,
  aplicarProtocolo,
  protocoloDaRequisicao,
  seloDaRequisicao,
  type Protocolo,
} from '../../src/lib/protocolo.ts'
import type { KeyValue, RequestModel } from '../../src/lib/types.ts'
import { requisicao } from './apoio.ts'

const header = (key: string, value: string, enabled = true): KeyValue => ({ key, value, enabled })
const consulta = { query: 'query Pedidos { pedidos { id } }', variables: '{"n": 1}', operationName: 'Pedidos' }

/** A requisição depois da troca, ou null quando ela é recusada. */
function trocar(req: RequestModel, alvo: Protocolo): RequestModel | null {
  const mudanca = aplicarProtocolo(req, alvo)
  return mudanca === null ? null : { ...req, ...mudanca }
}

test('o protocolo é lido da requisição: a URL de socket, o corpo GraphQL, o Accept de eventos', () => {
  assert.equal(protocoloDaRequisicao(requisicao()), 'http')
  assert.equal(protocoloDaRequisicao(requisicao({ url: '' })), 'http')
  assert.equal(protocoloDaRequisicao(requisicao({ url: 'ws://eco.test' })), 'websocket')
  assert.equal(protocoloDaRequisicao(requisicao({ url: '  WSS://eco.test/ws' })), 'websocket')
  assert.equal(protocoloDaRequisicao(requisicao({ url: 'grpc://localhost:50051' })), 'grpc')
  assert.equal(protocoloDaRequisicao(requisicao({ url: '  GRPCS://api.test:443' })), 'grpc')
  assert.equal(protocoloDaRequisicao(requisicao({ body: { mode: 'grpc' } })), 'grpc')
  assert.equal(protocoloDaRequisicao(requisicao({ body: { mode: 'graphql' } })), 'graphql')
  assert.equal(
    protocoloDaRequisicao(requisicao({ headers: [header(' accept ', 'application/json, Text/Event-Stream')] })),
    'sse',
  )
  // Desligado não vai na requisição, e outro header com esse valor não é o Accept.
  assert.equal(protocoloDaRequisicao(requisicao({ headers: [header('Accept', 'text/event-stream', false)] })), 'http')
  assert.equal(protocoloDaRequisicao(requisicao({ headers: [header('Content-Type', 'text/event-stream')] })), 'http')
  // Um rascunho antigo pode chegar sem headers e sem corpo.
  assert.equal(protocoloDaRequisicao({ url: 'https://x.test' } as RequestModel), 'http')
})

test('a ordem é a da execução: socket antes do corpo, GraphQL antes do Accept', () => {
  const eventos = [header('Accept', 'text/event-stream')]
  assert.equal(
    protocoloDaRequisicao(requisicao({ url: 'wss://x.test', body: { mode: 'graphql' }, headers: eventos })),
    'websocket',
  )
  assert.equal(protocoloDaRequisicao(requisicao({ body: { mode: 'graphql' }, headers: eventos })), 'graphql')
})

test('trocar para o mesmo protocolo não muda nada', () => {
  for (const req of [
    requisicao(),
    requisicao({ url: 'ws://x.test' }),
    requisicao({ body: { mode: 'graphql', graphql: consulta } }),
    requisicao({ headers: [header('Accept', 'text/event-stream')] }),
  ]) {
    assert.deepEqual(aplicarProtocolo(req, protocoloDaRequisicao(req)), {})
  }
})

test('toda troca aceita deixa a requisição no protocolo pedido', () => {
  const partidas = [
    requisicao({ url: '' }),
    requisicao(),
    requisicao({ url: 'localhost:8080/eco' }),
    requisicao({ url: 'wss://eco.test/ws' }),
    requisicao({ url: 'ws://' }),
    requisicao({ method: 'POST', body: { mode: 'graphql', graphql: consulta } }),
    requisicao({ url: 'ws://x.test', body: { mode: 'graphql', graphql: consulta } }),
    requisicao({ headers: [header('Accept', 'text/event-stream')] }),
    requisicao({ headers: [header('Accept', 'application/json, text/event-stream;q=0.9')] }),
    requisicao({ headers: [header('Accept', '{{tipo}}text/event-stream')] }),
    requisicao({ headers: [header('Accept', 'application/json')], body: { mode: 'raw', raw: '{}' } }),
    requisicao({ body: { mode: 'graphql', graphql: consulta }, headers: [header('Accept', 'text/event-stream')] }),
  ]
  for (const partida of partidas) {
    for (const alvo of PROTOCOLOS) {
      const depois = trocar(partida, alvo)
      assert.ok(depois, `${partida.url} → ${alvo}`)
      assert.equal(protocoloDaRequisicao(depois), alvo, `${JSON.stringify(partida)} → ${alvo}`)
    }
  }
})

test('WebSocket: o esquema é escrito na URL, e só ele muda', () => {
  const url = (de: string) => aplicarProtocolo(requisicao({ url: de }), 'websocket')
  assert.deepEqual(url(''), { url: 'ws://' })
  assert.deepEqual(url('   '), { url: 'ws://' })
  assert.deepEqual(url('http://eco.test/ws?sala=1'), { url: 'ws://eco.test/ws?sala=1' })
  assert.deepEqual(url('HTTPS://eco.test/{{sala}}'), { url: 'wss://eco.test/{{sala}}' })
  assert.deepEqual(url('localhost:8080/eco'), { url: 'ws://localhost:8080/eco' })
  assert.deepEqual(url('api.{{dominio}}/eco'), { url: 'ws://api.{{dominio}}/eco' })
  // O corpo e os headers ficam: um socket os ignora, e voltar os encontra.
  const cheia = requisicao({ method: 'POST', body: { mode: 'graphql', graphql: consulta } })
  assert.deepEqual(aplicarProtocolo(cheia, 'websocket'), { url: 'wss://api.exemplo.test/pedidos' })
})

test('WebSocket numa URL que começa com variável é recusado: o esquema está na variável', () => {
  assert.equal(aplicarProtocolo(requisicao({ url: '{{base_url}}/eco' }), 'websocket'), null)
  assert.equal(aplicarProtocolo(requisicao({ url: '  {{base_url}}' }), 'websocket'), null)
})

test('de WebSocket para os outros: o esquema volta a ser o de HTTP', () => {
  assert.deepEqual(aplicarProtocolo(requisicao({ url: 'ws://eco.test/ws' }), 'http'), { url: 'http://eco.test/ws' })
  assert.deepEqual(aplicarProtocolo(requisicao({ url: 'WSS://eco.test/ws' }), 'http'), { url: 'https://eco.test/ws' })
  // Só o esquema, que a escolha do WebSocket escreveu numa URL em branco.
  assert.deepEqual(aplicarProtocolo(requisicao({ url: 'ws://' }), 'http'), { url: '' })
  assert.equal(aplicarProtocolo(requisicao({ url: 'wss://eco.test' }), 'sse')?.url, 'https://eco.test')
  assert.equal(aplicarProtocolo(requisicao({ url: 'wss://eco.test' }), 'graphql')?.url, 'https://eco.test')
})

test('GraphQL: o corpo muda de modo, o GET vira POST e o Content-Type passa a ser JSON', () => {
  const mudanca = aplicarProtocolo(requisicao({ body: { mode: 'raw', raw: '{"a":1}' } }), 'graphql')
  assert.deepEqual(mudanca, {
    body: { mode: 'graphql', raw: '{"a":1}', graphql: { query: '', variables: '', operationName: '' } },
    method: 'POST',
    headers: [header('Content-Type', 'application/json')],
  })
  // Um PUT foi escolha de alguém, e o Content-Type que já é JSON fica.
  const pronta = requisicao({ method: 'PUT', headers: [header('content-type', 'application/json; charset=utf-8')] })
  assert.deepEqual(Object.keys(aplicarProtocolo(pronta, 'graphql') ?? {}), ['body'])
})

test('a consulta GraphQL sobrevive à ida e volta por qualquer outro protocolo', () => {
  const partida = requisicao({ method: 'POST', body: { mode: 'graphql', graphql: consulta } })
  for (const meio of ['http', 'websocket', 'sse'] as const) {
    const ida = trocar(partida, meio)
    assert.ok(ida)
    assert.deepEqual(ida.body.graphql, consulta, `guardada em ${meio}`)
    const volta = trocar(ida, 'graphql')
    assert.ok(volta)
    assert.deepEqual(volta.body, partida.body, `de volta de ${meio}`)
    assert.equal(volta.url, partida.url)
  }
})

test('SSE: o Accept passa a pedir eventos, sem linha repetida', () => {
  const para = (headers: KeyValue[]) => aplicarProtocolo(requisicao({ headers }), 'sse')?.headers
  assert.deepEqual(para([]), [header('Accept', 'text/event-stream')])
  // O Accept ligado é trocado no lugar; os outros headers não se mexem.
  const outro = header('X-Loja', '1')
  assert.deepEqual(para([outro, header('accept', 'application/json')]), [outro, header('accept', 'text/event-stream')])
  // O desligado que já pedia eventos é religado.
  assert.deepEqual(para([header('Accept', 'text/event-stream', false)]), [header('Accept', 'text/event-stream')])
})

test('saindo do SSE: só o pedido de eventos sai do Accept', () => {
  const para = (headers: KeyValue[]) => aplicarProtocolo(requisicao({ headers }), 'http')?.headers
  const outro = header('X-Loja', '1')
  assert.deepEqual(para([outro, header('Accept', 'text/event-stream')]), [outro])
  assert.deepEqual(para([header('Accept', 'application/json, text/event-stream;q=0.9, */*')]), [
    header('Accept', 'application/json, */*'),
  ])
  // Um desligado não vai na requisição: fica como está.
  const desligado = header('Accept', 'text/event-stream', false)
  assert.deepEqual(para([desligado, header('Accept', 'text/event-stream')]), [desligado])
})

test('uma troca que só mexe na URL não devolve os headers nem o corpo', () => {
  const req = requisicao({ url: 'ws://eco.test', headers: [header('X-Loja', '1')] })
  assert.deepEqual(Object.keys(aplicarProtocolo(req, 'http') ?? {}), ['url'])
})

test('o selo da aba: a sigla do protocolo quando ela diz mais que o verbo', () => {
  assert.equal(seloDaRequisicao(requisicao({ method: 'DELETE' })), 'DELETE')
  assert.equal(seloDaRequisicao(requisicao({ url: 'wss://eco.test' })), 'WS')
  assert.equal(seloDaRequisicao(requisicao({ url: 'grpc://localhost:50051' })), 'gRPC')
  assert.equal(seloDaRequisicao(requisicao({ body: { mode: 'grpc' } })), 'gRPC')
  assert.equal(seloDaRequisicao(requisicao({ method: 'POST', body: { mode: 'graphql' } })), 'GQL')
  // Num fluxo SSE o verbo continua dizendo o que se pede.
  assert.equal(
    seloDaRequisicao(requisicao({ method: 'POST', headers: [header('Accept', 'text/event-stream')] })),
    'POST',
  )
})

test('gRPC: esquema grpc:// e grpcs://, recusa variável no início e preserva body.grpc na ida e volta', () => {
  assert.equal(aplicarProtocolo(requisicao({ url: '{{base_url}}' }), 'grpc'), null)
  assert.deepEqual(aplicarProtocolo(requisicao({ url: '' }), 'grpc')?.url, 'grpc://')
  assert.deepEqual(aplicarProtocolo(requisicao({ url: 'https://api.test:443' }), 'grpc')?.url, 'grpcs://api.test:443')
  assert.deepEqual(aplicarProtocolo(requisicao({ url: 'http://localhost:50051' }), 'grpc')?.url, 'grpc://localhost:50051')
  assert.deepEqual(aplicarProtocolo(requisicao({ url: 'grpc://localhost:50051' }), 'http')?.url, 'http://localhost:50051')
  assert.deepEqual(aplicarProtocolo(requisicao({ url: 'grpcs://api.test:443' }), 'http')?.url, 'https://api.test:443')
  assert.deepEqual(aplicarProtocolo(requisicao({ url: 'grpc://' }), 'http')?.url, '')

  const grpcBody = { service: 'pkg.Echo', method: 'Say', payload: '{"msg":"oi"}', protoFileIds: ['f1'] }
  const partida = requisicao({ url: 'grpc://localhost:50051', body: { mode: 'grpc', grpc: grpcBody } })
  for (const meio of ['http', 'graphql', 'websocket', 'sse'] as const) {
    const ida = trocar(partida, meio)
    assert.ok(ida)
    assert.deepEqual(ida.body.grpc, grpcBody, `guardado em ${meio}`)
    const volta = trocar(ida, 'grpc')
    assert.ok(volta)
    assert.deepEqual(volta.body.grpc, grpcBody, `de volta de ${meio}`)
    assert.equal(volta.body.mode, 'grpc')
  }
})
