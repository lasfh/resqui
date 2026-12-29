/**
 * A geração de mocks com IA como conta pura, sem React: o estado da conversa
 * (pedindo, gerando, rascunho pronto, falha), a montagem do pedido, a escolha
 * dos alvos e o plano do que "Criar" grava. O diálogo só desenha isto e
 * dispara as chamadas.
 */

import type {
  AIStatus,
  EtapaDaGeracao,
  GeneratedMock,
  MockGenerationPreview,
  MockGenerationRequest,
  MockGenerationResult,
  MockGenerationStatus,
  MockGenerationTurn,
} from './ia-types'
import { MAX_ALVOS_DA_GERACAO, MAX_TURNOS_DA_GERACAO, MAX_TURNOS_DO_SERVICO, ehLocal } from './ia-types.ts'
import { mesmaRota, nomeLivreDeMock } from './mock-codigo.ts'
import type { ServicePresetId } from './servicos-types.ts'
import type { Mock } from './types'

/**
 * Em que pé a conversa está. `pedindo` é antes do primeiro envio e depois de
 * "Ajustar"; `gerando` é o fluxo aberto; `pronta` tem um rascunho para rever;
 * `falhou` tem o erro do servidor — e, se houver, o rascunho anterior, que
 * continua valendo.
 */
export type FaseDaGeracao = 'pedindo' | 'gerando' | 'pronta' | 'falhou'

export interface ErroDaGeracao {
  /** A mensagem do servidor, já no idioma do pedido. */
  mensagem: string
  /** O `kind` dos erros da IA; vazio quando não veio. */
  kind: string
}

export interface EstadoDaGeracao {
  fase: FaseDaGeracao
  etapa: EtapaDaGeracao
  /** Quantos caracteres da resposta já chegaram. */
  caracteres: number
  /** Quando o envio em curso (ou o último) começou, em ms; null antes do primeiro. */
  inicio: number | null
  /** Quando ele terminou; null enquanto corre. */
  fim: number | null
  /** O pedido do envio em curso (ou do último). */
  pedido: string
  /**
   * Os turnos já respondidos, do mais antigo ao mais novo. É a conversa: o
   * servidor não a guarda, e "Ajustar" manda estes turnos de volta.
   */
  turnos: MockGenerationTurn[]
  /** O último rascunho que chegou; sobrevive a um "Ajustar" que falhe ou seja cancelado. */
  resultado: MockGenerationResult | null
  erro: ErroDaGeracao | null
}

export const ESTADO_INICIAL_DA_GERACAO: EstadoDaGeracao = {
  fase: 'pedindo',
  etapa: 'sending',
  caracteres: 0,
  inicio: null,
  fim: null,
  pedido: '',
  turnos: [],
  resultado: null,
  erro: null,
}

export type AcaoDaGeracao =
  | { tipo: 'iniciar'; pedido: string; em: number }
  | { tipo: 'status'; status: MockGenerationStatus }
  | { tipo: 'resultado'; resultado: MockGenerationResult; em: number }
  | { tipo: 'erro'; mensagem: string; kind: string; em: number }
  /** Você cancelou: volta ao rascunho anterior, se havia, ou ao pedido. */
  | { tipo: 'cancelar'; em: number }
  /** "Ajustar": volta a pedir, com a conversa até aqui. */
  | { tipo: 'ajustar' }
  /** Da falha de um ajuste de volta ao rascunho que já existia. */
  | { tipo: 'voltar' }
  /** Joga fora o rascunho e a conversa. */
  | { tipo: 'descartar' }

/**
 * Os turnos que cabem num pedido: os mais recentes. Cada saída do modelo é o
 * rascunho inteiro daquele turno, então o mais novo já contém o que os
 * antigos combinaram; perder o mais velho é perder o menos.
 */
export function turnosParaEnvio(
  turnos: readonly MockGenerationTurn[],
  destino: DestinoDaGeracao = 'mocks',
): MockGenerationTurn[] {
  // No destino serviço cada saída é um servidor inteiro, e os arquivos atuais
  // já vão no contexto depois de criado: dois turnos bastam.
  return turnos.slice(-(destino === 'servico' ? MAX_TURNOS_DO_SERVICO : MAX_TURNOS_DA_GERACAO))
}

