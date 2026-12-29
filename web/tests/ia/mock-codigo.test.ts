// As contas do mock com código: o corpo que se grava, o estado inicial (ler,
// conferir e mesclar com o proposto pela IA), o pedido de exemplo do "Testar"
// e o casamento da rota de um mock com a URL de uma requisição.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { textosDe } from '../../src/i18n/index.ts'
import {
  MANIPULADOR_INICIAL,
  bytesDoTexto,
  caminhoDaURL,
  caminhoDeExemplo,
  cortarParaATela,
  estadoFormatado,
  lerEstadoInicial,
  lerHeaders,
  marcaDoErro,
  mesclarEstadoInicial,
  mesmaRota,
  normalizarCaminho,
  paraEnvioDoMock,
  pedidoDeTeste,
  problemaDoEstado,
  tituloDoErro,
  comHeadersDoTipo,
  entradasDoWebSocket,
  motivoDoIsolamento,
  nomeDoMotor,
  ondeORodou,
  outroMockNaFrente,
  quemFechou,
  requisicaoDoTesteDoMock,
  resumoDaTranscricao,
  roteiroDoTeste,
  situacaoDoTeste,
  tempoDoTeste,
  tipoPeloCodigo,
  usaTemporizador,
} from '../../src/lib/mock-codigo.ts'
import type { MockTryResult } from '../../src/lib/ia-types.ts'
import type { Mock } from '../../src/lib/types.ts'

const fixo: Partial<Mock> = { id: 'm1', name: 'fixo', method: 'GET', path: '/a', status: 201, body: '{}' }

test('mock de resposta fixa não manda kind nem code: o servidor recusaria o que não conhece', () => {
  const corpo = paraEnvioDoMock({ ...fixo, code: 'sobra de quando era código' })
  assert.ok(!('kind' in corpo))
  assert.ok(!('code' in corpo))
  assert.equal(corpo.status, 201)
})

test('mock com código manda kind e code', () => {
  const corpo = paraEnvioDoMock({ ...fixo, kind: 'code', code: 'function handle() {}' })
  assert.equal(corpo.kind, 'code')
  assert.equal(corpo.code, 'function handle() {}')
  assert.equal(paraEnvioDoMock({ ...fixo, kind: 'code' }).code, '', 'sem código, vazio')
})

test('voltar um mock com código para resposta fixa manda kind vazio e apaga o código', () => {
  // O PUT mescla: sem kind no corpo, o mock continuaria com código.
  const corpo = paraEnvioDoMock({ ...fixo, kind: '', code: 'x' }, { kind: 'code' })
  assert.equal(corpo.kind, '')
  assert.equal(corpo.code, '')
})

test('o código inicial é só código, e define handle', () => {
  assert.match(MANIPULADOR_INICIAL, /^function handle\(req, ctx\)/)
  assert.doesNotMatch(MANIPULADOR_INICIAL, /\/\/|\/\*/, 'comentário prenderia o código a um idioma')
})

test('bytesDoTexto conta UTF-8, como o servidor confere os tetos', () => {
  assert.equal(bytesDoTexto('abc'), 3)
  assert.equal(bytesDoTexto('ção'), 5)
  assert.equal(bytesDoTexto('‹oculto›'), 12)
})

test('lerEstadoInicial aceita vazio e objeto; recusa lista, número, null, JSON quebrado e o que passa de 1 MiB', () => {
  assert.deepEqual(lerEstadoInicial(''), { ok: true, objeto: {} })
  assert.deepEqual(lerEstadoInicial('  \n'), { ok: true, objeto: {} })
  assert.deepEqual(lerEstadoInicial('{"a":1}'), { ok: true, objeto: { a: 1 } })
  for (const texto of ['[]', '1', 'null', '"x"', 'true']) {
    assert.deepEqual(lerEstadoInicial(texto), { ok: false, problema: 'objeto' }, texto)
  }
  const quebrado = lerEstadoInicial('{"a":')
  assert.equal(quebrado.ok, false)
  assert.equal(!quebrado.ok && quebrado.problema, 'json')
  assert.ok(!quebrado.ok && quebrado.detalhe, 'o detalhe diz onde quebrou')
  const grande = `{"a":"${'x'.repeat(1 << 20)}"}`
  assert.deepEqual(lerEstadoInicial(grande), { ok: false, problema: 'tamanho' })
})

