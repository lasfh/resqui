/**
 * O que o diálogo "Gerar mocks com IA" faz com o servidor, fora do React: o
 * laço de uma geração (uma de cada vez, cancelável) e o "Criar" do rascunho
 * (os POST e PUT, a releitura do estado inicial antes de mesclar). Cada
 * função recebe a API por parâmetro, e os testes as rodam com um fetch falso.
 */

// Extensões escritas porque este módulo também é carregado direto pelo Node,
// nos testes, e lá elas são obrigatórias num import de valor.
import { ApiError } from './api.ts'
import { ErroDaIA, type FimDaGeracao, type GeracaoHandlers } from './api-ia.ts'
import {
  mockParaAtualizar,
  mockParaCriar,
  type AcaoDaGeracao,
  type Aplicado,
  type CriadoNaConversa,
  type PlanoDeAplicacao,
} from './geracao.ts'
import { arquivosAplicados, servicoGerado } from './geracao-servico.ts'
import { textos } from '../i18n/index.ts'
import type { GeneratedService, MockGenerationRequest } from './ia-types'
import { mesclarEstadoInicial } from './mock-codigo.ts'
import { ocupadosDe, paraEnvioDoServico } from './servicos.ts'
import type { MockService, ServicePreset, ServiceStatus, ServiceWithStatus } from './servicos-types.ts'
import type { Mock, MockServer } from './types'

/** A mensagem do servidor, quando ele mandou uma; senão, a da tela. */
export function mensagemDoErro(err: unknown, padrao: string): string {
  return err instanceof ApiError && err.message ? err.message : padrao
}

// --- a geração ---

/** Quem gera: `apiIA.generate`, ou um dublê nos testes. */
export type GerarMocks = (
  collectionId: string,
  pedido: MockGenerationRequest,
  handlers: GeracaoHandlers,
) => Promise<FimDaGeracao>

/** O laço de uma geração, com o cancelamento. */
export interface ControleDaGeracao {
  /**
   * Gera e despacha cada passo (iniciar, status, resultado, erro, cancelar).
   * Devolve como terminou, ou null quando já havia uma em curso: um segundo
   * clique, antes de a tela trocar, não abre outra conexão nem gasta tokens.
   */
  gerar(collectionId: string, pedido: MockGenerationRequest): Promise<FimDaGeracao | null>
  /** Fecha a conexão da geração em curso, o que a para no servidor. */
  cancelar(): void
  /** Se há uma geração em curso. */
  emCurso(): boolean
}

/**
 * O controle das gerações de um diálogo. Quem o cria chama `cancelar` ao
 * fechar ou sair do diálogo: a conexão fecha, e é isso que para a geração.
 */
export function criarControleDaGeracao(
  gerarMocks: GerarMocks,
  despachar: (acao: AcaoDaGeracao) => void,
  agora: () => number = Date.now,
): ControleDaGeracao {
  let atual: AbortController | null = null
  return {
    async gerar(collectionId, pedido) {
      if (atual) return null
      const controle = new AbortController()
      atual = controle
      despachar({ tipo: 'iniciar', pedido: pedido.prompt, em: agora() })
      const cortada = textos().ia.geracao.cortada
      try {
        const fim = await gerarMocks(collectionId, pedido, {
          onStatus: (status) => despachar({ tipo: 'status', status }),
          signal: controle.signal,
        })
        if (fim.tipo === 'resultado') {
          despachar({ tipo: 'resultado', resultado: fim.resultado, em: agora() })
        } else if (fim.tipo === 'erro') {
          despachar({ tipo: 'erro', mensagem: fim.mensagem || cortada, kind: fim.kind, em: agora() })
        } else if (fim.tipo === 'cancelada') {
          despachar({ tipo: 'cancelar', em: agora() })
        } else {
          despachar({ tipo: 'erro', mensagem: cortada, kind: 'network', em: agora() })
        }
        return fim
      } catch (err) {
        const mensagem = mensagemDoErro(err, cortada)
        const kind = err instanceof ErroDaIA ? err.kind : ''
        despachar({ tipo: 'erro', mensagem, kind, em: agora() })
        return { tipo: 'erro', mensagem, kind }
      } finally {
        if (atual === controle) atual = null
      }
    },
    cancelar() {
      atual?.abort()
    },
    emCurso() {
      return atual !== null
    },
  }
}

// --- o "Criar" do rascunho ---

/** O pedaço da API que o "Criar" usa: `api.mocks` e `api.mockServer`, ou dublês. */
export interface ApiDoRascunho {
  mocks: {
    create: (collectionId: string, data: Partial<Mock>) => Promise<Mock>
    update: (id: string, data: Partial<Mock>) => Promise<Mock>
  }
  mockServer: {
    get: (collectionId: string) => Promise<Pick<MockServer, 'seed'>>
    update: (collectionId: string, data: { seed: string }) => Promise<unknown>
  }
}