export function reduzirGeracao(estado: EstadoDaGeracao, acao: AcaoDaGeracao): EstadoDaGeracao {
  switch (acao.tipo) {
    case 'iniciar':
      return {
        ...estado,
        fase: 'gerando',
        etapa: 'sending',
        caracteres: 0,
        inicio: acao.em,
        fim: null,
        pedido: acao.pedido,
        erro: null,
      }
    case 'status':
      // Um status atrasado, depois do fim, não reabre nada.
      if (estado.fase !== 'gerando') return estado
      return {
        ...estado,
        etapa: acao.status.stage,
        caracteres: Math.max(estado.caracteres, acao.status.chars),
      }
    case 'resultado': {
      if (estado.fase !== 'gerando') return estado
      // Sem a saída do modelo não há o que mandar de volta num ajuste: o
      // turno não entra, e o próximo pedido vai como se fosse o primeiro.
      const turnos = acao.resultado.output
        ? turnosParaEnvio([...estado.turnos, { prompt: estado.pedido, output: acao.resultado.output }])
        : estado.turnos
      return { ...estado, fase: 'pronta', fim: acao.em, turnos, resultado: acao.resultado, erro: null }
    }
    case 'erro':
      if (estado.fase !== 'gerando') return estado
      return { ...estado, fase: 'falhou', fim: acao.em, erro: { mensagem: acao.mensagem, kind: acao.kind } }
    case 'cancelar':
      if (estado.fase !== 'gerando') return estado
      return { ...estado, fase: estado.resultado ? 'pronta' : 'pedindo', fim: acao.em }
    case 'ajustar':
      return { ...estado, fase: 'pedindo', erro: null }
    case 'voltar':
      return estado.resultado ? { ...estado, fase: 'pronta', erro: null } : { ...estado, fase: 'pedindo', erro: null }
    case 'descartar':
      return ESTADO_INICIAL_DA_GERACAO
  }
}

/** Quanto tempo o envio em curso (ou o último) levou até `agora`, em ms. */
export function decorrido(estado: EstadoDaGeracao, agora: number): number {
  if (estado.inicio === null) return 0
  return Math.max(0, (estado.fim ?? agora) - estado.inicio)
}

/**
 * O que a geração devolve: mocks com código (o de sempre) ou os arquivos de
 * um serviço em contêiner, um servidor de verdade no modo preset.
 */
export type DestinoDaGeracao = 'mocks' | 'servico'

/** Os alvos e as opções de contexto que a pessoa escolheu. */
export interface EscolhaDaGeracao {
  requestIds: string[]
  mockIds: string[]
  includeExampleBodies: boolean
  includeRequestBodies: boolean
  includeLastResponses: boolean
  /** Mocks com código (o padrão) ou serviço em contêiner. */
  destino: DestinoDaGeracao
  /** Destino serviço, serviço novo: a predefinição escolhida; vazia é "Automática". */
  preset: string
  /** Destino serviço: o serviço a rever; vazio é um serviço novo. */
  serviceId: string
  /** Destino serviço, revisão: mandar as últimas linhas do console. */
  incluirConsole: boolean
}

/** A escolha de quem abre o diálogo sem nada marcado. */
export function escolhaInicial(campos: Partial<EscolhaDaGeracao> = {}): EscolhaDaGeracao {
  const requestIds = limitar(campos.requestIds ?? [])
  const destino = campos.destino ?? 'mocks'
  return {
    destino,
    preset: destino === 'servico' ? (campos.preset ?? '') : '',
    serviceId: destino === 'servico' ? (campos.serviceId ?? '') : '',
    // O console só existe num serviço salvo: fora da revisão a opção não vale.
    incluirConsole: destino === 'servico' && !!campos.serviceId && !!campos.incluirConsole,
    requestIds,
    // Num serviço os alvos são só requisições: o servidor implementa as rotas.
    mockIds: destino === 'servico' ? [] : limitar(campos.mockIds ?? [], MAX_ALVOS_DA_GERACAO - requestIds.length),
    // Exemplos de resposta são o que mais ajuda o modelo a acertar o formato,
    // e saem limpos; o corpo das requisições pode ter dado de verdade, então
    // só vai quando a pessoa pede.
    includeExampleBodies: campos.includeExampleBodies ?? true,
    includeRequestBodies: campos.includeRequestBodies ?? false,
    // Sem exemplo salvo, a resposta que a pessoa já viu na tela é a melhor
    // pista da forma: sem ela o modelo inventa. Vai ligada, porque sai do
    // histórico só o status, o tipo e o corpo limpo — e a prévia mostra tudo.
    includeLastResponses: campos.includeLastResponses ?? true,
  }
}

