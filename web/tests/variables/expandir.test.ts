import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  MAX_PASSADAS,
  aparar,
  expandir,
  proximoMarcador,
  referencias,
  type Consulta,
} from '../../src/lib/variables.ts'

// Espelha internal/domain/variable/vars_test.go: prévia e envio precisam
// resolver o mesmo texto do mesmo jeito.

const mapa =
  (m: Record<string, string>): Consulta =>
  (nome) =>
    Object.hasOwn(m, nome) ? m[nome] : undefined

/** As variáveis de `variaveisDoExemplo` do teste do Go. */
const doExemplo = mapa({
  base: 'https://{{host}}/v1',
  host: 'api.exemplo.test',
  env: 'prod',
  url_prod: 'https://prod',
  ciclo: '{{ciclo}}',
  a: '{{b}}',
  b: '{{c}}',
  c: 'fim',
  vazio: '',
})

/**
 * O algoritmo do Postman escrito do jeito mais direto — a expressão de
 * postman-collection e o laço de lá, mais a tolerância do nome aparado —, como
 * juiz de `expandir`, do mesmo jeito que o teste do Go faz.
 */
function referencia(texto: string, consulta: Consulta): string {
  let s = texto
  for (let i = 0; i < MAX_PASSADAS; i++) {
    let casou = false
    s = s.replace(/\{\{([^{}]*?)\}\}/g, (marcador, nome: string) => {
      casou = true
      if (nome === '') return marcador
      let valor = consulta(nome)
      const aparado = aparar(nome)
      if (valor === undefined && aparado !== '' && aparado.length !== nome.length) {
        valor = consulta(aparado)
      }
      return valor ?? marcador
    })
    if (!casou) break
  }
  return s
}

test('expandir segue o algoritmo do Postman', async (t) => {
  const casos: [nome: string, entrada: string, quer: string][] = [
    // O que o Postman faz, regra por regra.
    ['valor que cita outra variável', '{{base}}/users', 'https://api.exemplo.test/v1/users'],
    ['nome aninhado resolve de dentro para fora', '{{url_{{env}}}}/x', 'https://prod/x'],
    ['sem valor fica literal', '{{nao_existe}}/x', '{{nao_existe}}/x'],
    ['referência circular para no limite', '{{ciclo}}', '{{ciclo}}'],
    ['cadeia de três', '{{a}}', 'fim'],
    ['nome vazio', '{{}}', '{{}}'],
    ['valor vazio é valor', '[{{vazio}}]', '[]'],
    ['chaves soltas em volta', '{ {{host}} }', '{ api.exemplo.test }'],
    ['chave tripla', '{{{host}}}', '{api.exemplo.test}'],

    // Chaves que não formam marcador.
    ['texto sem marcador', 'sem variável nenhuma', 'sem variável nenhuma'],
    ['texto vazio', '', ''],
    ['fecha antes de abrir', '}}{{', '}}{{'],
    ['falta uma chave no fim', '{{host}', '{{host}'],
    ['falta uma chave no começo', '{host}}', '{host}}'],
    ['chave no meio do nome', '{{ho}st}}', '{{ho}st}}'],
    ['abre sem fechar e depois um marcador', '{{a{{host}}', '{{aapi.exemplo.test'],
    ['sobra de fechamento', '{{host}}}}', 'api.exemplo.test}}'],
    ['só chaves abrindo', '{{{{{{', '{{{{{{'],
    ['chave quádrupla vira marcador de outro nome', '{{{{host}}}}', '{{api.exemplo.test}}'],
    ['corpo JSON com objetos aninhados', '{"a":{"b":"{{c}}"}}', '{"a":{"b":"fim"}}'],
    ['marcador colado nas chaves do JSON', '{"a":{{c}}}', '{"a":fim}'],

    // Vários marcadores.
    ['dois colados', '{{host}}{{host}}', 'api.exemplo.testapi.exemplo.test'],
    ['com e sem valor no mesmo texto', '{{host}}/{{falta}}/{{c}}', 'api.exemplo.test/{{falta}}/fim'],
    ['em linhas diferentes', '{{host}}\n{{c}}', 'api.exemplo.test\nfim'],

    // A tolerância do Resqui: sem o nome exato, vale o nome aparado.
    ['espaços nas pontas', '{{ host }}', 'api.exemplo.test'],
    ['espaço só de um lado', '{{host }}', 'api.exemplo.test'],
    ['quebra de linha e tabulação nas pontas', '{{\n\thost\n}}', 'api.exemplo.test'],
    ['espaço não separável, colado de uma página', '{{ host }}', 'api.exemplo.test'],
    ['só espaços', '{{   }}', '{{   }}'],
    ['aparado sem valor fica literal como veio', '{{ falta }}', '{{ falta }}'],
    ['nome aparado e aninhado', '{{ url_{{ env }} }}', 'https://prod'],
  ]
  for (const [nome, entrada, quer] of casos) {
    await t.test(nome, () => {
      assert.equal(expandir(entrada, doExemplo), quer)
      // O juiz precisa concordar: é ele que garante que o caso descreve o
      // Postman, e não só esta implementação.
      assert.equal(referencia(entrada, doExemplo), quer, 'a referência discorda do caso')
    })
  }
})

