// Desenha o painel da resposta, os testes e o console em texto, sem DOM e sem
// porta, nos três idiomas: o Vite do projeto transforma o TSX e resolve o
// alias `@`, e o react-dom/server devolve o HTML. O idioma é trocado pela cópia
// do módulo i18n que o próprio Vite carregou — a mesma que os componentes leem.
import assert from 'node:assert/strict'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type FunctionComponent } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import { toast } from 'sonner'
import type * as I18n from '../../src/i18n/index.ts'
import type { ConsoleEntry, ResponseModel, ScriptReport, TestResult } from '../../src/lib/types.ts'
import { achar, comTexto, doComponente, elementos, montar, textoDe } from '../lib/raso.ts'

const WEB = fileURLToPath(new URL('../../', import.meta.url))
let vite: ViteDevServer
let i18n: typeof I18n
// Os componentes vêm do Vite, sem tipo: as props são conferidas pelo tsc nos
// próprios arquivos, e aqui só se desenha.
let ResponseView: FunctionComponent<Record<string, unknown>>
let TestResults: FunctionComponent<Record<string, unknown>>
let ScriptConsole: FunctionComponent<Record<string, unknown>>
let CookieTable: FunctionComponent<Record<string, unknown>>
let BodyView: FunctionComponent<Record<string, unknown>>
let HeaderTable: FunctionComponent<Record<string, unknown>>
let WSMessages: FunctionComponent<Record<string, unknown>>
let SSEEvents: FunctionComponent<Record<string, unknown>>
let ConsoleTabLabel: FunctionComponent<Record<string, unknown>>
let CookieJar: FunctionComponent<Record<string, unknown>>
let ExamplesPanel: FunctionComponent<Record<string, unknown>>
let SaveExampleDialog: FunctionComponent<Record<string, unknown>>

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    logLevel: 'silent',
    // O cache do Vite fica fora do repositório: o teste não escreve nada nele.
    cacheDir: join(tmpdir(), 'resqui-testes-vite'),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
  ;({ ResponseView, CookieTable, BodyView, HeaderTable } = await vite.ssrLoadModule('/src/components/response-view.tsx'))
  ;({ TestResults } = await vite.ssrLoadModule('/src/components/test-results.tsx'))
  ;({ WSMessages } = await vite.ssrLoadModule('/src/components/ws-messages.tsx'))
  ;({ SSEEvents } = await vite.ssrLoadModule('/src/components/sse-events.tsx'))
  ;({ ScriptConsole, ConsoleTabLabel } = await vite.ssrLoadModule('/src/components/script-console.tsx'))
  ;({ CookieJar } = await vite.ssrLoadModule('/src/components/cookie-jar.tsx'))
  ;({ ExamplesPanel } = await vite.ssrLoadModule('/src/components/examples-panel.tsx'))
  ;({ SaveExampleDialog } = await vite.ssrLoadModule('/src/components/save-example-dialog.tsx'))
})

after(async () => {
  i18n?.definirIdioma('pt-BR')
  await vite?.close()
})

const desenhar = (c: FunctionComponent<Record<string, unknown>>, props: Record<string, unknown>) =>
  renderToStaticMarkup(createElement(c, props))

// Uma resposta binária e cortada, com cookie: passa pela maior parte dos
// textos do painel numa tacada só. O painel da conexão e as abas fechadas não
// são desenhados enquanto não abrem; a tabela de cookies vai à parte.
const resposta = {
  status: 200,
  statusText: '200 OK',
  headers: {},
  body: 'AAAA',
  bodyBase64: true,
  bodyTruncated: true,
  contentType: 'application/octet-stream',
  size: 2048,
  durationMs: 12,
  cookies: [{ name: 'sid', value: '1', raw: 'sid=1', path: '/', maxAge: -1 }],
  network: { httpVersion: 'HTTP/1.1', reused: true },
  request: { method: 'GET', url: 'https://api.exemplo.test/', headers: {} },
} as unknown as ResponseModel

