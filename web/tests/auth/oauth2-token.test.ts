// O bloco do token do OAuth 2.0 e o diálogo do login, desenhados rasos
// (tests/lib/raso.ts): o que eles dizem depende da resposta do servidor, que só
// chega num efeito, e o desenho em texto não roda efeitos.
import assert from 'node:assert/strict'
import { after, afterEach, before, test, type TestContext } from 'node:test'
import type { EstadoDoToken, TokenInfo } from '../../src/lib/oauth-types.ts'
import type { VariavelEmVigor } from '../../src/lib/types.ts'
import { comTexto, doComponente, montar, textoDe } from '../lib/raso.ts'
import { carregar, fechar } from '../variables/render.ts'

type Componente = (props: Record<string, unknown>) => unknown
let OAuth2Fields: Componente
let OAuth2TokenDialog: Componente
let VariablesContext: unknown

const originais = { fetch: globalThis.fetch, window: Object.getOwnPropertyDescriptor(globalThis, 'window') }

before(async () => {
  ;({ OAuth2Fields } = await carregar<{ OAuth2Fields: Componente }>('/src/components/auth/oauth2.tsx'))
  ;({ OAuth2TokenDialog } = await carregar<{ OAuth2TokenDialog: Componente }>(
    '/src/components/oauth2-token-dialog.tsx',
  ))
  ;({ VariablesContext } = await carregar<{ VariablesContext: unknown }>('/src/hooks/use-variables.ts'))
})

afterEach(() => {
  globalThis.fetch = originais.fetch
  if (originais.window) Object.defineProperty(globalThis, 'window', originais.window)
  else delete (globalThis as { window?: unknown }).window
})

after(fechar)

const DO_RESQUI = 'http://127.0.0.1:8737/oauth2/callback'

/** Deixa as promessas em curso (o fetch de mentira e a leitura do JSON) terminarem. */
const assentar = () => new Promise<void>((ok) => setImmediate(ok))

interface Cenario {
  params: Record<string, string>
  estado?: Partial<EstadoDoToken>
  /** O redirect_uri que o servidor, com as variáveis resolvidas, manda ao provedor. */
  retorno?: string
  variaveis?: VariavelEmVigor[]
}

/** Monta o bloco do token já com a resposta do status. */
async function bloco(t: TestContext, { params, estado, retorno, variaveis = [] }: Cenario) {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  globalThis.fetch = (async (url: string) => {
    const corpo = url.endsWith('/status')
      ? { grant: params.grant_type, interactive: true, redirectUri: DO_RESQUI, cached: false, ...estado }
      : { authUrl: `https://id.test/authorize?redirect_uri=${encodeURIComponent(retorno ?? '')}`, state: 's' }
    return new Response(JSON.stringify(corpo), { headers: { 'Content-Type': 'application/json' } })
  }) as typeof fetch

  const auth = {
    type: 'oauth2',
    params: { authUrl: 'https://id.test/authorize', accessTokenUrl: 'https://id.test/token', clientId: 'c', ...params },
  }
  const campos = montar(OAuth2Fields).desenhar({ auth, onChange: () => {}, idPrefix: 'x', contexto: {} })
  const no = doComponente(campos, 'BlocoDoToken')
  const contextos = new Map([
    [VariablesContext, { variables: variaveis, conhecidas: new Set(), dinamicas: [], destinoDeNova: null }],
  ])
  const instancia = montar(no.type as Componente, contextos)
  const desenhar = () => instancia.desenhar(no.props)
  desenhar()
  instancia.efeitos()
  t.mock.timers.tick(500)
  await assentar()
  return { desenhar }
}

/** Clica em "Obter token" e devolve o texto do diálogo que abre. */
async function textoDoLogin(t: TestContext, cenario: Cenario): Promise<string> {
  const { desenhar } = await bloco(t, cenario)
  Object.defineProperty(globalThis, 'window', {
    value: { location: { search: '', origin: 'http://resqui.test' }, open: () => null, parent: null },
    configurable: true,
  })
  const clicar = comTexto(desenhar(), 'Obter token').props.onClick as () => void
  clicar()
  await assentar()
  const { login } = doComponente(desenhar(), 'OAuth2TokenDialog').props
  assert.ok(login, 'o diálogo abre')
  const aberto = montar(OAuth2TokenDialog).desenhar({ login, onClose: () => {}, onConcluido: () => {} })
  const dentro = doComponente(aberto, 'Acompanhamento')
  return textoDe(montar(dentro.type as Componente).desenhar(dentro.props))
}

