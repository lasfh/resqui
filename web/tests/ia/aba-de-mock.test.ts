// Editor de mock numa aba: contas puras (alvo da geração, criação, canal) e
// renderização em texto via Vite e `react-dom/server` (sem DOM nem efeitos).
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type ComponentType, type Context, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'
import { aoPedirGeracao, pedirGeracao, type PedidoDeGeracao } from '../../src/lib/abrir-geracao.ts'
import { alvoDaGeracaoDoMock } from '../../src/lib/geracao.ts'
import { aplicadoDe } from '../../src/lib/geracao-acoes.ts'
import type { MockTryResult } from '../../src/lib/ia-types.ts'
import { MANIPULADOR_INICIAL, mockCompleto } from '../../src/lib/mock-codigo.ts'
import { mesmaAbaDoTeste } from '../../src/lib/sessao-do-teste.ts'
import {
  abaComMockGravado,
  abaDeMockNovo,
  abaDepoisDeSalvar,
  abaDoMock,
  mockEditado,
  testeVazio,
  type MockTab,
} from '../../src/lib/tabs.ts'
import type { Mock } from '../../src/lib/types.ts'

const QUANDO = '2026-12-01T10:00:00Z'

function mockSalvo(campos: Partial<Mock> = {}): Mock {
  return mockCompleto({
    id: 'm1',
    collectionId: 'c1',
    name: 'Pedido achado',
    method: 'GET',
    path: '/pedidos/{{id}}',
    status: 200,
    headers: [],
    body: '{"id":1}',
    contentType: 'application/json',
    enabled: true,
    position: 1,
    createdAt: QUANDO,
    updatedAt: QUANDO,
    ...campos,
  })
}

const CODIGO = 'function handle() { return { status: 201 } }'
const comCodigo = (campos: Partial<Mock> = {}) =>
  mockSalvo({ id: 'm2', name: 'Dinâmico', path: '/b', kind: 'code', code: CODIGO, ...campos })

/** A aba de um mock salvo, com o rascunho e o teste mexidos por cima. */
function abaDe(mock: Mock, rascunho: Partial<Mock> = {}, teste: Partial<MockTab['teste']> = {}): MockTab {
  const aba = abaDoMock(mock)
  return { ...aba, draft: { ...aba.draft, ...rascunho }, teste: { ...aba.teste, ...teste } }
}

// --- contas puras ---

test('M7: o alvo da geração aberta do editor — refinar, converter ou a rota', () => {
  // Gravado com código: a geração revê esse mock (o "Ajustar"), mesmo com o
  // rascunho mexido — ela lê o que está no banco.
  const codigo = comCodigo()
  assert.deepEqual(alvoDaGeracaoDoMock({ ...codigo, path: '/outro' }, codigo), {
    alvo: { mockIds: ['m2'] },
    refinar: true,
  })
  // Gravado como resposta fixa e trocado para código no rascunho: a rota do
  // rascunho, convertendo o mock gravado em vez de criar outro atrás dele.
  const fixo = mockSalvo()
  const paraCodigo: Mock = { ...fixo, kind: 'code', method: 'POST', path: '/pedidos' }
  assert.deepEqual(alvoDaGeracaoDoMock(paraCodigo, fixo), {
    alvo: { rota: { method: 'POST', path: '/pedidos' }, converter: 'm1' },
    refinar: false,
  })
  // Nunca salvo: só a rota; um caminho vazio vale a raiz.
  const novo = abaDeMockNovo('mock:novo:1', 'c1', { kind: 'code', method: 'PUT', path: '' }).draft
  assert.deepEqual(alvoDaGeracaoDoMock(novo, null), { alvo: { rota: { method: 'PUT', path: '/' } }, refinar: false })
  // Um mock com código gravado como resposta fixa não é "refinar".
  assert.equal(alvoDaGeracaoDoMock(codigo, { ...codigo, kind: '' }).refinar, false)
})

test('M4/M7: o "Criar" entrega à aba os reescritos e os criados, com a rota de cada um', () => {
  const criados = new Map([
    ['T1', { id: 'n1', method: 'GET', path: '/a/{{id}}' }],
    ['T2', { id: 'm9', method: 'POST', path: '/b' }],
  ])
  assert.deepEqual(aplicadoDe({ atualizados: ['m9'], criados }), {
    atualizados: ['m9'],
    criados: [
      { id: 'n1', method: 'GET', path: '/a/{{id}}' },
      { id: 'm9', method: 'POST', path: '/b' },
    ],
  })
  assert.deepEqual(aplicadoDe({ atualizados: [], criados: new Map() }), { atualizados: [], criados: [] })
})

