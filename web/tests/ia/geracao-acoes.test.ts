// Ações de geração de mocks com API real e fetch em memória: ordem de POST/PUT,
// tolerância a falha parcial, releitura do estado inicial e cancelamento.
import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { api } from '../../src/lib/api.ts'
import { apiIA } from '../../src/lib/api-ia.ts'
import {
  comAsSubstituicoes,
  conflitosDoRascunho,
  planoDeAplicacao,
  reduzirGeracao,
  ESTADO_INICIAL_DA_GERACAO,
  type AcaoDaGeracao,
  type CriadoNaConversa,
} from '../../src/lib/geracao.ts'
import { aplicarRascunho, criarControleDaGeracao } from '../../src/lib/geracao-acoes.ts'
import type { GeneratedMock, MockGenerationRequest, MockGenerationResult } from '../../src/lib/ia-types.ts'
import type { Mock } from '../../src/lib/types.ts'

const fetchOriginal = globalThis.fetch
afterEach(() => {
  globalThis.fetch = fetchOriginal
})

type Pedido = { metodo: string; url: string; corpo: unknown; signal?: AbortSignal | null }

/** Troca o fetch por um que grava cada pedido e responde o que o teste mandar. */
function servidor(resposta: (p: Pedido) => Response | Promise<Response>) {
  const pedidos: Pedido[] = []
  globalThis.fetch = (async (url: string, init: RequestInit = {}) => {
    const p: Pedido = {
      metodo: init.method ?? 'GET',
      url,
      corpo: typeof init.body === 'string' ? JSON.parse(init.body) : undefined,
      signal: init.signal,
    }
    pedidos.push(p)
    return resposta(p)
  }) as typeof fetch
  return pedidos
}

const json = (corpo: unknown, status = 200) =>
  new Response(JSON.stringify(corpo), { status, headers: { 'Content-Type': 'application/json' } })

function gerado(target: string, campos: Partial<GeneratedMock> = {}): GeneratedMock {
  return {
    target,
    method: 'GET',
    path: `/itens/${target}`,
    name: `mock ${target}`,
    code: `function handle() { return { body: "${target}" } }`,
    replaces: '',
    error: null,
    ...campos,
  }
}

function rascunho(mocks: GeneratedMock[], state = ''): MockGenerationResult {
  return {
    mocks,
    state,
    notes: '',
    warnings: [],
    output: '{}',
    model: 'claude-opus-5-5',
    usage: { inputTokens: 1, outputTokens: 1, cacheReadTokens: 0, cacheCreationTokens: 0 },
    durationMs: 1,
  }
}

/**
 * Um servidor de mocks em memória: POST cria (o do alvo em `falhar` responde
 * 500 até ser liberado), PUT reescreve, e o estado inicial é guardado.
 */
function servidorDeMocks(opcoes: { seed: string; falhar?: Set<string> }) {
  let seed = opcoes.seed
  let n = 0
  const pedidos = servidor((p) => {
    if (p.metodo === 'POST' && p.url === '/api/collections/c1/mocks') {
      const corpo = p.corpo as Partial<Mock>
      if (opcoes.falhar?.has(String(corpo.path))) return json({ error: `recusado: ${corpo.path}` }, 500)
      n++
      return json({ ...corpo, id: `novo-${n}` }, 201)
    }
    if (p.metodo === 'PUT' && p.url.startsWith('/api/mocks/')) return json({ id: p.url.slice('/api/mocks/'.length) })
    if (p.metodo === 'GET' && p.url === '/api/collections/c1/mock') return json({ collectionId: 'c1', seed })
    if (p.metodo === 'PUT' && p.url === '/api/collections/c1/mock') {
      seed = String((p.corpo as { seed: string }).seed)
      return json({ collectionId: 'c1', seed })
    }
    return json({ error: `rota inesperada: ${p.metodo} ${p.url}` }, 404)
  })
  return { pedidos, seed: () => seed }
}

const resumo = (pedidos: Pedido[]) =>
  pedidos.map((p) => `${p.metodo} ${p.url}${p.metodo === 'POST' ? ` ${(p.corpo as Mock).path}` : ''}`)

