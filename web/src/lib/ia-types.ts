/**
 * O que a API fala sobre a integração com os provedores de IA e sobre os mocks
 * com código.
 * Espelha internal/domain/ai campo a campo: o servidor recusa campo
 * desconhecido, então o que vai num corpo é só o que está aqui. Os campos que
 * vieram com os provedores são opcionais onde a tela precisa aguentar quem
 * não os manda (um servidor antigo, um objeto montado à mão nos testes).
 */

import type { Body, SSEEvent, WSClose, WSMessage } from './types'

/**
 * Os provedores de IA, na ordem em que a tela os mostra (a mesma do servidor).
 * O valor vai no banco e na API: nunca muda de nome.
 */
export type ProvedorDaIA = 'anthropic' | 'openai' | 'gemini' | 'lmstudio' | 'ollama'

export const PROVEDORES: readonly ProvedorDaIA[] = ['anthropic', 'openai', 'gemini', 'lmstudio', 'ollama']

/** Os que rodam neste computador: sem chave obrigatória, sem custo por token. */
export const PROVEDORES_LOCAIS: readonly ProvedorDaIA[] = ['lmstudio', 'ollama']

/**
 * Para onde as chamadas vão, decidido no servidor. A tela nunca o deduz do
 * endereço: só o servidor sabe se um modelo do Ollama roda na nuvem, ou se um
 * nome resolve para fora do computador.
 */
export type DestinoDaIA = 'this-machine' | 'internet'

/**
 * Se o pedido cabe na janela de contexto do modelo: `tight` cabe com pouca
 * folga para a resposta, `too-big` não cabe nem na conta otimista, `unknown` é
 * a janela que o servidor não conhece.
 */
export type CabeNaJanela = 'ok' | 'tight' | 'too-big' | 'unknown'

/**
 * De onde vem a credencial em uso, na ordem em que o servidor a procura.
 * `not-needed` é o provedor local sem token: não é "sem credencial", e não
 * desliga nada.
 */
export type FonteDaCredencial = 'saved' | 'env-api-key' | 'env-auth-token' | 'profile' | 'not-needed' | 'none'

/** A ordem de procura, para a tela explicá-la sem repetir a lista à mão. */
export const ORDEM_DAS_CREDENCIAIS: readonly FonteDaCredencial[] = [
  'saved',
  'env-api-key',
  'env-auth-token',
  'profile',
]

/** A credencial que valeria agora, sem o valor dela. */
export interface AICredential {
  source: FonteDaCredencial
  /** O final da chave salva ("…abcd"); só com `saved`. */
  hint?: string
  /** O perfil do `ant auth login`; só com `profile`. */
  profile?: string
  /** Por que não há credencial, já no idioma do pedido; só com `none`. */
  detail?: string
  /**
   * A variável de ambiente de onde a credencial veio (OPENAI_API_KEY,
   * ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN); só com as fontes `env-*`. Sem
   * ela (um servidor antigo), a tela usa o nome da Anthropic.
   */
  variable?: string
}

/** O provedor de um status; ausente é a Anthropic, a de quem nunca escolheu. */
export function provedorDe(status: Pick<AIStatus, 'provider'> | null | undefined): ProvedorDaIA {
  const p = status?.provider
  return p && PROVEDORES.includes(p) ? p : 'anthropic'
}

/** Se o provedor do status roda neste computador. */
export function ehLocal(status: Pick<AIStatus, 'provider' | 'local'> | null | undefined): boolean {
  if (typeof status?.local === 'boolean') return status.local
  return PROVEDORES_LOCAIS.includes(provedorDe(status))
}

/** Os esforços aceitos; o padrão é `medium`. */
export type EsforcoDaIA = 'low' | 'medium' | 'high'

export const ESFORCOS: readonly EsforcoDaIA[] = ['low', 'medium', 'high']

/**
 * Um provedor no resumo de GET /api/ai (`providers`): o que o seletor precisa
 * para mostrar o estado de cada um sem trocar o ativo.
 */
