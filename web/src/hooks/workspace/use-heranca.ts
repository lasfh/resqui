import { useEffect, useMemo, useRef, useState } from 'react'
import { useWorkspace } from '@/hooks/use-workspace'
import { api } from '@/lib/api'
import { resolverHeranca, type AuthHerdada } from '@/lib/auth-fields'
import { cadeiaDePastas, niveisDeAuth, pastasDaArvore } from '@/lib/heranca'
import type { Folder } from '@/lib/types'

/**
 * Resolve de onde vem a autenticação em modo `inherit`. Usa `authType` da
 * árvore quando presente; caso contrário busca cada pasta da cadeia uma vez
 * por versão da árvore. Retorna `undefined` se desconhecido e `null` se ninguém define.
 */
export function useHerancaDeAuth(
  collectionId: string | null | undefined,
  folderId: string | null | undefined,
): AuthHerdada | null | undefined {
  const { tree, collections, activeCollectionId } = useWorkspace()
  const colecao = collections.find((c) => c.id === collectionId) ?? null

  // A árvore só fala da coleção aberta: para outra, a cadeia é desconhecida.
  const cadeia = useMemo(
    () => (colecao && collectionId === activeCollectionId ? cadeiaDePastas(tree, folderId) : null),
    [colecao, collectionId, activeCollectionId, tree, folderId],
  )
  const chave = cadeia?.join('/') ?? null
  // O caminho comum: a árvore já diz tudo. null pede a busca pasta a pasta.
  const daArvore = useMemo(
    () => (cadeia && cadeia.length > 0 ? pastasDaArvore(tree, cadeia) : null),
    [cadeia, tree],
  )

  // As pastas já lidas, válidas enquanto a árvore for a mesma.
  const lidas = useRef<{ arvore: unknown; pastas: Map<string, Folder> }>({
    arvore: null,
    pastas: new Map(),
  })
  const [pastas, setPastas] = useState<{ chave: string; lista: Folder[] } | null>(null)

  useEffect(() => {
    if (cadeia === null || cadeia.length === 0 || daArvore !== null) return
    if (lidas.current.arvore !== tree) lidas.current = { arvore: tree, pastas: new Map() }
    const cache = lidas.current.pastas
    let vivo = true
    Promise.all(
      cadeia.map(async (id) => {
        const pronta = cache.get(id)
        if (pronta) return pronta
        const pasta = await api.folders.get(id)
        cache.set(id, pasta)
        return pasta
      }),
    )
      .then((lista) => {
        if (vivo) setPastas({ chave: cadeia.join('/'), lista })
      })
      .catch(() => {
        // Sem a cadeia inteira, o texto genérico; um dono pela metade mentiria.
      })
    return () => {
      vivo = false
    }
  }, [cadeia, tree, daArvore])

  return useMemo(() => {
    if (!colecao || cadeia === null) return undefined
    if (cadeia.length === 0) return resolverHeranca(niveisDeAuth([], colecao))
    if (daArvore) return resolverHeranca(niveisDeAuth(daArvore, colecao))
    if (pastas?.chave !== chave) return undefined
    return resolverHeranca(niveisDeAuth(pastas.lista, colecao))
  }, [colecao, cadeia, chave, pastas, daArvore])
}
