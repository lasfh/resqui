// Parser puro de operações HTTP em documentos OpenAPI 3.x / Swagger 2.0
// para posicionar CodeLens exatamente acima de cada operação sob `paths:`.
// Não importa `vscode`, podendo ser testado diretamente no Node.

export interface OperacaoLocalizada {
  /** Linha 0-based no documento. */
  linha: number
  /** Método HTTP em maiúsculas (GET, POST, ...). */
  metodo: string
  /** Caminho como escrito no documento (ex.: /pets/{id}). */
  caminho: string
  /** Chave estável idêntica a openapi.OperationKey em Go (com sufixo #2/#3 em duplicadas). */
  sourceKey: string
}

const METODOS_HTTP = new Set(['get', 'put', 'post', 'delete', 'options', 'head', 'patch', 'trace'])

/** Espelho exato de openapi.OperationKey em Go. */
export function chaveDaOperacao(metodo: string, caminho: string): string {
  let resto = caminho
  let out = `${metodo.toUpperCase()} `
  while (true) {
    const abre = resto.indexOf('{')
    if (abre < 0) break
    const fecha = resto.indexOf('}', abre)
    if (fecha < 0) break
    out += resto.slice(0, abre + 1) + '}'
    resto = resto.slice(fecha + 1)
  }
  return out + resto
}

/** Localiza todas as operações sob `paths:` em YAML ou JSON. */
export function extrairOperacoesComLinha(
  texto: string,
  formato: 'json' | 'yaml',
): OperacaoLocalizada[] {
  const brutas = formato === 'json' ? extrairJSON(texto) : extrairYAML(texto)
  const contagens = new Map<string, number>()
  return brutas.map((op) => {
    const base = chaveDaOperacao(op.metodo, op.caminho)
    const n = (contagens.get(base) ?? 0) + 1
    contagens.set(base, n)
    return {
      linha: op.linha,
      metodo: op.metodo.toUpperCase(),
      caminho: op.caminho,
      sourceKey: n === 1 ? base : `${base}#${n}`,
    }
  })
}

function extrairYAML(texto: string): { linha: number; metodo: string; caminho: string }[] {
  const linhas = texto.split(/\r?\n/)
  const out: { linha: number; metodo: string; caminho: string }[] = []

  let indentPaths = -1
  let indentCaminho = -1
  let caminhoAtual = ''
  let indentMetodo = -1
  let blocoEscalarIndent = -1

  for (let i = 0; i < linhas.length; i++) {
    const raw = linhas[i]
    const semEspaco = raw.trimStart()
    if (!semEspaco || semEspaco.startsWith('#')) continue

    const indent = raw.length - semEspaco.length

    if (blocoEscalarIndent >= 0) {
      if (indent > blocoEscalarIndent) continue
      blocoEscalarIndent = -1
    }

    const chave = lerChaveYAML(semEspaco)
    if (!chave) continue

    const resto = chave.resto.trim()
    if (resto === '|' || resto === '>' || resto === '|-' || resto === '>-' || resto === '|+' || resto === '>+') {
      blocoEscalarIndent = indent
    }

    if (indentPaths < 0) {
      if (indent === 0 && chave.nome === 'paths') {
        indentPaths = 0
      }
      continue
    }

    if (indent <= indentPaths) {
      break
    }

    if (indentCaminho < 0 || indent <= indentCaminho) {
      if (chave.nome.startsWith('/')) {
        indentCaminho = indent
        caminhoAtual = chave.nome
        indentMetodo = -1
      } else if (indent <= indentCaminho) {
        indentCaminho = -1
        caminhoAtual = ''
        indentMetodo = -1
      }
      continue
    }

    if (!caminhoAtual) continue
    if (indentMetodo < 0 || indent === indentMetodo) {
      const m = chave.nome.toLowerCase()
      if (METODOS_HTTP.has(m)) {
        indentMetodo = indent
        out.push({ linha: i, metodo: m, caminho: caminhoAtual })
      }
    }
  }
  return out
}

