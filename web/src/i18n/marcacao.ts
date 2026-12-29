import { createElement, Fragment, type ReactNode } from 'react'

/**
 * Concatena texto e nós React num `Fragment`, mantendo os dicionários em `.ts`
 * sem JSX (carregáveis direto pelo Node nos testes) e evitando warnings de `key`.
 */
export function marcar(...partes: ReactNode[]): ReactNode {
  return createElement(Fragment, null, ...partes)
}