test('M7: o canal da geração leva o pedido a quem escuta, e para de levar ao sair', () => {
  const recebidos: PedidoDeGeracao[] = []
  const parar = aoPedirGeracao((p) => recebidos.push(p))
  const aoAplicar = () => {}
  pedirGeracao({ collectionId: 'c2', alvo: { mockIds: ['m2'] }, aoAplicar })
  assert.equal(recebidos.length, 1)
  assert.equal(recebidos[0].collectionId, 'c2', 'a coleção do mock, e não a ativa')
  assert.deepEqual(recebidos[0].alvo, { mockIds: ['m2'] })
  assert.equal(recebidos[0].aoAplicar, aoAplicar)
  parar()
  pedirGeracao({ collectionId: 'c1', alvo: {} })
  assert.equal(recebidos.length, 1, 'quem parou de escutar não recebe')
})

// --- desenho ---

const WEB = fileURLToPath(new URL('../..', import.meta.url))

// O tema lê o localStorage ao carregar; um armazenamento em memória basta.
const memoria = new Map<string, string>()
if (!('localStorage' in globalThis)) {
  Object.defineProperty(globalThis, 'localStorage', {
    value: {
      getItem: (k: string) => memoria.get(k) ?? null,
      setItem: (k: string, v: string) => void memoria.set(k, String(v)),
      removeItem: (k: string) => void memoria.delete(k),
    },
    configurable: true,
  })
}

const cache = mkdtempSync(join(tmpdir(), 'resqui-aba-de-mock-vite-'))
let vite: ViteDevServer
let i18n: typeof I18n
let c: Record<string, ComponentType<Record<string, unknown>>>
let WorkspaceContext: Context<unknown>
let TabsContext: Context<unknown>

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    cacheDir: cache,
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
  const ws = await vite.ssrLoadModule('/src/hooks/use-workspace.tsx')
  WorkspaceContext = ws.WorkspaceContext
  TabsContext = ws.TabsContext
  c = {
    MockPanel: (await vite.ssrLoadModule('/src/components/mock-panel.tsx')).MockPanel,
    MockSidePanel: (await vite.ssrLoadModule('/src/components/mock-side-panel.tsx')).MockSidePanel,
    MockList: (await vite.ssrLoadModule('/src/components/mock-list.tsx')).MockList,
    MockSettings: (await vite.ssrLoadModule('/src/components/settings/mock-settings.tsx')).MockSettings,
  }
})

afterEach(() => i18n.definirIdioma('pt-BR'))

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const t = () => i18n.textosDe(i18n.idiomaAtual())

const LOJA = { id: 'c1', name: 'Loja' }

/** O workspace com o que os painéis e a lista leem; as ações não fazem nada (o desenho não clica). */
function workspace(campos: Record<string, unknown> = {}): Record<string, unknown> {
  const nada = () => {}
  const nadaAssincrono = async () => {}
  return {
    collections: [LOJA, { id: 'c2', name: 'Pagamentos' }],
    activeCollectionId: 'c1',
    mocks: [mockSalvo(), comCodigo()],
    mockServer: null,
    reloadMocks: nadaAssincrono,
    trustCollection: nadaAssincrono,
    updateMockDraft: nada,
    setMockTest: nada,
    saveTab: nadaAssincrono,
    saveMock: async () => null,
    saveAndTestMock: nadaAssincrono,
    aposGeracao: nadaAssincrono,
    openMock: nada,
    openNewMock: () => null,
    deleteMock: nadaAssincrono,
    setMockEnabled: nadaAssincrono,
    ...campos,
  }
}

function desenhar(
  nome: string,
  props: Record<string, unknown>,
  opcoes: { ws?: Record<string, unknown>; abaAtiva?: unknown } = {},
): string {
  const abaAtiva = opcoes.abaAtiva ?? null
  return renderToStaticMarkup(
    createElement(
      WorkspaceContext.Provider,
      { value: workspace(opcoes.ws) },
      createElement(
        TabsContext.Provider,
        { value: { tabs: [], activeTabId: null, activeTab: null, abas: abaAtiva ? [abaAtiva] : [], abaAtiva } },
        createElement(c[nome], props) as ReactNode,
      ),
    ),
  )
}

