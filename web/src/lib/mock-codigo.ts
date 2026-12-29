/**
 * As contas do mock com código que não dependem da tela: o corpo que se grava,
 * o estado inicial (ler, conferir, mesclar), o pedido de exemplo do "Testar"
 * e o casamento de uma rota de mock com a URL de uma requisição.
 */

import { formatarDuracao, type Textos } from '../i18n/index.ts'
import { statusText } from './format.ts'
import {
  HORIZONTE_PADRAO_MS,
  type MockCodeError,
  type MockHTTPRequest,
  type MockTryInput,
  type MockTryResult,
  type MockTryStream,
  type TipoDoTeste,
} from './ia-types.ts'
import { MOCK_HEADER, type Mock } from './types.ts'

/**
 * O código com que um mock com código nasce: o menor que responde algo,
 * para o "Testar" já ter o que rodar e a forma da resposta ficar à vista.
 * Só código, sem comentário: um comentário estaria preso a um idioma.
 */
export const MANIPULADOR_INICIAL = `function handle(req, ctx) {
  return { status: 200, body: { ok: true, path: req.path } }
}
`

/** Tetos que a tela confere antes de mandar, os mesmos de internal/domain/mock. */
export const MAX_BYTES_DO_CODIGO = 64 << 10
export const MAX_BYTES_DO_ESTADO = 1 << 20
export const MAX_BYTES_DO_CORPO_DE_TESTE = 1 << 20

/** O maior atraso de um mock, em ms; acima disso o servidor o zera (internal/domain/mock). */
export const MAX_ATRASO_MS = 60_000

/**
 * O atraso como o campo numérico o entrega ao rascunho: inteiro, entre 0 e o
 * teto. O servidor lê o atraso como inteiro e recusa o Salvar inteiro com uma
 * fração (um "1.5" digitado); acima do teto ele o zeraria em silêncio — o
 * campo segura no teto, que é o mais perto do que a pessoa quis, também
 * quando o número colado é grande demais para ser finito ("1e400"). O que
 * não é número vira 0.
 */
export function atrasoDoCampo(valor: string): number {
  const n = Math.round(Number(valor))
  if (Number.isNaN(n)) return 0
  return Math.min(MAX_ATRASO_MS, Math.max(0, n))
}

/** O tamanho do texto em bytes de UTF-8, que é como o servidor conta os tetos. */
export function bytesDoTexto(texto: string): number {
  return new TextEncoder().encode(texto).length
}

/**
 * Devolve o primeiro nome livre a partir de `base`, sem colidir com `ocupados`
 * (comparação exata após `trim`). Se `base` estiver vazia, usa `'Mock'`.
 */
export function nomeLivreDeMock(base: string, ocupados: Iterable<string>): string {
  const raiz = base.trim() || 'Mock'
  const usados = new Set<string>()
  for (const n of ocupados) {
    const limpo = n.trim()
    if (limpo) usados.add(limpo)
  }
  if (!usados.has(raiz)) return raiz
  for (let n = 2; ; n++) {
    const candidato = `${raiz} ${n}`
    if (!usados.has(candidato)) return candidato
  }
}

/**
 * O mock com todos os campos preenchidos: os que o servidor omite quando
 * vazios (`body`, `contentType`, `delayMs`, `kind`, `code`) e os que um mock
 * nunca salvo ainda não tem (id, posição, datas). É a forma do rascunho e da
 * cópia salva numa aba de mock: as duas se comparam campo a campo sem ausente
 * de um lado e vazio do outro. Um tipo desconhecido vira o da resposta fixa,
 * que é como o Salvar o trataria (`paraEnvioDoMock`); um campo de uma versão
 * mais nova fica como veio.
 */
export function mockCompleto(m: Partial<Mock>): Mock {
  return {
    ...m,
    id: m.id ?? '',
    collectionId: m.collectionId ?? '',
    name: m.name ?? '',
    method: m.method || 'GET',
    path: m.path ?? '',
    status: m.status ?? 200,
    headers: m.headers ?? [],
    body: m.body ?? '',
    contentType: m.contentType ?? '',
    delayMs: m.delayMs ?? 0,
    kind: m.kind === 'code' ? 'code' : '',
    code: m.code ?? '',
    enabled: m.enabled ?? true,
    position: m.position ?? 0,
    createdAt: m.createdAt ?? '',
    updatedAt: m.updatedAt ?? '',
  }
}

