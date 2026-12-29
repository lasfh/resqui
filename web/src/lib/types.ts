/**
 * Tipos espelhando o modelo do backend (internal/domain).
 *
 * Os nomes dos campos são os do JSON que o servidor fala, sem tradução. Um campo
 * novo do modelo entra aqui como opcional enquanto houver rascunho gravado antes
 * dele: a bancada devolve o rascunho como foi escrito, e quem lê não pode contar
 * com o que ainda não existia. `normalizarRequisicao` (lib/request-model.ts) é
 * quem dá os valores padrão ao abrir.
 */

// Com extensão: este módulo também é carregado direto pelo Node, nos testes.
import { textos } from '../i18n/index.ts'
import type { MockService, MockServiceSummary } from './servicos-types.ts'

export interface KeyValue {
  key: string
  value: string
  description?: string
  enabled: boolean
  /**
   * Marca o valor que a interface não escreve por extenso — uma senha, um
   * token. Só tem efeito em listas de variáveis, e não cifra nada: evita que o
   * valor apareça numa tela compartilhada ou num print.
   */
  secret?: boolean
}

export type BodyMode = 'none' | 'raw' | 'form' | 'multipart' | 'binary' | 'graphql' | 'grpc'
export type RawType = 'json' | 'text' | 'xml' | 'html' | 'javascript'
export type FieldType = 'text' | 'file'

/** Arquivo guardado pelo servidor para ser enviado numa requisição. */
export interface UploadedFile {
  id: string
  name: string
  size: number
  contentType: string
  createdAt: string
}

/** Campo de um formulário: texto ou arquivo. Ausente, `type` é 'text'. */
export interface BodyField {
  key: string
  type?: FieldType
  value?: string
  fileId?: string
  description?: string
  /** Tipo de uma parte de multipart; vazio deixa o padrão. */
  contentType?: string
  enabled: boolean
}

/**
 * Uma operação GraphQL. `variables` fica como texto — o JSON que a pessoa
 * digitou — porque as `{{variáveis}}` são resolvidas dentro dele antes de ele
 * ser interpretado, e um objeto já decodificado não teria onde guardá-las.
 */
export interface GraphQLBody {
  query: string
  variables?: string
  operationName?: string
}

export type GRPCStreamType = 'unary' | 'server_streaming' | 'client_streaming' | 'bidi_streaming'

/**
 * Definição de uma chamada gRPC. `payload` fica em texto para preservar
 * variáveis `{{...}}` antes do unmarshal protobuf dinâmico no servidor.
 */
export interface GRPCBody {
  service?: string
  method?: string
  payload?: string
  protoFileIds?: string[]
}

export interface GRPCResponse {
  code: number
  codeName: string
  message?: string
  service?: string
  method?: string
  streamType?: string
  trailers?: Record<string, string[]>
}

export interface GRPCMethodInfo {
  name: string
  fullName: string
  clientStreaming?: boolean
  serverStreaming?: boolean
  inputType?: string
  outputType?: string
  samplePayload?: string
}

export interface GRPCServiceInfo {
  name: string
  methods: GRPCMethodInfo[]
}

export interface GRPCReflectResponse {
  source: 'reflection' | 'proto'
  services: GRPCServiceInfo[]
}

export interface Body {
  mode: BodyMode
  raw?: string
  rawType?: RawType
  fields?: BodyField[]
  /** Arquivo enviado como corpo quando `mode` é 'binary'. */
  fileId?: string
  /** O corpo quando `mode` é 'graphql'. */
  graphql?: GraphQLBody
  /** O corpo quando `mode` é 'grpc'. */
  grpc?: GRPCBody
}

/**
 * Os trechos de JavaScript que rodam em volta de uma requisição, no formato do
 * Postman: `preRequest` antes de enviar, `test` depois que a resposta chega.
 * Existem em três níveis — coleção, pasta e requisição — e, nas duas fases,
 * rodam do nível mais externo para o mais interno.
 */
export interface Scripts {
  preRequest?: string
  test?: string
}

export type AuthType =
  | 'none'
  | 'inherit'
  | 'bearer'
  | 'basic'
  | 'apikey'
  | 'digest'
  | 'oauth1'
  | 'oauth2'
  | 'awsv4'
  | 'hawk'
  | 'ntlm'
  | 'jwt'
  | 'edgegrid'
  | 'asap'