function lerChaveYAML(linhaSemIndent: string): { nome: string; resto: string } | null {
  if (linhaSemIndent.startsWith('-')) return null
  if (linhaSemIndent.startsWith('"') || linhaSemIndent.startsWith("'")) {
    const aspa = linhaSemIndent[0]
    let fim = -1
    for (let i = 1; i < linhaSemIndent.length; i++) {
      if (linhaSemIndent[i] === '\\' && aspa === '"') {
        i++
        continue
      }
      if (linhaSemIndent[i] === aspa) {
        fim = i
        break
      }
    }
    if (fim < 0) return null
    const depois = linhaSemIndent.slice(fim + 1).trimStart()
    if (!depois.startsWith(':')) return null
    return { nome: linhaSemIndent.slice(1, fim), resto: depois.slice(1) }
  }
  const idx = linhaSemIndent.indexOf(':')
  if (idx <= 0) return null
  const proximo = linhaSemIndent[idx + 1]
  if (proximo !== undefined && proximo !== ' ' && proximo !== '\t') return null
  return { nome: linhaSemIndent.slice(0, idx).trim(), resto: linhaSemIndent.slice(idx + 1) }
}

function extrairJSON(texto: string): { linha: number; metodo: string; caminho: string }[] {
  const out: { linha: number; metodo: string; caminho: string }[] = []
  let i = 0
  let linha = 0
  let prof = 0
  let profPaths = -1
  let profCaminho = -1
  let esperandoValor = false
  let ultimaChave = ''
  let caminhoAtual = ''

  const pularEspacos = () => {
    while (i < texto.length) {
      const ch = texto[i]
      if (ch === '\n') {
        linha++
        i++
      } else if (ch === ' ' || ch === '\t' || ch === '\r') {
        i++
      } else {
        break
      }
    }
  }

  const lerString = (): { valor: string; linhaInicio: number } | null => {
    if (texto[i] !== '"') return null
    const linhaInicio = linha
    i++
    let outStr = ''
    while (i < texto.length) {
      const ch = texto[i]
      if (ch === '\\') {
        outStr += texto[i + 1] ?? ''
        i += 2
        continue
      }
      if (ch === '"') {
        i++
        return { valor: outStr, linhaInicio }
      }
      if (ch === '\n') linha++
      outStr += ch
      i++
    }
    return null
  }

  while (i < texto.length) {
    pularEspacos()
    if (i >= texto.length) break
    const ch = texto[i]

    if (ch === '{') {
      prof++
      if (esperandoValor) {
        if (prof === 2 && ultimaChave === 'paths' && profPaths < 0) {
          profPaths = 2
        } else if (profPaths === 2 && prof === 3 && ultimaChave.startsWith('/')) {
          profCaminho = 3
          caminhoAtual = ultimaChave
        }
        esperandoValor = false
      }
      i++
      continue
    }

    if (ch === '}') {
      if (prof === profCaminho) {
        profCaminho = -1
        caminhoAtual = ''
      }
      if (prof === profPaths) {
        profPaths = -1
      }
      prof--
      esperandoValor = false
      i++
      continue
    }

    if (ch === ':') {
      esperandoValor = true
      i++
      continue
    }

    if (ch === ',') {
      esperandoValor = false
      i++
      continue
    }

    if (ch === '"') {
      const str = lerString()
      if (!str) break
      if (!esperandoValor) {
        ultimaChave = str.valor
        if (profPaths === 2 && profCaminho === 3 && prof === 3 && caminhoAtual) {
          const m = str.valor.toLowerCase()
          if (METODOS_HTTP.has(m)) {
            out.push({ linha: str.linhaInicio, metodo: m, caminho: caminhoAtual })
          }
        }
      }
      continue
    }

    if (ch === '\n') linha++
    i++
  }

  return out
}
