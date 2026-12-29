/**
 * Os trechos prontos e o autocompletar de `pm.*` do editor de scripts: a lista
 * do que se oferece e as contas puras de onde e como inserir. Nada aqui toca o
 * DOM — quem aplica a edição no campo é o editor, pelo mesmo caminho das
 * outras edições dele, para o desfazer continuar funcionando.
 */

import { textos, type Textos } from '../i18n/index.ts'
import type { FaseDoTrecho, MembroPm, TrechoPronto } from './scripts-types'

/**
 * Uma troca de texto no campo e a seleção que fica depois dela. É o mesmo
 * formato das edições do editor de código (`code-editor-comandos`), escrito de
 * novo aqui para este módulo não depender de um arquivo de componente.
 */
export interface EdicaoDeTrecho {
  de: number
  ate: number
  texto: string
  selecao: readonly [number, number]
}

// ---- Trechos prontos ----

/** Os textos do editor de scripts, no idioma pedido. */
type DoScripts = Textos['scripts']

/** Os nomes de exemplo que o código dos trechos usa. */
type NomesDoCodigo = DoScripts['codigo']

/**
 * Um trecho antes de ganhar o idioma: o que não muda de língua (id, fase,
 * grupo) e o código como função dos textos, porque o nome do teste e os nomes
 * de exemplo dentro dele saem no idioma em vigor.
 */
interface ModeloDeTrecho {
  id: string
  /** Onde ficam o título, a descrição e o nome do teste, no dicionário. */
  chave: keyof DoScripts['trechos']
  /** A categoria em que aparece, pela chave no dicionário. */
  grupo: keyof DoScripts['categorias']
  fase: FaseDoTrecho
  codigo: (s: DoScripts, c: NomesDoCodigo) => string
}

/**
 * Um texto como literal de JavaScript entre aspas simples. O nome do teste vem
 * do dicionário, e uma tradução com apóstrofo ("Response's") não pode fechar a
 * aspa no meio do código.
 */
function aspas(texto: string): string {
  return `'${texto.replace(/\\/g, '\\\\').replace(/'/g, "\\'")}'`
}

/** Um `pm.test` com o nome dado e as linhas do corpo, recuadas. */
function teste(nome: string, ...corpo: string[]): string {
  return [`pm.test(${aspas(nome)}, () => {`, ...corpo.map((linha) => `  ${linha}`), '})'].join('\n')
}

/**
 * Os clássicos do painel de trechos do Postman, com os valores de exemplo à
 * mostra para serem trocados. Aspas simples e sem ponto e vírgula, como o
 * resto do código que o Resqui escreve. O texto vem do dicionário na hora de
 * desenhar (`trechosProntos`): guardado aqui, ficaria no idioma do carregamento.
 */
