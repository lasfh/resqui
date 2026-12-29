import assert from 'node:assert/strict'
import { test } from 'node:test'
import './tsx.ts'

const c = await import('../../src/components/code-editor-comandos.tsx')

type Edicao = NonNullable<ReturnType<typeof c.indentar>>

/**
 * Aplica uma edição a um texto como o campo faria e devolve o texto novo com a
 * seleção marcada por colchetes angulares — `«` no começo, `»` no fim, ou um
 * `|` quando ela é só o cursor. Conferir assim é bem mais legível que posições.
 */
function aplicada(valor: string, edicao: Edicao | null): string | null {
  if (!edicao) return null
  const texto = valor.slice(0, edicao.de) + edicao.texto + valor.slice(edicao.ate)
  const [de, ate] = edicao.selecao
  if (de === ate) return `${texto.slice(0, de)}|${texto.slice(de)}`
  return `${texto.slice(0, de)}«${texto.slice(de, ate)}»${texto.slice(ate)}`
}

/** Lê um texto com a seleção marcada (o mesmo formato de `aplicada`). */
function marcado(texto: string): { valor: string; inicio: number; fim: number } {
  const cursor = texto.indexOf('|')
  if (cursor !== -1) return { valor: texto.replace('|', ''), inicio: cursor, fim: cursor }
  const de = texto.indexOf('«')
  const ate = texto.indexOf('»') - 1
  return { valor: texto.replace('«', '').replace('»', ''), inicio: de, fim: ate }
}

function rodar(
  comando: (valor: string, inicio: number, fim: number) => Edicao | null,
  texto: string,
): string | null {
  const { valor, inicio, fim } = marcado(texto)
  return aplicada(valor, comando(valor, inicio, fim))
}

test('indentar: Tab com seleção recua as linhas e não apaga nada', () => {
  const casos: [string, string][] = [
    // O defeito antigo: a seleção era trocada por dois espaços.
    // Linhas inteiras selecionadas continuam inteiras selecionadas.
    ['«a\n  b»\nc', '«  a\n    b»\nc'],
    ['x«a\nb»', '  x«a\n  b»'],
    // Linha vazia no meio continua vazia.
    ['«a\n\nb»', '«  a\n\n  b»'],
    // A seleção que termina no começo da linha seguinte não a leva junto.
    ['«a\n»b', '«  a\n»b'],
  ]
  for (const [antes, depois] of casos) assert.equal(rodar(c.indentar, antes), depois, antes)
})

test('indentar e desindentar: Tab seguido de Shift+Tab volta ao ponto de partida', () => {
  // Só com seleção ou com o cursor no recuo: no meio do texto o Tab insere
  // espaço ali, e o Shift+Tab tira do começo da linha — como nos outros editores.
  for (const inicial of ['«a\n  b»\nc', '  x«a\n\tb»', '«a»', '|a']) {
    const recuado = rodar(c.indentar, inicial)
    assert.ok(recuado)
    assert.equal(rodar(c.desindentar, recuado), inicial, inicial)
  }
})

test('indentar: Tab sem seleção vai até a próxima parada', () => {
  assert.equal(rodar(c.indentar, '|a'), '  |a')
  assert.equal(rodar(c.indentar, 'a|b'), 'a |b')
  assert.equal(rodar(c.indentar, 'x\n   |'), 'x\n    |')
})

test('desindentar: Shift+Tab tira um nível de cada linha', () => {
  const casos: [string, string | null][] = [
    ['  «a\n\tb\n c\nd»', '«a\nb\nc\nd»'],
    ['    a|', '  a|'],
    ['  |a', '|a'],
    // Cursor dentro do recuo que sai: vai para onde o recuo estava.
    [' | a', '|a'],
    // Nada a tirar: o comando não faz nada (e o Tab continua sendo do editor).
    ['a|', null],
  ]
  for (const [antes, depois] of casos) assert.equal(rodar(c.desindentar, antes), depois, antes)
})

