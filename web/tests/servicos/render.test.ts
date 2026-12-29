// Telas dos serviços em contêiner desenhadas via Vite e `react-dom/server`
// (sem DOM nem efeitos).
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, mock, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type ComponentType, type Context, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'
import type * as Servicos from '../../src/lib/servicos.ts'
import type { MockService, ServicePreset, ServiceStatus, ServiceWithStatus } from '../../src/lib/servicos-types.ts'
import { elementos, montar } from '../lib/raso.ts'

const WEB = fileURLToPath(new URL('../..', import.meta.url))

const memoria = new Map<string, string>()
if (!('localStorage' in globalThis)) {
  Object.defineProperty(globalThis, 'localStorage', {
    value: {
      getItem: (k: string) => memoria.get(k) ?? null,
      setItem: (k: string, v: string) => void memoria.set(k, String(v)),
      removeItem: (k: string) => void memoria.delete(k),
    },
    configurable: true,
  })
}

const cache = mkdtempSync(join(tmpdir(), 'resqui-servicos-vite-'))
let vite: ViteDevServer
let i18n: typeof I18n
let servicos: typeof Servicos
let c: Record<string, ComponentType<Record<string, unknown>>>
let WorkspaceContext: Context<unknown>
let TabsContext: Context<unknown>
let ServiceSidePanel: (props: Record<string, unknown>) => unknown
let ServicePresets: (props: Record<string, unknown>) => unknown
let ServiceConfig: (props: Record<string, unknown>) => unknown
let useReleituraDosServicos: (ativo: boolean, reload: () => void) => void
let releituraMs: number
let consoleMemo: { $$typeof: symbol; type: (props: Record<string, unknown>) => unknown }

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
  servicos = (await vite.ssrLoadModule('/src/lib/servicos.ts')) as typeof Servicos
  const aprovacao = await vite.ssrLoadModule('/src/components/service-approval.tsx')
  const cabecalho = await vite.ssrLoadModule('/src/components/service-header.tsx')
  const configuracao = await vite.ssrLoadModule('/src/components/service-config.tsx')
  const predefinicoes = await vite.ssrLoadModule('/src/components/service-presets.tsx')
  const referencia = await vite.ssrLoadModule('/src/components/service-reference.tsx')
  const consoleDoServico = await vite.ssrLoadModule('/src/components/service-console.tsx')
  const arquivos = await vite.ssrLoadModule('/src/components/service-files.tsx')
  const lista = await vite.ssrLoadModule('/src/components/mock-list.tsx')
  const ws = await vite.ssrLoadModule('/src/hooks/use-workspace.tsx')
  WorkspaceContext = ws.WorkspaceContext
  TabsContext = ws.TabsContext
  ServiceSidePanel = (await vite.ssrLoadModule('/src/components/service-tab.tsx')).ServiceSidePanel
  ServicePresets = predefinicoes.ServicePresets
  ServiceConfig = configuracao.ServiceConfig
  const usoDosServicos = await vite.ssrLoadModule('/src/hooks/workspace/use-servicos.ts')
  useReleituraDosServicos = usoDosServicos.useReleituraDosServicos
  releituraMs = usoDosServicos.RELEITURA_COM_A_VISAO_ABERTA_MS
  consoleMemo = consoleDoServico.ServiceConsole
  c = {
    ConteudoDaAprovacao: aprovacao.ConteudoDaAprovacao,
    AcoesDoEstado: cabecalho.AcoesDoEstado,
    SeloDoEstado: cabecalho.SeloDoEstado,
    ServiceHeader: cabecalho.ServiceHeader,
    ServiceConfig: configuracao.ServiceConfig,
    CartaoDaPredefinicao: predefinicoes.CartaoDaPredefinicao,
    QuadroSemMotor: predefinicoes.QuadroSemMotor,
    ReferenciaDoServico: referencia.ReferenciaDoServico,
    ServiceConsole: consoleDoServico.ServiceConsole,
    ServiceFiles: arquivos.ServiceFiles,
    MockList: lista.MockList,
  }
})

afterEach(() => i18n.definirIdioma('pt-BR'))

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const t = () => i18n.textosDe(i18n.idiomaAtual())

function desenhar(nome: string, props: Record<string, unknown> = {}, envolver?: (no: ReactNode) => ReactNode): string {
  const no = createElement(c[nome], props)
  return renderToStaticMarkup(envolver ? envolver(no) : no)
}

