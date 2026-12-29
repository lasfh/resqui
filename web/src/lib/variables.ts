/**
 * A precedência das variáveis, do lado da interface.
 *
 * Quem resolve `{{nome}}` de verdade é o servidor, ao executar; esta conta
 * existe para a tela poder dizer antes disso qual valor vai valer e de onde ele
 * vem — no balão de sugestão e no realce de variável indefinida. As duas
 * precisam concordar: a regra é a do Postman, a mesma de `internal/domain/variable`.
 */

// A extensão vai escrita porque os testes carregam este módulo direto pelo Node.
import { textos, type Textos } from '../i18n/index.ts'
import type { KeyValue, OrigemVariavel, RequestModel, VariavelEmVigor } from './types'

/**
 * As listas de cada escopo, como estão guardadas. Escopo ausente é escopo
 * vazio: fora de uma rodada de coleção não há dados nem locais, e uma página
 * sem coleção aberta só tem as globais.
 */
export interface EscoposDeVariaveis {
  /** Valem para todas as coleções. */
  globais?: KeyValue[]
  colecao?: KeyValue[]
  /** As do ambiente selecionado. */
  ambiente?: KeyValue[]
  /** A linha do arquivo de dados na iteração em curso de uma rodada. */
  dados?: KeyValue[]
  /** Capturas de fluxo e o que um script define só para a execução. */
  locais?: KeyValue[]
}

/** Os escopos na ordem em que se sobrepõem: cada um vence os de cima. */
const PRECEDENCIA: readonly (readonly [keyof EscoposDeVariaveis, OrigemVariavel])[] = [
  ['globais', 'global'],
  ['colecao', 'coleção'],
  ['ambiente', 'ambiente'],
  ['dados', 'dados'],
  ['locais', 'local'],
]

/**
 * As variáveis em vigor, em ordem alfabética: para cada nome, o valor do
 * escopo mais estreito que o define, e de qual escopo ele veio.
 *
 * Linha desligada ou sem nome não existe, como na execução. Entre duas linhas
 * ligadas de mesmo nome num escopo vale a última.
 */
export function variaveisEmVigor(escopos: EscoposDeVariaveis): VariavelEmVigor[] {
  const mapa = new Map<string, VariavelEmVigor>()
  for (const [escopo, origin] of PRECEDENCIA) {
    for (const kv of escopos[escopo] ?? []) {
      if (!kv.enabled || !kv.key.trim()) continue
      const variavel: VariavelEmVigor = { name: kv.key, value: kv.value, origin }
      if (kv.secret) variavel.secret = true
      mapa.set(kv.key, variavel)
    }
  }
  return [...mapa.values()].sort((a, b) => a.name.localeCompare(b.name))
}

/** O trecho de variável em que o cursor está, e o que ele já tem escrito. */
export interface TrechoDeVariavel {
  /** Posição do `{{`. */
  inicio: number
  /** Posição logo depois do trecho: o fim do `}}` quando já existe. */
  fim: number
  /** Nome digitado até aqui, usado para filtrar a lista. */
  termo: string
}

/**
 * Delimita a variável sob o cursor. Ela pode estar sendo escrita — um `{{` sem
 * fechamento — ou já pronta, com o cursor no meio do nome. Nesse segundo caso o
 * trecho vai até depois do `}}`: trocar só até o cursor deixaria o rabo da
 * anterior para trás, virando algo como `{{novo}}RL}}`.
 */
export function trechoAberto(texto: string, caret: number): TrechoDeVariavel | null {
  const antes = texto.slice(0, caret)
  const abre = antes.lastIndexOf('{{')
  if (abre === -1) return null
  const depoisDoAbre = antes.slice(abre + 2)
  // Um `}}` antes do cursor já fechou aquele par: o cursor está fora dele.
  if (depoisDoAbre.includes('}}')) return null
  // Nome de variável não atravessa linha; se atravessou, era outra coisa.
  if (depoisDoAbre.includes('\n')) return null

  const resto = texto.slice(caret)
  const fecha = resto.indexOf('}}')
  const proximoAbre = resto.indexOf('{{')
  // O `}}` só fecha este trecho se vier antes de um novo `{{` e na mesma linha.
  const jaFechado =
    fecha !== -1 &&
    (proximoAbre === -1 || fecha < proximoAbre) &&
    !resto.slice(0, fecha).includes('\n')

  return {
    inicio: abre,
    fim: jaFechado ? caret + fecha + 2 : caret,
    termo: depoisDoAbre + (jaFechado ? resto.slice(0, fecha) : ''),
  }
}

