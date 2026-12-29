/**
 * As contas da barra de abas, que mostra numa lista só as abas de requisição,
 * as de mock e as de serviço em contêiner: o que cada aba escreve no selo, no rótulo, na
 * dica e na marca de alterada, quando o nome da coleção aparece, quantas abas
 * o "fechar todas" conta como trabalho a perder e para onde vai a aba
 * arrastada.
 *
 * Moram aqui, fora do componente, porque são o que se testa sem DOM: a barra
 * (components/request-tabs.tsx) e os atalhos (App.tsx) só as chamam.
 */

// A extensão vai escrita nos imports de valor porque este módulo também é
// carregado direto pelo Node, nos testes, e lá ela é obrigatória.
import type { Textos } from '../i18n/index.ts'
import { abaAlterada, colecaoDaAba, ehAbaDeMock, ehAbaDeServico, temTrabalhoNaoSalvo, type AbaAberta } from './tabs.ts'
import { seloDaRequisicao } from './protocolo.ts'

/**
 * O que vai no selo do método. Numa URL de socket o verbo não se aplica, e
 * numa operação GraphQL ele diz pouco: o que identifica a aba de requisição é
 * o protocolo dela (`seloDaRequisicao`). O mock não tem esse caso — o servidor
 * de mock só atende HTTP.
 */
export function metodoDaAba(aba: AbaAberta): string {
  // O serviço não tem verbo: a barra mostra o ícone dele no lugar do selo.
  if (ehAbaDeServico(aba)) return ''
  if (ehAbaDeMock(aba)) return aba.draft.method
  return seloDaRequisicao(aba.draft)
}

/**
 * O texto da aba. O mock pode ficar sem nome — o que o identifica, então, é a
 * rota —, e sem os dois sobra a palavra "Mock", para a aba (e o "Fechar …" do
 * botão dela) nunca ficar em branco. A requisição sempre tem nome.
 */
export function rotuloDaAba(aba: AbaAberta, t: Textos): string {
  // Um serviço novo ainda sem nome é "Serviço", como o mock sem nome é "Mock".
  if (ehAbaDeServico(aba)) return aba.draft.name.trim() || t.servicos.abas.servico
  if (!ehAbaDeMock(aba)) return aba.draft.name
  return aba.draft.name.trim() || aba.draft.path.trim() || t.navegacao.abas.mock
}

/**
 * A dica da aba: o nome (com a coleção na frente, quando a barra a mostra), o
 * destino — o método e a URL da requisição; num mock, "Mock", o método e o
 * caminho — e os atalhos da barra.
 */
export function dicaDaAba(aba: AbaAberta, t: Textos, colecao?: string): string {
  const titulo = `${colecao ? `${colecao} / ` : ''}${rotuloDaAba(aba, t)}`
  const destino = ehAbaDeServico(aba)
    ? t.servicos.abas.dica(aba.draft.pathPrefix || '/')
    : ehAbaDeMock(aba)
      ? t.navegacao.abas.dicaDoMock(aba.draft.method, aba.draft.path)
      : `${aba.draft.method}${aba.draft.url ? ` ${aba.draft.url}` : ''}`
  return `${titulo}\n${destino}\n${t.navegacao.abas.atalhos}`
}

/**
 * O nome do ponto de alterada da aba, ou null quando ela não está alterada.
 *
 * Numa coleção sincronizada com um arquivo a requisição do arquivo não se
 * salva: a marca diz "alterada", como o selo do editor, e não "não salva", que
 * sugeriria um Salvar que não existe. O mock não mora no arquivo — ele se
 * salva em qualquer coleção —, e por isso é sempre "não salva".
 */
export function marcaDeAlterada(aba: AbaAberta, t: Textos, somenteLeitura: boolean): string | null {
  if (!abaAlterada(aba)) return null
  if (!ehAbaDeMock(aba) && !ehAbaDeServico(aba) && aba.saved && somenteLeitura) return t.nucleo.sincronizada.alterada
  return t.comum.estados.naoSalva
}

/**
 * Se a barra mostra o nome da coleção em cada aba. Com abas de uma coleção só
 * seria ruído repetido em toda aba; com abas de coleções diferentes — de
 * qualquer tipo: uma requisição de uma e um mock de outra também — é o que
 * distingue duas abas homônimas.
 */
