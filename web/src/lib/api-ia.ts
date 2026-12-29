/**
 * Cliente das rotas da IA e das rotas do mock com código: configuração, chave, modelos, teste da
 * conexão, prévia e geração de mocks em fluxo, teste do código de um mock e
 * o estado do mock.
 *
 * A interface nunca fala com um provedor de IA, nem com um que roda neste
 * computador: a página só alcança a própria origem (CSP `connect-src 'self'`), e
 * a chave mora no servidor, que a usa e nunca a devolve. Tudo aqui passa pelo
 * `fetchApi`, com o token e o idioma.
 */

// Extensões escritas porque este módulo também é carregado direto pelo Node,
// nos testes, e lá elas são obrigatórias num import de valor.
import { ApiError, fetchApi, lerEventos } from './api.ts'
import { textos } from '../i18n/index.ts'
import type { DonoNoServidor, EntradaDoChat } from './chat-de-ia'
import type {
  AIErrorBody,
  AIModelList,
  AISettingsUpdate,
  AIStatus,
  BodyGenerationRequest,
  BodyGenerationResult,
  EtapaDaGeracao,
  GeneratedService,
  MockGenerationPreview,
  MockGenerationRequest,
  MockGenerationResult,
  MockGenerationStatus,
  MockState,
  MockTryRequest,
  MockTryResult,
  ProvedorDaIA,
} from './ia-types'

/**
 * Erro de uma rota da IA, com o `kind` que o servidor mandou. A mensagem é a
 * do servidor, já no idioma do pedido; o `kind` é o que deixa a tela oferecer
 * a saída certa (configurar a credencial, tentar de novo, ajustar o pedido)
 * sem interpretar o texto.
 */
export class ErroDaIA extends ApiError {
  readonly kind: string
  /**
   * O isolamento dos trabalhadores, que o 409 de GET …/mock/state manda junto
   * com o erro: ele não depende do estado.
   */
  readonly sandbox?: string

  constructor(message: string, status: number, kind: string, sandbox?: string) {
    super(message, status)
    this.name = 'ErroDaIA'
    this.kind = kind
    this.sandbox = sandbox
  }
}

/**
 * Lê o corpo de erro `{error, kind}` das rotas da IA. Um corpo que não seja
 * esse — um 404 de servidor antigo, um proxy no meio — vira o texto genérico
 * com o status, sem `kind`.
 */
export function erroDoCorpo(status: number, corpo: unknown): ErroDaIA {
  if (status === 401) return new ErroDaIA(textos().nucleo.conexao.acessoNegado, 401, '')
  const objeto = corpo && typeof corpo === 'object' ? (corpo as Record<string, unknown>) : {}
  const mensagem =
    typeof objeto.error === 'string' && objeto.error
      ? objeto.error
      : textos().nucleo.conexao.falhaNaRequisicao(status)
  const kind = typeof objeto.kind === 'string' ? objeto.kind : ''
  const sandbox = typeof objeto.sandbox === 'string' && objeto.sandbox ? objeto.sandbox : undefined
  return new ErroDaIA(mensagem, status, kind, sandbox)
}

/** Lança `ErroDaIA` numa resposta de erro; numa de sucesso não lê nada. */
async function conferir(res: Response): Promise<void> {
  if (res.ok) return
  let corpo: unknown = null
  try {
    corpo = await res.json()
  } catch {
    // sem corpo JSON: a mensagem genérica basta
  }
  throw erroDoCorpo(res.status, corpo)
}

/** Chama uma rota da IA e devolve o JSON; erro sobe como `ErroDaIA`. */
async function chamar<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetchApi(path, init)
  await conferir(res)
  return (await res.json()) as T
}

const comCorpo = (method: string, body?: unknown): RequestInit => ({
  method,
  body: body === undefined ? undefined : JSON.stringify(body),
})

const daColecao = (collectionId: string, resto: string) =>
  `/collections/${encodeURIComponent(collectionId)}${resto}`

/** O caminho com a query dos parâmetros presentes, na ordem dada. */
function comQuery(caminho: string, parametros: [string, string | undefined][]): string {
  const query = new URLSearchParams()
  for (const [nome, valor] of parametros) if (valor) query.append(nome, valor)
  const texto = query.toString()
  return texto ? `${caminho}?${texto}` : caminho
}

