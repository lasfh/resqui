/**
 * O cliente dos exemplos — as respostas guardadas junto da requisição, os
 * "examples" do Postman — e as contas puras de ida e volta entre um exemplo e
 * uma resposta: salvar o que acabou de chegar, abrir um exemplo no mesmo painel
 * em que se lê uma resposta.
 */

// A extensão vai escrita nos imports de valor porque este módulo também é
// carregado direto pelo Node, nos testes.
import { textos } from '../i18n/index.ts'
import { post, put, request } from './api.ts'
import { statusText as textoDoStatus } from './format.ts'
import type { Example, KeyValue, Mock, RequestModel, ResponseModel } from './types'

const base = (requestId: string) => `/requests/${encodeURIComponent(requestId)}/examples`

export const apiExamples = {
  /** Guarda um exemplo novo; devolve a requisição já com ele. */
  create: (requestId: string, example: Omit<Example, 'id'>) =>
    post<RequestModel>(base(requestId), example),
  /** Troca um exemplo inteiro (renomear inclusive); devolve a requisição. */
  update: (requestId: string, example: Example) =>
    put<RequestModel>(`${base(requestId)}/${encodeURIComponent(example.id)}`, example),
  /** Apaga um exemplo; devolve a requisição sem ele. */
  remove: (requestId: string, exampleId: string) =>
    request<RequestModel>(`${base(requestId)}/${encodeURIComponent(exampleId)}`, {
      method: 'DELETE',
    }),
  /** Cria na coleção um mock que responde com o exemplo. */
  createMock: (requestId: string, exampleId: string) =>
    post<Mock>(`${base(requestId)}/${encodeURIComponent(exampleId)}/mock`),
}

/** O teto do servidor para o corpo de um exemplo: o que passa disso é cortado. */
export const MAX_CORPO_DO_EXEMPLO = 1 << 20

/**
 * Diz se a resposta pode virar exemplo, e por que não quando não pode. Um
 * exemplo é uma resposta HTTP de uma vez: uma sessão de WebSocket ou um fluxo
 * SSE não têm um corpo para guardar, e uma falha de rede não tem resposta.
 */
export function motivoParaNaoSalvar(response: ResponseModel): string | null {
  const t = textos().resposta.salvarExemplo
  if (response.error && !response.status) return t.semResposta
  if (response.webSocket) return t.webSocket
  if (response.stream) return t.fluxo
  return null
}

/** A dica de realce que o Postman grava no exemplo: json, xml, html ou text. */
export function linguagemDoExemplo(contentType: string): string {
  const ct = contentType.toLowerCase()
  if (/\bjson\b/.test(ct)) return 'json'
  if (/\bhtml\b/.test(ct)) return 'html'
  if (/\bxml\b/.test(ct)) return 'xml'
  return 'text'
}

/** O nome sugerido para o exemplo: o status, como o Postman faz. */
export function nomeSugerido(response: Pick<ResponseModel, 'status' | 'statusText'>): string {
  const texto = (response.statusText || textoDoStatus(response.status)).trim()
  // O statusText do Go já começa pelo código ("200 OK"); não repetir.
  if (texto.startsWith(String(response.status))) return texto
  return texto ? `${response.status} ${texto}` : String(response.status)
}

/** O que ficou de fora ao montar o exemplo, para o diálogo avisar. */
export interface ExemploMontado {
  example: Omit<Example, 'id'>
  /** O corpo é binário (veio em base64) e não foi guardado. */
  semCorpo: boolean
  /** A resposta já tinha chegado cortada: o exemplo guarda só o que foi lido. */
  cortado: boolean
}

/**
 * Monta um exemplo a partir da resposta recebida. Os headers saem um por
 * linha, repetidos inclusive, na ordem em que vieram; o corpo vai como texto.
 * Um corpo binário não vai: o exemplo guarda texto, e o base64 seria servido
 * por um mock como se fosse o conteúdo.
 */
export function exemploDaResposta(response: ResponseModel, nome: string): ExemploMontado {
  const headers: KeyValue[] = []
  for (const [key, valores] of Object.entries(response.headers ?? {})) {
    for (const value of valores) headers.push({ key, value, enabled: true })
  }
  const semCorpo = response.bodyBase64
  const example: Omit<Example, 'id'> = {
    name: nome.trim() || nomeSugerido(response),
    status: response.status,
    statusText: response.statusText,
    headers,
    language: linguagemDoExemplo(response.contentType ?? ''),
  }
  if (!semCorpo && response.body) example.body = response.body
  if (response.request?.method) example.method = response.request.method
  if (response.request?.url) example.url = response.request.url
  return { example, semCorpo, cortado: Boolean(response.bodyTruncated) }
}

/** O Content-Type de um exemplo: o header dele, ou o que a dica de realce diz. */
function tipoDoExemplo(example: Example): string {
  const header = example.headers.find((h) => h.enabled && h.key.toLowerCase() === 'content-type')
  if (header) return header.value
  switch (example.language) {
    case 'json':
      return 'application/json'
    case 'xml':
      return 'application/xml'
    case 'html':
      return 'text/html'
    default:
      return 'text/plain'
  }
}

/**
 * Um exemplo na forma de uma resposta, para ser aberto no mesmo painel em que
 * se lê uma resposta de verdade. Tempo e rede ficam zerados: um exemplo não
 * foi medido.
 */
export function exemploComoResposta(example: Example): ResponseModel {
  const headers: Record<string, string[]> = {}
  for (const h of example.headers ?? []) {
    if (!h.enabled || !h.key) continue
    ;(headers[h.key] ??= []).push(h.value)
  }
  const body = example.body ?? ''
  return {
    status: example.status,
    statusText: example.statusText || textoDoStatus(example.status),
    headers,
    body,
    bodyBase64: false,
    size: new TextEncoder().encode(body).length,
    durationMs: 0,
    contentType: tipoDoExemplo(example),
    request: {
      method: example.method ?? '',
      url: example.url ?? '',
      headers: {},
    },
  }
}
