/**
 * Os comandos de edição do editor de código: indentar, desindentar, quebrar a
 * linha mantendo o recuo, fechar pares, comentar.
 *
 * Cada comando é uma função pura — recebe o texto e a seleção, devolve a troca
 * a fazer — e só `aplicarEdicao` toca no campo. A separação existe por dois
 * motivos: a regra de cada comando pode ser testada sem navegador, e toda
 * alteração passa por um único lugar, que é onde se decide como mexer no texto
 * sem estragar o desfazer.
 */

/** Uma troca de texto no campo e a seleção que fica depois dela. */
export interface Edicao {
  /** Começo do trecho substituído, em posições do texto atual. */
  de: number
  /** Fim do trecho substituído, exclusivo. Igual a `de` quando só se insere. */
  ate: number
  /** O que entra no lugar. Vazio com `de === ate`, a edição só move o cursor. */
  texto: string
  /** A seleção depois da troca, em posições do texto novo. */
  selecao: readonly [number, number]
}

/**
 * Um nível de recuo. Dois espaços é o que o editor sempre inseriu e o que os
 * formatadores de JSON e XML da interface produzem.
 */
export const INDENTACAO = '  '

const FECHAMENTO = new Map([
  ['(', ')'],
  ['[', ']'],
  ['{', '}'],
  ['"', '"'],
  ["'", "'"],
  ['`', '`'],
])
const ABERTURA = new Map([
  [')', '('],
  [']', '['],
  ['}', '{'],
])
const ASPAS = '"\'`'

/** Posição em que começa a linha que contém `posicao`. */
export function inicioDaLinha(valor: string, posicao: number): number {
  return posicao <= 0 ? 0 : valor.lastIndexOf('\n', posicao - 1) + 1
}

/** Posição da quebra que encerra a linha de `posicao`, ou o fim do texto. */
export function fimDaLinha(valor: string, posicao: number): number {
  const quebra = valor.indexOf('\n', posicao)
  return quebra === -1 ? valor.length : quebra
}

/**
 * Converte linha e coluna, contadas a partir de 1 como nas mensagens de erro,
 * na posição correspondente do texto. O que passa do fim — da linha ou do
 * texto — fica no fim: um erro apontado para uma linha que já foi apagada não
 * pode levar o cursor para fora do campo.
 */
export function posicaoNoTexto(valor: string, linha: number, coluna = 1): number {
  let inicio = 0
  for (let n = 1; n < linha; n++) {
    const quebra = valor.indexOf('\n', inicio)
    if (quebra === -1) return valor.length
    inicio = quebra + 1
  }
  return Math.min(inicio + Math.max(0, coluna - 1), fimDaLinha(valor, inicio))
}

/** Em que linha (a partir de 0) e em que coluna dela está uma posição do texto. */
export function linhaEColuna(valor: string, posicao: number): { linha: number; coluna: number } {
  let linha = 0
  let inicio = 0
  for (;;) {
    const quebra = valor.indexOf('\n', inicio)
    if (quebra === -1 || quebra >= posicao) return { linha, coluna: posicao - inicio }
    inicio = quebra + 1
    linha++
  }
}

/**
 * As linhas inteiras que uma seleção toca. Quando ela termina logo depois de
 * uma quebra — é o que acontece ao arrastar o mouse até o começo da linha
 * seguinte —, essa última linha fica de fora: nada dela foi selecionado.
 */
function blocoDeLinhas(valor: string, inicio: number, fim: number): { de: number; ate: number } {
  const ultimo = fim > inicio && valor[fim - 1] === '\n' ? fim - 1 : fim
  return { de: inicioDaLinha(valor, inicio), ate: fimDaLinha(valor, ultimo) }
}

/** O que muda numa linha: na `coluna`, saem `remove` caracteres e entra `insere`. */
interface Ajuste {
  coluna: number
  remove: number
  insere: string
}

/**
 * Quanto uma ponta da seleção anda por causa do ajuste feito numa linha.
 *
 * `fixaNoLugar` é para o começo de uma seleção de verdade: o que se insere
 * exatamente onde ela começa entra nela, em vez de empurrá-la. É o que faz Tab
 * sobre linhas inteiras deixá-las inteiras selecionadas — e Shift+Tab, logo
 * depois, devolver exatamente a seleção de antes.
 */
