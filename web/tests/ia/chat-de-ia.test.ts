// Chat com a IA fora do React: histórico, resumo de mudanças, teto de 200,
// reinício de conversa, armazém com dublês e chamadas `ai-chat` de lib/api-ia.ts.
import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import type { FimDaGeracao, GeracaoHandlers } from '../../src/lib/api-ia.ts'
import { apiChatDeIA, entradasLidas } from '../../src/lib/api-ia.ts'
import {
  ESTADO_INICIAL_DO_CHAT,
  MAX_ENTRADAS_DO_CHAT,
  chaveDaConversa,
  comTeto,
  conversaRecomeca,
  criarArmazemDoChat,
  donoNoServidor,
  entradaCancelada,
  entradaDaResposta,
  entradaDoErro,
  entradasDaConversa,
  juntarHistoricos,
  marcarAplicada,
  marcarDescartada,
  mudancasDoServico,
  mudancasDosMocks,
  resumoDoContexto,
  separadorAntes,
  situacaoDaResposta,
  turnosDoProximoEnvio,
  type ApiDoChat,
  type DonoNoServidor,
  type EntradaDoChat,
  type EnvioDoChat,
} from '../../src/lib/chat-de-ia.ts'
import { escolhaInicial, pedidoDeGeracao } from '../../src/lib/geracao.ts'
import type { MockGenerationRequest, MockGenerationResult } from '../../src/lib/ia-types.ts'
import { mockCompleto } from '../../src/lib/mock-codigo.ts'

const EM = new Date('2026-12-21T18:00:00Z')
const pedido = (campos: Partial<{ prompt: string; targets: number; console: boolean; fresh: boolean }> = {}) => ({
  prompt: 'faça um CRUD',
  targets: 0,
  console: false,
  fresh: false,
  ...campos,
})

function resultado(campos: Partial<MockGenerationResult> = {}): MockGenerationResult {
  return {
    mocks: [],
    state: '',
    notes: '',
    warnings: [],
    output: 'saida-1',
    model: 'claude-x',
    usage: { inputTokens: 10, outputTokens: 20, cacheReadTokens: 0, cacheCreationTokens: 0 },
    durationMs: 1234.6,
    ...campos,
  }
}

// --- as entradas ---

test('a entrada de uma resposta leva o resumo, e os campos vazios não vão', () => {
  const r = resultado({ notes: 'Pronto.', warnings: ['cuidado'] })
  const e = entradaDaResposta(pedido({ targets: 2, console: true, fresh: true }), r, [{ path: 'server.js', kind: 'changed' }], {
    id: 'e1',
    em: EM,
    provider: 'openai',
  })
  assert.deepEqual(e, {
    id: 'e1',
    at: '2026-12-21T18:00:00.000Z',
    prompt: 'faça um CRUD',
    status: 'ok',
    targets: 2,
    console: true,
    fresh: true,
    notes: 'Pronto.',
    warnings: ['cuidado'],
    provider: 'openai',
    model: 'claude-x',
    durationMs: 1235,
    changes: [{ path: 'server.js', kind: 'changed' }],
  })
  // Sem notas, avisos, alvos, console nem mudanças: só o obrigatório e o modelo.
  const enxuta = entradaDaResposta(pedido(), resultado({ durationMs: 0 }), [], { id: 'e2', em: EM })
  assert.deepEqual(Object.keys(enxuta).sort(), ['at', 'id', 'model', 'prompt', 'status'])
})

test('a entrada do erro leva a mensagem; a do cancelamento, só o estado', () => {
  assert.deepEqual(entradaDoErro(pedido({ targets: 1 }), 'sem crédito', { id: 'x', em: EM }), {
    id: 'x',
    at: EM.toISOString(),
    prompt: 'faça um CRUD',
    status: 'error',
    targets: 1,
    error: 'sem crédito',
  })
  assert.deepEqual(entradaCancelada(pedido(), { id: 'y', em: EM }), {
    id: 'y',
    at: EM.toISOString(),
    prompt: 'faça um CRUD',
    status: 'cancelled',
  })
})

test('o que mudou num serviço: novo, alterado, removido; o igual não entra', () => {
  const gerado = {
    serviceId: 's1',
    files: [
      { path: 'server.js', content: 'novo' },
      { path: 'package.json', content: '{}' },
      { path: 'rotas.js', content: 'x' },
    ],
    remove: ['velho.js'],
  }
  const atuais = [
    { path: 'server.js', content: 'antigo' },
    { path: 'package.json', content: '{}' },
    { path: 'velho.js', content: 'v' },
  ]
  assert.deepEqual(mudancasDoServico(atuais, gerado), [
    { path: 'server.js', kind: 'changed' },
    { path: 'velho.js', kind: 'removed' },
    { path: 'rotas.js', kind: 'new' },
  ])
  // Serviço novo: tudo é novo.
  assert.deepEqual(mudancasDoServico(null, { ...gerado, serviceId: '', remove: [] }), [
    { path: 'server.js', kind: 'new' },
    { path: 'package.json', kind: 'new' },
    { path: 'rotas.js', kind: 'new' },
  ])
  // Revisão sem a leitura do salvo: o escrito conta como alterado, o removido como removido.
  assert.deepEqual(mudancasDoServico(null, { ...gerado, remove: ['velho.js', 'server.js'] }), [
    { path: 'server.js', kind: 'changed' },
    { path: 'package.json', kind: 'changed' },
    { path: 'rotas.js', kind: 'changed' },
    { path: 'velho.js', kind: 'removed' },
  ])
})

