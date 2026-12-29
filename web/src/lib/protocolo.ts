/**
 * O protocolo de uma requisição: o que o seletor do cabeçalho mostra e o que
 * muda nela quando a pessoa escolhe outro.
 *
 * Não é um campo do modelo. Cada protocolo já tem a sua marca na requisição —
 * a URL `ws://` abre um socket, o corpo em modo GraphQL manda uma operação, o
 * `Accept: text/event-stream` pede um fluxo de eventos —, e guardar a escolha
 * à parte seria guardar a mesma informação duas vezes, com as duas podendo
 * discordar. O seletor lê essas marcas e, na troca, escreve nelas: escolher
 * por ele e editar à mão dão na mesma requisição.
 */

// Relativo e com extensão: este módulo também é carregado direto pelo Node, nos testes.
import { corpoGraphQL, sugestaoGraphQL } from './graphql-body.ts'
import { ehGRPC, ehWebSocket, type KeyValue, type RequestModel } from './types.ts'

/** Na ordem em que o seletor os lista. */
export const PROTOCOLOS = ['http', 'graphql', 'websocket', 'sse', 'grpc'] as const

export type Protocolo = (typeof PROTOCOLOS)[number]

/** O que da requisição diz o protocolo, e o que a troca pode mudar. */
type Lida = Pick<RequestModel, 'url' | 'method' | 'headers' | 'body'>

/** Só os campos que a troca muda. */
export type MudancaDeProtocolo = Partial<Lida>

const EVENTOS = 'text/event-stream'

const ehAccept = (h: KeyValue) => h.key.trim().toLowerCase() === 'accept'
const pedeEventos = (h: KeyValue) => h.value.toLowerCase().includes(EVENTOS)

/** A mesma regra do servidor (`aceitaEventos`, em internal/application/mockgen). */
function aceitaEventos(headers: readonly KeyValue[]): boolean {
  return headers.some((h) => h.enabled && ehAccept(h) && pedeEventos(h))
}

/**
 * O protocolo que a requisição usa, pelo que está escrito nela. A ordem é a da
 * execução: uma URL de socket abre a sessão e ignora o corpo; o corpo GraphQL
 * vale mesmo pedindo eventos (uma subscription por SSE continua GraphQL).
 */
export function protocoloDaRequisicao(req: Pick<Lida, 'url' | 'headers' | 'body'>): Protocolo {
  if (ehWebSocket(req.url)) return 'websocket'
  if (ehGRPC(req.url) || req.body?.mode === 'grpc') return 'grpc'
  if (req.body?.mode === 'graphql') return 'graphql'
  if (aceitaEventos(req.headers ?? [])) return 'sse'
  return 'http'
}

const ESQUEMA = /^[a-z][a-z0-9+.-]*:\/\//i

/**
 * A URL com o esquema de socket, ou null quando não dá para escrevê-lo: uma
 * URL que começa com `{{variável}}` tem o esquema dentro da variável, e pôr
 * `ws://` na frente daria `ws://https://…`.
 */
function urlDeSocket(url: string): string | null {
  const limpa = url.trimStart()
  // Em branco, o esquema já fica escrito: é ele que faz a aba ser de socket.
  if (limpa === '') return 'ws://'
  if (ehWebSocket(limpa)) return url
  const seguro = /^(https|grpcs):\/\//i.exec(limpa)
  if (seguro) return `wss://${limpa.slice(seguro[0].length)}`
  const esquema = ESQUEMA.exec(limpa)
  if (esquema) return `ws://${limpa.slice(esquema[0].length)}`
  if (limpa.startsWith('{{')) return null
  return `ws://${limpa}`
}

/** A URL com o esquema `grpc://`/`grpcs://`, ou null quando começa com `{{var}}`. */
function urlDeGRPC(url: string): string | null {
  const limpa = url.trimStart()
  if (limpa === '') return 'grpc://'
  if (ehGRPC(limpa)) return url
  const seguro = /^(https|wss):\/\//i.exec(limpa)
  if (seguro) return `grpcs://${limpa.slice(seguro[0].length)}`
  const esquema = ESQUEMA.exec(limpa)
  if (esquema) return `grpc://${limpa.slice(esquema[0].length)}`
  if (limpa.startsWith('{{')) return null
  return `grpc://${limpa}`
}

/** A URL de socket ou gRPC de volta para HTTP; qualquer outra fica como está. */
function urlDeHTTP(url: string): string {
  const limpa = url.trimStart()
  const match = /^(wss|ws|grpcs|grpc):\/\//i.exec(limpa)
  if (!match) return url
  const esquema = match[1].toLowerCase()
  const seguro = esquema === 'wss' || esquema === 'grpcs'
  const resto = limpa.slice(match[0].length)
  // Só o esquema, que a escolha do protocolo escreveu: volta a ficar em branco.
  if (resto === '') return ''
  return `${seguro ? 'https' : 'http'}://${resto}`
}

