/**
 * O console de um serviço na tela: as linhas que o SSE trouxe, o estado mais
 * novo, até onde já se leu (`ultimo`, o `after` de quem reconecta) e quantas
 * linhas o anel do servidor descartou antes de a tela vê-las.
 *
 * Fica fora do componente, como função pura sobre os eventos, para o teste
 * passar um SSE falso e conferir o `after`, o `dropped` e a linha repetida de
 * uma reconexão. E fica guardado por serviço enquanto a página vive
 * (`guardarConsole`): trocar de aba e voltar retoma do `after`, sem pedir de
 * novo as linhas que já estão na tela.
 */

// A extensão vai escrita nos imports de valor porque este módulo também é
// carregado direto pelo Node, nos testes, e lá ela é obrigatória.
import { localeDoIntl } from '../i18n/index.ts'
import type { ServiceEvent, ServiceLogLine, ServiceLogSource, ServiceStatus } from './servicos-types.ts'

/**
 * Quantas linhas a tela guarda por serviço: as mesmas 5000 do anel do
 * servidor. Mais que isso seria memória da página por uma lista que
 * ninguém lê de cima a baixo; a cópia leva o que está na tela.
 */
export const MAX_LINHAS_DO_CONSOLE = 5000

/** As fontes de uma linha, na ordem do filtro. */
export const FONTES_DO_CONSOLE: readonly ServiceLogSource[] = ['stdout', 'stderr', 'resqui', 'request']

/** O console de um serviço como a tela o tem agora. */
export interface ConsoleDoServico {
  linhas: readonly ServiceLogLine[]
  /** O maior `seq` já recebido; 0 antes da primeira linha. */
  ultimo: number
  /** Quantas linhas o anel do servidor descartou sem a tela ver (soma dos `dropped`). */
  descartadas: number
  /** O estado mais novo que o SSE trouxe; null antes do primeiro. */
  status: ServiceStatus | null
}

/** O console de quem ainda não recebeu nada. */
export function consoleVazio(): ConsoleDoServico {
  return { linhas: [], ultimo: 0, descartadas: 0, status: null }
}

/**
 * O console depois de um evento. A linha com `seq` que já se viu é ignorada:
 * uma reconexão com o `after` certo não repete nada, mas uma que chegue
 * depois de outra (duas abas, um `after` velho) não pode duplicar o console.
 * Passando do teto, saem as mais velhas.
 */
export function aplicarEvento(c: ConsoleDoServico, evento: ServiceEvent): ConsoleDoServico {
  switch (evento.event) {
    case 'state':
      return { ...c, status: evento.data }
    case 'dropped':
      return { ...c, descartadas: c.descartadas + evento.data.n }
    case 'reset':
      // O Resqui reiniciou com a página aberta: o anel recomeçou do 1, e as
      // linhas guardadas (e o `ultimo` delas) são da sessão anterior. Sem
      // esvaziar, toda linha nova até passar do `seq` velho seria descartada
      // como repetida e o console ficaria mudo.
      return { ...c, linhas: [], ultimo: 0, descartadas: 0 }
    case 'log': {
      if (evento.data.seq <= c.ultimo) return c
      const linhas = [...c.linhas, evento.data]
      return {
        ...c,
        linhas: linhas.length > MAX_LINHAS_DO_CONSOLE ? linhas.slice(linhas.length - MAX_LINHAS_DO_CONSOLE) : linhas,
        ultimo: evento.data.seq,
      }
    }
  }
}

/**
 * O `seq` de uma ligação ao SSE: `visto` é a última linha que ela entregou.
 * O `dropped` que abre a ligação, antes da primeira linha dela, são as linhas
 * que o anel já descartou: avança o `visto` sem ser buraco, porque elas não
 * voltam. Depois de a ligação entregar uma linha (`leuLinha`), o `dropped` é
 * outro: o servidor pulou linhas desta ligação porque a fila dela encheu numa
 * rajada, e elas ainda estão no anel.
 * Esse, e a linha que pula a seguinte, são buraco: quem acompanha reconecta
 * com o `after` do `visto`, e o servidor manda o que falta — ou, se o anel já
 * girou, o `dropped` de abertura da ligação nova, que aí vale.
 */
