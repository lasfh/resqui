// Telas da IA e do mock com código desenhadas via Vite e `react-dom/server`
// (sem DOM nem efeitos; diálogos são desenhados pelas partes exportadas).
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
import type { GeneratedMock, MockGenerationResult, MockTryResult } from '../../src/lib/ia-types.ts'
import { comTexto, elementos, montar } from '../lib/raso.ts'

const WEB = fileURLToPath(new URL('../..', import.meta.url))

// O tema lê o localStorage ao carregar; um armazenamento em memória basta.
const memoria = new Map<string, string>()
const armazenamento = {
  getItem: (k: string) => memoria.get(k) ?? null,
  setItem: (k: string, v: string) => void memoria.set(k, String(v)),
  removeItem: (k: string) => void memoria.delete(k),
}
if (!('localStorage' in globalThis)) {
  Object.defineProperty(globalThis, 'localStorage', { value: armazenamento, configurable: true })
}

const cache = mkdtempSync(join(tmpdir(), 'resqui-ia-vite-'))
let vite: ViteDevServer
let i18n: typeof I18n
// O `ssrLoadModule` não tem tipos: cada componente é desenhado com as
// propriedades que o teste monta, e o tsc confere os módulos pela aplicação.
let c: Record<string, ComponentType<Record<string, unknown>>>
let WorkspaceContext: Context<unknown>
let acoesDaRequisicao: (somenteLeitura: boolean, comGeracaoDeMock: boolean) => string[]
let situacaoDoTeste: (t: unknown, resultado: MockTryResult, roteiro?: unknown) => string
let TabsContext: Context<unknown>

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
  const ai = await vite.ssrLoadModule('/src/components/settings/ai-settings.tsx')
  const geracao = await vite.ssrLoadModule('/src/components/mock-generate-dialog.tsx')
  const teste = await vite.ssrLoadModule('/src/components/mock-try-panel.tsx')
  const referencia = await vite.ssrLoadModule('/src/components/mock-handler-reference.tsx')
  const lista = await vite.ssrLoadModule('/src/components/mock-list.tsx')
  const estado = await vite.ssrLoadModule('/src/components/settings/mock-state-settings.tsx')
  const ws = await vite.ssrLoadModule('/src/hooks/use-workspace.tsx')
  const arvore = await vite.ssrLoadModule('/src/lib/tree.ts')
  acoesDaRequisicao = arvore.acoesDaRequisicao
  situacaoDoTeste = (await vite.ssrLoadModule('/src/lib/mock-codigo.ts')).situacaoDoTeste
  WorkspaceContext = ws.WorkspaceContext
  TabsContext = ws.TabsContext
  c = {
    AISettings: ai.AISettings,
    FonteDaCredencial: ai.FonteDaCredencial,
    ModeloEmUso: geracao.ModeloEmUso,
    Alvos: geracao.Alvos,
    EscolhaFixa: geracao.EscolhaFixa,
    ContextoRecolhido: geracao.ContextoRecolhido,
    OpcoesDeContexto: geracao.OpcoesDeContexto,
    SeletorDeLinguagem: geracao.SeletorDeLinguagem,
    PreviaDoEnvio: geracao.PreviaDoEnvio,
    Progresso: geracao.Progresso,
    Rascunho: geracao.Rascunho,
    ConflitoDaRota: geracao.ConflitoDaRota,
    AvisoDeOutraColecao: geracao.AvisoDeOutraColecao,
    EstadoAtual: estado.EstadoAtual,
    MockTryPanel: teste.MockTryPanel,
    ResultadoDoTeste: teste.ResultadoDoTeste,
    ReferenciaDoManipulador: referencia.ReferenciaDoManipulador,
    MockList: lista.MockList,
    MockStateSettings: estado.MockStateSettings,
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

// --- aba IA ---

test('a aba IA: campo da chave só de escrita e o texto do que sai da máquina, nos três idiomas', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const html = desenhar('AISettings')
    const campo = html.match(/<input[^>]*id="ia-chave"[^>]*>/)?.[0] ?? ''
    assert.match(campo, /type="password"/, idioma)
    assert.match(campo, /autoComplete="off"|autocomplete="off"/, idioma)
    assert.match(campo, /value=""/, `${idioma}: o campo nasce vazio`)
    const lido = texto(html)
    const l = t().ia.aba
    for (const frase of [l.privacidadeQuando('Anthropic'), l.privacidadeOQue, l.privacidadeLimpeza, l.privacidadeHistorico, l.privacidadeCusto, l.privacidadeChave, l.carregando]) {
      assert.ok(lido.includes(frase), `${idioma}: falta "${frase}"`)
    }
  }
})

test('de onde vem a credencial: salva (com e sem final), ambiente, perfil e nenhuma', () => {
  const caso = (credencial: Record<string, unknown>) => texto(desenhar('FonteDaCredencial', { t: t(), credencial }))
  assert.ok(caso({ source: 'saved', hint: '…abcd' }).includes('Chave salva, terminada em …abcd.'))
  assert.ok(!caso({ source: 'saved', hint: '…' }).includes('terminada'), 'chave curta não mostra o final')
  assert.ok(caso({ source: 'env-api-key' }).includes('ANTHROPIC_API_KEY'))
  assert.ok(caso({ source: 'env-auth-token' }).includes('ANTHROPIC_AUTH_TOKEN'))
  assert.ok(caso({ source: 'profile', profile: 'trabalho' }).includes('Login do ant, perfil “trabalho”.'))
  assert.ok(caso({ source: 'profile' }).includes('perfil “default”'))
  const nenhuma = caso({ source: 'none', detail: 'nenhuma variável nem perfil encontrado' })
  // O motivo do servidor (minúsculo, sem ponto) sai como a frase, e só ela: a
  // da tela diria o mesmo começo.
  assert.ok(nenhuma.includes('Nenhuma variável nem perfil encontrado.'))
  assert.ok(!nenhuma.includes('Nenhuma credencial da Anthropic.'))
  assert.ok(caso({ source: 'none' }).includes('Nenhuma credencial da Anthropic.'), 'sem motivo, a frase da tela')
  assert.ok(nenhuma.includes('ant auth login'), 'primeiro o login do ant')
  assert.ok(nenhuma.indexOf('ant auth login') < nenhuma.indexOf('uma chave'), 'depois a chave')
})

// --- geração: partes do diálogo ---

test('sem credencial, o diálogo diz e leva a Configurações › IA, sem repetir o motivo do servidor; com ela, mostra o modelo e o esforço', () => {
  const sem = texto(
    desenhar('ModeloEmUso', {
      t: t(),
      status: { credential: { source: 'none', detail: 'motivo do servidor' }, model: 'm', effort: 'low', testEndpoint: false },
      erro: null,
      onAbrirAbaIA: () => {},
    }),
  )
  assert.ok(sem.includes(t().ia.geracao.semCredencialDe('Anthropic')))
  // O motivo do servidor fica em Configurações › IA, aonde o botão leva.
  assert.ok(!/motivo do servidor/i.test(sem), sem)
  assert.ok(sem.includes(t().ia.geracao.abrirAbaIA))

  i18n.definirIdioma('en')
  const com = texto(
    desenhar('ModeloEmUso', {
      t: t(),
      status: { credential: { source: 'saved', hint: '…abcd' }, model: 'claude-opus-5-5', effort: 'medium', testEndpoint: true },
      erro: null,
      onAbrirAbaIA: () => {},
    }),
  )
  assert.ok(com.includes('claude-opus-5-5 · medium effort'))
  assert.ok(com.includes(t().ia.aba.endpointDeTeste('Anthropic', 'RESQUI_ANTHROPIC_BASE_URL')), 'o servidor de teste é avisado')
})

const requisicoes = Array.from({ length: 22 }, (_, i) => ({
  id: `r${i}`,
  name: `req${i}`,
  method: 'GET',
  pasta: i % 2 ? 'Loja/' : '',
  caminho: `req${i}`,
}))

test('alvos: no teto de 20, as caixas que faltam ficam desligadas; a rota sem requisição é dita', () => {
  const escolha = {
    requestIds: requisicoes.slice(0, 20).map((r) => r.id),
    mockIds: [],
    includeExampleBodies: true,
    includeRequestBodies: false,
  }
  const html = desenhar('Alvos', {
    t: t(),
    escolha,
    onEscolha: () => {},
    requisicoes,
    mocks: [],
    rota: null,
  })
  assert.ok(texto(html).includes('20 de 20'))
  const caixa = (id: string) => html.match(new RegExp(`<input[^>]*id="[^"]*ia-req-${id}"[^>]*>`))?.[0] ?? ''
  assert.match(caixa('r0'), /checked=""/)
  assert.doesNotMatch(caixa('r0'), /disabled/)
  assert.match(caixa('r21'), /disabled=""/, 'a 21ª não se marca')
  assert.ok(texto(html).includes(t().ia.geracao.semMocksComCodigo))

  const semRota = desenhar('Alvos', {
    t: t(),
    escolha,
    onEscolha: () => {},
    requisicoes,
    mocks: [],
    rota: { procurando: false, achou: false, texto: 'GET /x/{{id}}' },
  })
  assert.ok(texto(semRota).includes(t().ia.geracao.rotaSemRequisicao('GET /x/{{id}}')))
})