const MODELOS: readonly ModeloDeTrecho[] = [
  // Testes da resposta
  {
    id: 'status-200',
    chave: 'status200',
    grupo: 'testes',
    fase: 'test',
    codigo: (s) => teste(s.trechos.status200.teste, 'pm.response.to.have.status(200)'),
  },
  {
    id: 'status-sucesso',
    chave: 'statusSucesso',
    grupo: 'testes',
    fase: 'test',
    codigo: (s) => teste(s.trechos.statusSucesso.teste, 'pm.response.to.be.success'),
  },
  {
    id: 'status-um-de',
    chave: 'statusUmDe',
    grupo: 'testes',
    fase: 'test',
    codigo: (s) =>
      teste(s.trechos.statusUmDe.teste, 'pm.expect(pm.response.code).to.be.oneOf([200, 201, 202])'),
  },
  {
    id: 'corpo-contem',
    chave: 'corpoContem',
    grupo: 'testes',
    fase: 'test',
    codigo: (s, c) =>
      teste(s.trechos.corpoContem.teste, `pm.expect(pm.response.text()).to.include(${aspas(c.textoProcurado)})`),
  },
  {
    id: 'corpo-igual',
    chave: 'corpoIgual',
    grupo: 'testes',
    fase: 'test',
    codigo: (s, c) => teste(s.trechos.corpoIgual.teste, `pm.response.to.have.body(${aspas(c.textoEsperado)})`),
  },
  {
    id: 'valor-json',
    chave: 'valorJson',
    grupo: 'testes',
    fase: 'test',
    codigo: (s, c) =>
      teste(
        s.trechos.valorJson.teste,
        `const ${c.dados} = pm.response.json()`,
        `pm.expect(${c.dados}.${c.campo}).to.eql(100)`,
      ),
  },
  {
    id: 'campo-json-presente',
    chave: 'campoJsonPresente',
    grupo: 'testes',
    fase: 'test',
    codigo: (s, c) => teste(s.trechos.campoJsonPresente.teste, `pm.response.to.have.jsonBody(${aspas(`${c.dados}.id`)})`),
  },
  {
    id: 'header-presente',
    chave: 'headerPresente',
    grupo: 'testes',
    fase: 'test',
    codigo: (s) => teste(s.trechos.headerPresente.teste, "pm.response.to.have.header('Content-Type')"),
  },
  {
    id: 'header-valor',
    chave: 'headerValor',
    grupo: 'testes',
    fase: 'test',
    codigo: (s) =>
      teste(
        s.trechos.headerValor.teste,
        "pm.expect(pm.response.headers.get('Content-Type')).to.include('application/json')",
      ),
  },
  {
    id: 'cookie-presente',
    chave: 'cookiePresente',
    grupo: 'testes',
    fase: 'test',
    codigo: (s, c) => teste(s.trechos.cookiePresente.teste, `pm.expect(pm.cookies.has(${aspas(c.sessao)})).to.be.true`),
  },
  {
    id: 'tempo-abaixo',
    chave: 'tempoAbaixo',
    grupo: 'testes',
    fase: 'test',
    codigo: (s) => teste(s.trechos.tempoAbaixo.teste, 'pm.expect(pm.response.responseTime).to.be.below(200)'),
  },
  {
    id: 'guardar-da-resposta',
    chave: 'guardarDaResposta',
    grupo: 'testes',
    fase: 'test',
    codigo: (_, c) => `const ${c.dados} = pm.response.json()\npm.environment.set('token', ${c.dados}.token)`,
  },

  // Variáveis
  {
    id: 'definir-ambiente',
    chave: 'definirAmbiente',
    grupo: 'variaveis',
    fase: 'ambas',
    codigo: (_, c) => `pm.environment.set(${aspas(c.nome)}, ${aspas(c.valor)})`,
  },
  {
    id: 'definir-colecao',
    chave: 'definirColecao',
    grupo: 'variaveis',
    fase: 'ambas',
    codigo: (_, c) => `pm.collectionVariables.set(${aspas(c.nome)}, ${aspas(c.valor)})`,
  },
  {
    id: 'definir-global',
    chave: 'definirGlobal',
    grupo: 'variaveis',
    fase: 'ambas',
    codigo: (_, c) => `pm.globals.set(${aspas(c.nome)}, ${aspas(c.valor)})`,
  },
  {
    id: 'definir-local',
    chave: 'definirLocal',
    grupo: 'variaveis',
    fase: 'ambas',
    codigo: (_, c) => `pm.variables.set(${aspas(c.nome)}, ${aspas(c.valor)})`,
  },
  {
    id: 'ler-variavel',
    chave: 'lerVariavel',
    grupo: 'variaveis',
    fase: 'ambas',
    codigo: (_, c) => `const ${c.valor} = pm.variables.get(${aspas(c.nome)})`,
  },
  {
    id: 'ler-ambiente',
    chave: 'lerAmbiente',
    grupo: 'variaveis',
    fase: 'ambas',
    codigo: (_, c) => `const ${c.valor} = pm.environment.get(${aspas(c.nome)})`,
  },
  {
    id: 'substituir-variaveis',
    chave: 'substituirVariaveis',
    grupo: 'variaveis',
    fase: 'ambas',
    codigo: (_, c) => `const url = pm.variables.replaceIn(${aspas(`{{baseUrl}}/${c.recurso}`)})`,
  },
  {
    id: 'limpar-ambiente',
    chave: 'limparAmbiente',
    grupo: 'variaveis',
    fase: 'ambas',
    codigo: (_, c) => `pm.environment.unset(${aspas(c.nome)})`,
  },
  {
    id: 'limpar-colecao',
    chave: 'limparColecao',
    grupo: 'variaveis',
    fase: 'ambas',
    codigo: (_, c) => `pm.collectionVariables.unset(${aspas(c.nome)})`,
  },
  {
    id: 'limpar-global',
    chave: 'limparGlobal',
    grupo: 'variaveis',
    fase: 'ambas',
    codigo: (_, c) => `pm.globals.unset(${aspas(c.nome)})`,
  },

  // Requisição
  {
    id: 'header-na-requisicao',
    chave: 'headerNaRequisicao',
    grupo: 'requisicao',
    fase: 'prerequest',
    codigo: () => "pm.request.headers.upsert({ key: 'X-Request-Id', value: pm.variables.replaceIn('{{$guid}}') })",
  },
  {
    id: 'query-na-requisicao',
    chave: 'queryNaRequisicao',
    grupo: 'requisicao',
    fase: 'prerequest',
    codigo: (_, c) => `pm.request.url.addQueryParams(${aspas(`${c.pagina}=1`)})`,
  },
  {
    id: 'enviar-get',
    chave: 'enviarGet',
    grupo: 'requisicao',
    fase: 'ambas',
    codigo: (_, c) =>
      [
        `pm.sendRequest(pm.variables.replaceIn(${aspas(`{{baseUrl}}/${c.recurso}`)}), (${c.erro}, ${c.resposta}) => {`,
        `  if (${c.erro}) {`,
        `    console.error(${c.erro})`,
        '    return',
        '  }',
        `  console.log(${c.resposta}.json())`,
        '})',
      ].join('\n'),
  },
  {
    id: 'enviar-post',
    chave: 'enviarPost',
    grupo: 'requisicao',
    fase: 'ambas',
    codigo: (_, c) =>
      [
        'pm.sendRequest(',
        '  {',
        "    url: pm.variables.replaceIn('{{baseUrl}}/login'),",
        "    method: 'POST',",
        "    header: { 'Content-Type': 'application/json' },",
        '    body: {',
        "      mode: 'raw',",
        `      raw: JSON.stringify({ ${c.usuario}: ${aspas(c.nome)}, ${c.senha}: pm.environment.get(${aspas(c.senha)}) }),`,
        '    },',
        '  },',
        `  (${c.erro}, ${c.resposta}) => {`,
        `    if (${c.erro}) return console.error(${c.erro})`,
        `    pm.environment.set('token', ${c.resposta}.json().token)`,
        '  },',
        ')',
      ].join('\n'),
  },

  // Fluxo da rodada
  {
    id: 'proxima-requisicao',
    chave: 'proximaRequisicao',
    grupo: 'fluxo',
    fase: 'ambas',
    codigo: (_, c) => `pm.execution.setNextRequest(${aspas(c.nomeDaRequisicao)})`,
  },
  {
    id: 'encerrar-iteracao',
    chave: 'encerrarIteracao',
    grupo: 'fluxo',
    fase: 'ambas',
    codigo: () => 'pm.execution.setNextRequest(null)',
  },
  {
    id: 'pular-requisicao',
    chave: 'pularRequisicao',
    grupo: 'fluxo',
    fase: 'prerequest',
    codigo: () => "if (!pm.environment.get('token')) {\n  pm.execution.skipRequest()\n}",
  },

  // Console
  {
    id: 'log',
    chave: 'log',
    grupo: 'console',
    fase: 'ambas',
    codigo: (_, c) => `console.log(${aspas(c.mensagem)}, pm.info.requestName)`,
  },
  {
    id: 'log-resposta',
    chave: 'logResposta',
    grupo: 'console',
    fase: 'test',
    codigo: () => 'console.log(pm.response.text())',
  },
]