/** O que `models` aceita: o provedor e se a lista é a viva. */
export interface OpcoesDaLista {
  /** Sem ele, o servidor usa o provedor ativo. */
  provider?: ProvedorDaIA
  live?: boolean
}

/**
 * Quem mostra a configuração da IA fora das Configurações (o chat e o diálogo
 * de geração): cada mudança feita por aqui — o provedor, o modelo, o esforço,
 * o endereço, a chave — os avisa, e eles releem o estado. A resposta não vai
 * no aviso: a de uma chave pode ser de um provedor que não é o ativo.
 */
const ouvintesDaConfiguracao = new Set<() => void>()

function publicarConfiguracao(status: AIStatus): AIStatus {
  for (const ouvinte of [...ouvintesDaConfiguracao]) ouvinte()
  return status
}

export const apiIA = {
  /** O provedor ativo, a credencial em uso (sem o valor), o modelo, o esforço e o resumo dos quatro. */
  get: () => chamar<AIStatus>('/ai'),
  /**
   * Troca provedor, modelo, esforço e/ou endereço; campo ausente não mexe. Com
   * `provider`, grava nele e o torna o ativo: escolher um provedor é só isso.
   */
  update: (data: AISettingsUpdate) => chamar<AIStatus>('/ai', comCorpo('PUT', data)).then(publicarConfiguracao),
  /**
   * Grava a chave de API (ou o token do LM Studio). É o único caminho por onde
   * ela entra, e nenhum a devolve: a resposta traz só o final dela, para a
   * pessoa reconhecer qual é. A tela manda sempre o provedor: com duas abas
   * abertas, o ativo de uma pode não ser o da outra, e a chave cairia no
   * provedor errado. Sem ele, o servidor entende Anthropic.
   */
  saveKey: (apiKey: string, provedor?: ProvedorDaIA) =>
    chamar<AIStatus>('/ai/key', comCorpo('PUT', provedor ? { apiKey, provider: provedor } : { apiKey })).then(
      publicarConfiguracao,
    ),
  /** Apaga a chave salva do provedor; a credencial passa a ser a próxima da ordem. */
  deleteKey: (provedor?: ProvedorDaIA) =>
    chamar<AIStatus>(comQuery('/ai/key', [['provider', provedor]]), comCorpo('DELETE')).then(publicarConfiguracao),
  /** Avisa que a configuração mudou (update, saveKey e deleteKey); devolve a função que para de avisar. */
  aoMudar: (ouvinte: () => void) => {
    ouvintesDaConfiguracao.add(ouvinte)
    return () => {
      ouvintesDaConfiguracao.delete(ouvinte)
    }
  },
  /**
   * A lista de modelos do provedor (sem ele, do ativo). Nos de nuvem, sem
   * `live` o servidor não chama ninguém: devolve a lista da conta que já
   * guardou para a credencial atual, ou a de reserva; com `live` (um clique em
   * "Listar modelos"), ele pergunta ao provedor agora. Nos locais
   * ele sempre consulta o servidor deste computador, com prazo curto. Nunca falha
   * por causa do provedor: na falha, a lista vem com o motivo.
   *
   * Aceita também o booleano de antes (`models(true)` é a lista viva do ativo).
   */
  models: (opcoes: OpcoesDaLista | boolean = {}) => {
    const { provider, live } = typeof opcoes === 'boolean' ? { provider: undefined, live: opcoes } : opcoes
    return chamar<AIModelList>(
      comQuery('/ai/models', [
        ['provider', provider],
        ['live', live ? '1' : undefined],
      ]),
    )
  },
  /** Uma chamada barata (listar modelos), sem gastar tokens de geração. Sem provedor, o ativo. */
  test: (provedor?: ProvedorDaIA) =>
    chamar<{ ok: boolean }>(comQuery('/ai/test', [['provider', provedor]]), comCorpo('POST')),

  /**
   * O que iria ao provedor, sem chamá-lo: o texto exato do bloco de contexto,
   * o tamanho, os alvos e os avisos, e para onde vai, quantos tokens pesa e se
   * cabe na janela do modelo. É o mesmo construtor do envio, no servidor.
   */
  preview: (collectionId: string, pedido: MockGenerationRequest, signal?: AbortSignal) =>
    chamar<MockGenerationPreview>(daColecao(collectionId, '/mocks/generate/preview'), {
      ...comCorpo('POST', pedido),
      signal,
    }),

  /** Gera mocks em fluxo: ver `gerarMocks`. */
  generate: (collectionId: string, pedido: MockGenerationRequest, handlers: GeracaoHandlers) =>
    gerarMocks(collectionId, pedido, handlers),

  /** Gera um rascunho de corpo de requisição a partir da spec OpenAPI/Swagger. */
  generateBody: (requestId: string, pedido: BodyGenerationRequest, signal?: AbortSignal) =>
    chamar<BodyGenerationResult>(`/requests/${encodeURIComponent(requestId)}/body/generate`, {
      ...comCorpo('POST', pedido),
      signal,
    }),
}

