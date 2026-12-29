/**
 * Espelho dos tipos dos serviços em contêiner: o
 * servidor de verdade da pessoa, numa linguagem qualquer, que o Resqui roda
 * num contêiner atrás da porta do mock da coleção. Os nomes e os valores
 * precisam casar com internal/domain/service e com as rotas de
 * internal/adapter/inbound/http/routes/service.go; um valor que a tela não conhece
 * chega como texto, e quem desenha o estado tem de ter uma saída para ele.
 */
import type { MockIsolationStatus, MotivoDoIsolamento, MotorDeConteiner } from './ia-types.ts'

/**
 * Como a imagem do serviço sai: de uma predefinição (com as dependências
 * instaladas numa construção quando há manifesto), de uma imagem pronta do
 * computador ou do Dockerfile entre os arquivos do serviço.
 */
export type ServiceMode = 'preset' | 'image' | 'dockerfile'
export const SERVICE_MODES: readonly ServiceMode[] = ['preset', 'image', 'dockerfile']

/** As predefinições que o servidor conhece (service.ServicePreset*). */
export type ServicePresetId = 'node' | 'python' | 'bun' | 'php' | 'go'

/**
 * Quem responde o CORS: `resqui` (padrão) responde o preflight e troca os
 * `Access-Control-*` do serviço pelos do Resqui; `service` deixa tudo com o
 * servidor da pessoa — é o caso de `credentials: 'include'`.
 */
export type ServiceCORS = 'resqui' | 'service'
export const SERVICE_CORS: readonly ServiceCORS[] = ['resqui', 'service']

/**
 * A rede da construção: `auto` (o padrão) decide pelo
 * que há a instalar — internet no Dockerfile próprio e na predefinição com
 * um manifesto entre os arquivos (service.MockService.BuildNeedsInternet) —;
 * `internet` e `none` são a escolha escrita da pessoa. Guardar a decisão da
 * criação congelava o serviço que nascia sem manifesto sem internet para
 * sempre, e o package.json acrescentado depois falhava no npm install.
 */
export type ServiceBuildNetwork = 'auto' | 'none' | 'internet'
export const SERVICE_BUILD_NETWORKS: readonly ServiceBuildNetwork[] = ['auto', 'internet', 'none']

/** Uma variável de ambiente do serviço. `secret` sai da exportação sem o valor. */
export interface ServiceEnv {
  name: string
  value: string
  secret?: boolean
}

/**
 * Um arquivo do serviço, em texto UTF-8. Nas listagens (`GET
 * /api/collections/{id}/services`) vem sem `content` e com `size`.
 */
export interface ServiceFile {
  /** Caminho relativo, com `/`, dentro da pasta de trabalho. */
  path: string
  content: string
  /** 0777 em vez de 0666 dentro do contêiner (0755 em vez de 0644 no contexto de um Dockerfile). */
  executable?: boolean
  /** Bytes do conteúdo; só nas listagens sem conteúdo. */
  size?: number
}

/** O serviço como o servidor o guarda (service.MockService). */
export interface MockService {
  id: string
  collectionId: string
  /** 1–48, `^[a-z0-9][a-z0-9-]*$`, único na coleção; é o que vai no `X-Resqui-Mock`. */
  name: string
  enabled: boolean
  /** Só a tela põe verdadeiro (criar, aprovar); nunca exportado. */
  approved: boolean
  position: number
  mode: ServiceMode
  /** Só no modo `preset`. */
  preset?: ServicePresetId
  /** A referência da imagem; no `preset`, a base (editável: outra versão). */
  image: string
  /** Modo `dockerfile`: o caminho dentro de `files`; padrão `Dockerfile`. */
  dockerfile?: string
  /** Comando de instalação das dependências; ausente é o da predefinição. */
  install?: string[]
  /** Ausente é o da predefinição ou o CMD da imagem. */
  command?: string[]
  /** `command[0]` vai como entrypoint. */
  overrideEntrypoint?: boolean
  /** A porta DENTRO do contêiner (a da variável PORT). */
  port: number
  /** `/` ou `/seg[/seg]`; o mais longo vence. */
  pathPrefix: string
  stripPrefix?: boolean
  cors: ServiceCORS
  /** Absoluta; padrão `/app`. */
  workdir: string
  env?: ServiceEnv[]
  buildNetwork: ServiceBuildNetwork
  /** Vazio é o automático; senão `uid` ou `uid:gid`. */
  user?: string
  memoryMiB: number
  cpus: number
  readyTimeoutSec: number
  files?: ServiceFile[]
  /**
   * As requisições marcadas como alvos na última geração com IA gravada neste
   * serviço: a revisão seguinte as marca de novo. Não é editável na aba, não
   * muda o que roda e não vai na exportação. No PUT, ausente mantém o que o
   * servidor tem.
   */
  aiTargets?: string[]
  createdAt: string
  updatedAt: string
}