// Um idioma monta a lista uma vez só: os dicionários são objetos fixos, então
// a identidade deles serve de chave, e trocar o idioma é trocar de entrada.
const trechosPorIdioma = new WeakMap<Textos, readonly TrechoPronto[]>()

/**
 * Os trechos prontos no idioma dos textos dados (o padrão é o em vigor):
 * título, descrição, grupo e o código inserido, com o nome do teste e os
 * nomes de exemplo na mesma língua.
 */
export function trechosProntos(t: Textos = textos()): readonly TrechoPronto[] {
  const pronta = trechosPorIdioma.get(t)
  if (pronta) return pronta
  const s = t.scripts
  const lista = MODELOS.map(
    (m): TrechoPronto => ({
      id: m.id,
      titulo: s.trechos[m.chave].titulo,
      descricao: s.trechos[m.chave].descricao,
      categoria: s.categorias[m.grupo],
      fase: m.fase,
      codigo: m.codigo(s, s.codigo),
    }),
  )
  trechosPorIdioma.set(t, lista)
  return lista
}

/** Diz se um trecho serve à fase que está sendo editada. */
export function trechoServe(trecho: TrechoPronto, fase: 'prerequest' | 'test'): boolean {
  return trecho.fase === 'ambas' || trecho.fase === fase
}

