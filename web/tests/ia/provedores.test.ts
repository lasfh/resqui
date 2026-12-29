// Provedores de IA fora da tela: cliente HTTP, etapa `waiting`, erros
// `context`/`changed`, destino da geração e contas da aba (fetch simulado).
import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { ErroDaIA, apiIA, erroDoCorpo, eventoDaGeracao, gerarMocks } from '../../src/lib/api-ia.ts'
import {
  ENDERECOS_PADRAO,
  NOMES_DOS_PROVEDORES,
  ROTULOS_DOS_PROVEDORES,
  estadoDoProvedor,
  estadoDoServidor,
  modelosParaEscolha,
  resumoDoProvedor,
} from '../../src/lib/ia-config.ts'
import {
  ESTADO_INICIAL_DA_GERACAO,
  configuracaoProntaParaGerar,
  destinoDoStatus,
  escolhaInicial,
  esperaLonga,
  pedidoDeGeracao,
  reduzirGeracao,
  saidaDoErro,
} from '../../src/lib/geracao.ts'
import { PROVEDORES, ehLocal, provedorDe } from '../../src/lib/ia-types.ts'
import type { AIModelList, AIProviderStatus, AIStatus } from '../../src/lib/ia-types.ts'

const fetchOriginal = globalThis.fetch
afterEach(() => {
  globalThis.fetch = fetchOriginal
})

type Pedido = { url: string; init: RequestInit }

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

const linha = (p: Pedido) => `${p.init.method ?? 'GET'} ${p.url}`

/** Status de GET /api/ai com o provedor ativo e os quatro configuráveis. */
function statusDe(provider: AIStatus['provider'], campos: Partial<AIStatus> = {}): AIStatus {
  const resumos: AIProviderStatus[] = [
    {
      id: 'anthropic',
      model: 'claude-opus-5-5',
      effort: 'medium',
      endpoint: 'api.anthropic.com',
      destination: 'internet',
      effortSupported: true,
      local: false,
      testEndpoint: false,
      keyAllowed: true,
      keyRequired: true,
      credential: { source: 'saved', hint: '…abcd' },
    },
    {
      id: 'openai',
      model: 'gpt-6.2-sol',
      effort: 'medium',
      endpoint: 'api.openai.com',
      destination: 'internet',
      effortSupported: true,
      local: false,
      testEndpoint: false,
      keyAllowed: true,
      keyRequired: true,
      credential: { source: 'none', detail: 'nenhuma chave da OpenAI' },
    },
    {
      id: 'lmstudio',
      model: 'google/gemma-4-e2b',
      effort: '',
      baseURL: 'http://127.0.0.1:1234',
      endpoint: 'http://127.0.0.1:1234',
      destination: 'this-machine',
      effortSupported: false,
      local: true,
      testEndpoint: false,
      keyAllowed: true,
      keyRequired: false,
      credential: { source: 'not-needed' },
    },
    {
      id: 'ollama',
      model: '',
      effort: '',
      baseURL: 'http://127.0.0.1:11434',
      endpoint: 'http://127.0.0.1:11434',
      destination: 'this-machine',
      effortSupported: false,
      local: true,
      testEndpoint: false,
      keyAllowed: false,
      keyRequired: false,
      credential: { source: 'not-needed' },
    },
  ]
  const ativo = resumos.find((r) => r.id === provider)!
  return {
    provider,
    credential: ativo.credential,
    model: ativo.model,
    effort: ativo.effort,
    testEndpoint: false,
    baseURL: ativo.baseURL,
    endpoint: ativo.endpoint,
    destination: ativo.destination,
    effortSupported: ativo.effortSupported,
    local: ativo.local,
    providers: resumos,
    ...campos,
  }
}

// --- cliente ---

test('a chave leva o provedor no corpo; sem ele, o corpo é o de antes ({apiKey})', async () => {
  const pedidos = servidor(() => json(statusDe('openai')))
  await apiIA.saveKey('chave-inventada-no-teste-0000wxyz', 'openai')
  await apiIA.saveKey('token-inventado-no-teste-00001234', 'lmstudio')
  await apiIA.saveKey('chave-inventada-no-teste-0000abcd')
  assert.deepEqual(pedidos.map(linha), ['PUT /api/ai/key', 'PUT /api/ai/key', 'PUT /api/ai/key'])
  assert.deepEqual(JSON.parse(String(pedidos[0].init.body)), {
    apiKey: 'chave-inventada-no-teste-0000wxyz',
    provider: 'openai',
  })
  assert.deepEqual(JSON.parse(String(pedidos[1].init.body)), {
    apiKey: 'token-inventado-no-teste-00001234',
    provider: 'lmstudio',
  })
  assert.deepEqual(JSON.parse(String(pedidos[2].init.body)), { apiKey: 'chave-inventada-no-teste-0000abcd' })
})