export interface Auth {
  type: AuthType
  token?: string
  username?: string
  password?: string
  key?: string
  apiValue?: string
  in?: 'header' | 'query'
  /**
   * Parâmetros dos tipos que vão além de bearer, basic e api key, com as mesmas
   * chaves que o Postman usa (`algorithm`, `realm`, `consumerKey`...). Um mapa,
   * e não um campo por parâmetro, porque são mais de sessenta chaves somando os
   * tipos. Leia e grave por `authParam`/`setAuthParam` (lib/auth-params.ts):
   * seis nomes atendem pelos campos acima, e o resto mora aqui.
   */
  params?: Record<string, string>
}

export interface Collection {
  id: string
  name: string
  description?: string
  auth: Auth
  headers: KeyValue[]
  variables: KeyValue[]
  /** Opções de execução da coleção, base para todas as suas requisições. */
  options: RunOptions
  /** Rodam antes dos scripts de qualquer pasta ou requisição da coleção. */
  scripts?: Scripts
  /**
   * Quem criou a coleção. Ausente é a pessoa, pela interface; `'mcp'` é um
   * agente, pelo servidor MCP — e aí scripts não rodam e as globais não entram,
   * até a pessoa confiar nela (`api.collections.trust`). Só leitura: a
   * interface nunca o manda num PUT, para uma cópia velha da coleção não
   * desfazer nem refazer a confiança por descuido.
   */
  origin?: string
  /**
   * O arquivo de que a coleção é cópia sincronizada (extensão do VS Code).
   * Presente, a coleção é somente leitura no que veio do
   * arquivo (`colecaoSomenteLeitura`); ausente, é uma coleção comum. Como
   * `origin`, só o servidor o liga e desliga: a interface nunca o manda num
   * PUT, e desvincular tem rota própria (`api.collections.unlink`).
   */
  source?: CollectionSource
  createdAt: string
  updatedAt: string
}

/** O vínculo de uma coleção com o arquivo OpenAPI/Swagger de onde ela é sincronizada. */
export interface CollectionSource {
  /** Identidade opaca dada por quem sincroniza (a extensão usa a URI do arquivo). */
  key: string
  /** Rótulo para a tela: o caminho do arquivo, relativo ao workspace do editor. */
  path: string
  /** Quando a coleção foi sincronizada pela última vez (RFC 3339). */
  syncedAt: string
}

/**
 * Se a coleção é somente leitura: é a cópia sincronizada de um arquivo, e o
 * que veio dele — nome, descrição, auth, pastas, requisições e exemplos — só
 * muda mudando o arquivo. Não existe marca à parte: ter `source` é ser
 * somente leitura. A tela esconde o que o servidor recusaria (403); a
 * garantia de verdade é dele.
 */
export function colecaoSomenteLeitura(c: Pick<Collection, 'source'> | null | undefined): boolean {
  return Boolean(c?.source)
}

/** A origem da coleção que um agente criou pelo servidor MCP. */
export const ORIGEM_MCP = 'mcp'

/**
 * Se a coleção roda scripts e enxerga as globais. Só a origem vazia é
 * confiável, como em `Collection.Trusted` do servidor: uma origem que a
 * interface não conhece conta como não confiável, porque errar para esse lado
 * custa um clique, e para o outro expõe as globais.
 */
export function colecaoConfiavel(c: Pick<Collection, 'origin'> | null | undefined): boolean {
  return !c?.origin
}

export interface Folder {
  id: string
  collectionId: string
  parentId: string | null
  name: string
  description?: string
  headers: KeyValue[]
  /**
   * Autenticação da pasta. `inherit` (o padrão) passa adiante a do nível de
   * cima; qualquer outro tipo vale para tudo que está dentro dela.
   */
  auth?: Auth
  scripts?: Scripts
  position: number
  createdAt: string
  updatedAt: string
}

export interface RequestMediaTypeContract {
  schema?: unknown
  example?: unknown
  examples?: Record<string, unknown>
}

export interface RequestBodyContract {
  description?: string
  required?: boolean
  contentTypes?: Record<string, RequestMediaTypeContract>
}

export interface ResponseContract {
  operation?: string
  responses?: Record<string, { contentTypes?: Record<string, unknown>; requiredHeaders?: string[] }>
  requestBody?: RequestBodyContract
}

export interface RequestModel {
  id: string
  collectionId: string
  folderId: string | null
  name: string
  method: string
  url: string
  headers: KeyValue[]
  query: KeyValue[]
  /** Vão juntos num único header `Cookie` na hora de enviar. */
  cookies: KeyValue[]
  /**
   * Dão valor aos segmentos `:nome` do caminho, como no Postman:
   * `/pedidos/:id` com id=42 vira `/pedidos/42`.
   */
  pathVariables?: KeyValue[]
  body: Body
  auth: Auth
  scripts?: Scripts
  /** Texto livre (Markdown) que documenta a requisição. */
  description?: string
  /** Respostas guardadas junto da requisição — os "examples" do Postman. */
  examples?: Example[]
  /** Sobrescritas de execução só desta requisição; vazio significa herdar tudo. */
  options: RequestOptions
  /**
   * A operação do arquivo de que a requisição veio, numa coleção sincronizada
   * (`GET /pets/{}`). Só o servidor a define; é identidade, não conteúdo.
   */
  sourceKey?: string
  /** Contrato OpenAPI/Swagger extraído pelo servidor (respostas e requestBody). */
  contract?: ResponseContract
  position: number
  createdAt: string
  updatedAt: string
}