function limitar(ids: readonly string[], teto = MAX_ALVOS_DA_GERACAO): string[] {
  return [...new Set(ids)].slice(0, Math.max(0, teto))
}

/** Quantos alvos estão marcados. */
export function totalDeAlvos(escolha: EscolhaDaGeracao): number {
  return escolha.requestIds.length + escolha.mockIds.length
}

/**
 * Marca ou desmarca um alvo. Passar do teto não marca: a caixa simplesmente
 * não muda, e a tela já mostra "20 de 20" e desliga as que faltam.
 */
export function alternarAlvo(
  escolha: EscolhaDaGeracao,
  campo: 'requestIds' | 'mockIds',
  id: string,
  marcado: boolean,
): EscolhaDaGeracao {
  const lista = escolha[campo]
  if (marcado) {
    if (lista.includes(id) || totalDeAlvos(escolha) >= MAX_ALVOS_DA_GERACAO) return escolha
    return { ...escolha, [campo]: [...lista, id] }
  }
  return lista.includes(id) ? { ...escolha, [campo]: lista.filter((x) => x !== id) } : escolha
}

// --- "Selecionar todos" ---

/** O desenho da caixa "Selecionar todos": marcada, no estado misto ou desmarcada. */
export type EstadoDoSelecionarTodos = 'marcada' | 'mista' | 'desmarcada'

/**
 * Se ainda dá para marcar alguma das requisições visíveis: há uma desmarcada
 * à vista e o teto (que no destino mocks conta também os mocks a rever) não
 * foi atingido.
 */
export function podeMarcarMaisVisiveis(escolha: EscolhaDaGeracao, visiveis: readonly string[]): boolean {
  if (totalDeAlvos(escolha) >= MAX_ALVOS_DA_GERACAO) return false
  return visiveis.some((id) => !escolha.requestIds.includes(id))
}

/**
 * Marca as requisições visíveis (as do filtro, quando há um), na ordem da
 * lista, até o teto; as já marcadas continuam. Devolve a mesma escolha quando
 * nada muda, como `alternarAlvo`.
 */
export function marcarVisiveis(escolha: EscolhaDaGeracao, visiveis: readonly string[]): EscolhaDaGeracao {
  const vagas = MAX_ALVOS_DA_GERACAO - totalDeAlvos(escolha)
  if (vagas <= 0) return escolha
  const ja = new Set(escolha.requestIds)
  const novas = [...new Set(visiveis)].filter((id) => !ja.has(id)).slice(0, vagas)
  return novas.length === 0 ? escolha : { ...escolha, requestIds: [...escolha.requestIds, ...novas] }
}

/**
 * Desmarca todas as requisições, também as que o filtro esconderia (as
 * marcadas ficam sempre à vista, de todo modo). Os mocks a rever ficam: a
 * caixa é da lista de requisições.
 */
export function desmarcarRequisicoes(escolha: EscolhaDaGeracao): EscolhaDaGeracao {
  return escolha.requestIds.length === 0 ? escolha : { ...escolha, requestIds: [] }
}

/**
 * Marcada quando não dá para marcar mais nenhuma visível (todas marcadas, ou
 * o teto atingido) e há ao menos uma requisição marcada; mista quando há
 * alguma marcada e ainda cabem mais; desmarcada sem nenhuma requisição
 * marcada.
 */
export function estadoDoSelecionarTodos(escolha: EscolhaDaGeracao, visiveis: readonly string[]): EstadoDoSelecionarTodos {
  if (escolha.requestIds.length === 0) return 'desmarcada'
  return podeMarcarMaisVisiveis(escolha, visiveis) ? 'mista' : 'marcada'
}

