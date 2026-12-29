// Ligações da aba de mock com o workspace via desenho raso (tests/lib/raso.ts):
// confere qual clique chama qual ação e com que id.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer, type ViteDevServer } from 'vite'
import { toast } from 'sonner'
import type * as I18n from '../../src/i18n/index.ts'
import { alvoDaGeracaoDoMock } from '../../src/lib/geracao.ts'
import type { MockTryResult } from '../../src/lib/ia-types.ts'
import { MANIPULADOR_INICIAL, mockCompleto } from '../../src/lib/mock-codigo.ts'
import { abaDeMockNovo, abaDoMock, testeVazio, type AbaAberta, type MockTab, type Tab } from '../../src/lib/tabs.ts'
import type { Mock } from '../../src/lib/types.ts'
import { requisicao } from '../lib/apoio.ts'
import { achar, comTexto, doComponente, elementos, montar, textoDe } from '../lib/raso.ts'

// --- o ambiente de mentira: a janela (o atalho do Testar escuta nela), o
// Element (o atalho pergunta se a tecla veio de um diálogo) e o fetch ---

type Ouvinte = (e: unknown) => void
const ouvintes = new Map<string, Set<Ouvinte>>()
/** O que foi pedido para o próximo quadro (o foco que acompanha a aba). */
const quadros: (() => void)[] = []
const memoria = new Map<string, string>()
Object.assign(globalThis, {
  window: {
    location: { search: '', origin: 'http://resqui.test' },
    localStorage: {
      getItem: (k: string) => memoria.get(k) ?? null,
      setItem: (k: string, v: string) => void memoria.set(k, String(v)),
      removeItem: (k: string) => void memoria.delete(k),
    },
    matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
    addEventListener: (tipo: string, fn: Ouvinte) => {
      if (!ouvintes.has(tipo)) ouvintes.set(tipo, new Set())
      ouvintes.get(tipo)!.add(fn)
    },
    removeEventListener: (tipo: string, fn: Ouvinte) => void ouvintes.get(tipo)?.delete(fn),
  },
  requestAnimationFrame: (fn: () => void) => {
    quadros.push(fn)
    return quadros.length
  },
})
Object.defineProperty(globalThis, 'localStorage', { value: (globalThis as unknown as { window: { localStorage: unknown } }).window.localStorage, configurable: true })

/** Um elemento de mentira: `dentroDeDialogo` diz o que `closest('[role=dialog]…')` acha. */
class ElementoFalso {
  readonly dentroDeDialogo: boolean
  constructor(dentroDeDialogo = false) {
    this.dentroDeDialogo = dentroDeDialogo
  }
  closest(seletor: string) {
    return this.dentroDeDialogo && seletor.includes('dialog') ? this : null
  }
}
if (!('Element' in globalThis)) Object.defineProperty(globalThis, 'Element', { value: ElementoFalso, configurable: true })

/** Uma tecla, como o ouvinte da janela a recebe; anota o preventDefault. */
function tecla(
  campos: Partial<{
    key: string
    code: string
    ctrlKey: boolean
    metaKey: boolean
    altKey: boolean
    shiftKey: boolean
    defaultPrevented: boolean
    target: unknown
  }>,
) {
  const e = {
    key: 'Enter',
    code: '',
    ctrlKey: false,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    defaultPrevented: false,
    target: new ElementoFalso(),
    prevenida: false,
    ...campos,
    preventDefault() {
      e.prevenida = true
    },
  }
  return e
}

function soltarTecla(e: unknown) {
  for (const fn of [...(ouvintes.get('keydown') ?? [])]) fn(e)
}

/**
 * Os pedidos ao servidor, e o que cada caminho responde. Com `segurar`, cada
 * pedido espera `soltar(i)` para responder — e, como o fetch de verdade,
 * desiste com AbortError quando o sinal dele é abortado antes.
 */
const pedidos: { url: string; corpo: unknown; sinal?: AbortSignal; soltar?: (corpo: unknown) => void }[] = []
let respostas: Record<string, unknown> = {}
let segurar = false
const respostaJSON = (corpo: unknown, status = 200) =>
  new Response(JSON.stringify(corpo), { status, headers: { 'content-type': 'application/json' } })
globalThis.fetch = (async (url: string, init?: RequestInit) => {
  const pedido: (typeof pedidos)[number] = {
    url,
    corpo: init?.body ? JSON.parse(String(init.body)) : undefined,
    sinal: init?.signal ?? undefined,
  }
  pedidos.push(pedido)
  if (segurar) {
    return new Promise<Response>((resolve, reject) => {
      pedido.soltar = (corpo) => resolve(respostaJSON(corpo))
      init?.signal?.addEventListener('abort', () => reject(new DOMException('abortado', 'AbortError')))
    })
  }
  const caminho = Object.keys(respostas).find((c) => url.endsWith(c))
  if (!caminho) return new Response('{}', { status: 404 })
  return respostaJSON(respostas[caminho])
}) as typeof fetch

/** Espera as promessas pendentes andarem (a leitura do corpo da Response leva umas voltas). */
const esvaziar = () => new Promise((r) => setTimeout(r, 20))

// --- o Vite do projeto ---

const WEB = fileURLToPath(new URL('../..', import.meta.url))
const cache = mkdtempSync(join(tmpdir(), 'resqui-aba-de-mock-ligacoes-vite-'))
let vite: ViteDevServer
let i18n: typeof I18n
let WorkspaceContext: unknown
let TabsContext: unknown
type Componente = (props: Record<string, unknown>) => unknown
let c: Record<string, Componente>
type Pedido = { collectionId: string; alvo: unknown; aoAplicar?: (a: unknown) => void }
let canal: { aoPedirGeracao: (fn: (p: Pedido) => void) => () => void; pedirGeracao: (p: Pedido) => void }
// O armazém do chat com a IA que os componentes usam, pelo mesmo Vite.
let chat: { armazemDoChat: { ler: (dono: string) => { focoPedido: boolean }; esquecer: (dono: string) => void } }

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
  // O canal da geração é o mesmo módulo que os componentes importam pelo Vite.
  canal = (await vite.ssrLoadModule('/src/lib/abrir-geracao.ts')) as typeof canal
  chat = (await vite.ssrLoadModule('/src/hooks/use-chat-de-ia.ts')) as typeof chat
  c = {
    MockPanel: (await vite.ssrLoadModule('/src/components/mock-panel.tsx')).MockPanel,
    MockSidePanel: (await vite.ssrLoadModule('/src/components/mock-side-panel.tsx')).MockSidePanel,
    MockTryPanel: (await vite.ssrLoadModule('/src/components/mock-try-panel.tsx')).MockTryPanel,
    MockStateSettings: (await vite.ssrLoadModule('/src/components/settings/mock-state-settings.tsx')).MockStateSettings,
    MockList: (await vite.ssrLoadModule('/src/components/mock-list.tsx')).MockList,
    RequestTabs: (await vite.ssrLoadModule('/src/components/request-tabs.tsx')).RequestTabs,
    TabShortcuts: (await vite.ssrLoadModule('/src/App.tsx')).TabShortcuts,
    Sidebar: (await vite.ssrLoadModule('/src/components/sidebar.tsx')).Sidebar,
  }
})

beforeEach(() => {
  pedidos.length = 0
  respostas = {}
  segurar = false
  ouvintes.clear()
})

afterEach(() => i18n.definirIdioma('pt-BR'))

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const t = () => i18n.textosDe(i18n.idiomaAtual())

// --- dados ---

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

type Chamada = [string, ...unknown[]]

/**
 * O workspace que anota cada ação chamada. A coleção ativa é a c1; a c2 existe
 * para o mock de outra coleção.
 */
function workspace(campos: Record<string, unknown> = {}) {
  const chamadas: Chamada[] = []
  const anota =
    (nome: string, volta?: unknown) =>
    (...args: unknown[]) => {
      chamadas.push([nome, ...args])
      return volta
    }
  const ws: Record<string, unknown> = {
    collections: [
      { id: 'c1', name: 'Loja' },
      { id: 'c2', name: 'Pagamentos', origin: 'mcp' },
    ],
    activeCollectionId: 'c1',
    mocks: [mockSalvo(), comCodigo()],
    mockServer: null,
    reloadMocks: anota('reloadMocks', Promise.resolve()),
    trustCollection: anota('trustCollection', Promise.resolve()),
    updateMockDraft: anota('updateMockDraft'),
    setMockTest: anota('setMockTest'),
    saveTab: anota('saveTab', Promise.resolve()),
    saveMock: anota('saveMock', Promise.resolve(null)),
    saveAndTestMock: anota('saveAndTestMock', Promise.resolve()),
    aposGeracao: anota('aposGeracao', Promise.resolve()),
    openMock: anota('openMock'),
    openNewMock: anota('openNewMock', null),
    deleteMock: anota('deleteMock', Promise.resolve()),
    setMockEnabled: anota('setMockEnabled', Promise.resolve()),
    setActiveTabId: anota('setActiveTabId'),
    closeTab: anota('closeTab'),
    closeAllTabs: anota('closeAllTabs'),
    moveTab: anota('moveTab'),
    runTab: anota('runTab', Promise.resolve()),
    reloadMockServer: anota('reloadMockServer', Promise.resolve()),
    openNewRequest: anota('openNewRequest'),
    ...campos,
  }
  return { ws, chamadas }
}

