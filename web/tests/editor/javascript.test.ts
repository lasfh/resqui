import assert from 'node:assert/strict'
import { test } from 'node:test'
import { tokenizarLinhaJavaScript } from '../../src/lib/highlight-javascript.ts'
import { aleatorio, doTipo, linha, porLinha, SCRIPT_POSTMAN } from './apoio.ts'

/**
 * Diz se um estado de fim de linha é o de código comum — nada aberto. O estado
 * é opaco para quem não é o tokenizador; o que se confere aqui é só que ele
 * começa pelo modo "código" e não carrega pilha de template.
 */
const emCodigo = (estado: string) => /^(k[ovp])?$/.test(estado)

test('javascript: linha típica de um teste do Postman', () => {
  assert.deepEqual(linha('pm.test("status 200", function () {', 'javascript'), [
    ['pm', 'builtin'],
    ['.', 'punctuation'],
    ['test', 'plain'],
    ['(', 'punctuation'],
    ['"status 200"', 'string'],
    [',', 'punctuation'],
    [' ', 'plain'],
    ['function', 'keyword'],
    [' ', 'plain'],
    ['()', 'punctuation'],
    [' ', 'plain'],
    ['{', 'punctuation'],
  ])
})

test('javascript: pm e postman em destaque só como nome solto', () => {
  const casos: [string, string[]][] = [
    ['pm.environment.set("a", 1)', ['pm']],
    ['postman.setNextRequest(null)', ['postman']],
    // Depois de um ponto é propriedade: `resposta.pm` não é o objeto do Postman.
    ['resposta.pm.x', []],
    ['const pmx = 1', []],
  ]
  for (const [texto, esperado] of casos) {
    assert.deepEqual(doTipo(texto, 'javascript', 'builtin'), esperado, texto)
  }
})

test('javascript: regex literal não vira string', () => {
  // O defeito antigo: a aspa dentro da regex abria uma string até o fim do arquivo.
  const { linhas } = porLinha('const re = /"/g\nconst x = "texto"', 'javascript')
  assert.deepEqual(
    linhas[0].filter(([, t]) => t === 'regex' || t === 'string'),
    [['/"/g', 'regex']],
  )
  assert.deepEqual(
    linhas[1].filter(([, t]) => t === 'string'),
    [['"texto"', 'string']],
  )
})

test('javascript: barra é regex depois de operador e divisão depois de valor', () => {
  const casos: [string, string[]][] = [
    ['x = /a\\/b/i', ['/a\\/b/i']],
    ['f(/[/]/, 2)', ['/[/]/']],
    ['return /^\\d+$/.test(v)', ['/^\\d+$/']],
    ['if (ok) { } /re/.test(s)', ['/re/']],
    ['total / 2 / 3', []],
    ['a[0] / b', []],
    ['this.x / y', []],
    ['i++ / 2', []],
    // Sem barra de fechamento na linha, não era regex.
    ['x = / 2', []],
  ]
  for (const [texto, esperado] of casos) {
    assert.deepEqual(doTipo(texto, 'javascript', 'regex'), esperado, texto)
  }
})

test('javascript: o operando da linha de cima decide a barra da linha de baixo', () => {
  assert.deepEqual(doTipo('const r =\n  /x/g', 'javascript', 'regex'), ['/x/g'])
  assert.deepEqual(doTipo('const r = total\n  / 2 / 3', 'javascript', 'regex'), [])
})

test('javascript: template literal com expressões aninhadas', () => {
  const { linhas, fim } = porLinha('const s = `a ${b + `c ${d}`} e`;', 'javascript')
  assert.ok(emCodigo(fim), 'o template fechou: a linha seguinte começa em código')
  // Trechos vizinhos da mesma cor saem fundidos num só (`emitir`).
  assert.deepEqual(linhas[0].slice(2), [
    ['`a ', 'string'],
    ['${', 'punctuation'],
    ['b + ', 'plain'],
    ['`c ', 'string'],
    ['${', 'punctuation'],
    ['d', 'plain'],
    ['}', 'punctuation'],
    ['`', 'string'],
    ['}', 'punctuation'],
    [' e`', 'string'],
    [';', 'punctuation'],
  ])
})

test('javascript: chave de objeto dentro de ${} não encerra a expressão', () => {
  const pedacos = doTipo('`x ${ {a: 1}.a } y`', 'javascript', 'string')
  assert.deepEqual(pedacos, ['`x ', ' y`'])
})

test('javascript: template atravessa linhas, com expressão aberta no meio', () => {
  const { linhas, fim } = porLinha('const s = `um\ndois ${\n  valor\n} três`\nconst depois = 1', 'javascript')
  assert.ok(emCodigo(fim))
  assert.deepEqual(linhas[1], [
    ['dois ', 'string'],
    ['${', 'punctuation'],
  ])
  assert.deepEqual(linhas[2], [['  valor', 'plain']])
  assert.deepEqual(linhas[3], [
    ['}', 'punctuation'],
    [' três`', 'string'],
  ])
  assert.equal(linhas[4][0][1], 'keyword')
})

