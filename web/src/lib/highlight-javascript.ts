import {
  emitir,
  type EstadoDeLinha,
  type LinhaTokenizada,
  type Token,
  type TokenType,
} from './highlight-base.ts'

/*
 * O que uma linha de JavaScript herda da anterior, e por quê:
 *
 *   modo      onde a linha começa — em código, no meio de um comentário de
 *             bloco, no texto de um template literal, ou numa string que a
 *             linha de cima continuou com uma barra invertida;
 *   anterior  o que foi a última coisa significativa. É o que decide se uma
 *             barra abre uma expressão regular ou divide: depois de um valor
 *             (`total / 2`) é divisão, depois de um operador (`x = /re/`) é
 *             regex. E a resposta pode estar na linha de cima;
 *   pilha     para cada `${` ainda aberto, quantas chaves foram abertas dentro
 *             dele. Sem isso não dá para saber se um `}` fecha um objeto da
 *             expressão ou devolve o texto ao template — e templates se aninham.
 *
 * Tudo isso é guardado num texto curto (ver `codificar`), vazio no caso comum.
 */

type Modo = 'codigo' | 'comentario' | 'template' | 'aspas' | 'apostrofo'
type Anterior = 'operador' | 'valor' | 'ponto'

interface Estado {
  modo: Modo
  anterior: Anterior
  pilha: number[]
}

const MODOS: Record<string, Modo> = {
  k: 'codigo',
  c: 'comentario',
  t: 'template',
  q: 'aspas',
  a: 'apostrofo',
}
const ANTERIORES: Record<string, Anterior> = { o: 'operador', v: 'valor', p: 'ponto' }
const LETRA_DO_MODO: Record<Modo, string> = {
  codigo: 'k',
  comentario: 'c',
  template: 't',
  aspas: 'q',
  apostrofo: 'a',
}
const LETRA_DO_ANTERIOR: Record<Anterior, string> = { operador: 'o', valor: 'v', ponto: 'p' }

/**
 * Até onde os templates podem se aninhar. Ninguém escreve trinta níveis; o
 * teto existe para o estado ter tamanho limitado diante de um texto hostil.
 */
const PROFUNDIDADE_MAXIMA = 32

function decodificar(estado: EstadoDeLinha): Estado {
  // O estado vem de fora (a função é exportada): o que não for reconhecido
  // volta ao padrão em vez de derrubar o realce.
  const modo = (Object.hasOwn(MODOS, estado[0] ?? '') && MODOS[estado[0]]) || 'codigo'
  const anterior =
    (Object.hasOwn(ANTERIORES, estado[1] ?? '') && ANTERIORES[estado[1]]) || 'operador'
  const pilha =
    estado.length > 2
      ? estado
          .slice(2)
          .split('.')
          .slice(0, PROFUNDIDADE_MAXIMA)
          .map((n) => Math.max(0, Number.parseInt(n, 10) || 0))
      : []
  return { modo, anterior, pilha }
}

function codificar(e: Estado): EstadoDeLinha {
  // O começo de um arquivo é código, sem nada antes: é o caso de quase toda
  // linha, e fica como texto vazio.
  if (e.modo === 'codigo' && e.anterior === 'operador' && e.pilha.length === 0) return ''
  return LETRA_DO_MODO[e.modo] + LETRA_DO_ANTERIOR[e.anterior] + e.pilha.join('.')
}

const PALAVRAS = new Set([
  'async', 'await', 'break', 'case', 'catch', 'class', 'const', 'continue', 'debugger',
  'default', 'delete', 'do', 'else', 'enum', 'export', 'extends', 'finally', 'for', 'from',
  'function', 'if', 'import', 'in', 'instanceof', 'let', 'new', 'of', 'return', 'static',
  'super', 'switch', 'this', 'throw', 'try', 'typeof', 'var', 'void', 'while', 'with', 'yield',
])

/** Palavras que são um valor: depois delas uma barra é divisão. */
const PALAVRAS_DE_VALOR = new Set(['this', 'super'])

/**
 * Palavras que a linguagem só reserva em certos lugares e que aparecem em
 * scripts como nomes comuns — `const from = pm.variables.get('de')`,
 * `async.series(...)`. Só ganham cor de palavra-chave onde de fato são uma.
 */
const PALAVRAS_DE_CONTEXTO = new Set(['async', 'from', 'of', 'static'])

const LITERAIS = new Map<string, TokenType>([
  ['true', 'boolean'],
  ['false', 'boolean'],
  ['null', 'null'],
  ['undefined', 'null'],
])

/**
 * Os objetos que o ambiente de scripts entrega: `pm`, e o `postman` da
 * interface antiga. São a porta de entrada de tudo o que um script faz, e por
 * isso ganham destaque próprio.
 */
const EMBUTIDOS = new Set(['pm', 'postman'])

const IDENTIFICADOR = /[\p{ID_Start}$_][\p{ID_Continue}$‌‍]*/uy
const NUMERO =
  /0[xX][\da-fA-F_]+n?|0[bB][01_]+n?|0[oO][0-7_]+n?|(?:\d[\d_]*\.?[\d_]*|\.\d[\d_]*)(?:[eE][+-]?\d[\d_]*)?n?/y
