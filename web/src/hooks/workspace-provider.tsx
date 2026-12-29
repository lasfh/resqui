import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { toast } from 'sonner'
import { VariablesContext, type VariablesValue } from '@/hooks/use-variables'
import {
  TabsContext,
  WorkspaceContext,
  type TabsValue,
  type WorkspaceValue,
} from '@/hooks/use-workspace'
import { reportError } from '@/hooks/workspace/feedback'
import { textos } from '@/i18n'
import { useExecution } from '@/hooks/workspace/use-execution'
import { useMocksAndFlows } from '@/hooks/workspace/use-mocks-and-flows'
import { injetarStatus } from '@/hooks/workspace/use-servico-ao-vivo'
import { armazemDoChat } from '@/hooks/use-chat-de-ia'
import { useServicos } from '@/hooks/workspace/use-servicos'
import { api, ApiError } from '@/lib/api'
import { apiServicos } from '@/lib/api-servicos'
import { esquecerConsole } from '@/lib/console-do-servico'
import { paraEnvioDoServico, problemaDosArquivos, problemasDoServico } from '@/lib/servicos'
import type { MockService, ServiceStatus } from '@/lib/servicos-types'
import { apiGlobais, listarDinamicas } from '@/lib/api-globals'
import { VARIAVEIS_DINAMICAS } from '@/lib/dynamic-vars'
import { incorporacao, type MudancasDaColecao } from '@/lib/incorporacao'
import { nomeLivreDeMock } from '@/lib/mock-codigo'
import { paraEnvio, paraGravar } from '@/lib/request-model'
import {
  abaComServicoLigado,
  abaDeMockNovo,
  abaDeServicoNovo,
  abaDepoisDeSalvar,
  abaDepoisDeSalvarServico,
  abaDoMock,
  abaDoServico,
  abaDoServicoCriadoPelaIA,
  ativaDepoisDeFechar,
  colecaoDaAba,
  ehAbaDeMock,
  ehAbaDeRequisicao,
  abaSemServico,
  ehAbaDeServico,
  ehMockNovo,
  ehServicoNovo,
  idDaAbaDeMock,
  idDaAbaDeServico,
  idDeMockNovo,
  idDeRascunho,
  idDeServicoNovo,
  idEmVigor,
  maiorMockNovo,
  maiorRascunho,
  maiorServicoNovo,
  mockCriadoNaRota,
  mockEditado,
  mockIdDaAba,
  paraBancada,
  reconciliarAbasDeMock,
  recusaDoSalvar,
  servicoEditado,
  servicoIdDaAba,
  trocarPelaVersaoGravada,
  type AbaAberta,
  type MockTab,
  type ServiceTab,
  type Tab,
} from '@/lib/tabs'
import { requisicaoDoTesteDoMock } from '@/lib/mock-codigo'
import {
  arquivoDaFonte,
  colecaoDepoisDaRestauracao,
  reconciliarAbas,
  restaurarDoArquivo,
  temMudancas,
} from '@/lib/sincronizada'
import {
  DEFAULT_RUN_OPTIONS,
  colecaoConfiavel,
  colecaoSomenteLeitura,
  emptyRequest,
  type Collection,
  type Environment,
  type HistoryEntry,
  type KeyValue,
  type Mock,
  type OrigemVariavel,
  type RequestModel,
  type TreeNode,
  type VariableRef,
} from '@/lib/types'
import { cadeiaDePastas } from '@/lib/heranca'
import { requisicoesDoEscopo } from '@/lib/tree'
import { variaveisEmVigor } from '@/lib/variables'
import { gravarMockDaAba, versoesDosMocks } from '@/hooks/workspace/abas-de-mock'
import { gravadorDaBancada } from '@/hooks/workspace/bancada'
import { restaurarAbas } from '@/hooks/workspace/restauracao'
import {
  aplicarRequisicaoDoServidor,
  avisosComoTexto,
  prontaParaEditar,
  renomearRequisicaoDaAba,
} from '@/hooks/workspace/requisicao-do-servidor'

const COLLECTION_KEY = 'resqui.collection'
const ENV_KEY = 'resqui.environment'