/** O HTML sem marcação, com as entidades de volta: o texto que a pessoa lê. */
function texto(html: string): string {
  return html
    .replace(/<[^>]+>/g, ' ')
    .replace(/&quot;/g, '"')
    .replace(/&#x27;/g, "'")
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&')
    .replace(/\s+/g, ' ')
}

function servico(campos: Partial<MockService> = {}): MockService {
  return {
    ...servicos.servicoCompleto({ ...servicos.servicoVazio('c1') }),
    id: 'svc1',
    name: 'node-1',
    preset: 'node',
    image: 'node:lts-alpine',
    command: ['node', 'server.js'],
    files: [
      { path: 'server.js', content: 'x' },
      { path: 'package.json', content: '{}' },
    ],
    ...campos,
  }
}

const presetNode = {
  id: 'node',
  name: 'Node.js',
  image: 'node:lts-alpine',
  imageSizeMB: 68,
  command: ['node', 'server.js'],
  port: 8080,
  memoryMiB: 512,
  readyTimeoutSec: 30,
  manifests: ['package.json', 'package-lock.json'],
  install: ['npm', 'install', '--omit=dev'],
}

/** Sem manifesto: a predefinição do PHP não instala nada. */
const presetPhp = {
  id: 'php',
  name: 'PHP',
  image: 'php:8-cli-alpine',
  imageSizeMB: 49,
  command: ['php', '-S', '0.0.0.0:8080'],
  port: 8080,
  memoryMiB: 512,
  readyTimeoutSec: 30,
}

/**
 * O que `GET /services/presets` responde nos testes. As predefinições são
 * lidas uma vez por página: a mesma lista em todos, para a ordem não importar.
 */
const PREDEFINICOES = [{ ...presetNode, files: [{ path: 'server.js', content: 'x' }] }, presetPhp]

const status = (campos: Partial<ServiceStatus>): ServiceStatus =>
  ({ serviceId: 'svc1', state: 'stopped', since: '', ...campos }) as ServiceStatus

// --- aprovação ---

test('aprovação com a predefinição lida: o comando dela e a instalação que o manifesto liga, mesmo sem install escrito', () => {
  const a = t().servicos.aprovacao
  // O importado de uma predefinição, sem comando nem instalação próprios, com package.json: a construção instala.
  const comManifesto = servico({ command: undefined, install: undefined })
  const lido = texto(desenhar('ConteudoDaAprovacao', { t: t(), servico: comManifesto, imagemPresente: true, preset: presetNode }))
  assert.ok(lido.includes('node server.js'), 'o comando que vai rodar, e não só "o da predefinição"')
  assert.ok(lido.includes(a.comandoPadraoPredefinicao))
  assert.ok(lido.includes(a.construcaoInstalacao('npm install --omit=dev')), 'a instalação roda: a pessoa precisa ver')
  // Sem o manifesto, nada se constrói, mesmo com a predefinição tendo instalação.
  const semManifesto = servico({ command: undefined, install: undefined, files: [{ path: 'server.js', content: 'x' }] })
  const lido2 = texto(desenhar('ConteudoDaAprovacao', { t: t(), servico: semManifesto, imagemPresente: true, preset: presetNode }))
  assert.ok(lido2.includes(a.semConstrucao))
})

test('aprovação: imagem e se precisa baixar, comando, construção, a rede da construção, os NOMES das variáveis e os arquivos', () => {
  const s = servico({
    buildNetwork: 'internet',
    install: ['npm', 'ci'],
    env: [
      { name: 'API_KEY', value: 'valor-secreto-123', secret: true },
      { name: 'MODO', value: 'teste' },
    ],
  })
  const lido = texto(desenhar('ConteudoDaAprovacao', { t: t(), servico: s, imagemPresente: false }))
  const a = t().servicos.aprovacao
  assert.ok(lido.includes('node:lts-alpine'))
  assert.ok(lido.includes(a.precisaBaixar))
  assert.ok(lido.includes('node server.js'))
  assert.ok(lido.includes(a.construcaoInstalacao('npm ci')))
  assert.ok(lido.includes('API_KEY, MODO'))
  assert.ok(!lido.includes('valor-secreto-123'), 'o valor de uma variável nunca aparece')
  assert.ok(!lido.includes('teste'), 'nem o de uma que não é segredo')
  assert.ok(lido.includes('package.json') && lido.includes('server.js'))
  assert.ok(lido.includes(a.arquivos(2)))
  assert.ok(lido.includes(t().servicos.frases.avisoRede), 'com internet, o aviso do que ela alcança')
})

test('aprovação de um Dockerfile sem rede: sem imagem, a construção é o Dockerfile e não há aviso de rede', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    // "Sem rede" é escolha escrita: na automática, o Dockerfile próprio tem internet.
    const s = servico({ mode: 'dockerfile', image: '', dockerfile: 'docker/Dockerfile', command: undefined, preset: undefined, buildNetwork: 'none' })
    const lido = texto(desenhar('ConteudoDaAprovacao', { t: t(), servico: s, imagemPresente: null }))
    const a = t().servicos.aprovacao
    assert.ok(lido.includes(a.construcaoDockerfile('docker/Dockerfile')), idioma)
    assert.ok(lido.includes(a.comandoPadraoImagem), idioma)
    assert.ok(lido.includes(a.semVariaveis), idioma)
    assert.ok(!lido.includes(t().servicos.frases.avisoRede), idioma)
  }
})

test('aprovação de um Dockerfile: a imagem que não está aqui será baixada na construção, nos três idiomas', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const a = t().servicos.aprovacao
    const conteudo = 'FROM node:lts-alpine AS base\nCOPY --from=nginx:alpine /etc/nginx /etc/nginx\nFROM python:3-alpine'
    const s = servico({ mode: 'dockerfile', preset: undefined, image: '', files: [{ path: 'Dockerfile', content: conteudo }] })
    const lido = texto(
      desenhar('ConteudoDaAprovacao', {
        t: t(),
        servico: s,
        imagemPresente: null,
        // python:3-alpine sem resposta (sem motor): nada ao lado dela.
        presencas: { 'node:lts-alpine': true, 'nginx:alpine': false, 'python:3-alpine': null },
      }),
    )
    assert.ok(lido.includes(a.imagensDoDockerfile), idioma)
    assert.ok(lido.includes(a.noComputador), idioma)
    // A construção é um docker buildx build comum: quem baixa é o Docker,
    // sem botão. A frase não pode mandar a pessoa baixar à mão.
    assert.equal(lido.split(a.baixadaNaConstrucao).length - 1, 1, `${idioma}: ${lido}`)
    assert.ok(!lido.includes(a.precisaBaixar), idioma)
  }
})

// --- as ações de cada estado ---

test('as ações do estado: revisar o importado, baixar com o tamanho, cancelar, o terminal e o quadro sem motor', () => {
  const desenharAcoes = (s: Partial<ServiceStatus>, tamanhoMB = 0) =>
    texto(
      desenhar('AcoesDoEstado', {
        t: t(),
        status: status(s),
        tamanhoMB,
        ocupado: null,
        onAprovar: () => {},
        onBaixar: () => {},
        onCancelarDownload: () => {},
        onTentarDeNovo: () => {},
      }),
    )
  const s = t().servicos
  assert.ok(desenharAcoes({ state: 'needs-approval' }).includes(s.cabecalho.revisar))
  assert.ok(desenharAcoes({ state: 'needs-image', image: 'node:lts-alpine' }, 68).includes(s.imagem.baixar(68)))
  assert.ok(desenharAcoes({ state: 'needs-image', image: 'x:1' }).includes('Baixar a imagem'))
  assert.ok(desenharAcoes({ state: 'pulling', image: 'x:1' }).includes(s.imagem.cancelar))
  const login = desenharAcoes({ state: 'needs-image', image: 'registro.test/api:2', reason: 'pull-auth' })
  assert.ok(login.includes('docker pull registro.test/api:2'))
  const loginPodman = desenharAcoes({
    state: 'needs-image',
    engine: 'podman',
    image: 'registro.test/api:2',
    reason: 'pull-auth',
  })
  assert.ok(loginPodman.includes('podman pull registro.test/api:2'))
  assert.ok(login.includes(s.imagem.jaBaixei))
  assert.ok(!login.includes('Baixar a imagem'))
  const semMotor = desenharAcoes({ state: 'no-engine', reason: 'no-engine' })
  assert.ok(semMotor.includes(s.semMotor.titulo))
  assert.ok(semMotor.includes(s.semMotor.mocksNaoPrecisam))
  assert.ok(semMotor.includes(s.semMotor.verificarDeNovo))
  assert.equal(desenharAcoes({ state: 'ready' }).trim(), '')
})

