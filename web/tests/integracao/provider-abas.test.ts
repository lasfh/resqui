// WorkspaceProvider montado raso (modo estrito) com servidor simulado:
// resolução de ids renomeados, envios em curso durante save, deduplicação de
// criação (sem bloquear PUTs em itens salvos) e reações a mudanças na árvore.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { toast } from 'sonner'
import { createServer, type ViteDevServer } from 'vite'
import type { WorkspaceValue } from '../../src/hooks/use-workspace.tsx'
import type { AbaAberta, MockTab, Tab } from '../../src/lib/tabs.ts'
import { elementos, montar } from '../lib/raso.ts'

// --- a janela e o servidor de mentira ---

const memoria = new Map<string, string>()
const armazenamento = {
  getItem: (k: string) => memoria.get(k) ?? null,
  setItem: (k: string, v: string) => void memoria.set(k, String(v)),
  removeItem: (k: string) => void memoria.delete(k),
}
Object.assign(globalThis, {
  window: {
    location: { search: '', origin: 'http://resqui.test', href: 'http://resqui.test/' },
    localStorage: armazenamento,
    matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
    addEventListener() {},
    removeEventListener() {},
    parent: null,
  },
})
Object.defineProperty(globalThis, 'localStorage', { value: armazenamento, configurable: true })

const QUANDO = '2026-12-01T10:00:00Z'

interface Pedido {
  metodo: string
  /** O caminho depois de `/api`. */
  caminho: string
  corpo: Record<string, unknown> | undefined
  /** Se o sinal do pedido foi abortado (o Parar, o fechar). */
  abortado: boolean
}

const pedidos: Pedido[] = []
/** Os pedidos que casam ficam parados até `soltar`. */
let segurar: ((p: Pedido) => boolean) | null = null
/** Os pedidos que casam voltam 500. */
let falhar: ((p: Pedido) => boolean) | null = null
const segurados: (() => void)[] = []
let contador = 0
/** Os mocks gravados, como o servidor os tem. */
const mocksNoServidor = new Map<string, Record<string, unknown>>()
/** A árvore da coleção, como o servidor a devolve. */
let arvoreNoServidor: unknown[] = []

function json(corpo: unknown, status = 200) {
  return new Response(JSON.stringify(corpo), { status, headers: { 'content-type': 'application/json' } })
}

function responder({ metodo, caminho, corpo }: Pedido): Response {
  if (caminho === '/collections' && metodo === 'GET') return json([{ id: 'c1', name: 'Loja', variables: [] }])
  if (caminho === '/workspace' && metodo === 'GET') return json({ tabs: [], activeTabId: null })
  if (caminho === '/workspace') return json({})
  if (caminho === '/collections/c1/tree') return json(arvoreNoServidor)
  if (caminho === '/collections/c1/mocks' && metodo === 'GET') return json([...mocksNoServidor.values()])
  if (caminho === '/collections/c1/mocks' && metodo === 'POST') {
    contador += 1
    const mock = { ...corpo, id: `m${contador}`, collectionId: 'c1', position: 1, createdAt: QUANDO, updatedAt: QUANDO }
    mocksNoServidor.set(mock.id, mock)
    return json(mock)
  }
  const doMock = /^\/mocks\/([^/]+)$/.exec(caminho)?.[1]
  if (doMock && metodo === 'GET') {
    const mock = mocksNoServidor.get(doMock)
    return mock ? json(mock) : json({ error: 'não existe' }, 404)
  }
  if (doMock && metodo === 'PUT') {
    const mock = { ...mocksNoServidor.get(doMock), ...corpo, id: doMock, collectionId: 'c1' }
    mocksNoServidor.set(doMock, mock)
    return json(mock)
  }
  if (caminho === '/collections/c1/requests' && metodo === 'POST') {
    contador += 1
    return json({ ...corpo, id: `r${contador}`, collectionId: 'c1' })
  }
  const daRequisicao = /^\/requests\/([^/]+)$/.exec(caminho)?.[1]
  if (daRequisicao && metodo === 'PUT') return json({ ...corpo, id: daRequisicao, collectionId: 'c1' })
  if (caminho === '/run' && metodo === 'POST') {
    return json({ status: 200, statusText: '200 OK', headers: {}, body: 'ok', bodyBase64: false, size: 2, durationMs: 1, contentType: 'text/plain' })
  }
  if (/\/mock$/.test(caminho)) return json({ collectionId: 'c1', enabled: false, port: 0 })
  return json([])
}