test('problemaDoEstado diz o motivo no idioma de quem lê', () => {
  assert.equal(problemaDoEstado(textosDe('pt-BR'), '{}'), null)
  assert.equal(
    problemaDoEstado(textosDe('pt-BR'), '[1]'),
    'O estado inicial tem de ser um objeto JSON, entre chaves.',
  )
  assert.equal(problemaDoEstado(textosDe('en'), '[1]'), 'The initial state must be a JSON object, in braces.')
  assert.match(problemaDoEstado(textosDe('es'), '{') ?? '', /^No es un JSON válido/)
})

test('estadoFormatado indenta o JSON e devolve como veio o que não é JSON', () => {
  assert.equal(estadoFormatado('{"a":[1]}'), '{\n  "a": [\n    1\n  ]\n}')
  assert.equal(estadoFormatado(''), '{}')
  assert.equal(estadoFormatado('não é json'), 'não é json')
})

test('mesclar o estado proposto acrescenta só as chaves novas; as que existem ficam como estão', () => {
  const m = mesclarEstadoInicial('{"produtos":[{"id":1}],"proximoId":2}', '{"produtos":[],"pedidos":[],"cupons":{}}')
  assert.deepEqual(m.novas, ['pedidos', 'cupons'])
  assert.deepEqual(m.existentes, ['produtos'])
  assert.equal(m.invalida, false)
  assert.deepEqual(JSON.parse(m.texto), {
    produtos: [{ id: 1 }],
    proximoId: 2,
    pedidos: [],
    cupons: {},
  })
})

test('sem chave nova, o estado inicial fica byte a byte como estava', () => {
  const atual = '{ "produtos": [] }'
  const m = mesclarEstadoInicial(atual, '{"produtos":[{"id":9}]}')
  assert.equal(m.texto, atual)
  assert.deepEqual(m.novas, [])
  assert.deepEqual(m.existentes, ['produtos'])
})

test('estado inicial vazio recebe a proposta inteira; proposta vazia não muda nada', () => {
  assert.deepEqual(JSON.parse(mesclarEstadoInicial('', '{"a":1}').texto), { a: 1 })
  assert.deepEqual(mesclarEstadoInicial('{"a":1}', ''), {
    texto: '{"a":1}',
    novas: [],
    existentes: [],
    invalida: false,
  })
})

test('proposta que não é objeto JSON não se mescla, e diz que é inválida', () => {
  for (const proposta of ['[1,2]', '{quebrado', '42']) {
    const m = mesclarEstadoInicial('{"a":1}', proposta)
    assert.equal(m.invalida, true, proposta)
    assert.equal(m.texto, '{"a":1}')
  }
})

test('caminhoDeExemplo troca cada variável por 1 e guarda o sufixo literal', () => {
  const casos: [string, string][] = [
    ['/produtos/{{id}}', '/produtos/1'],
    ['/produtos/:id', '/produtos/1'],
    ['/arquivos/:nome.json', '/arquivos/1.json'],
    ['/a/{{x}}/b/:y/', '/a/1/b/1'],
    ['pedidos', '/pedidos'],
    ['', '/'],
    ['/', '/'],
  ]
  for (const [padrao, quer] of casos) assert.equal(caminhoDeExemplo(padrao), quer, padrao)
})

test('lerHeaders lê um por linha e ignora linha sem nome', () => {
  assert.deepEqual(lerHeaders('Accept: application/json\n\nX-Hora: 10:30\r\nsem dois pontos\n: vazio\n  X-A :  b  '), [
    ['Accept', 'application/json'],
    ['X-Hora', '10:30'],
    ['X-A', 'b'],
  ])
})

test('pedidoDeTeste junta a query do caminho com a do campo e põe Content-Type no corpo que não tem', () => {
  const p = pedidoDeTeste({
    method: 'post',
    path: ' produtos/42/?ordem=asc ',
    query: '?pagina=2',
    headers: 'Accept: application/json',
    body: '{"nome":"x"}',
  })
  assert.deepEqual(p, {
    method: 'POST',
    path: '/produtos/42',
    query: 'ordem=asc&pagina=2',
    headers: [
      ['Accept', 'application/json'],
      ['Content-Type', 'application/json'],
    ],
    body: '{"nome":"x"}',
  })
  const texto = pedidoDeTeste({ method: 'PUT', path: '/a', query: '', headers: '', body: 'oi' })
  assert.deepEqual(texto.headers, [['Content-Type', 'text/plain; charset=utf-8']])
  const comTipo = pedidoDeTeste({ method: 'PUT', path: '/a', query: '', headers: 'content-type: text/csv', body: 'a,b' })
  assert.deepEqual(comTipo.headers, [['content-type', 'text/csv']], 'o Content-Type escrito vale')
  const semCorpo = pedidoDeTeste({ method: '', path: '', query: '', headers: '', body: '' })
  assert.deepEqual(semCorpo, { method: 'GET', path: '/', query: '', headers: [], body: '' })
})

