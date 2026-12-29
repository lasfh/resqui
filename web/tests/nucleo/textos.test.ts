// Os textos que o núcleo escreve fora do React — o cliente da API, o socket de
// controle e os nomes padrão de lib/types.ts — seguem o idioma em vigor no
// momento em que são escritos, e não o do carregamento do módulo. Cada arquivo
// de teste roda no seu próprio processo: trocar o idioma aqui não vaza.
import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { definirIdioma, textosDe } from '../../src/i18n/index.ts'
import { ApiError, checarResposta, fetchApi, lerFluxo } from '../../src/lib/api.ts'
import { abrirSocket } from '../../src/lib/ws.ts'
import { emptyFlow, emptyMock, emptyRequest } from '../../src/lib/types.ts'

afterEach(() => definirIdioma('pt-BR'))

test('o português de sempre continua o mesmo', () => {
  assert.equal(emptyRequest('c', null).name, 'Nova requisição')
  assert.equal(emptyMock('c').name, 'Novo mock')
  assert.equal(emptyFlow('c').name, 'Novo fluxo')
})

test('nomes padrão acompanham a troca, sem recarregar o módulo', () => {
  definirIdioma('en')
  assert.equal(emptyRequest('c', null).name, 'New request')
  assert.equal(emptyMock('c').name, 'New mock')
  assert.equal(emptyFlow('c').name, 'New flow')

  definirIdioma('es')
  assert.equal(emptyRequest('c', null).name, 'Nueva solicitud')
})

test('a falha sem corpo JSON sai no idioma em vigor; a mensagem do servidor passa como veio', async () => {
  const casos: [Parameters<typeof definirIdioma>[0], string][] = [
    ['pt-BR', 'O Resqui respondeu com erro (500).'],
    ['en', 'Resqui responded with an error (500).'],
    ['es', 'Resqui respondió con un error (500).'],
  ]
  for (const [idioma, esperado] of casos) {
    definirIdioma(idioma)
    await assert.rejects(checarResposta(new Response('sem json', { status: 500 })), (err) => {
      assert.ok(err instanceof ApiError)
      assert.equal(err.message, esperado)
      return true
    })
  }

  definirIdioma('en')
  const doServidor = new Response(JSON.stringify({ error: 'collection not found' }), { status: 404 })
  await assert.rejects(checarResposta(doServidor), { message: 'collection not found' })

  await assert.rejects(checarResposta(new Response('', { status: 401 })), {
    message: textosDe('en').nucleo.conexao.acessoNegado,
  })
})

test('sem servidor e fluxo fechado antes do start: mensagens no idioma em vigor', async () => {
  const globais = globalThis as Record<string, unknown>
  const fetchOriginal = globais.fetch
  globais.fetch = () => Promise.reject(new TypeError('rede fora'))
  try {
    definirIdioma('es')
    await assert.rejects(fetchApi('/collections'), {
      message: 'No se pudo conectar con Resqui. Comprueba que esté en ejecución.',
    })
  } finally {
    globais.fetch = fetchOriginal
  }

  definirIdioma('en')
  const vazia = new Response(': ping\n\n', { headers: { 'Content-Type': 'text/event-stream' } })
  await assert.rejects(lerFluxo(vazia, { onStart: () => {}, onEvent: () => {} }), {
    message: 'The connection was closed before the response started.',
  })
})

test('lib/ws.ts carrega no Node e a queda do resqui é contada no idioma em vigor', () => {
  const globais = globalThis as Record<string, unknown>
  const antes = { window: globais.window, WebSocket: globais.WebSocket }
  const abertos: { onclose?: () => void; onmessage?: (e: { data: string }) => void }[] = []
  globais.window = { location: { href: 'http://127.0.0.1:4000/', search: '' } }
  globais.WebSocket = class {
    static OPEN = 1
    readyState = 0
    onclose?: () => void
    onmessage?: (e: { data: string }) => void
    constructor() {
      abertos.push(this)
    }
    close() {}
  }
  const erros: string[] = []
  const nada = () => {}
  const manipuladores = { onOpen: nada, onMessage: nada, onClosed: nada, onError: (m: string) => erros.push(m) }
  try {
    definirIdioma('en')
    abrirSocket({ request: {} } as never, manipuladores)
    abertos[0].onclose?.()
    definirIdioma('es')
    abrirSocket({ request: {} } as never, manipuladores)
    abertos[1].onmessage?.({ data: JSON.stringify({ type: 'error' }) })
  } finally {
    globais.window = antes.window
    globais.WebSocket = antes.WebSocket
  }
  assert.deepEqual(erros, ['The connection to Resqui was lost.', 'Falló la sesión de WebSocket.'])
})