export function mostrarColecoes(abas: readonly AbaAberta[]): boolean {
  return new Set(abas.map(colecaoDaAba).filter(Boolean)).size > 1
}

/**
 * Quantas abas perdem trabalho ao fechar todas, dos dois tipos: é o número
 * que a confirmação do Alt+Shift+W diz, e com zero ela nem aparece.
 */
export function abasNaoSalvas(abas: readonly AbaAberta[]): number {
  return abas.filter(temTrabalhoNaoSalvo).length
}

/** Onde a aba arrastada seria solta: a aba sob o cursor e o lado dela. */
export interface AlvoDoArraste {
  indice: number
  /** Do lado direito da aba sob o cursor: a arrastada vai depois dela. */
  depois: boolean
}

/**
 * O índice final da aba arrastada, na lista inteira (os dois tipos), medido
 * sem ela — a forma que `moveTab` espera. Null quando a aba arrastada não está
 * mais na barra (fechada no meio do arraste).
 */
export function destinoDoArraste(ids: readonly string[], arrastada: string, alvo: AlvoDoArraste): number | null {
  const de = ids.indexOf(arrastada)
  if (de === -1) return null
  const para = alvo.depois ? alvo.indice + 1 : alvo.indice
  // Ao mover para a frente, tirar a aba da posição atual desloca o destino.
  return de < para ? para - 1 : para
}

// --- atalhos ---

/** O que o atalho lê da tecla: os campos de um `KeyboardEvent`. */
export interface TeclaDoAtalho {
  key: string
  code: string
  altKey: boolean
  shiftKey: boolean
  ctrlKey: boolean
  metaKey: boolean
}

/** A aba da frente, como o atalho a vê: o id e se ela é de mock. */
export interface AbaDoAtalho {
  id: string
  mock: boolean
}

/**
 * O que uma tecla faz nas abas. `nada` é uma tecla das abas sem efeito agora
 * (Alt+W sem aba): ela é consumida mesmo assim. Null é uma tecla que não é das
 * abas, e o evento fica intocado para quem mais quiser tratá-lo.
 */
export type AtalhoDasAbas =
  | { acao: 'salvar' | 'enviar' | 'fechar'; id: string }
  | { acao: 'fecharTodas' | 'confirmarFecharTodas' | 'nada' }

/**
 * Decide o atalho de teclado das abas: Ctrl/Cmd+S salva a aba da frente, de
 * qualquer tipo; Ctrl/Cmd+Enter envia a requisição; Alt+W fecha a da frente,
 * de qualquer tipo, e Alt+Shift+W fecha todas, pedindo confirmação quando há
 * `naoSalvas` (requisições e mocks com trabalho a perder).
 *
 * Numa aba de mock, Ctrl/Cmd+Enter não é das abas: quem roda o Testar é o
 * painel do mock, que sabe se há um teste correndo e o que está no pedido de
 * exemplo; aqui o evento passa intocado.
 */
export function atalhoDasAbas(e: TeclaDoAtalho, ativa: AbaDoAtalho | null, naoSalvas: number): AtalhoDasAbas | null {
  // Alt é o modificador das abas nesta interface, como em Alt + ← → para
  // reordená-las. Ctrl/Cmd + W, o atalho usual, é do navegador: ele fecha a
  // aba do próprio navegador e a página não consegue interceptá-lo.
  //
  // A tecla é reconhecida pelas duas vias porque no macOS Alt + W produz "∑":
  // `code` é a tecla apertada, e `key` cobre quem usa um layout em que o W não
  // está na posição do W.
  const ehW = e.code === 'KeyW' || e.key.toLowerCase() === 'w'
  if (e.altKey && !e.metaKey && !e.ctrlKey && ehW) {
    if (e.shiftKey) {
      // Perguntar por uma aba em branco seria só um obstáculo; a confirmação
      // existe para o que se perde de verdade.
      return { acao: naoSalvas > 0 ? 'confirmarFecharTodas' : 'fecharTodas' }
    }
    return ativa ? { acao: 'fechar', id: ativa.id } : { acao: 'nada' }
  }

  if (!(e.metaKey || e.ctrlKey) || !ativa) return null
  if (e.key === 'Enter') return ativa.mock ? null : { acao: 'enviar', id: ativa.id }
  if (e.key.toLowerCase() === 's') return { acao: 'salvar', id: ativa.id }
  return null
}
