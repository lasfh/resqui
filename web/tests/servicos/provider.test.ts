// WorkspaceProvider montado raso (tests/lib/raso.ts) com fetch falso para as
// rotas de serviço: criação, troca de id, validação, parada, exclusão, saveTab e bancada.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer, type ViteDevServer } from 'vite'
import type { WorkspaceValue } from '../../src/hooks/use-workspace.tsx'
import type { AbaAberta, ServiceTab } from '../../src/lib/tabs.ts'
import { elementos, montar } from '../lib/raso.ts'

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

const QUANDO = '2026-12-21T10:00:00Z'

interface Pedido {
  metodo: string
  caminho: string
  corpo: Record<string, unknown> | undefined
}

const pedidos: Pedido[] = []
const servicosNoServidor = new Map<string, Record<string, unknown>>()
let contador = 0
/** O mock da coleção no servidor de mentira: desligado até um PUT /mock ligá-lo. */
let mockLigado = false
/** Coleção de agente: o start é recusado com 409 untrusted. */
let colecaoDeAgente = false
/** Regressão: se um start recusado gravar `enabled: true`, a tela deve refletir o banco. */
let gravaLigadoAoRecusar = false

function json(corpo: unknown, status = 200) {
  return new Response(JSON.stringify(corpo), { status, headers: { 'content-type': 'application/json' } })
}

const estado = (id: string, state = 'stopped') => ({ serviceId: id, state, since: QUANDO })

function responder({ metodo, caminho, corpo }: Pedido): Response {
  if (caminho === '/collections' && metodo === 'GET') return json([{ id: 'c1', name: 'Loja', variables: [] }])
  if (caminho === '/workspace' && metodo === 'GET') return json({ tabs: [], activeTabId: null })
  if (caminho === '/workspace') return json({})
  if (caminho === '/collections/c1/services' && metodo === 'GET') {
    return json([...servicosNoServidor.values()].map((s) => ({ service: s, status: estado(String(s.id)) })))
  }
  if (caminho === '/collections/c1/services' && metodo === 'POST') {
    contador += 1
    const s = { ...corpo, id: `s${contador}`, collectionId: 'c1', position: 1, approved: true, createdAt: QUANDO, updatedAt: QUANDO }
    servicosNoServidor.set(String(s.id), s)
    return json({ service: s, status: estado(String(s.id), 'starting') }, 201)
  }
  const doServico = /^\/services\/([^/]+)$/.exec(caminho)?.[1]
  if (doServico && metodo === 'GET') {
    const s = servicosNoServidor.get(doServico)
    return s ? json({ service: s, status: estado(doServico) }) : json({ error: 'não existe' }, 404)
  }
  if (doServico && metodo === 'PUT') {
    const s = { ...servicosNoServidor.get(doServico), ...corpo, id: doServico, updatedAt: '2026-12-21T11:00:00Z' }
    servicosNoServidor.set(doServico, s)
    return json({ service: s, status: estado(doServico, 'starting') })
  }
  if (doServico && metodo === 'DELETE') {
    servicosNoServidor.delete(doServico)
    return new Response(null, { status: 204 })
  }
  const acao = /^\/services\/([^/]+)\/(start|stop)$/.exec(caminho)
  if (acao && metodo === 'POST') {
    const s = servicosNoServidor.get(acao[1])
    if (acao[2] === 'start' && colecaoDeAgente) {
      if (s && gravaLigadoAoRecusar) s.enabled = true
      return json({ error: 'Esta coleção foi criada por um agente: serviços não rodam nela.', state: 'untrusted' }, 409)
    }
    if (s) s.enabled = acao[2] === 'start'
    if (acao[2] === 'stop') return json({ status: estado(acao[1], 'stopped') })
    // Com o mock desligado, o start liga e espera a porta: 200, stopped com port-off.
    if (!mockLigado) return json({ status: { ...estado(acao[1], 'stopped'), reason: 'port-off' } })
    return json({ status: estado(acao[1], 'starting') })
  }
  if (/\/mock$/.test(caminho)) {
    if (metodo === 'PUT') mockLigado = corpo?.enabled === true
    return json({ collectionId: 'c1', enabled: mockLigado, port: 4010, running: mockLigado, url: mockLigado ? 'http://127.0.0.1:4010' : '', routes: [] })
  }
  return json([])
}

