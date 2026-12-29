import assert from 'node:assert/strict'
import { test } from 'node:test'
import { definirIdioma, textosDe } from '../../src/i18n/index.ts'
import {
  SEM_PREFIXO,
  camposDeAuth,
  camposDoTipo,
  camposFaltando,
  camposVisiveis,
  comecouAPreencher,
  descreverHeranca,
  ehSemPrefixo,
  gravarCampo,
  grantDe,
  leitorDe,
  parametrosSemCampo,
  resolverHeranca,
  rotulosDosTipos,
  trocarTipoDeAuth,
  valorDoCampo,
  type CampoDeAuth,
} from '../../src/lib/auth-fields.ts'
import { authParamSecret } from '../../src/lib/auth-params.ts'
import type { Auth, AuthType } from '../../src/lib/types.ts'

const TODOS: AuthType[] = [
  'inherit',
  'none',
  'bearer',
  'basic',
  'apikey',
  'digest',
  'oauth1',
  'oauth2',
  'awsv4',
  'hawk',
  'ntlm',
  'jwt',
  'edgegrid',
  'asap',
]

function campo(type: AuthType, key: string): CampoDeAuth {
  const c = camposDeAuth()[type]?.find((x) => x.key === key)
  assert.ok(c, `${type} deveria ter o campo ${key}`)
  return c
}

const chaves = (cs: readonly CampoDeAuth[]) => cs.map((c) => c.key)

test('tabela: os quatorze tipos têm nome, e só herdar e sem autenticação não têm campo', () => {
  for (const t of TODOS) {
    assert.ok(rotulosDosTipos()[t], `sem rótulo: ${t}`)
    const campos = camposDeAuth()[t] ?? []
    if (t === 'inherit' || t === 'none') assert.equal(campos.length, 0, t)
    else assert.ok(campos.length > 0, `sem campo: ${t}`)
  }
})

test('tabela: chave repetida num tipo não existe, e seleção tem opções', () => {
  for (const [tipo, campos] of Object.entries(camposDeAuth())) {
    const vistas = new Set<string>()
    for (const c of campos ?? []) {
      assert.ok(!vistas.has(c.key), `${tipo}.${c.key} repetido`)
      vistas.add(c.key)
      if (c.tipo === 'selecao') {
        assert.ok(c.opcoes?.length, `${tipo}.${c.key} sem opções`)
        // O padrão e o valor inicial têm de ser opções da lista, senão o
        // seletor aparece em branco.
        for (const v of [c.padrao, c.inicial].filter((x) => x !== undefined)) {
          assert.ok(
            c.opcoes?.some((o) => o.valor === v),
            `${tipo}.${c.key}: ${v} não é opção`,
          )
        }
      }
    }
  }
})

test('tabela: todo parâmetro que o servidor trata como credencial é mascarado', () => {
  // O contrário não vale: um nonce mascarado à toa não custa nada, mas uma
  // senha em texto claro numa tela compartilhada custa.
  for (const [tipo, campos] of Object.entries(camposDeAuth())) {
    for (const c of campos ?? []) {
      // A regra do servidor é por nome, e `isSecretBase64Encoded` casa com
      // "secret"; uma caixa de liga e desliga não tem valor a esconder.
      if (!authParamSecret(c.key) || c.tipo === 'caixa') continue
      const mascarado = c.tipo === 'segredo' || (c.tipo === 'textoLongo' && c.secreto)
      assert.ok(mascarado, `${tipo}.${c.key} é credencial e aparece por extenso`)
    }
  }
})

test('padrões: seleção sem valor mostra o padrão do Postman', () => {
  const casos: [AuthType, string, string][] = [
    ['digest', 'algorithm', 'MD5'],
    ['oauth1', 'signatureMethod', 'HMAC-SHA1'],
    ['hawk', 'algorithm', 'sha256'],
    ['jwt', 'addTokenTo', 'header'],
    ['asap', 'alg', 'RS256'],
    ['oauth2', 'addTokenTo', 'header'],
    ['oauth2', 'grant_type', 'authorization_code'],
    ['oauth2', 'client_authentication', 'header'],
    ['apikey', 'in', 'header'],
  ]
  for (const [type, key, esperado] of casos) {
    assert.equal(valorDoCampo({ type }, campo(type, key)), esperado, `${type}.${key}`)
  }
  // O gravado vence o padrão.
  assert.equal(
    valorDoCampo({ type: 'digest', params: { algorithm: 'SHA-256' } }, campo('digest', 'algorithm')),
    'SHA-256',
  )
  assert.equal(grantDe({ type: 'oauth2' }), 'authorization_code')
})

