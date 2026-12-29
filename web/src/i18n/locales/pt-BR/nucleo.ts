import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'
/**
 * Textos do núcleo: a casca da aplicação (App), o workspace e os seus toasts,
 * o cliente da API, os componentes de base, o rodapé da barra lateral, os
 * diálogos de nome e de descrição e os nomes padrão de lib/types.ts.
 */
export const nucleo = {
  // O cabeçalho da área de trabalho, à direita das abas.
  cabecalho: {
    buscar: 'Buscar comandos (Cmd/Ctrl+K)',
    ambienteAtivo: 'Ambiente ativo',
    variaveisEmVigor: 'Variáveis em vigor',
    respostaAoLado: 'Mostrar a resposta ao lado',
    respostaAbaixo: 'Mostrar a resposta abaixo',
    temaClaro: 'Usar tema claro',
    temaEscuro: 'Usar tema escuro',
  },

  paleta: {
    titulo: 'Paleta de comandos',
    placeholder: 'Buscar requisições, mocks, coleções, ambientes ou ações…',
    vazio: 'Nenhum resultado encontrado.',
    ativa: 'ativa',
    ativo: 'ativo',
    passos: (n: number) => (n === 1 ? '1 passo' : `${n} passos`),
    novaRequisicao: 'Nova requisição',
    configuracoes: 'Configurações',
    historico: 'Histórico',
    variaveis: 'Variáveis em vigor',
    alternarTema: 'Alternar tema claro/escuro',
    alternarLayout: 'Alternar layout do editor',
    grupos: {
      requisicoes: 'Requisições',
      mocks: 'Mocks',
      colecoes: 'Coleções',
      ambientes: 'Ambientes',
      fluxos: 'Fluxos',
      acoes: 'Ações',
    },
  },

  // A confirmação de Alt+Shift+W quando há trabalho a perder.
  fecharAbas: {
    titulo: 'Fechar todas as abas?',
    naoSalvas: (n: number) =>
      n === 1
        ? 'Uma das abas tem alterações não salvas, que serão perdidas.'
        : `${n} abas têm alterações não salvas, que serão perdidas.`,
    fecharTudo: 'Fechar tudo',
  },

  // A tela sem nenhuma aba aberta — nem de requisição, nem de mock.
  boasVindas: {
    titulo: 'Nenhuma aba aberta',
    texto: 'Abra uma requisição ou um mock na barra lateral.',
    novaRequisicao: 'Nova requisição',
    crieUmaColecao: 'Crie uma coleção para começar.',
  },

  // As falhas que o próprio cliente da API escreve (lib/api.ts, lib/ws.ts). As
  // do servidor já chegam no idioma do pedido.
  conexao: {
    semServidor: 'Não foi possível falar com o Resqui. Confira se ele está rodando.',
    acessoNegado: 'Sessão ausente ou expirada. Informe o token de acesso ou abra o Resqui pelo aplicativo.',
    falhaNaRequisicao: (status: number) => `O Resqui respondeu com erro (${status}).`,
    fluxoFechadoAntes: 'A conexão foi encerrada antes de a resposta começar.',
    falhaNoWebSocket: 'A sessão de WebSocket falhou.',
    conexaoCaiu: 'A conexão com o Resqui caiu.',
  },

  // A tela de desbloqueio quando não há cookie de sessão válido (acesso manual
  // no navegador ou servidor exposto na rede).
  desbloqueio: {
    titulo: 'Desbloquear o Resqui',
    descricao: 'Cole o token de acesso exibido no indicador da barra de menu, no log ou no arquivo de token ao lado do banco.',
    campo: 'Token de acesso',
    placeholder: 'Cole o token aqui',
    entrar: 'Entrar',
    entrando: 'Entrando…',
    tokenObrigatorio: 'Informe o token de acesso.',
    tokenInvalido: 'Token de acesso inválido.',
    falhaConexao: 'Não foi possível verificar a sessão. Confira se o Resqui está rodando.',
    tentarNovamente: 'Tentar novamente',
    verificando: 'Verificando sessão…',
  },

  // Executar uma aba e "executar até aqui" (hooks/workspace/use-execution.ts).
  execucao: {
    informeUrl: 'Informe a URL antes de enviar.',
    naoFoiPossivelExecutar: 'Não foi possível enviar a requisição.',
    passosAntes: (n: number) =>
      n === 1 ? 'Executado até aqui, com 1 passo antes.' : `Executado até aqui, com ${n} passos antes.`,
    capturado: (nomes: string) => `Capturado: ${nomes}.`,
    naoFoiPossivelExecutarFluxo: 'Não foi possível executar o fluxo.',
  },

  // Os toasts das ações do workspace: o texto de reserva de cada falha (o
  // servidor, quando recusa, manda o dele) e a confirmação do sucesso que não
  // está à vista.
  workspace: {
    carregarColecoes: 'Não foi possível carregar as coleções.',
    carregarColecao: 'Não foi possível carregar a coleção.',
    carregarAmbientes: 'Não foi possível carregar os ambientes.',
    restaurarAbas: 'Não foi possível restaurar as abas abertas.',
    salvarVariavel: 'Não foi possível salvar a variável.',
    abrirRequisicao: 'Não foi possível abrir a requisição.',
    crieOuSelecioneColecao: 'Crie ou selecione uma coleção antes.',
    requisicaoSalvaComRessalvas: 'Requisição salva com avisos.',
    requisicaoSalva: 'Requisição salva.',
    salvarRequisicao: 'Não foi possível salvar a requisição.',
    criarColecao: 'Não foi possível criar a coleção.',
    renomearColecao: 'Não foi possível renomear a coleção.',
    salvarDescricaoColecao: 'Não foi possível salvar a descrição da coleção.',
    removerColecao: 'Não foi possível excluir a coleção.',
    criarPasta: 'Não foi possível criar a pasta.',
    renomearPasta: 'Não foi possível renomear a pasta.',
    salvarDescricaoPasta: 'Não foi possível salvar a descrição da pasta.',
    removerPasta: 'Não foi possível excluir a pasta.',
    renomearRequisicao: 'Não foi possível renomear a requisição.',
    removerRequisicao: 'Não foi possível excluir a requisição.',
    duplicarRequisicao: 'Não foi possível duplicar a requisição.',
    moverItem: 'Não foi possível mover o item.',
    colecaoConfiavel: (nome: string) => `“${nome}” agora é confiável.`,
    confiarColecao: 'Não foi possível confiar na coleção.',
    carregarMocks: 'Não foi possível carregar os mocks.',
    carregarFluxos: 'Não foi possível carregar os fluxos.',
    lerServidorMock: 'Não foi possível carregar a configuração do servidor mock.',
    aplicarServidorMock: 'Não foi possível aplicar a configuração do servidor mock.',
    // Ao ligar, o que costuma falhar é a porta ocupada: a frase diz onde trocá-la.
    ligarServidorMock:
      'Não foi possível ligar o servidor mock. Se a porta estiver em uso, troque-a em Configurações › Mock.',
    // As abas de mock: salvar, excluir, ligar, e o mock que deixou de existir.
    mockSalvo: 'Mock salvo.',
    salvarMock: 'Não foi possível salvar o mock.',
    informeNomeDoMock: 'Informe o nome do mock antes de salvar.',
    nomeDoMockRepetido: 'Já existe um mock com esse nome nesta coleção.',
    informeCaminhoDoMock: 'Informe o caminho do mock antes de salvar.',
    codigoDoMockGrande: 'O código do mock passa do limite de 64 KB.',
    removerMock: 'Não foi possível excluir o mock.',
    alterarMock: 'Não foi possível alterar o mock.',
    recarregarMock: 'Não foi possível recarregar o mock.',
    mockSaiu: (nome: string) => `O mock “${nome}” não existe mais, e a aba dele foi fechada.`,
    mockSaiuRascunho: (nome: string) =>
      `O mock “${nome}” não existe mais. Suas alterações ficaram num mock novo, não salvo.`,
  },

  // Nomes que a interface dá ao que acabou de nascer. Vão para o servidor como
  // nome de verdade, no idioma de quem criou.
  nomesPadrao: {
    novaRequisicao: 'Nova requisição',
    novoMock: 'Novo mock',
    novoFluxo: 'Novo fluxo',
    doHistorico: 'Do histórico',
    testarMock: (nome: string) => `Testar ${nome}`,
  },


  // A pilha de avisos (sonner): o nome da região e do botão de fechar, para o
  // leitor de tela. Sem isto, saem os padrões da biblioteca, em inglês.
  avisos: {
    regiao: 'Notificações',
    fechar: 'Fechar notificação',
  },

  // O rodapé da barra lateral: o servidor mock e o tamanho da coleção.
  rodape: {
    cliqueParaCopiar: (url: string) => `Copiar ${url}`,
    mockDesligado: 'Servidor mock desligado',
    desligarServidorMock: 'Desligar o servidor mock',
    ligarServidorMock: 'Ligar o servidor mock',
    servindo: (n: number) => (n === 1 ? '(1 ligado)' : `(${n} ligados)`),
    configurarMock: 'Configurações do mock',
    abrirInspetor: 'Abrir inspetor ao vivo',
  },

  // O aviso da coleção criada por um agente pelo MCP, e a confirmação de confiar.
  confianca: {
    avisoCompacto: 'Coleção criada por um agente. Os scripts só rodam depois que você confiar nela.',
    aviso:
      'Coleção criada por um agente. Scripts, mocks com código, serviços e variáveis globais só funcionam depois que você confiar nela.',
    confiar: 'Confiar',
    titulo: (nome: string) => `Confiar em “${nome}”?`,
    descricao:
      'Os scripts desta coleção, escritos por um agente, vão rodar com acesso às suas variáveis globais. Os mocks com código e os serviços também poderão rodar. Leia o código antes de confiar.',
    confiarNaColecao: 'Confiar na coleção',
  },

  // A coleção sincronizada com um arquivo (extensão do VS Code): a faixa, o
  // selo, o desvincular e o que muda nas abas dela.
  sincronizada: {
    // A faixa tem duas linhas: de qual arquivo (o caminho vai numa linha
    // própria, cortado se for comprido) e o que isso quer dizer.
    faixa: (arquivo: ReactNode) => marcar('Sincronizada com ', arquivo),
    faixaDetalhe: 'Somente leitura. Mudanças numa requisição valem só para o envio.',
    selo: 'somente leitura',
    seloDica: (arquivo: string) => `Sincronizada com ${arquivo}`,
    acaoBloqueada: 'Somente leitura. Altere o arquivo de origem ou desvincule a coleção.',
    rascunhoNaoSalvavel: 'A coleção é somente leitura. O rascunho pode ser enviado, mas não salvo.',
    desvincular: 'Desvincular',
    desvincularTitulo: (nome: string) => `Desvincular “${nome}” do arquivo?`,
    desvincularDescricao: (arquivo: string) =>
      `A coleção passa a ser editável e deixa de acompanhar ${arquivo}. Não dá para vincular de novo.`,
    desvincularConfirmar: 'Desvincular a coleção',
    desvinculada: (nome: string) => `“${nome}” foi desvinculada e já pode ser editada.`,
    erroAoDesvincular: 'Não foi possível desvincular a coleção.',
    alterada: 'alterada · vale só no envio',
    alteradaDica: 'Suas mudanças vão no envio, mas não são salvas.',
    restaurar: 'Restaurar do arquivo',
    restaurarDica: 'Descarta suas mudanças e volta ao que está no arquivo.',
    requisicaoSaiu: (nome: string) => `“${nome}” saiu do arquivo de origem, e a aba foi fechada.`,
    requisicaoSaiuRascunho: (nome: string) =>
      `“${nome}” saiu do arquivo de origem. Suas alterações ficaram num rascunho não salvo.`,
    acompanhou: (nome: string, arquivo: string, m: { added: number; updated: number; removed: number }) => {
      const partes = [
        m.updated > 0 && (m.updated === 1 ? '1 alterada' : `${m.updated} alteradas`),
        m.added > 0 && (m.added === 1 ? '1 nova' : `${m.added} novas`),
        m.removed > 0 && (m.removed === 1 ? '1 removida' : `${m.removed} removidas`),
      ].filter(Boolean)
      return `“${nome}” sincronizada com ${arquivo}: ${partes.join(', ')}`
    },
    excluirDescricao: (arquivo: string) =>
      `Os ambientes, fluxos, mocks e serviços dela também serão excluídos. O arquivo ${arquivo} não é alterado. Não dá para desfazer.`,
    semOperacoes: 'O arquivo de origem não tem operações.',
    semDescricao: 'Sem descrição no arquivo de origem.',
    semExemplos: 'O arquivo de origem não traz exemplos para esta requisição.',
    rascunhoSemExemplos: 'Rascunho de coleção somente leitura não guarda exemplos.',
  },

  // O diálogo de descrição de coleção e de pasta.
  descricao: {
    campo: 'Descrição, em Markdown',
    exemplo: 'Parâmetros aceitos, convenções, avisos. Aceita Markdown.',
  },
}