/** Uma resposta de exemplo salva com a requisição. */
export interface Example {
  id: string
  name: string
  status: number
  statusText?: string
  headers: KeyValue[]
  body?: string
  /** A dica de realce que o Postman grava: json, xml, html ou text. */
  language?: string
  /** `method` e `url` retratam a requisição que produziu o exemplo. */
  method?: string
  url?: string
}

export interface TreeNode {
  id: string
  type: 'folder' | 'request'
  name: string
  method?: string
  /** Descrição da pasta, para a árvore mostrá-la sem buscar pasta a pasta. */
  description?: string
  /**
   * Tipo da autenticação da pasta ("inherit" quando ela não define a sua);
   * ausente nas requisições e em servidor antigo. Só o tipo, nunca a
   * credencial: basta para dizer de quem uma requisição herda sem buscar
   * pasta a pasta.
   */
  authType?: AuthType
  parentId: string | null
  position: number
  children?: TreeNode[]
}

/** Comando equivalente a uma requisição, para rodar fora do resqui. */
export interface CurlExport {
  command: string
  /** O que o comando não carrega sozinho, como os arquivos do corpo. */
  notes?: string[]
}

/** Seções do editor de uma requisição. */
export const REQUEST_SECTIONS = [
  'params',
  'headers',
  'cookies',
  'body',
  'auth',
  'scripts',
  'options',
  'examples',
  'docs',
] as const
export type RequestSection = (typeof REQUEST_SECTIONS)[number]

/**
 * Resposta pronta que a coleção serve no lugar da API. Vive fora das
 * requisições: uma requisição é o que você manda, um mock é o que alguém recebe.
 */
export interface Mock {
  id: string
  collectionId: string
  name: string
  method: string
  /** Caminho atendido; um segmento `{{nome}}` casa com qualquer valor. */
  path: string
  status: number
  headers: KeyValue[]
  body?: string
  contentType?: string
  /** Atraso da resposta em milissegundos. */
  delayMs?: number
  /**
   * Quem monta a resposta: ausente (ou vazio) é a resposta fixa dos campos
   * acima; `'code'` é o `handle` em `code`, e então status, headers, corpo,
   * Content-Type e atraso não valem — quem decide é o código.
   */
  kind?: '' | 'code'
  /** O JavaScript de um mock com código (`function handle(req, ctx)`). */
  code?: string
  enabled: boolean
  position: number
  createdAt: string
  updatedAt: string
}

/** Diz se a resposta do mock sai de um código, e não dos campos fixos. */
export function mockComCodigo(m: Pick<Mock, 'kind'> | null | undefined): boolean {
  return m?.kind === 'code'
}

/**
 * Header que escolhe, por nome, qual mock responde quando há mais de um no
 * mesmo método e caminho. O servidor devolve o mesmo header dizendo quem
 * respondeu. Precisa casar com mockserver.MockHeader, no lado Go.
 */
export const MOCK_HEADER = 'X-Resqui-Mock'

/** Um endpoint que o servidor mock atende, com os mocks que respondem por ele. */
export interface MockRoute {
  method: string
  path: string
  names: string[]
}

/** Configuração e estado do servidor mock. */
export interface MockServer {
  enabled: boolean
  collectionId: string
  port: number
  /** Se há um servidor no ar agora — pedir para ligar pode ter falhado. */
  running: boolean
  /** Base a colar em outro programa; vazia com o mock desligado. */
  url: string
  routes: MockRoute[]
  /**
   * Os serviços em contêiner da coleção, com o estado de cada um. Ausente num servidor anterior a eles.
   */
  services?: MockServiceSummary[]
  /**
   * O estado inicial dos mocks com código da coleção: o texto JSON de um
   * objeto, ausente ou vazio valendo `{}`. É o `ctx.state` que
   * eles dividem, e volta a ele quando um mock com código ou ele
   * mesmo muda.
   */
  seed?: string
  /** Encaminha para proxyUrl as requisições que não casam com mock nem serviço. */
  proxyEnabled?: boolean
  /** URL base HTTP/HTTPS do servidor upstream de fallback. */
  proxyUrl?: string
}