test('remover a chave vai na query, sem corpo', async () => {
  const pedidos = servidor(() => json(statusDe('openai')))
  await apiIA.deleteKey('openai')
  await apiIA.deleteKey('lmstudio')
  await apiIA.deleteKey()
  assert.deepEqual(pedidos.map(linha), [
    'DELETE /api/ai/key?provider=openai',
    'DELETE /api/ai/key?provider=lmstudio',
    'DELETE /api/ai/key',
  ])
  for (const p of pedidos) assert.equal(p.init.body, undefined)
})

test('o PUT /api/ai leva provider, model, effort e baseURL só quando dados', async () => {
  const pedidos = servidor(() => json(statusDe('ollama')))
  await apiIA.update({ provider: 'ollama' })
  await apiIA.update({ provider: 'ollama', model: 'qwen3:0.6b' })
  await apiIA.update({ provider: 'lmstudio', baseURL: 'http://127.0.0.1:1235' })
  await apiIA.update({ provider: 'openai', effort: 'high' })
  assert.deepEqual(pedidos.map(linha), ['PUT /api/ai', 'PUT /api/ai', 'PUT /api/ai', 'PUT /api/ai'])
  assert.deepEqual(
    pedidos.map((p) => JSON.parse(String(p.init.body))),
    [
      { provider: 'ollama' },
      { provider: 'ollama', model: 'qwen3:0.6b' },
      { provider: 'lmstudio', baseURL: 'http://127.0.0.1:1235' },
      { provider: 'openai', effort: 'high' },
    ],
  )
})

test('a lista de modelos: provider e live na query, nessa ordem; o booleano de antes continua valendo', async () => {
  const pedidos = servidor(() => json({ provider: 'lmstudio', models: [], live: true }))
  await apiIA.models({ provider: 'lmstudio' })
  await apiIA.models({ provider: 'openai', live: true })
  await apiIA.models({ live: true })
  await apiIA.models({})
  await apiIA.models(true)
  await apiIA.models()
  assert.deepEqual(pedidos.map(linha), [
    'GET /api/ai/models?provider=lmstudio',
    'GET /api/ai/models?provider=openai&live=1',
    'GET /api/ai/models?live=1',
    'GET /api/ai/models',
    'GET /api/ai/models?live=1',
    'GET /api/ai/models',
  ])
})

test('testar a conexão: com o provedor na query, ou o ativo sem ela; sem corpo', async () => {
  const pedidos = servidor(() => json({ ok: true }))
  await apiIA.test('ollama')
  await apiIA.test()
  assert.deepEqual(pedidos.map(linha), ['POST /api/ai/test?provider=ollama', 'POST /api/ai/test'])
  for (const p of pedidos) assert.equal(p.init.body, undefined)
})

test('a prévia e a geração levam o provedor e o modelo que a tela mostrou', async () => {
  const escolha = escolhaInicial({ requestIds: ['r1'] })
  const corpo = pedidoDeGeracao(escolha, 'CRUD', [], 'pt-BR', destinoDoStatus(statusDe('ollama', { model: 'qwen3:0.6b' })))
  const pedidos = servidor((p) =>
    p.url.endsWith('/preview')
      ? json({ context: '', bytes: 0, targets: [], warnings: [], provider: 'ollama', fit: 'ok' })
      : json({ error: 'a configuração da IA mudou', kind: 'changed' }, 409),
  )
  await apiIA.preview('c1', corpo)
  const fim = gerarMocks('c1', corpo, { onStatus: () => {} })
  await assert.rejects(fim, (err: unknown) => {
    assert.ok(err instanceof ErroDaIA)
    assert.equal(err.kind, 'changed')
    assert.equal(err.status, 409)
    return true
  })
  assert.deepEqual(pedidos.map(linha), [
    'POST /api/collections/c1/mocks/generate/preview',
    'POST /api/collections/c1/mocks/generate',
  ])
  for (const p of pedidos) {
    const enviado = JSON.parse(String(p.init.body))
    assert.equal(enviado.provider, 'ollama')
    assert.equal(enviado.model, 'qwen3:0.6b')
  }
})

test('o corpo sem destino é o de antes; o modelo vazio de um local vai como vazio', () => {
  const escolha = escolhaInicial({ requestIds: ['r1'] })
  assert.ok(!('provider' in pedidoDeGeracao(escolha, 'p', [], 'en')))
  assert.ok(!('model' in pedidoDeGeracao(escolha, 'p', [], 'en')))
  const semModelo = pedidoDeGeracao(escolha, 'p', [], 'en', destinoDoStatus(statusDe('ollama')))
  assert.equal(semModelo.provider, 'ollama')
  assert.equal(semModelo.model, '')
  assert.equal(destinoDoStatus(null), undefined)
  // Um status de servidor antigo, sem provider: só o modelo.
  assert.deepEqual(
    destinoDoStatus({ credential: { source: 'saved' }, model: 'claude-opus-5-5', effort: 'medium', testEndpoint: false }),
    { model: 'claude-opus-5-5' },
  )
})