test('no ajuste, uma linha no lugar dos controles: quantos alvos vão e como trocá-los, sem caixa nenhuma', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const html = desenhar('EscolhaFixa', { t: t(), total: 2 })
    const lido = texto(html).trim()
    assert.equal(lido.replace(/ +/g, ' '), `${t().ia.chat.alvos(2)} · ${t().ia.geracao.alvosFixos}`, idioma)
    assert.ok(!/<input|<select|<button|<fieldset/.test(html), idioma)
    // Num serviço novo, a linguagem também ficou fixa: a linha diz qual é.
    const doServico = texto(desenhar('EscolhaFixa', { t: t(), total: 2, linguagem: 'Node.js' })).trim()
    assert.equal(doServico.replace(/ +/g, ' '), `${t().ia.chat.alvos(2)} · Node.js · ${t().ia.servico.alvosFixos}`, idioma)
    // Um serviço salvo ajustado sem nenhuma requisição: o que vai são os arquivos dele.
    assert.ok(texto(desenhar('EscolhaFixa', { t: t(), total: 0 })).includes(t().ia.chat.arquivosAtuais), idioma)
  }
})

test('o contexto do diálogo vem recolhido, com o resumo do que vai, e as três opções dentro', () => {
  const escolha = { requestIds: ['r1'], mockIds: [], includeExampleBodies: true, includeRequestBodies: false, includeLastResponses: true }
  const desenho = (campos: Record<string, unknown> = {}) =>
    desenhar('ContextoRecolhido', { t: t(), escolha: { ...escolha, ...campos }, onEscolha: () => {} })
  const resumo = (html: string) => texto(html.match(/<summary[^>]*>(.*?)<\/summary>/s)?.[1] ?? '').trim()
  const html = desenho()
  assert.match(html, /^<details(?![^>]* open)/, 'fechado de início')
  const c = t().ia.chat
  assert.ok(resumo(html).includes(t().ia.geracao.contexto))
  assert.ok(resumo(html).endsWith(`${c.corposDosExemplos} · ${c.ultimasRespostas}`), resumo(html))
  assert.equal((html.match(/type="checkbox"/g) ?? []).length, 3)
  // O resumo muda com as caixas.
  assert.ok(resumo(desenho({ includeExampleBodies: false, includeRequestBodies: true })).endsWith(c.corposDasRequisicoes))
})

test('a dica da linguagem só aparece com Automática; carregando, a linha diz que carrega', () => {
  const s = t().ia.servico
  const predefinicoes = [{ id: 'node', name: 'Node.js', image: 'node:lts', imageSizeMB: 50 }]
  const desenho = (campos: Record<string, unknown>) =>
    texto(desenhar('SeletorDeLinguagem', { t: t(), predefinicoes, preset: '', onPreset: () => {}, ...campos }))
  assert.ok(desenho({}).includes(s.linguagemDica))
  assert.ok(!desenho({ preset: 'node' }).includes(s.linguagemDica))
  assert.ok(desenho({ preset: 'node', predefinicoes: null }).includes(s.lendoPredefinicoes))
})

test('alvos: a caixa "Selecionar todos" no topo das requisições, com rótulo e estado misto', () => {
  const props = (requestIds: string[], extra: Record<string, unknown> = {}) => ({
    t: t(),
    escolha: { requestIds, mockIds: [], includeExampleBodies: true, includeRequestBodies: false },
    onEscolha: () => {},
    requisicoes,
    mocks: [],
    rota: null,
    servico: true,
    ...extra,
  })
  const caixa = (html: string) => html.match(/<input[^>]*id="[^"]*ia-alvos-todos"[^>]*>/)?.[0] ?? ''

  const nada = desenhar('Alvos', props([]))
  assert.ok(caixa(nada), 'presente com requisições')
  assert.match(nada, /<label[^>]*for="[^"]*ia-alvos-todos"[^>]*>Selecionar todos<\/label>/)
  assert.doesNotMatch(caixa(nada), /checked=""/)
  assert.match(caixa(nada), /aria-checked="false"/)
  assert.doesNotMatch(caixa(nada), /disabled/)
  // Num serviço novo, nada vem marcado: nenhuma requisição com checked.
  assert.doesNotMatch(nada, /id="[^"]*ia-req-[^"]*"[^>]*checked=""|checked=""[^>]*id="[^"]*ia-req-/)
  // A caixa vem antes da lista.
  assert.ok(nada.indexOf('ia-alvos-todos') < nada.indexOf('ia-req-r0'))

  const uma = caixa(desenhar('Alvos', props(['r3'])))
  assert.match(uma, /aria-checked="mixed"/)
  assert.doesNotMatch(uma, /checked=""/)

  const noTeto = caixa(desenhar('Alvos', props(requisicoes.slice(0, 20).map((r) => r.id))))
  assert.match(noTeto, /checked=""/)
  assert.match(noTeto, /aria-checked="true"/)

  // Sem requisições, a caixa não aparece.
  assert.equal(caixa(desenhar('Alvos', props([], { requisicoes: [] }))), '')

  // Sem requisição marcada e o teto cheio de mocks, o clique não faria nada: desligada.
  const mocks = Array.from({ length: 20 }, (_, i) => ({ id: `m${i}`, method: 'GET', path: `/m${i}`, name: `m${i}` }))
  const soMocks = desenhar('Alvos', {
    ...props([], { servico: false, mocks }),
    escolha: { requestIds: [], mockIds: mocks.map((m) => m.id), includeExampleBodies: true, includeRequestBodies: false },
  })
  assert.match(caixa(soMocks), /disabled=""/)

  // O rótulo nos outros idiomas.
  for (const [idioma, rotulo] of [['en', 'Select all'], ['es', 'Seleccionar todos']] as const) {
    i18n.definirIdioma(idioma)
    assert.ok(texto(desenhar('Alvos', props([]))).includes(rotulo), idioma)
  }
})

test('o que será enviado: vazio antes do pedido; depois, o tamanho, os avisos e o bloco como texto', () => {
  const vazio = texto(desenhar('PreviaDoEnvio', { t: t(), previa: { ligada: false, carregando: false, previa: null, erro: null } }))
  assert.ok(vazio.includes(t().ia.geracao.previaVazia))
  // Com alvo já escolhido (ou num serviço salvo), só falta o pedido.
  const semPedido = texto(
    desenhar('PreviaDoEnvio', { t: t(), previa: { ligada: false, carregando: false, previa: null, erro: null }, alvosBastam: true }),
  )
  assert.ok(semPedido.includes(t().ia.geracao.previaSemPedido))
  assert.ok(!semPedido.includes(t().ia.geracao.previaVazia))

  const html = desenhar('PreviaDoEnvio', {
    t: t(),
    previa: {
      ligada: true,
      carregando: false,
      erro: null,
      previa: {
        context: '<coleção>\n<b>descrição de terceiros</b>\n</coleção>',
        bytes: 1229,
        targets: [],
        warnings: ['A requisição "x" não tem exemplo de resposta.'],
      },
    },
  })
  assert.ok(texto(html).includes(t().ia.geracao.oQueSeraEnviadoDica('1,2 KB')))
  assert.ok(texto(html).includes('A requisição "x" não tem exemplo de resposta.'))
  assert.ok(html.includes('&lt;b&gt;descrição de terceiros&lt;/b&gt;'), 'o bloco é texto, nunca HTML')
  assert.ok(!html.includes('<b>descrição'))

  const erro = texto(
    desenhar('PreviaDoEnvio', { t: t(), previa: { ligada: true, carregando: false, previa: null, erro: 'corpo ruim' } }),
  )
  assert.ok(erro.includes('Corpo ruim.'), 'a mensagem do servidor vira frase')
})

test('num provedor local, o aviso da janela do modelo fica à vista, fora dos avisos recolhidos', () => {
  const deAlvos = Array.from({ length: 4 }, (_, i) => `a requisição "r${i}" não tem exemplo`)
  const daJanela = 'o pedido e a resposta podem passar da janela do modelo'
  const desenho = (campos: Record<string, unknown>, warnings = [...deAlvos, daJanela]) =>
    desenhar('PreviaDoEnvio', {
      t: t(),
      previa: {
        ligada: true,
        carregando: false,
        erro: null,
        previa: { context: '', bytes: 1, targets: [], provider: 'ollama', model: 'qwen3', fit: 'tight', warnings, ...campos },
      },
    })
  const recolhidos = (html: string) => texto(html.match(/<details[^>]*>.*?<\/details>/s)?.[0] ?? '')
  const frase = 'O pedido e a resposta podem passar da janela do modelo.'
  for (const fit of ['tight', 'unknown']) {
    const html = desenho({ fit })
    assert.ok(recolhidos(html).includes(t().ia.geracao.avisosContagem(4)), fit)
    assert.ok(!recolhidos(html).includes(frase), `${fit}: não fica recolhido`)
    assert.equal(texto(html).split(frase).length - 1, 1, `${fit}: à vista, uma vez`)
  }
  // Só ele: nenhuma caixa de avisos vazia.
  assert.ok(!texto(desenho({}, [daJanela])).includes(t().ia.geracao.avisos))
  // Com folga, na nuvem ou sem modelo escolhido, o último aviso é de um alvo como os outros.
  for (const campos of [{ fit: 'ok' }, { provider: 'openai' }, { model: '' }]) {
    assert.ok(recolhidos(desenho(campos)).includes(t().ia.geracao.avisosContagem(5)), JSON.stringify(campos))
  }
})

