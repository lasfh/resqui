// O que vai para a bancada precisa ser aceito pelo servidor e evitar peso
// desnecessário: uma recusa no PUT impede salvar a bancada de todas as abas.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ApiError } from '../../src/lib/api.ts'
import { mockCompleto } from '../../src/lib/mock-codigo.ts'
import {
  abaDeMockNovo,
  idDaAbaDeMock,
  mesclarMock,
  paraBancada,
  reconciliarAbasDeMock,
  restaurarAbaDeMock,
  testeVazio,
  type MockTab,
} from '../../src/lib/tabs.ts'
import type { Mock, OpenTab, RequestModel } from '../../src/lib/types.ts'
import { restaurarAbas } from '../../src/hooks/workspace/restauracao.ts'
import { requisicao } from './apoio.ts'

/** Um mock salvo como o servidor o devolve. */
function mockDoServidor(campos: Partial<Mock> = {}): Mock {
  return {
    id: 'm1',
    collectionId: 'col-1',
    name: 'Pedido achado',
    method: 'GET',
    path: '/pedidos/{{id}}',
    status: 200,
    headers: [],
    body: '{"id":1}',
    contentType: 'application/json',
    enabled: true,
    position: 1,
    createdAt: '2026-12-01T10:00:00Z',
    updatedAt: '2026-12-01T10:00:00Z',
    ...campos,
  }
}

/** A aba de um mock salvo, com o rascunho dado por cima do salvo. */
function abaDoSalvo(salvo: Mock, rascunho: Partial<Mock> = {}): MockTab {
  return {
    kind: 'mock',
    id: idDaAbaDeMock(salvo.id),
    draft: mockCompleto({ ...salvo, ...rascunho }),
    saved: mockCompleto(salvo),
    teste: testeVazio(),
  }
}

const nuncaNovo = () => assert.fail('a aba não deveria virar mock novo')

test('paraBancada: os inteiros do mock vão inteiros — o servidor recusa 1.5 e 1e21, e a bancada inteira deixaria de ser gravada', () => {
  const salvo = mockDoServidor()
  const abas = [
    // Um atraso digitado com vírgula (o campo é type="number") e um status fora de faixa.
    abaDoSalvo(salvo, { delayMs: 1.5, status: 1e21 }),
    abaDeMockNovo('mock:novo:1', 'col-1', { delayMs: 250.7, status: Number.NaN, path: '/x' }),
  ]
  const bancada = paraBancada(abas, null)
  for (const aba of bancada.tabs) {
    const m = aba.mock
    assert.ok(m)
    for (const campo of ['status', 'delayMs', 'position'] as const) {
      const valor = m[campo] ?? 0
      assert.ok(Number.isSafeInteger(valor), `${aba.id}.${campo} = ${valor}`)
      // E o texto que vai no PUT também é de um inteiro (nada de 1e+21).
      assert.match(JSON.stringify(valor), /^-?\d+$/, `${aba.id}.${campo}`)
    }
  }
  assert.equal(bancada.tabs[0].mock?.delayMs, 1)
  assert.equal(bancada.tabs[1].mock?.delayMs, 250)
  // O rascunho da tela não muda: só o que vai para a bancada.
  assert.equal(abas[0].draft.delayMs, 1.5)
  // A diferença continua sendo edição: a aba vai como alterada.
  assert.equal(bancada.tabs[0].dirty, true)
})

