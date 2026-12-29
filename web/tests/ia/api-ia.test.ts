// O cliente das rotas da IA e do mock com código: o que vai em cada corpo, a
// leitura dos erros pelo `kind`, e a leitura dos eventos da geração em fluxo
// (status, result, error), com cancelar e conexão cortada. Nenhum teste fala
// com servidor de verdade: o fetch é trocado por um que responde o que o teste
// manda.
import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { ApiError } from '../../src/lib/api.ts'
import {
  ErroDaIA,
  apiIA,
  apiMockCodigo,
  erroDoCorpo,
  eventoDaGeracao,
  gerarMocks,
  lerGeracao,
} from '../../src/lib/api-ia.ts'
import { definirIdioma, textosDe } from '../../src/i18n/index.ts'
import { escolhaInicial, pedidoDeGeracao } from '../../src/lib/geracao.ts'
import type { MockGenerationRequest, MockGenerationStatus } from '../../src/lib/ia-types.ts'

const fetchOriginal = globalThis.fetch
afterEach(() => {
  globalThis.fetch = fetchOriginal
  definirIdioma('pt-BR')
})

type Pedido = { url: string; init: RequestInit }

/** Troca o fetch por um que grava o pedido e responde o que o teste mandar. */
function servidor(resposta: (p: Pedido) => Response | Promise<Response>) {
  const pedidos: Pedido[] = []
  globalThis.fetch = (async (url: string, init: RequestInit = {}) => {
    const p = { url, init }
    pedidos.push(p)
    return resposta(p)
  }) as typeof fetch
  return pedidos
}

const json = (corpo: unknown, status = 200) =>
  new Response(JSON.stringify(corpo), { status, headers: { 'Content-Type': 'application/json' } })

/** Uma resposta SSE cujo corpo chega nos pedaços dados, e pode falhar no fim. */
function fluxo(pedacos: string[], falha?: unknown): Response {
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
    { headers: { 'Content-Type': 'text/event-stream' } },
  )
}

const bloco = (nome: string, dados: unknown) => `event: ${nome}\ndata: ${JSON.stringify(dados)}\n\n`

const resultadoDoServidor = {
  mocks: [
    {
      target: 'T1',
      method: 'GET',
      path: '/produtos/{{id}}',
      name: 'Busca produto',
      code: 'function handle(req) { return { body: req.params.id } }',
      replaces: '',
      error: null,
    },
  ],
  state: '{"produtos":[]}',
  notes: 'nota',
  warnings: ['aviso'],
  output: '{"mocks":[]}',
  model: 'claude-opus-5-5',
  usage: { inputTokens: 1, outputTokens: 2, cacheReadTokens: 3, cacheCreationTokens: 4 },
  durationMs: 99,
}

const pedido: MockGenerationRequest = {
  prompt: 'CRUD',
  requestIds: ['r1'],
  mockIds: [],
  includeExampleBodies: true,
  includeRequestBodies: false,
  includeLastResponses: true,
  language: 'pt-BR',
  turns: [],
}

// --- rotas de configuração ---

test('a chave vai só no PUT /api/ai/key, como {apiKey}, e nada mais', async () => {
  const pedidos = servidor(() =>
    json({ credential: { source: 'saved', hint: '…abcd' }, model: 'm', effort: 'medium', testEndpoint: false }),
  )
  const status = await apiIA.saveKey('chave-inventada-no-teste-0000abcd')
  assert.equal(pedidos[0].url, '/api/ai/key')
  assert.equal(pedidos[0].init.method, 'PUT')
  assert.deepEqual(JSON.parse(String(pedidos[0].init.body)), { apiKey: 'chave-inventada-no-teste-0000abcd' })
  assert.equal(status.credential.hint, '…abcd')
})

test('as rotas da IA: GET, PUT parcial, DELETE da chave, modelos e teste sem corpo', async () => {
  const pedidos = servidor(() => json({ ok: true }))
  await apiIA.get()
  await apiIA.update({ effort: 'high' })
  await apiIA.deleteKey()
  await apiIA.models()
  await apiIA.test()
  assert.deepEqual(
    pedidos.map((p) => `${p.init.method ?? 'GET'} ${p.url}`),
    ['GET /api/ai', 'PUT /api/ai', 'DELETE /api/ai/key', 'GET /api/ai/models', 'POST /api/ai/test'],
  )
  assert.deepEqual(JSON.parse(String(pedidos[1].init.body)), { effort: 'high' }, 'campo ausente não vai')
  assert.equal(pedidos[2].init.body, undefined)
  assert.equal(pedidos[4].init.body, undefined)
})

