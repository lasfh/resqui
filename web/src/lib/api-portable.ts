/**
 * O cliente da importação e da exportação — coleções, ambientes e globais nos
 * formatos do resqui e do Postman, e o cURL colado — e as contas puras que a
 * tela faz em volta deles: reconhecer um cURL antes de mandá-lo ao servidor,
 * agrupar avisos, dar nome ao arquivo baixado.
 */

// A extensão vai escrita nos imports de valor porque este módulo também é
// carregado direto pelo Node, nos testes.
import {
  ApiError,
  WARNINGS_HEADER,
  avisosDoHeader,
  checarResposta,
  fetchApi,
  post,
  request,
} from './api.ts'
import type {
  ArquivoExportado,
  CollectionExportFormat,
  CollectionImportResult,
  CurlImportResult,
  EnvironmentImportResult,
  GlobalsImportResult,
  ImportDetection,
  ImportKind,
  ImportWarning,
} from './portable-types'
import { textos, type Textos } from '../i18n/index.ts'

/**
 * O arquivo sobe como veio, sem passar por `JSON.parse`: quem reconhece o
 * formato é o servidor, e um OpenAPI em YAML não sobreviveria à volta.
 */
function comoTexto(conteudo: string): RequestInit {
  return {
    method: 'POST',
    body: conteudo,
    headers: { 'Content-Type': 'text/plain; charset=utf-8' },
  }
}

export const apiPortable = {
  /** Diz o que o conteúdo é, sem gravar nada. */
  detectar: (conteudo: string) => request<ImportDetection>('/import/detect', comoTexto(conteudo)),

  /**
   * Importa uma coleção do resqui, do Postman ou um OpenAPI. Vai pela rota de
   * sempre, que o servidor mantém: um arquivo que não é coleção volta recusado
   * com a frase que diz por onde ele entra.
   */
  importarColecao: (conteudo: string, arquivo?: string) =>
    request<CollectionImportResult>(
      // O servidor usa só o nome base: um caminho aqui não escolhe nada.
      `/collections/import${arquivo ? `?arquivo=${encodeURIComponent(arquivo)}` : ''}`,
      comoTexto(conteudo),
    ),

  /** Importa um ambiente do Postman para dentro de uma coleção. */
  importarAmbiente: (collectionId: string, conteudo: string) =>
    request<EnvironmentImportResult>(
      `/collections/${encodeURIComponent(collectionId)}/environments/import`,
      comoTexto(conteudo),
    ),

  /** Mescla as globais de um arquivo do Postman às que já existem. */
  importarGlobais: (conteudo: string) =>
    request<GlobalsImportResult>('/globals/import', comoTexto(conteudo)),

  /** Interpreta um comando cURL e devolve um rascunho, sem gravar nada. */
  importarCurl: (command: string) => post<CurlImportResult>('/import/curl', { command }),

  exportarColecao: (id: string, formato: CollectionExportFormat, nome: string) =>
    baixar(
      `/collections/${encodeURIComponent(id)}/export?format=${formato}`,
      `${nomeSeguro(nome, 'colecao')}${formato === 'postman' ? '.postman_collection.json' : '.resqui.json'}`,
    ),

  exportarAmbiente: (id: string, nome: string) =>
    baixar(
      `/environments/${encodeURIComponent(id)}/export`,
      `${nomeSeguro(nome, 'ambiente')}.postman_environment.json`,
    ),

  exportarGlobais: () => baixar('/globals/export', 'globais.postman_globals.json'),
}

/**
 * Busca um arquivo exportado como texto. Não passa pelo `request`, que lê
 * JSON: o arquivo vai para o disco como o servidor o escreveu — com a
 * indentação e a ordem de chaves dele —, só reindentado quando vem numa linha.
 */
async function baixar(path: string, padrao: string): Promise<ArquivoExportado> {
  const res = await fetchApi(path)
  await checarResposta(res)
  const texto = await res.text()
  const avisos = avisosDoHeader(res.headers.get(WARNINGS_HEADER))
  return {
    nome: nomeDoArquivo(res.headers.get('Content-Disposition'), padrao),
    conteudo: legivel(texto),
    ...(avisos.length > 0 ? { avisos } : {}),
  }
}

