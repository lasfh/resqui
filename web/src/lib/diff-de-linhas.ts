/**
 * O diff de linhas do rascunho de um serviço gerado com IA ("Ver
 * diferenças"): o arquivo salvo contra o que o modelo escreveu, linha a
 * linha, com poucas linhas de contexto em volta de cada mudança e os trechos
 * iguais longos recolhidos. Sem dependência: a maior subsequência comum
 * (LCS) por programação dinâmica, depois de tirar o começo e o fim iguais —
 * que num ajuste costumam ser quase o arquivo inteiro.
 */

/**
 * O teto da comparação, em linhas do miolo que difere (depois de tirar o
 * começo e o fim iguais). A tabela da LCS tem (a+1)×(b+1) células: 2000 ×
 * 2000 são 4 milhões, 8 MB em 16 bits, e o desenho continua instantâneo.
 * Acima disso a tela diz "grande demais para comparar" e mostra o arquivo.
 */
export const MAX_LINHAS_DO_DIFF = 2000

/** Quantas linhas iguais ficam à vista em volta de cada mudança. */
export const CONTEXTO_DO_DIFF = 3

/** Uma linha do diff: igual nos dois, só no novo (`mais`) ou só no antigo (`menos`). */
export interface LinhaDoDiff {
  tipo: 'igual' | 'mais' | 'menos'
  texto: string
  /** O número da linha no antigo, a partir de 1; ausente numa linha `mais`. */
  antes?: number
  /** O número da linha no novo, a partir de 1; ausente numa linha `menos`. */
  depois?: number
}

/** Um pedaço do diff: linhas à vista, ou um trecho igual recolhido (só a contagem). */
export type TrechoDoDiff = { tipo: 'linhas'; linhas: LinhaDoDiff[] } | { tipo: 'recolhido'; quantas: number }

export type DiffDeLinhas =
  | { grandeDemais: true }
  | {
      grandeDemais: false
      trechos: TrechoDoDiff[]
      /** Quantas linhas entram e quantas saem. */
      mais: number
      menos: number
    }

/** As linhas de um texto. O texto vazio não tem linha nenhuma (um arquivo novo é todo `mais`). */
function linhasDe(texto: string): string[] {
  if (texto === '') return []
  const linhas = texto.split('\n')
  // A quebra no fim do arquivo não é uma linha a mais: sem isto, um arquivo
  // com e outro sem a quebra final diferiam numa linha vazia fantasma.
  if (linhas[linhas.length - 1] === '') linhas.pop()
  return linhas
}

/** As linhas, em ordem, do antigo para o novo. */
function operacoes(a: readonly string[], b: readonly string[]): LinhaDoDiff[] | null {
  let inicio = 0
  while (inicio < a.length && inicio < b.length && a[inicio] === b[inicio]) inicio++
  let fimA = a.length
  let fimB = b.length
  while (fimA > inicio && fimB > inicio && a[fimA - 1] === b[fimB - 1]) {
    fimA--
    fimB--
  }
  const n = fimA - inicio
  const m = fimB - inicio
  if (n > MAX_LINHAS_DO_DIFF || m > MAX_LINHAS_DO_DIFF) return null

  // tabela[i][j] = tamanho da LCS de a[inicio+i..fimA) e b[inicio+j..fimB),
  // de trás para a frente: assim a reconstrução anda para a frente.
  const largura = m + 1
  const tabela = new Uint16Array((n + 1) * largura)
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      tabela[i * largura + j] =
        a[inicio + i] === b[inicio + j]
          ? tabela[(i + 1) * largura + j + 1] + 1
          : Math.max(tabela[(i + 1) * largura + j], tabela[i * largura + j + 1])
    }
  }

  const saida: LinhaDoDiff[] = []
  for (let k = 0; k < inicio; k++) saida.push({ tipo: 'igual', texto: a[k], antes: k + 1, depois: k + 1 })
  let i = 0
  let j = 0
  while (i < n || j < m) {
    if (i < n && j < m && a[inicio + i] === b[inicio + j]) {
      saida.push({ tipo: 'igual', texto: a[inicio + i], antes: inicio + i + 1, depois: inicio + j + 1 })
      i++
      j++
    } else if (j < m && (i >= n || tabela[i * largura + j + 1] >= tabela[(i + 1) * largura + j])) {
      saida.push({ tipo: 'mais', texto: b[inicio + j], depois: inicio + j + 1 })
      j++
    } else {
      saida.push({ tipo: 'menos', texto: a[inicio + i], antes: inicio + i + 1 })
      i++
    }
  }
  for (let k = 0; k < a.length - fimA; k++) {
    saida.push({ tipo: 'igual', texto: a[fimA + k], antes: fimA + k + 1, depois: fimB + k + 1 })
  }
  // A reconstrução acima põe o `mais` antes do `menos` quando as duas saídas
  // empatam; no bloco trocado, o leitor espera ver primeiro o que sai.
  return comMenosAntes(saida)
}

/** Num bloco contíguo de mudanças, as linhas que saem vêm antes das que entram. */
function comMenosAntes(linhas: LinhaDoDiff[]): LinhaDoDiff[] {
  const saida: LinhaDoDiff[] = []
  let k = 0
  while (k < linhas.length) {
    if (linhas[k].tipo === 'igual') {
      saida.push(linhas[k])
      k++
      continue
    }
    const bloco: LinhaDoDiff[] = []
    while (k < linhas.length && linhas[k].tipo !== 'igual') bloco.push(linhas[k++])
    saida.push(...bloco.filter((l) => l.tipo === 'menos'), ...bloco.filter((l) => l.tipo === 'mais'))
  }
  return saida
}

/**
 * O diff de `antes` para `depois`, com `contexto` linhas iguais em volta de
 * cada mudança; o resto das linhas iguais vira trechos recolhidos. Dois
 * textos iguais dão um trecho recolhido só (ou nenhum, se vazios).
 */
export function diffDeLinhas(antes: string, depois: string, contexto = CONTEXTO_DO_DIFF): DiffDeLinhas {
  const ops = operacoes(linhasDe(antes), linhasDe(depois))
  if (!ops) return { grandeDemais: true }
  // Fica à vista a linha que muda e as que estão a até `contexto` de uma que muda.
  const perto = new Array<boolean>(ops.length).fill(false)
  let ultimaMudanca = -Infinity
  for (let k = 0; k < ops.length; k++) {
    if (ops[k].tipo !== 'igual') ultimaMudanca = k
    if (k - ultimaMudanca <= contexto) perto[k] = true
  }
  let proximaMudanca = Infinity
  for (let k = ops.length - 1; k >= 0; k--) {
    if (ops[k].tipo !== 'igual') proximaMudanca = k
    if (proximaMudanca - k <= contexto) perto[k] = true
  }
  const trechos: TrechoDoDiff[] = []
  let mais = 0
  let menos = 0
  for (let k = 0; k < ops.length; k++) {
    const op = ops[k]
    if (op.tipo === 'mais') mais++
    if (op.tipo === 'menos') menos++
    const ultimo = trechos[trechos.length - 1]
    if (perto[k]) {
      if (ultimo?.tipo === 'linhas') ultimo.linhas.push(op)
      else trechos.push({ tipo: 'linhas', linhas: [op] })
    } else if (ultimo?.tipo === 'recolhido') {
      ultimo.quantas++
    } else {
      trechos.push({ tipo: 'recolhido', quantas: 1 })
    }
  }
  return { grandeDemais: false, trechos, mais, menos }
}
