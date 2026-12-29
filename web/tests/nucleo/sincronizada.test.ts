// Coleção sincronizada desenhada via Vite e `react-dom/server` (sem DOM nem
// efeitos): faixa, selo, restrições de edição e aviso em caso de 403.
import assert from 'node:assert/strict'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type Context, type FunctionComponent, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
// O sonner fica fora do Vite (dependência externa no SSR): o módulo que o
// feedback.ts recebe é este mesmo, e é nele que o teste escuta os avisos.
import { toast } from 'sonner'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'

const memoria = new Map<string, string>()
const armazenamento = {
  getItem: (k: string) => memoria.get(k) ?? null,
  setItem: (k: string, v: string) => void memoria.set(k, String(v)),
  removeItem: (k: string) => void memoria.delete(k),
}
Object.defineProperty(globalThis, 'localStorage', { value: armazenamento, configurable: true })
Object.assign(globalThis, {
  window: {
    localStorage: armazenamento,
    matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
    location: { search: '', origin: 'http://resqui.test' },
    addEventListener() {},
    removeEventListener() {},
  },
})

const WEB = fileURLToPath(new URL('../../', import.meta.url))
let vite: ViteDevServer
let i18n: typeof I18n
const fetchOriginal = globalThis.fetch

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    logLevel: 'silent',
    cacheDir: join(tmpdir(), 'resqui-testes-vite-sincronizada'),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
})

afterEach(() => {
  i18n.definirIdioma('pt-BR')
  globalThis.fetch = fetchOriginal
})

after(async () => {
  await vite?.close()
})

async function carregar<T>(arquivo: string): Promise<T> {
  return (await vite.ssrLoadModule(arquivo)) as T
}

