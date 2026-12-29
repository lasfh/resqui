// Barra de abas e área da aba com requisições e mocks desenhadas via Vite e
// `react-dom/server` (sem DOM nem efeitos).
import assert from 'node:assert/strict'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type Context, type FunctionComponent, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'
import { mockCompleto } from '../../src/lib/mock-codigo.ts'
import { abaDeMockNovo, abaDoMock, idDeMockNovo, type AbaAberta, type MockTab, type Tab } from '../../src/lib/tabs.ts'
import type { Mock, RequestModel } from '../../src/lib/types.ts'
import { requisicao } from '../lib/apoio.ts'
import { achar, montar } from '../lib/raso.ts'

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
let WorkspaceContext: Context<unknown>
let TabsContext: Context<unknown>
let RequestTabs: FunctionComponent
let ActiveTabArea: FunctionComponent<{ layout: 'abaixo' | 'direita' }>

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    logLevel: 'silent',
    cacheDir: join(tmpdir(), 'resqui-testes-vite-barra-de-abas'),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
  ;({ WorkspaceContext, TabsContext } = (await vite.ssrLoadModule('/src/hooks/use-workspace.tsx')) as {
    WorkspaceContext: Context<unknown>
    TabsContext: Context<unknown>
  })
  ;({ RequestTabs } = (await vite.ssrLoadModule('/src/components/request-tabs.tsx')) as {
    RequestTabs: FunctionComponent
  })
  ;({ ActiveTabArea } = (await vite.ssrLoadModule('/src/App.tsx')) as {
    ActiveTabArea: FunctionComponent<{ layout: 'abaixo' | 'direita' }>
  })
})

afterEach(() => {
  i18n.definirIdioma('pt-BR')
  memoria.clear()
})

after(async () => {
  await vite?.close()
})

// --- dados ---

const QUANDO = '2026-12-15T10:00:00Z'

function colecao(id: string, name: string) {
  return { id, name, description: '', auth: { type: 'none' }, variables: [], options: {}, createdAt: QUANDO, updatedAt: QUANDO }
}

const colecoes = [colecao('c1', 'Loja'), colecao('c2', 'Petshop')]

function abaDeRequisicao(draft: RequestModel, saved: RequestModel | null = draft): Tab {
  return { id: draft.id, draft, saved, response: null, running: false, section: 'params' }
}

function mock(campos: Partial<Mock> = {}): Mock {
  return mockCompleto({
    id: 'm1',
    collectionId: 'c2',
    name: 'Cria um pet',
    method: 'POST',
    path: '/pets/{{id}}',
    status: 201,
    headers: [],
    enabled: true,
    position: 0,
    createdAt: QUANDO,
    updatedAt: QUANDO,
    ...campos,
  })
}

/** A aba de um mock salvo, com o rascunho dado por cima da versão salva. */
function abaDeMock(salvo: Mock, rascunho: Partial<Mock> = {}): MockTab {
  const aba = abaDoMock(salvo)
  return { ...aba, draft: { ...aba.draft, ...rascunho } }
}

/** O workspace de mentira: o que o desenho lê; ação que ninguém listou não faz nada. */
function workspace(extra: Record<string, unknown> = {}): Record<string, unknown> {
  const base: Record<string, unknown> = {
    collections: colecoes,
    activeCollection: colecoes[0],
    activeCollectionId: 'c1',
    tree: [],
    loadingTree: false,
    environments: [],
    activeEnvironmentId: null,
    runOptionsOf: () => ({}),
    variables: [],
    globals: [],
    mocks: [],
    flows: [],
    caminhosAte: () => [],
    mockServer: null,
    draftOf: () => undefined,
    mockDraftOf: () => undefined,
    ...extra,
  }
  return new Proxy(base, { get: (o, k: string) => (k in o ? o[k] : () => undefined) })
}

/** Desenha `no` com as abas dadas e a da frente; a visão só de requisição sai delas, como no provider. */
function desenhar(
  no: ReactNode,
  abas: AbaAberta[],
  ativa: AbaAberta | null,
  extra?: Record<string, unknown>,
): string {
  const tabs = abas.filter((a): a is Tab => a.kind !== 'mock')
  const activeTab = ativa && ativa.kind !== 'mock' ? ativa : null
  return renderToStaticMarkup(
    createElement(
      WorkspaceContext.Provider,
      { value: workspace(extra) },
      createElement(
        TabsContext.Provider,
        { value: { tabs, activeTabId: activeTab?.id ?? null, activeTab, abas, abaAtiva: ativa } },
        no,
      ),
    ),
  )
}

/** Cada `role="tab"` da barra, do começo dela até o começo da próxima. */
function abasDesenhadas(html: string): string[] {
  return html.split('role="tab"').slice(1)
}

