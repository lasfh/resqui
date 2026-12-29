/**
 * Um pedido para abrir o diálogo de configurações numa aba, vindo de qualquer
 * lugar da tela — o "Abrir a aba IA" de um diálogo de geração sem credencial,
 * por exemplo. O diálogo mora na casca da aplicação (App.tsx); passar a
 * função de abri-lo por propriedade até lá embaixo amarraria cada componente
 * do caminho a um assunto que não é dele.
 */

type Ouvinte = (aba: string) => void

const ouvintes = new Set<Ouvinte>()

/** Pede a abertura das configurações na aba `aba` (o `id` dela no registro). */
export function pedirConfiguracoes(aba: string): void {
  for (const ouvinte of ouvintes) ouvinte(aba)
}

/** Escuta os pedidos; devolve a função que para de escutar. */
export function aoPedirConfiguracoes(ouvinte: Ouvinte): () => void {
  ouvintes.add(ouvinte)
  return () => {
    ouvintes.delete(ouvinte)
  }
}
