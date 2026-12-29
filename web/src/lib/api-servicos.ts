/**
 * O cliente das rotas dos serviços em contêiner e o leitor
 * do SSE de cada serviço — o estado e o console ao vivo.
 *
 * Tudo passa pelo `fetchApi`, com o token e o idioma. O cliente MCP recebe 403
 * em todas estas rotas; a tela não é ele. Um Resqui compilado sem o gerente de
 * serviços responde 503 em todas: quem lista trata isso como "não há serviços
 * aqui" (`servicosIndisponiveis`).
 */

// Extensões escritas porque este módulo também é carregado direto pelo Node,
// nos testes, e lá elas são obrigatórias num import de valor.
import { ApiError, del, fetchApi, lerEventos, post, put, request, checarResposta } from './api.ts'
import type { MockIsolationStatus } from './ia-types.ts'
import type {
  MockService,
  ServiceEvent,
  ServiceImageResponse,
  ServiceLogLine,
  ServicePreset,
  ServiceStatus,
  ServiceStatusResponse,
  ServiceWithStatus,
} from './servicos-types.ts'

const doServico = (id: string, resto = '') => `/services/${encodeURIComponent(id)}${resto}`
const daColecao = (collectionId: string) => `/collections/${encodeURIComponent(collectionId)}/services`

/** O que `GET /api/services/images` devolve: as imagens locais, ou o motor que falta. */
export type ServiceImagesResponse = string[] | { engine: MockIsolationStatus }

/** Diz se a resposta da lista de imagens é a do motor que falta. */
export function semMotorNaLista(r: ServiceImagesResponse): r is { engine: MockIsolationStatus } {
  return !Array.isArray(r)
}

/**
 * Se o erro diz que os serviços não existem neste servidor: um Resqui
 * compilado sem o gerente (503) ou anterior aos serviços (404 na rota da
 * coleção). A tela esconde os serviços em vez de avisar falha a cada leitura.
 */
export function servicosIndisponiveis(err: unknown): boolean {
  return err instanceof ApiError && (err.status === 503 || err.status === 404 || err.status === 405)
}

export const apiServicos = {
  /** As predefinições (Node, Python, Bun, PHP, Go), com o exemplo de cada uma. */
  presets: () => request<ServicePreset[]>('/services/presets'),
  /** O que o motor sabe da imagem (presente, arquitetura, portas, comando), ou o motor que falta. */
  image: (ref: string) => request<ServiceImageResponse>(`/services/image?ref=${encodeURIComponent(ref)}`),
  /** As imagens deste computador (repo:tag), ou o motor que falta. */
  images: () => request<ServiceImagesResponse>('/services/images'),
  /** Os serviços da coleção, sem o conteúdo dos arquivos e com o valor dos segredos vazio. */
  list: (collectionId: string) => request<ServiceWithStatus[]>(daColecao(collectionId)),
  /** Cria o serviço (nasce aprovado: é a pessoa que cria pela tela). */
  create: (collectionId: string, servico: MockService) => post<ServiceWithStatus>(daColecao(collectionId), servico),
  /** O serviço inteiro: arquivos com conteúdo e segredos com valor. */
  get: (id: string) => request<ServiceWithStatus>(doServico(id)),
  /** Grava o serviço inteiro; se ele está no ar e algo que roda mudou, o servidor reinicia em segundo plano. */
  update: (id: string, servico: MockService) => put<ServiceWithStatus>(doServico(id), servico),
  /** Para o serviço, apaga as imagens construídas dele e o apaga. */
  remove: (id: string) => del(doServico(id)),
  /** Aprova o serviço importado e o liga. A resposta pode trazer o `enabled` gravado. */
  approve: (id: string) => post<ServiceStatusResponse>(doServico(id, '/approve')),
  /**
   * Liga e sobe. Com o mock da coleção desligado, liga assim mesmo (200,
   * `stopped` com o motivo `port-off`): sobe quando a porta ligar. 409 com o
   * motivo quando não pode ligar (não aprovado, coleção não confiável), e aí
   * o "ligado" não muda.
   */
  start: (id: string) => post<ServiceStatusResponse>(doServico(id, '/start')),
  /** Desliga e para o contêiner. */
  stop: (id: string) => post<ServiceStatusResponse>(doServico(id, '/stop')),
  restart: (id: string) => post<ServiceStatusResponse>(doServico(id, '/restart')),
  /** Baixa a imagem (a do `needs-image`, sem `image`); o progresso vai ao console. */
  pull: (id: string, image?: string) =>
    post<ServiceStatusResponse>(doServico(id, '/pull'), image ? { image } : {}),
  cancelPull: (id: string) => post<ServiceStatusResponse>(doServico(id, '/pull/cancel')),
}

