import { useEffect, useSyncExternalStore } from 'react'
import { aplicarPaletaDoHost, incorporacao, type PaletaDoHost } from '@/lib/incorporacao'

export type Theme = 'light' | 'dark'

interface ThemeState {
  theme: Theme
  doEditor: boolean
  tokens?: PaletaDoHost
}

const STORAGE_KEY = 'resqui.theme'
const ouvintes = new Set<() => void>()
let estado: ThemeState | null = null
let assinantesDoHost = 0
let cancelarOuvinteDoHost: (() => void) | null = null

function initialTheme(): Theme {
  try {
    if (typeof localStorage !== 'undefined') {
      const saved = localStorage.getItem(STORAGE_KEY)
      if (saved === 'light' || saved === 'dark') return saved
    }
  } catch {
    // localStorage indisponível (modo privado): cai no tema do sistema
  }
  if (typeof window !== 'undefined' && window.matchMedia?.('(prefers-color-scheme: dark)').matches) {
    return 'dark'
  }
  return 'light'
}

function estadoDoServidor(): ThemeState {
  return { theme: 'light', doEditor: false }
}

function lerEstado(): ThemeState {
  if (estado === null) {
    const doEditor = incorporacao().temaInicial
    estado = doEditor
      ? { theme: doEditor, doEditor: true }
      : { theme: initialTheme(), doEditor: false }
  }
  return estado
}

function aplicarNoDocumento(atual: ThemeState): void {
  if (typeof document === 'undefined' || !document.documentElement) return
  document.documentElement.classList.toggle('dark', atual.theme === 'dark')
  aplicarPaletaDoHost(document.documentElement.style, atual.doEditor ? atual.tokens : undefined)
  if (atual.doEditor) return
  try {
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(STORAGE_KEY, atual.theme)
    }
  } catch {
    // preferência não persistida; a sessão atual segue normalmente
  }
}

function atualizarEstado(proximo: ThemeState): void {
  estado = proximo
  aplicarNoDocumento(proximo)
  for (const ouvinte of [...ouvintes]) ouvinte()
}

function assinar(ouvinte: () => void): () => void {
  ouvintes.add(ouvinte)
  return () => {
    ouvintes.delete(ouvinte)
  }
}

/** Define explicitamente o tema claro ou escuro e o persiste fora do editor. */
export function definirTema(theme: Theme): void {
  if (theme !== 'light' && theme !== 'dark') return
  atualizarEstado({ theme, doEditor: false })
}

/** Alterna entre tema claro e escuro. */
export function alternarTema(): void {
  const atual = lerEstado()
  atualizarEstado({ theme: atual.theme === 'dark' ? 'light' : 'dark', doEditor: false })
}

/**
 * Gerencia tema claro/escuro sincronizado entre todos os consumidores.
 * Em modo embutido, segue o tema e a paleta enviados pelo editor sem gravar no
 * `localStorage`; uma escolha explícita do usuário volta a persistir.
 */
export function useTheme() {
  const atual = useSyncExternalStore(assinar, lerEstado, estadoDoServidor)

  useEffect(() => {
    assinantesDoHost++
    if (cancelarOuvinteDoHost === null) {
      cancelarOuvinteDoHost = incorporacao().aoTema((tema, cores) =>
        atualizarEstado({ theme: tema, doEditor: true, tokens: cores }),
      )
    }
    return () => {
      assinantesDoHost--
      if (assinantesDoHost === 0 && cancelarOuvinteDoHost !== null) {
        cancelarOuvinteDoHost()
        cancelarOuvinteDoHost = null
      }
    }
  }, [])

  useEffect(() => {
    aplicarNoDocumento(atual)
  }, [atual])

  return { theme: atual.theme, setTheme: definirTema, toggle: alternarTema }
}