/** Tira acentos e caixa, para a busca achar "variavel" em "Variável". */
function normalizar(texto: string): string {
  return texto.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
}

/**
 * Os trechos de uma fase que casam com a busca, agrupados pela categoria na
 * ordem em que as categorias aparecem na lista. Cada palavra da busca tem de
 * aparecer no título, na descrição ou no código.
 */
export function trechosAgrupados(
  fase: 'prerequest' | 'test',
  busca = '',
  trechos: readonly TrechoPronto[] = trechosProntos(),
): { categoria: string; trechos: TrechoPronto[] }[] {
  const palavras = normalizar(busca).split(/\s+/).filter(Boolean)
  const grupos = new Map<string, TrechoPronto[]>()
  for (const trecho of trechos) {
    if (!trechoServe(trecho, fase)) continue
    const alvo = normalizar(`${trecho.titulo} ${trecho.descricao} ${trecho.codigo}`)
    if (!palavras.every((p) => alvo.includes(p))) continue
    const lista = grupos.get(trecho.categoria) ?? []
    lista.push(trecho)
    grupos.set(trecho.categoria, lista)
  }
  return [...grupos].map(([categoria, lista]) => ({ categoria, trechos: lista }))
}

/**
 * Monta a edição que insere um trecho no lugar da seleção.
 *
 * O trecho entra sempre em linhas próprias: se há código antes do cursor na
 * mesma linha, ele começa na linha de baixo; se há código depois, esse resto
 * desce para a linha seguinte. As linhas do trecho ganham o recuo da linha
 * onde ele entra, para um trecho colado dentro de um bloco ficar alinhado com
 * o bloco. O cursor fica no fim do trecho, pronto para o próximo.
 */
