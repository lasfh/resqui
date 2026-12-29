/**
 * Quando o "Testar" de uma aba de mock deixa de ser o da aba da frente. Fica
 * fora do componente (components/mock-side-panel.tsx) para ser testado sem
 * React, e porque um arquivo de componente só exporta componentes.
 */

import type { MockTab } from './tabs'

/**
 * Se a aba `agora` é a mesma do Testar que estava em `antes`. O id não basta:
 * salvar um mock novo o troca (`mock:novo:<n>` → `mock:<id>`), e o mesmo faz
 * a geração com IA. O que atravessa as duas trocas é o teste guardado na aba,
 * que só muda de objeto quando muda o próprio teste — e aí o id é o mesmo.
 * Os dois trocados de uma vez é outra aba na frente.
 */
export function mesmaAbaDoTeste(antes: Pick<MockTab, 'id' | 'teste'>, agora: Pick<MockTab, 'id' | 'teste'>): boolean {
  return antes.id === agora.id || antes.teste === agora.teste
}