test('os ids das caixas são de cada lugar: o Contexto do chat e o diálogo na mesma tela não se repetem', () => {
  const escolha = { requestIds: [], mockIds: [], includeExampleBodies: true, includeRequestBodies: false, includeLastResponses: true, preset: '' }
  const mocks = [{ id: 'm1', method: 'GET', path: '/m', name: 'm' }]
  const partes = (chave: string) =>
    createElement(
      'div',
      { key: chave },
      createElement(c.Alvos, { t: t(), escolha, onEscolha: () => {}, requisicoes, mocks, rota: null }),
      createElement(c.OpcoesDeContexto, { t: t(), escolha, onEscolha: () => {} }),
      createElement(c.SeletorDeLinguagem, { t: t(), predefinicoes: [], preset: '', onPreset: () => {} }),
      createElement(c.PreviaDoEnvio, { t: t(), previa: { ligada: false, carregando: false, previa: null, erro: null } }),
    )
  const html = renderToStaticMarkup(createElement('div', null, partes('chat'), partes('dialogo')))
  const ids = [...html.matchAll(/ id="([^"]+)"/g)].map((m) => m[1])
  assert.ok(ids.length > 2 * requisicoes.length)
  assert.deepEqual(ids.filter((id, i) => ids.indexOf(id) !== i), [])
  // Cada rótulo e cada descrição aponta para um id que existe.
  for (const [, id] of html.matchAll(/ (?:for|aria-labelledby|aria-describedby)="([^"]+)"/g)) assert.ok(ids.includes(id), id)
})

test('alvos do chat de um mock: a dica só fala das requisições, que é a lista à vista', () => {
  const escolha = { requestIds: [], mockIds: [], includeExampleBodies: true, includeRequestBodies: false }
  const props = { t: t(), escolha, onEscolha: () => {}, requisicoes, mocks: [], rota: null }
  const lido = texto(desenhar('Alvos', { ...props, soRequisicoes: true }))
  assert.ok(lido.includes(t().ia.servico.destinoMocksDica))
  assert.ok(!lido.includes(t().ia.geracao.alvosDica))
  assert.ok(texto(desenhar('Alvos', props)).includes(t().ia.geracao.alvosDica))
})

test('o erro ao ler a configuração da IA aparece como frase', () => {
  const html = desenhar('ModeloEmUso', { t: t(), status: null, erro: 'banco fora do ar', onAbrirAbaIA: () => {} })
  assert.equal(texto(html).trim(), 'Banco fora do ar.')
})

test('o progresso mostra a etapa, o tempo decorrido e os caracteres no idioma', () => {
  const estado = {
    fase: 'gerando',
    etapa: 'thinking',
    caracteres: 12345,
    inicio: 1000,
    fim: null,
    pedido: 'p',
    turnos: [],
    resultado: null,
    erro: null,
  }
  const pt = texto(desenhar('Progresso', { t: t(), estado, agora: 13_900 }))
  assert.ok(pt.includes('Pensando…'))
  assert.ok(pt.includes('12 s'))
  assert.ok(pt.includes('12.345 caracteres recebidos'))
  i18n.definirIdioma('en')
  const en = texto(desenhar('Progresso', { t: t(), estado: { ...estado, etapa: 'writing' }, agora: 1000 }))
  assert.ok(en.includes('Writing…'))
  assert.ok(en.includes('12,345 characters received'))
})

function mockGerado(target: string, campos: Partial<GeneratedMock> = {}): GeneratedMock {
  return {
    target,
    method: 'GET',
    path: `/produtos/${target}`,
    name: `nome ${target}`,
    code: 'function handle() { return { status: 200 } }',
    replaces: '',
    error: null,
    ...campos,
  }
}

const rascunho: MockGenerationResult = {
  mocks: [
    mockGerado('T1', { code: 'function handle() { return { body: "</pre><img src=x onerror=alert(1)>" } }' }),
    mockGerado('T2', { replaces: 'm9', name: 'revisto' }),
    mockGerado('T3', { error: { message: 'Unexpected token }', line: 3, column: 7 } }),
  ],
  state: '{"produtos":[],"pedidos":[]}',
  notes: '<script>alert(1)</script> nota do modelo',
  warnings: ['alvo repetido descartado'],
  output: '{}',
  model: 'claude-opus-5-5',
  usage: { inputTokens: 1500, outputTokens: 800, cacheReadTokens: 0, cacheCreationTokens: 0 },
  durationMs: 42_000,
}

test('o rascunho: código e notas como texto, erro de sintaxe com posição, estado mesclado e a ação', () => {
  const html = desenhar('Rascunho', {
    t: t(),
    collectionId: 'c1',
    resultado: rascunho,
    seedAtual: '{"produtos":[{"id":1}]}',
    mocksExistentes: [{ id: 'm9', name: 'mock antigo' }],
    onAjustar: () => {},
    onDescartar: () => {},
    onAplicado: () => {},
  })
  // Nada do que vem do modelo vira marcação.
  assert.ok(!/<img/i.test(html), 'o código gerado não vira HTML')
  assert.ok(!/<script/i.test(html), 'as notas não viram HTML')
  assert.ok(html.includes('&lt;img src=x onerror=alert(1)&gt;'))
  assert.ok(html.includes('&lt;script&gt;alert(1)&lt;/script&gt; nota do modelo'))

  const lido = texto(html)
  assert.ok(lido.includes('Erro de sintaxe — linha 3, coluna 7'))
  assert.ok(lido.includes('Unexpected token }'))
  // O mock com erro nasce desmarcado; os outros, marcados.
  const caixa = (id: string) => html.match(new RegExp(`<input[^>]*id="ia-criar-${id}"[^>]*>`))?.[0] ?? ''
  assert.match(caixa('T1'), /checked=""/)
  assert.match(caixa('T2'), /checked=""/)
  assert.doesNotMatch(caixa('T3'), /checked/)
  assert.ok(lido.includes('mock antigo'), 'o revisto diz qual mock troca')
  assert.ok(lido.includes(t().ia.geracao.aplicar(1, 1)))
  assert.equal(t().ia.geracao.aplicar(1, 1), 'Criar 1 e atualizar 1')
  assert.ok(lido.includes('Adicionar ao estado inicial: pedidos'), 'a caixa diz o que entra')
  assert.ok(lido.includes('Já existem e não mudam: produtos.'))
  assert.ok(lido.includes('Alvo repetido descartado.'), 'o aviso do servidor vira frase')
  assert.ok(lido.includes('1.500 tokens de entrada, 800 de saída'))
  assert.ok(lido.includes('claude-opus-5-5, em 42 s'))
})

test('o estado inicial no rascunho: sem proposta, a seção não aparece; só com chaves que já existem, não há caixa', () => {
  const desenho = (state: string, seedAtual = '') =>
    desenhar('Rascunho', {
      t: t(),
      collectionId: 'c1',
      resultado: { ...rascunho, state },
      seedAtual,
      mocksExistentes: [],
      onAjustar: () => {},
      onDescartar: () => {},
      onAplicado: () => {},
    })
  const g = t().ia.geracao
  for (const vazio of ['', '  ', '{}']) assert.ok(!texto(desenho(vazio)).includes(g.estadoInicial), JSON.stringify(vazio))
  const soExistentes = desenho('{"produtos":[]}', '{"produtos":[1]}')
  assert.ok(texto(soExistentes).includes(g.estadoExistentes('produtos')))
  assert.ok(!soExistentes.includes('ia-incluir-estado'))
  const soNovas = desenho('{"produtos":[]}')
  assert.match(soNovas, /<input[^>]*id="ia-incluir-estado"[^>]*checked=""/)
  assert.ok(!texto(soNovas).includes('Já existem'))
  assert.ok(texto(desenho('[1]')).includes(g.estadoInvalido))
})

test('avisos: até três à vista; mais que isso, recolhidos com a contagem, no idioma', () => {
  const desenho = (n: number) =>
    desenhar('PreviaDoEnvio', {
      t: t(),
      previa: {
        ligada: true,
        carregando: false,
        erro: null,
        previa: { context: 'BLOCO', bytes: 12, targets: [], warnings: Array.from({ length: n }, (_, i) => `aviso número ${i}`) },
      },
    })
  const recolhido = (html: string) => html.match(/<details[^>]*border-status-warn[^>]*>.*?<\/details>/s)?.[0] ?? ''
  assert.equal(recolhido(desenho(3)), '')
  assert.ok(texto(desenho(3)).includes('Aviso número 2.'))
  for (const [idioma, titulo] of [['pt-BR', '4 avisos'], ['en', '4 warnings'], ['es', '4 advertencias']] as const) {
    i18n.definirIdioma(idioma)
    const html = recolhido(desenho(4))
    assert.match(html, new RegExp(`<summary[^>]*>${titulo}</summary>`), idioma)
    assert.ok(!/^<details[^>]* open/.test(html), 'fechado')
    assert.ok(texto(html).includes('Aviso número 3.'), 'todos continuam lá dentro')
  }
})