export interface AIProviderStatus {
  id: ProvedorDaIA
  model: string
  /** Vazio nos locais, que não têm esforço. */
  effort: EsforcoDaIA | ''
  /** O endereço gravado; só nos locais. */
  baseURL?: string
  /** O que a tela mostra como destino: "api.openai.com", "http://127.0.0.1:11434". */
  endpoint?: string
  destination?: DestinoDaIA
  effortSupported?: boolean
  local?: boolean
  testEndpoint?: boolean
  /** O provedor aceita chave (ou token) salva: Anthropic, OpenAI, Gemini e LM Studio. */
  keyAllowed?: boolean
  /** Sem chave não há geração: Anthropic, OpenAI e Gemini. */
  keyRequired?: boolean
  credential: AICredential
}

/**
 * Resposta de GET /api/ai e de toda rota que muda a configuração. Os campos
 * de hoje descrevem o provedor ATIVO.
 */
export interface AIStatus {
  /** O provedor ativo; ausente (servidor antigo, testes) é a Anthropic. */
  provider?: ProvedorDaIA
  credential: AICredential
  model: string
  /** Vazio nos locais, que não têm esforço. */
  effort: EsforcoDaIA | ''
  /**
   * As chamadas vão para um servidor de teste (RESQUI_ANTHROPIC_BASE_URL,
   * RESQUI_OPENAI_BASE_URL ou RESQUI_GEMINI_BASE_URL), e não para o provedor:
   * a tela avisa, porque quem testa e quem usa não podem confundir um com o outro.
   */
  testEndpoint: boolean
  /** O endereço gravado do provedor local, já normalizado. */
  baseURL?: string
  /** O destino que a tela mostra. */
  endpoint?: string
  destination?: DestinoDaIA
  /** Falso nos locais: o seletor de esforço fica desligado, com "Padrão do modelo". */
  effortSupported?: boolean
  local?: boolean
  /** Todos os provedores, sempre na ordem de PROVEDORES. */
  providers?: AIProviderStatus[]
  /** Só na resposta do PUT que trocou o endereço do LM Studio: o token salvo foi apagado junto. */
  tokenRemoved?: boolean
}

/**
 * Corpo de PUT /api/ai: campo ausente não mexe. Com `provider`, os outros
 * campos valem para aquele provedor, e ele passa a ser o ativo; sem ele, para
 * o ativo.
 */
export interface AISettingsUpdate {
  provider?: ProvedorDaIA
  model?: string
  effort?: EsforcoDaIA
  /** Só nos locais. */
  baseURL?: string
}

export interface AIModel {
  id: string
  name: string
  /** A janela de contexto que o provedor informou, em tokens. */
  contextLength?: number
  /** LM Studio: o modelo está carregado agora. */
  loaded?: boolean
  /** Tamanho e quantização, em texto curto ("8B · Q4_K_M"). */
  detail?: string
  /**
   * Por que o modelo não pode ser escolhido, já no idioma do pedido (um modelo
   * da nuvem do Ollama). Ausente: pode.
   */
  unavailable?: string
}

/** Resposta de GET /api/ai/models. */
export interface AIModelList {
  /** De que provedor é a lista. */
  provider?: ProvedorDaIA
  models: AIModel[]
  /**
   * A lista veio do provedor agora; falso é a lista de reserva. Num provedor
   * local, falso é o servidor que não respondeu.
   */
  live: boolean
  /** Por que a lista não é a viva, no idioma do pedido. */
  detail?: string
}

/** Os tipos de erro da IA (o campo `kind` dos erros das rotas e do evento `error`). */
export type TipoDeErroDaIA =
  | 'no-credential'
  | 'auth'
  | 'permission'
  | 'billing'
  | 'model'
  | 'rate'
  | 'overloaded'
  | 'network'
  | 'refusal'
  | 'truncated'
  | 'upstream'
  | 'busy'
  /** O pedido não cabe na janela de contexto do modelo (422). */
  | 'context'
  /** A configuração mudou entre o que a tela mostrou e o envio (409): relê e confirma. */
  | 'changed'

/** O corpo de erro das rotas da IA e do evento `error` da geração. */
export interface AIErrorBody {
  error: string
  kind: string
}

// --- geração de mocks ---

/** Tetos do pedido de geração, os mesmos de internal/domain/ai. */
export const MAX_ALVOS_DA_GERACAO = 20
export const MAX_TURNOS_DA_GERACAO = 6
export const MAX_BYTES_DO_PEDIDO = 8 << 10

