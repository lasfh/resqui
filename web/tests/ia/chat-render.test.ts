// Painel do chat com a IA desenhado via Vite e `react-dom/server` (sem DOM nem
// efeitos), além da aba IA desligada em serviços de imagem pronta (desenho raso).
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type ComponentType, type Context, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'
import { ESTADO_INICIAL_DO_CHAT, type EntradaDoChat, type EstadoDoChat } from '../../src/lib/chat-de-ia.ts'
import { ESTADO_INICIAL_DA_GERACAO } from '../../src/lib/geracao.ts'
import type { AIStatus, MockGenerationResult } from '../../src/lib/ia-types.ts'
import { mockCompleto } from '../../src/lib/mock-codigo.ts'
import { ocupadosDe, servicoCompleto, servicoVazio } from '../../src/lib/servicos.ts'
import type { MockService } from '../../src/lib/servicos-types.ts'
import { abaDoServico } from '../../src/lib/tabs.ts'
import { achar, comTexto, elementos, montar } from '../lib/raso.ts'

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

const WEB = fileURLToPath(new URL('../..', import.meta.url))
const cache = mkdtempSync(join(tmpdir(), 'resqui-chat-vite-'))
let vite: ViteDevServer
let i18n: typeof I18n
let c: Record<string, ComponentType<Record<string, unknown>>>
let WorkspaceContext: Context<unknown>
let ServiceSidePanel: (props: Record<string, unknown>) => unknown
let ServiceHeader: (props: Record<string, unknown>) => unknown
let ServiceMainPanel: (props: Record<string, unknown>) => unknown
let ServicePresets: (props: Record<string, unknown>) => unknown
let armazem: { ler: (dono: string) => EstadoDoChat; esquecer: (dono: string) => void }
let canal: { aoPedirGeracao: (fn: (p: unknown) => void) => () => void }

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
  const chat = await vite.ssrLoadModule('/src/components/ai-chat.tsx')
  const rascunho = await vite.ssrLoadModule('/src/components/service-generate-draft.tsx')
  WorkspaceContext = (await vite.ssrLoadModule('/src/hooks/use-workspace.tsx')).WorkspaceContext
  ServiceSidePanel = (await vite.ssrLoadModule('/src/components/service-tab.tsx')).ServiceSidePanel
  ServiceHeader = (await vite.ssrLoadModule('/src/components/service-header.tsx')).ServiceHeader
  ServiceMainPanel = (await vite.ssrLoadModule('/src/components/service-tab.tsx')).ServiceMainPanel
  ServicePresets = (await vite.ssrLoadModule('/src/components/service-presets.tsx')).ServicePresets
  armazem = (await vite.ssrLoadModule('/src/hooks/use-chat-de-ia.ts')).armazemDoChat
  canal = (await vite.ssrLoadModule('/src/lib/abrir-geracao.ts')) as typeof canal
  c = {
    PainelDoChat: chat.PainelDoChat,
    MockPendente: chat.MockPendente,
    RascunhoDoServico: rascunho.RascunhoDoServico,
  }
})

afterEach(() => i18n.definirIdioma('pt-BR'))

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const t = () => i18n.textosDe(i18n.idiomaAtual())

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

/** O botão cujo texto (ou rótulo) é `rotulo`, com os atributos dele. */
function botao(html: string, rotulo: string): string | null {
  const botoes = html.match(/<button[^>]*>.*?<\/button>/gs) ?? []
  return botoes.find((b) => texto(b).trim() === rotulo || b.includes(`aria-label="${rotulo}"`)) ?? null
}

const STATUS: AIStatus = {
  provider: 'anthropic',
  credential: { source: 'saved', hint: 'abcd' },
  model: 'claude-sonnet',
  effort: 'medium',
  testEndpoint: false,
  destination: 'internet',
}