function desescapar(s: string): string {
  return s
    .replace(/&quot;/g, '"')
    .replace(/&#x27;/g, "'")
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&')
}

/** O valor de um atributo no trecho, sem as entidades. */
function atributo(trecho: string, nome: string): string | undefined {
  const m = trecho.match(new RegExp(`\\s${nome}="([^"]*)"`))
  return m ? desescapar(m[1]) : undefined
}

// --- a barra ---

const req = abaDeRequisicao(requisicao({ id: 'r1', collectionId: 'c1', name: 'Listar pedidos', method: 'GET' }))
const mockEditado = abaDeMock(mock(), { status: 500 })
const mockNovoEmBranco = abaDeMockNovo(idDeMockNovo(1), 'c1', { name: '', path: '' })

test('a barra mistura os dois tipos, na ordem dada, com o nome da barra que não diz só "requisições"', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const t = i18n.textosDe(idioma)
    const html = desenhar(createElement(RequestTabs), [req, mockEditado, mockNovoEmBranco], mockEditado)
    assert.equal(atributo(html, 'aria-label'), t.navegacao.abas.abertas, `${idioma}: o nome da barra`)
    const [a, b, c] = abasDesenhadas(html)
    assert.ok(a.includes('Listar pedidos') && b.includes('Cria um pet'), `${idioma}: a ordem da barra`)
    assert.ok(c.includes(`>${t.navegacao.abas.mock}<`), `${idioma}: mock sem nome nem caminho diz "Mock"`)
    // O "+" continua criando requisição.
    assert.ok(html.includes(`aria-label="${t.navegacao.novaRequisicao}"`), idioma)
  }
  // O nome da barra mudou de sentido nos três idiomas.
  assert.equal(i18n.textosDe('pt-BR').navegacao.abas.abertas, 'Abas abertas')
  assert.equal(i18n.textosDe('en').navegacao.abas.abertas, 'Open tabs')
  assert.equal(i18n.textosDe('es').navegacao.abas.abertas, 'Pestañas abiertas')
})

test('a aba de mock: selo do método, marca de mock com nome, nome, ponto de alterada, fechar e dica', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const t = i18n.textosDe(idioma)
    const html = desenhar(createElement(RequestTabs), [req, mockEditado], mockEditado)
    const [daRequisicao, doMock] = abasDesenhadas(html)

    // A marca de mock é uma imagem com nome, e só na aba de mock.
    const marca = `role="img" aria-label="${t.navegacao.abas.mock}"`
    assert.ok(doMock.includes(marca), `${idioma}: ${doMock}`)
    assert.ok(!daRequisicao.includes('role="img"'), `${idioma}: a requisição não leva a marca`)
    // A ordem lida: o selo, a marca, o nome.
    const selo = doMock.indexOf('data-method="POST"')
    assert.ok(selo !== -1 && selo < doMock.indexOf(marca), `${idioma}: o selo vem antes da marca`)
    // O nome como texto (`>…<`): no `title`, que vem antes, ele também aparece.
    assert.ok(doMock.indexOf(marca) < doMock.indexOf('>Cria um pet<'), `${idioma}: a marca vem antes do nome`)

    assert.equal(atributo(doMock, 'aria-selected'), 'true', idioma)
    assert.equal(atributo(daRequisicao, 'aria-selected'), 'false', idioma)
    // Editado: o ponto, com "não salva" — o mock se salva em qualquer coleção.
    assert.ok(doMock.includes(`aria-label="${t.comum.estados.naoSalva}"`), idioma)
    assert.ok(!daRequisicao.includes(`aria-label="${t.comum.estados.naoSalva}"`), `${idioma}: a requisição intacta`)
    assert.ok(doMock.includes(`aria-label="${t.navegacao.abas.fechar('Cria um pet')}"`), idioma)

    // A dica: coleção (as abas são de duas), nome; "Mock", método e caminho; os atalhos.
    const dica = atributo(doMock, 'title')
    assert.equal(
      dica,
      `Petshop / Cria um pet\n${t.navegacao.abas.dicaDoMock('POST', '/pets/{{id}}')}\n${t.navegacao.abas.atalhos}`,
      idioma,
    )
  }
})

test('mock salvo e intacto: sem ponto; sem nome, o caminho no lugar do nome e no fechar', () => {
  const t = i18n.textosDe('pt-BR')
  const intacto = abaDoMock(mock())
  const semNome = abaDeMock(mock({ id: 'm2', collectionId: 'c1' }), { name: '' })
  const [a, b] = abasDesenhadas(desenhar(createElement(RequestTabs), [intacto, semNome], intacto))
  assert.ok(!a.includes(`aria-label="${t.comum.estados.naoSalva}"`), 'o intacto não tem ponto')
  assert.ok(b.includes('>/pets/{{id}}<'), b)
  assert.ok(b.includes(`aria-label="${t.navegacao.abas.fechar('/pets/{{id}}')}"`), b)
})

