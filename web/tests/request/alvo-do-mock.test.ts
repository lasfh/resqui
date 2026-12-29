// Testes unitários da detecção automática do servidor mock e do seletor de destino.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  analisarDestinoDoMock,
  aplicarAlvoDoMock,
  urlApontaParaOMock,
  type ServicoDoRoteamento,
} from '../../src/lib/alvo-do-mock.ts'
import type { Mock, MockServer, RequestModel, VariavelEmVigor } from '../../src/lib/types.ts'

function servidor(campos: Partial<MockServer> = {}): MockServer {
  return {
    collectionId: 'col-1',
    enabled: true,
    port: 8081,
    running: true,
    url: 'http://127.0.0.1:8081',
    routes: [],
    ...campos,
  }
}

function mock(campos: Partial<Mock> = {}): Mock {
  return {
    id: 'm1',
    collectionId: 'col-1',
    name: 'Ok',
    method: 'GET',
    path: '/pedidos',
    status: 200,
    headers: [],
    body: '{}',
    contentType: 'application/json',
    delayMs: 0,
    enabled: true,
    position: 0,
    createdAt: '',
    updatedAt: '',
    ...campos,
  }
}

function servico(campos: Partial<ServicoDoRoteamento> = {}): ServicoDoRoteamento {
  return {
    id: 's1',
    collectionId: 'col-1',
    name: 'api',
    enabled: true,
    pathPrefix: '/',
    ...campos,
  }
}

function req(
  campos: Partial<Pick<RequestModel, 'collectionId' | 'method' | 'url' | 'headers' | 'body' | 'pathVariables'>> = {},
) {
  return {
    collectionId: 'col-1',
    method: 'GET',
    url: 'http://127.0.0.1:8081/pedidos',
    headers: [],
    body: { mode: 'none' as const },
    pathVariables: [],
    ...campos,
  }
}

test('urlApontaParaOMock: reconhece loopback, LAN, ws, grpc e sem esquema; recusa HTTPS, outra porta e host externo', () => {
  const srv = servidor({ port: 8081, url: 'http://192.168.0.15:8081' })
  for (const url of [
    'http://127.0.0.1:8081/pedidos',
    'http://localhost:8081/pedidos?a=1',
    'http://[::1]:8081/',
    'http://192.168.0.15:8081/x',
    'ws://127.0.0.1:8081/ws',
    'grpc://localhost:8081',
    'localhost:8081/pedidos',
    'http://user:pass@127.0.0.1:8081/pedidos',
  ]) {
    assert.equal(urlApontaParaOMock(url, srv), true, url)
  }

  for (const url of [
    'https://127.0.0.1:8081/pedidos',
    'wss://127.0.0.1:8081/ws',
    'grpcs://localhost:8081',
    'http://127.0.0.1:9999/pedidos',
    'http://127.0.0.1/pedidos',
    'http://api.exemplo.com:8081/pedidos',
    '/pedidos',
    '',
  ]) {
    assert.equal(urlApontaParaOMock(url, srv), false, url)
  }
  assert.equal(urlApontaParaOMock('http://127.0.0.1:8081/x', null), false)
  assert.equal(urlApontaParaOMock('http://127.0.0.1:8081/x', servidor({ port: 0 })), false)
})

test('analisarDestinoDoMock: expande variáveis e path variables, e prioriza rota literal sobre variável', () => {
  const variaveis: VariavelEmVigor[] = [
    { name: 'baseUrl', value: 'http://127.0.0.1:8081', origin: 'ambiente' },
  ]
  const mVar = mock({ id: 'm-var', name: 'Detalhe', path: '/pedidos/{{id}}' })
  const mLit = mock({ id: 'm-lit', name: 'Novo', path: '/pedidos/novo' })
  const mLit2 = mock({ id: 'm-lit-2', name: 'Novo erro', path: '/pedidos/novo', status: 500, position: 1 })
  const mDesligado = mock({ id: 'm-off', name: 'Desligado', path: '/pedidos/novo', enabled: false })

  const r = analisarDestinoDoMock({
    req: req({
      url: '{{baseUrl}}/pedidos/:tipo',
      pathVariables: [{ key: 'tipo', value: 'novo', enabled: true }],
    }),
    mockServer: servidor(),
    mocks: [mVar, mLit, mLit2, mDesligado],
    servicos: [],
    variaveis,
  })
  assert.ok(r)
  assert.equal(r.metodo, 'GET')
  assert.equal(r.caminho, '/pedidos/novo')
  assert.deepEqual(
    r.mocksDaRota.map((m) => m.name),
    ['Novo', 'Novo erro'],
  )
  assert.equal(r.padrao.tipo, 'mock')
  assert.equal(r.efetivo?.tipo, 'mock')
  if (r.efetivo?.tipo === 'mock') assert.equal(r.efetivo.mock.name, 'Novo')

  // Coleção diferente não exibe o servidor mock de outra coleção.
  assert.equal(
    analisarDestinoDoMock({
      req: req({ collectionId: 'outra' }),
      mockServer: servidor(),
      mocks: [mLit],
      servicos: [],
      variaveis,
    }),
    null,
  )
})