/**
 * O corpo do POST ou PUT de um mock, a partir do rascunho do diálogo.
 *
 * Num mock com código vão `kind` e `code`. Num de resposta fixa eles ficam de
 * fora — o servidor recusaria o que não conhece, e o PUT mescla, então o
 * ausente não mexe —, a não ser que o mock gravado fosse com código: aí
 * `kind` vazio é o que o troca de volta para resposta fixa, e o código vai
 * vazio junto, para não ficar guardado um programa que não roda mais.
 */
export function paraEnvioDoMock(
  rascunho: Partial<Mock>,
  gravado?: Pick<Mock, 'kind'> | null,
): Partial<Mock> {
  const { kind: _kind, code, ...resto } = rascunho
  if (rascunho.kind === 'code') return { ...resto, kind: 'code', code: code ?? '' }
  if (gravado?.kind === 'code') return { ...resto, kind: '', code: '' }
  return resto
}

// --- estado inicial ---

/** Por que um estado inicial não vale. */
export type ProblemaDoEstado = 'json' | 'objeto' | 'tamanho'

export type LeituraDoEstado =
  | { ok: true; objeto: Record<string, unknown> }
  | { ok: false; problema: ProblemaDoEstado; detalhe?: string }

/**
 * Lê o estado inicial como o servidor o confere: vazio vale `{}`; senão, o
 * JSON de um objeto (nem lista, nem número, nem `null`) de até 1 MiB. O
 * `detalhe` é a mensagem do `JSON.parse`, que diz onde o texto quebrou.
 */
export function lerEstadoInicial(texto: string): LeituraDoEstado {
  if (texto.trim() === '') return { ok: true, objeto: {} }
  if (bytesDoTexto(texto) > MAX_BYTES_DO_ESTADO) return { ok: false, problema: 'tamanho' }
  let valor: unknown
  try {
    valor = JSON.parse(texto)
  } catch (err) {
    return { ok: false, problema: 'json', detalhe: err instanceof Error ? err.message : undefined }
  }
  if (!valor || typeof valor !== 'object' || Array.isArray(valor)) return { ok: false, problema: 'objeto' }
  return { ok: true, objeto: valor as Record<string, unknown> }
}

/** O estado em JSON indentado, para ler; um texto que não é JSON volta como veio. */
export function estadoFormatado(texto: string): string {
  if (texto.trim() === '') return '{}'
  try {
    return JSON.stringify(JSON.parse(texto), null, 2)
  } catch {
    return texto
  }
}

/**
 * Quanto de um texto grande (o estado, que chega a 4 MiB) a tela desenha. O
 * servidor já corta o corpo do teste em 256 KiB; o estado vem inteiro, e um
 * `<pre>` de vários megabytes trava a aba a cada redesenho.
 */
export const MAX_CARACTERES_NA_TELA = 256 << 10

/** O começo de `texto` que cabe na tela, e se algo ficou de fora. */
export function cortarParaATela(texto: string, max = MAX_CARACTERES_NA_TELA): { texto: string; cortado: boolean } {
  return texto.length > max ? { texto: texto.slice(0, max), cortado: true } : { texto, cortado: false }
}

/** O resultado de juntar ao estado inicial o que a geração propôs. */
export interface MesclaDoEstado {
  /** O texto que fica valendo; igual ao atual quando nada entra. */
  texto: string
  /** As chaves de primeiro nível que entram. */
  novas: string[]
  /** As que a proposta trazia e já existiam: ficam como estão. */
  existentes: string[]
  /** A proposta (ou o atual) não é um objeto JSON: nada se mescla. */
  invalida: boolean
}

/**
 * Junta ao estado inicial atual as chaves NOVAS do proposto. As que já
 * existem ficam como estão: o estado inicial é da pessoa, e a geração não
 * reescreve o que ela (ou uma geração anterior) já deixou ali — um mock
 * revisto que mude a forma de uma chave existente é assunto para ela decidir
 * na aba Mock.
 */
