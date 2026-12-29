import { checarResposta, del, fetchApi, lerEventos } from './api.ts'
import type { MockTrafficEntry } from './types.ts'

export type MockTrafficEvent =
  | { event: 'entry'; data: MockTrafficEntry }
  | { event: 'cleared' }
  | { event: 'reset' }
  | { event: 'dropped'; data: { n: number } }

const rotaEventos = (collectionId: string) =>
  `/collections/${encodeURIComponent(collectionId)}/mock/events`

/** Converte um evento SSE bruto do inspetor ao vivo do mock. */
export function eventoDeTrafegoMock(nome: string, dados: string): MockTrafficEvent | null {
  if (nome === 'cleared') return { event: 'cleared' }
  if (nome === 'reset') return { event: 'reset' }
  let parsed: unknown
  try {
    parsed = JSON.parse(dados)
  } catch {
    return null
  }
  if (nome === 'dropped') {
    const n = Number((parsed as Record<string, unknown> | null)?.n)
    return Number.isFinite(n) && n > 0 ? { event: 'dropped', data: { n } } : null
  }
  if (nome === 'entry' && parsed && typeof parsed === 'object') {
    const e = parsed as Record<string, unknown>
    if (typeof e.seq !== 'number' || typeof e.method !== 'string' || typeof e.path !== 'string') {
      return null
    }
    return { event: 'entry', data: parsed as MockTrafficEntry }
  }
  return null
}

/** Limpa o histórico do inspetor ao vivo do servidor mock da coleção. */
export function limparTrafegoMock(collectionId: string): Promise<void> {
  return del(rotaEventos(collectionId))
}

/** Abre o SSE do inspetor ao vivo do mock a partir do `seq` informado. */
export async function acompanharTrafegoMock(
  collectionId: string,
  after: number,
  aoEvento: (evento: MockTrafficEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  try {
    const res = await fetchApi(`${rotaEventos(collectionId)}?after=${Math.max(0, Math.trunc(after))}`, {
      headers: { Accept: 'text/event-stream' },
      signal,
    })
    await checarResposta(res)
    await lerEventos(res, ({ nome, dados }) => {
      const evento = eventoDeTrafegoMock(nome, dados)
      if (evento) aoEvento(evento)
    })
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') return
    throw err
  }
}
