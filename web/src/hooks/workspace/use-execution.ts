import { useCallback, useRef, type RefObject } from 'react'
import { toast } from 'sonner'
import { foiInterrompido, reportError } from '@/hooks/workspace/feedback'
import { textos } from '@/i18n'
import type { CaminhoAteAqui } from '@/hooks/use-workspace'
import { api } from '@/lib/api'
import { paraExecucao } from '@/lib/request-model'
import { chaveEmCurso, type Tab } from '@/lib/tabs'
import {
  ehWebSocket,
  type ResponseModel,
  type SSEEvent,
  type VariableRef,
  type WSMessage,
} from '@/lib/types'
import { abrirSocket, type SocketController } from '@/lib/ws'

/** Quantas mensagens de uma sessão de WebSocket ficam na tela. */
const MAX_MENSAGENS_NA_TELA = 500

/** Quantos eventos SSE ficam em memória; o total real segue em `eventCount`. */
const MAX_EVENTOS_NA_TELA = 500

interface ExecutionDeps {
  /** Ref para não recriar as ações a cada tecla digitada no rascunho. */
  tabs: RefObject<Tab[]>
  patchTab: (tabId: string, patch: Partial<Tab>) => void
  /** Mapa antigo → novo de ids renomeados ao salvar, usado por `chaveEmCurso`. */
  renomeadas: RefObject<ReadonlyMap<string, string>>
  environmentId: string | null
  /** Notifica o workspace quando scripts alteram variáveis persistidas. */
  aoMudarVariaveis: (mudancas: VariableRef[]) => void
}

/**
 * Execução das abas (HTTP, SSE, WebSocket, gRPC e "executar até aqui").
 * Mantém `AbortController`s e sockets em refs fora do estado serializado da bancada.
 */