/** Reindenta um JSON que veio numa linha só; o resto passa como veio. */
export function legivel(texto: string): string {
  if (texto.includes('\n')) return texto
  try {
    return `${JSON.stringify(JSON.parse(texto), null, 2)}\n`
  } catch {
    return texto
  }
}

/**
 * O nome do arquivo baixado: o do `Content-Disposition`, quando o servidor
 * manda um, senão o padrão. Nos dois casos passa por `nomeSeguro` — o nome
 * vem de fora, e uma barra nele seria um caminho.
 */
export function nomeDoArquivo(contentDisposition: string | null, padrao: string): string {
  const cd = contentDisposition ?? ''
  // filename* (RFC 6266) vence o filename simples: é o que leva acentos.
  const estendido = /filename\*\s*=\s*(?:UTF-8|utf-8)''([^;]+)/.exec(cd)
  if (estendido) {
    try {
      return nomeSeguro(decodeURIComponent(estendido[1].trim()), padrao)
    } catch {
      // codificação quebrada: tenta o filename simples
    }
  }
  const simples = /filename\s*=\s*(?:"([^"]*)"|([^;]+))/.exec(cd)
  const nome = simples?.[1] ?? simples?.[2]?.trim()
  return nome ? nomeSeguro(nome, padrao) : padrao
}

/**
 * Tira do nome o que não cabe num nome de arquivo em nenhum sistema — barras,
 * dois-pontos, controles — e o que o tornaria escondido ou relativo. Sobra
 * vazio, vale o padrão.
 */
