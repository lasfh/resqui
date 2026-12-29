// Operações de workspace com abas de mock sem React (API simulada):
// restauração da bancada mista, conciliação, gravação e servidor da coleção.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ApiError } from '../../src/lib/api.ts'
import { MANIPULADOR_INICIAL, MAX_BYTES_DO_CODIGO, mockCompleto } from '../../src/lib/mock-codigo.ts'
import {
  abaDeMockNovo,
  abaDepoisDeSalvar,
  abaDoMock,
  mockAlterado,
  recusaDoSalvar,
  testeVazio,
  type AbaAberta,
  type MockTab,
  type Tab,
} from '../../src/lib/tabs.ts'
import type { Mock, MockServer, OpenTab, RequestModel } from '../../src/lib/types.ts'
import { gravarMockDaAba, leitorDaMaisNova, servidorPronto, versoesDosMocks } from '../../src/hooks/workspace/abas-de-mock.ts'
import { restaurarAbas } from '../../src/hooks/workspace/restauracao.ts'
import { requisicao } from '../lib/apoio.ts'

function mock(campos: Partial<Mock> = {}): Mock {
  return {
    id: 'm1',
    collectionId: 'col-1',
    name: 'Pedido achado',
    method: 'GET',
    path: '/pedidos/{{id}}',
    status: 200,
    headers: [],
    body: '{}',
    contentType: 'application/json',
    enabled: true,
    position: 1,
    createdAt: '2026-12-01T10:00:00Z',
    updatedAt: '2026-12-01T10:00:00Z',
    ...campos,
  }
}

/**
 * Uma API falsa: responde do que tem, 404 do que não tem, e a falha marcada
 * para o id em `falhas`. Anota cada chamada, para o teste conferir o que foi
 * pedido — e o que não foi.
 */
function apiFalsa({
  mocks = [] as Mock[],
  requisicoes = [] as RequestModel[],
  falhas = {} as Record<string, number>,
  servidor = { running: false } as Partial<MockServer>,
} = {}) {
  const chamadas: string[] = []
  const achar = <T extends { id: string }>(lista: T[], id: string): T => {
    if (falhas[id]) throw new ApiError('falha', falhas[id])
    const achado = lista.find((x) => x.id === id)
    if (!achado) throw new ApiError('não achou', 404)
    return structuredClone(achado)
  }
  return {
    chamadas,
    requests: {
      get: async (id: string) => {
        chamadas.push(`requests.get ${id}`)
        return achar(requisicoes, id)
      },
    },
    mocks: {
      get: async (id: string) => {
        chamadas.push(`mocks.get ${id}`)
        return achar(mocks, id)
      },
      create: async (collectionId: string, data: Partial<Mock>) => {
        chamadas.push(`mocks.create ${collectionId} ${JSON.stringify(data)}`)
        // O servidor dá a identidade e saneia; omite os campos vazios.
        return { ...mock(), ...data, id: 'novo-id', collectionId, contentType: data.contentType || 'application/json' }
      },
      update: async (id: string, data: Partial<Mock>) => {
        chamadas.push(`mocks.update ${id} ${JSON.stringify(data)}`)
        return { ...achar(mocks, id), ...data, id, updatedAt: '2026-12-02T00:00:00Z' }
      },
    },
    mockServer: {
      get: async (collectionId: string) => {
        chamadas.push(`mockServer.get ${collectionId}`)
        return { enabled: false, collectionId, port: 8081, url: '', routes: [], ...servidor } as MockServer
      },
      update: async (collectionId: string, data: Partial<MockServer>) => {
        chamadas.push(`mockServer.update ${collectionId} ${JSON.stringify(data)}`)
        return { enabled: true, collectionId, port: 8081, running: true, url: 'http://127.0.0.1:8081', routes: [] } as MockServer
      },
    },
  }
}

const nada = new Set<string>()