export function inserirTrecho(
  valor: string,
  inicio: number,
  fim: number,
  codigo: string,
): EdicaoDeTrecho {
  const de = Math.max(0, Math.min(inicio, fim, valor.length))
  let ate = Math.min(valor.length, Math.max(inicio, fim))
  const comecoDaLinha = valor.lastIndexOf('\n', de - 1) + 1
  const fimDaLinha = (() => {
    const i = valor.indexOf('\n', ate)
    return i === -1 ? valor.length : i
  })()
  const antes = valor.slice(comecoDaLinha, de)
  const depois = valor.slice(ate, fimDaLinha)
  // Só espaços depois do cursor são engolidos: ficariam sobrando no fim da
  // última linha do trecho.
  if (depois.trim() === '') ate = fimDaLinha
  const recuo = /^[ \t]*/.exec(valor.slice(comecoDaLinha))?.[0] ?? ''

  const prefixo = antes.trim() !== '' ? `\n${recuo}` : ''
  // Com o cursor no meio do recuo, o resto do recuo vai junto para o fim:
  // sem isto a primeira linha do trecho ficaria mais à esquerda que as outras.
  const completaRecuo =
    antes.trim() === '' && antes.length < recuo.length ? recuo.slice(antes.length) : ''
  const corpo = codigo
    .replace(/\n+$/, '')
    .split('\n')
    .map((linha, i) => (i === 0 || linha === '' ? linha : recuo + linha))
    .join('\n')
  const sufixo = depois.trim() !== '' ? `\n${recuo}` : ''

  const texto = prefixo + completaRecuo + corpo + sufixo
  const cursor = de + prefixo.length + completaRecuo.length + corpo.length
  return { de, ate, texto, selecao: [cursor, cursor] }
}

// ---- Autocompletar de pm.* ----

type Fase = 'prerequest' | 'test'

/** As descrições do autocompletar, no idioma pedido. */
type Descricoes = DoScripts['membros']

/** Um grupo de descrições: nome do membro → texto. */
type GrupoDeDescricoes = Record<string, string>

/**
 * Um membro numa lista compacta: nome, tipo e assinatura. A descrição vem do
 * grupo de descrições pelo nome — por isso o nome é tipado pelas chaves do
 * grupo, e um membro sem descrição não compila.
 */
type Item<G extends GrupoDeDescricoes> = [nome: keyof G & string, tipo: MembroPm['tipo'], assinatura: string]

/**
 * Troca os nomes dos parâmetros de uma assinatura pelos do idioma: `(nome,
 * valor?)` vira `(name, value?)`. O que não está no dicionário (fn, callback,
 * url, header…) é termo técnico e fica como está.
 */
function assinaturaNoIdioma(assinatura: string, parametros: DoScripts['parametros']): string {
  const nomes: Record<string, string> = parametros
  return assinatura.replace(/[A-Za-z]+/g, (p) => (Object.hasOwn(nomes, p) ? nomes[p] : p))
}

/**
 * A API `pm` que o Resqui emula, para o autocompletar, com as descrições e as
 * assinaturas no idioma dos textos dados (o padrão é o em vigor).
 */