/** Tetos do serviço, os mesmos do servidor (service.MaxService*). */
export const MAX_SERVICES_PER_COLLECTION = 4
export const MAX_SERVICE_FILES = 500
export const MAX_SERVICE_FILE_BYTES = 1 << 20
export const MAX_SERVICE_BYTES = 8 << 20
export const MAX_SERVICE_ENV = 64
export const MAX_SERVICE_ENV_VALUE_BYTES = 8 << 10
export const MAX_SERVICE_ARGS = 64

/** Os estados de um serviço (service.ServiceState*), só em memória no servidor. */
export type ServiceState =
  | 'stopped'
  | 'sleeping'
  | 'needs-approval'
  | 'untrusted'
  | 'no-engine'
  | 'needs-image'
  | 'pulling'
  | 'building'
  | 'starting'
  | 'ready'
  | 'exited'
  | 'failed'
  | 'limit'
export const SERVICE_STATES: readonly ServiceState[] = [
  'stopped',
  'sleeping',
  'needs-approval',
  'untrusted',
  'no-engine',
  'needs-image',
  'pulling',
  'building',
  'starting',
  'ready',
  'exited',
  'failed',
  'limit',
]

/** Por que o serviço está no estado em que está (service.ServiceReason*). */
export type ServiceReasonCode =
  | 'exit'
  | 'memory'
  | 'not-listening'
  | 'engine-refused'
  | 'build'
  | 'no-buildx'
  | 'pull-auth'
  | 'pull-limit'
  | 'pull-not-found'
  | 'pull'
  /**
   * No `stopped`: o serviço está ligado, mas o mock da coleção está
   * desligado — sobe quando a porta ligar. O `stopped` sem motivo é o
   * desligado pela pessoa.
   */
  | 'port-off'

/** No estado `no-engine`, o motivo é o do isolamento (MotivoDoIsolamento). */
export type ServiceReason = ServiceReasonCode | MotivoDoIsolamento

/** O estado de um serviço agora (service.ServiceStatus). */
export interface ServiceStatus {
  serviceId: string
  state: ServiceState
  reason?: ServiceReason
  /** Dado cru e limpo, até 200 caracteres. */
  detail?: string
  exitCode?: number
  /** A imagem que falta, no `needs-image`. */
  image?: string
  /** A imagem é de outra arquitetura e roda emulada. */
  emulated?: boolean
  /** Da ordem de subir até pronto, em milissegundos. */
  readyMs?: number
  engine?: MotorDeConteiner
  since: string
}

/** De onde veio uma linha do console. */
export type ServiceLogSource = 'stdout' | 'stderr' | 'resqui' | 'request'

/** Uma linha do console do serviço (service.ServiceLogLine). */
export interface ServiceLogLine {
  /** Monótono por serviço; é o `after` de quem reconecta. */
  seq: number
  t: string
  src: ServiceLogSource
  text: string
}

