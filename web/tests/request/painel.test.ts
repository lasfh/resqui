// Painel da requisição via desenho raso (tests/lib/raso.ts) com fetch e
// workspace falsos: cookies, cURL colado, arquivo ausente e layout estreito.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { toast } from 'sonner'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'
import type { RequestModel } from '../../src/lib/types.ts'
import { requisicao } from '../lib/apoio.ts'
import { achar, comTexto, elementos, montar, textoDe } from '../lib/raso.ts'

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

type Componente = (props: Record<string, unknown>) => unknown

const WEB = fileURLToPath(new URL('../../', import.meta.url))
const cache = mkdtempSync(join(tmpdir(), 'resqui-painel-da-requisicao-vite-'))
let vite: ViteDevServer
let i18n: typeof I18n
let WorkspaceContext: unknown
let RequestPanel: Componente
let FilePicker: Componente
let GraphQLEditor: Componente

const fetchOriginal = globalThis.fetch
const avisoOriginal = toast.warning
const sucessoOriginal = toast.success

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
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
  WorkspaceContext = (await vite.ssrLoadModule('/src/hooks/use-workspace.tsx')).WorkspaceContext
  RequestPanel = (await vite.ssrLoadModule('/src/components/request-panel.tsx')).RequestPanel
  FilePicker = (await vite.ssrLoadModule('/src/components/file-picker.tsx')).FilePicker
  GraphQLEditor = (await vite.ssrLoadModule('/src/components/graphql-editor.tsx')).GraphQLEditor
})

afterEach(() => {
  i18n.definirIdioma('pt-BR')
  globalThis.fetch = fetchOriginal
  toast.warning = avisoOriginal
  toast.success = sucessoOriginal
})

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const t = () => i18n.textosDe(i18n.idiomaAtual())
const esvaziar = () => new Promise((r) => setTimeout(r, 20))
const classe = (e: { props: Record<string, unknown> }) => String(e.props.className ?? '')

function responder(corpo: unknown, status = 200) {
  globalThis.fetch = (async () =>
    new Response(JSON.stringify(corpo), {
      status,
      headers: { 'content-type': 'application/json' },
    })) as typeof fetch
}

/** O RequestPanel montado com o rascunho dado; `mudancas` guarda cada updateDraft. */
function painel(
  campos: Partial<RequestModel> = {},
  aba: Record<string, unknown> = {},
  workspace: Record<string, unknown> = {},
) {
  const mudancas: unknown[] = []
  const base: Record<string, unknown> = {
    collections: [{ id: 'col-1', name: 'Loja' }],
    activeCollectionId: 'col-1',
    activeEnvironmentId: null,
    tree: [],
    environments: [],
    mockServer: null,
    runOptionsOf: () => ({ cookieJar: true }),
    updateDraft: (_id: string, patch: unknown) => void mudancas.push(patch),
    ...workspace,
  }
  const ws = new Proxy(base, { get: (o, k: string) => (k in o ? o[k] : () => undefined) })
  const draft = requisicao(campos)
  const tab = { id: draft.id, draft, saved: draft, response: null, running: false, section: 'params', ...aba }
  const arvore = montar(RequestPanel, new Map([[WorkspaceContext, ws]])).desenhar({ tab })
  return { arvore, mudancas }
}

test('cookies: a explicação só aparece com linhas; sem elas, só a frase do vazio', () => {
  const explicacao = () => textoDe(t().requisicao.secoes.cookiesExplicacao('Cookie'))
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    assert.ok(!textoDe(painel().arvore).includes(explicacao()), `${idioma}: sem cookies`)
    const com = painel({ cookies: [{ key: 'sessao', value: '1', enabled: true }] })
    assert.ok(textoDe(com.arvore).includes(explicacao()), `${idioma}: com cookies`)
  }
})