test('caminhoDaURL concorda com mock.Caminho (internal/mock/mock_test.go, TestCaminho)', () => {
  const casos: Record<string, string> = {
    'https://api.exemplo.com/v1/pedidos': '/v1/pedidos',
    'https://api.exemplo.com': '/',
    'https://api.exemplo.com/': '/',
    '{{base_url}}/pedidos/{{id}}': '/pedidos/{{id}}',
    '{{base_url}}': '/',
    '/pedidos': '/pedidos',
    pedidos: '/pedidos',
    'https://api.exemplo.com/busca?q=café': '/busca',
    'https://api.exemplo.com/itens/': '/itens',
    '  https://api.exemplo.com/x  ': '/x',
  }
  for (const [url, quer] of Object.entries(casos)) assert.equal(caminhoDaURL(url), quer, url)
  assert.equal(normalizarCaminho('/a//'), '/a')
})

test('caminhoDaURL tira a autoridade e o host de URL sem esquema, como mock.Caminho (internal/mock/correcoes_test.go e integracao_test.go)', () => {
  const casos: Record<string, string> = {
    'admin:S3nh4Real@intranet.corp/ws/login': '/ws/login',
    'admin:S3nh4Real@intranet.corp': '/',
    '//admin:VAZOU@h/x': '/x',
    '//intranet.corp/api/itens?q=1': '/api/itens',
    '{{usuario}}:{{senha}}@{{host}}/pedidos': '/pedidos',
    'pedidos?email=alguem@exemplo.com': '/pedidos',
    '/usuarios/@me': '/usuarios/@me',
    'api/usuarios/fulano@exemplo.com/pedidos': '/api/usuarios/fulano@exemplo.com/pedidos',
    '{{base}}:8080/ws/login': '/ws/login',
    '{{host}}:{{port}}/ws/login': '/ws/login',
    '{{base}}:8080?x=1': '/',
    '{{base}}:id/x': '/:id/x',
    'intranet.corp:8443/ws/login': '/ws/login',
    'localhost:3000/ws/login#x': '/ws/login',
    'localhost:{{port}}/ws/login': '/ws/login',
    'localhost/ws': '/ws',
    '[::1]:8080/ws/login': '/ws/login',
    'api.exemplo.com': '/',
    'pedidos/1': '/pedidos/1',
    ':id/x': '/:id/x',
  }
  for (const [url, quer] of Object.entries(casos)) assert.equal(caminhoDaURL(url), quer, url)
})

test('mesmaRota casa variável com variável, seja qual for a grafia, e literal com literal', () => {
  assert.ok(mesmaRota('/produtos/{{id}}', '/produtos/:produtoId'))
  assert.ok(mesmaRota('/produtos/', '/produtos'))
  assert.ok(mesmaRota('produtos/{{id}}/fotos', '/produtos/{{x}}/fotos'))
  assert.ok(!mesmaRota('/produtos/{{id}}', '/produtos/42'), 'variável não é literal')
  assert.ok(!mesmaRota('/produtos/{{id}}', '/produtos'))
  assert.ok(!mesmaRota('/produtos', '/pedidos'))
})

test('o erro do código vira marca no editor só quando tem linha', () => {
  assert.deepEqual(marcaDoErro({ line: 3, column: 7, message: 'x' }), { line: 3, column: 7, message: 'x' })
  assert.deepEqual(marcaDoErro({ line: 3, column: 0, message: 'x' }), { line: 3, column: undefined, message: 'x' })
  assert.equal(marcaDoErro({ line: 0, column: 0, message: 'x' }), null)
  assert.equal(marcaDoErro(null), null)
})