/** O HTML sem marcação, com as entidades de volta: o texto que a pessoa lê. */
function texto(html: string): string {
  return html
    .replace(/<[^>]+>/g, ' ')
    .replace(/&quot;/g, '"')
    .replace(/&#x27;/g, "'")
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&')
    .replace(/\s+/g, ' ')
}

/** O botão cujo conteúdo tem `rotulo`, com a marcação inteira dele. */
function botao(html: string, rotulo: string): string {
  const escapado = rotulo.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  return html.match(new RegExp(`<button(?:(?!<button).)*?${escapado}(?:(?!</button>).)*</button>`, 's'))?.[0] ?? ''
}

/** O `<input>` de id dado. */
function campo(html: string, id: string): string {
  return html.match(new RegExp(`<input[^>]*id="${id}"[^>]*>`))?.[0] ?? ''
}

test('M6: o mock novo — nome sem borda, "não salvo", a linha de ações e sem Cancelar', () => {
  const aba = abaDeMockNovo('mock:novo:1', 'c1', { name: 'Criar pedido', method: 'POST', path: '/pedidos' })
  const html = desenhar('MockPanel', { tab: aba })
  const lido = texto(html)
  const m = t().fluxos.mock
  assert.match(campo(html, 'mock-nome'), /value="Criar pedido"/)
  // Da largura do nome, e não da linha: o selo fica encostado nele.
  assert.match(campo(html, 'mock-nome'), /\[field-sizing:content\]/)
  assert.match(campo(html, 'mock-nome'), /\bw-auto\b/)
  assert.match(campo(html, 'mock-caminho'), /value="\/pedidos"/)
  assert.ok(lido.includes(m.naoSalvo), 'o selo de não salvo')
  assert.ok(lido.includes(m.servir), 'o interruptor fica na linha do caminho e diz que está ligado')
  assert.ok(!lido.includes(m.desligado))
  const desligado = texto(desenhar('MockPanel', { tab: { ...aba, draft: { ...aba.draft, enabled: false } } }))
  assert.ok(desligado.includes(m.desligado) && !desligado.includes(m.servir), 'o rótulo muda com o interruptor')
  assert.match(html, /role="switch"[^>]*aria-checked="true"/)
  const salvar = botao(html, t().comum.acoes.salvar)
  assert.ok(salvar, 'há Salvar')
  assert.doesNotMatch(salvar, /disabled=""/, 'um mock nunca salvo sempre tem o que salvar')
  assert.ok(botao(html, m.salvarETestar), 'há Salvar e abrir requisição')
  assert.ok(!lido.includes(t().comum.acoes.cancelar), 'fecha-se a aba: não há Cancelar')
  // Resposta fixa: status, Content-Type, atraso e os headers; o corpo é do segundo painel.
  assert.ok(lido.includes(m.atraso))
  assert.ok(lido.includes(m.headersDaResposta))
  assert.ok(!html.includes('id="mock-corpo"'), 'o corpo não fica no primeiro painel')
  assert.ok(!html.includes('id="mock-codigo"'))
})

test('M6: num primeiro painel baixo (divisória no mínimo, abaixo) a definição continua alcançável', () => {
  // O painel inteiro rola quando a parte de baixo não cabe na altura mínima.
  const html = desenhar('MockPanel', { tab: abaDe(mockSalvo()) })
  const raiz = html.match(/^<div class="([^"]*)"/)?.[1] ?? ''
  assert.match(raiz, /\boverflow-y-auto\b/, `a raiz rola: ${raiz}`)
  const topo = html.match(/^<div[^>]*><div class="([^"]*)"/)?.[1] ?? ''
  assert.match(topo, /\bshrink-0\b/, `o topo não encolhe: ${topo}`)
  const corpo = html.match(/<div class="([^"]*\bflex-1\b[^"]*\boverflow-y-auto\b[^"]*)"/)?.[1] ?? ''
  assert.match(corpo, /\bmin-h-32\b/, `a parte que rola guarda altura: ${corpo}`)
})