/** O clique na caixa: marcada, desmarca todas; mista ou desmarcada, marca as visíveis até o teto. */
export function alternarTodos(escolha: EscolhaDaGeracao, visiveis: readonly string[]): EscolhaDaGeracao {
  return estadoDoSelecionarTodos(escolha, visiveis) === 'marcada'
    ? desmarcarRequisicoes(escolha)
    : marcarVisiveis(escolha, visiveis)
}

/**
 * A escolha sem os alvos que sumiram: a requisição apagada (ou que saiu do
 * arquivo de uma coleção sincronizada) e o mock removido não contam no "n de
 * 20", não vão na prévia nem na geração. Uma lista ainda não lida (`null`) não
 * poda nada: árvore vazia por ainda não ter chegado não é árvore sem nada.
 * Devolve a mesma escolha quando nada sai, para quem a guarda saber que não
 * precisa trocá-la.
 */
export function podarEscolha(
  escolha: EscolhaDaGeracao,
  requisicoes: ReadonlySet<string> | null,
  mocks: ReadonlySet<string> | null,
): EscolhaDaGeracao {
  const requestIds = requisicoes ? escolha.requestIds.filter((id) => requisicoes.has(id)) : escolha.requestIds
  const mockIds = mocks ? escolha.mockIds.filter((id) => mocks.has(id)) : escolha.mockIds
  if (requestIds.length === escolha.requestIds.length && mockIds.length === escolha.mockIds.length) return escolha
  return { ...escolha, requestIds, mockIds }
}

/**
 * Quantos alvos marcados não existem mais. Numa conversa os alvos ficam
 * travados (podá-los mudaria o T1 de quem já está no rascunho), então a tela
 * só avisa e oferece descartar.
 */
export function alvosSumidos(
  escolha: EscolhaDaGeracao,
  requisicoes: ReadonlySet<string> | null,
  mocks: ReadonlySet<string> | null,
): number {
  const fora = podarEscolha(escolha, requisicoes, mocks)
  return totalDeAlvos(escolha) - totalDeAlvos(fora)
}

/**
 * O corpo da prévia e da geração. Com `destino` (o provedor e o modelo que a
 * tela mostrou), o servidor confere que são os da configuração e responde
 * `changed` se não forem: o contexto só vai para onde a pessoa viu que ia.
 */
export function pedidoDeGeracao(
  escolha: EscolhaDaGeracao,
  pedido: string,
  turnos: readonly MockGenerationTurn[],
  idioma: string,
  destino?: Pick<MockGenerationRequest, 'provider' | 'model'>,
  /** Destino serviço, revisão com a opção ligada: o texto do console (`textoDoConsole`). */
  consoleDoServico = '',
): MockGenerationRequest {
  const servico = escolha.destino === 'servico'
  const corpo: MockGenerationRequest = {
    prompt: pedido,
    requestIds: [...escolha.requestIds],
    mockIds: servico ? [] : [...escolha.mockIds],
    includeExampleBodies: escolha.includeExampleBodies,
    includeRequestBodies: escolha.includeRequestBodies,
    includeLastResponses: escolha.includeLastResponses,
    language: idioma,
    turns: turnosParaEnvio(turnos, servico ? 'servico' : 'mocks'),
  }
  if (destino?.provider) corpo.provider = destino.provider
  if (destino && destino.model !== undefined) corpo.model = destino.model
  if (servico) {
    // Na revisão vale a linguagem do serviço, e o servidor ignora `preset`;
    // num serviço novo, `preset` vazio é "Automática" (o modelo escolhe).
    corpo.service = escolha.serviceId ? { serviceId: escolha.serviceId } : { preset: escolha.preset }
    if (escolha.serviceId && escolha.incluirConsole && consoleDoServico) corpo.service.console = consoleDoServico
  }
  return corpo
}

/**
 * O provedor e o modelo de um status, como vão no corpo da geração; sem
 * status, nada (o servidor usa o que tem, como antes).
 */
export function destinoDoStatus(status: AIStatus | null): Pick<MockGenerationRequest, 'provider' | 'model'> | undefined {
  if (!status) return undefined
  return status.provider ? { provider: status.provider, model: status.model } : { model: status.model }
}