globalThis.fetch = (async (entrada: string, init?: RequestInit) => {
  const pedido: Pedido = {
    metodo: (init?.method ?? 'GET').toUpperCase(),
    caminho: String(entrada).replace(/^.*\/api/, '').replace(/\?.*$/, ''),
    corpo: init?.body ? JSON.parse(String(init.body)) : undefined,
  }
  pedidos.push(pedido)
  return responder(pedido)
}) as typeof fetch

const esvaziar = () => new Promise((r) => setTimeout(r, 20))

const WEB = fileURLToPath(new URL('../..', import.meta.url))
const cache = mkdtempSync(join(tmpdir(), 'resqui-servicos-provider-vite-'))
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
  servicosNoServidor.clear()
  mockLigado = false
  colecaoDeAgente = false
  gravaLigadoAoRecusar = false
  memoria.clear()
  memoria.set('resqui.collection', 'c1')
})

async function provider() {
  const h = montar(WorkspaceProvider, new Map(), { estrito: true })
  const ler = () => {
    const arvore = h.desenhar({ children: null })
    h.efeitos()
    const valores = elementos(arvore).map((e) => e.props.value as Record<string, unknown> | undefined)
    const ws = valores.find((v) => v && typeof v.saveService === 'function') as unknown as WorkspaceValue
    const abas = valores.find((v) => v && Array.isArray(v.abas)) as unknown as { abas: AbaAberta[]; abaAtiva: AbaAberta | null }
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

const doTipo = (metodo: string, caminho: string) => pedidos.filter((p) => p.metodo === metodo && p.caminho === caminho)

/** Um serviço novo preenchido como o cartão da predefinição o deixa. */
const PREENCHIDO = {
  name: 'node-1',
  mode: 'preset' as const,
  preset: 'node' as const,
  image: 'node:lts-alpine',
  command: ['node', 'server.js'],
  files: [{ path: 'server.js', content: 'console.log(process.env.PORT)' }],
}

test('serviço novo: a aba nasce nos cartões; o Salvar cria (POST) e a aba troca para servico:<id>', async () => {
  const p = await provider()
  let { ws } = await p.passo()
  const antigo = ws.openNewService()
  assert.equal(antigo, 'servico:novo:1')
  let r = await p.passo()
  const nova = r.abas.find((a) => a.id === antigo) as ServiceTab
  assert.equal(nova.kind, 'service')
  assert.equal(nova.escolhendo, true)
  assert.equal(r.abaAtiva?.id, antigo)

  ws = r.ws
  ws.updateServiceDraft(antigo!, PREENCHIDO)
  ;({ ws } = await p.passo())
  const salvo = await ws.saveService(antigo!)
  assert.equal(salvo?.id, 's1')
  const [post] = doTipo('POST', '/collections/c1/services')
  assert.equal(post.corpo?.name, 'node-1')
  assert.equal(post.corpo?.image, 'node:lts-alpine')
  assert.equal(post.corpo?.approved, true, 'quem cria pela tela aprova')
  assert.deepEqual(post.corpo?.files, [{ path: 'server.js', content: 'console.log(process.env.PORT)' }])

  r = await p.passo()
  assert.deepEqual(
    r.abas.map((a) => a.id),
    ['servico:s1'],
  )
  assert.equal(r.abaAtiva?.id, 'servico:s1', 'a aba da frente acompanha o id novo')
  const aba = r.abas[0] as ServiceTab
  assert.equal(aba.escolhendo, false)
  assert.equal(aba.arquivo, 'server.js')
  assert.ok(doTipo('GET', '/collections/c1/services').length >= 2, 'a lista da barra lateral é relida')
  assert.equal(r.ws.servicos[0]?.service.id, 's1')

  // Uma tecla com o id de antes do Salvar acha a aba pelo id novo.
  r.ws.updateServiceDraft(antigo!, { port: 3000 })
  r = await p.passo()
  assert.equal((r.abas[0] as ServiceTab).draft.port, 3000)

  // O Ctrl/Cmd+S (saveTab) numa aba de serviço grava pelo PUT.
  await r.ws.saveTab('servico:s1')
  const [put] = doTipo('PUT', '/services/s1')
  assert.equal(put.corpo?.port, 3000)
  p.desmontar()
})

test('o Salvar recusa antes de mandar o que o servidor recusaria', async () => {
  const p = await provider()
  let { ws } = await p.passo()
  const id = ws.openNewService()!
  ;({ ws } = await p.passo())
  ws.updateServiceDraft(id, { ...PREENCHIDO, name: 'Nome Inválido' })
  ;({ ws } = await p.passo())
  assert.equal(await ws.saveService(id), null)
  assert.equal(doTipo('POST', '/collections/c1/services').length, 0)
  p.desmontar()
})

test('Parar acompanha na aba sem sujá-la; apagar fecha a aba e relê a lista', async () => {
  servicosNoServidor.set('s9', {
    ...PREENCHIDO,
    id: 's9',
    collectionId: 'c1',
    enabled: true,
    approved: true,
    port: 8080,
    pathPrefix: '/',
    cors: 'resqui',
    workdir: '/app',
    network: 'none',
    buildNetwork: 'none',
    memoryMiB: 512,
    cpus: 1,
    readyTimeoutSec: 30,
    position: 1,
    createdAt: QUANDO,
    updatedAt: QUANDO,
  })
  const p = await provider()
  let r = await p.passo()
  await r.ws.openService('s9')
  r = await p.passo()
  assert.equal(r.abaAtiva?.id, 'servico:s9')
  assert.equal((r.abaAtiva as ServiceTab).saved?.enabled, true)

  const novo = await r.ws.setServiceEnabled('s9', false)
  assert.equal(novo?.state, 'stopped')
  assert.equal(doTipo('POST', '/services/s9/stop').length, 1)
  r = await p.passo()
  const aba = r.abas[0] as ServiceTab
  assert.equal(aba.saved?.enabled, false)
  assert.equal(aba.draft.enabled, false)

  // A bancada guarda o tipo e o id do serviço, sem rascunho (não há edição).
  await p.passo()
  await new Promise((pronto) => setTimeout(pronto, 450))
  await p.passo()
  const bancada = doTipo('PUT', '/workspace').at(-1)?.corpo as { tabs: Record<string, unknown>[] } | undefined
  assert.deepEqual(bancada?.tabs, [{ id: 'servico:s9', kind: 'service', serviceId: 's9' }])

  assert.equal(await r.ws.deleteService('s9'), true)
  r = await p.passo()
  assert.equal(doTipo('DELETE', '/services/s9').length, 1)
  assert.deepEqual(r.abas, [])
  p.desmontar()
})

/** Um serviço salvo no servidor de mentira, com os campos do GET. */
function noServidor(id: string, campos: Record<string, unknown> = {}) {
  servicosNoServidor.set(id, {
    ...PREENCHIDO,
    id,
    collectionId: 'c1',
    enabled: false,
    approved: true,
    port: 8080,
    pathPrefix: '/',
    cors: 'resqui',
    workdir: '/app',
    network: 'none',
    buildNetwork: 'auto',
    memoryMiB: 512,
    cpus: 1,
    readyTimeoutSec: 30,
    position: 1,
    createdAt: QUANDO,
    updatedAt: QUANDO,
    ...campos,
  })
}

test('Iniciar com o mock desligado: o serviço fica ligado à espera da porta, e ligar o mock relê a lista (13.1)', async () => {
  noServidor('s1')
  const p = await provider()
  let r = await p.passo()
  await r.ws.openService('s1')
  r = await p.passo()
  assert.equal((r.abaAtiva as ServiceTab).saved?.enabled, false)

  const novo = await r.ws.setServiceEnabled('s1', true)
  assert.equal(novo?.state, 'stopped')
  assert.equal(novo?.reason, 'port-off')
  r = await p.passo()
  const aba = r.abas[0] as ServiceTab
  assert.equal(aba.saved?.enabled, true, 'o interruptor mostra o ligado do servidor')
  assert.equal(aba.draft.enabled, true)

  // Ligar o mock da coleção relê a lista dos serviços (os ligados sobem com a porta).
  const antes = doTipo('GET', '/collections/c1/services').length
  await r.ws.applyMockServer({ enabled: true })
  await p.passo()
  assert.ok(doTipo('GET', '/collections/c1/services').length > antes, 'relida depois de ligar o mock')
  const depoisDeLigar = doTipo('GET', '/collections/c1/services').length
  r = await p.passo()
  await r.ws.applyMockServer({ enabled: false })
  await p.passo()
  assert.ok(doTipo('GET', '/collections/c1/services').length > depoisDeLigar, 'e depois de desligar')
  p.desmontar()
})

test('o Iniciar recusado (409) relê o serviço: a aba mostra o ligado que ficou no servidor, não o que supôs (13.1)', async () => {
  noServidor('s2')
  colecaoDeAgente = true
  gravaLigadoAoRecusar = true
  const p = await provider()
  let r = await p.passo()
  await r.ws.openService('s2')
  r = await p.passo()
  const getsAntes = doTipo('GET', '/services/s2').length
  assert.equal(await r.ws.setServiceEnabled('s2', true), null)
  r = await p.passo()
  assert.ok(doTipo('GET', '/services/s2').length > getsAntes, 'o 409 relê o serviço')
  assert.equal((r.abas[0] as ServiceTab).saved?.enabled, true, 'o servidor de antes ligou: a tela mostra')

  // O servidor de agora não grava ao recusar: a aba continua desligada.
  gravaLigadoAoRecusar = false
  servicosNoServidor.get('s2')!.enabled = false
  await r.ws.reloadServicos()
  // Um passo desenha a lista nova (e a conciliação roda no efeito); o outro, a aba acertada.
  await p.passo()
  r = await p.passo()
  assert.equal((r.abas[0] as ServiceTab).saved?.enabled, false, 'a lista relida põe o ligado do servidor na aba')
  assert.equal(await r.ws.setServiceEnabled('s2', true), null)
  r = await p.passo()
  assert.equal((r.abas[0] as ServiceTab).saved?.enabled, false)
  p.desmontar()
})

test('o ligado que muda por fora chega à aba pela lista, sem sujá-la; o PUT leva o ligado do servidor, nunca o do rascunho', async () => {
  noServidor('s3', { enabled: false })
  const p = await provider()
  let r = await p.passo()
  await r.ws.openService('s3')
  r = await p.passo()
  // Outra janela liga o serviço; a lista relida (a cada 3 s, ou depois de uma ação) traz.
  servicosNoServidor.get('s3')!.enabled = true
  await r.ws.reloadServicos()
  await p.passo()
  r = await p.passo()
  let aba = r.abas[0] as ServiceTab
  assert.equal(aba.saved?.enabled, true)
  assert.equal(aba.draft.enabled, true)

  // Um rascunho com outro "ligado" (de uma bancada velha, digamos) e uma edição de verdade.
  r.ws.updateServiceDraft('servico:s3', { enabled: false, port: 3000 })
  r = await p.passo()
  await r.ws.saveTab('servico:s3')
  const put = doTipo('PUT', '/services/s3').at(-1)
  assert.equal(put?.corpo?.port, 3000)
  assert.equal(put?.corpo?.enabled, true, 'o PUT não desliga o serviço por um rascunho')
  r = await p.passo()
  aba = r.abas[0] as ServiceTab
  assert.equal(aba.saved?.enabled, true)
  p.desmontar()
})
