// A geração de mocks com IA como conta pura: o estado da conversa, a escolha
// dos alvos, o corpo do pedido e o plano do que "Criar" grava. Sem React e sem
// servidor: o diálogo só desenha o que sai daqui.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  DECISAO_PADRAO,
  ESTADO_INICIAL_DA_GERACAO,
  alternarAlvo,
  alternarTodos,
  alvosSumidos,
  comAsSubstituicoes,
  comOsCriados,
  conflitosDoRascunho,
  decisaoDoConflito,
  decorrido,
  desmarcarRequisicoes,
  escolhaInicial,
  estadoDoSelecionarTodos,
  marcarVisiveis,
  marcadosPorPadrao,
  memoriaDoRascunho,
  mockParaAtualizar,
  mockParaCriar,
  pedidoDeGeracao,
  mockQueResponde,
  mocksNaRota,
  planoDeAplicacao,
  podarEscolha,
  podeMarcarMaisVisiveis,
  rascunhoPendente,
  reduzirGeracao,
  saidaDoErro,
  totalDeAlvos,
  turnosParaEnvio,
  type AcaoDaGeracao,
  type EstadoDaGeracao,
} from '../../src/lib/geracao.ts'
import type { GeneratedMock, MockGenerationResult } from '../../src/lib/ia-types.ts'
import type { Mock } from '../../src/lib/types.ts'

function gerado(target: string, campos: Partial<GeneratedMock> = {}): GeneratedMock {
  return {
    target,
    method: 'GET',
    path: `/itens/${target}`,
    name: `mock ${target}`,
    code: 'function handle() { return { status: 200 } }',
    replaces: '',
    error: null,
    ...campos,
  }
}

function resultado(campos: Partial<MockGenerationResult> = {}): MockGenerationResult {
  return {
    mocks: [gerado('T1')],
    state: '',
    notes: '',
    warnings: [],
    output: '{"mocks":[]}',
    model: 'claude-opus-5-5',
    usage: { inputTokens: 10, outputTokens: 20, cacheReadTokens: 0, cacheCreationTokens: 0 },
    durationMs: 1500,
    ...campos,
  }
}

function aplicar(...acoes: AcaoDaGeracao[]): EstadoDaGeracao {
  return acoes.reduce(reduzirGeracao, ESTADO_INICIAL_DA_GERACAO)
}

test('iniciar abre o fluxo na etapa de envio, com o relógio zerado', () => {
  const e = aplicar({ tipo: 'iniciar', pedido: 'CRUD', em: 1000 })
  assert.equal(e.fase, 'gerando')
  assert.equal(e.etapa, 'sending')
  assert.equal(e.caracteres, 0)
  assert.equal(e.inicio, 1000)
  assert.equal(e.fim, null)
  assert.equal(e.pedido, 'CRUD')
  assert.equal(decorrido(e, 4500), 3500)
})

test('status muda a etapa e nunca diminui os caracteres; depois do fim, não reabre nada', () => {
  let e = aplicar(
    { tipo: 'iniciar', pedido: 'x', em: 0 },
    { tipo: 'status', status: { stage: 'thinking', chars: 0 } },
    { tipo: 'status', status: { stage: 'writing', chars: 300 } },
    { tipo: 'status', status: { stage: 'writing', chars: 100 } },
  )
  assert.equal(e.etapa, 'writing')
  assert.equal(e.caracteres, 300)
  e = reduzirGeracao(e, { tipo: 'resultado', resultado: resultado(), em: 2000 })
  const depois = reduzirGeracao(e, { tipo: 'status', status: { stage: 'sending', chars: 999 } })
  assert.equal(depois, e)
  assert.equal(decorrido(e, 999_999), 2000, 'o relógio para no fim')
})

test('o resultado vira rascunho e entra na conversa como um turno', () => {
  const e = aplicar(
    { tipo: 'iniciar', pedido: 'primeiro', em: 0 },
    { tipo: 'resultado', resultado: resultado({ output: 'saída 1' }), em: 10 },
  )
  assert.equal(e.fase, 'pronta')
  assert.deepEqual(e.turnos, [{ prompt: 'primeiro', output: 'saída 1' }])
  assert.equal(e.resultado?.output, 'saída 1')
})

