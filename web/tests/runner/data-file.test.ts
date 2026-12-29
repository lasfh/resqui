import assert from 'node:assert/strict'
import { test } from 'node:test'
import { definirIdioma, textosDe } from '../../src/i18n/index.ts'
import {
  LIMITE_DO_ENVIO,
  bytesNoEnvio,
  cabeNoEnvio,
  formatoDoArquivo,
  previaDosDados,
} from '../../src/lib/data-file.ts'

test('formatoDoArquivo decide pela extensão e, sem ela, pelo começo do conteúdo', () => {
  assert.equal(formatoDoArquivo('dados.JSON', 'a,b'), 'json')
  assert.equal(formatoDoArquivo('dados.csv', '[1]'), 'csv')
  assert.equal(formatoDoArquivo('dados.txt', '[1]'), 'csv')
  assert.equal(formatoDoArquivo('dados', '﻿  [{"a":1}]'), 'json')
  assert.equal(formatoDoArquivo('dados', '{"a":1}'), 'json')
  assert.equal(formatoDoArquivo('dados', 'nome,idade\nAna,3'), 'csv')
  assert.equal(formatoDoArquivo('dados', ''), 'csv')
})

test('previaDosDados de CSV: cabeçalho, primeiras linhas e total', () => {
  const csv = 'nome,idade\nAna,30\nBia,25\nCaio,41\n'
  assert.deepEqual(previaDosDados(csv, 'csv', 2), {
    formato: 'csv',
    colunas: ['nome', 'idade'],
    linhas: [
      ['Ana', '30'],
      ['Bia', '25'],
    ],
    total: 3,
    erro: null,
  })
})

test('previaDosDados de CSV segue as regras de aspas, espaços e fins de linha', () => {
  const csv =
    '﻿id, nome ,obs\r\n' +
    // Entre aspas: o espaço é do valor, `""` é uma aspa e a quebra de linha fica.
    ' 1 ," Ana ","disse ""oi""\r\nduas vezes"\r\n' +
    '\r\n' + // linha em branco não é iteração
    '"007" ,z\r' + // espaço depois da aspa que fecha não é do valor
    '3,Caio,a,b,c\n' + // colunas a mais são descartadas
    '4' // última linha sem quebra e com colunas faltando
  const previa = previaDosDados(csv, 'csv', 10)
  assert.equal(previa.erro, null)
  assert.deepEqual(previa.colunas, ['id', 'nome', 'obs'])
  assert.deepEqual(previa.linhas, [
    ['1', ' Ana ', 'disse "oi"\r\nduas vezes'],
    ['007', 'z', ''],
    ['3', 'Caio', 'a'],
    ['4', '', ''],
  ])
  assert.equal(previa.total, 4)
})

test('previaDosDados conta o arquivo inteiro mesmo mostrando poucas linhas', () => {
  const linhas = Array.from({ length: 1000 }, (_, i) => `${i},valor ${i}`)
  const previa = previaDosDados(`i,v\n${linhas.join('\n')}`, 'csv', 3)
  assert.equal(previa.total, 1000)
  assert.equal(previa.linhas.length, 3)
})

test('previaDosDados de CSV recusa arquivo vazio, só cabeçalho vazio e aspa sem fechar', () => {
  assert.match(previaDosDados('', 'csv').erro ?? '', /vazio/)
  assert.match(previaDosDados('\n\n', 'csv').erro ?? '', /vazio/)
  assert.match(previaDosDados(',,\n1,2,3', 'csv').erro ?? '', /nomes das variáveis/)
  assert.match(previaDosDados('a,b\n"aberta,1\n', 'csv').erro ?? '', /uma aspa que não fecha/)
})

test('previaDosDados de CSV só com cabeçalho tem zero linhas, sem erro', () => {
  assert.deepEqual(previaDosDados('a,b\n', 'csv'), {
    formato: 'csv',
    colunas: ['a', 'b'],
    linhas: [],
    total: 0,
    erro: null,
  })
})

test('previaDosDados de JSON: união das chaves e valores como texto', () => {
  const json = JSON.stringify([
    { nome: 'Ana', idade: 30 },
    { nome: 'Bia', ativo: true, extra: { a: 1 } },
    { nome: null },
  ])
  assert.deepEqual(previaDosDados(json, 'json'), {
    formato: 'json',
    colunas: ['nome', 'idade', 'ativo', 'extra'],
    linhas: [
      ['Ana', '30', '', ''],
      ['Bia', '', 'true', '{"a":1}'],
      ['null', '', '', ''],
    ],
    total: 3,
    erro: null,
  })
  assert.equal(previaDosDados('[]', 'json').total, 0)
})

test('previaDosDados de JSON recusa o que não é lista de objetos', () => {
  assert.match(previaDosDados('{"a":1}', 'json').erro ?? '', /raiz do JSON precisa ser uma lista/)
  assert.match(previaDosDados('[{"a":1}, 2]', 'json').erro ?? '', /item 2 da lista precisa ser um objeto/)
  assert.match(previaDosDados('[[1]]', 'json').erro ?? '', /item 1/)
  assert.match(previaDosDados('[{"a":', 'json').erro ?? '', /não é um JSON válido/)
})

test('cabeNoEnvio mede o conteúdo já escapado dentro do JSON do pedido', () => {
  assert.equal(bytesNoEnvio('a"b\n'), JSON.stringify('a"b\n').length)
  // Acento ocupa dois bytes em UTF-8.
  assert.equal(bytesNoEnvio('é'), 4)
  assert.equal(cabeNoEnvio('nome\nAna'), true)
  // Quatro milhões de aspas viram oito milhões de bytes escapadas.
  assert.equal(cabeNoEnvio('"'.repeat(4 * 1024 * 1024)), false)
  assert.equal(cabeNoEnvio('a'.repeat(LIMITE_DO_ENVIO)), false)
})

test('previaDosDados escreve o erro no idioma em vigor, ou nos textos que recebe', (t) => {
  t.after(() => definirIdioma('pt-BR'))
  definirIdioma('en')
  assert.equal(previaDosDados('', 'csv').erro, 'The file is empty: the first line must have the variable names.')
  assert.equal(previaDosDados('[[1]]', 'json').erro, 'Item 1 of the list must be an object.')
  // Quem guarda a prévia passa os textos da tela, e não depende do idioma global.
  assert.equal(
    previaDosDados('a,b\n"aberta,1\n', 'csv', 5, textosDe('es')).erro,
    'El archivo tiene una comilla que no se cierra.',
  )
})