export function useExecution({ tabs, patchTab, renomeadas, environmentId, aoMudarVariaveis }: ExecutionDeps) {
  const fluxos = useRef(new Map<string, AbortController>())
  const sockets = useRef(new Map<string, SocketController>())

  /** Resolve a chave em `mapa` considerando renomeação de id durante o envio. */
  const emCurso = useCallback(
    (mapa: ReadonlyMap<string, unknown>, tabId: string) => chaveEmCurso(mapa, tabId, renomeadas.current),
    [renomeadas],
  )

  const avisarMudancas = useCallback(
    (respostas: (ResponseModel | null | undefined)[]) => {
      const mudancas = respostas.flatMap((r) => r?.script?.changes ?? [])
      if (mudancas.length > 0) aoMudarVariaveis(mudancas)
    },
    [aoMudarVariaveis],
  )

  /** Abre uma sessão de streaming (WebSocket ou gRPC) com repintura agrupada. */
  const conectarTab = useCallback(
    (tab: Tab) => {
      const tabId = tab.id
      let base: ResponseModel | null = null
      let mensagens: WSMessage[] = []
      let ultimoRender = 0
      let pintura: ReturnType<typeof setTimeout> | null = null

      const pintar = () => {
        pintura = null
        ultimoRender = Date.now()
        if (!base) return
        patchTab(tabId, {
          response: {
            ...base,
            messages: mensagens,
            messageCount: mensagens.at(-1)?.index ?? 0,
          },
        })
      }
      const agendarPintura = () => {
        if (pintura) return
        pintura = setTimeout(pintar, Math.max(0, 100 - (Date.now() - ultimoRender)))
      }
      const encerrar = () => {
        if (pintura) clearTimeout(pintura)
        sockets.current.delete(tabId)
      }

      const socket = abrirSocket(
        {
          request: paraExecucao(tab.draft),
          collectionId: tab.draft.collectionId,
          environmentId: environmentId ?? undefined,
        },
        {
          onOpen: (response) => {
            base = { ...response, messages: [], messageCount: 0 }
            mensagens = []
            patchTab(tabId, { response: base, running: true })
            avisarMudancas([response])
          },
          onMessage: (mensagem) => {
            mensagens = [...mensagens, mensagem].slice(-MAX_MENSAGENS_NA_TELA)
            agendarPintura()
          },
          onClosed: (response) => {
            encerrar()
            patchTab(tabId, {
              response: {
                ...response,
                messages: mensagens,
                messageCount: response.messageCount ?? mensagens.at(-1)?.index ?? 0,
              },
              running: false,
            })
          },
          onError: (mensagem, response) => {
            encerrar()
            patchTab(tabId, { running: false, ...(response ? { response } : {}) })
            // Com resposta, a falha já aparece no painel; o toast seria eco.
            if (!response) toast.error(mensagem)
            avisarMudancas([response])
          },
        },
      )
      sockets.current.set(tabId, socket)
      patchTab(tabId, { running: true })
    },
    [patchTab, environmentId, avisarMudancas],
  )

  const runTab = useCallback(
    async (tabId: string, opcoes?: { skipScripts?: boolean; grpcStreaming?: boolean }) => {
      const tab = tabs.current.find((t) => t.id === tabId)
      if (!tab) return
      if (!tab.draft.url.trim()) {
        toast.error(textos().nucleo.execucao.informeUrl)
        return
      }
      if (ehWebSocket(tab.draft.url)) {
        conectarTab(tab)
        return
      }
      const streamingGRPC =
        opcoes?.grpcStreaming ?? (tab.grpcStreamType !== undefined && tab.grpcStreamType !== 'unary')
      if (streamingGRPC) {
        conectarTab(tab)
        return
      }
      patchTab(tabId, { running: true })
      // Sem `options`: o servidor aplica as configurações salvas da coleção.
      const payload = {
        request: paraExecucao(tab.draft),
        collectionId: tab.draft.collectionId,
        environmentId: environmentId ?? undefined,
        ...(opcoes?.skipScripts ? { skipScripts: true } : {}),
      }

      const controle = new AbortController()
      fluxos.current.set(tabId, controle)

      // Agrupa eventos SSE em lotes de até 100 ms para não travar a aba em rajadas.
      let base: ResponseModel | null = null
      let recebidos: SSEEvent[] = []
      let ultimoRender = 0
      let pintura: ReturnType<typeof setTimeout> | null = null

      const pintar = () => {
        pintura = null
        ultimoRender = Date.now()
        if (!base) return
        patchTab(tabId, {
          response: {
            ...base,
            events: recebidos,
            // Índice do último evento preserva o total real mesmo após truncar a janela.
            eventCount: recebidos.at(-1)?.index ?? 0,
          },
        })
      }
      const agendarPintura = () => {
        if (pintura) return
        pintura = setTimeout(pintar, Math.max(0, 100 - (Date.now() - ultimoRender)))
      }

      try {
        const fluxo = {
          onStart: (inicio: ResponseModel) => {
            base = inicio
            recebidos = []
            pintar()
          },
          onEvent: (evento: SSEEvent) => {
            recebidos = [...recebidos, evento].slice(-MAX_EVENTOS_NA_TELA)
            agendarPintura()
          },
          signal: controle.signal,
        }
        const response = tab.saved
          ? await api.requests.run(tab.id, payload, fluxo)
          : await api.run(payload, fluxo)
        // Cancela pintura pendente para não sobrescrever a resposta final.
        if (pintura) clearTimeout(pintura)
        patchTab(tabId, {
          // Resumo final vem sem os eventos já recebidos no streaming.
          response: response.stream
            ? {
                ...response,
                events: recebidos,
                eventCount: response.eventCount ?? recebidos.at(-1)?.index ?? 0,
              }
            : response,
          running: false,
        })
        avisarMudancas([response])
      } catch (err) {
        if (pintura) clearTimeout(pintura)
        patchTab(tabId, { running: false })
        if (!foiInterrompido(err)) reportError(err, textos().nucleo.execucao.naoFoiPossivelExecutar)
      } finally {
        fluxos.current.delete(tabId)
      }
    },
    [tabs, patchTab, environmentId, conectarTab, avisarMudancas],
  )

  const runTabAte = useCallback(
    async (tabId: string, caminho: CaminhoAteAqui) => {
      const tab = tabs.current.find((t) => t.id === tabId)
      if (!tab) return
      patchTab(tabId, { running: true })
      // Cancelar aqui aborta a chamada no servidor e interrompe os passos seguintes.
      const controle = new AbortController()
      fluxos.current.set(tabId, controle)
      try {
        const relato = await api.flows.run(
          caminho.flow.id,
          {
            untilStepId: caminho.stepId,
            request: paraExecucao(tab.draft),
            environmentId: environmentId ?? undefined,
          },
          controle.signal,
        )
        // Exibe o último passo executado (esta requisição, ou o passo que falhou).
        const executados = relato.steps.filter((p) => p.response)
        patchTab(tabId, { response: executados.at(-1)?.response ?? null, running: false })
        avisarMudancas(relato.steps.map((p) => p.response))

        if (relato.error) {
          toast.error(relato.error)
          return
        }
        const capturadas = Object.keys(relato.variables ?? {})
        const t = textos()
        toast.success(t.nucleo.execucao.passosAntes(caminho.anteriores), {
          description: capturadas.length > 0 ? t.nucleo.execucao.capturado(capturadas.join(', ')) : undefined,
        })
      } catch (err) {
        patchTab(tabId, { running: false })
        if (!foiInterrompido(err)) reportError(err, textos().nucleo.execucao.naoFoiPossivelExecutarFluxo)
      } finally {
        fluxos.current.delete(tabId)
      }
    },
    [tabs, patchTab, environmentId, avisarMudancas],
  )

  const stopTab = useCallback(
    (tabId: string) => {
      const doSocket = emCurso(sockets.current, tabId)
      if (doSocket !== undefined) {
        sockets.current.get(doSocket)?.fechar()
        return
      }
      const doFluxo = emCurso(fluxos.current, tabId)
      if (doFluxo !== undefined) fluxos.current.get(doFluxo)?.abort()
    },
    [emCurso],
  )

  const sendMessage = useCallback(
    (tabId: string, texto: string) => {
      const doSocket = emCurso(sockets.current, tabId)
      if (doSocket !== undefined) sockets.current.get(doSocket)?.enviar(texto)
    },
    [emCurso],
  )

  const endStream = useCallback(
    (tabId: string) => {
      const doSocket = emCurso(sockets.current, tabId)
      if (doSocket !== undefined) sockets.current.get(doSocket)?.encerrarEnvio()
    },
    [emCurso],
  )

  /** Encerra fluxo ou socket ao fechar a aba. */
  const encerrar = useCallback(
    (tabId: string) => {
      const doFluxo = emCurso(fluxos.current, tabId)
      if (doFluxo !== undefined) fluxos.current.get(doFluxo)?.abort()
      const doSocket = emCurso(sockets.current, tabId)
      if (doSocket !== undefined) {
        sockets.current.get(doSocket)?.fechar()
        sockets.current.delete(doSocket)
      }
    },
    [emCurso],
  )

  /** O mesmo que `encerrar`, para todas as abas de uma vez. */
  const encerrarTodas = useCallback(() => {
    for (const fluxo of fluxos.current.values()) {
      fluxo.abort()
    }
    for (const socket of sockets.current.values()) {
      socket.fechar()
    }
    sockets.current.clear()
  }, [])

  return { runTab, runTabAte, stopTab, sendMessage, endStream, encerrar, encerrarTodas }
}