/**
 * Se a configuração deixa gerar: há credencial (a de um local sem token,
 * `not-needed`, vale), há modelo escolhido e o pedido não passa da janela do
 * modelo nem pela conta otimista. O resto (pedido escrito, alvos marcados) é
 * do diálogo. A prévia ainda não lida não segura o botão: o servidor confere
 * a janela de novo antes de enviar.
 */
export function configuracaoProntaParaGerar(
  status: AIStatus | null,
  previa: Pick<MockGenerationPreview, 'fit'> | null,
): boolean {
  if (!status) return false
  if (status.credential.source === 'none') return false
  if (status.model.trim() === '') return false
  return previa?.fit !== 'too-big'
}

/**
 * Os avisos da prévia, com o da janela do modelo à parte. Num provedor local,
 * quando o pedido cabe justo ou a janela é desconhecida, o servidor diz que a
 * resposta pode vir cortada no último aviso da lista (`PreviewMockGeneration`,
 * em internal/application/ai/gerar.go); a lista longa vem recolhida, e ele
 * sumiria justamente com muitos alvos. Sem modelo escolhido o servidor não o
 * manda.
 */
export function avisosDaPrevia(
  previa: Pick<MockGenerationPreview, 'warnings' | 'provider' | 'model' | 'fit'>,
): { daJanela: string | null; outros: string[] } {
  const temODaJanela =
    ehLocal({ provider: previa.provider }) && !!previa.model && (previa.fit === 'tight' || previa.fit === 'unknown')
  const daJanela = temODaJanela ? previa.warnings.at(-1) : undefined
  if (daJanela === undefined) return { daJanela: null, outros: previa.warnings }
  return { daJanela, outros: previa.warnings.slice(0, -1) }
}

/**
 * Depois de quanto tempo em "Esperando o modelo…" a tela explica que um modelo
 * local pode levar minutos: o bastante para a carga de um modelo pequeno não
 * assustar ninguém, pouco para a pessoa achar que travou.
 */
export const ESPERA_LONGA_MS = 20_000

/** Se a linha da espera longa aparece: ainda esperando o modelo, há mais de 20 s. */
export function esperaLonga(estado: EstadoDaGeracao, agora: number): boolean {
  return estado.fase === 'gerando' && estado.etapa === 'waiting' && decorrido(estado, agora) >= ESPERA_LONGA_MS
}

/**
 * O que a tela oferece diante de um erro da IA, pelo `kind`: ir à aba IA
 * (credencial ou modelo), tentar de novo (o problema é passageiro) ou
 * ajustar o pedido (o modelo recusou, a resposta não coube, o contexto não
 * cabe na janela, ou a configuração mudou e a pessoa precisa ver o destino
 * novo antes de mandar). Sem saída conhecida, nenhuma.
 */
export type SaidaDoErro = 'configurar' | 'tentarDeNovo' | 'ajustar' | null

export function saidaDoErro(kind: string): SaidaDoErro {
  switch (kind) {
    case 'no-credential':
    case 'auth':
    case 'permission':
    case 'model':
      return 'configurar'
    case 'rate':
    case 'overloaded':
    case 'network':
    case 'busy':
    case 'upstream':
    case '':
      return 'tentarDeNovo'
    case 'refusal':
    case 'truncated':
    case 'context':
    case 'changed':
      return 'ajustar'
    default:
      return null
  }
}

// --- o rascunho ---

/**
 * Os mocks marcados para criar quando o rascunho chega: todos, menos os que
 * têm erro de sintaxe — esses ficam para a pessoa decidir (ajustar, ou criar
 * e corrigir à mão), porque um mock que não compila responde 500 a quem o
 * chamar.
 */
export function marcadosPorPadrao(resultado: MockGenerationResult): Set<string> {
  return new Set(resultado.mocks.filter((m) => !m.error).map((m) => m.target))
}

/**
 * Se o rascunho ainda tem mock que não foi criado: fechar o diálogo então
 * perde trabalho (e tokens já gastos), e a tela pergunta antes.
 */
