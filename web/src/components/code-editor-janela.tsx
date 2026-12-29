/**
 * As contas de geometria do editor de código: quais linhas precisam estar
 * desenhadas, que largura tem a calha dos números e em que linha cai cada erro.
 *
 * Ficam aqui, como funções puras, pelo mesmo motivo dos comandos de edição: dá
 * para conferi-las sem navegador, e o componente fica só com o que é do DOM.
 */

/** Um erro apontado numa linha do texto — o de um script que não executou. */
export interface CodeEditorError {
  /** Linha, a partir de 1, como nas mensagens de erro. */
  line: number
  /** Coluna, a partir de 1, contada em caracteres. Sem ela, marca-se a linha. */
  column?: number
  message: string
}

/** O que a camada de realce precisa saber para marcar uma linha com erro. */
export interface ErroDaLinha {
  /** A primeira coluna apontada na linha, se alguma foi. */
  coluna?: number
  /** As mensagens da linha, uma por linha de texto, para a dica da calha. */
  mensagem: string
}

/**
 * Até este tamanho o texto é desenhado inteiro. A janela só compensa em
 * arquivos grandes, e abaixo disso é melhor não depender de medida nenhuma.
 */
export const LINHAS_SEM_JANELA = 300

/** Linhas desenhadas além de cada borda do que está à vista. */
const FOLGA = 40

/**
 * De quantas em quantas linhas a janela anda. Sem isso ela mudaria a cada
 * linha rolada, e cada mudança é uma renderização.
 */
const PASSO = 20

/** Linhas à vista supostas enquanto a altura do campo ainda não foi medida. */
const VISIVEIS_SEM_MEDIDA = 60

/** O intervalo de linhas desenhadas: de `inicio` até antes de `fim`. */
export interface Janela {
  inicio: number
  fim: number
}

/**
 * A primeira linha à vista para uma posição de rolagem, arredondada para
 * baixo de PASSO em PASSO. `margem` é o espaço acima da primeira linha.
 */
export function primeiraLinhaVisivel(rolagem: number, margem: number, alturaDaLinha: number): number {
  if (!(alturaDaLinha > 0)) return 0
  const linha = Math.floor(Math.max(0, rolagem - margem) / alturaDaLinha)
  return linha - (linha % PASSO)
}

/**
 * As linhas a desenhar num texto de `total` linhas. Com `janelar` desligado —
 * texto pequeno, ou linhas que quebram e por isso não têm altura conhecida —,
 * todas.
 *
 * `alturaUtil` e `alturaDaLinha` vêm de medidas na tela; enquanto não chegam,
 * vale uma suposição generosa, corrigida assim que o campo é medido.
 */
export function calcularJanela(
  total: number,
  janelar: boolean,
  primeira: number,
  alturaUtil: number,
  alturaDaLinha: number | null,
): Janela {
  if (!janelar) return { inicio: 0, fim: total }
  const visiveis =
    alturaDaLinha && alturaUtil > 0 ? Math.ceil(alturaUtil / alturaDaLinha) : VISIVEIS_SEM_MEDIDA
  // A rolagem pode estar adiantada em relação ao texto por um instante, logo
  // depois de um corte grande: a janela nunca começa além da última linha.
  const topo = Math.max(0, Math.min(primeira, total - 1))
  return {
    inicio: Math.max(0, topo - FOLGA),
    // PASSO a mais porque `primeira` é arredondada para baixo.
    fim: Math.min(total, topo + visiveis + FOLGA + PASSO),
  }
}

/**
 * Diz se um texto de `total` linhas deve ser desenhado por janela. Só vale
 * sem quebra automática: ali toda linha tem a mesma altura, e a posição de
 * qualquer uma sai de uma multiplicação. Com quebra, a altura de cada linha
 * depende da largura, e só o navegador a conhece.
 */
export function deveJanelar(total: number, quebra: boolean): boolean {
  return !quebra && total > LINHAS_SEM_JANELA
}

/**
 * A largura da calha dos números, em CSS, para um texto de `total` linhas.
 *
 * Meio rem por algarismo cobre com sobra um caractere da fonte monoespaçada
 * no tamanho do editor, e dá um número inteiro de pixels — o que importa,
 * porque o texto digitado e o texto colorido começam depois dela e precisam
 * começar no mesmo pixel. O mínimo de dois algarismos evita que a calha mude
 * de largura, e o texto ande de lugar, ao passar da linha 9 para a 10.
 */
export function larguraDaCalha(total: number): string {
  const algarismos = Math.max(2, String(Math.max(1, total)).length)
  return `${algarismos * 0.5 + 1.25}rem`
}

/**
 * Agrupa os erros por linha (a partir de 1). Dois erros na mesma linha viram
 * uma marca só, com as duas mensagens; o que aponta para fora do texto é
 * levado à última linha, para não sumir.
 */
export function errosPorLinha(
  erros: readonly CodeEditorError[] | undefined,
  total: number,
): Map<number, ErroDaLinha> {
  const mapa = new Map<number, ErroDaLinha>()
  for (const erro of erros ?? []) {
    const linha = Math.min(Math.max(1, Math.trunc(erro.line) || 1), Math.max(1, total))
    const anterior = mapa.get(linha)
    mapa.set(linha, {
      coluna: anterior?.coluna ?? (erro.column && erro.column > 0 ? erro.column : undefined),
      mensagem: anterior ? `${anterior.mensagem}\n${erro.message}` : erro.message,
    })
  }
  return mapa
}
