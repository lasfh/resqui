// Ligações do histórico e do menu da árvore via desenho raso (tests/lib/raso.ts):
// confirmações de limpeza/exclusão, erro com causa do servidor e menu de pasta.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { toast } from 'sonner'
import { createServer, type ViteDevServer } from 'vite'
import type { TreeNode } from '../../src/lib/types.ts'
import { textosDe } from '../../src/i18n/index.ts'
import { achar, comTexto, elementos, montar, textoDe } from '../lib/raso.ts'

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
    addEventListener() {},
    removeEventListener() {},
  },
})
Object.defineProperty(globalThis, 'localStorage', { value: armazenamento, configurable: true })

const pedidos: string[] = []
/** Os métodos que voltam com erro. */
let falhar: string[] = []
const entrada = {
  id: 'h1', name: 'Saúde', method: 'GET', url: 'http://x.test/saude', status: 200, durationMs: 1, size: 2,
  createdAt: '2026-12-21T10:00:00Z',
}
globalThis.fetch = (async (url: string, init?: RequestInit) => {
  const metodo = (init?.method ?? 'GET').toUpperCase()
  pedidos.push(`${metodo} ${String(url).replace(/^.*\/api/, '').replace(/\?.*$/, '')}`)
  const falha = falhar.includes(metodo)
  return new Response(JSON.stringify(falha ? { error: 'banco ocupado' } : [entrada]), {
    status: falha ? 500 : 200,
    headers: { 'content-type': 'application/json' },
  })
}) as typeof fetch

const cache = mkdtempSync(join(tmpdir(), 'resqui-historico-vite-'))
let vite: ViteDevServer
type Componente = (props: Record<string, unknown>) => unknown
let HistoryDialog: Componente
let TreeItem: Componente
let Sidebar: Componente
let WorkspaceContext: unknown
let TabsContext: unknown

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
  ;({ HistoryDialog } = await vite.ssrLoadModule('/src/components/history-dialog.tsx'))
  ;({ TreeItem } = await vite.ssrLoadModule('/src/components/tree-item.tsx'))
  ;({ Sidebar } = await vite.ssrLoadModule('/src/components/sidebar.tsx'))
  ;({ WorkspaceContext, TabsContext } = await vite.ssrLoadModule('/src/hooks/use-workspace.tsx'))
})

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

beforeEach(() => {
  pedidos.length = 0
  falhar = []
})

const t = textosDe('pt-BR')
const esvaziar = () => new Promise((r) => setTimeout(r, 10))

/** O diálogo aberto, com a lista já carregada; `desenhar` devolve a árvore de agora. */
async function historico() {
  const h = montar(HistoryDialog)
  const props = { open: true, onOpenChange: () => {}, onReplay: () => {} }
  h.desenhar(props)
  h.efeitos()
  await esvaziar()
  return { desenhar: () => h.desenhar(props), desmontar: () => h.desmontar() }
}

const clicar = (arvore: unknown, rotulo: string) => (comTexto(arvore, rotulo).props.onClick as () => void)()
/** A confirmação: o elemento que contém a pergunta e diz se está aberta. */
const aberta = (arvore: unknown) =>
  achar(
    arvore,
    (e) => typeof e.props.open === 'boolean' && textoDe(e).startsWith(t.navegacao.historico.limparTitulo),
    'a confirmação',
  ).props.open

/** Os toasts que `fazer` causou: [tipo, título, detalhe]. */
async function toastsDe(fazer: () => Promise<void>) {
  const antes = new Set(toast.getHistory().map((x) => x.id))
  await fazer()
  return toast
    .getHistory()
    .filter((x) => !antes.has(x.id))
    .map((x) => x as { type?: string; title?: unknown; description?: unknown })
    .map((x) => [x.type, x.title, x.description])
}

/** A frase do topo do diálogo, e se só o leitor de tela a ouve. */
const descricaoEscondida = (arvore: unknown) =>
  achar(arvore, (e) => e.props.children === t.navegacao.historico.descricao, 'a descrição').props.className === 'sr-only'

