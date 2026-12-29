/**
 * O estado da tela de uma rodada de coleção, montado a partir dos eventos do
 * servidor por um redutor puro.
 *
 * Puro de propósito: é aqui que mora o que pode dar errado numa rodada — a
 * conexão que cai no meio, o `done` que chega com `aborted`, o evento atrasado
 * depois de você parar —, e cada um desses casos se testa com uma sequência de
 * eventos, sem navegador. O componente só despacha e desenha.
 */

import type {
  CollectionRunPayload,
  RunFailure,
  RunSummary,
  RunnerEvent,
  RunnerItem,
  RunnerNext,
  RunnerRequestEvent,
  RunnerResponseSummary,
} from './runner-types'
import type { ConsoleEntry, ResponseModel, ScriptReport, TestResult } from './types'
// Com extensão: este módulo é carregado direto pelo Node, nos testes.
import { formatarNumero, textos } from '../i18n/index.ts'

// ---------------------------------------------------------------------------
// Configuração → corpo do pedido
// ---------------------------------------------------------------------------

/** O arquivo de dados escolhido, já lido como texto. */
export interface DadosDaRodada {
  nome: string
  formato: 'csv' | 'json'
  conteudo: string
  /** Linhas que a prévia contou; é o número de iterações que ele sugere. */
  linhas: number
}

/** O que a tela de configuração edita antes de rodar. */
export interface ConfiguracaoDaRodada {
  /** Nulo roda a coleção inteira. */
  folderId: string | null
  /** As requisições do escopo, na ordem em que vão rodar. */
  ordem: string[]
  /** As que você desmarcou: ficam na lista, mas não rodam. */
  desmarcadas: string[]
  environmentId: string | null
  iteracoes: number
  atrasoMs: number
  dados: DadosDaRodada | null
  pararNoErro: boolean
  pararNaFalha: boolean
  manterVariaveis: boolean
  guardarRespostas: boolean
}

/**
 * A configuração de partida para um escopo. Os padrões são os do Collection
 * Runner do Postman, menos dois: manter variáveis nasce desligado, porque o
 * Resqui grava tudo no banco e rodar uma coleção não deveria mudar o que está
 * salvo sem você pedir; guardar respostas também, porque mil corpos inteiros
 * na memória da página custam caro, e o resumo de cada resposta vem sempre.
 */
export function configuracaoInicial(
  ordem: string[],
  folderId: string | null,
  environmentId: string | null,
): ConfiguracaoDaRodada {
  return {
    folderId,
    ordem,
    desmarcadas: [],
    environmentId,
    iteracoes: 1,
    atrasoMs: 0,
    dados: null,
    pararNoErro: true,
    pararNaFalha: false,
    manterVariaveis: false,
    guardarRespostas: false,
  }
}

/** As requisições que vão rodar, na ordem escolhida. */
export function selecionadas(config: ConfiguracaoDaRodada): string[] {
  const fora = new Set(config.desmarcadas)
  return config.ordem.filter((id) => !fora.has(id))
}

/** Teto de iterações aceito pela tela — o mesmo teto de execuções do servidor. */
export const MAX_ITERACOES = 10_000
/** Um minuto entre requisições já é parada, não atraso. */
export const MAX_ATRASO_MS = 60_000

/**
 * O que impede a rodada de começar, em texto para a tela; `null` quando nada
 * impede. O tamanho do arquivo de dados é conferido por quem o escolhe.
 */
export function problemaDaConfiguracao(config: ConfiguracaoDaRodada): string | null {
  // No idioma em vigor na hora da chamada: quem desenha chama a cada desenho.
  const t = textos().rodada.configuracaoInvalida
  if (selecionadas(config).length === 0) return t.marqueUma
  if (!Number.isInteger(config.iteracoes) || config.iteracoes < 1) {
    return t.iteracoesInteiras
  }
  if (config.iteracoes > MAX_ITERACOES) {
    return t.iteracoesAte(formatarNumero(MAX_ITERACOES))
  }
  if (!Number.isFinite(config.atrasoMs) || config.atrasoMs < 0 || config.atrasoMs > MAX_ATRASO_MS) {
    return t.atrasoEntre(formatarNumero(MAX_ATRASO_MS))
  }
  return null
}