test('o quadro sem motor: sem nenhum dos dois, leva às páginas do Docker Desktop e do Podman; desligado, só o motivo', () => {
  const quadro = (motor: Record<string, unknown>) =>
    desenhar('QuadroSemMotor', { t: t(), motor, verificando: false, onVerificar: () => {} })
  const s = t().servicos.semMotor
  const html = quadro({ sandbox: 'unavailable', reason: 'no-engine', decided: true })
  assert.match(html, /href="https:\/\/docs\.docker\.com\/desktop\/"/)
  assert.match(html, /href="https:\/\/podman\.io\/docs\/installation"/)
  assert.match(html, /rel="noreferrer noopener"/)
  assert.ok(texto(html).includes(s.titulo))
  // O Docker instalado e desligado: o motivo é o título, e ninguém manda instalar.
  const desligado = quadro({ sandbox: 'unavailable', reason: 'engine-down', engine: 'docker', decided: true })
  assert.ok(texto(desligado).includes('Os serviços estão parados porque o Docker não está rodando.'))
  assert.ok(!texto(desligado).includes(s.titulo))
  assert.doesNotMatch(desligado, /href=/)
  assert.ok(texto(desligado).includes(s.verificarDeNovo) && texto(desligado).includes(s.mocksNaoPrecisam))
  // O motor que voltou a responder: diz isso, sem links.
  const pronto = quadro({ engine: 'docker' })
  assert.ok(texto(pronto).includes(s.motorPronto('Docker')))
  assert.doesNotMatch(pronto, /href=/)
})

test('o selo do estado tem o nome, nas três línguas', () => {
  for (const [idioma, nome] of [
    ['pt-BR', 'No ar'],
    ['en', 'Running'],
    ['es', 'En marcha'],
  ] as const) {
    i18n.definirIdioma(idioma)
    assert.ok(texto(desenhar('SeloDoEstado', { t: t(), status: status({ state: 'ready' }) })).includes(nome), idioma)
  }
})

test('o selo: a dica no ar e o tempo só fora dos neutros', () => {
  const selo = (state: string, dica?: string) =>
    desenhar('SeloDoEstado', { t: t(), status: status({ state: state as ServiceStatus['state'], since: '2026-12-21T10:00:00Z' }), dica })
  assert.match(selo('ready', 'Porta 8080 no contêiner'), /title="Porta 8080 no contêiner"/)
  assert.ok(texto(selo('ready')).includes('·'))
  assert.ok(!texto(selo('stopped')).includes('·'), 'desligado desde que o Resqui abriu não diz nada')
  // O leitor de tela ouve o nome, sem o tempo.
  assert.match(selo('failed'), /<span role="status">Falhou<\/span>/)
})

// --- o cabeçalho ---

test('o cabeçalho: um interruptor com o selo ao lado, sem Iniciar nem Parar, e a frase só quando acrescenta', () => {
  const cabecalho = (campos: Partial<MockService>, st: Partial<ServiceStatus>, colecoes = [{ id: 'c1', name: 'Loja' }]) => {
    const salvo = servico(campos)
    const tab = { kind: 'service', id: 'servico:svc1', draft: salvo, saved: salvo, arquivo: null, painel: 'config', escolhendo: false }
    const ws = {
      collections: colecoes,
      activeCollectionId: 'c1',
      mockServer: { collectionId: 'c1', running: true, url: 'http://127.0.0.1:9', seed: '' },
    }
    return desenhar('ServiceHeader', { tab, status: status(st), preset: null }, (no) =>
      createElement(WorkspaceContext.Provider, { value: ws }, no),
    )
  }
  const s = t().servicos
  const interruptor = (html: string) => /<button[^>]*role="switch"[^>]*>/.exec(html)?.[0] ?? ''

  const noAr = cabecalho({ enabled: true }, { state: 'ready', readyMs: 420 })
  assert.match(interruptor(noAr), /aria-checked="true"/)
  assert.match(interruptor(noAr), /aria-label="Desligar o serviço"/)
  assert.ok(texto(noAr).includes(s.cabecalho.reiniciar))
  assert.ok(noAr.includes('title="Porta 8080 no contêiner, pronto em 420 ms"'), 'a porta e o tempo ficam na dica do selo')
  assert.doesNotMatch(texto(noAr), /Iniciar|Parar|Porta 8080/)

  // Desligado: uma vez só.
  const parado = cabecalho({ enabled: false }, { state: 'stopped' })
  assert.match(interruptor(parado), /aria-checked="false"/)
  assert.match(interruptor(parado), /aria-label="Ligar o serviço"/, 'o nome não é o do estado ligado')
  const desligado = texto(parado)
  assert.equal(desligado.split('Desligado').length - 1, 1, desligado)
  assert.ok(!desligado.includes(s.cabecalho.reiniciar))

  // Caído, o interruptor segue ligado (é ele que desliga) e o Reiniciar levanta.
  const caido = cabecalho({ enabled: true }, { state: 'exited', reason: 'exit', exitCode: 1 })
  assert.match(interruptor(caido), /aria-checked="true"/)
  assert.ok(texto(caido).includes(s.frases.saiu(1)) && texto(caido).includes(s.cabecalho.reiniciar))

  // O importado: só "Revisar e aprovar" age.
  const importado = cabecalho({ enabled: false, approved: false }, { state: 'needs-approval' })
  assert.match(interruptor(importado), /disabled=""/)
  assert.ok(texto(importado).includes(s.cabecalho.revisar) && !texto(importado).includes(s.cabecalho.reiniciar))

  // A coleção de agente: o aviso uma vez, na faixa; fora da lista carregada, na frase.
  const agente = { state: 'untrusted' } as const
  const conta = (html: string) => texto(html).split(s.frases.naoConfiavel).length - 1
  assert.equal(conta(cabecalho({ enabled: false }, agente)), 1)
  assert.equal(conta(cabecalho({ enabled: false }, agente, [])), 1)
  assert.match(interruptor(cabecalho({ enabled: false }, agente)), /disabled=""/)
  assert.doesNotMatch(interruptor(cabecalho({ enabled: true }, agente)), /disabled=""/, 'desligar vale sempre')
})

