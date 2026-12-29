// Console do serviço (lib/console-do-servico.ts) e leitura do SSE
// `GET /api/services/{id}/events?after=` (lib/api-servicos.ts) com fetch falso.
import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { definirIdioma } from '../../src/i18n/index.ts'
import { ApiError } from '../../src/lib/api.ts'
import { acompanharServico, eventoDoServico, statusLido } from '../../src/lib/api-servicos.ts'
import {
  MAX_LINHAS_DO_CONSOLE,
  aplicarEvento,
  aplicarEventos,
  consoleComoTexto,
  consoleGuardado,
  consoleVazio,
  contarPorFonte,
  esquecerConsole,
  filtrarLinhas,
  guardarConsole,
  limparConsole,
  seguirSeq,
} from '../../src/lib/console-do-servico.ts'
import type { ServiceEvent, ServiceLogLine } from '../../src/lib/servicos-types.ts'

const fetchOriginal = globalThis.fetch
afterEach(() => {
  globalThis.fetch = fetchOriginal
  definirIdioma('pt-BR')
})

function linha(seq: number, src: ServiceLogLine['src'] = 'stdout', text = `linha ${seq}`): ServiceEvent {
  return { event: 'log', data: { seq, t: '2026-12-21T10:00:00Z', src, text } }
}

/** O texto de um SSE com os eventos dados, como o servidor escreve. */
function sse(eventos: [string, unknown][], comentario = true): string {
  const corpo = eventos.map(([nome, dados]) => `event: ${nome}\ndata: ${JSON.stringify(dados)}\n\n`).join('')
  return comentario ? `: ping\n\n${corpo}` : corpo
}

