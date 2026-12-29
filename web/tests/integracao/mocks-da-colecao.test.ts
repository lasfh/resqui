// `reloadMocks` deve reler a coleção ativa no momento da releitura (evita que
// um save anterior sobrescreva a barra lateral após troca de coleção) e avisar
// onde trocar a porta quando o servidor mock falha ao ligar.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { toast } from 'sonner'
import { createServer, type ViteDevServer } from 'vite'
import { textosDe } from '../../src/i18n/index.ts'
import { montar } from '../lib/raso.ts'

const pedidos: string[] = []
/** A lista da coleção que fica parada até `soltar` (null: nenhuma). */
let segurarAListaDe: string | null = null
const segurados: (() => void)[] = []
/** A porta está ocupada: gravar a configuração do servidor mock falha. */
let portaOcupada = false
globalThis.fetch = (async (url: string, init?: RequestInit) => {
  pedidos.push(String(url))
  if (portaOcupada && init?.method === 'PUT') {
    return new Response(JSON.stringify({ error: 'a porta 8081 está em uso' }), {
      status: 409,
      headers: { 'content-type': 'application/json' },
    })
  }
  const colecao = /\/collections\/([^/]+)\/mocks$/.exec(String(url))?.[1]
  const corpo = colecao ? [{ id: `mock-de-${colecao}`, collectionId: colecao }] : String(url).includes('/mock') ? { enabled: false } : []
  const resposta = () => new Response(JSON.stringify(corpo), { status: 200, headers: { 'content-type': 'application/json' } })
  if (colecao && colecao === segurarAListaDe) return new Promise<Response>((r) => segurados.push(() => r(resposta())))
  return resposta()
}) as typeof fetch

const WEB = fileURLToPath(new URL('../..', import.meta.url))
const cache = mkdtempSync(join(tmpdir(), 'resqui-mocks-da-colecao-vite-'))
let vite: ViteDevServer
type Valor = {
  mocks: { id: string }[]
  mocksDaColecao: string | null
  reloadMocks: () => Promise<void>
  applyMockServer: (patch: { enabled?: boolean; port?: number }) => Promise<unknown>
  servidorNoAr: (collectionId: string) => Promise<unknown>
}
let useMocksAndFlows: (collectionId: string | null) => Valor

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
  useMocksAndFlows = (await vite.ssrLoadModule('/src/hooks/workspace/use-mocks-and-flows.ts')).useMocksAndFlows
})

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const esvaziar = () => new Promise((r) => setTimeout(r, 20))

test('reloadMocks guardado de quando A era a ativa relê a coleção ativa de agora (B)', async () => {
  let valor!: Valor
  const hook = montar((props: { colecao: string | null }) => {
    valor = useMocksAndFlows(props.colecao)
    return null
  })

  hook.desenhar({ colecao: 'A' })
  hook.efeitos()
  await esvaziar()
  hook.desenhar({ colecao: 'A' })
  assert.equal(valor.mocksDaColecao, 'A')
  // A ação do workspace criada com A ativa guarda este reloadMocks.
  const daHoraDoClique = valor.reloadMocks

  hook.desenhar({ colecao: 'B' })
  hook.efeitos()
  await esvaziar()
  hook.desenhar({ colecao: 'B' })
  assert.equal(valor.mocksDaColecao, 'B')

  // O Salvar volta e relê pela função antiga.
  pedidos.length = 0
  await daHoraDoClique()
  await esvaziar()
  hook.desenhar({ colecao: 'B' })
  const lidas = pedidos.filter((u) => u.endsWith('/mocks'))
  assert.equal(lidas.length, 1, lidas.join(' '))
  assert.ok(lidas[0].endsWith('/collections/B/mocks'), lidas[0])
  assert.equal(valor.mocksDaColecao, 'B', 'a lista é a da coleção ativa')
  assert.deepEqual(
    valor.mocks.map((m) => m.id),
    ['mock-de-B'],
  )
  hook.desmontar()
})

