import {
  emitir,
  ESTADO_INICIAL,
  fimDaString,
  type EstadoDeLinha,
  type LinhaTokenizada,
  type Token,
  type TokenType,
} from './highlight-base.ts'

/*
 * Um tokenizador só, parametrizado, para as linguagens que os serviços em
 * contêiner trazem e que não têm tokenizador próprio: Python, Go, PHP, Ruby,
 * shell, Dockerfile, YAML e TOML.
 *
 * Não é a gramática de nenhuma delas — é o que todas dividem: comentário de
 * linha e de bloco, strings com escape (e as que atravessam linhas), números,
 * palavras-chave e literais. É o bastante para ler um servidor de 25 linhas
 * com cor, e errar para menos: o que ele não reconhece sai sem cor, nunca
 * pinta o resto do arquivo. Um tokenizador de verdade por linguagem (os de
 * JSON, XML, JavaScript e GraphQL são assim) fica para quando o uso pedir.
 *
 * O estado de uma linha para a outra é o que atravessa linhas: `c<n>` dentro
 * do comentário de bloco n do dialeto, `s<n>` dentro da string de várias
 * linhas n; vazio fora de tudo isso.
 */

/** O que distingue uma linguagem da outra para este tokenizador. */
interface Dialeto {
  /** Os marcadores de comentário de linha (`#`, `//`). */
  linha: readonly string[]
  /**
   * O comentário de linha só vale no começo da linha ou depois de espaço: no
   * shell e no YAML um `#` no meio de uma palavra (`a#b`, `$#`) não comenta.
   */
  comentarioAposEspaco?: boolean
  /** Comentário só no começo da linha (o `#` do Dockerfile no meio de um RUN é do shell). */
  comentarioSoNoInicio?: boolean
  /** Os comentários de bloco, abertura e fechamento. */
  bloco?: readonly (readonly [string, string])[]
  /** As aspas de string de uma linha só. */
  aspas: readonly string[]
  /** As aspas sem escape: a barra invertida é texto (`'…'` do shell, `` `…` `` do Go). */
  semEscape?: readonly string[]
  /** As strings que atravessam linhas (`"""`, `'''`, a crase do Go), fechadas pelo mesmo delimitador. */
  multilinha?: readonly string[]
  palavras: ReadonlySet<string>
  /** As palavras-chave valem em qualquer caixa (`from`, `FROM`; `TRUE` no PHP). */
  semCaixa?: boolean
  literais?: ReadonlyMap<string, TokenType>
  builtins?: ReadonlySet<string>
  /** `$nome` e `${nome}` são variáveis (shell, PHP, Dockerfile). */
  cifrao?: boolean
  /** Só a primeira palavra da linha é instrução (Dockerfile). */
  instrucaoNoInicio?: boolean
  /** Como achar a chave de um par no começo da linha. */
  chaves?: 'yaml' | 'toml'
}

const conjunto = (texto: string): ReadonlySet<string> => new Set(texto.split(/\s+/).filter(Boolean))

const BOOLEANOS = (verdadeiro: string, falso: string, nulo?: string): ReadonlyMap<string, TokenType> =>
  new Map<string, TokenType>([
    [verdadeiro, 'boolean'],
    [falso, 'boolean'],
    ...(nulo ? ([[nulo, 'null']] as [string, TokenType][]) : []),
  ])

/** As linguagens deste tokenizador, com o dialeto de cada uma. */
export type LinguagemGenerica = 'python' | 'go' | 'php' | 'ruby' | 'shell' | 'dockerfile' | 'yaml' | 'toml'

export const LINGUAGENS_GENERICAS: readonly LinguagemGenerica[] = [
  'python',
  'go',
  'php',
  'ruby',
  'shell',
  'dockerfile',
  'yaml',
  'toml',
]