/** O que o "Criar" grava, e onde. */
export interface PedidoDeAplicacao {
  /** A coleção em que o diálogo abriu: é nela que se grava, seja qual for a ativa agora. */
  collectionId: string
  plano: PlanoDeAplicacao
  /** O estado inicial proposto (texto JSON); vazio é nada a mesclar. */
  estado: string
  /** Se as chaves novas do estado proposto entram no estado inicial. */
  incluirEstado: boolean
  /** Os alvos deste rascunho já gravados. */
  aplicados: ReadonlySet<string>
  /** Os mocks que a conversa já criou ou substituiu, pelo alvo. */
  criados: ReadonlyMap<string, CriadoNaConversa>
}

/** Como o "Criar" terminou. */
export interface ResultadoDaAplicacao {
  /** Os alvos deste rascunho gravados até agora (os de antes inclusive). */
  aplicados: Set<string>
  /** Os mocks criados ou substituídos na conversa, pelo alvo. */
  criados: Map<string, CriadoNaConversa>
  /** Os ids dos mocks que já existiam e foram reescritos (PUT). */
  atualizados: string[]
  /** Quantos alvos foram gravados nesta vez. */
  gravadosAgora: number
  /** A mensagem de cada mock que não se gravou. */
  falhas: string[]
  /** Os mocks gravaram, mas o estado inicial não: a mensagem do servidor (ou vazia). */
  erroNoEstado: string | null
}

/**
 * Grava o plano: cria os novos, reescreve os revistos e os substituídos, e só
 * então mescla o estado inicial. Um mock que falha não impede os outros, e o
 * que se gravou fica em `aplicados`: o "Criar" seguinte, com o plano refeito
 * a partir dele, não manda de novo o que já foi. O estado inicial é relido na
 * hora de mesclar — o que a tela tinha pode ser velho, e gravar em cima dele
 * apagaria o que mudou nesse meio-tempo —, e só se algo foi gravado agora.
 */
export async function aplicarRascunho(api: ApiDoRascunho, pedido: PedidoDeAplicacao): Promise<ResultadoDaAplicacao> {
  const padrao = textos().fluxos.mock.erroAoSalvar
  const aplicados = new Set(pedido.aplicados)
  const criados = new Map(pedido.criados)
  const atualizados: string[] = []
  const falhas: string[] = []
  for (const m of pedido.plano.criar) {
    try {
      const criado = await api.mocks.create(pedido.collectionId, mockParaCriar(m))
      aplicados.add(m.target)
      criados.set(m.target, { id: criado.id, method: m.method, path: m.path })
    } catch (err) {
      falhas.push(mensagemDoErro(err, padrao))
    }
  }
  for (const m of pedido.plano.atualizar) {
    try {
      await api.mocks.update(m.replaces, mockParaAtualizar(m))
      aplicados.add(m.target)
      atualizados.push(m.replaces)
      // Um mock substituído passa a ser o mock deste alvo: um ajuste o revê,
      // em vez de criar outro na rota.
      criados.set(m.target, { id: m.replaces, method: m.method, path: m.path })
    } catch (err) {
      falhas.push(mensagemDoErro(err, padrao))
    }
  }
  const gravadosAgora = aplicados.size - pedido.aplicados.size
  let erroNoEstado: string | null = null
  if (pedido.incluirEstado && gravadosAgora > 0 && pedido.estado.trim()) {
    try {
      const atual = await api.mockServer.get(pedido.collectionId)
      const junto = mesclarEstadoInicial(atual.seed ?? '', pedido.estado)
      if (junto.novas.length > 0) await api.mockServer.update(pedido.collectionId, { seed: junto.texto })
    } catch (err) {
      erroNoEstado = mensagemDoErro(err, '')
    }
  }
  return { aplicados, criados, atualizados, gravadosAgora, falhas, erroNoEstado }
}

// --- o "Criar serviço" e o "Atualizar serviço" ---

/** O pedaço de `apiServicos` que o rascunho do serviço usa, ou um dublê nos testes. */
export interface ApiDoServicoGerado {
  list: (collectionId: string) => Promise<{ service: Pick<MockService, 'name' | 'pathPrefix'> }[]>
  get: (id: string) => Promise<ServiceWithStatus>
  create: (collectionId: string, servico: MockService) => Promise<ServiceWithStatus>
  update: (id: string, servico: MockService) => Promise<ServiceWithStatus>
}