/** O texto visível e o dos atributos de texto, sem as tags. */
function texto(html: string): string {
  const atributos = [...html.matchAll(/\s(?:title|aria-label)="([^"]*)"/g)].map((m) => m[1])
  return [html.replace(/<[^>]+>/g, ' '), ...atributos]
    .join(' ')
    .replace(/&quot;/g, '"')
    .replace(/&#x27;/g, "'")
    .replace(/&amp;/g, '&')
    .replace(/\s+/g, ' ')
    .trim()
}

// --- dados simulados ---

const QUANDO = '2026-12-14T10:00:00Z'
const ARQUIVO = 'api/petstore.openapi.yaml'

const colecao = {
  id: 'c1',
  name: 'Petstore',
  description: 'Pets',
  auth: { type: 'none' },
  headers: [],
  variables: [{ key: 'baseUrl', value: 'http://localhost:8080/v1', enabled: true }],
  options: { timeoutSeconds: 30, followRedirects: true, skipTlsVerify: false, httpVersion: 'auto', cookieJar: true },
  source: { key: 'file:///home/ana/projeto/api/petstore.openapi.yaml', path: ARQUIVO, syncedAt: QUANDO },
  createdAt: QUANDO,
  updatedAt: QUANDO,
}

const arvore = [
  {
    id: 'f1',
    type: 'folder',
    name: 'pets',
    parentId: null,
    position: 0,
    children: [{ id: 'r1', type: 'request', name: 'listPets', method: 'GET', parentId: 'f1', position: 0 }],
  },
]

const requisicao = {
  id: 'r1',
  collectionId: 'c1',
  folderId: 'f1',
  name: 'listPets',
  method: 'GET',
  url: '{{baseUrl}}/pets',
  headers: [],
  query: [],
  cookies: [],
  pathVariables: [],
  body: { mode: 'none' },
  auth: { type: 'inherit' },
  scripts: {},
  description: 'Lists pets.',
  examples: [{ id: 'e1', name: 'ok', status: 200, headers: [] }],
  options: {},
  sourceKey: 'GET /pets',
  position: 0,
  createdAt: QUANDO,
  updatedAt: QUANDO,
}

/**
 * O workspace de mentira: o que o desenho lê, com a coleção sincronizada (ou
 * comum, com `comum`). Ação que ninguém listou não faz nada — o desenho não
 * clica.
 */
function workspace(comum = false, extra: Record<string, unknown> = {}): Record<string, unknown> {
  const c = { ...(comum ? { ...colecao, source: undefined } : colecao), ...(extra.colecao as object) }
  const base: Record<string, unknown> = {
    collections: [c],
    activeCollection: c,
    activeCollectionId: 'c1',
    tree: extra.tree ?? arvore,
    loadingTree: false,
    environments: [],
    activeEnvironmentId: null,
    runOptionsOf: () => colecao.options,
    variables: [],
    globals: [],
    mocks: [],
    flows: [],
    caminhosAte: () => [],
    mockServer: null,
    draftOf: () => requisicao,
  }
  return new Proxy(base, { get: (o, k: string) => (k in o ? o[k] : () => undefined) })
}

async function desenhar(
  no: ReactNode,
  comum = false,
  aba: { id: string; draft: unknown; saved: unknown } = { id: 'r1', draft: requisicao, saved: requisicao },
  extra: Record<string, unknown> = {},
) {
  const { WorkspaceContext, TabsContext } = await carregar<{
    WorkspaceContext: Context<unknown>
    TabsContext: Context<unknown>
  }>('/src/hooks/use-workspace.tsx')
  const tab = { response: null, running: false, section: 'params', ...aba }
  return renderToStaticMarkup(
    createElement(
      WorkspaceContext.Provider,
      { value: workspace(comum, extra) },
      createElement(
        TabsContext.Provider,
        // A forma inteira do TabsValue: a barra lê a lista dos dois tipos (`abas`).
        { value: { tabs: [tab], activeTabId: tab.id, activeTab: tab, abas: [tab], abaAtiva: tab } },
        no,
      ),
    ),
  )
}

// --- Faixa e selo ------------------------------------------------------------------

test('faixa e selo da coleção sincronizada nos três idiomas', async () => {
  const { SyncBanner, SeloSincronizada } = await carregar<{
    SyncBanner: FunctionComponent<{ nome: string; arquivo: string; onUnlink: () => void }>
    SeloSincronizada: FunctionComponent<{ arquivo: string }>
  }>('/src/components/sync-banner.tsx')
  const html = () =>
    renderToStaticMarkup(
      createElement(SyncBanner, { nome: 'Petstore', arquivo: ARQUIVO, onUnlink: async () => true }),
    )
  // O caminho vai no `title` também: o texto da faixa sai sem ele.
  const faixa = () => {
    const tudo = texto(html())
    const dica = tudo.lastIndexOf(` ${ARQUIVO}`)
    return tudo.slice(0, dica) + tudo.slice(dica + ARQUIVO.length + 1)
  }
  const selo = () => texto(renderToStaticMarkup(createElement(SeloSincronizada, { arquivo: ARQUIVO })))

  assert.equal(
    faixa(),
    `Sincronizada com ${ARQUIVO} Somente leitura. Mudanças numa requisição valem só para o envio. Desvincular`,
  )
  assert.match(selo(), /^somente leitura Sincronizada com api\/petstore\.openapi\.yaml$/)

  i18n.definirIdioma('en')
  assert.equal(
    faixa(),
    `Synced with ${ARQUIVO} Read-only. Changes to a request only apply when sending it. Unlink`,
  )
  assert.match(selo(), /^read-only Synced with api\/petstore\.openapi\.yaml$/)

  i18n.definirIdioma('es')
  assert.equal(
    faixa(),
    `Sincronizada con ${ARQUIVO} Solo lectura. Los cambios en una solicitud valen solo para el envío. Desvincular`,
  )
  assert.match(selo(), /^solo lectura Sincronizada con api\/petstore\.openapi\.yaml$/)
})

test('faixa: o caminho numa linha própria, cortado, inteiro na dica e isolado em <bdi>', async () => {
  const { SyncBanner } = await carregar<{
    SyncBanner: FunctionComponent<{ nome: string; arquivo: string; onUnlink: () => Promise<boolean> }>
  }>('/src/components/sync-banner.tsx')
  const longo = 'projeto/servicos/estoque/docs/openapi/estoque.swagger.json'
  const html = renderToStaticMarkup(createElement(SyncBanner, { nome: 'Estoque', arquivo: longo, onUnlink: async () => true }))
  // Linha própria (block), cortada com reticências (truncate), inteira no title.
  const caminho = html.match(/<code[^>]*>(?:(?!<\/code>).)*<\/code>/)?.[0] ?? ''
  assert.match(caminho, /class="[^"]*\bblock\b[^"]*\btruncate\b/, caminho)
  assert.match(caminho, new RegExp(`title="${longo}"`), caminho)
  assert.match(caminho, new RegExp(`<bdi>${longo}</bdi>`), caminho)
  // Nenhuma palavra quebrada no meio: nada de break-all em parte nenhuma.
  assert.doesNotMatch(html, /break-all/)
  // O botão não passa da borda: cabe na largura da faixa, e o rótulo corta.
  const botao = html.match(/<button[^>]*>(?:(?!<\/button>).)*<\/button>/)?.[0] ?? ''
  assert.match(botao, /max-w-full/, botao)
  assert.match(botao, /<span class="truncate">Desvincular<\/span>/, botao)
  // Barra lateral muito estreita (janela de ~520 px): a faixa é contêiner e o
  // ícone sai, para "Sincronizada" caber inteira na coluna do texto.
  assert.match(html, /^<div role="note" class="[^"]*@container[\s"]/, html)
  assert.match(html, /<svg[^>]*class="[^"]*@max-\[6rem\]:hidden/, html)
})

test('confirmações de excluir e de desvincular uma coleção sincronizada, nos três idiomas', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    const s = i18n.textosDe(idioma).nucleo.sincronizada
    // Excluir diz o que se perde e que o arquivo fica; o nome está no título.
    const excluir = s.excluirDescricao(ARQUIVO)
    assert.ok(excluir.includes(ARQUIVO), `${idioma}: ${excluir}`)
    // Desvincular diz que não há volta.
    const desvincular = s.desvincularDescricao(ARQUIVO)
    assert.ok(desvincular.includes(ARQUIVO), idioma)
    assert.notEqual(excluir, i18n.textosDe(idioma).navegacao.exclusao.colecao)
  }
  const pt = i18n.textosDe('pt-BR').nucleo.sincronizada
  assert.match(pt.excluirDescricao(ARQUIVO), /mocks e serviços .* não é alterado\. Não dá para desfazer\.$/)
  assert.match(pt.desvincularDescricao(ARQUIVO), /passa a ser editável .* Não dá para vincular de novo\.$/)
  assert.match(i18n.textosDe('en').nucleo.sincronizada.desvincularDescricao(ARQUIVO), /You can't link it again\.$/)
  assert.match(i18n.textosDe('es').nucleo.sincronizada.desvincularDescricao(ARQUIVO), /No se puede volver a vincular\.$/)
})

test('aviso de que a coleção acompanhou o arquivo: só as partes que mudaram, no plural certo', () => {
  const pt = i18n.textosDe('pt-BR').nucleo.sincronizada
  assert.equal(
    pt.acompanhou('Estoque', 'estoque.swagger.json', { updated: 2, added: 1, removed: 1 }),
    '“Estoque” sincronizada com estoque.swagger.json: 2 alteradas, 1 nova, 1 removida',
  )
  assert.equal(pt.acompanhou('Estoque', 'e.json', { updated: 1, added: 0, removed: 3 }), '“Estoque” sincronizada com e.json: 1 alterada, 3 removidas')
  assert.equal(pt.acompanhou('Estoque', 'e.json', { updated: 0, added: 2, removed: 0 }), '“Estoque” sincronizada com e.json: 2 novas')
  assert.equal(
    i18n.textosDe('en').nucleo.sincronizada.acompanhou('Inventory', 'i.json', { updated: 2, added: 1, removed: 1 }),
    '“Inventory” synced with i.json: 2 changed, 1 new, 1 removed',
  )
  assert.equal(
    i18n.textosDe('es').nucleo.sincronizada.acompanhou('Inventario', 'i.json', { updated: 1, added: 2, removed: 0 }),
    '«Inventario» se sincronizó con i.json: 1 modificada, 2 nuevas',
  )
})

// --- Barra lateral -----------------------------------------------------------------

test('barra lateral: faixa com Desvincular, selo no seletor e sem criar requisição ou pasta', async () => {
  const { Sidebar } = await carregar<{ Sidebar: FunctionComponent<{ onOpenSettings: () => void }> }>(
    '/src/components/sidebar.tsx',
  )
  const t = i18n.textosDe('pt-BR')
  const sincronizada = texto(await desenhar(createElement(Sidebar, { onOpenSettings: () => {} })))
  assert.ok(sincronizada.includes(`Sincronizada com ${ARQUIVO} Somente leitura`), sincronizada)
  assert.ok(sincronizada.includes(t.nucleo.sincronizada.desvincular))
  // O seletor (Radix) só desenha o valor no navegador; o selo dele é o
  // SeloSincronizada, conferido acima.
  assert.ok(!sincronizada.includes(`${t.comum.termos.requisicao} ${t.comum.termos.pasta}`), 'botões de criar sumiram')

  // A mesma coleção sem `source`: tudo volta, e a faixa some.
  const comum = texto(await desenhar(createElement(Sidebar, { onOpenSettings: () => {} }), true))
  assert.ok(!comum.includes(t.nucleo.sincronizada.desvincular))
  assert.ok(comum.includes(`${t.comum.termos.requisicao} ${t.comum.termos.pasta}`), comum)

  // A árvore não deixa arrastar numa coleção sincronizada.
  const html = await desenhar(createElement(Sidebar, { onOpenSettings: () => {} }))
  assert.doesNotMatch(html, /draggable="true"/)
  assert.match(await desenhar(createElement(Sidebar, { onOpenSettings: () => {} }), true), /draggable="true"/)
})

test('barra lateral: coleção sincronizada sem operações não manda criar requisição', async () => {
  const { Sidebar } = await carregar<{ Sidebar: FunctionComponent<{ onOpenSettings: () => void }> }>(
    '/src/components/sidebar.tsx',
  )
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const t = i18n.textosDe(idioma)
    const vazia = texto(await desenhar(createElement(Sidebar, { onOpenSettings: () => {} }), false, undefined, { tree: [] }))
    assert.ok(vazia.includes(t.nucleo.sincronizada.semOperacoes), `${idioma}: ${vazia}`)
    assert.ok(!vazia.includes(t.navegacao.barraLateral.colecaoVaziaDica), idioma)
    const comum = texto(await desenhar(createElement(Sidebar, { onOpenSettings: () => {} }), true, undefined, { tree: [] }))
    assert.ok(comum.includes(t.navegacao.barraLateral.colecaoVaziaDica), idioma)
  }
})