/** Um turno anterior da conversa: o pedido e o texto JSON que o modelo devolveu. */
export interface MockGenerationTurn {
  prompt: string
  output: string
}

/** Corpo da prévia e da geração. */
export interface MockGenerationRequest {
  prompt: string
  requestIds: string[]
  mockIds: string[]
  /** O corpo dos exemplos salvos e, com `includeLastResponses`, o das últimas respostas recebidas. */
  includeExampleBodies: boolean
  includeRequestBodies: boolean
  /**
   * Para o alvo sem exemplo salvo, as últimas respostas recebidas, do
   * histórico (a mais recente de cada status, até 3): só status, Content-Type
   * e o corpo limpo e cortado. Falso ou ausente, nada do histórico vai — é o
   * que um servidor antigo e um corpo montado à mão entendem.
   */
  includeLastResponses: boolean
  language: string
  turns: MockGenerationTurn[]
  /**
   * O provedor e o modelo que a tela mostrou. Diferentes da configuração do
   * servidor, ele responde 409 `changed`: o contexto nunca vai a um destino
   * que a pessoa não viu.
   */
  provider?: ProvedorDaIA
  model?: string
  /**
   * Presente, a geração devolve os arquivos de um serviço em contêiner (um
   * servidor de verdade, no modo preset) em vez de mocks com código. Ausente
   * é a geração de mocks de sempre — e é o que um servidor antigo entende.
   */
  service?: ServiceGeneration
}

/**
 * Turnos que a tela manda no destino serviço: cada saída é um servidor
 * inteiro, e depois de criado os arquivos atuais já vão no contexto. Os dois
 * mais recentes bastam para "o que eu pedi e o que você fez".
 */
export const MAX_TURNOS_DO_SERVICO = 2
/** As últimas linhas do console que a tela manda, e o teto em bytes delas (o servidor corta em 32 KiB). */
export const MAX_LINHAS_DO_CONSOLE_DA_GERACAO = 200
export const MAX_BYTES_DO_CONSOLE_DA_GERACAO = 16 << 10

/** O pedido de um serviço (ai.ServiceGeneration). */
export interface ServiceGeneration {
  /** O serviço desta coleção a rever; ausente é um serviço novo. */
  serviceId?: string
  /** A linguagem de um serviço novo (o id da predefinição); vazia deixa o modelo escolher. */
  preset?: string
  /** As últimas linhas do console, como a tela as mostra ("[stderr] texto"); só na revisão. */
  console?: string
}

/**
 * Um arquivo do rascunho do serviço: só o caminho e o conteúdo. Não há
 * conferência de sintaxe — o erro de verdade aparece no console do serviço e
 * volta ao modelo no ajuste.
 */
export interface GeneratedServiceFile {
  path: string
  content: string
}

/**
 * O servidor do rascunho (ai.GeneratedService): só os arquivos que o
 * modelo escreveu ou mandou remover. O resto do serviço (imagem, comando,
 * porta, prefixo) vem da predefinição, na tela. Nada foi gravado.
 */
export interface GeneratedService {
  /** Vazio num serviço novo. */
  serviceId: string
  /** O id da predefinição (node, python, bun, php, go). */
  preset: string
  /** O nome que o modelo sugeriu, já normalizado; vazio na revisão. */
  name: string
  files: GeneratedServiceFile[]
  /** Os caminhos de arquivos atuais a apagar; vazio num serviço novo. */
  remove: string[]
}

/** Um alvo da geração, com o id curto (T1, T2…) que o modelo usa. */
export interface MockGenerationTarget {
  id: string
  method: string
  path: string
  requestId: string
  mockId: string
}

/**
 * Resposta da prévia: o texto exato do bloco de contexto, o tamanho, os alvos
 * e os avisos; e para onde vai, quanto pesa em tokens e se cabe.
 */
export interface MockGenerationPreview {
  context: string
  bytes: number
  targets: MockGenerationTarget[]
  warnings: string[]
  provider?: ProvedorDaIA
  model?: string
  endpoint?: string
  destination?: DestinoDaIA
  /** A estimativa conservadora do sistema, do contexto e do pedido. */
  estimatedTokens?: number
  /** A janela do modelo; 0 é desconhecida. */
  contextWindow?: number
  fit?: CabeNaJanela
}

