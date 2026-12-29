// As ligações da casca que só existem no navegador, no desenho raso
// (tests/lib/raso.ts): para onde o foco volta quando uma confirmação fecha, o
// tema da pilha de avisos e a dica do rodapé cortado.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer, type ViteDevServer } from 'vite'
import { donoDoFoco } from '../../src/components/ui/dono-do-foco.ts'
import { textosDe } from '../../src/i18n/index.ts'
import { achar, montar } from '../lib/raso.ts'

const memoria = new Map<string, string>()
const armazenamento = {
  getItem: (k: string) => memoria.get(k) ?? null,
  setItem: (k: string, v: string) => void memoria.set(k, String(v)),
  removeItem: (k: string) => void memoria.delete(k),
}
Object.defineProperty(globalThis, 'localStorage', { value: armazenamento, configurable: true })

/** Um elemento de mentira: o bastante do DOM para o foco e os menus. */
class ElementoDeMentira {
  isConnected = true
  focos = 0
  menu: ElementoDeMentira | null
  /** O botão que o menu aponta no `aria-labelledby`, quando este é um menu. */
  botao: ElementoDeMentira | null
  constructor(menu: ElementoDeMentira | null = null, botao: ElementoDeMentira | null = null) {
    this.menu = menu
    this.botao = botao
  }
  closest() {
    return this.menu
  }
  getAttribute() {
    return this.botao ? 'botao' : null
  }
  get ownerDocument() {
    return { getElementById: () => this.botao }
  }
  contains(outro: ElementoDeMentira) {
    return outro.menu === this
  }
  focus() {
    this.focos++
  }
}
const documento = { activeElement: null as ElementoDeMentira | null }
Object.assign(globalThis, {
  HTMLElement: ElementoDeMentira,
  window: {
    localStorage: armazenamento,
    matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
    location: { search: '', origin: 'http://resqui.test', href: 'http://resqui.test/' },
    addEventListener() {},
    removeEventListener() {},
    parent: null,
  },
})

const cache = mkdtempSync(join(tmpdir(), 'resqui-foco-vite-'))
let vite: ViteDevServer
type Componente = (props: Record<string, unknown>) => unknown
let AlertDialogContent: Componente
let App: Componente
let SidebarFooter: Componente
let WorkspaceContext: unknown
let TabsContext: unknown
let aoPedirConfiguracoes: (ouvinte: (aba: string) => void) => () => void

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
  ;({ AlertDialogContent } = await vite.ssrLoadModule('/src/components/ui/alert-dialog.tsx'))
  App = (await vite.ssrLoadModule('/src/App.tsx')).default
  ;({ SidebarFooter } = await vite.ssrLoadModule('/src/components/sidebar-footer.tsx'))
  ;({ WorkspaceContext, TabsContext } = await vite.ssrLoadModule('/src/hooks/use-workspace.tsx'))
  ;({ aoPedirConfiguracoes } = await vite.ssrLoadModule('/src/lib/abrir-configuracoes.ts'))
  // Só agora: com um `document`, o sonner escreveria o CSS dele ao carregar.
  Object.assign(globalThis, { document: documento })
})

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const como = (e: ElementoDeMentira | null) => e as unknown as Element | null

test('donoDoFoco: num menu, o botão que o abriu; num submenu, o do menu de fora; fora de menu, o próprio', () => {
  const botao = new ElementoDeMentira()
  assert.equal(donoDoFoco(null), null)
  assert.equal(donoDoFoco(como(botao)), botao)

  const menu = new ElementoDeMentira(null, botao)
  const item = new ElementoDeMentira(menu)
  assert.equal(donoDoFoco(como(item)), botao)

  const submenu = new ElementoDeMentira(null, item)
  assert.equal(donoDoFoco(como(new ElementoDeMentira(submenu))), botao)

  // Um menu sem botão conhecido: fica o que há.
  const solto = new ElementoDeMentira(new ElementoDeMentira())
  assert.equal(donoDoFoco(como(solto)), solto)
})

/** Uma confirmação que abre com o foco em `ativo` e fecha; `entre` roda com ela aberta. */
function abrirEFechar(ativo: ElementoDeMentira, props: Record<string, unknown> = {}, entre = () => {}) {
  const arvore = montar(AlertDialogContent).desenhar(props)
  const conteudo = achar(arvore, (e) => e.props['data-slot'] === 'alert-dialog-content', 'o conteúdo')
  const evento = () => ({
    defaultPrevented: false,
    preventDefault() {
      this.defaultPrevented = true
    },
  })
  documento.activeElement = ativo
  ;(conteudo.props.onOpenAutoFocus as (e: unknown) => void)(evento())
  entre()
  const aoFechar = evento()
  ;(conteudo.props.onCloseAutoFocus as (e: unknown) => void)(aoFechar)
  return aoFechar.defaultPrevented
}