globalThis.fetch = (async (entrada: string, init?: RequestInit) => {
  const pedido: Pedido = {
    metodo: (init?.method ?? 'GET').toUpperCase(),
    caminho: String(entrada).replace(/^.*\/api/, '').replace(/\?.*$/, ''),
    corpo: init?.body ? JSON.parse(String(init.body)) : undefined,
    abortado: false,
  }
  pedidos.push(pedido)
  const resposta = () => (falhar?.(pedido) ? json({ error: 'falhou' }, 500) : responder(pedido))
  if (!segurar?.(pedido)) return resposta()
  return new Promise<Response>((resolve, reject) => {
    init?.signal?.addEventListener('abort', () => {
      pedido.abortado = true
      reject(new DOMException('abortado', 'AbortError'))
    })
    segurados.push(() => resolve(resposta()))
  })
}) as typeof fetch

/** Um WebSocket de mentira: guarda o que a interface manda pelo socket de controle. */
class SocketDeMentira {
  static OPEN = 1
  static abertos: SocketDeMentira[] = []
  readyState = 1
  enviados: { type: string; data?: string }[] = []
  onopen: (() => void) | null = null
  onmessage: ((e: { data: string }) => void) | null = null
  onclose: (() => void) | null = null
  constructor() {
    SocketDeMentira.abertos.push(this)
  }
  send(texto: string) {
    this.enviados.push(JSON.parse(texto))
  }
  close() {
    this.readyState = 3
  }
}
Object.assign(globalThis, { WebSocket: SocketDeMentira })

const esvaziar = () => new Promise((r) => setTimeout(r, 20))

/** Solta os pedidos parados, na ordem em que chegaram, e espera as respostas andarem. */
async function soltar() {
  for (const solta of segurados.splice(0)) solta()
  await esvaziar()
}

const doTipo = (metodo: string, caminho: string | RegExp) => (p: Pedido) =>
  p.metodo === metodo && (typeof caminho === 'string' ? p.caminho === caminho : caminho.test(p.caminho))

// --- o Vite do projeto ---

const WEB = fileURLToPath(new URL('../..', import.meta.url))
const cache = mkdtempSync(join(tmpdir(), 'resqui-provider-abas-vite-'))
let vite: ViteDevServer
type Componente = (props: Record<string, unknown>) => unknown
let WorkspaceProvider: Componente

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
  WorkspaceProvider = (await vite.ssrLoadModule('/src/hooks/workspace-provider.tsx')).WorkspaceProvider
})

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

beforeEach(() => {
  pedidos.length = 0
  segurar = null
  falhar = null
  segurados.length = 0
  mocksNoServidor.clear()
  arvoreNoServidor = []
  SocketDeMentira.abertos.length = 0
  memoria.clear()
  memoria.set('resqui.collection', 'c1')
})

/** O provider montado: `passo` desenha, roda os efeitos e devolve as ações e as abas de agora. */
async function provider() {
  const h = montar(WorkspaceProvider, new Map(), { estrito: true })
  const ler = () => {
    const arvore = h.desenhar({ children: null })
    h.efeitos()
    const valores = elementos(arvore).map((e) => e.props.value as Record<string, unknown> | undefined)
    const ws = valores.find((v) => v && typeof v.saveMock === 'function') as unknown as WorkspaceValue
    const abas = valores.find((v) => v && Array.isArray(v.abas)) as unknown as {
      abas: AbaAberta[]
      abaAtiva: AbaAberta | null
    }
    return { ws, abas: abas.abas, abaAtiva: abas.abaAtiva }
  }
  ler()
  await esvaziar()
  ler()
  return {
    async passo() {
      await esvaziar()
      return ler()
    },
    desmontar: () => h.desmontar(),
  }
}