export function mesclarEstadoInicial(atual: string, proposto: string): MesclaDoEstado {
  const deAgora = lerEstadoInicial(atual)
  const daIA = proposto.trim() === '' ? null : lerEstadoInicial(proposto)
  if (!deAgora.ok || (daIA && !daIA.ok)) {
    return { texto: atual, novas: [], existentes: [], invalida: Boolean(daIA) }
  }
  if (!daIA || !daIA.ok) return { texto: atual, novas: [], existentes: [], invalida: false }

  const base = deAgora.objeto
  const novas: string[] = []
  const existentes: string[] = []
  for (const chave of Object.keys(daIA.objeto)) {
    if (Object.hasOwn(base, chave)) existentes.push(chave)
    else novas.push(chave)
  }
  if (novas.length === 0) return { texto: atual, novas, existentes, invalida: false }

  const junto: Record<string, unknown> = { ...base }
  // Por definição de propriedade, e não por atribuição: uma chave
  // "__proto__" vinda do modelo trocaria o protótipo do objeto e sumiria do
  // JSON, embora a tela a listasse como nova.
  for (const chave of novas) {
    Object.defineProperty(junto, chave, { value: daIA.objeto[chave], enumerable: true, writable: true, configurable: true })
  }
  return { texto: JSON.stringify(junto, null, 2), novas, existentes, invalida: false }
}

// --- o pedido de exemplo do "Testar" ---

/**
 * Um caminho concreto a partir do caminho de um mock: cada `{{nome}}` e cada
 * `:nome` vira `1`, que casa com qualquer padrão — é o que a pessoa troca
 * pelo id que quer testar. O sufixo literal de `:id.json` fica.
 */
export function caminhoDeExemplo(padrao: string): string {
  const caminho = normalizarCaminho(padrao)
  if (caminho === '/') return caminho
  return (
    '/' +
    caminho
      .slice(1)
      .split('/')
      .map((seg) => {
        if (/^\{\{[^{}]+\}\}$/.test(seg)) return '1'
        if (seg.startsWith(':') && seg.length > 1) {
          const ponto = seg.indexOf('.')
          return ponto > 1 ? `1${seg.slice(ponto)}` : '1'
        }
        return seg
      })
      .join('/')
  )
}

/**
 * Lê os headers escritos um por linha, no formato `Nome: valor`. Linha em
 * branco e linha sem nome são ignoradas; o valor pode ter dois-pontos (uma
 * URL, uma hora).
 */
export function lerHeaders(texto: string): [string, string][] {
  const pares: [string, string][] = []
  for (const linha of texto.split(/\r\n|\n|\r/)) {
    const corte = linha.indexOf(':')
    if (corte <= 0) continue
    const nome = linha.slice(0, corte).trim()
    if (!nome) continue
    pares.push([nome, linha.slice(corte + 1).trim()])
  }
  return pares
}

/** O que a pessoa preencheu para o "Testar". */
export interface ExemploDeTeste {
  method: string
  /** O caminho concreto; uma query escrita aqui, depois do `?`, também vale. */
  path: string
  query: string
  headers: string
  body: string
}

/**
 * O pedido de exemplo como o servidor o recebe. A query pode vir no próprio
 * caminho (é como se cola uma URL) ou no campo dela; as duas se juntam. Com
 * corpo e sem Content-Type, entra um: JSON se o corpo se lê como JSON, texto
 * se não — é o Content-Type que faz o `req.body` chegar analisado.
 */
export function pedidoDeTeste(exemplo: ExemploDeTeste): MockHTTPRequest {
  const [semQuery, daURL = ''] = splitUmaVez(exemplo.path.trim(), '?')
  const query = [daURL, exemplo.query.trim().replace(/^\?/, '')].filter(Boolean).join('&')
  const headers = lerHeaders(exemplo.headers)
  const temTipo = headers.some(([nome]) => nome.toLowerCase() === 'content-type')
  if (exemplo.body !== '' && !temTipo) {
    headers.push(['Content-Type', pareceJSON(exemplo.body) ? 'application/json' : 'text/plain; charset=utf-8'])
  }
  return {
    method: (exemplo.method || 'GET').toUpperCase(),
    path: normalizarCaminho(semQuery),
    query,
    headers,
    body: exemplo.body,
  }
}

function splitUmaVez(texto: string, separador: string): [string, string?] {
  const i = texto.indexOf(separador)
  return i === -1 ? [texto] : [texto.slice(0, i), texto.slice(i + 1)]
}

function pareceJSON(texto: string): boolean {
  try {
    JSON.parse(texto)
    return true
  } catch {
    return false
  }
}

// --- rota do mock e URL da requisição ---

/**
 * Normaliza um caminho como o servidor de mock: com barra no começo, sem
 * barra no fim (`/pedidos` e `/pedidos/` são o mesmo endpoint), `/` quando
 * vazio. Espelha `normalizar` de internal/adapter/outbound/mockserver/rota.go.
 */
export function normalizarCaminho(caminho: string): string {
  let c = caminho.trim()
  if (c === '') return '/'
  if (!c.startsWith('/')) c = `/${c}`
  if (c.length > 1) c = c.replace(/\/+$/, '')
  return c === '' ? '/' : c
}