test('um resultado sem a saída do modelo não entra na conversa', () => {
  const e = aplicar(
    { tipo: 'iniciar', pedido: 'p', em: 0 },
    { tipo: 'resultado', resultado: resultado({ output: '' }), em: 1 },
  )
  assert.deepEqual(e.turnos, [])
  assert.equal(e.fase, 'pronta')
})

test('a conversa leva só os seis turnos mais recentes', () => {
  let e = ESTADO_INICIAL_DA_GERACAO
  for (let i = 1; i <= 8; i++) {
    e = reduzirGeracao(e, { tipo: 'iniciar', pedido: `p${i}`, em: i })
    e = reduzirGeracao(e, { tipo: 'resultado', resultado: resultado({ output: `o${i}` }), em: i })
    e = reduzirGeracao(e, { tipo: 'ajustar' })
  }
  assert.deepEqual(
    e.turnos.map((t) => t.prompt),
    ['p3', 'p4', 'p5', 'p6', 'p7', 'p8'],
  )
  assert.equal(turnosParaEnvio([...e.turnos, { prompt: 'x', output: 'y' }]).length, 6)
})

test('cancelar volta ao rascunho que havia, ou ao pedido quando não havia nenhum', () => {
  const semRascunho = aplicar({ tipo: 'iniciar', pedido: 'p', em: 0 }, { tipo: 'cancelar', em: 5 })
  assert.equal(semRascunho.fase, 'pedindo')

  const comRascunho = aplicar(
    { tipo: 'iniciar', pedido: 'p', em: 0 },
    { tipo: 'resultado', resultado: resultado(), em: 1 },
    { tipo: 'ajustar' },
    { tipo: 'iniciar', pedido: 'ajuste', em: 2 },
    { tipo: 'cancelar', em: 3 },
  )
  assert.equal(comRascunho.fase, 'pronta')
  assert.equal(comRascunho.turnos.length, 1, 'o ajuste cancelado não entra na conversa')
})

test('o erro guarda a mensagem e o kind; voltar leva ao rascunho anterior', () => {
  const e = aplicar(
    { tipo: 'iniciar', pedido: 'p', em: 0 },
    { tipo: 'resultado', resultado: resultado(), em: 1 },
    { tipo: 'ajustar' },
    { tipo: 'iniciar', pedido: 'ajuste', em: 2 },
    { tipo: 'erro', mensagem: 'muitas gerações', kind: 'busy', em: 3 },
  )
  assert.equal(e.fase, 'falhou')
  assert.deepEqual(e.erro, { mensagem: 'muitas gerações', kind: 'busy' })
  assert.equal(e.pedido, 'ajuste', 'o pedido que falhou fica para tentar de novo')
  const volta = reduzirGeracao(e, { tipo: 'voltar' })
  assert.equal(volta.fase, 'pronta')
  assert.equal(volta.erro, null)

  const semRascunho = aplicar(
    { tipo: 'iniciar', pedido: 'p', em: 0 },
    { tipo: 'erro', mensagem: 'x', kind: 'auth', em: 1 },
    { tipo: 'voltar' },
  )
  assert.equal(semRascunho.fase, 'pedindo')
})

test('descartar joga fora o rascunho e a conversa', () => {
  const e = aplicar(
    { tipo: 'iniciar', pedido: 'p', em: 0 },
    { tipo: 'resultado', resultado: resultado(), em: 1 },
    { tipo: 'descartar' },
  )
  assert.deepEqual(e, ESTADO_INICIAL_DA_GERACAO)
})

