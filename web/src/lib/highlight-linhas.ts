/**
 * Realce incremental, linha a linha, para o editor.
 *
 * `highlight` refaz o texto inteiro, e isso basta para exibir uma resposta. Num
 * editor a conta é outra: o texto muda a cada tecla, quase sempre numa linha
 * só. O realçador daqui guarda o resultado da passada anterior e, diante do
 * texto novo, só tokeniza de novo o trecho que mudou — e o que vem depois dele
 * apenas enquanto o estado herdado for diferente do que era.
 *
 * As linhas que não mudaram voltam como o mesmo objeto. Quem desenha compara
 * por identidade e deixa quietas as que já estão na tela: é isso, mais do que
 * a tokenização em si, que mantém a digitação leve num script de milhares de
 * linhas.
 */

import { ESTADO_INICIAL, type EstadoDeLinha, type Language, type Token } from './highlight-base.ts'
import { tokenizarLinha } from './highlight.ts'

/**
 * Tamanho, em caracteres, até onde o editor colore. É bem maior que o limite
 * de `highlight` porque aqui o custo por tecla não cresce com o texto; acima
 * disto o que pesa já é o próprio campo de texto do navegador.
 */
export const MAX_REALCE_NO_EDITOR = 2 * 1024 * 1024

/**
 * Uma linha mais longa que isto fica sem cor. Um JSON minificado é uma linha
 * só, com dezenas de milhares de tokens: desenhá-los de novo a cada tecla é
 * justamente o travamento que o realce por linha existe para evitar.
 */
export const MAX_LINHA_REALCADA = 5000

/** Uma linha do texto, já tokenizada. */
export interface LinhaRealcada {
  /**
   * Identidade da linha entre uma passada e outra, para servir de `key` a quem
   * desenha: a mesma linha mantém o número mesmo que outras entrem ou saiam
   * antes dela, e a linha editada no lugar herda o da que substituiu.
   */
  id: number
  /** O texto da linha, sem a quebra. */
  texto: string
  /** Os trechos coloridos. Não altere: o objeto é reaproveitado entre passadas. */
  tokens: Token[]
  /** Estado em que o tokenizador sai da linha — o começo da seguinte. */
  fim: EstadoDeLinha
}

/**
 * Um trecho contíguo de linhas, desenhado como uma unidade.
 *
 * Mesmo com cada linha memoizada, uma lista plana de cinco mil linhas faz o
 * React conferir as cinco mil a cada tecla. Repartidas em grupos que só mudam
 * de identidade quando alguma linha deles muda, a conferência cai para a lista
 * de grupos mais as linhas de um só.
 */
export interface GrupoDeLinhas {
  /** Identidade do grupo entre passadas: a da primeira linha dele. */
  id: number
  linhas: LinhaRealcada[]
}

/** Tokeniza um texto que muda aos poucos, reaproveitando o que não mudou. */
export interface Realcador {
  /**
   * Devolve as linhas de `texto`. Chamar duas vezes com o mesmo texto devolve
   * a mesma lista, então pode ser usado durante a renderização.
   */
  atualizar(texto: string): LinhaRealcada[]
  /**
   * Reparte em grupos as linhas devolvidas por `atualizar`. O grupo cujas
   * linhas são as mesmas da chamada anterior volta como o mesmo objeto.
   */
  agrupar(linhas: LinhaRealcada[]): GrupoDeLinhas[]
}

/**
 * De quantas em quantas linhas, em média, começa um grupo. Um grupo começa na
 * linha cuja identidade é múltipla deste número: a fronteira anda com a linha,
 * e inserir ou apagar outra linha qualquer não desloca as fronteiras de baixo.
 */
const LINHAS_POR_GRUPO = 64

/**
 * Teto de um grupo. Só é alcançado quando várias linhas de fronteira foram
 * apagadas e os grupos vizinhos se fundiram.
 */
const MAXIMO_DO_GRUPO = LINHAS_POR_GRUPO * 4

function mesmosTokens(a: Token[], b: Token[]): boolean {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) {
    if (a[i].type !== b[i].type || a[i].text !== b[i].text) return false
  }
  return true
}