export function rascunhoPendente(resultado: MockGenerationResult | null, aplicados: ReadonlySet<string>): boolean {
  return !!resultado && resultado.mocks.some((m) => !aplicados.has(m.target))
}

/** O que "Criar" grava: os mocks novos e os revistos, na ordem do rascunho. */
export interface PlanoDeAplicacao {
  criar: GeneratedMock[]
  atualizar: GeneratedMock[]
}

export function planoDeAplicacao(
  resultado: MockGenerationResult,
  marcados: ReadonlySet<string>,
  jaAplicados: ReadonlySet<string> = new Set(),
  existentes: readonly Pick<Mock, 'id' | 'name'>[] = [],
): PlanoDeAplicacao {
  const escolhidos = resultado.mocks.filter((m) => marcados.has(m.target) && !jaAplicados.has(m.target))
  const ocupados = existentes.map((m) => m.name)
  const criar = escolhidos
    .filter((m) => !m.replaces)
    .map((m) => {
      const name = nomeLivreDeMock(m.name.trim() || `${m.method} ${m.path}`, ocupados)
      ocupados.push(name)
      return name === m.name ? m : { ...m, name }
    })
  return {
    criar,
    atualizar: escolhidos.filter((m) => m.replaces),
  }
}

// --- o mock que já está na rota ---

/**
 * Os mocks da coleção na mesma rota de um mock gerado: mesmo método e mesmo
 * caminho, com variável casando com variável (`mesmaRota`), na ordem da lista
 * — que é a ordem em que o servidor de mock os procura.
 */
export function mocksNaRota(existentes: readonly Mock[], method: string, path: string): Mock[] {
  const metodo = method.toUpperCase()
  return existentes.filter((m) => (m.method ?? '').toUpperCase() === metodo && mesmaRota(m.path ?? '', path))
}

/** O que responde numa rota: o primeiro ligado, na ordem da lista; null sem nenhum ligado. */
export function mockQueResponde(naRota: readonly Mock[]): Mock | null {
  return naRota.find((m) => m.enabled) ?? null
}

/**
 * Um mock novo do rascunho cuja rota já tem mock na coleção. Criado ao lado,
 * ele ficaria atrás do que já responde ali: o servidor de mock serve o
 * primeiro da rota, e o novo vai para o fim da lista.
 */
export interface ConflitoDeRota {
  /** O mock que "Substituir" reescreve: o que responde, ou o primeiro da rota. */
  substituido: Mock
  /** O que responde hoje na rota (o primeiro ligado); null sem nenhum ligado. */
  responde: Mock | null
  /** Quantos mocks a rota tem. */
  naRota: number
  /**
   * O substituído já é reescrito por outro mock deste rascunho (o revisto
   * dele, ou outro novo da mesma rota que veio antes): substituir de novo
   * faria dois PUT no mesmo mock, e o segundo apagaria o primeiro. Então só
   * resta criar outro.
   */
  ocupado?: boolean
}

/** O que fazer com um mock novo cuja rota já tem mock. */
export type DecisaoDoConflito = 'substituir' | 'criarOutro'

/** A decisão de quem não escolheu nada: substituir, para o gerado não ficar escondido. */
export const DECISAO_PADRAO: DecisaoDoConflito = 'substituir'

/**
 * Os conflitos do rascunho, pelo alvo. Só os mocks novos contam: um revisto
 * (`replaces`) já é a reescrita de um mock. Aberto do editor de um mock já
 * salvo (`converter`), é ESSE mock que se substitui quando ele está na rota;
 * senão, o que responde nela, ou o primeiro quando nenhum está ligado.
 */