/** As propriedades do painel, com o estado dado; as ações não fazem nada. */
function props(estado: Partial<EstadoDoChat>, extra: Record<string, unknown> = {}): Record<string, unknown> {
  const nada = () => {}
  return {
    t: t(),
    estado: { ...ESTADO_INICIAL_DO_CHAT, historico: 'lido', ...estado },
    status: STATUS,
    erroDoStatus: null,
    configuracaoMudou: false,
    vazio: t().ia.chat.vazioServico,
    exemplo: t().ia.chat.exemploServico,
    resumoDoContexto: '2 alvos · corpo dos exemplos',
    contexto: null,
    contextoAberto: false,
    onContexto: nada,
    podeEnviar: false,
    motivo: null,
    onPedido: nada,
    onEnviar: nada,
    onCancelar: nada,
    onNovaConversa: nada,
    onLimpar: nada,
    agora: 10_000,
    ...extra,
  }
}

/** O workspace que os componentes do rascunho leem; as ações não fazem nada. */
const ws = new Proxy(
  { servicos: [], collections: [], activeCollectionId: 'c1', mockServer: null },
  { get: (o: Record<string, unknown>, k: string) => (k in o ? o[k] : () => undefined) },
)
const comWorkspace = (no: ReactNode) => createElement(WorkspaceContext.Provider, { value: ws }, no)

function desenhar(nome: string, p: Record<string, unknown>, envolver?: (no: ReactNode) => ReactNode): string {
  const no = createElement(c[nome], p)
  return renderToStaticMarkup(envolver ? envolver(no) : no)
}

function resultado(campos: Partial<MockGenerationResult> = {}): MockGenerationResult {
  return {
    mocks: [],
    state: '',
    notes: '',
    warnings: [],
    output: 'saida',
    model: 'claude-sonnet',
    usage: { inputTokens: 1200, outputTokens: 340, cacheReadTokens: 0, cacheCreationTokens: 0 },
    durationMs: 2000,
    ...campos,
  }
}

// --- os estados do painel ---

test('o chat vazio: o que pedir, a região da conversa, o campo com Enter e o envio desligado, nos três idiomas', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const ch = t().ia.chat
    const html = desenhar('PainelDoChat', props({}))
    const lido = texto(html)
    assert.ok(lido.includes(ch.vazioServico), idioma)
    // O exemplo do que pedir está só no campo, e não também no meio da tela.
    assert.ok(html.includes(`placeholder="${ch.exemplo(ch.exemploServico)}"`), idioma)
    assert.ok(!lido.includes(ch.exemploServico), idioma)
    // A conversa é um registro que se anuncia com educação.
    assert.match(html, new RegExp(`role="log"[^>]*aria-live="polite"[^>]*aria-label="${ch.mensagens}"`))
    assert.match(html, new RegExp(`<textarea[^>]*aria-label="${ch.campo}"`))
    assert.ok(lido.includes(ch.enviarDica), 'Enter envia; Shift+Enter quebra a linha')
    assert.match(botao(html, ch.enviar) ?? '', /disabled=""/)
    assert.match(botao(html, ch.limpar) ?? '', /disabled=""/, 'nada a limpar')
    assert.match(botao(html, ch.novaConversa) ?? '', /disabled=""/, 'sem conversa em curso')
    // A linha "Contexto", fechada, com o resumo e o estado para o leitor de tela.
    assert.ok(lido.includes(`${ch.contexto} 2 alvos · corpo dos exemplos`))
    assert.match(html, /aria-expanded="false"/)
    // O provedor e o modelo em uso.
    assert.ok(lido.includes('Anthropic'), idioma)
  }
})