function montarMembros(t: Textos): MembroPm[] {
  const d: Descricoes = t.scripts.membros
  const m: MembroPm[] = []

  /** Acrescenta os membros de um objeto, todos com a fase do objeto. */
  function membros<G extends GrupoDeDescricoes>(
    base: string,
    grupo: G,
    itens: NoInfer<Item<G>>[],
    fase?: Fase,
  ): void {
    for (const [nome, tipo, assinatura] of itens) {
      m.push({
        caminho: `${base}.${nome}`,
        tipo,
        assinatura: assinatura ? assinaturaNoIdioma(assinatura, t.scripts.parametros) : undefined,
        descricao: grupo[nome],
        fase,
      })
    }
  }

  /** Os métodos de leitura de um escopo de variáveis; `pm.iterationData` só tem estes. */
  const leitura: Item<Descricoes['pmIterationData']>[] = [
    ['get', 'funcao', '(nome)'],
    ['has', 'funcao', '(nome)'],
    ['toObject', 'funcao', '()'],
    ['unset', 'funcao', '(nome)'],
  ]
  /** Os métodos de um escopo de variáveis que se grava. */
  const escopo: Item<Descricoes['pmVariables']>[] = [
    ['get', 'funcao', '(nome)'],
    ['has', 'funcao', '(nome)'],
    ['toObject', 'funcao', '()'],
    ['unset', 'funcao', '(nome)'],
    ['set', 'funcao', '(nome, valor)'],
    ['clear', 'funcao', '()'],
    ['replaceIn', 'funcao', '(texto)'],
  ]

  /** Os métodos de uma lista de headers ou de cookies (a `PropertyList` do Postman). */
  const lista: Item<Descricoes['lista']>[] = [
    ['get', 'funcao', '(chave)'],
    ['has', 'funcao', '(chave)'],
    ['one', 'funcao', '(chave)'],
    ['all', 'funcao', '()'],
    ['each', 'funcao', '(fn)'],
    ['count', 'funcao', '()'],
    ['toObject', 'funcao', '()'],
  ]

  /** Os encadeamentos de asserção sobre a resposta e a requisição. */
  const assercoesHave: Item<Descricoes['assercoesHave']>[] = [
    ['status', 'funcao', '(codigo)'],
    ['header', 'funcao', '(nome, valor?)'],
    ['body', 'funcao', '(esperado?)'],
    ['jsonBody', 'funcao', '(caminho?, valor?)'],
    ['responseTime', 'objeto', ''],
    ['responseSize', 'objeto', ''],
  ]

  const assercoesBe: Item<Descricoes['assercoesBe']>[] = [
    ['ok', 'valor', ''],
    ['success', 'valor', ''],
    ['info', 'valor', ''],
    ['redirection', 'valor', ''],
    ['clientError', 'valor', ''],
    ['serverError', 'valor', ''],
    ['error', 'valor', ''],
    ['json', 'valor', ''],
    ['withBody', 'valor', ''],
    ['accepted', 'valor', ''],
    ['withoutContent', 'valor', ''],
    ['badRequest', 'valor', ''],
    ['unauthorized', 'valor', ''],
    ['forbidden', 'valor', ''],
    ['notFound', 'valor', ''],
    ['rateLimited', 'valor', ''],
  ]

  membros('pm', d.pm, [
    ['info', 'objeto', ''],
    ['request', 'objeto', ''],
    ['test', 'funcao', '(nome, fn)'],
    ['expect', 'funcao', '(valor)'],
    ['variables', 'objeto', ''],
    ['environment', 'objeto', ''],
    ['collectionVariables', 'objeto', ''],
    ['globals', 'objeto', ''],
    ['iterationData', 'objeto', ''],
    ['sendRequest', 'funcao', '(requisicao, callback?)'],
    ['cookies', 'objeto', ''],
    ['execution', 'objeto', ''],
    ['visualizer', 'objeto', ''],
  ])
  membros('pm', d.pm, [['response', 'objeto', '']], 'test')
  membros('pm.test', d.pmTest, [['skip', 'funcao', '(nome, fn?)']])
  membros('pm.info', d.pmInfo, [
    ['eventName', 'valor', ''],
    ['iteration', 'valor', ''],
    ['iterationCount', 'valor', ''],
    ['requestName', 'valor', ''],
    ['requestId', 'valor', ''],
  ])
  membros('pm.request', d.pmRequest, [
    ['url', 'objeto', ''],
    ['method', 'valor', ''],
    ['headers', 'objeto', ''],
    ['body', 'objeto', ''],
    ['auth', 'objeto', ''],
    ['addHeader', 'funcao', '(header)'],
    ['upsertHeader', 'funcao', '(header)'],
    ['removeHeader', 'funcao', '(nome)'],
    ['addQueryParams', 'funcao', '(params)'],
    ['removeQueryParams', 'funcao', '(nomes)'],
    ['to', 'objeto', ''],
  ])
  membros('pm.request.url', d.pmRequestUrl, [
    ['toString', 'funcao', '()'],
    ['getHost', 'funcao', '()'],
    ['getPath', 'funcao', '(cru?)'],
    ['getQueryString', 'funcao', '()'],
    ['getPathWithQuery', 'funcao', '()'],
    ['addQueryParams', 'funcao', '(params)'],
    ['removeQueryParams', 'funcao', '(nomes)'],
    ['update', 'funcao', '(url)'],
    ['query', 'objeto', ''],
    ['variables', 'objeto', ''],
  ])
  membros('pm.request.headers', d.lista, lista)
  membros('pm.request.headers', d.pmRequestHeaders, [
    ['add', 'funcao', '(header)'],
    ['upsert', 'funcao', '(header)'],
    ['remove', 'funcao', '(nome)'],
  ])
  membros('pm.request.body', d.pmRequestBody, [
    ['mode', 'valor', ''],
    ['raw', 'valor', ''],
    ['urlencoded', 'objeto', ''],
    ['formdata', 'objeto', ''],
    ['graphql', 'objeto', ''],
    ['update', 'funcao', '(corpo)'],
    ['toString', 'funcao', '()'],
    ['isEmpty', 'funcao', '()'],
  ])
  membros(
    'pm.response',
    d.pmResponse,
    [
      ['code', 'valor', ''],
      ['status', 'valor', ''],
      ['headers', 'objeto', ''],
      ['cookies', 'objeto', ''],
      ['responseTime', 'valor', ''],
      ['responseSize', 'valor', ''],
      ['text', 'funcao', '()'],
      ['json', 'funcao', '()'],
      ['reason', 'funcao', '()'],
      ['to', 'objeto', ''],
    ],
    'test',
  )
  membros('pm.response.headers', d.lista, lista, 'test')
  membros(
    'pm.response.to',
    d.pmResponseTo,
    [
      ['have', 'objeto', ''],
      ['be', 'objeto', ''],
      ['not', 'objeto', ''],
    ],
    'test',
  )
  membros('pm.response.to.have', d.assercoesHave, assercoesHave, 'test')
  membros(
    'pm.response.to.not',
    d.pmResponseToNot,
    [
      ['have', 'objeto', ''],
      ['be', 'objeto', ''],
    ],
    'test',
  )
  membros('pm.response.to.not.have', d.assercoesHave, assercoesHave, 'test')
  membros('pm.response.to.be', d.assercoesBe, assercoesBe, 'test')
  membros('pm.response.to.not.be', d.assercoesBe, assercoesBe, 'test')
  membros('pm.request.to', d.pmRequestTo, [['have', 'objeto', '']])
  membros('pm.request.to.have', d.pmRequestToHave, [
    ['header', 'funcao', '(nome, valor?)'],
    ['body', 'funcao', '(esperado?)'],
  ])
  membros('pm.variables', d.pmVariables, escopo)
  membros('pm.environment', d.pmEnvironment, [...escopo, ['name', 'valor', '']])
  membros('pm.collectionVariables', d.pmCollectionVariables, escopo)
  membros('pm.globals', d.pmGlobals, escopo)
  membros('pm.iterationData', d.pmIterationData, [...leitura, ['toJSON', 'funcao', '()']])
  membros('pm.cookies', d.lista, lista)
  membros('pm.cookies', d.pmCookies, [['jar', 'funcao', '()']])
  membros('pm.execution', d.pmExecution, [
    ['setNextRequest', 'funcao', '(nomeOuId)'],
    ['location', 'objeto', ''],
  ])
  membros('pm.execution', d.pmExecution, [['skipRequest', 'funcao', '()']], 'prerequest')
  membros('pm.visualizer', d.pmVisualizer, [
    ['set', 'funcao', '(template, dados)'],
    ['clear', 'funcao', '()'],
  ])
  membros('console', d.console, [
    ['log', 'funcao', '(...valores)'],
    ['info', 'funcao', '(...valores)'],
    ['warn', 'funcao', '(...valores)'],
    ['error', 'funcao', '(...valores)'],
    ['debug', 'funcao', '(...valores)'],
  ])
  return m
}

