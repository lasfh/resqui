// Contas puras da barra de abas com requisições e mocks (selo, rótulo, dica,
// estado alterado, fechamento e reordenação).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { textosDe } from '../../src/i18n/index.ts'
import {
  abasNaoSalvas,
  atalhoDasAbas,
  destinoDoArraste,
  dicaDaAba,
  marcaDeAlterada,
  metodoDaAba,
  mostrarColecoes,
  rotuloDaAba,
} from '../../src/lib/barra-de-abas.ts'
import { mockCompleto } from '../../src/lib/mock-codigo.ts'
import { abaDeMockNovo, abaDoMock, idDeMockNovo, type AbaAberta, type MockTab, type Tab } from '../../src/lib/tabs.ts'
import type { Mock, RequestModel } from '../../src/lib/types.ts'
import { requisicao } from './apoio.ts'

const pt = textosDe('pt-BR')

function abaDeRequisicao(draft: RequestModel, saved: RequestModel | null = draft): Tab {
  return { id: draft.id, draft, saved, response: null, running: false, section: 'params' }
}

function mock(campos: Partial<Mock> = {}): Mock {
  return mockCompleto({
    id: 'm1',
    collectionId: 'col-1',
    name: 'Listar pedidos',
    method: 'POST',
    path: '/pedidos/{{id}}',
    status: 200,
    headers: [],
    enabled: true,
    position: 0,
    createdAt: '2026-12-15T10:00:00Z',
    updatedAt: '2026-12-15T10:00:00Z',
    ...campos,
  })
}

/** A aba de um mock salvo, com o rascunho dado por cima da versão salva. */
function abaDeMock(salvo: Mock, rascunho: Partial<Mock> = {}): MockTab {
  const aba = abaDoMock(salvo)
  return { ...aba, draft: { ...aba.draft, ...rascunho } }
}

test('o selo: o método da requisição (WS numa URL de socket, GQL num corpo GraphQL) e o do mock', () => {
  assert.equal(metodoDaAba(abaDeRequisicao(requisicao({ method: 'PUT' }))), 'PUT')
  assert.equal(metodoDaAba(abaDeRequisicao(requisicao({ method: 'GET', url: 'wss://eco.test/ws' }))), 'WS')
  assert.equal(metodoDaAba(abaDeRequisicao(requisicao({ method: 'POST', body: { mode: 'graphql' } }))), 'GQL')
  assert.equal(metodoDaAba(abaDeMock(mock({ method: 'DELETE' }))), 'DELETE')
  // Um mock não é WebSocket: o caminho dele não muda o selo.
  assert.equal(metodoDaAba(abaDeMock(mock({ method: 'GET', path: 'ws://x' }))), 'GET')
})

test('o rótulo: o nome; num mock sem nome, o caminho; sem os dois, "Mock"', () => {
  assert.equal(rotuloDaAba(abaDeRequisicao(requisicao({ name: 'Criar pedido' })), pt), 'Criar pedido')
  assert.equal(rotuloDaAba(abaDeMock(mock()), pt), 'Listar pedidos')
  assert.equal(rotuloDaAba(abaDeMock(mock(), { name: '   ' }), pt), '/pedidos/{{id}}')
  assert.equal(rotuloDaAba(abaDeMock(mock(), { name: '', path: ' ' }), pt), pt.navegacao.abas.mock)
})

test('a dica: coleção (quando há), nome, método e destino, e os atalhos; no mock, a palavra Mock', () => {
  const req = abaDeRequisicao(requisicao({ name: 'Criar', method: 'POST', url: 'https://api.test/x' }))
  assert.equal(dicaDaAba(req, pt), `Criar\nPOST https://api.test/x\n${pt.navegacao.abas.atalhos}`)
  assert.equal(dicaDaAba(req, pt, 'Loja'), `Loja / Criar\nPOST https://api.test/x\n${pt.navegacao.abas.atalhos}`)
  // Sem URL, só o método: a dica de sempre.
  const semUrl = abaDeRequisicao(requisicao({ name: 'Nova', method: 'GET', url: '' }))
  assert.equal(dicaDaAba(semUrl, pt), `Nova\nGET\n${pt.navegacao.abas.atalhos}`)

  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    const t = textosDe(idioma)
    const dica = dicaDaAba(abaDeMock(mock()), t, 'Loja')
    const [primeira, segunda, terceira] = dica.split('\n')
    assert.equal(primeira, 'Loja / Listar pedidos', idioma)
    assert.equal(segunda, t.navegacao.abas.dicaDoMock('POST', '/pedidos/{{id}}'), idioma)
    assert.match(segunda, /^Mock\b.*POST \/pedidos\/\{\{id\}\}$/, idioma)
    assert.equal(terceira, t.navegacao.abas.atalhos, idioma)
  }
})