/**
 * Monta o corpo de `POST /collections/{id}/run`. `planoPadrao` é a ordem da
 * tela no escopo escolhido: quando a seleção é ela inteira, sem nada desmarcado
 * nem reordenado, `requestIds` não vai — o servidor monta o mesmo plano, e um
 * pedido sem a lista continua certo se a coleção mudar entre abrir o diálogo e
 * rodar.
 */
export function montarPedido(
  config: ConfiguracaoDaRodada,
  planoPadrao: string[],
): CollectionRunPayload {
  const ids = selecionadas(config)
  const mesmoPlano = ids.length === planoPadrao.length && ids.every((id, i) => id === planoPadrao[i])

  const pedido: CollectionRunPayload = {}
  if (config.folderId) pedido.folderId = config.folderId
  if (!mesmoPlano) pedido.requestIds = ids
  if (config.environmentId) pedido.environmentId = config.environmentId
  pedido.iterations = Math.max(1, Math.trunc(config.iteracoes) || 1)
  if (config.atrasoMs > 0) pedido.delayMs = Math.trunc(config.atrasoMs)
  if (config.dados) pedido.data = { format: config.dados.formato, content: config.dados.conteudo }
  pedido.stopOnError = config.pararNoErro
  pedido.stopOnFailure = config.pararNaFalha
  pedido.persistVariables = config.manterVariaveis
  pedido.saveResponses = config.guardarRespostas
  return pedido
}

/**
 * Move um item da lista `delta` casas (negativo sobe). Fora dos limites não
 * faz nada e devolve a mesma lista.
 */
export function moverNaOrdem<T>(lista: T[], indice: number, delta: number): T[] {
  const destino = indice + delta
  if (indice < 0 || indice >= lista.length || destino < 0 || destino >= lista.length) return lista
  const nova = lista.slice()
  const [item] = nova.splice(indice, 1)
  nova.splice(destino, 0, item)
  return nova
}

// ---------------------------------------------------------------------------
// Eventos → estado da tela
// ---------------------------------------------------------------------------

/**
 * Onde a rodada está. `concluida` é a rodada que recebeu o `done` — inclusive
 * a que o servidor interrompeu (veja `abortada`); `parada` é a que você parou;
 * `falhou` é a que não pôde começar ou perdeu a conexão no meio.
 */
export type FaseDaRodada = 'ociosa' | 'rodando' | 'concluida' | 'parada' | 'falhou'

/** Uma requisição terminada, como a tela a guarda. */
export interface ResultadoDaRequisicao {
  /** Ordem de chegada na rodada, a partir de zero: a identidade da linha. */
  indice: number
  iteration: number
  position: number
  item: RunnerItem
  response: RunnerResponseSummary
  tests: TestResult[]
  console: ConsoleEntry[]
  script?: ScriptReport
  skipped: boolean
  next?: RunnerNext
  full?: ResponseModel
  /** Erro de envio, de script ou asserção reprovada: é o que o filtro usa. */
  falhou: boolean
}

/** Contas que andam junto com os resultados, para a tela não refazê-las. */
export interface TotaisAoVivo {
  requisicoes: number
  comFalha: number
  puladas: number
  testesAprovados: number
  testesReprovados: number
  testesPulados: number
}