/** Os contextos: o workspace e as abas, com `ativa` na frente. */
function contextos(ws: Record<string, unknown>, abas: AbaAberta[] = [], ativa: AbaAberta | null = null) {
  const tabs = abas.filter((a): a is Tab => a.kind !== 'mock')
  const activeTab = ativa && ativa.kind !== 'mock' ? ativa : null
  return new Map<unknown, unknown>([
    [WorkspaceContext, ws],
    [TabsContext, { tabs, activeTabId: activeTab?.id ?? null, activeTab, abas, abaAtiva: ativa }],
  ])
}

/** As chamadas de uma ação. */
const de = (chamadas: Chamada[], nome: string) => chamadas.filter(([n]) => n === nome).map(([, ...args]) => args)

/** O patch que uma chamada de updateMockDraft aplicaria ao rascunho dado. */
function patchSobre(patch: unknown, draft: Mock): Partial<Mock> {
  return typeof patch === 'function' ? (patch as (d: Mock) => Partial<Mock>)(draft) : (patch as Partial<Mock>)
}

/** O elemento de id dado. */
const peloId = (arvore: unknown, id: string) => achar(arvore, (e) => e.props.id === id, `#${id}`)

// --- o primeiro painel ---

test('MockPanel: Salvar chama saveTab e "Salvar e abrir requisição" chama saveAndTestMock, com o id da aba', () => {
  const m = t().fluxos.mock
  const editada: MockTab = { ...abaDoMock(mockSalvo()), draft: { ...mockSalvo(), status: 404 } }
  const { ws, chamadas } = workspace()
  const arvore = montar(c.MockPanel, contextos(ws)).desenhar({ tab: editada })

  const salvar = comTexto(arvore, t().comum.acoes.salvar)
  assert.ok(!salvar.props.disabled)
  ;(salvar.props.onClick as () => void)()
  assert.deepEqual(de(chamadas, 'saveTab'), [['mock:m1']])

  const testar = comTexto(arvore, m.salvarETestar)
  ;(testar.props.onClick as () => void)()
  assert.deepEqual(de(chamadas, 'saveAndTestMock'), [['mock:m1']])
  assert.deepEqual(de(chamadas, 'saveTab'), [['mock:m1']], 'o "Salvar e abrir requisição" não passa pelo saveTab')
})

test('MockPanel: o "Salvar e abrir requisição" de um mock novo fica desligado até o fim, mesmo depois de o id da aba trocar', async () => {
  const m = t().fluxos.mock
  // O pedido fica preso: o mock já foi gravado (o id da aba trocou), e o
  // servidor de mock ainda está subindo.
  let terminar!: () => void
  const emCurso = new Promise<void>((r) => (terminar = r))
  const { ws } = workspace({ saveAndTestMock: () => emCurso })
  const novo = abaDeMockNovo('mock:novo:3', 'c1', { path: '/x' })
  const painel = montar(c.MockPanel, contextos(ws))
  let arvore = painel.desenhar({ tab: novo })
  ;(comTexto(arvore, m.salvarETestar).props.onClick as () => void)()
  arvore = painel.desenhar({ tab: novo })
  assert.equal(comTexto(arvore, m.salvarETestar).props.disabled, true)

  // O Salvar devolveu: a mesma aba, agora com o id do mock gravado.
  const gravado = mockSalvo({ id: 'm9', path: '/x' })
  arvore = painel.desenhar({ tab: { ...novo, id: 'mock:m9', draft: gravado, saved: gravado } })
  assert.equal(comTexto(arvore, m.salvarETestar).props.disabled, true, 'o servidor ainda está subindo')

  terminar()
  await esvaziar()
  arvore = painel.desenhar({ tab: { ...novo, id: 'mock:m9', draft: gravado, saved: gravado } })
  assert.ok(!comTexto(arvore, m.salvarETestar).props.disabled)
})

test('MockPanel: o "Salvar e abrir requisição" segue a aba pelo id trocado, mesmo quando o teste mudou antes', async () => {
  // Segue a aba via idEmVigor: num mock novo, o teste pode mudar durante o
  // Salvar e depois o id troca; comparar só por id antigo ou objeto liberaria
  // os botões cedo demais.
  const m = t().fluxos.mock
  let terminar!: () => void
  const emCurso = new Promise<void>((r) => (terminar = r))
  // As trocas de id que o Salvar fez, como o workspace as guarda.
  const renomeadas = new Map<string, string>()
  const { ws } = workspace({
    saveAndTestMock: () => emCurso,
    idEmVigor: (id: string) => renomeadas.get(id) ?? id,
  })
  const novo = abaDeMockNovo('mock:novo:3', 'c1', { kind: 'code', code: CODIGO, path: '/x' })
  const comMarca: MockTab = { ...novo, teste: { ...novo.teste, marca: { line: 1, column: 1, message: 'x' } } }
  const painel = montar(c.MockPanel, contextos(ws))
  let arvore = painel.desenhar({ tab: comMarca })
  ;(comTexto(arvore, m.salvarETestar).props.onClick as () => void)()

  // Durante o pedido, a edição do código apaga a marca: outro teste, o mesmo id.
  const semMarca: MockTab = { ...comMarca, draft: { ...comMarca.draft, code: CODIGO + ' ' }, teste: novo.teste }
  arvore = painel.desenhar({ tab: semMarca })
  assert.equal(comTexto(arvore, m.salvarETestar).props.disabled, true)

  // O mock foi gravado: a mesma aba, com o id do mock gravado.
  const gravado = mockSalvo({ id: 'm9', path: '/x', kind: 'code', code: CODIGO })
  renomeadas.set('mock:novo:3', 'mock:m9')
  const salva: MockTab = { ...semMarca, id: 'mock:m9', saved: gravado }
  arvore = painel.desenhar({ tab: salva })
  assert.equal(comTexto(arvore, m.salvarETestar).props.disabled, true, 'o servidor ainda está subindo')
  assert.equal(comTexto(arvore, t().comum.mensagens.salvando).props.disabled, true, 'e o Salvar diz que salva')

  // E outro teste depois da troca (o resultado de um Testar) também não solta.
  arvore = painel.desenhar({ tab: { ...salva, teste: { ...salva.teste, query: 'a=1' } } })
  assert.equal(comTexto(arvore, m.salvarETestar).props.disabled, true)

  // Outra aba de mock na frente não herda o "salvando".
  arvore = painel.desenhar({ tab: abaDoMock(mockSalvo()) })
  assert.ok(!comTexto(arvore, m.salvarETestar).props.disabled, 'outra aba')

  terminar()
  await esvaziar()
  arvore = painel.desenhar({ tab: salva })
  assert.ok(!comTexto(arvore, m.salvarETestar).props.disabled)
})

test('MockPanel: num mock salvo e intacto o Salvar fica desligado, e o "Salvar e abrir requisição" não', () => {
  // Como no diálogo: testar um mock que não mudou é o uso de todo dia.
  const { ws } = workspace()
  const arvore = montar(c.MockPanel, contextos(ws)).desenhar({ tab: abaDoMock(mockSalvo()) })
  assert.equal(comTexto(arvore, t().comum.acoes.salvar).props.disabled, true)
  assert.ok(!comTexto(arvore, t().fluxos.mock.salvarETestar).props.disabled)
})

test('MockPanel: nome, método, caminho e o interruptor mexem no rascunho da aba', () => {
  const aba = abaDoMock(mockSalvo())
  const { ws, chamadas } = workspace()
  const arvore = montar(c.MockPanel, contextos(ws)).desenhar({ tab: aba })

  ;(peloId(arvore, 'mock-nome').props.onChange as (e: unknown) => void)({ target: { value: 'Outro nome' } })
  ;(peloId(arvore, 'mock-caminho').props.onChange as (e: unknown) => void)({ target: { value: '/itens' } })
  ;(peloId(arvore, 'mock-ligado').props.onCheckedChange as (v: boolean) => void)(false)
  const metodo = achar(arvore, (e) => e.props.value === 'GET' && typeof e.props.onValueChange === 'function', 'o seletor do método')
  ;(metodo.props.onValueChange as (v: string) => void)('DELETE')

  const patches = de(chamadas, 'updateMockDraft').map(([id, p]) => [id, patchSobre(p, aba.draft)])
  assert.deepEqual(patches, [
    ['mock:m1', { name: 'Outro nome' }],
    ['mock:m1', { path: '/itens' }],
    ['mock:m1', { enabled: false }],
    ['mock:m1', { method: 'DELETE' }],
  ])
  // O caminho vazio é marcado inválido para o leitor de tela.
  const vazio = montar(c.MockPanel, contextos(ws)).desenhar({ tab: { ...aba, draft: { ...aba.draft, path: ' ' } } })
  assert.equal(peloId(vazio, 'mock-caminho').props['aria-invalid'], true)
  assert.equal(peloId(arvore, 'mock-caminho').props['aria-invalid'], undefined)
})

test('MockPanel: um verbo fora da lista continua no seletor, e não deixa o método em branco', () => {
  const aba = abaDoMock(mockSalvo({ method: 'PROPFIND' }))
  const { ws } = workspace()
  const arvore = montar(c.MockPanel, contextos(ws)).desenhar({ tab: aba })
  const itens = elementos(arvore)
    .filter((e) => typeof e.props.value === 'string' && textoDe(e) === e.props.value && e.props.value !== '')
    .map((e) => e.props.value)
  assert.ok(itens.includes('PROPFIND'), itens.join(','))
  assert.ok(itens.includes('GET'))
})