test('cURL colado: vários avisos viram uma lista, um aviso é só texto, e nenhum é um sucesso', async () => {
  const avisos: { titulo: unknown; descricao: unknown }[] = []
  const sucessos: unknown[] = []
  toast.warning = ((titulo: unknown, dados?: { description?: unknown }) => {
    avisos.push({ titulo, descricao: dados?.description })
    return 1
  }) as typeof toast.warning
  toast.success = ((titulo: unknown) => {
    sucessos.push(titulo)
    return 1
  }) as typeof toast.success

  const colar = async (warnings: string[] | undefined) => {
    responder({ request: { method: 'POST', url: 'https://api.test/x' }, warnings })
    const { arvore, mudancas } = painel()
    const url = achar(arvore, (e) => typeof e.props.onPaste === 'function', 'o campo de URL')
    let prevenido = false
    ;(url.props.onPaste as (e: unknown) => void)({
      clipboardData: { getData: () => "curl -X POST 'https://api.test/x'" },
      preventDefault: () => (prevenido = true),
    })
    await esvaziar()
    assert.ok(prevenido, 'o comando não vira o texto do campo')
    assert.equal(mudancas.length, 1, 'a requisição da aba é trocada')
  }

  await colar(['Primeiro aviso.', 'Segundo aviso.'])
  assert.equal(avisos[0].titulo, t().requisicao.painel.curlIncompleto)
  assert.deepEqual(
    elementos(avisos[0].descricao)
      .filter((e) => e.type === 'li')
      .map(textoDe),
    ['Primeiro aviso.', 'Segundo aviso.'],
  )

  await colar(['Só um.'])
  assert.equal(avisos[1].descricao, 'Só um.')
  assert.equal(sucessos.length, 0)

  await colar(undefined)
  assert.equal(avisos.length, 2)
  assert.deepEqual(sucessos, [t().requisicao.painel.curlConvertido])
})

test('linha da URL: os botões descem juntos, e o Parar tem a largura do Enviar que ele substitui', () => {
  const { arvore } = painel()
  const url = achar(arvore, (e) => typeof e.props.onPaste === 'function', 'o campo de URL')
  const linha = achar(arvore, (e) => /\bgrow basis-96\b/.test(classe(e)), 'o método e a URL')
  assert.ok(elementos(linha).includes(url), 'a URL está no grupo que guarda a largura mínima')
  // O Enviar, o Código, o Benchmark e o Salvar são de um grupo só, fora do da URL.
  const enviar = comTexto(arvore, t().comum.acoes.enviar)
  const codigo = achar(arvore, (e) => e.props['aria-label'] === t().requisicao.painel.codigo, 'o botão Código')
  const benchmark = achar(arvore, (e) => e.props['aria-label'] === t().requisicao.painel.benchmark, 'o botão Benchmark')
  const salvar = achar(arvore, (e) => e.props['aria-label'] === t().comum.acoes.salvar, 'o botão Salvar')
  for (const botao of [codigo, benchmark, salvar]) {
    assert.equal(botao.props.size, 'icon')
    assert.equal(textoDe(botao), '')
  }
  assert.ok(!elementos(linha).includes(enviar))
  const grupos = elementos(arvore).filter((e) => {
    const dentro = elementos(e.props.children)
    return (
      dentro.includes(enviar) &&
      dentro.includes(codigo) &&
      dentro.includes(benchmark) &&
      dentro.includes(salvar) &&
      !dentro.includes(url)
    )
  })
  assert.equal(grupos.length, 1)
  assert.match(classe(grupos[0]), /\bflex-wrap\b/)

  const correndo = painel({}, { running: true }).arvore
  assert.match(classe(comTexto(correndo, t().comum.acoes.parar)), /min-w-\[8\.5rem\]/)
})