export interface EstadoDaRodada {
  fase: FaseDaRodada
  colecao: { id: string; name: string } | null
  plano: RunnerItem[]
  iteracoes: number
  /** A iteração em curso, a partir de zero; -1 antes da primeira. */
  iteracao: number
  /** A requisição que está sendo enviada agora. */
  corrente: { iteration: number; position: number; item: RunnerItem } | null
  resultados: ResultadoDaRequisicao[]
  totais: TotaisAoVivo
  /** O resumo do servidor; nulo enquanto o `done` não chega. */
  resumo: RunSummary | null
  /** O servidor encerrou antes do fim do plano (parar no erro ou na falha). */
  abortada: boolean
  erro: string | null
  /** Relógio de quem despacha, em ms; servem à duração quando o `done` falta. */
  iniciadaEm: number | null
  terminadaEm: number | null
}

export type AcaoDaRodada =
  /** Uma rodada nova começa: zera tudo. */
  | { tipo: 'iniciar'; em: number }
  | { tipo: 'evento'; evento: RunnerEvent }
  /** Você parou: a conexão foi fechada e nada mais vai chegar. */
  | { tipo: 'parar'; em: number }
  /** A rodada não começou, ou a conexão caiu antes do `done`. */
  | { tipo: 'falhar'; mensagem: string; em: number }
  /** Volta à configuração, esquecendo a rodada anterior. */
  | { tipo: 'limpar' }

const TOTAIS_ZERADOS: TotaisAoVivo = {
  requisicoes: 0,
  comFalha: 0,
  puladas: 0,
  testesAprovados: 0,
  testesReprovados: 0,
  testesPulados: 0,
}

export const ESTADO_INICIAL: EstadoDaRodada = {
  fase: 'ociosa',
  colecao: null,
  plano: [],
  iteracoes: 0,
  iteracao: -1,
  corrente: null,
  resultados: [],
  totais: TOTAIS_ZERADOS,
  resumo: null,
  abortada: false,
  erro: null,
  iniciadaEm: null,
  terminadaEm: null,
}

/**
 * Uma requisição falhou quando o envio falhou, quando um script quebrou ou
 * quando uma asserção foi reprovada — as três fontes de falha do Newman. Teste
 * pulado não é reprovado.
 */
export function resultadoFalhou(r: {
  response: RunnerResponseSummary
  tests?: TestResult[] | null
  script?: ScriptReport
}): boolean {
  if (r.response?.error) return true
  if (r.script?.preRequestError || r.script?.testError) return true
  return (r.tests ?? []).some((t) => !t.passed && !t.skipped)
}

function resultadoDoEvento(ev: RunnerRequestEvent, indice: number): ResultadoDaRequisicao {
  const tests = ev.tests ?? []
  const resultado: ResultadoDaRequisicao = {
    indice,
    iteration: ev.iteration,
    position: ev.position,
    item: ev.item,
    response: ev.response,
    tests,
    console: ev.console ?? [],
    skipped: Boolean(ev.skipped || ev.script?.skipped),
    falhou: resultadoFalhou({ response: ev.response, tests, script: ev.script }),
  }
  if (ev.script) resultado.script = ev.script
  if (ev.next) resultado.next = ev.next
  if (ev.full) resultado.full = ev.full
  return resultado
}

function somar(totais: TotaisAoVivo, r: ResultadoDaRequisicao): TotaisAoVivo {
  let aprovados = 0
  let reprovados = 0
  let pulados = 0
  for (const t of r.tests) {
    if (t.skipped) pulados++
    else if (t.passed) aprovados++
    else reprovados++
  }
  return {
    requisicoes: totais.requisicoes + 1,
    comFalha: totais.comFalha + (r.falhou ? 1 : 0),
    puladas: totais.puladas + (r.skipped ? 1 : 0),
    testesAprovados: totais.testesAprovados + aprovados,
    testesReprovados: totais.testesReprovados + reprovados,
    testesPulados: totais.testesPulados + pulados,
  }
}

/** Uma fase que não recebe mais eventos: o que chegar depois é resto de conexão. */
function encerrada(fase: FaseDaRodada): boolean {
  return fase === 'concluida' || fase === 'parada' || fase === 'falhou'
}

