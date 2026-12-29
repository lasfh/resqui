import {
  emitir,
  type EstadoDeLinha,
  type LinhaTokenizada,
  type Token,
} from './highlight-base.ts'

/*
 * Os estados em que uma linha de XML ou HTML pode começar:
 *
 *   ''                texto entre elementos
 *   'c'               dentro de um comentário `<!-- -->`
 *   'd'               dentro de um bloco `<![CDATA[ ]]>`
 *   't' aspa nome     dentro de uma tag, depois do nome. `aspa` é a que abriu o
 *                     valor de atributo ainda em aberto ('-' quando não há), e
 *                     `nome` é 'script' ou 'style' quando a tag é a de abertura
 *                     de um desses elementos (vazio nas outras)
 *   'r' nome          dentro do conteúdo de um <script> ou <style>
 */

/** Onde acaba o conteúdo cru de cada elemento que não contém marcação. */
const FIM_DO_TEXTO_CRU = new Map([
  ['script', /<\/script/gi],
  ['style', /<\/style/gi],
])

const INICIO_DE_NOME = /[\p{L}_:]/u

function ehEspaco(c: string): boolean {
  return c === ' ' || c === '\t' || c === '\r' || c === '\f'
}

/**
 * Tokeniza uma linha de XML ou HTML, a partir do estado em que a anterior
 * terminou. As duas linguagens dividem o tokenizador porque, para colorir, a
 * diferença entre elas é pequena: o HTML só acrescenta os elementos de texto
 * cru.
 */
export function tokenizarLinhaXml(linha: string, estado: EstadoDeLinha): LinhaTokenizada {
  const tokens: Token[] = []
  const n = linha.length
  let i = 0
  let modo = estado

  while (i < n) {
    if (modo === 'c') {
      const fim = linha.indexOf('-->', i)
      const ate = fim === -1 ? n : fim + 3
      emitir(tokens, linha.slice(i, ate), 'comment')
      if (fim !== -1) modo = ''
      i = ate
      continue
    }

    if (modo === 'd') {
      const fim = linha.indexOf(']]>', i)
      emitir(tokens, linha.slice(i, fim === -1 ? n : fim), 'plain')
      if (fim === -1) break
      emitir(tokens, ']]>', 'punctuation')
      modo = ''
      i = fim + 3
      continue
    }

    if (modo[0] === 'r') {
      // O conteúdo de <script> e <style> não é marcação: um `a < b` ali dentro
      // abriria uma tag que nunca fecha. Vai sem cor até a tag de fechamento.
      const procura = FIM_DO_TEXTO_CRU.get(modo.slice(1))
      if (!procura) {
        modo = ''
        continue
      }
      procura.lastIndex = i
      const fim = procura.exec(linha)?.index ?? -1
      emitir(tokens, linha.slice(i, fim === -1 ? n : fim), 'plain')
      if (fim === -1) break
      modo = ''
      i = fim
      continue
    }

    if (modo[0] === 't') {
      const aspa = modo[1] === '-' ? '' : modo[1]
      const cru = modo.slice(2)

      if (aspa) {
        // Valor de atributo: vai até a mesma aspa, mesmo que em outra linha.
        // Aqui não há escape com barra invertida — isso é de JSON e JavaScript.
        const fim = linha.indexOf(aspa, i)
        const ate = fim === -1 ? n : fim + 1
        emitir(tokens, linha.slice(i, ate), 'string')
        if (fim !== -1) modo = `t-${cru}`
        i = ate
        continue
      }

      const c = linha[i]
      if (c === '>') {
        emitir(tokens, '>', 'punctuation')
        // `<script/>` não tem conteúdo; `<script>` tem, e é texto cru.
        modo = cru && linha[i - 1] !== '/' ? `r${cru}` : ''
        i++
        continue
      }
      if (ehEspaco(c)) {
        let j = i + 1
        while (j < n && ehEspaco(linha[j])) j++
        emitir(tokens, linha.slice(i, j), 'plain')
        i = j
        continue
      }
      if (c === '"' || c === "'") {
        emitir(tokens, c, 'string')
        modo = `t${c}${cru}`
        i++
        continue
      }
      if (c === '=' || c === '/' || c === '?') {
        emitir(tokens, c, 'punctuation')
        i++
        continue
      }
      let j = i + 1
      while (j < n && !ehEspaco(linha[j]) && !'=>/"\''.includes(linha[j])) j++
      emitir(tokens, linha.slice(i, j), 'attr')
      i = j
      continue
    }

    // Texto entre elementos vai inteiro, até a próxima tag.
    if (linha[i] !== '<') {
      const proximo = linha.indexOf('<', i)
      const ate = proximo === -1 ? n : proximo
      emitir(tokens, linha.slice(i, ate), 'plain')
      i = ate
      continue
    }

    if (linha.startsWith('<!--', i)) {
      emitir(tokens, '<!--', 'comment')
      modo = 'c'
      i += 4
      continue
    }
    if (linha.startsWith('<![CDATA[', i)) {
      emitir(tokens, '<![CDATA[', 'punctuation')
      modo = 'd'
      i += 9
      continue
    }

    // Abertura da tag: '<', '</', '<?' ou '<!'.
    const segundo = linha[i + 1]
    const abertura = segundo === '/' || segundo === '?' || segundo === '!' ? 2 : 1
    // Um '<' que não abre nada — o de `a < b` num texto, ou o que acabou de
    // ser digitado — é só um caractere. Tratá-lo como tag pintaria de atributo
    // tudo o que vem depois, até o próximo '>'.
    if (!INICIO_DE_NOME.test(linha[i + abertura] ?? '')) {
      emitir(tokens, '<', 'plain')
      i++
      continue
    }
    emitir(tokens, linha.slice(i, i + abertura), 'punctuation')
    i += abertura

    let j = i
    while (j < n && !ehEspaco(linha[j]) && linha[j] !== '>' && linha[j] !== '/') j++
    const nome = linha.slice(i, j)
    emitir(tokens, nome, 'tag')
    i = j

    const minusculo = nome.toLowerCase()
    const cru = abertura === 1 && FIM_DO_TEXTO_CRU.has(minusculo) ? minusculo : ''
    modo = `t-${cru}`
  }

  return { tokens, fim: modo }
}
