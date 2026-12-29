import assert from 'node:assert/strict'
import { describe, it } from 'node:test'
import {
  achatarArvoreDeRequisicoes,
  agruparItensDaPaleta,
  filtrarItensDaPaleta,
  type ItemDaPaleta,
} from '../../src/lib/paleta-de-comandos.ts'
import type { TreeNode } from '../../src/lib/types.ts'

describe('paleta-de-comandos', () => {
  it('achata a árvore preservando o caminho das pastas', () => {
    const tree: TreeNode[] = [
      {
        type: 'folder',
        id: 'f1',
        name: 'Auth',
        parentId: null,
        position: 1,
        children: [
          { type: 'request', id: 'r1', name: 'Login', method: 'POST', parentId: 'f1', position: 1 },
        ],
      },
      { type: 'request', id: 'r2', name: 'Saúde', method: 'GET', parentId: null, position: 2 },
    ]
    const reqs = achatarArvoreDeRequisicoes(tree)
    assert.deepEqual(reqs, [
      { id: 'r1', name: 'Login', method: 'POST', pasta: 'Auth' },
      { id: 'r2', name: 'Saúde', method: 'GET', pasta: '' },
    ])
  })

  it('filtra ignorando acentos, exige todos os termos e prioriza título', () => {
    const noop = () => {}
    const itens: ItemDaPaleta[] = [
      { id: '1', grupo: 'requisicoes', titulo: 'Listar Usuários', subtitulo: '/users', metodo: 'GET', executar: noop },
      { id: '2', grupo: 'requisicoes', titulo: 'Criar Pedido', subtitulo: '/users/orders', metodo: 'POST', executar: noop },
      { id: '3', grupo: 'acoes', titulo: 'Configurações', subtitulo: 'Preferências', executar: noop },
    ]
    const res = filtrarItensDaPaleta(itens, 'usuarios get')
    assert.equal(res.length, 1)
    assert.equal(res[0].id, '1')

    const semAcento = filtrarItensDaPaleta(itens, 'configuracoes')
    assert.equal(semAcento[0].id, '3')

    const agrupado = agruparItensDaPaleta(filtrarItensDaPaleta(itens, ''))
    assert.equal(agrupado[0].grupo, 'requisicoes')
    assert.equal(agrupado[1].grupo, 'acoes')
  })
})