function deslocamento(ponta: number, linhaDe: number, ajuste: Ajuste, fixaNoLugar: boolean): number {
  const coluna = ponta - linhaDe
  if (coluna < ajuste.coluna) return 0
  if (fixaNoLugar && coluna === ajuste.coluna && ajuste.remove === 0) return 0
  // Depois do trecho mexido — nesta linha ou em qualquer linha de baixo — a
  // ponta acompanha o texto que a segue.
  if (coluna >= ajuste.coluna + ajuste.remove) return ajuste.insere.length - ajuste.remove
  // Dentro do que foi removido: vai para onde o trecho estava.
  return ajuste.coluna + ajuste.insere.length - coluna
}

/**
 * Aplica um ajuste a cada linha do bloco selecionado e leva as duas pontas da
 * seleção junto. Devolve null quando nenhuma linha muda.
 */
function editarLinhas(
  valor: string,
  inicio: number,
  fim: number,
  ajustar: (linha: string) => Ajuste | null,
): Edicao | null {
  const { de, ate } = blocoDeLinhas(valor, inicio, fim)
  let linhaDe = de
  let novoInicio = inicio
  let novoFim = fim
  let mudou = false
  const novas = valor
    .slice(de, ate)
    .split('\n')
    .map((linha) => {
      const ajuste = ajustar(linha)
      const comeco = linhaDe
      linhaDe += linha.length + 1
      if (!ajuste) return linha
      mudou = true
      novoInicio += deslocamento(inicio, comeco, ajuste, inicio !== fim)
      novoFim += deslocamento(fim, comeco, ajuste, false)
      return (
        linha.slice(0, ajuste.coluna) + ajuste.insere + linha.slice(ajuste.coluna + ajuste.remove)
      )
    })
  if (!mudou) return null
  return { de, ate, texto: novas.join('\n'), selecao: [novoInicio, novoFim] }
}

/**
 * Tab. Com seleção, recua todas as linhas tocadas sem apagar o texto selecionado.
 * Com o cursor sozinho, insere espaços até a próxima parada de tabulação.
 */
export function indentar(valor: string, inicio: number, fim: number): Edicao | null {
  if (inicio === fim) {
    const coluna = inicio - inicioDaLinha(valor, inicio)
    const espacos = INDENTACAO.length - (coluna % INDENTACAO.length)
    return {
      de: inicio,
      ate: inicio,
      texto: ' '.repeat(espacos),
      selecao: [inicio + espacos, inicio + espacos],
    }
  }
  // Linha vazia fica vazia: recuá-la só deixaria espaço sobrando no fim.
  return editarLinhas(valor, inicio, fim, (linha) =>
    linha === '' ? null : { coluna: 0, remove: 0, insere: INDENTACAO },
  )
}

/**
 * Shift+Tab. Tira um nível de recuo — uma tabulação ou até dois espaços — de
 * cada linha da seleção, ou da linha do cursor. Devolve null quando não há
 * recuo a tirar.
 */
export function desindentar(valor: string, inicio: number, fim: number): Edicao | null {
  return editarLinhas(valor, inicio, fim, (linha) => {
    const remove = linha.startsWith('\t')
      ? 1
      : linha.startsWith(INDENTACAO)
        ? INDENTACAO.length
        : linha.startsWith(' ')
          ? 1
          : 0
    return remove === 0 ? null : { coluna: 0, remove, insere: '' }
  })
}

/**
 * Enter. A linha nova começa com o recuo da atual; depois de uma abertura
 * (`{`, `[`, `(`) ganha um nível a mais, e se o fechamento correspondente vem
 * logo em seguida ele desce para uma linha própria, no recuo original:
 *
 *     {|}   vira   {
 *                    |
 *                  }
 */