// Como os trechos: uma lista por idioma, montada na primeira vez que se pede.
const membrosPorIdioma = new WeakMap<Textos, readonly MembroPm[]>()

/**
 * A API `pm` que o Resqui emula, para o autocompletar, no idioma dos textos
 * dados (o padrão é o em vigor).
 */
export function membrosPm(t: Textos = textos()): readonly MembroPm[] {
  let lista = membrosPorIdioma.get(t)
  if (!lista) {
    lista = montarMembros(t)
    membrosPorIdioma.set(t, lista)
  }
  return lista
}

/** O que o autocompletar oferece na posição do cursor. */
export interface SugestaoPm {
  /** Onde começa o nome sendo digitado (depois do último ponto). */
  inicio: number
  /** Onde ele termina — o resto do nome à direita do cursor é trocado junto. */
  fim: number
  /** O que já foi digitado do nome. */
  prefixo: string
  /** Os membros que casam, os que começam pelo prefixo primeiro. */
  itens: MembroPm[]
}

const IDENTIFICADOR = /[\w$]/

/**
 * Diz o que oferecer com o cursor em `cursor`. Só abre depois de um ponto num
 * caminho que começa em `pm` ou `console` — digitar `p` no meio de uma palavra
 * qualquer não deve abrir lista nenhuma —, e nunca dentro de um comentário de
 * linha. A fase tira o que não existe nela, como `pm.response` antes do envio.
 */