// --- Seletores: o valor encolhe, e o que vem depois dele fica à vista -----------------

/** O gatilho de um seletor (Radix) com o valor e o chevron, como o SSR o desenha. */
function gatilhos(html: string): string[] {
  return [...html.matchAll(/<button[^>]*data-slot="select-trigger"[^>]*>(?:(?!<\/button>).)*<\/button>/g)].map((m) => m[0])
}

test('seletores: o valor é marcado como select-value, filho direto do gatilho, antes do chevron', async () => {
  // As classes do gatilho (`*:data-[slot=select-value]:flex/min-w-0/truncate`)
  // só valem para um filho direto com a marca. Sem ela, o nome comprido de uma
  // coleção empurrava para fora o selo de sincronizada e o chevron.
  const { Sidebar } = await carregar<{ Sidebar: FunctionComponent<{ onOpenSettings: () => void }> }>(
    '/src/components/sidebar.tsx',
  )
  const { RequestPanel } = await carregar<{ RequestPanel: FunctionComponent<{ tab: unknown }> }>(
    '/src/components/request-panel.tsx',
  )
  const { SeletorDeIdioma } = await carregar<{ SeletorDeIdioma: FunctionComponent }>('/src/i18n/seletor.tsx')
  const tab = { id: 'r1', draft: requisicao, saved: requisicao, response: null, running: false, section: 'params' }
  const desenhos = {
    colecoes: gatilhos(await desenhar(createElement(Sidebar, { onOpenSettings: () => {} })))[0],
    metodo: gatilhos(await desenhar(createElement(RequestPanel, { tab })))[0],
    idioma: gatilhos(renderToStaticMarkup(createElement(SeletorDeIdioma)))[0],
  }
  for (const [nome, gatilho] of Object.entries(desenhos)) {
    assert.ok(gatilho, `${nome}: sem gatilho`)
    assert.match(gatilho, /\*:data-\[slot=select-value\]:min-w-0/, nome)
    // O valor vem logo depois da abertura do gatilho, e o chevron (que não
    // encolhe) depois dele.
    assert.match(gatilho, /^<button[^>]*><span data-slot="select-value"[^>]*>.*<\/span><svg[^>]*lucide-chevron-down[^>]*shrink-0/, `${nome}: ${gatilho}`)
  }
  // O do método continua com a cor e a largura de sempre.
  assert.match(desenhos.metodo, /method-color/)
  assert.match(desenhos.metodo, /w-\[7\.5rem\]/)
  // O seletor de coleções é contêiner: na largura comum da barra lateral o
  // selo fica só com o ícone (quem manda ali é o nome da coleção), e o rótulo
  // continua para leitores de tela. Fora de um contêiner (a lista aberta, o
  // editor), o rótulo aparece.
  assert.match(desenhos.colecoes, /^<button[^>]*class="[^"]*@container[\s"]/, desenhos.colecoes)
  const { SeloSincronizada } = await carregar<{ SeloSincronizada: FunctionComponent<{ arquivo: string }> }>(
    '/src/components/sync-banner.tsx',
  )
  const selo = renderToStaticMarkup(createElement(SeloSincronizada, { arquivo: 'a.json' }))
  assert.match(selo, /<span class="@max-\[18rem\]:sr-only">somente leitura<\/span>/, selo)
})

// --- Editor da requisição ----------------------------------------------------------

test('editor: nome como texto, Salvar desligado com a dica, e o selo', async () => {
  const { RequestPanel } = await carregar<{ RequestPanel: FunctionComponent<{ tab: unknown }> }>(
    '/src/components/request-panel.tsx',
  )
  const t = i18n.textosDe('pt-BR')
  const tab = { id: 'r1', draft: requisicao, saved: requisicao, response: null, running: false, section: 'params' }
  const html = await desenhar(createElement(RequestPanel, { tab }))
  // Sem campo para o nome: só o texto.
  assert.doesNotMatch(html, /value="listPets"/)
  assert.match(html, />listPets</)
  // Salvar desligado, com o motivo NO PRÓPRIO botão: aria-disabled, e não
  // `disabled`, para ele continuar no Tab e a dica chegar a quem usa teclado
  // ou leitor de tela.
  const salvar = html.match(/<button[^>]*aria-label="Salvar"[^>]*>(?:(?!<\/button>).)*?<\/button>/)?.[0] ?? ''
  assert.match(salvar, /aria-disabled="true"/, salvar)
  assert.match(salvar, new RegExp(`title="${t.nucleo.sincronizada.acaoBloqueada}"`), salvar)
  assert.doesNotMatch(salvar, /\sdisabled=""/, salvar)
  assert.ok(texto(html).includes(t.nucleo.sincronizada.selo))
  // Sem edição local: nem "alterada", nem "não salva", nem restaurar.
  assert.ok(!texto(html).includes(t.nucleo.sincronizada.restaurar))
  assert.ok(!texto(html).includes(t.comum.estados.naoSalva))

  // Coleção comum: o campo do nome e o Salvar de sempre.
  const comum = await desenhar(createElement(RequestPanel, { tab }), true)
  assert.match(comum, /value="listPets"/)
  assert.doesNotMatch(comum, new RegExp(t.nucleo.sincronizada.acaoBloqueada))
})

/** O seletor de protocolo, que abre a linha do nome: um botão, sem outro dentro. */
const SELETOR = '<button[^>]*>(?:(?!<button).)*?</button>'

test('editor: com edição local, o selo "alterada" e o Restaurar do arquivo, nos três idiomas', async () => {
  const { RequestPanel } = await carregar<{ RequestPanel: FunctionComponent<{ tab: unknown }> }>(
    '/src/components/request-panel.tsx',
  )
  const editada = { ...requisicao, url: 'http://localhost:9000/pets' }
  const tab = { id: 'r1', draft: editada, saved: requisicao, response: null, running: false, section: 'params' }
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const s = i18n.textosDe(idioma).nucleo.sincronizada
    const html = await desenhar(createElement(RequestPanel, { tab }), false, tab)
    const tela = texto(html)
    assert.ok(tela.includes(s.alterada), `${idioma}: ${tela}`)
    assert.ok(tela.includes(s.restaurar), idioma)
    assert.ok(!tela.includes(i18n.textosDe(idioma).comum.estados.naoSalva), idioma)
    // Num editor estreito a linha do nome quebra, em vez de esconder o Restaurar.
    // O primeiro da linha é o seletor de protocolo; o nome vem logo depois.
    const linha = html.match(new RegExp(`<div class="[^"]*">${SELETOR}<span class="[^"]*truncate[^"]*">listPets</span>`))?.[0] ?? ''
    assert.match(linha, /flex-wrap/, `${idioma}: ${linha}`)
  }
  assert.equal(i18n.textosDe('en').nucleo.sincronizada.alterada, 'edited · only used when sending')

  // Coleção comum, aba alterada: a linha do nome NÃO quebra. O campo do nome
  // ocupa a linha inteira (w-full), e com a quebra o "não salva" iria para uma
  // linha nova a cada primeira tecla de uma edição, empurrando o editor.
  // O mesmo no rascunho de uma coleção sincronizada, que também tem o campo.
  i18n.definirIdioma('pt-BR')
  const comum = await desenhar(createElement(RequestPanel, { tab }), true, tab)
  const linhaComum = comum.match(new RegExp(`<div class="([^"]*)">${SELETOR}<input[^>]*value="listPets"`))?.[1] ?? ''
  assert.ok(linhaComum.includes('flex'), linhaComum)
  assert.doesNotMatch(linhaComum, /flex-wrap/)
  assert.ok(texto(comum).includes(i18n.textosDe('pt-BR').comum.estados.naoSalva))
  const rascunho = { ...editada, id: 'draft:1', sourceKey: undefined }
  const abaRascunho = { ...tab, id: 'draft:1', draft: rascunho, saved: null }
  const doRascunho = await desenhar(createElement(RequestPanel, { tab: abaRascunho }), false, abaRascunho)
  const linhaRascunho = doRascunho.match(new RegExp(`<div class="([^"]*)">${SELETOR}<input[^>]*value="listPets"`))?.[1] ?? ''
  assert.ok(linhaRascunho.includes('flex'), linhaRascunho)
  assert.doesNotMatch(linhaRascunho, /flex-wrap/)
})