test('visibilidade: segue o que está escolhido, com o padrão valendo para o ausente', () => {
  // jwt em HS256 (o padrão): segredo sim, chave privada não.
  let v = chaves(camposVisiveis({ type: 'jwt' }))
  assert.ok(v.includes('secret'))
  assert.ok(!v.includes('privateKey'))
  // addTokenTo ausente vale header: prefixo aparece, nome do parâmetro não.
  assert.ok(v.includes('headerPrefix'))
  assert.ok(!v.includes('queryParamKey'))

  v = chaves(camposVisiveis({ type: 'jwt', params: { algorithm: 'RS256', addTokenTo: 'queryParam' } }))
  assert.ok(!v.includes('secret'))
  assert.ok(v.includes('privateKey'))
  assert.ok(!v.includes('headerPrefix'))
  assert.ok(v.includes('queryParamKey'))

  v = chaves(camposVisiveis({ type: 'oauth1', params: { signatureMethod: 'RSA-SHA256' } }))
  assert.ok(v.includes('privateKey'))
  assert.ok(!v.includes('consumerSecret'))
})

test('visibilidade: cada fluxo do OAuth 2.0 mostra só o que usa', () => {
  const de = (grant_type: string) => chaves(camposVisiveis({ type: 'oauth2', params: { grant_type } }))

  const pkce = de('authorization_code_with_pkce')
  assert.ok(pkce.includes('authUrl') && pkce.includes('accessTokenUrl'))
  assert.ok(pkce.includes('challengeAlgorithm') && pkce.includes('code_verifier'))
  assert.ok(!pkce.includes('username'))

  const cliente = de('client_credentials')
  assert.ok(!cliente.includes('authUrl') && !cliente.includes('redirect_uri'))
  assert.ok(cliente.includes('accessTokenUrl') && cliente.includes('clientSecret'))

  const senha = de('password_credentials')
  assert.ok(senha.includes('username') && senha.includes('password'))

  const implicito = de('implicit')
  assert.ok(implicito.includes('authUrl'))
  assert.ok(!implicito.includes('accessTokenUrl') && !implicito.includes('clientSecret'))
})

test('obrigatórios: avisa o que falta, só entre os campos que aparecem', () => {
  assert.deepEqual(chaves(camposFaltando({ type: 'awsv4' })), ['accessKey', 'secretKey'])
  assert.deepEqual(
    chaves(camposFaltando({ type: 'awsv4', params: { accessKey: 'AK', secretKey: '{{s}}' } })),
    [],
  )
  // Só espaços não conta como preenchido.
  assert.deepEqual(chaves(camposFaltando({ type: 'digest', username: '  ' })), ['username'])
  // Os seis nomes antigos são lidos dos campos planos.
  assert.deepEqual(chaves(camposFaltando({ type: 'apikey', key: 'X-API-Key' })), [])

  // jwt: o segredo é cobrado em HS*, a chave privada nos outros.
  assert.deepEqual(chaves(camposFaltando({ type: 'jwt' })), ['secret'])
  assert.deepEqual(chaves(camposFaltando({ type: 'jwt', params: { algorithm: 'ES256' } })), [
    'privateKey',
  ])

  assert.deepEqual(chaves(camposFaltando({ type: 'asap' })), ['iss', 'aud', 'kid', 'privateKey'])
  assert.deepEqual(chaves(camposFaltando({ type: 'inherit' })), [])
})

test('obrigatórios: o formulário recém-escolhido ainda não conta como começado', () => {
  assert.equal(comecouAPreencher({ type: 'awsv4' }), false)
  assert.equal(comecouAPreencher({ type: 'awsv4', params: { accessKey: '  ' } }), false)
  assert.equal(comecouAPreencher({ type: 'awsv4', params: { accessKey: 'AK' } }), true)
  // Um opcional não conta, e uma seleção também não: ela nasce com valor.
  assert.equal(comecouAPreencher({ type: 'awsv4', params: { region: 'us-east-1' } }), false)
  assert.equal(comecouAPreencher({ type: 'jwt', params: { algorithm: 'HS256' } }), false)
})

test('obrigatórios: OAuth 2.0 com token manual não cobra a configuração do fluxo', () => {
  const vazio: Auth = { type: 'oauth2', params: { grant_type: 'client_credentials' } }
  assert.deepEqual(chaves(camposFaltando(vazio)), ['accessTokenUrl', 'clientId'])
  const manual: Auth = { type: 'oauth2', params: { ...vazio.params, accessToken: '{{tok}}' } }
  assert.deepEqual(chaves(camposFaltando(manual)), [])
})