test('o nome recusado diz por quê no cabeçalho, e o serviço novo sem nome não nasce em vermelho', () => {
  const comNome = (name: string) => {
    const tab = { kind: 'service', id: 'servico:novo:1', draft: servico({ name }), saved: null, arquivo: null, painel: 'config', escolhendo: false }
    const ws = { collections: [], activeCollectionId: 'c1', mockServer: null }
    return texto(
      desenhar('ServiceHeader', { tab, status: null, preset: null }, (no) => createElement(WorkspaceContext.Provider, { value: ws }, no)),
    )
  }
  const problema = t().servicos.config.problemas.nome
  assert.ok(comNome('Meu Serviço').includes(problema))
  assert.ok(!comNome('meu-servico').includes(problema))
  assert.ok(!comNome('').includes(problema))
})

// --- a configuração ---

test('a Configuração: na predefinição o comando fica no Avançado, que abre quando foi mudado; o que não faz nada não aparece', () => {
  const config = (campos: Partial<MockService>) => {
    const s = servico({ command: undefined, ...campos })
    const tab = { kind: 'service', id: 'servico:svc1', draft: s, saved: s, arquivo: null, painel: 'config', escolhendo: false }
    return desenhar('ServiceConfig', { tab }, (no) =>
      createElement(WorkspaceContext.Provider, { value: { updateServiceDraft: () => {} } }, no),
    )
  }
  const c = t().servicos.config
  const avancado = (html: string) => html.slice(html.lastIndexOf('<details', html.indexOf(c.avancado)))
  const antes = (html: string) => texto(html.slice(0, html.lastIndexOf('<details', html.indexOf(c.avancado))))
  const aberto = (html: string) => /^<details[^>]*open=""/.test(avancado(html))

  const padrao = config({})
  assert.ok(!antes(padrao).includes(c.comando) && texto(avancado(padrao)).includes(c.comando))
  assert.ok(!aberto(padrao))
  assert.ok(!texto(padrao).includes(c.trocarEntrada), 'sem comando, a entrada não tem o que trocar')
  assert.ok(texto(padrao).indexOf(t().servicos.referencia.titulo) > texto(padrao).indexOf(c.avancado), 'a referência vai no fim')
  assert.ok(aberto(config({ command: ['node', 'outro.js'] })) && texto(config({ command: ['node', 'outro.js'] })).includes(c.trocarEntrada))
  assert.ok(aberto(config({ buildNetwork: 'none' })))
  assert.ok(aberto(config({ memoryMiB: 1 })), 'um problema recolhido fica à vista')

  // Só a Automática explica o que decide; a imagem pronta não tem construção.
  assert.ok(texto(padrao).includes('Agora sem internet: não há o que instalar.'), 'sem a lista das predefinições')
  assert.ok(!texto(config({ buildNetwork: 'internet' })).includes('Agora '))
  const dockerfile = config({ mode: 'dockerfile', preset: undefined })
  assert.ok(antes(dockerfile).includes(c.comando) && antes(dockerfile).includes(c.redeConstrucao))
  const imagem = config({ mode: 'image', preset: undefined })
  assert.ok(antes(imagem).includes(c.comando) && !texto(imagem).includes(` ${c.redeConstrucao} `))

  // (a referência, depois do Avançado, também fala do CORS)
  assert.ok(antes(padrao).includes('Se o seu front usa cookies ou'))
  assert.ok(!antes(config({ cors: 'service' })).includes('Se o seu front usa cookies ou'))

  // O interruptor de tirar o prefixo só aparece fora da raiz (ou quando já ligado), com a dica do efeito.
  assert.ok(!antes(padrao).includes(c.tirarPrefixo), 'na raiz, tirar o prefixo não faz nada')
  const comPrefixoTirado = antes(config({ pathPrefix: '/test', stripPrefix: true }))
  assert.ok(comPrefixoTirado.includes(c.tirarPrefixo))
  assert.ok(comPrefixoTirado.includes(c.tirarPrefixoDica('/test', true)))
  const comPrefixoMantido = antes(config({ pathPrefix: '/test', stripPrefix: false }))
  assert.ok(comPrefixoMantido.includes(c.tirarPrefixo))
  assert.ok(comPrefixoMantido.includes(c.tirarPrefixoDica('/test', false)))
})

test('a dica da Origem não promete instalar dependências numa predefinição sem manifesto (PHP)', async () => {
  const fetchOriginal = globalThis.fetch
  globalThis.fetch = (async (entrada: RequestInfo | URL) =>
    new Response(JSON.stringify(String(entrada).includes('/services/presets') ? PREDEFINICOES : []), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    })) as typeof fetch
  try {
    const c = t().servicos.config
    const dicas = async (campos: Partial<MockService>) => {
      const s = servico({ command: undefined, ...campos })
      const tab = { kind: 'service', id: 'servico:svc1', draft: s, saved: s, arquivo: null, painel: 'config', escolhendo: false }
      const h = montar(ServiceConfig, new Map([[WorkspaceContext, { updateServiceDraft: () => {} }]]))
      h.desenhar({ tab })
      h.efeitos()
      await new Promise((r) => setTimeout(r, 30))
      const textos = elementos(h.desenhar({ tab })).map((e) => e.props.children)
      h.desmontar()
      return { instalaSozinha: textos.includes(c.modosDica.preset), naoInstala: textos.includes(c.instalacaoDica('')) }
    }
    assert.deepEqual(await dicas({}), { instalaSozinha: true, naoInstala: false })
    assert.deepEqual(await dicas({ preset: 'php', image: 'php:8-cli-alpine' }), { instalaSozinha: false, naoInstala: true })
  } finally {
    globalThis.fetch = fetchOriginal
  }
})

