/**
 * Os campos de cada tipo de autenticação, numa tabela.
 *
 * São treze tipos e mais de sessenta parâmetros: um formulário escrito à mão
 * por tipo repetiria o mesmo par rótulo e campo dezenas de vezes, e cada um
 * acabaria com um jeito próprio de mascarar segredo, mostrar padrão e esconder
 * o que é avançado. Aqui cada tipo é uma lista de campos com o nome de
 * atributo do Postman (o mesmo que o servidor lê em `auth.params`), e um
 * formulário genérico (components/auth/campos.tsx) desenha qualquer um deles.
 * Os rótulos, ajudas e opções vêm do dicionário `auth` (src/i18n), no idioma
 * em vigor — por isso a tabela é montada por função, e não guardada pronta.
 *
 * Também mora aqui a conta pura que o editor faz em volta da tabela: o valor
 * que um campo mostra, o que sobra ao trocar de tipo, o que falta preencher e
 * de onde vem a autenticação herdada. Sem React, para os testes rodarem no
 * Node.
 */

// A extensão vai escrita porque este módulo também é carregado direto pelo
// Node, nos testes, e lá ela é obrigatória num import de valor.
import { textos, type Textos } from '../i18n/index.ts'
import { authParam, setAuthParam } from './auth-params.ts'
import type { Auth, AuthType } from './types'

/**
 * Como o campo é desenhado:
 * - `texto`: uma linha, com `{{variáveis}}`;
 * - `segredo`: uma linha mascarada, com botão de revelar;
 * - `selecao`: lista fechada de opções;
 * - `caixa`: liga e desliga, gravado como "true" ou ausente;
 * - `textoLongo`: várias linhas — chave PEM, payload JSON. Com `secreto`,
 *   nasce escondido;
 * - `prefixo`: o prefixo do header Authorization de oauth2 e jwt, que tem um
 *   terceiro estado além de "escrito" e "padrão": sem prefixo nenhum.
 */
export type TipoDeCampo = 'texto' | 'segredo' | 'selecao' | 'caixa' | 'textoLongo' | 'prefixo'

/** Lê o valor em vigor de outro parâmetro do mesmo tipo — o gravado ou o padrão. */
export type Leitor = (key: string) => string

/** Uma opção de um campo de seleção. */
export interface OpcaoDeCampo {
  valor: string
  rotulo: string
}

/** As seções em que o formulário de OAuth 2.0 divide os campos. */
export type SecaoDeAuth = 'uso' | 'obter'

/**
 * Um parâmetro de um tipo de autenticação, como o formulário o mostra. Os
 * textos (rótulo, ajuda, placeholder) já vêm no idioma da tabela que o trouxe
 * — por isso não se guarda um campo de um desenho para o outro.
 */
export interface CampoDeAuth {
  /** O nome do atributo no Postman — é com ele que o valor é gravado. */
  key: string
  rotulo: string
  tipo: TipoDeCampo
  /** As opções de `selecao`, na ordem da lista. */
  opcoes?: readonly OpcaoDeCampo[]
  /**
   * O que o servidor assume quando o parâmetro falta. Numa seleção, é a opção
   * que aparece escolhida; num texto, aparece como dica no campo vazio. Nunca é
   * gravado só por existir: um parâmetro ausente continua ausente.
   */
  padrao?: string
  /**
   * O valor que o campo recebe quando o tipo acaba de ser escolhido, se for
   * diferente do padrão. Existe para o OAuth 2.0: sem `grant_type` o servidor
   * entende authorization_code, mas quem começa do zero deve começar com PKCE.
   */
  inicial?: string
  /** Fica recolhido em "Avançado": o que o servidor preenche sozinho ou quase ninguém muda. */
  avancado?: boolean
  /** Uma frase embaixo do campo, quando o rótulo não basta. */
  ajuda?: string
  placeholder?: string
  /** Sem ele não há como assinar. Uma função quando depende de outro campo. */
  obrigatorio?: boolean | ((ler: Leitor) => boolean)
  /** Some do formulário quando a função diz que não se aplica. Ausente: sempre aparece. */
  visivel?: (ler: Leitor) => boolean
  /** Num `textoLongo`, o realce do editor. */
  linguagem?: 'json' | 'plain'
  /** Num `textoLongo`, esconde o conteúdo até a pessoa pedir para ver. */
  secreto?: boolean
  /** Agrupa os campos de um tipo em blocos com título; usado pelo OAuth 2.0. */
  secao?: SecaoDeAuth
}

