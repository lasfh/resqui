import { createContext, useContext } from 'react'
import type { MockService, ServiceStatus, ServiceWithStatus } from '@/lib/servicos-types'
import type { AbaAberta, MockCriado, MockTab, ServiceTab, Tab, TesteDoMock } from '@/lib/tabs'
import type {
  Collection,
  Environment,
  Flow,
  GRPCStreamType,
  HistoryEntry,
  KeyValue,
  Mock,
  MockServer,
  OrigemVariavel,
  RequestModel,
  RequestSection,
  RunOptions,
  TreeNode,
  VariavelEmVigor,
} from '@/lib/types'

/**
 * Contratos do workspace divididos por frequência de mudança: `useWorkspace`
 * expõe estado/ações estáveis; `useTabs` expõe as abas (que mudam a cada
 * tecla num rascunho). Variáveis em vigor ficam em `hooks/use-variables.ts`.
 */

/** Uma passagem de uma requisição por um fluxo, com o que vem antes dela. */
export interface CaminhoAteAqui {
  flow: Flow
  /** Passo onde esta requisição aparece; é onde o fluxo para. */
  stepId: string
  /** Quantos passos ligados rodam antes dele. */
  anteriores: number
  /** Não há passo ligado depois: parar aqui é rodar o fluxo inteiro. */
  final: boolean
}

/** Resultado gravado pela geração com IA, consumido por `aposGeracao`. */
export interface GeracaoAplicada {
  /** IDs dos mocks já existentes que foram reescritos. */
  atualizados: string[]
  /** Mocks criados, com a rota de cada um. */
  criados?: MockCriado[]
}

/**
 * Dados e ações estáveis do workspace. Ações sobre abas recebem o id e leem o
 * rascunho atual via ref, evitando recriação a cada tecla digitada.
 */
export interface WorkspaceValue {
  collections: Collection[]
  activeCollection: Collection | null
  activeCollectionId: string | null
  selectCollection: (id: string | null) => void
  tree: TreeNode[]
  loadingTree: boolean

  environments: Environment[]
  activeEnvironmentId: string | null
  setActiveEnvironmentId: (id: string | null) => void
  reloadEnvironments: () => Promise<void>

  /** Opções de execução em vigor para uma coleção; sem coleção, os padrões. */
  runOptionsOf: (collectionId: string | null | undefined) => RunOptions

  /** Variáveis em vigor da coleção aberta; campos de edição leem via `useVariables`. */
  variables: VariavelEmVigor[]
  /** Grava onde a variável já mora; sendo nova, usa ambiente ativo > coleção > globais. */
  setVariable: (name: string, value: string) => Promise<OrigemVariavel | null>
  /** Variáveis globais (já incluídas em `variables`, abaixo dos demais escopos). */
  globals: KeyValue[]
  /** Atualiza as globais em memória após gravação externa (aba Globais, importação). */
  applyGlobals: (variables: KeyValue[]) => void
  /** Relê as globais do servidor. */
  reloadGlobals: () => Promise<void>

  mocks: Mock[]
  reloadMocks: () => Promise<void>
  flows: Flow[]
  reloadFlows: () => Promise<void>
  /** Fluxos que passam por `requestId` com ao menos um passo anterior. */
  caminhosAte: (requestId: string) => CaminhoAteAqui[]
  /** Executa um fluxo até o passo desta aba usando o rascunho atual e exibe a resposta nela. */
  runTabAte: (tabId: string, caminho: CaminhoAteAqui) => Promise<void>
  mockServer: MockServer | null
  reloadMockServer: () => Promise<void>
  /** Reconfigura o servidor mock da coleção ativa; devolve `null` em caso de falha. */
  applyMockServer: (
    patch: Partial<Pick<MockServer, 'enabled' | 'port' | 'seed' | 'proxyEnabled' | 'proxyUrl'>>,
  ) => Promise<MockServer | null>
  /** Abre uma aba de requisição apontada para o mock em `baseUrl` (na coleção do mock). */
  openMockTest: (mock: Mock, baseUrl: string) => void