test('o nome da coleção aparece com abas de duas coleções, de tipos diferentes; com uma só, não', () => {
  // A requisição é de c1 (Loja), o mock é de c2 (Petshop).
  const duas = abasDesenhadas(desenhar(createElement(RequestTabs), [req, mockEditado], req))
  assert.ok(duas[0].includes('Loja /'), duas[0])
  assert.ok(duas[1].includes('Petshop /'), duas[1])

  const mockDaLoja = abaDoMock(mock({ id: 'm3', collectionId: 'c1' }))
  const uma = abasDesenhadas(desenhar(createElement(RequestTabs), [req, mockDaLoja], req))
  assert.ok(!uma.some((aba) => aba.includes('Loja /')), 'uma coleção só: sem o nome')
})

test('a ativa volta à vista quando muda de id ou de nome; escrever no resto do rascunho ou renomear outra não rola a barra', () => {
  const outra = abaDeRequisicao(requisicao({ id: 'r2', collectionId: 'c1', name: 'Outra' }))
  const contextos = new Map<unknown, unknown>([[WorkspaceContext, workspace()]])
  const barra = montar(RequestTabs as () => unknown, contextos)
  let vezes = 0
  /** Desenha com estas abas e diz quantas vezes a ativa foi trazida para a vista. */
  const passo = (abas: Tab[], ativa: Tab) => {
    contextos.set(TabsContext, { tabs: abas, activeTabId: ativa.id, activeTab: ativa, abas, abaAtiva: ativa })
    const lista = achar(barra.desenhar(undefined as never), (e) => e.props.role === 'tablist', 'a barra')
    ;(lista.props.ref as { current: unknown }).current = {
      querySelector: () => ({ scrollIntoView: () => vezes++ }),
    }
    vezes = 0
    barra.efeitos()
    return vezes
  }
  const comNome = (aba: Tab, name: string): Tab => ({ ...aba, draft: { ...aba.draft, name }, saved: { ...aba.saved!, name } })

  assert.equal(passo([req, outra], req), 1, 'a ativa do começo')
  assert.equal(passo([req, { ...outra }], { ...req }), 0, 'nada mudou')
  const renomeada = comNome(req, 'Listar pedidos do mês passado')
  assert.equal(passo([renomeada, outra], renomeada), 1, 'renomeada pela árvore')
  const editada: Tab = { ...renomeada, draft: { ...renomeada.draft, url: 'https://api.test/x' } }
  assert.equal(passo([editada, outra], editada), 0, 'escrever na URL não mexe na barra')
  assert.equal(passo([editada, comNome(outra, 'Outra, renomeada')], editada), 0, 'a outra não é a da frente')
  barra.desmontar()
})

// --- a área da aba ---

/**
 * O que vai em cada painel da divisória: o primeiro até o separador, e o
 * conteúdo do segundo (vazio quando o painel não desenhou nada).
 */
function paineis(html: string): [string, string] {
  const separador = html.indexOf('role="separator"')
  assert.ok(separador !== -1, 'sem divisória')
  const segundo = html.slice(separador).match(/<div class="[^"]*flex-1 overflow-hidden">([\s\S]*)<\/div><\/div>$/)
  return [html.slice(0, separador), segundo?.[1] ?? '']
}

test('sem aba, a tela de boas-vindas, que não fala só de requisição', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const t = i18n.textosDe(idioma)
    const html = desenhar(createElement(ActiveTabArea, { layout: 'abaixo' }), [], null)
    assert.ok(html.includes(desescapar(t.nucleo.boasVindas.titulo)) || html.includes(t.nucleo.boasVindas.titulo), idioma)
  }
  assert.equal(i18n.textosDe('pt-BR').nucleo.boasVindas.titulo, 'Nenhuma aba aberta')
})

const SEM_COLECAO = { collections: [], activeCollection: null, activeCollectionId: null }

test('boas-vindas sem coleção: só o próximo passo, sem o botão que não teria onde criar', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const b = i18n.textosDe(idioma).nucleo.boasVindas
    const sem = desenhar(createElement(ActiveTabArea, { layout: 'abaixo' }), [], null, SEM_COLECAO)
    assert.ok(sem.includes(b.crieUmaColecao), idioma)
    assert.ok(!sem.includes(b.texto) && !sem.includes('<button'), `${idioma}: ${sem}`)

    const com = desenhar(createElement(ActiveTabArea, { layout: 'abaixo' }), [], null)
    assert.ok(com.includes(b.texto) && com.includes(b.novaRequisicao), idioma)
    assert.ok(!com.includes(b.crieUmaColecao), idioma)
  }
})

