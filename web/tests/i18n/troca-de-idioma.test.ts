// Desenha as telas principais em pt-BR, en e es via Vite e react-dom/server
// após troca de idioma no módulo já carregado (pega texto preso na carga).
// Os dados de entrada ficam em ASCII neutro para isolar texto da interface.
import assert from 'node:assert/strict'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type ComponentType, type Context, type FunctionComponent, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'
import type { Idioma, Textos } from '../../src/i18n/index.ts'

// O tema e as divisórias leem o localStorage e o matchMedia ao desenhar. Um
// armazenamento em memória, antes de qualquer módulo da interface carregar.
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

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    logLevel: 'silent',
    // O cache do Vite fica fora do repositório: o teste não escreve nada nele.
    cacheDir: join(tmpdir(), 'resqui-testes-vite-troca'),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
})

afterEach(() => i18n.definirIdioma('pt-BR'))

after(async () => {
  await vite?.close()
})

async function carregar<T = Record<string, ComponentType<never>>>(arquivo: string): Promise<T> {
  return (await vite.ssrLoadModule(arquivo)) as T
}

// --- Dados fixos ---------------------------------------------------------------

const QUANDO = '2026-01-02T10:00:00Z'

const colecao = {
  id: 'c1',
  name: 'Alpha API',
  description: 'Alpha',
  auth: { type: 'bearer', params: { token: '{{token}}' } },
  headers: [{ key: 'X-Trace', value: '1', enabled: true }],
  variables: [{ key: 'baseUrl', value: 'https://api.alpha.test', enabled: true }],
  options: { timeoutSeconds: 30, followRedirects: true, skipTlsVerify: false, httpVersion: 'auto', cookieJar: true },
  scripts: { preRequest: 'pm.variables.set("x", 1)', test: 'pm.test("ok", () => {})' },
  createdAt: QUANDO,
  updatedAt: QUANDO,
}

const arvore = [
  {
    id: 'f1',
    type: 'folder',
    name: 'alpha-users',
    parentId: null,
    position: 0,
    children: [{ id: 'r1', type: 'request', name: 'getUser', method: 'GET', parentId: 'f1', position: 0 }],
  },
  { id: 'r2', type: 'request', name: 'postItem', method: 'POST', parentId: null, position: 1 },
]

const requisicao = {
  id: 'r1',
  collectionId: 'c1',
  folderId: 'f1',
  name: 'getUser',
  method: 'GET',
  url: '{{baseUrl}}/users/:id?full=1',
  headers: [{ key: 'Accept', value: 'application/json', enabled: true }],
  query: [{ key: 'full', value: '1', enabled: true }],
  cookies: [{ key: 'sid', value: 'abc', enabled: true }],
  pathVariables: [{ key: 'id', value: '7', enabled: true }],
  body: { mode: 'raw', raw: '{"a":1}', language: 'json' },
  auth: { type: 'inherit' },
  scripts: { preRequest: '', test: 'pm.test("ok", () => {})' },
  description: '# getUser',
  examples: [],
  options: {},
  position: 0,
  createdAt: QUANDO,
  updatedAt: QUANDO,
}

const resposta = {
  status: 404,
  statusText: '404 Not Found',
  headers: { 'Content-Type': ['application/json'], 'Set-Cookie': ['sid=abc; Path=/'] },
  body: '{"ok":false}',
  bodyBase64: false,
  size: 12,
  durationMs: 42,
  contentType: 'application/json',
  cookies: [{ name: 'sid', value: 'abc', path: '/', expires: '' }],
  request: { method: 'GET', url: 'https://api.alpha.test/users/7?full=1', headers: {} },
  timings: { dns: 1, connect: 2, tls: 3, firstByte: 30, download: 5 },
  warnings: ['w1'],
  tests: [
    { name: 't1', passed: false, error: '404 !== 200', phase: 'test' },
    { name: 't2', passed: true, phase: 'test' },
    { name: 't3', passed: false, skipped: true, phase: 'test' },
  ],
  console: [
    { level: 'log', message: 'x', phase: 'prerequest', elapsedMs: 1 },
    { level: 'error', message: 'y', phase: 'test', elapsedMs: 2 },
  ],
  script: { durationMs: 3, changes: [{ scope: 'environment', key: 'token' }] },
}