test('a escolha inicial respeita o teto de 20 alvos e não repete ids', () => {
  const muitos = Array.from({ length: 25 }, (_, i) => `r${i}`)
  const e = escolhaInicial({ requestIds: [...muitos, 'r0'], mockIds: ['m1'] })
  assert.equal(e.requestIds.length, 20)
  assert.deepEqual(e.mockIds, [], 'o teto já foi pelas requisições')
  assert.equal(totalDeAlvos(e), 20)
  assert.equal(e.includeExampleBodies, true, 'os exemplos vão por padrão, limpos')
  assert.equal(e.includeRequestBodies, false, 'o corpo das requisições só quando a pessoa pede')
  assert.equal(e.includeLastResponses, true, 'sem exemplo salvo, a última resposta recebida vai por padrão')

  const poucos = escolhaInicial({ requestIds: ['a'], mockIds: ['m', 'm'] })
  assert.deepEqual(poucos.mockIds, ['m'])
})

test('alternarAlvo não passa do teto e desmarca o que estava marcado', () => {
  let e = escolhaInicial({ requestIds: Array.from({ length: 19 }, (_, i) => `r${i}`) })
  e = alternarAlvo(e, 'mockIds', 'm1', true)
  assert.equal(totalDeAlvos(e), 20)
  const cheio = alternarAlvo(e, 'requestIds', 'r99', true)
  assert.equal(cheio, e, 'no teto, marcar não muda nada')
  assert.equal(alternarAlvo(e, 'mockIds', 'm1', true), e, 'marcar de novo não duplica')
  e = alternarAlvo(e, 'requestIds', 'r0', false)
  assert.equal(totalDeAlvos(e), 19)
  assert.ok(!e.requestIds.includes('r0'))
})

// --- "Selecionar todos" ---

const ids = (n: number, prefixo = 'r') => Array.from({ length: n }, (_, i) => `${prefixo}${i}`)

test('selecionar todos marca as visíveis na ordem da lista, até o teto, e mantém as já marcadas', () => {
  const e = escolhaInicial({ requestIds: ['r3'] })
  const tudo = marcarVisiveis(e, ['r0', 'r1', 'r2', 'r3', 'r4'])
  assert.deepEqual(tudo.requestIds, ['r3', 'r0', 'r1', 'r2', 'r4'], 'a marcada fica onde estava; as novas na ordem da lista')

  const muitas = marcarVisiveis(escolhaInicial(), ids(25))
  assert.deepEqual(muitas.requestIds, ids(20), 'para no teto de 20')
  assert.equal(marcarVisiveis(muitas, ids(25)), muitas, 'no teto, nada muda (a mesma escolha)')

  // Com um filtro, só as visíveis entram.
  assert.deepEqual(marcarVisiveis(escolhaInicial(), ['r7', 'r9']).requestIds, ['r7', 'r9'])
  assert.deepEqual(marcarVisiveis(escolhaInicial(), ['r1', 'r1']).requestIds, ['r1'], 'sem repetir')
})

test('selecionar todos com mocks marcados: o teto conta os mocks a rever, e eles ficam', () => {
  const e = escolhaInicial({ mockIds: ids(5, 'm') })
  const marcada = marcarVisiveis(e, ids(25))
  assert.deepEqual(marcada.requestIds, ids(15), '20 - 5 mocks = 15 requisições')
  assert.deepEqual(marcada.mockIds, ids(5, 'm'))
  assert.equal(totalDeAlvos(marcada), 20)
  assert.equal(estadoDoSelecionarTodos(marcada, ids(25)), 'marcada', 'no teto, não dá para marcar mais')
  // Desmarcar tira só as requisições; os mocks continuam.
  const limpa = alternarTodos(marcada, ids(25))
  assert.deepEqual(limpa.requestIds, [])
  assert.deepEqual(limpa.mockIds, ids(5, 'm'))
  // Com 20 mocks não cabe requisição: a caixa fica desmarcada e sem efeito.
  const soMocks = escolhaInicial({ mockIds: ids(20, 'm') })
  assert.equal(estadoDoSelecionarTodos(soMocks, ids(3)), 'desmarcada')
  assert.equal(podeMarcarMaisVisiveis(soMocks, ids(3)), false)
  assert.equal(alternarTodos(soMocks, ids(3)), soMocks)
})

