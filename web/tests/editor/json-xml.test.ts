import assert from 'node:assert/strict'
import { test } from 'node:test'
import { aleatorio, doTipo, linha, porLinha } from './apoio.ts'

test('json: chave separada de valor', () => {
  assert.deepEqual(linha('{"nome": "Ana", "idade": -3.5e2}', 'json'), [
    ['{', 'punctuation'],
    ['"nome"', 'key'],
    [':', 'punctuation'],
    [' ', 'plain'],
    ['"Ana"', 'string'],
    [',', 'punctuation'],
    [' ', 'plain'],
    ['"idade"', 'key'],
    [':', 'punctuation'],
    [' ', 'plain'],
    ['-3.5e2', 'number'],
    ['}', 'punctuation'],
  ])
})

test('json: literais só como palavra inteira', () => {
  const texto = '{"a": true, "b": false, "c": null, "d": nullable, "e": truex}'
  assert.deepEqual(doTipo(texto, 'json', 'boolean'), ['true', 'false'])
  assert.deepEqual(doTipo(texto, 'json', 'null'), ['null'])
})

test('json: escape dentro de string e chave com espaço antes dos dois-pontos', () => {
  assert.deepEqual(doTipo('{"a\\"b" : "c\\\\"}', 'json', 'key'), ['"a\\"b"'])
  assert.deepEqual(doTipo('{"a\\"b" : "c\\\\"}', 'json', 'string'), ['"c\\\\"'])
})

test('json: aspa esquecida não contamina a linha de baixo', () => {
  const { linhas, fim } = porLinha('{"a": "sem fim,\n"b": 1}', 'json')
  assert.equal(fim, '')
  assert.deepEqual(linhas[1][0], ['"b"', 'key'])
})

test('json: hífen sozinho não é número', () => {
  assert.deepEqual(doTipo('[-, -1]', 'json', 'number'), ['-1'])
})

test('xml: declaração, atributos com as duas aspas e texto', () => {
  assert.deepEqual(linha('<?xml version="1.0"?><a href=\'x\'>texto &amp; mais</a>', 'xml'), [
    ['<?', 'punctuation'],
    ['xml', 'tag'],
    [' ', 'plain'],
    ['version', 'attr'],
    ['=', 'punctuation'],
    ['"1.0"', 'string'],
    // Vizinhos da mesma cor saem fundidos num trecho só.
    ['?><', 'punctuation'],
    ['a', 'tag'],
    [' ', 'plain'],
    ['href', 'attr'],
    ['=', 'punctuation'],
    ["'x'", 'string'],
    ['>', 'punctuation'],
    ['texto &amp; mais', 'plain'],
    ['</', 'punctuation'],
    ['a', 'tag'],
    ['>', 'punctuation'],
  ])
})

test('xml: comentário, valor de atributo e CDATA atravessam linhas', () => {
  const texto = '<a data-y="1\n2"><!-- c\nfim --><b/><![CDATA[ <x>\n]]>fim'
  const { linhas, fim } = porLinha(texto, 'xml')
  assert.equal(fim, '')
  assert.deepEqual(linhas[1].slice(0, 3), [
    ['2"', 'string'],
    ['>', 'punctuation'],
    ['<!-- c', 'comment'],
  ])
  assert.deepEqual(linhas[2].slice(0, 2), [
    ['fim -->', 'comment'],
    ['<', 'punctuation'],
  ])
  assert.deepEqual(linhas[2].at(-1), [' <x>', 'plain'])
  assert.deepEqual(linhas[3], [
    [']]>', 'punctuation'],
    ['fim', 'plain'],
  ])
})

test('xml: conteúdo de script e style é texto cru', () => {
  const texto = '<script>\nif (a < b) { x() }\n</script><style>p > a {}</style><p>'
  assert.deepEqual(doTipo(texto, 'xml', 'tag'), ['script', 'script', 'style', 'style', 'p'])
  assert.deepEqual(porLinha(texto, 'xml').linhas[1], [['if (a < b) { x() }', 'plain']])
})

test('xml: um < que não abre tag é só um caractere', () => {
  assert.deepEqual(doTipo('a < b e <1 e <', 'xml', 'tag'), [])
  assert.deepEqual(doTipo('a < b e <1 e <', 'xml', 'attr'), [])
})

test('json e xml: fuzz — os tokens sempre reproduzem o texto', () => {
  const sorteio = aleatorio(99)
  const alfabeto = ['<', '>', '/', '"', "'", '=', '!--', '-->', '<![CDATA[', ']]>', 'script', '{', '}', ':', ',', '\\', ' ', '\n', 'a', '-', '1']
  for (let caso = 0; caso < 300; caso++) {
    let texto = ''
    const tamanho = Math.floor(sorteio() * 60)
    for (let i = 0; i < tamanho; i++) texto += alfabeto[Math.floor(sorteio() * alfabeto.length)]
    porLinha(texto, 'json')
    porLinha(texto, 'xml')
  }
})
