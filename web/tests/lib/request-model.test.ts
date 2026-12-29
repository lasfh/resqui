import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  mesmaRequisicao,
  normalizarRequisicao,
  paraEnvio,
} from '../../src/lib/request-model.ts'
import { emptyRequest, type Example, type RequestModel } from '../../src/lib/types.ts'
import { rascunhoAntigo, requisicao } from './apoio.ts'

test('normalizarRequisicao dá os padrões a um rascunho gravado antes dos campos novos', () => {
  const antigo = rascunhoAntigo()
  assert.equal('pathVariables' in antigo, false, 'o rascunho de apoio precisa vir sem o campo')

  const pronto = normalizarRequisicao(antigo)
  assert.deepEqual(pronto.pathVariables, [])
  assert.deepEqual(pronto.scripts, {})
  assert.deepEqual(pronto.examples, [])
  // O que já existia não muda de valor.
  assert.equal(pronto.name, antigo.name)
  assert.equal(pronto.url, antigo.url)
})

test('normalizarRequisicao preenche as listas e os objetos que faltarem', () => {
  // Uma requisição montada por outro programa pode vir só com o essencial.
  const pronto = normalizarRequisicao({ name: 'x', method: 'GET', url: 'h' })
  assert.deepEqual(pronto.headers, [])
  assert.deepEqual(pronto.query, [])
  assert.deepEqual(pronto.cookies, [])
  assert.deepEqual(pronto.options, {})
  assert.deepEqual(pronto.body, { mode: 'none' })
  assert.deepEqual(pronto.auth, { type: 'inherit' })
})

test('normalizarRequisicao troca modo e tipo em branco pelo padrão, sem perder o resto', () => {
  const zerada = {
    body: { mode: '', raw: '{"a":1}' },
    auth: { type: '', token: 'abc' },
  } as unknown as Partial<RequestModel>

  const pronto = normalizarRequisicao(zerada)
  assert.deepEqual(pronto.body, { mode: 'none', raw: '{"a":1}' })
  assert.deepEqual(pronto.auth, { type: 'inherit', token: 'abc' })
})

test('normalizarRequisicao não mexe no que veio escrito', () => {
  const cheia = requisicao({
    pathVariables: [{ key: 'id', value: '42', enabled: true }],
    scripts: { preRequest: 'pm.variables.set("a", 1)', test: 'pm.test("ok", () => {})' },
    examples: [{ id: 'e1', name: 'ok', status: 200, headers: [] }],
    description: 'Lista os pedidos.',
    body: { mode: 'graphql', graphql: { query: '{ pedidos { id } }' } },
    auth: { type: 'digest', username: 'u', params: { realm: 'r' } },
    options: { timeoutSeconds: 5 },
  })

  const pronto = normalizarRequisicao(cheia)
  assert.deepEqual(pronto, cheia)
  // Os campos preenchidos são os mesmos objetos, e não cópias.
  assert.equal(pronto.scripts, cheia.scripts)
  assert.equal(pronto.body, cheia.body)
  assert.equal(pronto.auth, cheia.auth)
})

test('normalizarRequisicao é idempotente e não altera a entrada', () => {
  const antigo = rascunhoAntigo()
  const copia = structuredClone(antigo)

  const uma = normalizarRequisicao(antigo)
  const duas = normalizarRequisicao(uma)

  assert.deepEqual(antigo, copia)
  assert.deepEqual(duas, uma)
})

test('uma requisição em branco já nasce com os padrões', () => {
  const nova = emptyRequest('col-1', null)
  assert.deepEqual(normalizarRequisicao(nova), nova)
})

test('paraEnvio tira só o que o servidor define e mantém os vazios escritos', () => {
  const enviada = paraEnvio(requisicao())
  assert.equal('createdAt' in enviada, false)
  assert.equal('updatedAt' in enviada, false)
  // O PUT do servidor mescla: é o vazio escrito que apaga o que estava salvo.
  assert.deepEqual(enviada.pathVariables, [])
  assert.deepEqual(enviada.scripts, {})
  assert.deepEqual(enviada.examples, [])
  assert.deepEqual(enviada.headers, [])
  assert.equal(enviada.id, 'req-1')
  assert.equal(enviada.collectionId, 'col-1')
})