test('o que mudou nos mocks: a rota de cada um; o revisto é alterado', () => {
  const mock = { target: 'r1', method: 'GET', path: '/a', name: '', code: '', replaces: '', error: null }
  assert.deepEqual(mudancasDosMocks({ mocks: [mock, { ...mock, path: '/b', replaces: 'm1' }] }), [
    { path: 'GET /a', kind: 'new' },
    { path: 'GET /b', kind: 'changed' },
  ])
})

test('o que mudou nos mocks, contra os da coleção: o novo cuja rota já tem mock atualiza o que está lá', () => {
  // O mock de resposta fixa que vira código: o modelo o devolve como novo, e
  // aplicar reescreve o que está na rota.
  const mock = { target: 'r1', method: 'POST', path: '/login', name: '', code: '', replaces: '', error: null }
  const fixo = mockCompleto({ id: 'f1', collectionId: 'c1', method: 'POST', path: '/login', enabled: true })
  const outra = { ...mock, target: 'r2', path: '/outra' }
  assert.deepEqual(mudancasDosMocks({ mocks: [mock, outra] }, [fixo], 'f1'), [
    { path: 'POST /login', kind: 'changed' },
    { path: 'POST /outra', kind: 'new' },
  ])
  assert.deepEqual(mudancasDosMocks({ mocks: [mock] }, [fixo]), [{ path: 'POST /login', kind: 'changed' }])
})

test('aplicada e descartada se excluem, e só mexem na entrada dada', () => {
  const base: EntradaDoChat[] = [
    { id: 'a', at: '', prompt: 'p', status: 'ok' },
    { id: 'b', at: '', prompt: 'q', status: 'ok' },
  ]
  const aplicada = marcarAplicada(base, 'b')
  assert.deepEqual(aplicada[1], { id: 'b', at: '', prompt: 'q', status: 'ok', applied: true })
  assert.equal(aplicada[0], base[0])
  const descartada = marcarDescartada(aplicada, 'b')
  assert.deepEqual(descartada[1], { id: 'b', at: '', prompt: 'q', status: 'ok', discarded: true })
  assert.equal(situacaoDaResposta(aplicada[1], null), 'aplicada')
  assert.equal(situacaoDaResposta(descartada[1], 'b'), 'descartada')
  assert.equal(situacaoDaResposta(base[1], 'b'), 'pendente')
  assert.equal(situacaoDaResposta(base[0], 'b'), 'naoAplicada')
})

test('o teto: passando de 200, saem as mais antigas; juntar põe o do servidor primeiro, sem repetir', () => {
  const muitas = Array.from({ length: 205 }, (_, i): EntradaDoChat => ({ id: `e${i}`, at: '', prompt: '', status: 'ok' }))
  const dentro = comTeto(muitas)
  assert.equal(MAX_ENTRADAS_DO_CHAT, 200)
  assert.equal(dentro.length, 200)
  assert.equal(dentro[0].id, 'e5')
  assert.equal(dentro.at(-1)?.id, 'e204')
  const aplicadaNaMemoria = { ...muitas[1], applied: true }
  const juntas = juntarHistoricos(muitas.slice(0, 2), [aplicadaNaMemoria, muitas[7]])
  assert.deepEqual(
    juntas.map((e) => e.id),
    ['e0', 'e1', 'e7'],
  )
  assert.equal(juntas[1], aplicadaNaMemoria, 'a versão da memória é a mais nova')
})

test('o separador vem antes de uma conversa nova que não é a primeira', () => {
  const e: EntradaDoChat[] = [
    { id: 'a', at: '', prompt: '', status: 'ok', fresh: true },
    { id: 'b', at: '', prompt: '', status: 'ok' },
    { id: 'c', at: '', prompt: '', status: 'ok', fresh: true },
  ]
  assert.deepEqual([0, 1, 2].map((i) => separadorAntes(e, i)), [false, false, true])
})