test('quebrarLinha: Enter mantém o recuo e abre bloco entre pares', () => {
  const casos: [string, string][] = [
    ['  a|', '  a\n  |'],
    ['\ta|', '\ta\n\t|'],
    ['  if (x) {|}', '  if (x) {\n    |\n  }'],
    ['f(|)', 'f(\n  |\n)'],
    ['[|', '[\n  |'],
    // A seleção é substituída pela quebra.
    ['  a«bc»d', '  a\n  |d'],
    ['|', '\n|'],
  ]
  for (const [antes, depois] of casos) assert.equal(rodar(c.quebrarLinha, antes), depois, antes)
})

test('digitarPar: fecha, envolve, pula e respeita apóstrofo', () => {
  const casos: [string, string, boolean, string | null][] = [
    ['f|', '(', false, 'f(|)'],
    ['«x»', '[', false, '[«x»]'],
    ['«x»', '"', false, '"«x»"'],
    ['(|)', ')', false, '()|'],
    ['"|"', '"', false, '""|'],
    // Falta um `)` nesta linha: o digitado é ele, e não um pulo.
    ['((|)', ')', false, null],
    // Diante de um nome, quem digita `(` está abrindo algo que já existe.
    ['|abc', '(', false, null],
    ['|)', '(', false, '(|))'],
    // Depois de letra a aspa é apóstrofo; depois de barra, escape.
    ['don|', "'", false, null],
    ['\\|', '"', false, null],
    // A terceira aspa de um `"""` não ganha par.
    ['""|', '"', false, null],
    // Dentro de string ou comentário não se fecha nada.
    ['"a |"', '(', true, null],
    ['x', 'a', false, null],
  ]
  for (const [antes, tecla, emTexto, depois] of casos) {
    const { valor, inicio, fim } = marcado(antes)
    assert.equal(aplicada(valor, c.digitarPar(valor, inicio, fim, tecla, emTexto)), depois, `${antes} + ${tecla}`)
  }
  assert.equal(c.participaDePar('('), true)
  assert.equal(c.participaDePar('}'), true)
  assert.equal(c.participaDePar('a'), false)
})

test('apagarPar: Backspace entre um par vazio apaga os dois', () => {
  assert.equal(rodar(c.apagarPar, '(|)'), '|')
  assert.equal(rodar(c.apagarPar, '`|`'), '|')
  assert.equal(rodar(c.apagarPar, '(|a)'), null)
  assert.equal(rodar(c.apagarPar, '|()'), null)
  assert.equal(rodar(c.apagarPar, '«()»'), null)
})

test('alternarComentario: comenta no menor recuo e descomenta de volta', () => {
  const comentar = (v: string, i: number, f: number) => c.alternarComentario(v, i, f, '//')
  assert.equal(rodar(comentar, '«  a\n    b»'), '«  // a\n  //   b»')
  assert.equal(rodar(comentar, '«  // a\n  //   b»'), '«  a\n    b»')
  // Bloco misto: comenta tudo.
  assert.equal(rodar(comentar, '«// a\nb»'), '«// // a\n// b»')
  // Linha em branco no meio fica como está.
  assert.equal(rodar(comentar, '«a\n\nb»'), '«// a\n\n// b»')
  assert.equal(rodar(comentar, '«// a\n\n// b»'), '«a\n\nb»')
  // Sozinha, a linha em branco recebe o marcador.
  assert.equal(rodar(comentar, '|'), '// |')
  const hash = (v: string, i: number, f: number) => c.alternarComentario(v, i, f, '#')
  assert.equal(rodar(hash, 'qu|ery'), '# qu|ery')
})

