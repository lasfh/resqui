// Os formatadores no idioma em vigor. As datas são montadas no fuso local
// (new Date(ano, mês, …)), então o texto esperado não depende do fuso de quem
// roda o teste. O Intl põe espaço fino antes de "PM" em inglês: os espaços são
// normalizados antes de comparar.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  definirIdioma,
  formatarBytes,
  formatarDataHora,
  formatarDataRelativa,
  formatarDuracao,
  formatarLista,
  formatarMomento,
  formatarNumero,
  type Idioma,
} from '../../src/i18n/index.ts'
import { formatBytes, formatDuration, formatTime } from '../../src/lib/format.ts'

const espacos = (s: string) => s.replace(/\s/g, ' ')

/** Roda `f` em cada idioma e devolve os três resultados, na ordem pt-BR, en, es. */
function nosTres<T>(f: () => T): T[] {
  return (['pt-BR', 'en', 'es'] as Idioma[]).map((i) => {
    definirIdioma(i)
    return f()
  })
}

test('formatarNumero usa os separadores da língua', () => {
  assert.deepEqual(nosTres(() => formatarNumero(1234567.5)), ['1.234.567,5', '1,234,567.5', '1.234.567,5'])
  assert.deepEqual(
    nosTres(() => formatarNumero(0.256, { style: 'percent' })).map(espacos),
    ['26%', '26%', '26 %'],
  )
})

test('formatarNumero nos extremos: zero, negativo, enorme e não número', () => {
  assert.deepEqual(nosTres(() => formatarNumero(0)), ['0', '0', '0'])
  assert.deepEqual(nosTres(() => formatarNumero(1)), ['1', '1', '1'])
  // O espanhol não separa o milhar em número de quatro algarismos (norma da RAE).
  assert.deepEqual(nosTres(() => formatarNumero(-1234.5).replace('\u2212', '-')), ['-1.234,5', '-1,234.5', '-1234,5'])
  assert.deepEqual(nosTres(() => formatarNumero(12345)), ['12.345', '12,345', '12.345'])
  assert.deepEqual(nosTres(() => formatarNumero(1e21)), [
    '1.000.000.000.000.000.000.000',
    '1,000,000,000,000,000,000,000',
    '1.000.000.000.000.000.000.000',
  ])
  assert.deepEqual(nosTres(() => formatarNumero(Number.NaN)), ['NaN', 'NaN', 'NaN'])
})

test('datas inválidas viram texto vazio em todos os formatadores, sem lançar', () => {
  for (const invalida of ['', 'não é data', Number.NaN, Number.POSITIVE_INFINITY, new Date(Number.NaN), 8.64e15 + 1]) {
    assert.deepEqual(nosTres(() => formatarDataHora(invalida)), ['', '', ''], String(invalida))
    assert.deepEqual(nosTres(() => formatarMomento(invalida)), ['', '', ''], String(invalida))
    assert.deepEqual(nosTres(() => formatarDataRelativa(invalida)), ['', '', ''], String(invalida))
  }
  // A maior data que o Date aceita ainda formata.
  assert.deepEqual(
    nosTres(() => formatarDataRelativa(8.64e15, new Date(2026, 0, 1))).map((s) => s.length > 0),
    [true, true, true],
  )
})

test('bytes e duração: o número no formato da língua, sem zeros à direita, e o mesmo de lib/format.ts', () => {
  // Com os extremos: negativo e enorme não têm unidade própria, mas têm de
  // continuar iguais aos de lib/format.ts.
  const bytes = [-1, 0, 1, 512, 1023, 1024, 1536, 1024 * 1024 - 1, 1024 * 1024, 5 * 1024 * 1024 + 12345, 2 ** 53]
  const duracoes = [-5, 0, 0.0004, 0.5, 1, 1.5, 9.99, 10, 999, 1000, 1500, 61234, 1e12]
  for (const idioma of ['pt-BR', 'en', 'es'] as Idioma[]) {
    definirIdioma(idioma)
    for (const b of bytes) assert.equal(formatarBytes(b), formatBytes(b), `${idioma} ${b} B`)
    for (const d of duracoes) assert.equal(formatarDuracao(d), formatDuration(d), `${idioma} ${d} ms`)
  }
  // O separador decimal é o da língua: vírgula em português e espanhol, ponto em inglês.
  assert.deepEqual(nosTres(() => formatarBytes(1536)), ['1,5 KB', '1.5 KB', '1,5 KB'])
  assert.deepEqual(nosTres(() => formatarDuracao(1.5)), ['1,5 ms', '1.5 ms', '1,5 ms'])
  assert.deepEqual(nosTres(() => formatarDuracao(1234)), ['1,23 s', '1.23 s', '1,23 s'])
  // Número redondo sai sem casas: "8 MB", e não "8.00 MB".
  assert.deepEqual(nosTres(() => formatarBytes(8 * 1024 * 1024)), ['8 MB', '8 MB', '8 MB'])
  assert.deepEqual(nosTres(() => formatarBytes(2048)), ['2 KB', '2 KB', '2 KB'])
  assert.deepEqual(nosTres(() => formatarDuracao(10_000)), ['10 s', '10 s', '10 s'])
  assert.deepEqual(nosTres(() => formatarDuracao(5)), ['5 ms', '5 ms', '5 ms'])
  // Sem separador de milhar: em "2.048 MB" o ponto se leria como decimal.
  assert.deepEqual(nosTres(() => formatarBytes(2048 * 1024 * 1024)), ['2048 MB', '2048 MB', '2048 MB'])
  assert.deepEqual(nosTres(() => formatarDuracao(1_500_000)), ['1500 s', '1500 s', '1500 s'])
  assert.equal(formatarDuracao(0.0004), '0 µs')
})