const daRequisicao = (abas: AbaAberta[], id: string) => abas.find((a) => a.id === id) as Tab
const criacoesDeRequisicao = () => pedidos.filter(doTipo('POST', '/collections/c1/requests'))
const criacoesDeMock = () => pedidos.filter(doTipo('POST', '/collections/c1/mocks'))

/** Um rascunho de requisição salvo: devolve o id de rascunho e o da requisição criada. */
async function rascunhoSalvo(p: Awaited<ReturnType<typeof provider>>, campos: { name: string; url: string }) {
  let { ws } = await p.passo()
  const antigo = ws.openDraft(campos) ?? assert.fail('sem rascunho')
  ;({ ws } = await p.passo())
  await ws.saveTab(antigo)
  const { abas } = await p.passo()
  const criada = abas.find((a) => a.id !== antigo && !(a as MockTab).kind && a.draft.name === campos.name)
  return { antigo, novo: criada?.id ?? assert.fail('a requisição não foi criada') }
}

test('mock novo salvo: uma chamada com o id antigo (Testar, tecla) acha a aba pelo id novo', async () => {
  const p = await provider()
  let { ws } = await p.passo()
  const antigo = ws.openNewMock({ path: '/pedidos', name: 'Pedidos' })
  assert.ok(antigo?.startsWith('mock:novo:'))
  ;({ ws } = await p.passo())

  const salvo = await ws.saveMock(antigo!)
  assert.ok(salvo)
  let { abas, abaAtiva } = await p.passo()
  const novo = `mock:${salvo.id}`
  assert.deepEqual(
    abas.map((a) => a.id),
    [novo],
  )
  assert.equal(abaAtiva?.id, novo, 'a aba da frente acompanha o id novo')

  // A resposta do Testar e uma tecla, ainda com o id de antes do Salvar.
  ;({ ws } = await p.passo())
  ws.setMockTest(antigo!, { query: 'a=1' })
  ws.updateMockDraft(antigo!, { name: 'Pedidos 2' })
  ;({ abas } = await p.passo())
  const aba = abas.find((a) => a.id === novo) as MockTab
  assert.equal(aba.teste.query, 'a=1', 'o resultado do Testar não se perde')
  assert.equal(aba.draft.name, 'Pedidos 2', 'a tecla não se perde')
  p.desmontar()
})

test('idEmVigor: o id antigo de uma aba que o Salvar renomeou leva ao id de agora; sem troca, o próprio', async () => {
  // É o que o painel do mock usa para seguir a aba do "Salvar e abrir requisição"
  // durante o desenho: o id do clique (mock:novo:N) e o de agora.
  const p = await provider()
  let { ws } = await p.passo()
  const antigo = ws.openNewMock({ path: '/itens', name: 'Itens' }) ?? assert.fail('sem aba')
  ;({ ws } = await p.passo())
  assert.equal(ws.idEmVigor(antigo), antigo, 'antes do Salvar, o próprio')
  const salvo = (await ws.saveMock(antigo)) ?? assert.fail('não salvou')
  ;({ ws } = await p.passo())
  assert.equal(ws.idEmVigor(antigo), `mock:${salvo.id}`)
  assert.equal(ws.idEmVigor(`mock:${salvo.id}`), `mock:${salvo.id}`)
  assert.equal(ws.idEmVigor('mock:outro'), 'mock:outro', 'um id que nunca trocou')

  // O mesmo com o rascunho de requisição.
  const { antigo: rascunho, novo: criada } = await rascunhoSalvo(p, { name: 'Lista', url: 'http://x.test/a' })
  ;({ ws } = await p.passo())
  assert.equal(ws.idEmVigor(rascunho), criada)
  p.desmontar()
})

test('rascunho de requisição salvo: updateDraft e setTabSection com o id antigo acham a requisição criada', async () => {
  const p = await provider()
  const { antigo, novo } = await rascunhoSalvo(p, { name: 'Lista', url: 'http://x.test/a' })
  let { ws, abas, abaAtiva } = await p.passo()
  assert.notEqual(novo, antigo)
  assert.equal(abaAtiva?.id, novo, 'a aba da frente acompanha o id novo')

  ws.updateDraft(antigo, { name: 'Lista 2' })
  ws.setTabSection(antigo, 'headers')
  ;({ abas } = await p.passo())
  assert.equal(daRequisicao(abas, novo).draft.name, 'Lista 2')
  assert.equal(daRequisicao(abas, novo).section, 'headers')
  p.desmontar()
})