test('M6: o mock salvo sem edição não tem selo e o Salvar fica desligado; com edição, o contrário', () => {
  const limpo = desenhar('MockPanel', { tab: abaDe(mockSalvo()) })
  assert.ok(!texto(limpo).includes(t().fluxos.mock.naoSalvo))
  assert.match(botao(limpo, t().comum.acoes.salvar), /disabled=""/)

  const mexido = desenhar('MockPanel', { tab: abaDe(mockSalvo(), { status: 404 }) })
  assert.ok(texto(mexido).includes(t().fluxos.mock.naoSalvo))
  assert.doesNotMatch(botao(mexido, t().comum.acoes.salvar), /disabled=""/)
  assert.ok(texto(mexido).includes('404'), 'o status do rascunho')
})

test('M6: o mock com código — o editor, Ajustar com IA, a marca do erro, as notas e a referência', () => {
  const aba = abaDe(comCodigo(), {}, { marca: { line: 1, column: 3, message: 'MARCA-DO-ERRO' } })
  const html = desenhar('MockPanel', { tab: aba })
  const lido = texto(html)
  const m = t().fluxos.mock
  assert.ok(html.includes('id="mock-codigo"'))
  assert.ok(lido.includes(CODIGO), 'o código do rascunho')
  assert.ok(lido.includes('MARCA-DO-ERRO'), 'a marca do último Testar vai para o editor')
  assert.ok(botao(html, m.refinarComIA), 'gravado com código: Ajustar')
  assert.ok(!botao(html, m.gerarComIA))
  assert.ok(lido.includes(m.reiniciaEstado))
  assert.ok(lido.includes(t().fluxos.manipulador.titulo), 'a referência do código')
  assert.ok(!lido.includes(m.versaoSalva), 'o rascunho é o salvo: nada a avisar')
  assert.ok(!lido.includes(m.atraso), 'no mock com código os campos da resposta fixa somem')

  const mexido = texto(desenhar('MockPanel', { tab: abaDe(comCodigo(), { code: `${CODIGO}\n// mexi` }) }))
  assert.ok(mexido.includes(m.versaoSalva), 'a IA vê a versão salva')

  const grande = texto(desenhar('MockPanel', { tab: abaDe(comCodigo(), { code: 'x'.repeat((64 << 10) + 1) }) }))
  assert.ok(grande.includes(m.codigoGrande))
})

/** Onde `trecho` aparece no HTML; falha o teste se não aparece. */
function posicao(html: string, trecho: string, oQue: string): number {
  const i = html.indexOf(trecho)
  assert.ok(i >= 0, `não achei ${oQue}`)
  return i
}

test('arremate F1: no mock com código, o editor vem logo depois da linha do tipo, e as dicas depois dele', () => {
  // Mantém o editor visível acima das dicas em painéis baixos.
  const m = t().fluxos.mock
  const html = desenhar('MockPanel', { tab: abaDe(comCodigo()) })
  const seletor = posicao(html, 'name="mock-tipo"', 'o seletor de tipo')
  const botaoDaIA = posicao(html, m.refinarComIA, 'o botão da IA')
  const editor = posicao(html, 'id="mock-codigo"', 'o editor')
  const dicaDoTipo = posicao(html, m.tipoCodigoDica, 'a dica do tipo')
  const reinicia = posicao(html, m.reiniciaEstado, 'a dica do estado')
  const referencia = posicao(html, t().fluxos.manipulador.titulo, 'a referência')
  assert.ok(seletor < botaoDaIA && botaoDaIA < editor, 'o seletor e o botão da IA vêm antes do editor')
  assert.ok(editor < dicaDoTipo, 'a dica do tipo desce para baixo do editor')
  assert.ok(!html.includes('function handle(req, ctx)</code>'), 'uma dica só: a do código se juntou à do tipo')
  assert.ok(editor < reinicia && reinicia < referencia, 'a referência fecha o painel')

  // O botão da IA mora na mesma linha do seletor: irmão do grupo do tipo.
  assert.match(
    html,
    new RegExp(`</fieldset><button(?:(?!</button>).)*${m.refinarComIA}`, 's'),
    'o botão da IA logo depois do grupo do tipo, no mesmo contêiner',
  )
  const linha = html.match(/<div class="([^"]*)"><fieldset/)?.[1] ?? ''
  assert.match(linha, /\bflex-wrap\b/, `a linha quebra num painel estreito: ${linha}`)
  assert.match(linha, /\bjustify-between\b/, `o botão da IA vai para a direita: ${linha}`)

  // O editor fica com o que sobra, e a altura mínima dele cabe na parte que
  // rola do primeiro painel a 1280×800 (240 px, menos a linha do tipo). A
  // outra parcela da mínima — metade da parte que rola — vale num painel
  // alto, e precisa da parte que rola como contêiner de altura.
  const caixa = html.match(/<div style="[^"]*" class="([^"]*)"><div class="relative flex min-h-0 flex-1 flex-col"/)?.[1] ?? ''
  assert.match(caixa, /\bflex-1\b/, `o editor cresce: ${caixa}`)
  const fixo = caixa.match(/\bmin-h-\[max\((\d+(?:\.\d+)?)rem,50cqh\)\]/)?.[1]
  const minimo = fixo ? Number(fixo) * 16 : Number(caixa.match(/\bmin-h-(\d+)\b/)?.[1] ?? NaN) * 4
  assert.ok(minimo >= 128 && minimo <= 176, `a altura mínima do editor (${minimo} px) cabe no painel a 1280×800`)
  if (fixo) {
    const parte = html.match(/<div class="([^"]*\boverflow-y-auto\b[^"]*)"><div class="[^"]*"><fieldset/)?.[1] ?? ''
    assert.match(parte, /\[container-type:size\]/, `a parte que rola é o contêiner do cqh: ${parte}`)
  }
})