test('os erros novos: context (422) e changed (409) chegam com o kind', () => {
  const contexto = erroDoCorpo(422, { error: 'o pedido tem cerca de 70 mil tokens', kind: 'context' })
  assert.equal(contexto.kind, 'context')
  assert.equal(contexto.status, 422)
  assert.equal(erroDoCorpo(409, { error: 'mudou', kind: 'changed' }).kind, 'changed')
})

test('a etapa waiting é lida; uma desconhecida continua sendo a de envio', () => {
  assert.deepEqual(eventoDaGeracao('status', '{"stage":"waiting","chars":0}'), {
    tipo: 'status',
    status: { stage: 'waiting', chars: 0 },
  })
  assert.deepEqual(eventoDaGeracao('status', '{"stage":"loading-later"}'), {
    tipo: 'status',
    status: { stage: 'sending', chars: 0 },
  })
  const gerando = reduzirGeracao(ESTADO_INICIAL_DA_GERACAO, { tipo: 'iniciar', pedido: 'p', em: 0 })
  const esperando = reduzirGeracao(gerando, { tipo: 'status', status: { stage: 'waiting', chars: 0 } })
  assert.equal(esperando.etapa, 'waiting')
})

// --- o que deixa gerar ---

test('a saída de context e changed é ajustar: voltar ao pedido, ver e mandar de novo', () => {
  assert.equal(saidaDoErro('context'), 'ajustar')
  assert.equal(saidaDoErro('changed'), 'ajustar')
})

test('pode gerar: credencial (not-needed vale), modelo não vazio e o pedido não grande demais', () => {
  const casos: [string, AIStatus | null, { fit?: 'ok' | 'tight' | 'too-big' | 'unknown' } | null, boolean][] = [
    ['sem status', null, null, false],
    ['anthropic com chave', statusDe('anthropic'), null, true],
    ['openai sem chave', statusDe('openai'), null, false],
    ['lmstudio sem token, com modelo', statusDe('lmstudio'), { fit: 'ok' }, true],
    ['ollama sem modelo', statusDe('ollama'), { fit: 'ok' }, false],
    ['ollama com modelo', statusDe('ollama', { model: 'qwen3:0.6b' }), { fit: 'unknown' }, true],
    ['apertado ainda gera', statusDe('lmstudio'), { fit: 'tight' }, true],
    ['não cabe', statusDe('lmstudio'), { fit: 'too-big' }, false],
    ['prévia de servidor antigo, sem fit', statusDe('anthropic'), {}, true],
  ]
  for (const [nome, status, previa, quer] of casos) {
    assert.equal(configuracaoProntaParaGerar(status, previa), quer, nome)
  }
})

test('a linha da espera longa: só esperando o modelo, e só depois de 20 s', () => {
  const base = { ...ESTADO_INICIAL_DA_GERACAO, fase: 'gerando' as const, inicio: 1000, etapa: 'waiting' as const }
  assert.equal(esperaLonga(base, 1000 + 19_999), false)
  assert.equal(esperaLonga(base, 1000 + 20_000), true)
  assert.equal(esperaLonga({ ...base, etapa: 'thinking' }, 1000 + 60_000), false, 'já pensando: o modelo respondeu')
  assert.equal(esperaLonga({ ...base, fase: 'pronta', fim: 5000 }, 1000 + 60_000), false)
})

// --- as contas da aba ---

test('os provedores na ordem do contrato, com os rótulos e nomes fixos', () => {
  assert.deepEqual([...PROVEDORES], ['anthropic', 'openai', 'gemini', 'lmstudio', 'ollama'])
  assert.deepEqual(ROTULOS_DOS_PROVEDORES, {
    anthropic: 'Claude (Anthropic)',
    openai: 'OpenAI (ChatGPT)',
    gemini: 'Gemini (Google)',
    lmstudio: 'LM Studio',
    ollama: 'Ollama',
  })
  assert.equal(NOMES_DOS_PROVEDORES.openai, 'OpenAI')
  assert.equal(NOMES_DOS_PROVEDORES.gemini, 'Gemini')
  assert.deepEqual(ENDERECOS_PADRAO, { lmstudio: 'http://127.0.0.1:1234', ollama: 'http://127.0.0.1:11434' })
})