test('trocar de coleção relê a lista da nova', async () => {
  let valor!: Valor
  const hook = montar((props: { colecao: string | null }) => {
    valor = useMocksAndFlows(props.colecao)
    return null
  })
  hook.desenhar({ colecao: 'A' })
  hook.efeitos()
  await esvaziar()
  hook.desenhar({ colecao: 'C' })
  hook.efeitos()
  await esvaziar()
  hook.desenhar({ colecao: 'C' })
  assert.equal(valor.mocksDaColecao, 'C')
  assert.deepEqual(
    valor.mocks.map((m) => m.id),
    ['mock-de-C'],
  )
  hook.desenhar({ colecao: null })
  hook.efeitos()
  await esvaziar()
  hook.desenhar({ colecao: null })
  assert.equal(valor.mocksDaColecao, null)
  assert.deepEqual(valor.mocks, [])
  hook.desmontar()
})

test('trocar de coleção duas vezes depressa: a lista da do meio, chegando por último, não vence', async () => {
  let valor!: Valor
  const hook = montar((props: { colecao: string | null }) => {
    valor = useMocksAndFlows(props.colecao)
    return null
  })
  hook.desenhar({ colecao: 'A' })
  hook.efeitos()
  await esvaziar()

  // A lista de B demora; a pessoa já passou para C, cuja lista chega antes.
  segurarAListaDe = 'B'
  hook.desenhar({ colecao: 'B' })
  hook.efeitos()
  await esvaziar()
  hook.desenhar({ colecao: 'C' })
  hook.efeitos()
  await esvaziar()
  hook.desenhar({ colecao: 'C' })
  assert.equal(valor.mocksDaColecao, 'C')

  segurarAListaDe = null
  for (const soltar of segurados.splice(0)) soltar()
  await esvaziar()
  hook.desenhar({ colecao: 'C' })
  assert.equal(valor.mocksDaColecao, 'C', 'a lista de B chegou depois e não tomou o lugar da de C')
  assert.deepEqual(
    valor.mocks.map((m) => m.id),
    ['mock-de-C'],
  )
  hook.desmontar()
})

test('porta ocupada: ligar diz onde trocar a porta, com a causa; desligar e mudar a porta dizem só o que falhou', async () => {
  let valor!: Valor
  const hook = montar((props: { colecao: string | null }) => {
    valor = useMocksAndFlows(props.colecao)
    return null
  })
  hook.desenhar({ colecao: 'A' })
  hook.efeitos()
  await esvaziar()
  hook.desenhar({ colecao: 'A' })

  portaOcupada = true
  const avisoDe = async (fazer: () => Promise<unknown>) => {
    const antes = new Set(toast.getHistory().map((x) => x.id))
    assert.equal(await fazer(), null)
    await esvaziar()
    return (toast.getHistory() as { id: unknown; type?: string; title?: unknown; description?: unknown }[])
      .filter((x) => !antes.has(x.id as never))
      .map((x) => [x.type, x.title, x.description])
  }
  try {
    const w = textosDe('pt-BR').nucleo.workspace
    const causa = 'A porta 8081 está em uso.'
    // O interruptor (rodapé e Configurações) e o "Salvar e abrir requisição".
    assert.deepEqual(await avisoDe(() => valor.applyMockServer({ enabled: true })), [['error', w.ligarServidorMock, causa]])
    assert.deepEqual(await avisoDe(() => valor.servidorNoAr('A')), [['error', w.ligarServidorMock, causa]])
    assert.deepEqual(await avisoDe(() => valor.applyMockServer({ port: 8082 })), [['error', w.aplicarServidorMock, causa]])
    assert.deepEqual(await avisoDe(() => valor.applyMockServer({ enabled: false })), [['error', w.aplicarServidorMock, causa]])
  } finally {
    portaOcupada = false
    hook.desmontar()
  }
})
