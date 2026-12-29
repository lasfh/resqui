import type { BodyGenerationResult } from './ia-types.ts'
import type { KeyValue, RequestModel, ResponseContract } from './types.ts'

/** Media types cujo Content-Type é preenchido automaticamente pelo runner. */
const MEDIA_TYPES_PADRAO = new Set([
  'application/json',
  'text/plain',
  'application/x-www-form-urlencoded',
  'multipart/form-data',
])

function prioridadeDaMidia(mt: string): number {
  if (mt === 'application/json' || mt.endsWith('+json') || mt === 'text/json') return 0
  if (mt.includes('x-www-form-urlencoded')) return 1
  if (mt.includes('multipart/')) return 2
  if (mt.includes('xml')) return 3
  if (mt.startsWith('text/')) return 4
  return 5
}

/** Lista os media types declarados em `contract.requestBody`, ordenados por preferência. */
export function mediaTypesDaSpec(contract?: ResponseContract): string[] {
  const ct = contract?.requestBody?.contentTypes
  if (!ct) return []
  return Object.keys(ct)
    .map((k) => k.trim().toLowerCase())
    .filter(Boolean)
    .sort((a, b) => {
      const pa = prioridadeDaMidia(a)
      const pb = prioridadeDaMidia(b)
      return pa !== pb ? pa - pb : a.localeCompare(b)
    })
}

/** Indica se a requisição possui schema de corpo OpenAPI/Swagger disponível. */
export function temSpecDeCorpo(contract?: ResponseContract): boolean {
  return mediaTypesDaSpec(contract).length > 0
}

/** Formata o JSON Schema do media type selecionado para exibição prévia. */
export function schemaDaMidiaFormatado(
  contract: ResponseContract | undefined,
  mediaType: string,
): string {
  const schema = contract?.requestBody?.contentTypes?.[mediaType.trim().toLowerCase()]?.schema
  if (schema === undefined || schema === null) return ''
  try {
    return JSON.stringify(schema, null, 2)
  } catch {
    return ''
  }
}

/**
 * Aplica o corpo gerado ao rascunho da requisição e atualiza o header
 * `Content-Type` apenas para media types customizados (como `application/vnd.api+json`).
 */
export function aplicarCorpoGerado(
  atual: RequestModel,
  resultado: BodyGenerationResult,
): Partial<RequestModel> {
  const mediaType = resultado.mediaType.trim().toLowerCase()
  if (!mediaType || MEDIA_TYPES_PADRAO.has(mediaType)) {
    return { body: resultado.body }
  }
  const existe = atual.headers.findIndex((h) => h.key.toLowerCase() === 'content-type')
  let headers: KeyValue[]
  if (existe >= 0) {
    headers = atual.headers.map((h, i) =>
      i === existe ? { ...h, value: mediaType, enabled: true } : h,
    )
  } else {
    headers = [...atual.headers, { key: 'Content-Type', value: mediaType, enabled: true }]
  }
  return { body: resultado.body, headers }
}
