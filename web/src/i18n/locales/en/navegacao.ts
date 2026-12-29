import type { navegacao as base } from '../pt-BR/navegacao.ts'

// Barra lateral, árvore, abas e histórico, com as mesmas chaves do pt-BR.
export const navegacao: typeof base = {
  novaRequisicao: 'New request',

  barraLateral: {
    mocks: 'Mocks',
    nenhumaColecao: 'No collection',
    acoesDaColecao: 'Collection actions',
    novaColecao: 'New collection',
    executarColecao: 'Run collection…',
    renomearColecao: 'Rename collection',
    descricaoDaColecao: 'Collection description',
    excluirColecao: 'Delete collection',
    verDescricaoDaColecao: 'View collection description',
    conteudoDaColecao: 'Collection contents',
    semColecaoTitulo: 'No collections yet',
    semColecaoDica: 'Create a collection to organize your requests into folders.',
    nadaEncontrado: 'No folder or request with that name',
    colecaoVazia: 'Empty collection',
    colecaoVaziaDica: 'Create a request or a folder to get started.',
    naoFoiPossivelAbrirPasta: 'Could not open the folder.',
  },

  dialogos: {
    novaPasta: 'New folder',
    renomearPasta: 'Rename folder',
    renomearRequisicao: 'Rename request',
  },

  descricao: {
    titulo: (nome: string) => `Description of “${nome}”`,
  },

  exclusao: {
    titulo: (tipo, nome) =>
      tipo === 'colecao'
        ? `Delete the collection “${nome}”?`
        : tipo === 'pasta'
          ? `Delete the folder “${nome}”?`
          : `Delete the request “${nome}”?`,
    colecao: 'Its requests, environments, flows, mocks, and services will also be deleted. This cannot be undone.',
    pasta: 'Its subfolders and requests will also be deleted. This cannot be undone.',
    requisicao: 'This cannot be undone.',
  },

  arvore: {
    descricaoDe: (nome: string) => `Description of ${nome}`,
    acoesDe: (nome: string) => `Actions for ${nome}`,
    novaSubpasta: 'New subfolder',
    configurarPasta: 'Folder settings…',
    executarPasta: 'Run folder…',
    gerarCodigo: 'Generate code…',
    gerarMockComIA: 'Generate mock with AI…',
    moverParaCima: 'Move up',
    moverParaBaixo: 'Move down',
    moverParaRaiz: 'Move to root',
    soltarNaRaiz: 'Drop here to move to root',
    pastaVazia: 'empty folder',
  },

  abas: {
    abertas: 'Open tabs',
    mock: 'Mock',
    dicaDoMock: (metodo: string, caminho: string) => `Mock · ${metodo} ${caminho}`,
    atalhos: 'Alt+←/→ moves · Alt+Shift+W closes all',
    fechar: (nome: string) => `Close ${nome}`,
    fecharComAtalho: 'Close (Alt+W)',
  },

  historico: {
    descricao: 'Click a request to open it in a new tab.',
    vazio: 'The history is empty.',
    limpar: 'Clear history',
    limparTitulo: 'Clear the history?',
    limparDescricao: 'All recorded runs will be deleted. This cannot be undone.',
    naoFoiPossivelCarregar: 'Could not load the history.',
    naoFoiPossivelLimpar: 'Could not clear the history.',
  },
}