test('o chat com o histórico do banco: pedidos, resumos, estados e o separador, sem botões de aplicar', () => {
  const ch = t().ia.chat
  const entradas: EntradaDoChat[] = [
    {
      id: 'a',
      at: '2026-12-20T10:00:00Z',
      prompt: 'um CRUD de pedidos',
      status: 'ok',
      targets: 2,
      fresh: true,
      notes: 'Usei <b>memória</b>.',
      warnings: ['a rota já tem mock'],
      model: 'claude-sonnet',
      durationMs: 1500,
      changes: [
        { path: 'server.js', kind: 'new' },
        { path: 'velho.js', kind: 'removed' },
      ],
      applied: true,
    },
    { id: 'b', at: '2026-12-20T10:05:00Z', prompt: 'devolva 422', status: 'ok', console: true, discarded: true },
    { id: 'c', at: '2026-12-20T10:06:00Z', prompt: 'outra ideia', status: 'ok', fresh: true, changes: [{ path: 'server.js', kind: 'changed' }] },
    { id: 'd', at: '2026-12-20T10:07:00Z', prompt: 'pare', status: 'cancelled' },
  ]
  const html = desenhar('PainelDoChat', props({ entradas, conversa: null }))
  const lido = texto(html)
  assert.ok(lido.includes('um CRUD de pedidos'))
  assert.ok(lido.includes(`${ch.alvos(2)}`), 'o que foi junto com o pedido')
  assert.ok(lido.includes(ch.console))
  assert.ok(!html.includes('<b>'), 'as notas do modelo são texto')
  assert.ok(lido.includes('Usei <b>memória</b>.'))
  assert.match(html, new RegExp(`<details[^>]*><summary[^>]*>${t().ia.geracao.avisosContagem(1)}</summary>`), 'numa resposta antiga, os avisos vêm recolhidos')
  assert.ok(lido.includes('A rota já tem mock.'))
  assert.ok(lido.includes(`server.js ${ch.mudancas.new}`))
  assert.ok(lido.includes(`velho.js ${ch.mudancas.removed}`))
  assert.ok(lido.includes(ch.situacoes.aplicada))
  assert.ok(lido.includes(ch.situacoes.descartada))
  assert.ok(lido.includes(ch.situacoes.naoAplicada))
  assert.ok(lido.includes(ch.soResumo), 'a não aplicada diz por que não se aplica mais')
  assert.ok(lido.includes(ch.cancelada))
  // Um separador só: o da segunda conversa (a primeira não tem).
  assert.equal((html.match(/role="separator"/g) ?? []).length, 1)
  // Nada de aplicar uma resposta antiga.
  for (const rotulo of [t().ia.servico.criar, t().ia.servico.atualizar, ch.criarMock, ch.atualizarMock]) {
    assert.equal(botao(html, rotulo), null, rotulo)
  }
  assert.equal(lido.includes(ch.vazioServico), false, 'não está vazio')
  assert.doesNotMatch(botao(html, ch.limpar) ?? '', /disabled=""/, 'há o que limpar')
})

test('sem alvo, a frase do motivo abre o Contexto; com ele aberto, ou por outro motivo, é só texto', () => {
  const ch = t().ia.chat
  const comMotivo = (extra: Record<string, unknown>) =>
    desenhar('PainelDoChat', props({ pedido: 'um servidor' }, { motivo: ch.faltaAlvo, faltaAlvo: true, ...extra }))
  const fechado = comMotivo({})
  assert.ok(botao(fechado, ch.faltaAlvo))
  // A frase continua sendo a descrição do campo.
  assert.match(fechado, /<textarea[^>]*aria-describedby="ia-chat-dica"/)
  assert.match(fechado, /<p id="ia-chat-dica"[^>]*><button/)
  const aberto = comMotivo({ contextoAberto: true })
  assert.equal(botao(aberto, ch.faltaAlvo), null)
  assert.ok(texto(aberto).includes(ch.faltaAlvo))
  assert.equal(botao(comMotivo({ faltaAlvo: false }), ch.faltaAlvo), null)
})

