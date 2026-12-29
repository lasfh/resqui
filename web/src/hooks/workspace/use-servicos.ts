import { useCallback, useEffect, useRef, useState } from 'react'
import { leitorDaMaisNova } from '@/hooks/workspace/abas-de-mock'
import { reportError } from '@/hooks/workspace/feedback'
import { textos } from '@/i18n'
import { apiServicos, servicosIndisponiveis } from '@/lib/api-servicos'
import { estadoEmCurso } from '@/lib/servicos'
import type { ServiceStatus, ServiceWithStatus } from '@/lib/servicos-types'

/** A lista de serviços e a coleção de que ela é: as duas chegam juntas. */
interface ListaDeServicos {
  collectionId: string | null
  servicos: ServiceWithStatus[]
  /** Falso quando o servidor responde 503/404 para serviços em contêiner. */
  disponiveis: boolean
}

/** Intervalo de polling enquanto algum serviço está em estado transitório. */
const RELEITURA_EM_CURSO_MS = 2000

/** Lista de serviços em contêiner da coleção ativa, atualizada pelo polling ou SSE. */
export function useServicos(collectionId: string | null) {
  const [lista, setLista] = useState<ListaDeServicos>({ collectionId: null, servicos: [], disponiveis: true })
  const [ler] = useState(leitorDaMaisNova)
  const colecaoAtiva = useRef(collectionId)
  useEffect(() => {
    colecaoAtiva.current = collectionId
  }, [collectionId])

  /** Relê a lista da coleção ativa na hora da releitura (o mesmo cuidado de `reloadMocks`). */
  const reloadServicos = useCallback(async () => {
    const alvo = colecaoAtiva.current
    try {
      const lida = await ler(async () => (alvo ? apiServicos.list(alvo) : []))
      if (lida) setLista({ collectionId: alvo, servicos: lida.valor ?? [], disponiveis: true })
    } catch (err) {
      if (servicosIndisponiveis(err)) {
        setLista({ collectionId: alvo, servicos: [], disponiveis: false })
        return
      }
      reportError(err, textos().servicos.workspace.erroAoLer)
    }
  }, [ler])

  useEffect(() => {
    void reloadServicos()
  }, [collectionId, reloadServicos])

  // Enquanto um serviço está mudando sozinho, a lista é relida de tempos em
  // tempos; o efeito recomeça a cada lista nova, e para quando nada muda.
  const emCurso = lista.servicos.some((s) => estadoEmCurso(s.status.state))
  useEffect(() => {
    if (!emCurso) return
    const timer = setTimeout(() => void reloadServicos(), RELEITURA_EM_CURSO_MS)
    return () => clearTimeout(timer)
  }, [emCurso, lista, reloadServicos])

  /** Põe na lista o estado que chegou por outro caminho (o SSE da aba, a resposta de uma ação). */
  const atualizarStatus = useCallback((status: ServiceStatus) => {
    setLista((atual) => {
      const i = atual.servicos.findIndex((s) => s.service.id === status.serviceId)
      if (i === -1) return atual
      const velho = atual.servicos[i].status
      if (velho.state === status.state && velho.since === status.since && velho.reason === status.reason) return atual
      const servicos = [...atual.servicos]
      servicos[i] = { ...servicos[i], status }
      return { ...atual, servicos }
    })
  }, [])

  return {
    servicos: lista.collectionId === collectionId ? lista.servicos : [],
    /** A coleção de que a última lista lida é (null antes da primeira). */
    servicosDaColecao: lista.collectionId,
    servicosDisponiveis: lista.disponiveis,
    reloadServicos,
    atualizarStatus,
  }
}

/** Intervalo de polling enquanto uma visão de serviços está aberta e o mock ligado. */
export const RELEITURA_COM_A_VISAO_ABERTA_MS = 3000

/** Executa `reload` periodicamente enquanto `ativo` for verdadeiro. */
export function useReleituraDosServicos(ativo: boolean, reload: () => Promise<void> | void): void {
  // Mantém a referência mais recente sem reiniciar o intervalo.
  const atual = useRef(reload)
  useEffect(() => {
    atual.current = reload
  }, [reload])
  useEffect(() => {
    if (!ativo) return
    const timer = setInterval(() => void atual.current(), RELEITURA_COM_A_VISAO_ABERTA_MS)
    return () => clearInterval(timer)
  }, [ativo])
}