/**
 * O nome de cada tipo, no seletor e no texto de herança, no idioma de `t`.
 * O tipo do retorno é o que obriga o dicionário a ter os quatorze tipos.
 */
export function rotulosDosTipos(t: Textos = textos()): Readonly<Record<AuthType, string>> {
  return t.auth.tipos
}

/**
 * O valor gravado quando a pessoa pede "sem prefixo" em oauth2 e jwt.
 *
 * Um espaço, e não texto vazio: vazio apaga a chave de `params`, e a chave
 * ausente vale `Bearer` no servidor. O espaço é presente, o servidor apara e
 * fica sem prefixo — e é a mesma forma que a importação do Postman grava. Por
 * isso o campo nunca apara o que vai salvar.
 */
export const SEM_PREFIXO = ' '

/** Diz se o prefixo gravado significa "token puro": presente e só com espaços. */
export function ehSemPrefixo(valor: string): boolean {
  return valor !== '' && valor.trim() === ''
}

const ALGORITMOS_JWT_ASSIMETRICOS = ['RS', 'PS', 'ES'].flatMap((f) =>
  ['256', '384', '512'].map((n) => f + n),
)

const opcoes = (...valores: string[]): OpcaoDeCampo[] =>
  valores.map((valor) => ({ valor, rotulo: valor }))

// texto-fixo: o marcador do formato PEM, que a chave colada tem de trazer igual
const PEM = '-----BEGIN PRIVATE KEY-----'

// ---- OAuth 2.0 ----------------------------------------------------------------

/** O fluxo em vigor; sem `grant_type` o servidor entende authorization_code. */
export function grantDe(auth: Auth): string {
  return authParam(auth, 'grant_type') || 'authorization_code'
}

/** Os fluxos que passam pelo navegador — os que precisam de URL de autorização. */
export function grantComNavegador(grant: string): boolean {
  return grant === 'authorization_code' || grant === 'authorization_code_with_pkce' || grant === 'implicit'
}

const grant = (ler: Leitor) => ler('grant_type')
const comNavegador = (ler: Leitor) => grantComNavegador(grant(ler))
const comEndpointDeToken = (ler: Leitor) => grant(ler) !== 'implicit'
// Com um token escrito à mão nada é buscado, e a configuração do fluxo deixa
// de ser obrigatória.
const precisaBuscar = (ler: Leitor) => ler('accessToken') === ''

/**
 * As duas seções do formulário de OAuth 2.0. São identificadores, e não os
 * títulos: o formulário filtra os campos por eles, e o título de cada uma
 * (`auth.oauth2.secaoUso` e `secaoObter`) vem do dicionário na hora de desenhar.
 */
export const SECAO_OAUTH2_USO: SecaoDeAuth = 'uso'
export const SECAO_OAUTH2_OBTER: SecaoDeAuth = 'obter'

// ---- A tabela -----------------------------------------------------------------

/** Os campos de cada tipo; `inherit` e `none` não têm campo. */
export type TabelaDeCampos = Readonly<Partial<Record<AuthType, readonly CampoDeAuth[]>>>

/**
 * Os campos de cada tipo, na ordem do formulário, com os rótulos no idioma de
 * `t`. As chaves e os padrões são os do Postman, que são os que o servidor lê, e não mudam com o idioma.
 *
 * É uma função, e não uma constante, porque uma constante de módulo seria
 * avaliada uma vez, no idioma do carregamento, e a troca de idioma não
 * chegaria ao formulário.
 */