const testes: TestResult[] = [
  { name: 'ok', passed: true, phase: 'test' },
  { name: '', passed: false, error: 'expected 1 to equal 2', phase: 'test' },
  { name: 'depois', passed: true, skipped: true, phase: 'test' },
]
const relato: ScriptReport = {
  skipped: true,
  preRequestError: 'ReferenceError: x is not defined (line 3, column 7)',
  warnings: ['aviso do servidor'],
  changes: [{ scope: 'environment', key: 'token', unset: true }],
} as ScriptReport
const linhas: ConsoleEntry[] = [{ level: 'warn', message: 'cuidado', phase: 'prerequest', elapsedMs: 1 }]

const desenharTudo = () =>
  [
    desenhar(ResponseView, { response: resposta }),
    desenhar(CookieTable, { cookies: resposta.cookies, onUse: () => {} }),
    desenhar(TestResults, { tests: testes, script: relato, onIrParaScript: () => {} }),
    desenhar(ScriptConsole, { entries: linhas }),
  ].join('\n')

test('em pt-BR o painel mostra o texto de sempre', () => {
  i18n.definirIdioma('pt-BR')
  const html = desenharTudo()
  for (const esperado of [
    'O corpo é binário e não pode ser mostrado aqui. Só o começo foi guardado.',
    '>Body<',
    '>Enviado<',
    'tamanho',
    'remove o cookie',
    'Adicionar este cookie à requisição',
    'Erro no script de pré-requisição',
    'linha 3, coluna 7',
    'O script de pré-requisição cancelou o envio com <code class="font-mono">pm.execution.skipRequest()</code>.',
    '1 de 2 aprovados · 1 pulado',
    'Variáveis alteradas',
    'Ambiente',
    'sem nome',
    'Escrita no script de pré-requisição',
    '>pré<',
  ]) {
    assert.ok(html.includes(esperado), `faltou: ${esperado}`)
  }
})

test('em inglês e espanhol nada do português sobra na tela', () => {
  i18n.definirIdioma('en')
  const en = desenharTudo()
  for (const esperado of [
    'The body is binary and cannot be shown here. Only the beginning was kept.',
    '>Body<',
    '>Sent<',
    'Error in the pre-request script',
    'line 3, column 7',
    '1 of 2 passed · 1 skipped',
    'Environment',
    'untitled',
    'removes the cookie',
    'Logged by the pre-request script',
  ]) {
    assert.ok(en.includes(esperado), `faltou: ${esperado}`)
  }

  i18n.definirIdioma('es')
  const es = desenharTudo()
  for (const esperado of [
    'El cuerpo es binario y no se puede mostrar aquí. Solo se guardó el comienzo.',
    'Error en el script de pre-solicitud',
    'línea 3, columna 7',
    '1 de 2 aprobadas · 1 omitida',
    'Entorno',
    'quita la cookie',
    'Pruebas de la fase Post-respuesta',
  ]) {
    assert.ok(es.includes(esperado), `faltou: ${esperado}`)
  }

  // Palavras que só o português da tela tem; o que vem do servidor e do
  // usuário ("aviso do servidor", "cuidado") fica fora da conta.
  // "Enviado" e "Usar" também são espanhol, e ficam fora da lista desta língua.
  const portugues: [string, string, RegExp][] = [
    ['en', en, /Resposta|Corpo|Enviado|Usar|aprovad|pulad|Erro no|Variáveis alteradas|Escrita no|tamanho|remove o cookie|sem nome/],
    ['es', es, /Resposta|Corpo|aprovad|pulad|Erro no|Variáveis alteradas|Escrita no|tamanho|remove o cookie|sem nome/],
  ]
  for (const [idioma, html, palavras] of portugues) {
    const texto = html.replace(/<[^>]+>/g, ' ').replace(/aviso do servidor|cuidado|depois/g, '')
    assert.doesNotMatch(texto, palavras, idioma)
  }
})

/** O texto visível, sem as marcas. */
const visivel = (html: string) => html.replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ').trim()

