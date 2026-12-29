import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'
import type { nucleo as base } from '../pt-BR/nucleo.ts'

// Os textos do núcleo em inglês, com as mesmas chaves e assinaturas do pt-BR.
export const nucleo: typeof base = {
  cabecalho: {
    buscar: 'Search commands (Cmd/Ctrl+K)',
    ambienteAtivo: 'Active environment',
    variaveisEmVigor: 'Variables in effect',
    respostaAoLado: 'Show the response side by side',
    respostaAbaixo: 'Show the response below',
    temaClaro: 'Use light theme',
    temaEscuro: 'Use dark theme',
  },

  paleta: {
    titulo: 'Command palette',
    placeholder: 'Search requests, mocks, collections, environments, or actions…',
    vazio: 'No results found.',
    ativa: 'active',
    ativo: 'active',
    passos: (n: number) => (n === 1 ? '1 step' : `${n} steps`),
    novaRequisicao: 'New request',
    configuracoes: 'Settings',
    historico: 'History',
    variaveis: 'Variables in effect',
    alternarTema: 'Toggle light/dark theme',
    alternarLayout: 'Toggle editor layout',
    grupos: {
      requisicoes: 'Requests',
      mocks: 'Mocks',
      colecoes: 'Collections',
      ambientes: 'Environments',
      fluxos: 'Flows',
      acoes: 'Actions',
    },
  },

  fecharAbas: {
    titulo: 'Close all tabs?',
    naoSalvas: (n: number) =>
      n === 1
        ? 'One of the tabs has unsaved changes, which will be lost.'
        : `${n} tabs have unsaved changes, which will be lost.`,
    fecharTudo: 'Close all',
  },

  boasVindas: {
    titulo: 'No tab open',
    texto: 'Open a request or a mock from the sidebar.',
    novaRequisicao: 'New request',
    crieUmaColecao: 'Create a collection to get started.',
  },

  conexao: {
    semServidor: 'Could not reach Resqui. Check that it is running.',
    acessoNegado: 'Session missing or expired. Enter the access token or open Resqui from the app.',
    falhaNaRequisicao: (status: number) => `Resqui responded with an error (${status}).`,
    fluxoFechadoAntes: 'The connection was closed before the response started.',
    falhaNoWebSocket: 'The WebSocket session failed.',
    conexaoCaiu: 'The connection to Resqui was lost.',
  },

  desbloqueio: {
    titulo: 'Unlock Resqui',
    descricao: 'Paste the access token shown in the menu bar indicator, in the log, or in the token file next to the database.',
    campo: 'Access token',
    placeholder: 'Paste the token here',
    entrar: 'Sign in',
    entrando: 'Signing in…',
    tokenObrigatorio: 'Enter the access token.',
    tokenInvalido: 'Invalid access token.',
    falhaConexao: 'Could not check the session. Check that Resqui is running.',
    tentarNovamente: 'Try again',
    verificando: 'Checking session…',
  },

  execucao: {
    informeUrl: 'Enter the URL before sending.',
    naoFoiPossivelExecutar: 'Could not send the request.',
    passosAntes: (n: number) =>
      n === 1 ? 'Ran up to here, with 1 step before.' : `Ran up to here, with ${n} steps before.`,
    capturado: (nomes: string) => `Captured: ${nomes}.`,
    naoFoiPossivelExecutarFluxo: 'Could not run the flow.',
  },

  workspace: {
    carregarColecoes: 'Could not load the collections.',
    carregarColecao: 'Could not load the collection.',
    carregarAmbientes: 'Could not load the environments.',
    restaurarAbas: 'Could not restore the open tabs.',
    salvarVariavel: 'Could not save the variable.',
    abrirRequisicao: 'Could not open the request.',
    crieOuSelecioneColecao: 'Create or select a collection first.',
    requisicaoSalvaComRessalvas: 'Request saved with warnings.',
    requisicaoSalva: 'Request saved.',
    salvarRequisicao: 'Could not save the request.',
    criarColecao: 'Could not create the collection.',
    renomearColecao: 'Could not rename the collection.',
    salvarDescricaoColecao: 'Could not save the collection description.',
    removerColecao: 'Could not delete the collection.',
    criarPasta: 'Could not create the folder.',
    renomearPasta: 'Could not rename the folder.',
    salvarDescricaoPasta: 'Could not save the folder description.',
    removerPasta: 'Could not delete the folder.',
    renomearRequisicao: 'Could not rename the request.',
    removerRequisicao: 'Could not delete the request.',
    duplicarRequisicao: 'Could not duplicate the request.',
    moverItem: 'Could not move the item.',
    colecaoConfiavel: (nome: string) => `“${nome}” is now trusted.`,
    confiarColecao: 'Could not trust the collection.',
    carregarMocks: 'Could not load the mocks.',
    carregarFluxos: 'Could not load the flows.',
    lerServidorMock: 'Could not load the mock server settings.',
    aplicarServidorMock: 'Could not apply the mock server settings.',
    ligarServidorMock:
      'Could not turn on the mock server. If the port is in use, change it in Settings › Mock.',
    mockSalvo: 'Mock saved.',
    salvarMock: 'Could not save the mock.',
    informeNomeDoMock: 'Enter the mock name before saving.',
    nomeDoMockRepetido: 'A mock with this name already exists in this collection.',
    informeCaminhoDoMock: 'Enter the mock path before saving.',
    codigoDoMockGrande: 'The mock code is over the 64 KB limit.',
    removerMock: 'Could not delete the mock.',
    alterarMock: 'Could not change the mock.',
    recarregarMock: 'Could not reload the mock.',
    mockSaiu: (nome: string) => `The mock “${nome}” no longer exists, so its tab was closed.`,
    mockSaiuRascunho: (nome: string) =>
      `The mock “${nome}” no longer exists. Your changes were kept in a new, unsaved mock.`,
  },

  nomesPadrao: {
    novaRequisicao: 'New request',
    novoMock: 'New mock',
    novoFluxo: 'New flow',
    doHistorico: 'From history',
    testarMock: (nome: string) => `Test ${nome}`,
  },


  avisos: {
    regiao: 'Notifications',
    fechar: 'Close notification',
  },

  rodape: {
    cliqueParaCopiar: (url: string) => `Copy ${url}`,
    mockDesligado: 'Mock server off',
    desligarServidorMock: 'Turn off the mock server',
    ligarServidorMock: 'Turn on the mock server',
    servindo: (n: number) => `(${n} on)`,
    configurarMock: 'Mock settings',
    abrirInspetor: 'Open live inspector',
  },

  confianca: {
    avisoCompacto: 'Collection created by an agent. Its scripts only run after you trust it.',
    aviso:
      'Collection created by an agent. Scripts, code mocks, services, and global variables only work after you trust it.',
    confiar: 'Trust',
    titulo: (nome: string) => `Trust “${nome}”?`,
    descricao:
      "This collection's scripts, written by an agent, will run with access to your global variables. Its code mocks and services will also be able to run. Read the code before trusting it.",
    confiarNaColecao: 'Trust collection',
  },

  sincronizada: {
    faixa: (arquivo: ReactNode) => marcar('Synced with ', arquivo),
    faixaDetalhe: 'Read-only. Changes to a request only apply when sending it.',
    selo: 'read-only',
    seloDica: (arquivo: string) => `Synced with ${arquivo}`,
    acaoBloqueada: 'Read-only. Edit the source file or unlink the collection.',
    rascunhoNaoSalvavel: 'The collection is read-only. The draft can be sent, but not saved.',
    desvincular: 'Unlink',
    desvincularTitulo: (nome: string) => `Unlink “${nome}” from the file?`,
    desvincularDescricao: (arquivo: string) =>
      `The collection becomes editable and stops following ${arquivo}. You can't link it again.`,
    desvincularConfirmar: 'Unlink collection',
    desvinculada: (nome: string) => `“${nome}” was unlinked and can now be edited.`,
    erroAoDesvincular: 'Could not unlink the collection.',
    alterada: 'edited · only used when sending',
    alteradaDica: 'Your changes are sent, but not saved.',
    restaurar: 'Restore from file',
    restaurarDica: 'Discards your changes and goes back to what is in the file.',
    requisicaoSaiu: (nome: string) => `“${nome}” was removed from the source file, so its tab was closed.`,
    requisicaoSaiuRascunho: (nome: string) =>
      `“${nome}” was removed from the source file. Your changes were kept in an unsaved draft.`,
    acompanhou: (nome: string, arquivo: string, m: { added: number; updated: number; removed: number }) => {
      const partes = [
        m.updated > 0 && `${m.updated} changed`,
        m.added > 0 && `${m.added} new`,
        m.removed > 0 && `${m.removed} removed`,
      ].filter(Boolean)
      return `“${nome}” synced with ${arquivo}: ${partes.join(', ')}`
    },
    excluirDescricao: (arquivo: string) =>
      `Its environments, flows, mocks, and services will also be deleted. The file ${arquivo} is not changed. This cannot be undone.`,
    semOperacoes: 'The source file has no operations.',
    semDescricao: 'No description in the source file.',
    semExemplos: 'The source file has no examples for this request.',
    rascunhoSemExemplos: "Drafts in a read-only collection don't store examples.",
  },

  descricao: {
    campo: 'Description, in Markdown',
    exemplo: 'Accepted parameters, conventions, warnings. Supports Markdown.',
  },
}