export type MockTrafficOutcome = 'mock' | 'code' | 'service' | 'proxied' | 'not_found' | 'error'

/** Uma chamada registrada pelo inspetor ao vivo do servidor mock. */
export interface MockTrafficEntry {
  seq: number
  timestamp: string
  method: string
  path: string
  query?: string
  status: number
  durationMs: number
  outcome: MockTrafficOutcome
  matchedName?: string
  requestHeaders?: Record<string, string[]>
  requestBody?: string
  responseHeaders?: Record<string, string[]>
  responseBody?: string
  bodyTruncated?: boolean
}

/**
 * Uma linha da visão geral dos servidores mock: cada coleção tem o seu, na sua
 * porta, e aqui elas aparecem juntas — sem as rotas, que são de uma só.
 */
export interface MockServerSummary {
  collectionId: string
  collectionName: string
  enabled: boolean
  port: number
  running: boolean
  url: string
}

/** Mock em branco, para o formulário de criação. */
export function emptyMock(collectionId: string): Partial<Mock> {
  return {
    collectionId,
    name: textos().nucleo.nomesPadrao.novoMock,
    method: 'GET',
    path: '/',
    status: 200,
    headers: [],
    body: '',
    contentType: 'application/json',
    delayMs: 0,
    enabled: true,
  }
}

/**
 * Fluxos: requisições encadeadas.
 *
 * Uma requisição sozinha responde "este endpoint funciona?"; um fluxo responde
 * "este caminho funciona?". O que liga um passo ao seguinte é a captura: um
 * pedaço da resposta vira variável, e os passos de baixo a usam como qualquer
 * outra {{variável}} da coleção.
 */
export interface Flow {
  id: string
  collectionId: string
  name: string
  description?: string
  steps: FlowStep[]
  position: number
  createdAt: string
  updatedAt: string
}

export interface FlowStep {
  /** Id do passo, e não da requisição: a mesma pode aparecer duas vezes. */
  id: string
  requestId: string
  /** Apelido no relato; vazio vale o nome da requisição. */
  name?: string
  /** Tira o passo do fluxo sem apagá-lo. Ausente é um passo que roda. */
  disabled?: boolean
  captures?: FlowCapture[]
  /** Segue para o próximo passo mesmo quando este falha. */
  continueOnError?: boolean
  /** Espera antes de disparar, para o efeito do passo anterior aparecer. */
  delayMs?: number
}

/** De onde uma captura tira o valor na resposta. */
export type CaptureSource = 'body' | 'header' | 'cookie' | 'status'

export const CAPTURE_SOURCES = ['body', 'header', 'cookie', 'status'] as const


export interface FlowCapture {
  /** Nome pelo qual os passos seguintes usam o valor, como {{var}}. */
  var: string
  from: CaptureSource
  /**
   * Caminho no corpo JSON (`dados.itens[0].id`) ou o nome do header/cookie.
   * Vazio, em `body`, captura o corpo inteiro como texto.
   */
  path?: string
  /**
   * Preenchido, trata o valor achado como URL e guarda um parâmetro dela em vez
   * da URL inteira — o `code` pendurado no `redirect` que a resposta devolveu.
   */
  queryParam?: string
}

/** Uma variável que um passo tirou da resposta. */
export interface Capture {
  var: string
  value: string
  from: CaptureSource
  path?: string
  queryParam?: string
}

/** O relato de um fluxo executado, passo a passo. */
export interface FlowRun {
  flowId: string
  name: string
  steps: FlowStepRun[]
  /** As variáveis capturadas, com o valor que ficou valendo ao fim. */
  variables: Record<string, string>
  durationMs: number
  /** Por que o fluxo parou antes do fim; vazio quando chegou ao último passo. */
  error?: string
}

export interface FlowStepRun {
  stepId: string
  requestId: string
  name: string
  /**
   * Não chegou a rodar: desligado, depois de um passo que interrompeu, ou
   * pulado pelo próprio script de pré-requisição (`pm.execution.skipRequest()`) — este
   * último vem com `response`, e `response.script.skipped` ligado.
   */
  skipped?: boolean
  response?: ResponseModel
  captured?: Capture[]
  /** A rede, ou uma captura que não achou o valor. Um 500 não entra aqui. */
  error?: string
}

/** Fluxo em branco, para o formulário de criação. */
export function emptyFlow(collectionId: string): Partial<Flow> {
  return { collectionId, name: textos().nucleo.nomesPadrao.novoFluxo, steps: [] }
}

