// Casos difíceis dos tokenizadores de scripts Postman e GraphQL.
// `porLinha` confere que a soma dos tokens é sempre a linha.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { highlight } from '../../src/lib/highlight.ts'
import { criarRealcador } from '../../src/lib/highlight-linhas.ts'
import { doTipo, porLinha } from './apoio.ts'

test('javascript: regex e divisão nos lugares que enganam', () => {
  const casos: [string, string[]][] = [
    ['ok ? /sim/ : /nao/', ['/sim/', '/nao/']],
    ['!/re/.test(s)', ['/re/']],
    ['typeof /x/', ['/x/']],
    ['x = /\\/\\//g', ['/\\/\\//g']],
    ['x = /[/"]+/', ['/[/"]+/']],
    ['s.replace(/\'/g, "")', ["/'/g"]],
    // Propriedade com nome de palavra-chave é um valor: a barra divide.
    ['obj.return / 2 / 3', []],
    ['ação / 2 / 3', []],
    ['x /= 2', []],
    ['f(a) / 2', []],
    ['`${a}` / 2 / 3', []],
  ]
  for (const [texto, esperado] of casos) {
    assert.deepEqual(doTipo(texto, 'javascript', 'regex'), esperado, texto)
  }
})

test('javascript: comentário que não fecha segue nas linhas de baixo até o */', () => {
  const { linhas, fim } = porLinha('a /* abre\n"nada aqui" é comentário\n  fecha */ b = "s"', 'javascript')
  assert.deepEqual(linhas[1], [['"nada aqui" é comentário', 'comment']])
  assert.deepEqual(
    linhas[2].filter(([, t]) => t !== 'plain'),
    [
      ['  fecha */', 'comment'],
      ['"s"', 'string'],
    ],
  )
  assert.equal(fim.startsWith('c'), false)

  // Sem fechamento até o fim, o estado continua de comentário.
  assert.equal(porLinha('/* nunca fecha\nx', 'javascript').fim[0], 'c')
})

test('javascript: delimitadores dentro de string e comentário não contam', () => {
  assert.deepEqual(doTipo('const u = "http://x/*y*/"; z', 'javascript', 'comment'), [])
  assert.deepEqual(doTipo("const s = '${nao}'", 'javascript', 'punctuation'), [])
  assert.deepEqual(doTipo('// `template` /re/ "s"\nx', 'javascript', 'string'), [])
  assert.deepEqual(doTipo('/* ` */ y = 1', 'javascript', 'string'), [])
})

test('javascript: string que não fecha estraga só a própria linha', () => {
  const { linhas, fim } = porLinha('a = "abre e não fecha\nb = 1', 'javascript')
  assert.deepEqual(linhas[0].at(-1), ['"abre e não fecha', 'string'])
  assert.deepEqual(linhas[1].filter(([, t]) => t === 'number'), [['1', 'number']])
  assert.equal(fim === '' || fim[0] === 'k', true)
})

test('javascript: template em três níveis, com chave de objeto e texto com chave', () => {
  const texto = 'x = `1 ${`2 ${`3 ${ {a: 1}.a } }`} }`} }` + 1'
  const { linhas, fim } = porLinha(texto, 'javascript')
  // Tudo fecha na mesma linha: termina em código, sem template aberto.
  assert.equal(fim === '' || /^k[ovp]$/.test(fim), true, `estado final ${fim}`)
  assert.deepEqual(linhas[0].at(-1), ['1', 'number'])
  // O `}` solto no texto do template não é pontuação nem fecha nada.
  assert.ok(linhas[0].some(([t, tipo]) => tipo === 'string' && t.includes(' }')))
})

test('javascript: template aberto atravessa linhas vazias e com chaves', () => {
  const { linhas, fim } = porLinha('t = `a\n\n{ não é código }\n${ b }\n`; c', 'javascript')
  assert.deepEqual(linhas[2], [['{ não é código }', 'string']])
  assert.deepEqual(linhas[1], [])
  assert.deepEqual(linhas[4].filter(([, t]) => t === 'string'), [['`', 'string']])
  assert.equal(fim === '' || fim[0] === 'k', true)
})

test('javascript: emoji e texto fora do ASCII não quebram a linha', () => {
  for (const texto of ['x = "😀" / 2', 'const 名前 = 1 // 😀', '😀😀 / /re/', '`${"😀"}`']) {
    porLinha(texto, 'javascript')
  }
  assert.deepEqual(doTipo('x = "😀" + y', 'javascript', 'string'), ['"😀"'])
})

test('graphql: chaves dentro de string de bloco não mudam o nível', () => {
  const texto = 'query {\n  a(d: """\n  { { {\n  """) { b }\n}\nquery Outra { c }'
  // A segunda operação, no nível zero, abre com palavra-chave: o nível voltou
  // a zero apesar das chaves dentro do bloco.
  assert.deepEqual(doTipo(texto, 'graphql', 'keyword'), ['query', 'query'])
  assert.deepEqual(porLinha(texto, 'graphql').linhas[2], [['  { { {', 'string']])
})

test('graphql: bloco vazio, bloco que não fecha e aspas soltas', () => {
  assert.deepEqual(doTipo('a(d: """""") { b }', 'graphql', 'string'), ['""""""'])
  const aberto = porLinha('"""\nnunca fecha { query }', 'graphql')
  assert.equal(aberto.fim.includes('b'), true)
  assert.deepEqual(aberto.linhas[1], [['nunca fecha { query }', 'string']])
  // String simples que não fecha não passa da linha.
  const simples = porLinha('a(s: "sem fim\nquery', 'graphql')
  assert.equal(simples.fim.includes('b'), false)
})

test('graphql: fragmento e espalhamento dentro da seleção', () => {
  const texto = 'query { ...F ... on Usuario { nome } }\nfragment F on Usuario { id }'
  assert.deepEqual(doTipo(texto, 'graphql', 'keyword'), ['query', 'on', 'fragment', 'on'])
})

test('highlight e realçador incremental concordam em texto com template de várias linhas', () => {
  const texto = 'const a = `x\n${ {b: `y\n}`} }\nz` / 2 / 3\n/* c\n*/ d = /re/g'
  const realcador = criarRealcador('javascript')
  const porLinhas = realcador
    .atualizar(texto)
    .map((l) => l.tokens.map((t) => `${t.type}:${t.text}`).join('|'))
  const inteiro = porLinha(texto, 'javascript').linhas.map((l) =>
    l.map(([t, tipo]) => `${tipo}:${t}`).join('|'),
  )
  assert.deepEqual(porLinhas, inteiro)
  assert.equal(
    highlight(texto, 'javascript')
      .map((t) => t.text)
      .join(''),
    texto,
  )
})