test('posicaoNoTexto e linhaEColuna convertem nos dois sentidos', () => {
  const texto = 'ab\ncd\n\nef'
  assert.equal(c.posicaoNoTexto(texto, 1), 0)
  assert.equal(c.posicaoNoTexto(texto, 2, 2), 4)
  // Coluna além do fim da linha fica no fim dela; linha além do fim, no fim do texto.
  assert.equal(c.posicaoNoTexto(texto, 2, 99), 5)
  assert.equal(c.posicaoNoTexto(texto, 99, 1), texto.length)
  assert.equal(c.posicaoNoTexto(texto, 4, 0), 7)
  assert.deepEqual(c.linhaEColuna(texto, 4), { linha: 1, coluna: 1 })
  assert.deepEqual(c.linhaEColuna(texto, 6), { linha: 2, coluna: 0 })
  assert.deepEqual(c.linhaEColuna(texto, 0), { linha: 0, coluna: 0 })
  assert.equal(c.inicioDaLinha(texto, 5), 3)
  assert.equal(c.fimDaLinha(texto, 3), 5)
})

test('aplicarEdicao: sem execCommand, troca com setRangeText e avisa com input', () => {
  // Fora do navegador não há `document`: é o caminho de reserva.
  const chamadas: string[] = []
  let valor = 'a\nb'
  const campo = {
    focus: () => chamadas.push('focus'),
    setSelectionRange: (de: number, ate: number) => chamadas.push(`selecao ${de}-${ate}`),
    setRangeText: (texto: string, de: number, ate: number) => {
      valor = valor.slice(0, de) + texto + valor.slice(ate)
      chamadas.push(`troca ${de}-${ate}`)
    },
    dispatchEvent: (evento: Event) => {
      chamadas.push(`evento ${evento.type} ${evento.bubbles}`)
      return true
    },
  }
  const edicao = c.indentar(valor, 0, 3)
  assert.ok(edicao)
  c.aplicarEdicao(campo, edicao)
  assert.equal(valor, '  a\n  b')
  assert.deepEqual(chamadas, ['focus', 'selecao 0-3', 'troca 0-3', 'evento input true', 'selecao 0-7'])

  // Edição que só move o cursor não toca no texto.
  chamadas.length = 0
  c.aplicarEdicao(campo, { de: 1, ate: 1, texto: '', selecao: [2, 2] })
  assert.deepEqual(chamadas, ['selecao 2-2'])
})

test('aplicarEdicao: execCommand para o desfazer, e setRangeText acima do teto de linhas', () => {
  // Um `document` falso que só registra o pedido: o que se confere é o
  // caminho escolhido, que no navegador decide se o Ctrl+Z desfaz o passo.
  const pedidos: string[] = []
  const global = globalThis as { document?: unknown }
  const antes = global.document
  global.document = {
    execCommand: (comando: string, _ui: boolean, texto?: string) => {
      pedidos.push(`${comando} ${texto?.split('\n').length ?? 0}`)
      return true
    },
  }
  try {
    const trocas: number[] = []
    const campo = {
      focus: () => {},
      setSelectionRange: () => {},
      setRangeText: (texto: string) => trocas.push(texto.split('\n').length),
      dispatchEvent: () => true,
    }
    const pequeno = Array.from({ length: c.MAX_QUEBRAS_PELO_DESFAZER }, () => 'x').join('\n')
    c.aplicarEdicao(campo, { de: 0, ate: 0, texto: pequeno, selecao: [0, 0] })
    assert.deepEqual(pedidos, [`insertText ${c.MAX_QUEBRAS_PELO_DESFAZER}`])
    assert.deepEqual(trocas, [])

    // Uma quebra a mais e o texto vai inteiro por setRangeText, sem passar
    // pelo execCommand, que travaria a aba num Ctrl+A seguido de Tab.
    const grande = `${pequeno}\nx\ny`
    c.aplicarEdicao(campo, { de: 0, ate: 0, texto: grande, selecao: [0, 0] })
    assert.equal(pedidos.length, 1)
    assert.deepEqual(trocas, [c.MAX_QUEBRAS_PELO_DESFAZER + 2])

    // Apagar vai pelo comando de apagar, que também entra no desfazer.
    c.aplicarEdicao(campo, { de: 0, ate: 3, texto: '', selecao: [0, 0] })
    assert.deepEqual(pedidos.at(-1), 'delete 0')
  } finally {
    global.document = antes
  }
})
