import {
  emitir,
  fimDaString,
  type EstadoDeLinha,
  type LinhaTokenizada,
  type Token,
  type TokenType,
} from './highlight-base.ts'

/*
 * O que uma linha de GraphQL herda da anterior:
 *
 *   nivel    quantas chaves estão abertas. As palavras `query`, `type`,
 *            `input`... não são reservadas: dentro de uma seleção são nomes de
 *            campo como outro qualquer, e só no nível zero abrem uma definição;
 *   bloco    se a linha começa dentro de uma string de bloco (`"""`), a única
 *            construção da linguagem que atravessa linhas;
 *   espalha  se a última coisa foi um `...`, porque é só depois dele que `on`
 *            é palavra-chave dentro de uma seleção (`... on Usuario`).
 *
 * O estado é o nível em algarismos seguido das letras 'b' e 's' — vazio quando
 * nada disso está em jogo.
 */

interface Estado {
  nivel: number
  bloco: boolean
  espalha: boolean
}

function decodificar(estado: EstadoDeLinha): Estado {
  const partes = /^(\d*)(b?)(s?)/.exec(estado)
  return {
    // O teto impede que um estado forjado (a função é exportada) vire um
    // número que não cabe de volta no texto.
    nivel: Math.min(Number.parseInt(partes?.[1] ?? '', 10) || 0, 9999),
    bloco: partes?.[2] === 'b',
    espalha: partes?.[3] === 's',
  }
}

function codificar(e: Estado): EstadoDeLinha {
  return `${e.nivel || ''}${e.bloco ? 'b' : ''}${e.espalha ? 's' : ''}`
}

/** As palavras que abrem ou compõem uma definição, no nível zero do documento. */
const PALAVRAS = new Set([
  'query', 'mutation', 'subscription', 'fragment', 'on', 'schema', 'type', 'interface',
  'union', 'enum', 'input', 'scalar', 'directive', 'extend', 'implements', 'repeatable',
])

const LITERAIS = new Map<string, TokenType>([
  ['true', 'boolean'],
  ['false', 'boolean'],
  ['null', 'null'],
])

/** Os escalares que toda API GraphQL tem, sem que o schema os declare. */
const ESCALARES = new Set(['Int', 'Float', 'String', 'Boolean', 'ID'])

const NOME = /[_A-Za-z][_0-9A-Za-z]*/y
const NUMERO = /-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/y
const ESPACOS = /[\s﻿]+/y

/**
 * Onde acaba a string de bloco a partir de `inicio`: a posição logo depois do
 * `"""` de fechamento, ou -1 se ela segue para a próxima linha. Um `\"""` é
 * o jeito de escrever três aspas dentro do bloco, e não o fecha.
 */
function fimDoBloco(linha: string, inicio: number): number {
  let i = inicio
  for (;;) {
    const fim = linha.indexOf('"""', i)
    if (fim === -1) return -1
    if (linha[fim - 1] !== '\\') return fim + 3
    i = fim + 3
  }
}

/**
 * Tokeniza uma linha de GraphQL — consultas e também a linguagem de schema —, a
 * partir do estado em que a anterior terminou.
 *
 * As cores reaproveitam os nomes do tema: `$variável` e `@diretiva` saem como
 * `attr`, e o nome seguido de dois-pontos (argumento, apelido, campo de um
 * objeto de entrada) sai como `key`, a mesma regra da chave de um JSON.
 */
export function tokenizarLinhaGraphQL(linha: string, estado: EstadoDeLinha): LinhaTokenizada {
  const e = decodificar(estado)
  const tokens: Token[] = []
  const n = linha.length
  let i = 0

  while (i < n) {
    if (e.bloco) {
      const fim = fimDoBloco(linha, i)
      emitir(tokens, linha.slice(i, fim === -1 ? n : fim), 'string')
      if (fim === -1) break
      e.bloco = false
      i = fim
      continue
    }

    const c = linha[i]

    ESPACOS.lastIndex = i
    const espacos = ESPACOS.exec(linha)?.[0]
    if (espacos) {
      emitir(tokens, espacos, 'plain')
      i += espacos.length
      continue
    }

    if (c === '#') {
      emitir(tokens, linha.slice(i), 'comment')
      break
    }

    // Daqui para baixo tudo é um token de verdade, e qualquer um deles encerra
    // o efeito de um `...` anterior — menos o próprio `...`, logo adiante.
    const depoisDeEspalhar = e.espalha
    e.espalha = false

    if (c === '"') {
      if (linha.startsWith('"""', i)) {
        emitir(tokens, '"""', 'string')
        e.bloco = true
        i += 3
        continue
      }
      const fim = fimDaString(linha, i, '"')
      emitir(tokens, linha.slice(i, fim), 'string')
      i = fim
      continue
    }

    if (c === '$' || c === '@') {
      NOME.lastIndex = i + 1
      const nome = NOME.exec(linha)?.[0] ?? ''
      // Sem nome depois, o sinal ainda está sendo digitado: fica sem cor.
      emitir(tokens, c + nome, nome ? 'attr' : 'plain')
      i += 1 + nome.length
      continue
    }

    if (c === '-' || (c >= '0' && c <= '9')) {
      NUMERO.lastIndex = i
      const numero = NUMERO.exec(linha)?.[0]
      emitir(tokens, numero ?? c, numero ? 'number' : 'plain')
      i += numero ? numero.length : 1
      continue
    }

    NOME.lastIndex = i
    const nome = NOME.exec(linha)?.[0]
    if (nome) {
      i += nome.length
      let k = i
      while (k < n && (linha[k] === ' ' || linha[k] === '\t')) k++
      let tipo: TokenType = 'plain'
      if (linha[k] === ':') {
        // Vem antes de tudo: `type:` como argumento é um nome, não a palavra.
        tipo = 'key'
      } else if (PALAVRAS.has(nome) && (e.nivel === 0 || (nome === 'on' && depoisDeEspalhar))) {
        tipo = 'keyword'
      } else if (LITERAIS.has(nome)) {
        tipo = LITERAIS.get(nome) ?? 'plain'
      } else if (ESCALARES.has(nome)) {
        tipo = 'builtin'
      }
      emitir(tokens, nome, tipo)
      continue
    }

    if (linha.startsWith('...', i)) {
      emitir(tokens, '...', 'punctuation')
      e.espalha = true
      i += 3
      continue
    }

    if (c === '{') e.nivel++
    else if (c === '}') e.nivel = Math.max(0, e.nivel - 1)
    // A vírgula não significa nada no GraphQL, mas quem a escreve a quer ver
    // como separador.
    emitir(tokens, c, '{}[]():=!|&,'.includes(c) ? 'punctuation' : 'plain')
    i++
  }

  return { tokens, fim: codificar(e) }
}