test('arremate F1: a legenda "Tipo" e o rótulo do código saem da vista, mas continuam ligados para o leitor de tela', () => {
  const m = t().fluxos.mock
  const html = desenhar('MockPanel', { tab: abaDe(comCodigo()) })
  const grupo = html.match(/<fieldset[^>]*>(.*?)<\/fieldset>/s)
  assert.ok(grupo, 'o tipo é um grupo (fieldset)')
  assert.match(grupo[1], new RegExp(`^<legend class="sr-only">${m.tipo}</legend>`), 'a legenda abre o grupo, fora da vista')
  assert.equal((grupo[1].match(/name="mock-tipo"/g) ?? []).length, 2, 'as duas opções ficam dentro do grupo')
  // A dica do tipo, que saiu do lado do seletor, continua sendo a descrição dele.
  const descrito = grupo[0].match(/^<fieldset[^>]*aria-describedby="([^"]+)"/)?.[1] ?? ''
  assert.ok(descrito, 'o grupo aponta para a dica do tipo')
  assert.match(html, new RegExp(`<p id="${descrito}"[^>]*>${m.tipoCodigoDica}</p>`))

  const rotulo = html.match(/<label[^>]*for="mock-codigo"[^>]*>([^<]*)<\/label>/)
  assert.ok(rotulo, 'o rótulo aponta para o editor')
  assert.equal(rotulo[1], m.codigo)
  assert.match(rotulo[0], /\bsr-only\b/, 'fora da vista')
  // sr-only tira da vista, e não da árvore de acessibilidade. Junto dele, um
  // display:none (hidden), um visibility:hidden (invisible) ou um aria-hidden
  // calariam o rótulo, e o editor ficaria sem nome para o leitor de tela.
  const classes = rotulo[0].match(/class="([^"]*)"/)?.[1].split(/\s+/) ?? []
  const calam = classes.filter((c) => /^(?:.*:)?(?:hidden|invisible|collapse)$/.test(c))
  assert.deepEqual(calam, [], `nada que tire o rótulo do leitor de tela: ${rotulo[0]}`)
  assert.doesNotMatch(rotulo[0], /aria-hidden/, 'o rótulo não se esconde do leitor de tela')
  assert.match(html, /<textarea[^>]*id="mock-codigo"/, 'o id do rótulo é o do campo de texto')
})

test('arremate F1: com a coleção de agente, o aviso fica entre a linha do tipo e o editor', () => {
  const m = t().fluxos.mock
  const mcp = { id: 'c1', name: 'Loja', origin: 'mcp' }
  const html = desenhar('MockPanel', { tab: abaDe(comCodigo()) }, { ws: { collections: [mcp] } })
  const botaoDaIA = posicao(html, m.refinarComIA, 'o botão da IA')
  const aviso = posicao(html, m.naoConfiavel, 'o aviso')
  const editor = posicao(html, 'id="mock-codigo"', 'o editor')
  assert.ok(botaoDaIA < aviso && aviso < editor, 'linha, aviso, editor')
})