test('o "+" fica fora da lista que rola, com dica, e desligado enquanto não há coleção', () => {
  const t = i18n.textosDe('pt-BR')
  const mais = (html: string) =>
    html.match(new RegExp(`<button[^>]*aria-label="${t.navegacao.novaRequisicao}"[^>]*>`))?.[0] ?? assert.fail(html)
  const html = desenhar(createElement(RequestTabs), [req], req)
  assert.equal(atributo(mais(html), 'title'), t.navegacao.novaRequisicao)
  assert.doesNotMatch(mais(html), /\sdisabled=/)
  // Entre a última aba e o "+", a lista fecha: um <div> da aba, dois do item e o da lista.
  const depois = html.slice(html.lastIndexOf('</button>', html.indexOf(mais(html))), html.indexOf(mais(html)))
  assert.equal(depois.match(/<\/div>/g)?.length, 3, depois)

  assert.match(mais(desenhar(createElement(RequestTabs), [], null, SEM_COLECAO)), /\sdisabled=/)
})

test('o X está sempre à vista na aba ativa, e só ao passar o mouse nas outras', () => {
  const t = i18n.textosDe('pt-BR')
  const outra = abaDeRequisicao(requisicao({ id: 'r2', collectionId: 'c1', name: 'Outra' }))
  const html = desenhar(createElement(RequestTabs), [req, outra], req)
  const x = (nome: string) =>
    html.match(new RegExp(`<button[^>]*aria-label="${t.navegacao.abas.fechar(nome)}"[^>]*>`))?.[0] ?? assert.fail(html)
  assert.doesNotMatch(x('Listar pedidos'), /[" ]opacity-0/)
  assert.match(x('Outra'), /[" ]opacity-0/)
})

test('a aba de mock na frente: os painéis do mock, na mesma divisória e no mesmo arranjo da requisição', () => {
  // Cada arranjo lembra a sua divisória; as duas chaves são as das requisições.
  memoria.set('resqui.editor', '33')
  memoria.set('resqui.editor.lado', '61')
  const doMock = abaDeMock(mock({ name: 'Mock da frente' }))
  const daReq = abaDeRequisicao(requisicao({ id: 'r1', name: 'Requisição de fundo', url: 'https://api.test/fundo' }))

  for (const [layout, tamanho, orientacao] of [
    ['abaixo', '33%', 'horizontal'],
    ['direita', '61%', 'vertical'],
  ] as const) {
    const mockNaFrente = desenhar(createElement(ActiveTabArea, { layout }), [daReq, doMock], doMock)
    const reqNaFrente = desenhar(createElement(ActiveTabArea, { layout }), [daReq, doMock], daReq)
    for (const [nome, html] of [
      ['mock', mockNaFrente],
      ['requisição', reqNaFrente],
    ]) {
      assert.ok(html.includes(`flex-basis:${tamanho}`), `${layout}, ${nome}: a divisória lembrada (${tamanho})`)
      assert.ok(html.includes(`aria-orientation="${orientacao}"`), `${layout}, ${nome}: o arranjo`)
    }
    // Quem está na frente é quem aparece: o mock, e não a requisição de fundo.
    // A definição do mock (com o nome) vai no primeiro painel, antes da
    // divisória; o segundo painel tem conteúdo nos dois tipos.
    const [antesMock, depoisMock] = paineis(mockNaFrente)
    assert.ok(antesMock.includes('Mock da frente'), `${layout}: o MockPanel no primeiro painel`)
    assert.ok(depoisMock.length > 0, `${layout}: o MockSidePanel no segundo painel`)
    // O que só cada painel desenha: a definição (o nome do mock) no primeiro,
    // o corpo da resposta fixa no segundo — e não trocados.
    assert.ok(antesMock.includes('id="mock-nome"') && !depoisMock.includes('id="mock-nome"'), `${layout}: a definição`)
    assert.ok(depoisMock.includes('id="mock-corpo"') && !antesMock.includes('id="mock-corpo"'), `${layout}: o corpo`)
    const [antesReq, depoisReq] = paineis(reqNaFrente)
    assert.ok(antesReq.includes('https://api.test/fundo'), `${layout}: o editor no primeiro painel`)
    assert.ok(depoisReq.length > 0, `${layout}: a resposta no segundo painel`)
    assert.ok(!mockNaFrente.includes('https://api.test/fundo'), `${layout}: nada do editor de requisição`)
    assert.ok(reqNaFrente.includes('https://api.test/fundo'), `${layout}: o editor de requisição`)
    assert.ok(!reqNaFrente.includes('Mock da frente'), `${layout}: nada do mock`)
  }
})