test('MockPanel: trocar de tipo não perde o conteúdo do outro; o código vazio ganha o código inicial', () => {
  const aba = abaDoMock(mockSalvo())
  const { ws, chamadas } = workspace()
  const arvore = montar(c.MockPanel, contextos(ws)).desenhar({ tab: aba })
  const radio = (valor: string) =>
    achar(arvore, (e) => e.type === 'input' && e.props.name === 'mock-tipo' && e.props.value === valor, `rádio ${valor}`)

  ;(radio('code').props.onChange as () => void)()
  ;(radio('').props.onChange as () => void)()
  const [paraCodigo, paraFixa] = de(chamadas, 'updateMockDraft').map(([id, p]) => {
    assert.equal(id, 'mock:m1')
    return p
  })
  // Para código: sem código escrito, nasce o código inicial; com código
  // (o que sobrou de quando o mock era com código), ele fica.
  assert.deepEqual(patchSobre(paraCodigo, { ...aba.draft, code: '' }), { kind: 'code', code: MANIPULADOR_INICIAL })
  assert.deepEqual(patchSobre(paraCodigo, { ...aba.draft, code: '  ' }), { kind: 'code', code: MANIPULADOR_INICIAL })
  assert.deepEqual(patchSobre(paraCodigo, { ...aba.draft, code: 'meu código' }), { kind: 'code' })
  // Para resposta fixa: só o tipo; o código fica no rascunho.
  assert.deepEqual(patchSobre(paraFixa, { ...aba.draft, kind: 'code', code: 'meu código' }), { kind: '' })
})

test('MockPanel: os campos da resposta fixa mexem no rascunho da aba', () => {
  const aba = abaDoMock(mockSalvo())
  const { ws, chamadas } = workspace()
  const arvore = montar(c.MockPanel, contextos(ws)).desenhar({ tab: aba })
  const fixa = doComponente(arvore, 'RespostaFixa')
  const campos = montar(fixa.type as Componente, contextos(ws)).desenhar(fixa.props)

  const status = achar(campos, (e) => e.props.value === '200' && typeof e.props.onValueChange === 'function', 'o status')
  ;(status.props.onValueChange as (v: string) => void)('418')
  ;(peloId(campos, 'mock-ct').props.onChange as (e: unknown) => void)({ target: { value: 'text/plain' } })
  ;(peloId(campos, 'mock-atraso').props.onChange as (e: unknown) => void)({ target: { value: '250' } })
  ;(peloId(campos, 'mock-atraso').props.onChange as (e: unknown) => void)({ target: { value: '-3' } })
  // O servidor só aceita inteiro (uma fração faria o Salvar voltar com 400) e
  // zera o que passa de 60000: o campo arredonda e segura no teto.
  ;(peloId(campos, 'mock-atraso').props.onChange as (e: unknown) => void)({ target: { value: '1.5' } })
  ;(peloId(campos, 'mock-atraso').props.onChange as (e: unknown) => void)({ target: { value: '99999' } })
  const headers = [{ key: 'X-A', value: '1', enabled: true }]
  const kv = achar(campos, (e) => Array.isArray(e.props.items) && typeof e.props.onChange === 'function', 'os headers')
  ;(kv.props.onChange as (h: unknown) => void)(headers)

  assert.deepEqual(
    de(chamadas, 'updateMockDraft').map(([id, p]) => [id, patchSobre(p, aba.draft)]),
    [
      ['mock:m1', { status: 418 }],
      ['mock:m1', { contentType: 'text/plain' }],
      ['mock:m1', { delayMs: 250 }],
      ['mock:m1', { delayMs: 0 }],
      ['mock:m1', { delayMs: 2 }],
      ['mock:m1', { delayMs: 60000 }],
      ['mock:m1', { headers }],
    ],
  )
})

test('MockPanel: "Gerar/Ajustar com IA" leva ao painel IA da própria aba, com o foco no campo, sem abrir o diálogo', () => {
  // A geração de um mock usa o chat da aba IA do segundo painel; o botão troca
  // o painel e pede foco ao armazém do chat sem abrir o diálogo antigo.
  const m = t().fluxos.mock
  const recebidos: Pedido[] = []
  const parar = canal.aoPedirGeracao((p) => recebidos.push(p))
  try {
    const aba = abaDoMock(comCodigo({ collectionId: 'c2' }))
    const { ws, chamadas } = workspace({ setMockTab: (...args: unknown[]) => void chamadas.push(['setMockTab', ...args]) })
    const arvore = montar(c.MockPanel, contextos(ws)).desenhar({ tab: aba })
    ;(comTexto(arvore, m.refinarComIA).props.onClick as () => void)()
    assert.deepEqual(de(chamadas, 'setMockTab'), [['mock:m2', { painel: 'ia' }]])
    assert.equal(chat.armazemDoChat.ler('mock:m2').focoPedido, true, 'o foco é pedido ao chat da aba')
    assert.deepEqual(recebidos, [], 'o diálogo não abre')
    assert.deepEqual(alvoDaGeracaoDoMock(aba.draft, aba.saved).alvo, { mockIds: ['m2'] }, 'o alvo do chat é o próprio mock')

    // Mock novo com código: "Gerar", na aba do mock novo.
    const novo = abaDeMockNovo('mock:novo:3', 'c1', { kind: 'code', code: MANIPULADOR_INICIAL, method: 'POST', path: '/x' })
    const doNovo = montar(c.MockPanel, contextos(ws)).desenhar({ tab: novo })
    ;(comTexto(doNovo, m.gerarComIA).props.onClick as () => void)()
    assert.deepEqual(de(chamadas, 'setMockTab').at(-1), ['mock:novo:3', { painel: 'ia' }])
    assert.deepEqual(alvoDaGeracaoDoMock(novo.draft, novo.saved).alvo, { rota: { method: 'POST', path: '/x' } })
  } finally {
    parar()
    chat.armazemDoChat.esquecer('mock:m2')
    chat.armazemDoChat.esquecer('mock:novo:3')
  }
})

test('MockSidePanel: o segundo painel tem o de sempre e a aba IA; trocar guarda o painel na aba', () => {
  const chamadas: unknown[][] = []
  const ws = workspace({ setMockTab: (...args: unknown[]) => void chamadas.push(args) }).ws
  const aba = abaDoMock(comCodigo())
  const arvore = montar(c.MockSidePanel, contextos(ws)).desenhar({ tab: aba })
  const abas = achar(arvore, (e) => typeof e.props.onValueChange === 'function' && e.props.value === 'principal', 'as abas')
  const gatilho = (no: unknown, texto: string) => achar(no, (e) => e.props.value !== undefined && textoDe(e).trim() === texto, texto)
  assert.equal(gatilho(arvore, t().fluxos.testeDeMock.titulo).props.value, 'principal', 'o "Testar" no mock com código')
  assert.equal(gatilho(arvore, t().ia.chat.aba).props.value, 'ia')
  ;(abas.props.onValueChange as (v: string) => void)('ia')
  assert.deepEqual(chamadas, [['mock:m2', { painel: 'ia' }]])
  // Com o painel IA escolhido, ele é o que abre; o chat está montado nele.
  const naIA = montar(c.MockSidePanel, contextos(ws)).desenhar({ tab: { ...aba, painel: 'ia' } })
  assert.equal(achar(naIA, (e) => typeof e.props.onValueChange === 'function').props.value, 'ia')
  assert.ok(doComponente(naIA, 'ChatDoMock'))
  // No de resposta fixa, o primeiro é o "Body".
  const fixa = montar(c.MockSidePanel, contextos(ws)).desenhar({ tab: abaDoMock(mockSalvo()) })
  assert.equal(gatilho(fixa, t().fluxos.mock.corpo).props.value, 'principal')
})

test('MockPanel: confiar na coleção de agente confia na coleção do mock', () => {
  const aba = abaDoMock(comCodigo({ collectionId: 'c2' }))
  const { ws, chamadas } = workspace()
  const arvore = montar(c.MockPanel, contextos(ws)).desenhar({ tab: aba })
  const banner = achar(arvore, (e) => typeof e.props.onTrust === 'function', 'o aviso de confiança')
  ;(banner.props.onTrust as () => void)()
  assert.deepEqual(de(chamadas, 'trustCollection'), [['c2']])
})

// --- o segundo painel ---

test('MockSidePanel (resposta fixa): o corpo, com a linguagem pelo Content-Type, mexe no rascunho da aba', () => {
  const { ws, chamadas } = workspace()
  const desenhoDo = (tab: MockTab) => {
    const corpo = doComponente(montar(c.MockSidePanel, contextos(ws)).desenhar({ tab }), 'CorpoDaResposta')
    return montar(corpo.type as Componente, contextos(ws)).desenhar(corpo.props)
  }
  const json = peloId(desenhoDo(abaDoMock(mockSalvo())), 'mock-corpo')
  assert.equal(json.props.language, 'json')
  const texto = peloId(desenhoDo(abaDoMock(mockSalvo({ contentType: 'text/plain' }))), 'mock-corpo')
  assert.equal(texto.props.language, 'plain')
  ;(json.props.onChange as (v: string) => void)('{"novo":true}\n')
  assert.deepEqual(de(chamadas, 'updateMockDraft'), [['mock:m1', { body: '{"novo":true}\n' }]], 'o corpo como foi escrito')
})