function montarTabela(t: Textos): TabelaDeCampos {
  const c = t.auth.campos
  const a = t.auth.ajudas
  const d = t.auth.dicas
  const o = t.auth.opcoes

  const headerOuQuery: readonly OpcaoDeCampo[] = [
    { valor: 'header', rotulo: 'Header' },
    { valor: 'query', rotulo: o.queryString },
  ]

  const naoRepetir: CampoDeAuth = {
    key: 'disableRetryRequest',
    rotulo: c.naoRepetir,
    tipo: 'caixa',
    avancado: true,
  }

  const usuario: CampoDeAuth = { key: 'username', rotulo: c.usuario, tipo: 'texto' }
  const senha: CampoDeAuth = { key: 'password', rotulo: c.senha, tipo: 'segredo' }

  // Os fluxos de obtenção do token, com os nomes que o Postman grava em `grant_type`.
  const grantsOAuth2: readonly OpcaoDeCampo[] = [
    { valor: 'authorization_code_with_pkce', rotulo: o.codigoComPkce },
    { valor: 'authorization_code', rotulo: o.codigoDeAutorizacao },
    { valor: 'client_credentials', rotulo: o.credenciaisDoCliente },
    { valor: 'password_credentials', rotulo: o.senhaDoUsuario },
    { valor: 'implicit', rotulo: o.implicito },
  ]

  const oauth2: readonly CampoDeAuth[] = [
    {
      key: 'accessToken',
      rotulo: c.tokenManual,
      tipo: 'segredo',
      secao: SECAO_OAUTH2_USO,
      placeholder: d.tokenManual,
      ajuda: a.tokenManual,
    },
    {
      key: 'addTokenTo',
      rotulo: c.enviarEm,
      tipo: 'selecao',
      secao: SECAO_OAUTH2_USO,
      padrao: 'header',
      opcoes: [
        { valor: 'header', rotulo: o.headerAuthorization },
        { valor: 'queryParams', rotulo: o.queryAccessToken },
      ],
    },
    {
      key: 'headerPrefix',
      rotulo: c.prefixoDoHeader,
      tipo: 'prefixo',
      secao: SECAO_OAUTH2_USO,
      padrao: 'Bearer',
      visivel: (ler) => ler('addTokenTo') === 'header',
    },
    {
      key: 'grant_type',
      rotulo: c.fluxo,
      tipo: 'selecao',
      secao: SECAO_OAUTH2_OBTER,
      padrao: 'authorization_code',
      inicial: 'authorization_code_with_pkce',
      opcoes: grantsOAuth2,
    },
    {
      key: 'authUrl',
      rotulo: c.urlDeAutorizacao,
      tipo: 'texto',
      secao: SECAO_OAUTH2_OBTER,
      placeholder: d.urlDeAutorizacao,
      visivel: comNavegador,
      obrigatorio: precisaBuscar,
    },
    {
      key: 'accessTokenUrl',
      rotulo: c.urlDoToken,
      tipo: 'texto',
      secao: SECAO_OAUTH2_OBTER,
      placeholder: d.urlDoToken,
      visivel: comEndpointDeToken,
      obrigatorio: precisaBuscar,
    },
    {
      key: 'clientId',
      rotulo: c.clientId,
      tipo: 'texto',
      secao: SECAO_OAUTH2_OBTER,
      obrigatorio: precisaBuscar,
    },
    {
      key: 'clientSecret',
      rotulo: c.clientSecret,
      tipo: 'segredo',
      secao: SECAO_OAUTH2_OBTER,
      visivel: comEndpointDeToken,
      placeholder: d.clientSecret,
    },
    {
      ...usuario,
      secao: SECAO_OAUTH2_OBTER,
      visivel: (ler) => grant(ler) === 'password_credentials',
      obrigatorio: precisaBuscar,
    },
    {
      ...senha,
      secao: SECAO_OAUTH2_OBTER,
      visivel: (ler) => grant(ler) === 'password_credentials',
    },
    {
      key: 'scope',
      rotulo: c.escopos,
      tipo: 'texto',
      secao: SECAO_OAUTH2_OBTER,
      // texto-fixo: amostra de escopos do OpenID Connect, que são identificadores
      placeholder: 'openid profile',
      ajuda: a.escopos,
    },
    {
      key: 'challengeAlgorithm',
      rotulo: c.metodoDoDesafioPkce,
      tipo: 'selecao',
      secao: SECAO_OAUTH2_OBTER,
      padrao: 'S256',
      opcoes: [
        { valor: 'S256', rotulo: 'SHA-256 (S256)' },
        { valor: 'plain', rotulo: o.textoPuro },
      ],
      visivel: (ler) => grant(ler) === 'authorization_code_with_pkce',
      avancado: true,
    },
    {
      key: 'code_verifier',
      rotulo: c.verificadorPkce,
      tipo: 'segredo',
      secao: SECAO_OAUTH2_OBTER,
      placeholder: d.geradoACadaPedido,
      visivel: (ler) => grant(ler) === 'authorization_code_with_pkce',
      avancado: true,
    },
    {
      key: 'client_authentication',
      rotulo: c.credenciaisDoCliente,
      tipo: 'selecao',
      secao: SECAO_OAUTH2_OBTER,
      padrao: 'header',
      opcoes: [
        { valor: 'header', rotulo: o.noHeaderBasic },
        { valor: 'body', rotulo: o.noCorpo },
      ],
      visivel: comEndpointDeToken,
      avancado: true,
    },
    {
      key: 'state',
      rotulo: c.state,
      tipo: 'texto',
      secao: SECAO_OAUTH2_OBTER,
      placeholder: d.geradoACadaPedido,
      visivel: comNavegador,
      avancado: true,
    },
    {
      key: 'redirect_uri',
      rotulo: c.urlDeRetorno,
      tipo: 'texto',
      secao: SECAO_OAUTH2_OBTER,
      placeholder: d.urlDeRetorno,
      visivel: comNavegador,
      avancado: true,
    },
    {
      key: 'refreshTokenUrl',
      rotulo: c.urlDeRenovacao,
      tipo: 'texto',
      secao: SECAO_OAUTH2_OBTER,
      placeholder: d.urlDeRenovacao,
      visivel: comEndpointDeToken,
      avancado: true,
    },
    {
      key: 'tokenName',
      rotulo: c.nomeDoToken,
      tipo: 'texto',
      secao: SECAO_OAUTH2_OBTER,
      avancado: true,
    },
  ]

  return {
    bearer: [
      {
        key: 'token',
        rotulo: c.token,
        tipo: 'segredo',
        placeholder: '{{token}}',
        obrigatorio: true,
        ajuda: a.bearer,
      },
    ],

    basic: [usuario, senha],

    apikey: [
      { key: 'key', rotulo: t.comum.campos.chave, tipo: 'texto', placeholder: 'X-API-Key', obrigatorio: true },
      { key: 'value', rotulo: t.comum.campos.valor, tipo: 'segredo' },
      { key: 'in', rotulo: c.enviarEm, tipo: 'selecao', padrao: 'header', opcoes: headerOuQuery },
    ],

    digest: [
      { ...usuario, obrigatorio: true },
      senha,
      {
        key: 'algorithm',
        rotulo: c.algoritmo,
        tipo: 'selecao',
        padrao: 'MD5',
        opcoes: opcoes('MD5', 'MD5-sess', 'SHA-256', 'SHA-256-sess', 'SHA-512-256', 'SHA-512-256-sess'),
      },
      { key: 'realm', rotulo: c.realm, tipo: 'texto', avancado: true, placeholder: d.vemDoDesafio },
      { key: 'nonce', rotulo: c.nonce, tipo: 'texto', avancado: true, placeholder: d.vemDoDesafio },
      { key: 'qop', rotulo: c.qop, tipo: 'texto', avancado: true, placeholder: d.qop },
      { key: 'nonceCount', rotulo: c.contadorNc, tipo: 'texto', avancado: true, placeholder: '00000001' },
      { key: 'clientNonce', rotulo: c.nonceDoCliente, tipo: 'texto', avancado: true, placeholder: d.gerado },
      { key: 'opaque', rotulo: c.opaque, tipo: 'texto', avancado: true },
      naoRepetir,
    ],

    ntlm: [
      { ...usuario, placeholder: d.usuarioNtlm },
      senha,
      { key: 'domain', rotulo: c.dominio, tipo: 'texto', avancado: true },
      { key: 'workstation', rotulo: c.estacao, tipo: 'texto', avancado: true },
      naoRepetir,
    ],

    oauth1: [
      {
        key: 'signatureMethod',
        rotulo: c.metodoDeAssinatura,
        tipo: 'selecao',
        padrao: 'HMAC-SHA1',
        opcoes: opcoes(
          'HMAC-SHA1',
          'HMAC-SHA256',
          'HMAC-SHA512',
          'RSA-SHA1',
          'RSA-SHA256',
          'RSA-SHA512',
          'PLAINTEXT',
        ),
      },
      { key: 'consumerKey', rotulo: c.consumerKey, tipo: 'texto', obrigatorio: true },
      {
        key: 'consumerSecret',
        rotulo: c.consumerSecret,
        tipo: 'segredo',
        visivel: (ler) => !ler('signatureMethod').startsWith('RSA-'),
      },
      { key: 'token', rotulo: c.accessToken, tipo: 'segredo' },
      {
        key: 'tokenSecret',
        rotulo: c.tokenSecret,
        tipo: 'segredo',
        visivel: (ler) => !ler('signatureMethod').startsWith('RSA-'),
      },
      {
        key: 'privateKey',
        rotulo: c.chavePrivadaPem,
        tipo: 'textoLongo',
        secreto: true,
        linguagem: 'plain',
        placeholder: PEM,
        visivel: (ler) => ler('signatureMethod').startsWith('RSA-'),
        obrigatorio: (ler) => ler('signatureMethod').startsWith('RSA-'),
      },
      {
        key: 'addParamsToHeader',
        rotulo: c.parametrosNoHeader,
        tipo: 'caixa',
        ajuda: a.parametrosNoHeader,
      },
      { key: 'callback', rotulo: c.callback, tipo: 'texto', avancado: true },
      { key: 'verifier', rotulo: c.verifier, tipo: 'texto', avancado: true },
      { key: 'timestamp', rotulo: c.timestamp, tipo: 'texto', avancado: true, placeholder: d.gerado },
      { key: 'nonce', rotulo: c.nonce, tipo: 'texto', avancado: true, placeholder: d.gerado },
      { key: 'version', rotulo: c.versao, tipo: 'texto', avancado: true, placeholder: '1.0' },
      { key: 'realm', rotulo: c.realm, tipo: 'texto', avancado: true },
      { key: 'addEmptyParamsToSign', rotulo: c.assinarVazios, tipo: 'caixa', avancado: true },
      { key: 'includeBodyHash', rotulo: c.incluirHashDoCorpoOAuth1, tipo: 'caixa', avancado: true },
      { key: 'disableHeaderEncoding', rotulo: c.naoCodificarNoHeader, tipo: 'caixa', avancado: true },
    ],

    oauth2,

    awsv4: [
      { key: 'accessKey', rotulo: c.accessKey, tipo: 'texto', obrigatorio: true },
      { key: 'secretKey', rotulo: c.secretKey, tipo: 'segredo', obrigatorio: true },
      { key: 'region', rotulo: c.regiao, tipo: 'texto', padrao: 'us-east-1' },
      { key: 'service', rotulo: c.servico, tipo: 'texto', padrao: 'execute-api' },
      { key: 'addAuthDataToQuery', rotulo: c.assinarNaQuery, tipo: 'caixa' },
      { key: 'sessionToken', rotulo: c.sessionToken, tipo: 'segredo', avancado: true },
    ],

    hawk: [
      { key: 'authId', rotulo: c.hawkAuthId, tipo: 'texto', obrigatorio: true },
      { key: 'authKey', rotulo: c.hawkAuthKey, tipo: 'segredo', obrigatorio: true },
      {
        key: 'algorithm',
        rotulo: c.algoritmo,
        tipo: 'selecao',
        padrao: 'sha256',
        opcoes: opcoes('sha256', 'sha1'),
      },
      { key: 'user', rotulo: c.usuario, tipo: 'texto', avancado: true },
      { key: 'nonce', rotulo: c.nonce, tipo: 'texto', avancado: true, placeholder: d.gerado },
      { key: 'timestamp', rotulo: c.timestamp, tipo: 'texto', avancado: true, placeholder: d.gerado },
      { key: 'extraData', rotulo: c.dadosExtras, tipo: 'texto', avancado: true },
      { key: 'app', rotulo: c.appId, tipo: 'texto', avancado: true },
      { key: 'delegation', rotulo: c.delegacao, tipo: 'texto', avancado: true },
      { key: 'includePayloadHash', rotulo: c.incluirHashDoCorpo, tipo: 'caixa', avancado: true },
    ],

    jwt: [
      {
        key: 'algorithm',
        rotulo: c.algoritmo,
        tipo: 'selecao',
        padrao: 'HS256',
        opcoes: opcoes('HS256', 'HS384', 'HS512', ...ALGORITMOS_JWT_ASSIMETRICOS),
        obrigatorio: true,
      },
      {
        key: 'secret',
        rotulo: c.segredo,
        tipo: 'segredo',
        visivel: (ler) => ler('algorithm').startsWith('HS'),
        obrigatorio: (ler) => ler('algorithm').startsWith('HS'),
      },
      {
        key: 'isSecretBase64Encoded',
        rotulo: c.segredoEmBase64,
        tipo: 'caixa',
        visivel: (ler) => ler('algorithm').startsWith('HS'),
      },
      {
        key: 'privateKey',
        rotulo: c.chavePrivadaPkcs8,
        tipo: 'textoLongo',
        secreto: true,
        linguagem: 'plain',
        placeholder: PEM,
        visivel: (ler) => !ler('algorithm').startsWith('HS'),
        obrigatorio: (ler) => !ler('algorithm').startsWith('HS'),
      },
      {
        key: 'payload',
        rotulo: c.payload,
        tipo: 'textoLongo',
        linguagem: 'json',
        placeholder: '{\n  "sub": "123",\n  "iat": {{$timestamp}}\n}',
        ajuda: a.payloadJwt,
      },
      {
        key: 'addTokenTo',
        rotulo: c.enviarEm,
        tipo: 'selecao',
        padrao: 'header',
        opcoes: [
          { valor: 'header', rotulo: o.headerAuthorization },
          { valor: 'queryParam', rotulo: o.queryString },
        ],
      },
      {
        key: 'headerPrefix',
        rotulo: c.prefixoDoHeader,
        tipo: 'prefixo',
        padrao: 'Bearer',
        visivel: (ler) => ler('addTokenTo') === 'header',
      },
      {
        key: 'queryParamKey',
        rotulo: c.nomeDoParametro,
        tipo: 'texto',
        padrao: 'token',
        visivel: (ler) => ler('addTokenTo') !== 'header',
      },
      {
        key: 'header',
        rotulo: c.cabecalhoExtraJwt,
        tipo: 'textoLongo',
        linguagem: 'json',
        avancado: true,
        placeholder: '{\n  "typ": "JWT"\n}',
        ajuda: a.cabecalhoJwt,
      },
    ],

    edgegrid: [
      { key: 'accessToken', rotulo: c.accessToken, tipo: 'segredo', obrigatorio: true },
      { key: 'clientToken', rotulo: c.clientToken, tipo: 'segredo', obrigatorio: true },
      { key: 'clientSecret', rotulo: c.clientSecret, tipo: 'segredo', obrigatorio: true },
      {
        key: 'baseURL',
        rotulo: c.urlBase,
        tipo: 'texto',
        placeholder: 'https://akab-….akamaiapis.net',
        ajuda: a.urlBase,
      },
      { key: 'nonce', rotulo: c.nonce, tipo: 'texto', avancado: true, placeholder: d.gerado },
      { key: 'timestamp', rotulo: c.timestamp, tipo: 'texto', avancado: true, placeholder: d.gerado },
      {
        key: 'headersToSign',
        rotulo: c.headersAssinados,
        tipo: 'texto',
        avancado: true,
        placeholder: d.headersAssinados,
      },
      { key: 'maxBodySize', rotulo: c.bytesDoCorpoNoHash, tipo: 'texto', avancado: true, padrao: '131072' },
    ],

    asap: [
      {
        key: 'alg',
        rotulo: c.algoritmo,
        tipo: 'selecao',
        padrao: 'RS256',
        opcoes: opcoes(...ALGORITMOS_JWT_ASSIMETRICOS),
      },
      { key: 'iss', rotulo: c.emissor, tipo: 'texto', obrigatorio: true },
      { key: 'aud', rotulo: c.audiencia, tipo: 'texto', obrigatorio: true },
      { key: 'kid', rotulo: c.idDaChave, tipo: 'texto', obrigatorio: true },
      {
        key: 'privateKey',
        rotulo: c.chavePrivada,
        tipo: 'textoLongo',
        secreto: true,
        linguagem: 'plain',
        placeholder: d.chavePrivadaAsap,
        obrigatorio: true,
      },
      { key: 'sub', rotulo: c.assunto, tipo: 'texto', avancado: true, placeholder: d.assuntoAsap },
      { key: 'exp', rotulo: c.validadeEmSegundos, tipo: 'texto', avancado: true, padrao: '3600' },
      {
        key: 'claims',
        rotulo: c.claimsAdicionais,
        tipo: 'textoLongo',
        linguagem: 'json',
        avancado: true,
        placeholder: d.claimsAsap,
      },
    ],
  }
}