test('o diálogo no ajuste: some o que não se pode mais mudar, e sair é voltar ao rascunho, sem Cancelar', async () => {
  const { MockGenerateDialog } = await vite.ssrLoadModule('/src/components/mock-generate-dialog.tsx')
  const { WorkspaceContext: contexto } = await vite.ssrLoadModule('/src/hooks/use-workspace.tsx')
  const g = t().ia.geracao
  const fetchOriginal = globalThis.fetch
  globalThis.fetch = (async (entrada: RequestInfo | URL) => {
    const caminho = String(entrada).replace(/^.*\/api/, '').replace(/\?.*$/, '')
    if (caminho.endsWith('/mocks/generate')) {
      return new Response(`event: result\ndata: ${JSON.stringify(rascunho)}\n\n`, { headers: { 'Content-Type': 'text/event-stream' } })
    }
    const corpo =
      caminho === '/ai'
        ? { provider: 'openai', credential: { source: 'saved' }, model: 'gpt-6.2-sol', testEndpoint: false }
        : []
    return new Response(JSON.stringify(corpo), { headers: { 'Content-Type': 'application/json' } })
  }) as typeof fetch
  const ws = new Proxy(
    { servicos: [], collections: [{ id: 'c1', name: 'Loja' }], activeCollectionId: 'c1', servicosDisponiveis: true, tree: [], mocks: [], mockServer: null },
    { get: (o: Record<string, unknown>, k: string) => (k in o ? o[k] : () => undefined) },
  )
  const h = montar(MockGenerateDialog, new Map([[contexto, ws]]))
  const props = { open: true, onOpenChange: () => {}, collectionId: 'c1', inicial: { mockIds: [], requestIds: [] }, onAplicado: () => {} }
  const nomes = (arvore: unknown) => elementos(arvore).map((e) => (e.type as { name?: string }).name)
  const botoes = (arvore: unknown) => elementos(arvore).filter((e) => typeof e.props.onClick === 'function')
  const temBotao = (arvore: unknown, rotulo: string) => {
    try {
      return Boolean(comTexto(botoes(arvore), rotulo))
    } catch {
      return false
    }
  }
  const DE_ESCOLHER = ['SeletorDeDestino', 'Alvos', 'ContextoRecolhido']
  try {
    // O primeiro pedido: os controles, Cancelar e Gerar.
    let arvore = h.desenhar(props)
    h.efeitos()
    for (const nome of DE_ESCOLHER) assert.ok(nomes(arvore).includes(nome), nome)
    assert.ok(!nomes(arvore).includes('EscolhaFixa'))
    assert.ok(temBotao(arvore, t().comum.acoes.cancelar))
    assert.ok(!temBotao(arvore, g.voltarAoRascunho))

    // A geração responde, e "Ajustar" volta ao pedido com a conversa.
    ;(comTexto(arvore, g.gerar).props.onClick as () => void)()
    await new Promise((r) => setTimeout(r, 50))
    arvore = h.desenhar(props)
    const pronto = elementos(arvore).find((e) => (e.type as { name?: string }).name === 'Rascunho')
    assert.ok(pronto, 'o rascunho chegou')
    ;(pronto.props.onAjustar as () => void)()
    arvore = h.desenhar(props)
    for (const nome of DE_ESCOLHER) assert.ok(!nomes(arvore).includes(nome), nome)
    assert.ok(nomes(arvore).includes('EscolhaFixa'))
    assert.ok(nomes(arvore).includes('PreviaDoEnvio'), 'a prévia do que vai continua')
    assert.ok(temBotao(arvore, g.voltarAoRascunho))
    assert.ok(temBotao(arvore, g.descartar))
    assert.ok(!temBotao(arvore, t().comum.acoes.cancelar), 'cancelar pareceria cancelar o ajuste')
  } finally {
    h.desmontar()
    globalThis.fetch = fetchOriginal
  }
})

test('o rascunho lembra o que a conversa criou: o mesmo alvo num ajuste atualiza, não duplica', () => {
  const props = {
    t: t(),
    collectionId: 'c1',
    resultado: rascunho,
    seedAtual: '',
    mocksExistentes: [
      { id: 'm9', name: 'mock antigo' },
      { id: 'm5', name: 'criado antes' },
    ],
    onAjustar: () => {},
    onDescartar: () => {},
    onAplicado: () => {},
    onMemoria: () => {},
  }
  const criados = new Map([['T1', { id: 'm5', method: 'GET', path: '/produtos/T1' }]])
  // Rascunho de um ajuste: o T1 já ganhou mock na conversa e agora é revisto.
  const ajuste = texto(
    desenhar('Rascunho', {
      ...props,
      memoria: { de: rascunho, marcados: new Set(['T1', 'T2']), aplicados: new Set(), criados, decisoes: new Map() },
    }),
  )
  assert.ok(ajuste.includes(t().ia.geracao.aplicar(0, 2)), 'os dois vão por PUT')
  assert.ok(ajuste.includes('criado antes'), 'diz qual mock o T1 troca')

  // O mesmo rascunho, depois de gravar o T1: ele aparece gravado e sai do plano.
  const html = desenhar('Rascunho', {
    ...props,
    memoria: { de: rascunho, marcados: new Set(['T1', 'T2']), aplicados: new Set(['T1']), criados, decisoes: new Map() },
  })
  const caixa = html.match(/<input[^>]*id="ia-criar-T1"[^>]*>/)?.[0] ?? ''
  assert.match(caixa, /disabled=""/)
  assert.ok(texto(html).includes(t().ia.geracao.aplicar(0, 1)))
  assert.ok(texto(html).includes(t().ia.geracao.gravado))
})

test('regiões vivas: o relógio do progresso e o bloco da prévia não são lidos a cada mudança', () => {
  const progresso = desenhar('Progresso', {
    t: t(),
    estado: { fase: 'gerando', etapa: 'thinking', caracteres: 0, inicio: 0, fim: null, pedido: 'p', turnos: [], resultado: null, erro: null },
    agora: 5000,
  })
  assert.ok(!/aria-live|role="status"/.test(progresso), 'quem anuncia a etapa é o diálogo')

  const previa = desenhar('PreviaDoEnvio', {
    t: t(),
    previa: {
      ligada: true,
      carregando: false,
      erro: null,
      previa: { context: 'BLOCO-GRANDE', bytes: 12, targets: [], warnings: [] },
    },
  })
  const viva = previa.match(/<div role="status" aria-live="polite">(.*?)<\/div>/)?.[1] ?? ''
  assert.ok(viva.length > 0, 'há a linha de situação')
  assert.ok(!viva.includes('BLOCO-GRANDE'), 'o bloco fica fora da região viva')
  assert.ok(previa.includes('BLOCO-GRANDE'), 'mas continua à vista')
})

test('o rótulo da ação conta os novos e os revistos, nas três línguas', () => {
  const casos: [string, number, number, string][] = [
    ['pt-BR', 1, 0, 'Criar 1 mock'],
    ['pt-BR', 3, 0, 'Criar 3 mocks'],
    ['pt-BR', 0, 2, 'Atualizar 2 mocks'],
    ['en', 2, 1, 'Create 2 and update 1'],
    ['en', 0, 1, 'Update 1 mock'],
    ['es', 2, 0, 'Crear 2 mocks'],
    ['es', 1, 3, 'Crear 1 y actualizar 3'],
  ]
  for (const [idioma, novos, revistos, quer] of casos) {
    assert.equal(i18n.textosDe(idioma as I18n.Idioma).ia.geracao.aplicar(novos, revistos), quer)
  }
})

// --- mock com código ---

test('o "Testar" parte de um caminho concreto e se recusa a mandar código acima do teto', () => {
  const html = desenhar('MockTryPanel', {
    collectionId: 'c1',
    code: 'function handle() {}',
    method: 'GET',
    path: '/produtos/{{id}}/fotos/:foto',
    idPrefixo: 'x',
  })
  assert.match(html, /<input[^>]*id="x-caminho"[^>]*value="\/produtos\/1\/fotos\/1"/)
  assert.ok(texto(html).includes(t().fluxos.testeDeMock.dica))

  const grande = desenhar('MockTryPanel', {
    collectionId: 'c1',
    code: 'x'.repeat((64 << 10) + 1),
    method: 'GET',
    path: '/',
    idPrefixo: 'y',
  })
  assert.ok(texto(grande).includes(t().fluxos.mock.codigoGrande))
  assert.match(grande, /<button[^>]*disabled=""[^>]*>(?:(?!<\/button>).)*Testar/s)
})