test('MockSidePanel (com código): o Testar lê e grava o teste da aba, e segue a aba quando o Salvar troca o id', () => {
  const { ws, chamadas } = workspace({ mockServer: { collectionId: 'c1', running: false, seed: '{"n":1}' } })
  const novo = abaDeMockNovo('mock:novo:1', 'c1', { kind: 'code', code: CODIGO, method: 'PUT', path: '/itens/{{id}}' })
  const lado = doComponente(montar(c.MockSidePanel, contextos(ws)).desenhar({ tab: novo }), 'TestarNaAba')
  const testar = montar(lado.type as Componente, contextos(ws))
  const painel = () => achar(testar.desenhar({ tab: atual }), (e) => typeof e.props.onTeste === 'function', 'o MockTryPanel')
  let atual: MockTab = novo

  const antes = painel()
  testar.efeitos()
  assert.equal(antes.props.collectionId, 'c1')
  assert.equal(antes.props.code, CODIGO)
  assert.equal(antes.props.method, 'PUT')
  assert.equal(antes.props.path, '/itens/{{id}}')
  assert.equal(antes.props.teste, novo.teste, 'o teste da aba')
  assert.equal(antes.props.atalho, true, 'o Ctrl/Cmd+Enter roda o Testar da aba da frente')
  assert.equal(antes.props.seed, '{"n":1}', 'o estado inicial da coleção ativa')
  ;(antes.props.onTeste as (p: unknown) => void)({ query: 'a=1' })

  // O Salvar troca o id e mantém o teste: o mesmo painel, e a resposta vai para o id novo.
  atual = { ...novo, id: 'mock:m7' }
  const depois = painel()
  testar.efeitos()
  assert.equal(depois.key, antes.key, 'o teste em curso não é abandonado')
  ;(depois.props.onTeste as (p: unknown) => void)({ query: 'a=2' })
  assert.deepEqual(de(chamadas, 'setMockTest'), [
    ['mock:novo:1', { query: 'a=1' }],
    ['mock:m7', { query: 'a=2' }],
  ])

  // Outra aba de mock na frente: outro painel, e o que corria é abandonado.
  atual = abaDoMock(comCodigo())
  const outra = painel()
  testar.efeitos()
  assert.notEqual(outra.key, depois.key)
  ;(outra.props.onTeste as (p: unknown) => void)({ corpo: 'x' })
  assert.deepEqual(de(chamadas, 'setMockTest').at(-1), ['mock:m2', { corpo: 'x' }])
  testar.desmontar()
})

test('MockSidePanel (com código): o estado inicial de um mock de outra coleção é lido do servidor dela', async () => {
  respostas = { '/collections/c2/mock': { collectionId: 'c2', running: false, port: 0, seed: '{"de":"c2"}' } }
  const { ws } = workspace({ mockServer: { collectionId: 'c1', running: false, seed: '{"de":"c1"}' } })
  const aba = abaDoMock(comCodigo({ collectionId: 'c2' }))
  const lado = doComponente(montar(c.MockSidePanel, contextos(ws)).desenhar({ tab: aba }), 'TestarNaAba')
  const testar = montar(lado.type as Componente, contextos(ws))
  const seed = () => achar(testar.desenhar({ tab: aba }), (e) => typeof e.props.onTeste === 'function').props.seed
  assert.equal(seed(), undefined, 'enquanto a leitura não chega, o vazio — e nunca o da coleção ativa')
  testar.efeitos()
  await esvaziar()
  assert.equal(seed(), '{"de":"c2"}')
  assert.ok(pedidos.some((p) => p.url === '/api/collections/c2/mock'))
  testar.desmontar()
})

// --- o atalho do Testar ---

const RESULTADO: MockTryResult = {
  response: { status: 201, headers: [], body: 'ok', bodyTruncated: false, delayMs: 0 },
  error: null,
  logs: [],
  state: '',
  durationMs: 1,
}

/** O Testar montado com o teste numa aba de mentira, e os efeitos já rodados. */
function testarMontado(props: Record<string, unknown> = {}) {
  const gravados: unknown[] = []
  const painel = montar(c.MockTryPanel)
  painel.desenhar({
    collectionId: 'c1',
    code: CODIGO,
    method: 'GET',
    path: '/itens/{{id}}',
    idPrefixo: 'mock-teste',
    teste: testeVazio(),
    onTeste: (p: unknown) => gravados.push(p),
    atalho: true,
    ...props,
  })
  painel.efeitos()
  return { painel, gravados }
}

test('Ctrl/Cmd+Enter roda o Testar da aba; com Alt ou Shift, já tratado ou dentro de um diálogo, não', async () => {
  respostas = { '/collections/c1/mocks/try': RESULTADO }
  const { painel, gravados } = testarMontado()

  for (const ignorada of [
    tecla({ ctrlKey: true, altKey: true }),
    tecla({ ctrlKey: true, shiftKey: true }),
    tecla({ ctrlKey: true, defaultPrevented: true }),
    tecla({ ctrlKey: true, target: new ElementoFalso(true) }),
    tecla({ key: 'Enter' }),
    tecla({ key: 's', ctrlKey: true }),
  ]) {
    soltarTecla(ignorada)
    assert.equal(ignorada.prevenida, false, JSON.stringify(ignorada))
  }
  assert.equal(pedidos.length, 0)

  const ctrl = tecla({ ctrlKey: true })
  soltarTecla(ctrl)
  assert.equal(ctrl.prevenida, true, 'a tecla é deste painel')
  await esvaziar()
  assert.equal(pedidos.length, 1)
  assert.equal(pedidos[0].url, '/api/collections/c1/mocks/try')
  const corpo = pedidos[0].corpo as { code: string; path: string; request: { path: string } }
  assert.equal(corpo.code, CODIGO)
  assert.equal(corpo.path, '/itens/{{id}}')
  assert.equal(corpo.request.path, '/itens/1', 'o caminho de exemplo acompanha o do mock')
  // O roteiro mandado vai junto: null, porque um HTTP sem temporizador não manda roteiro.
  assert.deepEqual(gravados.at(-1), { resultado: RESULTADO, roteiro: null, marca: null }, 'o resultado vai para a aba')

  soltarTecla(tecla({ metaKey: true }))
  await esvaziar()
  assert.equal(pedidos.length, 2, 'Cmd+Enter também')

  // Desmontado (outra aba na frente), ninguém escuta mais.
  painel.desmontar()
  soltarTecla(tecla({ ctrlKey: true }))
  await esvaziar()
  assert.equal(pedidos.length, 2)
})

test('o atalho do Testar: sem o que testar, a tecla é consumida e nada roda; sem `atalho`, ninguém escuta', async () => {
  testarMontado({ code: '   ' })
  const vazio = tecla({ ctrlKey: true })
  soltarTecla(vazio)
  await esvaziar()
  assert.equal(vazio.prevenida, true)
  assert.equal(pedidos.length, 0)

  ouvintes.clear()
  testarMontado({ atalho: false })
  assert.equal(ouvintes.get('keydown')?.size ?? 0, 0, 'o diálogo da geração não escuta a tecla')
})

test('o Testar: o resultado de um teste superado não chega à aba, e sair da aba abandona o que corria', async () => {
  segurar = true
  const { painel, gravados } = testarMontado()
  const segundo = { ...RESULTADO, durationMs: 2 }

  soltarTecla(tecla({ ctrlKey: true }))
  soltarTecla(tecla({ ctrlKey: true }))
  await esvaziar()
  assert.equal(pedidos.length, 2)
  assert.equal(pedidos[0].sinal?.aborted, true, 'o primeiro foi abandonado pelo segundo')
  pedidos[1].soltar?.(segundo)
  pedidos[0].soltar?.(RESULTADO)
  await esvaziar()
  const resultados = gravados.filter((g) => 'resultado' in (g as object))
  assert.deepEqual(resultados, [{ resultado: segundo, roteiro: null, marca: null }], 'só o do último pedido')
  assert.ok(
    !gravados.some((g) => typeof (g as { falha?: unknown }).falha === 'string'),
    'abandonar não é falha',
  )

  // Um teste em curso quando a aba sai da frente (o painel desmonta).
  soltarTecla(tecla({ ctrlKey: true }))
  await esvaziar()
  painel.desmontar()
  assert.equal(pedidos[2].sinal?.aborted, true, 'sair da aba abandona o teste')
  pedidos[2].soltar?.(RESULTADO)
  await esvaziar()
  assert.equal(gravados.filter((g) => 'resultado' in (g as object)).length, 1, 'e a resposta dele não vai para a aba')
})

