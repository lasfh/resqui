import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  acompanharOperacao,
  corpoGraphQL,
  errosDasVariaveis,
  operacaoInferida,
  operacoesGraphQL,
  sugestaoGraphQL,
} from '../../src/lib/graphql-body.ts'
import type { KeyValue } from '../../src/lib/types.ts'

test('operacoesGraphQL acha as operações do nível de cima', async (t) => {
  const casos: { nome: string; consulta: string; esperado: ReturnType<typeof operacoesGraphQL> }[] =
    [
      { nome: 'vazia', consulta: '', esperado: [] },
      { nome: 'forma curta', consulta: '{ usuario { id } }', esperado: [{ tipo: 'query' }] },
      {
        nome: 'com nome',
        consulta: 'query Usuario($id: ID!) { usuario(id: $id) { id nome } }',
        esperado: [{ tipo: 'query', nome: 'Usuario' }],
      },
      {
        nome: 'sem nome, com variáveis',
        consulta: 'query ($id: ID) { u(id: $id) { id } }',
        esperado: [{ tipo: 'query' }],
      },
      {
        nome: 'várias, com fragmento no meio',
        consulta: [
          'query Lista { itens { ...Campos } }',
          'fragment Campos on Item { id query mutation }',
          'mutation Criar { criar { id } }',
          'subscription Novos { novos { id } }',
        ].join('\n'),
        esperado: [
          { tipo: 'query', nome: 'Lista' },
          { tipo: 'mutation', nome: 'Criar' },
          { tipo: 'subscription', nome: 'Novos' },
        ],
      },
      {
        nome: 'comentário e strings não contam',
        consulta: [
          '# query Falsa { x }',
          'query Certa {',
          '  a(texto: "query Outra { }") { id }',
          '  b(bloco: """ mutation M { } \\""" { """) { id }',
          '}',
        ].join('\n'),
        esperado: [{ tipo: 'query', nome: 'Certa' }],
      },
      {
        nome: 'chave em valor padrão não é seleção',
        consulta: 'query Busca($f: Filtro = {ativo: true}) { busca(f: $f) { id } }',
        esperado: [{ tipo: 'query', nome: 'Busca' }],
      },
      {
        nome: 'diretiva logo depois da palavra',
        consulta: 'query @cached { a }',
        esperado: [{ tipo: 'query' }],
      },
      {
        nome: 'definições de tipo não são operações',
        consulta: 'type Query { a: Int }\nquery Q { a }',
        esperado: [{ tipo: 'query', nome: 'Q' }],
      },
    ]
  for (const caso of casos) {
    await t.test(caso.nome, () => assert.deepEqual(operacoesGraphQL(caso.consulta), caso.esperado))
  }
})

test('operacaoInferida só preenche quando há uma operação com nome', () => {
  assert.equal(operacaoInferida('query Usuario { u { id } }'), 'Usuario')
  assert.equal(operacaoInferida('mutation Criar { c }'), 'Criar')
  assert.equal(operacaoInferida('{ u { id } }'), '')
  assert.equal(operacaoInferida('query A { a } query B { b }'), '')
  assert.equal(operacaoInferida(''), '')
})

test('acompanharOperacao segue a consulta até a pessoa escrever um nome', () => {
  // Vazio: passa a acompanhar.
  assert.equal(acompanharOperacao('', 'query Usuario { a }', ''), 'Usuario')
  // O nome era o preenchido: renomear a operação renomeia o campo.
  assert.equal(acompanharOperacao('query Usuario { a }', 'query Usuarios { a }', 'Usuario'), 'Usuarios')
  // Virou duas operações: o nome preenchido sai, porque escolher é da pessoa.
  assert.equal(acompanharOperacao('query A { a }', 'query A { a } query B { b }', 'A'), '')
  // Um nome escrito à mão fica, mude a consulta como mudar.
  assert.equal(acompanharOperacao('query A { a } query B { b }', 'query A { a } query C { c }', 'B'), 'B')
  assert.equal(acompanharOperacao('query A { a }', 'query X { a }', 'Outro'), 'Outro')
})

test('errosDasVariaveis aceita vazio e objeto, com ou sem {{variáveis}}', () => {
  assert.deepEqual(errosDasVariaveis(''), [])
  assert.deepEqual(errosDasVariaveis('  \n '), [])
  assert.deepEqual(errosDasVariaveis('{"id": 1}'), [])
  assert.deepEqual(errosDasVariaveis('{"id": {{id}}, "nome": "{{nome}}"}'), [])
  assert.deepEqual(errosDasVariaveis('{\n  "lista": [{{a}}, {{b}}]\n}'), [])
})

test('errosDasVariaveis aponta linha e coluna do JSON quebrado', () => {
  const erros = errosDasVariaveis('{\n  "a": 1\n  "b": 2\n}')
  assert.equal(erros.length, 1)
  assert.equal(erros[0].line, 3)
  assert.equal(erros[0].column, 3)
  assert.match(erros[0].message, /JSON válido/)

  // Sem fechamento: o erro fica no fim.
  const fim = errosDasVariaveis('{\n  "a": 1\n')
  assert.equal(fim.length, 1)
  assert.equal(fim[0].line, 3)

  // A troca das variáveis não desloca a coluna do erro que sobra.
  const depois = errosDasVariaveis('{"a": {{x}} "b": 1}')
  assert.equal(depois[0].line, 1)
  assert.equal(depois[0].column, 13)
})

test('errosDasVariaveis recusa o que não é objeto', () => {
  for (const texto of ['[1, 2]', '42', '"texto"', 'null', 'true']) {
    const erros = errosDasVariaveis(texto)
    assert.equal(erros.length, 1, texto)
    assert.match(erros[0].message, /objeto JSON/)
  }
})

test('corpoGraphQL garante os três campos', () => {
  assert.deepEqual(corpoGraphQL({ mode: 'graphql' }), { query: '', variables: '', operationName: '' })
  assert.deepEqual(corpoGraphQL({ mode: 'graphql', graphql: { query: 'q' } }), {
    query: 'q',
    variables: '',
    operationName: '',
  })
})

test('sugestaoGraphQL troca o método e o Content-Type só quando precisa', async (t) => {
  const ct = (value: string, extra: Partial<KeyValue> = {}): KeyValue => ({
    key: 'Content-Type',
    value,
    enabled: true,
    ...extra,
  })
  const json = ct('application/json')

  await t.test('GET sem header vira POST com JSON', () => {
    assert.deepEqual(sugestaoGraphQL({ method: 'GET', headers: [] }), {
      method: 'POST',
      headers: [json],
    })
  })
  await t.test('POST com JSON não muda nada', () => {
    assert.equal(sugestaoGraphQL({ method: 'POST', headers: [ct('application/json; charset=utf-8')] }), null)
  })
  await t.test('PUT fica, e o Content-Type de texto é trocado no lugar', () => {
    const outro: KeyValue = { key: 'X-A', value: '1', enabled: true }
    assert.deepEqual(
      sugestaoGraphQL({ method: 'PUT', headers: [outro, { ...ct('text/plain'), key: 'content-type' }] }),
      { headers: [outro, { ...ct('application/json'), key: 'content-type' }] },
    )
  })
  await t.test('Content-Type com variável fica como está', () => {
    assert.equal(sugestaoGraphQL({ method: 'post', headers: [ct('{{tipo}}')] }), null)
  })
  await t.test('Content-Type desligado não conta', () => {
    const desligado = ct('text/plain', { enabled: false })
    assert.deepEqual(sugestaoGraphQL({ method: 'POST', headers: [desligado] }), {
      headers: [desligado, json],
    })
  })
})