test('o chat gerando: o pedido em curso, a etapa, o tempo e o Cancelar; o envio fica desligado', () => {
  const g = t().ia.geracao
  const html = desenhar(
    'PainelDoChat',
    props({
      geracao: { ...ESTADO_INICIAL_DA_GERACAO, fase: 'gerando', etapa: 'writing', inicio: 3_000, caracteres: 1500 },
      emCurso: { prompt: 'faça um servidor', targets: 1, console: false, fresh: true },
      pedido: 'próximo',
      conversa: 'x',
    }),
  )
  const lido = texto(html)
  assert.ok(lido.includes('faça um servidor'))
  assert.ok(lido.includes(g.etapas.writing))
  assert.ok(lido.includes(g.decorrido(7)), 'o tempo pelo relógio dado')
  assert.ok(botao(html, t().comum.acoes.cancelar))
  assert.match(botao(html, t().ia.chat.novaConversa) ?? '', /disabled=""/, 'nada de recomeçar no meio')
  assert.match(botao(html, t().ia.chat.limpar) ?? '', /disabled=""/)
  // A etapa vai para a linha de situação, fora do registro da conversa.
  assert.match(html, new RegExp(`role="status"[^>]*>${g.etapas.writing}<`))
})

test('o chat com erro: a mensagem e as saídas pelo tipo (tentar de novo, abrir a aba IA, ajustar)', () => {
  const g = t().ia.geracao
  const entrada: EntradaDoChat = { id: 'e', at: '2026-12-21T10:00:00Z', prompt: 'gere', status: 'error', error: 'muitas chamadas' }
  const estado = { entradas: [entrada], geracao: { ...ESTADO_INICIAL_DA_GERACAO, fase: 'falhou' as const, erro: { mensagem: 'muitas chamadas', kind: 'rate' } } }
  const acoes = (kind: string) => ({ kind, onTentarDeNovo: () => {}, onAjustar: () => {} })
  let html = desenhar('PainelDoChat', props(estado, { acoesDoErro: acoes('rate') }))
  assert.match(html, /role="alert"/)
  assert.ok(texto(html).includes(g.falhou))
  assert.ok(texto(html).includes('Muitas chamadas.'), 'a mensagem do servidor vira frase')
  assert.ok(botao(html, t().comum.acoes.tentarDeNovo))
  assert.ok(botao(html, g.ajustarPedido))
  html = desenhar('PainelDoChat', props(estado, { acoesDoErro: acoes('auth') }))
  assert.ok(texto(html).includes(g.abrirAbaIA))
  assert.equal(botao(html, t().comum.acoes.tentarDeNovo), null)
  // Uma falha que veio do banco (sem `acoesDoErro`) só mostra a mensagem.
  html = desenhar('PainelDoChat', props({ entradas: [entrada] }))
  assert.equal(botao(html, g.ajustarPedido), null)
})

test('o chat com a resposta pendente de um serviço novo: os arquivos, as notas e "Criar serviço"', () => {
  const s = t().ia.servico
  const r = resultado({
    notes: 'Servidor em Node.',
    service: {
      serviceId: '',
      preset: 'node',
      name: 'loja',
      files: [
        { path: 'server.js', content: 'console.log("<script>")' },
        { path: 'package.json', content: '{}' },
      ],
      remove: [],
    },
  })
  const entrada: EntradaDoChat = { id: 'p1', at: '2026-12-21T10:00:00Z', prompt: 'um servidor', status: 'ok' }
  const pendente = desenhar(
    'RascunhoDoServico',
    {
      t: t(),
      collectionId: 'c1',
      resultado: r,
      gerado: r.service,
      predefinicoes: [{ id: 'node', name: 'Node.js', image: 'node:lts', imageSizeMB: 50 }],
      ocupados: ocupadosDe([]),
      alvos: ['r1'],
      gravado: null,
      onGravado: () => {},
      onDescartar: () => {},
      onCorrigir: () => {},
      noChat: true,
    },
    comWorkspace,
  )
  // O rascunho do chat não tem "Ajustar" (o ajuste é o campo), e os botões
  // grudam no pé da conversa: "Criar serviço" está à vista desde a chegada.
  assert.equal(botao(pendente, t().ia.geracao.ajustar), null)
  assert.match(pendente, /<div class="[^"]*sticky bottom-0[^"]*">(?:(?!<\/div>).)*Criar serviço/s)
  assert.ok(pendente.includes('@xl:grid-cols-'), 'lado a lado pela largura da área, e não da janela')
  const html = renderToStaticMarkup(
    comWorkspace(
      createElement(c.PainelDoChat, props({ entradas: [entrada], pendente: { entradaId: 'p1', resultado: r, alvos: ['r1'], local: false } }, {
        // O conteúdo pendente é o próprio rascunho, desenhado dentro da bolha.
        pendente: createElement(c.RascunhoDoServico, {
          t: t(),
          collectionId: 'c1',
          resultado: r,
          gerado: r.service,
          predefinicoes: null,
          ocupados: null,
          alvos: ['r1'],
          gravado: null,
          onGravado: () => {},
          onDescartar: () => {},
          onCorrigir: () => {},
          noChat: true,
        }),
      })),
    ),
  )
  const lido = texto(html)
  assert.ok(lido.includes('server.js'))
  assert.ok(lido.includes('Servidor em Node.'))
  assert.ok(!html.includes('<script>'), 'o arquivo gerado é texto')
  assert.ok(botao(html, s.criar))
  assert.ok(botao(html, t().ia.geracao.descartar))
  assert.equal(lido.includes(t().ia.chat.situacoes.naoAplicada), false, 'a pendente não tem selo')
})