test('dois Ctrl/Cmd+S seguidos num rascunho de requisição criam uma requisição só', async () => {
  const p = await provider()
  let { ws } = await p.passo()
  const id = ws.openDraft({ name: 'Lista', url: 'http://x.test/a' }) ?? assert.fail('sem rascunho')
  ;({ ws } = await p.passo())

  segurar = doTipo('POST', '/collections/c1/requests')
  const primeiro = ws.saveTab(id)
  const segundo = ws.saveTab(id)
  await esvaziar()
  await soltar()
  await Promise.all([primeiro, segundo])
  await soltar()

  assert.equal(criacoesDeRequisicao().length, 1, 'um POST só')
  const { abas } = await p.passo()
  assert.equal(abas.length, 1)
  p.desmontar()
})

test('dois Salvar seguidos num mock novo criam um mock só', async () => {
  const p = await provider()
  let { ws } = await p.passo()
  const id = ws.openNewMock({ path: '/pedidos' }) ?? assert.fail('sem aba')
  ;({ ws } = await p.passo())

  segurar = doTipo('POST', '/collections/c1/mocks')
  const primeiro = ws.saveMock(id)
  const segundo = ws.saveMock(id)
  await esvaziar()
  await soltar()
  const [salvo, ignorado] = await Promise.all([primeiro, segundo])
  assert.ok(salvo)
  assert.equal(ignorado, null)
  assert.equal(criacoesDeMock().length, 1, 'um POST só')
  const { abas } = await p.passo()
  assert.deepEqual(
    abas.map((a) => a.id),
    [`mock:${salvo.id}`],
  )
  p.desmontar()
})

test('a guarda do Salvar sai no fim, também quando a API falha: o Salvar seguinte vai', async () => {
  const p = await provider()
  let { ws } = await p.passo()

  // Mock novo: a criação falha, e a seguinte vai.
  const mock = ws.openNewMock({ path: '/pedidos' }) ?? assert.fail('sem aba')
  ;({ ws } = await p.passo())
  falhar = doTipo('POST', '/collections/c1/mocks')
  assert.equal(await ws.saveMock(mock), null)
  falhar = null
  const salvo = (await ws.saveMock(mock)) ?? assert.fail('o segundo Salvar não foi')
  assert.equal(criacoesDeMock().length, 2)

  // Mock salvo: dois Salvar, um depois do outro, mandam dois PUT.
  ;({ ws } = await p.passo())
  const idDoMock = `mock:${salvo.id}`
  ws.updateMockDraft(idDoMock, { name: 'Um' })
  ;({ ws } = await p.passo())
  await ws.saveMock(idDoMock)
  ws.updateMockDraft(idDoMock, { name: 'Dois' })
  ;({ ws } = await p.passo())
  await ws.saveMock(idDoMock)
  assert.equal(pedidos.filter(doTipo('PUT', `/mocks/${salvo.id}`)).length, 2)

  // Rascunho de requisição: a criação falha, e a seguinte vai.
  const rascunho = ws.openDraft({ name: 'Lista', url: 'http://x.test/a' }) ?? assert.fail('sem rascunho')
  ;({ ws } = await p.passo())
  falhar = doTipo('POST', '/collections/c1/requests')
  await ws.saveTab(rascunho)
  falhar = null
  ;({ ws } = await p.passo())
  await ws.saveTab(rascunho)
  assert.equal(criacoesDeRequisicao().length, 2)

  // Requisição salva: dois Salvar, um depois do outro, mandam dois PUT.
  const { abas } = await p.passo()
  const criada = abas.find((a) => a.id !== rascunho && !(a as MockTab).kind)?.id ?? assert.fail('sem requisição')
  ;({ ws } = await p.passo())
  await ws.saveTab(criada)
  ;({ ws } = await p.passo())
  await ws.saveTab(criada)
  assert.equal(pedidos.filter(doTipo('PUT', `/requests/${criada}`)).length, 2)
  p.desmontar()
})