/**
 * Prefixo do id de um passo que ainda não foi salvo. Quem dá id a um passo é o
 * servidor; o editor precisa de um antes disso só para desenhar a lista sem
 * reaproveitar o índice como chave, que embaralharia os campos ao reordenar.
 */
export const PASSO_LOCAL = 'novo:'

let sequenciaDePassos = 0

export function novoPassoLocal(): string {
  sequenciaDePassos += 1
  return `${PASSO_LOCAL}${sequenciaDePassos}`
}

/**
 * Uma aba aberta, como o servidor a guarda. É de requisição (`kind` ausente, o
 * rascunho em `draft`) ou de mock (`kind: 'mock'`, o rascunho em `mock`), numa
 * lista só, na ordem da barra.
 */
export interface OpenTab {
  /**
   * O id da aba: o da requisição salva ou `draft:<n>`; numa aba de mock,
   * `mock:<id do mock>` ou `mock:novo:<n>` (lib/tabs.ts).
   */
  id: string
  /**
   * O rascunho da requisição. Numa aba de mock não vale: a interface não o
   * manda, e o servidor o devolve vazio. Numa de requisição vem sempre.
   */
  draft?: RequestModel
  section?: RequestSection
  /**
   * O rascunho diferia da versão salva quando a bancada foi gravada. Numa
   * coleção sincronizada é o que decide, ao reabrir, se a aba acompanha o
   * arquivo (sem edição local) ou mantém o rascunho (com edição local). Numa
   * aba de mock decide se ela reabre com a versão do servidor (sem) ou com o
   * rascunho guardado (com). Ausente — bancada antiga ou aba sem edição —
   * vale falso.
   */
  dirty?: boolean
  /**
   * Junto de `dirty`, os campos do rascunho que diferiam da versão salva
   * (`method`, `url`, `headers`…; a lista está em `CAMPOS_DA_PESSOA`, em
   * lib/sincronizada.ts). Numa coleção sincronizada, ao reabrir, só esses
   * ficam como a pessoa os deixou: o resto acompanha o arquivo. Ausente —
   * bancada gravada antes deste campo — é tratado à parte. Vem do servidor
   * como foi gravado: quem lê confere cada nome.
   */
  changed?: string[]
  /** O tipo da aba: ausente na de requisição, a de sempre. */
  kind?: 'mock' | 'service'
  /**
   * O rascunho do mock numa aba de mock, como a pessoa o deixou — inclusive o
   * código de um mock que voltou a ser de resposta fixa. Sem `dirty`, vai sem
   * o corpo e o código: ao reabrir vale a versão do servidor. Ausente nas de
   * requisição.
   */
  mock?: Mock
  /** O serviço salvo de uma aba de serviço (`kind: 'service'`); ausente num serviço nunca salvo. */
  serviceId?: string
  /**
   * O rascunho do serviço numa aba de serviço, só quando há edição ou num
   * serviço nunca salvo (lib/tabs.ts, `servicoParaBancada`).
   */
  service?: MockService
}

/** Estado da bancada de trabalho: o que está aberto e onde está o foco. */
export interface Workspace {
  tabs: OpenTab[]
  activeTabId: string
}

/**
 * Em que escopo uma variável está guardada. São os cinco do Postman, aqui do
 * mais largo ao mais estreito — e o mais estreito vence: global, coleção,
 * ambiente, dados (a linha do arquivo de dados numa rodada) e local (capturas
 * de fluxo e o que um script define só para a execução). A conta está em
 * `variaveisEmVigor` (lib/variables.ts).
 */
export type OrigemVariavel = 'global' | 'coleção' | 'ambiente' | 'dados' | 'local'

/** Uma variável em vigor: o valor que de fato será usado, e de onde ele vem. */
export interface VariavelEmVigor {
  name: string
  value: string
  origin: OrigemVariavel
  /** Veio marcada como segredo: quem mostra o valor não o escreve por extenso. */
  secret?: boolean
}

/**
 * As variáveis que valem para todas as coleções — o escopo mais largo, e por
 * isso o de menor precedência.
 */
export interface Globals {
  variables: KeyValue[]
  updatedAt: string
}

/**
 * Uma variável a definir pelo `PATCH .../variables`, que mexe só nas chaves
 * nomeadas em vez de reenviar a lista inteira: duas gravações ao mesmo tempo
 * não apagam uma à outra. `enabled` e `description` ausentes ficam como
 * estavam.
 */
export interface VariavelPatch {
  key: string
  value: string
  enabled?: boolean
  description?: string
  /**
   * Marca (ou desmarca) a variável como segredo. Ausente preserva a marca que
   * ela já tem — por isso o balão de edição, que só troca o valor, não a
   * manda: editar uma secreta não a deixa à mostra. Variável nova nasce com a
   * marca informada.
   */
  secret?: boolean
  /** Apaga a chave em vez de defini-la; os outros campos são ignorados. */
  remove?: boolean
}