test('protocolo: o seletor mostra o que a requisição usa, e a troca edita a requisição', () => {
  const seletor = (arvore: unknown) =>
    achar(arvore, (e) => typeof e.props.focarDepois === 'function', 'o seletor de protocolo')
  const escolher = (arvore: unknown, alvo: string) => (seletor(arvore).props.onChange as (p: string) => void)(alvo)

  assert.equal(seletor(painel().arvore).props.value, 'http')
  assert.equal(seletor(painel({ url: 'wss://eco.test' }).arvore).props.value, 'websocket')
  assert.equal(seletor(painel({ body: { mode: 'graphql' } }).arvore).props.value, 'graphql')
  const eventos = [{ key: 'Accept', value: 'text/event-stream', enabled: true }]
  assert.equal(seletor(painel({ headers: eventos }).arvore).props.value, 'sse')

  // WebSocket: só o esquema da URL muda.
  const socket = painel()
  escolher(socket.arvore, 'websocket')
  assert.deepEqual(socket.mudancas, [{ url: 'wss://api.exemplo.test/pedidos' }])

  // GraphQL: o corpo, o método e o Content-Type, e a aba Body aberta.
  const secoes: unknown[][] = []
  const graphql = painel({}, {}, { setTabSection: (...args: unknown[]) => void secoes.push(args) })
  escolher(graphql.arvore, 'graphql')
  assert.equal(graphql.mudancas.length, 1)
  const mudanca = graphql.mudancas[0] as Partial<RequestModel>
  assert.equal(mudanca.method, 'POST')
  assert.equal(mudanca.body?.mode, 'graphql')
  assert.deepEqual(secoes, [['req-1', 'body']])

  // O mesmo protocolo não edita nada: a aba não fica "não salva" à toa.
  const mesmo = painel()
  escolher(mesmo.arvore, 'http')
  assert.equal(mesmo.mudancas.length, 0)
})

test('protocolo: WebSocket numa URL que começa com variável não muda nada e explica por quê', () => {
  const avisos: { titulo: unknown; descricao: unknown }[] = []
  const infoOriginal = toast.info
  toast.info = ((titulo: unknown, dados?: { description?: unknown }) => {
    avisos.push({ titulo, descricao: dados?.description })
    return 1
  }) as typeof toast.info
  try {
    for (const idioma of ['pt-BR', 'en', 'es'] as const) {
      i18n.definirIdioma(idioma)
      const { arvore, mudancas } = painel({ url: '{{base_url}}/eco' })
      const seletor = achar(arvore, (e) => typeof e.props.focarDepois === 'function', 'o seletor de protocolo')
      ;(seletor.props.onChange as (p: string) => void)('websocket')
      assert.equal(mudancas.length, 0, idioma)
      assert.deepEqual(avisos.pop(), {
        titulo: t().requisicao.protocolo.urlComVariavel,
        descricao: t().requisicao.protocolo.urlComVariavelDica,
      })
    }
  } finally {
    toast.info = infoOriginal
  }
})

test('nome: o campo tem a largura do nome, para o "não salva" ficar encostado nele', () => {
  const { arvore } = painel({ name: 'Saúde' })
  const nome = achar(arvore, (e) => e.props.value === 'Saúde' && typeof e.props.onChange === 'function', 'o campo do nome')
  assert.match(classe(nome), /\[field-sizing:content\]/)
  assert.match(classe(nome), /\bmin-w-12\b/)
})

test('FilePicker: o erro do arquivo que sumiu aparece inteiro, na linha de baixo se faltar largura', async () => {
  responder({ error: 'arquivo não encontrado' }, 404)
  const h = montar(FilePicker)
  const props = { fileId: 'f1', onChange: () => {} }
  h.desenhar(props)
  h.efeitos()
  await esvaziar()
  const arvore = h.desenhar(props)
  const erro = achar(arvore, (e) => e.type === 'span' && textoDe(e) === t().requisicao.arquivo.sumiu, 'o erro')
  assert.doesNotMatch(classe(erro), /truncate/)
  assert.match(classe(elementos(arvore)[0]), /\bflex-wrap\b/)
})