const ESPACOS = /\s+/y
const LETRA = /[A-Za-z]/

function ehDigito(c: string | undefined): boolean {
  return c !== undefined && c >= '0' && c <= '9'
}

/**
 * Onde termina a expressão regular que começa na barra em `inicio`, contando as
 * letras de opção do fim; -1 se a linha acaba antes. Uma regex não atravessa
 * linha: sem a barra de fechamento, aquela barra era outra coisa.
 */
function fimDaRegex(linha: string, inicio: number): number {
  const n = linha.length
  let i = inicio + 1
  // Dentro de uma classe (`[...]`) a barra é um caractere como outro qualquer.
  let emClasse = false
  while (i < n) {
    const c = linha[i]
    if (c === '\\') {
      i += 2
      continue
    }
    if (emClasse) {
      if (c === ']') emClasse = false
    } else if (c === '[') {
      emClasse = true
    } else if (c === '/') {
      i++
      while (i < n && LETRA.test(linha[i])) i++
      return i
    }
    i++
  }
  return -1
}

/**
 * Lê uma string de aspas simples ou duplas a partir de `inicio` e devolve onde
 * a leitura parou. Com `continuada`, `inicio` já está dentro da string: é a
 * linha seguinte a uma que terminou em barra invertida.
 */
function lerString(
  linha: string,
  inicio: number,
  aspa: string,
  continuada: boolean,
  tokens: Token[],
  e: Estado,
): number {
  const n = linha.length
  let i = continuada ? inicio : inicio + 1
  e.anterior = 'valor'
  while (i < n) {
    const c = linha[i]
    if (c === '\\') {
      i += 2
      continue
    }
    if (c === aspa) {
      emitir(tokens, linha.slice(inicio, i + 1), 'string')
      e.modo = 'codigo'
      return i + 1
    }
    i++
  }
  emitir(tokens, linha.slice(inicio), 'string')
  // A linha acabou sem a aspa. Só continua na próxima se o último caractere
  // for a barra invertida (é quando o passo de dois em dois salta o fim); sem
  // ela a string está quebrada, e o estrago fica contido nesta linha.
  e.modo = i > n ? (aspa === '"' ? 'aspas' : 'apostrofo') : 'codigo'
  return n
}

/**
 * Lê o texto de um template literal a partir de `inicio` e para em uma de três
 * coisas: a crase que o fecha, um `${` que abre código, ou o fim da linha — que
 * num template não encerra nada.
 */
function lerTemplate(linha: string, inicio: number, tokens: Token[], e: Estado): number {
  const n = linha.length
  let i = inicio
  while (i < n) {
    const c = linha[i]
    if (c === '\\') {
      i += 2
      continue
    }
    if (c === '`') {
      emitir(tokens, linha.slice(inicio, i + 1), 'string')
      e.modo = 'codigo'
      e.anterior = 'valor'
      return i + 1
    }
    if (c === '$' && linha[i + 1] === '{' && e.pilha.length < PROFUNDIDADE_MAXIMA) {
      emitir(tokens, linha.slice(inicio, i), 'string')
      // O `${` e o `}` que o fecha saem como pontuação: é o que separa, à
      // vista, o texto do código que está dentro dele.
      emitir(tokens, '${', 'punctuation')
      e.pilha.push(0)
      e.modo = 'codigo'
      e.anterior = 'operador'
      return i + 2
    }
    i++
  }
  emitir(tokens, linha.slice(inicio), 'string')
  return n
}

/**
 * Diz se uma palavra de contexto está sendo usada como nome comum, olhando o
 * que vem depois dela.
 */
function usadaComoNome(palavra: string, linha: string, depois: number): boolean {
  let i = depois
  while (i < linha.length && (linha[i] === ' ' || linha[i] === '\t')) i++
  const proximo = linha[i]
  // `from` só é palavra-chave diante do nome do módulo: `from 'x'`.
  if (palavra === 'from') return proximo !== '"' && proximo !== "'"
  // As outras viram nome quando o que segue é o fim de uma expressão, uma
  // atribuição ou um acesso: `async.series`, `of = 3`, `fn(static)`.
  return proximo === undefined || '.=,;:)]}?'.includes(proximo)
}

/**
 * Tokeniza uma linha de JavaScript, a partir do estado em que a anterior
 * terminou.
 *
 * É um analisador léxico, e não um parser: basta para colorir e erra pouco. O
 * erro conhecido é a barra depois de `)` — `if (x) /re/.test(y)` — que é lida
 * como divisão, porque `(a + b) / 2` é muito mais comum.
 */