test('o chat com a resposta pendente de um mock: o refino com as diferenças, o erro e "Atualizar mock"', () => {
  const ch = t().ia.chat
  const g = t().ia.geracao
  const salvo = mockCompleto({
    id: 'm1',
    collectionId: 'c1',
    name: 'Pedidos',
    method: 'GET',
    path: '/pedidos',
    kind: 'code',
    code: 'function handle() {\n  return { status: 200 }\n}',
    enabled: true,
  })
  const r = resultado({
    notes: 'Agora com 404.',
    mocks: [
      {
        target: 'm1',
        method: 'GET',
        path: '/pedidos',
        name: 'Pedidos',
        code: 'function handle() {\n  return { status: 404 }\n}',
        replaces: 'm1',
        error: null,
      },
    ],
  })
  const html = desenhar('MockPendente', {
    t: t(),
    resultado: r,
    existentes: [salvo],
    seedAtual: '',
    local: false,
    gravando: false,
    desligado: false,
    onAplicar: () => {},
    onDescartar: () => {},
  })
  const lido = texto(html)
  assert.ok(botao(html, ch.atualizarMock))
  assert.ok(botao(html, g.descartar))
  assert.ok(lido.includes(t().ia.servico.verDiferencas), 'o ajuste mostra as diferenças para o salvo')
  assert.ok(lido.includes('status: 404'))
  assert.ok(lido.includes('Agora com 404.'))

  // Um mock novo com erro de sintaxe: o erro aparece, e não há o que gravar.
  const comErro = desenhar('MockPendente', {
    t: t(),
    resultado: resultado({
      mocks: [{ target: 'r1', method: 'POST', path: '/x', name: '', code: 'function (', replaces: '', error: { message: 'Unexpected', line: 1, column: 10 } }],
    }),
    existentes: [],
    seedAtual: '',
    local: false,
    gravando: false,
    desligado: false,
    onAplicar: () => {},
    onDescartar: () => {},
  })
  assert.ok(texto(comErro).includes(`${g.erroDeSintaxe} — ${g.naPosicao(1, 10)}`))
  assert.match(botao(comErro, g.aplicar(0, 0)) ?? botao(comErro, ch.criarMock) ?? '', /disabled=""/)
})