test('a conversa recomeça quando os alvos ou as opções mudam; a ordem, o console e o serviço não contam', () => {
  const a = escolhaInicial({ requestIds: ['r1', 'r2'] })
  const chave = chaveDaConversa(a)
  assert.equal(chaveDaConversa({ ...a, requestIds: ['r2', 'r1'] }), chave, 'a ordem não importa')
  const comConsoleEServico = { ...a, incluirConsole: true, serviceId: 's1', preset: 'go' }
  assert.equal(chaveDaConversa(comConsoleEServico), chave)
  assert.notEqual(chaveDaConversa({ ...a, requestIds: ['r1'] }), chave)
  assert.notEqual(chaveDaConversa({ ...a, includeRequestBodies: true }), chave)
  assert.notEqual(chaveDaConversa({ ...a, includeExampleBodies: false }), chave)
  assert.notEqual(chaveDaConversa({ ...a, includeLastResponses: false }), chave)
  assert.equal(conversaRecomeca(null, chave), true, 'sem conversa em curso')
  assert.equal(conversaRecomeca(chave, chave), false)
  assert.equal(conversaRecomeca(chave, chaveDaConversa({ ...a, mockIds: ['m1'] })), true)
  const turnos = [{ prompt: 'p', output: 'o' }]
  const estado = { conversa: chave, geracao: { ...ESTADO_INICIAL_DO_CHAT.geracao, turnos } }
  assert.equal(turnosDoProximoEnvio(estado, chave), turnos)
  assert.deepEqual(turnosDoProximoEnvio(estado, 'outra'), [])
})

test('o resumo do contexto junta as partes presentes com " · "', () => {
  assert.equal(resumoDoContexto(['2 alvos', '', false, null, 'console']), '2 alvos · console')
})

test('o dono no servidor: o serviço ou o mock salvo; um novo não tem', () => {
  assert.deepEqual(donoNoServidor('servico:abc'), { tipo: 'servico', id: 'abc' })
  assert.deepEqual(donoNoServidor('mock:m9'), { tipo: 'mock', id: 'm9' })
  assert.equal(donoNoServidor('servico:novo:1'), null)
  assert.equal(donoNoServidor('mock:novo:3'), null)
  assert.equal(donoNoServidor('r1'), null)
})

// --- o armazém ---

/** A geração de mentira: cada chamada espera o teste dizer como termina. */
function geracaoFalsa() {
  const chamadas: { collectionId: string; pedido: MockGenerationRequest; handlers: GeracaoHandlers; fim: (f: FimDaGeracao) => void }[] = []
  const gerar = (collectionId: string, pedido: MockGenerationRequest, handlers: GeracaoHandlers) =>
    new Promise<FimDaGeracao>((resolve) => {
      chamadas.push({ collectionId, pedido, handlers, fim: resolve })
      handlers.signal?.addEventListener('abort', () => resolve({ tipo: 'cancelada' }))
    })
  return { gerar, chamadas }
}

/** As rotas `ai-chat` de mentira, com o que foi lido e gravado por dono. */
function apiFalsa(inicial: Record<string, EntradaDoChat[]> = {}) {
  const banco = new Map(Object.entries(inicial))
  const gravacoes: { dono: string; entradas: EntradaDoChat[] }[] = []
  const apagados: string[] = []
  const chave = (d: DonoNoServidor) => `${d.tipo}:${d.id}`
  let falharAoGravar = false
  let falharAoLer = false
  const api: ApiDoChat = {
    ler: async (d) => {
      if (falharAoLer) throw new Error('fora do ar')
      return banco.get(chave(d)) ?? []
    },
    gravar: async (d, entradas) => {
      if (falharAoGravar) throw new Error('fora do ar')
      gravacoes.push({ dono: chave(d), entradas })
      banco.set(chave(d), entradas)
    },
    apagar: async (d) => {
      apagados.push(chave(d))
      banco.delete(chave(d))
    },
  }
  return {
    api,
    banco,
    gravacoes,
    apagados,
    falharAoGravar: (v: boolean) => (falharAoGravar = v),
    falharAoLer: (v: boolean) => (falharAoLer = v),
  }
}

/** Espera as promessas pendentes andarem. */
const esvaziar = () => new Promise((r) => setTimeout(r, 0))

let ids = 0
function armazem(api: ApiDoChat, gerar: ReturnType<typeof geracaoFalsa>['gerar'], avisos: string[] = []) {
  return criarArmazemDoChat({
    gerar,
    api,
    agora: () => EM,
    novoId: () => `id${++ids}`,
    avisarFalhaAoGravar: () => avisos.push('gravar'),
    avisarFalhaAoLimpar: () => avisos.push('limpar'),
    textoDaCortada: () => 'cortada',
  })
}

function envio(campos: Partial<EnvioDoChat> & { texto?: string } = {}): EnvioDoChat {
  const escolha = escolhaInicial({ requestIds: ['r1'] })
  const texto = campos.texto ?? 'faça um CRUD'
  return {
    collectionId: 'c1',
    chave: chaveDaConversa(escolha),
    prompt: texto,
    montar: (turnos) => pedidoDeGeracao(escolha, texto, turnos, 'pt-BR'),
    targets: 1,
    console: false,
    alvos: ['r1'],
    local: false,
    provider: 'anthropic',
    mudancas: mudancasDosMocks,
    ...campos,
  }
}

