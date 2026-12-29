import { createContext, useContext } from 'react'
import type { OrigemVariavel, VariavelEmVigor } from '@/lib/types'

/**
 * Contexto dedicado às variáveis `{{...}}`: permite usar campos com sugestão
 * fora do workspace e evita re-render de cada linha de tabela a cada mudança no
 * restante da aplicação.
 */
export interface VariablesValue {
  /** Variáveis em vigor (ordem alfabética, precedência resolvida via `lib/variables.ts`). */
  variables: VariavelEmVigor[]
  /** Conjunto dos nomes definidos, pré-calculado pelo provider para o realce. */
  conhecidas: ReadonlySet<string>
  /**
   * Variáveis dinâmicas (`$guid`, etc.) com `$`. Separadas de `conhecidas` para
   * receberem realce próprio e permitirem que variáveis do usuário tenham precedência.
   */
  dinamicas: readonly string[]
  /** Grava uma variável e devolve o escopo usado (ou null). Ausente em modo somente leitura. */
  setVariable?: (name: string, value: string) => Promise<OrigemVariavel | null>
  /** Escopo de destino para novas variáveis (ou null se não houver onde gravar). */
  destinoDeNova: OrigemVariavel | null
}

const SEM_VARIAVEIS: VariablesValue = {
  variables: [],
  conhecidas: new Set(),
  dinamicas: [],
  destinoDeNova: null,
}

/** O valor precisa ser memoizado (`useMemo`): cada troca redesenha todos os campos da tela. */
export const VariablesContext = createContext<VariablesValue>(SEM_VARIAVEIS)

export function useVariables(): VariablesValue {
  return useContext(VariablesContext)
}
