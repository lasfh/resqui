/**
 * Realce de sintaxe para os formatos que o resqui exibe.
 *
 * São tokenizadores próprios em vez de uma biblioteca porque o conjunto de
 * linguagens é pequeno e conhecido, e assim as cores saem dos mesmos tokens de
 * tema do resto da interface, funcionando em claro e escuro sem tema extra.
 *
 * Todos trabalham uma linha por vez, recebendo o estado em que a anterior
 * terminou (`tokenizarLinha`). É isso que deixa o editor refazer só o que mudou
 * a cada tecla, em vez do texto inteiro; `highlight` é a mesma conta, de uma
 * ponta à outra, para quem só quer exibir.
 */

import {
  emitir,
  ESTADO_INICIAL,
  type EstadoDeLinha,
  type Language,
  type LinhaTokenizada,
  type Token,
  type TokenType,
} from './highlight-base.ts'
import { tokenizarLinhaGenerica } from './highlight-generico.ts'
import { tokenizarLinhaGraphQL } from './highlight-graphql.ts'
import { tokenizarLinhaJavaScript } from './highlight-javascript.ts'
import { tokenizarLinhaJson } from './highlight-json.ts'
import { tokenizarLinhaXml } from './highlight-xml.ts'

export { ESTADO_INICIAL }
export type { EstadoDeLinha, Language, LinhaTokenizada, Token, TokenType } from './highlight-base.ts'

/**
 * Acima deste tamanho o texto é exibido sem cores: tokenizar megabytes a cada
 * render travaria a interface, e uma resposta enorme é lida por busca, não por
 * leitura corrida.
 */
export const MAX_HIGHLIGHT_BYTES = 200 * 1024

/** Escolhe o tokenizador a partir do Content-Type ou do tipo do corpo. */
export function languageFor(contentType: string): Language {
  const ct = contentType.toLowerCase()
  // JSON vem primeiro: `application/graphql-response+json` é a resposta de
  // uma API GraphQL, e o que há dentro dela é JSON.
  if (/\bjson\b/.test(ct)) return 'json'
  if (/\b(xml|html)\b/.test(ct)) return 'xml'
  if (/\b(javascript|ecmascript)\b/.test(ct)) return 'javascript'
  if (/\bgraphql\b/.test(ct)) return 'graphql'
  return 'plain'
}

/** Verdadeiro quando o texto passou do limite e será exibido sem cores. */
export function highlightDesativado(code: string, language: Language): boolean {
  return language !== 'plain' && code.length > MAX_HIGHLIGHT_BYTES
}

/**
 * Tokeniza uma linha — sem a quebra que a encerra — a partir do estado em que
 * a linha anterior terminou, e devolve os trechos e o estado para a seguinte.
 *
 * O `switch` não tem `default`: acrescentar uma linguagem a `Language` sem
 * tratá-la aqui é erro de tipo, de propósito.
 */
export function tokenizarLinha(
  linha: string,
  language: Language,
  estado: EstadoDeLinha = ESTADO_INICIAL,
): LinhaTokenizada {
  switch (language) {
    case 'json':
      return tokenizarLinhaJson(linha)
    case 'xml':
      return tokenizarLinhaXml(linha, estado)
    case 'javascript':
      return tokenizarLinhaJavaScript(linha, estado)
    case 'graphql':
      return tokenizarLinhaGraphQL(linha, estado)
    case 'python':
    case 'go':
    case 'php':
    case 'ruby':
    case 'shell':
    case 'dockerfile':
    case 'yaml':
    case 'toml':
      return tokenizarLinhaGenerica(linha, language, estado)
    case 'plain':
      return { tokens: linha === '' ? [] : [{ text: linha, type: 'plain' }], fim: ESTADO_INICIAL }
  }
}