/** Uma porta escrita em número ou como `{{variável}}`. */
const PORTA_NA_URL = String.raw`(?:[0-9]{1,5}|\{\{[^{}]*\}\})`

/**
 * A forma de um host com porta opcional: nome com ponto, localhost, ou um IPv6
 * entre colchetes; ou qualquer nome seguido de porta. Espelha `padraoHost` de
 * internal/domain/mock/program.go.
 */
const PADRAO_HOST = new RegExp(
  String.raw`^(?:\[[0-9a-f:.]+\]|localhost|[a-z0-9-]+(?:\.[a-z0-9-]+)+)(?::${PORTA_NA_URL})?$|^[a-z0-9.-]+:${PORTA_NA_URL}$`,
  'i',
)

/** A porta logo depois da `{{variável}}` da base. */
const PADRAO_PORTA_DA_BASE = new RegExp(String.raw`^:${PORTA_NA_URL}`)

/** O caminho depois do host em `resto` (a URL sem o esquema), ou a raiz. */
function depoisDaAutoridade(resto: string): string {
  const barra = resto.indexOf('/')
  return barra === -1 ? '/' : normalizarCaminho(resto.slice(barra))
}

/**
 * O caminho que um mock atende a partir da URL de uma requisição: sem
 * autoridade (usuário, senha, host e porta, também numa URL sem esquema como
 * `admin:senha@intranet.corp/x`, `localhost:3000/x` ou `//host/x`), sem query,
 * sem a variável de base nem a porta logo depois dela (`{{baseUrl}}:8080/pedidos`
 * → `/pedidos`). Espelha `mockserver.Caminho`
 * (internal/adapter/outbound/mockserver/rota.go), que é o que o
 * "Criar mock deste exemplo" e a geração usam: as pontas têm de concordar.
 */
