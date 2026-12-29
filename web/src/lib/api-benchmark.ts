/**
 * Cliente SSE do mini benchmark / teste de carga (`POST /api/benchmark`) e
 * funções puras de validação, presets e formatação de relatório.
 */

// Extensões escritas porque este módulo também é carregado direto pelo Node,
// nos testes, e lá elas são obrigatórias num import de valor.
import { ApiError, checarResposta, fetchApi, lerEventos } from './api.ts'
import { paraExecucao } from './request-model.ts'
import { ehRascunho } from './tabs.ts'
import { textos } from '../i18n/index.ts'
import type {
  BenchmarkConfig,
  BenchmarkEvent,
  BenchmarkPayload,
  BenchmarkSnapshot,
  BenchmarkTarget,
} from './benchmark-types'
import type { RequestModel } from './types'

export const LIMITES_BENCHMARK = {
  maxRequests: 5000,
  maxDurationSeconds: 120,
  maxConcurrency: 100,
  maxWarmup: 100,
} as const

export type BenchmarkPresetId = 'leve' | 'padrao' | 'pico' | 'sustentado'

export interface BenchmarkPreset {
  id: BenchmarkPresetId
  config: BenchmarkConfig
}

export const PRESETS_BENCHMARK: readonly BenchmarkPreset[] = [
  {
    id: 'leve',
    config: { mode: 'requests', requests: 50, durationSeconds: 10, concurrency: 5, warmup: 0 },
  },
  {
    id: 'padrao',
    config: { mode: 'requests', requests: 200, durationSeconds: 10, concurrency: 10, warmup: 5 },
  },
  {
    id: 'pico',
    config: { mode: 'requests', requests: 1000, durationSeconds: 10, concurrency: 50, warmup: 10 },
  },
  {
    id: 'sustentado',
    config: { mode: 'duration', requests: 200, durationSeconds: 15, concurrency: 10, warmup: 5 },
  },
]

const TIPOS_DO_BENCHMARK: ReadonlySet<string> = new Set(['start', 'progress', 'done'])

export type FimDoBenchmark = 'concluida' | 'parada' | 'cortada'

export interface FonteDoBenchmark {
  requestId?: string | null
  draft?: RequestModel | null
}

/**
 * Monta o corpo de `POST /api/benchmark` preservando a mesma semântica de
 * `corpoDoCodigo`: ids de rascunho local (`draft:N`) nunca vão ao servidor.
 */
export function corpoDoBenchmark(
  fonte: FonteDoBenchmark,
  config: BenchmarkConfig,
  environmentId?: string | null,
): BenchmarkPayload {
  const payload: BenchmarkPayload = {
    mode: config.mode,
    requests: config.mode === 'requests' ? config.requests : 0,
    durationSeconds: config.mode === 'duration' ? config.durationSeconds : 0,
    concurrency: config.concurrency,
    warmup: config.warmup,
  }
  const id = fonte.requestId ?? fonte.draft?.id ?? null
  const salva = id !== null && id !== '' && !ehRascunho(id)
  if (salva) payload.requestId = id
  if (fonte.draft) {
    const conteudo = paraExecucao(fonte.draft)
    if (!salva) delete conteudo.id
    payload.request = conteudo
    if (conteudo.collectionId) payload.collectionId = conteudo.collectionId
  }
  if (environmentId) payload.environmentId = environmentId
  return payload
}

export type ProblemaBenchmark =
  | { tipo: 'semUrl' }
  | { tipo: 'webSocket' }
  | { tipo: 'requests'; min: number; max: number }
  | { tipo: 'durationSeconds'; min: number; max: number }
  | { tipo: 'concurrency'; min: number; max: number }
  | { tipo: 'warmup'; min: number; max: number }

