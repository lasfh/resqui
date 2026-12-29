import {
  emitir,
  ESTADO_INICIAL,
  fimDaString,
  type LinhaTokenizada,
  type Token,
} from './highlight-base.ts'

// As expressões abaixo são "grudadas" (`y`): casam exatamente na posição de
// `lastIndex`, sem procurar adiante nem exigir um recorte do texto a cada passo.
const NUMERO = /-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/y
const PALAVRA = /[A-Za-z_$][\w$]*/y

/**
 * Tokeniza uma linha de JSON.
 *
 * Não guarda estado entre linhas, de propósito: em JSON nada atravessa uma
 * quebra — uma string com quebra crua dentro é inválida. Uma aspa esquecida
 * pinta até o fim da linha e para ali, em vez de inverter chave e valor no
 * arquivo inteiro; e uma edição nunca obriga a refazer as linhas de baixo.
 */
export function tokenizarLinhaJson(linha: string): LinhaTokenizada {
  const tokens: Token[] = []
  const n = linha.length
  let i = 0

  while (i < n) {
    const c = linha[i]

    if (c === '"') {
      const fim = fimDaString(linha, i, '"')
      // Uma string seguida de ':' é o nome de um campo, não um valor.
      let k = fim
      while (k < n && (linha[k] === ' ' || linha[k] === '\t')) k++
      emitir(tokens, linha.slice(i, fim), linha[k] === ':' ? 'key' : 'string')
      i = fim
      continue
    }

    if (c === '-' || (c >= '0' && c <= '9')) {
      NUMERO.lastIndex = i
      const numero = NUMERO.exec(linha)
      // Um '-' sozinho ainda não é número: é o começo de um sendo digitado.
      emitir(tokens, numero ? numero[0] : c, numero ? 'number' : 'plain')
      i += numero ? numero[0].length : 1
      continue
    }

    if ('{}[],:'.includes(c)) {
      emitir(tokens, c, 'punctuation')
      i++
      continue
    }

    // Os literais só valem como palavra inteira: `nullable` não contém um null.
    PALAVRA.lastIndex = i
    const palavra = PALAVRA.exec(linha)?.[0]
    if (palavra) {
      const tipo =
        palavra === 'true' || palavra === 'false'
          ? 'boolean'
          : palavra === 'null'
            ? 'null'
            : 'plain'
      emitir(tokens, palavra, tipo)
      i += palavra.length
      continue
    }

    emitir(tokens, c, 'plain')
    i++
  }

  return { tokens, fim: ESTADO_INICIAL }
}