export function tokenizarLinhaJavaScript(linha: string, estado: EstadoDeLinha): LinhaTokenizada {
  const e = decodificar(estado)
  const tokens: Token[] = []
  const n = linha.length
  let i = 0

  // Uma string só chega aqui aberta se a linha de cima terminou em barra
  // invertida. Uma linha vazia depois disso não tem a barra: a string acabou.
  if (n === 0 && (e.modo === 'aspas' || e.modo === 'apostrofo')) e.modo = 'codigo'

  while (i < n) {
    if (e.modo === 'comentario') {
      const fim = linha.indexOf('*/', i)
      const ate = fim === -1 ? n : fim + 2
      emitir(tokens, linha.slice(i, ate), 'comment')
      if (fim !== -1) e.modo = 'codigo'
      i = ate
      continue
    }
    if (e.modo === 'template') {
      i = lerTemplate(linha, i, tokens, e)
      continue
    }
    if (e.modo === 'aspas' || e.modo === 'apostrofo') {
      i = lerString(linha, i, e.modo === 'aspas' ? '"' : "'", true, tokens, e)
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

    if (c === '/') {
      const seguinte = linha[i + 1]
      if (seguinte === '/') {
        emitir(tokens, linha.slice(i), 'comment')
        break
      }
      if (seguinte === '*') {
        emitir(tokens, '/*', 'comment')
        e.modo = 'comentario'
        i += 2
        continue
      }
      if (e.anterior === 'operador') {
        const fim = fimDaRegex(linha, i)
        if (fim !== -1) {
          emitir(tokens, linha.slice(i, fim), 'regex')
          e.anterior = 'valor'
          i = fim
          continue
        }
      }
      emitir(tokens, '/', 'plain')
      e.anterior = 'operador'
      i++
      continue
    }

    if (c === '"' || c === "'") {
      i = lerString(linha, i, c, false, tokens, e)
      continue
    }
    if (c === '`') {
      emitir(tokens, '`', 'string')
      e.modo = 'template'
      i++
      continue
    }

    if (ehDigito(c) || (c === '.' && ehDigito(linha[i + 1]))) {
      NUMERO.lastIndex = i
      const numero = NUMERO.exec(linha)?.[0] ?? c
      emitir(tokens, numero, 'number')
      e.anterior = 'valor'
      i += numero.length
      continue
    }

    IDENTIFICADOR.lastIndex = i
    const palavra = IDENTIFICADOR.exec(linha)?.[0]
    if (palavra) {
      i += palavra.length
      // Depois de um ponto, qualquer palavra é nome de propriedade:
      // `promessa.catch`, `mapa.delete`, `expect(x).to.be.true`.
      const propriedade = e.anterior === 'ponto'
      const literal = propriedade ? undefined : LITERAIS.get(palavra)
      let tipo: TokenType = 'plain'
      e.anterior = 'valor'
      if (literal) {
        tipo = literal
      } else if (!propriedade && EMBUTIDOS.has(palavra)) {
        tipo = 'builtin'
      } else if (
        !propriedade &&
        PALAVRAS.has(palavra) &&
        !(PALAVRAS_DE_CONTEXTO.has(palavra) && usadaComoNome(palavra, linha, i))
      ) {
        tipo = 'keyword'
        // Depois de `return`, `typeof`, `case` e companhia vem uma expressão,
        // e ela pode começar por uma regex.
        if (!PALAVRAS_DE_VALOR.has(palavra)) e.anterior = 'operador'
      }
      emitir(tokens, palavra, tipo)
      continue
    }

    switch (c) {
      case '{':
        if (e.pilha.length > 0) e.pilha[e.pilha.length - 1]++
        emitir(tokens, c, 'punctuation')
        e.anterior = 'operador'
        break
      case '}': {
        const topo = e.pilha.length - 1
        emitir(tokens, c, 'punctuation')
        if (topo >= 0 && e.pilha[topo] === 0) {
          // Esta chave fecha o `${`: o que vem depois volta a ser texto.
          e.pilha.pop()
          e.modo = 'template'
        } else {
          if (topo >= 0) e.pilha[topo]--
          // Uma barra depois de `}` quase sempre vem depois de um bloco, e aí
          // é regex; dividir um objeto literal é raridade.
          e.anterior = 'operador'
        }
        break
      }
      case '(':
      case '[':
      case ',':
      case ';':
      case ':':
        emitir(tokens, c, 'punctuation')
        e.anterior = 'operador'
        break
      case ')':
      case ']':
        emitir(tokens, c, 'punctuation')
        e.anterior = 'valor'
        break
      case '.':
        if (linha[i + 1] === '.' && linha[i + 2] === '.') {
          emitir(tokens, '...', 'punctuation')
          e.anterior = 'operador'
          i += 2
        } else {
          emitir(tokens, c, 'punctuation')
          e.anterior = 'ponto'
        }
        break
      case '+':
      case '-':
        if (linha[i + 1] === c) {
          // `x++ / 2` divide e `++x` não muda o que vinha antes: nos dois
          // casos o incremento não decide nada sobre a próxima barra.
          emitir(tokens, c + c, 'plain')
          i++
        } else {
          emitir(tokens, c, 'plain')
          e.anterior = 'operador'
        }
        break
      default:
        // Operadores seguem sem cor própria.
        emitir(tokens, c, 'plain')
        e.anterior = 'operador'
    }
    i++
  }

  return { tokens, fim: codificar(e) }
}
