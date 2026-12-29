import { useCallback, useEffect, useRef, useState } from 'react'
import { leitorDaMaisNova, servidorPronto } from '@/hooks/workspace/abas-de-mock'
import { reportError } from '@/hooks/workspace/feedback'
import { textos } from '@/i18n'
import type { CaminhoAteAqui } from '@/hooks/use-workspace'
import { api } from '@/lib/api'
import type { Flow, Mock, MockServer } from '@/lib/types'

/** A lista de mocks e a coleção de que ela é: as duas chegam juntas, ou nenhuma. */
interface ListaDeMocks {
  /** A coleção cuja lista é esta; null sem coleção. */
  collectionId: string | null
  mocks: Mock[]
}

/** Estado de mocks, fluxos e servidor mock da coleção ativa. */
export function useMocksAndFlows(collectionId: string | null) {
  const [listaDeMocks, setListaDeMocks] = useState<ListaDeMocks>({ collectionId: null, mocks: [] })
  const [flows, setFlows] = useState<Flow[]>([])
  const [mockServer, setMockServer] = useState<MockServer | null>(null)
  // Descarta respostas fora de ordem para não confundir a conciliação das abas de mock.
  const [lerMocks] = useState(leitorDaMaisNova)
  const colecaoAtiva = useRef(collectionId)
  useEffect(() => {
    colecaoAtiva.current = collectionId
  }, [collectionId])

  /**
   * Relê a coleção ativa no momento da chamada (via ref), evitando que uma
   * ação iniciada antes da troca de coleção sobrescreva a lista da coleção nova.
   */
  const reloadMocks = useCallback(async () => {
    const alvo = colecaoAtiva.current
    try {
      // Sem coleção também dispara leitura para invalidar respostas pendentes.
      const lida = await lerMocks(async () => (alvo ? api.mocks.list(alvo) : []))
      if (lida) setListaDeMocks({ collectionId: alvo, mocks: lida.valor })
    } catch (err) {
      reportError(err, textos().nucleo.workspace.carregarMocks)
    }
  }, [lerMocks])

  const reloadFlows = useCallback(async () => {
    if (!collectionId) {
      setFlows([])
      return
    }
    try {
      setFlows(await api.flows.list(collectionId))
    } catch (err) {
      reportError(err, textos().nucleo.workspace.carregarFluxos)
    }
  }, [collectionId])

  const reloadMockServer = useCallback(async () => {
    if (!collectionId) {
      setMockServer(null)
      return
    }
    try {
      setMockServer(await api.mockServer.get(collectionId))
    } catch (err) {
      reportError(err, textos().nucleo.workspace.lerServidorMock)
    }
  }, [collectionId])

  const applyMockServer = useCallback(
    async (patch: Partial<Pick<MockServer, 'enabled' | 'port' | 'seed' | 'proxyEnabled' | 'proxyUrl'>>) => {
      if (!collectionId) return null
      try {
        const atual = await api.mockServer.update(collectionId, patch)
        setMockServer(atual)
        return atual
      } catch (err) {
        const w = textos().nucleo.workspace
        reportError(err, patch.enabled ? w.ligarServidorMock : w.aplicarServidorMock)
        await reloadMockServer()
        return null
      }
    },
    [collectionId, reloadMockServer],
  )

  /** Garante no ar o servidor mock de `alvo` (pode não ser a coleção ativa). */
  const servidorNoAr = useCallback(async (alvo: string): Promise<MockServer | null> => {
    try {
      const pronto = await servidorPronto(api, alvo)
      if (colecaoAtiva.current === alvo) setMockServer(pronto)
      return pronto
    } catch (err) {
      reportError(err, textos().nucleo.workspace.ligarServidorMock)
      if (colecaoAtiva.current === alvo) {
        api.mockServer
          .get(alvo)
          .then((lido) => colecaoAtiva.current === alvo && setMockServer(lido))
          .catch(() => {
            // a tela fica com o que tinha; a falha já foi avisada
          })
      }
      return null
    }
  }, [])

  // O efeito acima atualiza `colecaoAtiva` antes deste no mesmo commit.
  useEffect(() => {
    void reloadMocks()
  }, [collectionId, reloadMocks])

  useEffect(() => {
    void reloadMockServer()
  }, [reloadMockServer])

  useEffect(() => {
    void reloadFlows()
  }, [reloadFlows])

  /**
   * Retorna os fluxos com passos ativos antes de `requestId` (apenas a primeira
   * ocorrência de cada fluxo).
   */
  const caminhosAte = useCallback(
    (requestId: string): CaminhoAteAqui[] =>
      flows.flatMap((flow) => {
        const indice = flow.steps.findIndex((p) => p.requestId === requestId && !p.disabled)
        if (indice < 0) return []
        const anteriores = flow.steps.slice(0, indice).filter((p) => !p.disabled).length
        if (anteriores === 0) return []
        const final = flow.steps.slice(indice + 1).every((p) => p.disabled)
        return [{ flow, stepId: flow.steps[indice].id, anteriores, final }]
      }),
    [flows],
  )

  return {
    mocks: listaDeMocks.mocks,
    /** A coleção de que `mocks` é a lista: a conciliação das abas de mock precisa saber. */
    mocksDaColecao: listaDeMocks.collectionId,
    reloadMocks,
    flows,
    reloadFlows,
    caminhosAte,
    mockServer,
    reloadMockServer,
    applyMockServer,
    servidorNoAr,
  }
}