test('desmarcar todas tira também as que o filtro esconderia', () => {
  const e = escolhaInicial({ requestIds: ['r0', 'r5', 'r9'] })
  assert.deepEqual(desmarcarRequisicoes(e).requestIds, [])
  const vazia = escolhaInicial()
  assert.equal(desmarcarRequisicoes(vazia), vazia, 'sem nada marcado, a mesma escolha')
  // A caixa marcada (todas as visíveis marcadas) desmarca as fora do filtro também.
  const marcada = escolhaInicial({ requestIds: ['r0', 'r1', 'r9'] })
  assert.equal(estadoDoSelecionarTodos(marcada, ['r0', 'r1']), 'marcada')
  assert.deepEqual(alternarTodos(marcada, ['r0', 'r1']).requestIds, [])
})

test('os três estados da caixa: desmarcada, mista e marcada; o clique no misto marca as que faltam', () => {
  const visiveis = ['r0', 'r1', 'r2']
  const nada = escolhaInicial()
  assert.equal(estadoDoSelecionarTodos(nada, visiveis), 'desmarcada')
  assert.equal(podeMarcarMaisVisiveis(nada, visiveis), true)
  assert.deepEqual(alternarTodos(nada, visiveis).requestIds, visiveis)

  const uma = escolhaInicial({ requestIds: ['r1'] })
  assert.equal(estadoDoSelecionarTodos(uma, visiveis), 'mista')
  assert.deepEqual(alternarTodos(uma, visiveis).requestIds, ['r1', 'r0', 'r2'])

  const todas = escolhaInicial({ requestIds: visiveis })
  assert.equal(estadoDoSelecionarTodos(todas, visiveis), 'marcada')
  // No teto com visíveis ainda desmarcadas, a caixa também fica marcada.
  const noTeto = escolhaInicial({ requestIds: ids(20) })
  assert.equal(estadoDoSelecionarTodos(noTeto, ids(25)), 'marcada')
  // Sem lista visível (filtro sem resultado) e nada marcado: desmarcada, sem o que marcar.
  assert.equal(estadoDoSelecionarTodos(nada, []), 'desmarcada')
  assert.equal(podeMarcarMaisVisiveis(nada, []), false)
})

test('o pedido de geração tem exatamente os campos do contrato (3.3)', () => {
  const escolha = escolhaInicial({ requestIds: ['r1'], mockIds: ['m1'] })
  const turnos = Array.from({ length: 8 }, (_, i) => ({ prompt: `p${i}`, output: `o${i}` }))
  const corpo = pedidoDeGeracao(escolha, 'CRUD de produtos', turnos, 'es')
  assert.deepEqual(Object.keys(corpo).sort(), [
    'includeExampleBodies',
    'includeLastResponses',
    'includeRequestBodies',
    'language',
    'mockIds',
    'prompt',
    'requestIds',
    'turns',
  ])
  assert.equal(corpo.prompt, 'CRUD de produtos')
  assert.equal(corpo.language, 'es')
  assert.equal(corpo.turns.length, 6)
  assert.equal(corpo.turns[0].prompt, 'p2')
  // Cópias: mexer no corpo não mexe na escolha da tela.
  corpo.requestIds.push('x')
  assert.deepEqual(escolha.requestIds, ['r1'])
})

test('C4: o corpo leva includeLastResponses como a escolha está — ligado por padrão, falso quando desligado', () => {
  const padrao = escolhaInicial({ requestIds: ['r1'] })
  assert.equal(pedidoDeGeracao(padrao, 'p', [], 'pt-BR').includeLastResponses, true)
  const desligada = { ...padrao, includeLastResponses: false }
  const corpo = pedidoDeGeracao(desligada, 'p', [], 'pt-BR')
  assert.equal(corpo.includeLastResponses, false)
  assert.equal(corpo.includeExampleBodies, true, 'as duas opções são independentes no corpo')
  assert.equal(escolhaInicial({ includeLastResponses: false }).includeLastResponses, false)
  // A escolha podada (um alvo sumiu) não perde a opção.
  const podada = podarEscolha({ ...desligada, requestIds: ['r1', 'sumiu'] }, new Set(['r1']), null)
  assert.equal(podada.includeLastResponses, false)
})