/** O que aconteceu com cada chave de um `PATCH .../variables`. */
export interface MesclaRelato {
  /** Não existiam antes. */
  created?: string[]
  /** Existiam vazias e ganharam valor. */
  filled?: string[]
  /** Tinham valor e passaram a ter outro. */
  overwritten?: string[]
  /** Vieram com o valor que já tinham, ou mandadas apagar sem existir. */
  unchanged?: string[]
  /** Existiam e foram apagadas. */
  removed?: string[]
}

/**
 * A resposta de um `PATCH .../variables` — de coleção, de ambiente ou das
 * globais: como a lista ficou, e o relato da mescla.
 */
export interface VariaveisMescladas extends MesclaRelato {
  /** O nome da coleção ou do ambiente, para a resposta dizer onde mexeu. */
  name: string
  variables: KeyValue[]
}

export interface Environment {
  id: string
  /** Ambientes pertencem a uma coleção: sobrepõem as variáveis dela. */
  collectionId: string
  name: string
  variables: KeyValue[]
  createdAt: string
  updatedAt: string
}

export interface ExecutedRequest {
  method: string
  url: string
  headers: Record<string, string[]>
  body?: string
}

/**
 * Um `Set-Cookie` da resposta, já separado em nome, valor e atributos. `raw` é
 * a linha original: uma que o servidor não conseguiu interpretar chega só com
 * ela preenchida, em vez de sumir da lista.
 */
export interface ResponseCookie {
  name: string
  value: string
  domain?: string
  path?: string
  /** Vazio quando o cookie não tem `Expires`. */
  expires: string
  /** Zero é atributo ausente; negativo é `Max-Age=0`, o pedido para apagar. */
  maxAge?: number
  secure?: boolean
  httpOnly?: boolean
  sameSite?: 'lax' | 'strict' | 'none'
  raw: string
}

/**
 * Retrato da conexão por onde a resposta veio. Nada aqui muda o que foi
 * enviado: serve para as perguntas que só aparecem quando algo dá errado — em
 * que IP este domínio resolveu, o certificado está para vencer, a conexão foi
 * reaproveitada.
 */
export interface Network {
  /** A versão que de fato foi usada, e não a pedida nas opções. */
  httpVersion?: string
  localAddress?: string
  remoteAddress?: string
  /** Conexão que já estava aberta: sem handshake, os tempos não se comparam. */
  reused?: boolean
  tlsVersion?: string
  tlsCipher?: string
  certificateCn?: string
  issuerCn?: string
  /** Vazio quando a conexão não foi por TLS. */
  certExpiresAt: string
}

/**
 * Um evento de uma resposta em `text/event-stream`, já separado nos campos do
 * protocolo. Um comentário (`: ping`) chega como evento só com `comment`: é o
 * batimento que mantém a conexão viva, e escondê-lo faria um fluxo silencioso
 * parecer um fluxo travado.
 */
export interface SSEEvent {
  /** Ordem de chegada, começando em 1. */
  index: number
  /** Nome do evento; vazio é o `message` padrão do protocolo. */
  event?: string
  data?: string
  id?: string
  /** Intervalo de reconexão sugerido pelo servidor, em milissegundos. */
  retry?: number
  /**
   * Texto de uma linha de comentário. Presente (mesmo vazio) é o que marca o
   * evento como comentário: um `:` sozinho é batimento sem texto, e não um
   * evento sem conteúdo.
   */
  comment?: string | null
  /** Tempo desde o início da execução até este evento. */
  elapsedMs: number
}

/** Direção de uma mensagem: `out` é o que você mandou, `in` o que chegou. */
export type WSDirection = 'in' | 'out'

/** Uma mensagem trocada numa sessão de WebSocket. */
export interface WSMessage {
  /** Ordem na conversa, contando os dois lados, começando em 1. */
  index: number
  direction: WSDirection
  data: string
  /** Quadro binário: `data` vem em base64, porque nem todo byte é texto. */
  binary?: boolean
  /** Tamanho do quadro em bytes, antes de qualquer codificação. */
  size: number
  elapsedMs: number
}

/**
 * Como a sessão terminou. O código é o do RFC 6455: 1000 é o encerramento
 * combinado, 1006 é a conexão que caiu sem despedida.
 */
export interface WSClose {
  code: number
  reason?: string
}