export function conflitosDoRascunho(
  mocks: readonly GeneratedMock[],
  existentes: readonly Mock[],
  converter?: string,
  decisoes: ReadonlyMap<string, DecisaoDoConflito> = new Map(),
): Map<string, ConflitoDeRota> {
  const conflitos = new Map<string, ConflitoDeRota>()
  // Os mocks que o rascunho já reescreve: os revistos, e os que os conflitos
  // anteriores (na ordem do rascunho) decidiram substituir.
  const reescritos = new Set(mocks.filter((m) => m.replaces).map((m) => m.replaces))
  for (const m of mocks) {
    if (m.replaces) continue
    const naRota = mocksNaRota(existentes, m.method, m.path)
    if (naRota.length === 0) continue
    const responde = mockQueResponde(naRota)
    const doEditor = converter ? naRota.find((x) => x.id === converter) : undefined
    const substituido = doEditor ?? responde ?? naRota[0]
    const conflito: ConflitoDeRota = { substituido, responde, naRota: naRota.length }
    if (reescritos.has(substituido.id)) conflito.ocupado = true
    else if (decisaoDoConflito(conflito, decisoes.get(m.target)) === 'substituir') reescritos.add(substituido.id)
    conflitos.set(m.target, conflito)
  }
  return conflitos
}

/** A decisão que vale num conflito: a da pessoa, ou a padrão; com o substituído ocupado, só criar outro. */
export function decisaoDoConflito(conflito: ConflitoDeRota, escolhida: DecisaoDoConflito | undefined): DecisaoDoConflito {
  return conflito.ocupado ? 'criarOutro' : (escolhida ?? DECISAO_PADRAO)
}

/**
 * Os mocks do rascunho com a decisão de cada conflito aplicada: "Substituir"
 * vira a reescrita do mock que já está na rota (`replaces`), e "Criar outro"
 * continua um mock novo.
 */
export function comAsSubstituicoes(
  mocks: readonly GeneratedMock[],
  conflitos: ReadonlyMap<string, ConflitoDeRota>,
  decisoes: ReadonlyMap<string, DecisaoDoConflito>,
): GeneratedMock[] {
  return mocks.map((m) => {
    const conflito = conflitos.get(m.target)
    if (m.replaces || !conflito) return m
    if (decisaoDoConflito(conflito, decisoes.get(m.target)) !== 'substituir') return m
    return { ...m, replaces: conflito.substituido.id }
  })
}

/** Um mock criado a partir de um rascunho desta conversa. */
export interface CriadoNaConversa {
  id: string
  method: string
  path: string
}

/**
 * O que a pessoa fez com o rascunho e na conversa. Mora fora do rascunho
 * desenhado — que some ao ir para "Ajustar" e volta depois —, para o que já
 * foi gravado continuar gravado: sem isso, voltar ao rascunho, ou um ajuste
 * que traz de novo o mesmo alvo, criaria o mesmo mock duas vezes.
 */
export interface MemoriaDoRascunho {
  /** O rascunho a que `marcados` e `aplicados` se referem. */
  de: MockGenerationResult | null
  /** Os alvos marcados para gravar. */
  marcados: Set<string>
  /** Os alvos deste rascunho já gravados. */
  aplicados: Set<string>
  /**
   * Os mocks criados (ou substituídos) nesta conversa, pelo alvo. Vale entre
   * rascunhos: os alvos ficam fixos durante a conversa, e o T1 de um ajuste é
   * o mesmo T1.
   */
  criados: Map<string, CriadoNaConversa>
  /** O que a pessoa escolheu para cada mock novo cuja rota já tem mock; ausente é DECISAO_PADRAO. */
  decisoes: Map<string, DecisaoDoConflito>
}

/** A memória de um rascunho que acabou de chegar, com o que a conversa já criou. */
export function memoriaDoRascunho(
  resultado: MockGenerationResult | null,
  criados: Map<string, CriadoNaConversa> = new Map(),
): MemoriaDoRascunho {
  return {
    de: resultado,
    marcados: resultado ? marcadosPorPadrao(resultado) : new Set(),
    aplicados: new Set(),
    criados,
    decisoes: new Map(),
  }
}

/**
 * Os mocks do rascunho como serão gravados. Um mock novo cujo alvo já ganhou
 * um mock nesta conversa (mesmo método e caminho) passa a rever esse mock: o
 * ajuste troca o código do que foi criado, em vez de criar outro na mesma
 * rota.
 */
export function comOsCriados(
  mocks: readonly GeneratedMock[],
  criados: ReadonlyMap<string, CriadoNaConversa>,
): GeneratedMock[] {
  return mocks.map((m) => {
    if (m.replaces) return m
    const criado = criados.get(m.target)
    if (!criado || criado.method.toUpperCase() !== m.method.toUpperCase() || criado.path !== m.path) return m
    return { ...m, replaces: criado.id }
  })
}