test('restaurarAbas: a bancada mista volta na ordem, cada aba pela sua regra', async () => {
  const req = requisicao()
  const mudouPorFora = mock({ id: 'a', body: 'do servidor', updatedAt: '2026-12-02T00:00:00Z' })
  const editado = mock({ id: 'b' })
  const api = apiFalsa({ mocks: [mudouPorFora, editado], requisicoes: [req], falhas: { e: 500 } })
  const salvas: OpenTab[] = [
    { id: 'req-1', draft: req, section: 'headers' },
    { id: 'mock:a', kind: 'mock', mock: mock({ id: 'a', body: 'velho' }) },
    { id: 'draft:4', draft: requisicao({ id: 'draft:4', url: 'http://x' }) },
    { id: 'mock:b', kind: 'mock', mock: { ...editado, body: 'da pessoa' }, dirty: true },
    { id: 'mock:novo:2', kind: 'mock', mock: mockCompleto({ name: 'novo', path: '/n', collectionId: 'col-1' }) },
    { id: 'mock:c', kind: 'mock', mock: mock({ id: 'c', name: 'Sumiu com edição' }), dirty: true },
    { id: 'mock:d', kind: 'mock', mock: mock({ id: 'd' }) },
    { id: 'mock:e', kind: 'mock', mock: mock({ id: 'e' }), dirty: true },
    { id: 'x', kind: 'fluxo' as never, draft: req },
    { id: 'sem-rascunho' },
  ]
  const r = await restaurarAbas(api, salvas, nada)
  assert.deepEqual(
    r.abas.map((a) => a.id),
    ['req-1', 'mock:a', 'draft:4', 'mock:b', 'mock:novo:2', 'mock:novo:3'],
  )
  assert.equal((r.abas[0] as Tab).section, 'headers')
  // Sem edição: a versão do servidor. Com edição: o rascunho guardado.
  const a = r.abas[1] as MockTab
  assert.equal(a.draft.body, 'do servidor')
  assert.equal(mockAlterado(a), false)
  const b = r.abas[3] as MockTab
  assert.equal(b.draft.body, 'da pessoa')
  assert.equal(mockAlterado(b), true)
  // O mock que sumiu com edição vira mock novo, com o número seguinte ao maior guardado.
  const c = r.abas[5] as MockTab
  assert.equal(c.saved, null)
  assert.equal(c.draft.name, 'Sumiu com edição')
  assert.deepEqual(r.mocksSoltos, ['Sumiu com edição'])
  assert.equal(r.renomeadas.get('mock:c'), 'mock:novo:3')
  // Sem edição, o que sumiu sai calado; a falha que não é 404 também tira a aba.
  assert.deepEqual(r.saidas, [])
  // O mock novo não é lido do servidor: não existe lá.
  assert.ok(!api.chamadas.some((c) => c.includes('novo')))
  assert.deepEqual(
    api.chamadas.filter((c) => c.startsWith('mocks.get')).sort(),
    ['mocks.get a', 'mocks.get b', 'mocks.get c', 'mocks.get d', 'mocks.get e'],
  )
})

test('restaurarAbas: a bancada antiga, sem os campos novos, volta como sempre voltou', async () => {
  const req = requisicao()
  const api = apiFalsa({ requisicoes: [req] })
  const r = await restaurarAbas(
    api,
    [
      { id: 'req-1', draft: { ...req, url: 'https://editada.test' }, dirty: true },
      { id: 'draft:1', draft: requisicao({ id: 'draft:1' }) },
    ],
    nada,
  )
  assert.deepEqual(
    r.abas.map((a) => a.id),
    ['req-1', 'draft:1'],
  )
  assert.equal((r.abas[0] as Tab).draft.url, 'https://editada.test')
  assert.equal((r.abas[0] as Tab).saved?.url, req.url)
  assert.ok(r.abas.every((a) => a.kind === undefined))
  assert.deepEqual(api.chamadas, ['requests.get req-1'])
})

