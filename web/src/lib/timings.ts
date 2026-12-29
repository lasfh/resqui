/**
 * As fases de tempo de uma resposta organizadas para desenho: cada uma com o
 * lugar e a largura da sua barra numa escala comum, como numa cascata — DNS,
 * depois conexão, depois TLS, e assim por diante, cada uma começando onde a
 * anterior acabou.
 */

// A extensão vai escrita porque este módulo também é carregado direto pelo Node.
import { textos } from '../i18n/index.ts'
import type { Timings } from './types'

export type FaseId = 'dns' | 'connect' | 'tls' | 'firstByte' | 'download' | 'outros'

/** Uma linha da cascata. */
export interface Fase {
  id: FaseId
  /** O nome da fase no idioma em vigor quando a cascata foi montada. */
  rotulo: string
  /** Duração, em milissegundos; zero quando a fase não aconteceu. */
  ms: number
  /** Onde a barra começa e quanto ela ocupa, em porcentagem da escala. */
  inicio: number
  largura: number
  /** A fase não aconteceu — conexão reaproveitada, URL sem TLS. */
  ausente: boolean
}

/**
 * As fases da conexão, na ordem em que acontecem. Só os ids: o nome de cada
 * uma sai do dicionário na hora de montar a cascata, no idioma em vigor.
 */
const FASES: Exclude<FaseId, 'outros'>[] = ['dns', 'connect', 'tls', 'firstByte', 'download']

/** Um número que dá para somar: o servidor manda só milissegundos, mas o JSON não promete. */
function duracao(valor: unknown): number {
  return typeof valor === 'number' && Number.isFinite(valor) && valor > 0 ? valor : 0
}

/**
 * Monta a cascata. A escala é o tempo total da execução — ou a soma das fases,
 * se ela passar dele, para nenhuma barra sair da caixa.
 *
 * O que o total tem a mais que a soma das fases vira uma linha "Outros": o
 * envio do corpo, os saltos de redirecionamento (as fases são as do último) e
 * o que o próprio Resqui gasta. Sem ela as barras não fechariam a conta, e a
 * pessoa ficaria procurando onde foi parar o resto do tempo.
 */
export function fasesDoTempo(timings: Timings | undefined, totalMs: number): Fase[] {
  const rotulos = textos().resposta.tempo.fases
  const medidas = FASES.map((id) => ({ id, ms: duracao(timings?.[id]) }))
  const soma = medidas.reduce((total, f) => total + f.ms, 0)
  const total = duracao(totalMs)
  const escala = Math.max(total, soma)
  const pct = (ms: number) => (escala > 0 ? (ms / escala) * 100 : 0)

  const fases: Fase[] = []
  let decorrido = 0
  for (const f of medidas) {
    fases.push({
      id: f.id,
      rotulo: rotulos[f.id],
      ms: f.ms,
      inicio: pct(decorrido),
      largura: pct(f.ms),
      ausente: f.ms === 0,
    })
    decorrido += f.ms
  }

  const resto = total - soma
  // Menos de um décimo de milissegundo é arredondamento, não tempo gasto.
  if (resto >= 0.1) {
    fases.push({
      id: 'outros',
      rotulo: rotulos.outros,
      ms: resto,
      inicio: pct(decorrido),
      largura: pct(resto),
      ausente: false,
    })
  }
  return fases
}

/** Se há alguma fase medida — sem nenhuma, não há cascata a mostrar. */
export function temFases(timings: Timings | undefined): boolean {
  return FASES.some((id) => duracao(timings?.[id]) > 0)
}