export function quebrarLinha(valor: string, inicio: number, fim: number): Edicao {
  const antes = valor.slice(inicioDaLinha(valor, inicio), inicio)
  const recuo = /^[ \t]*/.exec(antes)?.[0] ?? ''
  const anterior = antes.trimEnd().slice(-1)
  // Quem recua com tabulação continua com tabulação.
  const nivel = recuo.includes('\t') ? '\t' : INDENTACAO
  const abre = anterior === '{' || anterior === '[' || anterior === '('

  let texto = `\n${recuo}${abre ? nivel : ''}`
  const cursor = inicio + texto.length
  if (abre && valor[fim] === FECHAMENTO.get(anterior)) texto += `\n${recuo}`
  return { de: inicio, ate: fim, texto, selecao: [cursor, cursor] }
}

/**
 * Diz se, na linha do cursor, há mais aberturas do que fechamentos de um par.
 * É a pista de que o fechamento digitado é um que estava faltando, e não o que
 * o editor já tinha posto.
 */
function faltaFechar(valor: string, posicao: number, abre: string, fecha: string): boolean {
  let saldo = 0
  for (let i = inicioDaLinha(valor, posicao); i < valor.length && valor[i] !== '\n'; i++) {
    if (valor[i] === abre) saldo++
    else if (valor[i] === fecha) saldo--
  }
  return saldo > 0
}

/** Diz se uma tecla abre ou fecha um dos pares que `digitarPar` trata. */
export function participaDePar(tecla: string): boolean {
  return FECHAMENTO.has(tecla) || ABERTURA.has(tecla)
}

/**
 * O que fazer quando se digita um caractere que participa de um par —
 * parênteses, colchetes, chaves e as três aspas. Devolve null quando a tecla
 * deve seguir o caminho normal.
 *
 * - Com texto selecionado, a abertura o envolve em vez de substituí-lo.
 * - Diante do fechamento que já está ali, o cursor só passa por cima dele.
 * - Uma abertura ganha o fechamento quando o que vem depois é espaço, fim de
 *   linha ou outro fechamento; diante de um nome, não, porque ali quem digita
 *   `(` está abrindo algo que já existe.
 *
 * `emTexto` avisa que o cursor está dentro de uma string ou de um comentário:
 * ali uma aspa é quase sempre um apóstrofo, e um parêntese é só um caractere.
 */
export function digitarPar(
  valor: string,
  inicio: number,
  fim: number,
  tecla: string,
  emTexto = false,
): Edicao | null {
  const fecha = FECHAMENTO.get(tecla)
  const aspa = ASPAS.includes(tecla)

  if (inicio !== fim) {
    if (!fecha) return null
    return {
      de: inicio,
      ate: fim,
      texto: tecla + valor.slice(inicio, fim) + fecha,
      // O miolo continua selecionado: digitar outra abertura o envolve de novo.
      selecao: [inicio + 1, fim + 1],
    }
  }

  const proximo = valor[inicio] ?? ''
  const abre = ABERTURA.get(tecla)
  if (proximo === tecla && (aspa || (abre && !faltaFechar(valor, inicio, abre, tecla)))) {
    return { de: inicio, ate: inicio, texto: '', selecao: [inicio + 1, inicio + 1] }
  }

  if (!fecha || emTexto) return null
  if (aspa) {
    const anterior = valor[inicio - 1] ?? ''
    // Depois de uma letra é apóstrofo; depois de uma barra invertida é escape;
    // depois da mesma aspa é a terceira de um `"""`.
    if (anterior === tecla || /[\p{L}\p{N}_$\\]/u.test(anterior)) return null
  }
  if (proximo !== '' && !/[\s)\]},;:]/.test(proximo)) return null
  return { de: inicio, ate: inicio, texto: tecla + fecha, selecao: [inicio + 1, inicio + 1] }
}

/**
 * Backspace entre os dois lados de um par vazio (`(|)`, `"|"`) apaga os dois:
 * é o desfazer natural de uma abertura que ganhou fechamento sozinha.
 */
export function apagarPar(valor: string, inicio: number, fim: number): Edicao | null {
  if (inicio !== fim || inicio === 0) return null
  if (FECHAMENTO.get(valor[inicio - 1]) !== valor[inicio]) return null
  return { de: inicio - 1, ate: inicio + 1, texto: '', selecao: [inicio - 1, inicio - 1] }
}

