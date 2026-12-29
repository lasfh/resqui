/**
 * Os formatos de uma rodada de coleção, espelhando os tipos do servidor:
 * o corpo de `POST /api/collections/{id}/run` e os eventos que ele devolve em
 * `text/event-stream`. Os nomes são os do JSON, em inglês, como o resto de
 * `types.ts`; o que é só da tela mora em `runner-state.ts`.
 */

import type { ConsoleEntry, ResponseModel, ScriptReport, TestResult } from './types'

/** Uma requisição do plano da rodada, com as pastas até ela. */
export interface RunnerItem {
  id: string
  name: string
  method: string
  /** Só as pastas, da raiz até a requisição; vazio para uma requisição na raiz. */
  path: string[]
}

/** O resumo da resposta que todo evento `request` traz, guardada ou não. */
export interface RunnerResponseSummary {
  status: number
  statusText: string
  durationMs: number
  size: number
  /** Falha de envio — DNS, TLS, tempo limite. Não é um status de erro. */
  error?: string
  method: string
  url: string
}

/** O que `pm.execution.setNextRequest` pediu nesta requisição. */
export interface RunnerNext {
  /** Falso: ninguém pediu, a rodada segue a ordem do plano. */
  set: boolean
  /** Nulo com `set`: encerrar a iteração. */
  target: string | null
}

/** Total e falhas de uma das linhas do resumo. */
export interface RunCount {
  total: number
  failed: number
}

/** De onde veio uma falha: asserção reprovada, erro de script ou de envio. */
export type RunFailureSource = 'assertion' | 'script' | 'request'

/** Uma linha da tabela de falhas, na ordem em que aconteceram. */
export interface RunFailure {
  iteration: number
  item: { id: string; name: string }
  source: RunFailureSource
  /** O nome do `pm.test`, quando a falha é uma asserção. */
  test?: string
  message: string
}

/** Os números do fim da rodada, no molde da tabela do Newman. */
export interface RunSummary {
  iterations: RunCount
  requests: RunCount
  prerequestScripts: RunCount
  testScripts: RunCount
  assertions: RunCount & { skipped: number }
  durationMs: number
  responseAverageMs: number
  responseMinMs: number
  responseMaxMs: number
  responseSdMs: number
  bytesReceived: number
  failures: RunFailure[]
}

/** O plano já resolvido pelo servidor: é por ele que a tela mede o progresso. */
export interface RunnerStartEvent {
  type: 'start'
  collection: { id: string; name: string }
  iterations: number
  plan: RunnerItem[]
}

/** Começo de uma iteração; `iteration` conta a partir de zero. */
export interface RunnerIterationEvent {
  type: 'iteration'
  iteration: number
  iterations: number
}

/** A requisição que vai ser enviada agora. */
export interface RunnerProgressEvent {
  type: 'progress'
  iteration: number
  position: number
  item: RunnerItem
}

/** Uma requisição terminada, com o que os scripts dela relataram. */
export interface RunnerRequestEvent {
  type: 'request'
  iteration: number
  position: number
  item: RunnerItem
  response: RunnerResponseSummary
  // O servidor manda listas vazias como `null` quando não houve script: quem
  // lê trata os dois casos.
  tests: TestResult[] | null
  console: ConsoleEntry[] | null
  script?: ScriptReport
  /** O pré-script mandou não enviar (`pm.execution.skipRequest`). */
  skipped?: boolean
  next?: RunnerNext
  /** A resposta inteira, só quando a rodada pediu para guardar. */
  full?: ResponseModel
}

/**
 * O fim da rodada. `aborted` marca a rodada que parou antes do plano acabar —
 * parada por erro ou por falha, ou cancelada; `error` é o motivo que impediu a
 * rodada de seguir, quando houve um.
 */
export interface RunnerDoneEvent {
  type: 'done'
  summary: RunSummary
  aborted?: boolean
  error?: string
}

export type RunnerEvent =
  | RunnerStartEvent
  | RunnerIterationEvent
  | RunnerProgressEvent
  | RunnerRequestEvent
  | RunnerDoneEvent

/** O arquivo de dados vai embutido no corpo, como texto; quem o lê é o servidor. */
export interface RunnerData {
  format: 'csv' | 'json'
  content: string
}

/**
 * O corpo de `POST /api/collections/{id}/run`. Só estes campos: o servidor
 * recusa campos desconhecidos.
 */
export interface CollectionRunPayload {
  /** Roda só o que está dentro desta pasta. */
  folderId?: string
  /** As requisições a rodar, nesta ordem; ausente roda tudo, na ordem da tela. */
  requestIds?: string[]
  environmentId?: string
  iterations?: number
  delayMs?: number
  data?: RunnerData
  /** Para no primeiro erro de envio ou de script. */
  stopOnError?: boolean
  /** Para também na primeira asserção reprovada (o `--bail` do Newman). */
  stopOnFailure?: boolean
  /** O que os scripts mudarem em ambiente, coleção e globais fica gravado. */
  persistVariables?: boolean
  /** Cada evento `request` traz a resposta inteira em `full`. */
  saveResponses?: boolean
}