test('o Salvar de uma aba não trava o de outra', async () => {
  const p = await provider()
  let { ws } = await p.passo()
  const a = ws.openDraft({ name: 'A', url: 'http://x.test/a' }) ?? assert.fail('sem rascunho')
  const b = ws.openDraft({ name: 'B', url: 'http://x.test/b' }) ?? assert.fail('sem rascunho')
  ;({ ws } = await p.passo())
  segurar = doTipo('POST', '/collections/c1/requests')
  const salvandoA = ws.saveTab(a)
  const salvandoB = ws.saveTab(b)
  await esvaziar()
  assert.equal(criacoesDeRequisicao().length, 2, 'o de B não espera o de A')
  await soltar()
  await Promise.all([salvandoA, salvandoB])
  p.desmontar()
})

test('requisição salva: Salvar, editar e Salvar de novo com o primeiro ainda em curso manda os dois, e fica a edição (como na main)', async () => {
  const p = await provider()
  const { novo } = await rascunhoSalvo(p, { name: 'Lista', url: 'http://x.test/a' })
  let { ws, abas } = await p.passo()

  // O segundo Salvar chega enquanto o primeiro ainda relê a árvore.
  segurar = doTipo('GET', '/collections/c1/tree')
  ws.updateDraft(novo, { name: 'Um' })
  ;({ ws } = await p.passo())
  const primeiro = ws.saveTab(novo)
  ;({ ws } = await p.passo())
  ws.updateDraft(novo, { name: 'Dois' })
  ;({ ws } = await p.passo())
  const segundo = ws.saveTab(novo)
  await esvaziar()
  const puts = () => pedidos.filter(doTipo('PUT', `/requests/${novo}`))
  assert.deepEqual(
    puts().map((q) => q.corpo?.name),
    ['Um', 'Dois'],
    'o segundo Salvar foi',
  )
  await soltar()
  await Promise.all([primeiro, segundo])

  // O segundo Salvar chega enquanto o PUT do primeiro ainda corre.
  segurar = doTipo('PUT', `/requests/${novo}`)
  ;({ ws } = await p.passo())
  ws.updateDraft(novo, { name: 'Três' })
  ;({ ws } = await p.passo())
  const terceiro = ws.saveTab(novo)
  ;({ ws } = await p.passo())
  ws.updateDraft(novo, { name: 'Quatro' })
  ;({ ws } = await p.passo())
  const quarto = ws.saveTab(novo)
  await esvaziar()
  assert.deepEqual(
    puts().map((q) => q.corpo?.name),
    ['Um', 'Dois', 'Três', 'Quatro'],
  )
  await soltar()
  await Promise.all([terceiro, quarto])
  ;({ abas } = await p.passo())
  const aba = daRequisicao(abas, novo)
  assert.equal(aba.draft.name, 'Quatro', 'fica o que a pessoa escreveu por último')
  assert.equal(aba.saved?.name, 'Quatro')
  p.desmontar()
})

test('renomear pela árvore: a aba aberta leva o nome novo, o resto do rascunho fica, e o Salvar não desfaz', async () => {
  const p = await provider()
  const { novo } = await rascunhoSalvo(p, { name: 'Lista', url: 'http://x.test/a' })
  const outra = await rascunhoSalvo(p, { name: 'Outra', url: 'http://x.test/b' })
  let { ws, abas } = await p.passo()
  ws.updateDraft(novo, { url: 'http://x.test/editada' })
  ;({ ws } = await p.passo())

  await ws.renameRequest(novo, 'Catálogo')
  ;({ ws, abas } = await p.passo())
  const aba = daRequisicao(abas, novo)
  assert.equal(aba.draft.name, 'Catálogo')
  assert.equal(aba.saved?.name, 'Catálogo')
  assert.equal(aba.draft.url, 'http://x.test/editada', 'a edição pendente fica')
  assert.equal(aba.saved?.url, 'http://x.test/a', 'e continua não salva')
  assert.equal(daRequisicao(abas, outra.novo).draft.name, 'Outra')

  await ws.saveTab(novo)
  const puts = pedidos.filter(doTipo('PUT', `/requests/${novo}`))
  assert.equal(puts.at(-1)?.corpo?.name, 'Catálogo', 'o Salvar manda o nome novo')
  p.desmontar()
})

