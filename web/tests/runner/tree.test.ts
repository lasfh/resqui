import assert from 'node:assert/strict'
import { test } from 'node:test'
import { pastasDaArvore, requisicoesDaArvore, requisicoesDoEscopo } from '../../src/lib/tree.ts'
import type { TreeNode } from '../../src/lib/types.ts'

const pasta = (id: string, name: string, children: TreeNode[] = []): TreeNode => ({
  id,
  type: 'folder',
  name,
  parentId: null,
  position: 0,
  children,
})
const req = (id: string, name: string, method = 'GET'): TreeNode => ({
  id,
  type: 'request',
  name,
  method,
  parentId: null,
  position: 0,
})

// Pastas e requisições misturadas no mesmo nível, como a tela as mostra.
const arvore: TreeNode[] = [
  req('r0', 'Saúde'),
  pasta('f1', 'Pedidos', [
    req('r1', 'Criar', 'POST'),
    pasta('f2', 'Itens', [req('r2', 'Criar', 'POST'), req('r3', 'Listar')]),
    req('r4', 'Listar'),
  ]),
  pasta('f3', 'Vazia'),
  req('r5', 'Sair', 'DELETE'),
]

test('requisicoesDoEscopo sem pasta é a coleção inteira, em profundidade e na ordem da tela', () => {
  assert.deepEqual(
    requisicoesDoEscopo(arvore, null).map((r) => r.id),
    ['r0', 'r1', 'r2', 'r3', 'r4', 'r5'],
  )
  assert.deepEqual(requisicoesDoEscopo(arvore, null), requisicoesDaArvore(arvore))
})

test('requisicoesDoEscopo de uma pasta traz só o que está dentro, com o caminho desde a coleção', () => {
  assert.deepEqual(requisicoesDoEscopo(arvore, 'f2'), [
    { id: 'r2', name: 'Criar', method: 'POST', pasta: 'Pedidos/Itens/', caminho: 'Pedidos/Itens/Criar' },
    { id: 'r3', name: 'Listar', method: 'GET', pasta: 'Pedidos/Itens/', caminho: 'Pedidos/Itens/Listar' },
  ])
  assert.deepEqual(
    requisicoesDoEscopo(arvore, 'f1').map((r) => r.caminho),
    ['Pedidos/Criar', 'Pedidos/Itens/Criar', 'Pedidos/Itens/Listar', 'Pedidos/Listar'],
  )
})

test('requisicoesDoEscopo de pasta vazia ou que não existe é lista vazia, nunca a coleção', () => {
  assert.deepEqual(requisicoesDoEscopo(arvore, 'f3'), [])
  assert.deepEqual(requisicoesDoEscopo(arvore, 'apagada'), [])
  // Um id de requisição não é escopo.
  assert.deepEqual(requisicoesDoEscopo(arvore, 'r1'), [])
})

test('pastasDaArvore lista as pastas em profundidade, com caminho, nível e contagem', () => {
  assert.deepEqual(pastasDaArvore(arvore), [
    { id: 'f1', name: 'Pedidos', caminho: 'Pedidos', nivel: 0, requisicoes: 4 },
    { id: 'f2', name: 'Itens', caminho: 'Pedidos/Itens', nivel: 1, requisicoes: 2 },
    { id: 'f3', name: 'Vazia', caminho: 'Vazia', nivel: 0, requisicoes: 0 },
  ])
  assert.deepEqual(pastasDaArvore([]), [])
})