// --- primeiro uso ---

test('o cartão da predefinição: a imagem e "já baixada" ou quanto baixar', () => {
  const preset: ServicePreset = {
    id: 'python',
    name: 'Python',
    image: 'python:3-alpine',
    imageSizeMB: 20,
    port: 8080,
    memoryMiB: 512,
    readyTimeoutSec: 30,
  }
  const props = { t: t(), preset, onEscolher: () => {} }
  const presente = texto(desenhar('CartaoDaPredefinicao', { ...props, noComputador: true }))
  assert.ok(presente.includes('python:3-alpine') && presente.includes(t().servicos.predefinicoes.noComputador))
  assert.ok(texto(desenhar('CartaoDaPredefinicao', { ...props, noComputador: false })).includes('baixar ≈ 20 MB'))
  const semSaber = texto(desenhar('CartaoDaPredefinicao', { ...props, noComputador: null }))
  assert.ok(!semSaber.includes('baixar') && !semSaber.includes(t().servicos.predefinicoes.noComputador))
  assert.match(desenhar('CartaoDaPredefinicao', { ...props, noComputador: true }), /aria-label="Criar um serviço Python"/)
})

test('a referência do serviço: PORT, 0.0.0.0, ::1, /tmp, X-Resqui-Mock com o nome e os limites', () => {
  const lido = texto(desenhar('ReferenciaDoServico', { nome: 'auth-fake' }))
  for (const trecho of ['PORT', '0.0.0.0', '127.0.0.1', '::1', '/tmp', '/app', 'X-Resqui-Mock: auth-fake', 'Set-Cookie']) {
    assert.ok(lido.includes(trecho), trecho)
  }
  assert.ok(lido.includes(t().servicos.referencia.limitesTexto))
})

test('a referência do serviço: a construção comum e a pasta do código gravável, sem a conferência que saiu', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const lido = texto(desenhar('ReferenciaDoServico', {}))
    assert.ok(lido.includes('docker build') && lido.includes('RUN') && lido.includes('docker pull'), `${idioma}: ${lido}`)
    // Nada da conferência antiga: o construtor resolve as imagens.
    for (const velho of ['Dockerfile.rego', '# syntax', '--platform', 'BUILDPLATFORM']) {
      assert.ok(!lido.includes(velho), `${idioma}: ${velho}`)
    }
  }
  i18n.definirIdioma('pt-BR')
  const lido = texto(desenhar('ReferenciaDoServico', {}))
  assert.ok(lido.includes('Gravar só o que puder perder. A pasta do código'), lido)
  assert.ok(lido.includes('são recriadas a cada salvamento ou reinício'), lido)
  assert.ok(lido.includes('Internet na construção: Nunca'), lido)
})

// --- console ---

test('o console: as linhas com a fonte, as descartadas e o aviso de reconexão', () => {
  const vivo = {
    conectado: false,
    console: {
      ultimo: 3,
      descartadas: 5,
      status: null,
      linhas: [
        { seq: 1, t: '2026-12-21T10:00:00Z', src: 'stdout', text: 'listening on 0.0.0.0:8080' },
        { seq: 2, t: '2026-12-21T10:00:01Z', src: 'stderr', text: 'aviso <b>cru</b>' },
        { seq: 3, t: '2026-12-21T10:00:02Z', src: 'request', text: 'GET /hello 200' },
      ],
    },
  }
  const html = desenhar('ServiceConsole', { serviceId: 'svc1', vivo })
  const lido = texto(html)
  const k = t().servicos.console
  assert.ok(lido.includes('listening on 0.0.0.0:8080'))
  assert.ok(lido.includes(k.descartadas(5)))
  assert.ok(lido.includes(k.reconectando))
  assert.ok(lido.includes(k.fontes.request))
  assert.ok(html.includes('aviso &lt;b&gt;cru&lt;/b&gt;'), 'o texto do servidor é texto, nunca HTML')
  assert.match(html, /role="log"/)
  const vazio = texto(desenhar('ServiceConsole', { serviceId: 'svc1', vivo: { conectado: true, console: { ...vivo.console, linhas: [], descartadas: 0 } } }))
  assert.ok(vazio.includes(k.vazio))
})

// --- arquivos ---

test('a lista de arquivos: em ordem, o aberto marcado, o executável marcado e o total só perto do limite', () => {
  const tab = {
    kind: 'service',
    id: 'servico:svc1',
    draft: servico({
      files: [
        { path: 'z.sh', content: '#!/bin/sh', executable: true },
        { path: 'a.js', content: 'oi' },
      ],
    }),
    saved: null,
    arquivo: 'a.js',
    painel: 'config',
    escolhendo: false,
  }
  const html = desenhar('ServiceFiles', { tab }, (no) =>
    createElement(WorkspaceContext.Provider, { value: { updateServiceDraft: () => {}, setServiceTab: () => {} } }, no),
  )
  const lido = texto(html)
  assert.ok(lido.indexOf('a.js') < lido.indexOf('z.sh'), 'em ordem de caminho')
  assert.match(html, /aria-current="true"[^>]*title="a\.js"/)
  assert.match(html, /aria-pressed="true"[^>]*aria-label="Desmarcar z\.sh como executável"/)
  assert.ok(!lido.includes('de 8 MB'), 'longe do limite, o total não aparece')
  assert.match(html, /title="Renomear a\.js"/)
  assert.match(html, /title="Excluir a\.js"/)
  const comBytes = (n: number) =>
    desenhar('ServiceFiles', { tab: { ...tab, draft: servico({ files: [{ path: 'a.txt', content: 'x'.repeat(n) }] }) } }, (no) =>
      createElement(WorkspaceContext.Provider, { value: { updateServiceDraft: () => {}, setServiceTab: () => {} } }, no),
    )
  const MB = 1024 * 1024
  assert.ok(texto(comBytes(6 * MB)).includes('6 MB de 8 MB'))
  assert.doesNotMatch(comBytes(6 * MB), /<p class="[^"]*text-destructive[^"]*"[^>]*>6 MB/)
  assert.match(comBytes(9 * MB), /<p class="[^"]*text-destructive[^"]*"[^>]*>9 MB de 8 MB/)
})