function aplicarEvento(estado: EstadoDaRodada, ev: RunnerEvent): EstadoDaRodada {
  // Um evento depois de parar, de falhar ou do `done` não muda a tela: você
  // parou vendo uma coisa, e ela não deve mudar por baixo de você.
  if (encerrada(estado.fase)) return estado
  // Sem `iniciar` (quem despacha esqueceu), o primeiro evento já é a rodada.
  const base = estado.fase === 'ociosa' ? { ...estado, fase: 'rodando' as const } : estado

  switch (ev.type) {
    case 'start':
      return {
        ...base,
        colecao: ev.collection ?? null,
        plano: ev.plan ?? [],
        iteracoes: ev.iterations,
      }
    case 'iteration':
      return { ...base, iteracao: ev.iteration, iteracoes: ev.iterations || base.iteracoes }
    case 'progress':
      return {
        ...base,
        iteracao: ev.iteration,
        corrente: { iteration: ev.iteration, position: ev.position, item: ev.item },
      }
    case 'request': {
      const resultado = resultadoDoEvento(ev, base.resultados.length)
      return {
        ...base,
        iteracao: ev.iteration,
        corrente: null,
        resultados: base.resultados.concat(resultado),
        totais: somar(base.totais, resultado),
      }
    }
    case 'done':
      return {
        ...base,
        fase: 'concluida',
        corrente: null,
        resumo: ev.summary ?? null,
        abortada: Boolean(ev.aborted),
        erro: ev.error || null,
      }
    default:
      return base
  }
}

/** O redutor da tela da rodada. */
export function reduzirRodada(estado: EstadoDaRodada, acao: AcaoDaRodada): EstadoDaRodada {
  switch (acao.tipo) {
    case 'iniciar':
      return { ...ESTADO_INICIAL, fase: 'rodando', iniciadaEm: acao.em }
    case 'evento':
      return aplicarEvento(estado, acao.evento)
    case 'parar':
      if (estado.fase !== 'rodando') return estado
      return { ...estado, fase: 'parada', corrente: null, terminadaEm: acao.em }
    case 'falhar':
      // Uma rodada já concluída não "falha" depois: o que importa já chegou.
      if (encerrada(estado.fase)) return estado
      return { ...estado, fase: 'falhou', corrente: null, erro: acao.mensagem, terminadaEm: acao.em }
    case 'limpar':
      return ESTADO_INICIAL
  }
}

/**
 * O avanço da rodada. O esperado é o plano vezes as iterações; um
 * `setNextRequest` que volta atrás pode fazer passar disso, e então o
 * esperado acompanha o feito — a barra fica cheia em vez de passar do fim.
 */
export function progressoDaRodada(estado: EstadoDaRodada): {
  feitas: number
  esperadas: number
  fracao: number
} {
  const feitas = estado.resultados.length
  const planejadas = estado.plano.length * Math.max(estado.iteracoes, 1)
  const esperadas = Math.max(planejadas, feitas)
  // Concluída é cheia mesmo que um script tenha pulado requisições; a que o
  // servidor interrompeu fica onde parou.
  if (estado.fase === 'concluida' && !estado.abortada) return { feitas, esperadas, fracao: 1 }
  return { feitas, esperadas, fracao: esperadas === 0 ? 0 : feitas / esperadas }
}

// ---------------------------------------------------------------------------
// Resumo, filtro e páginas
// ---------------------------------------------------------------------------

/**
 * As falhas de um resultado, na ordem do Newman: erro de envio, erro do
 * pré-script, asserções reprovadas e erro do script de teste.
 */
export function falhasDoResultado(r: ResultadoDaRequisicao): RunFailure[] {
  const item = { id: r.item.id, name: r.item.name }
  const falhas: RunFailure[] = []
  const em = (source: RunFailure['source'], message: string, test?: string): RunFailure => {
    const falha: RunFailure = { iteration: r.iteration, item, source, message }
    if (test !== undefined) falha.test = test
    return falha
  }
  if (r.response.error) falhas.push(em('request', r.response.error))
  if (r.script?.preRequestError) falhas.push(em('script', r.script.preRequestError))
  for (const t of r.tests) {
    if (!t.passed && !t.skipped) falhas.push(em('assertion', t.error ?? '', t.name))
  }
  if (r.script?.testError) falhas.push(em('script', r.script.testError))
  return falhas
}