test('restaurarAbas: na coleção sincronizada, a requisição que saiu do arquivo segue a regra de antes', async () => {
  const api = apiFalsa()
  const r = await restaurarAbas(
    api,
    [
      { id: 'r1', draft: requisicao({ id: 'r1', name: 'Limpa' }) },
      { id: 'r2', draft: requisicao({ id: 'r2', name: 'Editada' }), dirty: true },
    ],
    new Set(['col-1']),
  )
  assert.deepEqual(r.saidas, ['Limpa'])
  assert.deepEqual(r.soltas, ['Editada'])
  assert.deepEqual(
    r.abas.map((a) => a.id),
    ['draft:1'],
  )
  assert.equal(r.renomeadas.get('r2'), 'draft:1')
})

test('versoesDosMocks: da lista quando está nela; relido quando não está; só o 404 diz que saiu', async () => {
  const naLista = mock({ id: 'a', status: 201 })
  const foraDaLista = mock({ id: 'b', status: 202 })
  const api = apiFalsa({ mocks: [foraDaLista], falhas: { d: 500 } })
  const abas: AbaAberta[] = [
    { id: 'req-1', draft: requisicao(), saved: requisicao(), response: null, running: false, section: 'params' },
    abaDoMock(mock({ id: 'a' })),
    abaDoMock(mock({ id: 'b' })),
    abaDoMock(mock({ id: 'c' })),
    abaDoMock(mock({ id: 'd' })),
    abaDoMock(mock({ id: 'e', collectionId: 'col-2' })),
    abaDeMockNovo('mock:novo:1', 'col-1'),
  ]
  const versoes = await versoesDosMocks(api, abas, 'col-1', [naLista])
  assert.deepEqual([...versoes.keys()].sort(), ['a', 'b', 'c'])
  assert.equal(versoes.get('a'), naLista)
  assert.equal(versoes.get('b')?.status, 202)
  assert.equal(versoes.get('c'), null)
  // O que está na lista não é relido; o de outra coleção e o novo, nem lidos.
  assert.deepEqual(
    api.chamadas.sort(),
    ['mocks.get b', 'mocks.get c', 'mocks.get d'],
  )
})

test('recusaDoSalvar: nome vazio ou repetido, caminho vazio e código acima do teto; o código que sobrou num mock fixo não conta', () => {
  const grande = 'x'.repeat(MAX_BYTES_DO_CODIGO + 1)
  const existentes = [{ id: 'm1', name: 'Existente' }]
  assert.equal(recusaDoSalvar(mockCompleto({ name: '   ', path: '/a' }), existentes), 'nome')
  assert.equal(recusaDoSalvar(mockCompleto({ id: 'm2', name: ' Existente ', path: '/a' }), existentes), 'nomeRepetido')
  assert.equal(recusaDoSalvar(mockCompleto({ id: 'm1', name: 'Existente', path: '/a' }), existentes), null)
  assert.equal(recusaDoSalvar(mockCompleto({ name: 'm', path: '  ' }), existentes), 'caminho')
  assert.equal(recusaDoSalvar(mockCompleto({ name: 'm', path: '/a', kind: 'code', code: grande }), existentes), 'codigo')
  assert.equal(recusaDoSalvar(mockCompleto({ name: 'm', path: '/a', kind: '', code: grande }), existentes), null)
  assert.equal(recusaDoSalvar(mockCompleto({ name: 'm', path: '/a', kind: 'code', code: MANIPULADOR_INICIAL }), existentes), null)
})