test('FilePicker: o nome, o tamanho e o X quebram juntos, e só o nome encolhe', async () => {
  responder({ id: 'f1', name: 'caneca.png', size: 6, contentType: 'image/png' })
  const h = montar(FilePicker)
  const mudancas: unknown[] = []
  const props = { fileId: 'f1', onChange: (id: unknown) => void mudancas.push(id) }
  h.desenhar(props)
  h.efeitos()
  await esvaziar()
  const arvore = h.desenhar(props)
  const remover = achar(arvore, (e) => e.props['aria-label'] === t().requisicao.arquivo.remover, 'o X')
  const grupo = achar(arvore, (e) => /\bmax-w-full min-w-0\b/.test(classe(e)), 'o grupo do arquivo')
  assert.ok(elementos(grupo).includes(remover))
  const nome = achar(grupo, (e) => e.type === 'span' && textoDe(e) === 'caneca.png', 'o nome')
  assert.match(classe(nome), /\btruncate\b/)
  assert.match(classe(remover), /\bshrink-0\b/)
  ;(remover.props.onClick as () => void)()
  assert.deepEqual(mudancas, [undefined])
})

test('GraphQL: cada coluna guarda a altura mínima do rótulo e do editor dela', () => {
  const arvore = montar(GraphQLEditor).desenhar({ value: { query: '{ a }' }, onChange: () => {} })
  // Com min-h-0 a consulta cobria o rótulo das variáveis num painel baixo; sem
  // mínimo explícito, uma consulta longa esticaria a coluna.
  for (const coluna of ['flex-[3]', 'flex-[2]']) {
    const e = achar(arvore, (x) => classe(x).includes(coluna), coluna)
    assert.doesNotMatch(classe(e), /\bmin-h-0\b/)
    const minimo = Number(classe(e).match(/min-h-\[([\d.]+)rem\]/)?.[1])
    const editor = elementos(e).find((x) => /\bmin-h-\d+ flex-1\b/.test(classe(x)))
    const doEditor = Number(classe(editor!).match(/min-h-(\d+)/)?.[1]) / 4
    // O rótulo (h-7, 1.75rem) e o vão (gap-1.5, 0.375rem).
    assert.equal(minimo, doEditor + 1.75 + 0.375, coluna)
  }
})