/** Uma predefinição, com o exemplo que nasce com ela (service.ServicePreset). */
export interface ServicePreset {
  id: ServicePresetId
  name: string
  image: string
  /** Tamanho aproximado da imagem comprimida, para o botão de baixar. */
  imageSizeMB: number
  command?: string[]
  port: number
  env?: ServiceEnv[]
  memoryMiB: number
  /** Arquivos que, presentes, pedem a construção das dependências. */
  manifests?: string[]
  install?: string[]
  files?: ServiceFile[]
  readyTimeoutSec: number
}

/** O que `docker image inspect` disse de uma imagem (service.ServiceImageInfo). */
export interface ServiceImageInfo {
  present: boolean
  id?: string
  os?: string
  arch?: string
  emulated?: boolean
  entrypoint?: string[]
  cmd?: string[]
  exposedPorts?: number[]
  user?: string
  workdir?: string
  size?: number
}

// --- Respostas das rotas ---

/**
 * Um serviço com o estado: resposta de `GET /api/services/{id}`, do POST que
 * cria e do PUT; cada item de `GET /api/collections/{id}/services` (aí sem o
 * conteúdo dos arquivos e com o valor dos segredos vazio).
 */
export interface ServiceWithStatus {
  service: MockService
  status: ServiceStatus
}

/**
 * Resposta das ações (`approve`, `start`, `stop`, `restart`, `pull`,
 * `pull/cancel`). `enabled` é o "ligado" que ficou gravado, quando o servidor
 * o manda; sem ele, a tela relê o serviço — o interruptor mostra sempre o do
 * servidor, nunca o que a tela supôs.
 */
export interface ServiceStatusResponse {
  status: ServiceStatus
  enabled?: boolean
}

/** Corpo do 409 de `start`/`stop`/`restart`: o motivo e o estado que impediu. */
export interface ServiceActionConflict {
  error: string
  state: ServiceState
}

/** Corpo de `POST /api/services/{id}/pull`; sem `image`, a que o `needs-image` pede. */
export interface ServicePullRequest {
  image?: string
}

/** Resposta de `GET /api/services/image?ref=`: a imagem, ou o motor que falta. */
export type ServiceImageResponse = ServiceImageInfo | { engine: MockIsolationStatus }

/** Diz se a resposta de `GET /api/services/image` é a do motor que falta. */
export function semMotorParaImagem(r: ServiceImageResponse): r is { engine: MockIsolationStatus } {
  return 'engine' in r
}

/** O resumo de cada serviço no `GET /api/collections/{id}/mock` (mockPayload). */
export interface MockServiceSummary {
  id: string
  name: string
  pathPrefix: string
  status: ServiceStatus
}

/**
 * Os eventos do SSE `GET /api/services/{id}/events?after=<seq>`: `state`
 * primeiro, depois as linhas guardadas com `seq > after`, depois ao vivo;
 * `dropped` quando o anel descartou linhas que o cliente não viu (ou quando
 * a ligação lenta pulou linhas); `reset` logo depois do `state` quando o
 * `after` é de antes de o Resqui reiniciar (maior que o último `seq` desta
 * sessão): o anel recomeçou do 1, e o que a tela guardou não vale mais.
 */
export type ServiceEvent =
  | { event: 'state'; data: ServiceStatus }
  | { event: 'log'; data: ServiceLogLine }
  | { event: 'dropped'; data: { n: number } }
  | { event: 'reset'; data: Record<string, never> }

/**
 * O corpo de um erro que a porta do mock dá em nome do serviço (503 enquanto
 * sobe, 502/504 quando ele não aceita a conexão): `estado` só vem quando o
 * serviço não está pronto.
 */
export interface ServicePortError {
  error: string
  service?: string
  estado?: ServiceState
  origem: 'resqui/mock'
}

// --- Aba ---

/**
 * Os campos de uma aba de serviço na bancada (workspace.OpenTab com
 * `kind: 'service'`): `serviceId` é o do serviço salvo, e `service` o
 * rascunho, só quando há edição — sem `dirty`, a aba reabre com a versão do
 * servidor.
 */
export interface ServiceTabFields {
  kind: 'service'
  serviceId?: string
  service?: MockService
}