/**
 * Os headers pedindo eventos. Um Accept ligado passa a pedir só eventos — é o
 * que "esta requisição é um fluxo" quer dizer —, um desligado que já pedia é
 * religado, e sem nenhum entra uma linha nova.
 */
function comEventos(headers: readonly KeyValue[]): KeyValue[] {
  const ligado = headers.findIndex((h) => h.enabled && ehAccept(h))
  if (ligado !== -1) return headers.map((h, i) => (i === ligado ? { ...h, value: EVENTOS } : h))
  const desligado = headers.findIndex((h) => ehAccept(h) && pedeEventos(h))
  if (desligado !== -1) return headers.map((h, i) => (i === desligado ? { ...h, enabled: true } : h))
  return [...headers, { key: 'Accept', value: EVENTOS, enabled: true }]
}

/**
 * Os headers sem o pedido de eventos. De um Accept com vários tipos sai só o
 * de eventos; o que pedia só eventos sai inteiro.
 */
function semEventos(headers: readonly KeyValue[]): KeyValue[] {
  const saida: KeyValue[] = []
  for (const h of headers) {
    if (!(h.enabled && ehAccept(h) && pedeEventos(h))) {
      saida.push(h)
      continue
    }
    const resto = h.value
      .split(',')
      .map((tipo) => tipo.trim())
      .filter((tipo) => tipo !== '' && tipo.split(';')[0].trim().toLowerCase() !== EVENTOS)
      .join(', ')
    // Um valor que ainda cita o tipo (colado a uma variável, por exemplo) não
    // tem parte que se possa tirar: a linha sai.
    if (resto !== '' && !resto.toLowerCase().includes(EVENTOS)) saida.push({ ...h, value: resto })
  }
  return saida
}

/**
 * O que muda na requisição para ela passar a usar `alvo`: só os campos que
 * mudam — nenhum, quando ela já usa. Null quando a troca não pode ser escrita
 * (WebSocket numa URL que começa com variável).
 *
 * Fora o null, a requisição com a mudança aplicada tem o protocolo pedido:
 * `protocoloDaRequisicao({ ...req, ...mudanca }) === alvo`.
 *
 * Nada do que a pessoa escreveu se perde na troca: a consulta GraphQL fica
 * guardada no corpo quando o modo sai dele, como ao trocar o tipo do corpo à
 * mão, e voltar ao GraphQL a traz de volta.
 */
export function aplicarProtocolo(req: Lida, alvo: Protocolo): MudancaDeProtocolo | null {
  if (protocoloDaRequisicao(req) === alvo) return {}

  if (alvo === 'websocket') {
    const url = urlDeSocket(req.url)
    return url === null ? null : { url }
  }

  if (alvo === 'grpc') {
    const url = urlDeGRPC(req.url)
    if (url === null) return null
    const mudanca: MudancaDeProtocolo = {}
    if (url !== req.url) mudanca.url = url
    if (req.body?.mode !== 'grpc') {
      mudanca.body = {
        ...req.body,
        mode: 'grpc',
        grpc: req.body?.grpc ?? { service: '', method: '', payload: '{}' },
      }
    }
    return mudanca
  }

  const mudanca: MudancaDeProtocolo = {}
  const url = urlDeHTTP(req.url)
  if (url !== req.url) mudanca.url = url

  const headers = req.headers ?? []
  if (alvo === 'graphql') {
    if (req.body?.mode !== 'graphql') {
      mudanca.body = { ...req.body, mode: 'graphql', graphql: corpoGraphQL(req.body) }
      Object.assign(mudanca, sugestaoGraphQL({ method: req.method, headers }))
    }
    return mudanca
  }

  if (req.body?.mode === 'graphql' || req.body?.mode === 'grpc') {
    mudanca.body = { ...req.body, mode: 'none' }
  }
  const novos = alvo === 'sse' ? comEventos(headers) : semEventos(headers)
  if (novos.length !== headers.length || novos.some((h, i) => h !== headers[i])) mudanca.headers = novos
  return mudanca
}

/**
 * O que vai no selo de uma requisição, na barra de abas: o verbo, ou a sigla
 * do protocolo quando ele diz mais que o verbo. Num socket o verbo não se
 * aplica, e uma operação GraphQL é quase sempre um POST. Um fluxo SSE fica com
 * o verbo: GET e POST pedem coisas diferentes, e é o painel da resposta que
 * mostra os eventos.
 */
export function seloDaRequisicao(req: Pick<Lida, 'url' | 'method' | 'headers' | 'body'>): string {
  switch (protocoloDaRequisicao(req)) {
    case 'websocket':
      return 'WS'
    case 'grpc':
      return 'gRPC'
    case 'graphql':
      return 'GQL'
    default:
      return req.method
  }
}
