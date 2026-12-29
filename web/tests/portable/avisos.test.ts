import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  agruparAvisos,
  avisosComoTexto,
  avisosDetalhados,
  destinoDoTipo,
  legivel,
  motivoDaRecusa,
  nomeDoArquivo,
  nomeSeguro,
  ROTULO_DO_TIPO,
  rotuloDoCodigo,
} from '../../src/lib/api-portable.ts'
import type { ImportKind, ImportWarning } from '../../src/lib/portable-types.ts'
import { definirIdioma, IDIOMAS, textosDe } from '../../src/i18n/index.ts'

test('avisosDetalhados: prefere os detalhes e cai para as frases', () => {
  const detalhes: ImportWarning[] = [{ code: 'script.dropped', path: 'A / B', message: 'x' }]
  assert.deepEqual(avisosDetalhados(['x'], detalhes), detalhes)
  // Servidor anterior a warningDetails: as frases viram avisos sem código.
  assert.deepEqual(avisosDetalhados(['um', 'dois'], undefined), [
    { code: '', message: 'um' },
    { code: '', message: 'dois' },
  ])
  // Lista de detalhes vazia com frases presentes: as frases não se perdem.
  assert.deepEqual(avisosDetalhados(['um'], []), [{ code: '', message: 'um' }])
  assert.deepEqual(avisosDetalhados(undefined, undefined), [])
})

test('agruparAvisos: junta por código na ordem da primeira aparição, sem código por último', () => {
  const avisos: ImportWarning[] = [
    { code: '', message: 'solto' },
    { code: 'script.dropped', path: 'Pedidos / Criar', message: 'a' },
    { code: 'auth.unsupported', message: 'b' },
    { code: 'script.dropped', path: 'Pedidos / Listar', message: 'c' },
  ]
  const grupos = agruparAvisos(avisos)
  assert.deepEqual(
    grupos.map((g) => [g.code, g.rotulo, g.avisos.map((a) => a.message)]),
    [
      ['script.dropped', 'Scripts', ['a', 'c']],
      ['auth.unsupported', 'Autenticação', ['b']],
      ['', 'Outros avisos', ['solto']],
    ],
  )
})

test('rotuloDoCodigo: assunto conhecido, código desconhecido e vazio', () => {
  assert.equal(rotuloDoCodigo('export.headers-inherited'), 'Exportação')
  assert.equal(rotuloDoCodigo('path-variable.empty'), 'Variáveis de caminho')
  assert.equal(rotuloDoCodigo('coisa.nova'), 'coisa.nova')
  assert.equal(rotuloDoCodigo(''), 'Outros avisos')
})

test('avisosComoTexto: arquivo, grupo e item, pulando arquivo sem aviso', () => {
  const texto = avisosComoTexto([
    {
      arquivo: 'loja.postman_collection.json',
      avisos: [
        { code: 'script.dropped', path: 'Pedidos / Criar', message: 'Script descartado.' },
        { code: '', message: 'Frase antiga.' },
      ],
    },
    { arquivo: 'vazio.json', avisos: [] },
  ])
  assert.equal(
    texto,
    [
      'loja.postman_collection.json',
      '  Scripts [script.dropped]',
      '    - Pedidos / Criar: Script descartado.',
      '  Outros avisos',
      '    - Frase antiga.',
    ].join('\n'),
  )
})

test('destinoDoTipo: cada tipo tem um caminho, e todos têm rótulo', () => {
  const casos: [ImportKind, string][] = [
    ['resqui', 'colecao'],
    ['postman-collection', 'colecao'],
    ['openapi', 'colecao'],
    ['postman-environment', 'ambiente'],
    ['postman-globals', 'globais'],
    ['curl', 'rascunho'],
    ['postman-collection-v1', 'recusado'],
    ['unknown', 'recusado'],
  ]
  for (const [kind, destino] of casos) {
    assert.equal(destinoDoTipo(kind), destino, kind)
    // A tabela guarda funções, para o rótulo acompanhar o idioma: cada tipo
    // tem rótulo em toda língua.
    for (const { valor } of IDIOMAS) {
      assert.ok(ROTULO_DO_TIPO[kind](textosDe(valor)).trim(), `${kind} em ${valor}`)
    }
  }
  assert.equal(ROTULO_DO_TIPO['postman-environment'](textosDe('pt-BR')), 'Ambiente do Postman')
  assert.equal(ROTULO_DO_TIPO['postman-environment'](textosDe('en')), 'Postman environment')
})