const json = {
  ...resposta,
  body: '{"id":1}',
  bodyBase64: false,
  bodyTruncated: false,
  contentType: 'application/json',
} as unknown as ResponseModel

test('a linha do status só mostra o tempo e o tamanho que foram medidos', () => {
  i18n.definirIdioma('pt-BR')
  const comum = visivel(desenhar(ResponseView, { response: json }))
  assert.match(comum, /tempo 12 ms tamanho 2 KB/)

  // Um exemplo salvo tem status e corpo, e nunca foi medido.
  const exemplo = visivel(desenhar(ResponseView, { response: { ...json, durationMs: 0 } }))
  assert.doesNotMatch(exemplo, /tempo/)
  assert.match(exemplo, /tamanho 2 KB/)

  // 204 é resposta: o tamanho zero é informação.
  const semCorpo = visivel(desenhar(ResponseView, { response: { ...json, status: 204, body: '', size: 0 } }))
  assert.match(semCorpo, /tamanho 0 B/)
  assert.match(semCorpo, /Resposta sem corpo\./)

  // Na falha o tempo fica (diz quanto se esperou), e não houve resposta.
  const falha = { ...json, status: 0, statusText: '', body: '', size: 0, error: 'connection refused' }
  const texto = visivel(desenhar(ResponseView, { response: falha }))
  assert.match(texto, /tempo 12 ms/)
  assert.doesNotMatch(texto, /tamanho|Resposta sem corpo|Headers 0/)

  const naoEnviada = visivel(desenhar(ResponseView, { response: { ...falha, error: '', durationMs: 0 } }))
  assert.match(naoEnviada, /Não enviada/)
  assert.doesNotMatch(naoEnviada, /tempo|tamanho/)
})

test('uma resposta em HTTP/3 mostra a versão na linha do status e a leva às fases do tempo', () => {
  i18n.definirIdioma('pt-BR')
  const h3 = {
    ...json,
    timings: { connect: 7, firstByte: 5 },
    network: { httpVersion: 'HTTP/3', tlsVersion: 'TLS 1.3', certExpiresAt: '' },
  }
  assert.match(visivel(desenhar(ResponseView, { response: h3 })), /HTTP\/3 · TLS 1\.3/)

  // As fases ficam num menu fechado, que não é desenhado: confere-se o que o botão recebe.
  // O ResponseView é um memo: a função dele está em `type`.
  const { type: Vista } = ResponseView as unknown as { type: (p: Record<string, unknown>) => unknown }
  const botao = doComponente(montar(Vista).desenhar({ response: h3 }), 'TimingButton')
  assert.equal(botao.props.httpVersion, 'HTTP/3')
  assert.equal(botao.props.reused, undefined)
})