test('tituloDoErro dá o tipo e a posição no idioma, e não confia no kind que chega', () => {
  const pt = textosDe('pt-BR')
  assert.equal(tituloDoErro(pt, { kind: 'syntax', message: '', line: 3, column: 7 }), 'Erro de sintaxe — linha 3, coluna 7')
  assert.equal(tituloDoErro(pt, { kind: 'timeout', message: '', line: 0, column: 0 }), 'Tempo esgotado')
  assert.equal(tituloDoErro(textosDe('en'), { kind: 'runtime', message: '', line: 2, column: 0 }), 'Runtime error — line 2')
  assert.equal(tituloDoErro(pt, { kind: 'constructor', message: '', line: 0, column: 0 }), 'Erro')
  assert.equal(tituloDoErro(pt, { kind: 'toString', message: '', line: 0, column: 0 }), 'Erro')
})

test('mesclar uma chave "__proto__" proposta a guarda como chave, e o JSON a leva', () => {
  const m = mesclarEstadoInicial('{"a":1}', '{"__proto__":{"x":1},"b":2}')
  assert.deepEqual(m.novas, ['__proto__', 'b'])
  const lido = JSON.parse(m.texto)
  assert.ok(Object.hasOwn(lido, '__proto__'), 'a chave entrou no texto')
  assert.deepEqual(lido.b, 2)
  assert.equal(({} as Record<string, unknown>).x, undefined, 'nenhum protótipo mudou')
})

test('cortarParaATela devolve o começo do texto grande e diz que cortou', () => {
  assert.deepEqual(cortarParaATela('abc', 5), { texto: 'abc', cortado: false })
  assert.deepEqual(cortarParaATela('abcdef', 4), { texto: 'abcd', cortado: true })
  const grande = 'x'.repeat((256 << 10) + 1)
  const r = cortarParaATela(grande)
  assert.equal(r.texto.length, 256 << 10)
  assert.ok(r.cortado)
})

// --- respostas em fluxo (SSE) e WebSocket ---

test('tipoPeloCodigo: ctx.websocket( pede WebSocket, ctx.sse( pede SSE, o resto HTTP', () => {
  assert.equal(tipoPeloCodigo("function handle(req, ctx) { return ctx.websocket((ws) => {}) }"), 'websocket')
  assert.equal(tipoPeloCodigo('function handle(req, ctx) { return ctx.sse((s) => {}) }'), 'sse')
  assert.equal(tipoPeloCodigo('return ctx . sse (fn)'), 'sse', 'com espaços')
  assert.equal(tipoPeloCodigo('ctx.sse(a); ctx.websocket(b)'), 'websocket', 'os dois: o aperto de mão manda')
  assert.equal(tipoPeloCodigo('function handle() { return { body: "ctx.ssex" } }'), 'http')
  assert.equal(tipoPeloCodigo(MANIPULADOR_INICIAL), 'http')
})

test('comHeadersDoTipo põe os headers do aperto de mão ou do SSE, sem trocar o que a pessoa escreveu', () => {
  const pedido = pedidoDeTeste({ method: 'GET', path: '/eco', query: '', headers: 'accept: application/json', body: '' })
  assert.deepEqual(comHeadersDoTipo(pedido, 'sse').headers, [['accept', 'application/json']], 'o Accept dela vale')
  const ws = comHeadersDoTipo({ ...pedido, headers: [] }, 'websocket')
  assert.deepEqual(ws.headers, [
    ['Upgrade', 'websocket'],
    ['Connection', 'Upgrade'],
    ['Sec-WebSocket-Version', '13'],
    ['Sec-WebSocket-Key', 'dGhlIHNhbXBsZSBub25jZQ=='],
  ])
  assert.deepEqual(comHeadersDoTipo({ ...pedido, headers: [] }, 'sse').headers, [['Accept', 'text/event-stream']])
  assert.equal(comHeadersDoTipo(pedido, 'http'), pedido, 'HTTP não muda nada')
})