// --- o histórico do chat com a IA ---

/** O caminho do histórico de um serviço ou de um mock salvo. */
function caminhoDoChat(dono: DonoNoServidor): string {
  const base = dono.tipo === 'servico' ? '/services/' : '/mocks/'
  return `${base}${encodeURIComponent(dono.id)}/ai-chat`
}

/**
 * As entradas como a tela as lê: só as que têm id, data, pedido e um estado
 * conhecido; cada campo opcional só quando tem o tipo certo. Um servidor mais
 * novo, com campos a mais, não quebra a tela; uma entrada torta some, em vez
 * de quebrar a conversa inteira.
 */
export function entradasLidas(corpo: unknown): EntradaDoChat[] {
  const lista = corpo && typeof corpo === 'object' ? (corpo as { entries?: unknown }).entries : null
  if (!Array.isArray(lista)) return []
  const texto = (v: unknown) => (typeof v === 'string' ? v : undefined)
  const saida: EntradaDoChat[] = []
  for (const item of lista) {
    if (!item || typeof item !== 'object') continue
    const o = item as Record<string, unknown>
    const status = o.status
    if (typeof o.id !== 'string' || !o.id || typeof o.at !== 'string' || typeof o.prompt !== 'string') continue
    if (status !== 'ok' && status !== 'error' && status !== 'cancelled') continue
    const e: EntradaDoChat = { id: o.id, at: o.at, prompt: o.prompt, status }
    for (const campo of ['notes', 'error', 'provider', 'model'] as const) {
      const v = texto(o[campo])
      if (v) e[campo] = v
    }
    if (Array.isArray(o.warnings)) {
      const avisos = o.warnings.filter((w): w is string => typeof w === 'string')
      if (avisos.length > 0) e.warnings = avisos
    }
    if (Array.isArray(o.changes)) {
      const mudancas = o.changes.flatMap((m) => {
        if (!m || typeof m !== 'object') return []
        const { path, kind } = m as Record<string, unknown>
        if (typeof path !== 'string' || (kind !== 'new' && kind !== 'changed' && kind !== 'removed')) return []
        return [{ path, kind } as const]
      })
      if (mudancas.length > 0) e.changes = mudancas
    }
    for (const campo of ['durationMs', 'targets'] as const) {
      const v = o[campo]
      if (typeof v === 'number' && Number.isFinite(v) && v > 0) e[campo] = v
    }
    for (const campo of ['applied', 'discarded', 'console', 'fresh'] as const) if (o[campo] === true) e[campo] = true
    saida.push(e)
  }
  return saida
}

/**
 * As rotas do histórico do chat com a IA de um serviço ou de um mock: ler,
 * gravar a lista inteira e apagar. Erros sobem como `ErroDaIA` (o 403 do
 * cliente MCP, o 404 de quem não existe mais), com a mensagem do servidor.
 */
export const apiChatDeIA = {
  ler: async (dono: DonoNoServidor) => entradasLidas(await chamar<unknown>(caminhoDoChat(dono))),
  gravar: async (dono: DonoNoServidor, entradas: EntradaDoChat[]) =>
    entradasLidas(await chamar<unknown>(caminhoDoChat(dono), comCorpo('PUT', { entries: entradas }))),
  /** 204 sem corpo: só confere o status. */
  apagar: async (dono: DonoNoServidor) => {
    const res = await fetchApi(caminhoDoChat(dono), comCorpo('DELETE'))
    await conferir(res)
  },
}

