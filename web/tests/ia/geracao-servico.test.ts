// Geração com IA para serviços em contêiner fora do React (criação, atualização
// de arquivos, recorte do console, corpo do pedido e leitura do resultado).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ApiError } from '../../src/lib/api.ts'
import { eventoDaGeracao } from '../../src/lib/api-ia.ts'
import { escolhaInicial, pedidoDeGeracao, turnosParaEnvio } from '../../src/lib/geracao.ts'
import { aplicarServico, type ApiDoServicoGerado } from '../../src/lib/geracao-acoes.ts'
import {
  alvosGravados,
  arquivoEmDestaque,
  arquivosAplicados,
  escolhaDoServico,
  estadoPedeCorrecao,
  marcadasAoAbrirOServico,
  marcasDosArquivos,
  rascunhoMuda,
  servicoGerado,
  tetoFechaODestinoServico,
  textoDoConsole,
} from '../../src/lib/geracao-servico.ts'
import type { GeneratedService } from '../../src/lib/ia-types.ts'
import { servicoCompleto } from '../../src/lib/servicos.ts'
import type { MockService, ServicePreset, ServiceStatus, ServiceWithStatus } from '../../src/lib/servicos-types.ts'

const NODE: ServicePreset = {
  id: 'node',
  name: 'Node.js',
  image: 'node:22-alpine',
  imageSizeMB: 60,
  port: 8080,
  env: [{ name: 'NODE_ENV', value: 'development' }],
  memoryMiB: 256,
  manifests: ['package.json'],
  files: [{ path: 'server.js', content: '// o exemplo' }],
  readyTimeoutSec: 30,
}

const gerado = (campos: Partial<GeneratedService> = {}): GeneratedService => ({
  serviceId: '',
  preset: 'node',
  name: 'loja',
  files: [{ path: 'server.js', content: 'require("node:http")' }],
  remove: [],
  ...campos,
})

const status = (state: ServiceStatus['state'] = 'stopped', serviceId = 'svc'): ServiceStatus => ({
  serviceId,
  state,
  since: '2026-12-21T00:00:00Z',
})

// --- o serviço montado ---

test('servicoGerado: a predefinição com o nome livre, o prefixo / no primeiro e os arquivos gerados no lugar do exemplo', () => {
  const s = servicoGerado(NODE, 'c1', { nomes: [], prefixos: [] }, gerado())
  assert.equal(s.name, 'loja-1')
  assert.equal(s.pathPrefix, '/')
  assert.equal(s.stripPrefix, undefined)
  assert.equal(s.mode, 'preset')
  assert.equal(s.preset, 'node')
  assert.equal(s.image, 'node:22-alpine')
  assert.equal(s.port, 8080)
  assert.equal(s.collectionId, 'c1')
  assert.deepEqual(s.env, [{ name: 'NODE_ENV', value: 'development' }])
  assert.deepEqual(s.files, [{ path: 'server.js', content: 'require("node:http")' }])
  assert.equal(s.approved, true, 'criado pela tela, nasce aprovado')
})

test('servicoGerado: com a raiz ocupada, o prefixo é /<nome> e é tirado antes de encaminhar; o nome não repete', () => {
  const s = servicoGerado(NODE, 'c1', { nomes: ['loja-1'], prefixos: ['/', '/pagamentos'] }, gerado())
  assert.equal(s.name, 'loja-2')
  assert.equal(s.pathPrefix, '/loja-2')
  assert.equal(s.stripPrefix, true)
  // Sem nome sugerido, o da predefinição.
  assert.equal(servicoGerado(NODE, 'c1', { nomes: [], prefixos: [] }, gerado({ name: ' ' })).name, 'node-1')
})

// --- os arquivos ---

test('arquivosAplicados: substitui pelo caminho (o executável fica), acrescenta no fim e remove', () => {
  const atuais = [
    { path: 'server.js', content: 'velho' },
    { path: 'start.sh', content: 'echo', executable: true },
    { path: 'lib/antigo.js', content: 'x' },
  ]
  const r = arquivosAplicados(
    atuais,
    [
      { path: 'start.sh', content: 'echo novo' },
      { path: 'lib/dados.js', content: 'module.exports = []' },
    ],
    ['lib/antigo.js', 'nao-existe.js'],
  )
  assert.deepEqual(r, [
    { path: 'server.js', content: 'velho' },
    { path: 'start.sh', content: 'echo novo', executable: true },
    { path: 'lib/dados.js', content: 'module.exports = []' },
  ])
  // O que o próprio rascunho escreveu não sai, mesmo listado para remover.
  assert.deepEqual(arquivosAplicados(atuais.slice(0, 1), [{ path: 'server.js', content: 'n' }], ['server.js']), [
    { path: 'server.js', content: 'n' },
  ])
  // Os atuais não são mexidos no lugar.
  assert.equal(atuais[1].content, 'echo')
})

