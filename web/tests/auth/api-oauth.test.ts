import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import {
  ESPERA_INICIAL_MS,
  ESPERA_MAXIMA_MS,
  acompanharLogin,
  descreverValidade,
  esperar,
  loginVoltaSozinho,
  oauthApi,
  pedeNavegador,
  proximaEspera,
  voltaAoResqui,
} from '../../src/lib/api-oauth.ts'
import type { Pendencia } from '../../src/lib/oauth-types.ts'
import { textosDe } from '../../src/i18n/index.ts'

test('proximaEspera: começa em um segundo, cresce e para no teto', () => {
  assert.equal(proximaEspera(0), ESPERA_INICIAL_MS)
  assert.equal(proximaEspera(1), 1500)
  assert.equal(proximaEspera(2), 2250)
  let anterior = 0
  for (let i = 0; i < 30; i++) {
    const ms = proximaEspera(i)
    assert.ok(ms >= anterior, 'a espera nunca diminui')
    assert.ok(ms <= ESPERA_MAXIMA_MS)
    anterior = ms
  }
  assert.equal(proximaEspera(30), ESPERA_MAXIMA_MS)
})

/** Um relógio de mentira: dormir só avança o tempo. */
function relogio() {
  let agora = 0
  const esperas: number[] = []
  return {
    esperas,
    agora: () => agora,
    dormir: async (ms: number, signal?: AbortSignal) => {
      if (signal?.aborted) throw new DOMException('Cancelado', 'AbortError')
      esperas.push(ms)
      agora += ms
    },
  }
}

test('acompanharLogin: consulta até sair de pending e devolve a última resposta', async () => {
  const respostas: Pendencia[] = [
    { status: 'pending' },
    { status: 'pending' },
    { status: 'done', token: { tokenType: 'Bearer', obtainedAt: 'x', hasRefreshToken: true } },
  ]
  const r = relogio()
  const tentativas: number[] = []
  const consultados: string[] = []
  const fim = await acompanharLogin('st-1', {
    consultar: async (state) => {
      consultados.push(state)
      return respostas.shift() as Pendencia
    },
    dormir: r.dormir,
    agora: r.agora,
    onTentativa: (n) => tentativas.push(n),
  })
  assert.equal(fim.status, 'done')
  assert.deepEqual(consultados, ['st-1', 'st-1', 'st-1'])
  assert.deepEqual(r.esperas, [1000, 1500, 2250])
  assert.deepEqual(tentativas, [0, 1])
})

test('acompanharLogin: erro do servidor encerra na hora', async () => {
  const r = relogio()
  const fim = await acompanharLogin('st', {
    consultar: async () => ({ status: 'error', error: 'access_denied' }),
    dormir: r.dormir,
    agora: r.agora,
  })
  assert.deepEqual(fim, { status: 'error', error: 'access_denied' })
})

test('acompanharLogin: passado o limite desiste com erro próprio', async () => {
  const r = relogio()
  let consultas = 0
  const fim = await acompanharLogin('st', {
    consultar: async () => {
      consultas++
      return { status: 'pending' }
    },
    dormir: r.dormir,
    agora: r.agora,
    limiteMs: 20_000,
  })
  assert.equal(fim.status, 'error')
  assert.match(fim.error ?? '', /expirou/)
  assert.ok(r.agora() >= 20_000)
  // Com espera crescente, vinte segundos dão poucas consultas, e não vinte.
  assert.ok(consultas < 10, `${consultas} consultas`)
})

test('acompanharLogin: cancelar rejeita com AbortError', async () => {
  const controle = new AbortController()
  const r = relogio()
  const promessa = acompanharLogin('st', {
    signal: controle.signal,
    consultar: async () => {
      controle.abort()
      return { status: 'pending' }
    },
    dormir: r.dormir,
    agora: r.agora,
  })
  await assert.rejects(promessa, (e: unknown) => e instanceof DOMException && e.name === 'AbortError')
})