test('expandir aceita qualquer caractere no nome e diferencia maiúsculas', () => {
  const variaveis: Record<string, string> = {
    'api.url': 'ponto',
    'vault:token': 'dois-pontos',
    'nome com espaço': 'espaço',
    'a-b': 'hífen',
    'a/b': 'barra',
    ação: 'acento',
    $guid: 'do usuário',
    '@x#y': 'símbolos',
    '1': 'dígito',
    日本: 'ideograma',
    'com "aspas"': 'aspas',
    'a\tb': 'tabulação',
    MAIUSCULA: 'maiúscula',
  }
  const consulta = mapa(variaveis)
  for (const [nome, valor] of Object.entries(variaveis)) {
    assert.equal(expandir(`<{{${nome}}}>`, consulta), `<${valor}>`, `{{${nome}}}`)
  }
  assert.equal(expandir('{{maiuscula}}', consulta), '{{maiuscula}}')
})

test('expandir procura o nome exato antes do aparado', () => {
  const consulta = mapa({ ' host ': 'exato', host: 'aparado' })
  const casos: Record<string, string> = {
    '{{ host }}': 'exato',
    '{{host}}': 'aparado',
    '{{  host}}': 'aparado',
    '{{ host  }}': 'aparado',
    '{{\thost\t}}': 'aparado',
  }
  for (const [entrada, quer] of Object.entries(casos)) {
    assert.equal(expandir(entrada, consulta), quer, entrada)
  }
})

test('aparar tira os mesmos espaços que o TrimSpace do Go', () => {
  // U+0085 é espaço para o Go e não para o trim do JavaScript; U+FEFF, o
  // contrário. A prévia segue o servidor.
  assert.equal(aparar('\u0085host\u0085'), 'host')
  assert.equal(aparar('﻿host'), '﻿host')
  assert.equal(aparar(' \t\n 　host  '), 'host')
  assert.equal(aparar('   '), '')
})

test('expandir monta marcador com valores, uma passada de cada vez', () => {
  const consulta = mapa({ abre: '{{', fecha: '}}', x: 'achou' })
  assert.equal(expandir('{{abre}}x{{fecha}}', consulta), 'achou')
})

test('expandir para em 19 passadas', () => {
  const cadeia = (n: number): Consulta => {
    const m: Record<string, string> = { [`v${n}`]: 'fim' }
    for (let i = 1; i < n; i++) m[`v${i}`] = `{{v${i + 1}}}`
    return mapa(m)
  }
  assert.equal(expandir('{{v1}}', cadeia(MAX_PASSADAS)), 'fim')
  // O que passa do limite fica como está.
  assert.equal(expandir('{{v1}}', cadeia(MAX_PASSADAS + 1)), `{{v${MAX_PASSADAS + 1}}}`)
})