// --- lista de mocks e configurações ---

function naLista(servicosDaColecao: ServiceWithStatus[], disponiveis = true): string {
  const ws = {
    mocks: [],
    collections: [{ id: 'c1', name: 'Loja' }],
    servicos: servicosDaColecao,
    servicosDisponiveis: disponiveis,
    openNewMock: () => null,
    openNewService: () => null,
  }
  return desenhar('MockList', { collectionId: 'c1' }, (no) =>
    createElement(
      WorkspaceContext.Provider,
      { value: ws },
      createElement(TabsContext.Provider, { value: { tabs: [], activeTabId: null, activeTab: null, abas: [], abaAtiva: null } }, no),
    ),
  )
}

test('a seção Serviços na lista de mocks: o nome, o prefixo e o estado; some sem os serviços no servidor', () => {
  const lido = texto(
    naLista([
      { service: servico(), status: status({ state: 'ready' }) },
      { service: servico({ id: 'svc2', name: 'auth', pathPrefix: '/auth' }), status: status({ serviceId: 'svc2', state: 'failed' }) },
    ]),
  )
  const l = t().servicos.lista
  assert.ok(lido.includes(l.titulo))
  assert.ok(lido.includes('node-1') && lido.includes('auth') && lido.includes('/auth'))
  assert.ok(lido.includes(l.mocks), 'com serviços, os mocks ganham o título deles')
  assert.ok(!texto(naLista([], false)).includes(l.titulo), 'um Resqui sem serviços não mostra a seção')
})

test('com 4 serviços o "+ Serviço" fica desligado e diz por quê', () => {
  const quatro = [1, 2, 3, 4].map((n) => ({
    service: servico({ id: `s${n}`, name: `s-${n}`, pathPrefix: n === 1 ? '/' : `/s${n}` }),
    status: status({ serviceId: `s${n}` }),
  }))
  const html = naLista(quatro)
  assert.match(html, /disabled=""[^>]*title="A coleção já tem 4 serviços, o máximo\."|title="A coleção já tem 4 serviços, o máximo\."[^>]*disabled=""/)
})

// --- aprovação: rede efetiva da construção e usuário ---

test('aprovação: a rede da construção é a efetiva, com o porquê (13.2)', () => {
  const a = t().servicos.aprovacao
  const ler = (campos: Partial<MockService>) =>
    texto(desenhar('ConteudoDaAprovacao', { t: t(), servico: servico(campos), imagemPresente: true, preset: presetNode }))
  // Automática com o manifesto: internet, e o aviso do que ela alcança.
  const comManifesto = ler({ buildNetwork: 'auto', install: undefined })
  assert.ok(comManifesto.includes(`${a.internet} (${a.porqueDaRede.manifesto('package.json')})`), comManifesto)
  assert.ok(comManifesto.includes(t().servicos.frases.avisoRede), 'a construção com internet também alcança o 127.0.0.1')
  // Automática sem manifesto: sem rede, e sem o aviso.
  const semManifesto = ler({ buildNetwork: 'auto', files: [{ path: 'server.js', content: 'x' }] })
  assert.ok(semManifesto.includes(`${a.semRede} (${a.porqueDaRede.nadaAInstalar})`), semManifesto)
  assert.ok(!semManifesto.includes(t().servicos.frases.avisoRede))
  // A escolha escrita vale, mesmo com o manifesto.
  const nunca = ler({ buildNetwork: 'none' })
  assert.ok(nunca.includes(`${a.semRede} (${a.porqueDaRede.escolhida})`), nunca)
  // O Dockerfile próprio na automática.
  const doDockerfile = texto(
    desenhar('ConteudoDaAprovacao', {
      t: t(),
      servico: servico({ mode: 'dockerfile', preset: undefined, image: '', buildNetwork: 'auto', files: [{ path: 'Dockerfile', content: 'FROM node:lts-alpine' }] }),
      imagemPresente: null,
    }),
  )
  assert.ok(doDockerfile.includes(`${a.internet} (${a.porqueDaRede.dockerfile})`), doDockerfile)
})

test('aprovação: a instalação que a predefinição roda (npm ci com a trava) e o usuário escrito', () => {
  const a = t().servicos.aprovacao
  const comTrava = texto(
    desenhar('ConteudoDaAprovacao', {
      t: t(),
      servico: servico({
        install: undefined,
        buildNetwork: 'auto',
        files: [
          { path: 'server.js', content: 'x' },
          { path: 'package.json', content: '{}' },
          { path: 'package-lock.json', content: '{}' },
        ],
      }),
      imagemPresente: true,
      preset: presetNode,
    }),
  )
  assert.ok(comTrava.includes(a.construcaoInstalacao('npm ci --omit=dev')), comTrava)
  assert.ok(!comTrava.includes(`${a.construcao} ${a.semConstrucao}`), 'nunca "Construção nenhuma" com o manifesto')

  const escrito = texto(desenhar('ConteudoDaAprovacao', { t: t(), servico: servico({ user: '1000:1000' }), imagemPresente: true, preset: presetNode }))
  assert.ok(escrito.includes(`${a.usuario} 1000:1000`), escrito)
  const automatico = texto(desenhar('ConteudoDaAprovacao', { t: t(), servico: servico(), imagemPresente: true, preset: presetNode }))
  assert.ok(!automatico.includes(a.usuario), 'sem usuário escrito, a linha não aparece')
})