const DIALETOS: Record<LinguagemGenerica, Dialeto> = {
  python: {
    linha: ['#'],
    aspas: ['"', "'"],
    multilinha: ['"""', "'''"],
    palavras: conjunto(`and as assert async await break class continue def del elif else except finally for
      from global if import in is lambda nonlocal not or pass raise return try while with yield match case`),
    literais: BOOLEANOS('True', 'False', 'None'),
    builtins: conjunto('print len range self cls dict list str int float bool open super isinstance'),
  },
  go: {
    linha: ['//'],
    bloco: [['/*', '*/']],
    aspas: ['"', "'"],
    semEscape: ['`'],
    multilinha: ['`'],
    palavras: conjunto(`break case chan const continue default defer else fallthrough for func go goto if
      import interface map package range return select struct switch type var`),
    literais: BOOLEANOS('true', 'false', 'nil'),
    builtins: conjunto(`append cap close copy delete len make new panic print println recover any error
      string bool byte rune int int64 int32 uint uint64 float64 iota`),
  },
  php: {
    linha: ['//', '#'],
    bloco: [['/*', '*/']],
    aspas: ['"', "'"],
    palavras: conjunto(`abstract and array as break case catch class clone const continue declare default do
      echo else elseif empty enum extends final finally fn for foreach function global if implements include
      include_once instanceof interface isset list match namespace new or print private protected public
      readonly require require_once return static switch throw trait try unset use var while yield`),
    semCaixa: true,
    literais: BOOLEANOS('true', 'false', 'null'),
    cifrao: true,
  },
  ruby: {
    linha: ['#'],
    aspas: ['"', "'"],
    palavras: conjunto(`alias and begin break case class def defined? do else elsif end ensure for if in
      module next not or redo rescue retry return self super then undef unless until when while yield
      require require_relative attr_accessor attr_reader puts`),
    literais: BOOLEANOS('true', 'false', 'nil'),
  },
  shell: {
    linha: ['#'],
    comentarioAposEspaco: true,
    aspas: ['"', "'"],
    semEscape: ["'"],
    palavras: conjunto(`if then else elif fi case esac for while until do done in function select return
      exit export local readonly set unset shift break continue exec eval trap source`),
    builtins: conjunto('echo printf cd test read'),
    cifrao: true,
  },
  dockerfile: {
    linha: ['#'],
    comentarioSoNoInicio: true,
    aspas: ['"', "'"],
    palavras: conjunto(`FROM AS RUN CMD LABEL EXPOSE ENV ADD COPY ENTRYPOINT VOLUME USER WORKDIR ARG ONBUILD
      STOPSIGNAL HEALTHCHECK SHELL MAINTAINER`),
    semCaixa: true,
    instrucaoNoInicio: true,
    cifrao: true,
  },
  yaml: {
    linha: ['#'],
    comentarioAposEspaco: true,
    aspas: ['"', "'"],
    palavras: new Set(),
    literais: new Map<string, TokenType>([
      ['true', 'boolean'],
      ['false', 'boolean'],
      ['yes', 'boolean'],
      ['no', 'boolean'],
      ['on', 'boolean'],
      ['off', 'boolean'],
      ['null', 'null'],
      ['~', 'null'],
    ]),
    semCaixa: true,
    chaves: 'yaml',
  },
  toml: {
    linha: ['#'],
    aspas: ['"', "'"],
    semEscape: ["'"],
    multilinha: ['"""', "'''"],
    palavras: new Set(),
    literais: BOOLEANOS('true', 'false'),
    chaves: 'toml',
  },
}

/** O marcador do Ctrl+/ de cada linguagem: o primeiro comentário de linha dela. */
export const MARCADOR_DE_COMENTARIO: Record<LinguagemGenerica, string> = Object.fromEntries(
  LINGUAGENS_GENERICAS.map((l) => [l, DIALETOS[l].linha[0]]),
) as Record<LinguagemGenerica, string>

