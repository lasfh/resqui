import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ApiError, lerFluxo } from '../../src/lib/api.ts'
import { lerEventos, type EventoSSE } from '../../src/lib/sse.ts'
import type { ResponseModel, SSEEvent } from '../../src/lib/types.ts'

interface Opcoes {
  /** Depois do último pedaço, a leitura falha com isto em vez de terminar. */
  falha?: unknown
  /** Chamado se quem lê cancelar o corpo. */
  aoCancelar?: () => void
}

/** Uma resposta cujo corpo chega nos pedaços dados, um por leitura. */
function resposta(pedacos: (string | Uint8Array)[], opcoes: Opcoes = {}): Response {
  const codificador = new TextEncoder()
  let proximo = 0
  const corpo = new ReadableStream<Uint8Array>({
    pull(controle) {
      if (proximo < pedacos.length) {
        const pedaco = pedacos[proximo++]
        controle.enqueue(typeof pedaco === 'string' ? codificador.encode(pedaco) : pedaco)
      } else if (opcoes.falha !== undefined) {
        controle.error(opcoes.falha)
      } else {
        controle.close()
      }
    },
    cancel() {
      opcoes.aoCancelar?.()
    },
  })
  return new Response(corpo)
}

/** O texto repartido em pedaços de `tamanho` bytes — o pior caso de rede. */
function emBytes(texto: string, tamanho: number): Uint8Array[] {
  const bytes = new TextEncoder().encode(texto)
  const pedacos: Uint8Array[] = []
  for (let i = 0; i < bytes.length; i += tamanho) pedacos.push(bytes.slice(i, i + tamanho))
  return pedacos
}

async function coletar(res: Response): Promise<EventoSSE[]> {
  const eventos: EventoSSE[] = []
  await lerEventos(res, (evento) => eventos.push(evento))
  return eventos
}

test('lerEventos entrega cada evento com nome e dados', async () => {
  const eventos = await coletar(
    resposta(['event: start\ndata: {"a":1}\n\nevent: end\ndata: {"b":2}\n\n']),
  )
  assert.deepEqual(eventos, [
    { nome: 'start', dados: '{"a":1}' },
    { nome: 'end', dados: '{"b":2}' },
  ])
})

test('lerEventos monta o mesmo resultado qualquer que seja o corte dos pedaços', async (t) => {
  // Acentos e emoji ocupam mais de um byte: o corte cai no meio de um caractere.
  const texto =
    'event: progresso\ndata: {"nome":"requisição ✓"}\n\n' +
    ': batimento\n\n' +
    'data: linha um\ndata: linha dois\n\n' +
    'event: fim\r\ndata: {"ok":true}\r\n\r\n'
  const esperado: EventoSSE[] = [
    { nome: 'progresso', dados: '{"nome":"requisição ✓"}' },
    { nome: '', dados: 'linha um\nlinha dois' },
    { nome: 'fim', dados: '{"ok":true}' },
  ]

  for (const tamanho of [1, 2, 3, 5, 7, 16, 1024]) {
    await t.test(`pedaços de ${tamanho} byte(s)`, async () => {
      assert.deepEqual(await coletar(resposta(emBytes(texto, tamanho))), esperado)
    })
  }
})

test('lerEventos aceita os três fins de linha do protocolo', async (t) => {
  const esperado: EventoSSE[] = [
    { nome: 'a', dados: '1' },
    { nome: 'b', dados: '2' },
  ]
  const casos: { nome: string; pedacos: string[] }[] = [
    { nome: 'LF', pedacos: ['event: a\ndata: 1\n\nevent: b\ndata: 2\n\n'] },
    { nome: 'CRLF', pedacos: ['event: a\r\ndata: 1\r\n\r\nevent: b\r\ndata: 2\r\n\r\n'] },
    { nome: 'CR', pedacos: ['event: a\rdata: 1\r\revent: b\rdata: 2\r\r'] },
    {
      nome: 'CRLF partido entre dois pedaços',
      pedacos: ['event: a\r', '\ndata: 1\r', '\n\r', '\nevent: b\r\ndata: 2\r\n\r', '\n'],
    },
    { nome: 'CR no fim do último pedaço', pedacos: ['event: a\rdata: 1\r\revent: b\rdata: 2\r', '\r'] },
  ]

  for (const caso of casos) {
    await t.test(caso.nome, async () => {
      assert.deepEqual(await coletar(resposta(caso.pedacos)), esperado)
    })
  }
})

test('lerEventos não entrega comentário nem evento sem dados', async () => {
  const eventos = await coletar(
    resposta([': ping\n\n', 'event: vazio\n\n', 'retry: 3000\n\n', 'data: único\n\n']),
  )
  assert.deepEqual(eventos, [{ nome: '', dados: 'único' }])
})

test('lerEventos descarta o evento que ficou pela metade', async () => {
  // A conexão caiu antes da linha em branco: um JSON cortado não é meio evento.
  const eventos = await coletar(resposta(['data: inteiro\n\n', 'event: fim\ndata: {"cort']))
  assert.deepEqual(eventos, [{ nome: '', dados: 'inteiro' }])

  // Nem com a linha de dados terminada, se faltou a linha em branco.
  assert.deepEqual(await coletar(resposta(['data: quase\n'])), [])
})

test('lerEventos tira só um espaço depois dos dois-pontos', async () => {
  const eventos = await coletar(
    resposta(['data:sem espaço\n\n', 'data:  dois espaços\n\n', 'data\n\n', 'data: a: b\n\n']),
  )
  assert.deepEqual(
    eventos.map((e) => e.dados),
    ['sem espaço', ' dois espaços', '', 'a: b'],
  )
})

