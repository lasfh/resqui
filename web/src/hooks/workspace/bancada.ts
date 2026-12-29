/**
 * A gravação da bancada no servidor (`PUT /api/workspace`), fora do React
 * para ser testada sem ele.
 */

import type { Workspace } from '../../lib/types.ts'

/**
 * Deduplica gravações de `PUT /api/workspace` comparando o JSON serializado.
 * Em caso de erro, limpa o último JSON apenas se nenhum envio mais novo ocorreu,
 * permitindo retentativa na próxima mudança.
 */
export function gravadorDaBancada(salvar: (bancada: Workspace) => Promise<unknown>): (bancada: Workspace) => void {
  let ultima: string | null = null
  return (bancada) => {
    const texto = JSON.stringify(bancada)
    if (texto === ultima) return
    ultima = texto
    salvar(bancada).catch(() => {
      if (ultima === texto) ultima = null
    })
  }
}