test('renomear pela árvore que falha: um erro com a causa, e a aba fica como estava', async () => {
  const p = await provider()
  const { novo } = await rascunhoSalvo(p, { name: 'Lista', url: 'http://x.test/a' })
  let { ws, abas } = await p.passo()
  falhar = doTipo('PUT', `/requests/${novo}`)
  const antes = new Set(toast.getHistory().map((t) => t.id))
  await ws.renameRequest(novo, 'Catálogo')
  ;({ ws, abas } = await p.passo())
  assert.equal(daRequisicao(abas, novo).draft.name, 'Lista')
  const novos = toast.getHistory().filter((t) => !antes.has(t.id)) as { type?: string; title?: unknown; description?: unknown }[]
  assert.deepEqual(
    novos.map((t) => [t.type, t.title, t.description]),
    [['error', 'Não foi possível renomear a requisição.', 'Falhou.']],
  )
  p.desmontar()
})

test('excluir uma pasta fecha as abas das requisições dela, em qualquer nível, e só elas; se falha, nenhuma', async () => {
  const p = await provider()
  const a = await rascunhoSalvo(p, { name: 'Na pasta', url: 'http://x.test/a' })
  const b = await rascunhoSalvo(p, { name: 'Na subpasta', url: 'http://x.test/b' })
  const c = await rascunhoSalvo(p, { name: 'Na raiz', url: 'http://x.test/c' })
  const no = (id: string, parentId: string | null) => ({ id, type: 'request', name: id, method: 'GET', parentId, position: 0 })
  arvoreNoServidor = [
    {
      id: 'f1', type: 'folder', name: 'Pasta', parentId: null, position: 0,
      children: [{ id: 'f2', type: 'folder', name: 'Sub', parentId: 'f1', position: 0, children: [no(b.novo, 'f2')] }, no(a.novo, 'f1')],
    },
    no(c.novo, null),
  ]
  let { ws, abas } = await p.passo()
  await ws.reloadTree()
  ;({ ws } = await p.passo())

  falhar = doTipo('DELETE', '/folders/f1')
  await ws.deleteFolder('f1')
  ;({ ws, abas } = await p.passo())
  assert.equal(abas.length, 3, 'a pasta continua lá, e as abas também')

  falhar = null
  ws.setActiveTabId(a.novo)
  ;({ ws } = await p.passo())
  await ws.deleteFolder('f1')
  const fim = await p.passo()
  assert.deepEqual(fim.abas.map((t) => t.id), [c.novo])
  assert.equal(fim.abaAtiva?.id, c.novo, 'a da frente passa à que ficou')
  p.desmontar()
})

test('excluir uma pasta leva para a raiz o rascunho nunca salvo que nasceu nela, em qualquer nível, e ele se salva', async () => {
  const p = await provider()
  const pasta = (id: string, parentId: string | null, children: unknown[] = []) => ({
    id, type: 'folder', name: id, parentId, position: 0, children,
  })
  arvoreNoServidor = [pasta('f1', null, [pasta('f2', 'f1')]), pasta('f3', null)]
  let { ws, abas } = await p.passo()
  await ws.reloadTree()
  ;({ ws } = await p.passo())
  const naPasta = ws.openDraft({ name: 'Na pasta', url: 'http://x.test/a' }, 'f1') ?? assert.fail('sem rascunho')
  const naSubpasta = ws.openDraft({ name: 'Na subpasta', url: 'http://x.test/b' }, 'f2') ?? assert.fail('sem rascunho')
  const emOutra = ws.openDraft({ name: 'Em outra', url: 'http://x.test/c' }, 'f3') ?? assert.fail('sem rascunho')
  ;({ ws } = await p.passo())
  const pastas = () => [naPasta, naSubpasta, emOutra].map((id) => daRequisicao(abas, id).draft.folderId)

  falhar = doTipo('DELETE', '/folders/f1')
  await ws.deleteFolder('f1')
  ;({ ws, abas } = await p.passo())
  assert.deepEqual(pastas(), ['f1', 'f2', 'f3'], 'a pasta continua lá, e os rascunhos nela')

  falhar = null
  await ws.deleteFolder('f1')
  ;({ ws, abas } = await p.passo())
  assert.deepEqual(pastas(), [null, null, 'f3'])
  assert.equal(daRequisicao(abas, naPasta).draft.url, 'http://x.test/a', 'o resto do rascunho fica')

  await ws.saveTab(naPasta)
  assert.equal(criacoesDeRequisicao().at(-1)?.corpo?.folderId ?? null, null, 'o Salvar cria na raiz')
  p.desmontar()
})