test('a saída de cada erro da IA, pelo kind', () => {
  const casos: [string, ReturnType<typeof saidaDoErro>][] = [
    ['no-credential', 'configurar'],
    ['auth', 'configurar'],
    ['permission', 'configurar'],
    ['model', 'configurar'],
    ['rate', 'tentarDeNovo'],
    ['overloaded', 'tentarDeNovo'],
    ['network', 'tentarDeNovo'],
    ['busy', 'tentarDeNovo'],
    ['upstream', 'tentarDeNovo'],
    ['', 'tentarDeNovo'],
    ['refusal', 'ajustar'],
    ['truncated', 'ajustar'],
    ['billing', null],
    ['algo-novo', null],
  ]
  for (const [kind, saida] of casos) assert.equal(saidaDoErro(kind), saida, kind)
})

test('os mocks com erro de sintaxe chegam desmarcados', () => {
  const r = resultado({
    mocks: [gerado('T1'), gerado('T2', { error: { message: 'Unexpected token', line: 2, column: 5 } })],
  })
  assert.deepEqual([...marcadosPorPadrao(r)], ['T1'])
})

test('o plano separa os novos dos revistos e pula o que já foi gravado ou está desmarcado', () => {
  const r = resultado({
    mocks: [gerado('T1'), gerado('T2', { replaces: 'mock-9' }), gerado('T3'), gerado('T4', { replaces: 'mock-8' })],
  })
  const plano = planoDeAplicacao(r, new Set(['T1', 'T2', 'T3', 'T4']), new Set(['T3']))
  assert.deepEqual(
    plano.criar.map((m) => m.target),
    ['T1'],
  )
  assert.deepEqual(
    plano.atualizar.map((m) => m.target),
    ['T2', 'T4'],
  )
  const soUm = planoDeAplicacao(r, new Set(['T2']))
  assert.deepEqual(soUm, { criar: [], atualizar: [soUm.atualizar[0]] })
})

test('planoDeAplicacao desambigua nomes de mocks novos contra existentes e dentro do próprio lote', () => {
  const r = resultado({
    mocks: [
      gerado('T1', { name: 'Listar' }),
      gerado('T2', { name: 'Listar' }),
      gerado('T3', { name: 'Listar' }),
    ],
  })
  const plano = planoDeAplicacao(r, new Set(['T1', 'T2', 'T3']), new Set(), [{ id: 'm0', name: 'Listar' }])
  assert.deepEqual(
    plano.criar.map((m) => m.name),
    ['Listar 2', 'Listar 3', 'Listar 4'],
  )
})

test('um mock novo vai como mock com código, sem os campos da resposta fixa', () => {
  const corpo = mockParaCriar(gerado('T1', { method: 'POST', path: '/produtos', name: '  Cria produto ' }))
  assert.deepEqual(corpo, {
    name: 'Cria produto',
    method: 'POST',
    path: '/produtos',
    kind: 'code',
    code: 'function handle() { return { status: 200 } }',
    enabled: true,
  })
  assert.equal(mockParaCriar(gerado('T2', { name: '' })).name, 'GET /itens/T2', 'sem nome, o da rota')
})

test('um mock revisto troca só o código: nome, caminho e interruptor ficam', () => {
  assert.deepEqual(mockParaAtualizar(gerado('T1', { replaces: 'm', name: 'outro nome' })), {
    kind: 'code',
    code: 'function handle() { return { status: 200 } }',
  })
})