test('marcasDosArquivos: no novo, tudo novo; na revisão, igual, alterado, removido e novo, na ordem da aba', () => {
  assert.deepEqual(
    marcasDosArquivos(null, gerado()).map((a) => [a.path, a.marca]),
    [['server.js', 'novo']],
  )
  const atuais = [
    { path: 'server.js', content: 'a' },
    { path: 'package.json', content: '{}' },
    { path: 'velho.js', content: 'v' },
    { path: 'README.md', content: 'r' },
  ]
  const arquivos = marcasDosArquivos(atuais, {
    files: [
      { path: 'server.js', content: 'b' },
      { path: 'package.json', content: '{}' },
      { path: 'novo.js', content: 'n' },
    ],
    remove: ['velho.js'],
  })
  assert.deepEqual(
    arquivos.map((a) => [a.path, a.marca]),
    [
      ['server.js', 'alterado'],
      ['package.json', 'igual'],
      ['velho.js', 'removido'],
      ['README.md', 'igual'],
      ['novo.js', 'novo'],
    ],
  )
  const alterado = arquivos[0]
  assert.equal(alterado.antes, 'a')
  assert.equal(alterado.depois, 'b')
  assert.equal(arquivos[2].depois, '')
  assert.equal(rascunhoMuda(arquivos), true)
  assert.equal(arquivoEmDestaque(arquivos), 'server.js')
  // Um rascunho que só repete o que já está salvo não muda nada.
  const nada = marcasDosArquivos(atuais, { files: [{ path: 'server.js', content: 'a' }], remove: [] })
  assert.equal(rascunhoMuda(nada), false)
  assert.equal(arquivoEmDestaque(nada), 'server.js')
  assert.equal(arquivoEmDestaque([]), null)
})

// --- o console ---

test('textoDoConsole: "[fonte] texto", da mais velha para a mais nova, as últimas 200 linhas', () => {
  const linhas = Array.from({ length: 250 }, (_, i) => ({ src: i % 2 ? ('stderr' as const) : ('stdout' as const), text: `linha ${i}` }))
  const texto = textoDoConsole(linhas)
  const saida = texto.split('\n')
  assert.equal(saida.length, 200)
  assert.equal(saida[0], '[stdout] linha 50')
  assert.equal(saida[199], '[stderr] linha 249')
  assert.equal(textoDoConsole([]), '')
})

test('textoDoConsole: passando de 16 KiB, ficam as linhas do fim; a linha que não cabe não vai nem em parte', () => {
  const grande = 'x'.repeat(1000)
  const linhas = Array.from({ length: 40 }, (_, i) => ({ src: 'resqui' as const, text: `${i} ${grande}` }))
  const texto = textoDoConsole(linhas)
  assert.ok(new TextEncoder().encode(texto).length <= 16 << 10)
  assert.ok(texto.endsWith(`[resqui] 39 ${grande}`), 'a última linha inteira')
  assert.ok(texto.split('\n')[0].startsWith('[resqui] '), 'o corte é por linha inteira')
  assert.ok(!texto.includes('[resqui] 20 '), 'as mais velhas saíram')
  // Uma linha maior que o teto não vai, nem o fim dela: cortada no meio,
  // levaria um pedaço de um valor escondido que o servidor já não reconhece.
  const segredo = 'valor-escondido-inventado'
  const enorme = `${'x'.repeat(100)}${segredo}${'y'.repeat((16 << 10) - 20)}`
  assert.equal(textoDoConsole([{ src: 'stderr', text: enorme }]), '')
  // As linhas mais novas que cabem continuam indo; a enorme e as mais velhas, não.
  const comResto = textoDoConsole([
    { src: 'stdout', text: 'velha' },
    { src: 'stderr', text: enorme },
    { src: 'stderr', text: 'Error: a última' },
  ])
  assert.equal(comResto, '[stderr] Error: a última')
})