test('o painel da conexão só afirma texto claro quando a URL enviada não é https nem wss', () => {
  i18n.definirIdioma('pt-BR')
  const { type: Vista } = ResponseView as unknown as { type: (p: Record<string, unknown>) => unknown }
  const painel = (url: string, tlsVersion?: string) => {
    const response = {
      ...json,
      request: { ...json.request, url },
      network: { httpVersion: 'HTTP/1.1', reused: true, tlsVersion, certExpiresAt: '' },
    }
    const html = desenhar(ResponseView, { response })
    // O menu fechado não é desenhado: o conteúdo dele se lê na árvore do componente.
    const el = doComponente(montar(Vista).desenhar({ response }), 'NetworkDetails')
    const arvore = montar(el.type as (p: unknown) => unknown).desenhar(el.props)
    return {
      aberto: html.includes('lucide-lock-open'),
      fechado: /lucide-lock[ "]/.test(html),
      versao: /TLS 1\.3/.test(visivel(html)),
      textoClaro: textoDe(arvore).includes('Sem TLS, o que foi enviado pode ser lido no caminho.'),
      grupoTLS: elementos(arvore).some((e) => e.props.titulo === 'TLS'),
    }
  }

  // A falha em conexão reaproveitada chega sem a versão do TLS.
  const semDetalhes = { aberto: false, fechado: true, versao: false, textoClaro: false, grupoTLS: false }
  assert.deepEqual(painel('https://api.exemplo.test/'), semDetalhes)
  assert.deepEqual(painel('wss://api.exemplo.test/'), semDetalhes)

  const claro = { aberto: true, fechado: false, versao: false, textoClaro: true, grupoTLS: false }
  assert.deepEqual(painel('http://api.exemplo.test/'), claro)
  assert.deepEqual(painel('ws://api.exemplo.test/'), claro)

  const comTLS = { aberto: false, fechado: true, versao: true, textoClaro: false, grupoTLS: true }
  assert.deepEqual(painel('https://api.exemplo.test/', 'TLS 1.3'), comTLS)
})

test('só a resposta que vai ser trocada esmaece, e não o fluxo ou a sessão ao vivo', () => {
  const esmaece = (extra: object) =>
    desenhar(ResponseView, { response: { ...json, ...extra }, running: true }).includes('opacity-60')
  assert.equal(esmaece({}), true)
  assert.equal(esmaece({ stream: true }), false)
  assert.equal(esmaece({ webSocket: true }), false)
})

test('a contagem de eventos e de mensagens aparece uma vez, na aba', () => {
  i18n.definirIdioma('pt-BR')
  const fluxo = visivel(desenhar(ResponseView, { response: { ...json, stream: true, eventCount: 20 } }))
  assert.equal(fluxo.match(/eventos \d+/gi)?.length, 1)
  const sessao = visivel(desenhar(ResponseView, { response: { ...json, webSocket: true, messageCount: 6 } }))
  assert.equal(sessao.match(/mensagens \d+/gi)?.length, 1)
})

test('o modo do corpo mostra o atual, e some quando formatar não muda nada', () => {
  i18n.definirIdioma('pt-BR')
  const grupo = desenhar(BodyView, { response: json })
  assert.match(grupo, /role="group" aria-label="Modo de exibição"/)
  assert.match(grupo, /aria-pressed="true"[^>]*>Formatado</)
  assert.match(grupo, /aria-pressed="false"[^>]*>Original</)

  const cortado = desenhar(BodyView, { response: { ...json, body: '{"id":', bodyTruncated: true } })
  assert.doesNotMatch(cortado, /Modo de exibição/)

  const html = desenhar(BodyView, { response: { ...json, contentType: 'text/html', body: '<p>x</p>' } })
  assert.match(html, /aria-pressed="true"[^>]*>Código</)
  assert.match(html, /aria-pressed="false"[^>]*>Prévia</)
})

test('uma linha enorme quebra para caber; o corpo comum não', () => {
  const texto = (body: string) => desenhar(BodyView, { response: { ...json, contentType: 'text/plain', body } })
  assert.match(texto('x'.repeat(1_000_001)), /<pre class="[^"]*break-all/)
  assert.doesNotMatch(texto('uma linha'), /break-all/)
})

test('cada Set-Cookie fica na sua linha; os outros headers repetidos, na mesma', () => {
  const html = desenhar(HeaderTable, { headers: { 'Set-Cookie': ['a=1', 'b=2'], 'X-Lista': ['c', 'd'] } })
  assert.match(html, /<span class="block">a=1<\/span><span class="block">b=2<\/span>/)
  assert.match(html, />c, d</)
})

test('sem onSend a conversa é só para ler', () => {
  const props = { messages: [], connected: false, total: 0 }
  assert.doesNotMatch(desenhar(WSMessages, props), /<textarea/)
  assert.match(desenhar(WSMessages, { ...props, onSend: () => {} }), /<textarea/)
})

test('o filtro de testes aparece quando há o que separar ou já se está filtrando', () => {
  i18n.definirIdioma('pt-BR')
  const passou = testes.slice(0, 1)
  assert.match(desenhar(TestResults, { tests: testes }), /Filtrar testes/)
  assert.doesNotMatch(desenhar(TestResults, { tests: passou }), /Filtrar testes/)
  assert.match(desenhar(TestResults, { tests: passou, filtro: 'reprovados' }), /Filtrar testes/)
})