test('histórico vazio: diz que está vazio, e "Clique em uma requisição…" fica só para o leitor de tela', async () => {
  const h = await historico()
  assert.equal(descricaoEscondida(h.desenhar()), false)
  clicar(h.desenhar(), t.comum.acoes.limpar)
  await esvaziar()
  assert.equal(descricaoEscondida(h.desenhar()), true)
  // Depois de limpar, "nenhuma enviada ainda" seria falso.
  assert.equal(t.navegacao.historico.vazio, 'O histórico está vazio.')
  h.desmontar()
})

test('limpar o histórico pergunta antes: só o botão da confirmação apaga', async () => {
  const h = await historico()
  assert.equal(aberta(h.desenhar()), false)
  clicar(h.desenhar(), t.navegacao.historico.limpar)
  await esvaziar()
  assert.equal(aberta(h.desenhar()), true)
  assert.deepEqual(pedidos, ['GET /history'], 'nada foi apagado ainda')

  clicar(h.desenhar(), t.comum.acoes.limpar)
  await esvaziar()
  assert.deepEqual(pedidos, ['GET /history', 'DELETE /history'])
  assert.ok(textoDe(h.desenhar()).includes(t.navegacao.historico.vazio))
  h.desmontar()
})

test('histórico: a falha ao carregar e ao limpar mostra a causa, e a lista fica', async () => {
  falhar = ['GET']
  const aoCarregar = await toastsDe(async () => (await historico()).desmontar())
  assert.deepEqual(aoCarregar, [['error', t.navegacao.historico.naoFoiPossivelCarregar, 'Banco ocupado.']])

  falhar = ['DELETE']
  const h = await historico()
  const aoLimpar = await toastsDe(async () => {
    clicar(h.desenhar(), t.comum.acoes.limpar)
    await esvaziar()
  })
  assert.deepEqual(aoLimpar, [['error', t.navegacao.historico.naoFoiPossivelLimpar, 'Banco ocupado.']])
  assert.ok(textoDe(h.desenhar()).includes('Saúde'))
  h.desmontar()
})

test('menu da pasta: "Descrição" só na coleção somente leitura, onde não há "Configurar pasta…"', () => {
  const node: TreeNode = { id: 'f1', type: 'folder', name: 'Pedidos', parentId: null, position: 0, children: [] }
  const itens = (somenteLeitura: boolean) =>
    elementos(
      montar(TreeItem).desenhar({ node, depth: 0, activeRequestId: null, somenteLeitura, expanded: new Set(), dragging: null }),
    )
      .filter((e) => typeof e.props.onSelect === 'function')
      .map((e) => textoDe(e).trim())
  const { configurarPasta } = t.navegacao.arvore
  const { descricao } = t.comum.campos
  assert.ok(itens(false).includes(configurarPasta) && !itens(false).includes(descricao), itens(false).join())
  assert.deepEqual(itens(true), [descricao])
})

// --- a confirmação de exclusão da barra lateral ---

