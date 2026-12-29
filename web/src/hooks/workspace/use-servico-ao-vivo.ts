import { useCallback, useSyncExternalStore } from 'react'
import { ApiError } from '@/lib/api'
import { acompanharServico } from '@/lib/api-servicos'
import {
  aplicarEventos,
  consoleGuardado,
  guardarConsole,
  limparConsole,
  seguirSeq,
  type ConsoleDoServico,
} from '@/lib/console-do-servico'
import type { ServiceEvent, ServiceStatus } from '@/lib/servicos-types'

/** O que a aba de um serviço lê ao vivo: o console (com o estado) e se o SSE está ligado. */
export interface ServicoAoVivo {
  console: ConsoleDoServico
  conectado: boolean
  /** O SSE respondeu 404: o serviço não existe mais no servidor (a aba confere e fecha). */
  removido?: boolean
  /**
   * Motivo de interrupção definitiva das tentativas (404, 403 ou 503), permitindo
   * exibir erro e botão "Tentar de novo" (`reconectarServico`).
   */
  desistiu?: MotivoDaDesistencia
}

export type MotivoDaDesistencia = 'removido' | 'recusado' | 'indisponivel'

/** Uma única ligação SSE por serviço, compartilhada entre cabeçalho e console. */
interface Ligacao {
  estado: ServicoAoVivo
  ouvintes: Set<() => void>
  /** Os eventos que chegaram e ainda não foram para a tela (a rajada é desenhada de uma vez). */
  pendentes: ServiceEvent[]
  desenho: ReturnType<typeof setTimeout> | null
  parada: AbortController | null
  /** O fechamento adiado quando o último ouvinte sai (trocar de painel não reconecta). */
  fechamento: ReturnType<typeof setTimeout> | null
}

const ligacoes = new Map<string, Ligacao>()

/** De quanto em quanto a tela desenha as linhas que chegaram: até 10 vezes por segundo. */
const INTERVALO_DE_DESENHO_MS = 100
/** A primeira espera para reconectar; dobra a cada falha, até o teto. */
const ESPERA_INICIAL_MS = 500
const ESPERA_MAXIMA_MS = 5000
/** Quanto a ligação fica aberta depois de o último ouvinte sair. */
const SOBREVIDA_MS = 3000

function avisar(l: Ligacao) {
  for (const ouvinte of l.ouvintes) ouvinte()
}

function mudar(serviceId: string, l: Ligacao, estado: ServicoAoVivo) {
  l.estado = estado
  guardarConsole(serviceId, estado.console)
  avisar(l)
}

/** Desenha a rajada: os eventos pendentes entram no console de uma vez. */
function desenhar(serviceId: string, l: Ligacao) {
  l.desenho = null
  if (l.pendentes.length === 0) return
  const eventos = l.pendentes
  l.pendentes = []
  mudar(serviceId, l, { ...l.estado, console: aplicarEventos(l.estado.console, eventos) })
}

/**
 * Mantém a conexão SSE reconectando com backoff exponencial a partir de `after`.
 * Interrompe definitivamente em 404, 403 ou 503.
 */
async function manter(serviceId: string, l: Ligacao, parada: AbortController) {
  let espera = ESPERA_INICIAL_MS
  while (!parada.signal.aborted) {
    // Inclui eventos ainda pendentes de render no `after`.
    if (l.desenho) clearTimeout(l.desenho)
    desenhar(serviceId, l)
    let visto = l.estado.console.ultimo
    // Lacuna no `seq` (ou `dropped` após uma linha) indica overflow na fila do SSE:
    // reconecta imediatamente a partir da última linha contígua no anel do servidor.
    let buraco = false
    let leuLinha = false
    const conexao = new AbortController()
    const largar = () => conexao.abort()
    parada.signal.addEventListener('abort', largar)
    try {
      await acompanharServico(
        serviceId,
        visto,
        (evento) => {
          if (buraco) return
          const seq = seguirSeq(visto, evento, leuLinha)
          if (seq.buraco) {
            buraco = true
            conexao.abort()
            return
          }
          visto = seq.visto
          if (evento.event === 'log') leuLinha = true
          if (!l.estado.conectado) mudar(serviceId, l, { ...l.estado, conectado: true, desistiu: undefined })
          espera = ESPERA_INICIAL_MS
          l.pendentes.push(evento)
          l.desenho ??= setTimeout(() => desenhar(serviceId, l), INTERVALO_DE_DESENHO_MS)
        },
        conexao.signal,
      )
    } catch (err) {
      if (err instanceof ApiError && err.status === 404) {
        mudar(serviceId, l, { ...l.estado, conectado: false, removido: true, desistiu: 'removido' })
        return
      }
      if (err instanceof ApiError && (err.status === 403 || err.status === 503)) {
        mudar(serviceId, l, { ...l.estado, conectado: false, desistiu: err.status === 403 ? 'recusado' : 'indisponivel' })
        return
      }
    } finally {
      parada.signal.removeEventListener('abort', largar)
    }
    if (parada.signal.aborted) return
    if (buraco) continue
    if (l.estado.conectado) mudar(serviceId, l, { ...l.estado, conectado: false })
    await new Promise((pronto) => setTimeout(pronto, espera))
    espera = Math.min(espera * 2, ESPERA_MAXIMA_MS)
  }
}