test('tetoFechaODestinoServico: só para um serviço novo; rever um que existe nunca esbarra no teto', () => {
  // Serviço novo: fecha quando a coleção já tem o máximo.
  assert.equal(tetoFechaODestinoServico('', undefined, 3, 4), false)
  assert.equal(tetoFechaODestinoServico('', undefined, 4, 4), true)
  // Revendo um serviço (o da escolha): aberto mesmo no teto.
  assert.equal(tetoFechaODestinoServico('svc-1', undefined, 4, 4), false)
  // O diálogo abriu para rever e a pessoa trocou para o destino mocks (a
  // escolha fica sem serviço): a volta ao destino serviço continua aberta.
  assert.equal(tetoFechaODestinoServico('', 'svc-1', 4, 4), false)
})

test('estadoPedeCorrecao: failed e exited pedem; o resto não', () => {
  assert.equal(estadoPedeCorrecao('failed'), true)
  assert.equal(estadoPedeCorrecao('exited'), true)
  for (const e of ['ready', 'building', 'stopped', 'needs-image', '', null, undefined]) assert.equal(estadoPedeCorrecao(e), false)
})

// --- o pedido ---

test('escolhaDoServico: só as requisições dadas, até 20, só requisições; a correção já liga o console', () => {
  const ids = Array.from({ length: 25 }, (_, i) => `r${i}`)
  assert.deepEqual(escolhaDoServico([]).requestIds, [], 'nada dado, nada marcado')
  const novo = escolhaDoServico(ids)
  assert.equal(novo.destino, 'servico')
  assert.deepEqual(novo.requestIds, ids.slice(0, 20))
  assert.deepEqual(novo.mockIds, [])
  assert.equal(novo.serviceId, '')
  assert.equal(novo.preset, '')
  assert.equal(novo.incluirConsole, false)
  assert.equal(novo.includeExampleBodies, true)
  assert.equal(novo.includeLastResponses, true)
  assert.equal(novo.includeRequestBodies, false)
  const comLinguagem = escolhaDoServico(['r1'], { preset: 'go' })
  assert.equal(comLinguagem.preset, 'go')
  const corrigir = escolhaDoServico(['r1'], { serviceId: 'svc_1', erro: true })
  assert.equal(corrigir.serviceId, 'svc_1')
  assert.equal(corrigir.incluirConsole, true)
  // Sem serviço salvo não há console: a opção não vale num serviço novo.
  assert.equal(escolhaDoServico([], { erro: true }).incluirConsole, false)
  // O destino de sempre continua sem nada disso.
  const mocks = escolhaInicial({ requestIds: ['r1'], mockIds: ['m1'] })
  assert.equal(mocks.destino, 'mocks')
  assert.deepEqual(mocks.mockIds, ['m1'])
})

test('ao abrir o destino serviço: um serviço novo sem requisição não marca nada; com ela, só ela; a revisão espera os gravados', () => {
  // O cartão "Gerar com IA" e o "Gerar mocks com IA" da lista de mocks.
  assert.deepEqual(marcadasAoAbrirOServico({ servico: {} }), [])
  assert.deepEqual(marcadasAoAbrirOServico({}), [])
  assert.deepEqual(escolhaDoServico(marcadasAoAbrirOServico({ servico: {} }), {}).requestIds, [])
  // Vindo de uma requisição (e trocando para o destino serviço): só ela.
  assert.deepEqual(marcadasAoAbrirOServico({ requestIds: ['r3'] }), ['r3'])
  assert.deepEqual(marcadasAoAbrirOServico({ requestIds: ['r3'], servico: { preset: 'go' } }), ['r3'])
  // Revisão: nada até a lista de serviços chegar com os `aiTargets`.
  assert.deepEqual(marcadasAoAbrirOServico({ requestIds: ['r3'], servico: { serviceId: 'svc_1' } }), [])
})

test('alvosGravados: os da última geração que ainda existem, na ordem da árvore, até 20', () => {
  const arvore = ['r0', 'r1', 'r2', 'r3']
  assert.deepEqual(alvosGravados(['r2', 'r0'], arvore), ['r0', 'r2'], 'na ordem da árvore')
  assert.deepEqual(alvosGravados(['r1', 'apagada'], arvore), ['r1'], 'a requisição apagada não volta')
  assert.deepEqual(alvosGravados(undefined, arvore), [], 'serviço sem aiTargets: nada marcado')
  assert.deepEqual(alvosGravados([], arvore), [])
  const muitas = Array.from({ length: 30 }, (_, i) => `r${i}`)
  assert.deepEqual(alvosGravados(muitas, muitas), muitas.slice(0, 20), 'até o teto')
  // A escolha de uma revisão com eles.
  const revisao = escolhaDoServico(alvosGravados(['r3', 'r1'], arvore), { serviceId: 'svc_1' })
  assert.deepEqual(revisao.requestIds, ['r1', 'r3'])
  assert.equal(revisao.serviceId, 'svc_1')
})