// --- os eventos ---

/** Um texto, ou vazio. */
const texto = (v: unknown) => (typeof v === 'string' ? v : '')
/** Um número finito, ou o padrão. */
const numero = (v: unknown, padrao = 0) => (typeof v === 'number' && Number.isFinite(v) ? v : padrao)

/**
 * O estado lido de um JSON, com o que a tela usa sempre presente. Um campo de
 * tipo errado some, em vez de chegar à frase como `[object Object]`.
 */
export function statusLido(v: unknown, serviceId = ''): ServiceStatus {
  const o = v && typeof v === 'object' ? (v as Record<string, unknown>) : {}
  const status: ServiceStatus = {
    serviceId: texto(o.serviceId) || serviceId,
    // Um estado que a tela não conhece passa como texto: quem desenha tem saída para ele.
    state: (texto(o.state) || 'stopped') as ServiceStatus['state'],
    since: texto(o.since),
  }
  if (texto(o.reason)) status.reason = texto(o.reason) as ServiceStatus['reason']
  if (texto(o.detail)) status.detail = texto(o.detail)
  if (typeof o.exitCode === 'number' && Number.isFinite(o.exitCode)) status.exitCode = o.exitCode
  if (texto(o.image)) status.image = texto(o.image)
  if (o.emulated === true) status.emulated = true
  if (numero(o.readyMs) > 0) status.readyMs = numero(o.readyMs)
  if (o.engine === 'docker' || o.engine === 'podman') status.engine = o.engine
  return status
}

/** Uma linha do console lida de um JSON; null quando não é uma linha (sem `seq`). */
function linhaLida(v: unknown): ServiceLogLine | null {
  const o = v && typeof v === 'object' ? (v as Record<string, unknown>) : null
  if (!o || typeof o.seq !== 'number' || !Number.isFinite(o.seq)) return null
  const src = texto(o.src)
  return {
    seq: o.seq,
    t: texto(o.t),
    src: (src === 'stdout' || src === 'stderr' || src === 'resqui' || src === 'request' ? src : 'resqui'),
    text: texto(o.text),
  }
}

/**
 * Converte um evento do SSE num evento do serviço, pelo nome. Um nome que a
 * tela não conhece (de um servidor mais novo) e um JSON que não se lê viram
 * null: o console perde uma linha, mas não para.
 */
export function eventoDoServico(nome: string, dados: string, serviceId = ''): ServiceEvent | null {
  let valor: unknown
  try {
    valor = JSON.parse(dados)
  } catch {
    return null
  }
  if (nome === 'state') return { event: 'state', data: statusLido(valor, serviceId) }
  if (nome === 'log') {
    const linha = linhaLida(valor)
    return linha ? { event: 'log', data: linha } : null
  }
  if (nome === 'dropped') {
    const n = numero((valor as Record<string, unknown> | null)?.n)
    return n > 0 ? { event: 'dropped', data: { n } } : null
  }
  // O dado do reset não diz nada além do nome (`{}`): o que vale é o evento.
  if (nome === 'reset') return { event: 'reset', data: {} }
  return null
}

/**
 * Abre o SSE do serviço a partir de `after` (as linhas com `seq` maior) e
 * entrega cada evento até a conexão acabar. Volta normalmente quando o
 * servidor fecha (o serviço foi apagado, o Resqui saiu) e quando o `signal`
 * interrompe; uma resposta de erro sobe como `ApiError` (404: o serviço não
 * existe mais). Reconectar é de quem chama, com o `after` da última linha.
 */
export async function acompanharServico(
  serviceId: string,
  after: number,
  aoEvento: (evento: ServiceEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  try {
    const res = await fetchApi(doServico(serviceId, `/events?after=${Math.max(0, Math.trunc(after))}`), {
      headers: { Accept: 'text/event-stream' },
      signal,
    })
    await checarResposta(res)
    await lerEventos(res, ({ nome, dados }) => {
      const evento = eventoDoServico(nome, dados, serviceId)
      if (evento) aoEvento(evento)
    })
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') return
    throw err
  }
}