// ---------------------------------------------------------------------------
// Origem: como cada escopo aparece na tela
// ---------------------------------------------------------------------------

/** O que a tela mostra de um escopo: sigla, nome, dica e cor. */
export interface RotuloDeOrigem {
  /** Curta, para caber ao lado do valor no balão. */
  sigla: string
  /** O nome por extenso, para o painel e para a dica. */
  nome: string
  /** De onde a variável vem, numa frase. */
  dica: string
  /**
   * Classes de cor do selo. A cor acompanha a sigla, e nunca a substitui: quem
   * não distingue as cores lê o texto.
   */
  cor: string
}

/** Os cinco escopos, do mais largo ao mais estreito. */
export const ORIGENS: readonly OrigemVariavel[] = ['global', 'coleção', 'ambiente', 'dados', 'local']

/**
 * A chave de cada escopo no dicionário. O valor de `OrigemVariavel` é
 * identificador (vem do servidor, com cedilha); a chave do dicionário é
 * camelCase sem acento, como as outras.
 */
export type ChaveDeOrigem = keyof Textos['variaveis']['balao']['destinoDeNova']

/** De cada escopo para a chave dele no dicionário (`t.variaveis.origens` e afins). */
export const CHAVE_DA_ORIGEM: Readonly<Record<OrigemVariavel, ChaveDeOrigem>> = {
  global: 'global',
  coleção: 'colecao',
  ambiente: 'ambiente',
  dados: 'dados',
  local: 'local',
}

/** A cor de cada escopo, que não muda com o idioma. */
const COR_DA_ORIGEM: Readonly<Record<OrigemVariavel, string>> = {
  global: 'bg-slate-500/15 text-slate-700 dark:text-slate-300',
  coleção: 'bg-blue-500/15 text-blue-700 dark:text-blue-300',
  ambiente: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
  dados: 'bg-amber-500/15 text-amber-700 dark:text-amber-300',
  local: 'bg-pink-500/15 text-pink-700 dark:text-pink-300',
}

/**
 * O rótulo de um escopo no idioma de `t`. É função, e não tabela pronta,
 * porque a sigla, o nome e a dica mudam com o idioma: o componente passa o
 * `useTextos()` dele e redesenha na troca.
 */
export function rotuloDaOrigem(origem: OrigemVariavel, t: Textos): RotuloDeOrigem {
  return { ...t.variaveis.origens[CHAVE_DA_ORIGEM[origem]], cor: COR_DA_ORIGEM[origem] }
}

/** O rótulo das variáveis dinâmicas, que não são escopo mas aparecem ao lado deles. */
export function rotuloDinamica(t: Textos): RotuloDeOrigem {
  return { ...t.variaveis.origens.dinamica, cor: 'bg-violet-500/15 text-violet-700 dark:text-violet-300' }
}

/**
 * As classes do realce de `{{$dinâmica}}` num campo. As outras duas marcas —
 * definida e indefinida — vêm do `data-token` de index.css; esta tem cor
 * própria para a pessoa ver que o valor não está em escopo nenhum e muda a
 * cada envio.
 */
export const REALCE_DINAMICA =
  'rounded-[3px] bg-violet-500/15 font-medium text-violet-700 dark:text-violet-300'

/** O que aparece no lugar do valor de uma variável marcada como segredo. */
export const VALOR_ESCONDIDO = '••••••'

// ---------------------------------------------------------------------------
// Expansão: a mesma regra de internal/domain/variable
// ---------------------------------------------------------------------------

/**
 * O limite de passadas do Postman, o mesmo `variable.MaxPasses` do servidor. É ele
 * que faz uma referência circular terminar, e é a profundidade máxima de uma
 * cadeia de variáveis que se citam.
 */