test('o resultado do teste: status, headers, corpo como texto, logs e o erro com linha e coluna', () => {
  const ok: MockTryResult = {
    response: {
      status: 201,
      headers: [['Content-Type', 'application/json; charset=utf-8'], ['X-Total', '1']],
      body: '{"html":"<b>x</b>"}',
      bodyTruncated: true,
      delayMs: 250,
    },
    error: null,
    logs: ['criado <id>'],
    state: '{"n":1}',
    durationMs: 3,
  }
  const html = desenhar('ResultadoDoTeste', { t: t(), resultado: ok })
  const lido = texto(html)
  assert.ok(lido.includes('201 Created'))
  assert.ok(lido.includes('X-Total'))
  assert.ok(html.includes('&lt;b&gt;x&lt;/b&gt;'), 'o corpo é texto')
  assert.ok(lido.includes('"html": "<b>x</b>"'), 'JSON indentado')
  assert.ok(lido.includes(t().fluxos.testeDeMock.corpoCortado))
  assert.ok(lido.includes('Atraso de 250 ms'))
  assert.ok(html.includes('criado &lt;id&gt;'))

  const falhou: MockTryResult = {
    response: null,
    error: { kind: 'syntax', message: 'Unexpected end of input', line: 3, column: 7 },
    logs: [],
    state: '',
    durationMs: 1,
  }
  i18n.definirIdioma('es')
  const erro = texto(desenhar('ResultadoDoTeste', { t: t(), resultado: falhou }))
  assert.ok(erro.includes('Error de sintaxis — línea 3, columna 7'))
  assert.ok(erro.includes('Unexpected end of input'))
})

test('um estado enorme depois do teste é cortado para a tela, com aviso', () => {
  const resultado: MockTryResult = {
    response: null,
    error: null,
    logs: [],
    state: JSON.stringify({ itens: 'x'.repeat(300 << 10) }),
    durationMs: 1,
  }
  const html = desenhar('ResultadoDoTeste', { t: t(), resultado })
  assert.ok(html.length < 280 << 10, 'a marcação não leva o estado inteiro')
  assert.ok(texto(html).includes(t().fluxos.servidorMock.estadoCortado))
})

test('a referência do código nomeia o que existe e o que não existe no sandbox', () => {
  const lido = texto(desenhar('ReferenciaDoManipulador'))
  for (const nome of ['req.method', 'req.path', 'req.params', 'req.query', 'req.headers', 'req.body', 'req.rawBody', 'ctx.state', 'ctx.uuid()', 'ctx.log(...)']) {
    assert.ok(lido.includes(nome), nome)
  }
  assert.ok(lido.includes('ctx.fake("randomEmail")'))
  assert.ok(lido.includes(t().fluxos.manipulador.naoExiste))
})

test('sb-I: a referência ensina respostas em fluxo (SSE) e WebSocket, com todos os nomes de 3.1 e os seis exemplos', () => {
  const nomes = [
    'ctx.sse(fn, { headers })',
    'ctx.websocket(fn, { protocol, headers })',
    'ctx.connections()',
    'stream.send(',
    'stream.comment(',
    'stream.close()',
    'stream.onClose(fn)',
    'stream.lastEventId',
    'stream.open',
    'stream.id',
    'stream.type',
    'stream.data',
    'ws.send(',
    'ws.onMessage(fn)',
    'ws.close(code, reason)',
    'ws.onClose(fn)',
    'ws.protocol',
    'ws.open',
    'ws.id',
    'ws.type',
    'ws.data',
    'setTimeout',
    'setInterval',
    'clearTimeout',
    'clearInterval',
    "req.headers['last-event-id']",
    "req.headers.upgrade === 'websocket'",
    'X-Resqui-Mock',
    'EventSource',
    '{ status: 204 }',
  ]
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const html = desenhar('ReferenciaDoManipulador')
    const lido = texto(html)
    const f = t().fluxos.manipulador.fluxo
    for (const nome of nomes) assert.ok(lido.includes(nome), `${idioma}: ${nome}`)
    assert.ok(lido.includes(f.titulo), idioma)
    for (const exemplo of [f.exemplo1, f.exemplo2, f.exemplo3, f.exemplo4, f.exemplo5, f.exemplo6]) {
      assert.ok(lido.includes(exemplo.split('\n')[1]), `${idioma}: exemplo`)
    }
    // Os nomes vão em <code>, sem tradução.
    assert.ok(html.includes('<code class="font-mono text-[11px]">ctx.connections()</code>'), idioma)
    // Temporizadores existem agora: o "não existe" não os nega mais.
    assert.doesNotMatch(t().fluxos.manipulador.naoExiste, /temporizador|timers/i, idioma)
    // "Fluxo" sozinho na tela é reservado para o recurso Fluxos.
    assert.doesNotMatch(f.titulo, /^(Fluxos?|Flows?|Flujos?)\b/, idioma)
  }
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const f = t().fluxos.manipulador.fluxo
    // Um mock tem um método e um caminho; o exemplo 6 define dois mocks.
    assert.ok(f.exemplo6.includes('POST /jobs') && f.exemplo6.includes('GET /jobs/{{id}}'), `${idioma}: os dois mocks`)
    assert.ok(f.exemplo6.split('\n').length <= 14, `${idioma}: o exemplo continua curto`)
    // Quando o código muda, a versão antiga já não existe para receber o 1012;
    // a referência omite o 1012 da lista do onClose e explica isso.
    assert.doesNotMatch(f.wsOnClose, /;\s*1012\b/, `${idioma}: 1012 fora da lista`)
    assert.ok(f.wsOnClose.includes('1012') && f.wsOnClose.includes('onClose'), `${idioma}: a frase do 1012`)
    const antigo = {
      'pt-BR': 'fn() quando a conexão acaba, por qualquer lado',
      en: 'fn() when the connection ends, from either side',
      es: 'fn() cuando la conexión termina, por cualquier lado',
    }[idioma]
    assert.ok(f.streamOnClose.startsWith(antigo) && f.streamOnClose !== antigo, `${idioma}: o SSE diz o mesmo`)
  }
  // Exemplos 1, 3, 5 e 6 em pt-BR.
  i18n.definirIdioma('pt-BR')
  const f = t().fluxos.manipulador.fluxo
  assert.ok(f.exemplo1.includes("if (req.headers['last-event-id'] === '10') return { status: 204 };"))
  assert.ok(f.exemplo3.includes('ws.onMessage((msg) => ws.send(msg));'))
  assert.ok(f.exemplo5.includes("if (c.type === 'sse') c.send({ event: 'notificacao', data: req.body });"))
  assert.ok(f.exemplo6.includes('await new Promise((r) => setTimeout(r, 300));'))
})

/** O valor do rádio marcado no grupo `nome`, seja qual for a ordem dos atributos. */
function marcadoNoGrupo(html: string, nome: string): string | undefined {
  for (const tag of html.match(/<input [^>]*>/g) ?? []) {
    if (tag.includes(`name="${nome}"`) && tag.includes('checked=""')) return /value="([^"]*)"/.exec(tag)?.[1]
  }
  return undefined
}

const CODIGO_WS = "function handle(req, ctx) { return ctx.websocket((ws) => ws.send('oi')) }"
const CODIGO_SSE = "function handle(req, ctx) { return ctx.sse((s) => s.send('oi')) }"

test('sb-I: o Testar pré-escolhe "Testar como" pelo código e mostra o que cada tipo pede', () => {
  const l = t().fluxos.testeDeMock
  const painel = (code: string, teste?: Record<string, unknown>) =>
    desenhar('MockTryPanel', {
      collectionId: 'c1',
      code,
      method: 'GET',
      path: '/eco',
      idPrefixo: 'p',
      ...(teste ? { teste: { caminho: null, query: '', headers: '', corpo: '', resultado: null, falha: null, marca: null, ...teste }, onTeste() {} } : {}),
    })
  const marcado = (html: string) => marcadoNoGrupo(html, 'p-como')

  const ws = painel(CODIGO_WS)
  assert.equal(marcado(ws), 'websocket')
  assert.ok(texto(ws).includes(l.oQueOClienteManda))
  assert.ok(texto(ws).includes(l.fecharNoFim))
  assert.ok(texto(ws).includes(l.simularPor))
  assert.ok(ws.includes(`<code class="font-mono">${l.exemploDeInstante.replace('<', '&lt;').replace('>', '&gt;')}</code>`))
  assert.equal(marcadoNoGrupo(ws, 'p-simular'), '10000', '10 s por padrão')

  const sse = painel(CODIGO_SSE)
  assert.equal(marcado(sse), 'sse')
  assert.ok(texto(sse).includes(l.simularPor))
  assert.ok(!texto(sse).includes(l.oQueOClienteManda), 'sem mensagens do cliente num SSE')

  const http = painel('function handle() { return { status: 200 } }')
  assert.equal(marcado(http), 'http')
  assert.ok(!texto(http).includes(l.simularPor))
  for (const nome of [l.comos.http, l.comos.sse, l.comos.websocket, l.pedirComo]) assert.ok(texto(http).includes(nome))

  // A escolha da pessoa vale sobre o código; o horizonte escolhido fica marcado.
  const escolhido = painel(CODIGO_WS, { pedirComo: 'http' })
  assert.equal(marcado(escolhido), 'http')
  const trinta = painel(CODIGO_SSE, { horizonteMs: 30_000 })
  assert.equal(marcadoNoGrupo(trinta, 'p-simular'), '30000')

  // Mais de 100 mensagens: o Testar desliga e diz o teto.
  const muitas = painel(CODIGO_WS, { mensagens: Array.from({ length: 101 }, (_, i) => `@${i} m`).join('\n') })
  assert.ok(texto(muitas).includes(l.muitasMensagens(100)))
  assert.match(muitas, /<button[^>]*disabled=""[^>]*>(?:(?!<\/button>).)*Testar/s)
  // A mensagem depois do fim do tempo simulado fica de fora, e a tela diz.
  const fora = painel(CODIGO_WS, { mensagens: 'a\n@20000 b', horizonteMs: 5_000 })
  assert.ok(texto(fora).includes(l.foraDoTempo(1)))
})