test('entradasDoWebSocket: uma por linha, 500 ms entre elas, @ms fixa o instante, o fim do tempo corta', () => {
  assert.deepEqual(entradasDoWebSocket('oi\n\n@2000 {"tipo":"ping"}\ntchau', false, 10_000), {
    inputs: [
      { atMs: 500, text: 'oi' },
      { atMs: 2000, text: '{"tipo":"ping"}' },
      { atMs: 2500, text: 'tchau' },
    ],
    foraDoTempo: 0,
  })
  // Fechar no fim: meio segundo depois da última, sem passar do horizonte.
  assert.deepEqual(entradasDoWebSocket('a', true, 10_000).inputs, [
    { atMs: 500, text: 'a' },
    { atMs: 1000, close: 1000 },
  ])
  assert.deepEqual(entradasDoWebSocket('', true, 10_000).inputs, [{ atMs: 500, close: 1000 }])
  const cortado = entradasDoWebSocket('a\n@4900 b\nc\n@9000 d', true, 5_000)
  assert.deepEqual(cortado.inputs, [
    { atMs: 500, text: 'a' },
    { atMs: 4900, text: 'b' },
    { atMs: 5000, close: 1000 },
  ])
  assert.equal(cortado.foraDoTempo, 2)
  // Espaços e quebras do Windows ficam como estão no texto; "@" sem número é texto.
  assert.deepEqual(entradasDoWebSocket('  oi  \r\n@email', false, 10_000).inputs, [
    { atMs: 500, text: '  oi  ' },
    { atMs: 1000, text: '@email' },
  ])
})

test('roteiroDoTeste: nada no HTTP; no SSE só o tempo; no WebSocket as mensagens', () => {
  const entradas = entradasDoWebSocket('oi', false, 30_000)
  assert.equal(roteiroDoTeste('http', 10_000, entradas), undefined)
  assert.deepEqual(roteiroDoTeste('sse', 5_000, entradas), { inputs: [], horizonMs: 5_000 })
  assert.deepEqual(roteiroDoTeste('websocket', 30_000, entradas), { inputs: [{ atMs: 500, text: 'oi' }], horizonMs: 30_000 })
})

test('tela-3: um HTTP cujo código arma temporizador manda o tempo simulado escolhido', () => {
  assert.equal(usaTemporizador('await new Promise((r) => setTimeout(r, 15000))'), true)
  assert.equal(usaTemporizador('const t = setInterval (f, 10)'), true)
  assert.equal(usaTemporizador('function handle() { return { body: "setTimeoutless" } }'), false)
  assert.equal(usaTemporizador('meuSetTimeout(f)'), false)
  assert.deepEqual(roteiroDoTeste('http', 30_000, undefined, true), { inputs: [], horizonMs: 30_000 })
  assert.equal(roteiroDoTeste('http', 30_000, undefined, false), undefined)
})

test('tela-5: quemFechou pelo roteiro mandado: o fechamento do cliente, ou o mock', () => {
  const base: MockTryResult = { response: null, error: null, logs: [], durationMs: 1000, type: 'websocket', close: { code: 1000 }, end: 'closed', simulated: true }
  const roteiro = { inputs: [{ atMs: 500, text: 'oi' }, { atMs: 1000, close: 1000 }], horizonMs: 10_000 }
  assert.equal(quemFechou(base, roteiro), 'cliente')
  assert.equal(quemFechou({ ...base, durationMs: 800 }, roteiro), 'mock', 'antes do fechamento do cliente')
  assert.equal(quemFechou({ ...base, close: { code: 4000 } }, roteiro), 'mock', 'outro código')
  assert.equal(quemFechou({ ...base, close: { code: 1000, reason: 'fim' } }, roteiro), 'mock', 'o cliente simulado não manda motivo')
  assert.equal(quemFechou(base, { inputs: [{ atMs: 500, text: 'oi' }] }), 'mock', 'sem fechamento no roteiro')
  assert.equal(quemFechou(base, null), 'mock', 'sem roteiro nenhum')
  assert.equal(quemFechou(base), null, 'sem saber o que foi mandado')
  // No SSE o servidor não manda close: vale o instante.
  const sse: MockTryResult = { ...base, type: 'sse', close: undefined }
  assert.equal(quemFechou(sse, { inputs: [{ atMs: 1000, close: 1000 }] }), 'cliente')
  assert.equal(quemFechou(sse, { inputs: [] }), 'mock')
})

test('quemFechou: o closedBy do servidor vale mais que a dedução pelo roteiro', () => {
  const base: MockTryResult = { response: null, error: null, logs: [], durationMs: 1000, type: 'websocket', close: { code: 1000 }, end: 'closed', simulated: true }
  const roteiro = { inputs: [{ atMs: 1000, close: 1000 }], horizonMs: 10_000 }
  // Pela dedução seria o cliente (mesmo instante, mesmo código, sem motivo); o servidor diz que foi o mock.
  assert.equal(quemFechou({ ...base, closedBy: 'mock' }, roteiro), 'mock')
  // Sem o roteiro à mão, a dedução não diria nada; com o campo, diz.
  assert.equal(quemFechou({ ...base, closedBy: 'client' }), 'cliente')
  assert.equal(quemFechou({ ...base, closedBy: 'client', close: { code: 1000, reason: 'x' } }, null), 'cliente')
})