const aba = {
  id: 'r1',
  draft: requisicao,
  saved: requisicao,
  response: resposta,
  running: false,
  section: 'params',
}

const ambiente = {
  id: 'e1',
  collectionId: 'c1',
  name: 'dev',
  variables: [{ key: 'token', value: 'abc', enabled: true }],
  createdAt: QUANDO,
  updatedAt: QUANDO,
}

const mock = {
  id: 'm1',
  collectionId: 'c1',
  name: 'alphaMock',
  method: 'GET',
  path: '/users',
  status: 200,
  headers: [],
  body: '{}',
  contentType: 'application/json',
  enabled: true,
  position: 0,
  createdAt: QUANDO,
  updatedAt: QUANDO,
}

const fluxo = {
  id: 'fl1',
  collectionId: 'c1',
  name: 'alphaFlow',
  steps: [{ id: 's1', requestId: 'r1', captures: [{ from: 'body', path: 'token', variable: 'token' }] }],
  position: 0,
  createdAt: QUANDO,
  updatedAt: QUANDO,
}

const servidorMock = {
  enabled: true,
  collectionId: 'c1',
  port: 7070,
  running: true,
  url: 'http://127.0.0.1:7070',
  routes: [{ method: 'GET', path: '/users', names: ['alphaMock'] }],
}

/** O workspace inteiro, com ações que não fazem nada: o desenho não clica. */
function workspace(): Record<string, unknown> {
  const nada = () => {}
  const nadaAssincrono = async () => {}
  return {
    collections: [colecao],
    activeCollection: colecao,
    activeCollectionId: 'c1',
    selectCollection: nada,
    tree: arvore,
    loadingTree: false,
    environments: [ambiente],
    activeEnvironmentId: 'e1',
    setActiveEnvironmentId: nada,
    reloadEnvironments: nadaAssincrono,
    runOptionsOf: () => colecao.options,
    variables: [
      { name: 'baseUrl', value: 'https://api.alpha.test', origin: 'coleção' },
      { name: 'token', value: 'abc', origin: 'ambiente' },
    ],
    setVariable: async () => null,
    globals: [{ key: 'g', value: '1', enabled: true }],
    applyGlobals: nada,
    reloadGlobals: nadaAssincrono,
    mocks: [mock],
    reloadMocks: nadaAssincrono,
    flows: [fluxo],
    reloadFlows: nadaAssincrono,
    caminhosAte: () => [],
    runTabAte: nadaAssincrono,
    mockServer: servidorMock,
    reloadMockServer: nadaAssincrono,
    applyMockServer: async () => null,
    openMockTest: nada,
    setActiveTabId: nada,
    openRequest: nadaAssincrono,
    openNewRequest: nada,
    openDraft: () => null,
    openFromHistory: nada,
    updateDraft: nada,
    draftOf: () => requisicao,
    setTabSection: nada,
    closeTab: nada,
    closeAllTabs: nada,
    moveTab: nada,
    saveTab: nadaAssincrono,
    runTab: nadaAssincrono,
    stopTab: nada,
    sendMessage: nada,
    reloadCollections: nadaAssincrono,
    reloadTree: nadaAssincrono,
    createCollection: nadaAssincrono,
    renameCollection: nadaAssincrono,
    setCollectionDescription: nadaAssincrono,
    deleteCollection: nadaAssincrono,
    createFolder: nadaAssincrono,
    renameFolder: nadaAssincrono,
    renameRequest: nadaAssincrono,
    setFolderDescription: nadaAssincrono,
    deleteFolder: nadaAssincrono,
    deleteRequest: nadaAssincrono,
    duplicateRequest: nadaAssincrono,
    moveNode: nadaAssincrono,
    applyServerRequest: nada,
    trustCollection: nadaAssincrono,
    unlinkCollection: nadaAssincrono,
    restoreFromFile: nada,
  }
}