const PKCE = { grant_type: 'authorization_code_with_pkce' }
const ESPERA = /O token chega aqui sozinho\.[\s\S]*Esperando o login…/
const COLA = /Depois copie a URL em que ela parou e cole abaixo\./
const NOTA = /O login volta para/

test('o login que volta para o Resqui espera, também por localhost e por variável', async (t) => {
  const localhost = 'http://localhost:8737/oauth2/callback'
  const variaveis: VariavelEmVigor[] = [{ name: 'retorno', value: localhost, origin: 'ambiente' }]
  const cenarios: Cenario[] = [
    { params: PKCE, retorno: DO_RESQUI },
    { params: { ...PKCE, redirect_uri: localhost }, retorno: localhost },
    { params: { ...PKCE, redirect_uri: '{{retorno}}' }, retorno: localhost, variaveis },
  ]
  for (const cenario of cenarios) {
    await t.test(cenario.params.redirect_uri ?? 'sem URL própria', async (st) => {
      const texto = await textoDoLogin(st, cenario)
      assert.match(texto, ESPERA)
      assert.doesNotMatch(texto, COLA)
    })
  }
})

test('o login que para em outro lugar pede a URL, sem prometer a espera', async (t) => {
  const postman = 'https://oauth.pstmn.io/v1/callback'
  for (const cenario of [
    { params: { ...PKCE, redirect_uri: postman }, retorno: postman },
    { params: { grant_type: 'implicit' }, retorno: DO_RESQUI },
  ]) {
    await t.test(cenario.params.grant_type, async (st) => {
      const texto = await textoDoLogin(st, cenario)
      assert.match(texto, COLA)
      assert.doesNotMatch(texto, /Esperando o login/)
    })
  }
})

test('a nota sobre a URL de retorno olha o endereço resolvido', async (t) => {
  const nota = async (st: TestContext, redirect_uri: string, variaveis: VariavelEmVigor[] = []) =>
    textoDe((await bloco(st, { params: { ...PKCE, redirect_uri }, variaveis })).desenhar())
  const com = (value: string): VariavelEmVigor[] => [{ name: 'retorno', value, origin: 'ambiente' }]

  await t.test('localhost', async (st) => {
    assert.doesNotMatch(await nota(st, 'http://localhost:8737/oauth2/callback'), NOTA)
  })
  await t.test('variável que aponta para o Resqui', async (st) => {
    assert.doesNotMatch(await nota(st, '{{retorno}}', com(DO_RESQUI)), NOTA)
  })
  await t.test('variável sem valor', async (st) => {
    assert.doesNotMatch(await nota(st, '{{retorno}}'), NOTA)
  })
  await t.test('variável que aponta para outro lugar', async (st) => {
    assert.match(
      await nota(st, '{{retorno}}', com('https://oauth.pstmn.io/v1/callback')),
      /O login volta para https:\/\/oauth\.pstmn\.io\/v1\/callback, e não para o Resqui\./,
    )
  })
})

test('token vencido: quem o renova depende do refresh token e do grant type', async (t) => {
  const vencido = (hasRefreshToken: boolean): TokenInfo => ({
    tokenType: 'Bearer',
    obtainedAt: '2020-01-01T00:00:00Z',
    expiresAt: '2020-01-01T01:00:00Z',
    hasRefreshToken,
  })
  const texto = async (st: TestContext, grant_type: string, interactive: boolean, refresh: boolean) =>
    textoDe(
      (
        await bloco(st, { params: { grant_type }, estado: { interactive, cached: true, token: vencido(refresh) } })
      ).desenhar(),
    )
  const SOZINHO = /Venceu há .+\. Será renovado na próxima requisição\./

  await t.test('credenciais do cliente: o servidor pede outro ao enviar', async (st) => {
    assert.match(await texto(st, 'client_credentials', false, false), SOZINHO)
  })
  await t.test('com navegador e refresh token', async (st) => {
    assert.match(await texto(st, 'authorization_code', true, true), SOZINHO)
  })
  await t.test('com navegador e sem refresh token: só com um login novo', async (st) => {
    const visto = await texto(st, 'authorization_code', true, false)
    assert.match(visto, /Venceu há .+\. Obtenha um novo\./)
    assert.doesNotMatch(visto, /Será renovado/)
  })
})