test('o Testar: o fim de um teste traz a linha do resultado para a vista, e só ele', async () => {
  respostas = { '/collections/c1/mocks/try': RESULTADO }
  const roladas: unknown[] = []
  const linha = { scrollIntoView: (opcoes: unknown) => roladas.push(opcoes) }
  const props = {
    collectionId: 'c1',
    code: CODIGO,
    method: 'GET',
    path: '/r',
    idPrefixo: 'mock-teste',
    teste: { ...testeVazio(), resultado: RESULTADO },
    onTeste: () => {},
    tituloVisivel: false,
  }
  const painel = montar(c.MockTryPanel)
  const desenhar = () => {
    const arvore = painel.desenhar(props)
    const resultado = achar(arvore, (e) => e.props.refDaLinha !== undefined, 'o resultado')
    ;(resultado.props.refDaLinha as { current: unknown }).current = linha
    painel.efeitos()
    return arvore
  }
  const l = t().fluxos.testeDeMock
  const arvore = desenhar()
  assert.deepEqual(roladas, [], 'voltar à aba com um resultado guardado não mexe na rolagem')

  ;(comTexto(arvore, l.testar).props.onClick as () => void)()
  desenhar()
  assert.deepEqual(roladas, [], 'com o teste em curso, ainda não')
  await esvaziar()
  desenhar()
  assert.deepEqual(roladas, [{ block: 'nearest' }])
  desenhar()
  assert.equal(roladas.length, 1, 'escrever num campo depois não rola de novo')
  painel.desmontar()
})

test('o Testar: na aba, a linha do botão fica presa no alto do painel; no diálogo da geração, não', () => {
  const l = t().fluxos.testeDeMock
  const classes = (tituloVisivel: boolean) => {
    const arvore = montar(c.MockTryPanel).desenhar({
      collectionId: 'c1',
      code: CODIGO_WS,
      method: 'GET',
      path: '/r',
      idPrefixo: 'mock-teste',
      tituloVisivel,
    })
    // A linha é o elemento mais fundo que tem o seletor e o botão.
    const linha = elementos(arvore).findLast(
      (e) =>
        elementos(e.props.children).some((f) => f.props.rotulo === l.pedirComo) &&
        elementos(e.props.children).some((f) => textoDe(f).trim() === l.testar && typeof f.props.onClick === 'function'),
    )
    return String(linha?.props.className)
  }
  assert.match(classes(false), /\bsticky\b/)
  assert.match(classes(false), /\bbg-background\b/, 'o que passa por baixo não aparece')
  assert.match(classes(true), /\bjustify-between\b/)
  assert.doesNotMatch(classes(true), /\bsticky\b/)
})

// --- respostas em fluxo (SSE) e WebSocket ---

const CODIGO_WS = "function handle(req, ctx) { return ctx.websocket((ws) => ws.onMessage((m) => ws.send(m))) }"
const CODIGO_SSE = "function handle(req, ctx) { return ctx.sse((s) => s.send('oi')) }"

test('sb-I: o Testar de WebSocket manda o aperto de mão e o roteiro do cliente simulado', async () => {
  respostas = { '/collections/c1/mocks/try': { ...RESULTADO, type: 'websocket', messages: [], simulated: true } }
  const { gravados } = testarMontado({
    code: CODIGO_WS,
    teste: { ...testeVazio(), headers: 'X-Quem: eu', mensagens: 'oi\n@3000 tchau', fecharNoFim: true, horizonteMs: 5_000 },
  })
  soltarTecla(tecla({ ctrlKey: true }))
  await esvaziar()
  assert.equal(pedidos.length, 1)
  const corpo = pedidos[0].corpo as { request: { method: string; headers: [string, string][] }; stream: unknown }
  assert.equal(corpo.request.method, 'GET')
  assert.deepEqual(corpo.request.headers, [
    ['X-Quem', 'eu'],
    ['Upgrade', 'websocket'],
    ['Connection', 'Upgrade'],
    ['Sec-WebSocket-Version', '13'],
    ['Sec-WebSocket-Key', 'dGhlIHNhbXBsZSBub25jZQ=='],
  ])
  assert.deepEqual(corpo.stream, {
    inputs: [
      { atMs: 500, text: 'oi' },
      { atMs: 3000, text: 'tchau' },
      { atMs: 3500, close: 1000 },
    ],
    horizonMs: 5_000,
  })
  // O roteiro mandado fica com o resultado para a tela indicar quem fechou.
  const gravado = gravados.at(-1) as { roteiro: unknown }
  assert.deepEqual(gravado.roteiro, corpo.stream)
})

test('tela-3: o Testar HTTP de um código com temporizador manda o tempo simulado escolhido', async () => {
  respostas = { '/collections/c1/mocks/try': RESULTADO }
  testarMontado({
    code: 'async function handle() { await new Promise((r) => setTimeout(r, 15000)); return { body: "ok" } }',
    teste: { ...testeVazio(), horizonteMs: 30_000 },
  })
  soltarTecla(tecla({ ctrlKey: true }))
  await esvaziar()
  const corpo = pedidos[0].corpo as { request: { headers: [string, string][] }; stream: unknown }
  assert.deepEqual(corpo.request.headers, [], 'continua um pedido HTTP')
  assert.deepEqual(corpo.stream, { inputs: [], horizonMs: 30_000 })
})

test('sb-I: o Testar de SSE pede Accept de fluxo e o tempo simulado; no HTTP, nada de roteiro', async () => {
  respostas = { '/collections/c1/mocks/try': RESULTADO }
  const { painel } = testarMontado({ code: CODIGO_SSE })
  soltarTecla(tecla({ ctrlKey: true }))
  await esvaziar()
  const sse = pedidos[0].corpo as { request: { headers: [string, string][] }; stream: unknown }
  assert.deepEqual(sse.request.headers, [['Accept', 'text/event-stream']])
  assert.deepEqual(sse.stream, { inputs: [], horizonMs: 10_000 }, '10 s quando a pessoa não escolheu')
  painel.desmontar()

  ouvintes.clear()
  testarMontado({ code: CODIGO, teste: { ...testeVazio(), headers: 'Accept: application/json' } })
  soltarTecla(tecla({ ctrlKey: true }))
  await esvaziar()
  const http = pedidos[1].corpo as Record<string, unknown>
  assert.deepEqual(Object.keys(http).sort(), ['code', 'path', 'request'], 'o pedido de hoje, sem stream')
})

test('sb-I: "Testar como" e "Tempo simulado" vão para o teste da aba', () => {
  const l = t().fluxos.testeDeMock
  const { painel, gravados } = testarMontado({ code: CODIGO_SSE })
  const arvore = painel.desenhar({
    collectionId: 'c1',
    code: CODIGO_SSE,
    method: 'GET',
    path: '/r',
    idPrefixo: 'mock-teste',
    teste: testeVazio(),
    onTeste: (p: unknown) => gravados.push(p),
  })
  const como = achar(arvore, (e) => e.props.rotulo === l.pedirComo, 'Testar como')
  assert.equal(como.props.valor, 'sse', 'pré-escolhido pelo código')
  ;(como.props.onEscolher as (v: string) => void)('websocket')
  const simular = achar(arvore, (e) => e.props.rotulo === l.simularPor, 'Tempo simulado')
  assert.equal(simular.props.valor, '10000')
  ;(simular.props.onEscolher as (v: string) => void)('60000')
  assert.deepEqual(gravados.slice(-2), [{ pedirComo: 'websocket' }, { horizonteMs: 60_000 }])
  painel.desmontar()
})

test('sb-I: a aba de um mock de SSE atrás de outro na mesma rota avisa do header', () => {
  const primeiro = comCodigo({ id: 'm5', name: 'Antigo', path: '/eventos', code: CODIGO })
  const meu = comCodigo({ id: 'm6', name: 'Eventos', path: '/eventos', code: CODIGO_SSE })
  const { ws } = workspace({ mocks: [primeiro, meu] })
  const aviso = (aba: MockTab, w = ws) =>
    elementos(montar(c.MockPanel, contextos(w)).desenhar({ tab: aba })).some(
      (e) => e.type === 'p' && textoDe(e).includes('X-Resqui-Mock') && String(e.props.className).includes('text-status-warn'),
    )
  assert.equal(aviso(abaDoMock(meu)), true)
  const painel = textoDe(montar(c.MockPanel, contextos(ws)).desenhar({ tab: abaDoMock(meu) }))
  assert.ok(
    painel.indexOf('X-Resqui-Mock') < painel.indexOf(t().fluxos.mock.tipoCodigoDica),
    'o que pede ação vem antes das dicas',
  )
  assert.equal(aviso(abaDoMock(primeiro)), false, 'o primeiro da rota é achado pelo navegador')
  assert.equal(aviso(abaDoMock(comCodigo({ id: 'm6', path: '/eventos', code: CODIGO }))), false, 'um mock HTTP escolhe pelo header')
  assert.equal(aviso(abaDoMock({ ...meu, collectionId: 'c2' })), false, 'de outra coleção não se sabe a ordem')
  const comPrimeiroDesligado = workspace({ mocks: [{ ...primeiro, enabled: false }, meu] }).ws
  assert.equal(aviso(abaDoMock(meu), comPrimeiroDesligado), false)
})

// --- o estado dos mocks, em Configurações › Mock ---