test('um alvo que já ganhou mock nesta conversa revê esse mock, em vez de criar outro na mesma rota', () => {
  const criados = new Map([['T1', { id: 'm1', method: 'get', path: '/itens/T1' }]])
  const r = resultado({ mocks: [gerado('T1'), gerado('T2'), gerado('T3', { replaces: 'm7' })] })
  const mocks = comOsCriados(r.mocks, criados)
  assert.equal(mocks[0].replaces, 'm1', 'o T1 criado antes passa a ser revisto (o método não diferencia caixa)')
  assert.equal(mocks[1].replaces, '', 'o T2 continua novo')
  assert.equal(mocks[2].replaces, 'm7', 'o revisto pelo servidor fica como veio')

  const plano = planoDeAplicacao({ ...r, mocks }, marcadosPorPadrao(r))
  assert.deepEqual(plano.criar.map((m) => m.target), ['T2'])
  assert.deepEqual(plano.atualizar.map((m) => [m.target, m.replaces]), [['T1', 'm1'], ['T3', 'm7']])
})

test('um criado de outra rota (os alvos mudaram) não é revisto pelo alvo de mesmo id', () => {
  const criados = new Map([['T1', { id: 'm1', method: 'POST', path: '/itens/T1' }]])
  assert.equal(comOsCriados([gerado('T1')], criados)[0].replaces, '')
  const outroCaminho = new Map([['T1', { id: 'm1', method: 'GET', path: '/outro' }]])
  assert.equal(comOsCriados([gerado('T1')], outroCaminho)[0].replaces, '')
})

test('a memória de um rascunho novo recomeça as marcações e o gravado, e guarda os criados da conversa', () => {
  const r = resultado({ mocks: [gerado('T1'), gerado('T2', { error: { message: 'x', line: 1, column: 1 } })] })
  const criados = new Map([['T9', { id: 'm9', method: 'GET', path: '/x' }]])
  const m = memoriaDoRascunho(r, criados)
  assert.equal(m.de, r)
  assert.deepEqual([...m.marcados], ['T1'])
  assert.equal(m.aplicados.size, 0)
  assert.equal(m.criados, criados)
  const vazia = memoriaDoRascunho(null)
  assert.equal(vazia.de, null)
  assert.equal(vazia.marcados.size + vazia.aplicados.size + vazia.criados.size, 0)
})

// --- alvos que sumiram ---

test('a escolha perde a requisição e o mock que sumiram; lista ainda não lida não poda nada', () => {
  const escolha = escolhaInicial({ requestIds: ['r1', 'r2'], mockIds: ['m1', 'm2'] })
  const podada = podarEscolha(escolha, new Set(['r1']), new Set(['m2']))
  assert.deepEqual(podada.requestIds, ['r1'])
  assert.deepEqual(podada.mockIds, ['m2'])
  assert.equal(totalDeAlvos(podada), 2, 'o que sumiu não conta no "n de 20"')
  assert.equal(podada.includeExampleBodies, escolha.includeExampleBodies, 'as opções de contexto ficam')
  // Nada a podar: a mesma escolha, para quem a guarda não trocar à toa.
  assert.equal(podarEscolha(escolha, new Set(['r1', 'r2', 'x']), new Set(['m1', 'm2'])), escolha)
  assert.equal(podarEscolha(escolha, null, null), escolha, 'árvore ainda não lida não é árvore vazia')
  assert.deepEqual(podarEscolha(escolha, new Set(), null).mockIds, ['m1', 'm2'], 'só poda o que já foi lido')
  // O pedido de geração já sai sem o id cru que o servidor recusaria.
  assert.deepEqual(pedidoDeGeracao(podada, 'p', [], 'pt-BR').requestIds, ['r1'])
})

test('numa conversa os alvos ficam: a tela só conta os que sumiram', () => {
  const escolha = escolhaInicial({ requestIds: ['r1', 'r2'], mockIds: ['m1'] })
  assert.equal(alvosSumidos(escolha, new Set(['r1']), new Set()), 2)
  assert.equal(alvosSumidos(escolha, null, null), 0)
})

// --- mock que já está na rota ---

function existente(id: string, campos: Partial<Mock> = {}): Mock {
  return {
    id,
    collectionId: 'c1',
    name: `mock ${id}`,
    method: 'GET',
    path: '/itens/{{id}}',
    status: 200,
    headers: [],
    enabled: true,
    position: 0,
    createdAt: '2026-01-02T10:00:00Z',
    updatedAt: '2026-01-02T10:00:00Z',
    ...campos,
  } as Mock
}