test('esperar: o sinal interrompe a espera de verdade', async () => {
  const controle = new AbortController()
  const inicio = Date.now()
  const p = esperar(10_000, controle.signal)
  setTimeout(() => controle.abort(), 5)
  await assert.rejects(p, { name: 'AbortError' })
  assert.ok(Date.now() - inicio < 2000)
  await assert.rejects(esperar(1, controle.signal), { name: 'AbortError' })
  await esperar(1)
})

test('pedeNavegador: distingue as duas respostas de obter', () => {
  assert.equal(pedeNavegador({ authUrl: 'https://id/authorize?x', state: 's' }), true)
  assert.equal(
    pedeNavegador({ token: { tokenType: 'Bearer', obtainedAt: 'x', hasRefreshToken: false } }),
    false,
  )
})

test('voltaAoResqui: localhost e 127.0.0.1 são o mesmo lugar, e só a rota deste Resqui serve', () => {
  const doResqui = 'http://127.0.0.1:8737/oauth2/callback'
  assert.equal(voltaAoResqui(doResqui, doResqui), true)
  assert.equal(voltaAoResqui('http://localhost:8737/oauth2/callback', doResqui), true)
  assert.equal(voltaAoResqui(doResqui, 'http://localhost:8737/oauth2/callback'), true)
  for (const outra of [
    'https://oauth.pstmn.io/v1/callback',
    'http://127.0.0.1:9999/oauth2/callback',
    'https://127.0.0.1:8737/oauth2/callback',
    'http://127.0.0.1:8737/outra',
    'http://localhost.exemplo.com:8737/oauth2/callback',
    '{{retorno}}',
    '',
  ]) {
    assert.equal(voltaAoResqui(outra, doResqui), false, outra)
  }
})

test('loginVoltaSozinho: olha o redirect_uri que vai ao provedor', () => {
  const doResqui = 'http://127.0.0.1:8737/oauth2/callback'
  const login = (retorno: string) => `https://id/authorize?client_id=c&redirect_uri=${encodeURIComponent(retorno)}`
  assert.equal(loginVoltaSozinho(login(doResqui), doResqui), true)
  assert.equal(loginVoltaSozinho(login('http://localhost:8737/oauth2/callback'), doResqui), true)
  assert.equal(loginVoltaSozinho(login('https://oauth.pstmn.io/v1/callback'), doResqui), false)
  // Sem como saber, a tela espera: colar a URL continua à mão.
  assert.equal(loginVoltaSozinho('https://id/authorize?client_id=c', doResqui), true)
  assert.equal(loginVoltaSozinho(login('https://oauth.pstmn.io/v1/callback'), undefined), true)
})

test('descreverValidade: falta, venceu e sem validade', () => {
  const agora = Date.parse('2026-12-13T12:00:00Z')
  const token = (expiresAt?: string) => ({
    tokenType: 'Bearer',
    obtainedAt: '2026-12-13T11:00:00Z',
    hasRefreshToken: false,
    expiresAt,
  })
  assert.deepEqual(descreverValidade(token('2026-12-13T12:52:00Z'), agora), {
    texto: 'Vence em 52 minutos.',
    vencido: false,
  })
  assert.deepEqual(descreverValidade(token('2026-12-13T14:30:00Z'), agora), {
    texto: 'Vence em 2 horas e 30 min.',
    vencido: false,
  })
  assert.deepEqual(descreverValidade(token('2026-12-13T09:00:00Z'), agora), {
    texto: 'Venceu há 3 horas.',
    vencido: true,
  })
  assert.equal(descreverValidade(token('2026-12-16T12:00:00Z'), agora).texto, 'Vence em 3 dias.')
  assert.equal(descreverValidade(token('2026-12-13T12:00:20Z'), agora).texto, 'Vence em menos de um minuto.')
  assert.equal(descreverValidade(token(), agora).vencido, false)
  assert.match(descreverValidade(token(), agora).texto, /não informou/)
})

