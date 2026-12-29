// O diálogo da rodada, no desenho raso (tests/lib/raso.ts): o título segue o
// que vai ser executado, as ações do fim moram no rodapé, e uma rodada que não
// executou nada não mostra progresso nem resumo.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer, type ViteDevServer } from 'vite'
import { textosDe } from '../../src/i18n/index.ts'
import type { TreeNode } from '../../src/lib/types.ts'
import { comTexto, doComponente, elementos, montar, textoDe } from '../lib/raso.ts'

type Componente = (props: Record<string, unknown>) => unknown

/** O que o servidor responde à próxima rodada. */
let responder: () => Response = () => new Response('{}', { status: 404 })
globalThis.fetch = (async () => responder()) as typeof fetch

const cache = mkdtempSync(join(tmpdir(), 'resqui-rodada-dialogo-vite-'))
let vite: ViteDevServer
let RunnerDialog: Componente

before(async () => {
  vite = await createServer({
    root: fileURLToPath(new URL('../..', import.meta.url)),
    configFile: 'vite.config.ts',
    configLoader: 'native',
    cacheDir: cache,
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  ;({ RunnerDialog } = await vite.ssrLoadModule('/src/components/runner-dialog.tsx'))
})

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const t = textosDe('pt-BR')
const esvaziar = () => new Promise((r) => setTimeout(r, 20))

const arvore = [
  {
    type: 'folder',
    id: 'p1',
    name: 'Pedidos',
    children: [{ type: 'request', id: 'r1', name: 'Criar', method: 'POST' }],
  },
  { type: 'request', id: 'r2', name: 'Saúde', method: 'GET' },
] as unknown as TreeNode[]

function abrir(folderId: string | null) {
  const d = montar(RunnerDialog)
  const props = {
    open: true,
    onOpenChange: () => {},
    collection: { id: 'c1', name: 'Loja' },
    folderId,
    tree: arvore,
    environments: [],
  }
  return {
    /** A árvore de agora, com os efeitos do desenho já rodados. */
    tela() {
      d.desenhar(props)
      d.efeitos()
      return d.desenhar(props)
    },
    desmontar: () => d.desmontar(),
  }
}

const titulo = (tela: unknown) => textoDe(doComponente(tela, 'DialogTitle'))
const tem = (tela: unknown, nome: string) =>
  elementos(tela).some((e) => typeof e.type === 'function' && e.type.name === nome)
const botoes = (tela: unknown) =>
  elementos(tela)
    .filter((e) => typeof e.props.onClick === 'function')
    .map((e) => textoDe(e).trim())
const clicar = (tela: unknown, rotulo: string) => (comTexto(tela, rotulo).props.onClick as () => void)()

const fluxoDeEventos = (...eventos: unknown[]) =>
  new Response(eventos.map((e) => `data: ${JSON.stringify(e)}\n\n`).join(''), {
    headers: { 'content-type': 'text/event-stream' },
  })

const inicio = { type: 'start', collection: { id: 'c1', name: 'Loja' }, iterations: 1, plan: [] }
const terminada = {
  type: 'request',
  iteration: 0,
  position: 0,
  item: { id: 'r1', name: 'Criar', method: 'POST', path: ['Pedidos'] },
  response: { status: 201, statusText: 'Created', durationMs: 3, size: 2, method: 'POST', url: 'http://x.test/' },
  tests: null,
  console: null,
}

test('o título diz o que vai ser executado: a coleção, ou a pasta escolhida', () => {
  const daColecao = abrir(null)
  assert.equal(titulo(daColecao.tela()), 'Executar a coleção “Loja”')
  daColecao.desmontar()

  const daPasta = abrir('p1')
  assert.equal(titulo(daPasta.tela()), 'Executar a pasta “Pedidos”')
  // Trocar o escopo na tela troca o título junto.
  const escopo = doComponente(daPasta.tela(), 'RunnerConfig').props.onEscopo as (id: string | null) => void
  escopo(null)
  assert.equal(titulo(daPasta.tela()), 'Executar a coleção “Loja”')
  daPasta.desmontar()

  assert.equal(textosDe('en').rodada.dialogo.tituloDaPasta('Orders'), 'Run the folder “Orders”')
  assert.equal(textosDe('es').rodada.dialogo.tituloDaPasta('Pedidos'), 'Ejecutar la carpeta «Pedidos»')
})

test('os resultados guardam o título da pasta que rodou, mesmo com o escopo trocado depois', async () => {
  responder = () => fluxoDeEventos(inicio, terminada, { type: 'done', summary: {} })
  const d = abrir('p1')
  clicar(d.tela(), t.rodada.dialogo.rodarRequisicoes(1))
  await esvaziar()
  assert.equal(titulo(d.tela()), 'Executar a pasta “Pedidos”')

  clicar(d.tela(), t.rodada.dialogo.configurar)
  ;(doComponente(d.tela(), 'RunnerConfig').props.onEscopo as (id: string | null) => void)(null)
  assert.equal(titulo(d.tela()), 'Executar a coleção “Loja”')
  clicar(d.tela(), t.rodada.dialogo.verUltima)
  assert.equal(titulo(d.tela()), 'Executar a pasta “Pedidos”')
  d.desmontar()
})

test('no fim da rodada, exportar e executar de novo estão no rodapé; durante, só parar', async () => {
  let liberar = () => {}
  responder = () =>
    new Response(
      new ReadableStream({
        start(c) {
          const enviar = (e: unknown) => c.enqueue(new TextEncoder().encode(`data: ${JSON.stringify(e)}\n\n`))
          enviar(inicio)
          enviar(terminada)
          liberar = () => {
            enviar({ type: 'done', summary: {} })
            c.close()
          }
        },
      }),
      { headers: { 'content-type': 'text/event-stream' } },
    )
  const d = abrir(null)
  clicar(d.tela(), t.rodada.dialogo.rodarRequisicoes(2))
  await esvaziar()
  const durante = d.tela()
  assert.deepEqual(botoes(durante), [t.rodada.dialogo.configurar, t.comum.acoes.parar])
  assert.equal(comTexto(durante, t.rodada.dialogo.configurar).props.disabled, true)

  liberar()
  await esvaziar()
  const fim = d.tela()
  assert.deepEqual(botoes(fim), [
    t.rodada.dialogo.configurar,
    t.rodada.resumo.exportar,
    t.comum.acoes.fechar,
    t.rodada.resumo.rodarDeNovo,
  ])
  assert.ok(tem(fim, 'RunnerProgress') && tem(fim, 'RunnerSummary'))
  d.desmontar()
})

test('uma rodada recusada antes de começar mostra só o motivo, sem progresso nem resumo', async () => {
  responder = () =>
    new Response(JSON.stringify({ error: 'o CSV não tem cabeçalho' }), {
      status: 400,
      headers: { 'content-type': 'application/json' },
    })
  const d = abrir(null)
  clicar(d.tela(), t.rodada.dialogo.rodarRequisicoes(2))
  await esvaziar()
  const tela = d.tela()
  assert.ok(tem(tela, 'Situacao'))
  assert.ok(!tem(tela, 'RunnerProgress') && !tem(tela, 'RunnerSummary') && !tem(tela, 'RunnerResults'))
  assert.deepEqual(botoes(tela), [t.rodada.dialogo.configurar, t.comum.acoes.fechar, t.rodada.resumo.rodarDeNovo])
  d.desmontar()
})