test('mocksNaRota casa método e rota como o servidor (variável com variável), na ordem da lista', () => {
  const lista = [
    existente('a', { path: '/itens/:id' }),
    existente('b', { method: 'POST' }),
    existente('c', { path: '/itens/42' }),
    existente('d', { method: 'get', path: '/itens/{{itemId}}/' }),
  ]
  assert.deepEqual(mocksNaRota(lista, 'GET', '/itens/{{id}}').map((m) => m.id), ['a', 'd'])
  assert.equal(mockQueResponde([existente('x', { enabled: false }), existente('y'), existente('z')])?.id, 'y')
  assert.equal(mockQueResponde([existente('x', { enabled: false })]), null)
})

test('um mock novo cuja rota já tem mock fixo substitui o que responde, por padrão; o PUT só troca o código', () => {
  const r = resultado({
    mocks: [gerado('T1', { path: '/itens/{{id}}' }), gerado('T2', { path: '/outra' }), gerado('T3', { replaces: 'm7' })],
  })
  const lista = [
    existente('desligado', { enabled: false }),
    existente('fixo'),
    existente('m7', { path: '/x', kind: 'code' }),
  ]
  const conflitos = conflitosDoRascunho(r.mocks, lista)
  assert.deepEqual([...conflitos.keys()], ['T1'], 'só o novo com rota ocupada; o revisto já é reescrita')
  const c = conflitos.get('T1')!
  assert.equal(c.substituido.id, 'fixo', 'o substituído é o que responde: o primeiro ligado')
  assert.equal(c.responde?.id, 'fixo')
  assert.equal(c.naRota, 2)
  assert.equal(DECISAO_PADRAO, 'substituir')

  const mocks = comAsSubstituicoes(r.mocks, conflitos, new Map())
  const plano = planoDeAplicacao({ ...r, mocks }, marcadosPorPadrao(r))
  assert.deepEqual(plano.criar.map((m) => m.target), ['T2'], 'sem conflito, cria')
  assert.deepEqual(plano.atualizar.map((m) => [m.target, m.replaces]), [['T1', 'fixo'], ['T3', 'm7']])
  assert.deepEqual(mockParaAtualizar(plano.atualizar[0]), { kind: 'code', code: r.mocks[0].code }, 'o nome dele fica')
})

test('"Criar outro" mantém o POST; sem nenhum ligado na rota, o substituído é o primeiro', () => {
  const r = resultado({ mocks: [gerado('T1', { path: '/itens/{{id}}' })] })
  const lista = [existente('p', { enabled: false }), existente('q', { enabled: false })]
  const conflitos = conflitosDoRascunho(r.mocks, lista)
  assert.equal(conflitos.get('T1')?.substituido.id, 'p')
  assert.equal(conflitos.get('T1')?.responde, null)
  const outro = comAsSubstituicoes(r.mocks, conflitos, new Map([['T1', 'criarOutro']]))
  const plano = planoDeAplicacao({ ...r, mocks: outro }, new Set(['T1']))
  assert.deepEqual(plano.criar.map((m) => m.target), ['T1'])
  assert.equal(plano.atualizar.length, 0)
})

test('aberto do editor de um mock salvo, "Criar" converte AQUELE mock, mesmo que outro responda antes', () => {
  const r = resultado({ mocks: [gerado('T1', { path: '/itens/{{id}}' })] })
  const lista = [existente('primeiro'), existente('editado')]
  const conflitos = conflitosDoRascunho(r.mocks, lista, 'editado')
  assert.equal(conflitos.get('T1')?.substituido.id, 'editado')
  assert.equal(conflitos.get('T1')?.responde?.id, 'primeiro')
  const mocks = comAsSubstituicoes(r.mocks, conflitos, new Map())
  assert.deepEqual(planoDeAplicacao({ ...r, mocks }, new Set(['T1'])).atualizar.map((m) => m.replaces), ['editado'])
  // Um mock de outra rota não é convertido por engano: vale a regra geral.
  const deOutraRota = conflitosDoRascunho(r.mocks, [existente('primeiro'), existente('editado', { path: '/x' })], 'editado')
  assert.equal(deOutraRota.get('T1')?.substituido.id, 'primeiro')
})