test('lerEventos repassa o id e não o carrega para o evento seguinte', async () => {
  const eventos = await coletar(resposta(['id: 7\ndata: a\n\ndata: b\n\n']))
  assert.deepEqual(eventos, [
    { nome: '', dados: 'a', id: '7' },
    { nome: '', dados: 'b' },
  ])
})

test('lerEventos não faz nada com uma resposta sem corpo', async () => {
  assert.deepEqual(await coletar(new Response(null, { status: 204 })), [])
})

test('lerEventos interrompe a leitura quando quem recebe falha', async () => {
  let cancelado = false
  const res = resposta(['data: 1\n\n', 'data: 2\n\n', 'data: 3\n\n'], {
    aoCancelar: () => {
      cancelado = true
    },
  })
  const vistos: string[] = []

  await assert.rejects(
    lerEventos(res, (evento) => {
      vistos.push(evento.dados)
      if (evento.dados === '2') throw new Error('não quero mais')
    }),
    /não quero mais/,
  )
  assert.deepEqual(vistos, ['1', '2'])
  // O cancelamento é disparado sem ser esperado: dá a vez a ele.
  await new Promise((resolver) => setImmediate(resolver))
  assert.equal(cancelado, true, 'o corpo precisa ser cancelado para a conexão fechar')
})

test('lerEventos deixa subir a falha da leitura', async () => {
  const interrompido = new DOMException('interrompido', 'AbortError')
  const vistos: string[] = []
  await assert.rejects(
    lerEventos(resposta(['data: 1\n\n'], { falha: interrompido }), (e) => vistos.push(e.dados)),
    (err) => err === interrompido,
  )
  assert.deepEqual(vistos, ['1'])
})

// --- O envelope de uma execução em fluxo, que é um uso do leitor ---

function retrato(campos: Partial<ResponseModel> = {}): ResponseModel {
  return {
    status: 200,
    statusText: 'OK',
    headers: { 'Content-Type': ['text/event-stream'] },
    body: '',
    bodyBase64: false,
    size: 0,
    durationMs: 0,
    contentType: 'text/event-stream',
    stream: true,
    request: { method: 'GET', url: 'https://api.exemplo.test/fluxo', headers: {} },
    ...campos,
  }
}

function bloco(nome: string, dados: unknown): string {
  return `event: ${nome}\ndata: ${JSON.stringify(dados)}\n\n`
}

function acompanhar() {
  const inicios: ResponseModel[] = []
  const eventos: SSEEvent[] = []
  return {
    inicios,
    eventos,
    fluxo: {
      onStart: (r: ResponseModel) => inicios.push(r),
      onEvent: (e: SSEEvent) => eventos.push(e),
    },
  }
}

test('lerFluxo lê start, eventos e end, e devolve o resumo final', async () => {
  const inicio = retrato()
  const fim = retrato({ eventCount: 2, durationMs: 42, size: 10 })
  const a: SSEEvent = { index: 1, data: 'um', elapsedMs: 1 }
  const b: SSEEvent = { index: 2, event: 'done', data: 'dois', elapsedMs: 2 }
  const { inicios, eventos, fluxo } = acompanhar()

  const final = await lerFluxo(
    // Partido em bytes: o envelope não pode depender de como a rede fatia.
    resposta(emBytes(bloco('start', inicio) + bloco('event', a) + bloco('event', b) + bloco('end', fim), 9)),
    fluxo,
  )

  assert.deepEqual(inicios, [inicio])
  assert.deepEqual(eventos, [a, b])
  assert.deepEqual(final, fim)
})

test('lerFluxo ignora eventos que não são do envelope', async () => {
  const inicio = retrato()
  const { inicios, eventos, fluxo } = acompanhar()

  const final = await lerFluxo(
    resposta([': ping\n\n', bloco('start', inicio), bloco('outro', { x: 1 }), bloco('end', inicio)]),
    fluxo,
  )
  assert.equal(inicios.length, 1)
  assert.deepEqual(eventos, [])
  assert.deepEqual(final, inicio)
})

test('lerFluxo devolve o que já tinha quando a leitura é interrompida depois do start', async () => {
  const inicio = retrato()
  const evento: SSEEvent = { index: 1, data: 'um', elapsedMs: 1 }
  const { eventos, fluxo } = acompanhar()

  const final = await lerFluxo(
    resposta([bloco('start', inicio), bloco('event', evento)], {
      falha: new DOMException('interrompido', 'AbortError'),
    }),
    fluxo,
  )
  // Quem desiste de um fluxo continua com o que já viu na tela.
  assert.deepEqual(final, inicio)
  assert.deepEqual(eventos, [evento])
})

test('lerFluxo falha quando a interrupção vem antes de qualquer coisa', async () => {
  const interrompido = new DOMException('interrompido', 'AbortError')
  await assert.rejects(
    lerFluxo(resposta([], { falha: interrompido }), acompanhar().fluxo),
    (err) => err === interrompido,
  )
})

test('lerFluxo não esconde uma falha que não é interrupção', async () => {
  const queda = new TypeError('a rede caiu')
  await assert.rejects(
    lerFluxo(resposta([bloco('start', retrato())], { falha: queda }), acompanhar().fluxo),
    (err) => err === queda,
  )
})

test('lerFluxo avisa quando o servidor fecha sem mandar o start', async () => {
  await assert.rejects(lerFluxo(resposta([': ping\n\n']), acompanhar().fluxo), (err) => {
    assert.ok(err instanceof ApiError)
    assert.equal(err.status, 0)
    assert.match(err.message, /A conexão foi encerrada antes de a resposta começar\./)
    return true
  })
})