test('requisicaoDoTesteDoMock ("Salvar e abrir requisição"): ws:// para o WebSocket, Accept no SSE, o header do mock sempre', () => {
  const ws = requisicaoDoTesteDoMock({ name: 'Eco', kind: 'code', code: 'return ctx.websocket((ws) => {})' }, 'http://127.0.0.1:8081/', '/eco')
  assert.deepEqual(ws, { url: 'ws://127.0.0.1:8081/eco', headers: [['X-Resqui-Mock', 'Eco']] })
  const wss = requisicaoDoTesteDoMock({ name: '', kind: 'code', code: 'ctx.websocket(f)' }, 'https://exemplo.local', '/eco')
  assert.deepEqual(wss, { url: 'wss://exemplo.local/eco', headers: [] })
  const sse = requisicaoDoTesteDoMock({ name: 'Relógio', kind: 'code', code: 'return ctx.sse((s) => {})' }, 'http://127.0.0.1:8081', '/relogio')
  assert.deepEqual(sse, {
    url: 'http://127.0.0.1:8081/relogio',
    headers: [
      ['X-Resqui-Mock', 'Relógio'],
      ['Accept', 'text/event-stream'],
    ],
  })
  // Um mock de resposta fixa com o código que sobrou do outro tipo não vira WebSocket.
  const fixo = requisicaoDoTesteDoMock({ name: 'F', kind: '', code: 'ctx.websocket(f)' }, 'http://127.0.0.1:8081', '/f')
  assert.equal(fixo.url, 'http://127.0.0.1:8081/f')
})

test('outroMockNaFrente: outro ligado na mesma rota antes deste, na ordem da lista', () => {
  const m = (campos: Partial<Mock>): Mock =>
    ({ id: 'x', collectionId: 'c1', name: '', method: 'GET', path: '/eventos', status: 200, headers: [], enabled: true, position: 0, createdAt: '', updatedAt: '', ...campos }) as Mock
  const lista = [m({ id: 'a', path: '/eventos/{{id}}' }), m({ id: 'b', path: '/eventos/:x' }), m({ id: 'c', path: '/outra' })]
  assert.equal(outroMockNaFrente(lista, lista[0]), false, 'o primeiro da rota')
  assert.equal(outroMockNaFrente(lista, lista[1]), true, 'variável casa com variável')
  assert.equal(outroMockNaFrente(lista, lista[2]), false)
  assert.equal(outroMockNaFrente(lista, m({ id: '', path: '/eventos/{{n}}' })), true, 'o novo entra no fim')
  assert.equal(outroMockNaFrente(lista, m({ id: '', path: '/eventos/1' })), false, 'literal não casa com variável')
  assert.equal(outroMockNaFrente(lista, m({ id: 'z', method: 'POST', path: '/eventos/{{id}}' })), false, 'outro método')
  assert.equal(outroMockNaFrente([m({ id: 'a', enabled: false }), m({ id: 'b' })], m({ id: 'b' })), false, 'o desligado não responde')
  assert.equal(outroMockNaFrente([m({ id: 'a', collectionId: 'c2' }), m({ id: 'b' })], m({ id: 'b' })), false, 'outra coleção')
})