test('o mesmo mock não é substituído duas vezes: o revisto dele, ou outro novo da rota, o ocupa', () => {
  // O mock com código da rota marcado para rever, e a requisição da mesma rota.
  const revisto = resultado({
    mocks: [gerado('M', { path: '/itens/{{id}}', replaces: 'cod' }), gerado('R', { path: '/itens/{{id}}' })],
  })
  const lista = [existente('cod', { kind: 'code' })]
  const c = conflitosDoRascunho(revisto.mocks, lista)
  assert.equal(c.get('R')?.ocupado, true)
  assert.equal(decisaoDoConflito(c.get('R')!, 'substituir'), 'criarOutro', 'nem a escolha da pessoa o substitui')
  const plano = planoDeAplicacao({ ...revisto, mocks: comAsSubstituicoes(revisto.mocks, c, new Map()) }, new Set(['M', 'R']))
  assert.deepEqual(plano.atualizar.map((m) => [m.target, m.replaces]), [['M', 'cod']], 'um PUT só no mock')
  assert.deepEqual(plano.criar.map((m) => m.target), ['R'])

  // Duas requisições da mesma rota: a primeira substitui, a segunda cria outro...
  const duas = resultado({ mocks: [gerado('A', { path: '/itens/{{id}}' }), gerado('B', { path: '/itens/:id' })] })
  const fixo = [existente('fixo')]
  const padrao = conflitosDoRascunho(duas.mocks, fixo)
  assert.equal(padrao.get('A')?.ocupado, undefined)
  assert.equal(padrao.get('B')?.ocupado, true)
  const p = planoDeAplicacao({ ...duas, mocks: comAsSubstituicoes(duas.mocks, padrao, new Map()) }, new Set(['A', 'B']))
  assert.deepEqual(p.atualizar.map((m) => m.target), ['A'])
  assert.deepEqual(p.criar.map((m) => m.target), ['B'])
  // ...a não ser que a primeira escolha criar outro: aí a segunda pode substituir.
  const decisoes = new Map([['A', 'criarOutro' as const]])
  const livre = conflitosDoRascunho(duas.mocks, fixo, undefined, decisoes)
  assert.equal(livre.get('B')?.ocupado, undefined)
  const q = planoDeAplicacao({ ...duas, mocks: comAsSubstituicoes(duas.mocks, livre, decisoes) }, new Set(['A', 'B']))
  assert.deepEqual(q.atualizar.map((m) => [m.target, m.replaces]), [['B', 'fixo']])
})

test('um alvo que a conversa já criou não volta a ter conflito com o próprio mock', () => {
  const r = resultado({ mocks: [gerado('T1', { path: '/itens/{{id}}' })] })
  const criados = new Map([['T1', { id: 'novo', method: 'GET', path: '/itens/{{id}}' }]])
  const comCriados = comOsCriados(r.mocks, criados)
  assert.equal(conflitosDoRascunho(comCriados, [existente('fixo'), existente('novo', { kind: 'code' })]).size, 0)
})

test('a memória de um rascunho novo começa sem decisões', () => {
  assert.equal(memoriaDoRascunho(resultado()).decisoes.size, 0)
})

// --- fechar com mock não criado ---

test('o rascunho está pendente enquanto há mock dele não criado', () => {
  const r = resultado({ mocks: [gerado('T1'), gerado('T2')] })
  assert.equal(rascunhoPendente(null, new Set()), false, 'sem rascunho, fecha direto')
  assert.equal(rascunhoPendente(r, new Set()), true)
  assert.equal(rascunhoPendente(r, new Set(['T1'])), true)
  assert.equal(rascunhoPendente(r, new Set(['T1', 'T2'])), false, 'tudo criado, fecha direto')
})