export const apiMockCodigo = {
  /**
   * Roda o código de um mock uma vez, num trabalhador avulso, sem ligar o
   * mock e sem tocar no estado do que está no ar. Responde 200 dê o código certo ou
   * não: o que falhou nele vem em `error`.
   */
  try: (collectionId: string, pedido: MockTryRequest, signal?: AbortSignal) =>
    chamar<MockTryResult>(daColecao(collectionId, '/mocks/try'), {
      ...comCorpo('POST', pedido),
      signal,
    }),
  /** O estado do mock no ar; com ele desligado, o estado inicial. */
  state: (collectionId: string) => chamar<MockState>(daColecao(collectionId, '/mock/state')),
  /** Volta o estado do mock no ar ao estado inicial. */
  resetState: (collectionId: string) =>
    chamar<MockState>(daColecao(collectionId, '/mock/state/reset'), comCorpo('POST')),
}

// --- geração em fluxo ---

/** Um evento da geração, já lido. */
export type EventoDaGeracao =
  | { tipo: 'status'; status: MockGenerationStatus }
  | { tipo: 'result'; resultado: MockGenerationResult }
  | { tipo: 'error'; erro: AIErrorBody }

/**
 * Converte um evento do fluxo num evento da geração, pelo nome do evento SSE.
 * Devolve `null` para o que não é da geração (um evento futuro): ignorar é o
 * que deixa o servidor crescer sem quebrar a tela. Um JSON que não se lê é
 * erro: seria um resultado perdido sem ninguém saber.
 */
export function eventoDaGeracao(nome: string, dados: string): EventoDaGeracao | null {
  if (nome !== 'status' && nome !== 'result' && nome !== 'error') return null
  let valor: unknown
  try {
    valor = JSON.parse(dados)
  } catch {
    throw new ApiError(textos().ia.geracao.eventoIlegivel, 0)
  }
  if (!valor || typeof valor !== 'object' || Array.isArray(valor)) {
    throw new ApiError(textos().ia.geracao.eventoIlegivel, 0)
  }
  const objeto = valor as Record<string, unknown>
  if (nome === 'status') {
    const stage = objeto.stage
    // Uma etapa que esta tela não conhece (de um servidor mais novo) é a de envio.
    const etapa: EtapaDaGeracao =
      stage === 'waiting' || stage === 'thinking' || stage === 'writing' ? stage : 'sending'
    const chars = typeof objeto.chars === 'number' && objeto.chars > 0 ? objeto.chars : 0
    return { tipo: 'status', status: { stage: etapa, chars } }
  }
  if (nome === 'error') {
    return {
      tipo: 'error',
      erro: {
        error: typeof objeto.error === 'string' ? objeto.error : '',
        kind: typeof objeto.kind === 'string' ? objeto.kind : '',
      },
    }
  }
  return { tipo: 'result', resultado: resultadoLido(objeto) }
}

/**
 * O resultado com toda lista presente e todo número como número: a tela não
 * precisa se proteger de um campo ausente em cada lugar que o lê. Texto do
 * modelo continua texto — quem desenha o mostra como texto, nunca como HTML.
 */
function resultadoLido(o: Record<string, unknown>): MockGenerationResult {
  const texto = (v: unknown) => (typeof v === 'string' ? v : '')
  const numero = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0)
  const uso = (o.usage && typeof o.usage === 'object' ? o.usage : {}) as Record<string, unknown>
  const mocks = Array.isArray(o.mocks) ? o.mocks : []
  // Copiado à parte só quando presente para não alterar a forma do rascunho de mocks.
  const servico = servicoLido(o.service)
  return {
    ...(servico ? { service: servico } : {}),
    mocks: mocks
      .filter((m): m is Record<string, unknown> => !!m && typeof m === 'object')
      .map((m) => {
        const e = m.error && typeof m.error === 'object' ? (m.error as Record<string, unknown>) : null
        return {
          target: texto(m.target),
          method: texto(m.method),
          path: texto(m.path),
          name: texto(m.name),
          code: texto(m.code),
          replaces: texto(m.replaces),
          error: e
            ? { message: texto(e.message), line: numero(e.line), column: numero(e.column) }
            : null,
        }
      }),
    state: texto(o.state),
    notes: texto(o.notes),
    warnings: Array.isArray(o.warnings) ? o.warnings.filter((w): w is string => typeof w === 'string') : [],
    output: texto(o.output),
    model: texto(o.model),
    usage: {
      inputTokens: numero(uso.inputTokens),
      outputTokens: numero(uso.outputTokens),
      cacheReadTokens: numero(uso.cacheReadTokens),
      cacheCreationTokens: numero(uso.cacheCreationTokens),
    },
    durationMs: numero(o.durationMs),
  }
}