test('a marca de alterada: nenhuma sem alteração; "alterada" só na requisição salva de coleção sincronizada', () => {
  const salva = requisicao()
  assert.equal(marcaDeAlterada(abaDeRequisicao(salva), pt, false), null)
  const editada = abaDeRequisicao({ ...salva, url: 'https://outra.test' }, salva)
  assert.equal(marcaDeAlterada(editada, pt, false), pt.comum.estados.naoSalva)
  assert.equal(marcaDeAlterada(editada, pt, true), pt.nucleo.sincronizada.alterada)
  // Rascunho nunca salvo, mesmo numa sincronizada: "não salva".
  const rascunho = abaDeRequisicao(requisicao({ id: 'draft:1' }), null)
  assert.equal(marcaDeAlterada(rascunho, pt, true), pt.comum.estados.naoSalva)

  // O mock: sem edição, nada; com edição ou nunca salvo, "não salva" — o
  // mock não mora no arquivo, então salvar existe mesmo na sincronizada.
  assert.equal(marcaDeAlterada(abaDeMock(mock()), pt, false), null)
  assert.equal(marcaDeAlterada(abaDeMock(mock(), { status: 404 }), pt, true), pt.comum.estados.naoSalva)
  assert.equal(marcaDeAlterada(abaDeMockNovo(idDeMockNovo(1), 'col-1'), pt, true), pt.comum.estados.naoSalva)
})

test('o nome da coleção aparece quando as abas, de qualquer tipo, são de mais de uma', () => {
  const daA = abaDeRequisicao(requisicao({ collectionId: 'A' }))
  const mockDaA = abaDeMock(mock({ collectionId: 'A' }))
  const mockDaB = abaDeMock(mock({ id: 'm2', collectionId: 'B' }))
  assert.equal(mostrarColecoes([]), false)
  assert.equal(mostrarColecoes([daA, mockDaA]), false)
  // Uma requisição de A e um mock de B: duas coleções.
  assert.equal(mostrarColecoes([daA, mockDaB]), true)
  assert.equal(mostrarColecoes([mockDaA, mockDaB]), true)
})

test('o "fechar todas" conta as abas de mock com trabalho não salvo, e só elas', () => {
  const abas: AbaAberta[] = [
    // Requisição salva e intacta: não conta.
    abaDeRequisicao(requisicao()),
    // Requisição editada: conta.
    abaDeRequisicao({ ...requisicao({ id: 'r2' }), url: 'https://x.test' }, requisicao({ id: 'r2' })),
    // Mock salvo e intacto: não conta.
    abaDeMock(mock()),
    // Mock salvo e editado: conta.
    abaDeMock(mock({ id: 'm2' }), { status: 500 }),
    // Mock novo em branco: não conta (fechar não perde nada).
    abaDeMockNovo(idDeMockNovo(1), 'col-1'),
    // Mock novo com caminho escrito: conta.
    abaDeMockNovo(idDeMockNovo(2), 'col-1', { path: '/clientes' }),
  ]
  assert.equal(abasNaoSalvas(abas), 3)
  assert.equal(abasNaoSalvas([]), 0)
})

test('arrastar: o destino é medido na lista sem a aba arrastada, entre os dois tipos', () => {
  // Barra: r1, mock:m1, r2, mock:novo:1
  const ids = ['r1', 'mock:m1', 'r2', 'mock:novo:1']
  // Soltar r1 depois de r2: sem r1, r2 está no índice 1, e r1 vai para o 2.
  assert.equal(destinoDoArraste(ids, 'r1', { indice: 2, depois: true }), 2)
  // Soltar r1 antes de r2: índice 1.
  assert.equal(destinoDoArraste(ids, 'r1', { indice: 2, depois: false }), 1)
  // Soltar o mock novo antes de r1: o começo.
  assert.equal(destinoDoArraste(ids, 'mock:novo:1', { indice: 0, depois: false }), 0)
  // Soltar mock:m1 depois do último: o fim.
  assert.equal(destinoDoArraste(ids, 'mock:m1', { indice: 3, depois: true }), 3)
  // Aba que não está mais na barra (fechada durante o arraste): nada a mover.
  assert.equal(destinoDoArraste(ids, 'r9', { indice: 0, depois: false }), null)
})

