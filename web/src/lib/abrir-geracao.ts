/**
 * Canal para abrir o diálogo "Gerar mocks com IA" fora da barra lateral
 * (sidebar.tsx), sem passar callback por props em toda a árvore — mesmo arranjo
 * de lib/abrir-configuracoes.ts. O diálogo fica para geração em lote; ajustes
 * de serviço ou mock individual usam o chat da aba IA.
 */

import type { AlvoInicial, Aplicado } from './geracao'

/** O que abrir: em que coleção, com que alvo, e o que fazer depois de gravar. */
export interface PedidoDeGeracao {
  /**
   * A coleção em que o diálogo abre e grava — a do mock, que pode não ser a
   * ativa. O diálogo diz de qual é quando ela não é a aberta.
   */
  collectionId: string
  alvo: AlvoInicial
  /** Depois de "Criar" gravar: quem pediu acompanha o que foi gravado. */
  aoAplicar?: (aplicado: Aplicado) => void
}

/**
 * Abre a geração; é a forma que a árvore da barra lateral usa por dentro. A
 * lista de mocks pede pelo canal (`pedirGeracao`).
 */
export type AbrirGeracao = (
  collectionId: string,
  alvo: AlvoInicial,
  aoAplicar?: (aplicado: Aplicado) => void,
) => void

type Ouvinte = (pedido: PedidoDeGeracao) => void

const ouvintes = new Set<Ouvinte>()

/** Pede a abertura da geração com IA. Sem ninguém escutando, nada acontece. */
export function pedirGeracao(pedido: PedidoDeGeracao): void {
  for (const ouvinte of ouvintes) ouvinte(pedido)
}

/** Escuta os pedidos; devolve a função que para de escutar. */
export function aoPedirGeracao(ouvinte: Ouvinte): () => void {
  ouvintes.add(ouvinte)
  return () => {
    ouvintes.delete(ouvinte)
  }
}