  setActiveTabId: (id: string) => void
  openRequest: (requestId: string) => Promise<void>
  openNewRequest: (folderId: string | null) => void
  /**
   * Abre um rascunho pré-preenchido (ex.: importação de cURL). Identidade,
   * pasta/coleção e datas de `campos` são ignoradas; retorna `null` sem coleção.
   */
  openDraft: (
    campos: Partial<RequestModel>,
    folderId?: string | null,
    collectionId?: string | null,
  ) => string | null
  openFromHistory: (entry: HistoryEntry) => void
  /**
   * Atualiza o rascunho. Quando receber função, ela deve ser pura (pode rodar
   * mais de uma vez).
   */
  updateDraft: (
    tabId: string,
    patch: Partial<RequestModel> | ((draft: RequestModel) => Partial<RequestModel>),
  ) => void
  /** Leitura pontual do rascunho para ações (não reativa; para renderizar use `useTabs`). */
  draftOf: (tabId: string) => RequestModel | undefined
  /** Define a seção ativa do editor (e `fase` quando estiver em scripts). */
  setTabSection: (
    tabId: string,
    section: RequestSection,
    fase?: 'preRequest' | 'test',
  ) => void
  /** Atualiza o tipo de stream gRPC detectado para a aba (estado transitório). */
  setTabGRPCStreamType: (tabId: string, streamType: GRPCStreamType | undefined) => void
  /** Fecha a aba sem confirmação, encerrando execuções/sessões em andamento. */
  closeTab: (tabId: string) => void
  /** Fecha todas as abas (de todos os tipos), encerrando fluxos e sessões abertas. */
  closeAllTabs: () => void
  /** Move a aba na lista completa (`useTabs().abas`), com índice medido sem a aba movida. */
  moveTab: (tabId: string, paraIndice: number) => void
  /** Salva a aba (qualquer tipo). */
  saveTab: (tabId: string) => Promise<void>
  /**
   * Envia a requisição da aba. `skipScripts` ignora todos os scripts (coleção,
   * pastas e requisição); não se aplica a WebSocket.
   */
  runTab: (tabId: string, opcoes?: { skipScripts?: boolean; grpcStreaming?: boolean }) => Promise<void>
  /** Interrompe o fluxo ou fecha a sessão; preserva o que já chegou. */
  stopTab: (tabId: string) => void
  /** Envia texto pela sessão WebSocket/gRPC da aba. */
  sendMessage: (tabId: string, texto: string) => void
  /** Finaliza o envio do cliente em streams gRPC (half-close). */
  endStream: (tabId: string) => void

  reloadCollections: () => Promise<void>
  reloadTree: () => Promise<void>
  createCollection: (name: string) => Promise<void>
  renameCollection: (id: string, name: string) => Promise<void>
  /** Grava a descrição da coleção (texto vazio apaga). */
  setCollectionDescription: (id: string, description: string) => Promise<void>
  deleteCollection: (id: string) => Promise<void>
  createFolder: (parentId: string | null, name: string) => Promise<void>
  renameFolder: (id: string, name: string) => Promise<void>
  /** Grava a descrição da pasta (texto vazio apaga). */
  setFolderDescription: (id: string, description: string) => Promise<void>
  /** Exclui a pasta e seu conteúdo, fechando as abas das requisições dela. */
  deleteFolder: (id: string) => Promise<void>
  /** Renomeia a requisição salva e, se aberta, a aba correspondente. */
  renameRequest: (id: string, name: string) => Promise<void>
  deleteRequest: (id: string) => Promise<void>
  duplicateRequest: (id: string) => Promise<void>
  moveNode: (node: TreeNode, targetFolderId: string | null, position: number) => Promise<void>
  /** Aplica a versão devolvida pelo servidor ao gravar exemplos, preservando o restante do rascunho. */
  applyServerRequest: (request: RequestModel) => void
  /** Marca como confiável uma coleção criada via MCP (só pela interface). */
  trustCollection: (id: string) => Promise<void>
  /** Desvincula a coleção sincronizada do arquivo (sem apagá-lo). Retorna se deu certo. */
  unlinkCollection: (id: string) => Promise<boolean>
  /** Descarta edições locais numa aba sincronizada ("Restaurar do arquivo"). */
  restoreFromFile: (tabId: string) => void

  // --- abas de mock ---