test('editor: rascunho novo numa coleção sincronizada pode ser enviado, não salvo', async () => {
  const { RequestPanel } = await carregar<{ RequestPanel: FunctionComponent<{ tab: unknown }> }>(
    '/src/components/request-panel.tsx',
  )
  const t = i18n.textosDe('pt-BR')
  const rascunho = { ...requisicao, id: 'draft:1', sourceKey: undefined, description: '' }
  const tab = { id: 'draft:1', draft: rascunho, saved: null, response: null, running: false, section: 'params' }
  const html = await desenhar(createElement(RequestPanel, { tab }), false, tab)
  assert.match(html, new RegExp(`title="${t.nucleo.sincronizada.rascunhoNaoSalvavel}"`))
  // O nome de um rascunho continua editável, e o Enviar está lá.
  assert.match(html, /value="listPets"/)
  assert.ok(texto(html).includes(t.comum.acoes.enviar))
})

test('editor: Docs só em leitura e exemplos sem renomear nem apagar', async () => {
  const { RequestPanel } = await carregar<{ RequestPanel: FunctionComponent<{ tab: unknown }> }>(
    '/src/components/request-panel.tsx',
  )
  const t = i18n.textosDe('pt-BR')
  const docs = { id: 'r1', draft: requisicao, saved: requisicao, response: null, running: false, section: 'docs' }
  const comDocs = await desenhar(createElement(RequestPanel, { tab: docs }), false, docs)
  assert.ok(texto(comDocs).includes('Lists pets.'))
  assert.doesNotMatch(comDocs, /<textarea/)
  // Sem a escolha entre editar e prévia.
  assert.ok(!comDocs.includes(`aria-label="${t.requisicao.docs.modo}"`))
  const comumDocs = await desenhar(createElement(RequestPanel, { tab: docs }), true, docs)
  assert.ok(comumDocs.includes(`aria-label="${t.requisicao.docs.modo}"`))

  const exemplos = { ...docs, section: 'examples' }
  const comExemplos = texto(await desenhar(createElement(RequestPanel, { tab: exemplos }), false, exemplos))
  assert.ok(comExemplos.includes(t.resposta.exemplos.criarMock), comExemplos)
  assert.ok(!comExemplos.includes(t.resposta.exemplos.renomearAria('ok')))
  assert.ok(!comExemplos.includes(t.resposta.exemplos.apagarAria('ok')))
  const comum = texto(await desenhar(createElement(RequestPanel, { tab: exemplos }), true, exemplos))
  assert.ok(comum.includes(t.resposta.exemplos.apagarAria('ok')))
})

