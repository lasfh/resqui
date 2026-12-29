// Ligação ao vivo do console de um serviço (hooks/workspace/use-servico-ao-vivo.ts)
// com fetch falso: reset após reinício do Resqui, desistência com "Tentar de novo"
// e reconexão por buraco de `seq`.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer, type ViteDevServer } from 'vite'
import type * as AoVivo from '../../src/hooks/workspace/use-servico-ao-vivo.ts'
import type * as Console from '../../src/lib/console-do-servico.ts'

const WEB = fileURLToPath(new URL('../..', import.meta.url))
const cache = mkdtempSync(join(tmpdir(), 'resqui-servicos-ao-vivo-vite-'))
let vite: ViteDevServer
let aoVivo: typeof AoVivo
let consoleDoServico: typeof Console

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
  aoVivo = (await vite.ssrLoadModule('/src/hooks/workspace/use-servico-ao-vivo.ts')) as typeof AoVivo
  consoleDoServico = (await vite.ssrLoadModule('/src/lib/console-do-servico.ts')) as typeof Console
})

const fetchOriginal = globalThis.fetch
const soltar: (() => void)[] = []
afterEach(() => {
  for (const s of soltar.splice(0)) s()
  globalThis.fetch = fetchOriginal
})

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

/** O texto de um SSE com os eventos dados, como o servidor escreve. */
function sse(eventos: [string, unknown][]): string {
  return eventos.map(([nome, dados]) => `event: ${nome}\ndata: ${JSON.stringify(dados)}\n\n`).join('')
}

