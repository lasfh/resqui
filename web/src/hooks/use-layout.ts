import { useCallback, useEffect, useState } from 'react'

/** Onde a resposta fica em relação à requisição. */
export type Layout = 'abaixo' | 'direita'

const STORAGE_KEY = 'resqui.layout'

function inicial(): Layout {
  try {
    const salvo = localStorage.getItem(STORAGE_KEY)
    if (salvo === 'abaixo' || salvo === 'direita') return salvo
  } catch {
    // localStorage indisponível (modo privado): cai no padrão
  }
  return 'abaixo'
}

/**
 * Alterna entre resposta abaixo e ao lado, persistindo no `localStorage`
 * (preferência por janela/monitor, não da coleção).
 */
export function useLayout() {
  const [layout, setLayout] = useState<Layout>(inicial)

  useEffect(() => {
    try {
      localStorage.setItem(STORAGE_KEY, layout)
    } catch {
      // preferência não persistida; a sessão atual segue normalmente
    }
  }, [layout])

  const toggle = useCallback(
    () => setLayout((l) => (l === 'abaixo' ? 'direita' : 'abaixo')),
    [],
  )
  return { layout, toggle }
}