test('editor: estados vazios da coleção sincronizada não mandam usar o que está escondido', async () => {
  const { RequestPanel } = await carregar<{ RequestPanel: FunctionComponent<{ tab: unknown }> }>(
    '/src/components/request-panel.tsx',
  )
  const semNada = { ...requisicao, description: '', examples: [] }
  const rascunho = { ...semNada, id: 'draft:1', sourceKey: undefined }
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const t = i18n.textosDe(idioma)
    const s = t.nucleo.sincronizada
    const tela = async (section: string, comum = false, draft: object = semNada) => {
      const aba = { id: (draft as { id: string }).id, draft, saved: draft === rascunho ? null : draft, response: null, running: false, section }
      return texto(await desenhar(createElement(RequestPanel, { tab: aba }), comum, aba))
    }
    // Sem descrição: não há "Editar" a sugerir.
    const docs = await tela('docs')
    assert.ok(docs.includes(s.semDescricao), `${idioma}: ${docs}`)
    assert.ok(!docs.includes(t.requisicao.docs.semDescricao), idioma)
    // Sem exemplos: não há "Salvar como exemplo".
    const exemplos = await tela('examples')
    assert.ok(exemplos.includes(s.semExemplos), `${idioma}: ${exemplos}`)
    assert.ok(!exemplos.includes(t.resposta.exemplos.nenhum), idioma)
    assert.ok((await tela('examples', true)).includes(t.resposta.exemplos.nenhum), idioma)
    // Rascunho novo: ele não se salva, então não manda salvar.
    const doRascunho = await tela('examples', false, rascunho)
    assert.ok(doRascunho.includes(s.rascunhoSemExemplos), `${idioma}: ${doRascunho}`)
    assert.ok(!doRascunho.includes(t.resposta.exemplos.salveAntes), idioma)
    assert.ok((await tela('examples', true, rascunho)).includes(t.resposta.exemplos.salveAntes), idioma)
  }
})