// Uma tabela por dicionário: o formulário consulta a tabela várias vezes a cada
// desenho, e montá-la de novo a cada consulta seria trabalho à toa. A chave é o
// próprio dicionário, que é um objeto só por idioma; trocar o idioma troca a
// chave, e a tabela nova sai no idioma novo.
const tabelas = new WeakMap<Textos, TabelaDeCampos>()

/** A tabela inteira no idioma de `t` — por padrão, o idioma em vigor. */
export function camposDeAuth(t: Textos = textos()): TabelaDeCampos {
  let tabela = tabelas.get(t)
  if (!tabela) {
    tabela = montarTabela(t)
    tabelas.set(t, tabela)
  }
  return tabela
}

/** Os campos de um tipo, no idioma em vigor; vazio para os que não têm nenhum. */
export function camposDoTipo(type: AuthType): readonly CampoDeAuth[] {
  return camposDeAuth()[type] ?? []
}

/** O valor que o campo mostra: o gravado ou, sem ele, o padrão. */
export function valorDoCampo(auth: Auth, campo: CampoDeAuth): string {
  return authParam(auth, campo.key) || campo.padrao || ''
}

/**
 * Um leitor dos parâmetros em vigor do tipo da autenticação: o gravado, ou o
 * padrão do campo de mesmo nome. É o que as funções `visivel` e `obrigatorio`
 * recebem — "addTokenTo" ausente tem de valer "header" também para decidir se o
 * prefixo aparece.
 */
