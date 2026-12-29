import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { definirIdioma } from '../../src/i18n/index.ts'
import { motivoParaNaoSalvar } from '../../src/lib/api-examples.ts'
import { STATUS_HTTP, formatBytes, formatDuration } from '../../src/lib/format.ts'
import { errosDoScriptDoDono, temLinhaEnorme } from '../../src/lib/resposta-da-aba.ts'
import {
  agruparMudancas,
  consoleComoTexto,
  posicaoDoErro,
  rotuloDaFase,
  semPosicao,
  textoDoResumo,
} from '../../src/lib/script-results.ts'
import { fasesDoTempo } from '../../src/lib/timings.ts'
import type { ConsoleEntry, ResponseModel } from '../../src/lib/types.ts'

// Os testes de sempre rodam em pt-BR; estes trocam o idioma e o devolvem no fim.
afterEach(() => definirIdioma('pt-BR'))

const resposta = (extra: Partial<ResponseModel>): ResponseModel =>
  ({ status: 200, statusText: 'OK', headers: {}, body: '', contentType: '', size: 0, durationMs: 1, ...extra }) as ResponseModel

test('posicaoDoErro lê a posição nas mensagens do servidor nos três idiomas', () => {
  const casos: [string, ReturnType<typeof posicaoDoErro>][] = [
    ['ReferenceError: x is not defined (linha 3, coluna 7)', { line: 3, column: 7 }],
    ['ReferenceError: x is not defined (line 3, column 7)', { line: 3, column: 7 }],
    ['ReferenceError: x is not defined (línea 3, columna 7)', { line: 3, column: 7 }],
    ['SyntaxError: Unexpected token (line 12)', { line: 12 }],
    ['SyntaxError: Unexpected token (línea 12)', { line: 12 }],
    ['Error: see line 2 of the file (line 9, column 1)', { line: 9, column: 1 }],
    ['(line 0, column 0)', null],
  ]
  for (const [mensagem, esperado] of casos) assert.deepEqual(posicaoDoErro(mensagem), esperado, mensagem)
})

test('semPosicao tira só a marca do fim, nos três idiomas', () => {
  const casos: [string, string][] = [
    ['x is not defined (linha 3, coluna 7)', 'x is not defined'],
    ['x is not defined (line 3, column 7)', 'x is not defined'],
    ['x is not defined (línea 12)\n', 'x is not defined'],
    ['see (line 2) of the file (line 9, column 1)', 'see (line 2) of the file'],
    ['sem posição', 'sem posição'],
    ['at a (line 1)\n  at b', 'at a (line 1)\n  at b'],
  ]
  for (const [mensagem, esperado] of casos) assert.equal(semPosicao(mensagem), esperado, mensagem)
})

test('temLinhaEnorme olha a maior linha, e não o tamanho do texto', () => {
  const linha = 'x'.repeat(600_000)
  assert.equal(temLinhaEnorme(`${linha}\n${linha}\n${linha}`), false)
  assert.equal(temLinhaEnorme(`curta\n${linha}${linha}`), true)
  assert.equal(temLinhaEnorme(`${linha}${linha}\ncurta`), true)
  assert.equal(temLinhaEnorme(''), false)
})

test('o texto montado fora do React sai no idioma em vigor na hora da chamada', () => {
  const resumo = { total: 4, aprovados: 2, reprovados: 1, pulados: 1 }
  const linhas: ConsoleEntry[] = [{ level: 'warn', message: 'x', phase: 'prerequest', elapsedMs: 12 }]

  assert.equal(textoDoResumo(resumo), '2 de 3 aprovados · 1 pulado')
  assert.equal(rotuloDaFase('test'), 'Pós-resposta')
  assert.equal(fasesDoTempo({ connect: 1 }, 10).find((f) => f.id === 'connect')?.rotulo, 'Conexão')

  definirIdioma('en')
  assert.equal(textoDoResumo(resumo), '2 of 3 passed · 1 skipped')
  assert.equal(textoDoResumo({ total: 1, aprovados: 1, reprovados: 0, pulados: 0 }), '1 of 1 passed')
  assert.equal(rotuloDaFase('test'), 'Post-response')
  assert.equal(consoleComoTexto(linhas), '[12 ms] [pre-request] warn: x')
  assert.deepEqual(
    fasesDoTempo({ connect: 1 }, 10).map((f) => f.rotulo),
    ['DNS', 'Connect', 'TLS', 'First byte', 'Download', 'Other'],
  )
  assert.deepEqual(
    agruparMudancas([{ scope: 'environment', key: 'a' }]).map((g) => g.rotulo),
    ['Environment'],
  )
  assert.match(motivoParaNaoSalvar(resposta({ webSocket: true })) ?? '', /cannot become an example/)

  definirIdioma('es')
  assert.equal(textoDoResumo(resumo), '2 de 3 aprobadas · 1 omitida')
  assert.equal(textoDoResumo({ total: 1, aprovados: 1, reprovados: 0, pulados: 0 }), '1 de 1 aprobada')
  assert.equal(consoleComoTexto(linhas), '[12 ms] [pre-solicitud] warn: x')
})

test('a marca do editor sem mensagem do servidor segue o idioma', () => {
  const r = resposta({
    script: { testErrorAt: { level: 'collection', name: 'Loja', line: 2, column: 0 } },
  } as Partial<ResponseModel>)
  assert.deepEqual(errosDoScriptDoDono(r, 'collection', 'Loja'), {
    test: [{ line: 2, message: 'O script parou aqui.' }],
  })
  definirIdioma('en')
  assert.deepEqual(errosDoScriptDoDono(r, 'collection', 'Loja'), {
    test: [{ line: 2, message: 'The script stopped here.' }],
  })
})

test('STATUS_HTTP guarda a forma e lê o nome da classe na hora', () => {
  assert.deepEqual(
    STATUS_HTTP.map((g) => g.classe),
    ['2xx — sucesso', '3xx — redirecionamento', '4xx — erro do cliente', '5xx — erro do servidor'],
  )
  definirIdioma('es')
  assert.equal(STATUS_HTTP[3].classe, '5xx — error del servidor')
  // O texto padrão do status é o da RFC, igual em toda língua.
  assert.deepEqual(STATUS_HTTP[0].codigos[0], [200, 'OK'])
})

test('tamanho e duração saem no formato da língua, sem zeros à direita', () => {
  definirIdioma('es')
  assert.equal(formatBytes(1536), '1,5 KB')
  assert.equal(formatDuration(1500), '1,5 s')
  definirIdioma('en')
  assert.equal(formatBytes(1536), '1.5 KB')
  assert.equal(formatDuration(1500), '1.5 s')
})