/** Uma URL de socket se anuncia pelo esquema; é o que decide o modo da aba. */
export function ehWebSocket(url: string): boolean {
  const limpa = url.trim().toLowerCase()
  return limpa.startsWith('ws://') || limpa.startsWith('wss://')
}

/** Uma URL gRPC usa `grpc://` ou `grpcs://`. */
export function ehGRPC(url: string): boolean {
  const limpa = url.trim().toLowerCase()
  return limpa.startsWith('grpc://') || limpa.startsWith('grpcs://')
}

/** Fase em que um script roda: antes de enviar, ou depois que a resposta chega. */
export type ScriptPhase = 'prerequest' | 'test' | 'contract'

/** Um `pm.test` (ou um `tests["..."]` do estilo antigo). */
export interface TestResult {
  name: string
  passed: boolean
  skipped?: boolean
  /** A mensagem do teste que falhou. */
  error?: string
  phase?: ScriptPhase
}

/** Uma linha que um script escreveu com `console.log` e afins. */
export interface ConsoleEntry {
  level: 'log' | 'info' | 'warn' | 'error' | 'debug'
  message: string
  phase?: ScriptPhase
  elapsedMs: number
}

/**
 * Aponta uma variável que um script mudou, sem o valor: o relato fica no
 * histórico, e o valor de um token recém-obtido não tem o que fazer lá.
 */
export interface VariableRef {
  scope: 'globals' | 'collection' | 'environment' | 'local'
  key: string
  unset?: boolean
}

/** O que os scripts fizeram além dos testes. */
export interface ScriptReport {
  /**
   * `preRequestError` e `testError` são o erro que interrompeu o script da fase
   * — exceção não capturada, tempo esgotado —, e não um teste que falhou.
   */
  preRequestError?: string
  testError?: string
  /** A requisição que o script de pré-requisição mandou não enviar. */
  skipped?: boolean
  changes?: VariableRef[]
  /**
   * De qual script veio cada erro e onde ele parou. A fase junta os scripts da
   * coleção, das pastas e da requisição, e só com o nível dá para marcar a
   * linha no editor certo. Ausentes quando o erro não é de um script.
   */
  preRequestErrorAt?: ScriptErrorAt
  testErrorAt?: ScriptErrorAt
  /** Soma o tempo gasto nos scripts das duas fases. */
  durationMs?: number
  /**
   * Avisos que não são erro: variável de ambiente definida sem ambiente
   * selecionado, corpo da resposta cortado antes de chegar ao script.
   */
  warnings?: string[]
}

/** Onde um script quebrou: o dono dele e a posição no código. */
export interface ScriptErrorAt {
  level: 'collection' | 'folder' | 'request'
  /** O nome da coleção, da pasta ou da requisição dona do script. */
  name: string
  /** Começa em 1; zero quando o erro não tem posição (tempo esgotado). */
  line: number
  column: number
}

/**
 * A duração de uma execução repartida nas fases da conexão, em milissegundos.
 * Fase que não aconteceu — conexão reaproveitada não resolve DNS nem refaz o
 * TLS — vem ausente. No HTTP/3 a conexão e o TLS são um passo só, contado inteiro
 * em `connect`: `tls` vem ausente também numa conexão nova.
 */
export interface Timings {
  dns?: number
  connect?: number
  tls?: number
  /** Do fim do envio até o primeiro byte da resposta. */
  firstByte?: number
  download?: number
}

export interface ResponseModel {
  status: number
  statusText: string
  headers: Record<string, string[]>
  body: string
  bodyBase64: boolean
  /** Codificação de origem, quando o corpo precisou ser convertido para UTF-8. */
  bodyCharset?: string
  /**
   * O corpo não é a resposta inteira: ela passou do que o resqui lê de uma
   * execução, ou do que o histórico guarda.
   */
  bodyTruncated?: boolean
  size: number
  durationMs: number
  contentType: string
  /** Os `Set-Cookie` da resposta, já interpretados. */
  cookies?: ResponseCookie[]
  /** Ausente quando não houve conexão — URL inválida, DNS que não resolveu. */
  network?: Network
  /** Sessão de WebSocket: o status é o 101, e o conteúdo são as mensagens. */
  webSocket?: boolean
  messages?: WSMessage[]
  /** A conversa inteira, inclusive o que não coube em `messages`. */
  messageCount?: number
  close?: WSClose
  /** Resumo específico de chamadas gRPC (código nativo, trailers, tipo de stream). */
  grpc?: GRPCResponse
  /** A resposta veio como fluxo: o conteúdo está em `events`, não no corpo. */
  stream?: boolean
  events?: SSEEvent[]
  /** Tudo que chegou, inclusive o que não coube em `events`. */
  eventCount?: number
  /**
   * Avisos do transporte, que não impedem a resposta de chegar: uma
   * codificação que não se decodifica, um gzip quebrado. Os dos scripts ficam
   * em `script.warnings`.
   */
  warnings?: string[]
  /** Resultado dos `pm.test` dos scripts, na ordem em que rodaram. */
  tests?: TestResult[]
  /** O que os scripts escreveram no console. */
  console?: ConsoleEntry[]
  /** Erros, avisos e variáveis alteradas pelos scripts. */
  script?: ScriptReport
  timings?: Timings
  request: ExecutedRequest
  error?: string
}