/**
 * As etapas do evento `status`. `waiting` é a espera pelo modelo (a carga na
 * memória e a leitura do contexto, nos locais), com batimento a cada 5 s.
 */
export type EtapaDaGeracao = 'sending' | 'waiting' | 'thinking' | 'writing'

/** O evento `status` da geração. */
export interface MockGenerationStatus {
  stage: EtapaDaGeracao
  chars: number
}

/** Erro de sintaxe no código de um mock; linha e coluna a partir de 1, 0 é desconhecida. */
export interface MockSyntaxError {
  message: string
  line: number
  column: number
}

/** Um mock do rascunho que a geração devolve. Nada foi gravado. */
export interface GeneratedMock {
  target: string
  method: string
  path: string
  name: string
  code: string
  /** O id do mock com código revisto; vazio num mock novo. */
  replaces: string
  error: MockSyntaxError | null
}

/** Os tokens da geração (só tokens: custo em dinheiro envelheceria). */
export interface MockGenerationUsage {
  inputTokens: number
  outputTokens: number
  cacheReadTokens: number
  cacheCreationTokens: number
}

/** O evento `result` da geração. */
export interface MockGenerationResult {
  mocks: GeneratedMock[]
  /** Texto JSON do estado inicial proposto, ou vazio. */
  state: string
  notes: string
  warnings: string[]
  /** O texto JSON do modelo, para o próximo turno da conversa. */
  output: string
  model: string
  usage: MockGenerationUsage
  durationMs: number
  /** No destino serviço: os arquivos do servidor, no lugar de `mocks` (que vem vazio). */
  service?: GeneratedService
}

// --- mock com código ---

/** O pedido de exemplo de um teste. Headers são pares, na ordem em que foram escritos. */
export interface MockHTTPRequest {
  method: string
  path: string
  query: string
  headers: [string, string][]
  body: string
}

/** A resposta que o código do mock montou, já conferida pelo servidor. */
export interface MockHTTPResponse {
  status: number
  headers: [string, string][]
  body: string
  bodyTruncated: boolean
  delayMs: number
}

/** Os tipos de erro de um mock com código. */
export type TipoDeErroDoMock =
  | 'syntax'
  | 'runtime'
  | 'timeout'
  | 'invalid-response'
  | 'memory'
  | 'unavailable'

/** O que deu errado ao rodar o código de um mock; linha e coluna a partir de 1, 0 é desconhecida. */
export interface MockCodeError {
  kind: string
  message: string
  line: number
  column: number
}

/** Corpo de POST /api/collections/{id}/mocks/try. */
export interface MockTryRequest {
  code: string
  /** O caminho do mock, com `{{nome}}` e `:nome`: é dele que saem os `req.params`. */
  path: string
  /** O estado inicial a usar; ausente vale `{}`. */
  seed?: string
  request: MockHTTPRequest
  /**
   * O roteiro do cliente simulado, quando o código abre uma resposta em
   * fluxo (SSE) ou aceita um WebSocket; ausente, o roteiro vazio e 10 s.
   */
  stream?: MockTryStream
}

/** Tetos do roteiro do Testar (os de internal/domain/ai). */
export const MAX_ENTRADAS_DO_TESTE = 100
export const HORIZONTE_PADRAO_MS = 10_000
export const HORIZONTE_MINIMO_MS = 1_000
export const HORIZONTE_MAXIMO_MS = 60_000

/**
 * O roteiro do cliente simulado: as entradas, cada uma num instante simulado
 * (não precisam vir em ordem), e até quando o relógio simulado anda. `0` ou
 * ausente vale 10 s; senão, de 1 a 60 s.
 */
export interface MockTryStream {
  inputs: MockTryInput[]
  horizonMs?: number
}

/**
 * Uma entrada do cliente simulado: exatamente um de `text` (mensagem de
 * texto), `base64` (mensagem binária) e `close` (o cliente fecha com o
 * código: 1000–1003, 1007–1014 ou 3000–4999). `atMs` vai de 0 ao horizonte.
 */
export type MockTryInput =
  | { atMs: number; text: string }
  | { atMs: number; base64: string }
  | { atMs: number; close: number }

