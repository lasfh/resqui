/**
 * Cliente da rodada de coleção: `POST /api/collections/{id}/run`, com a
 * resposta em `text/event-stream`.
 *
 * Não passa por `request` porque a resposta não é um JSON de uma vez: é um
 * evento por requisição terminada, e a tela precisa de cada um assim que ele
 * chega. Fechar a conexão é o que cancela a rodada no servidor — não há rota
 * de parar.
 */

// Extensões escritas porque este módulo também é carregado direto pelo Node,
// nos testes, e lá elas são obrigatórias num import de valor.
import { ApiError, checarResposta, fetchApi, lerEventos } from './api.ts'
import { textos } from '../i18n/index.ts'
import type { CollectionRunPayload, RunnerEvent } from './runner-types'

/** Eventos reconhecidos pelo protocolo; outro nome é ignorado, não é erro. */
const TIPOS_DA_RODADA: ReadonlySet<string> = new Set([
  'start',
  'iteration',
  'progress',
  'request',
  'done',
])

/**
 * Como a leitura terminou: com o `done` do servidor, porque você parou, ou com
 * a conexão encerrada antes do `done` — o servidor caiu, ou a rede.
 */
export type FimDaLeitura = 'concluida' | 'parada' | 'cortada'

/**
 * Converte um evento do fluxo num evento da rodada. O tipo vem do campo `type`
 * do JSON e, sem ele, do nome do evento SSE — os dois trazem o mesmo nome,
 * e aceitar o nome cobre um servidor que mande só o envelope.
 *
 * Devolve `null` para evento que não é da rodada (um aviso futuro, um
 * batimento com dados). Um JSON que não se lê é erro: seria um resultado
 * perdido sem ninguém saber.
 */
export function eventoDaRodada(nome: string, dados: string): RunnerEvent | null {
  let valor: unknown
  try {
    valor = JSON.parse(dados)
  } catch {
    throw new ApiError(textos().rodada.eventos.ilegivel, 0)
  }
  if (typeof valor !== 'object' || valor === null || Array.isArray(valor)) return null

  const objeto = valor as Record<string, unknown>
  const tipo = typeof objeto.type === 'string' && objeto.type ? objeto.type : nome
  if (!TIPOS_DA_RODADA.has(tipo)) return null
  return { ...objeto, type: tipo } as RunnerEvent
}

/**
 * Lê os eventos de uma rodada já respondida, entregando cada um a `aoEvento`.
 * Devolve se o `done` chegou: sem ele, a conexão acabou no meio.
 *
 * Interromper o `fetch` faz a leitura rejeitar com o `AbortError` dele, como
 * em `lerEventos`.
 */
export async function lerRodada(
  res: Response,
  aoEvento: (evento: RunnerEvent) => void,
): Promise<boolean> {
  let terminou = false
  await lerEventos(res, ({ nome, dados }) => {
    const evento = eventoDaRodada(nome, dados)
    if (!evento) return
    if (evento.type === 'done') terminou = true
    aoEvento(evento)
  })
  return terminou
}

/** Quem acompanha uma rodada em andamento. */
export interface RodadaHandlers {
  onEvent: (evento: RunnerEvent) => void
  /** Aborte-o para parar a rodada: a conexão fecha e o servidor cancela. */
  signal?: AbortSignal
}

/**
 * Roda a coleção (ou a parte dela que `payload` escolher) e entrega os
 * eventos conforme chegam.
 *
 * Um erro da API antes de a rodada começar — coleção inexistente, corpo
 * recusado — sobe como `ApiError` com a mensagem do servidor. Parar nunca é
 * erro: devolve `'parada'`.
 */
export async function runCollection(
  collectionId: string,
  payload: CollectionRunPayload,
  handlers: RodadaHandlers,
): Promise<FimDaLeitura> {
  try {
    const res = await fetchApi(`/collections/${encodeURIComponent(collectionId)}/run`, {
      method: 'POST',
      body: JSON.stringify(payload),
      headers: { Accept: 'text/event-stream' },
      signal: handlers.signal,
    })
    await checarResposta(res)
    if (!(res.headers.get('Content-Type') ?? '').includes('text/event-stream')) {
      throw new ApiError(textos().rodada.eventos.semFluxo, res.status)
    }
    return (await lerRodada(res, handlers.onEvent)) ? 'concluida' : 'cortada'
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') return 'parada'
    throw err
  }
}