test('a resposta que troca um mock já existente na rota diz que o código dele será trocado, e se ele continua desligado', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const g = t().ia.geracao
    const desenho = (enabled: boolean) => {
      const naRota = mockCompleto({ id: 'm1', collectionId: 'c1', name: 'lista', method: 'GET', path: '/produtos', kind: 'code', code: 'antes', enabled })
      return desenhar('MockPendente', {
        t: t(),
        resultado: resultado({ mocks: [{ target: 'r1', method: 'GET', path: '/produtos', name: 'novo', code: 'depois', replaces: '', error: null }] }),
        existentes: [naRota],
        seedAtual: '',
        local: false,
        gravando: false,
        desligado: false,
        onAplicar: () => {},
        onDescartar: () => {},
      })
    }
    const ligado = desenho(true)
    assert.ok(texto(ligado).includes(`${t().ia.chat.recebeOCodigo('lista')} ${g.substituirDica}`), idioma)
    assert.ok(botao(ligado, t().ia.chat.atualizarMock), idioma)
    assert.match(ligado, /sticky bottom-0/, `${idioma}: os botões ficam à vista`)
    assert.ok(texto(desenho(false)).includes(`${t().ia.chat.recebeOCodigo('lista')} ${g.substituirDesligado}`), idioma)
  }
})

