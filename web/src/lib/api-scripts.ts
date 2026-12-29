/**
 * O cliente da API de scripts. Mora fora de lib/api.ts, como as outras áreas
 * novas, e usa as peças de lá: token, prefixo e tratamento de erro são os
 * mesmos.
 */

import { request } from './api.ts'
import type { ScriptCheckResult } from './scripts-types'

export const apiScripts = {
  /**
   * Confere a sintaxe de um script sem rodá-lo. Um script com erro não é uma
   * falha da chamada: volta `{ ok: false, error }`, com linha e coluna.
   * Aceita um sinal porque quem confere enquanto se digita desiste da
   * conferência anterior a cada tecla.
   */
  check: (code: string, signal?: AbortSignal) =>
    request<ScriptCheckResult>('/scripts/check', {
      method: 'POST',
      body: JSON.stringify({ code }),
      signal,
    }),
}