test('sb-I: o resultado de um teste de SSE desenha os eventos no tempo simulado, com a legenda e onde rodou', () => {
  const resultado: MockTryResult = {
    response: { status: 200, headers: [['Content-Type', 'text/event-stream; charset=utf-8']], body: '', bodyTruncated: false, delayMs: 0 },
    error: null,
    logs: ['abriu'],
    state: '{}',
    durationMs: 10_000,
    type: 'sse',
    events: [
      { index: 1, event: 'tick', id: '1', data: '{"n":1}', elapsedMs: 1000 },
      { index: 2, event: 'tick', id: '2', data: '{"n":2}', elapsedMs: 2000 },
    ],
    end: 'closed',
    simulated: true,
    sandbox: 'process',
  }
  // O roteiro que o painel manda num teste de SSE: só o tempo simulado.
  const roteiro = { inputs: [], horizonMs: 10_000 }
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const l = t().fluxos.testeDeMock
    const html = desenhar('ResultadoDoTeste', { t: t(), resultado, roteiro })
    const lido = texto(html)
    assert.ok(lido.includes(l.resumoSse(2, l.fins.closed)), idioma)
    assert.ok(lido.includes(l.legendaSimulado), idioma)
    assert.ok(lido.includes(l.rodouEmProcesso), idioma)
    assert.ok(lido.includes(l.tempoSimulado('10 s')), idioma)
    assert.ok(lido.includes('{"n":2}') || lido.includes('"n": 2'), `${idioma}: o dado do evento`)
    assert.ok(lido.includes('Content-Type'), `${idioma}: os headers da abertura`)
    assert.ok(!lido.includes(l.semCorpo), `${idioma}: o corpo é a lista`)
    assert.ok(lido.includes('abriu'), `${idioma}: os logs continuam`)
    const situacao = situacaoDoTeste(t(), resultado, roteiro)
    assert.ok(situacao.includes(l.resumoSse(2, l.fins.closed)), idioma)
    assert.ok(situacao.includes(l.tempoSimulado('10 s')), idioma)
  }
  // "Resultado: resposta em fluxo (SSE) · 2 eventos · o mock fechou"
  i18n.definirIdioma('pt-BR')
  assert.ok(texto(desenhar('ResultadoDoTeste', { t: t(), resultado, roteiro })).includes('SSE · 2 eventos · o mock fechou'))
})

test('sb-I: o resultado de um teste de WebSocket desenha a conversa, o fechamento e o processo', () => {
  const resultado: MockTryResult = {
    response: null,
    error: null,
    logs: [],
    durationMs: 1500,
    type: 'websocket',
    messages: [
      { index: 1, direction: 'in', data: 'conectado', size: 9, elapsedMs: 0 },
      { index: 2, direction: 'out', data: 'oi', size: 2, elapsedMs: 500 },
      { index: 3, direction: 'in', data: 'oi', size: 2, elapsedMs: 500 },
    ],
    close: { code: 4000, reason: 'até logo' },
    end: 'closed',
    simulated: true,
    sandbox: 'seatbelt',
  }
  const l = t().fluxos.testeDeMock
  const html = desenhar('ResultadoDoTeste', { t: t(), resultado })
  const lido = texto(html)
  assert.ok(lido.includes('WebSocket · 3 mensagens · o mock fechou'))
  assert.ok(lido.includes('conectado'))
  assert.ok(lido.includes(t().resposta.mensagens.enviada) && lido.includes(t().resposta.mensagens.recebida))
  assert.ok(lido.includes(`${t().resposta.status.fechado(4000)} · até logo`))
  assert.ok(lido.includes(l.rodouEmProcesso))
  assert.doesNotMatch(html, /<textarea/, 'a sessão do teste acabou: nada a escrever, e o campo não aparece')

  // Um resultado HTTP continua como sempre: sem resumo, sem legenda, com o status.
  const http: MockTryResult = {
    response: { status: 201, headers: [], body: 'ok', bodyTruncated: false, delayMs: 0 },
    error: null,
    logs: [],
    durationMs: 3,
    type: 'http',
  }
  const lidoHttp = texto(desenhar('ResultadoDoTeste', { t: t(), resultado: http }))
  assert.ok(lidoHttp.includes('201 Created'))
  assert.ok(!lidoHttp.includes(l.legendaSimulado))
  assert.ok(!lidoHttp.includes(l.rodouEmProcesso), 'sem sandbox no resultado, não diz onde rodou')
})

// Resposta real de /mocks/try (subprocesso isolado) para um handle async
// que espera 15 s, testado como HTTP sem roteiro.
const SEM_RESPOSTA_NO_TEMPO: MockTryResult = {
  response: null,
  error: null,
  logs: [],
  state: '{}',
  durationMs: 0,
  type: 'http',
  end: 'horizon',
  simulated: true,
  sandbox: 'seatbelt',
}
const CODIGO_QUE_ESPERA = 'async function handle(req, ctx) { await new Promise((r) => setTimeout(r, 15000)); return { body: "ok" } }'

test('tela-3: o handle que não responde dentro do tempo simulado diz isso, com o tempo, e não mostra um resultado vazio', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const l = t().fluxos.testeDeMock
    // Sem roteiro mandado, o servidor simula 10 s.
    const lido = texto(desenhar('ResultadoDoTeste', { t: t(), resultado: SEM_RESPOSTA_NO_TEMPO, roteiro: null }))
    assert.ok(lido.includes(l.semRespostaNoTempo(l.segundos(10))), `${idioma}: ${lido}`)
    assert.ok(!lido.includes(l.tempoSimulado('10 s')), `${idioma}: a frase já diz o tempo, e ele não se repete`)
    assert.ok(!lido.includes('< 1 ms'), `${idioma}: ${lido}`)
    assert.ok(situacaoDoTeste(t(), SEM_RESPOSTA_NO_TEMPO).includes(l.semRespostaNoTempo(l.segundos(10))), idioma)
    // Com o "Tempo simulado" em 30 s, a frase diz 30 s.
    const trinta = texto(
      desenhar('ResultadoDoTeste', { t: t(), resultado: SEM_RESPOSTA_NO_TEMPO, roteiro: { inputs: [], horizonMs: 30_000 } }),
    )
    assert.ok(trinta.includes(l.semRespostaNoTempo(l.segundos(30))), `${idioma}: ${trinta}`)
    // Parado sem nada armado, também diz que não respondeu.
    const parado = texto(desenhar('ResultadoDoTeste', { t: t(), resultado: { ...SEM_RESPOSTA_NO_TEMPO, end: 'idle' }, roteiro: null }))
    assert.ok(parado.includes(l.semResposta(l.fins.idle)), `${idioma}: ${parado}`)
  }
})

test('tela-3: no HTTP, o "Tempo simulado" aparece quando o código usa temporizador', () => {
  const l = t().fluxos.testeDeMock
  const painel = (code: string) =>
    desenhar('MockTryPanel', { collectionId: 'c1', code, method: 'GET', path: '/a', idPrefixo: 'p' })
  const espera = painel(CODIGO_QUE_ESPERA)
  assert.equal(marcadoNoGrupo(espera, 'p-como'), 'http')
  assert.ok(texto(espera).includes(l.simularPor))
  assert.equal(marcadoNoGrupo(espera, 'p-simular'), '10000')
  assert.ok(!texto(painel('function handle() { return { status: 200 } }')).includes(l.simularPor))
})