test('arremate F1: a ordem na tela é a do HTML — nada no painel reordena só na vista', () => {
  // Os testes acima conferem a ordem do HTML, que é a do Tab e a do leitor de
  // tela. Uma classe que invertesse ou reordenasse na tela (flex-*-reverse,
  // order-*) poria o botão da IA antes do seletor, ou as dicas acima do
  // editor, só para quem vê — e quem navega pelo teclado andaria noutra ordem.
  const mcp = { id: 'c1', name: 'Loja', origin: 'mcp' }
  for (const tab of [abaDe(comCodigo()), abaDe(mockSalvo())]) {
    const html = desenhar('MockPanel', { tab }, { ws: { collections: [mcp] } })
    const classes = [...html.matchAll(/class="([^"]*)"/g)].flatMap((c) => c[1].split(/\s+/))
    const reordenam = classes.filter((c) => /^(?:.*:)?(?:flex-(?:row|col)-reverse|flex-wrap-reverse|-?order-.+)$/.test(c))
    assert.deepEqual(reordenam, [], `a ordem da tela segue a do HTML (${tab.draft.kind || 'fixa'})`)
  }
})

test('arremate F1: o mock de resposta fixa — os campos logo abaixo da linha do tipo, sem dica, botão da IA nem editor', () => {
  const m = t().fluxos.mock
  const html = desenhar('MockPanel', { tab: abaDe(mockSalvo()) })
  assert.match(html, new RegExp(`<legend class="sr-only">${m.tipo}</legend>`), 'a legenda, fora da vista')
  assert.doesNotMatch(html, /<fieldset[^>]*aria-describedby/, 'sem dica, o grupo não aponta para nenhuma')
  assert.ok(!html.includes('id="mock-tipo-dica"'), 'o seletor e os campos já dizem o que é')
  const grupo = posicao(html, '</fieldset>', 'o grupo do tipo')
  const status = posicao(html, 'id="mock-status"', 'o status')
  assert.ok(grupo < status, 'a linha, os campos')
  assert.ok(!botao(html, m.gerarComIA) && !botao(html, m.refinarComIA), 'sem botão da IA')
  assert.ok(!html.includes('for="mock-codigo"'), 'sem o rótulo do código')
  assert.ok(!texto(html).includes(m.reiniciaEstado), 'sem as notas do código')
})

test('M6/M7: um mock novo com código oferece Gerar com IA; sem o canal ligado nada quebra', () => {
  const aba = abaDeMockNovo('mock:novo:2', 'c1', { kind: 'code', code: MANIPULADOR_INICIAL, path: '/x' })
  const html = desenhar('MockPanel', { tab: aba })
  assert.ok(botao(html, t().fluxos.mock.gerarComIA))
  assert.ok(!botao(html, t().fluxos.mock.refinarComIA))
})

test('M6: coleção de agente avisa que o código não roda; o mock de outra coleção não ganha aviso de coleção', () => {
  const mcp = { id: 'c1', name: 'Loja', origin: 'mcp' }
  const desconfiado = texto(desenhar('MockPanel', { tab: abaDe(comCodigo()) }, { ws: { collections: [mcp] } }))
  assert.ok(desconfiado.includes(t().fluxos.mock.naoConfiavel))
  assert.ok(desconfiado.includes(t().nucleo.confianca.confiar))
  // A resposta fixa não roda código: sem aviso.
  const fixo = texto(desenhar('MockPanel', { tab: abaDe(mockSalvo()) }, { ws: { collections: [mcp] } }))
  assert.ok(!fixo.includes(t().fluxos.mock.naoConfiavel))

  // O mock é da c2 e a ativa é a c1: a aba é da coleção dela, sem faixa.
  const deOutra = desenhar('MockPanel', { tab: abaDe(mockSalvo({ collectionId: 'c2' })) })
  assert.ok(!/role="note"/.test(deOutra), deOutra)
})

test('M6: o segundo painel do mock fixo é o corpo da resposta, com a linguagem pelo Content-Type', () => {
  const html = desenhar('MockSidePanel', { tab: abaDe(mockSalvo(), { body: '{"CORPO":1}' }) })
  assert.ok(html.includes('id="mock-corpo"'))
  assert.ok(texto(html).includes('{"CORPO":1}'))
  assert.ok(texto(html).includes(t().fluxos.mock.corpo))
  assert.match(html, /<label[^>]*class="[^"]*sr-only[^"]*"[^>]*for="mock-corpo"|<label[^>]*for="mock-corpo"[^>]*class="[^"]*sr-only/, 'a aba já diz Body: o rótulo é do leitor de tela')
  assert.ok(!texto(html).includes(t().fluxos.testeDeMock.dica), 'sem Testar')
})