// Sem a lista de predefinições (lendo ou com falha), um importado com
// package.json não pode exibir "Construção nenhuma": assume o lado seguro.
test('aprovação sem a predefinição lida: conferindo enquanto lê, o lado seguro se a leitura falhou (seg-3)', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const a = t().servicos.aprovacao
    const importado = servico({ install: undefined, buildNetwork: 'auto', user: '0:0' })

    // Lendo: diz que está conferindo, nunca "nenhuma"; a rede da construção
    // já sai pelo lado seguro (package.json é manifesto de alguma predefinição).
    const lendo = texto(desenhar('ConteudoDaAprovacao', { t: t(), servico: importado, imagemPresente: true }))
    assert.ok(lendo.includes(`${a.construcao} ${a.conferindoPredefinicao}`), `${idioma}: ${lendo}`)
    assert.ok(!lendo.includes(`${a.construcao} ${a.semConstrucao}`), `${idioma}: "Construção nenhuma" enquanto lê`)
    assert.ok(lendo.includes(`${a.internet} (${a.porqueDaRede.manifesto('package.json')})`), `${idioma}: ${lendo}`)
    assert.ok(lendo.includes(t().servicos.frases.avisoRede), idioma)
    assert.ok(lendo.includes('0:0'), `${idioma}: o usuário root aparece`)
    assert.ok(!lendo.includes(t().comum.acoes.tentarDeNovo), `${idioma}: nada a tentar de novo enquanto lê`)

    // Falhou: o que a predefinição pode fazer, com internet, e o tentar de novo.
    const erro = t().servicos.predefinicoes.erroAoLer
    const falhou = texto(
      desenhar('ConteudoDaAprovacao', { t: t(), servico: importado, imagemPresente: true, erroDaPredefinicao: erro, onTentarDeNovo: () => {} }),
    )
    assert.ok(falhou.includes(`${a.construcao} ${a.construcaoPossivel('package.json', true)}`), `${idioma}: ${falhou}`)
    assert.ok(!falhou.includes(a.conferindoPredefinicao), idioma)
    assert.ok(falhou.includes(`${erro} ${a.predefinicaoNaoLida}`), `${idioma}: ${falhou}`)
    assert.ok(falhou.includes(t().comum.acoes.tentarDeNovo), `${idioma}: o tentar de novo`)
    assert.ok(falhou.includes(t().servicos.frases.avisoRede), idioma)

    // A escolha escrita vale também sem a lista: "Nunca" constrói sem internet.
    const semInternet = texto(
      desenhar('ConteudoDaAprovacao', { t: t(), servico: servico({ install: undefined, buildNetwork: 'none' }), imagemPresente: true, erroDaPredefinicao: erro }),
    )
    assert.ok(semInternet.includes(a.construcaoPossivel('package.json', false)), `${idioma}: ${semInternet}`)
    assert.ok(!semInternet.includes(t().servicos.frases.avisoRede), idioma)

    // Sem manifesto nenhum entre os arquivos, nada a construir, mesmo sem a lista.
    const soCodigo = texto(
      desenhar('ConteudoDaAprovacao', {
        t: t(),
        servico: servico({ install: undefined, buildNetwork: 'auto', files: [{ path: 'server.js', content: 'x' }] }),
        imagemPresente: true,
        erroDaPredefinicao: erro,
      }),
    )
    assert.ok(soCodigo.includes(`${a.construcao} ${a.semConstrucao}`), `${idioma}: ${soCodigo}`)

    // A lista chegou sem esta predefinição (null): o que o serviço diz, sem "conferindo".
    const semEsta = texto(desenhar('ConteudoDaAprovacao', { t: t(), servico: importado, imagemPresente: true, preset: null }))
    assert.ok(!semEsta.includes(a.conferindoPredefinicao), idioma)
  }
})

// --- console que desistiu e desenho sem refazer o texto ---

test('o console que desistiu diz por quê e oferece tentar de novo, sem o "tentando de novo…"', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const k = t().servicos.console
    const vivo = { conectado: false, desistiu: 'recusado', console: { ultimo: 0, descartadas: 0, status: null, linhas: [] } }
    const lido = texto(desenhar('ServiceConsole', { serviceId: 'svc1', vivo }))
    assert.ok(lido.includes(k.desistiu(k.porqueDesistiu.recusado)), `${idioma}: ${lido}`)
    assert.ok(lido.includes(k.tentarDeNovo), idioma)
    assert.ok(!lido.includes(k.reconectando), `${idioma}: não diz que está tentando`)
  }
})

/**
 * Conta as formatações de data e hora enquanto `fazer` roda: as do console
 * são uma por linha. O `format` do Intl é um getter (devolve a função
 * presa ao formatador), e o `toLocaleString` é o caminho de antes.
 */
function contarFormatacoes(fazer: () => void): number {
  let n = 0
  const proto = Intl.DateTimeFormat.prototype
  const formato = Object.getOwnPropertyDescriptor(proto, 'format')!
  const local = Date.prototype.toLocaleString
  Object.defineProperty(proto, 'format', {
    configurable: true,
    get(this: Intl.DateTimeFormat) {
      const f = formato.get!.call(this) as (d?: Date | number) => string
      return (d?: Date | number) => {
        n++
        return f(d)
      }
    },
  })
  Date.prototype.toLocaleString = function (this: Date, ...args: Parameters<Date['toLocaleString']>) {
    n++
    return local.apply(this, args)
  }
  try {
    fazer()
  } finally {
    Object.defineProperty(proto, 'format', formato)
    Date.prototype.toLocaleString = local
  }
  return n
}