test('pedidoDeGeracao: no destino serviço vai `service` — a linguagem no novo, o serviço e o console na revisão', () => {
  const novo = pedidoDeGeracao(escolhaDoServico(['r1', 'r2']), 'um servidor', [], 'pt-BR')
  assert.deepEqual(novo.service, { preset: '' })
  assert.deepEqual(novo.requestIds, ['r1', 'r2'])
  assert.deepEqual(novo.mockIds, [])
  assert.deepEqual(pedidoDeGeracao(escolhaDoServico([], { preset: 'bun' }), 'p', [], 'pt-BR').service, { preset: 'bun' })

  const revisao = escolhaDoServico([], { serviceId: 'svc_9f2', erro: true })
  const console = '[stderr] npm error 404'
  assert.deepEqual(pedidoDeGeracao(revisao, 'corrija', [], 'pt-BR', undefined, console).service, {
    serviceId: 'svc_9f2',
    console,
  })
  // Com a opção desligada, o console não vai, mesmo se a foto existir.
  assert.deepEqual(
    pedidoDeGeracao({ ...revisao, incluirConsole: false }, 'corrija', [], 'pt-BR', undefined, console).service,
    { serviceId: 'svc_9f2' },
  )
  // A geração de mocks não leva o campo.
  assert.equal('service' in pedidoDeGeracao(escolhaInicial({ requestIds: ['r1'] }), 'p', [], 'pt-BR'), false)
})

test('turnos: o destino serviço manda só os 2 mais recentes; o de mocks, até 6', () => {
  const turnos = Array.from({ length: 5 }, (_, i) => ({ prompt: `p${i}`, output: `o${i}` }))
  assert.deepEqual(
    pedidoDeGeracao(escolhaDoServico(['r1']), 'p', turnos, 'pt-BR').turns.map((x) => x.prompt),
    ['p3', 'p4'],
  )
  assert.equal(pedidoDeGeracao(escolhaInicial({ requestIds: ['r1'] }), 'p', turnos, 'pt-BR').turns.length, 5)
  assert.equal(turnosParaEnvio(turnos, 'servico').length, 2)
})

// --- o resultado ---

test('resultadoLido copia `service`: os arquivos só com caminho e conteúdo, toda lista presente', () => {
  const corpo = {
    mocks: [],
    state: '',
    service: {
      serviceId: '',
      preset: 'node',
      name: 'loja',
      files: [{ path: 'server.js', content: 'x', error: null }, { path: '', content: 'sem caminho' }, 7],
      remove: ['a.js', 3],
    },
    notes: 'n',
    warnings: [],
    output: '{}',
    model: 'm',
    usage: {},
    durationMs: 10,
  }
  const e = eventoDaGeracao('result', JSON.stringify(corpo))
  assert.ok(e && e.tipo === 'result')
  if (e?.tipo !== 'result') return
  assert.deepEqual(e.resultado.service, {
    serviceId: '',
    preset: 'node',
    name: 'loja',
    files: [{ path: 'server.js', content: 'x' }],
    remove: ['a.js'],
  })
  // Sem o campo (a geração de mocks), o resultado continua sem ele.
  const mocks = eventoDaGeracao('result', '{"mocks":[]}')
  assert.ok(mocks?.tipo === 'result' && !('service' in mocks.resultado))
  // Campos ausentes viram listas e textos vazios.
  const vazio = eventoDaGeracao('result', '{"service":{}}')
  assert.ok(vazio?.tipo === 'result')
  if (vazio?.tipo === 'result') {
    assert.deepEqual(vazio.resultado.service, { serviceId: '', preset: '', name: '', files: [], remove: [] })
  }
})

// --- o "Criar serviço" e o "Atualizar serviço" ---

type Chamada = { rota: string; corpo?: MockService }