  /** Abre (ou traz para a frente) a aba de um mock salvo sem trocar a coleção ativa. */
  openMock: (mock: Mock) => void
  /** Abre um mock novo na coleção ativa; retorna `null` se não houver coleção. */
  openNewMock: (campos?: Partial<Mock>) => string | null
  /** Atualiza o rascunho de mock (função deve ser pura). Limpa erro do último teste ao editar código. */
  updateMockDraft: (tabId: string, patch: Partial<Mock> | ((draft: Mock) => Partial<Mock>)) => void
  /** Leitura pontual do rascunho de mock (não reativa). */
  mockDraftOf: (tabId: string) => Mock | undefined
  /** Atualiza o estado da área "Testar" na aba de mock. */
  setMockTest: (tabId: string, patch: Partial<TesteDoMock>) => void
  /** Atualiza o segundo painel exibido na aba de mock (`principal` ou chat IA). */
  setMockTab: (tabId: string, patch: Partial<Pick<MockTab, 'painel'>>) => void
  /**
   * Salva o mock na coleção dele (pode não ser a ativa). Em mock novo troca o
   * id da aba para `mock:<id>`. Retorna `null` se inválido ou já estiver salvando.
   */
  saveMock: (tabId: string) => Promise<Mock | null>
  /** Salva o mock, garante o servidor mock da coleção dele no ar e abre aba de teste. */
  saveAndTestMock: (tabId: string) => Promise<void>
  /** Exclui o mock, fecha a aba dele e relê a lista. */
  deleteMock: (mockId: string) => Promise<void>
  /** Atualiza apenas `enabled` no servidor e relê a lista. */
  setMockEnabled: (mockId: string, enabled: boolean) => Promise<void>
  /**
   * Atualiza ou substitui a aba de mock após a geração com IA (reescrita do
   * mock atual ou criação na mesma rota de um mock novo).
   */
  aposGeracao: (tabId: string, aplicado: GeracaoAplicada) => Promise<void>
  /**
   * Resolve renomeações de id (`mock:novo:N` → `mock:<id>`, `draft:N` → `<id>`)
   * sem depender de `abasRef` estar atualizado durante o render.
   */
  idEmVigor: (tabId: string) => string

  // --- serviços em contêiner ---

  servicos: ServiceWithStatus[]
  servicosDaColecao: string | null
  /** Falso quando o servidor responde 503/404 para serviços em contêiner. */
  servicosDisponiveis: boolean
  reloadServicos: () => Promise<void>
  /** Propaga para a barra lateral o estado recebido ao vivo pelo SSE da aba. */
  atualizarStatusDoServico: (status: ServiceStatus) => void
  /** Abre (ou foca) a aba de um serviço salvo, lendo os arquivos completos do servidor. */
  openService: (serviceId: string) => Promise<void>
  /** Abre a aba de um serviço novo na coleção ativa; retorna `null` sem coleção ativa. */
  openNewService: () => string | null
  /** Altera o rascunho de uma aba de serviço (função deve ser pura). */
  updateServiceDraft: (
    tabId: string,
    patch: Partial<MockService> | ((draft: MockService) => Partial<MockService>),
  ) => void
  /** Atualiza metadados de tela da aba de serviço (arquivo, painel, cartões, chat IA). */
  setServiceTab: (
    tabId: string,
    patch: Partial<Pick<ServiceTab, 'arquivo' | 'painel' | 'escolhendo' | 'comIA'>>,
  ) => void
  /** Leitura pontual do rascunho de serviço (não reativa). */
  serviceDraftOf: (tabId: string) => MockService | undefined
  /** Salva o serviço (valida antes via `problemasDoServico`). Em serviço novo troca o id para `servico:<id>`. */
  saveService: (tabId: string) => Promise<MockService | null>
  /** Remove o serviço, para o contêiner/imagens e fecha a aba. */
  deleteService: (serviceId: string) => Promise<boolean>
  /** Liga ou desliga o serviço no servidor; devolve `null` em caso de recusa. */
  setServiceEnabled: (serviceId: string, enabled: boolean) => Promise<ServiceStatus | null>
  /** Aprova e liga o serviço importado; devolve `null` em caso de recusa. */
  approveService: (serviceId: string) => Promise<ServiceStatus | null>
  /** Confere 404 vindo do SSE; fecha a aba ou converte em serviço novo se houver edição. */
  servicoSumiu: (serviceId: string) => Promise<void>
  /** Atualiza a aba aberta quando o serviço é gravado fora dela (ex.: geração com IA). */
  servicoGravadoFora: (servico: MockService) => void
  /** Converte a aba de serviço novo na aba do serviço criado pela IA, preservando o chat. */
  servicoCriadoNaAba: (tabId: string, servico: MockService) => void
}

/**
 * Abas abertas (muda a cada tecla num rascunho ou evento de fluxo).
 * `tabs`/`activeTabId`/`activeTab` expõem apenas abas de requisição.
 */
export interface TabsValue {
  tabs: Tab[]
  activeTabId: string | null
  activeTab: Tab | null
  abas: AbaAberta[]
  abaAtiva: AbaAberta | null
}

export const WorkspaceContext = createContext<WorkspaceValue | null>(null)

export const TabsContext = createContext<TabsValue | null>(null)

export function useWorkspace(): WorkspaceValue {
  const ctx = useContext(WorkspaceContext)
  // texto-fixo: erro de programação, nunca chega à tela
  if (!ctx) throw new Error('useWorkspace precisa estar dentro de WorkspaceProvider')
  return ctx
}

export function useTabs(): TabsValue {
  const ctx = useContext(TabsContext)
  // texto-fixo: erro de programação, nunca chega à tela
  if (!ctx) throw new Error('useTabs precisa estar dentro de WorkspaceProvider')
  return ctx
}