test('o armazém: ler devolve o mesmo objeto enquanto nada muda, e a assinatura avisa cada mudança', () => {
  const { api } = apiFalsa()
  const a = armazem(api, geracaoFalsa().gerar)
  assert.equal(a.ler('mock:m1'), ESTADO_INICIAL_DO_CHAT, 'sem estado, o inicial')
  let avisos = 0
  const parar = a.assinar('mock:m1', () => avisos++)
  a.mudarPedido('mock:m1', 'oi')
  const depois = a.ler('mock:m1')
  assert.equal(depois.pedido, 'oi')
  assert.equal(a.ler('mock:m1'), depois, 'o mesmo objeto: o useSyncExternalStore não redesenha à toa')
  a.mudarPedido('mock:m1', 'oi')
  assert.equal(avisos, 1, 'nada mudou: ninguém é avisado')
  parar()
  a.mudarPedido('mock:m1', 'outro')
  assert.equal(avisos, 1, 'depois de parar, nada')
  // Os donos não se misturam.
  assert.equal(a.ler('mock:m2').pedido, '')
})

test('o armazém: o primeiro envio começa a conversa; o segundo manda o turno; mudar a escolha recomeça', async () => {
  const banco = apiFalsa()
  const g = geracaoFalsa()
  const a = armazem(banco.api, g.gerar)
  const dono = 'mock:m1'
  a.mudarPedido(dono, 'faça um CRUD')

  const primeiro = a.enviar(dono, envio())
  assert.equal(a.ler(dono).geracao.fase, 'gerando')
  assert.deepEqual(a.ler(dono).emCurso, { prompt: 'faça um CRUD', targets: 1, console: false, fresh: true })
  assert.equal(a.ler(dono).pedido, '', 'o campo esvazia ao enviar')
  assert.equal(await a.enviar(dono, envio()), null, 'uma de cada vez')
  assert.equal(g.chamadas.length, 1)
  assert.deepEqual(g.chamadas[0].pedido.turns, [])

  const mock = { target: 'r1', method: 'GET', path: '/a', name: 'A', code: 'x', replaces: '', error: null }
  g.chamadas[0].fim({ tipo: 'resultado', resultado: resultado({ mocks: [mock], notes: 'ok' }) })
  await primeiro
  await esvaziar()
  let e = a.ler(dono)
  assert.equal(e.emCurso, null)
  assert.equal(e.entradas.length, 1)
  assert.deepEqual(e.entradas[0].changes, [{ path: 'GET /a', kind: 'new' }])
  assert.equal(e.entradas[0].fresh, true)
  assert.equal(e.entradas[0].provider, 'anthropic')
  assert.equal(e.pendente?.entradaId, e.entradas[0].id)
  assert.deepEqual(e.pendente?.alvos, ['r1'])
  assert.deepEqual(banco.gravacoes.at(-1), { dono: 'mock:m1', entradas: e.entradas }, 'gravado no mock')

  // O segundo pedido, com a mesma escolha, continua a conversa.
  const segundo = a.enviar(dono, envio({ texto: 'agora com 404' }))
  assert.deepEqual(g.chamadas[1].pedido.turns, [{ prompt: 'faça um CRUD', output: 'saida-1' }])
  g.chamadas[1].fim({ tipo: 'resultado', resultado: resultado({ output: 'saida-2' }) })
  await segundo
  e = a.ler(dono)
  assert.equal(e.entradas[1].fresh, undefined, 'continua: sem separador')
  assert.equal(e.pendente?.entradaId, e.entradas[1].id, 'a pendente é só a última')
  assert.equal(situacaoDaResposta(e.entradas[0], e.pendente?.entradaId ?? null), 'naoAplicada')

  // Outra escolha (sem o corpo dos exemplos): a conversa recomeça, sem turnos.
  const outra = escolhaInicial({ requestIds: ['r1'], includeExampleBodies: false })
  const terceiro = a.enviar(dono, envio({ chave: chaveDaConversa(outra) }))
  assert.deepEqual(g.chamadas[2].pedido.turns, [])
  g.chamadas[2].fim({ tipo: 'resultado', resultado: resultado({ output: 'saida-3' }) })
  await terceiro
  assert.equal(a.ler(dono).entradas[2].fresh, true)
  assert.deepEqual(a.ler(dono).geracao.turnos, [{ prompt: 'faça um CRUD', output: 'saida-3' }])

  // "Nova conversa": o próximo envio vai sem turnos, com a mesma escolha.
  a.novaConversa(dono)
  assert.deepEqual(a.ler(dono).geracao.turnos, [])
  void a.enviar(dono, envio({ chave: chaveDaConversa(outra) }))
  assert.deepEqual(g.chamadas[3].pedido.turns, [])
  assert.equal(a.ler(dono).emCurso?.fresh, true)
})