test('envio num rascunho salvo no meio: a resposta chega à aba criada, e o Parar e o fechar acham o envio', async () => {
  const p = await provider()
  let { ws, abas } = await p.passo()
  segurar = doTipo('POST', '/run')
  const envios = () => pedidos.filter(doTipo('POST', '/run'))

  // A resposta chega à aba criada.
  const um = ws.openDraft({ name: 'Um', url: 'http://x.test/1' }) ?? assert.fail('sem rascunho')
  ;({ ws } = await p.passo())
  const enviandoUm = ws.runTab(um)
  ;({ ws } = await p.passo())
  await ws.saveTab(um)
  ;({ ws, abas } = await p.passo())
  const criadaUm = abas.find((a) => (a as Tab).draft.name === 'Um')?.id ?? assert.fail('sem aba')
  assert.notEqual(criadaUm, um)
  assert.equal(daRequisicao(abas, criadaUm).running, true, 'continua enviando')
  await soltar()
  await enviandoUm
  ;({ ws, abas } = await p.passo())
  assert.equal(daRequisicao(abas, criadaUm).running, false, 'o envio terminou na aba criada')
  assert.equal(daRequisicao(abas, criadaUm).response?.body, 'ok', 'a resposta chegou')

  // O Parar da aba criada acha o envio começado no rascunho.
  const dois = ws.openDraft({ name: 'Dois', url: 'http://x.test/2' }) ?? assert.fail('sem rascunho')
  ;({ ws } = await p.passo())
  const enviandoDois = ws.runTab(dois)
  ;({ ws } = await p.passo())
  await ws.saveTab(dois)
  ;({ ws, abas } = await p.passo())
  const criadaDois = abas.find((a) => (a as Tab).draft.name === 'Dois')?.id ?? assert.fail('sem aba')
  ws.stopTab(criadaDois)
  await esvaziar()
  assert.equal(envios().at(-1)?.abortado, true, 'o Parar cortou o envio')
  // Sem o corte o envio continuaria parado no servidor de mentira.
  await soltar()
  await enviandoDois
  ;({ abas } = await p.passo())
  assert.equal(daRequisicao(abas, criadaDois).running, false)

  // Fechar a aba criada encerra o envio começado no rascunho.
  ;({ ws } = await p.passo())
  const tres = ws.openDraft({ name: 'Três', url: 'http://x.test/3' }) ?? assert.fail('sem rascunho')
  ;({ ws } = await p.passo())
  const enviandoTres = ws.runTab(tres)
  ;({ ws } = await p.passo())
  await ws.saveTab(tres)
  ;({ ws, abas } = await p.passo())
  const criadaTres = abas.find((a) => (a as Tab).draft.name === 'Três')?.id ?? assert.fail('sem aba')
  ws.closeTab(criadaTres)
  await esvaziar()
  assert.equal(envios().at(-1)?.abortado, true, 'fechar cortou o envio')
  await soltar()
  await enviandoTres
  p.desmontar()
})