test('confirmação: o foco volta a quem a abriu, ou ao botão do menu quando veio de um item dele', () => {
  const botao = new ElementoDeMentira()
  assert.equal(abrirEFechar(botao), true, 'o destino do Radix é prevenido')
  assert.equal(botao.focos, 1)

  const doMenu = new ElementoDeMentira()
  const item = new ElementoDeMentira(new ElementoDeMentira(null, doMenu))
  // O menu some com a confirmação aberta.
  abrirEFechar(item, {}, () => void (item.isConnected = false))
  assert.deepEqual([doMenu.focos, item.focos], [1, 0])
})

test('confirmação: quem abriu e sumiu não recebe foco, e quem previne o evento escolhe o destino', () => {
  const excluido = new ElementoDeMentira()
  assert.equal(abrirEFechar(excluido, {}, () => void (excluido.isConnected = false)), false)
  assert.equal(excluido.focos, 0)

  const botao = new ElementoDeMentira()
  const outro = new ElementoDeMentira()
  abrirEFechar(botao, {
    onCloseAutoFocus: (e: { preventDefault: () => void }) => {
      e.preventDefault()
      outro.focus()
    },
  })
  assert.deepEqual([botao.focos, outro.focos], [0, 1])
})

/** Um workspace de mentira: o que ninguém listou não faz nada. */
const workspace = (campos: Record<string, unknown>) =>
  new Proxy(campos, { get: (o, k: string) => (k in o ? o[k] : () => undefined) })

test('os avisos seguem o tema da tela, também depois da troca na paleta', () => {
  memoria.set('resqui.theme', 'light')
  const contextos = new Map<unknown, unknown>([
    [WorkspaceContext, workspace({ environments: [], activeEnvironmentId: null })],
    [TabsContext, { tabs: [], activeTab: null, abas: [], abaAtiva: null }],
  ])
  const casca = achar(
    montar(App).desenhar({}),
    (e) => typeof e.type === 'function' && (e.type as { name?: string }).name === 'Workspace',
    'a casca',
  )
  const h = montar(casca.type as unknown as Componente, contextos)
  const tema = () => achar(h.desenhar({}), (e) => 'containerAriaLabel' in e.props, 'os avisos').props.theme
  assert.equal(tema(), 'light')
  const { temaEscuro } = textosDe('pt-BR').nucleo.cabecalho
  const paleta = achar(h.desenhar({}), (e) => typeof e.props.onToggleTheme === 'function', 'a paleta de comandos')
  assert.throws(() => achar(h.desenhar({}), (e) => e.props['aria-label'] === temaEscuro, 'o botão do tema'))
  ;(paleta.props.onToggleTheme as () => void)()
  assert.equal(tema(), 'dark')
})

test('rodapé: o estado do servidor mock, cortado numa barra estreita, vai inteiro na dica', () => {
  const contextos = new Map<unknown, unknown>([
    [WorkspaceContext, workspace({ tree: [], mocks: [], mockServer: null, activeCollectionId: 'c1' })],
  ])
  const { mockDesligado, configurarMock, abrirInspetor } = textosDe('pt-BR').nucleo.rodape
  const h = montar(SidebarFooter, contextos)
  const arvore = h.desenhar({})
  const linha = achar(arvore, (e) => e.props.children === mockDesligado, 'o estado')
  assert.equal(linha.props.title, mockDesligado)
  const pedidas: string[] = []
  const parar = aoPedirConfiguracoes((aba) => pedidas.push(aba))
  try {
    const botaoMock = achar(arvore, (e) => e.props['aria-label'] === configurarMock, 'o atalho do mock')
    ;(botaoMock.props.onClick as () => void)()
    assert.deepEqual(pedidas, ['mock'])

    const botaoInspetor = achar(arvore, (e) => e.props['aria-label'] === abrirInspetor, 'o atalho do inspetor')
    ;(botaoInspetor.props.onClick as () => void)()
    const modal = achar(h.desenhar({}), (e) => 'mockRunning' in e.props, 'o modal do inspetor')
    assert.equal(modal.props.open, true)
  } finally {
    parar()
  }
})