test('resumoDaTranscricao e situacaoDoTeste: o tipo, quantos, como acabou e o tempo simulado', () => {
  const t = textosDe('pt-BR')
  const sse: MockTryResult = {
    response: null,
    error: null,
    logs: [],
    durationMs: 10_000,
    type: 'sse',
    events: [{ index: 1, data: 'x', elapsedMs: 1000 }],
    end: 'horizon',
    simulated: true,
  }
  assert.equal(resumoDaTranscricao(t, sse), 'SSE · 1 evento · fim do tempo simulado')
  assert.equal(situacaoDoTeste(t, sse), 'Resultado · SSE · 1 evento · fim do tempo simulado · 10 s de tempo simulado')
  assert.equal(resumoDaTranscricao(t, { ...sse, end: undefined }), 'SSE · 1 evento', 'sem o fim, sem separador solto')
  const ws: MockTryResult = { ...sse, type: 'websocket', events: undefined, messages: [], end: 'limit' }
  assert.equal(resumoDaTranscricao(textosDe('en'), ws), 'WebSocket · 0 messages · cut at the test limit')
  // Um HTTP com resposta não tem resumo (o status diz); sem resposta nem erro,
  // indica que o handle não respondeu.
  const resposta = { status: 200, headers: [], body: '', bodyTruncated: false, delayMs: 0 }
  assert.equal(resumoDaTranscricao(t, { ...sse, type: 'http', response: resposta }), '')
  assert.equal(resumoDaTranscricao(t, { ...sse, type: undefined, response: resposta }), '', 'servidor antigo: HTTP')
  assert.equal(resumoDaTranscricao(t, { ...sse, type: 'http' }, null), 'O mock não respondeu em 10 s. Aumente o “Tempo simulado”.')
  // Essa frase já diz o tempo: ele não aparece de novo ao lado dela.
  assert.equal(tempoDoTeste(t, { ...sse, type: 'http' }, null), null)
  assert.equal(
    situacaoDoTeste(t, { ...sse, type: 'http' }, null),
    'Resultado · O mock não respondeu em 10 s. Aumente o “Tempo simulado”.',
  )
  // Nos outros fins o tempo continua: o resumo não o diz.
  assert.equal(tempoDoTeste(t, sse, null), '10 s de tempo simulado')
  assert.equal(tempoDoTeste(t, ws, null), '10 s de tempo simulado')
  assert.equal(tempoDoTeste(t, { ...sse, type: 'http', response: resposta }, null), '10 s de tempo simulado')
  assert.equal(
    situacaoDoTeste(t, { ...sse, type: 'http', end: 'idle', durationMs: 0 }, null),
    'Resultado · O mock não respondeu · nada pendente · < 1 ms de tempo simulado',
  )
})

test('o motor de contêiner: o nome, cada motivo nos três idiomas e onde o teste rodou', () => {
  const motivos = ['no-engine', 'engine-down', 'permission', 'remote', 'os', 'arch', 'artifact', 'isolation-check', 'engine-slow', 'engine-error']
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    const t = textosDe(idioma)
    assert.equal(nomeDoMotor(t, 'docker'), 'Docker')
    assert.equal(nomeDoMotor(t, 'podman'), 'Podman')
    assert.equal(nomeDoMotor(t, undefined), t.fluxos.servidorMock.isolamento.motorDesconhecido)
    for (const reason of motivos) {
      const frase = motivoDoIsolamento(t, { engine: 'docker', reason, detail: 'DADO' })
      assert.ok(frase.trim().length > 0, `${idioma} ${reason}`)
      if (['remote', 'arch', 'isolation-check', 'engine-error'].includes(reason)) {
        assert.ok(frase.includes('DADO'), `${idioma} ${reason}: o dado cru entra`)
      }
    }
    assert.equal(
      motivoDoIsolamento(t, { engine: 'docker', reason: 'algo-novo' }),
      t.fluxos.servidorMock.isolamento.motivoDesconhecido('Docker'),
      `${idioma}: motivo de um servidor mais novo`,
    )
    assert.equal(ondeORodou(t, { sandbox: 'seatbelt' }), t.fluxos.testeDeMock.rodouEmProcesso)
    assert.equal(ondeORodou(t, { sandbox: 'process' }), t.fluxos.testeDeMock.rodouEmProcesso)
    assert.equal(ondeORodou(t, { sandbox: 'unavailable' }), t.fluxos.testeDeMock.rodouEmProcesso)
    assert.equal(ondeORodou(t, { sandbox: 'container' }), null)
    assert.equal(ondeORodou(t, {}), null)
    // O código que nem rodou não rodou em lugar nenhum, nem levou tempo.
    const naoRodou: MockTryResult = {
      response: null,
      error: { kind: 'unavailable', message: 'parado', line: 0, column: 0 },
      logs: [],
      state: '',
      durationMs: 0,
      sandbox: 'process',
    }
    assert.equal(ondeORodou(t, naoRodou), null)
    assert.equal(tempoDoTeste(t, naoRodou), null)
    assert.equal(situacaoDoTeste(t, naoRodou), `${t.fluxos.testeDeMock.resultado} · ${t.fluxos.testeDeMock.erros.unavailable}`)
  }
})