test('sessão de WebSocket num rascunho salvo no meio: a mensagem e o Parar acham a sessão', async () => {
  const p = await provider()
  let { ws, abas } = await p.passo()
  const id = ws.openDraft({ name: 'Socket', url: 'ws://x.test/s' }) ?? assert.fail('sem rascunho')
  ;({ ws } = await p.passo())
  void ws.runTab(id)
  const [socket] = SocketDeMentira.abertos
  assert.ok(socket, 'a sessão abriu')
  socket.onopen?.()
  ;({ ws } = await p.passo())
  await ws.saveTab(id)
  ;({ ws, abas } = await p.passo())
  const criada = abas[0]?.id ?? assert.fail('sem aba')
  assert.notEqual(criada, id)

  ws.sendMessage(criada, 'oi')
  ws.stopTab(criada)
  assert.deepEqual(
    socket.enviados.map((e) => e.type),
    ['start', 'send', 'close'],
    'a mensagem e o Parar chegaram à sessão',
  )
  p.desmontar()
})

test('geração com IA a partir de um mock novo: a aba dá lugar à do mock criado, e o id antigo a acha', async () => {
  const p = await provider()
  let { ws } = await p.passo()
  const antigo = ws.openNewMock({ method: 'GET', path: '/pedidos/{{id}}', name: 'Pedido' }) ?? assert.fail('sem aba')
  ;({ ws } = await p.passo())
  mocksNoServidor.set('m7', {
    id: 'm7',
    collectionId: 'c1',
    name: 'Pedido gerado',
    method: 'GET',
    path: '/pedidos/{{pedido}}',
    status: 200,
    headers: [],
    kind: 'code',
    code: 'function handle() {}',
    enabled: true,
    position: 1,
    createdAt: QUANDO,
    updatedAt: QUANDO,
  })
  await ws.aposGeracao(antigo, { atualizados: [], criados: [{ id: 'm7', method: 'GET', path: '/pedidos/{{pedido}}' }] })
  let { abas, abaAtiva } = await p.passo()
  assert.deepEqual(
    abas.map((a) => a.id),
    ['mock:m7'],
  )
  assert.equal(abaAtiva?.id, 'mock:m7', 'a aba da frente acompanha')

  ;({ ws } = await p.passo())
  ws.setMockTest(antigo, { query: 'b=2' })
  ;({ abas } = await p.passo())
  assert.equal((abas[0] as MockTab).teste.query, 'b=2', 'a chamada com o id antigo acha a aba')

  // Um segundo "Criar" no mesmo diálogo reescreve o mock e avisa com o id de
  // onde a geração foi aberta (o do mock novo): a aba recarrega a versão nova.
  mocksNoServidor.set('m7', { ...mocksNoServidor.get('m7'), code: 'function handle() { return 2 }', updatedAt: '2026-12-01T10:05:00Z' })
  ;({ ws } = await p.passo())
  await ws.aposGeracao(antigo, { atualizados: ['m7'], criados: [{ id: 'm7', method: 'GET', path: '/pedidos/{{pedido}}' }] })
  ;({ abas } = await p.passo())
  assert.equal((abas[0] as MockTab).draft.code, 'function handle() { return 2 }', 'o segundo Criar chega à aba')
  p.desmontar()
})

test('openNewMock gera nomes distintos entre si e saveMock bloqueia nome repetido na coleção', async () => {
  const p = await provider()
  let { ws } = await p.passo()
  const a1 = ws.openNewMock({ path: '/um' }) ?? assert.fail('sem aba 1')
  const a2 = ws.openNewMock({ path: '/dois' }) ?? assert.fail('sem aba 2')
  const a3 = ws.openNewMock({ path: '/tres' }) ?? assert.fail('sem aba 3')
  let { abas } = await p.passo()
  const nomes = [a1, a2, a3].map((id) => (abas.find((a) => a.id === id) as MockTab).draft.name)
  assert.deepEqual(nomes, ['Novo mock', 'Novo mock 2', 'Novo mock 3'])

  // Salvar o primeiro e tentar salvar o segundo com o mesmo nome deve ser bloqueado antes do POST.
  ;({ ws } = await p.passo())
  const salvo = (await ws.saveMock(a1)) ?? assert.fail('primeiro mock não salvou')
  ;({ ws } = await p.passo())
  ws.updateMockDraft(a2, { name: salvo.name })
  ;({ ws } = await p.passo())
  const antes = criacoesDeMock().length
  const recusado = await ws.saveMock(a2)
  assert.equal(recusado, null)
  assert.equal(criacoesDeMock().length, antes, 'não deve enviar POST para nome repetido')
  p.desmontar()
})