test('mudar a configuração da IA avisa quem a mostra: provedor, modelo, chave salva e removida; ler, testar e falhar, não', async () => {
  servidor(() => json({}))
  let avisos = 0
  const parar = apiIA.aoMudar(() => avisos++)
  try {
    await apiIA.get()
    await apiIA.models(true)
    await apiIA.test()
    assert.equal(avisos, 0)
    await apiIA.update({ provider: 'ollama', model: 'qwen3' })
    assert.equal(avisos, 1)
    await apiIA.saveKey('chave-inventada-no-teste-0000abcd', 'openai')
    assert.equal(avisos, 2)
    await apiIA.deleteKey('openai')
    assert.equal(avisos, 3)
    servidor(() => json({ error: 'modelo inválido', kind: '' }, 400))
    await assert.rejects(apiIA.update({ model: 'x' }))
    assert.equal(avisos, 3, 'o que o servidor recusou não mudou nada')
  } finally {
    parar()
  }
  servidor(() => json({}))
  await apiIA.update({ effort: 'high' })
  assert.equal(avisos, 3, 'depois de parar, nada')
})

test('a lista de modelos só pede a da conta com um clique: sem parâmetro não há live=1 (C1)', async () => {
  const pedidos = servidor(() => json({ models: [], live: false }))
  await apiIA.models()
  await apiIA.models(true)
  assert.deepEqual(
    pedidos.map((p) => `${p.init.method ?? 'GET'} ${p.url}`),
    ['GET /api/ai/models', 'GET /api/ai/models?live=1'],
  )
})

test('as rotas do mock com código, com o id da coleção escapado', async () => {
  const pedidos = servidor(() => json({ running: false, state: '{}', bytes: 2 }))
  await apiMockCodigo.state('c/1')
  await apiMockCodigo.resetState('c1')
  await apiMockCodigo.try('c1', {
    code: 'x',
    path: '/a',
    request: { method: 'GET', path: '/a', query: '', headers: [], body: '' },
  })
  assert.deepEqual(
    pedidos.map((p) => `${p.init.method ?? 'GET'} ${p.url}`),
    [
      'GET /api/collections/c%2F1/mock/state',
      'POST /api/collections/c1/mock/state/reset',
      'POST /api/collections/c1/mocks/try',
    ],
  )
  assert.deepEqual(Object.keys(JSON.parse(String(pedidos[2].init.body))).sort(), ['code', 'path', 'request'])
})

test('o erro da IA traz a mensagem do servidor e o kind', async () => {
  servidor(() => json({ error: 'nenhuma credencial configurada', kind: 'no-credential' }, 409))
  await assert.rejects(apiIA.test(), (err: unknown) => {
    assert.ok(err instanceof ErroDaIA)
    assert.ok(err instanceof ApiError, 'continua sendo um ApiError para quem só lê a mensagem')
    assert.equal(err.message, 'nenhuma credencial configurada')
    assert.equal(err.kind, 'no-credential')
    assert.equal(err.status, 409)
    return true
  })
})

test('erroDoCorpo: sem corpo JSON, a mensagem genérica com o status; 401 é acesso negado', () => {
  const generico = erroDoCorpo(502, null)
  assert.equal(generico.kind, '')
  assert.equal(generico.message, textosDe('pt-BR').nucleo.conexao.falhaNaRequisicao(502))
  assert.equal(erroDoCorpo(401, { error: 'x', kind: 'auth' }).message, textosDe('pt-BR').nucleo.conexao.acessoNegado)
  assert.equal(erroDoCorpo(400, { error: 42, kind: ['x'] }).kind, '', 'campo de tipo errado não passa')
})

// --- eventos da geração ---

test('eventoDaGeracao lê status, result e error; outro nome é ignorado', () => {
  assert.deepEqual(eventoDaGeracao('status', '{"stage":"writing","chars":120}'), {
    tipo: 'status',
    status: { stage: 'writing', chars: 120 },
  })
  assert.deepEqual(eventoDaGeracao('status', '{"stage":"outra","chars":-5}'), {
    tipo: 'status',
    status: { stage: 'sending', chars: 0 },
  })
  assert.deepEqual(eventoDaGeracao('error', '{"error":"sem crédito","kind":"billing"}'), {
    tipo: 'error',
    erro: { error: 'sem crédito', kind: 'billing' },
  })
  assert.equal(eventoDaGeracao('ping', '{}'), null)
  assert.equal(eventoDaGeracao('', '{}'), null)
})