test('expandir não gira para sempre com referência circular', async (t) => {
  const casos: [string, Record<string, string>, string, string][] = [
    ['a si mesma', { a: '{{a}}' }, '{{a}}', '{{a}}'],
    // Dezenove passadas alternando entre a e b: a ímpar termina em b.
    ['duas que se citam', { a: '{{b}}', b: '{{a}}' }, '{{a}}', '{{b}}'],
    ['três em roda', { a: '{{b}}', b: '{{c}}', c: '{{a}}' }, '{{a}}', '{{b}}'],
    ['que cresce a cada volta', { a: 'x{{a}}' }, '{{a}}', 'x'.repeat(MAX_PASSADAS) + '{{a}}'],
    ['pelo nome aparado', { a: '{{ a }}' }, '{{a}}', '{{ a }}'],
  ]
  for (const [nome, variaveis, entrada, quer] of casos) {
    await t.test(nome, () => {
      let consultas = 0
      const consulta: Consulta = (n) => {
        consultas++
        return mapa(variaveis)(n)
      }
      assert.equal(expandir(entrada, consulta), quer)
      assert.ok(consultas <= 2 * MAX_PASSADAS, `${consultas} consultas`)
    })
  }
})

test('expandir consulta a cada ocorrência, sem memória por nome', () => {
  // O contador faz o papel de {{$randomInt}}.
  let n = 0
  const consulta: Consulta = (nome) => (nome === '$randomInt' ? String(++n) : undefined)
  assert.equal(expandir('{{$randomInt}}-{{$randomInt}}-{{$randomInt}}', consulta), '1-2-3')
  n = 0
  const indireto: Consulta = (nome) =>
    nome === 'par' ? '{{$randomInt}}/{{$randomInt}}' : consulta(nome)
  assert.equal(expandir('{{par}} {{par}}', indireto), '1/2 3/4')
})

test('expandir não repete a consulta que falhou e nunca consulta o nome vazio', () => {
  const casos: Record<string, number> = {
    '{{falta}}': 1,
    '{{ falta }}': 2,
    '{{falta}}{{nada}}': 2,
    'sem marcador': 0,
    '{{': 0,
    '{{}}': 0,
    '{{   }}': 1,
  }
  for (const [entrada, quer] of Object.entries(casos)) {
    const consultados: string[] = []
    assert.equal(
      expandir(entrada, (nome) => {
        consultados.push(nome)
        return undefined
      }),
      entrada,
    )
    assert.equal(consultados.length, quer, entrada)
    assert.ok(!consultados.includes(''), 'o nome vazio chegou à consulta')
  }
})

test('expandir respeita o teto de crescimento', () => {
  // Uma variável que se cita duas vezes dobraria o texto a cada passada.
  const bomba = mapa({ a: '{{a}}{{a}}' })
  const saida = expandir('{{a}}', bomba, 1000)
  assert.ok(saida.length <= '{{a}}'.length + 1000, `${saida.length} caracteres`)
  assert.equal(saida.replaceAll('{{a}}', ''), '', 'só marcadores {{a}}')
  // Com o teto padrão, a prévia também termina e não passa de 1 MiB a mais.
  assert.ok(expandir('{{a}}', bomba).length <= 5 + (1 << 20))
})

test('expandir bate com a referência em todo texto curto sobre { } a e espaço', () => {
  const consulta = mapa({ a: '{a}', ' a': 'x', 'a ': '}}' })
  const alfabeto = ['{', '}', 'a', ' ']
  const textos = ['']
  for (let tamanho = 1; tamanho <= 6; tamanho++) {
    for (const prefixo of textos.filter((t) => t.length === tamanho - 1)) {
      for (const c of alfabeto) textos.push(prefixo + c)
    }
  }
  for (const texto of textos) {
    assert.equal(expandir(texto, consulta), referencia(texto, consulta), JSON.stringify(texto))
  }
})

test('proximoMarcador casa o mesmo que a expressão do Postman', () => {
  const expressao = /\{\{([^{}]*?)\}\}/
  for (const texto of ['{{a}}', '{{{a}}', 'x{{a{{b}}}}', '{{a}', '}}{{', '{{\n}}', 'sem']) {
    const achado = proximoMarcador(texto, 0)
    const m = expressao.exec(texto)
    assert.deepEqual(
      achado,
      m ? { inicio: m.index, fim: m.index + m[0].length } : null,
      JSON.stringify(texto),
    )
  }
})

test('referencias lista os nomes citados, aparados e sem repetição', () => {
  assert.deepEqual(referencias('{{base}}/{{ id }}/{{base}}?q={{}}&r={{ }}'), ['base', 'id'])
  // De um marcador aninhado só entra o miolo.
  assert.deepEqual(referencias('{{url_{{env}}}}'), ['env'])
  assert.deepEqual(referencias('nada aqui'), [])
})