test('MockStateSettings: a falha ao voltar ao inicial diz o que falhou, com a causa do servidor, e mantém o estado na tela', async () => {
  const avisos: unknown[][] = []
  const originais = { error: toast.error, success: toast.success }
  const fetchDeAntes = globalThis.fetch
  toast.error = ((...a: unknown[]) => void avisos.push(['erro', ...a])) as unknown as typeof toast.error
  toast.success = ((...a: unknown[]) => void avisos.push(['ok', ...a])) as unknown as typeof toast.success
  let recusar = true
  const estado = { running: true, state: '{"n":1}', bytes: 7 }
  globalThis.fetch = (async (url: string) => {
    if (!url.endsWith('/mock/state/reset')) return respostaJSON(estado)
    return recusar
      ? respostaJSON({ error: 'o servidor mock não respondeu' }, 500)
      : respostaJSON({ running: true, state: '{}', bytes: 2 })
  }) as typeof fetch
  try {
    const l = t().fluxos.servidorMock
    const props = {
      mock: { collectionId: 'c1', enabled: true, port: 8081, running: true, seed: '', routes: [] },
      onSalvo: () => {},
    }
    const secao = montar(c.MockStateSettings)
    const naTela = () => {
      const arvore = secao.desenhar(props)
      const mostrado = doComponente(arvore, 'EstadoAtual').props as { atual: unknown; erro: unknown }
      const botao = elementos(arvore)
        .flatMap((e) => elementos(e.props.action))
        .find((e) => textoDe(e).trim() === l.zerar && typeof e.props.onClick === 'function')
      assert.ok(botao, `"${l.zerar}"`)
      return { ...mostrado, botao }
    }
    naTela()
    secao.efeitos()
    await esvaziar()
    assert.deepEqual(naTela().atual, estado)

    ;(naTela().botao.props.onClick as () => void)()
    assert.equal(naTela().botao.props.disabled, true, 'desligado enquanto vai')
    await esvaziar()
    assert.deepEqual(avisos, [['erro', l.erroAoVoltarAoInicial, { description: 'O servidor mock não respondeu.' }]])
    assert.deepEqual([naTela().atual, naTela().erro], [estado, null], 'o estado lido antes continua')
    assert.equal(naTela().botao.props.disabled, false, 'dá para tentar de novo')

    recusar = false
    ;(naTela().botao.props.onClick as () => void)()
    await esvaziar()
    assert.deepEqual(avisos.at(-1), ['ok', l.estadoZerado])
    assert.equal((naTela().atual as { state: string }).state, '{}')
    secao.desmontar()
  } finally {
    Object.assign(toast, originais)
    globalThis.fetch = fetchDeAntes
  }
})

// --- a lista de mocks ---

test('MockList: abrir, novo, ligar e excluir chamam as ações do workspace com o mock certo; excluir pergunta antes', () => {
  const recebidos: { collectionId: string; alvo: unknown }[] = []
  const parar = canal.aoPedirGeracao((p) => recebidos.push(p))
  try {
    const req = requisicao({ id: 'r1', collectionId: 'c1' })
    const abaDaReq: Tab = { id: 'r1', draft: req, saved: req, response: null, running: false, section: 'params' }
    const { ws, chamadas } = workspace()
    const ctx = contextos(ws, [abaDaReq], abaDaReq)
    const lista = montar(c.MockList, ctx)
    const arvore = lista.desenhar({ collectionId: 'c1' })

    const novo = comTexto(arvore, t().fluxos.listaDeMocks.novoMock)
    ;(novo.props.onClick as (e: unknown) => void)({ type: 'click' })
    assert.deepEqual(de(chamadas, 'openNewMock'), [[]], 'sem o evento como campos do mock')

    const botaoIA = doComponente(arvore, 'BotaoGerarComIA')
    const ia = montar(botaoIA.type as Componente, ctx).desenhar(botaoIA.props)
    ;(comTexto(ia, t().ia.geracao.gerarComIA).props.onClick as () => void)()
    assert.deepEqual(recebidos, [{ collectionId: 'c1', alvo: { requestIds: ['r1'] } }])

    const itens = doComponente(arvore, 'ItensDaLista')
    const desenhoDosItens = montar(itens.type as Componente, ctx).desenhar(itens.props)
    const [m1] = ws.mocks as Mock[]
    ;(achar(desenhoDosItens, (e) => e.props.title === `GET /pedidos/{{id}}\nPedido achado`).props.onClick as () => void)()
    assert.deepEqual(de(chamadas, 'openMock'), [[m1]])
    const interruptor = achar(desenhoDosItens, (e) => e.props['aria-label'] === t().fluxos.listaDeMocks.pararDeServir('Pedido achado'))
    ;(interruptor.props.onCheckedChange as (v: boolean) => void)(false)
    ;(interruptor.props.onCheckedChange as (v: boolean) => void)(true)
    assert.deepEqual(de(chamadas, 'setMockEnabled'), [
      ['m1', false],
      ['m1', true],
    ])
    const remover = achar(desenhoDosItens, (e) => e.props['aria-label'] === t().fluxos.listaDeMocks.remover('Pedido achado'))
    ;(remover.props.onClick as () => void)()
    assert.deepEqual(de(chamadas, 'deleteMock'), [], 'a lixeira só pergunta')
    const l = t().fluxos.listaDeMocks
    const perguntando = lista.desenhar({ collectionId: 'c1' })
    assert.ok(textoDe(perguntando).includes(l.excluirTitulo('Pedido achado')), 'a pergunta diz qual')
    assert.ok(textoDe(perguntando).includes(l.excluirDescricao), 'e o que se perde')

    // Ao fechar, o foco: cancelar o deixa voltar à lixeira que abriu a
    // pergunta; excluir o leva ao "Novo mock", porque a lixeira some com o mock.
    let focos = 0
    ;(comTexto(perguntando, l.novoMock).props.ref as { current: unknown }).current = { focus: () => focos++ }
    const fechar = () => {
      const e = { prevenido: false, preventDefault: () => void (e.prevenido = true) }
      const conteudo = achar(perguntando, (el) => typeof el.props.onCloseAutoFocus === 'function', 'a pergunta')
      ;(conteudo.props.onCloseAutoFocus as (e: unknown) => void)(e)
      return e.prevenido
    }
    assert.equal(fechar(), false, 'cancelar: o destino é o da própria confirmação')
    assert.equal(focos, 0)
    ;(comTexto(perguntando, t().comum.acoes.excluir).props.onClick as () => void)()
    assert.deepEqual(de(chamadas, 'deleteMock'), [['m1']])
    assert.equal(fechar(), true)
    assert.equal(focos, 1, 'excluído: o foco vai para o "Novo mock"')
    assert.equal(fechar(), false, 'só na vez em que se excluiu')
    assert.equal(focos, 1)
  } finally {
    parar()
  }
})

// --- a barra de abas ---

test('RequestTabs: clicar, fechar, Alt+setas e arrastar agem na aba certa, entre os dois tipos', () => {
  const req = requisicao({ id: 'r1', collectionId: 'c1', name: 'Listar' })
  const abaDaReq: Tab = { id: 'r1', draft: req, saved: req, response: null, running: false, section: 'params' }
  const doMock = abaDoMock(mockSalvo())
  const abas: AbaAberta[] = [abaDaReq, doMock]
  const { ws, chamadas } = workspace()
  const barra = montar(c.RequestTabs, contextos(ws, abas, abaDaReq))
  const abasDesenhadas = () => elementos(barra.desenhar({})).filter((e) => e.props.role === 'tab')
  const nada = () => {}

  let [r, m] = abasDesenhadas()
  ;(m.props.onClick as () => void)()
  ;(m.props.onKeyDown as (e: unknown) => void)({ key: 'Enter', preventDefault: nada })
  assert.deepEqual(de(chamadas, 'setActiveTabId'), [['mock:m1'], ['mock:m1']])

  const fechar = achar(m, (e) => e.props['aria-label'] === t().navegacao.abas.fechar('Pedido achado'))
  ;(fechar.props.onClick as (e: unknown) => void)({ stopPropagation: nada })
  assert.deepEqual(de(chamadas, 'closeTab'), [['mock:m1']])

  // Enter e Espaço no X (alcançável por Tab) sobem até a aba: ela não pode
  // tomá-los, senão o preventDefault dela cancela o clique do X e a aba é
  // ativada em vez de fechada.
  const doX = { alvo: 'o X' }
  const daAba = { alvo: 'a aba' }
  for (const key of ['Enter', ' ']) {
    let prevenida = false
    ;(m.props.onKeyDown as (e: unknown) => void)({ key, target: doX, currentTarget: daAba, preventDefault: () => (prevenida = true) })
    assert.equal(prevenida, false, `${JSON.stringify(key)} no X fica com o X`)
  }
  assert.deepEqual(de(chamadas, 'setActiveTabId'), [['mock:m1'], ['mock:m1']], 'o X não ativa a aba')

  ;(m.props.onKeyDown as (e: unknown) => void)({ key: 'ArrowLeft', altKey: true, preventDefault: nada })
  ;(r.props.onKeyDown as (e: unknown) => void)({ key: 'ArrowRight', altKey: true, preventDefault: nada })
  assert.deepEqual(de(chamadas, 'moveTab'), [
    ['mock:m1', 0],
    ['r1', 1],
  ])

  // Arrastar a requisição para depois do mock: o índice na lista inteira, sem ela.
  ;(r.props.onDragStart as (e: unknown) => void)({ dataTransfer: { setData: nada } })
  ;[r, m] = abasDesenhadas()
  const caixa = { getBoundingClientRect: () => ({ left: 0, width: 100 }) }
  ;(m.props.onDragOver as (e: unknown) => void)({ preventDefault: nada, dataTransfer: {}, currentTarget: caixa, clientX: 80 })
  ;[r, m] = abasDesenhadas()
  ;(m.props.onDrop as (e: unknown) => void)({ preventDefault: nada, stopPropagation: nada })
  assert.deepEqual(de(chamadas, 'moveTab').at(-1), ['r1', 1])

  // E o mock para antes da requisição.
  ;[r, m] = abasDesenhadas()
  ;(m.props.onDragStart as (e: unknown) => void)({ dataTransfer: { setData: nada } })
  ;[r, m] = abasDesenhadas()
  ;(r.props.onDragOver as (e: unknown) => void)({ preventDefault: nada, dataTransfer: {}, currentTarget: caixa, clientX: 10 })
  ;[r, m] = abasDesenhadas()
  ;(r.props.onDrop as (e: unknown) => void)({ preventDefault: nada, stopPropagation: nada })
  assert.deepEqual(de(chamadas, 'moveTab').at(-1), ['mock:m1', 0])
})