function readStored(key: string): string | null {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

function writeStored(key: string, value: string | null) {
  try {
    if (value === null) localStorage.removeItem(key)
    else localStorage.setItem(key, value)
  } catch {
    // preferência não persistida; não afeta a sessão atual
  }
}

/**
 * Gerencia o estado global e provê `WorkspaceContext`, `TabsContext` e
 * `VariablesContext`. Lógica autônoma (execução, mocks/fluxos, serviços)
 * vive em `hooks/workspace/`.
 */
export function WorkspaceProvider({ children }: { children: ReactNode }) {
  const [collections, setCollections] = useState<Collection[]>([])
  // Coleção pedida pelo host (`?collection=` ou `open-collection`); vence a da
  // sessão anterior e impede que a restauração assíncrona a sobrescreva.
  const [colecaoInicial] = useState(() => incorporacao().colecaoInicial)
  const colecaoPedida = useRef<string | null>(colecaoInicial)
  const [activeCollectionId, setActiveCollectionId] = useState<string | null>(
    () => colecaoInicial ?? readStored(COLLECTION_KEY),
  )
  const [tree, setTree] = useState<TreeNode[]>([])
  const [loadingTree, setLoadingTree] = useState(false)

  const [environments, setEnvironments] = useState<Environment[]>([])
  const [activeEnvironmentId, setActiveEnvironmentIdState] = useState<string | null>(
    readStored(ENV_KEY),
  )
  const [globals, setGlobals] = useState<KeyValue[]>([])
  // Lista embutida serve de fallback até `listarDinamicas()` responder.
  const [dinamicas, setDinamicas] = useState<readonly string[]>(VARIAVEIS_DINAMICAS)

  // Barra unificada de todos os tipos de aba (requisição, mock, serviço).
  const [abas, setAbas] = useState<AbaAberta[]>([])
  const [activeTabId, setActiveTabId] = useState<string | null>(null)
  const tabs = useMemo(() => abas.filter(ehAbaDeRequisicao), [abas])
  const draftCounter = useRef(0)
  const mockNovoCounter = useRef(0)
  const servicoNovoCounter = useRef(0)
  // Bloqueia gravação da bancada antes da restauração inicial para não apagar abas salvas.
  const bancadaCarregada = useRef(false)
  // Estado correspondente para disparar reconciliações adiadas após o commit das abas.
  const [abasRestauradas, setAbasRestauradas] = useState(false)
  const sincronizacoesAdiadas = useRef(new Set<string>())
  // Refs permitem que ações leiam o estado atual sem se recriarem a cada tecla.
  const abasRef = useRef(abas)
  const tabsRef = useRef(tabs)
  // Atualizado no mesmo layout effect de `abasRef` para evitar janela onde
  // `bancadaCarregada` já é true mas `abasRef` ainda não recebeu as abas restauradas.
  const abasNaTela = useRef(false)
  useLayoutEffect(() => {
    abasRef.current = abas
    tabsRef.current = tabs
    abasNaTela.current = abasRestauradas
  }, [abas, tabs, abasRestauradas])
  const collectionsRef = useRef(collections)
  const activeCollectionIdRef = useRef(activeCollectionId)
  useLayoutEffect(() => {
    collectionsRef.current = collections
    activeCollectionIdRef.current = activeCollectionId
  }, [collections, activeCollectionId])

  const activeCollection = useMemo(
    () => collections.find((c) => c.id === activeCollectionId) ?? null,
    [collections, activeCollectionId],
  )
  const abaAtiva = useMemo(
    () => abas.find((t) => t.id === activeTabId) ?? null,
    [abas, activeTabId],
  )
  const activeTab = abaAtiva && ehAbaDeRequisicao(abaAtiva) ? abaAtiva : null

  /** Relê a lista de coleções e a devolve; nula quando a leitura falhou (já avisada). */
  const carregarColecoes = useCallback(async (): Promise<Collection[] | null> => {
    try {
      const list = await api.collections.list()
      setCollections(list)
      setActiveCollectionId((current) => {
        if (current && list.some((c) => c.id === current)) return current
        return list[0]?.id ?? null
      })
      return list
    } catch (err) {
      reportError(err, textos().nucleo.workspace.carregarColecoes)
      return null
    }
  }, [])

  const reloadCollections = useCallback(async () => {
    await carregarColecoes()
  }, [carregarColecoes])

  /** Relê a árvore, descartando a resposta se a coleção ativa mudou no meio. */
  const carregarArvore = useCallback(async (id: string | null) => {
    if (!id) {
      setTree([])
      return
    }
    setLoadingTree(true)
    try {
      const arvore = await api.collections.tree(id)
      if (activeCollectionIdRef.current === id) setTree(arvore)
    } catch (err) {
      reportError(err, textos().nucleo.workspace.carregarColecao)
      if (activeCollectionIdRef.current === id) setTree([])
    } finally {
      setLoadingTree(false)
    }
  }, [])

  const reloadTree = useCallback(
    () => carregarArvore(activeCollectionId),
    [carregarArvore, activeCollectionId],
  )

  const reloadEnvironments = useCallback(async () => {
    if (!activeCollectionId) {
      setEnvironments([])
      setActiveEnvironmentIdState(null)
      return
    }
    try {
      const list = await api.environments.list(activeCollectionId)
      setEnvironments(list)
      setActiveEnvironmentIdState((current) => {
        if (current && list.some((e) => e.id === current)) return current
        // Com ambientes cadastrados, mantém sempre um selecionado.
        return list[0]?.id ?? null
      })
    } catch (err) {
      reportError(err, textos().nucleo.workspace.carregarAmbientes)
    }
  }, [activeCollectionId])

  useEffect(() => {
    void reloadCollections()
  }, [reloadCollections])

  const reloadGlobals = useCallback(async () => {
    try {
      const g = await apiGlobais.get()
      setGlobals(g.variables ?? [])
    } catch {
      // Sem as globais, a sugestão e o realce mostram menos; a execução, que
      // as lê no servidor, não depende disto.
    }
  }, [])

  useEffect(() => {
    void reloadGlobals()
    let vivo = true
    listarDinamicas()
      .then((nomes) => {
        if (vivo && nomes.length > 0) setDinamicas(nomes)
      })
      .catch(() => {
        // fica a lista embutida
      })
    return () => {
      vivo = false
    }
  }, [reloadGlobals])

  // Recarrega ao trocar de coleção: os ambientes são de uma coleção só.
  useEffect(() => {
    void reloadEnvironments()
  }, [reloadEnvironments])

  useEffect(() => {
    void reloadTree()
  }, [reloadTree])

  // Restaura as abas de onde a sessão anterior parou.
  useEffect(() => {
    let vivo = true
    void (async () => {
      try {
        // A lista de coleções identifica quais são sincronizadas (somente leitura).
        const [salva, lista] = await Promise.all([
          api.workspace.get(),
          api.collections.list().catch((): Collection[] => []),
        ])
        const sincronizadas = new Set(lista.filter(colecaoSomenteLeitura).map((c) => c.id))
        const { abas: restauradas, saidas, soltas, mocksSoltos, servicosSoltos, renomeadas } = await restaurarAbas(
          { ...api, services: apiServicos },
          salva.tabs,
          sincronizadas,
        )
        if (!vivo) return
        const s = textos().nucleo.sincronizada
        for (const nome of saidas) toast.warning(s.requisicaoSaiu(nome))
        for (const nome of soltas) toast.warning(s.requisicaoSaiuRascunho(nome))
        for (const nome of mocksSoltos) toast.warning(textos().nucleo.workspace.mockSaiuRascunho(nome))
        for (const nome of servicosSoltos) toast.warning(textos().servicos.workspace.saiuRascunho(nome))
        setAbas(restauradas)
        const guardada = renomeadas.get(salva.activeTabId) ?? salva.activeTabId
        const idAtiva = restauradas.some((t) => t.id === guardada)
          ? guardada
          : (restauradas[0]?.id ?? null)
        setActiveTabId(idAtiva)

        // Sincroniza a coleção da barra lateral com a aba ativa, salvo pedido explícito do host.
        const ativa = restauradas.find((t) => t.id === idAtiva)
        const daAba = colecaoDepoisDaRestauracao(colecaoPedida.current, ativa?.draft.collectionId)
        if (daAba) setActiveCollectionId(daAba)

        // Retoma contadores para não colidir com ids restaurados.
        draftCounter.current = maiorRascunho(restauradas)
        mockNovoCounter.current = maiorMockNovo(restauradas)
        servicoNovoCounter.current = maiorServicoNovo(restauradas)
      } catch (err) {
        reportError(err, textos().nucleo.workspace.restaurarAbas)
      } finally {
        if (vivo) {
          bancadaCarregada.current = true
          setAbasRestauradas(true)
        }
      }
    })()
    return () => {
      vivo = false
    }
  }, [])

  // Grava a bancada. O atraso junta as teclas de uma edição numa gravação só,
  // e o gravador não regrava o que não mudou nela — o "Testar" de um mock e a
  // resposta de uma requisição mudam as abas sem mudar a bancada.
  const [gravarBancada] = useState(() => gravadorDaBancada((bancada) => api.workspace.save(bancada)))
  useEffect(() => {
    if (!bancadaCarregada.current) return
    const timer = setTimeout(() => gravarBancada(paraBancada(abas, activeTabId)), 400)
    return () => clearTimeout(timer)
  }, [abas, activeTabId, gravarBancada])

  useEffect(() => writeStored(COLLECTION_KEY, activeCollectionId), [activeCollectionId])
  useEffect(() => writeStored(ENV_KEY, activeEnvironmentId), [activeEnvironmentId])

  const {
    mocks,
    mocksDaColecao,
    reloadMocks,
    flows,
    reloadFlows,
    caminhosAte,
    mockServer,
    reloadMockServer,
    applyMockServer: aplicarServidorMock,
    servidorNoAr,
  } = useMocksAndFlows(activeCollectionId)
  const mocksRef = useRef({ collectionId: mocksDaColecao, mocks })
  useEffect(() => {
    mocksRef.current = { collectionId: mocksDaColecao, mocks }
  }, [mocksDaColecao, mocks])

  const {
    servicos,
    servicosDaColecao,
    servicosDisponiveis,
    reloadServicos,
    atualizarStatus: atualizarStatusDoServico,
  } = useServicos(activeCollectionId)
  const servicosRef = useRef(servicos)
  useEffect(() => {
    servicosRef.current = servicos
  }, [servicos])

  /** Ligar/desligar o servidor mock altera o estado dos serviços; relê a lista em seguida. */
  const applyMockServer = useCallback<WorkspaceValue['applyMockServer']>(
    async (patch) => {
      const atual = await aplicarServidorMock(patch)
      void reloadServicos()
      return atual
    },
    [aplicarServidorMock, reloadServicos],
  )

  const setActiveEnvironmentId = useCallback(
    (id: string | null) => setActiveEnvironmentIdState(id),
    [],
  )

  const selectCollection = useCallback((id: string | null) => setActiveCollectionId(id), [])

  const activeEnvironment = useMemo(
    () => environments.find((e) => e.id === activeEnvironmentId) ?? null,
    [environments, activeEnvironmentId],
  )

  // Exclui globais em coleções não confiáveis, espelhando a execução no servidor.
  const globaisEmVigor = colecaoConfiavel(activeCollection) ? globals : undefined
  const variables = useMemo(
    () =>
      variaveisEmVigor({
        globais: globaisEmVigor,
        colecao: activeCollection?.variables,
        ambiente: activeEnvironment?.variables,
      }),
    [globaisEmVigor, activeCollection, activeEnvironment],
  )

  const setVariable = useCallback(
    async (name: string, value: string): Promise<OrigemVariavel | null> => {
      const chave = name.trim()
      if (!chave) return null

      // Edição mantém o escopo atual; criação usa ambiente > coleção > globais.
      const atual = variables.find((v) => v.name === chave)?.origin
      const alvo: OrigemVariavel | null =
        atual === 'global' || atual === 'ambiente' || atual === 'coleção'
          ? atual
          : activeEnvironment
            ? 'ambiente'
            : activeCollection
              ? 'coleção'
              : 'global'
      // Usa PATCH para não sobrescrever outras chaves gravadas concorrentemente.
      const linha = [{ key: chave, value, enabled: true }]

      try {
        if (alvo === 'ambiente' && activeEnvironment) {
          const r = await api.environments.patchVariables(activeEnvironment.id, linha)
          setEnvironments((prev) =>
            prev.map((e) => (e.id === activeEnvironment.id ? { ...e, variables: r.variables } : e)),
          )
          return 'ambiente'
        }
        if (alvo === 'coleção' && activeCollection) {
          const r = await api.collections.patchVariables(activeCollection.id, linha)
          setCollections((prev) =>
            prev.map((c) => (c.id === activeCollection.id ? { ...c, variables: r.variables } : c)),
          )
          return 'coleção'
        }
        if (alvo === 'global') {
          const r = await apiGlobais.patch(linha)
          setGlobals(r.variables)
          return 'global'
        }
        return null
      } catch (err) {
        reportError(err, textos().nucleo.workspace.salvarVariavel)
        return null
      }
    },
    [variables, activeCollection, activeEnvironment],
  )

  /**
   * Relê os escopos em que os scripts de uma execução gravaram. Sem isso a
   * tela seguiria mostrando — e sugerindo — o valor de antes do script.
   */
  const recarregarVariaveis = useCallback(
    (mudancas: VariableRef[]) => {
      const escopos = new Set(mudancas.map((m) => m.scope))
      if (escopos.has('collection')) void reloadCollections()
      if (escopos.has('environment')) void reloadEnvironments()
      if (escopos.has('globals')) void reloadGlobals()
      // `local` não é guardado: morre com a execução.
    },
    [reloadCollections, reloadEnvironments, reloadGlobals],
  )

  const runOptionsOf = useCallback(
    (collectionId: string | null | undefined) =>
      collections.find((c) => c.id === collectionId)?.options ?? DEFAULT_RUN_OPTIONS,
    [collections],
  )

  /**
   * Mapa antigo → novo de ids trocados ao salvar ou gerar. Permite que eventos
   * em voo (com o id antigo) encontrem a aba atual e que `useExecution`
   * localize o envio original pelo id novo.
   */
  const renomeadas = useRef(new Map<string, string>())
  const renomear = useCallback((antigo: string, novo: string) => {
    if (antigo === novo) return
    renomeadas.current.set(antigo, novo)
    // Move o histórico do chat de IA junto com o novo id persistido.
    armazemDoChat.moverDono(antigo, novo)
  }, [])

  /**
   * Segue a cadeia de `renomeadas` sem consultar `abasRef`, pois pode ser
   * chamado durante o render antes do commit atualizar a ref.
   */
  const idDeAgora = useCallback((tabId: string) => {
    let id = tabId
    // Limite de passos evita laço infinito caso surja ciclo.
    for (let passos = 0; passos < 16; passos++) {
      const novo = renomeadas.current.get(id)
      if (!novo) break
      id = novo
    }
    return id
  }, [])

  /** Troca uma aba de serviço pelo que `muda` devolver; noutro tipo (ou id que sumiu), nada. */
  const mudarAbaDeServico = useCallback((tabId: string, muda: (aba: ServiceTab) => ServiceTab) => {
    setAbas((prev) => {
      const id = idEmVigor(prev, tabId, renomeadas.current)
      let mudou = false
      const proximo = prev.map((t) => {
        if (t.id !== id || !ehAbaDeServico(t)) return t
        const nova = muda(t)
        mudou ||= nova !== t
        return nova
      })
      return mudou ? proximo : prev
    })
  }, [])

  /** Muda campos de uma aba de requisição; numa de mock (ou id que sumiu), nada. */
  const patchTab = useCallback((tabId: string, patch: Partial<Tab>) => {
    setAbas((prev) => {
      const id = idEmVigor(prev, tabId, renomeadas.current)
      return prev.map((t) => (t.id === id && ehAbaDeRequisicao(t) ? { ...t, ...patch } : t))
    })
  }, [])

  /** Troca uma aba de mock pelo que `muda` devolver; numa de requisição (ou id que sumiu), nada. */
  const mudarAbaDeMock = useCallback((tabId: string, muda: (aba: MockTab) => MockTab) => {
    setAbas((prev) => {
      const id = idEmVigor(prev, tabId, renomeadas.current)
      let mudou = false
      const proximo = prev.map((t) => {
        if (t.id !== id || !ehAbaDeMock(t)) return t
        const nova = muda(t)
        mudou ||= nova !== t
        return nova
      })
      // Nada mudou: a mesma lista, e ninguém redesenha.
      return mudou ? proximo : prev
    })
  }, [])

  const openRequest = useCallback(async (requestId: string) => {
    if (abasRef.current.some((t) => t.id === requestId)) {
      setActiveTabId(requestId)
      return
    }
    try {
      const req = prontaParaEditar(await api.requests.get(requestId))
      const nova: Tab = {
        id: req.id,
        draft: req,
        saved: req,
        response: null,
        running: false,
        section: 'params',
      }
      // Evita duplicar aba quando dois cliques chegam antes do primeiro render.
      setAbas((prev) => (prev.some((t) => t.id === req.id) ? prev : [...prev, nova]))
      setActiveTabId(req.id)
    } catch (err) {
      reportError(err, textos().nucleo.workspace.abrirRequisicao)
    }
  }, [])

  const openDraft = useCallback(
    (
      campos: Partial<RequestModel> = {},
      folderId: string | null = null,
      collectionId: string | null = null,
    ): string | null => {
      // Coleção explícita vence a ativa (ex.: testar mock de outra coleção).
      const colecao = collectionId || activeCollectionId
      if (!colecao) {
        toast.error(textos().nucleo.workspace.crieOuSelecioneColecao)
        return null
      }
      draftCounter.current += 1
      const id = idDeRascunho(draftCounter.current)
      // Ignora metadados de origem para não zerar coleção/pasta do novo rascunho.
      const {
        id: _id,
        collectionId: _colecao,
        folderId: _pasta,
        position: _posicao,
        createdAt: _criada,
        updatedAt: _alterada,
        ...conteudo
      } = campos
      const draft = prontaParaEditar({
        ...emptyRequest(colecao, folderId),
        ...conteudo,
        id,
        position: 0,
      } as RequestModel)
      setAbas((prev) => [
        ...prev,
        { id, draft, saved: null, response: null, running: false, section: 'params' },
      ])
      setActiveTabId(id)
      return id
    },
    [activeCollectionId],
  )

  const openNewRequest = useCallback(
    (folderId: string | null) => {
      openDraft({}, folderId)
    },
    [openDraft],
  )

  const openMockTest = useCallback(
    (mock: Mock, baseUrl: string) => {
      const bruto = mock.path.startsWith('/') ? mock.path : `/${mock.path}`
      // Substitui placeholders `{{nome}}` não definidos na coleção ativa para não
      // marcá-los como indefinidos; em mocks de outra coleção todos são substituídos.
      const daAtiva = mock.collectionId === activeCollectionId
      const definidas = new Set(daAtiva ? variables.map((v) => v.name) : [])
      const caminho = bruto.replace(/\{\{([^{}/]*)\}\}/g, (inteiro, nome: string) =>
        definidas.has(nome.trim()) ? inteiro : '1',
      )
      // `requisicaoDoTesteDoMock` fixa `X-Resqui-Mock` e escolhe esquema/headers para WS/SSE.
      const { url, headers } = requisicaoDoTesteDoMock(mock, baseUrl, caminho)
      openDraft(
        {
          name: textos().nucleo.nomesPadrao.testarMock(mock.name || caminho),
          method: mock.method,
          url,
          headers: headers.map(([key, value]) => ({ key, value, enabled: true })),
        },
        null,
        mock.collectionId,
      )
    },
    [openDraft, variables, activeCollectionId],
  )

  const openFromHistory = useCallback(
    (entry: HistoryEntry) => {
      // A URL do histórico é a que foi de fato enviada, com a query embutida;
      // normalizarQuery a reparte entre o campo e a aba Params.
      openDraft({
        name: entry.name || textos().nucleo.nomesPadrao.doHistorico,
        method: entry.method,
        url: entry.url,
      })
    },
    [openDraft],
  )

  const updateDraft = useCallback<WorkspaceValue['updateDraft']>((tabId, patch) => {
    setAbas((prev) => {
      const id = idEmVigor(prev, tabId, renomeadas.current)
      return prev.map((t) => {
        if (t.id !== id || !ehAbaDeRequisicao(t)) return t
        const campos = typeof patch === 'function' ? patch(t.draft) : patch
        return { ...t, draft: { ...t.draft, ...campos } }
      })
    })
  }, [])

  const draftOf = useCallback(
    (tabId: string) => tabsRef.current.find((t) => t.id === tabId)?.draft,
    [],
  )

  const setTabSection = useCallback<WorkspaceValue['setTabSection']>((tabId, section, fase) => {
    setAbas((prev) => {
      const id = idEmVigor(prev, tabId, renomeadas.current)
      return prev.map((t) => {
        if (t.id !== id || !ehAbaDeRequisicao(t)) return t
        return fase ? { ...t, section, scriptPhase: fase } : { ...t, section }
      })
    })
  }, [])

  // A execução enxerga só as abas de requisição: uma de mock não se envia.
  const { runTab, runTabAte, stopTab, sendMessage, endStream, encerrar, encerrarTodas } = useExecution({
    tabs: tabsRef,
    patchTab,
    renomeadas,
    environmentId: activeEnvironmentId,
    aoMudarVariaveis: recarregarVariaveis,
  })

  const setTabGRPCStreamType = useCallback<WorkspaceValue['setTabGRPCStreamType']>(
    (tabId, streamType) => {
      patchTab(tabId, { grpcStreamType: streamType })
    },
    [patchTab],
  )

  /**
   * Fecha as abas correspondentes a `sai` (de todos os tipos), encerrando o
   * que corria nelas e elegendo a vizinha como ativa (`ativaDepoisDeFechar`).
   */
  const fecharAbas = useCallback(
    (sai: (aba: AbaAberta) => boolean) => {
      for (const aba of abasRef.current) if (sai(aba)) encerrar(aba.id)
      setAbas((prev) => {
        const next = prev.filter((t) => !sai(t))
        if (next.length === prev.length) return prev
        setActiveTabId((current) => ativaDepoisDeFechar(prev, next, current))
        return next
      })
    },
    [encerrar],
  )

  const closeTab = useCallback(
    (tabId: string) => {
      encerrar(tabId)
      fecharAbas((t) => t.id === tabId)
      // Chats de rascunho existem apenas em memória; de itens salvos são preservados.
      if (ehMockNovo(tabId) || ehServicoNovo(tabId)) armazemDoChat.esquecer(tabId)
    },
    [encerrar, fecharAbas],
  )

  const closeAllTabs = useCallback(() => {
    encerrarTodas()
    setAbas([])
    setActiveTabId(null)
  }, [encerrarTodas])

  const moveTab = useCallback((tabId: string, paraIndice: number) => {
    setAbas((prev) => {
      const de = prev.findIndex((t) => t.id === tabId)
      if (de === -1) return prev
      // O destino é medido na lista sem a aba arrastada, então o índice já
      // chega ajustado por quem chama; aqui só falta mantê-lo dentro da lista.
      const para = Math.max(0, Math.min(prev.length - 1, paraIndice))
      if (de === para) return prev

      const proximo = [...prev]
      const [movida] = proximo.splice(de, 1)
      proximo.splice(para, 0, movida)
      return proximo
    })
  }, [])

  /** Recusa antecipadamente ações em coleções sincronizadas (o servidor garante via 403). */
  const recusarSeSomenteLeitura = useCallback(
    (collectionId: string | null | undefined, motivo?: string): boolean => {
      const colecao = collectionsRef.current.find((c) => c.id === collectionId)
      if (!colecaoSomenteLeitura(colecao)) return false
      toast.warning(motivo ?? textos().nucleo.sincronizada.acaoBloqueada)
      return true
    },
    [],
  )

  // --- abas de mock ---

  const openMock = useCallback((mock: Mock) => {
    const id = idDaAbaDeMock(mock.id)
    // A aba que já existe vem para a frente como está: o rascunho é dela, e a
    // versão do servidor chega pela conciliação.
    setAbas((prev) => (prev.some((t) => t.id === id) ? prev : [...prev, abaDoMock(mock)]))
    setActiveTabId(id)
  }, [])

  const openNewMock = useCallback(
    (campos: Partial<Mock> = {}): string | null => {
      if (!activeCollectionId) {
        toast.error(textos().nucleo.workspace.crieOuSelecioneColecao)
        return null
      }
      mockNovoCounter.current += 1
      const id = idDeMockNovo(mockNovoCounter.current)
      const base = campos.name?.trim() || textos().nucleo.nomesPadrao.novoMock
      setAbas((prev) => {
        const ocupados: string[] = []
        if (mocksRef.current.collectionId === activeCollectionId) {
          for (const m of mocksRef.current.mocks) ocupados.push(m.name)
        }
        for (const t of prev) {
          if (ehAbaDeMock(t) && t.draft.collectionId === activeCollectionId) ocupados.push(t.draft.name)
        }
        const name = nomeLivreDeMock(base, ocupados)
        return [...prev, abaDeMockNovo(id, activeCollectionId, { ...campos, name })]
      })
      setActiveTabId(id)
      return id
    },
    [activeCollectionId],
  )

  const updateMockDraft = useCallback<WorkspaceValue['updateMockDraft']>(
    (tabId, patch) => mudarAbaDeMock(tabId, (aba) => mockEditado(aba, patch)),
    [mudarAbaDeMock],
  )

  const mockDraftOf = useCallback((tabId: string): Mock | undefined => {
    const aba = abasRef.current.find((t) => t.id === tabId)
    return aba && ehAbaDeMock(aba) ? aba.draft : undefined
  }, [])

  const setMockTest = useCallback<WorkspaceValue['setMockTest']>(
    (tabId, patch) => mudarAbaDeMock(tabId, (aba) => ({ ...aba, teste: { ...aba.teste, ...patch } })),
    [mudarAbaDeMock],
  )

  const setMockTab = useCallback<WorkspaceValue['setMockTab']>(
    (tabId, patch) =>
      mudarAbaDeMock(tabId, (aba) => ((patch.painel ?? 'principal') === (aba.painel ?? 'principal') ? aba : { ...aba, ...patch })),
    [mudarAbaDeMock],
  )

  // Evita criação duplicada em duplo Ctrl/Cmd+S. Em requisições já salvas não
  // bloqueia para não descartar edições feitas entre os dois envios.
  const salvandoAba = useRef(new Set<string>())

  const saveMock = useCallback(
    async (tabId: string): Promise<Mock | null> => {
      const aba = abasRef.current.find((t) => t.id === tabId)
      if (!aba || !ehAbaDeMock(aba) || salvandoAba.current.has(tabId)) return null
      const w = textos().nucleo.workspace
      const existentes: Pick<Mock, 'id' | 'name'>[] = []
      const vistos = new Set<string>()
      if (mocksRef.current.collectionId === aba.draft.collectionId) {
        for (const m of mocksRef.current.mocks) {
          existentes.push(m)
          vistos.add(m.id)
        }
      }
      for (const t of abasRef.current) {
        if (
          ehAbaDeMock(t) &&
          t.saved !== null &&
          t.saved.collectionId === aba.draft.collectionId &&
          !vistos.has(t.saved.id)
        ) {
          existentes.push(t.saved)
          vistos.add(t.saved.id)
        }
      }
      const recusa = recusaDoSalvar(aba.draft, existentes)
      if (recusa) {
        const mensagens: Record<typeof recusa, string> = {
          nome: w.informeNomeDoMock,
          nomeRepetido: w.nomeDoMockRepetido,
          caminho: w.informeCaminhoDoMock,
          codigo: w.codigoDoMockGrande,
        }
        toast.error(mensagens[recusa])
        return null
      }
      // Numa coleção sincronizada os mocks continuam sendo da pessoa: nada
      // aqui fica somente leitura.
      salvandoAba.current.add(tabId)
      try {
        const salvo = await gravarMockDaAba(api, aba)
        const novoId = idDaAbaDeMock(salvo.id)
        // Num mock novo o id definitivo substitui o de rascunho, inclusive na
        // aba da frente.
        mudarAbaDeMock(tabId, (t) => abaDepoisDeSalvar(t, aba.draft, salvo))
        renomear(tabId, novoId)
        if (novoId !== tabId) setActiveTabId((current) => (current === tabId ? novoId : current))
        toast.success(w.mockSalvo)
        // A lista da barra lateral é a da coleção ativa: só ela precisa ser relida.
        if (salvo.collectionId === activeCollectionIdRef.current) void reloadMocks()
        return salvo
      } catch (err) {
        reportError(err, w.salvarMock)
        return null
      } finally {
        salvandoAba.current.delete(tabId)
      }
    },
    [mudarAbaDeMock, reloadMocks, renomear],
  )

  // --- abas de serviço ---

  /**
   * Acorda um serviço dormindo quando o usuário abre sua aba explicitamente
   * (não disparado na restauração inicial). Recusas (409) ficam visíveis no estado da aba.
   */
  const acordarAoAbrir = useCallback(
    (serviceId: string, status: ServiceStatus | undefined) => {
      if (status?.state !== 'sleeping') return
      apiServicos
        .start(serviceId)
        .then(({ status: novo }) => {
          injetarStatus(serviceId, novo)
          atualizarStatusDoServico(novo)
        })
        .catch(() => {})
        .finally(() => void reloadServicos())
    },
    [atualizarStatusDoServico, reloadServicos],
  )

  const openService = useCallback(
    async (serviceId: string) => {
      const id = idDaAbaDeServico(serviceId)
      // A aba que já existe vem para a frente como está: o rascunho é dela.
      if (abasRef.current.some((t) => t.id === id)) {
        setActiveTabId(id)
        acordarAoAbrir(serviceId, servicosRef.current.find((s) => s.service.id === serviceId)?.status)
        return
      }
      try {
        // A lista da barra lateral vem sem o conteúdo dos arquivos: a aba lê o
        // serviço inteiro.
        const { service, status } = await apiServicos.get(serviceId)
        setAbas((prev) => (prev.some((t) => t.id === id) ? prev : [...prev, abaDoServico(service)]))
        setActiveTabId(id)
        acordarAoAbrir(serviceId, status)
      } catch (err) {
        reportError(err, textos().servicos.workspace.erroAoAbrir)
      }
    },
    [acordarAoAbrir],
  )

  const openNewService = useCallback((): string | null => {
    if (!activeCollectionId) {
      toast.error(textos().nucleo.workspace.crieOuSelecioneColecao)
      return null
    }
    servicoNovoCounter.current += 1
    const id = idDeServicoNovo(servicoNovoCounter.current)
    setAbas((prev) => [...prev, abaDeServicoNovo(id, activeCollectionId)])
    setActiveTabId(id)
    return id
  }, [activeCollectionId])

  const updateServiceDraft = useCallback<WorkspaceValue['updateServiceDraft']>(
    (tabId, patch) => mudarAbaDeServico(tabId, (aba) => servicoEditado(aba, patch)),
    [mudarAbaDeServico],
  )

  const setServiceTab = useCallback<WorkspaceValue['setServiceTab']>(
    (tabId, patch) =>
      mudarAbaDeServico(tabId, (aba) =>
        (Object.keys(patch) as (keyof typeof patch)[]).every((c) => Object.is(patch[c], aba[c])) ? aba : { ...aba, ...patch },
      ),
    [mudarAbaDeServico],
  )

  const serviceDraftOf = useCallback((tabId: string): MockService | undefined => {
    const aba = abasRef.current.find((t) => t.id === tabId)
    return aba && ehAbaDeServico(aba) ? aba.draft : undefined
  }, [])

  const saveService = useCallback(
    async (tabId: string): Promise<MockService | null> => {
      const aba = abasRef.current.find((t) => t.id === tabId)
      if (!aba || !ehAbaDeServico(aba) || salvandoAba.current.has(tabId)) return null
      const t = textos()
      // O que o servidor recusaria, dito antes de mandar e com o campo: a
      // mensagem do 400 seria a mesma, mas sem a tela saber onde apontar.
      const problema = problemasDoServico(aba.draft)[0]
      const dosArquivos = problemaDosArquivos(aba.draft.files ?? [])
      if (problema || dosArquivos) {
        const a = t.servicos.arquivos
        const motivo = problema
          ? t.servicos.config.problemas[problema]
          : dosArquivos?.tipo === 'grande'
            ? a.grande(dosArquivos.caminho)
            : dosArquivos?.tipo === 'muitos'
              ? a.muitos(aba.draft.files?.length ?? 0)
              : a.totalGrande
        toast.error(t.servicos.workspace.recusa(motivo))
        return null
      }
      salvandoAba.current.add(tabId)
      try {
        const envio = paraEnvioDoServico(aba.draft)
        // Não envia `aiTargets` para evitar sobrescrever o valor salvo pelo diálogo de geração.
        delete envio.aiTargets
        // Mantém `enabled`/`approved` da cópia salva para não desligar por rascunho atrasado.
        if (aba.saved) {
          envio.enabled = aba.saved.enabled
          envio.approved = aba.saved.approved
        }
        const serviceId = servicoIdDaAba(aba.id)
        const r = serviceId
          ? await apiServicos.update(serviceId, envio)
          : await apiServicos.create(aba.draft.collectionId, envio)
        const novoId = idDaAbaDeServico(r.service.id)
        mudarAbaDeServico(tabId, (tab) => abaDepoisDeSalvarServico(tab, aba.draft, r.service))
        renomear(tabId, novoId)
        if (novoId !== tabId) setActiveTabId((current) => (current === tabId ? novoId : current))
        atualizarStatusDoServico(r.status)
        toast.success(t.servicos.workspace.salvo)
        if (r.service.collectionId === activeCollectionIdRef.current) void reloadServicos()
        return r.service
      } catch (err) {
        reportError(err, t.servicos.workspace.erroAoSalvar)
        return null
      } finally {
        salvandoAba.current.delete(tabId)
      }
    },
    [mudarAbaDeServico, renomear, reloadServicos, atualizarStatusDoServico],
  )

  const deleteService = useCallback(
    async (serviceId: string): Promise<boolean> => {
      try {
        await apiServicos.remove(serviceId)
      } catch (err) {
        reportError(err, textos().servicos.workspace.erroAoApagar)
        return false
      }
      esquecerConsole(serviceId)
      closeTab(idDaAbaDeServico(serviceId))
      armazemDoChat.esquecer(idDaAbaDeServico(serviceId))
      await reloadServicos()
      return true
    },
    [closeTab, reloadServicos],
  )

  /**
   * Confirma remoção após 404 do SSE. Fecha a aba sem edição ou converte em
   * serviço novo se houver alterações locais. `conferindoSumico` evita checks paralelos.
   */
  const conferindoSumico = useRef(new Set<string>())
  const servicoSumiu = useCallback(
    async (serviceId: string) => {
      const tabId = idDaAbaDeServico(serviceId)
      const antes = abasRef.current.find((t) => t.id === tabId)
      if (!antes || !ehAbaDeServico(antes) || !antes.saved || salvandoAba.current.has(tabId)) return
      if (conferindoSumico.current.has(serviceId)) return
      conferindoSumico.current.add(serviceId)
      try {
        await apiServicos.get(serviceId)
        conferindoSumico.current.delete(serviceId)
        return
      } catch (err) {
        if (!(err instanceof ApiError) || err.status !== 404) {
          conferindoSumico.current.delete(serviceId)
          return
        }
      }
      // O serviço saiu de vez: a conferência não se repete (o id não volta).
      const aba = abasRef.current.find((t) => t.id === tabId)
      if (!aba || !ehAbaDeServico(aba)) return
      esquecerConsole(serviceId)
      const w = textos().servicos.workspace
      servicoNovoCounter.current += 1
      const solta = abaSemServico(aba, idDeServicoNovo(servicoNovoCounter.current))
      if (!solta) {
        closeTab(tabId)
        toast.warning(w.saiu(aba.draft.name))
        return
      }
      setAbas((prev) => prev.map((t) => (t.id === tabId ? solta : t)))
      setActiveTabId((ativa) => (ativa === tabId ? solta.id : ativa))
      toast.warning(w.saiuRascunho(aba.draft.name))
    },
    [closeTab],
  )

  // O rascunho da aba vai junto como "enviado": é o que faz
  // `abaDepoisDeSalvarServico` trocar o rascunho pelo salvo, em vez de
  // guardar a edição da aba por cima dele (a pessoa já confirmou).
  const servicoGravadoFora = useCallback(
    (servico: MockService) =>
      mudarAbaDeServico(idDaAbaDeServico(servico.id), (aba) => abaDepoisDeSalvarServico(aba, aba.draft, servico)),
    [mudarAbaDeServico],
  )

  // Como o Salvar de um serviço novo: a aba troca de id no lugar (sem fechar
  // uma e abrir outra), e o `renomear` leva junto quem acompanha pelo id —
  // entre eles o chat com a IA, que segue aberto no painel IA.
  const servicoCriadoNaAba = useCallback(
    (tabId: string, servico: MockService) => {
      const novoId = idDaAbaDeServico(servico.id)
      mudarAbaDeServico(tabId, () => abaDoServicoCriadoPelaIA(servico))
      renomear(tabId, novoId)
      if (novoId !== tabId) setActiveTabId((current) => (current === tabId ? novoId : current))
    },
    [mudarAbaDeServico, renomear],
  )

  // Cada leitura da lista de serviços da coleção ativa concilia as abas de
  // serviço dela: a de um serviço que não está mais na lista é conferida.
  useEffect(() => {
    if (!abasNaTela.current || !servicosDisponiveis || !servicosDaColecao) return
    if (servicosDaColecao !== activeCollectionIdRef.current) return
    const doServidor = new Map(servicos.map((s) => [s.service.id, s.service]))
    for (const aba of abasRef.current) {
      if (!ehAbaDeServico(aba) || !aba.saved || aba.draft.collectionId !== servicosDaColecao) continue
      const id = servicoIdDaAba(aba.id)
      if (!id) continue
      const lido = doServidor.get(id)
      if (!lido) {
        void servicoSumiu(id)
        continue
      }
      // Ignora alterações feitas por fora em `enabled`/`approved` como edição local.
      if (aba.saved.enabled !== lido.enabled || aba.saved.approved !== lido.approved) {
        mudarAbaDeServico(aba.id, (a) => abaComServicoLigado(a, lido.enabled, lido.approved))
      }
    }
  }, [servicos, servicosDaColecao, servicosDisponiveis, servicoSumiu, mudarAbaDeServico])

  /** Depois de uma ação que liga, desliga ou aprova: a aba, a lista e o ponto acompanham. */
  const aposAcaoNoServico = useCallback(
    (serviceId: string, status: ServiceStatus, enabled: boolean, approved?: boolean) => {
      mudarAbaDeServico(idDaAbaDeServico(serviceId), (aba) => abaComServicoLigado(aba, enabled, approved))
      atualizarStatusDoServico(status)
      void reloadServicos()
    },
    [mudarAbaDeServico, atualizarStatusDoServico, reloadServicos],
  )

  /** Relê `enabled`/`approved` e status após recusa para refletir o estado real no servidor. */
  const sincronizarComOServidor = useCallback(
    async (serviceId: string) => {
      try {
        const { service, status } = await apiServicos.get(serviceId)
        aposAcaoNoServico(serviceId, status, service.enabled, service.approved)
      } catch {
        // Sem a releitura, a lista relida diz o mesmo daqui a pouco.
        void reloadServicos()
      }
    },
    [aposAcaoNoServico, reloadServicos],
  )

  const setServiceEnabled = useCallback(
    async (serviceId: string, enabled: boolean): Promise<ServiceStatus | null> => {
      const c = textos().servicos.cabecalho
      try {
        const r = await (enabled ? apiServicos.start(serviceId) : apiServicos.stop(serviceId))
        // O ligado que ficou gravado: o da resposta, quando o servidor o
        // manda; senão, o que a ação grava quando dá certo (start liga, stop
        // desliga — com o mock desligado também: o serviço fica ligado à
        // espera da porta, `stopped` com `port-off`).
        aposAcaoNoServico(serviceId, r.status, typeof r.enabled === 'boolean' ? r.enabled : enabled)
        return r.status
      } catch (err) {
        // O 409 traz o motivo do servidor (não aprovado, coleção não
        // confiável): é ele que o aviso mostra. E a aba relê o que ficou.
        reportError(err, enabled ? c.erroAoIniciar : c.erroAoParar)
        void sincronizarComOServidor(serviceId)
        return null
      }
    },
    [aposAcaoNoServico, sincronizarComOServidor],
  )

  const approveService = useCallback(
    async (serviceId: string): Promise<ServiceStatus | null> => {
      try {
        const r = await apiServicos.approve(serviceId)
        aposAcaoNoServico(serviceId, r.status, typeof r.enabled === 'boolean' ? r.enabled : true, true)
        return r.status
      } catch (err) {
        reportError(err, textos().servicos.aprovacao.erro)
        void sincronizarComOServidor(serviceId)
        return null
      }
    },
    [aposAcaoNoServico, sincronizarComOServidor],
  )

  const saveTab = useCallback(
    async (tabId: string) => {
      const aba = abasRef.current.find((t) => t.id === tabId)
      if (!aba) return
      if (ehAbaDeMock(aba)) {
        await saveMock(tabId)
        return
      }
      if (ehAbaDeServico(aba)) {
        await saveService(tabId)
        return
      }
      const tab = aba
      // Numa coleção sincronizada nada se salva — nem por cima da requisição do
      // arquivo, nem um rascunho novo dentro dela (que pode ser enviado). É
      // também o Ctrl/Cmd+S: a tecla não faz nada além de dizer por quê.
      const s = textos().nucleo.sincronizada
      if (recusarSeSomenteLeitura(tab.draft.collectionId, tab.saved ? s.acaoBloqueada : s.rascunhoNaoSalvavel)) {
        return
      }
      const criando = !tab.saved
      if (criando && salvandoAba.current.has(tabId)) return
      if (criando) salvandoAba.current.add(tabId)
      try {
        let avisos: string | null
        if (tab.saved) {
          const r = await api.requests.updateComAvisos(tab.id, paraGravar(tab.draft, tab.saved))
          const updated = prontaParaEditar(r.dados)
          patchTab(tabId, { draft: updated, saved: updated })
          avisos = avisosComoTexto(r.avisos)
        } else {
          const r = await api.requests.createComAvisos(tab.draft.collectionId, paraEnvio(tab.draft))
          const created = prontaParaEditar(r.dados)
          // O id definitivo substitui o de rascunho, inclusive na aba ativa.
          patchTab(tabId, { id: created.id, draft: created, saved: created })
          renomear(tabId, created.id)
          setActiveTabId((current) => (current === tabId ? created.id : current))
          avisos = avisosComoTexto(r.avisos)
        }
        // Gravou, mas não tudo: um exemplo grande demais foi cortado. Dizer só
        // "salva" esconderia que o que está no servidor não é o que estava na
        // tela.
        if (avisos) {
          toast.warning(textos().nucleo.workspace.requisicaoSalvaComRessalvas, { description: avisos, duration: 12000 })
        } else {
          toast.success(textos().nucleo.workspace.requisicaoSalva)
        }
        await reloadTree()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.salvarRequisicao)
      } finally {
        if (criando) salvandoAba.current.delete(tabId)
      }
    },
    [patchTab, reloadTree, recusarSeSomenteLeitura, saveMock, saveService, renomear],
  )

  /**
   * Gravar antes é o que torna o teste honesto: o servidor responde o que está
   * no banco, não o que está na tela. E o mock só existe numa porta se o
   * servidor da coleção DELE estiver no ar — daí ligá-lo quando preciso.
   */
  const saveAndTestMock = useCallback(
    async (tabId: string) => {
      const salvo = await saveMock(tabId)
      if (!salvo) return
      const servidor = await servidorNoAr(salvo.collectionId)
      // A porta pode ter acabado de ligar: os serviços da coleção mudam junto.
      if (salvo.collectionId === activeCollectionIdRef.current) void reloadServicos()
      if (!servidor?.url) return
      openMockTest(salvo, servidor.url)
    },
    [saveMock, servidorNoAr, openMockTest, reloadServicos],
  )

  const deleteMock = useCallback(
    async (mockId: string) => {
      try {
        await api.mocks.remove(mockId)
      } catch (err) {
        reportError(err, textos().nucleo.workspace.removerMock)
        return
      }
      // Fecha antes de reler para a conciliação não converter o mock excluído em rascunho.
      closeTab(idDaAbaDeMock(mockId))
      armazemDoChat.esquecer(idDaAbaDeMock(mockId))
      await reloadMocks()
      // As rotas servidas (Configurações › Mock) saem do servidor mock, e não
      // da lista: sem reler, a rota do mock excluído continuava lá.
      void reloadMockServer()
    },
    [closeTab, reloadMocks, reloadMockServer],
  )

  const setMockEnabled = useCallback(
    async (mockId: string, enabled: boolean) => {
      try {
        // Apenas `enabled` para não sobrescrever outras edições feitas fora da lista.
        await api.mocks.update(mockId, { enabled })
      } catch (err) {
        reportError(err, textos().nucleo.workspace.alterarMock)
      }
      await reloadMocks()
      // Ligar ou desligar um mock muda as rotas servidas: ver deleteMock.
      void reloadMockServer()
    },
    [reloadMocks, reloadMockServer],
  )

  const aposGeracao = useCallback<WorkspaceValue['aposGeracao']>(
    async (pedidoPor, aplicado) => {
      // O diálogo fica aberto entre um "Criar" e o seguinte, e quem o abriu
      // avisa com o id da aba de onde ele foi aberto: o primeiro "Criar" pode
      // tê-lo trocado (o mock novo dá lugar ao criado).
      const tabId = idEmVigor(abasRef.current, pedidoPor, renomeadas.current)
      const aba = abasRef.current.find((t) => t.id === tabId)
      if (!aba || !ehAbaDeMock(aba)) return
      const doSalvo = mockIdDaAba(aba.id)
      // Um mock salvo que a geração não reescreveu fica como estava.
      if (doSalvo && !aplicado.atualizados.includes(doSalvo)) return
      const mockId = doSalvo ?? mockCriadoNaRota(aba.draft, aplicado.criados ?? [])
      if (!mockId) return
      try {
        const gravado = await api.mocks.get(mockId)
        const novoId = idDaAbaDeMock(gravado.id)
        setAbas((prev) => trocarPelaVersaoGravada(prev, tabId, gravado))
        renomear(tabId, novoId)
        if (novoId !== tabId) setActiveTabId((current) => (current === tabId ? novoId : current))
      } catch (err) {
        // O mock da aba sumiu entre gravar e reler: não há versão a mostrar.
        if (doSalvo && err instanceof ApiError && err.status === 404) closeTab(tabId)
        else reportError(err, textos().nucleo.workspace.recarregarMock)
      }
    },
    [closeTab, renomear],
  )

  /**
   * Concilia abas de mock da coleção ativa com a lista recém-lida.
   * Itens ausentes só são dados como removidos após 404 na releitura.
   */
  const conciliarAbasDeMock = useCallback(
    async (collectionId: string, lista: readonly Mock[]) => {
      if (!abasNaTela.current) return
      const novos = await versoesDosMocks(api, abasRef.current, collectionId, lista)
      if (novos.size === 0) return
      // Reaproveita o mesmo id entre os avisos e o updater do `setAbas` (Strict Mode).
      const idsNovos = new Map<string, string>()
      const idDeNovo = (antigo: string) => {
        let id = idsNovos.get(antigo)
        if (!id) {
          mockNovoCounter.current += 1
          id = idDeMockNovo(mockNovoCounter.current)
          idsNovos.set(antigo, id)
        }
        return id
      }
      const { fechadas, soltas } = reconciliarAbasDeMock(abasRef.current, novos, idDeNovo)
      const w = textos().nucleo.workspace
      // Fechar antes de conciliar: `closeTab` cuida da aba da frente; a
      // conciliação, depois, já não a vê.
      for (const aba of fechadas) {
        closeTab(aba.id)
        toast.warning(w.mockSaiu(aba.draft.name || aba.draft.path))
      }
      for (const { antes } of soltas) toast.warning(w.mockSaiuRascunho(antes.draft.name || antes.draft.path))
      setAbas((prev) => {
        const { abas: conciliadas } = reconciliarAbasDeMock(prev, novos, idDeNovo)
        // Nenhuma aba mudou: a mesma lista, e a bancada não é regravada.
        const iguais = conciliadas.length === prev.length && conciliadas.every((t, i) => t === prev[i])
        return iguais ? prev : conciliadas
      })
      if (soltas.length > 0) {
        setActiveTabId((atual) => soltas.find((solta) => solta.antes.id === atual)?.id ?? atual)
      }
    },
    [closeTab],
  )

  // Cada leitura da lista de mocks (trocar de coleção, salvar, a lista, a
  // geração) concilia as abas de mock daquela coleção.
  useEffect(() => {
    if (mocksDaColecao) void conciliarAbasDeMock(mocksDaColecao, mocks)
  }, [mocks, mocksDaColecao, conciliarAbasDeMock])

  const createCollection = useCallback(
    async (name: string) => {
      try {
        const created = await api.collections.create({ name })
        await reloadCollections()
        setActiveCollectionId(created.id)
      } catch (err) {
        reportError(err, textos().nucleo.workspace.criarColecao)
      }
    },
    [reloadCollections],
  )

  const renameCollection = useCallback(
    async (id: string, name: string) => {
      if (recusarSeSomenteLeitura(id)) return
      try {
        await api.collections.update(id, { name })
        await reloadCollections()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.renomearColecao)
      }
    },
    [reloadCollections, recusarSeSomenteLeitura],
  )

  const setCollectionDescription = useCallback(
    async (id: string, description: string) => {
      if (recusarSeSomenteLeitura(id)) return
      try {
        await api.collections.update(id, { description })
        await reloadCollections()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.salvarDescricaoColecao)
      }
    },
    [reloadCollections, recusarSeSomenteLeitura],
  )

  const deleteCollection = useCallback(
    async (id: string) => {
      try {
        await api.collections.remove(id)
        // Abas da coleção removida — de requisição e de mock — deixam de fazer
        // sentido: o que corria nelas é encerrado, e a da frente passa à vizinha.
        fecharAbas((t) => colecaoDaAba(t) === id)
        // Se ela era sincronizada, a extensão para de acompanhar o arquivo.
        incorporacao().avisarColecoesMudaram()
        await reloadCollections()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.removerColecao)
      }
    },
    [reloadCollections, fecharAbas],
  )

  const createFolder = useCallback(
    async (parentId: string | null, name: string) => {
      if (!activeCollectionId || recusarSeSomenteLeitura(activeCollectionId)) return
      try {
        await api.folders.create(activeCollectionId, { name, parentId })
        await reloadTree()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.criarPasta)
      }
    },
    [activeCollectionId, reloadTree, recusarSeSomenteLeitura],
  )

  const renameFolder = useCallback(
    async (id: string, name: string) => {
      // Pastas e requisições da árvore são da coleção ativa.
      if (recusarSeSomenteLeitura(activeCollectionIdRef.current)) return
      try {
        await api.folders.update(id, { name })
        await reloadTree()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.renomearPasta)
      }
    },
    [reloadTree, recusarSeSomenteLeitura],
  )

  const setFolderDescription = useCallback(
    async (id: string, description: string) => {
      // Pastas e requisições da árvore são da coleção ativa.
      if (recusarSeSomenteLeitura(activeCollectionIdRef.current)) return
      try {
        await api.folders.update(id, { description })
        await reloadTree()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.salvarDescricaoPasta)
      }
    },
    [reloadTree, recusarSeSomenteLeitura],
  )

  const deleteFolder = useCallback(
    async (id: string) => {
      // Pastas e requisições da árvore são da coleção ativa.
      if (recusarSeSomenteLeitura(activeCollectionIdRef.current)) return
      // Lidas antes de excluir: depois, a árvore já não diz o que estava dentro.
      const dentro = new Set(requisicoesDoEscopo(tree, id).map((r) => r.id))
      try {
        await api.folders.remove(id)
        fecharAbas((t) => dentro.has(t.id))
        // Um rascunho que nasceu nela (ou numa subpasta) só existe na aba: vai
        // para a raiz, senão o Salvar o criaria numa pasta que não existe mais.
        setAbas((prev) =>
          prev.map((t) =>
            ehAbaDeRequisicao(t) && !t.saved && cadeiaDePastas(tree, t.draft.folderId)?.includes(id)
              ? { ...t, draft: { ...t.draft, folderId: null } }
              : t,
          ),
        )
        await reloadTree()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.removerPasta)
      }
    },
    [tree, fecharAbas, reloadTree, recusarSeSomenteLeitura],
  )

  const renameRequest = useCallback(
    async (id: string, name: string) => {
      // Pastas e requisições da árvore são da coleção ativa.
      if (recusarSeSomenteLeitura(activeCollectionIdRef.current)) return
      try {
        const renomeada = await api.requests.update(id, { name })
        setAbas((prev) =>
          prev.map((t) => (ehAbaDeRequisicao(t) ? renomearRequisicaoDaAba(t, id, renomeada.name) : t)),
        )
        await reloadTree()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.renomearRequisicao)
      }
    },
    [reloadTree, recusarSeSomenteLeitura],
  )

  const deleteRequest = useCallback(
    async (id: string) => {
      // Pastas e requisições da árvore são da coleção ativa.
      if (recusarSeSomenteLeitura(activeCollectionIdRef.current)) return
      try {
        await api.requests.remove(id)
        closeTab(id)
        await reloadTree()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.removerRequisicao)
      }
    },
    [closeTab, reloadTree, recusarSeSomenteLeitura],
  )

  const duplicateRequest = useCallback(
    async (id: string) => {
      // Pastas e requisições da árvore são da coleção ativa.
      if (recusarSeSomenteLeitura(activeCollectionIdRef.current)) return
      try {
        // O servidor dá o nome "(cópia)", a mesma pasta e ids novos aos exemplos.
        await api.requests.duplicate(id)
        await reloadTree()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.duplicarRequisicao)
      }
    },
    [reloadTree, recusarSeSomenteLeitura],
  )

  const moveNode = useCallback(
    async (node: TreeNode, targetFolderId: string | null, position: number) => {
      if (recusarSeSomenteLeitura(activeCollectionIdRef.current)) return
      try {
        if (node.type === 'folder') {
          await api.folders.move(node.id, targetFolderId, position)
        } else {
          const moved = await api.requests.move(node.id, targetFolderId, position)
          // Mantém folderId e position alinhados em qualquer aba aberta da
          // requisição para que herança de auth/headers reflita o novo nível.
          setAbas((prev) =>
            prev.map((t) =>
              ehAbaDeRequisicao(t) && t.saved?.id === node.id
                ? {
                    ...t,
                    saved: { ...t.saved, folderId: moved.folderId, position: moved.position },
                    draft: { ...t.draft, folderId: moved.folderId, position: moved.position },
                  }
                : t,
            ),
          )
        }
        await reloadTree()
      } catch (err) {
        reportError(err, textos().nucleo.workspace.moverItem)
      }
    },
    [reloadTree, recusarSeSomenteLeitura],
  )

  /**
   * Atualiza `saved` e sincroniza apenas `examples` no rascunho; sem isso,
   * o próximo PUT substituiria os exemplos gravados fora do rascunho.
   */
  const applyServerRequest = useCallback((request: RequestModel) => {
    const pronta = prontaParaEditar(request)
    setAbas((prev) => prev.map((t) => (ehAbaDeRequisicao(t) ? aplicarRequisicaoDoServidor(t, pronta) : t)))
  }, [])

  const trustCollection = useCallback(
    async (id: string) => {
      try {
        const confiada = await api.collections.trust(id)
        setCollections((prev) => prev.map((c) => (c.id === id ? confiada : c)))
        // As globais passam a valer nesta coleção: a sugestão precisa delas.
        await reloadGlobals()
        toast.success(textos().nucleo.workspace.colecaoConfiavel(confiada.name))
      } catch (err) {
        reportError(err, textos().nucleo.workspace.confiarColecao)
      }
    },
    [reloadGlobals],
  )

  const unlinkCollection = useCallback(async (id: string): Promise<boolean> => {
    try {
      const comum = await api.collections.unlink(id)
      // A coleção que voltou já não tem `source`: a tela inteira volta a
      // oferecer o que oferecia numa coleção comum, sem reler a lista.
      setCollections((prev) => prev.map((c) => (c.id === id ? comum : c)))
      // A extensão para de acompanhar o arquivo e tira da faixa dela o que
      // dizia sobre esta coleção.
      incorporacao().avisarColecoesMudaram()
      toast.success(textos().nucleo.sincronizada.desvinculada(comum.name))
      return true
    } catch (err) {
      reportError(err, textos().nucleo.sincronizada.erroAoDesvincular)
      return false
    }
  }, [])

  const restoreFromFile = useCallback((tabId: string) => {
    setAbas((prev) => prev.map((t) => (t.id === tabId && ehAbaDeRequisicao(t) ? restaurarDoArquivo(t) : t)))
  }, [])

  /**
   * Reconcilia uma coleção sincronizada após mudança no arquivo (host).
   * Se as abas ainda estiverem restaurando, adia para evitar reconciliar cedo demais.
   */
  const sincronizarColecao = useCallback(
    async (id: string, mudancas: MudancasDaColecao | null = null): Promise<boolean> => {
      const lista = await carregarColecoes()
      const colecao = lista?.find((c) => c.id === id)
      if (!colecao) return false
      if (activeCollectionIdRef.current === id) void carregarArvore(id)
      // Evita aviso vazio se a coleção foi desvinculada durante a leitura.
      if (mudancas && temMudancas(mudancas) && colecao.source) {
        toast.info(
          textos().nucleo.sincronizada.acompanhou(colecao.name, arquivoDaFonte(colecao.source), mudancas),
          { id: `resqui-sincronizada-${id}` },
        )
      }

      // Adia se as abas ainda não estiverem no commit para não perder a reconciliação.
      if (!abasNaTela.current) {
        sincronizacoesAdiadas.current.add(id)
        return true
      }

      // Só as abas de requisição: o arquivo não tem mock.
      const daColecao = tabsRef.current.filter((t) => t.saved && t.draft.collectionId === id)
      if (daColecao.length === 0) return true
      const novas = new Map<string, RequestModel | null>()
      await Promise.all(
        daColecao.map(async (t) => {
          try {
            novas.set(t.id, prontaParaEditar(await api.requests.get(t.id)))
          } catch (err) {
            // Só o 404 diz que a requisição saiu; outra falha não diz nada, e
            // a aba fica como está.
            if (err instanceof ApiError && err.status === 404) novas.set(t.id, null)
          }
        }),
      )
      // Reaproveita o mesmo id entre os avisos e o updater do `setAbas` (Strict Mode).
      const idsDeSolta = new Map<string, string>()
      const idDeSolta = (antigo: string) => {
        let novo = idsDeSolta.get(antigo)
        if (!novo) {
          draftCounter.current += 1
          novo = idDeRascunho(draftCounter.current)
          idsDeSolta.set(antigo, novo)
        }
        return novo
      }
      const { fechadas, soltas } = reconciliarAbas(abasRef.current, novas, idDeSolta)
      // Fechar antes de reconciliar: `closeTab` cuida da aba da frente e do
      // que estiver correndo nela; a reconciliação, depois, já não as vê.
      const s = textos().nucleo.sincronizada
      for (const aba of fechadas) {
        closeTab(aba.id)
        toast.warning(s.requisicaoSaiu(aba.draft.name))
      }
      // A que vira rascunho troca de id: o que corria nela com o id antigo
      // não teria mais onde pôr a resposta.
      for (const { antes } of soltas) {
        encerrar(antes.id)
        toast.warning(s.requisicaoSaiuRascunho(antes.draft.name))
      }
      // As abas de mock passam sem ser tocadas, no lugar delas.
      setAbas((prev) => reconciliarAbas(prev, novas, idDeSolta).abas)
      if (soltas.length > 0) {
        setActiveTabId((atual) => soltas.find((solta) => solta.antes.id === atual)?.id ?? atual)
      }
      return true
    },
    [carregarColecoes, carregarArvore, closeTab, encerrar],
  )

  /** `open-collection` do hospedeiro: a coleção, recarregada, passa a ser a da barra lateral. */
  const abrirColecaoDoHost = useCallback(
    async (id: string, requestId?: string) => {
      // Marcado antes da espera, para a restauração que terminar no meio
      // dela não trocar a coleção por baixo do pedido.
      const anterior = colecaoPedida.current
      colecaoPedida.current = id
      if (!(await sincronizarColecao(id))) {
        // A coleção não está na lista: o pedido não vale nada, e não deve
        // impedir a barra lateral de acompanhar a aba restaurada.
        if (colecaoPedida.current === id) colecaoPedida.current = anterior
        return
      }
      // Já sendo a ativa, a árvore foi relida acima; senão, trocar a ativa a
      // relê. Conferido depois da espera, e não antes: enquanto a lista era
      // relida, a ativa pode ter mudado (a lista cai na primeira coleção
      // quando a guardada sumiu).
      if (activeCollectionIdRef.current !== id) setActiveCollectionId(id)
      if (requestId) void openRequest(requestId)
    },
    [sincronizarColecao, openRequest],
  )

  // Requisição inicial pedida por `?request=` na abertura fria do CodeLens.
  const requisicaoInicial = useRef<string | null>(incorporacao().requisicaoInicial)
  useEffect(() => {
    const reqId = requisicaoInicial.current
    if (!reqId || !abasRestauradas) return
    requisicaoInicial.current = null
    void openRequest(reqId)
  }, [abasRestauradas, openRequest])

  // Os avisos de mudança que chegaram durante a restauração das abas: agora
  // que elas existem (e `tabsRef` já as tem — este efeito roda depois do de
  // layout que o atualiza), cada coleção é reconciliada pela regra de sempre.
  useEffect(() => {
    if (!abasRestauradas || sincronizacoesAdiadas.current.size === 0) return
    const ids = [...sincronizacoesAdiadas.current]
    sincronizacoesAdiadas.current.clear()
    for (const id of ids) void sincronizarColecao(id)
  }, [abasRestauradas, sincronizarColecao])

  // Os comandos do hospedeiro (a extensão do VS Code). Fora de moldura a
  // incorporação não faz nada, e estas inscrições também não.
  useEffect(() => {
    const inc = incorporacao()
    const deixarDeAbrir = inc.aoAbrirColecao((id, requestId) => void abrirColecaoDoHost(id, requestId))
    const deixarDeSincronizar = inc.aoColecaoMudou((id, mudancas) => void sincronizarColecao(id, mudancas))
    return () => {
      deixarDeAbrir()
      deixarDeSincronizar()
    }
  }, [abrirColecaoDoHost, sincronizarColecao])

  // Os três contextos são memoizados separadamente para que digitar em um
  // rascunho não redesenhe a barra lateral, os diálogos nem os campos de variável.
  const value = useMemo<WorkspaceValue>(
    () => ({
      collections,
      activeCollection,
      activeCollectionId,
      selectCollection,
      tree,
      loadingTree,
      environments,
      activeEnvironmentId,
      setActiveEnvironmentId,
      reloadEnvironments,
      runOptionsOf,
      variables,
      setVariable,
      globals,
      applyGlobals: setGlobals,
      reloadGlobals,
      mocks,
      reloadMocks,
      flows,
      reloadFlows,
      caminhosAte,
      runTabAte,
      mockServer,
      reloadMockServer,
      applyMockServer,
      openMockTest,
      setActiveTabId,
      openRequest,
      openNewRequest,
      openDraft,
      openFromHistory,
      updateDraft,
      draftOf,
      setTabSection,
      setTabGRPCStreamType,
      closeTab,
      closeAllTabs,
      moveTab,
      saveTab,
      runTab,
      stopTab,
      sendMessage,
      endStream,
      reloadCollections,
      reloadTree,
      createCollection,
      renameCollection,
      setCollectionDescription,
      deleteCollection,
      createFolder,
      renameFolder,
      setFolderDescription,
      deleteFolder,
      renameRequest,
      deleteRequest,
      duplicateRequest,
      moveNode,
      applyServerRequest,
      trustCollection,
      unlinkCollection,
      restoreFromFile,
      openMock,
      openNewMock,
      updateMockDraft,
      mockDraftOf,
      setMockTest,
      setMockTab,
      saveMock,
      saveAndTestMock,
      deleteMock,
      setMockEnabled,
      aposGeracao,
      idEmVigor: idDeAgora,
      servicos,
      servicosDaColecao,
      servicosDisponiveis,
      reloadServicos,
      atualizarStatusDoServico,
      openService,
      openNewService,
      updateServiceDraft,
      setServiceTab,
      serviceDraftOf,
      saveService,
      deleteService,
      setServiceEnabled,
      approveService,
      servicoSumiu,
      servicoGravadoFora,
      servicoCriadoNaAba,
    }),
    [
      collections,
      activeCollection,
      activeCollectionId,
      selectCollection,
      tree,
      loadingTree,
      environments,
      activeEnvironmentId,
      setActiveEnvironmentId,
      reloadEnvironments,
      runOptionsOf,
      variables,
      setVariable,
      globals,
      reloadGlobals,
      mocks,
      reloadMocks,
      flows,
      reloadFlows,
      caminhosAte,
      runTabAte,
      mockServer,
      reloadMockServer,
      applyMockServer,
      openMockTest,
      openRequest,
      openNewRequest,
      openDraft,
      openFromHistory,
      updateDraft,
      draftOf,
      setTabSection,
      setTabGRPCStreamType,
      closeTab,
      closeAllTabs,
      moveTab,
      saveTab,
      runTab,
      stopTab,
      sendMessage,
      endStream,
      reloadCollections,
      reloadTree,
      createCollection,
      renameCollection,
      setCollectionDescription,
      deleteCollection,
      createFolder,
      renameFolder,
      setFolderDescription,
      deleteFolder,
      renameRequest,
      deleteRequest,
      duplicateRequest,
      moveNode,
      applyServerRequest,
      trustCollection,
      unlinkCollection,
      restoreFromFile,
      openMock,
      openNewMock,
      updateMockDraft,
      mockDraftOf,
      setMockTest,
      setMockTab,
      saveMock,
      saveAndTestMock,
      deleteMock,
      setMockEnabled,
      aposGeracao,
      idDeAgora,
      servicos,
      servicosDaColecao,
      servicosDisponiveis,
      reloadServicos,
      atualizarStatusDoServico,
      openService,
      openNewService,
      updateServiceDraft,
      setServiceTab,
      serviceDraftOf,
      saveService,
      deleteService,
      setServiceEnabled,
      approveService,
      servicoSumiu,
      servicoGravadoFora,
      servicoCriadoNaAba,
    ],
  )

  const valorDasAbas = useMemo<TabsValue>(
    () => ({ tabs, activeTabId: activeTab?.id ?? null, activeTab, abas, abaAtiva }),
    [tabs, activeTab, abas, abaAtiva],
  )

  const variaveis = useMemo<VariablesValue>(
    () => ({
      variables,
      conhecidas: new Set(variables.map((v) => v.name)),
      // Dinâmicas ficam fora de `conhecidas` para manter realce próprio e
      // permitir precedência de variáveis do usuário.
      dinamicas,
      setVariable,
      destinoDeNova: activeEnvironment ? 'ambiente' : activeCollection ? 'coleção' : 'global',
    }),
    [variables, dinamicas, setVariable, activeEnvironment, activeCollection],
  )

  return (
    <WorkspaceContext.Provider value={value}>
      <TabsContext.Provider value={valorDasAbas}>
        <VariablesContext.Provider value={variaveis}>{children}</VariablesContext.Provider>
      </TabsContext.Provider>
    </WorkspaceContext.Provider>
  )
}