test('configurações da coleção: descrição e auth desligadas, variáveis e headers continuam', async () => {
  const { CollectionSettings } = await carregar<{ CollectionSettings: FunctionComponent }>(
    '/src/components/settings/collection-settings.tsx',
  )
  const html = await desenhar(createElement(CollectionSettings))
  assert.match(html, /<textarea[^>]*disabled=""/)
  assert.match(html, /<fieldset[^>]*disabled=""/)
  // Só um fieldset desligado (o do tipo da auth, que aqui é "nenhuma"):
  // variáveis e headers ficam fora dele.
  assert.equal(html.match(/<fieldset/g)?.length, 1)
  const comum = await desenhar(createElement(CollectionSettings), true)
  assert.doesNotMatch(comum, /disabled=""/)
})

/**
 * Se o trecho em `posicao` está dentro de um <fieldset disabled>: conta, no
 * HTML até ali, os fieldsets desligados abertos e ainda não fechados.
 */
function dentroDeFieldsetDesligado(html: string, posicao: number): boolean {
  const antes = html.slice(0, posicao)
  const pilha: boolean[] = []
  for (const m of antes.matchAll(/<fieldset([^>]*)>|<\/fieldset>/g)) {
    if (m[0] === '</fieldset>') pilha.pop()
    else pilha.push(/\sdisabled=""/.test(m[1]))
  }
  return pilha.some(Boolean)
}