export function leitorDe(auth: Auth): Leitor {
  const campos = camposDoTipo(auth.type)
  return (key) => {
    const campo = campos.find((c) => c.key === key)
    return campo ? valorDoCampo(auth, campo) : authParam(auth, key)
  }
}

/** Os campos do tipo que se aplicam à configuração atual, na ordem do formulário. */
export function camposVisiveis(auth: Auth): CampoDeAuth[] {
  const ler = leitorDe(auth)
  return camposDoTipo(auth.type).filter((c) => !c.visivel || c.visivel(ler))
}

function ehObrigatorio(campo: CampoDeAuth, ler: Leitor): boolean {
  return typeof campo.obrigatorio === 'function' ? campo.obrigatorio(ler) : Boolean(campo.obrigatorio)
}

/**
 * Os campos obrigatórios que estão em branco, entre os que aparecem. O
 * formulário só avisa — quem recusa é o servidor, na hora de assinar —, então
 * um campo escondido pela configuração nunca é cobrado.
 */
export function camposFaltando(auth: Auth): CampoDeAuth[] {
  const ler = leitorDe(auth)
  return camposVisiveis(auth).filter((c) => ehObrigatorio(c, ler) && ler(c.key).trim() === '')
}

/**
 * Diz se algum campo obrigatório à vista já foi preenchido. As seleções não
 * contam: elas nascem com valor, sem ninguém ter escolhido nada.
 */
