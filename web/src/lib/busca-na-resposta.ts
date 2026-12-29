/** Utilitários puros para busca textual dentro do corpo de uma resposta. */

export interface OcorrenciaDeBusca {
  /** Índice 0-based da ocorrência no resultado total. */
  ordem: number
  /** Linha 0-based. */
  linha: number
  inicio: number
  fim: number
}

export interface ResultadoDeBusca {
  total: number
  ocorrencias: OcorrenciaDeBusca[]
  linhasComOcorrencia: Set<number>
}

export function buscarNoTexto(
  texto: string,
  consulta: string,
  diferenciarMaiusculas: boolean,
): ResultadoDeBusca {
  const linhasComOcorrencia = new Set<number>()
  if (!consulta) {
    return { total: 0, ocorrencias: [], linhasComOcorrencia }
  }
  const alvo = diferenciarMaiusculas ? consulta : consulta.toLowerCase()
  const linhas = texto.split('\n')
  const ocorrencias: OcorrenciaDeBusca[] = []
  let ordem = 0

  for (let i = 0; i < linhas.length; i++) {
    const base = diferenciarMaiusculas ? linhas[i] : linhas[i].toLowerCase()
    let pos = 0
    while (pos <= base.length - alvo.length) {
      const achado = base.indexOf(alvo, pos)
      if (achado < 0) break
      ocorrencias.push({ ordem, linha: i, inicio: achado, fim: achado + alvo.length })
      linhasComOcorrencia.add(i)
      ordem++
      pos = achado + Math.max(1, alvo.length)
    }
  }
  return { total: ocorrencias.length, ocorrencias, linhasComOcorrencia }
}

export interface TrechoDeLinha {
  texto: string
  destaque: boolean
  ordem?: number
}

/** Divide uma linha em trechos normais e destacados para renderização segura. */
export function fatiarLinhaComOcorrencias(
  linha: string,
  ocorrenciasDaLinha: readonly OcorrenciaDeBusca[],
): TrechoDeLinha[] {
  if (ocorrenciasDaLinha.length === 0) {
    return [{ texto: linha, destaque: false }]
  }
  const out: TrechoDeLinha[] = []
  let cursor = 0
  for (const oc of ocorrenciasDaLinha) {
    if (oc.inicio > cursor) {
      out.push({ texto: linha.slice(cursor, oc.inicio), destaque: false })
    }
    out.push({ texto: linha.slice(oc.inicio, oc.fim), destaque: true, ordem: oc.ordem })
    cursor = oc.fim
  }
  if (cursor < linha.length) {
    out.push({ texto: linha.slice(cursor), destaque: false })
  }
  return out
}
