import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  aoPerderSessao,
  definirTokenDeSessao,
  fetchApi,
  limparTokenDeSessao,
  temTokenDeSessao,
} from '../../src/lib/api.ts'
import { abrirSocket } from '../../src/lib/ws.ts'

test('fetchApi envia X-Resqui-Client, mantém token apenas em memória e reage a 401', async () => {
  const globais = globalThis as Record<string, unknown>
  const fetchAntes = globais.fetch
  const chamadas: { url: string; init: RequestInit }[] = []
  let statusResposta = 200
  let perdeuSessao = 0

  globais.fetch = async (url: string, init: RequestInit) => {
    chamadas.push({ url, init })
    return new Response('{}', { status: statusResposta })
  }
  const desligar = aoPerderSessao(() => {
    perdeuSessao++
  })

  try {
    limparTokenDeSessao()
    assert.equal(temTokenDeSessao(), false)
    await fetchApi('/collections')
    const h1 = chamadas[0].init.headers as Record<string, string>
    assert.equal(chamadas[0].init.credentials, 'same-origin')
    assert.equal(h1['X-Resqui-Client'], '1')
    assert.equal(h1['X-Resqui-Token'], undefined)

    definirTokenDeSessao('sessao-ui-123')
    assert.equal(temTokenDeSessao(), true)
    await fetchApi('/collections')
    const h2 = chamadas[1].init.headers as Record<string, string>
    assert.equal(h2['X-Resqui-Token'], 'sessao-ui-123')
    assert.equal(h2['X-Resqui-Client'], '1')

    // 401 em /auth/ não dispara perda de sessão; em rota protegida limpa o token.
    statusResposta = 401
    await fetchApi('/auth/session', { method: 'POST' })
    assert.equal(perdeuSessao, 0)
    assert.equal(temTokenDeSessao(), true)

    await fetchApi('/collections')
    assert.equal(perdeuSessao, 1)
    assert.equal(temTokenDeSessao(), false)
  } finally {
    desligar()
    limparTokenDeSessao()
    globais.fetch = fetchAntes
  }
})

test('abrirSocket com sessão em memória busca ticket descartável e usa ?ticket= sem token', async () => {
  const globais = globalThis as Record<string, unknown>
  const antes = { window: globais.window, WebSocket: globais.WebSocket, fetch: globais.fetch }
  const urlsWS: string[] = []
  const chamadasFetch: string[] = []

  globais.window = { location: { href: 'http://127.0.0.1:7378/', search: '' } }
  globais.fetch = async (url: string) => {
    chamadasFetch.push(url)
    return new Response(JSON.stringify({ ticket: 'tkt-unico-42' }), { status: 200 })
  }
  globais.WebSocket = class {
    static OPEN = 1
    readyState = 1
    constructor(url: string) {
      urlsWS.push(url)
    }
    send() {}
    close() {}
  }

  const nada = () => {}
  try {
    definirTokenDeSessao('sessao-iframe-99')
    abrirSocket({ request: {} } as never, { onOpen: nada, onMessage: nada, onClosed: nada, onError: nada })
    await new Promise((r) => setTimeout(r, 10))
    assert.deepEqual(chamadasFetch, ['/api/ws/ticket'])
    assert.equal(urlsWS.length, 1)
    const u = new URL(urlsWS[0])
    assert.equal(u.searchParams.get('ticket'), 'tkt-unico-42')
    assert.equal(u.searchParams.get('token'), null)
  } finally {
    limparTokenDeSessao()
    globais.window = antes.window
    globais.WebSocket = antes.WebSocket
    globais.fetch = antes.fetch
  }
})