/** Valida localmente a configuração e a URL antes de abrir o fluxo SSE. */
export function problemaDoBenchmark(config: BenchmarkConfig, url: string): ProblemaBenchmark | null {
  const limpa = url.trim()
  if (!limpa) return { tipo: 'semUrl' }
  if (/^wss?:\/\//i.test(limpa)) return { tipo: 'webSocket' }
  if (
    !Number.isInteger(config.concurrency) ||
    config.concurrency < 1 ||
    config.concurrency > LIMITES_BENCHMARK.maxConcurrency
  ) {
    return { tipo: 'concurrency', min: 1, max: LIMITES_BENCHMARK.maxConcurrency }
  }
  if (
    !Number.isInteger(config.warmup) ||
    config.warmup < 0 ||
    config.warmup > LIMITES_BENCHMARK.maxWarmup
  ) {
    return { tipo: 'warmup', min: 0, max: LIMITES_BENCHMARK.maxWarmup }
  }
  if (config.mode === 'requests') {
    if (
      !Number.isInteger(config.requests) ||
      config.requests < 1 ||
      config.requests > LIMITES_BENCHMARK.maxRequests
    ) {
      return { tipo: 'requests', min: 1, max: LIMITES_BENCHMARK.maxRequests }
    }
  } else if (
    !Number.isInteger(config.durationSeconds) ||
    config.durationSeconds < 1 ||
    config.durationSeconds > LIMITES_BENCHMARK.maxDurationSeconds
  ) {
    return { tipo: 'durationSeconds', min: 1, max: LIMITES_BENCHMARK.maxDurationSeconds }
  }
  return null
}

/** Converte um evento SSE em `BenchmarkEvent` ou `null` quando desconhecido. */
export function eventoDoBenchmark(nome: string, dados: string): BenchmarkEvent | null {
  let valor: unknown
  try {
    valor = JSON.parse(dados)
  } catch {
    throw new ApiError(textos().requisicao.benchmark.eventoIlegivel, 0)
  }
  if (typeof valor !== 'object' || valor === null || Array.isArray(valor)) return null
  const obj = valor as Record<string, unknown>
  const tipo = typeof obj.type === 'string' && obj.type ? obj.type : nome
  if (!TIPOS_DO_BENCHMARK.has(tipo)) return null
  return { ...obj, type: tipo } as BenchmarkEvent
}

/** Lê os eventos de um benchmark já respondido; devolve se o `done` chegou. */
export async function lerBenchmark(
  res: Response,
  aoEvento: (evento: BenchmarkEvent) => void,
): Promise<boolean> {
  let terminou = false
  await lerEventos(res, ({ nome, dados }) => {
    const evento = eventoDoBenchmark(nome, dados)
    if (!evento) return
    if (evento.type === 'done') terminou = true
    aoEvento(evento)
  })
  return terminou
}

export interface BenchmarkHandlers {
  onEvent: (evento: BenchmarkEvent) => void
  signal?: AbortSignal
}

/** Dispara o benchmark e entrega os eventos conforme chegam pelo fluxo SSE. */
export async function runBenchmark(
  payload: BenchmarkPayload,
  handlers: BenchmarkHandlers,
): Promise<FimDoBenchmark> {
  try {
    const res = await fetchApi('/benchmark', {
      method: 'POST',
      body: JSON.stringify(payload),
      headers: { Accept: 'text/event-stream' },
      signal: handlers.signal,
    })
    await checarResposta(res)
    if (!(res.headers.get('Content-Type') ?? '').includes('text/event-stream')) {
      throw new ApiError(textos().requisicao.benchmark.semFluxo, res.status)
    }
    return (await lerBenchmark(res, handlers.onEvent)) ? 'concluida' : 'cortada'
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') return 'parada'
    throw err
  }
}

/** Gera um resumo Markdown portátil para copiar ou anexar em PRs/relatórios. */
export function formatarRelatorioBenchmark(
  target: BenchmarkTarget,
  config: BenchmarkConfig,
  snapshot: BenchmarkSnapshot,
): string {
  const l = textos().requisicao.benchmark
  const carga =
    config.mode === 'duration'
      ? `${config.durationSeconds}s · ${config.concurrency} VUs`
      : `${config.requests} reqs · ${config.concurrency} VUs`
  const taxa =
    snapshot.completed > 0
      ? ((snapshot.succeeded / snapshot.completed) * 100).toFixed(1)
      : '0.0'
  const linhas = [
    `# Benchmark: ${target.method} ${target.url}`,
    '',
    `- **${l.relatorioCarga}**: ${carga}${config.warmup > 0 ? ` (warmup: ${config.warmup})` : ''}`,
    l.relatorioConcluidas(
      snapshot.completed,
      snapshot.succeeded,
      snapshot.failed,
      snapshot.networkErrors,
      taxa,
    ),
    `- **${l.relatorioTaxa}**: ${snapshot.rps.toFixed(2)} req/s`,
    `- **${l.relatorioDuracao}**: ${(snapshot.elapsedMs / 1000).toFixed(2)} s`,
    `- **${l.relatorioLatencia}**: min ${snapshot.latency.minMs} · avg ${snapshot.latency.avgMs} · p50 ${snapshot.latency.p50Ms} · p75 ${snapshot.latency.p75Ms} · p90 ${snapshot.latency.p90Ms} · p95 ${snapshot.latency.p95Ms} · p99 ${snapshot.latency.p99Ms} · max ${snapshot.latency.maxMs}`,
  ]
  const codigos = Object.entries(snapshot.statusCodes).sort(([a], [b]) => a.localeCompare(b))
  if (codigos.length > 0) {
    linhas.push(`- **${l.relatorioStatus}**: ${codigos.map(([k, v]) => `${k}: ${v}`).join(', ')}`)
  }
  if (snapshot.topErrors.length > 0) {
    linhas.push(`- **${l.relatorioErros}**:`)
    for (const e of snapshot.topErrors) {
      linhas.push(`  - ${e.count}× ${e.message}`)
    }
  }
  return linhas.join('\n')
}