test('analisarDestinoDoMock: serviços por prefixo, colisão de nome com mock, foraDaRota e proxy fallback', () => {
  const m1 = mock({ id: 'm1', name: 'colide', path: '/api/items' })
  const sColide = servico({ id: 's-col', name: 'colide', pathPrefix: '/api' })
  const sRoot = servico({ id: 's-root', name: 'root-svc', pathPrefix: '/' })
  const sApi = servico({ id: 's-api', name: 'api-svc', pathPrefix: '/api' })

  const comMock = analisarDestinoDoMock({
    req: req({
      url: 'http://127.0.0.1:8081/api/items',
      headers: [{ key: 'X-Resqui-Mock', value: 'api-svc', enabled: true }],
    }),
    mockServer: servidor(),
    mocks: [m1],
    servicos: [sColide, sRoot, sApi],
    variaveis: [],
  })
  assert.ok(comMock)
  assert.deepEqual(
    comMock.servicosDoCaminho.map((s) => s.name),
    ['root-svc', 'api-svc'],
    'serviço com mesmo nome de mock da rota é ignorado como no Go',
  )
  assert.equal(comMock.forcado, 'api-svc')
  assert.equal(comMock.foraDaRota, false)
  assert.equal(comMock.efetivo?.tipo, 'servico')
  if (comMock.efetivo?.tipo === 'servico') assert.equal(comMock.efetivo.servico.name, 'api-svc')

  // Sem mock na rota, serviço de prefixo mais longo vence no automático.
  const semMock = analisarDestinoDoMock({
    req: req({
      url: 'http://127.0.0.1:8081/api/outro',
      headers: [{ key: 'X-Resqui-Mock', value: 'fantasma', enabled: true }],
    }),
    mockServer: servidor(),
    mocks: [m1],
    servicos: [sRoot, sApi],
    variaveis: [],
  })
  assert.ok(semMock)
  assert.equal(semMock.padrao.tipo, 'servico')
  if (semMock.padrao.tipo === 'servico') assert.equal(semMock.padrao.servico.name, 'api-svc')
  assert.equal(semMock.foraDaRota, true)
  assert.equal(semMock.efetivo?.tipo, 'servico')
  if (semMock.efetivo?.tipo === 'servico') assert.equal(semMock.efetivo.servico.name, 'api-svc')

  // Proxy fallback quando não há mock nem serviço.
  const proxy = analisarDestinoDoMock({
    req: req({ url: 'http://127.0.0.1:8081/nada' }),
    mockServer: servidor({ proxyEnabled: true, proxyUrl: 'https://real.api' }),
    mocks: [],
    servicos: [],
    variaveis: [],
  })
  assert.ok(proxy)
  assert.deepEqual(proxy.padrao, { tipo: 'proxy', url: 'https://real.api' })
  assert.equal(proxy.efetivo, null)
})

test('analisarDestinoDoMock: resolve gRPC para POST /service/method e WebSocket para GET', () => {
  const mGrpc = mock({ id: 'g1', name: 'Echo', method: 'POST', path: '/echo.Service/Say' })
  const rGrpc = analisarDestinoDoMock({
    req: req({
      url: 'grpc://127.0.0.1:8081',
      body: { mode: 'grpc', grpc: { service: 'echo.Service', method: 'Say', payload: '{}' } },
    }),
    mockServer: servidor(),
    mocks: [mGrpc],
    servicos: [],
    variaveis: [],
  })
  assert.ok(rGrpc)
  assert.equal(rGrpc.metodo, 'POST')
  assert.equal(rGrpc.caminho, '/echo.Service/Say')
  assert.equal(rGrpc.mocksDaRota[0]?.name, 'Echo')

  const mWs = mock({ id: 'w1', name: 'Chat', method: 'GET', path: '/chat' })
  const rWs = analisarDestinoDoMock({
    req: req({ method: 'POST', url: 'ws://127.0.0.1:8081/chat' }),
    mockServer: servidor(),
    mocks: [mWs],
    servicos: [],
    variaveis: [],
  })
  assert.ok(rWs)
  assert.equal(rWs.metodo, 'GET')
  assert.equal(rWs.caminho, '/chat')
  assert.equal(rWs.mocksDaRota[0]?.name, 'Chat')
})

test('aplicarAlvoDoMock: adiciona, substitui, deduplica, detecta no-op e remove', () => {
  const base = [{ key: 'Accept', value: 'application/json', enabled: true }]

  // Adicionar quando não existe.
  const adicionado = aplicarAlvoDoMock(base, 'Novo mock 2')
  assert.deepEqual(adicionado, [
    ...base,
    { key: 'X-Resqui-Mock', value: 'Novo mock 2', enabled: true },
  ])

  // No-op quando já existe exatamente um header ativo com mesmo valor.
  assert.equal(aplicarAlvoDoMock(adicionado!, 'Novo mock 2'), null)

  // Substitui primeira ocorrência (case-insensitive) e remove duplicatas.
  const duplicados = [
    { key: 'x-resqui-mock', value: 'Antigo', enabled: false },
    base[0],
    { key: 'X-RESQUI-MOCK', value: 'Duplicado', enabled: true },
  ]
  assert.deepEqual(aplicarAlvoDoMock(duplicados, 'Escolhido'), [
    { key: 'X-Resqui-Mock', value: 'Escolhido', enabled: true },
    base[0],
  ])

  // Voltar ao automático remove todas as linhas X-Resqui-Mock; sem elas, é no-op.
  assert.deepEqual(aplicarAlvoDoMock(duplicados, null), [base[0]])
  assert.equal(aplicarAlvoDoMock(base, null), null)
})
