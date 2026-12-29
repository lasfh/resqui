/**
 * Restaura as abas da sessão anterior a partir de `GET /api/workspace`.
 * Extensões `.ts` explícitas porque o Node carrega este módulo diretamente nos testes.
 */
import { ApiError } from '../../lib/api.ts'
import { normalizarRequisicao } from '../../lib/request-model.ts'
import { rascunhoRestaurado, rascunhoSolto } from '../../lib/sincronizada.ts'
import {
  ehRascunho,
  idDeMockNovo,
  idDeRascunho,
  maiorMockNovo,
  maiorRascunho,
  idDeServicoNovo,
  maiorServicoNovo,
  mockIdDaAba,
  restaurarAbaDeMock,
  restaurarAbaDeServico,
  secaoValida,
  servicoIdDaAba,
  type AbaAberta,
  type MockTab,
  type ServiceTab,
} from '../../lib/tabs.ts'
import type { MockService, ServiceWithStatus } from '../../lib/servicos-types.ts'
import type { Mock, OpenTab, RequestModel } from '../../lib/types.ts'
import { prontaParaEditar } from './requisicao-do-servidor.ts'

/** O que a restauração lê do servidor (`api` de lib/api.ts tem essa forma). */
export interface ApiDaRestauracao {
  requests: { get: (id: string) => Promise<RequestModel> }
  mocks: { get: (id: string) => Promise<Mock> }
  /** Os serviços em contêiner; sem eles (um teste antigo), a aba de serviço salvo não volta. */
  services?: { get: (id: string) => Promise<ServiceWithStatus> }
}

/** As abas reconstruídas e o que aconteceu no caminho, para os avisos. */
export interface AbasRestauradas {
  /** As abas que voltam, na ordem em que estavam na barra. */
  abas: AbaAberta[]
  /** Os nomes das requisições de coleção sincronizada que saíram do arquivo, sem edição: a aba não volta. */
  saidas: string[]
  /** Os nomes das que saíram com edição: voltam como rascunho não salvo. */
  soltas: string[]
  /** Os nomes (ou caminhos) dos mocks que não existem mais e cuja aba tinha edição: voltam como mock novo. */
  mocksSoltos: string[]
  /** Os nomes dos serviços que não existem mais e cuja aba tinha edição: voltam como serviço novo. */
  servicosSoltos: string[]
  /** O id guardado → o novo, das abas que trocaram de id, para a aba da frente não se perder. */
  renomeadas: Map<string, string>
}

/**
 * Reconstrói as abas salvas relendo as versões atuais do servidor (requisições,
 * mocks e serviços). Abas sem edição removidas no servidor são fechadas; abas
 * com edição viram rascunhos novos e entram em `renomeadas` para preservar a aba ativa.
 * Em coleções sincronizadas, mescla o arquivo preservando apenas edições locais.
 */
export async function restaurarAbas(
  api: ApiDaRestauracao,
  salvas: readonly OpenTab[],
  sincronizadas: ReadonlySet<string>,
): Promise<AbasRestauradas> {
  const saidas: string[] = []
  const soltas: string[] = []
  const mocksSoltos: string[] = []
  const servicosSoltos: string[] = []
  const renomeadas = new Map<string, string>()
  // Continua a numeração dos itens restaurados para evitar colisão de ids.
  let ultimoRascunho = maiorRascunho(salvas)
  let ultimoMockNovo = maiorMockNovo(salvas)
  let ultimoServicoNovo = maiorServicoNovo(salvas)

  const restaurarMock = async (t: OpenTab): Promise<MockTab | null> => {
    const mockId = mockIdDaAba(t.id)
    let noServidor: Mock | null = null
    if (mockId && t.mock) {
      try {
        noServidor = await api.mocks.get(mockId)
      } catch (err) {
        if (!(err instanceof ApiError) || err.status !== 404) return null
      }
    }
    const aba = restaurarAbaDeMock(t, noServidor, () => {
      ultimoMockNovo += 1
      return idDeMockNovo(ultimoMockNovo)
    })
    if (aba && aba.id !== t.id) {
      mocksSoltos.push(aba.draft.name || aba.draft.path)
      renomeadas.set(t.id, aba.id)
    }
    return aba
  }

  // Falha diferente de 404 descarta a aba; sem rota de serviços, não restaura serviços salvos.
  const restaurarServico = async (t: OpenTab): Promise<ServiceTab | null> => {
    const serviceId = servicoIdDaAba(t.id)
    let noServidor: MockService | null = null
    if (serviceId) {
      if (!api.services) return null
      try {
        noServidor = (await api.services.get(serviceId)).service
      } catch (err) {
        if (!(err instanceof ApiError) || err.status !== 404) return null
      }
    }
    const aba = restaurarAbaDeServico(t, noServidor, () => {
      ultimoServicoNovo += 1
      return idDeServicoNovo(ultimoServicoNovo)
    })
    if (aba && aba.id !== t.id) {
      servicosSoltos.push(aba.draft.name || t.id)
      renomeadas.set(t.id, aba.id)
    }
    return aba
  }

  const abas = await Promise.all(
    salvas.map(async (t): Promise<AbaAberta | null> => {
      if (t.kind === 'mock') return restaurarMock(t)
      if (t.kind === 'service') return restaurarServico(t)
      if (t.kind !== undefined || !t.draft) return null
      const base = {
        id: t.id,
        // Preenche apenas valores padrão faltantes, preservando URL e parâmetros salvos.
        draft: normalizarRequisicao(t.draft),
        response: null,
        running: false,
        section: secaoValida(t.section),
      }
      if (ehRascunho(t.id)) return { ...base, saved: null }
      const somenteLeitura = sincronizadas.has(t.draft.collectionId)
      try {
        const saved = prontaParaEditar(await api.requests.get(t.id))
        // Exemplos não são gravados na bancada; vêm sempre do servidor.
        const draft = rascunhoRestaurado(base.draft, saved, {
          somenteLeitura,
          dirty: t.dirty,
          changed: t.changed,
        })
        return { ...base, draft, saved }
      } catch (err) {
        // Só requisições de coleção sincronizada geram aviso ao sumir; se havia edição, vira rascunho.
        if (!somenteLeitura || !(err instanceof ApiError) || err.status !== 404) return null
        if (!t.dirty) {
          saidas.push(t.draft.name)
          return null
        }
        ultimoRascunho += 1
        const id = idDeRascunho(ultimoRascunho)
        soltas.push(t.draft.name)
        renomeadas.set(t.id, id)
        return { ...base, id, draft: rascunhoSolto(base.draft, id), saved: null }
      }
    }),
  )
  return { abas: abas.filter((t) => t !== null), saidas, soltas, mocksSoltos, servicosSoltos, renomeadas }
}