export const MAX_PASSADAS = 19

/**
 * O que a prévia pode crescer além do texto de entrada. O servidor aceita 16
 * MiB, porque um script pode guardar uma resposta inteira numa variável; uma
 * prévia na tela não precisa de tanto, e uma variável que se cita duas vezes
 * dobraria o texto a cada passada dentro da aba.
 */
const FOLGA_DA_PREVIA = 1 << 20

/**
 * Devolve o valor de um nome, ou undefined quando não o conhece — e então o
 * marcador fica literal. Texto vazio é valor: o marcador some.
 */
export type Consulta = (nome: string) => string | undefined

/**
 * Os espaços que o `strings.TrimSpace` do Go apara, e só eles. O `trim` do
 * JavaScript tira também o U+FEFF e deixa o U+0085: com ele a prévia e o envio
 * discordariam justamente no nome colado de outro lugar.
 */
const ESPACO_GO = '[\\t\\n\\v\\f\\r \\u0085\\u00a0\\u1680\\u2000-\\u200a\\u2028\\u2029\\u202f\\u205f\\u3000]'
const PONTAS = new RegExp(`^${ESPACO_GO}+|${ESPACO_GO}+$`, 'g')

/** O nome sem os espaços das pontas, como o servidor apara. */
export function aparar(nome: string): string {
  return nome.replace(PONTAS, '')
}

/**
 * O primeiro `{{nome}}` de `texto` a partir de `de`: onde começa e onde termina
 * (fim exclusivo), ou null. Casa o mesmo que a expressão `\{\{([^{}]*?)\}\}` do
 * Postman — o nome não tem chaves, e por isso o que casa é sempre o marcador
 * mais interno: em `{{url_{{env}}}}` é `{{env}}`. É a varredura de
 * `proximoMarcador` em internal/domain/variable, linha por linha.
 */
export function proximoMarcador(texto: string, de: number): { inicio: number; fim: number } | null {
  let i = de
  for (;;) {
    const inicio = texto.indexOf('{{', i)
    if (inicio === -1) return null
    let k = inicio + 2
    while (k < texto.length && texto[k] !== '{' && texto[k] !== '}') k++
    if (k + 1 < texto.length && texto[k] === '}' && texto[k + 1] === '}') {
      return { inicio, fim: k + 2 }
    }
    // Em `{{{a}}` o marcador começa na segunda chave.
    i = inicio + 1
  }
}

/** Nome exato e, não achando, o aparado. O nome vazio nunca é consultado. */
function resolver(nome: string, consulta: Consulta): string | undefined {
  if (nome === '') return undefined
  const exato = consulta(nome)
  if (exato !== undefined) return exato
  const aparado = aparar(nome)
  if (aparado !== '' && aparado.length !== nome.length) return consulta(aparado)
  return undefined
}

/**
 * Troca os `{{marcadores}}` de `texto` pelo que `consulta` dá a cada nome, com o
 * algoritmo do Postman, o mesmo de `variable.Expand`: até 19 passadas, de dentro
 * para fora, o valor trocado examinado só na passada seguinte, nome exato e
 * depois aparado, `{{}}` sempre literal, marcador sem valor literal. Para na
 * primeira passada que não troca nada, e uma troca que faria o texto passar de
 * `folga` além do tamanho original não é feita.
 *
 * Existe do lado da interface para a prévia: mostrar, antes de enviar, o que
 * `{{base}}/pedidos` vai virar quando `base` cita outras variáveis.
 */
export function expandir(texto: string, consulta: Consulta, folga = FOLGA_DA_PREVIA): string {
  const teto = texto.length + folga
  let atual = texto
  for (let passada = 0; passada < MAX_PASSADAS; passada++) {
    let saida = ''
    let copiado = 0
    let tamanho = atual.length
    let trocou = false
    for (let i = 0; ; ) {
      const achado = proximoMarcador(atual, i)
      if (!achado) break
      i = achado.fim
      const valor = resolver(atual.slice(achado.inicio + 2, achado.fim - 2), consulta)
      if (valor === undefined) continue
      const novoTamanho = tamanho - (achado.fim - achado.inicio) + valor.length
      if (novoTamanho > teto) continue
      tamanho = novoTamanho
      trocou = true
      saida += atual.slice(copiado, achado.inicio) + valor
      copiado = achado.fim
    }
    if (!trocou) break
    atual = saida + atual.slice(copiado)
  }
  return atual
}