test('a posição do erro de script aparece só no título', () => {
  i18n.definirIdioma('pt-BR')
  const html = visivel(desenhar(TestResults, { tests: [], script: relato }))
  assert.match(html, /linha 3, coluna 7/)
  assert.match(html, /ReferenceError: x is not defined/)
  assert.doesNotMatch(html, /\(line 3/)
})

type Props = Record<string, unknown>
type Raso = (props: Props) => unknown

test('o filtro de testes não some no clique que volta a "Todos"', () => {
  i18n.definirIdioma('pt-BR')
  const painel = montar<Props>(TestResults as unknown as Raso)
  const filtro = (arvore: unknown) => elementos(arvore).some((e) => e.props['aria-label'] === 'Filtrar testes')
  const botao = (arvore: unknown, nome: string) =>
    achar(arvore, (e) => e.type === 'button' && textoDe(e).startsWith(nome), nome).props.onClick as () => void

  botao(painel.desenhar({ tests: testes }), 'Reprovados')()
  // Reenviou, e agora tudo passou: o filtro ficou em "Reprovados".
  const passou = testes.slice(0, 1)
  const vazio = painel.desenhar({ tests: passou })
  assert.match(textoDe(vazio), /Nenhum teste reprovado\./)
  botao(vazio, 'Todos')()
  assert.ok(filtro(painel.desenhar({ tests: passou })), 'o botão clicado continua na tela, com o foco')

  // Num painel em que ninguém filtrou, o filtro sem uso continua fora.
  assert.equal(filtro(montar<Props>(TestResults as unknown as Raso).desenhar({ tests: passou })), false)
})

test('a contagem da lista cortada e a da aba saem no formato da língua', () => {
  const evento = { index: 1, data: 'x', elapsedMs: 1 }
  const mensagem = { index: 1, direction: 'in', data: 'x', size: 1, elapsedMs: 1 }
  const muitas = Array.from({ length: 1500 }, () => linhas[0])
  const fluxo = () => visivel(desenhar(SSEEvents, { events: [evento], running: false, total: 3000 }))
  const sessao = () => visivel(desenhar(WSMessages, { messages: [mensagem], connected: false, total: 3000 }))

  i18n.definirIdioma('pt-BR')
  assert.match(fluxo(), /^Mostrando 1 de 3\.000 eventos\./)
  assert.match(sessao(), /^Mostrando 1 de 3\.000 mensagens\./)
  assert.match(visivel(desenhar(ResponseView, { response: { ...json, stream: true, eventCount: 3000 } })), /Eventos 3\.000/)
  assert.match(visivel(desenhar(ResponseView, { response: { ...json, webSocket: true, messageCount: 3000 } })), /Mensagens 3\.000/)
  assert.match(visivel(desenhar(ScriptConsole, { entries: muitas })), /Todos 1\.500 .*Mostrar mais 300 de 1\.200$/)
  assert.equal(visivel(desenhar(ConsoleTabLabel, { entries: muitas })), 'Console 1.500')

  i18n.definirIdioma('en')
  assert.match(fluxo(), /^Showing 1 of 3,000 events\./)
  assert.match(sessao(), /^Showing 1 of 3,000 messages\./)
  i18n.definirIdioma('pt-BR')
})

test('a conexão e as ações formam um grupo só, à direita da linha do status', () => {
  const acoes = createElement('button', null, 'agir')
  const grupo = (html: string) => /<div class="ml-auto [^"]*">(.*?)<\/div>/.exec(html)?.[1] ?? ''
  const comRede = grupo(desenhar(ResponseView, { response: json, acoes }))
  assert.match(comRede, /HTTP\/1\.1/)
  assert.match(comRede, />agir</)
  assert.match(grupo(desenhar(ResponseView, { response: { ...json, network: undefined }, acoes })), />agir</)
})

