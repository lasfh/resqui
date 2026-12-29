import type { rodada as base } from '../pt-BR/rodada.ts'

/** A rodada de coleção (collection run), em inglês americano. A forma vem do pt-BR. */
export const rodada: typeof base = {
  configuracaoInvalida: {
    marqueUma: 'Select at least one request.',
    iteracoesInteiras: 'The number of iterations must be a whole number of 1 or more.',
    iteracoesAte: (maximo: string) => `The number of iterations can be at most ${maximo}.`,
    atrasoEntre: (maximo: string) => `The delay must be between 0 and ${maximo} ms.`,
  },

  eventos: {
    ilegivel: 'Could not read the server response during the run.',
    semFluxo: 'The server did not send the progress of the run.',
  },

  arquivoDeDados: {
    jsonInvalido: 'The file is not valid JSON.',
    jsonInvalidoPorque: (detalhe: string) => `The file is not valid JSON: ${detalhe}.`,
    raizNaoELista: 'The JSON root must be a list of objects, one per iteration.',
    itemNaoEObjeto: (n: number) => `Item ${n} of the list must be an object.`,
    aspaAberta: 'The file has a quote that is never closed.',
    csvVazio: 'The file is empty: the first line must have the variable names.',
    csvSemCabecalho: 'The first line must have the variable names.',
  },

  dialogo: {
    titulo: (colecao: string) => `Run the collection “${colecao}”`,
    tituloDaPasta: (pasta: string) => `Run the folder “${pasta}”`,
    tituloSemNome: 'Run collection',
    descricao: 'Sends the requests in sequence, with the scripts and tests of each one.',
    abaResumo: 'Summary',
    abaResumoAteAqui: 'Summary so far',
    verUltima: 'View the last run',
    rodarRequisicoes: (n: number) => (n === 1 ? 'Run 1 request' : `Run ${n} requests`),
    configurar: 'Configure',
    conexaoTerminou: 'The connection to the server ended before the run finished.',
    naoFoiPossivelRodar: 'Could not run the requests.',
  },

  situacao: {
    concluidaComFalhas: (n: number) =>
      n === 1 ? 'Run finished with 1 failure.' : `Run finished with ${n} failures.`,
    concluidaSemFalhas: 'Run finished with no failures.',
    voceParou: 'You stopped the run.',
    parouAntesDoFim: 'The run stopped before finishing.',
    falhou: 'The run failed.',
  },

  configuracao: {
    oQueRodar: 'What to run',
    colecaoInteira: (colecao: string) => `Whole collection · ${colecao}`,
    iteracoes: 'Iterations',
    iteracoesDica: 'Repetitions of the whole list.',
    iteracoesAlemDasLinhas: 'The last row of the file is repeated.',
    atraso: 'Delay (ms)',
    atrasoDica: 'Between requests.',
    pararNoErro: 'Stop on first error',
    pararNoErroDica: 'A send failure or a script error.',
    pararNaFalha: 'Stop on first failure',
    pararNaFalhaDica: 'Also stops if a test fails.',
    manterVariaveis: 'Save changed variables',
    manterVariaveisDica:
      'Whatever the scripts change in the environment, the collection, and the globals is saved.',
    guardarRespostas: 'Keep responses',
    guardarRespostasDica: 'Includes body and headers in the results. Heavy on long runs.',
  },

  dados: {
    rotulo: 'Data file',
    passaDoLimite: (limite: string) => `The file exceeds the ${limite} limit.`,
    tirar: 'Remove the data file',
    lendo: 'Loading…',
    escolher: 'Choose CSV or JSON',
    dica: 'One iteration per row. Columns become variables and override the environment.',
    previa: (linhas: number, variaveis: number) =>
      `${linhas} ${linhas === 1 ? 'row' : 'rows'}, ${variaveis} ${variaveis === 1 ? 'variable' : 'variables'}`,
    previaParcial: (linhas: number, variaveis: number, mostradas: number) =>
      `${linhas} ${linhas === 1 ? 'row' : 'rows'}, ${variaveis} ${variaveis === 1 ? 'variable' : 'variables'} · the first ${mostradas}:`,
    previaLegenda: 'Data file preview',
  },

  lista: {
    marcadas: (marcadas: number, total: number) => `${marcadas} of ${total} selected`,
    marcarTodas: 'Select all',
    desmarcarTodas: 'Deselect all',
    ordemDaColecao: 'Restore order',
    ordemDaColecaoDica: 'Go back to the collection order',
    vazia: 'There are no requests to run.',
    subir: (nome: string) => `Move ${nome} up`,
    descer: (nome: string) => `Move ${nome} down`,
  },

  progresso: {
    rotulo: 'Collection run progress',
    requisicoes: (feitas: number, esperadas: number) =>
      `${feitas} of ${esperadas} ${esperadas === 1 ? 'request' : 'requests'}`,
    iteracao: (atual: number, total: number) => `iteration ${atual} of ${total}`,
    enviando: 'Sending',
    testesAprovados: 'Passed tests',
    testesReprovados: 'Failed tests',
  },

  resultados: {
    filtrar: 'Filter results',
    todas: 'All',
    comFalha: 'Failed',
    puladasPeloPreScript: (n: number) => (n === 1 ? '1 skipped by script' : `${n} skipped by script`),
    paginas: 'Result pages',
    paginaAnterior: 'Previous page',
    proximaPagina: 'Next page',
    pagina: (atual: number, total: number) => `Page ${atual} of ${total}`,
    nenhumaFalhaAteAqui: 'No failures so far.',
    esperandoPrimeira: 'Waiting for the first response…',
    nenhumaFalhou: 'No requests failed.',
    nenhumaRodou: 'No requests ran.',
    iteracao: (n: number) => `Iteration ${n}`,
  },

  linha: {
    pulada: 'skipped',
    testesAprovados: (aprovados: number, total: number) =>
      `${aprovados} of ${total} ${total === 1 ? 'test' : 'tests'} passed`,
    erro: 'error',
    iconePulada: 'Skipped',
    iconeComFalha: 'Failed',
    iconeSemFalha: 'No failures',
    encerrouIteracao: 'The script ended the iteration here.',
    seguirPara: (destino: string) => `The script jumped to “${destino}”.`,
    erroNoPreScript: 'Error in the pre-request script: ',
    erroNoScriptDeTeste: 'Error in the post-response script: ',
    nenhumTeste: 'No tests in this request.',
    naoEnviada: 'The request was not sent.',
    naoGuardada: 'Response not kept. Turn on “Keep responses” in Configure to see the body and headers.',
    testePulado: 'Skipped',
    testeAprovado: 'Passed',
    testeReprovado: 'Failed',
    fasePre: 'pre',
    faseTeste: 'post',
  },

  resumo: {
    origemAssercao: 'Test',
    origemScript: 'Script',
    origemRequisicao: 'Request',
    iteracoes: 'Iterations',
    scriptsDeTeste: 'Post-response scripts',
    scriptsDePreRequisicao: 'Pre-request scripts',
    assercoes: 'Tests',
    puladas: (n: number) => (n === 1 ? '1 skipped' : `${n} skipped`),
    rodarDeNovo: 'Run again',
    exportarDica: 'Downloads a JSON with the summary and each request',
    exportar: 'Export result',
    parcial: 'Partial summary. Scripts with no output are not counted.',
    legenda: 'Collection run summary',
    item: 'Item',
    executados: 'executed',
    falharam: 'failed',
    duracaoTotal: 'Total duration',
    dadosRecebidos: 'Data received',
    aproximado: '(approx.)',
    tempoMedio: 'Average response time',
    dispersao: (minimo: string, maximo: string, desvio: string) =>
      `[min: ${minimo}, max: ${maximo}, s.d.: ${desvio}]`,
    falhas: 'Failures',
    maisFalhas: (n: number) =>
      n === 1
        ? 'There is 1 more failure in the exported result.'
        : `There are ${n} more failures in the exported result.`,
    nenhumaFalha: 'No failures.',
    iteracao: (n: number) => `iteration ${n}`,
  },
}
