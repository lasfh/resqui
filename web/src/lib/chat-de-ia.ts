/**
 * A geração com IA como chat: o histórico de pedidos e
 * respostas, a regra de quando a conversa com o modelo recomeça e o armazém
 * que guarda tudo isso fora dos componentes.
 *
 * O estado mora aqui, e não no componente do chat, porque o chat é desenhado
 * dentro de uma aba do painel (Configuração | Console | IA) que o Radix
 * desmonta quando a pessoa troca de painel ou de aba: a geração em curso e a
 * conversa têm de sobreviver a isso. Há um estado por dono — o serviço
 * (`servico:<id>`), o mock (`mock:<id>`) ou a aba de um novo
 * (`servico:novo:<n>`, `mock:novo:<n>`) —, que é justamente o id da aba: o
 * workspace, ao trocar o id de uma aba (o novo foi criado), muda o dono
 * (`moverDono`).
 *
 * O histórico gravado no servidor guarda só o resumo de cada resposta (as
 * notas, os avisos, quais arquivos mudaram e o estado); o conteúdo gerado vive
 * na memória, e só a resposta pendente da sessão pode ser aplicada.
 *
 * Tudo aqui é conta pura ou recebe a API por parâmetro: os testes rodam com
 * dublês, sem React.
 */

// Extensões escritas porque este módulo também é carregado direto pelo Node,
// nos testes, e lá elas são obrigatórias num import de valor.
import type { Textos } from '../i18n/index.ts'
import type { FimDaGeracao } from './api-ia.ts'
import {
  ESTADO_INICIAL_DA_GERACAO,
  comAsSubstituicoes,
  conflitosDoRascunho,
  reduzirGeracao,
  type AcaoDaGeracao,
  type EscolhaDaGeracao,
  type EstadoDaGeracao,
} from './geracao.ts'
import { criarControleDaGeracao, type ControleDaGeracao, type GerarMocks } from './geracao-acoes.ts'
import { marcasDosArquivos } from './geracao-servico.ts'
import type { GeneratedService, MockGenerationRequest, MockGenerationResult, MockGenerationTurn } from './ia-types'
import type { ServiceFile } from './servicos-types'
import { mockIdDaAba, servicoIdDaAba } from './tabs.ts'
import type { Mock } from './types'

// --- as entradas do histórico ---

/** Como o pedido terminou. */
export type EstadoDaEntrada = 'ok' | 'error' | 'cancelled'

/** O que a resposta fez com um arquivo (num mock, o "arquivo" é a rota). */
export type TipoDaMudanca = 'new' | 'changed' | 'removed'

export interface MudancaDaEntrada {
  path: string
  kind: TipoDaMudanca
}

/**
 * Uma entrada do histórico: um pedido e o resumo do que voltou. Só `id`,
 * `at`, `prompt` e `status` são obrigatórios; o resto só existe quando vale.
 */
export interface EntradaDoChat {
  id: string
  at: string
  prompt: string
  status: EstadoDaEntrada
  notes?: string
  warnings?: string[]
  error?: string
  provider?: string
  model?: string
  durationMs?: number
  changes?: MudancaDaEntrada[]
  applied?: boolean
  discarded?: boolean
  /** Quantos alvos foram junto. */
  targets?: number
  /** Se as últimas linhas do console foram junto. */
  console?: boolean
  /** O primeiro pedido de uma conversa nova: a tela desenha o separador antes dele. */
  fresh?: boolean
}

/** Quantas entradas o histórico guarda; passando disso, saem as mais antigas. */
export const MAX_ENTRADAS_DO_CHAT = 200

/** O que foi junto com um pedido, para a linha pequena embaixo dele. */
export interface PedidoDoChat {
  prompt: string
  targets: number
  console: boolean
  fresh: boolean
}