export function caminhoDaURL(url: string): string {
  let u = url
  const corte = u.search(/[?#]/)
  if (corte !== -1) u = u.slice(0, corte)
  u = u.trim()
  const esquema = u.indexOf('://')
  if (esquema !== -1) return depoisDaAutoridade(u.slice(esquema + 3))
  if (u.startsWith('//')) return depoisDaAutoridade(u.slice(2))
  const primeiro = u.split('/', 1)[0]
  if (!u.startsWith('/') && (primeiro.includes('@') || PADRAO_HOST.test(primeiro))) return depoisDaAutoridade(u)
  if (u.startsWith('{{')) {
    const fim = u.indexOf('}}')
    if (fim !== -1) {
      let resto = u.slice(fim + 2)
      const porta = PADRAO_PORTA_DA_BASE.exec(resto)?.[0]
      if (porta && (porta.length === resto.length || resto[porta.length] === '/')) resto = resto.slice(porta.length)
      return normalizarCaminho(resto)
    }
  }
  return normalizarCaminho(u)
}

/** Um segmento que casa com qualquer valor: `{{nome}}` ou `:nome`. */
function variavel(seg: string): boolean {
  return /^\{\{[^{}]+\}\}$/.test(seg) || (seg.startsWith(':') && seg.length > 1)
}

/**
 * Diz se dois caminhos são a mesma rota: os mesmos segmentos literais, e
 * variável onde o outro tem variável, seja qual for o nome ou a grafia
 * (`/pedidos/{{id}}` e `/pedidos/:pedidoId` são a mesma).
 */
export function mesmaRota(a: string, b: string): boolean {
  const sa = normalizarCaminho(a).split('/')
  const sb = normalizarCaminho(b).split('/')
  if (sa.length !== sb.length) return false
  return sa.every((seg, i) => {
    const outro = sb[i]
    if (variavel(seg) || variavel(outro)) return variavel(seg) && variavel(outro)
    return seg === outro
  })
}

// --- textos ---

/** Por que o texto não serve como estado inicial, no idioma de `t`; null quando serve. */
export function problemaDoEstado(t: Textos, texto: string): string | null {
  const l = t.fluxos.servidorMock
  const leitura = lerEstadoInicial(texto)
  if (leitura.ok) return null
  if (leitura.problema === 'tamanho') return l.estadoGrande
  if (leitura.problema === 'objeto') return l.estadoNaoObjeto
  return leitura.detalhe ? l.estadoInvalido(leitura.detalhe) : l.estadoInvalidoSemDetalhe
}

/** O erro do código como o editor o marca: linha e coluna a partir de 1; sem linha, nada a marcar. */
export function marcaDoErro(
  erro: Pick<MockCodeError, 'line' | 'column' | 'message'> | null | undefined,
): { line: number; column?: number; message: string } | null {
  if (!erro || erro.line < 1) return null
  return { line: erro.line, column: erro.column > 0 ? erro.column : undefined, message: erro.message }
}

/** "Erro de sintaxe — linha 3, coluna 7", no idioma de `t`; tipo desconhecido vira "Erro". */
export function tituloDoErro(t: Textos, erro: MockCodeError): string {
  const l = t.fluxos.testeDeMock
  const tipos: Record<string, string> = l.erros
  const tipo = Object.hasOwn(tipos, erro.kind) ? tipos[erro.kind] : l.erroDesconhecido
  if (erro.line > 0 && erro.column > 0) return `${tipo} — ${l.naPosicao(erro.line, erro.column)}`
  if (erro.line > 0) return `${tipo} — ${l.naLinha(erro.line)}`
  return tipo
}

/** O servidor conta milissegundos inteiros: 0 é "menos de 1 ms", e não "0 µs". */
export function duracaoDoTeste(ms: number): string {
  return ms < 1 ? '< 1 ms' : formatarDuracao(ms)
}

/**
 * Diz se um handle comum ficou esperando até o fim do tempo simulado, sem
 * responder nem falhar. O resumo dele já diz o tempo ("O mock não respondeu em
 * 10 s"). Uma transcrição (SSE, WebSocket) tem o resumo dela.
 */
function semRespostaNoTempo(resultado: MockTryResult): boolean {
  return (
    Boolean(resultado.simulated) &&
    !resultado.response &&
    !resultado.error &&
    resultado.end === 'horizon' &&
    resultado.type !== 'sse' &&
    resultado.type !== 'websocket'
  )
}

/**
 * Quanto o teste levou ("Rodou em 3 ms"), ou quanto o relógio simulado andou;
 * null quando o código nem chegou a rodar (`unavailable`), que não levou tempo,
 * e quando a frase do resumo já diz o tempo (`semRespostaNoTempo`).
 */
export function tempoDoTeste(t: Textos, resultado: MockTryResult, roteiro?: MockTryStream | null): string | null {
  if (resultado.error?.kind === 'unavailable' || semRespostaNoTempo(resultado)) return null
  const l = t.fluxos.testeDeMock
  return resultado.simulated
    ? l.tempoSimulado(duracaoDoTeste(duracaoSimulada(resultado, roteiro)))
    : l.duracao(duracaoDoTeste(resultado.durationMs))
}

/**
 * A linha de situação de um teste, que é o que a região viva do "Testar"
 * anuncia: o status e a duração, ou o tipo do erro, e o aviso do estado. O
 * corpo, os headers e os logs ficam de fora: chegam a centenas de KiB.
 * `roteiro` é o que o teste mandou (ver `resumoDaTranscricao`).
 */
export function situacaoDoTeste(t: Textos, resultado: MockTryResult, roteiro?: MockTryStream | null): string {
  const l = t.fluxos.testeDeMock
  const partes = [l.resultado]
  const resumo = resumoDaTranscricao(t, resultado, roteiro)
  if (resumo) partes.push(resumo)
  if (resultado.error) partes.push(tituloDoErro(t, resultado.error))
  else if (resultado.response && !resumo) {
    partes.push(`${resultado.response.status} ${statusText(resultado.response.status)}`.trim())
  }
  const tempo = tempoDoTeste(t, resultado, roteiro)
  if (tempo) partes.push(tempo)
  if (resultado.stateError) partes.push(l.estadoIlegivel)
  return partes.join(' · ')
}

// --- respostas em fluxo (SSE) e WebSocket ---

/**
 * Como pedir o teste, pela forma do código: quem chama `ctx.websocket(` quer
 * um aperto de mão de WebSocket; quem chama `ctx.sse(`, um `Accept` de SSE.
 * É só a pré-escolha do "Testar como" — o `handle` decide pelo pedido, e um
 * mesmo código pode responder JSON a um GET comum.
 */
export function tipoPeloCodigo(code: string): TipoDoTeste {
  if (/\bctx\s*\.\s*websocket\s*\(/.test(code)) return 'websocket'
  if (/\bctx\s*\.\s*sse\s*\(/.test(code)) return 'sse'
  return 'http'
}

/**
 * A chave de exemplo do aperto de mão (RFC 6455, 1.3): o Testar não abre
 * conexão nenhuma, mas o código vê os headers de um aperto de verdade.
 */
export const CHAVE_DE_EXEMPLO_DO_WEBSOCKET = 'dGhlIHNhbXBsZSBub25jZQ=='

/** Os headers que fazem de um pedido de teste um pedido de SSE ou um aperto de mão de WebSocket. */
export function headersDoTipo(tipo: TipoDoTeste): [string, string][] {
  if (tipo === 'sse') return [['Accept', 'text/event-stream']]
  if (tipo === 'websocket') {
    return [
      ['Upgrade', 'websocket'],
      ['Connection', 'Upgrade'],
      ['Sec-WebSocket-Version', '13'],
      ['Sec-WebSocket-Key', CHAVE_DE_EXEMPLO_DO_WEBSOCKET],
    ]
  }
  return []
}

/**
 * O pedido de teste com os headers do tipo escolhido. O que a pessoa escreveu
 * vale: um header do tipo que ela já pôs (um `Accept` próprio) não é trocado.
 */
export function comHeadersDoTipo(pedido: MockHTTPRequest, tipo: TipoDoTeste): MockHTTPRequest {
  const escritos = new Set(pedido.headers.map(([nome]) => nome.toLowerCase()))
  const novos = headersDoTipo(tipo).filter(([nome]) => !escritos.has(nome.toLowerCase()))
  return novos.length === 0 ? pedido : { ...pedido, headers: [...pedido.headers, ...novos] }
}

/** As durações do "Tempo simulado", em ms; a do meio é a do servidor quando nada vem. */
export const HORIZONTES_DO_TESTE_MS = [5_000, 10_000, 30_000, 60_000] as const

/** O intervalo entre duas mensagens do cliente simulado sem instante escrito. */
export const PASSO_DAS_MENSAGENS_MS = 500

/** As mensagens do cliente simulado, como o servidor as recebe, e o que ficou de fora. */
export interface EntradasDoWebSocket {
  inputs: MockTryInput[]
  /** Quantas mensagens caíram depois do fim do tempo simulado e não vão. */
  foraDoTempo: number
}

/**
 * Lê o campo "O que o cliente manda": uma mensagem por linha; `@1500 texto`
 * fixa o instante (em ms desde a abertura), e sem ele a mensagem vai 500 ms
 * depois da anterior. Linha em branco não é mensagem. A que passa do fim do
 * tempo simulado fica de fora — o servidor a recusaria —, e a tela diz
 * quantas. "Fechar no fim" fecha com 1000 meio segundo depois da última
 * mensagem, sem passar do fim.
 */
export function entradasDoWebSocket(texto: string, fecharNoFim: boolean, horizonteMs: number): EntradasDoWebSocket {
  const inputs: MockTryInput[] = []
  let anterior = 0
  let foraDoTempo = 0
  for (const linha of texto.split(/\r\n|\n|\r/)) {
    if (linha.trim() === '') continue
    const marcado = /^@(\d+)(?: (.*))?$/.exec(linha)
    const atMs = marcado ? Number(marcado[1]) : anterior + PASSO_DAS_MENSAGENS_MS
    anterior = atMs
    if (atMs > horizonteMs) {
      foraDoTempo++
      continue
    }
    inputs.push({ atMs, text: marcado ? (marcado[2] ?? '') : linha })
  }
  if (fecharNoFim) inputs.push({ atMs: Math.min(anterior + PASSO_DAS_MENSAGENS_MS, horizonteMs), close: 1000 })
  return { inputs, foraDoTempo }
}

/**
 * Diz se o código arma um temporizador. Um handle comum que espera um
 * (`await new Promise((r) => setTimeout(r, 15000))`) também é testado no
 * relógio simulado, e a espera pode passar do tempo padrão do teste: o
 * "Tempo simulado" aparece no HTTP para esticar esse tempo.
 */
export function usaTemporizador(code: string): boolean {
  return /\bset(?:Timeout|Interval)\s*\(/.test(code)
}

/**
 * O roteiro do cliente simulado para o tipo pedido: nenhum no HTTP (o
 * resultado é o de sempre) — a não ser que o código use temporizador, e aí
 * só o tempo simulado; no SSE, só o tempo simulado; no WebSocket, as
 * mensagens e o fechamento.
 */
export function roteiroDoTeste(
  tipo: TipoDoTeste,
  horizonteMs: number,
  websocket?: EntradasDoWebSocket,
  temporizador = false,
): MockTryStream | undefined {
  if (tipo === 'http' && !temporizador) return undefined
  return { inputs: tipo === 'websocket' ? (websocket?.inputs ?? []) : [], horizonMs: horizonteMs }
}

/** Até onde o relógio simulado podia andar: o do roteiro, ou o padrão do servidor sem ele. */
function horizonteDoRoteiro(roteiro: MockTryStream | null | undefined): number {
  return roteiro?.horizonMs || HORIZONTE_PADRAO_MS
}

/**
 * O tempo simulado de um teste. Quando ele acabou no fim do tempo simulado,
 * o relógio chegou ao horizonte, mesmo que o último evento tenha sido antes
 * (e um handle que nunca respondeu não teve evento nenhum).
 */
export function duracaoSimulada(resultado: MockTryResult, roteiro: MockTryStream | null | undefined): number {
  return resultado.end === 'horizon' ? Math.max(resultado.durationMs, horizonteDoRoteiro(roteiro)) : resultado.durationMs
}

/**
 * Quem fechou uma transcrição que acabou fechada (`end: 'closed'`). O
 * servidor diz quem foi (`closedBy`), e é isso que vale. Um servidor anterior
 * ao campo diz só que fechou; aí o resto sai do que o teste mandou. O cliente
 * simulado fecha sem motivo, no instante do roteiro, e o servidor para de
 * ler o mock nesse instante: fechou no instante do fechamento do roteiro, com
 * o mesmo código e sem motivo, foi o cliente. Um motivo, outro código, um
 * instante antes, ou um roteiro sem fechamento: foi o mock. Sem saber o que
 * o teste mandou (`roteiro` ausente), null — a frase não acusa ninguém.
 */
export function quemFechou(resultado: MockTryResult, roteiro?: MockTryStream | null): 'cliente' | 'mock' | null {
  if (resultado.closedBy === 'client') return 'cliente'
  if (resultado.closedBy === 'mock') return 'mock'
  if (resultado.close?.reason) return 'mock'
  if (roteiro === undefined) return null
  let fechamento: { atMs: number; close: number } | undefined
  for (const e of roteiro?.inputs ?? []) {
    if ('close' in e && (!fechamento || e.atMs < fechamento.atMs)) fechamento = e
  }
  if (!fechamento || fechamento.atMs !== resultado.durationMs) return 'mock'
  if (resultado.close && resultado.close.code !== fechamento.close) return 'mock'
  return 'cliente'
}

/**
 * O resumo do teste antes do status: "SSE · 10 eventos · o mock fechou",
 * "WebSocket · 3 mensagens · o cliente fechou", ou,
 * num HTTP em que o handle não respondeu (esperou além do tempo simulado),
 * que ele não respondeu e por quê. Vazio num HTTP com resposta ou erro.
 * `roteiro` é o que o teste mandou: null quando não mandou nenhum, ausente
 * quando não se sabe.
 */
export function resumoDaTranscricao(t: Textos, resultado: MockTryResult, roteiro?: MockTryStream | null): string {
  const l = t.fluxos.testeDeMock
  const fins: Record<string, string> = l.fins
  let fim = resultado.end && Object.hasOwn(fins, resultado.end) ? fins[resultado.end] : ''
  if (resultado.end === 'closed') {
    const quem = quemFechou(resultado, roteiro)
    fim = quem === 'cliente' ? l.fimPeloCliente : quem === 'mock' ? fins.closed : l.fimDaSessao
  }
  let resumo = ''
  if (resultado.type === 'sse') resumo = l.resumoSse(resultado.events?.length ?? 0, fim)
  else if (resultado.type === 'websocket') resumo = l.resumoWebsocket(resultado.messages?.length ?? 0, fim)
  else if (resultado.simulated && !resultado.response && !resultado.error && resultado.end) {
    // Um handle que ficou esperando: sem resposta e sem erro, a tela ficaria
    // vazia. No fim do tempo simulado, o remédio é simular por mais tempo.
    return semRespostaNoTempo(resultado)
      ? l.semRespostaNoTempo(l.segundos(horizonteDoRoteiro(roteiro) / 1000))
      : l.semResposta(fim).replace(/ · $/, '')
  }
  // Sem o motivo do fim (um servidor que não o mandou), a frase não termina num separador solto.
  return fim ? resumo : resumo.replace(/ · $/, '')
}

/**
 * A requisição do "Salvar e abrir requisição": a URL do mock no ar e os headers. Um
 * mock com código que aceita WebSocket abre `ws://` (é o esquema que põe a aba
 * no modo de sessão); um que abre resposta em fluxo pede `Accept:
 * text/event-stream`, que é o que o código costuma olhar. O header
 * `X-Resqui-Mock` fixa qual mock responde quando há dois no mesmo endereço.
 */
export function requisicaoDoTesteDoMock(
  mock: Pick<Mock, 'name' | 'kind' | 'code'>,
  baseUrl: string,
  caminho: string,
): { url: string; headers: [string, string][] } {
  const tipo = mock.kind === 'code' ? tipoPeloCodigo(mock.code ?? '') : 'http'
  let base = baseUrl.replace(/\/$/, '')
  if (tipo === 'websocket') base = base.replace(/^http(s?):\/\//i, (_inteiro, s: string) => `ws${s}://`)
  const headers: [string, string][] = mock.name ? [[MOCK_HEADER, mock.name]] : []
  if (tipo === 'sse') headers.push(['Accept', 'text/event-stream'])
  return { url: base + caminho, headers }
}

/**
 * Diz se outro mock ligado da mesma coleção atende a mesma rota antes deste:
 * é ele que responde a quem não escolhe pelo header `X-Resqui-Mock` — e
 * `EventSource` e `new WebSocket` não mandam header. A rota é a do servidor
 * (`mesmaRota`: variável casa com variável) e a ordem é a da lista; um mock
 * nunca salvo entra no fim dela.
 */
export function outroMockNaFrente(mocks: readonly Mock[], mock: Pick<Mock, 'id' | 'collectionId' | 'method' | 'path'>): boolean {
  const indice = mock.id ? mocks.findIndex((m) => m.id === mock.id) : -1
  const antes = indice === -1 ? mocks : mocks.slice(0, indice)
  return antes.some(
    (m) =>
      m.id !== mock.id &&
      m.enabled &&
      m.collectionId === mock.collectionId &&
      m.method.toUpperCase() === mock.method.toUpperCase() &&
      mesmaRota(m.path, mock.path),
  )
}

// --- onde o código roda ---

/** O que as frases do motor de contêiner leem: o status do serviço ou do motor. */
export interface SituacaoDoIsolamento {
  sandbox?: string
  engine?: string
  reason?: string
  detail?: string
  /** O caminho do programa do motor (docker, podman), quando o servidor o disse. */
  cli?: string
}

/** O nome do motor como a tela o escreve; sem motor dito, "motor de contêiner" no idioma. */
export function nomeDoMotor(t: Textos, engine: string | undefined): string {
  return motorConhecido(engine) ?? t.fluxos.servidorMock.isolamento.motorDesconhecido
}

/**
 * O nome do motor quando o servidor disse qual; null sem ele. É o que vai
 * para as frases em que o motor qualifica o contêiner ("num contêiner do
 * Docker", "in a Docker container"): com o nome genérico no lugar, elas
 * juntariam artigo com artigo ("in a the container engine container"), e
 * cada idioma escreve a sua forma sem o motor.
 */
export function motorConhecido(engine: string | undefined): string | null {
  if (engine === 'docker') return 'Docker'
  if (engine === 'podman') return 'Podman'
  return null
}

/**
 * O {motivo} das frases: por que o motor de contêiner não pôde ser usado.
 * O servidor manda só o código e o dado cru (`detail`: o host remoto, a
 * arquitetura, a primeira linha do erro); a frase é daqui, no idioma da tela.
 */
export function motivoDoIsolamento(t: Textos, s: SituacaoDoIsolamento): string {
  const iso = t.fluxos.servidorMock.isolamento
  const motor = nomeDoMotor(t, s.engine)
  const motivos: Record<string, (motor: string, detalhe: string) => string> = iso.motivos
  return s.reason && Object.hasOwn(motivos, s.reason)
    ? motivos[s.reason](motor, s.detail ?? '')
    : iso.motivoDesconhecido(motor)
}

/**
 * "Rodou num processo à parte", pelo resultado do Testar; null sem o dado,
 * ou quando o código nem chegou a rodar.
 */
export function ondeORodou(
  t: Textos,
  resultado: Pick<MockTryResult, 'sandbox'> & { error?: MockTryResult['error'] },
): string | null {
  if (resultado.error?.kind === 'unavailable') return null
  if (resultado.sandbox === 'seatbelt' || resultado.sandbox === 'process' || resultado.sandbox === 'unavailable') {
    return t.fluxos.testeDeMock.rodouEmProcesso
  }
  return null
}