test('descreverValidade: a frase inteira segue o idioma, com o plural da língua', () => {
  const agora = Date.parse('2026-12-13T12:00:00Z')
  const token = (expiresAt?: string) => ({
    tokenType: 'Bearer',
    obtainedAt: '2026-12-13T11:00:00Z',
    hasRefreshToken: false,
    expiresAt,
  })
  const en = textosDe('en')
  const es = textosDe('es')
  assert.equal(descreverValidade(token('2026-12-13T14:30:00Z'), agora, en).texto, 'Expires in 2 hours and 30 min.')
  assert.equal(descreverValidade(token('2026-12-13T11:00:00Z'), agora, en).texto, 'Expired 1 hour ago.')
  assert.equal(descreverValidade(token('2026-12-13T12:00:20Z'), agora, en).texto, 'Expires in less than a minute.')
  assert.equal(descreverValidade(token('2026-12-13T09:00:00Z'), agora, es).texto, 'Venció hace 3 horas.')
  assert.equal(descreverValidade(token('2026-12-16T12:00:00Z'), agora, es).texto, 'Vence en 3 días.')
  assert.equal(descreverValidade(token(), agora, es).texto, 'El proveedor no indicó la validez.')
})

// ---- As rotas: o que vai na rede ---------------------------------------------

const fetchOriginal = globalThis.fetch
afterEach(() => {
  globalThis.fetch = fetchOriginal
})

interface Chamada {
  url: string
  method: string
  body: unknown
}

function gravarChamadas(resposta: () => Response): Chamada[] {
  const chamadas: Chamada[] = []
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    chamadas.push({
      url,
      method: init?.method ?? 'GET',
      body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
    })
    return resposta()
  }) as typeof fetch
  return chamadas
}

const json = (v: unknown, status = 200) =>
  new Response(JSON.stringify(v), { status, headers: { 'Content-Type': 'application/json' } })

test('oauthApi: rotas, verbos e corpos do contrato', async () => {
  const pedido = { auth: { type: 'oauth2' as const, params: { clientId: 'c' } }, collectionId: 'col' }
  const chamadas = gravarChamadas(() => json({ status: 'pending' }))

  await oauthApi.status(pedido)
  await oauthApi.obter(pedido)
  await oauthApi.obter(pedido, true)
  await oauthApi.pendencia('a/b')
  await oauthApi.colar('st', 'http://127.0.0.1/oauth2/callback?code=x&state=st')

  assert.deepEqual(chamadas, [
    { url: '/api/oauth2/token/status', method: 'POST', body: pedido },
    { url: '/api/oauth2/token', method: 'POST', body: pedido },
    { url: '/api/oauth2/token', method: 'POST', body: { ...pedido, force: true } },
    // O state vai codificado: é texto do servidor, mas não precisa ser confiado.
    { url: '/api/oauth2/pending/a%2Fb', method: 'GET', body: undefined },
    {
      url: '/api/oauth2/pending/st/paste',
      method: 'POST',
      body: { url: 'http://127.0.0.1/oauth2/callback?code=x&state=st' },
    },
  ])
})

test('oauthApi.esquecer: DELETE com o mesmo corpo do status, e 204 sem corpo', async () => {
  const pedido = { auth: { type: 'oauth2' as const }, environmentId: 'amb' }
  const chamadas = gravarChamadas(() => new Response(null, { status: 204 }))
  assert.equal(await oauthApi.esquecer(pedido), undefined)
  assert.deepEqual(chamadas, [{ url: '/api/oauth2/token', method: 'DELETE', body: pedido }])
})

test('oauthApi: a mensagem de erro do servidor chega como veio', async () => {
  gravarChamadas(() => json({ error: 'invalid_client: segredo recusado' }, 400))
  await assert.rejects(oauthApi.obter({ auth: { type: 'oauth2' } }), {
    name: 'ApiError',
    message: 'invalid_client: segredo recusado',
  })
})