test('gravarMockDaAba: cria o mock novo na coleção dele; atualiza o salvo com o corpo do Salvar', async () => {
  const api = apiFalsa({ mocks: [mock({ id: 'm1' })] })
  const novo = abaDeMockNovo('mock:novo:1', 'col-7', { path: '/pedidos', code: 'sobra de quando era código' })
  const criado = await gravarMockDaAba(api, novo)
  assert.equal(criado.id, 'novo-id')
  assert.equal(criado.collectionId, 'col-7')
  // Completo: os campos que o servidor omite chegam com o valor vazio.
  assert.equal(criado.kind, '')
  assert.match(api.chamadas[0], /^mocks\.create col-7 /)
  // O código que sobrou num mock de resposta fixa não vai.
  assert.doesNotMatch(api.chamadas[0], /sobra|"kind"|"code"/)

  const salvo = abaDoMock(mock({ id: 'm1', kind: 'code', code: MANIPULADOR_INICIAL }))
  const voltouAFixa: MockTab = { ...salvo, draft: { ...salvo.draft, kind: '' } }
  const atualizado = await gravarMockDaAba(api, voltouAFixa)
  assert.equal(atualizado.updatedAt, '2026-12-02T00:00:00Z')
  // De código para fixa: o tipo vazio e o código vazio vão juntos (paraEnvioDoMock).
  assert.match(api.chamadas[1], /^mocks\.update m1 .*"kind":"","code":""/)
})

test('abaDepoisDeSalvar: o rascunho vira o gravado; o que se digitou durante o pedido fica', () => {
  const novo = abaDeMockNovo('mock:novo:1', 'col-1', { path: '/a' })
  const salvo = mockCompleto(mock({ id: 'm9', path: '/a' }))
  const depois = abaDepoisDeSalvar(novo, novo.draft, salvo)
  assert.equal(depois.id, 'mock:m9')
  assert.equal(depois.draft, salvo)
  assert.equal(depois.saved, salvo)
  assert.deepEqual(depois.teste, testeVazio())

  // A pessoa continuou digitando enquanto o pedido ia: a aba fica alterada,
  // com a identidade do mock gravado.
  const digitada: MockTab = { ...novo, draft: { ...novo.draft, path: '/ab' } }
  const comDigitacao = abaDepoisDeSalvar(digitada, novo.draft, salvo)
  assert.equal(comDigitacao.draft.path, '/ab')
  assert.equal(comDigitacao.draft.id, 'm9')
  assert.equal(comDigitacao.draft.createdAt, salvo.createdAt)
  assert.equal(mockAlterado(comDigitacao), true)
})

test('servidorPronto: liga o servidor da coleção só quando ele não está no ar', async () => {
  const noAr = apiFalsa({ servidor: { running: true, url: 'http://127.0.0.1:9000' } })
  assert.equal((await servidorPronto(noAr, 'col-2')).url, 'http://127.0.0.1:9000')
  assert.deepEqual(noAr.chamadas, ['mockServer.get col-2'])

  const desligado = apiFalsa()
  assert.equal((await servidorPronto(desligado, 'col-2')).url, 'http://127.0.0.1:8081')
  assert.deepEqual(desligado.chamadas, ['mockServer.get col-2', 'mockServer.update col-2 {"enabled":true}'])
})

test('leitorDaMaisNova: só a leitura começada por último chega; a falha de uma superada não sobe', async () => {
  const ler = leitorDaMaisNova()
  let soltarPrimeira: (v: string) => void = () => {}
  const primeira = ler(() => new Promise<string>((ok) => (soltarPrimeira = ok)))
  const segunda = ler(async () => 'nova')
  assert.deepEqual(await segunda, { valor: 'nova' })
  // A de antes responde depois: chega tarde, e é descartada.
  soltarPrimeira('velha')
  assert.equal(await primeira, null)
  // Falhou uma que já tinha sido superada: nada a avisar.
  let falharTerceira: (e: Error) => void = () => {}
  const terceira = ler(() => new Promise<string>((_, falha) => (falharTerceira = falha)))
  const quarta = ler(async () => 'quarta')
  falharTerceira(new Error('rede'))
  assert.equal(await terceira, null)
  assert.deepEqual(await quarta, { valor: 'quarta' })
  // A falha da mais nova sobe, para quem leu avisar.
  await assert.rejects(ler(async () => Promise.reject(new Error('fora do ar'))), /fora do ar/)
})