test('o armazém: o erro vira entrada com a mensagem; a configuração mudada devolve o pedido sem entrada', async () => {
  const { api } = apiFalsa()
  const g = geracaoFalsa()
  const a = armazem(api, g.gerar)
  const dono = 'mock:m1'
  const p = a.enviar(dono, envio())
  g.chamadas[0].fim({ tipo: 'erro', mensagem: 'sem crédito', kind: 'auth' })
  await p
  let e = a.ler(dono)
  assert.equal(e.geracao.fase, 'falhou')
  assert.equal(e.geracao.erro?.kind, 'auth')
  assert.deepEqual(
    e.entradas.map((x) => [x.status, x.error]),
    [['error', 'sem crédito']],
  )
  assert.equal(e.pendente, null)

  const q = a.enviar(dono, envio({ texto: 'outro pedido' }))
  g.chamadas[1].fim({ tipo: 'erro', mensagem: 'mudou', kind: 'changed' })
  const fim = await q
  assert.equal(fim?.tipo, 'erro')
  e = a.ler(dono)
  assert.equal(e.entradas.length, 1, 'nada foi enviado: nada entra no histórico')
  assert.equal(e.pedido, 'outro pedido', 'o pedido volta ao campo')
  assert.equal(e.geracao.fase, 'pedindo')

  // A conexão que caiu sem resposta.
  const r = a.enviar(dono, envio())
  g.chamadas[2].fim({ tipo: 'cortada' })
  await r
  assert.equal(a.ler(dono).entradas.at(-1)?.error, 'cortada')
})

test('o armazém: cancelar vira entrada "cancelled" e devolve o texto ao campo vazio', async () => {
  const { api } = apiFalsa()
  const g = geracaoFalsa()
  const a = armazem(api, g.gerar)
  const p = a.enviar('mock:m1', envio({ texto: 'demorado' }))
  a.cancelar('mock:m1')
  assert.equal((await p)?.tipo, 'cancelada')
  const e = a.ler('mock:m1')
  assert.equal(e.entradas[0].status, 'cancelled')
  assert.equal(e.pedido, 'demorado')
  assert.equal(e.geracao.fase, 'pedindo')
})

test('o armazém: aplicar marca a resposta e tira a pendente; descartar a tira da conversa', async () => {
  const banco = apiFalsa()
  const g = geracaoFalsa()
  const a = armazem(banco.api, g.gerar)
  const dono = 'servico:s1'
  const p = a.enviar(dono, envio())
  g.chamadas[0].fim({ tipo: 'resultado', resultado: resultado() })
  await p
  const id = a.ler(dono).entradas[0].id
  a.aplicada(dono, id, 's1')
  let e = a.ler(dono)
  assert.equal(e.entradas[0].applied, true)
  assert.equal(e.pendente, null)
  assert.deepEqual(e.aplicadoNaSessao, { entradaId: id, serviceId: 's1' })
  await esvaziar()
  assert.equal(banco.gravacoes.at(-1)?.entradas[0].applied, true, 'regravado com o estado novo')
  assert.equal(banco.gravacoes.at(-1)?.dono, 'servico:s1')

  // A segunda resposta, descartada: sai da conversa com o modelo.
  const q = a.enviar(dono, envio({ texto: 'mais' }))
  g.chamadas[1].fim({ tipo: 'resultado', resultado: resultado({ output: 'saida-2' }) })
  await q
  assert.equal(a.ler(dono).geracao.turnos.length, 2)
  a.descartar(dono)
  e = a.ler(dono)
  assert.equal(e.entradas[1].discarded, true)
  assert.equal(e.pendente, null)
  assert.deepEqual(e.geracao.turnos, [{ prompt: 'faça um CRUD', output: 'saida-1' }])
})

test('o armazém: o histórico de um novo fica na memória e vai para o criado quando o dono muda', async () => {
  const banco = apiFalsa()
  const g = geracaoFalsa()
  const a = armazem(banco.api, g.gerar)
  let avisos = 0
  a.assinar('servico:novo:1', () => avisos++)
  const p = a.enviar('servico:novo:1', envio())
  g.chamadas[0].fim({ tipo: 'resultado', resultado: resultado() })
  await p
  await esvaziar()
  assert.equal(banco.gravacoes.length, 0, 'um novo não tem onde gravar')
  const id = a.ler('servico:novo:1').entradas[0].id
  a.aplicada('servico:novo:1', id, 'nv')

  // Criado: o workspace troca o id da aba, e o chat vai junto.
  const antes = avisos
  a.moverDono('servico:novo:1', 'servico:nv')
  assert.ok(avisos > antes, 'quem assinava o antigo fica sabendo')
  assert.equal(a.ler('servico:novo:1'), ESTADO_INICIAL_DO_CHAT)
  await esvaziar()
  await esvaziar()
  const e = a.ler('servico:nv')
  assert.equal(e.historico, 'lido')
  assert.equal(e.entradas[0].applied, true)
  assert.deepEqual(e.geracao.turnos, [{ prompt: 'faça um CRUD', output: 'saida-1' }], 'a conversa continua')
  assert.deepEqual(
    banco.gravacoes.map((x) => [x.dono, x.entradas.length]),
    [['servico:nv', 1]],
    'gravado no serviço criado',
  )
})