test('rotuloDoCodigo e motivoDaRecusa seguem o idioma em vigor na hora da chamada', (t) => {
  t.after(() => definirIdioma('pt-BR'))
  definirIdioma('es')
  assert.equal(rotuloDoCodigo('path-variable.empty'), 'Variables de ruta')
  assert.equal(rotuloDoCodigo(''), 'Otras advertencias')
  assert.match(motivoDaRecusa({ kind: 'unknown' }), /^Usa una colección de Resqui/)
  definirIdioma('en')
  assert.equal(rotuloDoCodigo('export.headers-inherited'), 'Export')
  // A frase do servidor já vem no idioma do pedido: passa como veio.
  assert.equal(motivoDaRecusa({ kind: 'unknown', message: 'from the server' }), 'from the server')
  definirIdioma('pt-BR')
  assert.equal(rotuloDoCodigo('export.headers-inherited'), 'Exportação')
})

test('rotuloDoCodigo: assunto que é nome de propriedade herdada não é assunto', () => {
  assert.equal(rotuloDoCodigo('constructor.x'), 'constructor.x')
  assert.equal(rotuloDoCodigo('toString'), 'toString')
})

test('motivoDaRecusa: a frase do servidor vence a de reserva', () => {
  assert.equal(motivoDaRecusa({ kind: 'unknown', message: 'do servidor' }), 'do servidor')
  assert.match(motivoDaRecusa({ kind: 'postman-collection-v1' }), /Collection v2\.1/)
  assert.match(motivoDaRecusa({ kind: 'unknown' }), /^Use uma coleção do Resqui/)
})

test('nomeDoArquivo: filename*, filename entre aspas, sem aspas e padrão', () => {
  const padrao = 'colecao.resqui.json'
  assert.equal(nomeDoArquivo(null, padrao), padrao)
  assert.equal(nomeDoArquivo('attachment', padrao), padrao)
  assert.equal(nomeDoArquivo('attachment; filename="Loja.json"', padrao), 'Loja.json')
  assert.equal(nomeDoArquivo('attachment; filename=Loja.json', padrao), 'Loja.json')
  assert.equal(
    nomeDoArquivo(
      `attachment; filename="Loja.json"; filename*=UTF-8''Cat%C3%A1logo.postman_collection.json`,
      padrao,
    ),
    'Catálogo.postman_collection.json',
  )
  // Codificação quebrada no filename*: vale o simples.
  assert.equal(
    nomeDoArquivo(`attachment; filename="Loja.json"; filename*=UTF-8''%E0%A4%A`, padrao),
    'Loja.json',
  )
})

test('nomeSeguro: nada de caminho, controle ou arquivo escondido', () => {
  assert.equal(nomeSeguro('../../etc/passwd', 'x'), 'etc-passwd')
  assert.equal(nomeSeguro('C:\\Windows\\a.json', 'x'), 'C-Windows-a.json')
  assert.equal(nomeSeguro('.oculto', 'x'), 'oculto')
  assert.equal(nomeSeguro('linha\nquebrada\ttab', 'x'), 'linha-quebrada-tab')
  assert.equal(nomeSeguro('API de pedidos: v2?', 'x'), 'API de pedidos- v2-')
  assert.equal(nomeSeguro('   ', 'padrao'), 'padrao')
  assert.equal(nomeSeguro('/', 'padrao'), 'padrao')
  assert.equal(nomeSeguro('a'.repeat(300), 'x').length, 120)
})

test('legivel: reindenta JSON de uma linha e deixa o resto como veio', () => {
  assert.equal(legivel('{"a":1}'), '{\n  "a": 1\n}\n')
  const indentado = '{\n\t"a": 1\n}'
  assert.equal(legivel(indentado), indentado)
  assert.equal(legivel('não é json'), 'não é json')
})