const NUMERO = /(?:0[xX][0-9a-fA-F_]+|0[oO][0-7_]+|0[bB][01_]+|\d[\d_]*(?:\.\d[\d_]*)?(?:[eE][+-]?\d+)?)/y
const PALAVRA = /[A-Za-z_][A-Za-z0-9_]*\??/y
const ESPACOS = /\s+/y
const VARIAVEL = /\$(?:\{[^}\n]*\}?|[A-Za-z_][A-Za-z0-9_]*|[0-9#?@*!$-])/y
const PONTUACAO = '{}[]()<>=:;,.+-*/%!&|^~?@'

/** A chave de YAML no começo da linha: indentação, o `- ` de lista, a chave e os dois-pontos. */
const CHAVE_YAML = /^(\s*(?:-\s+)?)((?:"[^"\n]*"|'[^'\n]*'|[^\s#:'"{[][^#:\n]*?))(\s*:)(?=\s|$)/
/** A chave de TOML: tudo até o primeiro `=` da linha que não está numa string. */
const CHAVE_TOML = /^(\s*)((?:[A-Za-z0-9_-]+|"[^"\n]*"|'[^'\n]*')(?:\s*\.\s*(?:[A-Za-z0-9_-]+|"[^"\n]*"|'[^'\n]*'))*)(\s*=)/
/** A tabela de TOML (`[servidor]`, `[[rotas]]`). */
const TABELA_TOML = /^(\s*)(\[\[?[^\]\n]*\]\]?)/

/** Onde acaba o delimitador `fim` a partir de `inicio`: a posição logo depois dele, ou -1. */
function fimDoDelimitador(linha: string, inicio: number, fim: string, comEscape: boolean): number {
  let i = inicio
  while (i < linha.length) {
    if (comEscape && linha[i] === '\\') {
      i += 2
      continue
    }
    if (linha.startsWith(fim, i)) return i + fim.length
    i++
  }
  return -1
}

/** Onde acaba uma string de uma linha só, com ou sem escape; sem fechar, o fim da linha. */
function fimDaAspa(linha: string, inicio: number, aspa: string, comEscape: boolean): number {
  if (comEscape) return fimDaString(linha, inicio, aspa)
  const fim = linha.indexOf(aspa, inicio + 1)
  return fim === -1 ? linha.length : fim + 1
}

function casa(re: RegExp, linha: string, i: number): string | null {
  re.lastIndex = i
  const m = re.exec(linha)
  return m ? m[0] : null
}

/** Tokeniza uma linha da linguagem dada, a partir do estado em que a anterior terminou. */
export function tokenizarLinhaGenerica(
  linha: string,
  linguagem: LinguagemGenerica,
  estado: EstadoDeLinha = ESTADO_INICIAL,
): LinhaTokenizada {
  const d = DIALETOS[linguagem]
  const tokens: Token[] = []
  let i = 0

  // O que veio aberto da linha de cima: um comentário de bloco ou uma string
  // de várias linhas. Um estado que não se lê (de outra linguagem, forjado) é
  // tratado como nenhum.
  const aberto = /^([cs])(\d+)$/.exec(estado)
  if (aberto) {
    const n = Number(aberto[2])
    const delimitador = aberto[1] === 'c' ? d.bloco?.[n]?.[1] : d.multilinha?.[n]
    if (delimitador) {
      const tipo: TokenType = aberto[1] === 'c' ? 'comment' : 'string'
      const comEscape = aberto[1] === 's' && !d.semEscape?.includes(delimitador)
      const fim = fimDoDelimitador(linha, 0, delimitador, comEscape)
      if (fim === -1) {
        emitir(tokens, linha, tipo)
        return { tokens, fim: estado }
      }
      emitir(tokens, linha.slice(0, fim), tipo)
      i = fim
    }
  }

  // A chave de um par, no começo da linha (YAML e TOML): é o que se procura
  // num arquivo de configuração, e merece a cor de chave do JSON.
  if (i === 0 && d.chaves === 'yaml') {
    const m = CHAVE_YAML.exec(linha)
    if (m) {
      // A indentação e, num item de lista, o `-` no lugar em que estava.
      const traco = m[1].indexOf('-')
      if (traco === -1) emitir(tokens, m[1], 'plain')
      else {
        emitir(tokens, m[1].slice(0, traco), 'plain')
        emitir(tokens, '-', 'punctuation')
        emitir(tokens, m[1].slice(traco + 1), 'plain')
      }
      emitir(tokens, m[2], 'key')
      emitir(tokens, m[3], 'punctuation')
      i = m[0].length
    }
  } else if (i === 0 && d.chaves === 'toml') {
    const tabela = TABELA_TOML.exec(linha)
    const m = tabela ? null : CHAVE_TOML.exec(linha)
    if (tabela) {
      emitir(tokens, tabela[1], 'plain')
      emitir(tokens, tabela[2], 'tag')
      i = tabela[0].length
    } else if (m) {
      emitir(tokens, m[1], 'plain')
      emitir(tokens, m[2], 'key')
      emitir(tokens, m[3], 'punctuation')
      i = m[0].length
    }
  }

  let primeiraPalavra = true
  while (i < linha.length) {
    const resto = casa(ESPACOS, linha, i)
    if (resto) {
      emitir(tokens, resto, 'plain')
      i += resto.length
      continue
    }

    // Comentário de linha: o resto da linha.
    const comentario = d.linha.find((marca) => linha.startsWith(marca, i))
    if (comentario) {
      const valeAqui = d.comentarioSoNoInicio
        ? linha.slice(0, i).trim() === ''
        : !d.comentarioAposEspaco || i === 0 || /\s/.test(linha[i - 1])
      if (valeAqui) {
        emitir(tokens, linha.slice(i), 'comment')
        return { tokens, fim: ESTADO_INICIAL }
      }
    }

    // Comentário de bloco: pode seguir para a linha de baixo.
    const bloco = d.bloco?.findIndex(([abre]) => linha.startsWith(abre, i)) ?? -1
    if (bloco !== -1 && d.bloco) {
      const [abre, fecha] = d.bloco[bloco]
      const fim = fimDoDelimitador(linha, i + abre.length, fecha, false)
      if (fim === -1) {
        emitir(tokens, linha.slice(i), 'comment')
        return { tokens, fim: `c${bloco}` }
      }
      emitir(tokens, linha.slice(i, fim), 'comment')
      i = fim
      continue
    }

    // A string de várias linhas vem antes da de uma: `"""` começa com `"`.
    const multi = d.multilinha?.findIndex((delim) => linha.startsWith(delim, i)) ?? -1
    if (multi !== -1 && d.multilinha) {
      const delim = d.multilinha[multi]
      const fim = fimDoDelimitador(linha, i + delim.length, delim, !d.semEscape?.includes(delim))
      if (fim === -1) {
        emitir(tokens, linha.slice(i), 'string')
        return { tokens, fim: `s${multi}` }
      }
      emitir(tokens, linha.slice(i, fim), 'string')
      i = fim
      primeiraPalavra = false
      continue
    }

    const aspa = linha[i]
    if (d.aspas.includes(aspa) || d.semEscape?.includes(aspa)) {
      const fim = fimDaAspa(linha, i, aspa, !d.semEscape?.includes(aspa))
      emitir(tokens, linha.slice(i, fim), 'string')
      i = fim
      primeiraPalavra = false
      continue
    }

    if (d.cifrao && aspa === '$') {
      const variavel = casa(VARIAVEL, linha, i)
      if (variavel) {
        emitir(tokens, variavel, 'attr')
        i += variavel.length
        primeiraPalavra = false
        continue
      }
    }

    // Número só no começo de um nome: em `x2` o 2 é do nome.
    const numero = /[0-9]/.test(aspa) && (i === 0 || !/[A-Za-z0-9_]/.test(linha[i - 1])) ? casa(NUMERO, linha, i) : null
    if (numero) {
      emitir(tokens, numero, 'number')
      i += numero.length
      primeiraPalavra = false
      continue
    }

    const palavra = casa(PALAVRA, linha, i)
    if (palavra) {
      emitir(tokens, palavra, tipoDaPalavra(d, palavra, primeiraPalavra))
      i += palavra.length
      primeiraPalavra = false
      continue
    }

    if (aspa === '~' && d.literais?.has('~')) {
      emitir(tokens, aspa, 'null')
    } else {
      emitir(tokens, aspa, PONTUACAO.includes(aspa) ? 'punctuation' : 'plain')
    }
    i++
    primeiraPalavra = false
  }
  return { tokens, fim: ESTADO_INICIAL }
}

/**
 * As palavras-chave em maiúsculas de cada dialeto sem caixa, montadas uma vez:
 * o tokenizador roda a cada linha mudada, a cada tecla.
 */
const PALAVRAS_SEM_CAIXA = new Map<Dialeto, ReadonlySet<string>>()

function palavrasDe(d: Dialeto): ReadonlySet<string> {
  if (!d.semCaixa) return d.palavras
  let palavras = PALAVRAS_SEM_CAIXA.get(d)
  if (!palavras) {
    palavras = new Set([...d.palavras].map((p) => p.toUpperCase()))
    PALAVRAS_SEM_CAIXA.set(d, palavras)
  }
  return palavras
}

/** A cor de uma palavra: palavra-chave, literal, embutida ou nenhuma. */
function tipoDaPalavra(d: Dialeto, palavra: string, primeira: boolean): TokenType {
  const chave = d.semCaixa ? palavra.toUpperCase() : palavra
  // No Dockerfile a instrução é a primeira palavra da linha; o `AS` do `FROM`
  // é a única no meio dela.
  if (palavrasDe(d).has(chave) && (!d.instrucaoNoInicio || primeira || chave === 'AS')) return 'keyword'
  const literal = d.literais?.get(d.semCaixa ? palavra.toLowerCase() : palavra)
  if (literal) return literal
  if (d.builtins?.has(palavra)) return 'builtin'
  return 'plain'
}