/**
 * Os nomes citados em `texto`, aparados, sem repetição e na ordem em que
 * aparecem — o `variable.References` do servidor. `{{}}` não cita ninguém; de um
 * marcador aninhado só entra o miolo.
 */
export function referencias(texto: string): string[] {
  const nomes: string[] = []
  const vistos = new Set<string>()
  for (let i = 0; ; ) {
    const achado = proximoMarcador(texto, i)
    if (!achado) return nomes
    i = achado.fim
    const nome = aparar(texto.slice(achado.inicio + 2, achado.fim - 2))
    if (nome === '' || vistos.has(nome)) continue
    vistos.add(nome)
    nomes.push(nome)
  }
}

/** Um pedaço de texto: solto, ou um `{{marcador}}` com o nome que está nele. */
export interface Trecho {
  texto: string
  /** O nome entre as chaves, como está escrito; ausente no texto solto. */
  nome?: string
}

/**
 * Parte o texto em trechos soltos e marcadores, na ordem. A soma dos trechos é
 * o texto original — é o que mantém o realce alinhado com o campo por cima
 * dele.
 */
export function segmentar(texto: string): Trecho[] {
  const trechos: Trecho[] = []
  let copiado = 0
  for (let i = 0; ; ) {
    const achado = proximoMarcador(texto, i)
    if (!achado) break
    i = achado.fim
    if (achado.inicio > copiado) trechos.push({ texto: texto.slice(copiado, achado.inicio) })
    trechos.push({
      texto: texto.slice(achado.inicio, achado.fim),
      nome: texto.slice(achado.inicio + 2, achado.fim - 2),
    })
    copiado = achado.fim
  }
  if (copiado < texto.length) trechos.push({ texto: texto.slice(copiado) })
  return trechos
}

/**
 * O texto de um campo de senha com as referências à mostra: cada `{{nome}}`
 * fica como está — é só um nome, e é o que a pessoa precisa conferir — e todo
 * o resto vira ponto, caractere por caractere, para o realce continuar com o
 * comprimento do campo.
 */
export function mascararForaDasReferencias(texto: string): string {
  return segmentar(texto)
    .map((t) => (t.nome === undefined ? '•'.repeat([...t.texto].length) : t.texto))
    .join('')
}

// ---------------------------------------------------------------------------
// Consulta sobre as variáveis em vigor
// ---------------------------------------------------------------------------

const MAPAS = new WeakMap<readonly VariavelEmVigor[], ReadonlyMap<string, VariavelEmVigor>>()

/**
 * As variáveis em vigor por nome. Guardado por lista: o contexto troca a lista
 * inteira quando algo muda, e todos os campos da tela perguntam pela mesma.
 */
export function mapaDeVariaveis(
  variaveis: readonly VariavelEmVigor[],
): ReadonlyMap<string, VariavelEmVigor> {
  let mapa = MAPAS.get(variaveis)
  if (!mapa) {
    mapa = new Map(variaveis.map((v) => [v.name, v]))
    MAPAS.set(variaveis, mapa)
  }
  return mapa
}

/**
 * Uma consulta sobre as variáveis em vigor. Com `mascararSegredos` (o padrão),
 * a variável secreta responde com `VALOR_ESCONDIDO`: uma prévia que resolvesse
 * `{{senha}}` escreveria a senha por extenso no meio da URL. As dinâmicas não
 * respondem — o valor delas só existe no envio — e ficam literais.
 */
export function consultaDe(
  variaveis: readonly VariavelEmVigor[],
  { mascararSegredos = true }: { mascararSegredos?: boolean } = {},
): Consulta {
  const mapa = mapaDeVariaveis(variaveis)
  return (nome) => {
    const v = mapa.get(nome)
    if (!v) return undefined
    return v.secret && mascararSegredos ? VALOR_ESCONDIDO : v.value
  }
}