/** O que gravar: o serviço do rascunho, na coleção do diálogo. */
export interface PedidoDoServicoGerado {
  collectionId: string
  gerado: GeneratedService
  /**
   * Serviço novo: a predefinição da linguagem do rascunho (`gerado.preset`).
   * Sem ela não há imagem nem comando, e nada é gravado.
   */
  preset: ServicePreset | null
  /**
   * As requisições marcadas na geração que produziu o rascunho (fixas
   * durante a conversa). Vão em `aiTargets`, para a próxima revisão abrir com
   * elas marcadas.
   */
  alvos: readonly string[]
  /**
   * Revisão: chamada com o serviço relido, antes do PUT. A tela pergunta
   * quando a aba do serviço tem mudanças não salvas; `false` não grava nada.
   */
  confirmar?: (atual: MockService) => boolean | Promise<boolean>
}

/** Como terminou: gravado (com o serviço e o estado do servidor), desistido na confirmação, ou o erro. */
export type FimDoServicoGerado =
  | { tipo: 'criado' | 'atualizado'; servico: MockService; status: ServiceStatus }
  | { tipo: 'desistiu' }
  | { tipo: 'erro'; mensagem: string }

/**
 * Grava o rascunho do serviço pelas rotas de serviço que já existem.
 *
 * Serviço novo: lê os nomes e prefixos da coleção NA HORA (o que a tela tinha
 * pode ser velho, e a criação voltaria 409), monta o serviço pela
 * predefinição com os arquivos gerados e cria — nasce aprovado: foi a pessoa
 * que criou, revendo o rascunho.
 *
 * Revisão: relê o serviço salvo (não grava em cima do que a tela tinha),
 * aplica os arquivos e grava o serviço inteiro; o servidor reinicia o que
 * estiver no ar.
 *
 * Os alvos da geração vão em `aiTargets`: sempre na criação; na revisão, só
 * quando houve ao menos um. Uma revisão com zero alvos (o pedido era sobre os
 * arquivos atuais) tira o campo do corpo, e o servidor mantém o que tinha —
 * assim a revisão seguinte abre com a última seleção não vazia.
 *
 * O 409 (teto de serviços, nome ou prefixo repetido) e o 400 de validação
 * voltam como `erro` com a mensagem do servidor: o rascunho fica, e a
 * pessoa vê o porquê ali mesmo.
 */
export async function aplicarServico(
  api: ApiDoServicoGerado,
  pedido: PedidoDoServicoGerado,
): Promise<FimDoServicoGerado> {
  const padrao = textos().ia.servico.erroAoGravar
  const { gerado } = pedido
  try {
    if (!gerado.serviceId) {
      if (!pedido.preset) return { tipo: 'erro', mensagem: textos().ia.servico.semPredefinicao(gerado.preset) }
      const ocupados = ocupadosDe((await api.list(pedido.collectionId)).map((s) => s.service))
      const novo = servicoGerado(pedido.preset, pedido.collectionId, ocupados, gerado)
      const r = await api.create(pedido.collectionId, paraEnvioDoServico({ ...novo, aiTargets: [...pedido.alvos] }))
      return { tipo: 'criado', servico: r.service, status: r.status }
    }
    const { service: atual } = await api.get(gerado.serviceId)
    if (pedido.confirmar && !(await pedido.confirmar(atual))) return { tipo: 'desistiu' }
    // O relido traz o `aiTargets` gravado; sem alvos nesta geração, ele sai
    // do corpo (e não vai nem o velho, nem uma lista vazia que o limparia).
    const { aiTargets: _gravados, ...resto } = atual
    const junto: MockService = {
      ...resto,
      files: arquivosAplicados(atual.files ?? [], gerado.files, gerado.remove),
      ...(pedido.alvos.length > 0 ? { aiTargets: [...pedido.alvos] } : {}),
    }
    const r = await api.update(gerado.serviceId, paraEnvioDoServico(junto))
    return { tipo: 'atualizado', servico: r.service, status: r.status }
  } catch (err) {
    return { tipo: 'erro', mensagem: mensagemDoErro(err, padrao) }
  }
}

/**
 * O que o "Criar" entrega a quem abriu o diálogo: os reescritos e os criados
 * da conversa, com a rota de cada um. É com a rota que a aba de um mock novo
 * acha o mock criado para ela (`mockCriadoNaRota`) e dá lugar à aba dele.
 */
export function aplicadoDe(feito: Pick<ResultadoDaAplicacao, 'atualizados' | 'criados'>): Aplicado {
  return {
    atualizados: [...feito.atualizados],
    criados: [...feito.criados.values()].map(({ id, method, path }) => ({ id, method, path })),
  }
}