/** O conteúdo da barra lateral montado, com o que ele mandou excluir. */
function barraLateral(colecao: Record<string, unknown> = {}) {
  const excluidos: string[] = []
  const no = (campos: Partial<TreeNode>) => ({ parentId: null, position: 0, ...campos }) as TreeNode
  const ativa = { id: 'c1', name: 'Loja', description: '', variables: [], ...colecao }
  const ws: Record<string, unknown> = {
    collections: [ativa],
    activeCollection: ativa,
    activeCollectionId: 'c1',
    tree: [
      no({ id: 'f1', type: 'folder', name: 'Pedidos', children: [] }),
      no({ id: 'r1', type: 'request', name: 'Saúde', method: 'GET' }),
    ],
    environments: [],
    mocks: [],
    flows: [],
    deleteCollection: (id: string) => void excluidos.push(`coleção ${id}`),
    deleteFolder: (id: string) => void excluidos.push(`pasta ${id}`),
    deleteRequest: (id: string) => void excluidos.push(`requisição ${id}`),
  }
  const contextos = new Map<unknown, unknown>([
    [WorkspaceContext, new Proxy(ws, { get: (o, k: string) => (k in o ? o[k] : () => undefined) })],
    [TabsContext, { tabs: [], activeTab: null, abas: [], abaAtiva: null }],
  ])
  // A casca só reduz as abas; o conteúdo é o `memo` que ela desenha.
  const casca = montar(Sidebar, contextos).desenhar({ onOpenSettings: () => {} })
  const conteudo = achar(casca, (e) => 'idsAbertos' in e.props, 'o conteúdo da barra')
  const h = montar((conteudo.type as unknown as { type: Componente }).type, contextos)
  const desenhar = () => h.desenhar(conteudo.props)
  /** A confirmação de agora: se está aberta, a pergunta e a consequência. */
  const confirmacao = () => {
    const dialogo = achar(
      desenhar(),
      (e) => typeof e.props.open === 'boolean' && textoDe(e).endsWith(t.comum.acoes.cancelar + t.comum.acoes.excluir),
      'a confirmação',
    )
    return { dialogo, aberta: dialogo.props.open, texto: textoDe(dialogo) }
  }
  /** O "Excluir" do menu de um item da árvore. */
  const excluirDaArvore = (id: string) => {
    const item = achar(desenhar(), (e) => (e.props.node as TreeNode | undefined)?.id === id, id)
    ;(item.props.onDelete as (n: unknown) => void)(item.props.node)
  }
  const excluirColecao = () => {
    const item = achar(
      desenhar(),
      (e) => typeof e.props.onSelect === 'function' && textoDe(e).trim() === t.navegacao.barraLateral.excluirColecao,
      'o Excluir coleção',
    )
    ;(item.props.onSelect as () => void)()
  }
  return { excluidos, confirmacao, excluirDaArvore, excluirColecao }
}

test('excluir pela barra lateral: pergunta pelo nome, diz a consequência, e só o Excluir da confirmação exclui', () => {
  const e = t.navegacao.exclusao
  const casos = [
    { tipo: 'colecao', nome: 'Loja', pedir: (b: ReturnType<typeof barraLateral>) => b.excluirColecao(), excluido: 'coleção c1' },
    { tipo: 'pasta', nome: 'Pedidos', pedir: (b: ReturnType<typeof barraLateral>) => b.excluirDaArvore('f1'), excluido: 'pasta f1' },
    { tipo: 'requisicao', nome: 'Saúde', pedir: (b: ReturnType<typeof barraLateral>) => b.excluirDaArvore('r1'), excluido: 'requisição r1' },
  ] as const
  for (const { tipo, nome, pedir, excluido } of casos) {
    const b = barraLateral()
    assert.equal(b.confirmacao().aberta, false, tipo)
    pedir(b)
    const pergunta = b.confirmacao()
    assert.equal(pergunta.aberta, true, tipo)
    assert.ok(pergunta.texto.startsWith(e.titulo(tipo, nome) + e[tipo]), pergunta.texto)
    assert.deepEqual(b.excluidos, [], `${tipo}: nada foi excluído ainda`)

    // Cancelar (ou Esc) fecha sem excluir.
    ;(pergunta.dialogo.props.onOpenChange as (aberta: boolean) => void)(false)
    assert.equal(b.confirmacao().aberta, false, tipo)
    assert.deepEqual(b.excluidos, [], tipo)

    pedir(b)
    clicar(b.confirmacao().dialogo, t.comum.acoes.excluir)
    assert.deepEqual(b.excluidos, [excluido])
  }
})

test('excluir uma coleção sincronizada: a confirmação diz que o arquivo fica', () => {
  const b = barraLateral({ source: { type: 'file', path: '/projeto/api.yaml' } })
  b.excluirColecao()
  const { texto } = b.confirmacao()
  assert.ok(texto.includes('api.yaml'), texto)
  assert.ok(!texto.includes(t.navegacao.exclusao.colecao), texto)
})