/**
 * O que `texto` vira com as variáveis em vigor, resolvendo as aninhadas — a
 * prévia do que vai na requisição, com os segredos mascarados.
 */
export function previa(texto: string, variaveis: readonly VariavelEmVigor[]): string {
  if (!texto.includes('{{')) return texto
  return expandir(texto, consultaDe(variaveis))
}

/** O que um `{{nome}}` é para a execução. */
export type EstadoDaReferencia = 'definida' | 'dinamica' | 'indefinida'

/**
 * Classifica um nome como o servidor o resolveria: o nome exato antes do
 * aparado, e em cada um a variável do usuário antes da dinâmica — uma variável
 * chamada `$guid` vence a dinâmica. Um `$nome` que nenhum escopo define e que
 * não está entre as dinâmicas fica literal: é indefinido.
 */
export function classificar(
  nome: string,
  conhecidas: ReadonlySet<string>,
  dinamicas: ReadonlySet<string>,
): EstadoDaReferencia {
  if (nome === '') return 'indefinida'
  const aparado = aparar(nome)
  for (const candidato of aparado !== nome && aparado !== '' ? [nome, aparado] : [nome]) {
    if (conhecidas.has(candidato)) return 'definida'
    if (candidato.startsWith('$') && dinamicas.has(candidato)) return 'dinamica'
  }
  return 'indefinida'
}

const CONJUNTOS = new WeakMap<readonly string[], ReadonlySet<string>>()

/** A lista de nomes como conjunto, guardado por lista como `mapaDeVariaveis`. */
export function conjuntoDe(nomes: readonly string[]): ReadonlySet<string> {
  let conjunto = CONJUNTOS.get(nomes)
  if (!conjunto) {
    conjunto = new Set(nomes)
    CONJUNTOS.set(nomes, conjunto)
  }
  return conjunto
}

/** O nome com que a variável foi achada: o exato ou, não havendo, o aparado. */
export function nomeEncontrado(nome: string, mapa: ReadonlyMap<string, unknown>): string {
  if (mapa.has(nome)) return nome
  const aparado = aparar(nome)
  return mapa.has(aparado) ? aparado : nome
}

/**
 * A dica de um `{{nome}}` ao passar o mouse: o valor que ele terá e de onde
 * vem. O valor passa pela prévia (variáveis aninhadas resolvidas) e o segredo
 * nunca sai por extenso — nem o dele, nem o de outra variável que ele cite.
 * Sai no idioma em vigor no momento da chamada.
 */
export function dicaDaReferencia(
  nome: string,
  variaveis: readonly VariavelEmVigor[],
  dinamicas: ReadonlySet<string>,
  descreverDinamica?: (nome: string) => { descricao: string; exemplo: string } | undefined,
): string {
  const t = textos()
  const mapa = mapaDeVariaveis(variaveis)
  const estado = classificar(nome, new Set(mapa.keys()), dinamicas)
  const marcador = `{{${nome}}}`
  if (estado === 'definida') {
    const v = mapa.get(nomeEncontrado(nome, mapa))
    if (!v) return marcador
    const origem = rotuloDaOrigem(v.origin, t).nome.toLowerCase()
    if (v.secret) return t.variaveis.dica.secreta(marcador, VALOR_ESCONDIDO, origem)
    const resolvido = previa(v.value, variaveis)
    return t.variaveis.dica.definida(marcador, resolvido === '' ? t.variaveis.dica.vazio : resolvido, origem)
  }
  if (estado === 'dinamica') {
    const d = descreverDinamica?.(aparar(nome))
    if (!d) return t.variaveis.dica.dinamica(marcador)
    return d.exemplo
      ? t.variaveis.dica.dinamicaComExemplo(marcador, d.descricao, d.exemplo)
      : t.variaveis.dica.dinamicaDescrita(marcador, d.descricao)
  }
  if (aparar(nome).startsWith('$')) return t.variaveis.dica.dinamicaDesconhecida(marcador)
  return t.variaveis.dica.indefinida(marcador)
}