// --- Desenho ---------------------------------------------------------------------

/** O texto que chega à pessoa: o visível e o dos atributos de texto. */
function textoDaTela(html: string): string {
  const atributos = [...html.matchAll(/\s(?:title|placeholder|aria-label|alt)="([^"]*)"/g)].map((m) => m[1])
  const visivel = html.replace(/<[^>]+>/g, ' ')
  return [visivel, ...atributos]
    .join(' ')
    .replace(/&quot;/g, '"')
    .replace(/&#x27;/g, "'")
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&')
    .replace(/\s+/g, ' ')
    .trim()
}

type Tela = { nome: string; desenhar: () => string }

/** As telas principais, cada uma desenhada dentro do workspace falso. */
async function telas(): Promise<Tela[]> {
  const { WorkspaceContext, TabsContext } = await carregar<{
    WorkspaceContext: Context<unknown>
    TabsContext: Context<unknown>
  }>('/src/hooks/use-workspace.tsx')
  const dentro = (no: ReactNode) =>
    renderToStaticMarkup(
      createElement(
        WorkspaceContext.Provider,
        { value: workspace() },
        createElement(
          TabsContext.Provider,
          // A forma inteira do TabsValue: a barra lê a lista dos dois tipos (`abas`).
          { value: { tabs: [aba], activeTabId: aba.id, activeTab: aba, abas: [aba], abaAtiva: aba } },
          no,
        ),
      ),
    )
  const c = (componente: unknown, props: Record<string, unknown>) =>
    createElement(componente as FunctionComponent<Record<string, unknown>>, props)

  const App = (await carregar<{ default: ComponentType }>('/src/App.tsx')).default
  const { Sidebar } = await carregar('/src/components/sidebar.tsx')
  const { RequestTabs } = await carregar('/src/components/request-tabs.tsx')
  const { RequestPanel } = await carregar('/src/components/request-panel.tsx')
  const { ResponsePanel } = await carregar('/src/components/response-panel.tsx')
  const { TestResults } = await carregar('/src/components/test-results.tsx')
  const { ScriptConsole } = await carregar('/src/components/script-console.tsx')
  const { FlowList } = await carregar('/src/components/flow-list.tsx')
  const { MockList } = await carregar('/src/components/mock-list.tsx')
  const { ABAS_DE_CONFIGURACAO } = await carregar<{
    ABAS_DE_CONFIGURACAO: { id: string; Conteudo: ComponentType }[]
  }>('/src/components/settings/registry.ts')
  const { REQUEST_SECTIONS } = await carregar<{ REQUEST_SECTIONS: readonly string[] }>('/src/lib/types.ts')

  return [
    // A aplicação de verdade, com o provedor de verdade: sem servidor, é a
    // tela de boas-vindas, a barra lateral vazia e o cabeçalho.
    { nome: 'App vazia', desenhar: () => renderToStaticMarkup(createElement(App)) },
    { nome: 'barra lateral', desenhar: () => dentro(c(Sidebar, { onOpenSettings: () => {} })) },
    { nome: 'abas', desenhar: () => dentro(c(RequestTabs, {})) },
    // Cada seção do editor da requisição: a aba do Radix só desenha a ativa.
    ...REQUEST_SECTIONS.map((section) => ({
      nome: `requisição: ${section}`,
      desenhar: () => dentro(c(RequestPanel, { tab: { ...aba, section } })),
    })),
    {
      nome: 'resposta',
      desenhar: () => dentro(c(ResponsePanel, { tabId: aba.id, response: resposta, running: false })),
    },
    { nome: 'resposta: enviando', desenhar: () => dentro(c(ResponsePanel, { tabId: aba.id, response: null, running: true })) },
    { nome: 'resposta: vazia', desenhar: () => dentro(c(ResponsePanel, { tabId: aba.id, response: null, running: false })) },
    {
      nome: 'testes',
      desenhar: () => dentro(c(TestResults, { tests: resposta.tests, script: resposta.script, onIrParaScript: () => {} })),
    },
    { nome: 'console', desenhar: () => dentro(c(ScriptConsole, { entries: resposta.console })) },
    { nome: 'fluxos', desenhar: () => dentro(c(FlowList, { collectionId: 'c1' })) },
    { nome: 'mocks', desenhar: () => dentro(c(MockList, { collectionId: 'c1' })) },
    // As abas das configurações, uma a uma: o diálogo mora num portal que o
    // desenho em texto não alcança, mas o conteúdo de cada aba é o mesmo.
    ...ABAS_DE_CONFIGURACAO.map((a) => ({
      nome: `configurações: ${a.id}`,
      desenhar: () => dentro(createElement(a.Conteudo)),
    })),
  ]
}

// --- O que é de um idioma só -------------------------------------------------------

/** Os textos fixos de um dicionário (as funções ficam de fora: dependem do argumento). */
function frases(obj: unknown, saida: string[] = []): string[] {
  for (const valor of Object.values(obj as Record<string, unknown>)) {
    if (typeof valor === 'string') saida.push(valor)
    else if (valor && typeof valor === 'object') frases(valor, saida)
  }
  return saida
}

/**
 * Palavras que o dicionário de uma língua tem e que a tela mostra como dado,
 * sem tradução, nas três: o nível do console (como no Postman).
 */
const DADOS_SEM_TRADUCAO = new Set(['error'])

const expressoes = new Map<string, RegExp>()

/** A frase inteira no texto, e não pedaço de outra palavra ("collection" em `pm.collectionVariables`). */
function contem(texto: string, frase: string): boolean {
  // O texto sem a frase não a contém: o atalho poupa a expressão quase sempre.
  if (!texto.includes(frase)) return false
  let expressao = expressoes.get(frase)
  if (!expressao) {
    const escapada = frase.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    expressao = new RegExp(`(?<![\\p{L}\\p{N}_])${escapada}(?![\\p{L}\\p{N}_])`, 'u')
    expressoes.set(frase, expressao)
  }
  return expressao.test(texto)
}

/**
 * As frases de `origem` que denunciam a língua: as que nenhum texto de
 * `destino` contém (então não estão lá por coincidência, como "Status", "Body"
 * ou "Token", iguais nas três). Curtas demais ficam de fora, porque achá-las
 * dentro de outra palavra seria acaso.
 */
function soDe(origem: Textos, destino: Textos): string[] {
  const dela = frases(destino)
  return [...new Set(frases(origem))].filter(
    (f) =>
      f.trim().length >= 5 &&
      /\p{L}{3}/u.test(f) &&
      !DADOS_SEM_TRADUCAO.has(f) &&
      !dela.some((d) => contem(d, f)),
  )
}

/** As frases de `proibidas` que aparecem no texto. */
function sobras(texto: string, proibidas: readonly string[]): string[] {
  return proibidas.filter((f) => contem(texto, f))
}

// Letras que só o português tem entre as três línguas; e o que nem o espanhol
// nem o inglês escrevem. Os nomes dos idiomas, na própria língua, ficam de fora.
const SO_DO_PORTUGUES = /[ãõçâêôà]/i
const ACENTUADA = /[À-ÿ]/
const NOMES_DOS_IDIOMAS = /Português \(Brasil\)|Español/g

const ORDEM: [Idioma, Idioma][] = [
  ['pt-BR', 'en'],
  ['en', 'es'],
  ['es', 'pt-BR'],
]

test('as telas principais trocam de idioma por inteiro, sem sobra do anterior', async () => {
  const lista = await telas()
  const desenhos = new Map<Idioma, Map<string, string>>()
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const porTela = new Map<string, string>()
    for (const tela of lista) porTela.set(tela.nome, textoDaTela(tela.desenhar()))
    desenhos.set(idioma, porTela)
  }

  for (const [antes, depois] of ORDEM) {
    const proibidas = soDe(i18n.textosDe(antes), i18n.textosDe(depois))
    for (const tela of lista) {
      const texto = desenhos.get(depois)!.get(tela.nome)!
      assert.ok(texto.length > 0, `${tela.nome} (${depois}) não desenhou nada`)
      assert.deepEqual(sobras(texto, proibidas), [], `${tela.nome}: texto de ${antes} sobrou em ${depois}`)
      // Cada tela muda de verdade: nenhuma é igual nas duas línguas.
      assert.notEqual(texto, desenhos.get(antes)!.get(tela.nome), `${tela.nome} não mudou de ${antes} para ${depois}`)
    }
  }

  for (const tela of lista) {
    const en = desenhos.get('en')!.get(tela.nome)!.replace(NOMES_DOS_IDIOMAS, '')
    const es = desenhos.get('es')!.get(tela.nome)!.replace(NOMES_DOS_IDIOMAS, '')
    assert.doesNotMatch(en, ACENTUADA, `${tela.nome}: letra acentuada em inglês: ${en.match(ACENTUADA)?.[0]}`)
    assert.doesNotMatch(es, SO_DO_PORTUGUES, `${tela.nome}: letra do português em espanhol`)
  }
})