function ligacaoDe(serviceId: string): Ligacao {
  let l = ligacoes.get(serviceId)
  if (!l) {
    l = {
      // O console guardado de uma vez anterior: a reconexão pede só o que veio depois.
      estado: { console: consoleGuardado(serviceId), conectado: false },
      ouvintes: new Set(),
      pendentes: [],
      desenho: null,
      parada: null,
      fechamento: null,
    }
    ligacoes.set(serviceId, l)
  }
  return l
}

/** Põe o laço da ligação para rodar, se ele não está rodando. */
function ligar(serviceId: string, l: Ligacao) {
  if (l.parada) return
  const parada = new AbortController()
  l.parada = parada
  void manter(serviceId, l, parada).finally(() => {
    // Libera a vaga se o próprio laço encerrou (404/403/503) para permitir reconexão.
    if (l.parada === parada) l.parada = null
  })
}

function assinar(serviceId: string, ouvinte: () => void): () => void {
  const l = ligacaoDe(serviceId)
  l.ouvintes.add(ouvinte)
  if (l.fechamento) {
    clearTimeout(l.fechamento)
    l.fechamento = null
  }
  ligar(serviceId, l)
  return () => {
    l.ouvintes.delete(ouvinte)
    if (l.ouvintes.size > 0) return
    l.fechamento = setTimeout(() => {
      l.fechamento = null
      if (l.ouvintes.size > 0) return
      l.parada?.abort()
      l.parada = null
      if (l.desenho) clearTimeout(l.desenho)
      desenhar(serviceId, l)
      ligacoes.delete(serviceId)
    }, SOBREVIDA_MS)
  }
}

/** Assina a ligação SSE fora do React; retorna a função de cancelamento. */
export function assinarAoVivo(serviceId: string, ouvinte: () => void): () => void {
  return assinar(serviceId, ouvinte)
}

/** O que a ligação de um serviço tem agora (o mesmo que o hook lê). */
export function estadoAoVivo(serviceId: string): ServicoAoVivo {
  return ligacaoDe(serviceId).estado
}

const NADA: ServicoAoVivo = { console: consoleGuardado(''), conectado: false }

/**
 * O console e o estado de um serviço salvo, ao vivo pelo SSE dele. Sem
 * serviço (uma aba de serviço nunca salvo), nada: não há o que acompanhar.
 */
export function useServicoAoVivo(serviceId: string | null): ServicoAoVivo {
  const inscrever = useCallback(
    (ouvinte: () => void) => (serviceId ? assinar(serviceId, ouvinte) : () => {}),
    [serviceId],
  )
  const ler = useCallback(() => (serviceId ? ligacaoDe(serviceId).estado : NADA), [serviceId])
  return useSyncExternalStore(inscrever, ler, ler)
}

/**
 * Põe no console ao vivo o estado que uma ação devolveu (ligar, desligar,
 * Aprovar, Baixar): o SSE traria o mesmo, mas a tela não espera por ele.
 */
export function injetarStatus(serviceId: string, status: ServiceStatus): void {
  const l = ligacoes.get(serviceId)
  if (!l) return
  mudar(serviceId, l, { ...l.estado, console: { ...l.estado.console, status } })
}

/**
 * O "Tentar de novo" do console que desistiu: esquece a desistência e abre o
 * laço outra vez (só se ninguém o abriu antes).
 */
export function reconectarServico(serviceId: string): void {
  const l = ligacoes.get(serviceId)
  if (!l || l.parada) return
  mudar(serviceId, l, { ...l.estado, desistiu: undefined, removido: undefined })
  ligar(serviceId, l)
}

/** O "Limpar a tela" do console. */
export function limparConsoleAoVivo(serviceId: string): void {
  const l = ligacaoDe(serviceId)
  mudar(serviceId, l, { ...l.estado, console: limparConsole(l.estado.console) })
}
