import type { RequestModel } from './types'

export type BenchmarkMode = 'requests' | 'duration'

export interface BenchmarkConfig {
  mode: BenchmarkMode
  requests: number
  durationSeconds: number
  concurrency: number
  warmup: number
}

export interface BenchmarkPayload {
  requestId?: string
  request?: Partial<RequestModel>
  collectionId?: string
  environmentId?: string
  mode: BenchmarkMode
  requests: number
  durationSeconds: number
  concurrency: number
  warmup: number
}

export interface BenchmarkTarget {
  method: string
  url: string
}

export interface BenchmarkLatencyStats {
  minMs: number
  avgMs: number
  p50Ms: number
  p75Ms: number
  p90Ms: number
  p95Ms: number
  p99Ms: number
  maxMs: number
}

export interface BenchmarkHistogramBucket {
  fromMs: number
  toMs: number
  count: number
}

export interface BenchmarkTimelinePoint {
  second: number
  count: number
  errors: number
  avgMs: number
  p95Ms: number
}

export interface BenchmarkErrorCount {
  message: string
  count: number
}

export interface BenchmarkSnapshot {
  completed: number
  target: number
  warmupCompleted: number
  warmupTarget: number
  succeeded: number
  failed: number
  networkErrors: number
  elapsedMs: number
  durationTargetMs: number
  rps: number
  totalBytes: number
  bytesPerSec: number
  latency: BenchmarkLatencyStats
  statusCodes: Record<string, number>
  topErrors: BenchmarkErrorCount[]
  histogram: BenchmarkHistogramBucket[]
  timeline: BenchmarkTimelinePoint[]
}

export type BenchmarkEvent =
  | { type: 'start'; config: BenchmarkConfig; target: BenchmarkTarget }
  | { type: 'progress'; snapshot: BenchmarkSnapshot }
  | {
      type: 'done'
      config: BenchmarkConfig
      target: BenchmarkTarget
      snapshot: BenchmarkSnapshot
      aborted?: boolean
      error?: string
    }