test('o armazém: a mudança de dono que cai num dono com histórico junta os dois', async () => {
  const velha: EntradaDoChat = { id: 'v1', at: '', prompt: 'antiga', status: 'ok' }
  const banco = apiFalsa({ 'mock:m5': [velha] })
  const g = geracaoFalsa()
  const a = armazem(banco.api, g.gerar)
  await a.garantirHistorico('mock:m5')
  const p = a.enviar('mock:novo:2', envio())
  g.chamadas[0].fim({ tipo: 'resultado', resultado: resultado() })
  await p
  a.moverDono('mock:novo:2', 'mock:m5')
  await esvaziar()
  await esvaziar()
  assert.deepEqual(
    a.ler('mock:m5').entradas.map((x) => x.prompt),
    ['antiga', 'faça um CRUD'],
  )
  assert.equal(banco.banco.get('mock:m5')?.length, 2)
})

test('o armazém: o histórico gravado volta do servidor, junto com o que já se pediu na memória', async () => {
  const velha: EntradaDoChat = { id: 'v1', at: '2026-12-20T10:00:00Z', prompt: 'antiga', status: 'ok', applied: true }
  const banco = apiFalsa({ 'servico:s1': [velha] })
  const a = armazem(banco.api, geracaoFalsa().gerar)
  const lendo = a.garantirHistorico('servico:s1')
  assert.equal(a.ler('servico:s1').historico, 'lendo')
  await lendo
  assert.deepEqual(a.ler('servico:s1').entradas, [velha])
  assert.equal(a.ler('servico:s1').pendente, null, 'uma resposta de antes não se aplica')
  // De novo, nada: lê uma vez por dono.
  banco.banco.set('servico:s1', [])
  await a.garantirHistorico('servico:s1')
  assert.deepEqual(a.ler('servico:s1').entradas, [velha])
  // Um novo não tem o que ler.
  await a.garantirHistorico('servico:novo:4')
  assert.equal(a.ler('servico:novo:4').historico, 'naoLido')
})

test('o armazém: a falha ao ler marca o histórico; a falha ao gravar avisa uma vez e não para a geração', async () => {
  const banco = apiFalsa()
  const g = geracaoFalsa()
  const avisos: string[] = []
  const a = armazem(banco.api, g.gerar, avisos)
  banco.falharAoLer(true)
  await a.garantirHistorico('mock:m1')
  assert.equal(a.ler('mock:m1').historico, 'falhou')
  assert.deepEqual(avisos, [], 'sem nada a gravar, a leitura que falha não avisa')

  // Com a leitura falhando, nada é gravado por cima do que o servidor tem.
  const p = a.enviar('mock:m1', envio())
  g.chamadas[0].fim({ tipo: 'resultado', resultado: resultado() })
  await p
  await esvaziar()
  assert.equal(banco.gravacoes.length, 0, 'o PUT troca a lista inteira: sem a leitura, ele apagaria o resto')
  assert.deepEqual(avisos, ['gravar'])

  // A leitura volta, a gravação falha: o aviso não se repete.
  banco.falharAoLer(false)
  banco.falharAoGravar(true)
  for (const fim of [resultado(), resultado({ output: 'b' })]) {
    const p = a.enviar('mock:m1', envio())
    g.chamadas.at(-1)?.fim({ tipo: 'resultado', resultado: fim })
    await p
    await esvaziar()
  }
  assert.deepEqual(avisos, ['gravar'], 'uma vez só')
  assert.equal(a.ler('mock:m1').entradas.length, 3, 'a conversa segue')
  assert.equal(a.ler('mock:m1').historico, 'lido')
})

test('o armazém: o aviso da falha ao gravar, ao ler o que há para gravar e ao limpar leva o erro, para a tela dizer a causa', async () => {
  const causas: [string, string][] = []
  const montado = (dono: 'gravar' | 'ler' | 'apagar') => {
    const falha = async () => {
      throw new Error(`causa ao ${dono}`)
    }
    return criarArmazemDoChat({
      gerar: geracaoFalsa().gerar,
      api: { ...apiFalsa().api, [dono]: falha },
      avisarFalhaAoGravar: (err) => causas.push(['gravar', (err as Error).message]),
      avisarFalhaAoLimpar: (err) => causas.push(['limpar', (err as Error).message]),
    })
  }
  const entrada: EntradaDoChat = { id: 'e1', at: EM.toISOString(), prompt: 'x', status: 'ok' }
  for (const dono of ['gravar', 'ler'] as const) {
    montado(dono).registrar('mock:m1', [entrada])
    await esvaziar()
  }
  await montado('apagar').limpar('mock:m1')
  assert.deepEqual(causas, [
    ['gravar', 'causa ao gravar'],
    ['gravar', 'causa ao ler'],
    ['limpar', 'causa ao apagar'],
  ])
})

