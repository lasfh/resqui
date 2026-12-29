import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  agruparMudancas,
  agruparPorFase,
  comScript,
  consoleComoTexto,
  contarLinhas,
  contarPorNivel,
  errosDoRelato,
  filtrarConsole,
  filtrarTestes,
  mesmosScripts,
  posicaoDoErro,
  resumirTestes,
  temScript,
  textoDoResumo,
} from '../../src/lib/script-results.ts'
import type { ConsoleEntry, TestResult } from '../../src/lib/types.ts'

const testes: TestResult[] = [
  { name: 'status é 200', passed: true, phase: 'test' },
  { name: 'corpo tem id', passed: false, error: "expected { a: 1 } to have property 'id'", phase: 'test' },
  { name: 'depois', passed: true, skipped: true, phase: 'test' },
  { name: 'no pré-script', passed: true, phase: 'prerequest' },
  { name: 'sem fase', passed: false },
]

test('resumirTestes conta por situação, com pulado vencendo aprovado', () => {
  assert.deepEqual(resumirTestes(testes), { total: 5, aprovados: 2, reprovados: 2, pulados: 1 })
  assert.deepEqual(resumirTestes(undefined), { total: 0, aprovados: 0, reprovados: 0, pulados: 0 })
})

test('textoDoResumo deixa os pulados fora da conta e no plural certo', () => {
  assert.equal(textoDoResumo(resumirTestes(testes)), '2 de 4 aprovados · 1 pulado')
  assert.equal(textoDoResumo({ total: 1, aprovados: 1, reprovados: 0, pulados: 0 }), '1 de 1 aprovado')
  assert.equal(textoDoResumo({ total: 3, aprovados: 0, reprovados: 0, pulados: 3 }), '0 de 0 aprovados · 3 pulados')
})

test('filtrarTestes separa aprovados e reprovados; todos inclui os pulados', () => {
  assert.equal(filtrarTestes(testes, 'todos').length, 5)
  assert.deepEqual(
    filtrarTestes(testes, 'aprovados').map((t) => t.name),
    ['status é 200', 'no pré-script'],
  )
  assert.deepEqual(
    filtrarTestes(testes, 'reprovados').map((t) => t.name),
    ['corpo tem id', 'sem fase'],
  )
})

test('agruparPorFase mantém a ordem de aparição e põe teste sem fase no pós-resposta', () => {
  const grupos = agruparPorFase(testes)
  assert.deepEqual(
    grupos.map((g) => [g.fase, g.testes.map((t) => t.name)]),
    [
      ['test', ['status é 200', 'corpo tem id', 'depois', 'sem fase']],
      ['prerequest', ['no pré-script']],
    ],
  )
  assert.deepEqual(agruparPorFase([]), [])
})

test('posicaoDoErro lê linha e coluna da mensagem do servidor', () => {
  const casos: [string | undefined, ReturnType<typeof posicaoDoErro>][] = [
    ['ReferenceError: x is not defined (linha 3, coluna 7)', { line: 3, column: 7 }],
    ['SyntaxError: Unexpected token (linha 12)', { line: 12 }],
    ["Error: a linha 2 do arquivo (linha 9, coluna 1)", { line: 9, column: 1 }],
    ['TimeoutError: o script não terminou em 30s', null],
    ['(linha 0, coluna 0)', null],
    ['', null],
    [undefined, null],
  ]
  for (const [mensagem, esperado] of casos) assert.deepEqual(posicaoDoErro(mensagem), esperado, mensagem)
})

test('errosDoRelato junta os erros das duas fases com a posição', () => {
  assert.deepEqual(
    errosDoRelato({
      preRequestError: 'TypeError: falhou (linha 2, coluna 5)',
      testError: 'Error: sem posição',
    }),
    [
      { fase: 'prerequest', mensagem: 'TypeError: falhou (linha 2, coluna 5)', line: 2, column: 5 },
      { fase: 'test', mensagem: 'Error: sem posição' },
    ],
  )
  assert.deepEqual(errosDoRelato(undefined), [])
  assert.deepEqual(errosDoRelato({}), [])
})

test('agruparMudancas ordena os escopos do mais largo ao mais estreito e guarda o último estado', () => {
  const grupos = agruparMudancas([
    { scope: 'environment', key: 'token' },
    { scope: 'local', key: 'x' },
    { scope: 'globals', key: 'g' },
    { scope: 'environment', key: 'outro' },
    { scope: 'environment', key: 'token', unset: true },
  ])
  assert.deepEqual(
    grupos.map((g) => [g.rotulo, g.itens.map((i) => `${i.key}${i.unset ? '-' : '+'}`)]),
    [
      ['Globais', ['g+']],
      ['Ambiente', ['outro+', 'token-']],
      ['Local', ['x+']],
    ],
  )
  assert.deepEqual(agruparMudancas(undefined), [])
})

const linhas: ConsoleEntry[] = [
  { level: 'log', message: 'oi', phase: 'prerequest', elapsedMs: 1.5 },
  { level: 'warn', message: 'cuidado\nsegunda linha', phase: 'test', elapsedMs: 12 },
  { level: 'error', message: 'falhou', elapsedMs: 1500 },
  { level: 'esquisito' as ConsoleEntry['level'], message: 'nível novo', elapsedMs: 0 },
]

test('contarPorNivel conta nível desconhecido como log', () => {
  assert.deepEqual(contarPorNivel(linhas), { log: 2, info: 0, warn: 1, error: 1, debug: 0 })
})

test('filtrarConsole mostra só os níveis ligados', () => {
  assert.deepEqual(
    filtrarConsole(linhas, new Set(['warn', 'error'])).map((l) => l.message),
    ['cuidado\nsegunda linha', 'falhou'],
  )
  assert.equal(filtrarConsole(linhas, new Set(['log'])).length, 2)
})

test('consoleComoTexto escreve tempo, fase e nível, com a continuação recuada', () => {
  assert.equal(
    consoleComoTexto(linhas),
    [
      '[1,5 ms] [pré-requisição] log: oi',
      '[12 ms] [pós-resposta] warn: cuidado',
      '    segunda linha',
      '[1,5 s] error: falhou',
      '[0 µs] log: nível novo',
    ].join('\n'),
  )
  assert.equal(consoleComoTexto([]), '')
})

test('contarLinhas não conta o vazio como uma linha', () => {
  assert.equal(contarLinhas(''), 0)
  assert.equal(contarLinhas(undefined), 0)
  assert.equal(contarLinhas('a'), 1)
  assert.equal(contarLinhas('a\nb\n'), 3)
})

test('comScript tira a chave do código vazio e guarda o resto', () => {
  assert.deepEqual(comScript(undefined, 'test', 'x()'), { test: 'x()' })
  assert.deepEqual(comScript({ test: 'x()', preRequest: 'y()' }, 'test', ''), { preRequest: 'y()' })
  // Só espaços fica: o campo é controlado, e o espaço digitado não pode sumir.
  assert.deepEqual(comScript({}, 'preRequest', ' '), { preRequest: ' ' })
})

test('temScript e mesmosScripts tratam vazio, espaços e ausência como iguais', () => {
  assert.equal(temScript(undefined), false)
  assert.equal(temScript({ preRequest: '  \n' }), false)
  assert.equal(temScript({ test: 'x' }), true)
  assert.ok(mesmosScripts(undefined, {}))
  assert.ok(mesmosScripts({ test: '' }, { test: '   ' }))
  assert.ok(mesmosScripts({ test: 'a' }, { test: 'a', preRequest: '' }))
  assert.ok(!mesmosScripts({ test: 'a' }, { test: 'b' }))
})