test('tela-5: o fim da sessão de WebSocket diz quem fechou: o cliente simulado, o mock, ou só que fechou', () => {
  // A resposta REAL da rota ao eco com o roteiro [{500, 'oi'}, {1000, close 1000}].
  const pelaPessoa: MockTryResult = {
    response: null,
    error: null,
    logs: [],
    state: '{}',
    durationMs: 1000,
    type: 'websocket',
    messages: [
      { index: 1, direction: 'out', data: 'oi', size: 2, elapsedMs: 500 },
      { index: 2, direction: 'in', data: 'oi', size: 2, elapsedMs: 500 },
    ],
    close: { code: 1000 },
    end: 'closed',
    simulated: true,
    sandbox: 'process',
  }
  const roteiro = { inputs: [{ atMs: 500, text: 'oi' }, { atMs: 1000, close: 1000 }], horizonMs: 10_000 }
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const l = t().fluxos.testeDeMock
    const lido = texto(desenhar('ResultadoDoTeste', { t: t(), resultado: pelaPessoa, roteiro }))
    assert.ok(lido.includes(l.resumoWebsocket(2, l.fimPeloCliente)), `${idioma}: ${lido}`)
    assert.ok(!lido.includes(l.fins.closed), `${idioma}: o mock não fechou`)
    // O mock fechou antes do fechamento do cliente: é do mock.
    const antes = { ...pelaPessoa, durationMs: 700 }
    assert.ok(texto(desenhar('ResultadoDoTeste', { t: t(), resultado: antes, roteiro })).includes(l.resumoWebsocket(2, l.fins.closed)), idioma)
    // Com motivo, é do mock: o cliente simulado não manda motivo.
    const comMotivo = { ...pelaPessoa, close: { code: 1000, reason: 'tchau' } }
    assert.ok(texto(desenhar('ResultadoDoTeste', { t: t(), resultado: comMotivo, roteiro })).includes(l.resumoWebsocket(2, l.fins.closed)), idioma)
    // Sem "Fechar no fim", só o mock pode ter fechado.
    const semFechar = { inputs: [{ atMs: 500, text: 'oi' }], horizonMs: 10_000 }
    assert.ok(texto(desenhar('ResultadoDoTeste', { t: t(), resultado: pelaPessoa, roteiro: semFechar })).includes(l.resumoWebsocket(2, l.fins.closed)), idioma)
    // Sem saber o que o cliente mandou, a frase não acusa ninguém.
    assert.ok(texto(desenhar('ResultadoDoTeste', { t: t(), resultado: pelaPessoa })).includes(l.resumoWebsocket(2, l.fimDaSessao)), idioma)
  }
})

// --- lista e aba Mock ---

const QUANDO = '2026-01-02T10:00:00Z'
const mockFixo = {
  id: 'm1',
  collectionId: 'c1',
  name: 'fixo',
  method: 'GET',
  path: '/a',
  status: 418,
  headers: [],
  enabled: true,
  position: 0,
  createdAt: QUANDO,
  updatedAt: QUANDO,
}
const mockCodigo = { ...mockFixo, id: 'm2', name: 'dinamico', path: '/b', status: 200, kind: 'code', code: 'function handle() {}' }

function workspace(colecao: Record<string, unknown>) {
  const nada = async () => {}
  return {
    collections: [colecao],
    mocks: [mockFixo, mockCodigo],
    reloadMocks: nada,
    reloadMockServer: nada,
    trustCollection: nada,
    tree: [],
    mockServer: null,
  }
}

function naLista(colecao: Record<string, unknown>, abaAtiva: unknown = null): string {
  return desenhar('MockList', { collectionId: 'c1' }, (no) =>
    createElement(
      WorkspaceContext.Provider,
      { value: workspace(colecao) },
      createElement(
        TabsContext.Provider,
        { value: { tabs: [], activeTabId: null, activeTab: abaAtiva, abas: abaAtiva ? [abaAtiva] : [], abaAtiva } },
        no,
      ),
    ),
  )
}

test('na lista, o mock com código ganha o ícone no lugar do status, e há "Gerar mocks com IA"', () => {
  const html = naLista({ id: 'c1', name: 'Loja' })
  const lido = texto(html)
  assert.ok(lido.includes('418'), 'o fixo mostra o status')
  assert.ok(!lido.includes('200'), 'o status gravado do mock com código não vale, e não aparece')
  const dica = t().fluxos.listaDeMocks.comCodigoDica
  assert.match(html, new RegExp(`<span[^>]*title="${dica}"><svg[^>]*aria-label="${dica}"`), 'o ícone tem nome e dica')
  assert.ok(lido.includes(t().ia.geracao.gerarComIA))
})

test('coleção criada por agente: a lista não repete o aviso, que a barra lateral já mostra acima dela', () => {
  const lido = texto(naLista({ id: 'c1', name: 'Loja', origin: 'mcp' }))
  assert.ok(!lido.includes(t().nucleo.confianca.confiar))
  // O aviso da barra lateral vale para os mocks com código também.
  assert.match(t().nucleo.confianca.aviso, /mocks com código/)
})

test('coleção sincronizada com arquivo: os mocks continuam da pessoa, e a geração continua ligada', () => {
  const html = naLista({ id: 'c1', name: 'Loja', source: { key: 'k', path: 'api.yaml', syncedAt: QUANDO } })
  const botao = html.match(new RegExp(`<button[^>]*>(?:(?!</button>).)*${t().ia.geracao.gerarComIA}`, 's'))?.[0] ?? ''
  assert.ok(botao, 'o botão existe')
  assert.doesNotMatch(botao, /disabled=""/)
})

test('a aba Mock mostra o estado inicial indentado, sem nada a salvar, e avisa que salvar reinicia', () => {
  const mock = { enabled: false, collectionId: 'c1', port: 8081, running: false, url: '', routes: [], seed: '{"a":[1]}' }
  const html = desenhar('MockStateSettings', { mock, onSalvo: () => {} })
  const lido = texto(html)
  assert.ok(lido.includes('"a": [ 1 ]'), 'o JSON aparece indentado')
  assert.ok(lido.includes(t().fluxos.servidorMock.reinicia))
  assert.match(html, /<button[^>]*disabled=""[^>]*>(?:(?!<\/button>).)*Salvar</s)
  assert.ok(lido.includes(t().fluxos.servidorMock.zerar))
})

// --- modelos da conta, geração e editor de mock ---

test('C1: a aba IA tem o botão que pede a lista da conta, e o texto diz que só um clique fala com a Anthropic', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const l = t().ia.aba
    const lido = texto(desenhar('AISettings'))
    assert.ok(lido.includes(l.listarModelos), `${idioma}: o botão "${l.listarModelos}"`)
    // Uma frase só diz para onde vai, que nada vai sem um clique e que a prévia mostra antes.
    const quando = l.privacidadeQuando('Anthropic')
    assert.ok(quando.includes('Anthropic'), idioma)
    assert.match(quando, { 'pt-BR': /sem um clique seu.*prévia/, en: /unless you click.*preview/, es: /sin un clic tuyo.*vista previa/ }[idioma])
    assert.ok(lido.includes(quando), idioma)
  }
})

test('web-1: no rascunho, o mock novo cuja rota já tem mock mostra o conflito e substitui por padrão', () => {
  const fixo = { ...mockFixo, id: 'f1', name: 'fixo da rota', path: '/produtos/T1' }
  const html = desenhar('Rascunho', {
    t: t(),
    collectionId: 'c1',
    resultado: rascunho,
    seedAtual: '',
    mocksExistentes: [fixo, { ...mockCodigo, id: 'm9', name: 'mock antigo' }],
    onAjustar: () => {},
    onDescartar: () => {},
    onAplicado: () => {},
  })
  const lido = texto(html)
  const g = t().ia.geracao
  assert.ok(lido.includes(g.conflitoNaRota('fixo da rota', 1)))
  assert.ok(lido.includes(g.substituir('fixo da rota')), 'diz qual mock será substituído')
  assert.ok(lido.includes(g.criarOutroDica('fixo da rota')), 'e o que acontece se criar outro')
  assert.match(html, /<input[^>]*id="ia-conflito-T1-substituir"[^>]*checked=""/, 'Substituir é o padrão')
  assert.doesNotMatch(html.match(/<input[^>]*id="ia-conflito-T1-criarOutro"[^>]*>/)?.[0] ?? '', /checked/)
  // O T1 sai do POST e vai para o PUT do fixo; o T2 continua revisto.
  assert.ok(lido.includes(g.aplicar(0, 2)), lido)
  assert.ok(lido.includes(g.substitui))
  // O nome do substituído não se repete ao lado do selo: a frase e a opção já o dizem.
  const doT1 = html.match(/<li[^>]*>(?:(?!<\/li>).)*id="ia-criar-T1".*?<fieldset/s)?.[0] ?? ''
  assert.ok(doT1 && !texto(doT1).includes('fixo da rota'))
  assert.ok(lido.includes('mock antigo'), 'o revisto, sem conflito, continua com o nome')
})

test('web-1: "Criar outro" volta ao POST; sem conflito não há escolha nenhuma', () => {
  const fixo = { ...mockFixo, id: 'f1', name: 'fixo da rota', path: '/produtos/T1' }
  const outro = texto(
    desenhar('Rascunho', {
      t: t(),
      collectionId: 'c1',
      resultado: rascunho,
      seedAtual: '',
      mocksExistentes: [fixo],
      onAjustar: () => {},
      onDescartar: () => {},
      onAplicado: () => {},
      onMemoria: () => {},
      memoria: {
        de: rascunho,
        marcados: new Set(['T1']),
        aplicados: new Set(),
        criados: new Map(),
        decisoes: new Map([['T1', 'criarOutro']]),
      },
    }),
  )
  assert.ok(outro.includes(t().ia.geracao.aplicar(1, 0)))
  const sem = desenhar('Rascunho', {
    t: t(),
    collectionId: 'c1',
    resultado: rascunho,
    seedAtual: '',
    mocksExistentes: [],
    onAjustar: () => {},
    onDescartar: () => {},
    onAplicado: () => {},
  })
  assert.ok(!sem.includes('ia-conflito-'))
})