test('entradasDaConversa: o pedido inicial e a resposta de uma conversa do diálogo viram o histórico do criado', () => {
  let n = 0
  const extra = { em: EM, novoId: () => `c${++n}` }
  // Um pedido só: uma entrada, aplicada, com as notas e o que mudou.
  const uma = entradasDaConversa(
    {
      turnos: [{ prompt: 'um servidor', output: 'saida-1' }],
      pedido: 'um servidor',
      resultado: resultado({ notes: 'Fiz o servidor.', warnings: ['aviso'] }),
      alvos: 2,
      provider: 'openai',
    },
    [{ path: 'server.js', kind: 'new' }],
    extra,
  )
  assert.deepEqual(uma, [
    {
      id: 'c1',
      at: EM.toISOString(),
      prompt: 'um servidor',
      status: 'ok',
      targets: 2,
      fresh: true,
      notes: 'Fiz o servidor.',
      warnings: ['aviso'],
      provider: 'openai',
      model: 'claude-x',
      durationMs: 1235,
      changes: [{ path: 'server.js', kind: 'new' }],
      applied: true,
    },
  ])
  // Com um ajuste antes de criar: o primeiro pedido entra com as notas lidas
  // da saída crua, sem estar aplicado; o último é o gravado.
  const duas = entradasDaConversa(
    {
      turnos: [
        { prompt: 'um servidor', output: '{"notes":"Primeira versão.","files":[]}' },
        { prompt: 'com paginação', output: 'saida-2' },
      ],
      pedido: 'com paginação',
      resultado: resultado({ output: 'saida-2', notes: 'Com paginação.' }),
      alvos: 1,
    },
    [{ path: 'GET /itens', kind: 'new' }],
    extra,
  )
  assert.deepEqual(
    duas.map((e) => [e.prompt, e.notes, e.applied ?? false, e.fresh ?? false]),
    [
      ['um servidor', 'Primeira versão.', false, true],
      ['com paginação', 'Com paginação.', true, false],
    ],
  )
  // A saída que o modelo não devolveu não vira turno: o pedido gravado entra assim mesmo.
  const semSaida = entradasDaConversa(
    { turnos: [], pedido: 'direto', resultado: resultado({ output: '' }), alvos: 0 },
    [],
    extra,
  )
  assert.deepEqual(semSaida.map((e) => [e.prompt, e.applied, e.fresh]), [['direto', true, true]])
})

test('o armazém: registrar acrescenta ao histórico o que foi feito fora do chat, sem perder o que o servidor tinha', async () => {
  const velha: EntradaDoChat = { id: 'v1', at: '2026-12-20T10:00:00Z', prompt: 'antiga', status: 'ok', applied: true }
  const banco = apiFalsa({ 'mock:m1': [velha] })
  const a = armazem(banco.api, geracaoFalsa().gerar)
  const nova: EntradaDoChat = { id: 'n1', at: EM.toISOString(), prompt: 'pelo diálogo', status: 'ok', applied: true }
  // O dono nunca foi aberto na tela: a gravação lê primeiro, junta e grava.
  a.registrar('mock:m1', [nova])
  await esvaziar()
  await esvaziar()
  assert.deepEqual(a.ler('mock:m1').entradas.map((e) => e.id), ['v1', 'n1'])
  assert.deepEqual(banco.banco.get('mock:m1')?.map((e) => e.id), ['v1', 'n1'])
  // Um dono recém-criado, sem histórico: grava só as novas.
  a.registrar('servico:s9', [nova])
  await esvaziar()
  await esvaziar()
  assert.deepEqual(banco.banco.get('servico:s9')?.map((e) => e.id), ['n1'])
  // Nada a registrar: nada muda.
  const antes = banco.gravacoes.length
  a.registrar('servico:s9', [])
  await esvaziar()
  assert.equal(banco.gravacoes.length, antes)
})

test('o armazém: limpar apaga no servidor e zera a conversa, sem tocar no texto do campo', async () => {
  const banco = apiFalsa()
  const g = geracaoFalsa()
  const a = armazem(banco.api, g.gerar)
  const p = a.enviar('mock:m1', envio())
  g.chamadas[0].fim({ tipo: 'resultado', resultado: resultado() })
  await p
  a.mudarPedido('mock:m1', 'rascunho do próximo')
  await a.limpar('mock:m1')
  const e = a.ler('mock:m1')
  assert.deepEqual(e.entradas, [])
  assert.equal(e.pendente, null)
  assert.deepEqual(e.geracao.turnos, [])
  assert.equal(e.conversa, null)
  assert.equal(e.pedido, 'rascunho do próximo')
  assert.deepEqual(banco.apagados, ['mock:m1'])
  assert.equal(banco.banco.has('mock:m1'), false, 'a gravação em fila não volta depois do apagar')
})