test('com Contexto aberto, uma conversa mantém altura para se ver; vazia, cede o espaço', () => {
  const altura = (estado: Partial<EstadoDoChat>) =>
    desenhar('PainelDoChat', props(estado, { contextoAberto: true })).match(/class="[^"]*flex-1 overflow-y-auto[^"]*"/)?.[0] ?? ''
  assert.match(altura({ entradas: [{ id: 'e', at: '2026-12-21T10:00:00Z', prompt: 'x', status: 'ok' }] }), /min-h-\[clamp\(/)
  assert.match(altura({}), /min-h-0/)
})

test('o chat relê o provedor e o modelo quando a configuração da IA muda, sem avisar quem a mudou', async () => {
  const fetchOriginal = globalThis.fetch
  let modelo = ''
  const lidos: string[] = []
  globalThis.fetch = (async (_url: RequestInfo | URL, init: RequestInit = {}) => {
    if ((init.method ?? 'GET') === 'GET') lidos.push(modelo)
    return new Response(JSON.stringify({ ...STATUS, model: modelo }), { headers: { 'Content-Type': 'application/json' } })
  }) as typeof fetch
  const esperar = () => new Promise((r) => setTimeout(r, 20))
  const { useStatusDaIA } = await vite.ssrLoadModule('/src/hooks/use-geracao.ts')
  const { apiIA } = await vite.ssrLoadModule('/src/lib/api-ia.ts')
  type Lido = { status: AIStatus | null; mudou: boolean }
  const h = montar((p: { ligado: boolean }) => useStatusDaIA(t(), p.ligado) as Lido)
  const desenhado = async (ligado: boolean) => {
    h.desenhar({ ligado })
    h.efeitos()
    await esperar()
    return h.desenhar({ ligado }) as Lido
  }
  try {
    assert.equal((await desenhado(true)).status?.model, '')
    modelo = 'claude-sonnet'
    await apiIA.update({ model: modelo })
    const depois = await desenhado(true)
    assert.equal(depois.status?.model, 'claude-sonnet')
    assert.equal(depois.mudou, false, 'o aviso é só para a mudança que a pessoa não fez aqui')
    assert.deepEqual(lidos, ['', 'claude-sonnet'])
    // Fechado (o diálogo), nem lê nem acompanha.
    await desenhado(false)
    await apiIA.deleteKey()
    await desenhado(false)
    assert.equal(lidos.length, 2)
  } finally {
    h.desmontar()
    globalThis.fetch = fetchOriginal
  }
})

test('a resposta pendente de um mock diz que chaves acrescenta ao estado inicial, e só quando acrescenta', () => {
  const pendente = (state: string, seedAtual: string) =>
    texto(
      desenhar('MockPendente', {
        t: t(),
        resultado: resultado({ state, mocks: [{ target: 'r1', method: 'POST', path: '/x', name: '', code: 'x', replaces: '', error: null }] }),
        existentes: [],
        seedAtual,
        local: false,
        gravando: false,
        desligado: false,
        onAplicar: () => {},
        onDescartar: () => {},
      }),
    )
  const ch = i18n.textosDe('pt-BR').ia.chat
  assert.ok(pendente('{"usuarios":[],"produtos":[]}', '{"produtos":[1]}').includes(ch.estadoEntra('usuarios')))
  const comeco = ch.estadoEntra('').slice(0, 12)
  assert.ok(!pendente('{"produtos":[]}', '{"produtos":[1]}').includes(comeco))
  assert.ok(!pendente('', '').includes(comeco))
})

// --- a aba IA do painel do serviço ---

function servico(campos: Partial<MockService> = {}): MockService {
  return {
    ...servicoCompleto({ ...servicoVazio('c1') }),
    id: 'svc1',
    name: 'node-1',
    preset: 'node',
    mode: 'preset',
    image: 'node:lts-alpine',
    command: ['node', 'server.js'],
    files: [{ path: 'server.js', content: 'x' }],
    approved: true,
    enabled: true,
    ...campos,
  }
}

test('a aba IA do serviço: ligada no modo predefinição; desligada, com o motivo, na imagem pronta e no Dockerfile', () => {
  const ch = t().ia.chat
  const wsDoPainel = { servicos: [], atualizarStatusDoServico: () => {}, servicoSumiu: async () => {}, setServiceTab: () => {} }
  const gatilhoDaIA = (arvore: unknown) =>
    achar(arvore, (e) => (e.type as { name?: string }).name === 'TabsTrigger' && e.props.value === 'ia', 'o gatilho IA')
  const painel = (mode: MockService['mode'], painelDaAba: 'ia' | 'config' = 'ia') => {
    const h = montar(ServiceSidePanel, new Map([[WorkspaceContext, wsDoPainel]]))
    const arvore = h.desenhar({ tab: { ...abaDoServico(servico({ mode })), painel: painelDaAba } })
    h.desmontar()
    return arvore
  }

  const pronta = painel('image')
  assert.equal(gatilhoDaIA(pronta).props.disabled, true)
  const dica = elementos(pronta).find((e) => e.props.title === ch.abaSoPredefinicao)
  assert.ok(dica, 'o motivo na dica')
  // Com o painel IA guardado na aba, abre a Configuração: o chat não se monta.
  assert.equal(achar(pronta, (e) => typeof e.props.onValueChange === 'function').props.value, 'config')
  assert.equal(elementos(pronta).some((e) => (e.type as { name?: string }).name === 'ChatDoServico'), false)

  assert.equal(gatilhoDaIA(painel('dockerfile')).props.disabled, true)

  const preset = painel('preset')
  assert.equal(gatilhoDaIA(preset).props.disabled, false)
  assert.equal(achar(preset, (e) => typeof e.props.onValueChange === 'function').props.value, 'ia')
  assert.ok(elementos(preset).some((e) => (e.type as { name?: string }).name === 'ChatDoServico'), 'o chat no painel IA')
})

// --- as entradas: o cabeçalho e o cartão levam ao chat, e não ao diálogo ---

/** Um workspace que anota as ações chamadas; o resto não faz nada. */
function workspaceQueAnota(campos: Record<string, unknown> = {}) {
  const chamadas: unknown[][] = []
  const base: Record<string, unknown> = {
    servicos: [],
    collections: [{ id: 'c1', name: 'Loja' }],
    activeCollectionId: 'c1',
    servicosDaColecao: 'c1',
    mockServer: { collectionId: 'c1', running: true, url: 'http://127.0.0.1:9', seed: '' },
    ...campos,
  }
  const ws = new Proxy(base, {
    get: (o, k: string) => (k in o ? o[k] : (...args: unknown[]) => void chamadas.push([k, ...args])),
  })
  return { ws, chamadas }
}

test('o cabeçalho: "Ajustar com IA" leva ao painel IA com o foco; "Corrigir com IA" liga o console e escreve o pedido', () => {
  const cab = t().servicos.cabecalho
  const recebidos: unknown[] = []
  const parar = canal.aoPedirGeracao((p) => recebidos.push(p))
  try {
    const aba = abaDoServico(servico())
    const { ws, chamadas } = workspaceQueAnota()
    const h = montar(ServiceHeader, new Map([[WorkspaceContext, ws]]))
    let arvore = h.desenhar({ tab: aba, status: { serviceId: 'svc1', state: 'running', since: '' }, preset: null })
    ;(comTexto(arvore, cab.ajustarComIA).props.onClick as () => void)()
    assert.deepEqual(chamadas.filter(([k]) => k === 'setServiceTab'), [['setServiceTab', 'servico:svc1', { painel: 'ia' }]])
    let e = armazem.ler('servico:svc1')
    assert.equal(e.focoPedido, true)
    assert.equal(e.pedido, '', 'ajustar não escreve nada')
    assert.equal(e.consoleEscolhido, null)

    // O serviço falhou: "Corrigir com IA", com o console e o pedido de correção.
    arvore = h.desenhar({ tab: aba, status: { serviceId: 'svc1', state: 'failed', since: '' }, preset: null })
    ;(comTexto(arvore, cab.corrigirComIA).props.onClick as () => void)()
    e = armazem.ler('servico:svc1')
    assert.equal(e.pedido, t().ia.servico.pedidoCorrigir)
    assert.equal(e.consoleEscolhido, true)
    assert.deepEqual(recebidos, [], 'o diálogo não abre')
    h.desmontar()
  } finally {
    parar()
    armazem.esquecer('servico:svc1')
  }
})

test('o cartão "Gerar com IA" põe o chat no lugar dos cartões, sem abrir o diálogo', async () => {
  const fetchOriginal = globalThis.fetch
  globalThis.fetch = (async (entrada: RequestInfo | URL) => {
    const caminho = String(entrada).replace(/^.*\/api/, '').replace(/\?.*$/, '')
    const corpo = caminho === '/services/presets' ? [{ id: 'node', name: 'Node.js', image: 'node:lts', imageSizeMB: 50 }] : []
    return new Response(JSON.stringify(corpo), { status: 200, headers: { 'Content-Type': 'application/json' } })
  }) as typeof fetch
  const recebidos: unknown[] = []
  const parar = canal.aoPedirGeracao((p) => recebidos.push(p))
  try {
    const { ws, chamadas } = workspaceQueAnota()
    const tab = { kind: 'service', id: 'servico:novo:7', draft: servicoVazio('c1'), saved: null, arquivo: null, painel: 'config', escolhendo: true }
    const h = montar(ServicePresets, new Map([[WorkspaceContext, ws]]))
    h.desenhar({ tab })
    h.efeitos()
    await new Promise((r) => setTimeout(r, 30))
    const arvore = h.desenhar({ tab })
    const cartao = achar(arvore, (e) => e.props.titulo === t().ia.servico.cartao, 'o cartão Gerar com IA')
    ;(cartao.props.onEscolher as () => void)()
    assert.deepEqual(chamadas.filter(([k]) => k === 'setServiceTab'), [['setServiceTab', 'servico:novo:7', { comIA: true }]])
    assert.equal(armazem.ler('servico:novo:7').focoPedido, true)
    assert.deepEqual(recebidos, [])
    h.desmontar()

    // Com o chat escolhido, a área da aba nova é dele; sem, dos cartões.
    const nome = (arvore: unknown) => (arvore as { type: { name?: string } }).type.name
    const area = montar(ServiceMainPanel, new Map([[WorkspaceContext, ws]]))
    assert.equal(nome(area.desenhar({ tab: { ...tab, comIA: true } })), 'NovoServicoComIA')
    assert.equal(nome(area.desenhar({ tab })), 'ServicePresets')
    area.desmontar()
  } finally {
    parar()
    globalThis.fetch = fetchOriginal
    armazem.esquecer('servico:novo:7')
  }
})