/**
 * O resumo da rodada: o do servidor quando o `done` chegou, senão uma conta
 * feita com o que a tela recebeu — é o caso da rodada que você parou ou que
 * perdeu a conexão. A conta local não sabe quantos scripts existiam sem
 * relatar nada, então conta só os que deixaram rastro (um teste, uma linha de
 * console, um erro).
 */
export function resumoDaRodada(estado: EstadoDaRodada): { resumo: RunSummary; parcial: boolean } {
  if (estado.resumo) return { resumo: estado.resumo, parcial: false }

  const rs = estado.resultados
  const iteracoes = new Set(rs.map((r) => r.iteration))
  const enviadas = rs.filter((r) => !r.skipped)
  const tempos = enviadas.filter((r) => !r.response.error).map((r) => r.response.durationMs)
  const media = tempos.length ? tempos.reduce((a, b) => a + b, 0) / tempos.length : 0
  const variancia = tempos.length
    ? tempos.reduce((a, t) => a + (t - media) ** 2, 0) / tempos.length
    : 0

  const temFase = (r: ResultadoDaRequisicao, fase: 'prerequest' | 'test') =>
    r.tests.some((t) => t.phase === fase) || r.console.some((c) => c.phase === fase)

  const comPre = rs.filter((r) => r.script?.preRequestError || temFase(r, 'prerequest'))
  const comTeste = rs.filter(
    (r) => r.script?.testError || temFase(r, 'test') || r.tests.some((t) => !t.phase),
  )
  const testes = rs.flatMap((r) => r.tests)

  const duracao =
    estado.iniciadaEm !== null && estado.terminadaEm !== null
      ? Math.max(0, estado.terminadaEm - estado.iniciadaEm)
      : 0

  return {
    parcial: true,
    resumo: {
      // Zero, como no resumo do servidor e no Newman: a iteração não falha, as
      // requisições dela é que falham.
      iterations: { total: iteracoes.size, failed: 0 },
      requests: {
        total: enviadas.length,
        failed: enviadas.filter((r) => r.response.error).length,
      },
      prerequestScripts: {
        total: comPre.length,
        failed: comPre.filter((r) => r.script?.preRequestError).length,
      },
      testScripts: {
        total: comTeste.length,
        failed: comTeste.filter((r) => r.script?.testError).length,
      },
      assertions: {
        total: testes.length,
        failed: testes.filter((t) => !t.passed && !t.skipped).length,
        skipped: testes.filter((t) => t.skipped).length,
      },
      durationMs: duracao,
      responseAverageMs: media,
      // Por `reduce`, e não por espalhamento: dez mil argumentos numa chamada
      // passam do limite de pilha de alguns motores.
      responseMinMs: tempos.length ? tempos.reduce((a, b) => Math.min(a, b)) : 0,
      responseMaxMs: tempos.length ? tempos.reduce((a, b) => Math.max(a, b)) : 0,
      responseSdMs: Math.sqrt(variancia),
      bytesReceived: enviadas.reduce((a, r) => a + (r.response.size || 0), 0),
      failures: rs.flatMap(falhasDoResultado),
    },
  }
}

export type FiltroDeResultados = 'todas' | 'falhas'

export function filtrarResultados(
  resultados: ResultadoDaRequisicao[],
  filtro: FiltroDeResultados,
): ResultadoDaRequisicao[] {
  return filtro === 'falhas' ? resultados.filter((r) => r.falhou) : resultados
}

/**
 * Uma página da lista. A página pedida é trazida para dentro dos limites: o
 * filtro que encolhe a lista não deixa você numa página que não existe.
 */