test('o armazém: o foco pedido escreve o pedido só no campo vazio (ou trocando) e liga o console', () => {
  const a = armazem(apiFalsa().api, geracaoFalsa().gerar)
  a.pedirFoco('servico:s1', { pedido: 'Corrija o erro do console.', console: true })
  let e = a.ler('servico:s1')
  assert.equal(e.focoPedido, true)
  assert.equal(e.pedido, 'Corrija o erro do console.')
  assert.equal(e.consoleEscolhido, true)
  a.consumirFoco('servico:s1')
  assert.equal(a.ler('servico:s1').focoPedido, false)
  a.mudarPedido('servico:s1', 'meu texto')
  a.pedirFoco('servico:s1', { pedido: 'outro' })
  assert.equal(a.ler('servico:s1').pedido, 'meu texto', 'o que a pessoa escreveu fica')
  a.pedirFoco('servico:s1', { pedido: 'outro', trocar: true })
  e = a.ler('servico:s1')
  assert.equal(e.pedido, 'outro')
})

test('o armazém: esquecer cancela a geração em curso e volta ao estado inicial', async () => {
  const g = geracaoFalsa()
  const a = armazem(apiFalsa().api, g.gerar)
  const p = a.enviar('mock:novo:9', envio())
  a.esquecer('mock:novo:9')
  assert.equal((await p)?.tipo, 'cancelada')
  assert.equal(a.ler('mock:novo:9'), ESTADO_INICIAL_DO_CHAT)
})

// --- as rotas ai-chat ---

const fetchOriginal = globalThis.fetch
afterEach(() => {
  globalThis.fetch = fetchOriginal
})

function servidor(resposta: (metodo: string, url: string, corpo: unknown) => Response) {
  const pedidos: { metodo: string; url: string; corpo: unknown }[] = []
  globalThis.fetch = (async (url: string, init: RequestInit = {}) => {
    const p = {
      metodo: init.method ?? 'GET',
      url,
      corpo: typeof init.body === 'string' ? JSON.parse(init.body) : undefined,
    }
    pedidos.push(p)
    return resposta(p.metodo, url, p.corpo)
  }) as typeof fetch
  return pedidos
}

const json = (corpo: unknown, status = 200) =>
  new Response(JSON.stringify(corpo), { status, headers: { 'Content-Type': 'application/json' } })

test('apiChatDeIA: lê, grava a lista inteira e apaga, no caminho do serviço ou do mock', async () => {
  const entrada: EntradaDoChat = { id: 'e1', at: EM.toISOString(), prompt: 'p', status: 'ok', changes: [{ path: 'a', kind: 'new' }] }
  const pedidos = servidor((metodo, _url, corpo) =>
    metodo === 'DELETE' ? new Response(null, { status: 204 }) : json(metodo === 'PUT' ? corpo : { entries: [entrada] }),
  )
  assert.deepEqual(await apiChatDeIA.ler({ tipo: 'servico', id: 's/1' }), [entrada])
  assert.deepEqual(await apiChatDeIA.gravar({ tipo: 'mock', id: 'm1' }, [entrada]), [entrada])
  await apiChatDeIA.apagar({ tipo: 'mock', id: 'm1' })
  assert.deepEqual(
    pedidos.map((p) => [p.metodo, p.url]),
    [
      ['GET', '/api/services/s%2F1/ai-chat'],
      ['PUT', '/api/mocks/m1/ai-chat'],
      ['DELETE', '/api/mocks/m1/ai-chat'],
    ],
  )
  assert.deepEqual(pedidos[1].corpo, { entries: [entrada] }, 'o corpo do PUT é a lista inteira')
})

test('apiChatDeIA: o erro sobe com a mensagem do servidor (o 403 do cliente MCP, o 404)', async () => {
  servidor(() => json({ error: 'proibido para o MCP', kind: '' }, 403))
  await assert.rejects(apiChatDeIA.ler({ tipo: 'mock', id: 'm1' }), /proibido para o MCP/)
  servidor(() => json({ error: 'não existe' }, 404))
  await assert.rejects(apiChatDeIA.apagar({ tipo: 'servico', id: 'x' }), (err: { status?: number }) => err.status === 404)
})

test('entradasLidas: só as entradas inteiras, e cada campo só com o tipo certo', () => {
  const lidas = entradasLidas({
    entries: [
      { id: 'a', at: 't', prompt: 'p', status: 'ok', notes: 'n', warnings: ['w', 3], changes: [{ path: 'x', kind: 'new' }, { path: 'y', kind: 'outro' }], applied: true, targets: 2, futuro: 1 },
      { id: 'b', at: 't', prompt: 'p', status: 'desconhecido' },
      { at: 't', prompt: 'p', status: 'ok' },
      null,
      { id: 'c', at: 't', prompt: 'p', status: 'cancelled', durationMs: 'x', fresh: 'sim' },
    ],
  })
  assert.deepEqual(lidas, [
    { id: 'a', at: 't', prompt: 'p', status: 'ok', notes: 'n', warnings: ['w'], changes: [{ path: 'x', kind: 'new' }], targets: 2, applied: true },
    { id: 'c', at: 't', prompt: 'p', status: 'cancelled' },
  ])
  assert.deepEqual(entradasLidas({}), [])
  assert.deepEqual(entradasLidas(null), [])
})
