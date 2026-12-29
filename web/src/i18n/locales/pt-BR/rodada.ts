/**
 * A rodada de coleção: o diálogo, a configuração, o progresso, a lista de
 * resultados e o resumo no molde do Newman, e as mensagens de lib/ que chegam
 * a essas telas (configuração inválida, arquivo de dados, leitura dos eventos).
 *
 * Os números que entram nas frases chegam já formatados quando são limites
 * grandes (`10.000`): a formatação é do idioma em vigor, e quem a faz é quem
 * chama, com os formatadores de i18n.
 */
export const rodada = {
  // lib/runner-state.ts — o que impede a rodada de começar.
  configuracaoInvalida: {
    marqueUma: 'Selecione ao menos uma requisição.',
    iteracoesInteiras: 'O número de iterações precisa ser um inteiro a partir de 1.',
    iteracoesAte: (maximo: string) => `O número de iterações vai até ${maximo}.`,
    atrasoEntre: (maximo: string) => `O atraso vai de 0 a ${maximo} ms.`,
  },

  // lib/api-runner.ts — o fluxo de eventos que não se lê.
  eventos: {
    ilegivel: 'Não foi possível ler a resposta do servidor durante a rodada.',
    semFluxo: 'O servidor não enviou o andamento da rodada.',
  },

  // lib/data-file.ts — a prévia do arquivo de dados.
  arquivoDeDados: {
    jsonInvalido: 'O arquivo não é um JSON válido.',
    jsonInvalidoPorque: (detalhe: string) => `O arquivo não é um JSON válido: ${detalhe}.`,
    raizNaoELista: 'A raiz do JSON precisa ser uma lista de objetos, um por iteração.',
    itemNaoEObjeto: (n: number) => `O item ${n} da lista precisa ser um objeto.`,
    aspaAberta: 'O arquivo tem uma aspa que não fecha.',
    csvVazio: 'O arquivo está vazio: a primeira linha precisa ter os nomes das variáveis.',
    csvSemCabecalho: 'A primeira linha precisa ter os nomes das variáveis.',
  },

  // runner-dialog.tsx
  dialogo: {
    titulo: (colecao: string) => `Executar a coleção “${colecao}”`,
    tituloDaPasta: (pasta: string) => `Executar a pasta “${pasta}”`,
    tituloSemNome: 'Executar coleção',
    descricao: 'Envia as requisições em sequência, com os scripts e testes de cada uma.',
    abaResumo: 'Resumo',
    abaResumoAteAqui: 'Resumo até aqui',
    verUltima: 'Ver a última rodada',
    rodarRequisicoes: (n: number) => (n === 1 ? 'Executar 1 requisição' : `Executar ${n} requisições`),
    configurar: 'Configurar',
    conexaoTerminou: 'A conexão com o servidor terminou antes do fim da rodada.',
    naoFoiPossivelRodar: 'Não foi possível executar as requisições.',
  },

  // runner-dialog.tsx — a faixa que diz como a rodada terminou.
  situacao: {
    concluidaComFalhas: (n: number) =>
      n === 1 ? 'Rodada concluída com 1 falha.' : `Rodada concluída com ${n} falhas.`,
    concluidaSemFalhas: 'Rodada concluída sem falhas.',
    voceParou: 'Você parou a rodada.',
    parouAntesDoFim: 'A rodada parou antes do fim.',
    falhou: 'A rodada falhou.',
  },

  // runner-config.tsx
  configuracao: {
    oQueRodar: 'O que executar',
    colecaoInteira: (colecao: string) => `Coleção inteira · ${colecao}`,
    iteracoes: 'Iterações',
    iteracoesDica: 'Repetições da lista toda.',
    // No lugar da anterior, quando há mais iterações do que linhas no arquivo de dados.
    iteracoesAlemDasLinhas: 'A última linha do arquivo se repete.',
    atraso: 'Atraso (ms)',
    atrasoDica: 'Entre as requisições.',
    pararNoErro: 'Parar no primeiro erro',
    pararNoErroDica: 'Falha de envio ou erro num script.',
    pararNaFalha: 'Parar na primeira falha',
    pararNaFalhaDica: 'Para também se um teste for reprovado.',
    manterVariaveis: 'Salvar variáveis alteradas',
    manterVariaveisDica: 'O que os scripts mudarem no ambiente, na coleção e nas globais fica salvo.',
    guardarRespostas: 'Guardar respostas',
    guardarRespostasDica: 'Inclui corpo e headers nos resultados. Pesa em rodadas longas.',
  },

  // runner-config.tsx — escolher o arquivo de dados e ver a prévia.
  dados: {
    rotulo: 'Arquivo de dados',
    passaDoLimite: (limite: string) => `O arquivo passa do limite de ${limite}.`,
    tirar: 'Remover o arquivo de dados',
    lendo: 'Carregando…',
    escolher: 'Escolher CSV ou JSON',
    dica: 'Uma iteração por linha. As colunas viram variáveis e valem mais que o ambiente.',
    previa: (linhas: number, variaveis: number) =>
      `${linhas} ${linhas === 1 ? 'linha' : 'linhas'}, ${variaveis} ${variaveis === 1 ? 'variável' : 'variáveis'}`,
    previaParcial: (linhas: number, variaveis: number, mostradas: number) =>
      `${linhas} ${linhas === 1 ? 'linha' : 'linhas'}, ${variaveis} ${variaveis === 1 ? 'variável' : 'variáveis'} · as ${mostradas} primeiras:`,
    previaLegenda: 'Prévia do arquivo de dados',
  },

  // runner-config.tsx — a lista das requisições a rodar.
  lista: {
    marcadas: (marcadas: number, total: number) =>
      `${marcadas} de ${total} ${total === 1 ? 'selecionada' : 'selecionadas'}`,
    marcarTodas: 'Selecionar todas',
    desmarcarTodas: 'Desmarcar todas',
    ordemDaColecao: 'Restaurar ordem',
    ordemDaColecaoDica: 'Volta à ordem da coleção',
    vazia: 'Não há requisições para executar.',
    subir: (nome: string) => `Subir ${nome}`,
    descer: (nome: string) => `Descer ${nome}`,
  },

  // runner-results.tsx — a barra de progresso.
  progresso: {
    rotulo: 'Progresso da rodada',
    requisicoes: (feitas: number, esperadas: number) =>
      `${feitas} de ${esperadas} ${esperadas === 1 ? 'requisição' : 'requisições'}`,
    iteracao: (atual: number, total: number) => `iteração ${atual} de ${total}`,
    enviando: 'Enviando',
    testesAprovados: 'Testes aprovados',
    testesReprovados: 'Testes reprovados',
  },

  // runner-results.tsx — a lista de resultados.
  resultados: {
    filtrar: 'Filtrar resultados',
    todas: 'Todas',
    comFalha: 'Com falha',
    puladasPeloPreScript: (n: number) => (n === 1 ? '1 pulada por script' : `${n} puladas por script`),
    paginas: 'Páginas dos resultados',
    paginaAnterior: 'Página anterior',
    proximaPagina: 'Próxima página',
    pagina: (atual: number, total: number) => `Página ${atual} de ${total}`,
    nenhumaFalhaAteAqui: 'Nenhuma falha até aqui.',
    esperandoPrimeira: 'Esperando a primeira resposta…',
    nenhumaFalhou: 'Nenhuma requisição falhou.',
    nenhumaRodou: 'Nenhuma requisição foi executada.',
    iteracao: (n: number) => `Iteração ${n}`,
  },

  // runner-results.tsx — uma linha da lista e o detalhe dela.
  linha: {
    pulada: 'pulada',
    testesAprovados: (aprovados: number, total: number) =>
      `${aprovados} de ${total} ${total === 1 ? 'teste aprovado' : 'testes aprovados'}`,
    erro: 'erro',
    iconePulada: 'Pulada',
    iconeComFalha: 'Com falha',
    iconeSemFalha: 'Sem falha',
    encerrouIteracao: 'O script encerrou a iteração aqui.',
    seguirPara: (destino: string) => `O script mandou seguir para “${destino}”.`,
    erroNoPreScript: 'Erro no script de pré-requisição: ',
    erroNoScriptDeTeste: 'Erro no script de pós-resposta: ',
    nenhumTeste: 'Nenhum teste nesta requisição.',
    naoEnviada: 'A requisição não foi enviada.',
    naoGuardada:
      'Resposta não guardada. Ligue “Guardar respostas” em Configurar para ver o corpo e os headers.',
    testePulado: 'Pulado',
    testeAprovado: 'Aprovado',
    testeReprovado: 'Reprovado',
    fasePre: 'pré',
    faseTeste: 'pós',
  },

  // runner-summary.tsx — o resumo no molde do Newman.
  resumo: {
    origemAssercao: 'Teste',
    origemScript: 'Script',
    origemRequisicao: 'Requisição',
    iteracoes: 'Iterações',
    scriptsDeTeste: 'Scripts de pós-resposta',
    scriptsDePreRequisicao: 'Scripts de pré-requisição',
    assercoes: 'Testes',
    // Concordância singular/plural de execuções puladas.
    puladas: (n: number) => (n === 1 ? '1 pulada' : `${n} puladas`),
    rodarDeNovo: 'Executar de novo',
    exportarDica: 'Baixa um JSON com o resumo e cada requisição',
    exportar: 'Exportar resultado',
    parcial: 'Resumo parcial. Scripts sem saída não entram na contagem.',
    legenda: 'Resumo da rodada',
    item: 'Item',
    executados: 'executados',
    falharam: 'falharam',
    duracaoTotal: 'Duração total',
    dadosRecebidos: 'Dados recebidos',
    aproximado: '(aprox.)',
    tempoMedio: 'Tempo médio de resposta',
    dispersao: (minimo: string, maximo: string, desvio: string) =>
      `[mín.: ${minimo}, máx.: ${maximo}, d.p.: ${desvio}]`,
    falhas: 'Falhas',
    maisFalhas: (n: number) =>
      n === 1
        ? 'Há mais 1 falha no resultado exportado.'
        : `Há mais ${n} falhas no resultado exportado.`,
    nenhumaFalha: 'Nenhuma falha.',
    iteracao: (n: number) => `iteração ${n}`,
  },
}