/** O resultado do teste, dê ele certo ou não. */
export interface MockTryResult {
  response: MockHTTPResponse | null
  error: MockCodeError | null
  logs: string[]
  /** O estado depois da chamada, em texto JSON; ausente quando vem `stateError`. */
  state?: string
  /**
   * O código respondeu, mas o estado depois da chamada não pôde ser lido
   * (um BigInt, um estado grande demais): vem com `response`, sem `error` e
   * sem `state`. A resposta vale; o aviso é só da parte do estado.
   */
  stateError?: MockCodeError | null
  /** Com `simulated`, o instante simulado em que a transcrição acabou. */
  durationMs: number
  /** A forma da resposta; ausente (um servidor antigo) vale `http`. */
  type?: TipoDoTeste
  /** Os eventos da resposta em fluxo (SSE), com o instante simulado. */
  events?: SSEEvent[]
  /** As mensagens da sessão de WebSocket: `out` o cliente simulado mandou, `in` o mock mandou. */
  messages?: WSMessage[]
  /** Como a sessão de WebSocket terminou. */
  close?: WSClose
  /** Por que a transcrição acabou. */
  end?: FimDoTeste
  /**
   * Com `end: 'closed'`, quem fechou: o código do mock ou o cliente simulado
   * (uma entrada `close` do roteiro). Ausente num servidor anterior ao campo.
   */
  closedBy?: 'mock' | 'client'
  /** O teste rodou no relógio simulado: os instantes não são do relógio. */
  simulated?: boolean
  /** Onde o teste rodou (`seatbelt`, `process`, `unavailable`). */
  sandbox?: string
}

/** A forma da resposta de um teste. */
export type TipoDoTeste = 'http' | 'sse' | 'websocket'

/**
 * Por que a transcrição de um teste de SSE ou de WebSocket acabou: o mock
 * fechou, nada mais armado, fim do tempo simulado, cortado num teto do teste.
 */
export type FimDoTeste = 'closed' | 'idle' | 'horizon' | 'limit'

/**
 * Como os trabalhadores do mock com código estão isolados nesta execução:
 * `seatbelt` é o sandbox do macOS (provado), `unavailable` é o macOS em que ele
 * falhou (só o isolamento do processo) e `process` é o processo à parte sem
 * camada própria. Ausente: ainda não se sabe, ou não há executor.
 */
export type IsolamentoDoMock = 'seatbelt' | 'unavailable' | 'process'

export type SandboxDoMock = IsolamentoDoMock

/** O motor de contêiner dos serviços. */
export type MotorDeConteiner = 'docker' | 'podman'

/**
 * Por que o motor de contêiner dos serviços não pôde ser usado. São dados: a
 * tela monta a frase, com `detail` onde couber.
 */
export type MotivoDoIsolamento =
  | 'no-engine'
  | 'engine-down'
  | 'permission'
  | 'remote'
  | 'os'
  | 'arch'
  | 'artifact'
  | 'isolation-check'
  | 'engine-slow'
  | 'engine-error'
  | 'user-choice'

/** O estado do mock no ar (ou o inicial, com ele desligado). */
export interface MockState {
  running: boolean
  state: string
  bytes: number
  /** O isolamento dos trabalhadores; um valor que a tela não conhece não aparece. */
  sandbox?: string
}

/**
 * Estado do motor de contêiner usado pelos serviços. `sandbox` vazio: a sessão
 * ainda não verificou (`decided` falso).
 */
export interface MockIsolationStatus {
  sandbox: SandboxDoMock | ''
  engine?: MotorDeConteiner
  reason?: MotivoDoIsolamento
  /** O dado cru do motivo, limpo e com até 200 caracteres. */
  detail?: string
  /** O caminho do programa do motor ("Programa: {cli}"). */
  cli?: string
  decided: boolean
}

/** Corpo de POST /api/requests/{id}/body/generate. */
export interface BodyGenerationRequest {
  prompt?: string
  mediaType?: string
  language?: string
  provider?: ProvedorDaIA
  model?: string
}

/** Resposta de POST /api/requests/{id}/body/generate. */
export interface BodyGenerationResult {
  body: Body
  mediaType: string
  notes?: string
  warnings?: string[]
  model: string
  usage: MockGenerationUsage
  durationMs: number
}
