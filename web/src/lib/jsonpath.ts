/**
 * Avaliador JSONPath leve e sem dependências externas.
 * Suporta: `$`, `.prop`, `['prop']`/`["prop"]`, `[0]`/`[-1]`, slices `[a:b]`,
 * `[*]`, `.*`, descida recursiva `..prop`, e filtros `[?(@.campo op valor)]`.
 */

export type ErroJsonPath =
  | 'inicio'
  | 'propriedade'
  | 'colchete'
  | 'filtro'
  | 'intervalo'
  | 'indice'
  | 'caractere'

export type ResultadoJsonPath =
  | { ok: true; itens: unknown[]; quantidade: number; formatado: string }
  | { ok: false; codigo: ErroJsonPath; detalhe?: string }

type Segmento =
  | { tipo: 'prop'; nome: string; recursivo: boolean }
  | { tipo: 'curinga'; recursivo: boolean }
  | { tipo: 'indice'; indice: number }
  | { tipo: 'slice'; inicio: number | null; fim: number | null }
  | { tipo: 'filtro'; campo: string[]; op?: string; valor?: unknown; negado?: boolean }

export function avaliarJsonPath(raiz: unknown, expressao: string): ResultadoJsonPath {
  const expr = expressao.trim()
  if (!expr) {
    return { ok: true, itens: [raiz], quantidade: 1, formatado: JSON.stringify(raiz, null, 2) }
  }
  const parsed = parsear(expr)
  if (!parsed.ok) return parsed

  let atuais: unknown[] = [raiz]
  for (const seg of parsed.segmentos) {
    atuais = aplicarSegmento(atuais, seg)
  }
  const valorSaida = atuais.length === 1 ? atuais[0] : atuais
  return {
    ok: true,
    itens: atuais,
    quantidade: atuais.length,
    formatado: JSON.stringify(valorSaida, null, 2) ?? 'null',
  }
}

function parsear(expr: string): { ok: true; segmentos: Segmento[] } | { ok: false; codigo: ErroJsonPath; detalhe?: string } {
  let i = 0
  if (expr[0] !== '$') {
    return { ok: false, codigo: 'inicio' }
  }
  i = 1
  const segmentos: Segmento[] = []

  while (i < expr.length) {
    const ch = expr[i]
    if (ch === '.') {
      let recursivo = false
      if (expr[i + 1] === '.') {
        recursivo = true
        i += 2
      } else {
        i += 1
      }
      if (expr[i] === '*') {
        segmentos.push({ tipo: 'curinga', recursivo })
        i += 1
        continue
      }
      if (expr[i] === '[') {
        if (recursivo) {
          segmentos.push({ tipo: 'curinga', recursivo: true })
        }
        continue
      }
      const inicio = i
      while (i < expr.length && expr[i] !== '.' && expr[i] !== '[') i++
      const nome = expr.slice(inicio, i).trim()
      if (!nome) {
        return { ok: false, codigo: 'propriedade', detalhe: String(inicio) }
      }
      segmentos.push({ tipo: 'prop', nome, recursivo })
      continue
    }

    if (ch === '[') {
      const fecha = acharFechoColchete(expr, i)
      if (fecha < 0) {
        return { ok: false, codigo: 'colchete' }
      }
      const dentro = expr.slice(i + 1, fecha).trim()
      i = fecha + 1

      if (dentro === '*') {
        segmentos.push({ tipo: 'curinga', recursivo: false })
        continue
      }
      if (dentro.startsWith('?(') && dentro.endsWith(')')) {
        const filtro = parsearFiltro(dentro.slice(2, -1).trim())
        if (!filtro) return { ok: false, codigo: 'filtro', detalhe: dentro }
        segmentos.push(filtro)
        continue
      }
      if (
        (dentro.startsWith("'") && dentro.endsWith("'")) ||
        (dentro.startsWith('"') && dentro.endsWith('"'))
      ) {
        segmentos.push({ tipo: 'prop', nome: dentro.slice(1, -1), recursivo: false })
        continue
      }
      if (dentro.includes(':')) {
        const [a, b] = dentro.split(':')
        const inicio = a.trim() === '' ? null : Number(a.trim())
        const fim = b.trim() === '' ? null : Number(b.trim())
        if ((inicio !== null && !Number.isInteger(inicio)) || (fim !== null && !Number.isInteger(fim))) {
          return { ok: false, codigo: 'intervalo', detalhe: dentro }
        }
        segmentos.push({ tipo: 'slice', inicio, fim })
        continue
      }
      const idx = Number(dentro)
      if (!Number.isInteger(idx)) {
        return { ok: false, codigo: 'indice', detalhe: dentro }
      }
      segmentos.push({ tipo: 'indice', indice: idx })
      continue
    }

    return { ok: false, codigo: 'caractere', detalhe: ch }
  }

  return { ok: true, segmentos }
}

