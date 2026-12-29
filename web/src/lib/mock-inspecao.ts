import type { KeyValue, Mock, MockTrafficEntry, MockTrafficOutcome, RequestModel } from './types.ts'

const HEADERS_DE_TRANSPORTE = new Set([
  'content-length',
  'content-encoding',
  'accept-encoding',
  'transfer-encoding',
  'connection',
  'keep-alive',
  'host',
  'date',
  'x-resqui-mock',
  'access-control-allow-origin',
  'access-control-allow-methods',
  'access-control-allow-headers',
  'access-control-max-age',
])

export function filtrarTrafegoMock(
  entradas: readonly MockTrafficEntry[],
  busca: string,
  resultado: MockTrafficOutcome | 'all',
): MockTrafficEntry[] {
  const termo = busca.trim().toLowerCase()
  return entradas.filter((e) => {
    if (resultado !== 'all' && e.outcome !== resultado) return false
    if (!termo) return true
    const alvo = `${e.method} ${e.path}${e.query ? `?${e.query}` : ''} ${e.status} ${e.matchedName ?? ''}`.toLowerCase()
    return alvo.includes(termo)
  })
}

function cabecalhosUteis(headers?: Record<string, string[]>): KeyValue[] {
  if (!headers) return []
  const out: KeyValue[] = []
  for (const [k, vals] of Object.entries(headers)) {
    if (HEADERS_DE_TRANSPORTE.has(k.toLowerCase())) continue
    for (const v of vals) {
      out.push({ key: k, value: v, enabled: true })
    }
  }
  return out
}

function primeiroHeader(headers: Record<string, string[]> | undefined, nome: string): string {
  if (!headers) return ''
  const alvo = nome.toLowerCase()
  for (const [k, vals] of Object.entries(headers)) {
    if (k.toLowerCase() === alvo && vals.length > 0) return vals[0]
  }
  return ''
}

/** Constrói o rascunho de mock fixo a partir de uma entrada capturada pelo inspetor. */
export function entradaParaMockDraft(
  collectionId: string,
  entry: MockTrafficEntry,
): Partial<Mock> {
  const contentType = primeiroHeader(entry.responseHeaders, 'content-type') || 'application/json'
  const status = entry.status >= 100 && entry.status <= 599 ? entry.status : 200
  return {
    collectionId,
    name: `${entry.method} ${entry.path}`,
    method: entry.method,
    path: entry.path || '/',
    status,
    contentType: contentType.split(';')[0].trim() || 'application/json',
    headers: cabecalhosUteis(entry.responseHeaders).filter((h) => h.key.toLowerCase() !== 'content-type'),
    body: entry.responseBody ?? '',
    delayMs: 0,
    enabled: true,
  }
}

/** Constrói o rascunho de requisição HTTP a partir de uma entrada capturada pelo inspetor. */
export function entradaParaRequisicaoDraft(
  entry: MockTrafficEntry,
  mockBaseUrl: string,
): Partial<RequestModel> {
  const base = mockBaseUrl.replace(/\/+$/, '')
  const path = entry.path.startsWith('/') ? entry.path : `/${entry.path}`
  const query = entry.query ? `?${entry.query}` : ''
  const headers = cabecalhosUteis(entry.requestHeaders)
  const ct = primeiroHeader(entry.requestHeaders, 'content-type').toLowerCase()
  const temCorpo = Boolean(entry.requestBody && entry.method !== 'GET' && entry.method !== 'HEAD')
  return {
    name: `${entry.method} ${path}`,
    method: entry.method,
    url: `${base}${path}${query}`,
    headers,
    body: temCorpo
      ? {
          mode: 'raw',
          raw: entry.requestBody ?? '',
          rawType: ct.includes('json') ? 'json' : ct.includes('xml') ? 'xml' : 'text',
        }
      : { mode: 'none' },
  }
}