test('"Criar" com o 2º mock falhando grava os outros, e o 2º "Criar" não repete nenhum POST', async () => {
  const falhar = new Set(['/itens/T2'])
  const { pedidos, seed } = servidorDeMocks({ seed: '{"a":1}', falhar })
  const r = rascunho([gerado('T1'), gerado('T2'), gerado('T3')], '{"a":9,"b":[]}')
  const marcados = new Set(['T1', 'T2', 'T3'])

  const primeiro = await aplicarRascunho(api, {
    collectionId: 'c1',
    plano: planoDeAplicacao(r, marcados),
    estado: r.state,
    incluirEstado: true,
    aplicados: new Set(),
    criados: new Map(),
  })
  assert.deepEqual(resumo(pedidos), [
    'POST /api/collections/c1/mocks /itens/T1',
    'POST /api/collections/c1/mocks /itens/T2',
    'POST /api/collections/c1/mocks /itens/T3',
    // O estado inicial é relido antes de gravar, e só depois dos mocks.
    'GET /api/collections/c1/mock',
    'PUT /api/collections/c1/mock',
  ])
  assert.deepEqual([...primeiro.aplicados].sort(), ['T1', 'T3'])
  assert.equal(primeiro.gravadosAgora, 2)
  assert.deepEqual(primeiro.falhas, ['recusado: /itens/T2'])
  assert.equal(primeiro.erroNoEstado, null)
  assert.deepEqual(JSON.parse(seed()), { a: 1, b: [] }, 'só as chaves novas entram; a que existe fica')
  assert.deepEqual(primeiro.criados.get('T1'), { id: 'novo-1', method: 'GET', path: '/itens/T1' })

  // O servidor volta a aceitar; o "Criar" seguinte refaz o plano com o que já foi.
  falhar.clear()
  pedidos.length = 0
  const segundo = await aplicarRascunho(api, {
    collectionId: 'c1',
    plano: planoDeAplicacao(r, marcados, primeiro.aplicados),
    estado: r.state,
    incluirEstado: true,
    aplicados: primeiro.aplicados,
    criados: primeiro.criados,
  })
  assert.deepEqual(resumo(pedidos), [
    'POST /api/collections/c1/mocks /itens/T2',
    'GET /api/collections/c1/mock',
    // As chaves novas já estão lá: nada a regravar.
  ])
  assert.deepEqual([...segundo.aplicados].sort(), ['T1', 'T2', 'T3'])
  assert.equal(segundo.gravadosAgora, 1)
  assert.equal(segundo.falhas.length, 0)
})

test('o estado inicial é relido na hora: o que mudou depois de o rascunho chegar não se perde', async () => {
  // A tela tinha {"a":1}; alguém gravou {"a":1,"z":2} nesse meio-tempo.
  const { seed } = servidorDeMocks({ seed: '{"a":1,"z":2}' })
  const r = rascunho([gerado('T1')], '{"b":true}')
  await aplicarRascunho(api, {
    collectionId: 'c1',
    plano: planoDeAplicacao(r, new Set(['T1'])),
    estado: r.state,
    incluirEstado: true,
    aplicados: new Set(),
    criados: new Map(),
  })
  assert.deepEqual(JSON.parse(seed()), { a: 1, z: 2, b: true })
})

test('nada gravado agora, ou o estado desmarcado: o estado inicial não é tocado', async () => {
  const { pedidos } = servidorDeMocks({ seed: '', falhar: new Set(['/itens/T1']) })
  const r = rascunho([gerado('T1')], '{"b":1}')
  const tudoFalhou = await aplicarRascunho(api, {
    collectionId: 'c1',
    plano: planoDeAplicacao(r, new Set(['T1'])),
    estado: r.state,
    incluirEstado: true,
    aplicados: new Set(),
    criados: new Map(),
  })
  assert.equal(tudoFalhou.gravadosAgora, 0)
  assert.deepEqual(resumo(pedidos), ['POST /api/collections/c1/mocks /itens/T1'])
})

test('"Substituir" reescreve o mock da rota com PUT só do código, e ele vira o mock do alvo na conversa', async () => {
  const { pedidos } = servidorDeMocks({ seed: '' })
  const r = rascunho([gerado('T1', { path: '/itens/{{id}}' })])
  const fixo = {
    id: 'fixo',
    collectionId: 'c1',
    name: 'fixo',
    method: 'GET',
    path: '/itens/:id',
    status: 200,
    headers: [],
    enabled: true,
    position: 0,
    createdAt: '',
    updatedAt: '',
  } as Mock
  const mocks = comAsSubstituicoes(r.mocks, conflitosDoRascunho(r.mocks, [fixo]), new Map())
  const feito = await aplicarRascunho(api, {
    collectionId: 'c1',
    plano: planoDeAplicacao({ ...r, mocks }, new Set(['T1'])),
    estado: '',
    incluirEstado: true,
    aplicados: new Set(),
    criados: new Map(),
  })
  assert.deepEqual(resumo(pedidos), ['PUT /api/mocks/fixo'], 'nenhum mock novo atrás do fixo')
  assert.deepEqual(pedidos[0].corpo, { kind: 'code', code: r.mocks[0].code })
  assert.deepEqual(feito.atualizados, ['fixo'])
  assert.deepEqual(feito.criados.get('T1'), { id: 'fixo', method: 'GET', path: '/itens/{{id}}' } satisfies CriadoNaConversa)
})

test('a coleção do "Criar" é a que se passa, e não outra', async () => {
  const pedidos = servidor((p) => json({ ...(p.corpo as object), id: 'x' }, 201))
  const r = rascunho([gerado('T1')])
  await aplicarRascunho(api, {
    collectionId: 'colecao-de-origem',
    plano: planoDeAplicacao(r, new Set(['T1'])),
    estado: '',
    incluirEstado: false,
    aplicados: new Set(),
    criados: new Map(),
  })
  assert.deepEqual(resumo(pedidos), ['POST /api/collections/colecao-de-origem/mocks /itens/T1'])
})