/**
 * O serviço do resultado, com toda lista presente e só texto onde se espera
 * texto; null quando não veio (a geração de mocks). Um arquivo sem caminho
 * não se aproveita: não haveria onde gravá-lo.
 */
function servicoLido(v: unknown): GeneratedService | null {
  if (!v || typeof v !== 'object' || Array.isArray(v)) return null
  const s = v as Record<string, unknown>
  const texto = (x: unknown) => (typeof x === 'string' ? x : '')
  const files = (Array.isArray(s.files) ? s.files : [])
    .filter((f): f is Record<string, unknown> => !!f && typeof f === 'object')
    .map((f) => ({ path: texto(f.path), content: texto(f.content) }))
    .filter((f) => f.path !== '')
  return {
    serviceId: texto(s.serviceId),
    preset: texto(s.preset),
    name: texto(s.name),
    files,
    remove: Array.isArray(s.remove) ? s.remove.filter((r): r is string => typeof r === 'string' && r !== '') : [],
  }
}

/** Como a geração terminou. */
export type FimDaGeracao =
  | { tipo: 'resultado'; resultado: MockGenerationResult }
  | { tipo: 'erro'; mensagem: string; kind: string }
  /** Você cancelou: a conexão fechou, e o servidor parou de gerar. */
  | { tipo: 'cancelada' }
  /** A conexão acabou sem resultado nem erro — o servidor caiu, ou a rede. */
  | { tipo: 'cortada' }

/** Quem acompanha uma geração em andamento. */
export interface GeracaoHandlers {
  onStatus: (status: MockGenerationStatus) => void
  /** Aborte-o para cancelar: a conexão fecha, e é isso que para a geração no servidor. */
  signal?: AbortSignal
}

/**
 * Lê os eventos de uma geração já respondida e diz como ela terminou. O
 * primeiro `result` ou `error` encerra: o que vier depois não muda o que a
 * pessoa já está vendo.
 */
export async function lerGeracao(res: Response, handlers: GeracaoHandlers): Promise<FimDaGeracao> {
  let fim: FimDaGeracao | null = null
  try {
    await lerEventos(res, ({ nome, dados }) => {
      if (fim) return
      const evento = eventoDaGeracao(nome, dados)
      if (!evento) return
      if (evento.tipo === 'status') handlers.onStatus(evento.status)
      else if (evento.tipo === 'result') fim = { tipo: 'resultado', resultado: evento.resultado }
      else fim = { tipo: 'erro', mensagem: evento.erro.error, kind: evento.erro.kind }
    })
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') return fim ?? { tipo: 'cancelada' }
    throw err
  }
  return fim ?? { tipo: 'cortada' }
}

/**
 * Pede a geração. O que se descobre antes de começar (corpo recusado, sem
 * credencial, gerações demais, cliente MCP) volta como JSON e sobe como
 * `ErroDaIA`; depois de aberto o fluxo, o fim vem num evento. Cancelar nunca
 * é erro: devolve `{tipo: 'cancelada'}`.
 */
export async function gerarMocks(
  collectionId: string,
  pedido: MockGenerationRequest,
  handlers: GeracaoHandlers,
): Promise<FimDaGeracao> {
  try {
    const res = await fetchApi(daColecao(collectionId, '/mocks/generate'), {
      ...comCorpo('POST', pedido),
      headers: { Accept: 'text/event-stream' },
      signal: handlers.signal,
    })
    await conferir(res)
    if (!(res.headers.get('Content-Type') ?? '').includes('text/event-stream')) {
      throw new ErroDaIA(textos().ia.geracao.semFluxo, res.status, '')
    }
    return await lerGeracao(res, handlers)
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') return { tipo: 'cancelada' }
    throw err
  }
}
