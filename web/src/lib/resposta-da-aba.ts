/**
 * O que o painel da resposta e o editor da requisição tiram de uma resposta
 * para se ligarem um ao outro: qual aba da resposta mostrar quando chega uma
 * nova, e que linha marcar no editor de scripts quando um script da própria
 * requisição quebrou. Conta pura, testada sem React.
 */

import { textos, type Textos } from '../i18n/index.ts'
import type { RequestModel, ResponseModel, ScriptErrorAt } from './types.ts'

/** As duas fases como o editor de scripts as chama (o campo de `Scripts`). */
export type FaseDoEditor = 'preRequest' | 'test'

/** Uma marca de erro no editor, no formato de `CodeEditorError`. */
export interface MarcaDeErro {
  line: number
  column?: number
  message: string
}

/** Uma linha maior do que isto o navegador não desenha sem quebrar. */
const LINHA_ENORME = 1_000_000

/**
 * Se o texto tem uma linha longa demais para se mostrar sem quebra: com
 * milhões de caracteres numa linha só, a caixa do corpo fica em branco.
 */
export function temLinhaEnorme(texto: string): boolean {
  let inicio = 0
  while (texto.length - inicio > LINHA_ENORME) {
    const fim = texto.indexOf('\n', inicio)
    if (fim === -1 || fim - inicio > LINHA_ENORME) return true
    inicio = fim + 1
  }
  return false
}

/** A primeira aba fixa, que muda com o tipo de resposta. */
export function primeiraAba(response: Pick<ResponseModel, 'stream' | 'webSocket'>): string {
  return response.webSocket ? 'messages' : response.stream ? 'events' : 'body'
}

/** As abas fixas que o painel desenha para esta resposta. */
function abasFixas(response: Pick<ResponseModel, 'stream' | 'webSocket'>): string[] {
  return [primeiraAba(response), 'headers', 'cookies', 'request']
}

/**
 * Se o script de pré-requisição impediu o envio — quebrou antes, ou mandou
 * pular a requisição. Não há corpo nem headers para ver, e o que explica o
 * que houve está na aba de testes.
 */
export function barradaPeloScript(response: ResponseModel): boolean {
  if (response.script?.skipped) return true
  return Boolean(response.script?.preRequestError) && !response.status
}

/**
 * A aba a mostrar quando chega uma resposta nova.
 *
 * Fica a que estava aberta, se ela existe para a nova resposta: quem lia os
 * headers e reenviou quer continuar nos headers. Uma requisição barrada pelo
 * próprio script abre nos testes, que é onde está o motivo; e uma aba que não
 * existe mais (o corpo, quando a resposta virou um fluxo) cai na primeira.
 */
export function proximaAba(
  atual: string | undefined,
  response: ResponseModel,
  extras: readonly string[],
): string {
  if (extras.includes('tests') && barradaPeloScript(response)) return 'tests'
  if (atual && (abasFixas(response).includes(atual) || extras.includes(atual))) return atual
  return primeiraAba(response)
}

/**
 * As marcas a pôr no editor de scripts da requisição a partir da última
 * execução. Só o erro que veio do script DESTA requisição vira marca: a fase
 * junta os scripts da coleção e das pastas, e a linha 3 de um deles marcada
 * aqui apontaria o lugar errado. Um erro sem posição (tempo esgotado) também
 * não marca linha nenhuma. Devolve `undefined` quando não há o que marcar.
 *
 * `t` dá a frase de reserva da marca sem mensagem: o componente passa o do
 * desenho, e a troca de idioma refaz a conta que ele guarda num `useMemo`.
 */
export function errosDoScriptDaRequisicao(
  response: ResponseModel | null | undefined,
  t: Textos = textos(),
): Partial<Record<FaseDoEditor, MarcaDeErro[]>> | undefined {
  return errosDoScriptDoDono(response, 'request', undefined, t)
}

/**
 * As marcas para o editor de scripts de um dono qualquer — a coleção, uma
 * pasta ou a requisição —, a partir da última execução. O erro diz só o nível
 * e o NOME do dono, então quem chama garante que a resposta é de uma
 * requisição que passa por ele (da mesma coleção, dentro da pasta); `nome`,
 * quando dado, descarta o erro de outra pasta da cadeia. `t` como em
 * `errosDoScriptDaRequisicao`.
 */
export function errosDoScriptDoDono(
  response: ResponseModel | null | undefined,
  level: ScriptErrorAt['level'],
  nome?: string,
  t: Textos = textos(),
): Partial<Record<FaseDoEditor, MarcaDeErro[]>> | undefined {
  const script = response?.script
  if (!script) return undefined
  const marca = (at: ScriptErrorAt | undefined, mensagem: string | undefined) =>
    at && at.level === level && (nome === undefined || at.name === nome) && at.line > 0
      ? [
          {
            line: at.line,
            ...(at.column > 0 ? { column: at.column } : {}),
            message: mensagem || t.resposta.testes.scriptParouAqui,
          },
        ]
      : undefined

  const preRequest = marca(script.preRequestErrorAt, script.preRequestError)
  const test = marca(script.testErrorAt, script.testError)
  if (!preRequest && !test) return undefined
  return { ...(preRequest ? { preRequest } : {}), ...(test ? { test } : {}) }
}

/**
 * A resposta como ela vai para "Salvar como exemplo": o método e a URL do
 * exemplo saem do editor, com os `{{marcadores}}` como a pessoa os escreveu, e
 * não da requisição enviada.
 *
 * A enviada já tem tudo resolvido — o valor de uma variável secreta, a chave
 * de API ou o `access_token` que a autenticação pôs na query —, e o exemplo é
 * gravado, exportado para o Postman e lido pelo MCP: guardá-la ali seria
 * gravar a credencial em texto claro. É também o que o Postman guarda no
 * `originalRequest` de um exemplo. Sem rascunho (a aba fechou), a URL fica de
 * fora, e o exemplo vale do mesmo jeito.
 */
export function respostaParaExemplo(
  response: ResponseModel,
  draft: Pick<RequestModel, 'method' | 'url'> | null | undefined,
): ResponseModel {
  return {
    ...response,
    request: {
      ...response.request,
      method: draft?.method ?? '',
      url: draft?.url ?? '',
    },
  }
}

/** O dono do erro de uma fase, quando ele não é a própria requisição. */
export function erroForaDaRequisicao(
  response: ResponseModel | null | undefined,
  fase: FaseDoEditor,
): ScriptErrorAt | null {
  const at = fase === 'preRequest' ? response?.script?.preRequestErrorAt : response?.script?.testErrorAt
  return at && at.level !== 'request' ? at : null
}
