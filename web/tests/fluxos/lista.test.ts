// Excluir um fluxo pela lista da barra lateral, no desenho raso
// (tests/lib/raso.ts): a lixeira só pergunta, quem exclui é o botão da
// confirmação, e a falha mostra a causa que o servidor mandou.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { toast } from 'sonner'
import { createServer, type ViteDevServer } from 'vite'
import { textosDe } from '../../src/i18n/index.ts'
import { achar, comTexto, doComponente, montar, textoDe } from '../lib/raso.ts'

const pedidos: string[] = []
let falhar = false
globalThis.fetch = (async (url: string, init?: RequestInit) => {
  pedidos.push(`${(init?.method ?? 'GET').toUpperCase()} ${String(url).replace(/^.*\/api/, '')}`)
  return falhar
    ? new Response(JSON.stringify({ error: 'banco ocupado' }), {
        status: 500,
        headers: { 'content-type': 'application/json' },
      })
    : new Response(null, { status: 204 })
}) as typeof fetch

const cache = mkdtempSync(join(tmpdir(), 'resqui-fluxos-lista-vite-'))
let vite: ViteDevServer
let FlowList: (props: Record<string, unknown>) => unknown
let WorkspaceContext: unknown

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
  ;({ FlowList } = await vite.ssrLoadModule('/src/components/flow-list.tsx'))
  ;({ WorkspaceContext } = await vite.ssrLoadModule('/src/hooks/use-workspace.tsx'))
})

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

let recargas = 0
beforeEach(() => {
  pedidos.length = 0
  falhar = false
  recargas = 0
})

const t = textosDe('pt-BR')
const esvaziar = () => new Promise((r) => setTimeout(r, 10))

function lista() {
  const ws = {
    flows: [{ id: 'f1', collectionId: 'c1', name: 'Entrar', steps: [{ id: 's1' }] }],
    reloadFlows: async () => void recargas++,
  }
  const l = montar(FlowList, new Map([[WorkspaceContext, ws]]))
  return () => l.desenhar({ collectionId: 'c1' })
}

/** Clica na lixeira do fluxo; o alvo do clique é quem recebe o foco de volta. */
function pedirExclusao(tela: unknown) {
  const lixeira = achar(tela, (e) => e.props['aria-label'] === t.fluxos.lista.remover('Entrar'), 'a lixeira')
  ;(lixeira.props.onClick as (e: unknown) => void)({ currentTarget: { focus() {} } })
}
const confirmacao = (tela: unknown) => achar(tela, (e) => typeof e.props.open === 'boolean', 'a confirmação')

test('a lixeira do fluxo pergunta antes, com o nome dele; só a confirmação exclui', async () => {
  const tela = lista()
  assert.equal(confirmacao(tela()).props.open, false)
  pedirExclusao(tela())
  await esvaziar()
  assert.equal(confirmacao(tela()).props.open, true)
  assert.equal(textoDe(doComponente(tela(), 'AlertDialogTitle')), 'Excluir o fluxo “Entrar”?')
  assert.match(textoDe(doComponente(tela(), 'AlertDialogDescription')), /Não dá para desfazer\./)
  assert.deepEqual(pedidos, [], 'nada foi excluído ainda')

  ;(comTexto(tela(), t.comum.acoes.excluir).props.onClick as () => void)()
  await esvaziar()
  assert.deepEqual(pedidos, ['DELETE /flows/f1'])
  assert.equal(recargas, 1)
})

test('cancelar fecha a pergunta sem excluir', async () => {
  const tela = lista()
  pedirExclusao(tela())
  ;(confirmacao(tela()).props.onOpenChange as (aberta: boolean) => void)(false)
  await esvaziar()
  assert.equal(confirmacao(tela()).props.open, false)
  assert.deepEqual(pedidos, [])
})

test('a falha ao excluir mostra a causa do servidor, e a lista não recarrega', async () => {
  falhar = true
  const antes = new Set(toast.getHistory().map((x) => x.id))
  const tela = lista()
  pedirExclusao(tela())
  ;(comTexto(tela(), t.comum.acoes.excluir).props.onClick as () => void)()
  await esvaziar()
  const novos = toast
    .getHistory()
    .filter((x) => !antes.has(x.id))
    .map((x) => x as { type?: string; title?: unknown; description?: unknown })
  assert.deepEqual(
    novos.map((x) => [x.type, x.title, x.description]),
    [['error', t.fluxos.lista.erroAoRemover, 'Banco ocupado.']],
  )
  assert.equal(recargas, 0)
})
