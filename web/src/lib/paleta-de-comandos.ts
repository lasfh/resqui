import type { TreeNode } from './types.ts'

export type GrupoDeComando =
  | 'requisicoes'
  | 'mocks'
  | 'colecoes'
  | 'ambientes'
  | 'fluxos'
  | 'acoes'

export interface ItemDaPaleta {
  id: string
  grupo: GrupoDeComando
  titulo: string
  subtitulo?: string
  palavrasChave?: string
  metodo?: string
  executar: () => void
}

export interface RequisicaoAchatada {
  id: string
  name: string
  method: string
  pasta: string
}

const ORDEM_GRUPOS: GrupoDeComando[] = [
  'requisicoes',
  'mocks',
  'colecoes',
  'ambientes',
  'fluxos',
  'acoes',
]

/** Normaliza acentos e caixa para busca tolerante a idioma e teclado. */
export function normalizarTextoBusca(texto: string): string {
  return texto
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .trim()
}

/** Percorre a árvore da coleção e devolve as requisições com o caminho da pasta. */
export function achatarArvoreDeRequisicoes(
  nos: readonly TreeNode[],
  prefixoPasta = '',
): RequisicaoAchatada[] {
  const saida: RequisicaoAchatada[] = []
  for (const no of nos) {
    if (no.type === 'folder') {
      const caminho = prefixoPasta ? `${prefixoPasta} / ${no.name}` : no.name
      if (no.children?.length) {
        saida.push(...achatarArvoreDeRequisicoes(no.children, caminho))
      }
      continue
    }
    saida.push({
      id: no.id,
      name: no.name,
      method: no.method ?? 'GET',
      pasta: prefixoPasta,
    })
  }
  return saida
}

/**
 * Filtra itens com busca multi-termo e ordena por relevância mantendo os grupos
 * na ordem natural da paleta.
 */
export function filtrarItensDaPaleta(
  itens: readonly ItemDaPaleta[],
  consulta: string,
): ItemDaPaleta[] {
  const termos = normalizarTextoBusca(consulta).split(/\s+/).filter(Boolean)
  if (termos.length === 0) {
    return [...itens].sort(
      (a, b) => ORDEM_GRUPOS.indexOf(a.grupo) - ORDEM_GRUPOS.indexOf(b.grupo),
    )
  }

  const pontuados: { item: ItemDaPaleta; score: number }[] = []
  for (const item of itens) {
    const titulo = normalizarTextoBusca(item.titulo)
    const subtitulo = normalizarTextoBusca(item.subtitulo ?? '')
    const extras = normalizarTextoBusca(`${item.metodo ?? ''} ${item.palavrasChave ?? ''}`)
    const tudo = `${titulo} ${subtitulo} ${extras}`

    if (!termos.every((t) => tudo.includes(t))) continue

    let score = 0
    for (const t of termos) {
      if (titulo.startsWith(t)) score += 100
      else if (titulo.includes(t)) score += 50
      else if (subtitulo.includes(t)) score += 20
      else score += 10
    }
    pontuados.push({ item, score })
  }

  pontuados.sort((a, b) => {
    if (b.score !== a.score) return b.score - a.score
    const ga = ORDEM_GRUPOS.indexOf(a.item.grupo)
    const gb = ORDEM_GRUPOS.indexOf(b.item.grupo)
    if (ga !== gb) return ga - gb
    return a.item.titulo.localeCompare(b.item.titulo)
  })
  return pontuados.map((p) => p.item)
}

/** Agrupa itens preservando a ordem recebida dentro de cada grupo. */
export function agruparItensDaPaleta(
  itens: readonly ItemDaPaleta[],
): { grupo: GrupoDeComando; itens: ItemDaPaleta[] }[] {
  const mapa = new Map<GrupoDeComando, ItemDaPaleta[]>()
  for (const item of itens) {
    const lista = mapa.get(item.grupo)
    if (lista) lista.push(item)
    else mapa.set(item.grupo, [item])
  }
  return ORDEM_GRUPOS.filter((g) => mapa.has(g)).map((grupo) => ({
    grupo,
    itens: mapa.get(grupo)!,
  }))
}