export function seguirSeq(
  visto: number,
  evento: ServiceEvent,
  leuLinha = false,
): { visto: number; buraco: boolean } {
  // O anel recomeçou (outra sessão do Resqui): a contagem volta ao zero.
  if (evento.event === 'reset') return { visto: 0, buraco: false }
  if (evento.event === 'dropped') {
    return leuLinha ? { visto, buraco: true } : { visto: visto + evento.data.n, buraco: false }
  }
  if (evento.event !== 'log') return { visto, buraco: false }
  if (visto > 0 && evento.data.seq > visto + 1) return { visto, buraco: true }
  return { visto: Math.max(visto, evento.data.seq), buraco: false }
}

/** Vários eventos de uma vez, na ordem em que chegaram: o SSE entrega em rajadas. */
export function aplicarEventos(c: ConsoleDoServico, eventos: readonly ServiceEvent[]): ConsoleDoServico {
  return eventos.reduce(aplicarEvento, c)
}

/**
 * "Limpar a tela": as linhas somem daqui, mas o `ultimo` fica — a próxima
 * reconexão não as traz de volta. O anel do servidor não é tocado.
 */
export function limparConsole(c: ConsoleDoServico): ConsoleDoServico {
  return { ...c, linhas: [], descartadas: 0 }
}

/** As linhas das fontes ligadas que contêm o texto do filtro (sem diferença de caixa). */
export function filtrarLinhas(
  linhas: readonly ServiceLogLine[],
  fontes: ReadonlySet<ServiceLogSource>,
  filtro: string,
): ServiceLogLine[] {
  const procura = filtro.trim().toLowerCase()
  return linhas.filter((l) => fontes.has(l.src) && (!procura || l.text.toLowerCase().includes(procura)))
}

/** Quantas linhas de cada fonte, para os números do filtro. */
export function contarPorFonte(linhas: readonly ServiceLogLine[]): Record<ServiceLogSource, number> {
  const contagem: Record<ServiceLogSource, number> = { stdout: 0, stderr: 0, resqui: 0, request: 0 }
  for (const l of linhas) if (Object.hasOwn(contagem, l.src)) contagem[l.src]++
  return contagem
}

/**
 * O formatador da hora, um por idioma. `toLocaleString` com opções monta um
 * formatador novo a cada chamada; reutilizar evita esse custo em listas longas.
 */
const formatadores = new Map<string, Intl.DateTimeFormat>()

function formatadorDaHora(): Intl.DateTimeFormat {
  const locale = localeDoIntl()
  let f = formatadores.get(locale)
  if (!f) {
    f = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })
    formatadores.set(locale, f)
  }
  return f
}

/** A hora de uma linha, como o console a mostra (horas, minutos e segundos). */
export function horaDaLinha(t: string): string {
  const data = new Date(t)
  return Number.isNaN(data.getTime()) ? '' : formatadorDaHora().format(data)
}

/**
 * As linhas como texto, para o "Copiar": hora, fonte e texto, uma por linha.
 * É caro (5000 linhas) e só serve no clique: quem desenha passa a função ao
 * botão, nunca o texto pronto.
 */
export function consoleComoTexto(linhas: readonly ServiceLogLine[]): string {
  return linhas.map((l) => `${horaDaLinha(l.t)} ${l.src} ${l.text}`).join('\n')
}

// --- o console guardado enquanto a página vive ---

const guardados = new Map<string, ConsoleDoServico>()

/** O console guardado de um serviço, ou o vazio. */
export function consoleGuardado(serviceId: string): ConsoleDoServico {
  return guardados.get(serviceId) ?? consoleVazio()
}

/** Guarda o console de um serviço para a próxima vez que a aba dele abrir. */
export function guardarConsole(serviceId: string, c: ConsoleDoServico): void {
  guardados.set(serviceId, c)
}

/** Esquece o console de um serviço apagado. */
export function esquecerConsole(serviceId: string): void {
  guardados.delete(serviceId)
}