/** Um fetch falso que responde cada pedido com o próximo corpo SSE da fila e guarda as URLs pedidas. */
function fetchFalso(respostas: (string | { status: number; corpo: unknown })[]) {
  const urls: string[] = []
  const cabecalhos: Headers[] = []
  globalThis.fetch = (async (entrada: RequestInfo | URL, init?: RequestInit) => {
    urls.push(String(entrada))
    cabecalhos.push(new Headers(init?.headers))
    const r = respostas.shift() ?? ''
    if (typeof r !== 'string') {
      return new Response(JSON.stringify(r.corpo), { status: r.status, headers: { 'Content-Type': 'application/json' } })
    }
    return new Response(r, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
  }) as typeof fetch
  return { urls, cabecalhos }
}

test('o estado vem primeiro, as linhas entram em ordem e o `ultimo` acompanha o seq', () => {
  let c = consoleVazio()
  c = aplicarEvento(c, { event: 'state', data: { serviceId: 's', state: 'starting', since: '' } })
  c = aplicarEventos(c, [linha(1), linha(2, 'stderr'), linha(3, 'resqui')])
  assert.equal(c.status?.state, 'starting')
  assert.deepEqual(
    c.linhas.map((l) => l.seq),
    [1, 2, 3],
  )
  assert.equal(c.ultimo, 3)
})

test('a linha que já se viu não entra de novo (uma reconexão com after velho)', () => {
  let c = aplicarEventos(consoleVazio(), [linha(1), linha(2)])
  c = aplicarEventos(c, [linha(2), linha(1), linha(3)])
  assert.deepEqual(
    c.linhas.map((l) => l.seq),
    [1, 2, 3],
  )
})

test('dropped soma as linhas que o anel descartou; limpar a tela não volta o `after`', () => {
  let c = aplicarEventos(consoleVazio(), [{ event: 'dropped', data: { n: 40 } }, linha(41), { event: 'dropped', data: { n: 2 } }])
  assert.equal(c.descartadas, 42)
  c = limparConsole(c)
  assert.equal(c.linhas.length, 0)
  assert.equal(c.descartadas, 0)
  assert.equal(c.ultimo, 41, 'a próxima reconexão continua de onde parou')
})

test('seguirSeq: linha contígua avança; dropped avança sem buraco; linha que pula é buraco', () => {
  assert.deepEqual(seguirSeq(0, linha(1039)), { visto: 1039, buraco: false }, 'a primeira ligação começa de qualquer seq')
  assert.deepEqual(seguirSeq(10, linha(11)), { visto: 11, buraco: false })
  assert.deepEqual(seguirSeq(10, linha(9)), { visto: 10, buraco: false }, 'linha repetida não volta o visto')
  assert.deepEqual(seguirSeq(10, { event: 'dropped', data: { n: 30 } }), { visto: 40, buraco: false })
  assert.deepEqual(seguirSeq(40, linha(41)), { visto: 41, buraco: false }, 'depois do dropped, o backlog segue')
  assert.deepEqual(seguirSeq(4826, linha(4932)), { visto: 4826, buraco: true }, 'o pulo da fila cheia (medido)')
  const estado = { event: 'state', data: { serviceId: 's', state: 'ready', since: '' } } as ServiceEvent
  assert.deepEqual(seguirSeq(5, estado), { visto: 5, buraco: false })
})

test('seguirSeq: o dropped depois de uma linha da ligação é o pulo da fila cheia, e é buraco', () => {
  // O servidor avisa com `dropped` as linhas que pulou para um assinante
  // lento; elas ainda estão no anel. Medido no navegador: tomadas como
  // descartadas, 6000 linhas de uma vez deixavam 80 buracos no console e a
  // frase "1741 linhas antigas saíram", com o anel inteiro no servidor.
  const pulo = { event: 'dropped', data: { n: 36 } } as const
  assert.deepEqual(seguirSeq(3295, pulo, true), { visto: 3295, buraco: true }, 'no meio da ligação: reconecta')
  assert.deepEqual(seguirSeq(3295, pulo, false), { visto: 3331, buraco: false }, 'na abertura: o anel já descartou')
  assert.deepEqual(seguirSeq(0, pulo), { visto: 36, buraco: false }, 'sem dizer, é o da abertura (como antes)')
})

test('o console da tela guarda no máximo as 5000 linhas mais novas', () => {
  const eventos = Array.from({ length: MAX_LINHAS_DO_CONSOLE + 10 }, (_, i) => linha(i + 1))
  const c = aplicarEventos(consoleVazio(), eventos)
  assert.equal(c.linhas.length, MAX_LINHAS_DO_CONSOLE)
  assert.equal(c.linhas[0].seq, 11)
  assert.equal(c.ultimo, MAX_LINHAS_DO_CONSOLE + 10)
})

test('filtro por fonte e por texto, sem diferença de caixa; contagem por fonte', () => {
  const c = aplicarEventos(consoleVazio(), [
    linha(1, 'stdout', 'Servidor ouvindo'),
    linha(2, 'stderr', 'Erro: EADDRINUSE'),
    linha(3, 'request', 'GET /hello 200 1.2 ms 18 B'),
    linha(4, 'resqui', 'Iniciando… esperando a porta 8080.'),
  ])
  const todas = new Set(['stdout', 'stderr', 'resqui', 'request'] as const)
  assert.deepEqual(
    filtrarLinhas(c.linhas, todas, 'erro').map((l) => l.seq),
    [2],
  )
  assert.deepEqual(
    filtrarLinhas(c.linhas, new Set(['request'] as const), '').map((l) => l.seq),
    [3],
  )
  assert.deepEqual(contarPorFonte(c.linhas), { stdout: 1, stderr: 1, resqui: 1, request: 1 })
  assert.match(consoleComoTexto(c.linhas.slice(2, 3)), /request GET \/hello 200/)
})

test('o console guardado por serviço volta na próxima vez e some quando o serviço sai', () => {
  const c = aplicarEventos(consoleVazio(), [linha(7)])
  guardarConsole('svc-guardado', c)
  assert.equal(consoleGuardado('svc-guardado').ultimo, 7)
  esquecerConsole('svc-guardado')
  assert.equal(consoleGuardado('svc-guardado').ultimo, 0)
})

test('os eventos lidos do SSE: os três nomes; o resto, e o JSON que não se lê, viram null', () => {
  assert.deepEqual(eventoDoServico('dropped', '{"n":3}'), { event: 'dropped', data: { n: 3 } })
  assert.equal(eventoDoServico('dropped', '{"n":0}'), null)
  assert.equal(eventoDoServico('outro', '{}'), null)
  assert.equal(eventoDoServico('log', '{'), null)
  assert.equal(eventoDoServico('log', '{"text":"sem seq"}'), null)
  assert.deepEqual(eventoDoServico('log', '{"seq":5,"t":"x","src":"stranho","text":"oi"}'), {
    event: 'log',
    data: { seq: 5, t: 'x', src: 'resqui', text: 'oi' },
  })
  const estado = statusLido(
    { serviceId: 'a', state: 'exited', reason: 'exit', exitCode: 0, readyMs: -1, engine: 'outro', detail: 7 },
    'a',
  )
  assert.deepEqual(estado, { serviceId: 'a', state: 'exited', since: '', reason: 'exit', exitCode: 0 })
})

test('acompanhar pede o SSE com o after, o Accept e o idioma, e entrega na ordem', async () => {
  definirIdioma('es')
  const { urls, cabecalhos } = fetchFalso([
    sse([
      ['state', { serviceId: 'svc 1', state: 'ready', since: '2026-12-21T10:00:00Z', readyMs: 300 }],
      ['log', { seq: 12, t: '2026-12-21T10:00:00Z', src: 'stdout', text: 'listening on 0.0.0.0:8080' }],
      ['dropped', { n: 2 }],
      ['log', { seq: 13, t: '2026-12-21T10:00:01Z', src: 'request', text: 'GET / 200' }],
    ]),
  ])
  const recebidos: ServiceEvent[] = []
  await acompanharServico('svc 1', 11, (e) => recebidos.push(e))
  assert.deepEqual(urls, ['/api/services/svc%201/events?after=11'])
  assert.equal(cabecalhos[0].get('Accept'), 'text/event-stream')
  assert.equal(cabecalhos[0].get('Accept-Language'), 'es')
  assert.deepEqual(
    recebidos.map((e) => e.event),
    ['state', 'log', 'dropped', 'log'],
  )
  const c = aplicarEventos(consoleVazio(), recebidos)
  assert.equal(c.status?.state, 'ready')
  assert.equal(c.ultimo, 13)
  assert.equal(c.descartadas, 2)
})

test('a reconexão continua do after da última linha, sem repetir nada', async () => {
  const { urls } = fetchFalso([
    sse([
      ['state', { serviceId: 's', state: 'starting', since: '' }],
      ['log', { seq: 1, t: '', src: 'resqui', text: 'subindo' }],
      ['log', { seq: 2, t: '', src: 'stdout', text: 'ok' }],
    ]),
    // O servidor manda de novo a partir do after; a 2 viria se o after estivesse errado.
    sse([
      ['state', { serviceId: 's', state: 'ready', since: '' }],
      ['log', { seq: 3, t: '', src: 'stdout', text: 'depois do reinício' }],
    ]),
  ])
  let c = consoleVazio()
  await acompanharServico('s', c.ultimo, (e) => (c = aplicarEvento(c, e)))
  await acompanharServico('s', c.ultimo, (e) => (c = aplicarEvento(c, e)))
  assert.deepEqual(urls, ['/api/services/s/events?after=0', '/api/services/s/events?after=2'])
  assert.deepEqual(
    c.linhas.map((l) => l.text),
    ['subindo', 'ok', 'depois do reinício'],
  )
  assert.equal(c.status?.state, 'ready')
})

test('o 404 de um serviço que saiu sobe como ApiError; interromper não é erro', async () => {
  fetchFalso([{ status: 404, corpo: { error: 'serviço não encontrado' } }])
  await assert.rejects(acompanharServico('s', 0, () => {}), (err: unknown) => err instanceof ApiError && err.status === 404)

  globalThis.fetch = (async (_e: RequestInfo | URL, init?: RequestInit) => {
    // Um SSE que nunca acaba, até o sinal interromper.
    return new Response(
      new ReadableStream({
        start(controle) {
          init?.signal?.addEventListener('abort', () => controle.error(new DOMException('parou', 'AbortError')))
        },
      }),
      { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
    )
  }) as typeof fetch
  const parada = new AbortController()
  const lendo = acompanharServico('s', 0, () => {}, parada.signal)
  parada.abort()
  await lendo
})

// --- reset após reinício do Resqui ---

test('reset esvazia o console e o after; as linhas da sessão nova entram desde o 1', () => {
  // O console de antes do reinício: 3000 linhas vistas, algumas descartadas.
  let c = aplicarEventos(consoleVazio(), [{ event: 'dropped', data: { n: 2 } }, linha(2999), linha(3000)])
  assert.equal(c.ultimo, 3000)
  // Sem o reset, a linha 1 da sessão nova seria tomada por repetida (o defeito).
  assert.equal(aplicarEvento(c, linha(1)), c)
  c = aplicarEventos(c, [
    { event: 'state', data: { serviceId: 's', state: 'starting', since: '' } },
    { event: 'reset', data: {} },
    linha(1, 'resqui', 'Iniciando…'),
    linha(2, 'stdout', 'listening'),
  ])
  assert.deepEqual(
    c.linhas.map((l) => l.text),
    ['Iniciando…', 'listening'],
  )
  assert.equal(c.ultimo, 2, 'a próxima reconexão pede o after da sessão nova')
  assert.equal(c.descartadas, 0, 'as descartadas eram da sessão anterior')
  assert.equal(c.status?.state, 'starting', 'o estado fica')
})

test('seguirSeq: o reset volta a contagem a zero, sem buraco; o dropped e o pulo continuam valendo', () => {
  assert.deepEqual(seguirSeq(3000, { event: 'reset', data: {} }), { visto: 0, buraco: false })
  assert.deepEqual(seguirSeq(0, linha(1)), { visto: 1, buraco: false })
  assert.deepEqual(seguirSeq(1, linha(5)), { visto: 1, buraco: true }, 'o buraco depois do reset também reconecta')
})

test('o evento reset é lido do SSE pelo nome', () => {
  assert.deepEqual(eventoDoServico('reset', '{}'), { event: 'reset', data: {} })
})

test('o SSE com after de outra sessão: state, reset e o backlog do 1 enchem o console de novo', async () => {
  const { urls } = fetchFalso([
    sse([
      ['state', { serviceId: 's', state: 'ready', since: '' }],
      ['reset', {}],
      ['log', { seq: 1, t: '', src: 'stdout', text: 'listening on 8080' }],
      ['log', { seq: 2, t: '', src: 'request', text: 'GET / 200' }],
    ]),
  ])
  let c = aplicarEventos(consoleVazio(), [linha(299), linha(300)])
  await acompanharServico('s', c.ultimo, (e) => (c = aplicarEvento(c, e)))
  assert.deepEqual(urls, ['/api/services/s/events?after=300'])
  assert.deepEqual(
    c.linhas.map((l) => l.text),
    ['listening on 8080', 'GET / 200'],
  )
  assert.equal(c.ultimo, 2)
})