function acharFechoColchete(expr: string, inicio: number): number {
  let profundidade = 0
  let aspas: string | null = null
  for (let i = inicio; i < expr.length; i++) {
    const ch = expr[i]
    if (aspas) {
      if (ch === '\\') {
        i++
      } else if (ch === aspas) {
        aspas = null
      }
      continue
    }
    if (ch === '"' || ch === "'") {
      aspas = ch
    } else if (ch === '[') {
      profundidade++
    } else if (ch === ']') {
      profundidade--
      if (profundidade === 0) return i
    }
  }
  return -1
}

function parsearFiltro(corpo: string): Segmento | null {
  const negado = corpo.startsWith('!')
  const limpo = negado ? corpo.slice(1).trim() : corpo
  const m = limpo.match(/^@\.([A-Za-z0-9_.-]+)(?:\s*(==|!=|>=|<=|>|<)\s*(.+))?$/)
  if (!m) return null
  const campo = m[1].split('.')
  if (!m[2]) {
    return { tipo: 'filtro', campo, negado }
  }
  return { tipo: 'filtro', campo, op: m[2], valor: lerLiteral(m[3].trim()) }
}

function lerLiteral(bruto: string): unknown {
  if (
    (bruto.startsWith('"') && bruto.endsWith('"')) ||
    (bruto.startsWith("'") && bruto.endsWith("'"))
  ) {
    return bruto.slice(1, -1)
  }
  if (bruto === 'true') return true
  if (bruto === 'false') return false
  if (bruto === 'null') return null
  const n = Number(bruto)
  if (Number.isFinite(n)) return n
  return bruto
}

function aplicarSegmento(atuais: unknown[], seg: Segmento): unknown[] {
  const out: unknown[] = []
  for (const val of atuais) {
    if (seg.tipo === 'prop') {
      if (seg.recursivo) {
        coletarRecursivo(val, (no) => {
          if (no && typeof no === 'object' && !Array.isArray(no) && seg.nome in no) {
            out.push((no as Record<string, unknown>)[seg.nome])
          }
        })
      } else if (val && typeof val === 'object' && !Array.isArray(val) && seg.nome in val) {
        out.push((val as Record<string, unknown>)[seg.nome])
      }
      continue
    }

    if (seg.tipo === 'curinga') {
      if (seg.recursivo) {
        coletarRecursivo(val, (no) => {
          if (Array.isArray(no)) out.push(...no)
          else if (no && typeof no === 'object') out.push(...Object.values(no as Record<string, unknown>))
        })
      } else if (Array.isArray(val)) {
        out.push(...val)
      } else if (val && typeof val === 'object') {
        out.push(...Object.values(val as Record<string, unknown>))
      }
      continue
    }

    if (seg.tipo === 'indice') {
      if (Array.isArray(val)) {
        const idx = seg.indice < 0 ? val.length + seg.indice : seg.indice
        if (idx >= 0 && idx < val.length) out.push(val[idx])
      }
      continue
    }

    if (seg.tipo === 'slice') {
      if (Array.isArray(val)) {
        out.push(...val.slice(seg.inicio ?? 0, seg.fim ?? val.length))
      }
      continue
    }

    if (seg.tipo === 'filtro') {
      const candidatos = Array.isArray(val)
        ? val
        : val && typeof val === 'object'
          ? Object.values(val as Record<string, unknown>)
          : []
      for (const item of candidatos) {
        if (casaFiltro(item, seg)) out.push(item)
      }
    }
  }
  return out
}

function coletarRecursivo(val: unknown, fn: (no: unknown) => void) {
  if (!val || typeof val !== 'object') return
  fn(val)
  if (Array.isArray(val)) {
    for (const item of val) coletarRecursivo(item, fn)
  } else {
    for (const v of Object.values(val as Record<string, unknown>)) coletarRecursivo(v, fn)
  }
}

function lerCampo(item: unknown, caminho: string[]): { existe: boolean; valor: unknown } {
  let cur: unknown = item
  for (const chave of caminho) {
    if (!cur || typeof cur !== 'object' || Array.isArray(cur) || !(chave in cur)) {
      return { existe: false, valor: undefined }
    }
    cur = (cur as Record<string, unknown>)[chave]
  }
  return { existe: true, valor: cur }
}

function casaFiltro(item: unknown, seg: Extract<Segmento, { tipo: 'filtro' }>): boolean {
  const { existe, valor } = lerCampo(item, seg.campo)
  if (!seg.op) {
    const verdade = existe && Boolean(valor)
    return seg.negado ? !verdade : verdade
  }
  if (!existe) return seg.op === '!='
  switch (seg.op) {
    case '==':
      return valor === seg.valor
    case '!=':
      return valor !== seg.valor
    case '>':
      return typeof valor === 'number' && typeof seg.valor === 'number' && valor > seg.valor
    case '>=':
      return typeof valor === 'number' && typeof seg.valor === 'number' && valor >= seg.valor
    case '<':
      return typeof valor === 'number' && typeof seg.valor === 'number' && valor < seg.valor
    case '<=':
      return typeof valor === 'number' && typeof seg.valor === 'number' && valor <= seg.valor
    default:
      return false
  }
}
