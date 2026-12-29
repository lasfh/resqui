import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  calcularDestinoDoMovimento,
  contemNo,
  destinoDoDeslocamento,
  destinoParaRaiz,
  podeSoltarNo,
  requisicoesDaArvore,
  zonaDeSoltura,
} from '../../src/lib/tree.ts'
import type { TreeNode } from '../../src/lib/types.ts'

const pasta = (id: string, name: string, children: TreeNode[] = []): TreeNode => ({
  id,
  type: 'folder',
  name,
  parentId: null,
  position: 0,
  children,
})
const req = (id: string, name: string, method?: string): TreeNode => ({
  id,
  type: 'request',
  name,
  method,
  parentId: null,
  position: 0,
})

test('requisicoesDaArvore achata a árvore na ordem da tela, com o caminho de cada uma', () => {
  const arvore = [
    pasta('f1', 'Pedidos', [
      req('r1', 'Criar', 'POST'),
      pasta('f2', 'Itens', [req('r2', 'Criar', 'POST')]),
      req('r3', 'Listar', 'GET'),
    ]),
    req('r4', 'Saúde', 'GET'),
  ]

  assert.deepEqual(requisicoesDaArvore(arvore), [
    { id: 'r1', name: 'Criar', method: 'POST', pasta: 'Pedidos/', caminho: 'Pedidos/Criar' },
    // O mesmo nome em outra pasta: é o caminho que distingue as duas.
    { id: 'r2', name: 'Criar', method: 'POST', pasta: 'Pedidos/Itens/', caminho: 'Pedidos/Itens/Criar' },
    { id: 'r3', name: 'Listar', method: 'GET', pasta: 'Pedidos/', caminho: 'Pedidos/Listar' },
    { id: 'r4', name: 'Saúde', method: 'GET', pasta: '', caminho: 'Saúde' },
  ])
})

test('requisicoesDaArvore: pasta vazia não entra, e método ausente vira GET', () => {
  const arvore = [pasta('f1', 'Vazia'), { ...pasta('f2', 'Sem filhos'), children: undefined }, req('r1', 'Sem método')]

  assert.deepEqual(requisicoesDaArvore(arvore), [
    { id: 'r1', name: 'Sem método', method: 'GET', pasta: '', caminho: 'Sem método' },
  ])
  assert.deepEqual(requisicoesDaArvore([]), [])
})

const no = (
  id: string,
  type: 'folder' | 'request',
  parentId: string | null,
  position: number,
  children?: TreeNode[],
): TreeNode => ({ id, type, name: id, parentId, position, children })

test('contemNo e podeSoltarNo impedem ciclos em descendentes', () => {
  const neta = no('neta', 'folder', 'filha', 1, [])
  const filha = no('filha', 'folder', 'raiz', 1, [neta])
  const raiz = no('raiz', 'folder', null, 1, [filha])
  const outra = no('outra', 'folder', null, 2, [])

  assert.equal(contemNo(raiz, 'neta'), true)
  assert.equal(contemNo(raiz, 'outra'), false)
  assert.equal(podeSoltarNo(raiz, raiz), false)
  assert.equal(podeSoltarNo(raiz, filha), false)
  assert.equal(podeSoltarNo(raiz, neta), false)
  assert.equal(podeSoltarNo(raiz, outra), true)
  assert.equal(podeSoltarNo(neta, raiz), true)
})

test('zonaDeSoltura distingue bordas e miolo de pastas', () => {
  assert.equal(zonaDeSoltura(false, 0.2), 'before')
  assert.equal(zonaDeSoltura(false, 0.8), 'after')
  assert.equal(zonaDeSoltura(true, 0.1), 'before')
  assert.equal(zonaDeSoltura(true, 0.5), 'inside')
  assert.equal(zonaDeSoltura(true, 0.9), 'after')
})

test('calcularDestinoDoMovimento cobre reordenação, mistura, raiz e no-ops', () => {
  const sub = no('sub', 'folder', 'p1', 1, [no('rSub', 'request', 'sub', 1)])
  const r1 = no('r1', 'request', 'p1', 2)
  const r2 = no('r2', 'request', 'p1', 3)
  const p1 = no('p1', 'folder', null, 1, [sub, r1, r2])
  const rRaiz = no('rRaiz', 'request', null, 2)
  const arvore = [p1, rRaiz]

  // Mesmo nível: r2 antes de sub -> pos 1.
  assert.deepEqual(calcularDestinoDoMovimento(arvore, r2, sub, 'before'), {
    targetFolderId: 'p1',
    position: 1,
  })
  // Mesmo nível: r1 depois de r2 -> pos 3.
  assert.deepEqual(calcularDestinoDoMovimento(arvore, r1, r2, 'after'), {
    targetFolderId: 'p1',
    position: 3,
  })
  // No-op: r1 logo depois de sub já é a posição atual.
  assert.equal(calcularDestinoDoMovimento(arvore, r1, sub, 'after'), null)
  // No-op: soltar r2 dentro de p1 quando já é o último de p1.
  assert.equal(calcularDestinoDoMovimento(arvore, r2, p1, 'inside'), null)
  // Subpasta -> raiz antes de p1.
  assert.deepEqual(calcularDestinoDoMovimento(arvore, sub, p1, 'before'), {
    targetFolderId: null,
    position: 1,
  })
  // Requisição dentro de subpasta -> raiz depois de rRaiz.
  assert.deepEqual(calcularDestinoDoMovimento(arvore, sub.children![0], rRaiz, 'after'), {
    targetFolderId: null,
    position: 3,
  })
  // Bloqueia soltar pasta pai antes/dentro/depois de descendente.
  assert.equal(calcularDestinoDoMovimento(arvore, p1, sub, 'before'), null)
  // Bloqueia inside em requisição.
  assert.equal(calcularDestinoDoMovimento(arvore, rRaiz, r1, 'inside'), null)
})

test('destinoDoDeslocamento e destinoParaRaiz respeitam extremos', () => {
  const r1 = no('r1', 'request', 'p1', 1)
  const r2 = no('r2', 'request', 'p1', 2)
  const p1 = no('p1', 'folder', null, 1, [r1, r2])
  const arvore = [p1]

  assert.equal(destinoDoDeslocamento(arvore, r1, -1), null)
  assert.deepEqual(destinoDoDeslocamento(arvore, r1, 1), { targetFolderId: 'p1', position: 2 })
  assert.deepEqual(destinoDoDeslocamento(arvore, r2, -1), { targetFolderId: 'p1', position: 1 })
  assert.equal(destinoDoDeslocamento(arvore, r2, 1), null)

  assert.equal(destinoParaRaiz(arvore, p1), null)
  assert.deepEqual(destinoParaRaiz(arvore, r1, false), { targetFolderId: null, position: 2 })
  assert.deepEqual(destinoParaRaiz(arvore, r1, true), { targetFolderId: null, position: 1 })
})