test('sem provider (servidor antigo, testes), o provedor é a Anthropic', () => {
  assert.equal(provedorDe(null), 'anthropic')
  assert.equal(provedorDe({}), 'anthropic')
  assert.equal(provedorDe({ provider: 'ollama' }), 'ollama')
  assert.equal(ehLocal(null), false)
  assert.equal(ehLocal({ provider: 'lmstudio' }), true)
  assert.equal(ehLocal({ provider: 'lmstudio', local: false }), false, 'o servidor decide')
})

test('o estado do servidor local, pela lista: consultando, encontrado, sem modelos, não respondeu', () => {
  const lista = (campos: Partial<AIModelList>): AIModelList => ({ provider: 'ollama', models: [], live: true, ...campos })
  assert.deepEqual(estadoDoServidor(null, 'ollama'), { tipo: 'consultando' })
  assert.deepEqual(estadoDoServidor(lista({ provider: 'anthropic' }), 'ollama'), { tipo: 'consultando' }, 'a lista de antes da troca')
  assert.deepEqual(
    estadoDoServidor(
      lista({
        models: [
          { id: 'qwen3:0.6b', name: 'qwen3:0.6b' },
          { id: 'gpt-oss:120b-cloud', name: 'gpt-oss', unavailable: 'roda na nuvem do Ollama' },
          { id: 'qwen2.5:0.5b', name: 'qwen2.5:0.5b' },
        ],
      }),
      'ollama',
    ),
    { tipo: 'encontrado', modelos: 2 },
    'o modelo da nuvem não conta',
  )
  assert.deepEqual(estadoDoServidor(lista({}), 'ollama'), { tipo: 'semModelos' })
  assert.deepEqual(
    estadoDoServidor(lista({ live: false, detail: 'o Ollama não respondeu em http://127.0.0.1:11434' }), 'ollama'),
    { tipo: 'naoRespondeu', motivo: 'o Ollama não respondeu em http://127.0.0.1:11434' },
  )
  // Sem provider na lista (servidor antigo), vale para o ativo.
  assert.deepEqual(estadoDoServidor({ models: [], live: false }, 'lmstudio'), { tipo: 'naoRespondeu', motivo: '' })
})

test('o estado de cada provedor no seletor', () => {
  const status = statusDe('lmstudio')
  const viva: AIModelList = { provider: 'lmstudio', models: [{ id: 'google/gemma-4-e2b', name: 'Gemma' }], live: true }
  const estado = (p: (typeof PROVEDORES)[number], modelos: AIModelList | null) =>
    estadoDoProvedor(resumoDoProvedor(status, p), provedorDe(status) === p, modelos)
  assert.equal(estado('anthropic', viva), 'configurado')
  assert.equal(estado('openai', viva), 'faltaChave')
  assert.equal(estado('lmstudio', viva), 'servidorEncontrado')
  assert.equal(estado('lmstudio', null), 'consultando')
  assert.equal(estado('lmstudio', { provider: 'lmstudio', models: [], live: false, detail: 'x' }), 'naoRespondeu')
  assert.equal(estado('lmstudio', { provider: 'lmstudio', models: [], live: true }), 'semModelos')
  assert.equal(estado('ollama', viva), 'semModeloEscolhido', 'local que não é o ativo não é consultado')
  const comModelo = { ...status, providers: status.providers!.map((r) => (r.id === 'ollama' ? { ...r, model: 'qwen3:0.6b' } : r)) }
  assert.equal(estadoDoProvedor(resumoDoProvedor(comModelo, 'ollama'), false, null), 'configurado')
})

test('sem o resumo dos quatro (servidor antigo), o ativo vem do status e os outros ficam sem credencial conhecida', () => {
  const antigo: AIStatus = { credential: { source: 'saved', hint: '…abcd' }, model: 'claude-opus-5-5', effort: 'medium', testEndpoint: false }
  assert.equal(resumoDoProvedor(antigo, 'anthropic').credential.source, 'saved')
  assert.equal(resumoDoProvedor(antigo, 'openai').credential.source, 'none')
  assert.equal(resumoDoProvedor(antigo, 'ollama').credential.source, 'not-needed')
})

test('o seletor de modelo guarda o que o provedor disse de cada um', () => {
  const lista: AIModelList = {
    provider: 'lmstudio',
    live: true,
    models: [
      { id: 'google/gemma-4-e2b', name: 'Gemma 4 E2B', detail: '2B · 4bit', contextLength: 8192, loaded: true },
      { id: 'x:cloud', name: '', unavailable: 'roda na nuvem' },
    ],
  }
  assert.deepEqual(modelosParaEscolha(lista, ''), [
    { id: 'google/gemma-4-e2b', name: 'Gemma 4 E2B', detail: '2B · 4bit', contextLength: 8192, loaded: true },
    { id: 'x:cloud', name: 'x:cloud', unavailable: 'roda na nuvem' },
  ])
  assert.equal(modelosParaEscolha(lista, '').length, 2, 'modelo vazio não entra no seletor')
})