test('M6: o Testar do mock com código lê o pedido e o resultado da aba', () => {
  const m = t().fluxos.testeDeMock
  // Sem caminho escrito, o de exemplo acompanha o do mock.
  const acompanha = desenhar('MockSidePanel', { tab: abaDe(comCodigo({ path: '/itens/{{id}}' })) })
  assert.match(campo(acompanha, 'mock-teste-caminho'), /value="\/itens\/1"/)
  assert.ok(texto(acompanha).includes(m.dica))
  assert.ok(!acompanha.includes('id="mock-corpo"'), 'o corpo da resposta fixa não aparece')
  // A aba já diz "Testar": o título dá nome à seção só para o leitor de tela,
  // e o botão vem antes dos campos, para o resultado não nascer fora da vista.
  assert.match(acompanha, new RegExp(`<h4 id="mock-teste-titulo" class="sr-only">${m.titulo}</h4>`))
  assert.ok(posicao(acompanha, 'lucide-play', 'o botão Testar') < posicao(acompanha, 'id="mock-teste-caminho"', 'o caminho'))

  const resultado: MockTryResult = {
    response: { status: 201, headers: [], body: 'RESPOSTA-DO-TESTE', bodyTruncated: false, delayMs: 0 },
    error: null,
    logs: [],
    state: '',
    durationMs: 2,
  }
  const html = desenhar('MockSidePanel', {
    tab: abaDe(comCodigo(), {}, { ...testeVazio(), caminho: '/escrito', query: 'pagina=2', headers: 'X-A: 1', resultado }),
  })
  assert.match(campo(html, 'mock-teste-caminho'), /value="\/escrito"/)
  assert.match(campo(html, 'mock-teste-query'), /value="pagina=2"/)
  assert.ok(texto(html).includes('X-A: 1'))
  assert.ok(texto(html).includes('RESPOSTA-DO-TESTE'), 'o resultado guardado na aba')
  assert.ok(texto(html).includes('201 Created'))

  const falhou = desenhar('MockSidePanel', { tab: abaDe(comCodigo(), {}, { falha: 'FALHA-GUARDADA' }) })
  assert.ok(texto(falhou).includes('FALHA-GUARDADA'))
})

test('M6: o teste em curso continua quando o Salvar troca o id da aba, e recomeça noutra aba', () => {
  // Os painéis não são remontados por aba (App.tsx): é o Testar que decide
  // quando o que corre deixa de ser da aba da frente.
  const novo = abaDeMockNovo('mock:novo:1', 'c1', { kind: 'code', path: '/x' })
  const enviado = novo.draft
  assert.equal(mesmaAbaDoTeste(novo, abaDepoisDeSalvar(novo, enviado, comCodigo({ id: 'm7' }))), true, 'salvar')
  assert.equal(mesmaAbaDoTeste(novo, abaComMockGravado(novo, comCodigo({ id: 'm8' }))), true, 'depois da geração')
  assert.equal(mesmaAbaDoTeste(novo, { ...novo, teste: { ...novo.teste, query: 'a=1' } }), true, 'escrever no pedido')
  assert.equal(mesmaAbaDoTeste(novo, mockEditado(novo, { code: 'x' })), true, 'mexer no código')
  assert.equal(mesmaAbaDoTeste(novo, abaDoMock(comCodigo())), false, 'outra aba')
  assert.equal(
    mesmaAbaDoTeste(novo, { ...abaDeMockNovo('mock:novo:2', 'c1'), teste: { ...novo.teste } }),
    false,
    'outra aba com o mesmo teste por valor',
  )
})