export function comecouAPreencher(auth: Auth): boolean {
  const ler = leitorDe(auth)
  return camposVisiveis(auth).some(
    (c) => c.tipo !== 'selecao' && ehObrigatorio(c, ler) && ler(c.key).trim() !== '',
  )
}

/** Diz se o campo é obrigatório na configuração atual. */
export function campoObrigatorio(auth: Auth, campo: CampoDeAuth): boolean {
  return ehObrigatorio(campo, leitorDe(auth))
}

/**
 * Grava o valor de um campo. A caixa vira "true" ou some — desligada é o
 * padrão de todas as caixas do Postman, e ausente diz o mesmo sem pesar no
 * JSON. O resto vai como foi digitado, sem aparar: um espaço no prefixo é a
 * escolha de "sem prefixo", e não sujeira.
 */
export function gravarCampo(auth: Auth, campo: CampoDeAuth, valor: string | boolean): Auth {
  if (campo.tipo === 'caixa') {
    const ligado = valor === true || valor === 'true'
    const padraoLigado = campo.padrao === 'true'
    return setAuthParam(auth, campo.key, ligado === padraoLigado ? '' : String(ligado))
  }
  return setAuthParam(auth, campo.key, String(valor))
}

/**
 * Os cinco campos planos que guardam credencial. Trocar de tipo escreve vazio
 * neles, e não os omite: o servidor mescla o que chega com o que está salvo, e
 * é o vazio escrito que apaga o valor antigo.
 */