test('eventoDaGeracao recusa JSON que não se lê, no idioma em vigor', () => {
  definirIdioma('en')
  assert.throws(
    () => eventoDaGeracao('result', '{cortado'),
    (err: unknown) => err instanceof ApiError && err.message === textosDe('en').ia.geracao.eventoIlegivel,
  )
  assert.throws(() => eventoDaGeracao('status', '[1]'), ApiError)
})

test('o resultado chega com toda lista presente, mesmo quando o servidor omite', () => {
  const e = eventoDaGeracao('result', '{"mocks":[{"target":"T1","code":"c","error":{"message":"m","line":2}}]}')
  assert.ok(e && e.tipo === 'result')
  assert.deepEqual(e.resultado.warnings, [])
  assert.equal(e.resultado.state, '')
  assert.deepEqual(e.resultado.usage, { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheCreationTokens: 0 })
  assert.deepEqual(e.resultado.mocks[0].error, { message: 'm', line: 2, column: 0 })
  assert.equal(e.resultado.mocks[0].replaces, '')
})

test('lerGeracao entrega cada status e termina no result, mesmo com o evento partido em pedaços', async () => {
  const vistos: MockGenerationStatus[] = []
  const texto = bloco('status', { stage: 'sending', chars: 0 }) + bloco('status', { stage: 'thinking', chars: 0 }) +
    bloco('status', { stage: 'writing', chars: 40 }) + bloco('result', resultadoDoServidor)
  // Pedaços de 7 bytes: linhas e eventos chegam partidos.
  const pedacos = texto.match(/[\s\S]{1,7}/g) ?? []
  const fim = await lerGeracao(fluxo(pedacos), { onStatus: (s) => vistos.push(s) })
  assert.deepEqual(
    vistos.map((s) => s.stage),
    ['sending', 'thinking', 'writing'],
  )
  assert.equal(fim.tipo, 'resultado')
  assert.ok(fim.tipo === 'resultado')
  assert.deepEqual(fim.resultado, resultadoDoServidor)
})

test('lerGeracao: o evento error encerra com a mensagem e o kind; o que vem depois é ignorado', async () => {
  const vistos: MockGenerationStatus[] = []
  const fim = await lerGeracao(
    fluxo([
      bloco('error', { error: 'o modelo recusou', kind: 'refusal' }),
      bloco('status', { stage: 'writing', chars: 1 }),
      bloco('result', resultadoDoServidor),
    ]),
    { onStatus: (s) => vistos.push(s) },
  )
  assert.deepEqual(fim, { tipo: 'erro', mensagem: 'o modelo recusou', kind: 'refusal' })
  assert.deepEqual(vistos, [])
})

test('lerGeracao: a conexão que acaba sem result nem error é cortada; abortar é cancelar', async () => {
  const cortada = await lerGeracao(fluxo([bloco('status', { stage: 'thinking', chars: 0 })]), { onStatus: () => {} })
  assert.deepEqual(cortada, { tipo: 'cortada' })

  const abortada = await lerGeracao(
    fluxo([bloco('status', { stage: 'thinking', chars: 0 })], new DOMException('parou', 'AbortError')),
    { onStatus: () => {} },
  )
  assert.deepEqual(abortada, { tipo: 'cancelada' })

  // Um JSON cortado no meio quando a conexão cai não é meio resultado.
  const meio = await lerGeracao(fluxo(['event: result\ndata: {"mocks":[']), { onStatus: () => {} })
  assert.deepEqual(meio, { tipo: 'cortada' })
})

test('gerarMocks manda o pedido como JSON, com Accept de fluxo e o idioma da interface', async () => {
  definirIdioma('es')
  const pedidos = servidor(() => fluxo([bloco('result', resultadoDoServidor)]))
  const fim = await gerarMocks('c1', pedido, { onStatus: () => {} })
  assert.equal(fim.tipo, 'resultado')
  assert.equal(pedidos[0].url, '/api/collections/c1/mocks/generate')
  assert.equal(pedidos[0].init.method, 'POST')
  assert.deepEqual(JSON.parse(String(pedidos[0].init.body)), pedido)
  const headers = pedidos[0].init.headers as Record<string, string>
  assert.equal(headers.Accept, 'text/event-stream')
  assert.equal(headers['Accept-Language'], 'es')
})