test('o console de 5000 linhas não monta o texto do "Copiar" ao desenhar: só no clique (tela-4)', () => {
  const linhas = Array.from({ length: 5000 }, (_, i) => ({ seq: i + 1, t: '2026-12-21T10:00:00Z', src: 'stdout', text: `linha ${i + 1}` }))
  const vivo = { conectado: true, console: { ultimo: 5000, descartadas: 0, status: null, linhas } }
  // O desenho raso roda só o corpo do console (as linhas ficam como
  // elementos, cada uma memo, formatada uma vez quando monta).
  const h = montar(consoleMemo.type, new Map())
  let arvore: unknown
  const noDesenho = contarFormatacoes(() => {
    arvore = h.desenhar({ serviceId: 'svc1', vivo })
  })
  assert.equal(noDesenho, 0, 'desenhar não formata as 5000 horas (antes: 5000 a cada desenho)')
  const copiar = elementos(arvore).find((e) => typeof e.props.text === 'function')
  assert.ok(copiar, 'o Copiar recebe uma função')
  let copiado = ''
  const noClique = contarFormatacoes(() => {
    copiado = (copiar!.props.text as () => string)()
  })
  assert.equal(noClique, 5000, 'no clique, uma hora por linha')
  assert.equal(copiado.split('\n').length, 5000)
})

test('digitar no editor ao lado não redesenha o console: ele é memo e recebe as mesmas props (tela-4)', () => {
  assert.equal(consoleMemo.$$typeof, Symbol.for('react.memo'), 'ServiceConsole é memo')
  const ws = {
    servicos: [],
    atualizarStatusDoServico: () => {},
    servicoSumiu: async () => {},
    setServiceTab: () => {},
    updateServiceDraft: () => {},
  }
  const aba = (conteudo: string) => ({
    kind: 'service',
    id: 'servico:svc-memo',
    draft: servico({ id: 'svc-memo', files: [{ path: 'server.js', content: conteudo }] }),
    saved: servico({ id: 'svc-memo' }),
    arquivo: 'server.js',
    painel: 'console',
    escolhendo: false,
  })
  const h = montar(ServiceSidePanel, new Map([[WorkspaceContext, ws]]))
  const doConsole = (arvore: unknown) => elementos(arvore).find((e) => (e.type as unknown) === consoleMemo)
  const antes = doConsole(h.desenhar({ tab: aba('a') }))
  const depois = doConsole(h.desenhar({ tab: aba('ab') }))
  assert.ok(antes && depois, 'o painel desenha o console')
  for (const chave of new Set([...Object.keys(antes.props), ...Object.keys(depois.props)])) {
    assert.ok(Object.is(antes.props[chave], depois.props[chave]), `a prop ${chave} mudou com uma tecla`)
  }
  h.desmontar()
})

// --- cartão escolhe nome e prefixo pela coleção da aba ---

test('o cartão da predefinição lê os serviços da coleção da aba, e não os da ativa (tela-11)', async () => {
  const pedidos: string[] = []
  const fetchOriginal = globalThis.fetch
  globalThis.fetch = (async (entrada: RequestInfo | URL) => {
    const caminho = String(entrada).replace(/^.*\/api/, '').replace(/\?.*$/, '')
    pedidos.push(caminho)
    const json = (corpo: unknown) => new Response(JSON.stringify(corpo), { status: 200, headers: { 'Content-Type': 'application/json' } })
    if (caminho === '/services/presets') return json(PREDEFINICOES)
    if (caminho === '/services/images') return json([])
    // A coleção da aba (A) já tem node-1 em /; a ativa (B) não tem nada.
    if (caminho === '/collections/A/services') {
      return json([{ service: servico({ id: 's-a', collectionId: 'A', name: 'node-1', pathPrefix: '/' }), status: status({}) }])
    }
    return json([])
  }) as typeof fetch
  try {
    const rascunhos: Record<string, unknown>[] = []
    const ws = {
      servicos: [],
      servicosDaColecao: 'B',
      activeCollectionId: 'B',
      updateServiceDraft: (_id: string, patch: Record<string, unknown>) => void rascunhos.push(patch),
      setServiceTab: () => {},
      saveService: async () => null,
    }
    const tab = { kind: 'service', id: 'servico:novo:1', draft: servicos.servicoVazio('A'), saved: null, arquivo: null, painel: 'config', escolhendo: true }
    const h = montar(ServicePresets, new Map([[WorkspaceContext, ws]]))
    h.desenhar({ tab })
    h.efeitos()
    await new Promise((r) => setTimeout(r, 30))
    const arvore = h.desenhar({ tab })
    const cartao = elementos(arvore).find((e) => (e.props.preset as ServicePreset | undefined)?.id === 'node')
    assert.ok(cartao, 'o cartão do Node')
    ;(cartao.props.onEscolher as () => void)()
    await new Promise((r) => setTimeout(r, 30))
    assert.ok(pedidos.includes('/collections/A/services'), 'leu a coleção da aba')
    const escolhido = rascunhos.at(-1) as Partial<MockService> | undefined
    assert.equal(escolhido?.name, 'node-2', 'node-1 já é da coleção da aba')
    assert.equal(escolhido?.pathPrefix, '/node-2', '/ já é da coleção da aba')
    assert.equal(escolhido?.collectionId, 'A')
    h.desmontar()
  } finally {
    globalThis.fetch = fetchOriginal
  }
})

// --- releitura periódica com a visão aberta e o mock ligado ---

test('a releitura dos serviços: a cada 3 s enquanto ativa; para ao desligar o mock e ao sair da tela', () => {
  assert.equal(releituraMs, 3000)
  mock.timers.enable({ apis: ['setInterval'] })
  try {
    let lidas = 0
    const reload = () => void lidas++
    const Visao = ({ ativo }: { ativo: boolean }) => {
      useReleituraDosServicos(ativo, reload)
      return null
    }
    const h = montar(Visao, new Map())
    h.desenhar({ ativo: true })
    h.efeitos()
    mock.timers.tick(2999)
    assert.equal(lidas, 0)
    mock.timers.tick(1)
    assert.equal(lidas, 1)
    mock.timers.tick(6000)
    assert.equal(lidas, 3)
    // O mock desligou: para.
    h.desenhar({ ativo: false })
    h.efeitos()
    mock.timers.tick(9000)
    assert.equal(lidas, 3)
    // Ligou de novo e a visão saiu da tela: para também.
    h.desenhar({ ativo: true })
    h.efeitos()
    mock.timers.tick(3000)
    assert.equal(lidas, 4)
    h.desmontar()
    mock.timers.tick(9000)
    assert.equal(lidas, 4)
  } finally {
    mock.timers.reset()
  }
})