/**
 * Comenta ou descomenta as linhas da seleção com um marcador de linha (`//`,
 * `#`). Se todas as linhas com texto já estão comentadas, descomenta; senão,
 * comenta todas, com o marcador alinhado no menor recuo do bloco — para o
 * código continuar com a mesma forma quando o comentário sair.
 */
export function alternarComentario(
  valor: string,
  inicio: number,
  fim: number,
  marcador: string,
): Edicao | null {
  const { de, ate } = blocoDeLinhas(valor, inicio, fim)
  const comTexto = valor
    .slice(de, ate)
    .split('\n')
    .filter((linha) => linha.trim() !== '')
  const recuoDe = (linha: string) => linha.length - linha.trimStart().length

  if (comTexto.length > 0 && comTexto.every((linha) => linha.trimStart().startsWith(marcador))) {
    return editarLinhas(valor, inicio, fim, (linha) => {
      if (linha.trim() === '') return null
      const coluna = recuoDe(linha)
      // O espaço depois do marcador sai junto, se houver: foi posto com ele.
      const espaco = linha[coluna + marcador.length] === ' ' ? 1 : 0
      return { coluna, remove: marcador.length + espaco, insere: '' }
    })
  }

  const coluna = comTexto.length > 0 ? Math.min(...comTexto.map(recuoDe)) : 0
  return editarLinhas(valor, inicio, fim, (linha) =>
    // Linhas em branco no meio do bloco ficam como estão; sozinha, a linha em
    // branco recebe o marcador, que é como se começa um comentário.
    linha.trim() === '' && comTexto.length > 0 ? null : { coluna, remove: 0, insere: `${marcador} ` },
  )
}

/**
 * O que `aplicarEdicao` usa de um `<textarea>`. Declarado aqui, e não como
 * `HTMLTextAreaElement`, para o módulo não depender do DOM e poder ser
 * exercitado fora do navegador.
 */
export interface CampoDeTexto {
  focus(): void
  setSelectionRange(inicio: number, fim: number): void
  setRangeText(texto: string, inicio: number, fim: number, modo: 'end'): void
  dispatchEvent(evento: Event): boolean
}

/**
 * Limite de quebras de linha para aplicar via `execCommand('insertText')`.
 * O `insertText` do Chrome escala mal com muitas quebras e trava em scripts
 * grandes; acima do teto usamos `setRangeText` (instantâneo, sem desfazer).
 */
export const MAX_QUEBRAS_PELO_DESFAZER = 400

/** Quantas quebras de linha há no texto, parando de contar ao passar de `teto`. */
function quebrasAte(texto: string, teto: number): number {
  let quantas = 0
  for (let i = texto.indexOf('\n'); i !== -1 && quantas <= teto; i = texto.indexOf('\n', i + 1)) {
    quantas++
  }
  return quantas
}

/** Pede a troca ao navegador como se fosse digitação; false se ele não atende. */
function trocarComoDigitacao(texto: string): boolean {
  if (typeof document === 'undefined' || typeof document.execCommand !== 'function') return false
  if (quebrasAte(texto, MAX_QUEBRAS_PELO_DESFAZER) > MAX_QUEBRAS_PELO_DESFAZER) return false
  try {
    return texto === ''
      ? document.execCommand('delete')
      : document.execCommand('insertText', false, texto)
  } catch {
    return false
  }
}

/**
 * Aplica a edição via `document.execCommand('insertText')` para preservar a
 * pilha de Ctrl+Z e disparar o evento `input` nativo no React. Cai para
 * `setRangeText` + `input` manual se indisponível ou acima de MAX_QUEBRAS_PELO_DESFAZER.
 */
export function aplicarEdicao(campo: CampoDeTexto, edicao: Edicao): void {
  if (edicao.de !== edicao.ate || edicao.texto !== '') {
    campo.focus()
    campo.setSelectionRange(edicao.de, edicao.ate)
    if (!trocarComoDigitacao(edicao.texto)) {
      campo.setRangeText(edicao.texto, edicao.de, edicao.ate, 'end')
      campo.dispatchEvent(new Event('input', { bubbles: true }))
    }
  }
  campo.setSelectionRange(edicao.selecao[0], edicao.selecao[1])
}