/** Tokeniza src; devolve um único token simples quando não há realce a fazer. */
export function highlight(src: string, language: Language): Token[] {
  if (!src || language === 'plain' || src.length > MAX_HIGHLIGHT_BYTES) {
    return [{ text: src, type: 'plain' }]
  }
  const tokens: Token[] = []
  let estado = ESTADO_INICIAL
  let inicio = 0
  for (;;) {
    const quebra = src.indexOf('\n', inicio)
    let linha = src.slice(inicio, quebra === -1 ? src.length : quebra)
    // Uma resposta pode vir com quebras do Windows. O `\r` fica de fora da
    // linha tokenizada — senão ele se passaria pelo último caractere de uma
    // string — e volta em seguida, porque a soma dos tokens é sempre o texto
    // original.
    const retorno = linha.endsWith('\r')
    if (retorno) linha = linha.slice(0, -1)

    const resultado = tokenizarLinha(linha, language, estado)
    for (const token of resultado.tokens) emitir(tokens, token.text, token.type)
    estado = resultado.fim

    if (quebra === -1) {
      if (retorno) emitir(tokens, '\r', 'plain')
      return tokens
    }
    emitir(tokens, retorno ? '\r\n' : '\n', 'plain')
    inicio = quebra + 1
  }
}

/** Quem decide se uma variável tem valor: o conjunto dos nomes, ou uma função. */
export type VariaveisConhecidas = ReadonlySet<string> | ((nome: string) => boolean)

const VARIAVEL = /\{\{([^{}\n]*)\}\}/g

/**
 * Marca os `{{nome}}` de uma lista de tokens já produzida, recortando os que
 * eles atravessam. `conhecidas` separa as que têm valor das que não têm: uma
 * variável sem definição segue literal na requisição, e ver isso antes de
 * enviar poupa uma execução perdida. `dinamicas` são os nomes que o servidor
 * gera (`$guid`): ficam com cor própria, e uma variável do usuário de mesmo
 * nome continua vencendo, como na execução.
 *
 * A procura é no texto inteiro, e não token a token, porque fora de uma string
 * o tokenizador da linguagem parte o `{{nome}}` em chaves e nome — é o caso de
 * `"idade": {{idade}}` num corpo JSON —, e nenhum pedaço sozinho é a variável.
 *
 * Devolve a própria lista quando não há nada a marcar, para quem compara por
 * identidade não redesenhar à toa.
 */
export function realcarVariaveis(
  tokens: Token[],
  conhecidas: VariaveisConhecidas,
  dinamicas?: ReadonlySet<string> | null,
): Token[] {
  const texto = tokens.length === 1 ? tokens[0].text : tokens.map((t) => t.text).join('')
  if (!texto.includes('{{')) return tokens

  const conhecida = (nome: string) =>
    typeof conhecidas === 'function' ? conhecidas(nome) : conhecidas.has(nome)
  // A mesma tolerância do servidor: vale o nome como está entre as chaves e,
  // não havendo, o nome sem os espaços das pontas. Em cada candidato a
  // variável do usuário vem antes da dinâmica, a ordem de `classificar`.
  const tipoDe = (nome: string): TokenType => {
    const aparado = nome.trim()
    for (const candidato of aparado !== nome && aparado !== '' ? [nome, aparado] : [nome]) {
      if (conhecida(candidato)) return 'variable'
      if (candidato.startsWith('$') && dinamicas?.has(candidato)) return 'variable-dinamica'
    }
    return 'variable-desconhecida'
  }

  const out: Token[] = []
  // Posição, no texto, em que o token corrente começa; e quanto dele já saiu.
  let indice = 0
  let base = 0
  let consumido = 0

  /** Copia os tokens, com a cor que já tinham, até a posição `ate` do texto. */
  const copiarAte = (ate: number) => {
    while (indice < tokens.length && base + consumido < ate) {
      const token = tokens[indice]
      const fim = Math.min(base + token.text.length, ate)
      if (fim - base > consumido) {
        out.push({ text: token.text.slice(consumido, fim - base), type: token.type })
      }
      consumido = fim - base
      if (consumido === token.text.length) {
        base += token.text.length
        consumido = 0
        indice++
      }
    }
  }

  /** Pula, sem copiar, o que a variável cobriu. */
  const pularAte = (ate: number) => {
    while (indice < tokens.length && base + tokens[indice].text.length <= ate) {
      base += tokens[indice].text.length
      indice++
    }
    consumido = indice < tokens.length ? Math.max(0, ate - base) : 0
  }

  let marcou = false
  for (const achado of texto.matchAll(VARIAVEL)) {
    marcou = true
    copiarAte(achado.index)
    out.push({
      text: achado[0],
      type: tipoDe(achado[1]),
    })
    pularAte(achado.index + achado[0].length)
  }
  if (!marcou) return tokens
  copiarAte(texto.length)
  return out
}
