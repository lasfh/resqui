import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'

/**
 * Textos da autenticação: o editor de auth (seletor de tipo e o formulário
 * genérico de lib/auth-fields.ts), o bloco do token e o login do OAuth 2.0, e o
 * diálogo da pasta.
 *
 * Palavras que já existem em `comum` (Tipo, Chave, Valor, Nome, Salvar,
 * Cancelar, Mostrar valor…) não se repetem aqui: o componente as lê de lá.
 *
 * Os nomes de parâmetro que as especificações escrevem em inglês (Nonce,
 * Realm, Client ID, Access key…) também estão aqui, iguais nas três línguas:
 * são rótulos da tela como os outros, e uma língua nova decide por si se os
 * mantém.
 */
export const auth = {
  // O nome de cada tipo, no seletor e no texto de herança. As chaves são os
  // valores de `AuthType`.
  tipos: {
    inherit: 'Herdar da pasta ou coleção',
    none: 'Sem autenticação',
    bearer: 'Bearer token',
    basic: 'Basic',
    apikey: 'API key',
    digest: 'Digest',
    ntlm: 'NTLM',
    oauth1: 'OAuth 1.0',
    oauth2: 'OAuth 2.0',
    awsv4: 'AWS Signature v4',
    hawk: 'Hawk',
    jwt: 'JWT Bearer',
    edgegrid: 'Akamai EdgeGrid',
    asap: 'Atlassian ASAP',
  },

  // Os títulos dos grupos no seletor de tipo.
  grupos: {
    basico: 'Básicos',
    assinatura: 'Assinatura e tokens',
    oauth: 'OAuth',
  },

  editor: {
    semAutenticacao: 'Nenhuma credencial é enviada, nem a da pasta ou da coleção.',
    tipoSemFormulario: 'O Resqui ainda não edita este tipo. Os parâmetros importados continuam salvos.',
    // `lista` são os nomes dos parâmetros, já desenhados em fonte de código.
    parametrosSemCampo: (n: number, lista: ReactNode) =>
      n === 1
        ? marcar('Um parâmetro importado sem campo aqui continua salvo: ', lista, '.')
        : marcar(`${n} parâmetros importados sem campo aqui continuam salvos: `, lista, '.'),
  },

  // O que "herdar" diz. `tipo` é o nome do tipo, de `tipos`.
  heranca: {
    generica: 'Usa a autenticação da pasta mais próxima ou da coleção.',
    nenhuma: 'Não há autenticação para herdar. A requisição vai sem.',
    daPasta: (nome: string, tipo: string) => `Herdando da pasta ${nome}: ${tipo}.`,
    daColecao: (nome: string, tipo: string) => `Herdando da coleção ${nome}: ${tipo}.`,
  },

  // O formulário genérico (components/auth/campos.tsx).
  formulario: {
    avancado: 'Avançado',
    avancadoPreenchido: 'Há campos avançados preenchidos',
    faltaPreencher: (campos: string) => `Falta preencher: ${campos}.`,
    // `linhas` vem pronto de comum.contagens.linhas.
    chaveEscondida: (linhas: string) => `Chave oculta (${linhas}).`,
    esconder: 'Ocultar',
    prefixoNenhum: 'Nenhum',
    semPrefixo: 'Sem prefixo',
    tokenPuro: 'Authorization: <token>',
    prefixoPadrao: (prefixo: string) => `Authorization: ${prefixo} <token>`,
  },

  // Os rótulos dos campos da tabela de lib/auth-fields.ts.
  campos: {
    usuario: 'Usuário',
    senha: 'Senha',
    naoRepetir: 'Parar no 401, sem reenviar com a credencial',
    token: 'Token',
    enviarEm: 'Enviar em',
    algoritmo: 'Algoritmo',
    // Digest
    realm: 'Realm',
    nonce: 'Nonce',
    qop: 'QOP',
    contadorNc: 'Contador (nc)',
    nonceDoCliente: 'Nonce do cliente',
    opaque: 'Opaque',
    // NTLM
    dominio: 'Domínio',
    estacao: 'Estação',
    // OAuth 1.0
    metodoDeAssinatura: 'Método de assinatura',
    consumerKey: 'Consumer key',
    consumerSecret: 'Consumer secret',
    accessToken: 'Access token',
    tokenSecret: 'Token secret',
    chavePrivadaPem: 'Chave privada (PEM)',
    parametrosNoHeader: 'Parâmetros no header Authorization',
    callback: 'Callback',
    verifier: 'Verifier',
    timestamp: 'Timestamp',
    versao: 'Versão',
    assinarVazios: 'Assinar também os parâmetros vazios',
    incluirHashDoCorpoOAuth1: 'Incluir o hash do corpo (oauth_body_hash)',
    naoCodificarNoHeader: 'Não codificar os valores no header',
    // OAuth 2.0
    tokenManual: 'Token manual',
    prefixoDoHeader: 'Prefixo do header',
    fluxo: 'Grant type',
    urlDeAutorizacao: 'URL de autorização',
    urlDoToken: 'URL do token',
    clientId: 'Client ID',
    clientSecret: 'Client secret',
    escopos: 'Escopos',
    metodoDoDesafioPkce: 'Método do desafio PKCE',
    verificadorPkce: 'Verificador PKCE',
    credenciaisDoCliente: 'Autenticação do cliente',
    state: 'State',
    urlDeRetorno: 'URL de retorno',
    urlDeRenovacao: 'URL de renovação',
    nomeDoToken: 'Nome do token',
    // AWS Signature v4
    accessKey: 'Access key',
    secretKey: 'Secret key',
    regiao: 'Região',
    servico: 'Serviço',
    assinarNaQuery: 'Assinar na query string (URL pré-assinada)',
    sessionToken: 'Session token',
    // Hawk
    hawkAuthId: 'Hawk Auth ID',
    hawkAuthKey: 'Hawk Auth Key',
    dadosExtras: 'Dados extras (ext)',
    appId: 'App ID',
    delegacao: 'Delegação (dlg)',
    incluirHashDoCorpo: 'Incluir o hash do corpo',
    // JWT
    segredo: 'Segredo',
    segredoEmBase64: 'O segredo está em base64',
    chavePrivadaPkcs8: 'Chave privada (PEM PKCS#8)',
    payload: 'Payload',
    nomeDoParametro: 'Nome do parâmetro',
    cabecalhoExtraJwt: 'Header extra do JWT',
    // Akamai EdgeGrid
    clientToken: 'Client token',
    urlBase: 'URL base',
    headersAssinados: 'Headers assinados',
    bytesDoCorpoNoHash: 'Bytes do corpo no hash',
    // Atlassian ASAP
    emissor: 'Emissor (iss)',
    audiencia: 'Audiência (aud)',
    idDaChave: 'ID da chave (kid)',
    chavePrivada: 'Chave privada',
    assunto: 'Assunto (sub)',
    validadeEmSegundos: 'Validade em segundos',
    claimsAdicionais: 'Claims adicionais',
  },

  // As frases embaixo dos campos.
  ajudas: {
    tokenManual: 'Se preenchido, nenhum token é buscado.',
    escopos: 'Separados por espaço.',
    bearer: 'Authorization: Bearer <token>',
    parametrosNoHeader: 'Desligado, vão no corpo (POST e PUT com formulário) ou na query string.',
    payloadJwt: 'Inclua iat e exp se precisar. Nenhuma claim é acrescentada.',
    cabecalhoJwt: 'O alg sai sempre do algoritmo escolhido acima.',
    urlBase: 'Assina com o host desta URL, e não com o da requisição.',
  },

  // O que aparece no campo vazio. Amostras de valor seguem a língua; código
  // (PEM, JSON sem palavra) fica na tabela.
  dicas: {
    tokenManual: 'Vazio: o token obtido',
    urlDeAutorizacao: 'https://id.exemplo.com/authorize',
    urlDoToken: 'https://id.exemplo.com/token',
    clientSecret: 'Opcional em cliente público',
    geradoACadaPedido: 'Vazio: gerado a cada login',
    urlDeRetorno: 'Vazio: a do Resqui',
    urlDeRenovacao: 'Vazio: a URL do token',
    vemDoDesafio: 'Vem do desafio do servidor',
    qop: 'auth ou auth-int',
    gerado: 'Gerado',
    usuarioNtlm: 'usuario ou DOMÍNIO\\usuario',
    headersAssinados: 'X-Um, X-Outro',
    chavePrivadaAsap: '-----BEGIN PRIVATE KEY-----  ou  data:application/pkcs8;kid=…;base64,…',
    assuntoAsap: 'Vazio: o emissor',
    claimsAsap: '{\n  "escopo": "leitura"\n}',
  },

  // As opções das seleções que não são nome técnico.
  opcoes: {
    queryString: 'Query string',
    codigoComPkce: 'Código de autorização com PKCE',
    codigoDeAutorizacao: 'Código de autorização',
    credenciaisDoCliente: 'Credenciais do cliente',
    senhaDoUsuario: 'Senha do usuário',
    implicito: 'Implícito',
    headerAuthorization: 'Header Authorization',
    queryAccessToken: 'Query string (access_token)',
    textoPuro: 'Texto puro (plain)',
    noHeaderBasic: 'No header (Basic)',
    noCorpo: 'No corpo',
  },

  // O formulário próprio do OAuth 2.0 e o bloco do token.
  oauth2: {
    secaoUso: 'Como o token é enviado',
    secaoObter: 'Como o token é obtido',
    notaImplicito: 'Desaconselhado. Prefira o código de autorização com PKCE se o provedor aceitar.',
    notaSenha: 'A senha do usuário vai para o servidor de autorização. Use só se a API exigir.',
    notaTokenNaUrl: 'O token na URL fica em históricos e logs. Use só se a API não aceitar o header.',
    naoFoiPossivelConsultar: 'Não foi possível consultar o token.',
    naoFoiPossivelObter: 'Não foi possível obter o token.',
    naoFoiPossivelEsquecer: 'Não foi possível remover o token.',
    loginConcluido: 'Login concluído. Token guardado.',
    consultando: 'Consultando o token guardado…',
    tokenGuardado: 'Token guardado',
    renovadoNaProxima: 'Será renovado na próxima requisição.',
    renovavel: 'Renovável sem novo login.',
    semRefreshToken: 'Obtenha um novo.',
    // `lista` é o escopo, já desenhado em fonte de código.
    escopos: (lista: ReactNode) => marcar('Escopos: ', lista),
    nenhumTokenGuardado: 'Nenhum token guardado.',
    obterAbreLogin: 'O login do provedor abre em outra aba.',
    pedeSozinho: 'Ele é obtido ao enviar a requisição.',
    preenchaAntes: 'Preencha a configuração do token antes',
    obterNovoToken: 'Obter novo token',
    obterToken: 'Obter token',
    esquecerToken: 'Remover token',
    urlParaCadastrar: 'URL de retorno para cadastrar no provedor',
    retornoDeOutro: (url: string) =>
      `O login volta para ${url}, e não para o Resqui. No fim, cole a URL em que ele parar.`,
  },

  // A validade de um token guardado (lib/api-oauth.ts). `duracao` vem de
  // comum.contagens (minutos, horas, dias) ou de `menosDeUmMinuto`.
  validade: {
    naoInformada: 'O provedor não informou a validade.',
    ilegivel: 'Validade ilegível.',
    venceuHa: (duracao: string) => `Venceu há ${duracao}.`,
    valePorMais: (duracao: string) => `Vence em ${duracao}.`,
    menosDeUmMinuto: 'menos de um minuto',
    // `horas` vem pronto de comum.contagens.horas.
    horasEMinutos: (horas: string, minutos: number) => `${horas} e ${minutos} min`,
    loginExpirou: 'O login expirou. Obtenha o token de novo.',
  },

  // O diálogo que acompanha o login do OAuth 2.0 no navegador.
  login: {
    titulo: 'Obter token OAuth 2.0',
    descricaoImplicito: 'Conclua o login na aba que abriu. Depois copie a URL em que ela parou e cole abaixo.',
    descricao: 'Conclua o login na aba que abriu. O token chega aqui sozinho.',
    abrirDeNovo: 'Abrir o login de novo',
    aguardando: 'Esperando o login…',
    urlDeRetorno: 'URL de retorno',
    naoVoltou: 'Não voltou sozinho? Cole a URL de retorno',
    concluir: 'Concluir',
    usoUnico: 'Esta URL dá acesso à conta. Cole-a só aqui, sem demora.',
    provedorRecusou: 'O provedor recusou o login.',
    naoFoiPossivelAcompanhar: 'Não foi possível acompanhar o login.',
    naoFoiPossivelConcluir: 'Não foi possível concluir com esta URL.',
  },

  // O diálogo da pasta.
  pasta: {
    carregandoPasta: 'Carregando a pasta…',
    titulo: (nome: string) => `Pasta “${nome}”`,
    descricao: 'Headers, autenticação e scripts da pasta valem para todas as requisições dentro dela.',
    abaGeral: 'Geral',
    descricaoDica: 'Para que serve esta pasta, parâmetros comuns, avisos. Aceita Markdown.',
    headersDica: 'Um header de mesmo nome na requisição tem prioridade.',
    semHeaders: 'Nenhum header nesta pasta.',
    naoFoiPossivelSalvar: 'Não foi possível salvar a pasta.',
  },
}
