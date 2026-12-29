/**
 * Textos da navegação: a barra lateral (coleções e a árvore de pastas e
 * requisições), a barra das abas abertas (requisições e mocks) e o histórico.
 *
 * Palavras que já existem em `comum` (Salvar, Excluir, Nome, Carregando…) não
 * se repetem aqui: o componente as lê de lá.
 */
export const navegacao = {
  // Usado na árvore (menu da pasta) e no "+" da barra de abas.
  novaRequisicao: 'Nova requisição',

  barraLateral: {
    // As listas que a barra alterna. "Requisições" e "Fluxos" vêm de comum.
    mocks: 'Mocks',
    nenhumaColecao: 'Nenhuma coleção',
    acoesDaColecao: 'Ações da coleção',
    novaColecao: 'Nova coleção',
    executarColecao: 'Executar coleção…',
    renomearColecao: 'Renomear coleção',
    descricaoDaColecao: 'Descrição da coleção',
    excluirColecao: 'Excluir coleção',
    verDescricaoDaColecao: 'Ver a descrição da coleção',
    conteudoDaColecao: 'Conteúdo da coleção',
    semColecaoTitulo: 'Nenhuma coleção ainda',
    semColecaoDica: 'Crie uma coleção para organizar suas requisições em pastas.',
    nadaEncontrado: 'Nenhuma pasta ou requisição com esse nome',
    colecaoVazia: 'Coleção vazia',
    colecaoVaziaDica: 'Crie uma requisição ou uma pasta para começar.',
    naoFoiPossivelAbrirPasta: 'Não foi possível abrir a pasta.',
  },

  // Os diálogos de nome: nova coleção, nova pasta, renomear.
  dialogos: {
    novaPasta: 'Nova pasta',
    renomearPasta: 'Renomear pasta',
    renomearRequisicao: 'Renomear requisição',
  },

  // O diálogo de descrição da coleção ou de uma pasta.
  descricao: {
    titulo: (nome: string) => `Descrição de “${nome}”`,
  },

  // A confirmação de exclusão: a pergunta, com o nome, no título; no texto, o que
  // vai junto. A coleção sincronizada usa `nucleo.sincronizada.excluirDescricao`.
  exclusao: {
    titulo: (tipo: 'colecao' | 'pasta' | 'requisicao', nome: string) =>
      tipo === 'colecao'
        ? `Excluir a coleção “${nome}”?`
        : tipo === 'pasta'
          ? `Excluir a pasta “${nome}”?`
          : `Excluir a requisição “${nome}”?`,
    colecao: 'As requisições, ambientes, fluxos, mocks e serviços dela também serão excluídos. Não dá para desfazer.',
    pasta: 'As subpastas e requisições dela também serão excluídas. Não dá para desfazer.',
    requisicao: 'Não dá para desfazer.',
  },

  // Uma linha da árvore e o menu dela.
  arvore: {
    descricaoDe: (nome: string) => `Descrição de ${nome}`,
    acoesDe: (nome: string) => `Ações de ${nome}`,
    novaSubpasta: 'Nova subpasta',
    configurarPasta: 'Configurar pasta…',
    executarPasta: 'Executar pasta…',
    gerarCodigo: 'Gerar código…',
    gerarMockComIA: 'Gerar mock com IA…',
    moverParaCima: 'Mover para cima',
    moverParaBaixo: 'Mover para baixo',
    moverParaRaiz: 'Mover para a raiz',
    soltarNaRaiz: 'Solte aqui para mover para a raiz',
    pastaVazia: 'pasta vazia',
  },

  // A barra de abas: as requisições e os mocks abertos, numa lista só.
  abas: {
    abertas: 'Abas abertas',
    // A marca da aba de mock (o nome do ícone) e o rótulo de um mock sem nome
    // nem caminho. "mock" não se traduz.
    mock: 'Mock',
    // A segunda linha da dica de uma aba de mock: o que ela é e a rota.
    dicaDoMock: (metodo: string, caminho: string) => `Mock · ${metodo} ${caminho}`,
    atalhos: 'Alt+←/→ move · Alt+Shift+W fecha todas',
    fechar: (nome: string) => `Fechar ${nome}`,
    fecharComAtalho: 'Fechar (Alt+W)',
  },

  historico: {
    descricao: 'Clique em uma requisição para abri-la em uma nova aba.',
    vazio: 'O histórico está vazio.',
    limpar: 'Limpar histórico',
    limparTitulo: 'Limpar o histórico?',
    limparDescricao: 'Todas as execuções registradas serão excluídas. Não dá para desfazer.',
    naoFoiPossivelCarregar: 'Não foi possível carregar o histórico.',
    naoFoiPossivelLimpar: 'Não foi possível limpar o histórico.',
  },
}