test('formatarMomento: só a hora quando é de hoje, dia e mês quando não é', () => {
  const agora = new Date(2026, 0, 5, 18, 0, 0)
  const hoje = new Date(2026, 0, 5, 14, 30, 15)
  const outroDia = new Date(2026, 0, 3, 9, 5, 0)
  assert.deepEqual(nosTres(() => espacos(formatarMomento(hoje, agora))), ['14:30:15', '2:30:15 PM', '14:30:15'])
  // pt-BR com dois dígitos, como formatTime; inglês e espanhol na forma da língua.
  assert.deepEqual(nosTres(() => espacos(formatarMomento(outroDia, agora))), ['03/01, 09:05', '1/3, 9:05 AM', '3/1, 9:05'])
  assert.deepEqual(nosTres(() => formatarMomento('não é data', agora)), ['', '', ''])
})

test('formatarMomento em pt-BR é o mesmo texto de formatTime (lib/format.ts)', () => {
  definirIdioma('pt-BR')
  // formatTime compara com o dia de hoje de verdade; aqui também.
  const agora = new Date()
  const hoje = new Date(agora.getFullYear(), agora.getMonth(), agora.getDate(), 8, 7, 6).toISOString()
  const antes = new Date(2020, 1, 29, 23, 59, 0).toISOString()
  assert.equal(formatarMomento(hoje), formatTime(hoje))
  assert.equal(formatarMomento(antes), formatTime(antes))
})

test('formatarDataHora: data e hora completas, ou com as opções dadas', () => {
  const data = new Date(2026, 0, 5, 14, 30, 15)
  assert.deepEqual(nosTres(() => espacos(formatarDataHora(data))), [
    '05/01/2026, 14:30:15',
    '1/5/2026, 2:30:15 PM',
    '5/1/2026, 14:30:15',
  ])
  assert.deepEqual(
    nosTres(() => formatarDataHora(data.toISOString(), { month: 'long' })),
    ['janeiro', 'January', 'enero'],
  )
  assert.equal(formatarDataHora(''), '')
})

test('formatarDataRelativa escolhe a maior unidade que cabe, com as formas da língua', () => {
  const agora = new Date(2026, 5, 15, 12, 0, 0)
  const ha = (segundos: number) => new Date(agora.getTime() - segundos * 1000)
  const casos: [Date, string, string, string][] = [
    [ha(0), 'agora', 'now', 'ahora'],
    [ha(30), 'há 30 segundos', '30 seconds ago', 'hace 30 segundos'],
    [ha(5 * 60), 'há 5 minutos', '5 minutes ago', 'hace 5 minutos'],
    [ha(3 * 3600), 'há 3 horas', '3 hours ago', 'hace 3 horas'],
    [ha(24 * 3600), 'ontem', 'yesterday', 'ayer'],
    [ha(14 * 86400), 'há 2 semanas', '2 weeks ago', 'hace 2 semanas'],
    [ha(90 * 86400), 'há 3 meses', '3 months ago', 'hace 3 meses'],
    [ha(-2 * 3600), 'em 2 horas', 'in 2 hours', 'dentro de 2 horas'],
    [ha(800 * 86400), 'há 2 anos', '2 years ago', 'hace 2 años'],
  ]
  for (const [data, pt, en, es] of casos) {
    assert.deepEqual(nosTres(() => formatarDataRelativa(data, agora)).map(espacos), [pt, en, es])
  }
  assert.equal(formatarDataRelativa('x', agora), '')
})

test('formatarLista junta com a conjunção ou a disjunção da língua', () => {
  assert.deepEqual(nosTres(() => formatarLista(['GET', 'POST', 'PUT'])), [
    'GET, POST e PUT',
    'GET, POST, and PUT',
    'GET, POST y PUT',
  ])
  assert.deepEqual(nosTres(() => formatarLista(['a', 'b'], 'ou')), ['a ou b', 'a or b', 'a o b'])
  assert.deepEqual(nosTres(() => formatarLista([])), ['', '', ''])
})