test('configurações da coleção: com OAuth 2.0, a configuração desligada e "Obter token" ligado', async () => {
  // Documento com OAuth 2.0 authorization_code global herdado pelas requisições:
  // a única forma de obter o token é por aqui.
  const { CollectionSettings } = await carregar<{ CollectionSettings: FunctionComponent }>(
    '/src/components/settings/collection-settings.tsx',
  )
  const t = i18n.textosDe('pt-BR')
  globalThis.fetch = (async () => json({ cached: false, interactive: true })) as typeof fetch
  const auth = {
    type: 'oauth2',
    params: {
      grant_type: 'authorization_code',
      authUrl: 'https://login.exemplo.test/autorizar',
      accessTokenUrl: 'https://login.exemplo.test/token',
      clientId: '{{clientId}}',
      clientSecret: '{{clientSecret}}',
    },
  }
  const html = await desenhar(createElement(CollectionSettings), false, undefined, { colecao: { auth } })

  const obter = html.indexOf(`${t.auth.oauth2.obterToken}</button>`)
  assert.ok(obter > 0, 'o botão Obter token está na tela')
  const botao = html.slice(html.lastIndexOf('<button', obter), obter)
  assert.doesNotMatch(botao, /\sdisabled=""/, botao)
  assert.equal(dentroDeFieldsetDesligado(html, obter), false, 'Obter token não fica dentro de um fieldset desligado')

  // A configuração continua desligada: o seletor do tipo e os campos do fluxo.
  const tipo = html.indexOf('id="colecao-auth-type"')
  assert.ok(tipo > 0)
  assert.equal(dentroDeFieldsetDesligado(html, tipo), true, 'o seletor de tipo fica desligado')
  const clientId = html.search(/<input[^>]*value="\{\{clientId\}\}"/)
  assert.ok(clientId > 0, 'o campo do client ID está na tela')
  assert.equal(dentroDeFieldsetDesligado(html, clientId), true, 'os campos da configuração ficam desligados')
  // Os seletores do Radix (o tipo, o fluxo do OAuth) desligados neles mesmos:
  // o gatilho abre a lista no pointerdown olhando só o próprio `disabled`.
  const seletores = [...html.matchAll(/<button[^>]*role="combobox"[^>]*>/g)].map((m) => m[0])
  assert.ok(seletores.length >= 2, `seletores: ${seletores.length}`)
  for (const s of seletores) assert.match(s, /\sdisabled=""/, s)

  // Coleção comum: nada desligado, como antes.
  const comum = await desenhar(createElement(CollectionSettings), true, undefined, { colecao: { auth } })
  assert.doesNotMatch(comum, /<fieldset[^>]*disabled=""/)
  assert.doesNotMatch(comum, /<button[^>]*role="combobox"[^>]*\sdisabled=""/)
})