export interface HistoryEntry {
  id: string
  requestId: string | null
  name: string
  method: string
  url: string
  status: number
  durationMs: number
  size: number
  response?: ResponseModel
  createdAt: string
}

/** Resultado de POST /collections/import. */
export interface ImportResult {
  collection: Collection
  /** Formato reconhecido no arquivo enviado. */
  source: 'resqui' | 'postman' | 'openapi'
  folders: number
  requests: number
  /** O que o arquivo original tinha e o resqui não representa. */
  warnings: string[]
}

/** Versão do protocolo usada ao executar a requisição. */
export type HttpVersion = 'auto' | 'http1.1' | 'http2' | 'http3'

export const HTTP_VERSIONS = ['auto', 'http1.1', 'http2', 'http3'] as const


export interface RunOptions {
  timeoutSeconds: number
  followRedirects: boolean
  skipTlsVerify: boolean
  httpVersion: HttpVersion
  /**
   * Guarda os cookies que as respostas mandarem guardar e os reenvia sozinho
   * nas próximas execuções. Nasce desligado: mandar algo que não está escrito
   * na tela é surpresa, e quem quiser essa comodidade pede por ela.
   */
  cookieJar: boolean
  /** Sobrescreve o proxy global para esta coleção/requisição. */
  proxyUrl?: string
  /** Ignora o proxy global e do ambiente (conexão direta). */
  disableProxy?: boolean
  /** Desliga a validação automática do contrato OpenAPI. */
  skipContractValidation?: boolean
}

/**
 * Um cookie guardado pelo jar da coleção. A identidade é o trio
 * domínio/caminho/nome: mesmo nome em caminhos diferentes são dois cookies.
 */
export interface JarCookie {
  domain: string
  path: string
  name: string
  value: string
  /** Veio sem atributo `Domain`: vale só no host exato, não nos subdomínios. */
  hostOnly: boolean
  secure?: boolean
  httpOnly?: boolean
  sameSite?: 'lax' | 'strict' | 'none'
  /** Vazio é cookie de sessão, sem validade combinada. */
  expires: string
  updatedAt: string
}

/**
 * Sobrescritas de uma única requisição. Campo ausente herda o valor da coleção
 * — por isso todos são opcionais, e não um RunOptions completo com valores
 * repetidos.
 */
export type RequestOptions = Partial<RunOptions>

/** Aplica sobre as opções da coleção o que a requisição definiu só para si. */
export function mergeRunOptions(base: RunOptions, over: RequestOptions | undefined): RunOptions {
  return { ...base, ...clean(over) }
}

/** Descarta as chaves com valor indefinido, que em JSON viram herança. */
export function clean(o: RequestOptions | undefined): RequestOptions {
  if (!o) return {}
  return Object.fromEntries(Object.entries(o).filter(([, v]) => v !== undefined))
}

/** Quantas opções esta requisição sobrescreve. */
export function overrideCount(o: RequestOptions | undefined): number {
  return Object.keys(clean(o)).length
}

export const HTTP_METHODS = [
  'GET',
  'POST',
  'PUT',
  'PATCH',
  'DELETE',
  'HEAD',
  'OPTIONS',
] as const

export const DEFAULT_RUN_OPTIONS: RunOptions = {
  timeoutSeconds: 30,
  followRedirects: true,
  skipTlsVerify: false,
  httpVersion: 'auto',
  cookieJar: false,
}

/**
 * Requisição em branco usada ao criar uma nova. Sem createdAt/updatedAt:
 * um rascunho ainda não existe no servidor, que é quem define esses campos.
 */
export function emptyRequest(collectionId: string, folderId: string | null): Partial<RequestModel> {
  return {
    collectionId,
    folderId,
    name: textos().nucleo.nomesPadrao.novaRequisicao,
    method: 'GET',
    url: '',
    headers: [],
    query: [],
    cookies: [],
    pathVariables: [],
    body: { mode: 'none' },
    auth: { type: 'inherit' },
    scripts: {},
    examples: [],
    options: {},
  }
}