test('os cookies guardados dizem se vão com a requisição', () => {
  i18n.definirIdioma('pt-BR')
  const jar = (ligado: boolean) => visivel(desenhar(CookieJar, { collectionId: 'c1', ligado, response: null }))
  assert.match(jar(true), /Enviados quando domínio e caminho combinam\./)
  assert.doesNotMatch(jar(true), /Não são enviados/)
  assert.match(jar(false), /Não são enviados nesta requisição\. Para usá-los, ligue “Guardar cookies” em Opções\./)
  assert.doesNotMatch(jar(false), /Enviados quando/)
})

const exemplo = { id: 'ex1', name: 'Certo', status: 200, method: 'GET', url: 'https://x.test' }

test('as ações do exemplo ficam à vista na lista', () => {
  i18n.definirIdioma('pt-BR')
  const html = desenhar(ExamplesPanel, { requestId: 'r1', examples: [exemplo], onChanged: () => {}, renderResponse: () => null })
  for (const nome of ['Renomear o exemplo Certo', 'Criar mock do exemplo Certo', 'Excluir o exemplo Certo']) {
    assert.ok(html.includes(`aria-label="${nome}"`), nome)
  }
  // Escondidas até o mouse passar, ninguém sabia que o exemplo vira mock.
  assert.doesNotMatch(html, /opacity-0/)
})

test('criar mock com o servidor mock desligado diz que falta ligá-lo', async (t) => {
  i18n.definirIdioma('pt-BR')
  const avisos: unknown[] = []
  t.mock.method(toast, 'success', (m: unknown) => avisos.push(m))
  t.mock.method(globalThis, 'fetch', async () => Response.json({ id: 'm1', name: 'Certo', method: 'GET', path: '/certo' }))

  const criar = async (servidorMockDesligado: boolean | undefined) => {
    const criado = new Promise((ok) => {
      const arvore = montar<Props>(ExamplesPanel as unknown as Raso).desenhar({
        requestId: 'r1',
        examples: [exemplo],
        onChanged: () => {},
        onMockCreated: ok,
        servidorMockDesligado,
        renderResponse: () => null,
      })
      const botao = achar(arvore, (e) => e.props['aria-label'] === 'Criar mock do exemplo Certo', 'Criar mock')
      ;(botao.props.onClick as () => void)()
    })
    await criado
    return avisos.pop()
  }
  assert.equal(await criar(true), 'Mock criado. Ligue o servidor mock para usá-lo.')
  assert.equal(await criar(false), 'Mock criado em GET /certo.')
  // Sem saber do servidor, não se afirma que está desligado.
  assert.equal(await criar(undefined), 'Mock criado em GET /certo.')
})

test('o diálogo de salvar exemplo dá um aviso só sobre o corpo', () => {
  i18n.definirIdioma('pt-BR')
  const notas = (extra: object) => {
    const response = { ...json, ...extra }
    const dialogo = montar<Props>(SaveExampleDialog as unknown as Raso).desenhar({
      open: true,
      requestId: 'r1',
      response,
      onOpenChange: () => {},
      onSaved: () => {},
    })
    // O formulário só existe com o diálogo aberto; o portal do Radix não se
    // desenha no servidor, e por isso ele é montado à parte.
    const form = doComponente(dialogo, 'SaveExampleForm')
    const arvore = montar<Props>(form.type as unknown as Raso).desenhar(form.props)
    assert.ok(comTexto(arvore, 'Salvar exemplo'))
    return elementos(arvore)
      .filter((e) => e.type === 'p')
      .map((e) => textoDe(e))
  }
  assert.deepEqual(notas({}), [])
  assert.deepEqual(notas({ bodyTruncated: true }), ['O corpo está cortado. O exemplo guarda só o começo.'])
  // Grande e cortado: só o do limite, que já diz o que fica.
  assert.deepEqual(notas({ body: 'x'.repeat(2 * 1024 * 1024), bodyTruncated: true }), [
    'O corpo tem 2 MB. O exemplo guarda só até 1 MB.',
  ])
  // Um binário não vai, cortado ou não.
  assert.deepEqual(notas({ body: 'AAAA', bodyBase64: true, bodyTruncated: true }), [
    'O corpo é binário e fica fora do exemplo.',
  ])
})