test('trocar de tipo: limpa o que o tipo novo não usa', () => {
  const oauth1: Auth = {
    type: 'oauth1',
    token: 'tok',
    params: { consumerKey: 'ck', consumerSecret: 'cs', tokenSecret: 'ts', realm: 'r' },
  }
  const basic = trocarTipoDeAuth(oauth1, 'basic')
  assert.equal(basic.type, 'basic')
  assert.equal(basic.params, undefined)
  // O token do OAuth 1.0 é escrito vazio, e não omitido: o servidor mescla, e
  // só o vazio escrito apaga o que estava salvo.
  assert.equal(basic.token, '')
})

test('trocar de tipo: o que os dois usam passa adiante', () => {
  const basic: Auth = { type: 'basic', username: 'ana', password: 's3nha' }
  const digest = trocarTipoDeAuth(basic, 'digest')
  assert.equal(digest.username, 'ana')
  assert.equal(digest.password, 's3nha')
  // E a seleção ganha o padrão escrito, para o JSON dizer o que a tela mostra.
  assert.deepEqual(digest.params, { algorithm: 'MD5' })

  const ntlm = trocarTipoDeAuth({ ...digest, params: { ...digest.params, realm: 'x' } }, 'ntlm')
  assert.equal(ntlm.username, 'ana')
  assert.equal(ntlm.params, undefined)
})

test('trocar de tipo: herdar e sem autenticação não guardam credencial nenhuma', () => {
  const cheio: Auth = {
    type: 'apikey',
    token: 't',
    username: 'u',
    password: 'p',
    key: 'X-K',
    apiValue: 'v',
    in: 'query',
    params: { realm: 'r' },
  }
  for (const novo of ['inherit', 'none'] as const) {
    const r = trocarTipoDeAuth(cheio, novo)
    assert.deepEqual(r, {
      type: novo,
      token: '',
      username: '',
      password: '',
      key: '',
      apiValue: '',
    })
  }
})

test('trocar de tipo: OAuth 2.0 começa com PKCE e o apikey guarda o "in"', () => {
  const o = trocarTipoDeAuth({ type: 'none' }, 'oauth2')
  assert.equal(o.params?.grant_type, 'authorization_code_with_pkce')
  assert.equal(o.params?.addTokenTo, 'header')
  assert.equal(o.params?.challengeAlgorithm, 'S256')
  // Texto com padrão não é escrito: aparece como dica no campo vazio.
  const aws = trocarTipoDeAuth({ type: 'none' }, 'awsv4')
  assert.equal(aws.params, undefined)

  const k = trocarTipoDeAuth({ type: 'apikey', key: 'X', in: 'query' }, 'apikey')
  assert.equal(k.in, 'query')
  const deBearer = trocarTipoDeAuth({ type: 'bearer', in: 'query' }, 'basic')
  assert.equal(deBearer.in, undefined)
})

test('trocar para o mesmo tipo não mexe em nada', () => {
  const a: Auth = { type: 'hawk', params: { authId: 'id', extra: 'importado' } }
  assert.equal(trocarTipoDeAuth(a, 'hawk'), a)
})

test('gravarCampo: caixa vira "true" ou some; texto vai sem aparar', () => {
  const c = campo('awsv4', 'addAuthDataToQuery')
  const ligado = gravarCampo({ type: 'awsv4' }, c, true)
  assert.equal(ligado.params?.addAuthDataToQuery, 'true')
  const desligado = gravarCampo(ligado, c, false)
  assert.equal(desligado.params?.addAuthDataToQuery, undefined)

  const p = campo('oauth2', 'headerPrefix')
  const semPrefixo = gravarCampo({ type: 'oauth2' }, p, SEM_PREFIXO)
  assert.equal(semPrefixo.params?.headerPrefix, ' ')
  const token = gravarCampo({ type: 'oauth2' }, p, ' Token ')
  assert.equal(token.params?.headerPrefix, ' Token ')
  // Apagar o prefixo volta ao padrão do servidor (Bearer).
  assert.equal(gravarCampo(semPrefixo, p, '').params?.headerPrefix, undefined)
})

test('ehSemPrefixo: só o presente e em branco é "token puro"', () => {
  assert.equal(ehSemPrefixo(' '), true)
  assert.equal(ehSemPrefixo('   '), true)
  assert.equal(ehSemPrefixo(''), false)
  assert.equal(ehSemPrefixo('Bearer'), false)
  // O leitor devolve o espaço gravado como está, sem trocar pelo padrão.
  assert.equal(leitorDe({ type: 'jwt', params: { headerPrefix: ' ' } })('headerPrefix'), ' ')
  assert.equal(leitorDe({ type: 'jwt' })('headerPrefix'), 'Bearer')
})

test('parametrosSemCampo: lista o que veio de fora e o formulário não mostra', () => {
  const a: Auth = {
    type: 'oauth2',
    params: { clientId: 'c', tokenRequestParams: '[{"key":"audience"}]', useBrowser: 'false' },
  }
  assert.deepEqual(parametrosSemCampo(a), ['tokenRequestParams', 'useBrowser'])
  assert.deepEqual(parametrosSemCampo({ type: 'basic' }), [])
})