const PLANOS_COM_VALOR = { token: 'token', username: 'username', password: 'password', key: 'key', value: 'apiValue' } as const

/**
 * A autenticação depois de escolher outro tipo.
 *
 * O que o tipo anterior tinha e o novo não usa vai embora — um segredo de
 * OAuth 1.0 não pode ficar guardado, invisível, numa requisição que agora é
 * Basic. O que os dois usam fica: usuário e senha passam do Basic para o
 * Digest sem redigitar. Seleções sem valor ganham o valor inicial, para o JSON
 * dizer o mesmo que a tela.
 */
export function trocarTipoDeAuth(auth: Auth, novo: AuthType): Auth {
  if (novo === auth.type) return auth

  const campos = camposDoTipo(novo)
  const usadas = new Set(campos.map((c) => c.key))

  let saida: Auth = { type: novo }
  for (const [nome, campo] of Object.entries(PLANOS_COM_VALOR)) {
    saida = { ...saida, [campo]: usadas.has(nome) ? authParam(auth, nome) : '' }
  }
  if (usadas.has('in') && auth.in) saida.in = auth.in

  const params: Record<string, string> = {}
  for (const c of campos) {
    if (Object.hasOwn(PLANOS_COM_VALOR, c.key) || c.key === 'in') continue
    const valor = authParam(auth, c.key) || (c.tipo === 'selecao' ? (c.inicial ?? c.padrao ?? '') : '')
    if (valor !== '') params[c.key] = valor
  }
  if (Object.keys(params).length > 0) saida.params = params
  return saida
}