export function nomeSeguro(nome: string, padrao: string): string {
  // Os controles saem por código, e não numa classe da expressão: assim a
  // regra do lint contra controle em regex continua valendo para o resto.
  const semControles = [...nome]
    .map((c) => (c.charCodeAt(0) < 0x20 || c.charCodeAt(0) === 0x7f ? '-' : c))
    .join('')
  const limpo = semControles
    .replace(/[<>:"/\\|?*]+/g, '-')
    .replace(/\s+/g, ' ')
    .trim()
    .replace(/^[.\s-]+/, '')
    .slice(0, 120)
    .trim()
  return limpo || padrao
}

/** Entrega um arquivo exportado ao navegador como download. */
export function salvarArquivo(arquivo: ArquivoExportado): void {
  const blob = new Blob([arquivo.conteudo], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = arquivo.nome
  a.click()
  // Revogar logo depois do clique pode cancelar o download em alguns
  // navegadores; um instante basta para ele começar.
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/** Diz se o erro é de uma rota que este servidor ainda não tem. */
export function rotaAusente(err: unknown): boolean {
  return err instanceof ApiError && (err.status === 404 || err.status === 405)
}

// ---- O que o arquivo é, e por onde ele entra ----

/** Por onde um tipo de arquivo entra no resqui. */
export type Destino = 'colecao' | 'ambiente' | 'globais' | 'rascunho' | 'recusado'

export function destinoDoTipo(kind: ImportKind): Destino {
  switch (kind) {
    case 'resqui':
    case 'postman-collection':
    case 'openapi':
      return 'colecao'
    case 'postman-environment':
      return 'ambiente'
    case 'postman-globals':
      return 'globais'
    case 'curl':
      return 'rascunho'
    case 'postman-collection-v1':
    case 'unknown':
      return 'recusado'
  }
}

/**
 * Como a tela chama cada tipo reconhecido. Guarda a função, e não o texto: a
 * tabela é avaliada uma vez, e o rótulo tem de acompanhar a troca de idioma.
 * Desenhe com `ROTULO_DO_TIPO[kind](t)`.
 */
export const ROTULO_DO_TIPO: Record<ImportKind, (t: Textos) => string> = {
  resqui: (t) => t.transferencia.tipos.resqui,
  'postman-collection': (t) => t.transferencia.tipos.postmanColecao,
  'postman-collection-v1': (t) => t.transferencia.tipos.postmanColecaoV1,
  'postman-environment': (t) => t.transferencia.tipos.postmanAmbiente,
  'postman-globals': (t) => t.transferencia.tipos.postmanGlobais,
  openapi: (t) => t.transferencia.tipos.openapi,
  curl: (t) => t.transferencia.tipos.curl,
  unknown: (t) => t.transferencia.tipos.desconhecido,
}

/**
 * A frase para o que não entra. A do servidor vale mais — ela pode citar o
 * nome do arquivo e o motivo exato —, e esta é a reserva para quando ele não
 * manda nenhuma.
 */
export function motivoDaRecusa(deteccao: ImportDetection): string {
  if (deteccao.message) return deteccao.message
  if (deteccao.kind === 'postman-collection-v1') return textos().transferencia.recusa.formatoV1
  return textos().transferencia.recusa.naoReconhecido
}

// ---- cURL colado ----

const MARCAS_DE_PROMPT = '$#%>'

/**
 * Diz se o texto é um comando cURL — o que alguém colou do terminal, de uma
 * documentação ou do "Copiar como cURL" do navegador. Aceita o prompt na
 * frente (`$ curl`, `PS C:\pasta> curl.exe`), linhas de comentário antes e o
 * caminho do programa (`/usr/bin/curl`). É a mesma regra de `curl.IsCommand`,
 * no servidor: a barra de URL pergunta aqui antes de mandar o texto para lá, e
 * as duas pontas precisam concordar sobre o que é um cURL.
 */
export function pareceCurl(texto: string): boolean {
  let t = texto.replace(/^[\uFEFF \t\r\n]+/, '')
  for (;;) {
    let semMarca = t
    const fim = fimDoPromptWindows(t)
    if (t.length > 1 && MARCAS_DE_PROMPT.includes(t[0]) && (t[1] === ' ' || t[1] === '\t')) {
      semMarca = t.slice(1).replace(/^[ \t]+/, '')
    } else if (fim > 0) {
      semMarca = t.slice(fim).replace(/^[ \t]+/, '')
    }
    if (comecaComCurl(semMarca) || !t.startsWith('#')) {
      return comecaComCurl(semMarca)
    }
    // Uma linha de comentário antes do comando, como nas documentações: pula
    // a linha e olha a seguinte.
    const fimDaLinha = t.search(/[\r\n]/)
    if (fimDaLinha < 0) return false
    t = t.slice(fimDaLinha).replace(/^[ \t\r\n]+/, '')
  }
}

/** Onde termina um prompt do Windows (`PS C:\pasta>`, `C:\pasta>`), ou zero. */
function fimDoPromptWindows(t: string): number {
  const quebra = t.search(/[\r\n]/)
  const linha = quebra >= 0 ? t.slice(0, quebra) : t
  const resto = linha.startsWith('PS ') ? linha.slice(3) : linha
  if (resto.length < 3 || resto[1] !== ':' || resto[2] !== '\\') return 0
  const fecha = linha.indexOf('>')
  return fecha < 0 ? 0 : fecha + 1
}

/** A primeira palavra chama o curl? */
function comecaComCurl(t: string): boolean {
  // O caminho do programa pode vir entre aspas, por causa dos espaços.
  if (t.startsWith('"')) {
    const fecha = t.indexOf('"', 1)
    return fecha >= 0 && ehCurl(t.slice(1, fecha))
  }
  const fim = t.search(/[ \t\r\n]/)
  return ehCurl(fim < 0 ? t : t.slice(0, fim))
}

/**
 * `curl`, `curl.exe` ou um caminho que termina num deles, sem caixa.
 *
 * Aqui a regra é mais estrita que a do servidor num ponto, de propósito: um
 * caminho só conta se tem cara de caminho — começa por `/`, `./`, `../`, `~/`
 * ou por uma unidade do Windows. Sem isso, `{{base_url}}/curl` ou
 * `localhost:8080/curl` digitados na barra de URL virariam importação de cURL
 * no meio da digitação. Um falso negativo custa pouco: o comando ainda entra
 * pelo diálogo de importação.
 */
function ehCurl(palavra: string): boolean {
  let p = palavra.replace(/^["']+|["']+$/g, '')
  if (p.includes('://')) return false // uma URL que termina em /curl não é o programa
  const barra = Math.max(p.lastIndexOf('/'), p.lastIndexOf('\\'))
  if (barra >= 0) {
    if (!/^(\/|\.\.?[/\\]|~[/\\]|[A-Za-z]:[/\\]|\\)/.test(p)) return false
    p = p.slice(barra + 1)
  }
  const minusculo = p.toLowerCase()
  return minusculo === 'curl' || minusculo === 'curl.exe'
}

// ---- Avisos ----

/**
 * Os avisos de um resultado como lista estruturada. Um servidor que ainda não
 * manda `warningDetails` manda as frases: elas viram avisos sem código, e
 * ninguém fica sem ver o que foi descartado.
 */
export function avisosDetalhados(
  warnings: readonly string[] | undefined,
  details: readonly ImportWarning[] | undefined,
): ImportWarning[] {
  if (details && details.length > 0) return [...details]
  return (warnings ?? []).map((message) => ({ code: '', message }))
}

/** Avisos de mesmo código, juntos. */
export interface GrupoDeAvisos {
  code: string
  rotulo: string
  avisos: ImportWarning[]
}

/**
 * O assunto de cada família de códigos. O código é `assunto.detalhe`
 * (`script.dropped`, `auth.unsupported`); agrupa-se pelo código inteiro e
 * mostra-se o assunto, para a pessoa saber do que se trata sem decorar código.
 */
const ASSUNTO_DO_CODIGO: Record<string, (a: Textos['transferencia']['assuntos']) => string> = {
  item: (a) => a.item,
  variable: (a) => a.variaveis,
  script: (a) => a.scripts,
  body: (a) => a.corpo,
  auth: (a) => a.autenticacao,
  behavior: (a) => a.opcoesDeEnvio,
  url: (a) => a.url,
  request: (a) => a.requisicao,
  example: (a) => a.exemplos,
  row: (a) => a.linhasSemNome,
  description: (a) => a.descricoes,
  warning: (a) => a.avisos,
  export: (a) => a.exportacao,
  flow: (a) => a.fluxos,
  server: (a) => a.servidores,
  'path-variable': (a) => a.variaveisDeCaminho,
  ref: (a) => a.referencias,
  callback: (a) => a.callbacks,
  webhook: (a) => a.webhooks,
  operation: (a) => a.operacoes,
  service: (a) => a.servicos,
}

/**
 * O rótulo de um código de aviso, no idioma em vigor; sem código, "Outros
 * avisos". O código vem do servidor: só as chaves próprias da tabela contam
 * (um `constructor` não é assunto).
 */
export function rotuloDoCodigo(code: string): string {
  const assuntos = textos().transferencia.assuntos
  if (!code) return assuntos.outros
  const assunto = code.split('.')[0]
  return Object.hasOwn(ASSUNTO_DO_CODIGO, assunto) ? ASSUNTO_DO_CODIGO[assunto](assuntos) : code
}

/**
 * Agrupa os avisos pelo código, com o rótulo no idioma da chamada (quem
 * desenha chama a cada desenho), na ordem em que cada código apareceu pela
 * primeira vez — que é a ordem da árvore, e por isso a que faz sentido ler. Os
 * sem código vão por último.
 */
export function agruparAvisos(avisos: readonly ImportWarning[]): GrupoDeAvisos[] {
  const grupos = new Map<string, GrupoDeAvisos>()
  for (const aviso of avisos) {
    const code = aviso.code ?? ''
    let grupo = grupos.get(code)
    if (!grupo) {
      grupo = { code, rotulo: rotuloDoCodigo(code), avisos: [] }
      grupos.set(code, grupo)
    }
    grupo.avisos.push(aviso)
  }
  const lista = [...grupos.values()]
  return [...lista.filter((g) => g.code), ...lista.filter((g) => !g.code)]
}

/** Os avisos de um arquivo, para mostrar e copiar. */
export interface AvisosDoArquivo {
  arquivo: string
  avisos: ImportWarning[]
}

/**
 * Os avisos como texto corrido, arquivo por arquivo e código por código — o
 * que vai para a área de transferência, para colar num chamado ou num commit.
 */
export function avisosComoTexto(porArquivo: readonly AvisosDoArquivo[]): string {
  const blocos: string[] = []
  for (const { arquivo, avisos } of porArquivo) {
    if (avisos.length === 0) continue
    const linhas = [`${arquivo}`]
    for (const grupo of agruparAvisos(avisos)) {
      linhas.push(`  ${grupo.rotulo}${grupo.code ? ` [${grupo.code}]` : ''}`)
      for (const aviso of grupo.avisos) {
        linhas.push(`    - ${aviso.path ? `${aviso.path}: ` : ''}${aviso.message}`)
      }
    }
    blocos.push(linhas.join('\n'))
  }
  return blocos.join('\n\n')
}
