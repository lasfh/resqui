import { toast } from 'sonner'
import { ApiError } from '@/lib/api'
import { comoFrase } from '@/lib/format'

/**
 * Exibe erro em toast com `acao` e a mensagem da API (quando houver).
 * HTTP 403 vira warning porque representa recusa esperada de regra (ex.: somente leitura).
 */
export function reportError(err: unknown, acao: string) {
  if (err instanceof ApiError && err.status === 403) {
    toast.warning(err.message)
    return
  }
  const causa = err instanceof ApiError ? comoFrase(err.message) : ''
  if (causa && causa !== acao) toast.error(acao, { description: causa })
  else toast.error(acao)
}

/** Parar é uma escolha de quem clicou, e não uma falha a relatar. */
export function foiInterrompido(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError'
}