/** Uma API de serviços em memória, que grava cada chamada. */
function apiDuble(salvo: MockService | null = null, falha?: (rota: string) => Error | null) {
  const chamadas: Chamada[] = []
  const responder = (rota: string, servico: MockService): ServiceWithStatus => {
    const erro = falha?.(rota)
    if (erro) throw erro
    return { service: { ...servico, id: servico.id || 'svc_novo' }, status: status('stopped', servico.id || 'svc_novo') }
  }
  const api: ApiDoServicoGerado = {
    list: async (collectionId) => {
      chamadas.push({ rota: `list ${collectionId}` })
      return [{ service: { name: 'loja-1', pathPrefix: '/' } }]
    },
    get: async (id) => {
      chamadas.push({ rota: `get ${id}` })
      if (!salvo) throw new ApiError('não existe', 404)
      return { service: salvo, status: status('failed', id) }
    },
    create: async (collectionId, servico) => {
      chamadas.push({ rota: `create ${collectionId}`, corpo: servico })
      return responder('create', servico)
    },
    update: async (id, servico) => {
      chamadas.push({ rota: `update ${id}`, corpo: servico })
      return responder('update', servico)
    },
  }
  return { api, chamadas }
}

test('aplicarServico cria: lê os ocupados na hora, monta pela predefinição e grava com POST', async () => {
  const { api, chamadas } = apiDuble()
  const fim = await aplicarServico(api, { collectionId: 'c1', gerado: gerado(), preset: NODE, alvos: ['r1', 'r2'] })
  assert.equal(fim.tipo, 'criado')
  assert.deepEqual(
    chamadas.map((c) => c.rota),
    ['list c1', 'create c1'],
  )
  const corpo = chamadas[1].corpo!
  assert.equal(corpo.name, 'loja-2', 'loja-1 já era de outro')
  assert.equal(corpo.pathPrefix, '/loja-2')
  assert.equal(corpo.stripPrefix, true)
  assert.equal(corpo.image, 'node:22-alpine')
  assert.deepEqual(corpo.files, [{ path: 'server.js', content: 'require("node:http")' }])
  assert.deepEqual(corpo.aiTargets, ['r1', 'r2'], 'os alvos da geração vão gravados')
  if (fim.tipo === 'criado') assert.equal(fim.servico.id, 'svc_novo')
  // Sem alvos (um serviço novo não chega a ser gerado assim, mas o POST grava o que vier).
  const vazio = apiDuble()
  await aplicarServico(vazio.api, { collectionId: 'c1', gerado: gerado(), preset: NODE, alvos: [] })
  assert.deepEqual(vazio.chamadas[1].corpo!.aiTargets, [])
})

test('aplicarServico atualiza: relê o salvo, mescla os arquivos e grava o serviço inteiro com PUT', async () => {
  const salvo = servicoCompleto({
    id: 'svc_1',
    collectionId: 'c1',
    name: 'loja-1',
    mode: 'preset',
    preset: 'node',
    image: 'node:22-alpine',
    env: [{ name: 'API_TOKEN', value: 'segredo', secret: true }],
    files: [
      { path: 'server.js', content: 'velho' },
      { path: 'package.json', content: '{}' },
      { path: 'lixo.js', content: 'l' },
    ],
  })
  const { api, chamadas } = apiDuble(salvo)
  let conferido: MockService | null = null
  const fim = await aplicarServico(api, {
    collectionId: 'c1',
    gerado: gerado({
      serviceId: 'svc_1',
      name: '',
      files: [
        { path: 'server.js', content: 'novo' },
        { path: 'lib/x.js', content: 'x' },
      ],
      remove: ['lixo.js'],
    }),
    preset: null,
    alvos: [],
    confirmar: (atual) => {
      conferido = atual
      return true
    },
  })
  assert.equal(fim.tipo, 'atualizado')
  assert.deepEqual(
    chamadas.map((c) => c.rota),
    ['get svc_1', 'update svc_1'],
  )
  assert.equal((conferido as MockService | null)?.id, 'svc_1', 'a confirmação recebe o salvo relido')
  const corpo = chamadas[1].corpo!
  assert.deepEqual(corpo.files, [
    { path: 'server.js', content: 'novo' },
    { path: 'package.json', content: '{}' },
    { path: 'lib/x.js', content: 'x' },
  ])
  // O resto do serviço fica como estava salvo: o nome, a imagem, o segredo.
  assert.equal(corpo.name, 'loja-1')
  assert.equal(corpo.image, 'node:22-alpine')
  assert.deepEqual(corpo.env, [{ name: 'API_TOKEN', value: 'segredo', secret: true }])
  assert.equal('aiTargets' in corpo, false, 'sem alvos e sem nada gravado, o campo não vai')
})