// --- o laço da geração ---

const pedidoDeGeracao: MockGenerationRequest = {
  prompt: 'CRUD',
  requestIds: ['r1'],
  mockIds: [],
  includeExampleBodies: true,
  includeRequestBodies: false,
  includeLastResponses: true,
  language: 'pt-BR',
  turns: [],
}

/** Uma geração que fica aberta até o pedido ser abortado. */
function geracaoPendurada() {
  return servidor(
    (p) =>
      new Promise<Response>((_, rejeitar) => {
        p.signal?.addEventListener('abort', () => rejeitar(new DOMException('cancelado', 'AbortError')))
      }),
  )
}

test('o segundo clique em Gerar, com uma geração em curso, não abre outra conexão', async () => {
  const pedidos = geracaoPendurada()
  const acoes: AcaoDaGeracao[] = []
  const controle = criarControleDaGeracao(apiIA.generate, (a) => acoes.push(a))
  const primeira = controle.gerar('c1', pedidoDeGeracao)
  assert.equal(controle.emCurso(), true)
  // Sem a trava, o segundo abriria outra conexão que também fica pendurada:
  // a corrida com o relógio faz isso falhar aqui, em vez de travar a suíte.
  let relogio: ReturnType<typeof setTimeout> | undefined
  const segundo = await Promise.race([
    controle.gerar('c1', pedidoDeGeracao),
    new Promise<'pendurado'>((resolver) => {
      relogio = setTimeout(() => resolver('pendurado'), 500)
    }),
  ])
  clearTimeout(relogio)
  assert.equal(pedidos.length, 1, 'uma conexão só')
  assert.equal(segundo, null, 'o segundo é ignorado na hora')
  controle.cancelar()
  assert.deepEqual(await primeira, { tipo: 'cancelada' })
  assert.equal(controle.emCurso(), false)
  assert.deepEqual(
    acoes.map((a) => a.tipo),
    ['iniciar', 'cancelar'],
  )
})

test('cancelar (o que o diálogo faz ao fechar ou sair) aborta a conexão aberta da geração', async () => {
  const pedidos = geracaoPendurada()
  const controle = criarControleDaGeracao(apiIA.generate, () => {})
  const fim = controle.gerar('c1', pedidoDeGeracao)
  await Promise.resolve()
  assert.equal(pedidos[0].url, '/api/collections/c1/mocks/generate')
  assert.equal(pedidos[0].signal?.aborted, false)
  controle.cancelar()
  assert.equal(pedidos[0].signal?.aborted, true, 'a conexão fecha: é isso que para a geração no servidor')
  assert.deepEqual(await fim, { tipo: 'cancelada' })
  // Depois de terminar, outra geração pode começar.
  const outra = controle.gerar('c1', pedidoDeGeracao)
  assert.equal(pedidos.length, 2)
  controle.cancelar()
  await outra
})

test('o laço despacha o status e o resultado, e o estado chega ao rascunho', async () => {
  const bloco = (nome: string, dados: unknown) => `event: ${nome}\ndata: ${JSON.stringify(dados)}\n\n`
  servidor(
    () =>
      new Response(
        bloco('status', { stage: 'thinking', chars: 0 }) +
          bloco('result', { ...rascunho([gerado('T1')]), output: '{"mocks":[]}' }),
        { headers: { 'Content-Type': 'text/event-stream' } },
      ),
  )
  let estado = ESTADO_INICIAL_DA_GERACAO
  const controle = criarControleDaGeracao(apiIA.generate, (a) => {
    estado = reduzirGeracao(estado, a)
  })
  const fim = await controle.gerar('c1', pedidoDeGeracao)
  assert.equal(fim?.tipo, 'resultado')
  assert.equal(estado.fase, 'pronta')
  assert.equal(estado.pedido, 'CRUD')
  assert.equal(estado.resultado?.mocks[0].target, 'T1')
  assert.equal(estado.turnos.length, 1)
})

test('um erro antes do fluxo vira a fase de falha com o kind, e libera a próxima geração', async () => {
  servidor(() => json({ error: 'gerações demais', kind: 'busy' }, 429))
  let estado = ESTADO_INICIAL_DA_GERACAO
  const controle = criarControleDaGeracao(apiIA.generate, (a) => {
    estado = reduzirGeracao(estado, a)
  })
  const fim = await controle.gerar('c1', pedidoDeGeracao)
  assert.deepEqual(fim, { tipo: 'erro', mensagem: 'gerações demais', kind: 'busy' })
  assert.equal(estado.fase, 'falhou')
  assert.equal(estado.erro?.kind, 'busy')
  assert.equal(controle.emCurso(), false)
})
