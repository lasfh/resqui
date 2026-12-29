import { diffDeLinhas, type DiffDeLinhas } from './diff-de-linhas.ts'
import { isJsonContent, isXmlContent, prettyJson, prettyXml } from './format.ts'

export interface RespostaParaDiff {
  status: number
  contentType?: string
  headers?: Record<string, string[]>
  body: string
}

export interface DiffDeCabecalho {
  nome: string
  tipo: 'adicionado' | 'removido' | 'alterado' | 'igual'
  antes?: string
  depois?: string
}

export interface ComparacaoDeRespostas {
  statusAntes: number
  statusDepois: number
  statusMudou: boolean
  cabecalhos: DiffDeCabecalho[]
  corpo: DiffDeLinhas
  identicas: boolean
}

export function prepararCorpoParaDiff(body: string, contentType?: string): string {
  if (!body) return ''
  if (isJsonContent(contentType ?? '')) return prettyJson(body)
  if (isXmlContent(contentType ?? '')) return prettyXml(body)
  return body
}

function normalizarMapaHeaders(
  headers?: Record<string, string[]>,
): Map<string, { nome: string; valor: string }> {
  const mapa = new Map<string, { nome: string; valor: string }>()
  if (!headers) return mapa
  for (const [k, vals] of Object.entries(headers)) {
    mapa.set(k.toLowerCase(), { nome: k, valor: vals.join(', ') })
  }
  return mapa
}

export function diffDeCabecalhos(
  base?: Record<string, string[]>,
  atual?: Record<string, string[]>,
): DiffDeCabecalho[] {
  const mBase = normalizarMapaHeaders(base)
  const mAtual = normalizarMapaHeaders(atual)
  const chaves = [...new Set([...mBase.keys(), ...mAtual.keys()])].sort()
  const out: DiffDeCabecalho[] = []
  for (const chave of chaves) {
    const a = mBase.get(chave)
    const b = mAtual.get(chave)
    if (a && !b) {
      out.push({ nome: a.nome, tipo: 'removido', antes: a.valor })
    } else if (!a && b) {
      out.push({ nome: b.nome, tipo: 'adicionado', depois: b.valor })
    } else if (a && b) {
      out.push({
        nome: b.nome,
        tipo: a.valor === b.valor ? 'igual' : 'alterado',
        antes: a.valor,
        depois: b.valor,
      })
    }
  }
  return out
}

export function compararRespostas(
  base: RespostaParaDiff,
  atual: RespostaParaDiff,
): ComparacaoDeRespostas {
  const corpoBase = prepararCorpoParaDiff(base.body, base.contentType)
  const corpoAtual = prepararCorpoParaDiff(atual.body, atual.contentType)
  const corpo = diffDeLinhas(corpoBase, corpoAtual)
  const cabecalhos = diffDeCabecalhos(base.headers, atual.headers)
  const statusMudou = base.status !== atual.status
  const headersMudaram = cabecalhos.some((h) => h.tipo !== 'igual')
  const corpoMudou = corpo.grandeDemais || corpo.mais > 0 || corpo.menos > 0
  return {
    statusAntes: base.status,
    statusDepois: atual.status,
    statusMudou,
    cabecalhos,
    corpo,
    identicas: !statusMudou && !headersMudaram && !corpoMudou,
  }
}
