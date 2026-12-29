/**
 * Contas puras do workspace sobre o que o servidor devolve: a requisição que
 * chega pronta para editar, a que uma rota de exemplos atualizou e os avisos
 * de uma gravação aceita pela metade. Ficam fora do provider para serem
 * testadas sem React.
 */

import type { AvisoDoServidor } from '../../lib/api.ts'
import { normalizarQuery } from '../../lib/query.ts'
import { normalizarRequisicao } from '../../lib/request-model.ts'
import type { Tab } from '../../lib/tabs.ts'
import type { RequestModel } from '../../lib/types.ts'

/** Normaliza URL/query e campos padrão de uma requisição recém-chegada. */
export function prontaParaEditar(req: RequestModel): RequestModel {
  return normalizarRequisicao(normalizarQuery(req))
}

/**
 * Atualiza `saved` com a versão do servidor e sincroniza apenas `examples` no
 * rascunho, preservando demais edições locais pendentes.
 */
export function aplicarRequisicaoDoServidor(tab: Tab, request: RequestModel): Tab {
  if (tab.id !== request.id) return tab
  return {
    ...tab,
    saved: request,
    draft: { ...tab.draft, examples: request.examples ?? [] },
  }
}

/** Propaga o novo nome para `saved` e `draft` para evitar sobrescrevê-lo no próximo Salvar. */
export function renomearRequisicaoDaAba(tab: Tab, id: string, name: string): Tab {
  if (tab.id !== id) return tab
  return { ...tab, saved: tab.saved && { ...tab.saved, name }, draft: { ...tab.draft, name } }
}

/** Formata avisos de gravação parcial em texto único (ou `null` se não houver avisos). */
export function avisosComoTexto(avisos: readonly AvisoDoServidor[]): string | null {
  if (avisos.length === 0) return null
  return avisos.map((a) => (a.path ? `${a.path}: ${a.message}` : a.message)).join(' ')
}