test('destino no mock: oculto fora do mock; visível na URL do mock ou via variável, atualiza header e abre/liga', () => {
  const mockServer = {
    collectionId: 'col-1',
    enabled: true,
    port: 8081,
    running: false,
    url: 'http://127.0.0.1:8081',
    routes: [],
  }
  const mocks = [
    {
      id: 'm1',
      collectionId: 'col-1',
      name: 'Novo mock 1',
      method: 'GET',
      path: '/pedidos',
      status: 200,
      headers: [],
      body: '{}',
      contentType: 'application/json',
      delayMs: 0,
      enabled: true,
      position: 0,
      createdAt: '',
      updatedAt: '',
    },
    {
      id: 'm2',
      collectionId: 'col-1',
      name: 'Novo mock 2',
      method: 'GET',
      path: '/pedidos',
      status: 404,
      headers: [],
      body: '{}',
      contentType: 'application/json',
      delayMs: 0,
      enabled: true,
      position: 1,
      createdAt: '',
      updatedAt: '',
    },
  ]
  const servicos = [
    {
      service: { id: 's1', collectionId: 'col-1', name: 'svc-api', enabled: true, pathPrefix: '/' },
      status: { serviceId: 's1', state: 'ready', since: '' },
    },
  ]

  // Requisição externa comum não exibe a barra.
  const externa = painel({ url: 'https://api.exemplo.test/pedidos' }, {}, { mockServer, mocks, servicos })
  assert.equal(
    elementos(externa.arvore).some((e) => (e.type as { name?: string })?.name === 'BarraDestinoDoMock'),
    false,
  )

  // URL apontando para o mock exibe seletor, Abrir e Ligar servidor.
  const abertos: unknown[] = []
  const ligados: unknown[] = []
  const comMock = painel(
    { url: '{{baseUrl}}/pedidos', headers: [{ key: 'Accept', value: '*/*', enabled: true }] },
    {},
    {
      mockServer,
      mocks,
      servicos,
      variables: [{ name: 'baseUrl', value: 'http://127.0.0.1:8081', origin: 'ambiente' }],
      openMock: (m: unknown) => void abertos.push(m),
      openService: (id: string) => void abertos.push(id),
      applyMockServer: (patch: unknown) => void ligados.push(patch),
    },
  )
  const barraEl = achar(
    comMock.arvore,
    (e) => (e.type as { name?: string })?.name === 'BarraDestinoDoMock',
    'BarraDestinoDoMock',
  )
  const barraArvore = montar(barraEl.type as Componente).desenhar(barraEl.props)
  assert.ok(textoDe(barraArvore).includes(t().requisicao.destinoMock.rotulo))
  assert.ok(textoDe(barraArvore).includes(t().requisicao.destinoMock.servidorDesligado))

  const seletor = achar(
    barraArvore,
    (e) => e.props.value === 'auto' && typeof e.props.onValueChange === 'function',
    'seletor de destino no mock',
  )
  ;(seletor.props.onValueChange as (v: string) => void)('alvo:Novo mock 2')
  assert.equal(comMock.mudancas.length, 1)
  const aplicar1 = comMock.mudancas[0] as (d: RequestModel) => Partial<RequestModel>
  assert.deepEqual(aplicar1(requisicao({ headers: [{ key: 'Accept', value: '*/*', enabled: true }] })), {
    headers: [
      { key: 'Accept', value: '*/*', enabled: true },
      { key: 'X-Resqui-Mock', value: 'Novo mock 2', enabled: true },
    ],
  })

  // Selecionar 'auto' remove o header X-Resqui-Mock.
  ;(seletor.props.onValueChange as (v: string) => void)('auto')
  const aplicar2 = comMock.mudancas[1] as (d: RequestModel) => Partial<RequestModel>
  assert.deepEqual(
    aplicar2(
      requisicao({
        headers: [
          { key: 'Accept', value: '*/*', enabled: true },
          { key: 'X-Resqui-Mock', value: 'Novo mock 2', enabled: true },
        ],
      }),
    ),
    { headers: [{ key: 'Accept', value: '*/*', enabled: true }] },
  )

  // Botões Abrir e Ligar servidor.
  ;(comTexto(barraArvore, t().requisicao.destinoMock.abrir).props.onClick as () => void)()
  assert.deepEqual(abertos, [mocks[0]])
  ;(comTexto(barraArvore, t().requisicao.destinoMock.ligarServidor).props.onClick as () => void)()
  assert.deepEqual(ligados, [{ enabled: true }])

  // Serviço selecionado: Abrir chama openService.
  const abertosServico: string[] = []
  const comServico = painel(
    {
      url: 'http://127.0.0.1:8081/pedidos',
      headers: [{ key: 'X-Resqui-Mock', value: 'svc-api', enabled: true }],
    },
    {},
    {
      mockServer: { ...mockServer, running: true },
      mocks,
      servicos,
      openService: (id: string) => void abertosServico.push(id),
    },
  )
  const barraServicoEl = achar(
    comServico.arvore,
    (e) => (e.type as { name?: string })?.name === 'BarraDestinoDoMock',
    'BarraDestinoDoMock serviço',
  )
  const barraServicoArvore = montar(barraServicoEl.type as Componente).desenhar(barraServicoEl.props)
  ;(comTexto(barraServicoArvore, t().requisicao.destinoMock.abrir).props.onClick as () => void)()
  assert.deepEqual(abertosServico, ['s1'])
})
