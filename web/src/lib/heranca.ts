/**
 * De onde uma requisição ou pasta herda a autenticação: a cadeia de pastas até
 * a coleção, lida da árvore. É conta pura — quem busca as pastas no servidor é
 * o hook que a usa —, para ser testada sem React.
 */

import type { NivelDeAuth } from './auth-fields.ts'
import type { Collection, Folder, TreeNode } from './types.ts'

/**
 * Os ids das pastas de `folderId` até a raiz, da mais próxima para a mais
 * externa — a ordem em que a herança sobe. `folderId` vazio é a raiz da
 * coleção: não há pasta no caminho, e a lista é vazia. Uma pasta que não está
 * na árvore devolve null: a árvore é de outra coleção, ou ainda não chegou, e
 * uma cadeia inventada apontaria o dono errado.
 */
export function cadeiaDePastas(
  nodes: readonly TreeNode[],
  folderId: string | null | undefined,
): string[] | null {
  if (!folderId) return []
  const caminho: string[] = []
  const descer = (lista: readonly TreeNode[]): boolean => {
    for (const node of lista) {
      if (node.type !== 'folder') continue
      caminho.push(node.id)
      if (node.id === folderId || descer(node.children ?? [])) return true
      caminho.pop()
    }
    return false
  }
  return descer(nodes) ? caminho.reverse() : null
}

/**
 * As pastas da cadeia (ids de `cadeiaDePastas`) com nome e tipo de
 * autenticação tirados da própria árvore, que traz `authType` em cada pasta.
 * Devolve null se alguma pasta da cadeia não tem o campo (servidor antigo) ou
 * não está na árvore: aí quem chama busca as pastas no servidor, em vez de
 * tomar a ausência por "herdar" e apontar o dono errado.
 */
export function pastasDaArvore(
  nodes: readonly TreeNode[],
  cadeia: readonly string[],
): Pick<Folder, 'name' | 'auth'>[] | null {
  const porId = new Map<string, TreeNode>()
  const indexar = (lista: readonly TreeNode[]) => {
    for (const node of lista) {
      if (node.type !== 'folder') continue
      porId.set(node.id, node)
      indexar(node.children ?? [])
    }
  }
  indexar(nodes)
  const pastas: Pick<Folder, 'name' | 'auth'>[] = []
  for (const id of cadeia) {
    const node = porId.get(id)
    if (!node?.authType) return null
    pastas.push({ name: node.name, auth: { type: node.authType } })
  }
  return pastas
}

/**
 * Os níveis da herança, da pasta mais próxima até a coleção, no formato que
 * `resolverHeranca` lê. Uma pasta que não veio do servidor fica de fora do
 * cálculo por quem chama: aqui chegam só as que vieram.
 */
export function niveisDeAuth(
  pastas: readonly Pick<Folder, 'name' | 'auth'>[],
  colecao: Pick<Collection, 'name' | 'auth'>,
): NivelDeAuth[] {
  return [
    ...pastas.map((p): NivelDeAuth => ({ origem: 'pasta', nome: p.name, auth: p.auth })),
    { origem: 'coleção', nome: colecao.name, auth: colecao.auth },
  ]
}