test('o português das telas principais é o do próprio dicionário pt-BR', async () => {
  // Sem esta conferência, o teste acima passaria com uma tela que não
  // desenha texto de dicionário nenhum.
  const lista = await telas()
  i18n.definirIdioma('pt-BR')
  const ptBR = soDe(i18n.textosDe('pt-BR'), i18n.textosDe('en'))
  for (const tela of lista) {
    const texto = textoDaTela(tela.desenhar())
    assert.ok(sobras(texto, ptBR).length > 0, `${tela.nome}: nenhuma frase do pt-BR`)
  }
})

test('uma aba nova sai com o nome padrão do idioma em vigor; a já criada guarda o dela', async () => {
  const { emptyRequest, emptyFlow, emptyMock } = await carregar<{
    emptyRequest: (c: string, f: string | null) => { name: string }
    emptyFlow: (c: string) => { name: string }
    emptyMock: (c: string) => { name: string }
  }>('/src/lib/types.ts')
  const criada = emptyRequest('c1', null)
  assert.equal(criada.name, 'Nova requisição')
  i18n.definirIdioma('en')
  assert.equal(emptyRequest('c1', null).name, 'New request')
  assert.equal(criada.name, 'Nova requisição')
  i18n.definirIdioma('es')
  assert.equal(emptyRequest('c1', null).name, i18n.textosDe('es').nucleo.nomesPadrao.novaRequisicao)
  assert.equal(emptyFlow('c1').name, i18n.textosDe('es').nucleo.nomesPadrao.novoFluxo)
  assert.equal(emptyMock('c1').name, i18n.textosDe('es').nucleo.nomesPadrao.novoMock)
})

test('a região dos avisos (sonner) tem o rótulo de acessibilidade do idioma em vigor', async () => {
  // O sonner escreve "Notifications" em inglês quando ninguém passa o rótulo:
  // a App passa o do dicionário, e a troca de idioma o acompanha na hora.
  const App = (await carregar<{ default: ComponentType }>('/src/App.tsx')).default
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const html = renderToStaticMarkup(createElement(App))
    const regiao = i18n.textosDe(idioma).nucleo.avisos.regiao
    assert.match(html, new RegExp(`aria-label="${regiao} [^"]*"`), idioma)
  }
  i18n.definirIdioma('pt-BR')
  assert.doesNotMatch(renderToStaticMarkup(createElement(App)), /aria-label="Notifications/)
})