test('RequestTabs: fechar pelo teclado (Enter no X) passa o foco à aba vizinha; pelo mouse, não mexe no foco', () => {
  const req = requisicao({ id: 'r1', collectionId: 'c1', name: 'Listar' })
  const abaDaReq: Tab = { id: 'r1', draft: req, saved: req, response: null, running: false, section: 'params' }
  const abas: AbaAberta[] = [abaDaReq, abaDoMock(mockSalvo()), abaDoMock(comCodigo())]
  const { ws, chamadas } = workspace()
  const arvore = montar(c.RequestTabs, contextos(ws, abas, abaDaReq)).desenhar({})
  // A barra no DOM depois de fechar: as abas que ficaram, cada uma anotando o foco.
  const focadas: string[] = []
  let ficam: string[] = []
  const lista = achar(arvore, (e) => e.props.role === 'tablist')
  ;(lista.props.ref as { current: unknown }).current = {
    querySelectorAll: () => ficam.map((id) => ({ focus: () => focadas.push(id) })),
  }
  const xDe = (rotulo: string) => achar(arvore, (e) => e.props['aria-label'] === t().navegacao.abas.fechar(rotulo))
  const nada = () => {}

  quadros.length = 0
  ficam = ['r1', 'mock:m2']
  ;(xDe('Pedido achado').props.onClick as (e: unknown) => void)({ stopPropagation: nada, detail: 1 })
  assert.deepEqual(de(chamadas, 'closeTab'), [['mock:m1']])
  for (const fn of quadros.splice(0)) fn()
  assert.deepEqual(focadas, [], 'o clique do mouse não leva o foco')

  // Enter no X do mock do meio: fica a vizinha da direita, no mesmo lugar.
  ;(xDe('Pedido achado').props.onClick as (e: unknown) => void)({ stopPropagation: nada, detail: 0 })
  for (const fn of quadros.splice(0)) fn()
  assert.deepEqual(focadas, ['mock:m2'])
  // A última da barra: o foco vai para a que ficou à esquerda dela.
  ficam = ['r1', 'mock:m1']
  ;(xDe('Dinâmico').props.onClick as (e: unknown) => void)({ stopPropagation: nada, detail: 0 })
  for (const fn of quadros.splice(0)) fn()
  assert.deepEqual(focadas, ['mock:m2', 'mock:m1'])
  // Sem aba nenhuma, ninguém a focar (e nada quebra).
  ficam = []
  ;(xDe('Listar').props.onClick as (e: unknown) => void)({ stopPropagation: nada, detail: 0 })
  for (const fn of quadros.splice(0)) fn()
  assert.deepEqual(focadas, ['mock:m2', 'mock:m1'])
})

test('arremate F2: a barra rola até a aba ativa quando a ativa muda ou a barra muda de tamanho, sem mexer no foco', (t) => {
  // Mantém a aba ativa visível dentro da barra com overflow-x-auto ao trocar
  // ou redimensionar.

  // O observador de tamanho de mentira: guarda quem observa a barra, para o
  // teste "mudar o tamanho" dela à mão.
  const observadores: { alvo: unknown; aoMudar: () => void; desligado: boolean }[] = []
  class ObservadorFalso {
    readonly registro: { alvo: unknown; aoMudar: () => void; desligado: boolean }
    constructor(aoMudar: () => void) {
      this.registro = { alvo: null, aoMudar, desligado: false }
      observadores.push(this.registro)
    }
    observe(alvo: unknown) {
      this.registro.alvo = alvo
    }
    disconnect() {
      this.registro.desligado = true
    }
  }
  Object.defineProperty(globalThis, 'ResizeObserver', { value: ObservadorFalso, configurable: true, writable: true })
  t.after(() => {
    delete (globalThis as unknown as { ResizeObserver?: unknown }).ResizeObserver
  })

  const req = requisicao({ id: 'r1', collectionId: 'c1', name: 'Listar' })
  const abaDaReq: Tab = { id: 'r1', draft: req, saved: req, response: null, running: false, section: 'params' }
  const m1 = abaDoMock(mockSalvo())
  const m2 = abaDoMock(comCodigo())
  const { ws } = workspace()
  const tabs = new Map<unknown, unknown>()
  const barra = montar(c.RequestTabs, tabs)
  /** Desenha com estas abas e a ativa, como o provider entregaria. */
  const desenhar = (abas: AbaAberta[], ativa: AbaAberta | null) => {
    for (const [k, v] of contextos(ws, abas, ativa)) tabs.set(k, v)
    return barra.desenhar({})
  }

  // A barra no DOM: cada aba anota quem a rolou para a vista e quem a focou.
  const roladas: { id: string; opcoes: unknown }[] = []
  const focadas: string[] = []
  let ativaNoDom: string | null = null
  const elementoDa = (id: string) => ({
    scrollIntoView: (opcoes: unknown) => roladas.push({ id, opcoes }),
    focus: () => focadas.push(id),
  })
  const domDaBarra = {
    querySelector: (seletor: string) =>
      ativaNoDom !== null && /aria-selected="?true"?/.test(seletor) && seletor.includes('tab') ? elementoDa(ativaNoDom) : null,
    querySelectorAll: () => [],
  }
  const ligar = (arvore: unknown) => {
    const lista = achar(arvore, (e) => e.props.role === 'tablist')
    ;(lista.props.ref as { current: unknown }).current = domDaBarra
  }

  // Ao montar (as abas voltando da bancada), a ativa vem para a vista.
  ativaNoDom = 'r1'
  ligar(desenhar([abaDaReq, m1], abaDaReq))
  barra.efeitos()
  assert.deepEqual(roladas, [{ id: 'r1', opcoes: { block: 'nearest', inline: 'nearest' } }])
  assert.equal(observadores.length, 1, 'um observador de tamanho, posto uma vez')
  assert.equal(observadores[0].alvo, domDaBarra, 'observando a barra')

  // Escrever no rascunho troca a lista e a aba (outros objetos), mas não a
  // ativa: nada rola a cada tecla.
  const digitada: Tab = { ...abaDaReq, draft: { ...req, url: 'https://x/1' } }
  desenhar([digitada, m1], digitada)
  barra.efeitos()
  const digitadaDeNovo: Tab = { ...digitada, draft: { ...req, url: 'https://x/12' } }
  desenhar([digitadaDeNovo, m1], digitadaDeNovo)
  barra.efeitos()
  assert.equal(roladas.length, 1, 'escrever não rola a barra')

  // Ativar outra aba (pela barra, pela lista de mocks, pela árvore, por Alt+W).
  ativaNoDom = 'mock:m1'
  desenhar([digitadaDeNovo, m1], m1)
  barra.efeitos()
  assert.deepEqual(roladas.at(-1), { id: 'mock:m1', opcoes: { block: 'nearest', inline: 'nearest' } })
  assert.equal(roladas.length, 2)

  // Abrir uma aba que já nasce ativa troca a ativa. Uma aberta em segundo
  // plano entra no fim da barra e não empurra a ativa: nada rola.
  ativaNoDom = 'mock:m2'
  desenhar([digitadaDeNovo, m1, m2], m2)
  barra.efeitos()
  assert.equal(roladas.length, 3)
  const m3 = abaDoMock(mockSalvo({ id: 'm3', name: 'Terceiro' }))
  desenhar([digitadaDeNovo, m1, m2, m3], m2)
  barra.efeitos()
  assert.equal(roladas.length, 3, 'outra aba a mais, a mesma ativa: nada rola')

  // Reordenar (Alt+setas, arrastar) não muda a ativa: o foco da aba movida já
  // a traz para a vista, e o efeito não se mete.
  desenhar([m1, digitadaDeNovo, m2, m3], m2)
  barra.efeitos()
  assert.equal(roladas.length, 3, 'reordenar não rola por aqui')

  // Fechar OUTRA aba: quem rolou a barra para fechar abas antigas com o mouse
  // não é levado de volta à ativa a cada fechamento.
  desenhar([m1, digitadaDeNovo, m2], m2)
  barra.efeitos()
  assert.equal(roladas.length, 3, 'fechar outra aba não leva a barra de volta à ativa')

  // Fechar a ativa: a vizinha passa à frente, e é ela que vem para a vista.
  ativaNoDom = 'r1'
  desenhar([m1, digitadaDeNovo], digitadaDeNovo)
  barra.efeitos()
  assert.deepEqual(roladas.at(-1), { id: 'r1', opcoes: { block: 'nearest', inline: 'nearest' } })
  assert.equal(roladas.length, 4)

  // A barra muda de tamanho (a janela estreitou): a ativa volta para a vista.
  observadores[0].aoMudar()
  assert.deepEqual(roladas.at(-1), { id: 'r1', opcoes: { block: 'nearest', inline: 'nearest' } })
  assert.equal(roladas.length, 5, 'mudar o tamanho da barra traz a ativa para a vista')
  assert.equal(observadores.length, 1, 'o observador não é posto de novo a cada desenho')

  // Sem aba ativa (fechadas todas), nada a rolar e nada quebra — nem quando a
  // barra muda de tamanho.
  ativaNoDom = null
  desenhar([], null)
  barra.efeitos()
  observadores[0].aoMudar()
  assert.equal(roladas.length, 5)

  assert.deepEqual(focadas, [], 'rolar não leva o foco')

  // Ao desmontar, o observador é desligado.
  assert.equal(observadores[0].desligado, false)
  barra.desmontar()
  assert.equal(observadores[0].desligado, true, 'o observador sai junto com a barra')
})