/** Um id que não se repete no histórico (o servidor recusa repetido, e aceita até 64 bytes). */
export function novoIdDeEntrada(): string {
  const c = (globalThis as { crypto?: { randomUUID?: () => string } }).crypto
  if (c?.randomUUID) return c.randomUUID()
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 12)}`
}

/** Os campos comuns a toda entrada: o pedido e o que foi junto. Os vazios não vão. */
function basesDaEntrada(pedido: PedidoDoChat, id: string, em: Date): EntradaDoChat {
  const entrada: EntradaDoChat = { id, at: em.toISOString(), prompt: pedido.prompt, status: 'ok' }
  if (pedido.targets > 0) entrada.targets = pedido.targets
  if (pedido.console) entrada.console = true
  if (pedido.fresh) entrada.fresh = true
  return entrada
}

/** A entrada de uma resposta que chegou: as notas, os avisos, o modelo e o que mudou. */
export function entradaDaResposta(
  pedido: PedidoDoChat,
  resultado: Pick<MockGenerationResult, 'notes' | 'warnings' | 'model' | 'durationMs'>,
  mudancas: readonly MudancaDaEntrada[],
  extra: { id: string; em: Date; provider?: string },
): EntradaDoChat {
  const entrada = basesDaEntrada(pedido, extra.id, extra.em)
  if (resultado.notes.trim()) entrada.notes = resultado.notes
  if (resultado.warnings.length > 0) entrada.warnings = [...resultado.warnings]
  if (extra.provider) entrada.provider = extra.provider
  if (resultado.model) entrada.model = resultado.model
  if (resultado.durationMs > 0) entrada.durationMs = Math.round(resultado.durationMs)
  if (mudancas.length > 0) entrada.changes = mudancas.map((m) => ({ path: m.path, kind: m.kind }))
  return entrada
}

/** As notas que o modelo escreveu numa saída anterior (o JSON cru de um turno); vazio se não der para ler. */
function notasDaSaida(output: string): string {
  try {
    const lido: unknown = JSON.parse(output)
    const notas = (lido as { notes?: unknown } | null)?.notes
    return typeof notas === 'string' ? notas : ''
  } catch {
    return ''
  }
}

/**
 * O histórico de uma conversa que aconteceu fora do chat (o diálogo de
 * vários mocks) e terminou gravando alguma coisa: uma entrada por pedido, na
 * ordem, e a última — a do rascunho gravado — aplicada, com o que mudou. Dos
 * pedidos anteriores só se sabe o texto e as notas (o que o diálogo guarda é
 * a saída crua de cada turno). É o que o chat do mock ou do serviço criado
 * mostra ao abrir: o pedido inicial e a resposta.
 */
export function entradasDaConversa(
  conversa: {
    turnos: readonly { prompt: string; output: string }[]
    pedido: string
    resultado: Pick<MockGenerationResult, 'notes' | 'warnings' | 'model' | 'durationMs' | 'output'>
    alvos: number
    provider?: string
  },
  mudancas: readonly MudancaDaEntrada[],
  extra: { em: Date; novoId: () => string },
): EntradaDoChat[] {
  // O último turno é o do rascunho gravado (quando o modelo devolveu a saída).
  const ultimo = conversa.turnos[conversa.turnos.length - 1]
  const anteriores = ultimo && ultimo.output === conversa.resultado.output ? conversa.turnos.slice(0, -1) : conversa.turnos
  const entradas = anteriores.map((turno, i) =>
    entradaDaResposta(
      { prompt: turno.prompt, targets: conversa.alvos, console: false, fresh: i === 0 },
      { notes: notasDaSaida(turno.output), warnings: [], model: '', durationMs: 0 },
      [],
      { id: extra.novoId(), em: extra.em },
    ),
  )
  entradas.push({
    ...entradaDaResposta(
      { prompt: conversa.pedido, targets: conversa.alvos, console: false, fresh: anteriores.length === 0 },
      conversa.resultado,
      mudancas,
      { id: extra.novoId(), em: extra.em, provider: conversa.provider },
    ),
    applied: true,
  })
  return entradas
}

/** A entrada de um pedido que falhou, com a mensagem do erro. */
export function entradaDoErro(pedido: PedidoDoChat, mensagem: string, extra: { id: string; em: Date }): EntradaDoChat {
  return { ...basesDaEntrada(pedido, extra.id, extra.em), status: 'error', error: mensagem }
}

/** A entrada de um pedido que a pessoa cancelou. */
export function entradaCancelada(pedido: PedidoDoChat, extra: { id: string; em: Date }): EntradaDoChat {
  return { ...basesDaEntrada(pedido, extra.id, extra.em), status: 'cancelled' }
}

/**
 * O que a resposta de um serviço muda: os arquivos novos, alterados e
 * removidos, pela mesma conta das marcas do rascunho. `atuais` são os
 * arquivos do serviço salvo (null num serviço novo, ou quando a leitura
 * falhou): sem eles, numa revisão, todo arquivo escrito conta como alterado,
 * porque não há como saber se ele já existia.
 */
export function mudancasDoServico(
  atuais: readonly ServiceFile[] | null,
  gerado: Pick<GeneratedService, 'serviceId' | 'files' | 'remove'>,
): MudancaDaEntrada[] {
  if (!atuais && gerado.serviceId) {
    const escritos = new Set(gerado.files.map((f) => f.path))
    return [
      ...gerado.files.map((f): MudancaDaEntrada => ({ path: f.path, kind: 'changed' })),
      ...gerado.remove.filter((p) => !escritos.has(p)).map((p): MudancaDaEntrada => ({ path: p, kind: 'removed' })),
    ]
  }
  const kinds = { novo: 'new', alterado: 'changed', removido: 'removed' } as const
  return marcasDosArquivos(atuais, gerado).flatMap((a) =>
    a.marca === 'igual' ? [] : [{ path: a.path, kind: kinds[a.marca] }],
  )
}

/**
 * O que a resposta de mocks muda: uma linha por mock, com a rota; o revisto é
 * "alterado". Com os mocks da coleção, também conta como alterado o mock novo
 * cuja rota já tem um: aplicar a resposta substitui o que está lá (o de
 * resposta fixa que se converte, `converter`, ou o que responde na rota).
 */
export function mudancasDosMocks(
  resultado: Pick<MockGenerationResult, 'mocks'>,
  existentes: readonly Mock[] = [],
  converter?: string,
): MudancaDaEntrada[] {
  const conflitos = conflitosDoRascunho(resultado.mocks, existentes, converter)
  return comAsSubstituicoes(resultado.mocks, conflitos, new Map()).map((m) => ({
    path: `${m.method} ${m.path}`,
    kind: m.replaces ? 'changed' : 'new',
  }))
}

/** O histórico com a entrada `id` mudada por `muda`; sem ela, o mesmo histórico. */
function comAEntrada(
  entradas: readonly EntradaDoChat[],
  id: string,
  muda: (e: EntradaDoChat) => EntradaDoChat,
): EntradaDoChat[] {
  return entradas.map((e) => (e.id === id ? muda(e) : e))
}

/** A resposta foi aplicada (criou ou atualizou o serviço ou o mock). */
export function marcarAplicada(entradas: readonly EntradaDoChat[], id: string): EntradaDoChat[] {
  return comAEntrada(entradas, id, (e) => {
    const { discarded: _d, ...resto } = e
    return { ...resto, applied: true }
  })
}

/** A pessoa descartou a resposta. */
export function marcarDescartada(entradas: readonly EntradaDoChat[], id: string): EntradaDoChat[] {
  return comAEntrada(entradas, id, (e) => {
    const { applied: _a, ...resto } = e
    return { ...resto, discarded: true }
  })
}

/** O histórico dentro do teto: passando de 200, saem as mais antigas. */
export function comTeto(entradas: readonly EntradaDoChat[]): EntradaDoChat[] {
  return entradas.length > MAX_ENTRADAS_DO_CHAT ? entradas.slice(-MAX_ENTRADAS_DO_CHAT) : [...entradas]
}

/**
 * Junta o histórico lido do servidor com o que já existia na memória (os
 * pedidos feitos enquanto a leitura não chegava, ou o histórico de um novo
 * que acabou de ser criado): na ordem do servidor, depois os que ele não
 * tem. Uma entrada que os dois têm fica com a versão da memória: ela só muda
 * aqui (aplicada, descartada), então é a mais nova. Dentro do teto.
 */
export function juntarHistoricos(doServidor: readonly EntradaDoChat[], daMemoria: readonly EntradaDoChat[]): EntradaDoChat[] {
  const daMemoriaPorId = new Map(daMemoria.map((e) => [e.id, e]))
  const ids = new Set(doServidor.map((e) => e.id))
  return comTeto([
    ...doServidor.map((e) => daMemoriaPorId.get(e.id) ?? e),
    ...daMemoria.filter((e) => !ids.has(e.id)),
  ])
}

/**
 * Como a tela mostra uma resposta: aplicada, descartada, não aplicada, ou
 * pendente — a resposta da sessão ainda à espera de Aplicar ou Descartar.
 */
export type SituacaoDaResposta = 'aplicada' | 'descartada' | 'naoAplicada' | 'pendente'

export function situacaoDaResposta(entrada: EntradaDoChat, pendente: string | null): SituacaoDaResposta {
  if (entrada.applied) return 'aplicada'
  if (entrada.discarded) return 'descartada'
  return entrada.id === pendente ? 'pendente' : 'naoAplicada'
}

/** Se o separador "Nova conversa" vem antes da entrada: ela começou uma conversa, e não é a primeira. */
export function separadorAntes(entradas: readonly EntradaDoChat[], i: number): boolean {
  return i > 0 && !!entradas[i]?.fresh
}

// --- a conversa com o modelo ---

/**
 * O que define a conversa: os alvos e as opções de contexto. Mudar qualquer
 * um faz o envio seguinte começar uma conversa nova com o modelo (turnos
 * zerados) — no lugar de travar os alvos, como o diálogo faz. Ficam de fora
 * o console (ligá-lo no meio da conversa é justamente o "Corrigir com o
 * erro"), o serviço e a linguagem (que o "Criar serviço" muda sem a pessoa
 * mexer na escolha). A ordem dos alvos não importa.
 */
export function chaveDaConversa(
  escolha: Pick<
    EscolhaDaGeracao,
    'requestIds' | 'mockIds' | 'includeExampleBodies' | 'includeRequestBodies' | 'includeLastResponses'
  >,
): string {
  return JSON.stringify([
    [...escolha.requestIds].sort(),
    [...escolha.mockIds].sort(),
    escolha.includeExampleBodies,
    escolha.includeRequestBodies,
    escolha.includeLastResponses,
  ])
}

/**
 * Se o próximo envio começa uma conversa nova: não há conversa em curso
 * (a primeira, ou depois de "Nova conversa"), ou a escolha não é mais a dela.
 */
export function conversaRecomeca(conversa: string | null, chave: string): boolean {
  return conversa === null || conversa !== chave
}

/** Os turnos que o próximo envio manda: nenhum quando a conversa recomeça. */
export function turnosDoProximoEnvio(
  estado: Pick<EstadoDoChat, 'conversa' | 'geracao'>,
  chave: string,
): MockGenerationTurn[] {
  return conversaRecomeca(estado.conversa, chave) ? [] : estado.geracao.turnos
}

/** O resumo da linha "Contexto": as partes já no idioma, juntadas com " · ". */
export function resumoDoContexto(partes: readonly (string | false | null | undefined)[]): string {
  return partes.filter((p): p is string => !!p).join(' · ')
}

/** As partes do resumo que são das opções de contexto e do console; o diálogo e o chat dizem o mesmo. */
export function partesDasOpcoes(
  t: Textos,
  escolha: Pick<EscolhaDaGeracao, 'includeExampleBodies' | 'includeRequestBodies' | 'includeLastResponses'>,
  comConsole = false,
): string[] {
  const c = t.ia.chat
  return [
    escolha.includeExampleBodies ? c.corposDosExemplos : '',
    escolha.includeExampleBodies && escolha.includeLastResponses ? c.ultimasRespostas : '',
    escolha.includeRequestBodies ? c.corposDasRequisicoes : '',
    comConsole ? c.console : '',
  ]
}

// --- o armazém ---

/** Onde o histórico de um dono mora no servidor: um serviço ou um mock salvo. */
export type DonoNoServidor = { tipo: 'servico' | 'mock'; id: string }

/** O dono salvo de uma chave (o id da aba); null num novo, que só tem histórico na memória. */
export function donoNoServidor(dono: string): DonoNoServidor | null {
  const servico = servicoIdDaAba(dono)
  if (servico) return { tipo: 'servico', id: servico }
  const mock = mockIdDaAba(dono)
  return mock ? { tipo: 'mock', id: mock } : null
}

/** As rotas `ai-chat`: `apiChatDeIA`, ou um dublê nos testes. */
export interface ApiDoChat {
  ler: (dono: DonoNoServidor) => Promise<EntradaDoChat[]>
  gravar: (dono: DonoNoServidor, entradas: EntradaDoChat[]) => Promise<unknown>
  apagar: (dono: DonoNoServidor) => Promise<unknown>
}

/** A resposta pendente da sessão: a única que pode ser aplicada. */
export interface PendenteDoChat {
  /** A entrada do histórico desta resposta. */
  entradaId: string
  resultado: MockGenerationResult
  /** As requisições marcadas no envio: vão gravadas no serviço ao aplicar (`aiTargets`). */
  alvos: string[]
  /** A geração foi num provedor local (o consumo diz "sem custo por token"). */
  local: boolean
}

/** Em que pé está a leitura do histórico gravado. */
export type LeituraDoHistorico = 'naoLido' | 'lendo' | 'lido' | 'falhou'

/** O estado do chat de um dono. Nunca é alterado no lugar: cada mudança troca o objeto. */
export interface EstadoDoChat {
  geracao: EstadoDaGeracao
  entradas: EntradaDoChat[]
  historico: LeituraDoHistorico
  /** O texto no campo do pedido. */
  pedido: string
  /** Os alvos e opções que a pessoa escolheu; null enquanto vale o padrão de quem desenha. */
  escolha: EscolhaDaGeracao | null
  /** A opção do console, quando a pessoa mexeu nela; null segue o estado do serviço. */
  consoleEscolhido: boolean | null
  /** A chave da escolha da conversa em curso (`chaveDaConversa`); null sem conversa. */
  conversa: string | null
  /** O pedido em curso, para a bolha dele aparecer enquanto a resposta não chega. */
  emCurso: PedidoDoChat | null
  /** Se a geração em curso é num provedor local. */
  local: boolean
  pendente: PendenteDoChat | null
  /** A resposta aplicada nesta sessão a um serviço: embaixo dela, o estado ao vivo. */
  aplicadoNaSessao: { entradaId: string; serviceId: string } | null
  /** Alguém pediu o foco no campo (os botões "Ajustar/Corrigir com IA"). */
  focoPedido: boolean
}

export const ESTADO_INICIAL_DO_CHAT: EstadoDoChat = Object.freeze({
  geracao: ESTADO_INICIAL_DA_GERACAO,
  entradas: [],
  historico: 'naoLido',
  pedido: '',
  escolha: null,
  consoleEscolhido: null,
  conversa: null,
  emCurso: null,
  local: false,
  pendente: null,
  aplicadoNaSessao: null,
  focoPedido: false,
}) as EstadoDoChat

/** O que `enviar` precisa: o corpo é montado com os turnos que o armazém decide. */
export interface EnvioDoChat {
  collectionId: string
  /** A chave da escolha deste envio (`chaveDaConversa`). */
  chave: string
  /** O texto do pedido, já sem os espaços das pontas. */
  prompt: string
  montar: (turnos: MockGenerationTurn[]) => MockGenerationRequest
  targets: number
  console: boolean
  /** As requisições marcadas (vão ao serviço como `aiTargets`). */
  alvos: string[]
  local: boolean
  provider?: string
  /** O que a resposta muda, para o resumo gravado. Uma falha aqui vale lista vazia. */
  mudancas: (resultado: MockGenerationResult) => MudancaDaEntrada[] | Promise<MudancaDaEntrada[]>
}

/** As dependências do armazém: a geração, as rotas do histórico, o relógio e o aviso. */
export interface DependenciasDoArmazem {
  gerar: GerarMocks
  api: ApiDoChat
  agora?: () => Date
  novoId?: () => string
  /** O aviso de que o histórico não foi gravado, com o erro: uma vez por dono. */
  avisarFalhaAoGravar?: (err: unknown) => void
  /** O aviso de que limpar não apagou o histórico do servidor, com o erro. */
  avisarFalhaAoLimpar?: (err: unknown) => void
  /** O texto da conexão que caiu sem resposta. */
  textoDaCortada?: () => string
}

/** Um dono no armazém: o estado, quem o assina e o controle da geração. */
interface Celula {
  dono: string
  estado: EstadoDoChat
  controle: ControleDaGeracao
  ouvintes: Set<() => void>
  /** As gravações em fila: uma de cada vez, na ordem, para a última valer. */
  fila: Promise<unknown>
  avisouFalha: boolean
}

export interface ArmazemDoChat {
  /** O estado de agora (o mesmo objeto enquanto nada muda): é o `getSnapshot`. */
  ler(dono: string): EstadoDoChat
  /** Avisa cada mudança do dono; devolve a função que para de avisar. */
  assinar(dono: string, ouvinte: () => void): () => void
  /** Lê o histórico gravado, uma vez por dono salvo; num novo, nada. */
  garantirHistorico(dono: string): Promise<void>
  mudarPedido(dono: string, pedido: string): void
  mudarEscolha(dono: string, escolha: EscolhaDaGeracao): void
  mudarConsole(dono: string, ligado: boolean): void
  /** Envia o pedido. Devolve como terminou, ou null quando já havia uma geração em curso. */
  enviar(dono: string, envio: EnvioDoChat): Promise<FimDaGeracao | null>
  cancelar(dono: string): void
  /** Começa uma conversa nova: os turnos zeram, o histórico à vista fica. */
  novaConversa(dono: string): void
  /** Acrescenta ao histórico do dono entradas feitas fora do chat (o diálogo de vários mocks) e grava. */
  registrar(dono: string, entradas: readonly EntradaDoChat[]): void
  /** A resposta pendente foi aplicada; num serviço, o estado ao vivo dele aparece embaixo. */
  aplicada(dono: string, entradaId: string, serviceId?: string): void
  /** Descarta a resposta pendente: ela sai da conversa com o modelo. */
  descartar(dono: string): void
  /** Apaga o histórico (do servidor também) e a conversa. */
  limpar(dono: string): Promise<void>
  /** Leva o foco ao campo; com `pedido`, escreve-o se o campo estiver vazio (ou sempre, com `trocar`). */
  pedirFoco(dono: string, opcoes?: { pedido?: string; trocar?: boolean; console?: boolean }): void
  consumirFoco(dono: string): void
  /** O dono mudou de chave (o novo foi criado): o estado vai junto, e o histórico é gravado no novo dono. */
  moverDono(antigo: string, novo: string): void
  /** Esquece o dono (apagado, ou a aba de um novo fechada), cancelando a geração em curso. */
  esquecer(dono: string): void
}

/** O armazém dos chats, com as dependências dadas. O da tela é um só (hooks/use-chat-de-ia.ts). */
export function criarArmazemDoChat(dep: DependenciasDoArmazem): ArmazemDoChat {
  const agora = dep.agora ?? (() => new Date())
  const novoId = dep.novoId ?? novoIdDeEntrada
  const celulas = new Map<string, Celula>()

  const avisar = (c: Celula) => {
    for (const ouvinte of [...c.ouvintes]) ouvinte()
  }

  const mudar = (c: Celula, muda: (e: EstadoDoChat) => EstadoDoChat) => {
    const novo = muda(c.estado)
    if (novo === c.estado) return
    c.estado = novo
    avisar(c)
  }

  const obter = (dono: string): Celula => {
    let c = celulas.get(dono)
    if (c) return c
    const celula: Celula = {
      dono,
      estado: ESTADO_INICIAL_DO_CHAT,
      ouvintes: new Set(),
      fila: Promise.resolve(),
      avisouFalha: false,
      // O laço de uma geração despacha na célula, e não pela chave: se o dono
      // mudar no meio (o novo foi criado), a resposta chega ao dono novo.
      controle: criarControleDaGeracao(dep.gerar, (acao: AcaoDaGeracao) =>
        mudar(celula, (e) => ({ ...e, geracao: reduzirGeracao(e.geracao, acao) })),
      ),
    }
    c = celula
    celulas.set(dono, c)
    return c
  }

  /** O aviso de que o histórico não foi gravado: uma vez por dono. A geração segue. */
  const avisarFalha = (c: Celula, err: unknown) => {
    if (c.avisouFalha) return
    c.avisouFalha = true
    dep.avisarFalhaAoGravar?.(err)
  }

  /**
   * Grava o histórico inteiro do dono salvo; num novo, nada (vai quando ele
   * for criado). O PUT troca a lista inteira, então só se grava depois de ler
   * o que o servidor tem: antes disso (a leitura não foi feita, corre ou
   * falhou), a gravação é a da leitura, que junta os dois e grava.
   */
  const gravar = (c: Celula) => {
    const servidor = donoNoServidor(c.dono)
    if (!servidor) return
    if (c.estado.historico !== 'lido') {
      void garantirHistorico(c.dono)
      return
    }
    const entradas = c.estado.entradas
    c.fila = c.fila.then(() => dep.api.gravar(servidor, entradas)).catch((err: unknown) => avisarFalha(c, err))
  }

  const acrescentar = (c: Celula, entrada: EntradaDoChat) =>
    mudar(c, (e) => ({ ...e, entradas: comTeto([...e.entradas, entrada]) }))

  async function garantirHistorico(dono: string) {
    const servidor = donoNoServidor(dono)
    if (!servidor) return
    const c = obter(dono)
    if (c.estado.historico !== 'naoLido' && c.estado.historico !== 'falhou') return
    mudar(c, (e) => ({ ...e, historico: 'lendo' }))
    try {
      const lidas = await dep.api.ler(servidor)
      // O dono pode ter sido esquecido ou mudado enquanto a leitura corria.
      if (celulas.get(c.dono) !== c || c.dono !== dono) return
      const daMemoria = c.estado.entradas
      mudar(c, (e) => ({ ...e, entradas: juntarHistoricos(lidas, daMemoria), historico: 'lido' }))
      // O que a memória tinha (pedidos feitos durante a leitura, o histórico
      // de um novo que acabou de ser criado, uma resposta aplicada) vai junto.
      if (daMemoria.length > 0) gravar(c)
    } catch (err) {
      if (celulas.get(c.dono) !== c || c.dono !== dono) return
      mudar(c, (e) => ({ ...e, historico: 'falhou' }))
      // Havia o que gravar, e não dá sem saber o que o servidor tem.
      if (c.estado.entradas.length > 0) avisarFalha(c, err)
    }
  }

  return {
    ler: (dono) => celulas.get(dono)?.estado ?? ESTADO_INICIAL_DO_CHAT,

    assinar(dono, ouvinte) {
      const c = obter(dono)
      c.ouvintes.add(ouvinte)
      return () => {
        // A célula pode ter mudado de dono: tira o ouvinte da de agora também.
        c.ouvintes.delete(ouvinte)
        celulas.get(dono)?.ouvintes.delete(ouvinte)
      }
    },

    garantirHistorico,

    mudarPedido: (dono, pedido) => mudar(obter(dono), (e) => (e.pedido === pedido ? e : { ...e, pedido })),
    mudarEscolha: (dono, escolha) => mudar(obter(dono), (e) => ({ ...e, escolha })),
    mudarConsole: (dono, ligado) => mudar(obter(dono), (e) => ({ ...e, consoleEscolhido: ligado })),

    async enviar(dono, envio) {
      const c = obter(dono)
      if (c.controle.emCurso()) return null
      const fresh = conversaRecomeca(c.estado.conversa, envio.chave)
      const pedido: PedidoDoChat = { prompt: envio.prompt, targets: envio.targets, console: envio.console, fresh }
      // Uma conversa nova começa sem os turnos da anterior; o resultado da
      // anterior (se pendente) continua à mão para aplicar.
      mudar(c, (e) => ({
        ...e,
        geracao: fresh ? { ...e.geracao, turnos: [] } : e.geracao,
        conversa: envio.chave,
        emCurso: pedido,
        local: envio.local,
        pedido: '',
      }))
      const corpo = envio.montar(c.estado.geracao.turnos)
      const fim = await c.controle.gerar(envio.collectionId, corpo)
      const extra = () => ({ id: novoId(), em: agora() })
      if (!fim) {
        mudar(c, (e) => ({ ...e, emCurso: null }))
        return null
      }
      if (fim.tipo === 'resultado') {
        let mudancas: MudancaDaEntrada[] = []
        try {
          mudancas = await envio.mudancas(fim.resultado)
        } catch {
          // Sem a lista do que mudou, o resumo vai sem ela.
        }
        const entrada = entradaDaResposta(pedido, fim.resultado, mudancas, { ...extra(), provider: envio.provider })
        mudar(c, (e) => ({
          ...e,
          emCurso: null,
          entradas: comTeto([...e.entradas, entrada]),
          pendente: { entradaId: entrada.id, resultado: fim.resultado, alvos: [...envio.alvos], local: envio.local },
        }))
      } else if (fim.tipo === 'erro' && fim.kind === 'changed') {
        // Nada foi enviado: o destino que a pessoa viu não é mais o da
        // configuração. O pedido volta ao campo, sem entrada no histórico, e
        // a conversa fica como estava (o turno não aconteceu).
        mudar(c, (e) => ({
          ...e,
          emCurso: null,
          pedido: e.pedido || envio.prompt,
          geracao: reduzirGeracao(e.geracao, { tipo: 'ajustar' }),
        }))
        return fim
      } else if (fim.tipo === 'cancelada') {
        acrescentar(c, entradaCancelada(pedido, extra()))
        // O texto volta ao campo, para a pessoa mexer e mandar de novo.
        mudar(c, (e) => ({ ...e, emCurso: null, pedido: e.pedido || envio.prompt }))
      } else {
        const mensagem = fim.tipo === 'erro' ? fim.mensagem : (dep.textoDaCortada?.() ?? '')
        acrescentar(c, entradaDoErro(pedido, mensagem || c.estado.geracao.erro?.mensagem || '', extra()))
        mudar(c, (e) => ({ ...e, emCurso: null }))
      }
      gravar(c)
      return fim
    },

    cancelar: (dono) => celulas.get(dono)?.controle.cancelar(),

    novaConversa: (dono) =>
      mudar(obter(dono), (e) => ({ ...e, conversa: null, geracao: { ...e.geracao, turnos: [] } })),

    registrar(dono, entradas) {
      if (entradas.length === 0) return
      const c = obter(dono)
      mudar(c, (e) => ({ ...e, entradas: comTeto([...e.entradas, ...entradas]) }))
      // Sem o histórico lido, a gravação é a da leitura, que junta o que o
      // servidor tem com estas e grava (ver `gravar`).
      gravar(c)
    },

    aplicada(dono, entradaId, serviceId) {
      const c = obter(dono)
      mudar(c, (e) => ({
        ...e,
        entradas: marcarAplicada(e.entradas, entradaId),
        pendente: e.pendente?.entradaId === entradaId ? null : e.pendente,
        aplicadoNaSessao: serviceId ? { entradaId, serviceId } : e.aplicadoNaSessao,
      }))
      gravar(c)
    },

    descartar(dono) {
      const c = obter(dono)
      const pendente = c.estado.pendente
      if (!pendente) return
      mudar(c, (e) => {
        // A resposta descartada sai da conversa: o modelo não deve continuar
        // a partir de uma saída que a pessoa jogou fora. Só se ela era a
        // última da conversa e entrou como turno (veio com a saída).
        const ultimo = e.geracao.turnos.at(-1)
        const tirar = !!pendente.resultado.output && ultimo?.output === pendente.resultado.output
        return {
          ...e,
          entradas: marcarDescartada(e.entradas, pendente.entradaId),
          pendente: null,
          geracao: {
            ...e.geracao,
            turnos: tirar ? e.geracao.turnos.slice(0, -1) : e.geracao.turnos,
            resultado: e.geracao.resultado === pendente.resultado ? null : e.geracao.resultado,
          },
        }
      })
      gravar(c)
    },

    async limpar(dono) {
      const c = obter(dono)
      if (c.controle.emCurso()) return
      mudar(c, (e) => ({
        ...ESTADO_INICIAL_DO_CHAT,
        // O que é da tela, e não da conversa, fica.
        historico: e.historico === 'falhou' ? 'naoLido' : e.historico,
        escolha: e.escolha,
        consoleEscolhido: e.consoleEscolhido,
        pedido: e.pedido,
      }))
      const servidor = donoNoServidor(c.dono)
      if (!servidor) return
      // Atrás de qualquer gravação em fila: senão ela regravaria o que se apagou.
      const apagar = c.fila.then(() => dep.api.apagar(servidor))
      c.fila = apagar.catch(() => {})
      try {
        await apagar
      } catch (err) {
        dep.avisarFalhaAoLimpar?.(err)
      }
    },

    pedirFoco(dono, opcoes = {}) {
      mudar(obter(dono), (e) => ({
        ...e,
        focoPedido: true,
        pedido: opcoes.pedido !== undefined && (opcoes.trocar || !e.pedido.trim()) ? opcoes.pedido : e.pedido,
        consoleEscolhido: opcoes.console ? true : e.consoleEscolhido,
      }))
    },

    consumirFoco: (dono) => {
      const c = celulas.get(dono)
      if (c?.estado.focoPedido) mudar(c, (e) => ({ ...e, focoPedido: false }))
    },

    moverDono(antigo, novo) {
      const c = celulas.get(antigo)
      if (!c || antigo === novo) return
      celulas.delete(antigo)
      const destino = celulas.get(novo)
      c.dono = novo
      if (destino) {
        // O novo dono já tinha estado (o mock criado substituiu um que já
        // tinha conversa): fica o histórico dos dois, o dele primeiro.
        for (const ouvinte of destino.ouvintes) c.ouvintes.add(ouvinte)
        destino.controle.cancelar()
        c.estado = { ...c.estado, entradas: juntarHistoricos(destino.estado.entradas, c.estado.entradas) }
      }
      // O histórico do dono novo é lido de novo, e o que só a memória tinha
      // vai junto para o servidor (`garantirHistorico`). Sem nada na memória,
      // a leitura fica para quando o chat dele aparecer.
      c.estado = { ...c.estado, historico: 'naoLido' }
      celulas.set(novo, c)
      avisar(c)
      if (c.estado.entradas.length > 0) void garantirHistorico(novo)
    },

    esquecer(dono) {
      const c = celulas.get(dono)
      if (!c) return
      c.controle.cancelar()
      celulas.delete(dono)
      c.estado = ESTADO_INICIAL_DO_CHAT
      avisar(c)
    },
  }
}
