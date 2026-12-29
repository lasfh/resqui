/**
 * Leituras da árvore de uma coleção que não dependem da tela: servem a quem
 * precisa das requisições em lista — os passos de um fluxo, o plano de uma
 * rodada de coleção.
 */

import type { TreeNode } from './types'

/** Uma requisição da coleção, com o lugar onde ela mora. */
export interface RequisicaoDisponivel {
  id: string
  name: string
  method: string
  /** As pastas até ela, terminadas em barra; vazio na raiz da coleção. */
  pasta: string
  /** `pasta` + nome, para a dica que aparece ao passar o mouse. */
  caminho: string
}

/**
 * Achata a árvore da coleção nas requisições que ela tem, na ordem da tela,
 * cada uma com o caminho onde mora: dois "Criar" em pastas diferentes precisam
 * ser distinguíveis numa lista sem hierarquia.
 */
export function requisicoesDaArvore(nodes: TreeNode[], prefixo = ''): RequisicaoDisponivel[] {
  return nodes.flatMap((node) => {
    if (node.type === 'folder') {
      return requisicoesDaArvore(node.children ?? [], `${prefixo}${node.name}/`)
    }
    return [
      {
        id: node.id,
        name: node.name,
        method: node.method ?? 'GET',
        pasta: prefixo,
        caminho: `${prefixo}${node.name}`,
      },
    ]
  })
}

/** Uma pasta da coleção, com o caminho até ela, para escolher o escopo de uma rodada. */
export interface PastaDisponivel {
  id: string
  name: string
  /** As pastas de fora para dentro, ela inclusive, separadas por barra. */
  caminho: string
  /** Quantas pastas há acima dela; zero na raiz da coleção. */
  nivel: number
  /** Requisições dentro dela, em qualquer profundidade. */
  requisicoes: number
}

/**
 * Lista as pastas da coleção em profundidade, na ordem da tela, cada uma com o
 * caminho e quantas requisições tem: uma pasta vazia aparece, mas quem monta o
 * seletor sabe que rodá-la não faria nada.
 */
export function pastasDaArvore(nodes: TreeNode[], prefixo = '', nivel = 0): PastaDisponivel[] {
  return nodes.flatMap((node) => {
    if (node.type !== 'folder') return []
    const caminho = `${prefixo}${node.name}`
    const filhos = node.children ?? []
    return [
      {
        id: node.id,
        name: node.name,
        caminho,
        nivel,
        requisicoes: requisicoesDaArvore(filhos).length,
      },
      ...pastasDaArvore(filhos, `${caminho}/`, nivel + 1),
    ]
  })
}

/**
 * As requisições que uma rodada percorre, em profundidade e na ordem da tela:
 * a coleção inteira com `folderId` nulo, ou só o que está dentro da pasta. O
 * caminho continua sendo o da coleção — dentro de uma pasta, "Pedidos/Criar"
 * diz mais do que "Criar". Pasta que não existe (apagada com o diálogo aberto)
 * dá lista vazia, e não a coleção inteira: rodar mais do que se pediu é pior
 * do que não rodar.
 */
export function requisicoesDoEscopo(
  nodes: TreeNode[],
  folderId: string | null,
): RequisicaoDisponivel[] {
  if (!folderId) return requisicoesDaArvore(nodes)
  const achada = acharPasta(nodes, folderId, '')
  if (!achada) return []
  return requisicoesDaArvore(achada.node.children ?? [], `${achada.prefixo}${achada.node.name}/`)
}

function acharPasta(
  nodes: TreeNode[],
  id: string,
  prefixo: string,
): { node: TreeNode; prefixo: string } | null {
  for (const node of nodes) {
    if (node.type !== 'folder') continue
    if (node.id === id) return { node, prefixo }
    const dentro = acharPasta(node.children ?? [], id, `${prefixo}${node.name}/`)
    if (dentro) return dentro
  }
  return null
}

/** O que o menu de uma requisição oferece. */
export type AcaoDaRequisicao = 'duplicar' | 'gerarCodigo' | 'gerarMock'

/**
 * As ações próprias de uma requisição no menu, na ordem. Numa coleção
 * sincronizada não se duplica (a requisição vem do arquivo), mas gerar código
 * e gerar mock com IA continuam: nenhum dos dois mexe na requisição, e os
 * mocks são da pessoa.
 */