// --- os atalhos ---

/** Uma tecla com os modificadores dados, na forma que o atalho lê do evento. */
function tecla(key: string, mods: { alt?: boolean; shift?: boolean; ctrl?: boolean; meta?: boolean } = {}, code = '') {
  return {
    key,
    code,
    altKey: mods.alt ?? false,
    shiftKey: mods.shift ?? false,
    ctrlKey: mods.ctrl ?? false,
    metaKey: mods.meta ?? false,
  }
}

test('Ctrl/Cmd+S salva a aba da frente, de qualquer tipo', () => {
  for (const mod of [{ ctrl: true }, { meta: true }]) {
    assert.deepEqual(atalhoDasAbas(tecla('s', mod), { id: 'r1', mock: false }, 0), { acao: 'salvar', id: 'r1' })
    assert.deepEqual(atalhoDasAbas(tecla('S', mod), { id: 'mock:m1', mock: true }, 0), { acao: 'salvar', id: 'mock:m1' })
    assert.deepEqual(atalhoDasAbas(tecla('s', mod), { id: 'mock:novo:1', mock: true }, 0), {
      acao: 'salvar',
      id: 'mock:novo:1',
    })
  }
  // Sem aba, nada; sem o modificador, é só uma letra.
  assert.equal(atalhoDasAbas(tecla('s', { ctrl: true }), null, 0), null)
  assert.equal(atalhoDasAbas(tecla('s'), { id: 'r1', mock: false }, 0), null)
})

test('Ctrl/Cmd+Enter envia a requisição; no mock, fica para o painel do Testar', () => {
  assert.deepEqual(atalhoDasAbas(tecla('Enter', { ctrl: true }), { id: 'r1', mock: false }, 0), {
    acao: 'enviar',
    id: 'r1',
  })
  assert.deepEqual(atalhoDasAbas(tecla('Enter', { meta: true }), { id: 'r1', mock: false }, 0), {
    acao: 'enviar',
    id: 'r1',
  })
  // Null: a barra não toca no evento (nem o preventDefault), e quem está no
  // painel do mock pode tratá-lo.
  assert.equal(atalhoDasAbas(tecla('Enter', { ctrl: true }), { id: 'mock:m1', mock: true }, 0), null)
})

test('Alt+W fecha a da frente, dos dois tipos; Alt+Shift+W fecha todas, perguntando se há o que perder', () => {
  assert.deepEqual(atalhoDasAbas(tecla('w', { alt: true }, 'KeyW'), { id: 'mock:m1', mock: true }, 0), {
    acao: 'fechar',
    id: 'mock:m1',
  })
  assert.deepEqual(atalhoDasAbas(tecla('w', { alt: true }, 'KeyW'), { id: 'r1', mock: false }, 0), {
    acao: 'fechar',
    id: 'r1',
  })
  // No macOS, Alt+W dá "∑": vale a tecla apertada (code).
  assert.deepEqual(atalhoDasAbas(tecla('∑', { alt: true }, 'KeyW'), { id: 'r1', mock: false }, 0), {
    acao: 'fechar',
    id: 'r1',
  })
  // Alt+W sem aba: a tecla é das abas, mas não há o que fechar.
  assert.deepEqual(atalhoDasAbas(tecla('w', { alt: true }, 'KeyW'), null, 0), { acao: 'nada' })
  assert.deepEqual(atalhoDasAbas(tecla('W', { alt: true, shift: true }, 'KeyW'), { id: 'r1', mock: false }, 0), {
    acao: 'fecharTodas',
  })
  assert.deepEqual(atalhoDasAbas(tecla('W', { alt: true, shift: true }, 'KeyW'), { id: 'mock:m1', mock: true }, 2), {
    acao: 'confirmarFecharTodas',
  })
  // Com Ctrl ou Cmd junto, não é o atalho das abas.
  assert.equal(atalhoDasAbas(tecla('w', { alt: true, ctrl: true }, 'KeyW'), { id: 'r1', mock: false }, 0), null)
})