test('aplicarServico atualiza com alvos: grava os da geração no lugar dos que estavam', async () => {
  const salvo = servicoCompleto({
    id: 'svc_1',
    collectionId: 'c1',
    name: 'loja-1',
    files: [{ path: 'server.js', content: 'velho' }],
    aiTargets: ['r1', 'r2'],
  })
  const { api, chamadas } = apiDuble(salvo)
  const fim = await aplicarServico(api, {
    collectionId: 'c1',
    gerado: gerado({ serviceId: 'svc_1' }),
    preset: null,
    alvos: ['r3'],
  })
  assert.equal(fim.tipo, 'atualizado')
  assert.deepEqual(chamadas[1].corpo!.aiTargets, ['r3'])
  if (fim.tipo === 'atualizado') assert.deepEqual(fim.servico.aiTargets, ['r3'], 'a aba recebe o gravado')
})

test('aplicarServico atualiza sem alvos: o campo sai do corpo (nem o velho, nem lista vazia), e o servidor mantém', async () => {
  const salvo = servicoCompleto({
    id: 'svc_1',
    collectionId: 'c1',
    name: 'loja-1',
    files: [{ path: 'server.js', content: 'velho' }],
    aiTargets: ['r1', 'r2'],
  })
  const { api, chamadas } = apiDuble(salvo)
  const fim = await aplicarServico(api, {
    collectionId: 'c1',
    gerado: gerado({ serviceId: 'svc_1' }),
    preset: null,
    alvos: [],
  })
  assert.equal(fim.tipo, 'atualizado')
  const corpo = chamadas[1].corpo!
  assert.equal('aiTargets' in corpo, false)
  // O que vai pela rede: o JSON do corpo, sem a chave.
  assert.equal(JSON.stringify(corpo).includes('aiTargets'), false)
  assert.deepEqual(corpo.files, [{ path: 'server.js', content: 'require("node:http")' }])
})

test('aplicarServico: a pessoa desiste na confirmação da aba suja, e nada é gravado', async () => {
  const salvo = servicoCompleto({ id: 'svc_1', collectionId: 'c1', name: 'loja-1', files: [] })
  const { api, chamadas } = apiDuble(salvo)
  const fim = await aplicarServico(api, {
    collectionId: 'c1',
    gerado: gerado({ serviceId: 'svc_1' }),
    preset: null,
    alvos: [],
    confirmar: async () => false,
  })
  assert.deepEqual(fim, { tipo: 'desistiu' })
  assert.deepEqual(
    chamadas.map((c) => c.rota),
    ['get svc_1'],
  )
})

test('aplicarServico: o 409 e o 400 do servidor viram a mensagem do rascunho; sem predefinição não grava', async () => {
  const conflito = apiDuble(null, (rota) =>
    rota === 'create' ? new ApiError('a coleção já tem 4 serviços', 409) : null,
  )
  assert.deepEqual(await aplicarServico(conflito.api, { collectionId: 'c1', gerado: gerado(), preset: NODE, alvos: [] }), {
    tipo: 'erro',
    mensagem: 'a coleção já tem 4 serviços',
  })
  const salvo = servicoCompleto({ id: 'svc_1', collectionId: 'c1', name: 'loja-1', files: [] })
  const invalido = apiDuble(salvo, (rota) => (rota === 'update' ? new ApiError('arquivo inválido', 400) : null))
  const fim = await aplicarServico(invalido.api, { collectionId: 'c1', gerado: gerado({ serviceId: 'svc_1' }), preset: null, alvos: [] })
  assert.deepEqual(fim, { tipo: 'erro', mensagem: 'arquivo inválido' })
  // Um erro sem mensagem do servidor fica com a da tela.
  const mudo = apiDuble(null, () => new Error('rede'))
  const semMensagem = await aplicarServico(mudo.api, { collectionId: 'c1', gerado: gerado(), preset: NODE, alvos: [] })
  assert.equal(semMensagem.tipo, 'erro')
  if (semMensagem.tipo === 'erro') assert.ok(semMensagem.mensagem.length > 0)
  // Sem a predefinição da linguagem, nada sai para o servidor.
  const sem = apiDuble()
  const r = await aplicarServico(sem.api, { collectionId: 'c1', gerado: gerado({ preset: 'cobol' }), preset: null, alvos: [] })
  assert.equal(r.tipo, 'erro')
  assert.equal(sem.chamadas.length, 0)
})