test('herança: sobe até o primeiro nível que não herda', () => {
  const bearer: Auth = { type: 'bearer', token: 't' }
  assert.deepEqual(
    resolverHeranca([
      { origem: 'pasta', nome: 'Pedidos', auth: { type: 'inherit' } },
      { origem: 'pasta', nome: 'Admin' },
      { origem: 'pasta', nome: 'API', auth: bearer },
      { origem: 'coleção', nome: 'Loja', auth: { type: 'basic' } },
    ]),
    { origem: 'pasta', nome: 'API', type: 'bearer' },
  )
  // "Sem autenticação" numa pasta também para a subida.
  assert.deepEqual(
    resolverHeranca([
      { origem: 'pasta', nome: 'Pública', auth: { type: 'none' } },
      { origem: 'coleção', nome: 'Loja', auth: bearer },
    ]),
    { origem: 'pasta', nome: 'Pública', type: 'none' },
  )
  assert.deepEqual(resolverHeranca([{ origem: 'coleção', nome: 'Loja', auth: bearer }]), {
    origem: 'coleção',
    nome: 'Loja',
    type: 'bearer',
  })
  assert.equal(resolverHeranca([{ origem: 'pasta', nome: 'X', auth: { type: 'inherit' } }]), null)
})

test('herança: a frase diz de onde vem e o tipo', () => {
  assert.equal(
    descreverHeranca({ origem: 'pasta', nome: 'Admin', type: 'oauth2' }),
    'Herdando da pasta Admin: OAuth 2.0.',
  )
  assert.equal(
    descreverHeranca({ origem: 'coleção', nome: 'Loja', type: 'basic' }),
    'Herdando da coleção Loja: Basic.',
  )
  assert.match(descreverHeranca(null), /vai sem/)
})

// ---- Idiomas ------------------------------------------------------------------

/** A tabela sem os textos: o que o servidor lê e o formulário decide. */
function forma(tabela: ReturnType<typeof camposDeAuth>) {
  return Object.entries(tabela).map(([tipo, campos]) => [
    tipo,
    (campos ?? []).map((c) => ({
      key: c.key,
      tipo: c.tipo,
      padrao: c.padrao,
      inicial: c.inicial,
      avancado: c.avancado,
      secao: c.secao,
      secreto: c.secreto,
      linguagem: c.linguagem,
      opcoes: c.opcoes?.map((o) => o.valor),
      temAjuda: c.ajuda !== undefined,
      temPlaceholder: c.placeholder !== undefined,
    })),
  ])
}

test('idiomas: só o texto muda — chaves, padrões e opções são os mesmos nas três línguas', () => {
  const base = forma(camposDeAuth(textosDe('pt-BR')))
  for (const idioma of ['en', 'es'] as const) {
    assert.deepEqual(forma(camposDeAuth(textosDe(idioma))), base, idioma)
  }
})

test('idiomas: a tabela e as frases seguem o idioma em vigor, na hora', () => {
  const rotuloDoUsuario = () => camposDoTipo('basic').find((c) => c.key === 'username')?.rotulo
  try {
    assert.equal(rotuloDoUsuario(), 'Usuário')
    definirIdioma('en')
    assert.equal(rotuloDoUsuario(), 'Username')
    assert.equal(rotulosDosTipos().none, 'No auth')
    assert.equal(
      descreverHeranca({ origem: 'pasta', nome: 'Admin', type: 'oauth2' }),
      'Inheriting from folder Admin: OAuth 2.0.',
    )
    definirIdioma('es')
    assert.equal(rotuloDoUsuario(), 'Usuario')
    assert.equal(
      descreverHeranca({ origem: 'coleção', nome: 'Tienda', type: 'none' }),
      'Heredando de la colección Tienda: Sin autenticación.',
    )
    // A opção escolhida continua a mesma: só o rótulo dela muda.
    const grant = camposDoTipo('oauth2').find((c) => c.key === 'grant_type')
    assert.equal(grant?.opcoes?.find((o) => o.valor === 'client_credentials')?.rotulo, 'Credenciales del cliente')
  } finally {
    definirIdioma('pt-BR')
  }
  assert.equal(rotuloDoUsuario(), 'Usuário')
})

test('idiomas: um tipo que o dicionário não conhece aparece pelo nome técnico', () => {
  const desconhecido = 'kerberos' as AuthType
  assert.equal(
    descreverHeranca({ origem: 'pasta', nome: 'X', type: desconhecido }),
    'Herdando da pasta X: kerberos.',
  )
})