test('javascript: comentários de linha e de bloco', () => {
  const { linhas } = porLinha('a = 1 // fim / "x"\n/* começa\nmeio "aspas"\nfim */ b = 2', 'javascript')
  assert.deepEqual(linhas[0].at(-1), ['// fim / "x"', 'comment'])
  assert.deepEqual(linhas[1], [['/* começa', 'comment']])
  assert.deepEqual(linhas[2], [['meio "aspas"', 'comment']])
  assert.deepEqual(linhas[3], [
    ['fim */', 'comment'],
    [' b = ', 'plain'],
    ['2', 'number'],
  ])
})

test('javascript: números em todas as formas', () => {
  const texto = 'x = [0x1F, 0b1010, 0o17, 1_000, 3.14, .5, 1e-3, 2E+10, 10n]'
  assert.deepEqual(doTipo(texto, 'javascript', 'number'), [
    '0x1F', '0b1010', '0o17', '1_000', '3.14', '.5', '1e-3', '2E+10', '10n',
  ])
  // Um nome com algarismos não é número.
  assert.deepEqual(doTipo('const item2 = v1', 'javascript', 'number'), [])
})

test('javascript: palavras-chave, literais e palavras de contexto', () => {
  assert.deepEqual(doTipo('const a = typeof b === "x" ? new C() : await d', 'javascript', 'keyword'), [
    'const', 'typeof', 'new', 'await',
  ])
  assert.deepEqual(doTipo('x = true || false', 'javascript', 'boolean'), ['true', 'false'])
  assert.deepEqual(doTipo('x = null ?? undefined', 'javascript', 'null'), ['null', 'undefined'])
  // Depois de um ponto, a palavra reservada é nome de propriedade.
  assert.deepEqual(doTipo('p.catch(f).finally(g); m.delete(k); e.to.be.true', 'javascript', 'keyword'), [])
  assert.deepEqual(doTipo('e.to.be.true', 'javascript', 'boolean'), [])
  // `from`, `of`, `async` e `static` só são palavra-chave onde de fato são uma.
  assert.deepEqual(doTipo("const from = pm.variables.get('de')", 'javascript', 'keyword'), ['const'])
  assert.deepEqual(doTipo("import x from 'y'", 'javascript', 'keyword'), ['import', 'from'])
  assert.deepEqual(doTipo('for (const v of lista) {}', 'javascript', 'keyword'), ['for', 'const', 'of'])
  assert.deepEqual(doTipo('async.series(t)', 'javascript', 'keyword'), [])
  assert.deepEqual(doTipo('const f = async () => 1', 'javascript', 'keyword'), ['const', 'async'])
})

test('javascript: strings com escape e com continuação por barra invertida', () => {
  assert.deepEqual(doTipo("x = 'it\\'s' + \"a\\\"b\"", 'javascript', 'string'), [
    "'it\\'s'",
    '"a\\"b"',
  ])
  const { linhas, fim } = porLinha('x = "começa \\\ncontinua" + y', 'javascript')
  assert.ok(emCodigo(fim))
  assert.deepEqual(linhas[1], [
    ['continua"', 'string'],
    [' + y', 'plain'],
  ])
})

test('javascript: aspa esquecida estraga só a própria linha', () => {
  const { linhas, fim } = porLinha('const a = "sem fim\nconst b = 2', 'javascript')
  assert.ok(emCodigo(fim))
  assert.deepEqual(linhas[0].at(-1), ['"sem fim', 'string'])
  assert.deepEqual(linhas[1][0], ['const', 'keyword'])
})

test('javascript: o script de exemplo termina em código, sem nada aberto', () => {
  const { linhas, fim } = porLinha(SCRIPT_POSTMAN, 'javascript')
  assert.ok(emCodigo(fim))
  // As linhas depois do regex com aspa e do template de duas linhas seguem certas.
  const ultima = linhas[linhas.length - 2]
  assert.deepEqual(ultima.slice(0, 3), [
    ['promessa', 'plain'],
    ['.', 'punctuation'],
    ['catch', 'plain'],
  ])
  assert.deepEqual(doTipo(SCRIPT_POSTMAN, 'javascript', 'regex'), ['/"(\\d+)"/g'])
  assert.deepEqual(doTipo(SCRIPT_POSTMAN, 'javascript', 'builtin'), ['pm', 'pm', 'pm', 'pm', 'postman'])
})

test('javascript: estado forjado ou corrompido não derruba o tokenizador', () => {
  for (const estado of ['zz', 'k', 'tv9999999999999999', 'tv-1.-5', `tv${'1.'.repeat(500)}`, '\u0000']) {
    const r = tokenizarLinhaJavaScript('} `a` /x/ "b"', estado)
    assert.equal(r.tokens.map((t) => t.text).join(''), '} `a` /x/ "b"', estado)
    assert.ok(r.fim.length < 200, 'o estado tem tamanho limitado')
  }
})

test('javascript: fuzz — os tokens sempre reproduzem o texto', () => {
  const sorteio = aleatorio(42)
  const alfabeto = ['a', 'pm', '.', '/', '*', '`', '$', '{', '}', '"', "'", '\\', ' ', '\n', '1', 'x', '(', ')', '[', ']', 'return']
  for (let caso = 0; caso < 300; caso++) {
    let texto = ''
    const tamanho = Math.floor(sorteio() * 80)
    for (let i = 0; i < tamanho; i++) texto += alfabeto[Math.floor(sorteio() * alfabeto.length)]
    // `porLinha` confere a soma dos tokens linha a linha.
    porLinha(texto, 'javascript')
  }
})
