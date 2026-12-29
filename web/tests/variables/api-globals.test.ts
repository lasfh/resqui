import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import {
  NOME_PADRAO_DA_EXPORTACAO,
  apiGlobais,
  lerRelatoDeImportacao,
  listarDinamicas,
  nomeDoArquivo,
  paraEnvio,
} from '../../src/lib/api-globals.ts'
import type { KeyValue } from '../../src/lib/types.ts'

const fetchOriginal = globalThis.fetch
afterEach(() => {
  globalThis.fetch = fetchOriginal
})

/** Troca o fetch por um que grava o pedido e responde o que o teste mandar. */
function servidor(resposta: () => Response) {
  const pedidos: { url: string; init: RequestInit }[] = []
  globalThis.fetch = (async (url: string, init: RequestInit = {}) => {
    pedidos.push({ url, init })
    return resposta()
  }) as typeof fetch
  return pedidos
}

const json = (corpo: unknown, status = 200) =>
  new Response(JSON.stringify(corpo), { status, headers: { 'Content-Type': 'application/json' } })

test('paraEnvio manda só os campos do modelo, e secret só quando vale', () => {
  const sujas = [
    { key: 'a', value: '1', enabled: true, secret: false, extra: 'x' } as KeyValue,
    { key: 'b', value: '2', enabled: false, secret: true, description: '' },
    { key: 'c', value: '3', enabled: true, description: 'nota' },
  ]
  assert.deepEqual(paraEnvio(sujas), [
    { key: 'a', value: '1', enabled: true },
    { key: 'b', value: '2', enabled: false, secret: true },
    { key: 'c', value: '3', enabled: true, description: 'nota' },
  ])
})

test('save faz PUT /api/globals com {variables} e nada mais', async () => {
  const pedidos = servidor(() => json({ variables: [], updatedAt: '2026-01-01T00:00:00Z' }))
  await apiGlobais.save([{ key: 'k', value: 'v', enabled: true, secret: true }])
  assert.equal(pedidos[0].url, '/api/globals')
  assert.equal(pedidos[0].init.method, 'PUT')
  assert.deepEqual(JSON.parse(String(pedidos[0].init.body)), {
    variables: [{ key: 'k', value: 'v', enabled: true, secret: true }],
  })
})

test('patch usa a rota de mescla das globais', async () => {
  const pedidos = servidor(() => json({ name: 'Globals', variables: [] }))
  await apiGlobais.patch([{ key: 'k', value: 'v' }])
  assert.equal(pedidos[0].url, '/api/globals/variables')
  assert.equal(pedidos[0].init.method, 'PATCH')
  assert.deepEqual(JSON.parse(String(pedidos[0].init.body)), { variables: [{ key: 'k', value: 'v' }] })
})

test('importar sobe o arquivo como veio e lê o relato', async () => {
  const arquivo = '{"name":"Globals","values":[],"_postman_variable_scope":"globals"}'
  const pedidos = servidor(() =>
    json({
      globals: { variables: [{ key: 'a', value: '1', enabled: true }], updatedAt: 'agora' },
      report: { warnings: [{ code: 'variable.unnamed', message: '1 variável sem nome foi ignorada.' }], created: ['a'] },
    }),
  )
  const r = await apiGlobais.importar(arquivo)
  assert.equal(pedidos[0].url, '/api/globals/import')
  assert.equal(pedidos[0].init.method, 'POST')
  assert.equal(pedidos[0].init.body, arquivo)
  assert.deepEqual(r.globals.variables, [{ key: 'a', value: '1', enabled: true }])
  assert.deepEqual(r.avisos, [{ code: 'variable.unnamed', message: '1 variável sem nome foi ignorada.' }])
  assert.deepEqual(r.relato, { created: ['a'] })
})

test('importar recusado mostra a mensagem do servidor', async () => {
  servidor(() => json({ error: 'este arquivo é de ambiente do Postman, não de variáveis globais' }, 400))
  await assert.rejects(apiGlobais.importar('{}'), /não de variáveis globais/)
})

test('exportar devolve o texto como veio e o nome do arquivo', async () => {
  const corpo = '{\n  "name": "Globals"\n}'
  servidor(
    () =>
      new Response(corpo, {
        headers: { 'Content-Disposition': 'attachment; filename="Resqui.postman_globals.json"' },
      }),
  )
  assert.deepEqual(await apiGlobais.exportar(), { nome: 'Resqui.postman_globals.json', conteudo: corpo })
})

test('listarDinamicas lê {names}', async () => {
  servidor(() => json({ names: ['$guid', '$timestamp', 5] }))
  assert.deepEqual(await listarDinamicas(), ['$guid', '$timestamp'])
})

test('lerRelatoDeImportacao aceita as formas que o servidor pode mandar', async (t) => {
  const casos: [string, unknown, ReturnType<typeof lerRelatoDeImportacao>][] = [
    ['sem relato', undefined, { avisos: [], relato: {} }],
    ['nulo', null, { avisos: [], relato: {} }],
    ['frases soltas', ['um aviso'], { avisos: [{ code: '', message: 'um aviso' }], relato: {} }],
    [
      'detalhes valem mais que as frases',
      { warnings: ['frase'], warningDetails: [{ code: 'c', path: 'p', message: 'm' }] },
      { avisos: [{ code: 'c', path: 'p', message: 'm' }], relato: {} },
    ],
    [
      'mescla com listas vazias e lixo',
      { created: ['a'], overwritten: [], removed: 'x', unchanged: [1], filled: ['b'] },
      { avisos: [], relato: { created: ['a'], filled: ['b'] } },
    ],
    ['aviso sem mensagem é ignorado', { warnings: [{ code: 'x' }, 3] }, { avisos: [], relato: {} }],
  ]
  for (const [nome, entrada, quer] of casos) {
    await t.test(nome, () => assert.deepEqual(lerRelatoDeImportacao(entrada), quer))
  }
})

test('nomeDoArquivo fica só com o nome, e cai no padrão quando não há', () => {
  assert.equal(nomeDoArquivo(null), NOME_PADRAO_DA_EXPORTACAO)
  assert.equal(nomeDoArquivo('attachment'), NOME_PADRAO_DA_EXPORTACAO)
  assert.equal(nomeDoArquivo('attachment; filename=g.json'), 'g.json')
  assert.equal(nomeDoArquivo("attachment; filename*=UTF-8''glob%C3%A3o.json"), 'globão.json')
  assert.equal(nomeDoArquivo('attachment; filename="../../etc/passwd"'), 'passwd')
  assert.equal(nomeDoArquivo('attachment; filename="pasta\\\\x.json"'), 'x.json')
})

test('agruparAvisos junta pelo código, na ordem do primeiro', async () => {
  const { agruparAvisos } = await import('../../src/lib/api-globals.ts')
  assert.deepEqual(
    agruparAvisos([
      { code: 'a', message: 'um' },
      { code: '', message: 'solto' },
      { code: 'b', path: 'x/y', message: 'dois' },
      { code: 'a', message: 'três' },
      { code: '', message: 'outro solto' },
    ]),
    [
      { code: 'a', mensagens: ['um', 'três'] },
      { code: '', mensagens: ['solto'] },
      { code: 'b', mensagens: ['x/y: dois'] },
      { code: '', mensagens: ['outro solto'] },
    ],
  )
})