test('mesmaRequisicao compara o conteúdo inteiro', async (t) => {
  const base = requisicao({
    headers: [{ key: 'Accept', value: 'application/json', enabled: true }],
    options: { timeoutSeconds: 5, followRedirects: false },
    auth: { type: 'bearer', token: 't' },
  })

  const casos: { nome: string; outra: Partial<RequestModel>; igual: boolean }[] = [
    { nome: 'cópia idêntica', outra: structuredClone(base), igual: true },
    { nome: 'nome diferente', outra: { ...base, name: 'Outro' }, igual: false },
    { nome: 'método diferente', outra: { ...base, method: 'POST' }, igual: false },
    { nome: 'URL diferente', outra: { ...base, url: base.url + '?a=1' }, igual: false },
    {
      nome: 'header com outro valor',
      outra: { ...base, headers: [{ key: 'Accept', value: 'text/plain', enabled: true }] },
      igual: false,
    },
    {
      nome: 'header desligado',
      outra: { ...base, headers: [{ key: 'Accept', value: 'application/json', enabled: false }] },
      igual: false,
    },
    {
      nome: 'linha em branco a mais',
      outra: { ...base, headers: [...base.headers, { key: '', value: '', enabled: true }] },
      igual: false,
    },
    {
      nome: 'ordem das linhas trocada',
      outra: {
        ...base,
        headers: [{ key: 'X', value: '1', enabled: true }, ...base.headers],
      },
      igual: false,
    },
    { nome: 'corpo diferente', outra: { ...base, body: { mode: 'raw', raw: '{}' } }, igual: false },
    { nome: 'token diferente', outra: { ...base, auth: { type: 'bearer', token: 'u' } }, igual: false },
    {
      nome: 'sobrescrita com outro valor',
      outra: { ...base, options: { timeoutSeconds: 6, followRedirects: false } },
      igual: false,
    },
    // Campos novos do modelo: nenhum deles está numa lista em lugar nenhum.
    {
      nome: 'variável de caminho',
      outra: { ...base, pathVariables: [{ key: 'id', value: '42', enabled: true }] },
      igual: false,
    },
    { nome: 'script de teste', outra: { ...base, scripts: { test: 'pm.test()' } }, igual: false },
    { nome: 'descrição', outra: { ...base, description: 'Lista.' }, igual: false },
    {
      nome: 'exemplo salvo',
      outra: { ...base, examples: [{ id: 'e', name: 'ok', status: 200, headers: [] }] },
      igual: false,
    },
    {
      nome: 'parâmetro de autenticação',
      outra: { ...base, auth: { type: 'bearer', token: 't', params: { realm: 'r' } } },
      igual: false,
    },
    {
      nome: 'campo que o tipo ainda nem conhece',
      outra: { ...base, protocolProfile: { strictSSL: false } } as Partial<RequestModel>,
      igual: false,
    },
  ]

  for (const caso of casos) {
    await t.test(caso.nome, () => {
      assert.equal(mesmaRequisicao(base, caso.outra), caso.igual)
      assert.equal(mesmaRequisicao(caso.outra, base), caso.igual, 'a comparação é simétrica')
    })
  }
})

test('mesmaRequisicao ignora identidade, lugar na árvore e datas', () => {
  const base = requisicao()
  const movida = requisicao({
    id: 'outro-id',
    collectionId: 'outra-colecao',
    folderId: 'pasta-9',
    position: 7,
    createdAt: '2027-05-05T00:00:00Z',
    updatedAt: '2027-05-06T00:00:00Z',
  })
  assert.equal(mesmaRequisicao(base, movida), true)
})

test('mesmaRequisicao trata vazio e ausente como a mesma coisa', async (t) => {
  const base = requisicao({ auth: { type: 'bearer' }, body: { mode: 'raw' } })

  const casos: { nome: string; outra: Partial<RequestModel> }[] = [
    { nome: 'rascunho antigo, sem os campos novos', outra: rascunhoAntigo(base) },
    { nome: 'texto digitado e apagado', outra: { ...base, auth: { type: 'bearer', token: '' } } },
    { nome: 'corpo esvaziado', outra: { ...base, body: { mode: 'raw', raw: '' } } },
    { nome: 'lista de campos esvaziada', outra: { ...base, body: { mode: 'raw', fields: [] } } },
    { nome: 'script esvaziado', outra: { ...base, scripts: { preRequest: '', test: '' } } },
    {
      nome: 'parâmetros esvaziados',
      outra: { ...base, auth: { type: 'bearer', params: {} } },
    },
    { nome: 'descrição em branco', outra: { ...base, description: '' } },
    {
      nome: 'sobrescrita desfeita',
      outra: { ...base, options: { timeoutSeconds: undefined } },
    },
    {
      nome: 'lista nula',
      outra: { ...base, cookies: null } as unknown as Partial<RequestModel>,
    },
  ]

  for (const caso of casos) {
    await t.test(caso.nome, () => {
      assert.equal(mesmaRequisicao(base, caso.outra), true)
    })
  }
})

test('mesmaRequisicao não confunde falso e zero com ausente', () => {
  // Numa sobrescrita de execução, `false` é uma escolha; ausente é herdar.
  const herdando = requisicao({ options: {} })
  assert.equal(
    mesmaRequisicao(herdando, requisicao({ options: { followRedirects: false } })),
    false,
  )
  assert.equal(mesmaRequisicao(herdando, requisicao({ options: { cookieJar: false } })), false)

  const semStatus = { id: 'e', name: 'ok', headers: [] } as unknown as Example
  assert.equal(
    mesmaRequisicao(
      requisicao({ examples: [{ ...semStatus, status: 0 }] }),
      requisicao({ examples: [semStatus] }),
    ),
    false,
  )
})

test('mesmaRequisicao não depende da ordem das chaves', () => {
  const a = requisicao({ options: { timeoutSeconds: 5, followRedirects: false } })
  const b = requisicao({ options: { followRedirects: false, timeoutSeconds: 5 } })
  assert.equal(mesmaRequisicao(a, b), true)

  // A mesma requisição com as chaves em outra ordem, como um JSON relido.
  const invertida = Object.fromEntries(Object.entries(a).reverse()) as RequestModel
  assert.equal(mesmaRequisicao(a, invertida), true)
})