// ---------------------------------------------------------------------------
// O quadro completo: quem vence e quem fica encoberto
// ---------------------------------------------------------------------------

/** Uma definição de variável num escopo. */
export interface Definicao {
  origin: OrigemVariavel
  value: string
  secret?: boolean
  description?: string
}

/** Um nome com todas as suas definições, da que vence para a mais encoberta. */
export interface LinhaDoQuadro {
  name: string
  /** A definição do escopo mais estreito: é a que a execução usa. */
  vencedora: Definicao
  /** As dos escopos mais largos, que a vencedora esconde, da mais próxima à mais distante. */
  encobertas: Definicao[]
}

/**
 * Todas as variáveis de todos os escopos, por nome, em ordem alfabética: para
 * cada uma, a definição que vence e as que ficam por baixo dela. Dentro de um
 * escopo vale a última linha ligada, como na execução; linha desligada ou sem
 * nome não aparece.
 */
export function quadroDeVariaveis(escopos: EscoposDeVariaveis): LinhaDoQuadro[] {
  const porNome = new Map<string, Definicao[]>()
  // Do mais estreito ao mais largo: a primeira definição de cada nome é a que vence.
  for (const [escopo, origin] of [...PRECEDENCIA].reverse()) {
    const ultimaDoEscopo = new Map<string, KeyValue>()
    for (const kv of escopos[escopo] ?? []) {
      if (!kv.enabled || !kv.key.trim()) continue
      ultimaDoEscopo.set(kv.key, kv)
    }
    for (const [nome, kv] of ultimaDoEscopo) {
      const def: Definicao = { origin, value: kv.value }
      if (kv.secret) def.secret = true
      if (kv.description) def.description = kv.description
      const lista = porNome.get(nome)
      if (lista) lista.push(def)
      else porNome.set(nome, [def])
    }
  }
  return [...porNome.entries()]
    .map(([name, [vencedora, ...encobertas]]) => ({ name, vencedora, encobertas }))
    .sort((a, b) => a.name.localeCompare(b.name))
}

/**
 * Os nomes de variável que uma requisição cita, aparados e sem repetição: URL,
 * query, headers, cookies, path variables, corpo e todos os parâmetros de
 * autenticação — os lugares onde o servidor resolve `{{}}`. Os scripts ficam de
 * fora, porque lá a variável se lê por `pm.variables.get`.
 */
export function referenciasDaRequisicao(
  req: Pick<RequestModel, 'url' | 'headers' | 'query' | 'cookies' | 'body' | 'auth'> &
    Partial<Pick<RequestModel, 'pathVariables'>>,
): string[] {
  const textos: string[] = [req.url]
  const pares = (lista: KeyValue[] | undefined, comChave = true) => {
    for (const kv of lista ?? []) {
      if (!kv.enabled) continue
      if (comChave) textos.push(kv.key)
      textos.push(kv.value)
    }
  }
  pares(req.query)
  pares(req.headers)
  pares(req.cookies)
  // Só o valor: a chave de uma path variable é o `:nome` do caminho.
  pares(req.pathVariables, false)
  const corpo = req.body
  if (corpo.mode === 'raw') textos.push(corpo.raw ?? '')
  if (corpo.mode === 'form' || corpo.mode === 'multipart') {
    for (const f of corpo.fields ?? []) {
      if (!f.enabled) continue
      textos.push(f.key, f.value ?? '')
    }
  }
  if (corpo.mode === 'graphql' && corpo.graphql) {
    textos.push(corpo.graphql.query, corpo.graphql.variables ?? '')
  }
  const { type: _tipo, in: _onde, params, ...campos } = req.auth
  for (const valor of Object.values(campos)) if (typeof valor === 'string') textos.push(valor)
  for (const valor of Object.values(params ?? {})) textos.push(valor)
  // Texto por texto, e não tudo junto: o nome de um marcador pode ter quebra
  // de linha, e emendar os campos criaria um `{{a` + `b}}` que não existe.
  const nomes = new Set<string>()
  for (const texto of textos) for (const nome of referencias(texto)) nomes.add(nome)
  return [...nomes]
}