/** Um SSE que não acaba até o pedido ser interrompido: a ligação fica aberta. */
function aberto(corpo: string, init?: RequestInit): Response {
  return new Response(
    new ReadableStream({
      start(controle) {
        controle.enqueue(new TextEncoder().encode(corpo))
        init?.signal?.addEventListener('abort', () => controle.error(new DOMException('parou', 'AbortError')))
      },
    }),
    { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
  )
}

/** Um fetch falso que responde cada pedido com a próxima resposta da fila e guarda as URLs. */
function fetchFalso(respostas: ((init?: RequestInit) => Response)[]) {
  const urls: string[] = []
  globalThis.fetch = (async (entrada: RequestInfo | URL, init?: RequestInit) => {
    urls.push(String(entrada))
    const r = respostas.shift()
    return r ? r(init) : aberto('', init)
  }) as typeof fetch
  return urls
}

const erro = (status: number) => () =>
  new Response(JSON.stringify({ error: 'não' }), { status, headers: { 'Content-Type': 'application/json' } })

/** Espera até `cond` valer (o laço é assíncrono e desenha a cada 100 ms). */
async function ate(cond: () => boolean, oQue: string) {
  for (let i = 0; i < 100; i++) {
    if (cond()) return
    await new Promise((r) => setTimeout(r, 20))
  }
  assert.fail(`não aconteceu: ${oQue}`)
}

test('a página de antes do reinício: o after velho recebe reset e o console enche de novo do 1', async () => {
  // O console guardado da sessão anterior do Resqui, em 3000.
  let c = consoleDoServico.consoleVazio()
  c = consoleDoServico.aplicarEventos(c, [{ event: 'log', data: { seq: 3000, t: '', src: 'stdout', text: 'velha' } }])
  consoleDoServico.guardarConsole('svc-reset', c)
  const urls = fetchFalso([
    (init) =>
      aberto(
        sse([
          ['state', { serviceId: 'svc-reset', state: 'starting', since: '' }],
          ['reset', {}],
          ['log', { seq: 1, t: '', src: 'resqui', text: 'Iniciando…' }],
          ['log', { seq: 2, t: '', src: 'stdout', text: 'listening on 0.0.0.0:8080' }],
        ]),
        init,
      ),
  ])
  soltar.push(aoVivo.assinarAoVivo('svc-reset', () => {}))
  await ate(() => aoVivo.estadoAoVivo('svc-reset').console.ultimo === 2, 'as linhas da sessão nova')
  assert.equal(urls[0], '/api/services/svc-reset/events?after=3000')
  assert.deepEqual(
    aoVivo.estadoAoVivo('svc-reset').console.linhas.map((l) => l.text),
    ['Iniciando…', 'listening on 0.0.0.0:8080'],
    'a linha velha saiu e as novas não foram tomadas por repetidas',
  )
})

test('um buraco no seq ao vivo reconecta com o after da última linha contígua (continua valendo)', async () => {
  const urls = fetchFalso([
    (init) =>
      aberto(
        sse([
          ['state', { serviceId: 'svc-buraco', state: 'ready', since: '' }],
          ['log', { seq: 1, t: '', src: 'stdout', text: 'um' }],
          ['log', { seq: 2, t: '', src: 'stdout', text: 'dois' }],
          ['log', { seq: 9, t: '', src: 'stdout', text: 'nove' }],
        ]),
        init,
      ),
    (init) =>
      aberto(
        sse([
          ['state', { serviceId: 'svc-buraco', state: 'ready', since: '' }],
          ['log', { seq: 3, t: '', src: 'stdout', text: 'três' }],
        ]),
        init,
      ),
  ])
  soltar.push(aoVivo.assinarAoVivo('svc-buraco', () => {}))
  await ate(() => urls.length >= 2, 'a reconexão')
  assert.equal(urls[1], '/api/services/svc-buraco/events?after=2')
  await ate(() => aoVivo.estadoAoVivo('svc-buraco').console.ultimo === 3, 'a linha 3')
})

test('o dropped no meio da ligação reconecta e traz do anel as linhas puladas, sem contá-las como descartadas', async () => {
  // O pulo da fila cheia chega como `dropped` antes da linha seguinte.
  // A ligação nova, com o after da última contígua, recebe o que faltava; o
  // `dropped` de abertura dela (o que o anel já descartou) é o único que conta.
  const urls = fetchFalso([
    (init) =>
      aberto(
        sse([
          ['state', { serviceId: 'svc-pulo', state: 'ready', since: '' }],
          ['dropped', { n: 10 }],
          ['log', { seq: 11, t: '', src: 'stdout', text: 'onze' }],
          ['log', { seq: 12, t: '', src: 'stdout', text: 'doze' }],
          ['dropped', { n: 3 }],
          ['log', { seq: 16, t: '', src: 'stdout', text: 'dezesseis' }],
        ]),
        init,
      ),
    (init) =>
      aberto(
        sse([
          ['state', { serviceId: 'svc-pulo', state: 'ready', since: '' }],
          ['log', { seq: 13, t: '', src: 'stdout', text: 'treze' }],
          ['log', { seq: 14, t: '', src: 'stdout', text: 'catorze' }],
          ['log', { seq: 15, t: '', src: 'stdout', text: 'quinze' }],
          ['log', { seq: 16, t: '', src: 'stdout', text: 'dezesseis' }],
        ]),
        init,
      ),
  ])
  soltar.push(aoVivo.assinarAoVivo('svc-pulo', () => {}))
  await ate(() => aoVivo.estadoAoVivo('svc-pulo').console.ultimo === 16, 'a linha 16')
  assert.equal(urls[1], '/api/services/svc-pulo/events?after=12', 'reconecta com a última contígua')
  const c = aoVivo.estadoAoVivo('svc-pulo').console
  assert.deepEqual(
    c.linhas.map((l) => l.seq),
    [11, 12, 13, 14, 15, 16],
    'nenhum buraco',
  )
  assert.equal(c.descartadas, 10, 'só o dropped de abertura conta')
})

test('o console que desistiu diz por quê e o "Tentar de novo" abre outra ligação (tela-9)', async () => {
  const urls = fetchFalso([
    erro(403),
    (init) => aberto(sse([['state', { serviceId: 'svc-desistiu', state: 'ready', since: '' }]]), init),
  ])
  soltar.push(aoVivo.assinarAoVivo('svc-desistiu', () => {}))
  await ate(() => aoVivo.estadoAoVivo('svc-desistiu').desistiu === 'recusado', 'a desistência')
  // Desistiu de verdade: nenhum pedido a mais enquanto ninguém pede.
  await new Promise((r) => setTimeout(r, 700))
  assert.equal(urls.length, 1, 'não tenta de novo sozinho')
  assert.equal(aoVivo.estadoAoVivo('svc-desistiu').conectado, false)

  aoVivo.reconectarServico('svc-desistiu')
  assert.equal(aoVivo.estadoAoVivo('svc-desistiu').desistiu, undefined, 'a frase sai na hora')
  await ate(() => aoVivo.estadoAoVivo('svc-desistiu').conectado, 'a ligação nova')
  assert.equal(urls.length, 2)
})

test('o 404 e o 503 também desistem, cada um com o seu motivo', async () => {
  fetchFalso([erro(404)])
  soltar.push(aoVivo.assinarAoVivo('svc-404', () => {}))
  await ate(() => aoVivo.estadoAoVivo('svc-404').desistiu === 'removido', 'o 404')
  assert.equal(aoVivo.estadoAoVivo('svc-404').removido, true, 'a aba confere e fecha')

  fetchFalso([erro(503)])
  soltar.push(aoVivo.assinarAoVivo('svc-503', () => {}))
  await ate(() => aoVivo.estadoAoVivo('svc-503').desistiu === 'indisponivel', 'o 503')
})
