/**
 * O vocabulário comum aos tokenizadores de realce.
 *
 * Fica num arquivo à parte, sem importar ninguém, para que cada linguagem more
 * no seu próprio arquivo e `highlight.ts` continue sendo a única porta de
 * entrada: os tokenizadores dependem daqui, e só `highlight.ts` depende deles.
 */

/**
 * A cor de um trecho. É um vocabulário de apresentação, e não a gramática de
 * uma linguagem: cada valor vira um `data-token` e tem uma cor no tema
 * (`index.css`). Por isso as linguagens dividem os mesmos nomes — a chave de
 * um JSON e o nome de um argumento GraphQL são ambos `key`.
 */
export type TokenType =
  | 'key'
  | 'string'
  | 'number'
  | 'boolean'
  | 'null'
  | 'punctuation'
  | 'tag'
  | 'attr'
  | 'comment'
  | 'keyword'
  // Literal de expressão regular. Tem tipo próprio, e não o de string, porque
  // o que há dentro dele é outra linguagem — e confundir os dois é justamente o
  // defeito que fazia um `/"/` pintar o resto do script como texto.
  | 'regex'
  // O que o ambiente entrega pronto e não se declara: `pm` num script, os
  // escalares `ID` e `String` no GraphQL. É o ponto de partida de quase toda
  // linha de um script do Postman, e merece ser achado de relance.
  | 'builtin'
  // Variáveis não vêm da linguagem: são marcadas por cima do que já foi
  // tokenizado, porque `{{nome}}` aparece dentro de uma string, de um atributo
  // ou de texto solto sem deixar de ser variável.
  | 'variable'
  // A `{{$guid}}`: não está em escopo nenhum, mas o servidor gera o valor na
  // execução. Cor própria, a mesma do campo de uma linha (REALCE_DINAMICA),
  // porque não é nem a variável do usuário nem um erro.
  | 'variable-dinamica'
  | 'variable-desconhecida'
  | 'plain'

/** Um trecho do texto com a cor que lhe cabe. */
export interface Token {
  text: string
  type: TokenType
}

/**
 * As linguagens que têm tokenizador; `plain` é o texto sem cor. As da segunda
 * linha usam o tokenizador genérico (highlight-generico.ts).
 */
export type Language =
  | 'json'
  | 'xml'
  | 'javascript'
  | 'graphql'
  | 'plain'
  | 'python'
  | 'go'
  | 'php'
  | 'ruby'
  | 'shell'
  | 'dockerfile'
  | 'yaml'
  | 'toml'

/**
 * O que o tokenizador precisa lembrar de uma linha para a outra: se ficou um
 * comentário aberto, um template literal pela metade, uma tag sem fechar.
 *
 * É um texto curto, e não um objeto, porque o editor compara o estado de duas
 * passadas para saber onde pode parar de refazer o realce — e comparar texto é
 * um `===`. Quem não é tokenizador trata o valor como opaco.
 */
export type EstadoDeLinha = string

/** O estado de quem começa do topo do texto, sem nada aberto. */
export const ESTADO_INICIAL: EstadoDeLinha = ''

/** O resultado de tokenizar uma linha, sem a quebra que a encerra. */
export interface LinhaTokenizada {
  /** Os trechos, em ordem; juntos, são exatamente o texto da linha. */
  tokens: Token[]
  /** O estado em que a linha termina, que é o começo da seguinte. */
  fim: EstadoDeLinha
}

/**
 * Acrescenta um trecho à lista, fundindo-o com o anterior quando os dois têm a
 * mesma cor.
 *
 * A fusão existe pelo custo de desenhar: cada token vira um nó na tela, e um
 * script comum tem longas sequências de nome, espaço e operador que não ganham
 * cor nenhuma. Juntas num nó só, a camada de realce de um arquivo grande fica
 * com uma fração dos elementos.
 */
export function emitir(tokens: Token[], text: string, type: TokenType): void {
  if (text === '') return
  const ultimo = tokens[tokens.length - 1]
  if (ultimo && ultimo.type === type) ultimo.text += text
  else tokens.push({ text, type })
}

/**
 * Onde termina uma string que começa em `inicio`, respeitando os escapes com
 * barra invertida. Devolve a posição logo depois da aspa de fechamento, ou o
 * fim da linha quando ela não fecha: uma aspa esquecida não deve pintar o resto
 * do arquivo, só o resto da linha.
 */
export function fimDaString(linha: string, inicio: number, aspa: string): number {
  let i = inicio + 1
  while (i < linha.length) {
    if (linha[i] === '\\') {
      i += 2
      continue
    }
    if (linha[i] === aspa) return i + 1
    i++
  }
  return linha.length
}
