/**
 * Operações de rede das abas de mock fora do React (injeção de `api` para testes).
 * Extensões `.ts` explícitas porque o Node carrega este módulo diretamente nos testes.
 */
import { ApiError } from '../../lib/api.ts'
import { mockCompleto, paraEnvioDoMock } from '../../lib/mock-codigo.ts'
import { ehAbaDeMock, mockIdDaAba, type AbaAberta, type MockTab } from '../../lib/tabs.ts'
import type { Mock, MockServer } from '../../lib/types.ts'

/** O que estas contas usam da API (`api` de lib/api.ts tem essa forma). */
export interface ApiDosMocks {
  mocks: {
    get: (id: string) => Promise<Mock>
    create: (collectionId: string, data: Partial<Mock>) => Promise<Mock>
    update: (id: string, data: Partial<Mock>) => Promise<Mock>
  }
  mockServer: {
    get: (collectionId: string) => Promise<MockServer>
    update: (collectionId: string, data: Partial<Pick<MockServer, 'enabled'>>) => Promise<MockServer>
  }
}

/** Cria ou atualiza o mock da aba e devolve a resposta normalizada por `mockCompleto`. */
export async function gravarMockDaAba(api: Pick<ApiDosMocks, 'mocks'>, tab: MockTab): Promise<Mock> {
  const corpo = paraEnvioDoMock(tab.draft, tab.saved)
  const mockId = mockIdDaAba(tab.id)
  const salvo = mockId ? await api.mocks.update(mockId, corpo) : await api.mocks.create(tab.draft.collectionId, corpo)
  return mockCompleto(salvo)
}

/**
 * Monta o mapa de versões para `reconciliarAbasDeMock`. Itens ausentes na lista
 * são relidos; apenas 404 marca como removido (`null`), outras falhas preservam a aba.
 */
export async function versoesDosMocks(
  api: Pick<ApiDosMocks, 'mocks'>,
  abas: readonly AbaAberta[],
  collectionId: string,
  lista: readonly Mock[],
): Promise<Map<string, Mock | null>> {
  const porId = new Map(lista.map((m) => [m.id, m]))
  const versoes = new Map<string, Mock | null>()
  await Promise.all(
    abas.map(async (aba) => {
      if (!ehAbaDeMock(aba) || !aba.saved || aba.draft.collectionId !== collectionId) return
      const mockId = mockIdDaAba(aba.id)
      if (!mockId) return
      const daLista = porId.get(mockId)
      if (daLista) {
        versoes.set(mockId, daLista)
        return
      }
      try {
        versoes.set(mockId, await api.mocks.get(mockId))
      } catch (err) {
        if (err instanceof ApiError && err.status === 404) versoes.set(mockId, null)
      }
    }),
  )
  return versoes
}

/** Garante no ar o servidor mock da coleção informada (não necessariamente a ativa). */
export async function servidorPronto(api: Pick<ApiDosMocks, 'mockServer'>, collectionId: string): Promise<MockServer> {
  const atual = await api.mockServer.get(collectionId)
  return atual.running ? atual : api.mockServer.update(collectionId, { enabled: true })
}

/**
 * Descarta respostas e erros de leituras superadas por uma chamada mais recente,
 * evitando que uma lista antiga chegue por último e cause conciliação errada.
 */
export function leitorDaMaisNova() {
  let ultima = 0
  return async function ler<T>(leitura: () => Promise<T>): Promise<{ valor: T } | null> {
    const esta = ++ultima
    try {
      const valor = await leitura()
      return esta === ultima ? { valor } : null
    } catch (err) {
      if (esta !== ultima) return null
      throw err
    }
  }
}