/**
 * Os parâmetros gravados que o formulário do tipo não mostra — os que vieram de
 * uma importação (`tokenRequestParams` do OAuth 2.0, por exemplo). Continuam
 * guardados e vão ao servidor; a tela só avisa que existem.
 */
export function parametrosSemCampo(auth: Auth): string[] {
  const conhecidas = new Set(camposDoTipo(auth.type).map((c) => c.key))
  return Object.keys(auth.params ?? {})
    .filter((k) => !conhecidas.has(k) && (auth.params?.[k] ?? '') !== '')
    .sort()
}

// ---- Herança ------------------------------------------------------------------

/** Um nível de onde a autenticação pode vir, do mais próximo ao mais distante. */
export interface NivelDeAuth {
  origem: 'pasta' | 'coleção'
  nome: string
  /** Ausente numa pasta gravada antes de pasta ter autenticação: vale como herdar. */
  auth?: Auth
}

/** De onde vem a autenticação herdada, para o editor dizer "herdando de …". */
export interface AuthHerdada {
  origem: 'pasta' | 'coleção'
  nome: string
  type: AuthType
}

/**
 * Sobe a cadeia até o primeiro nível que não herda — a regra do Postman e do
 * servidor. `none` também para a subida: "sem autenticação" numa pasta vale
 * para tudo dentro dela. Sem ninguém, devolve null: não há o que herdar.
 *
 * `niveis` vai da pasta mais próxima até a coleção.
 */
export function resolverHeranca(niveis: readonly NivelDeAuth[]): AuthHerdada | null {
  for (const nivel of niveis) {
    const type = nivel.auth?.type
    if (type && type !== 'inherit') return { origem: nivel.origem, nome: nivel.nome, type }
  }
  return null
}

/**
 * A frase que o editor mostra em "herdar", no idioma de `t`: "Herdando da
 * pasta Admin: Bearer token."
 */
export function descreverHeranca(h: AuthHerdada | null, t: Textos = textos()): string {
  if (!h) return t.auth.heranca.nenhuma
  // Um tipo que veio de fora e o dicionário não conhece aparece pelo nome técnico.
  const tipo = (rotulosDosTipos(t) as Partial<Record<string, string>>)[h.type] ?? h.type
  return h.origem === 'pasta' ? t.auth.heranca.daPasta(h.nome, tipo) : t.auth.heranca.daColecao(h.nome, tipo)
}
