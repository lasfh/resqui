import assert from 'node:assert/strict'
import { test } from 'node:test'
import { tokenizarLinhaGraphQL } from '../../src/lib/highlight-graphql.ts'
import { aleatorio, doTipo, linha, porLinha } from './apoio.ts'

const CONSULTA = `query Usuario($id: ID!, $n: Int = 10) @cached {
  usuario(id: $id) {
    type
    ... on Admin { nivel }
    ...Campos @include(if: true)
  }
}`

test('graphql: cabeçalho de operação com variáveis e diretiva', () => {
  assert.deepEqual(linha('query Usuario($id: ID!, $n: Int = 10) @cached {', 'graphql'), [
    ['query', 'keyword'],
    [' Usuario', 'plain'],
    ['(', 'punctuation'],
    ['$id', 'attr'],
    [':', 'punctuation'],
    [' ', 'plain'],
    ['ID', 'builtin'],
    // Vizinhos da mesma cor saem fundidos num trecho só.
    ['!,', 'punctuation'],
    [' ', 'plain'],
    ['$n', 'attr'],
    [':', 'punctuation'],
    [' ', 'plain'],
    ['Int', 'builtin'],
    [' ', 'plain'],
    ['=', 'punctuation'],
    [' ', 'plain'],
    ['10', 'number'],
    [')', 'punctuation'],
    [' ', 'plain'],
    ['@cached', 'attr'],
    [' ', 'plain'],
    ['{', 'punctuation'],
  ])
})

test('graphql: dentro da seleção, `type` e `query` são nomes de campo', () => {
  // Só `query` (nível zero) e o `on` depois de `...` são palavra-chave.
  assert.deepEqual(doTipo(CONSULTA, 'graphql', 'keyword'), ['query', 'on'])
  assert.deepEqual(doTipo(CONSULTA, 'graphql', 'key'), ['id', 'if'])
  assert.deepEqual(doTipo(CONSULTA, 'graphql', 'attr'), ['$id', '$n', '@cached', '$id', '@include'])
  assert.deepEqual(doTipo(CONSULTA, 'graphql', 'boolean'), ['true'])
  const { fim } = porLinha(CONSULTA, 'graphql')
  assert.equal(fim, '', 'todas as chaves fecharam')
})

test('graphql: `on` sem espalhamento é nome comum', () => {
  assert.deepEqual(doTipo('{\n  on\n  ...F\n  on\n}', 'graphql', 'keyword'), [])
})

test('graphql: argumento chamado como palavra-chave sai como chave', () => {
  assert.deepEqual(doTipo('mutation { criar(type: ADMIN, input: {nome: "x"}) }', 'graphql', 'key'), [
    'type',
    'input',
    'nome',
  ])
})

test('graphql: linguagem de schema', () => {
  const schema = 'type Pedido implements No {\n  id: ID! # chave\n  valor: Float\n}\nenum Situacao { ABERTO }'
  assert.deepEqual(doTipo(schema, 'graphql', 'keyword'), ['type', 'implements', 'enum'])
  assert.deepEqual(doTipo(schema, 'graphql', 'builtin'), ['ID', 'Float'])
  assert.deepEqual(doTipo(schema, 'graphql', 'comment'), ['# chave'])
})

test('graphql: string de bloco atravessa linhas e respeita o escape', () => {
  const { linhas, fim } = porLinha('"""\nDescrição "com" aspas \\"""\n"""\ntype X', 'graphql')
  assert.deepEqual(linhas, [
    [['"""', 'string']],
    [['Descrição "com" aspas \\"""', 'string']],
    [['"""', 'string']],
    [
      ['type', 'keyword'],
      [' X', 'plain'],
    ],
  ])
  assert.equal(fim, '')
})

test('graphql: string simples, números e comentário', () => {
  assert.deepEqual(doTipo('{ a(s: "x\\"y", n: -1.5e3) } # fim "z"', 'graphql', 'string'), ['"x\\"y"'])
  assert.deepEqual(doTipo('{ a(n: -1.5e3, m: 0) }', 'graphql', 'number'), ['-1.5e3', '0'])
  assert.deepEqual(doTipo('{ a } # fim "z"', 'graphql', 'comment'), ['# fim "z"'])
})

test('graphql: sinal sem nome ainda está sendo digitado', () => {
  assert.deepEqual(doTipo('query ($', 'graphql', 'attr'), [])
})

test('graphql: estado forjado não derruba o tokenizador', () => {
  for (const estado of ['99999999999999999999bs', 'xyz', '-5', 'b']) {
    const r = tokenizarLinhaGraphQL('a { b } """', estado)
    assert.equal(r.tokens.map((t) => t.text).join(''), 'a { b } """')
    assert.ok(r.fim.length < 10)
  }
})

test('graphql: fuzz — os tokens sempre reproduzem o texto', () => {
  const sorteio = aleatorio(7)
  const alfabeto = ['query', ' ', '{', '}', '"', '"""', '\\', '#', '$', '@', '...', 'on', '-', '1', '\n', ':', 'x']
  for (let caso = 0; caso < 300; caso++) {
    let texto = ''
    const tamanho = Math.floor(sorteio() * 60)
    for (let i = 0; i < tamanho; i++) texto += alfabeto[Math.floor(sorteio() * alfabeto.length)]
    porLinha(texto, 'graphql')
  }
})