/**
 * O corpo do POST de um mock novo do rascunho. Só os campos de um mock com
 * código: status, headers e corpo não valem nele, e quem decide é o
 * código. Sem nome, o da rota.
 */
export function mockParaCriar(m: GeneratedMock): Partial<Mock> {
  return {
    name: m.name.trim() || `${m.method} ${m.path}`,
    method: m.method,
    path: m.path,
    kind: 'code',
    code: m.code,
    enabled: true,
  }
}

/**
 * O corpo do PUT de um mock revisto: só o código. O PUT mescla, então nome,
 * caminho e o interruptor ficam como a pessoa os deixou — rever é trocar o
 * código, não o resto.
 */
export function mockParaAtualizar(m: GeneratedMock): Partial<Mock> {
  return { kind: 'code', code: m.code }
}

/**
 * De onde o diálogo de geração foi aberto, para já abrir com o alvo marcado:
 * as requisições (a aba em que se estava), os mocks com código a rever (o
 * "Ajustar com IA" de um mock) ou uma rota (o "Gerar com IA" de um mock novo
 * ou de resposta fixa), que o diálogo casa com a requisição dela.
 */
export interface AlvoInicial {
  requestIds?: string[]
  mockIds?: string[]
  rota?: { method: string; path: string }
  /**
   * O id do mock já salvo de cujo editor a geração foi aberta ("Gerar com
   * IA" num mock de resposta fixa). "Criar" converte esse mock, em vez de
   * criar outro na mesma rota, que ficaria atrás dele.
   */
  converter?: string
  /**
   * Abre no destino "Serviço em contêiner": o serviço a rever (`serviceId`,
   * do cabeçalho da aba dele) ou um serviço novo, com a linguagem já
   * escolhida (`preset`) ou Automática. `erro` é o "Corrigir com IA": a opção
   * do console vem ligada e o pedido já vem escrito. Num serviço novo vêm
   * marcadas só as `requestIds`; numa revisão, as da última geração gravada
   * no serviço (`aiTargets`), quando a lista de serviços chega.
   */
  servico?: { serviceId?: string; preset?: ServicePresetId; erro?: boolean }
}

/**
 * O que "Criar" gravou, para quem abriu o diálogo: quem abriu relê os mocks,
 * e a aba de mock de onde a geração foi aberta acompanha o que foi gravado
 * (`aposGeracao` do workspace) — recarrega o mock reescrito, ou dá lugar ao
 * mock criado na rota dela.
 */
export interface Aplicado {
  /** Os ids dos mocks que já existiam e foram reescritos (revistos, substituídos, convertidos). */
  atualizados: string[]
  /** Os mocks que a conversa criou ou substituiu até aqui, com a rota de cada um. */
  criados: CriadoNaConversa[]
  /**
   * No destino serviço: o serviço criado (`criado`) ou atualizado. É com ele
   * que o cartão "Gerar com IA" de uma aba de serviço novo dá lugar à aba do
   * serviço criado.
   */
  servico?: { id: string; criado: boolean }
}

/**
 * O alvo da geração aberta do editor de um mock, e se ela é o "Ajustar".
 *
 * Gravado com código (`saved`), a geração revê esse mock: ela lê o que está
 * no banco, e não o rascunho — por isso a decisão é pela versão salva, e o
 * editor avisa quando as duas diferem. Fora isso, o alvo é a rota do
 * rascunho, que o diálogo casa com a requisição dela; um mock já salvo como
 * resposta fixa é convertido ("Criar" o reescreve), e não deixado na rota na
 * frente do gerado.
 */
export function alvoDaGeracaoDoMock(
  draft: Pick<Mock, 'method' | 'path'>,
  saved: Pick<Mock, 'id' | 'kind'> | null,
): { alvo: AlvoInicial; refinar: boolean } {
  if (saved?.id && saved.kind === 'code') return { alvo: { mockIds: [saved.id] }, refinar: true }
  const rota = { method: draft.method || 'GET', path: draft.path || '/' }
  return { alvo: saved?.id ? { rota, converter: saved.id } : { rota }, refinar: false }
}