test('barra de abas: a marca da aba alterada numa coleção sincronizada diz "alterada", não "não salva"', async () => {
  const { RequestTabs } = await carregar<{ RequestTabs: FunctionComponent }>('/src/components/request-tabs.tsx')
  const editada = { ...requisicao, url: 'http://localhost:9000/pets' }
  const aba = { id: 'r1', draft: editada, saved: requisicao }
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const t = i18n.textosDe(idioma)
    const sincronizada = await desenhar(createElement(RequestTabs), false, aba)
    assert.ok(sincronizada.includes(`aria-label="${t.nucleo.sincronizada.alterada}"`), `${idioma}: ${sincronizada}`)
    assert.ok(!sincronizada.includes(`aria-label="${t.comum.estados.naoSalva}"`), idioma)
    // Coleção comum, e rascunho novo mesmo na sincronizada: "não salva", como sempre.
    const comum = await desenhar(createElement(RequestTabs), true, aba)
    assert.ok(comum.includes(`aria-label="${t.comum.estados.naoSalva}"`), idioma)
    const rascunho = await desenhar(createElement(RequestTabs), false, { id: 'draft:1', draft: { ...editada, id: 'draft:1' }, saved: null })
    assert.ok(rascunho.includes(`aria-label="${t.comum.estados.naoSalva}"`), idioma)
  }
})

// --- API e o 403 -------------------------------------------------------------------

type Pedido = { url: string; method: string; body: unknown }

function servidorDeMentira(responder: (p: Pedido) => Response): Pedido[] {
  const pedidos: Pedido[] = []
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    const p = { url, method: init?.method ?? 'GET', body: init?.body ? JSON.parse(String(init.body)) : undefined }
    pedidos.push(p)
    return responder(p)
  }) as typeof fetch
  return pedidos
}

const json = (corpo: unknown, status = 200) =>
  new Response(JSON.stringify(corpo), { status, headers: { 'Content-Type': 'application/json' } })

test('desvincular: DELETE /api/collections/{id}/source devolve a coleção sem source', async () => {
  const { api } = await carregar<typeof import('../../src/lib/api.ts')>('/src/lib/api.ts')
  const { colecaoSomenteLeitura } = await carregar<typeof import('../../src/lib/types.ts')>('/src/lib/types.ts')
  const { source: _s, ...semFonte } = colecao
  const pedidos = servidorDeMentira(() => json(semFonte))
  const devolvida = await api.collections.unlink('c1')
  assert.deepEqual(pedidos.map((p) => `${p.method} ${p.url}`), ['DELETE /api/collections/c1/source'])
  assert.equal(colecaoSomenteLeitura(devolvida), false)
  assert.equal(devolvida.name, 'Petstore')
})

test('PUT da coleção nunca leva source nem origin', async () => {
  const { api } = await carregar<typeof import('../../src/lib/api.ts')>('/src/lib/api.ts')
  const pedidos = servidorDeMentira(() => json(colecao))
  await api.collections.update('c1', { ...colecao, origin: 'mcp' } as never)
  const corpo = pedidos[0].body as Record<string, unknown>
  assert.equal('source' in corpo, false)
  assert.equal('origin' in corpo, false)
  assert.deepEqual(corpo.variables, colecao.variables)
})

test('o 403 da trava vira aviso com a mensagem do servidor, e não erro cru', async () => {
  const { api, ApiError } = await carregar<typeof import('../../src/lib/api.ts')>('/src/lib/api.ts')
  const { reportError } = await carregar<typeof import('../../src/hooks/workspace/feedback.ts')>(
    '/src/hooks/workspace/feedback.ts',
  )
  const mensagem = `a coleção "Petstore" é sincronizada com ${ARQUIVO} e é somente leitura: altere o arquivo de origem ou desvincule a coleção`
  servidorDeMentira(() => json({ error: mensagem }, 403))

  let erro: unknown
  try {
    await api.requests.update('r1', { name: 'outro' })
  } catch (e) {
    erro = e
  }
  assert.ok(erro instanceof ApiError)
  assert.equal(erro.status, 403)
  assert.equal(erro.message, mensagem)

  const avisos: string[] = []
  const erros: [string, string | undefined][] = []
  const { warning, error } = toast
  Object.assign(toast, {
    warning: (m: string) => avisos.push(m),
    error: (m: string, opcoes?: { description?: string }) => erros.push([m, opcoes?.description]),
  })
  try {
    reportError(erro, 'reserva')
    reportError(new ApiError('falhou', 500), 'Não foi possível salvar.')
    reportError(new Error('defeito de programação'), 'Não foi possível salvar.')
  } finally {
    Object.assign(toast, { warning, error })
  }
  assert.deepEqual(avisos, [mensagem])
  // O erro diz a ação e, embaixo, a causa que o servidor mandou, como frase;
  // o que não veio do servidor fica só com a ação.
  assert.deepEqual(erros, [
    ['Não foi possível salvar.', 'Falhou.'],
    ['Não foi possível salvar.', undefined],
  ])
})