export function paginar<T>(
  lista: T[],
  pagina: number,
  porPagina: number,
): { itens: T[]; pagina: number; paginas: number } {
  const paginas = Math.max(1, Math.ceil(lista.length / porPagina))
  const atual = Math.min(Math.max(0, Math.trunc(pagina) || 0), paginas - 1)
  return { itens: lista.slice(atual * porPagina, (atual + 1) * porPagina), pagina: atual, paginas }
}

/** Os resultados de uma página, em blocos de iterações seguidas. */
export function agruparPorIteracao(
  resultados: ResultadoDaRequisicao[],
): { iteracao: number; itens: ResultadoDaRequisicao[] }[] {
  const grupos: { iteracao: number; itens: ResultadoDaRequisicao[] }[] = []
  for (const r of resultados) {
    const ultimo = grupos.at(-1)
    if (ultimo && ultimo.iteracao === r.iteration) ultimo.itens.push(r)
    else grupos.push({ iteracao: r.iteration, itens: [r] })
  }
  return grupos
}

/**
 * Houve variável de ambiente, coleção ou globais alterada por script numa
 * rodada que mandou manter os valores: quem hospeda o diálogo recarrega o que
 * mostra dessas listas.
 */
export function variaveisAlteradas(estado: EstadoDaRodada, manter: boolean): boolean {
  if (!manter) return false
  return estado.resultados.some((r) =>
    (r.script?.changes ?? []).some((c) => c.scope !== 'local'),
  )
}

// ---------------------------------------------------------------------------
// Exportação
// ---------------------------------------------------------------------------

/** O arquivo de "Exportar resultado". */
export interface RelatorioDaRodada {
  resqui: 'collection-run'
  collection: { id: string; name: string } | null
  environment: { id: string; name: string } | null
  iterations: number
  /** O plano que o servidor anunciou no `start`. */
  plan: RunnerItem[]
  status: 'concluida' | 'interrompida' | 'parada' | 'falhou' | 'rodando'
  error?: string
  /** O resumo foi contado pela tela, porque o do servidor não chegou. */
  partialSummary: boolean
  summary: RunSummary
  results: {
    iteration: number
    position: number
    item: RunnerItem
    response: RunnerResponseSummary
    tests: TestResult[]
    console: ConsoleEntry[]
    script?: ScriptReport
    skipped?: boolean
    next?: RunnerNext
    full?: ResponseModel
  }[]
}

/**
 * Monta o relatório que a tela exporta em JSON. Leva o que a tela tem — o
 * resumo, cada requisição com testes e console, e a resposta inteira quando
 * ela foi guardada —, no formato dos eventos, para um script de CI poder ler o
 * arquivo com os mesmos nomes.
 */
export function relatorioDaRodada(
  estado: EstadoDaRodada,
  ambiente: { id: string; name: string } | null,
): RelatorioDaRodada {
  const { resumo, parcial } = resumoDaRodada(estado)
  const status: RelatorioDaRodada['status'] =
    estado.fase === 'concluida'
      ? estado.abortada
        ? 'interrompida'
        : 'concluida'
      : estado.fase === 'ociosa'
        ? 'rodando'
        : estado.fase

  const relatorio: RelatorioDaRodada = {
    resqui: 'collection-run',
    collection: estado.colecao,
    environment: ambiente,
    iterations: estado.iteracoes,
    plan: estado.plano,
    status,
    partialSummary: parcial,
    summary: resumo,
    results: estado.resultados.map((r) => {
      const linha: RelatorioDaRodada['results'][number] = {
        iteration: r.iteration,
        position: r.position,
        item: r.item,
        response: r.response,
        tests: r.tests,
        console: r.console,
      }
      if (r.script) linha.script = r.script
      if (r.skipped) linha.skipped = true
      if (r.next) linha.next = r.next
      if (r.full) linha.full = r.full
      return linha
    }),
  }
  if (estado.erro) relatorio.error = estado.erro
  return relatorio
}