export function sugestoesPm(
  texto: string,
  cursor: number,
  fase: Fase,
  membros: readonly MembroPm[] = membrosPm(),
): SugestaoPm | null {
  const comecoDaLinha = texto.lastIndexOf('\n', cursor - 1) + 1
  const antes = texto.slice(comecoDaLinha, cursor)
  if (antes.includes('//')) return null
  const achado = /(?:^|[^\w$.])((?:pm|console)(?:\.[A-Za-z_$][\w$]*)*)\.([A-Za-z_$][\w$]*)?$/.exec(antes)
  if (!achado) return null
  const base = achado[1]
  const prefixo = achado[2] ?? ''

  let fim = cursor
  while (fim < texto.length && IDENTIFICADOR.test(texto[fim])) fim++

  const procurado = prefixo.toLowerCase()
  const candidatos = membros.filter((m) => {
    if (m.fase && m.fase !== fase) return false
    if (!m.caminho.startsWith(`${base}.`)) return false
    const nome = m.caminho.slice(base.length + 1)
    return !nome.includes('.') && nome.toLowerCase().includes(procurado)
  })
  if (candidatos.length === 0) return null
  // Um nome já escrito por inteiro, e que é o único candidato, não precisa de lista.
  if (candidatos.length === 1 && nomeDe(candidatos[0]) === prefixo) return null

  const comeca = candidatos.filter((m) => nomeDe(m).toLowerCase().startsWith(procurado))
  const contem = candidatos.filter((m) => !nomeDe(m).toLowerCase().startsWith(procurado))
  return { inicio: cursor - prefixo.length, fim, prefixo, itens: [...comeca, ...contem] }
}

/** O último segmento do caminho: `json` em `pm.response.json`. */
export function nomeDe(membro: MembroPm): string {
  return membro.caminho.slice(membro.caminho.lastIndexOf('.') + 1)
}

/**
 * A edição que completa o nome escolhido. Uma função ganha os parênteses, com
 * o cursor entre eles quando ela recebe argumentos; se o texto já tem o
 * parêntese logo depois, ele não é repetido.
 */
export function completarMembro(texto: string, sugestao: SugestaoPm, membro: MembroPm): EdicaoDeTrecho {
  const nome = nomeDe(membro)
  const jaTemParentese = texto[sugestao.fim] === '('
  if (membro.tipo !== 'funcao' || jaTemParentese) {
    const cursor = sugestao.inicio + nome.length + (jaTemParentese && membro.tipo === 'funcao' ? 1 : 0)
    return { de: sugestao.inicio, ate: sugestao.fim, texto: nome, selecao: [cursor, cursor] }
  }
  const semArgumentos = membro.assinatura === '()'
  const inserido = `${nome}()`
  const cursor = sugestao.inicio + nome.length + (semArgumentos ? 2 : 1)
  return { de: sugestao.inicio, ate: sugestao.fim, texto: inserido, selecao: [cursor, cursor] }
}