test('arremate F2: Alt+setas leva o foco à aba movida e a traz para a vista na barra', () => {
  // Foco não rola quando a aba já estava focada e só mudou de lugar; quem move
  // precisa trazê-la de volta à vista.
  const req = requisicao({ id: 'r1', collectionId: 'c1', name: 'Listar' })
  const abaDaReq: Tab = { id: 'r1', draft: req, saved: req, response: null, running: false, section: 'params' }
  const abas: AbaAberta[] = [abaDaReq, abaDoMock(mockSalvo()), abaDoMock(comCodigo())]
  const { ws, chamadas } = workspace()
  const arvore = montar(c.RequestTabs, contextos(ws, abas, abas[1])).desenhar({})
  const feitos: string[] = []
  const lista = achar(arvore, (e) => e.props.role === 'tablist')
  ;(lista.props.ref as { current: unknown }).current = {
    querySelector: () => null,
    // A barra depois de mover: o mock m1 foi para o começo.
    querySelectorAll: () =>
      ['mock:m1', 'r1', 'mock:m2'].map((id) => ({
        focus: () => feitos.push(`foco ${id}`),
        scrollIntoView: (opcoes: unknown) => feitos.push(`vista ${id} ${JSON.stringify(opcoes)}`),
      })),
  }
  const doMock = elementos(arvore).filter((e) => e.props.role === 'tab')[1]
  quadros.length = 0
  ;(doMock.props.onKeyDown as (e: unknown) => void)({ key: 'ArrowLeft', altKey: true, preventDefault: () => {} })
  assert.deepEqual(de(chamadas, 'moveTab'), [['mock:m1', 0]])
  for (const fn of quadros.splice(0)) fn()
  assert.deepEqual(feitos, ['foco mock:m1', 'vista mock:m1 {"block":"nearest","inline":"nearest"}'])
})

// --- os atalhos das abas ---

test('atalhos: Ctrl/Cmd+S salva e Alt+W fecha a aba de mock; Ctrl/Cmd+Enter fica para o Testar; nada vale num diálogo', () => {
  const req = requisicao({ id: 'r1', collectionId: 'c1', name: 'Listar' })
  const abaDaReq: Tab = { id: 'r1', draft: req, saved: req, response: null, running: false, section: 'params' }
  const novo = abaDeMockNovo('mock:novo:1', 'c1', { path: '/escrito' })
  const { ws, chamadas } = workspace()
  const atalhos = montar(c.TabShortcuts, contextos(ws, [abaDaReq, novo], novo))
  atalhos.desenhar({})
  atalhos.efeitos()

  const salvar = tecla({ key: 's', ctrlKey: true })
  soltarTecla(salvar)
  assert.equal(salvar.prevenida, true)
  assert.deepEqual(de(chamadas, 'saveTab'), [['mock:novo:1']])

  const enviar = tecla({ ctrlKey: true })
  soltarTecla(enviar)
  assert.equal(enviar.prevenida, false, 'numa aba de mock o Ctrl/Cmd+Enter passa intocado')
  assert.deepEqual(de(chamadas, 'runTab'), [])

  soltarTecla(tecla({ key: '∑', code: 'KeyW', altKey: true }))
  assert.deepEqual(de(chamadas, 'closeTab'), [['mock:novo:1']])

  // Num diálogo (a geração aberta por cima), as teclas são dele.
  const noDialogo = new ElementoFalso(true)
  soltarTecla(tecla({ key: 's', ctrlKey: true, target: noDialogo }))
  soltarTecla(tecla({ key: 'w', altKey: true, target: noDialogo }))
  assert.equal(de(chamadas, 'saveTab').length, 1)
  assert.equal(de(chamadas, 'closeTab').length, 1)
  atalhos.desmontar()

  // Com a requisição na frente, Ctrl/Cmd+Enter envia, como sempre.
  ouvintes.clear()
  const daReq = montar(c.TabShortcuts, contextos(ws, [abaDaReq, novo], abaDaReq))
  daReq.desenhar({})
  daReq.efeitos()
  soltarTecla(tecla({ metaKey: true }))
  assert.deepEqual(de(chamadas, 'runTab'), [['r1']])
  daReq.desmontar()
})

test('atalhos: Alt+Shift+W pergunta antes quando um mock tem trabalho não salvo, e diz quantas abas', () => {
  const novo = abaDeMockNovo('mock:novo:1', 'c1', { path: '/escrito' })
  const intacto = abaDoMock(mockSalvo())
  const { ws, chamadas } = workspace()
  const atalhos = montar(c.TabShortcuts, contextos(ws, [intacto, novo], intacto))
  atalhos.desenhar({})
  atalhos.efeitos()

  soltarTecla(tecla({ key: 'W', code: 'KeyW', altKey: true, shiftKey: true }))
  assert.deepEqual(de(chamadas, 'closeAllTabs'), [], 'não fecha sem perguntar')
  const arvore = atalhos.desenhar({})
  const confirmacao = achar(arvore, (e) => e.props.open === true, 'a confirmação aberta')
  assert.ok(textoDe(confirmacao).includes(t().nucleo.fecharAbas.naoSalvas(1)), textoDe(confirmacao))
  ;(comTexto(arvore, t().nucleo.fecharAbas.fecharTudo).props.onClick as () => void)()
  assert.deepEqual(de(chamadas, 'closeAllTabs'), [[]])
  atalhos.desmontar()

  // Sem trabalho a perder (o mock novo em branco não conta), fecha direto.
  ouvintes.clear()
  const branco = abaDeMockNovo('mock:novo:2', 'c1')
  const semPerguntar = montar(c.TabShortcuts, contextos(ws, [intacto, branco], intacto))
  semPerguntar.desenhar({})
  semPerguntar.efeitos()
  soltarTecla(tecla({ key: 'W', code: 'KeyW', altKey: true, shiftKey: true }))
  assert.deepEqual(de(chamadas, 'closeAllTabs'), [[], []])
  semPerguntar.desmontar()
})

// --- quem hospeda a geração ---

test('a barra lateral abre a geração pedida pelo canal, na coleção pedida, e depois de "Criar" relê e avisa quem pediu', () => {
  const recebido: unknown[] = []
  const { ws, chamadas } = workspace({
    tree: [],
    environments: [],
    flows: [],
    variables: [],
    globals: [],
    loadingTree: false,
    activeCollection: { id: 'c1', name: 'Loja' },
  })
  // O que a barra lateral lê e não está acima vira uma ação que não faz nada.
  const completo = new Proxy(ws, { get: (o, k: string) => (k in o ? o[k] : () => undefined) })
  const ctx = contextos(completo)
  const casca = montar(c.Sidebar, ctx).desenhar({ onOpenSettings: () => {} }) as { type: { type: Componente }; props: Record<string, unknown> }
  const conteudo = montar(casca.type.type, ctx)
  conteudo.desenhar(casca.props)
  conteudo.efeitos()
  const dialogo = () =>
    elementos(conteudo.desenhar(casca.props)).find((e) => typeof e.props.onAplicado === 'function' && 'inicial' in e.props)

  assert.equal(dialogo(), undefined, 'fechado até alguém pedir')
  canal.pedirGeracao({ collectionId: 'c2', alvo: { mockIds: ['m2'] }, aoAplicar: (a) => recebido.push(a) })
  const aberto = dialogo()
  assert.ok(aberto, 'o pedido do editor abre o diálogo')
  assert.equal(aberto.props.collectionId, 'c2', 'na coleção do mock, e não na ativa')
  assert.deepEqual(aberto.props.inicial, { mockIds: ['m2'] })

  const aplicado = { atualizados: ['m2'], criados: [] }
  ;(aberto.props.onAplicado as (a: unknown) => void)(aplicado)
  assert.equal(de(chamadas, 'reloadMocks').length, 1)
  assert.equal(de(chamadas, 'reloadMockServer').length, 1)
  assert.deepEqual(recebido, [aplicado], 'a aba de onde se pediu acompanha o que foi gravado')

  ;(aberto.props.onOpenChange as (v: boolean) => void)(false)
  assert.equal(dialogo(), undefined)

  // Desmontada, a barra lateral para de escutar.
  conteudo.desmontar()
  canal.pedirGeracao({ collectionId: 'c1', alvo: {} })
  assert.equal(dialogo(), undefined)
})