test('web-1: o conflito sem nenhum mock ligado na rota diz que o novo é o que responde, nas três línguas', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const lido = texto(
      desenhar('ConflitoDaRota', {
        t: t(),
        alvo: 'T1',
        rota: 'GET /a',
        conflito: { substituido: { ...mockFixo, name: '<b>x</b>' }, responde: null, naRota: 2 },
        decisao: 'criarOutro',
        onDecisao: () => {},
      }),
    )
    assert.ok(lido.includes(t().ia.geracao.criarOutroSemLigado), idioma)
    assert.ok(lido.includes(t().ia.geracao.conflitoNaRota('<b>x</b>', 2)), idioma)
  }
})

test('web-1: substituir um mock desligado diz que ele continua desligado; um ligado, não', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const g = t().ia.geracao
    const desenho = (enabled: boolean) =>
      texto(
        desenhar('ConflitoDaRota', {
          t: t(),
          alvo: 'T1',
          rota: 'GET /a',
          conflito: { substituido: { ...mockFixo, enabled }, responde: enabled ? mockFixo : null, naRota: 1 },
          decisao: 'substituir',
          onDecisao: () => {},
        }),
      )
    const desligado = desenho(false)
    assert.ok(desligado.includes(g.substituirDesligado), `${idioma}: o substituído desligado continua sem responder`)
    assert.ok(!desligado.includes(g.substituirDica), idioma)
    const ligado = desenho(true)
    assert.ok(ligado.includes(g.substituirDica), idioma)
    assert.ok(!ligado.includes(g.substituirDesligado), idioma)
  }
})

test('web-1: no rascunho, o mock que outro já reescreve não oferece substituir de novo', () => {
  const cod = { ...mockCodigo, id: 'cod', path: '/produtos/T1' }
  const resultado = {
    ...rascunho,
    mocks: [
      { ...rascunho.mocks[0], target: 'M', replaces: 'cod' },
      { ...rascunho.mocks[0], target: 'R', replaces: '' },
    ],
  }
  const html = desenhar('Rascunho', {
    t: t(),
    collectionId: 'c1',
    resultado,
    seedAtual: '',
    mocksExistentes: [cod],
    onAjustar: () => {},
    onDescartar: () => {},
    onAplicado: () => {},
  })
  const g = t().ia.geracao
  assert.ok(texto(html).includes(g.substituirOcupado))
  assert.match(html, /<input[^>]*id="ia-conflito-R-substituir"[^>]*disabled=""/, 'substituir fica desligado')
  assert.match(html, /<input[^>]*id="ia-conflito-R-criarOutro"[^>]*checked=""/, 'e criar outro é o que vale')
  // Um PUT (o revisto) e um POST (o da requisição), e nunca dois PUT no mesmo mock.
  assert.ok(texto(html).includes(g.aplicar(1, 1)), texto(html))
})

test('web-2: o diálogo diz de que coleção é quando ela não é mais a aberta, nos três idiomas', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const nome = '<i>Loja</i>'
    const html = desenhar('AvisoDeOutraColecao', { texto: t().ia.geracao.deOutraColecao(nome) })
    assert.ok(html.includes('&lt;i&gt;Loja&lt;/i&gt;'), `${idioma}: o nome é texto`)
    // A aba pertence à coleção do mock, então esse aviso não existe mais.
    assert.ok(!('deOutraColecao' in t().fluxos.mock), idioma)
  }
})

test('web-4: numa conversa, o alvo que sumiu é avisado com a saída (descartar)', () => {
  const lido = texto(desenhar('EscolhaFixa', { t: t(), total: 1, sumidos: 1 }))
  assert.ok(lido.includes(t().ia.geracao.alvosSumidos(1)))
  assert.ok(lido.includes(t().ia.geracao.alvosFixos), 'e como trocá-lo')
  assert.ok(!texto(desenhar('EscolhaFixa', { t: t(), total: 1 })).includes(t().ia.geracao.alvosSumidos(1)))
})

test('web-5: no Testar, a região viva é só a linha de situação', () => {
  const html = desenhar('MockTryPanel', { collectionId: 'c1', code: 'function handle() {}', method: 'GET', path: '/', idPrefixo: 'z' })
  const vivas = html.match(/<[a-z]+ [^>]*aria-live[^>]*>/g) ?? []
  assert.equal(vivas.length, 1)
  assert.match(vivas[0], /^<p /, 'um parágrafo, que não guarda corpo, headers nem logs')
  const resultado: MockTryResult = {
    response: { status: 201, headers: [], body: 'CORPO-GRANDE', bodyTruncated: false, delayMs: 0 },
    error: null,
    logs: ['LOG'],
    state: '{}',
    durationMs: 3,
  }
  const linha = situacaoDoTeste(t(), resultado)
  assert.ok(linha.includes('201 Created'))
  assert.ok(!linha.includes('CORPO-GRANDE') && !linha.includes('LOG'))
})

test('web-5: na aba Mock, o estado atual fica fora da região viva', () => {
  const html = desenhar('EstadoAtual', {
    t: t(),
    atual: { running: true, state: '{"x":"ESTADO-GRANDE"}', bytes: 22 },
    erro: null,
    estadoNaTela: { texto: '{"x":"ESTADO-GRANDE"}', cortado: false },
  })
  const viva = html.match(/<p role="status" aria-live="polite"[^>]*>(.*?)<\/p>/)?.[1] ?? ''
  assert.ok(viva.includes(t().fluxos.servidorMock.estadoNoAr('22 B')), viva)
  assert.ok(!viva.includes('ESTADO-GRANDE'))
  assert.ok(html.includes('ESTADO-GRANDE'), 'mas continua à vista')
  assert.equal((html.match(/aria-live/g) ?? []).length, 1)

  // Com o servidor desligado o estado é o inicial, que já está no editor acima.
  const desligado = desenhar('EstadoAtual', {
    t: t(),
    atual: { running: false, state: '{"x":"ESTADO-GRANDE"}', bytes: 22 },
    erro: null,
    estadoNaTela: { texto: '{"x":"ESTADO-GRANDE"}', cortado: false },
  })
  assert.ok(texto(desligado).includes(t().fluxos.servidorMock.estadoDesligado))
  assert.ok(!desligado.includes('ESTADO-GRANDE'), 'não repete o JSON')
})

test('C3: com stateError, a resposta é sucesso e o aviso fica na parte do estado', () => {
  const resultado: MockTryResult = {
    response: { status: 200, headers: [], body: 'ok', bodyTruncated: false, delayMs: 0 },
    error: null,
    logs: [],
    state: '',
    stateError: { kind: 'runtime', message: 'o estado atual não pôde ser serializado: BigInt', line: 0, column: 0 },
    durationMs: 2,
  }
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const html = desenhar('ResultadoDoTeste', { t: t(), resultado })
    const lido = texto(html)
    const l = t().fluxos.testeDeMock
    assert.ok(lido.includes('200 OK'), idioma)
    assert.ok(lido.includes(l.estadoIlegivel), idioma)
    assert.ok(lido.includes('BigInt'), idioma)
    assert.ok(!lido.includes(l.erros.runtime), `${idioma}: não vira erro da chamada`)
    assert.ok(!/text-destructive/.test(html), `${idioma}: nada em vermelho`)
    assert.ok(situacaoDoTeste(t(), resultado).includes(l.estadoIlegivel), idioma)
  }
})

test('a referência do código cita as APIs que não existem, os substitutos e o host', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const lido = texto(desenhar('ReferenciaDoManipulador'))
    for (const nome of ['atob', 'btoa', 'URLSearchParams', 'TextEncoder', 'structuredClone', 'crypto', 'queueMicrotask', 'ctx.uuid()', 'JSON.parse(JSON.stringify(x))']) {
      assert.ok(lido.includes(nome), `${idioma}: ${nome}`)
    }
    assert.ok(/\bhost\b/.test(t().fluxos.manipulador.headers), `${idioma}: req.headers traz o host`)
  }
})

test('coe-8: o botão da lista usa o texto da geração, e a chave duplicada não existe mais', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    assert.ok(!('gerarComIA' in i18n.textosDe(idioma).fluxos.listaDeMocks), idioma)
  }
})

test('coe-7: o menu de uma requisição oferece "Gerar mock com IA", inclusive em coleção sincronizada', () => {
  assert.deepEqual(acoesDaRequisicao(false, true), ['duplicar', 'gerarCodigo', 'gerarMock'])
  assert.deepEqual(acoesDaRequisicao(true, true), ['gerarCodigo', 'gerarMock'], 'somente leitura: sem duplicar, com gerar mock')
  assert.deepEqual(acoesDaRequisicao(false, false), ['duplicar', 'gerarCodigo'])
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    assert.ok(i18n.textosDe(idioma).navegacao.arvore.gerarMockComIA, idioma)
  }
})