/** Cria o realçador de um campo. Cada editor tem o seu: ele guarda a última passada. */
export function criarRealcador(language: Language): Realcador {
  let anteriores: LinhaRealcada[] = []
  let textoAnterior: string | null = null
  // Se a última passada coloriu de verdade. Quando o texto cruza o limite de
  // tamanho, nada do que foi guardado no outro regime pode ser reaproveitado.
  let coloria = true
  let proximoId = 1
  let gruposAnteriores = new Map<number, GrupoDeLinhas>()
  let agrupadas: LinhaRealcada[] | null = null
  let grupos: GrupoDeLinhas[] = []

  const tokenizar = (texto: string, estado: EstadoDeLinha, colorir: boolean) => {
    if (colorir && texto.length <= MAX_LINHA_REALCADA) {
      return tokenizarLinha(texto, language, estado)
    }
    // Sem cor: a linha passa adiante o estado que recebeu, para as de baixo
    // continuarem certas na medida do possível.
    const tokens: Token[] = texto === '' ? [] : [{ text: texto, type: 'plain' }]
    return { tokens, fim: colorir ? estado : ESTADO_INICIAL }
  }

  return {
    atualizar(texto) {
      if (texto === textoAnterior) return anteriores

      const colorir = language !== 'plain' && texto.length <= MAX_REALCE_NO_EDITOR
      const antigas = colorir === coloria ? anteriores : []
      const novas = texto.split('\n')

      // O que não mudou no começo e no fim. Uma edição comum mexe em uma
      // linha; colar ou apagar um bloco mexe em algumas, no meio.
      const menor = Math.min(novas.length, antigas.length)
      let prefixo = 0
      while (prefixo < menor && novas[prefixo] === antigas[prefixo].texto) prefixo++
      let sufixo = 0
      while (
        sufixo < menor - prefixo &&
        novas[novas.length - 1 - sufixo] === antigas[antigas.length - 1 - sufixo].texto
      ) {
        sufixo++
      }

      // Onde começa, no texto novo, o trecho final igual ao antigo; e quanto
      // as linhas dele andaram de lugar.
      const comecoDoSufixo = novas.length - sufixo
      const deslocamento = antigas.length - novas.length
      // Quantas linhas do miolo têm uma antecessora na mesma posição: essas
      // são tratadas como a mesma linha, editada.
      const pareadas = Math.min(comecoDoSufixo, antigas.length - sufixo)

      const linhas: LinhaRealcada[] = antigas.slice(0, prefixo)
      let estado = prefixo > 0 ? antigas[prefixo - 1].fim : ESTADO_INICIAL

      for (let i = prefixo; i < novas.length; i++) {
        let antiga: LinhaRealcada | undefined
        if (i >= comecoDoSufixo) {
          antiga = antigas[i + deslocamento]
          const estadoAntigo = i + deslocamento > 0 ? antigas[i + deslocamento - 1].fim : ESTADO_INICIAL
          if (estadoAntigo === estado) {
            // Mesmo texto, mesmo estado de entrada: daqui até o fim o
            // resultado é o que já existia.
            for (let j = i; j < novas.length; j++) linhas.push(antigas[j + deslocamento])
            break
          }
        } else if (i < pareadas) {
          antiga = antigas[i]
        }
        const resultado = tokenizar(novas[i], estado, colorir)
        estado = resultado.fim
        // A linha logo abaixo de uma edição costuma ser refeita só porque o
        // estado de entrada mudou, e sair idêntica. Devolvida como o mesmo
        // objeto, ela não é redesenhada.
        if (
          antiga &&
          antiga.texto === novas[i] &&
          antiga.fim === resultado.fim &&
          mesmosTokens(antiga.tokens, resultado.tokens)
        ) {
          linhas.push(antiga)
          continue
        }
        linhas.push({
          id: antiga ? antiga.id : proximoId++,
          texto: novas[i],
          tokens: resultado.tokens,
          fim: resultado.fim,
        })
      }

      anteriores = linhas
      textoAnterior = texto
      coloria = colorir
      return linhas
    },

    agrupar(linhas) {
      if (linhas === agrupadas) return grupos

      const novos: GrupoDeLinhas[] = []
      const mapa = new Map<number, GrupoDeLinhas>()
      let inicio = 0
      for (let i = 1; i <= linhas.length; i++) {
        const fronteira =
          i === linhas.length ||
          linhas[i].id % LINHAS_POR_GRUPO === 0 ||
          i - inicio >= MAXIMO_DO_GRUPO
        if (!fronteira) continue

        // O grupo de antes serve se tem exatamente as mesmas linhas. Conferir
        // é só comparar referências — nada é copiado para os que não mudaram.
        const id = linhas[inicio].id
        const antigo = gruposAnteriores.get(id)
        let igual = antigo !== undefined && antigo.linhas.length === i - inicio
        for (let k = inicio; igual && k < i; k++) {
          igual = antigo?.linhas[k - inicio] === linhas[k]
        }
        const grupo = igual && antigo ? antigo : { id, linhas: linhas.slice(inicio, i) }
        novos.push(grupo)
        mapa.set(id, grupo)
        inicio = i
      }

      gruposAnteriores = mapa
      agrupadas = linhas
      grupos = novos
      return novos
    },
  }
}
