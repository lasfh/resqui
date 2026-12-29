import { post, put, request } from './api.ts'

export interface UpdateStatus {
  currentVersion: string
  enabled: boolean
  available: boolean
  managed: boolean
  updateAvailable: boolean
  latestVersion?: string
  releaseUrl?: string
  checkedAt?: string
  lastError?: string
}

const EVENTO_ATUALIZACAO = 'resqui:update-status'

/** Cliente das rotas de verificação de novas versões (GET/PUT/POST /api/update*). */
export const apiUpdate = {
  get: (signal?: AbortSignal) => request<UpdateStatus>('/update', { signal }),
  setEnabled: (enabled: boolean) => put<UpdateStatus>('/update', { enabled }),
  checkNow: () => post<UpdateStatus>('/update/check', {}),
}

/** Avisa outros componentes (Configurações e banner) quando o estado muda. */
export function notificarStatusAtualizacao(status: UpdateStatus): void {
  if (typeof window === 'undefined') return
  window.dispatchEvent(new CustomEvent<UpdateStatus>(EVENTO_ATUALIZACAO, { detail: status }))
}

/** Escuta mudanças no estado de atualização emitidas pela própria interface. */
export function aoMudarStatusAtualizacao(handler: (status: UpdateStatus) => void): () => void {
  if (typeof window === 'undefined') return () => {}
  const ouvinte = (ev: Event) => {
    const detalhe = (ev as CustomEvent<UpdateStatus>).detail
    if (detalhe) handler(detalhe)
  }
  window.addEventListener(EVENTO_ATUALIZACAO, ouvinte)
  return () => window.removeEventListener(EVENTO_ATUALIZACAO, ouvinte)
}

/** Permite apenas URLs HTTPS antes de renderizar o link externo da release. */
export function urlDeReleaseSegura(raw?: string): string | null {
  if (!raw) return null
  try {
    const u = new URL(raw)
    if (u.protocol !== 'https:' || u.username || u.password) return null
    return u.href
  } catch {
    return null
  }
}