test('paraBancada: a aba de mock sem edição vai sem corpo nem código; a alterada e a nova vão inteiras', () => {
  const corpoGrande = 'x'.repeat(256 << 10)
  const fixo = mockDoServidor({ body: corpoGrande })
  const comCodigo = mockDoServidor({ id: 'm2', kind: 'code', code: 'function handle() { return { status: 204 } }' })
  const limpa = abaDoSalvo(fixo)
  const limpaComCodigo = abaDoSalvo(comCodigo)
  const alterada = abaDoSalvo(fixo, { name: 'Renomeado' })
  const nova = abaDeMockNovo('mock:novo:1', 'col-1', { body: corpoGrande, kind: 'code', code: 'function handle() {}' })
  const bancada = paraBancada([limpa, limpaComCodigo, alterada, nova], 'mock:m1')

  // Sem edição, ao reabrir vale a versão do servidor (restaurarAbaDeMock):
  // o corpo guardado não serviria para nada, e pesaria em cada gravação.
  const [gLimpa, gComCodigo, gAlterada, gNova] = bancada.tabs
  assert.equal(gLimpa.dirty, undefined)
  assert.equal(gLimpa.mock?.body, '')
  assert.equal(gLimpa.mock?.code, '')
  assert.equal(gLimpa.mock?.id, 'm1')
  assert.equal(gLimpa.mock?.collectionId, 'col-1')
  assert.equal(gComCodigo.mock?.code, '')
  assert.equal(gComCodigo.mock?.kind, 'code')
  // Com edição, e no mock nunca salvo, o rascunho é o que volta: vai inteiro.
  assert.equal(gAlterada.dirty, true)
  assert.equal(gAlterada.mock?.body, corpoGrande)
  assert.equal(gNova.mock?.body, corpoGrande)
  assert.equal(gNova.mock?.code, 'function handle() {}')
  assert.ok(JSON.stringify(bancada).length < 3 * corpoGrande.length)

  // E a aba sem edição reabre com tudo, do servidor.
  const reaberta = restaurarAbaDeMock(gLimpa as OpenTab, fixo, nuncaNovo)
  assert.ok(reaberta)
  assert.equal(reaberta.draft.body, corpoGrande)
  const reabertaComCodigo = restaurarAbaDeMock(gComCodigo as OpenTab, comCodigo, nuncaNovo)
  assert.equal(reabertaComCodigo?.draft.code, comCodigo.code)
})

test('reconciliarAbasDeMock: uma versão mais velha só nos nanossegundos também não volta a aba atrás', () => {
  const salvo = mockDoServidor({ updatedAt: '2026-12-02T10:00:00.500000002Z', body: 'v2' })
  const aba = abaDoSalvo(salvo)
  const velha = mockDoServidor({ updatedAt: '2026-12-02T10:00:00.500000001Z', body: 'v1' })
  assert.equal(reconciliarAbasDeMock([aba], new Map([['m1', velha]]), nuncaNovo).abas[0], aba)
})

test('mesclarMock: a identidade, a posição e as datas são sempre as do servidor, mesmo num rascunho atrasado', () => {
  const antes = mockCompleto(mockDoServidor())
  const novo = mockCompleto(mockDoServidor({ position: 3, updatedAt: '2026-12-02T00:00:00Z' }))
  const atrasado = { ...antes, position: 9, createdAt: '2020-01-01T00:00:00Z', body: 'da pessoa' }
  const mescla = mesclarMock(novo, atrasado, antes)
  assert.equal(mescla.position, 3)
  assert.equal(mescla.createdAt, novo.createdAt)
  assert.equal(mescla.updatedAt, novo.updatedAt)
  assert.equal(mescla.body, 'da pessoa')
})

test('restaurarAbas: aba de um tipo que esta versão não conhece não volta, nem como requisição', async () => {
  const pedidos: string[] = []
  const api = {
    requests: {
      get: async (id: string): Promise<RequestModel> => {
        pedidos.push(id)
        return requisicao({ id })
      },
    },
    mocks: {
      get: async (id: string): Promise<Mock> => {
        throw new ApiError(`não achou ${id}`, 404)
      },
    },
  }
  const req = requisicao({ id: 'r1' })
  const salvas: OpenTab[] = [
    { id: 'fluxo:1', kind: 'fluxo' as never, draft: requisicao({ id: 'fluxo:1' }) },
    { id: 'r1', draft: req },
  ]
  const { abas } = await restaurarAbas(api, salvas, new Set())
  assert.deepEqual(
    abas.map((a) => a.id),
    ['r1'],
  )
  assert.deepEqual(pedidos, ['r1'])
})