test('M8: a lista destaca o mock da aba ativa; Novo mock e as ações continuam na lista', () => {
  const ativa = abaDoMock(comCodigo())
  const html = desenhar('MockList', { collectionId: 'c1' }, { abaAtiva: ativa })
  const atuais = html.match(/<button[^>]*aria-current="true"[^>]*>/g) ?? []
  assert.equal(atuais.length, 1, 'um só destacado')
  // O caminho entre `>` e `<`: solto, "/b" casaria com o "</button>" de outro.
  assert.match(botao(html, '>/b<'), /aria-current="true"/, 'o da aba ativa')
  assert.doesNotMatch(botao(html, '>/pedidos/{{id}}<'), /aria-current/, 'o outro, não')
  // A lista é o caminho para abrir a aba de um mock: quem chega por Tab
  // precisa ver em que item está.
  assert.match(botao(html, '>/pedidos/{{id}}<'), /focus-visible:ring-2/, 'o foco à vista')
  const l = t().fluxos.listaDeMocks
  assert.ok(texto(html).includes(l.novoMock))
  assert.ok(html.includes(`aria-label="${l.pararDeServir('Pedido achado')}"`))
  assert.ok(html.includes(`aria-label="${l.remover('Pedido achado')}"`))

  // Sem aba de mock na frente, nenhum destaque.
  const sem = desenhar('MockList', { collectionId: 'c1' })
  assert.ok(!sem.includes('aria-current'))
})

test('a lista de mocks tem sempre o título "Mocks", com ou sem serviços', () => {
  const semServicos = desenhar('MockList', { collectionId: 'c1' }, { ws: { servicosDisponiveis: true, servicos: [] } })
  assert.ok(texto(semServicos).includes(` ${t().servicos.lista.mocks} `))
})

const SERVIDOR = {
  enabled: true,
  running: true,
  collectionId: 'c1',
  port: 8081,
  url: 'http://127.0.0.1:8081',
  seed: '',
  routes: [{ method: 'GET', path: '/a', names: ['um'] }],
}

/** Configurações › Mock com este servidor e estes mocks. */
const configuracoes = (servidor: Record<string, unknown>, mocks: Mock[] = [mockSalvo()]) =>
  desenhar('MockSettings', {}, { ws: { mockServer: { ...SERVIDOR, ...servidor }, mocks, servicosDisponiveis: false, reloadMockServer: async () => {} } })

test('Configurações › Mock: o aviso de fora do ar só com o servidor ligado e parado', () => {
  const l = t().fluxos.servidorMock
  const noAr = configuracoes({})
  assert.ok(!texto(noAr).includes(l.desligado))
  assert.ok(texto(noAr).includes('http://127.0.0.1:8081'))
  assert.match(noAr, /<label[^>]*for="mock-servidor"/, 'o título dá nome ao interruptor')
  assert.ok(!texto(configuracoes({ enabled: false, running: false })).includes(l.desligado), 'desligado, o interruptor basta')
  const fora = texto(configuracoes({ enabled: true, running: false }))
  assert.ok(fora.includes(l.desligado))
  assert.ok(!fora.includes('http://127.0.0.1:8081'), 'sem endereço que não responde')
})

test('Configurações › Mock: a contagem e a dica do header só com mais de um mock na rota', () => {
  const so = texto(configuracoes({}))
  assert.ok(!so.includes('X-Resqui-Mock') && !so.includes(t().comum.contagens.mocks(2)))
  const dois = texto(configuracoes({ routes: [{ method: 'GET', path: '/a', names: ['um', 'outro'] }] }))
  assert.ok(dois.includes('X-Resqui-Mock') && dois.includes(t().comum.contagens.mocks(2)))
})

test('Configurações › Mock: o estado fica recolhido enquanto não há mock com código nem estado salvo', () => {
  const recolhido = `<summary[^>]*>${t().fluxos.servidorMock.estadoDosMocks}</summary>`
  assert.match(configuracoes({}), new RegExp(recolhido))
  assert.doesNotMatch(configuracoes({}, [mockSalvo(), comCodigo()]), new RegExp(recolhido))
  assert.doesNotMatch(configuracoes({ seed: '{"a":1}' }), new RegExp(recolhido))
})

test('M6: os dois painéis trocam de idioma por inteiro', () => {
  for (const idioma of ['en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const m = t().fluxos.mock
    const novo = texto(desenhar('MockPanel', { tab: abaDeMockNovo('mock:novo:1', 'c1') }))
    assert.ok(novo.includes(m.naoSalvo), idioma)
    assert.ok(novo.includes(m.salvarETestar), idioma)
    assert.ok(novo.includes(m.tipos.fixa), idioma)
    const lado = texto(desenhar('MockSidePanel', { tab: abaDe(comCodigo()) }))
    assert.ok(lado.includes(t().fluxos.testeDeMock.dica), idioma)
  }
})
