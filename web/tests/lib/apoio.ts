// Peças comuns aos testes de lib/. Não é um arquivo de teste: o executor só
// pega os `*.test.ts`.
import type { RequestModel } from '../../src/lib/types.ts'

/**
 * Uma requisição salva como o servidor a devolve hoje, com todos os campos.
 * Cada teste troca só o que interessa a ele.
 */
export function requisicao(campos: Partial<RequestModel> = {}): RequestModel {
  return {
    id: 'req-1',
    collectionId: 'col-1',
    folderId: null,
    name: 'Listar pedidos',
    method: 'GET',
    url: 'https://api.exemplo.test/pedidos',
    headers: [],
    query: [],
    cookies: [],
    pathVariables: [],
    body: { mode: 'none' },
    auth: { type: 'inherit' },
    scripts: {},
    examples: [],
    options: {},
    position: 0,
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...campos,
  }
}

/**
 * A mesma requisição como um rascunho gravado antes de os campos novos
 * existirem: é o que a bancada devolve de uma sessão antiga.
 */
export function rascunhoAntigo(campos: Partial<RequestModel> = {}): RequestModel {
  const { pathVariables: _p, scripts: _s, examples: _e, ...antiga } = requisicao(campos)
  return antiga as RequestModel
}