export function acoesDaRequisicao(somenteLeitura: boolean, comGeracaoDeMock: boolean): AcaoDaRequisicao[] {
  return [
    ...(somenteLeitura ? [] : (['duplicar'] as const)),
    'gerarCodigo',
    ...(comGeracaoDeMock ? (['gerarMock'] as const) : []),
  ]
}

/** Zona de soltura relativa à linha alvo durante arrastar-e-soltar. */
export type ZonaDeSoltura = 'before' | 'inside' | 'after'

/** Destino calculado para a API de mover pasta ou requisição (posição 1-based). */
export interface DestinoDoMovimento {
  targetFolderId: string | null
  position: number
}

/** Informa se `alvoId` é descendente direto ou indireto de `raiz`. */
export function contemNo(raiz: TreeNode, alvoId: string): boolean {
  for (const filho of raiz.children ?? []) {
    if (filho.id === alvoId) return true
    if (filho.type === 'folder' && contemNo(filho, alvoId)) return true
  }
  return false
}

/** Devolve os irmãos diretos de um nível da árvore (raiz quando `parentId` é nulo). */
export function irmaosDoNivel(tree: TreeNode[], parentId: string | null): TreeNode[] {
  if (parentId === null) return tree
  return acharPasta(tree, parentId, '')?.node.children ?? []
}

/** Determina a zona de soltura a partir da posição vertical relativa (0..1) na linha. */
export function zonaDeSoltura(isFolder: boolean, ratioY: number): ZonaDeSoltura {
  if (!isFolder) return ratioY < 0.5 ? 'before' : 'after'
  if (ratioY < 0.25) return 'before'
  if (ratioY > 0.75) return 'after'
  return 'inside'
}

/** Verifica se `dragging` pode ser solto em relação a `target` sem criar ciclo. */
export function podeSoltarNo(dragging: TreeNode | null, target: TreeNode): boolean {
  if (!dragging || dragging.id === target.id) return false
  if (dragging.type === 'folder' && contemNo(dragging, target.id)) return false
  return true
}

/**
 * Calcula `(targetFolderId, position)` ao soltar `dragging` na `zona` de `target`.
 * Retorna `null` quando a ação é inválida ou não altera a posição atual.
 */
export function calcularDestinoDoMovimento(
  tree: TreeNode[],
  dragging: TreeNode,
  target: TreeNode,
  zona: ZonaDeSoltura,
): DestinoDoMovimento | null {
  if (!podeSoltarNo(dragging, target)) return null
  if (zona === 'inside') {
    if (target.type !== 'folder') return null
    const irmaos = irmaosDoNivel(tree, target.id)
    if (dragging.parentId === target.id && irmaos.at(-1)?.id === dragging.id) return null
    const semArrastado = irmaos.filter((n) => n.id !== dragging.id)
    return { targetFolderId: target.id, position: semArrastado.length + 1 }
  }

  const targetFolderId = target.parentId
  const irmaos = irmaosDoNivel(tree, targetFolderId)
  const semArrastado = irmaos.filter((n) => n.id !== dragging.id)
  const targetIdx = semArrastado.findIndex((n) => n.id === target.id)
  if (targetIdx < 0) return null

  const insertIdx = zona === 'before' ? targetIdx : targetIdx + 1
  if (dragging.parentId === targetFolderId) {
    const oldIdx = irmaos.findIndex((n) => n.id === dragging.id)
    if (oldIdx === insertIdx) return null
  }
  return { targetFolderId, position: insertIdx + 1 }
}

/** Calcula o destino ao deslocar um item uma posição acima (-1) ou abaixo (+1). */
export function destinoDoDeslocamento(
  tree: TreeNode[],
  node: TreeNode,
  direcao: -1 | 1,
): DestinoDoMovimento | null {
  const irmaos = irmaosDoNivel(tree, node.parentId)
  const atual = irmaos.findIndex((n) => n.id === node.id)
  if (atual < 0) return null
  const novo = atual + direcao
  if (novo < 0 || novo >= irmaos.length) return null
  return { targetFolderId: node.parentId, position: novo + 1 }
}

/** Calcula o destino ao mover um item de subpasta diretamente para a raiz. */
export function destinoParaRaiz(
  tree: TreeNode[],
  node: TreeNode,
  noInicio = false,
): DestinoDoMovimento | null {
  if (node.parentId === null) return null
  return { targetFolderId: null, position: noInicio ? 1 : tree.length + 1 }
}