test('gerarMocks: o erro antes do fluxo sobe como ErroDaIA, com o kind (busy, no-credential)', async () => {
  for (const [status, kind] of [
    [429, 'busy'],
    [409, 'no-credential'],
    [403, ''],
  ] as const) {
    servidor(() => json({ error: `erro ${status}`, ...(kind ? { kind } : {}) }, status))
    await assert.rejects(gerarMocks('c1', pedido, { onStatus: () => {} }), (err: unknown) => {
      assert.ok(err instanceof ErroDaIA)
      assert.equal(err.kind, kind)
      assert.equal(err.message, `erro ${status}`)
      return true
    })
  }
})

test('gerarMocks: resposta 200 que não é fluxo é erro, e cancelar antes da resposta é cancelada', async () => {
  servidor(() => json({ ok: true }))
  await assert.rejects(gerarMocks('c1', pedido, { onStatus: () => {} }), ErroDaIA)

  const controle = new AbortController()
  servidor(({ init }) => {
    controle.abort()
    if (init.signal?.aborted) throw new DOMException('parou', 'AbortError')
    return fluxo([])
  })
  assert.deepEqual(await gerarMocks('c1', pedido, { onStatus: () => {}, signal: controle.signal }), {
    tipo: 'cancelada',
  })
})

test('a prévia é um POST com o mesmo corpo da geração, e não abre fluxo', async () => {
  const previa = { context: 'bloco', bytes: 5, targets: [], warnings: [] }
  const pedidos = servidor(() => json(previa))
  assert.deepEqual(await apiIA.preview('c1', pedido), previa)
  assert.equal(pedidos[0].url, '/api/collections/c1/mocks/generate/preview')
  assert.deepEqual(JSON.parse(String(pedidos[0].init.body)), pedido)
})

test('C4: a prévia e a geração levam includeLastResponses — ligado por padrão, falso quando a pessoa desliga', async () => {
  const previa = { context: 'bloco', bytes: 5, targets: [], warnings: [] }
  const pedidos = servidor((p) => (p.url.endsWith('/preview') ? json(previa) : fluxo([bloco('result', resultadoDoServidor)])))
  const padrao = escolhaInicial({ requestIds: ['r1'] })
  const desligada = { ...padrao, includeLastResponses: false }
  await apiIA.preview('c1', pedidoDeGeracao(padrao, 'CRUD', [], 'pt-BR'))
  await gerarMocks('c1', pedidoDeGeracao(padrao, 'CRUD', [], 'pt-BR'), { onStatus: () => {} })
  await apiIA.preview('c1', pedidoDeGeracao(desligada, 'CRUD', [], 'pt-BR'))
  await gerarMocks('c1', pedidoDeGeracao(desligada, 'CRUD', [], 'pt-BR'), { onStatus: () => {} })
  const enviados = pedidos.map((p) => JSON.parse(String(p.init.body)) as MockGenerationRequest)
  // O campo vai sempre, com o nome que o servidor lê (ele recusa campo
  // desconhecido): a prévia e a geração são o mesmo corpo.
  assert.deepEqual(
    enviados.map((c) => c.includeLastResponses),
    [true, true, false, false],
  )
  assert.deepEqual(enviados[0], enviados[1], 'prévia e geração, o mesmo corpo')
  // Desligar a última resposta não mexe no corpo dos exemplos: são duas opções.
  assert.equal(enviados[2].includeExampleBodies, true)
})

// O 409 de estado ilegível inclui o isolamento para a aba Mock exibi-lo
// mesmo sem leitura válida do estado.
test('erroDoCorpo guarda o isolamento do 409 do estado; campo de outro tipo não passa', () => {
  assert.equal(erroDoCorpo(409, { error: 'o estado atual não pôde ser escrito em JSON', sandbox: 'seatbelt' }).sandbox, 'seatbelt')
  assert.equal(erroDoCorpo(409, { error: 'x' }).sandbox, undefined)
  assert.equal(erroDoCorpo(409, { error: 'x', sandbox: 7 }).sandbox, undefined)
})

test('sb-I: o Testar manda o roteiro do cliente simulado só quando há um', async () => {
  const pedidos = servidor(() => json({ response: null, error: null, logs: [], durationMs: 0, type: 'websocket' }))
  await apiMockCodigo.try('c1', {
    code: 'x',
    path: '/a',
    request: { method: 'GET', path: '/a', query: '', headers: [], body: '' },
    stream: { inputs: [{ atMs: 500, text: 'oi' }, { atMs: 1000, close: 1000 }], horizonMs: 5000 },
  })
  assert.deepEqual(JSON.parse(String(pedidos[0].init.body)).stream, {
    inputs: [
      { atMs: 500, text: 'oi' },
      { atMs: 1000, close: 1000 },
    ],
    horizonMs: 5000,
  })
})
