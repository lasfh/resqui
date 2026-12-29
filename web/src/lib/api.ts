/**
 * O cliente da API do resqui.
 *
 * As peças de baixo — `fetchApi`, `checarResposta`, `request` e os atalhos por
 * verbo — são exportadas para que o cliente de cada área nova (rodada de
 * coleção, globais, importação, geração de código) more no seu próprio arquivo
 * `lib/api-<área>.ts`, com o token, o prefixo e o tratamento de erro daqui, em
 * vez de todo mundo editar este.
 */

import type {
  Collection,
  CurlExport,
  Environment,
  Flow,
  FlowRun,
  Folder,
  HistoryEntry,
  JarCookie,
  KeyValue,
  Mock,
  MockServer,
  MockServerSummary,
  RequestModel,
  ResponseModel,
  RunOptions,
  SSEEvent,
  TreeNode,
  UploadedFile,
  VariaveisMescladas,
  VariavelPatch,
  Workspace,
} from './types'
// A extensão vai escrita porque este módulo também é carregado direto pelo
// Node, nos testes, e lá ela é obrigatória num import de valor.
import { lerEventos } from './sse.ts'
import { idiomaAtual, textos } from '../i18n/index.ts'

export { lerEventos, type EventoSSE } from './sse.ts'

/** Erro devolvido pela API, já com a mensagem legível do backend. */
export class ApiError extends Error {
  readonly status: number

  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

/**
 * Sessão efêmera de interface mantida exclusivamente em memória privada de
 * módulo (usada no iframe cross-site do VS Code, onde cookies SameSite=Strict
 * não são enviados). Nunca fica em `window`, DOM, URL ou `storage`.
 */
let tokenDeSessaoEmMemoria = ''
const ouvintesPerdaSessao = new Set<() => void>()

export function definirTokenDeSessao(token: string): void {
  tokenDeSessaoEmMemoria = token.trim()
}

export function limparTokenDeSessao(): void {
  tokenDeSessaoEmMemoria = ''
}

export function temTokenDeSessao(): boolean {
  return tokenDeSessaoEmMemoria !== ''
}

/** Registra um callback chamado quando uma rota protegida responde 401. */
export function aoPerderSessao(ouvinte: () => void): () => void {
  ouvintesPerdaSessao.add(ouvinte)
  return () => ouvintesPerdaSessao.delete(ouvinte)
}

/**
 * Chama a API com cookie HttpOnly (navegador) ou sessão efêmera em memória
 * (VS Code), sem expor credenciais no HTML nem na URL. `path` é o caminho
 * depois de `/api`.
 */
export async function fetchApi(path: string, init?: RequestInit): Promise<Response> {
  try {
    const res = await fetch(`/api${path}`, {
      ...init,
      credentials: 'same-origin',
      headers: {
        // Num FormData quem define o Content-Type é o navegador: só ele sabe
        // o boundary que separa as partes.
        ...(init?.body instanceof FormData ? {} : { 'Content-Type': 'application/json' }),
        // Defesa CSRF em profundidade para chamadas autenticadas por cookie.
        'X-Resqui-Client': '1',
        ...(tokenDeSessaoEmMemoria ? { 'X-Resqui-Token': tokenDeSessaoEmMemoria } : {}),
        // O servidor responde os erros e avisos no idioma da interface, e não
        // no do navegador: a pessoa pode ter escolhido outro nas configurações.
        'Accept-Language': idiomaAtual(),
        ...init?.headers,
      },
    })
    if (res.status === 401 && !path.startsWith('/auth/')) {
      limparTokenDeSessao()
      for (const ouvinte of ouvintesPerdaSessao) ouvinte()
    }
    return res
  } catch (err) {
    // Desistir de um fluxo passa por aqui, e não é falha de comunicação.
    if (err instanceof DOMException && err.name === 'AbortError') throw err
    throw new ApiError(textos().nucleo.conexao.semServidor, 0)
  }
}

/**
 * Converte uma resposta de erro na mensagem legível que o backend mandou,
 * lançando `ApiError`. Numa resposta de sucesso não faz nada — nem lê o corpo,
 * que continua disponível para quem chamou.
 */
export async function checarResposta(res: Response): Promise<void> {
  if (res.status === 401) {
    throw new ApiError(textos().nucleo.conexao.acessoNegado, 401)
  }
  if (!res.ok) {
    let message = textos().nucleo.conexao.falhaNaRequisicao(res.status)
    try {
      const data = await res.json()
      if (data?.error) message = data.error
    } catch {
      // resposta sem corpo JSON; a mensagem padrão basta
    }
    throw new ApiError(message, res.status)
  }
}

/**
 * Chama a API e devolve o JSON da resposta; um 204 devolve `undefined`. O
 * formato não é conferido: `T` é a palavra de quem chama sobre o que a rota
 * responde.
 */
export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetchApi(path, init)
  await checarResposta(res)
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

/** POST com corpo JSON; sem `body`, vai sem corpo. */
export const post = <T>(path: string, body?: unknown) =>
  request<T>(path, { method: 'POST', body: body === undefined ? undefined : JSON.stringify(body) })

/** PUT com corpo JSON. */
export const put = <T>(path: string, body: unknown) =>
  request<T>(path, { method: 'PUT', body: JSON.stringify(body) })

/** PATCH com corpo JSON — as rotas que mesclam em vez de substituir. */
export const patch = <T>(path: string, body: unknown) =>
  request<T>(path, { method: 'PATCH', body: JSON.stringify(body) })

/** DELETE, que não devolve nada. */
export const del = (path: string) => request<void>(path, { method: 'DELETE' })

/**
 * Header em que o servidor conta o que fez diferente do pedido sem recusar a
 * gravação — um exemplo cortado, uma perda na exportação para o Postman. Vai
 * num header, e não no corpo, para a rota continuar devolvendo o recurso (ou o
 * arquivo) puro. Precisa casar com handler.WarningsHeader, no lado Go.
 */
export const WARNINGS_HEADER = 'X-Resqui-Warnings'

/** Um aviso do servidor, no formato de `portable.Warning`. */
export interface AvisoDoServidor {
  /** Estável entre versões, na forma "assunto.o-que-houve". */
  code: string
  path?: string
  message: string
}

/**
 * Lê os avisos do header `X-Resqui-Warnings`. Um header ausente, vazio ou que
 * não seja a lista esperada vira lista vazia: a gravação já aconteceu, e um
 * aviso ilegível não pode transformá-la em erro.
 */
export function avisosDoHeader(valor: string | null): AvisoDoServidor[] {
  if (!valor) return []
  try {
    const lista: unknown = JSON.parse(valor)
    if (!Array.isArray(lista)) return []
    return lista.flatMap((item): AvisoDoServidor[] => {
      if (!item || typeof item !== 'object') return []
      const { code, path, message } = item as Record<string, unknown>
      if (typeof message !== 'string' || !message) return []
      return [
        {
          code: typeof code === 'string' ? code : '',
          ...(typeof path === 'string' && path ? { path } : {}),
          message,
        },
      ]
    })
  } catch {
    return []
  }
}

/**
 * Como `request`, mas devolve também os avisos de `X-Resqui-Warnings` — para
 * as gravações em que o servidor pode ter aceitado menos do que recebeu.
 */
export async function requestComAvisos<T>(
  path: string,
  init?: RequestInit,
): Promise<{ dados: T; avisos: AvisoDoServidor[] }> {
  const res = await fetchApi(path, init)
  await checarResposta(res)
  const avisos = avisosDoHeader(res.headers.get(WARNINGS_HEADER))
  const dados = (res.status === 204 ? undefined : await res.json()) as T
  return { dados, avisos }
}

/**
 * A coleção sem `origin` nem `source`, para um PUT. A confiança e o vínculo
 * com o arquivo mudam só pelas rotas próprias (`trust`, `unlink`): uma cópia
 * velha da coleção, mandada inteira por quem só queria trocar uma variável,
 * não pode desfazer nem refazer essas decisões.
 */
export function semOrigem<T extends Partial<Collection>>(data: T): Omit<T, 'origin' | 'source'> {
  const { origin: _origem, source: _fonte, ...resto } = data
  return resto
}

/**
 * Executa uma requisição que pode virar fluxo.
 *
 * O servidor decide: uma resposta `text/event-stream` volta em SSE, evento a
 * evento; qualquer outra volta em JSON de uma vez, como sempre. Por isso a
 * chamada é feita aqui, e não pelo `request`, que já espera JSON — para
 * escolher pelo content-type é preciso ver a resposta antes de lê-la.
 */
async function executar(
  path: string,
  payload: RunPayload,
  fluxo?: StreamHandlers,
): Promise<ResponseModel> {
  const res = await fetchApi(path, {
    method: 'POST',
    body: JSON.stringify({ ...payload, stream: Boolean(fluxo) }),
    signal: fluxo?.signal,
  })
  await checarResposta(res)

  if (!fluxo || !(res.headers.get('Content-Type') ?? '').includes('text/event-stream')) {
    return (await res.json()) as ResponseModel
  }
  return lerFluxo(res, fluxo)
}

/** Quem acompanha um fluxo em andamento. */
export interface StreamHandlers {
  /** Chamado uma vez, com status e headers, antes do primeiro evento. */
  onStart: (response: ResponseModel) => void
  onEvent: (event: SSEEvent) => void
  /** Aborte-o para desistir do fluxo; o servidor fecha a conexão de origem. */
  signal?: AbortSignal
}

/**
 * Lê o envelope de uma execução em fluxo — `start`, `event`... e `end` — e
 * devolve a resposta final. É um uso de `lerEventos`: quem precisar de outros
 * eventos sobre o mesmo transporte chama o leitor direto.
 */
export async function lerFluxo(res: Response, fluxo: StreamHandlers): Promise<ResponseModel> {
  // Guardado do `start` para ser o resultado caso a leitura seja interrompida:
  // quem desiste de um fluxo continua com o que já viu na tela.
  const relato: { ultimo: ResponseModel | null } = { ultimo: null }

  try {
    await lerEventos(res, ({ nome, dados }) => {
      if (!dados) return
      if (nome === 'start') {
        relato.ultimo = JSON.parse(dados) as ResponseModel
        fluxo.onStart(relato.ultimo)
      } else if (nome === 'event') {
        fluxo.onEvent(JSON.parse(dados) as SSEEvent)
      } else if (nome === 'end') {
        relato.ultimo = JSON.parse(dados) as ResponseModel
      }
    })
  } catch (err) {
    // Desistir é o fim normal de um fluxo; sem nada recebido, é falha mesmo.
    if (!(err instanceof DOMException && err.name === 'AbortError') || !relato.ultimo) throw err
  }
  if (!relato.ultimo) throw new ApiError(textos().nucleo.conexao.fluxoFechadoAntes, 0)
  return relato.ultimo
}

export const api = {
  collections: {
    list: () => request<Collection[]>('/collections'),
    get: (id: string) => request<Collection>(`/collections/${id}`),
    create: (data: { name: string; description?: string }) => post<Collection>('/collections', data),
    update: (id: string, data: Partial<Collection>) =>
      put<Collection>(`/collections/${id}`, semOrigem(data)),
    remove: (id: string) => del(`/collections/${id}`),
    /**
     * Confia na coleção que um agente criou: a partir daí os scripts dela rodam
     * e as globais entram nas execuções. É decisão de quem usa a interface, e
     * por isso só ela chama esta rota (o servidor a recusa ao MCP).
     */
    trust: (id: string) => post<Collection>(`/collections/${encodeURIComponent(id)}/trust`),
    /**
     * Desvincula a coleção do arquivo de que ela é cópia sincronizada: ela
     * vira uma coleção comum, editável, que não acompanha mais o arquivo.
     * Devolve a coleção já sem `source`; numa coleção comum não muda nada.
     */
    unlink: (id: string) =>
      request<Collection>(`/collections/${encodeURIComponent(id)}/source`, { method: 'DELETE' }),
    /** Grava só as variáveis nomeadas, sem reenviar a coleção inteira. */
    patchVariables: (id: string, variables: VariavelPatch[]) =>
      patch<VariaveisMescladas>(`/collections/${encodeURIComponent(id)}/variables`, { variables }),
    tree: (id: string) => request<TreeNode[]>(`/collections/${id}/tree`),
    // Importar e exportar moram em lib/api-portable.ts, com os outros
    // formatos (ambiente, globais, cURL) e a leitura dos avisos.
  },

  folders: {
    get: (id: string) => request<Folder>(`/folders/${id}`),
    create: (collectionId: string, data: { name: string; parentId?: string | null }) =>
      post<Folder>(`/collections/${collectionId}/folders`, data),
    update: (id: string, data: Partial<Folder>) => put<Folder>(`/folders/${id}`, data),
    remove: (id: string) => del(`/folders/${id}`),
    move: (id: string, parentId: string | null, position: number) =>
      post<Folder>(`/folders/${id}/move`, { parentId, position }),
  },

  requests: {
    get: (id: string) => request<RequestModel>(`/requests/${id}`),
    create: (collectionId: string, data: Partial<RequestModel>) =>
      post<RequestModel>(`/collections/${collectionId}/requests`, data),
    update: (id: string, data: Partial<RequestModel>) => put<RequestModel>(`/requests/${id}`, data),
    /**
     * O mesmo POST e PUT de `create` e `update`, com os avisos da gravação —
     * exemplos cortados por passarem do teto. É o que o Salvar da aba usa.
     */
    createComAvisos: (collectionId: string, data: Partial<RequestModel>) =>
      requestComAvisos<RequestModel>(`/collections/${collectionId}/requests`, {
        method: 'POST',
        body: JSON.stringify(data),
      }),
    updateComAvisos: (id: string, data: Partial<RequestModel>) =>
      requestComAvisos<RequestModel>(`/requests/${id}`, {
        method: 'PUT',
        body: JSON.stringify(data),
      }),
    remove: (id: string) => del(`/requests/${id}`),
    /**
     * Copia a requisição no servidor, exemplos incluídos e com ids novos, sem
     * corpo: ler e reenviar a requisição inteira passava do teto do corpo com
     * exemplos grandes e repetia os ids dos exemplos da original.
     */
    duplicate: (id: string) => post<RequestModel>(`/requests/${id}/duplicate`),
    move: (id: string, parentId: string | null, position: number) =>
      post<RequestModel>(`/requests/${id}/move`, { parentId, position }),
    run: (id: string, payload: RunPayload, fluxo?: StreamHandlers) =>
      executar(`/requests/${id}/run`, payload, fluxo),
    // O comando sai do servidor porque é lá que moram as heranças de pasta e
    // coleção, as variáveis do ambiente e a autenticação já resolvida.
    curl: (id: string, payload: RunPayload = {}) =>
      post<CurlExport>(`/requests/${id}/curl`, payload),
  },

  environments: {
    list: (collectionId: string) =>
      request<Environment[]>(`/collections/${collectionId}/environments`),
    create: (collectionId: string, data: { name: string }) =>
      post<Environment>(`/collections/${collectionId}/environments`, data),
    update: (id: string, data: Partial<Environment>) => put<Environment>(`/environments/${id}`, data),
    remove: (id: string) => del(`/environments/${id}`),
    /** Grava só as variáveis nomeadas, sem reenviar o ambiente inteiro. */
    patchVariables: (id: string, variables: VariavelPatch[]) =>
      patch<VariaveisMescladas>(`/environments/${encodeURIComponent(id)}/variables`, {
        variables,
      }),
  },

  /** Cookies guardados pelo jar de uma coleção. */
  cookies: {
    list: (collectionId: string) => request<JarCookie[]>(`/collections/${collectionId}/cookies`),
    clear: (collectionId: string) => del(`/collections/${collectionId}/cookies`),
    remove: (collectionId: string, cookie: Pick<JarCookie, 'domain' | 'path' | 'name'>) =>
      post<void>(`/collections/${collectionId}/cookies/remove`, cookie),
  },

  history: {
    list: (limit = 100) => request<HistoryEntry[]>(`/history?limit=${limit}`),
    clear: () => del('/history'),
  },

  mocks: {
    list: (collectionId: string) => request<Mock[]>(`/collections/${collectionId}/mocks`),
    create: (collectionId: string, data: Partial<Mock>) =>
      post<Mock>(`/collections/${collectionId}/mocks`, data),
    get: (id: string) => request<Mock>(`/mocks/${id}`),
    update: (id: string, data: Partial<Mock>) => put<Mock>(`/mocks/${id}`, data),
    remove: (id: string) => del(`/mocks/${id}`),
  },

  /** Fluxos: requisições encadeadas, sempre dentro de uma coleção. */
  flows: {
    list: (collectionId: string) => request<Flow[]>(`/collections/${collectionId}/flows`),
    create: (collectionId: string, data: Partial<Flow>) =>
      post<Flow>(`/collections/${collectionId}/flows`, data),
    get: (id: string) => request<Flow>(`/flows/${id}`),
    update: (id: string, data: Partial<Flow>) => put<Flow>(`/flows/${id}`, data),
    remove: (id: string) => del(`/flows/${id}`),
    /**
     * Executa o fluxo inteiro e devolve o relato. Vai como JSON de uma vez, e
     * não em SSE: o que se acompanha aqui é a sequência de passos, e cada um
     * deles só existe depois que o anterior respondeu.
     */
    run: (id: string, payload: FlowRunPayload = {}, signal?: AbortSignal) =>
      request<FlowRun>(`/flows/${id}/run`, {
        method: 'POST',
        body: JSON.stringify(payload),
        signal,
      }),
  },

  /** O servidor que serve os mocks de uma coleção numa porta — um por coleção. */
  mockServer: {
    /** Visão geral: todas as coleções com mock configurado. */
    list: () => request<MockServerSummary[]>('/mock'),
    get: (collectionId: string) => request<MockServer>(`/collections/${collectionId}/mock`),
    /**
     * Liga, desliga, troca a porta ou grava o estado inicial dos mocks com
     * código. Campo ausente não mexe: quem grava o estado inicial manda só ele.
     */
    update: (
      collectionId: string,
      data: Partial<Pick<MockServer, 'enabled' | 'port' | 'seed' | 'proxyEnabled' | 'proxyUrl'>>,
    ) => put<MockServer>(`/collections/${collectionId}/mock`, data),
  },

  workspace: {
    get: () => request<Workspace>('/workspace'),
    save: (data: Workspace) => put<Workspace>('/workspace', data),
  },

  files: {
    get: (id: string) => request<UploadedFile>(`/files/${id}`),
    /** Sobe o arquivo escolhido e devolve a referência que o corpo guarda. */
    upload: (file: File) => {
      const form = new FormData()
      form.append('file', file)
      // Sem Content-Type explícito: o navegador precisa definir o boundary.
      return request<UploadedFile>('/files', { method: 'POST', body: form })
    },
  },

  run: (payload: RunPayload, fluxo?: StreamHandlers) => executar('/run', payload, fluxo),
}

export interface FlowRunPayload {
  environmentId?: string
  options?: RunOptions
  saveHistory?: boolean
  /** Valem como capturadas antes do primeiro passo: semeiam o fluxo. */
  variables?: KeyValue[]
  /** Encerra o fluxo neste passo, que roda como qualquer outro. */
  untilStepId?: string
  /** Rascunho que substitui a requisição salva do passo em `untilStepId`. */
  request?: Partial<RequestModel>
  /** Roda os passos sem os scripts de pré-requisição e de teste. */
  skipScripts?: boolean
}

export interface RunPayload {
  request?: Partial<RequestModel>
  collectionId?: string
  environmentId?: string
  options?: RunOptions
  saveHistory?: boolean
  /** Envia sem rodar os scripts de pré-requisição e de teste. */
  skipScripts?: boolean
}
