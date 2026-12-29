import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'

const plural = (n: number, um: string, varios: string) => (n === 1 ? `1 ${um}` : `${n} ${varios}`)

/**
 * A integração com os provedores de IA (a API do Claude, a OpenAI, o LM Studio
 * e o Ollama): a aba "IA" das Configurações e o diálogo "Gerar mocks com IA".
 * Os textos do mock com código em si (o tipo, o editor, o "Testar") são dos
 * mocks, em `fluxos`. Os nomes dos provedores não se traduzem e chegam por
 * parâmetro (lib/ia-config.ts); onde uma chave tem par com o sufixo do
 * provedor, a sem sufixo é a da Anthropic.
 */
export const ia = {
  aba: {
    explicacao: 'Gera mocks com código e serviços em contêiner a partir de um pedido seu.',

    provedor: 'Provedor',
    provedorDica: 'A escolha vale na hora. Cada provedor guarda a própria chave e o próprio modelo.',
    provedorLinhas: {
      nuvem: 'na nuvem · chave de API',
      local: 'neste computador · sem custo por token',
    },
    provedorEstados: {
      configurado: 'configurado',
      faltaChave: 'falta a chave',
      consultando: 'consultando…',
      servidorEncontrado: 'servidor encontrado',
      semModelos: 'servidor sem modelos',
      naoRespondeu: 'servidor indisponível',
      semModeloEscolhido: 'nenhum modelo escolhido',
    },
    erroAoTrocarProvedor: 'Não foi possível trocar de provedor.',

    credencial: 'Credencial',
    credencialDica: 'Vale a primeira que houver: chave salva, ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN ou login do ant.',
    carregando: 'Carregando a configuração…',
    fontes: {
      salva: 'Chave salva.',
      salvaComFinal: (final: string) => `Chave salva, terminada em ${final}.`,
      variavelChave: (variavel: ReactNode) => marcar('Chave de API da variável de ambiente ', variavel, '.'),
      variavelToken: (variavel: ReactNode) => marcar('Token da variável de ambiente ', variavel, '.'),
      perfil: (perfil: string) => `Login do ant, perfil “${perfil}”.`,
      nenhuma: (nome: string) => (nome === 'Gemini' ? `Nenhuma credencial do ${nome}.` : `Nenhuma credencial da ${nome}.`),
      naoPrecisa: 'Nenhuma chave necessária.',
    },
    comoConfigurar: (comando: ReactNode) =>
      marcar('Depois de entrar com ', comando, ', clique em Atualizar. Se preferir uma chave, crie no Console da Anthropic.'),
    credencialDicaOpenAI: 'A chave salva vale antes da variável de ambiente OPENAI_API_KEY.',
    comoConfigurarOpenAI:
      'Crie uma chave em platform.openai.com e cole abaixo. A assinatura do ChatGPT não inclui a API.',
    credencialDicaGemini: 'Vale a primeira que houver: chave salva, GOOGLE_API_KEY ou GEMINI_API_KEY.',
    comoConfigurarGemini: 'Crie uma chave em aistudio.google.com e cole abaixo.',

    chave: 'Chave de API',
    chaveDica: 'Fica só neste computador. Depois de salva, aparece só o final.',
    chavePlaceholder: 'sk-ant-…',
    salvarChave: 'Salvar chave',
    removerChave: 'Remover chave',
    removerChaveTitulo: 'Remover a chave salva?',
    removerChaveDescricao: 'Sem outra credencial configurada, a IA para de funcionar.',
    chaveComEspaco: 'A chave não pode ter espaço no meio. Confira o que foi colado.',
    erroAoSalvarChave: 'Não foi possível salvar a chave.',
    erroAoRemoverChave: 'Não foi possível remover a chave.',
    chavePlaceholderOpenAI: 'sk-…',
    chavePlaceholderGemini: 'AIza…',

    servidor: 'Servidor',
    servidorConsultando: 'Consultando o servidor…',
    servidorEncontrado: (nome: string, endereco: string, n: number) =>
      n === 1
        ? `${nome} encontrado em ${endereco}, com 1 modelo.`
        : `${nome} encontrado em ${endereco}, com ${n} modelos.`,
    servidorSemModelos: (nome: string, endereco: string) =>
      `O ${nome} respondeu em ${endereco}, mas não tem nenhum modelo de conversa.`,
    servidorNaoRespondeu: (nome: string, endereco: string) => `O ${nome} não respondeu em ${endereco}.`,
    comoLigarLMStudio: (comando: ReactNode) =>
      marcar('Abra o LM Studio e ligue o servidor local, ou rode ', comando, '.'),
    comoLigarOllama: (comando: ReactNode) => marcar('Abra o Ollama ou rode ', comando, ' no terminal.'),
    comoBaixarLMStudio: (comando: ReactNode) =>
      marcar('Baixe um modelo no LM Studio, ou rode ', comando, ', e clique em Atualizar.'),
    comoBaixarOllama: (comando: ReactNode) =>
      marcar('Rode ', comando, ' com o nome de um modelo e clique em Atualizar.'),
    endereco: 'Endereço do servidor',
    enderecoDica: (padrao: string) => `Só aceita endereços deste computador. Padrão: ${padrao}.`,
    salvarEndereco: 'Salvar endereço',
    restaurarPadrao: 'Restaurar padrão',
    erroAoSalvarEndereco: 'Não foi possível salvar o endereço.',
    trocarRemoveToken: 'Trocar o endereço remove o token salvo.',
    tokenRemovidoPeloEndereco: 'Endereço salvo. O token foi removido.',

    token: 'Token (opcional)',
    tokenDica: 'Só é preciso se a autenticação estiver ligada no LM Studio. Fica só neste computador.',
    tokenSalvo: 'Token salvo.',
    tokenSalvoComFinal: (final: string) => `Token salvo, terminado em ${final}.`,
    salvarToken: 'Salvar token',
    removerToken: 'Remover token',
    removerTokenTitulo: 'Remover o token salvo?',
    removerTokenDescricao: 'Se a autenticação estiver ligada no LM Studio, ele passa a recusar as gerações.',
    tokenComEspaco: 'O token não pode ter espaço no meio. Confira o que foi colado.',
    erroAoSalvarToken: 'Não foi possível salvar o token.',
    erroAoRemoverToken: 'Não foi possível remover o token.',

    modelo: 'Modelo',
    listaViva: 'Os modelos da sua conta que servem para gerar mocks.',
    listaDeReserva: 'Lista padrão. Use Listar modelos para ver os da sua conta.',
    listaDeReservaMotivo: (motivo: string) => `Lista padrão, porque a da sua conta não pôde ser carregada. ${motivo}`,
    semModeloEscolhido: 'Escolha um modelo',
    modeloJanela: (n: string) => `janela de ${n} tokens`,
    modeloJanelaMaxima: (n: string) => `janela de até ${n} tokens`,
    modeloCarregado: 'carregado',
    esforco: 'Esforço',
    esforcoDica: 'Mais esforço costuma acertar mais, mas demora e consome mais tokens.',
    esforcos: {
      low: 'Baixo',
      medium: 'Médio',
      high: 'Alto',
    },
    esforcoPadraoDoModelo: 'Padrão do modelo',
    esforcoDicaLocal: 'O Resqui não ajusta o esforço dos modelos locais.',
    erroAoCarregar: 'Não foi possível carregar a configuração da IA.',
    erroAoSalvar: 'Não foi possível salvar a configuração da IA.',

    testar: 'Testar conexão',
    testando: 'Testando…',
    testeDica: 'Não consome tokens.',
    erroAoTestar: 'Não foi possível testar a conexão.',
    listarModelos: 'Listar modelos',
    atualizarModelos: 'Atualizar lista',
    listandoModelos: 'Listando…',
    erroAoListarModelos: 'Não foi possível listar os modelos.',
    conexaoOk: 'Conexão funcionando.',
    conexaoOkLocalSemModelo: 'Conexão funcionando. Falta escolher um modelo.',

    endpointDeTeste: (nome: string, variavel: string) =>
      nome === 'Gemini'
        ? `As requisições vão para o servidor de teste de ${variavel}, não para o ${nome}.`
        : `As requisições vão para o servidor de teste de ${variavel}, não para a ${nome}.`,

    privacidade: 'O que sai deste computador',
    privacidadeDetalhes: 'Mais detalhes',
    privacidadeQuando: (nome: string) =>
      nome === 'Gemini'
        ? `Nada vai para o ${nome} sem um clique seu. A coleção só vai ao gerar, e a prévia mostra antes o que será enviado.`
        : `Nada vai para a ${nome} sem um clique seu. A coleção só vai ao gerar, e a prévia mostra antes o que será enviado.`,
    privacidadeOQue:
      'Vão o seu pedido, os nomes, as rotas e as descrições da coleção, a forma dos corpos, as respostas, o código dos mocks ou do serviço e o console dele.',
    privacidadeLimpeza: 'Valores de variáveis, credenciais, cookies e scripts nunca vão. Dados pessoais podem ir.',
    privacidadeHistorico:
      'Do histórico, vai só a última resposta recebida de cada status (até 3), nas requisições selecionadas sem exemplo salvo: status, Content-Type e corpo, cortado e sem segredos. Dá para desligar em Contexto.',
    privacidadeCusto: 'Cada geração consome tokens da sua conta na Anthropic.',
    privacidadeChave:
      'A chave não vai para exportações nem para o histórico, e agentes MCP não conseguem ler nem trocar.',
    privacidadeCustoOpenAI:
      'Cada geração consome créditos da API da OpenAI, cobrados à parte da assinatura do ChatGPT.',
    privacidadeRetencaoOpenAI: 'A OpenAI pode reter o que recebe por até 30 dias para monitorar abuso.',
    privacidadeArmazenamentoOpenAI: 'O Resqui pede à OpenAI que não guarde a resposta (store: false).',
    privacidadeCustoGemini: 'Cada geração consome cota ou créditos da sua chave no Google AI Studio.',
    privacidadeTreinoGemini: 'No plano gratuito da API do Gemini, o Google pode usar o que recebe para aprimorar seus modelos.',
    privacidadeQuandoLocal: (nome: string) =>
      `O contexto da coleção vai só para o ${nome}, neste computador, e só quando você gera. A prévia mostra antes o que será enviado.`,
    privacidadeConsultaLocal: (nome: string) =>
      `Abrir esta aba consulta o ${nome} para listar os modelos, sem enviar dados da coleção.`,
    privacidadeQuandoForaDaMaquina: (nome: string) =>
      `Não foi possível confirmar que o ${nome} roda neste computador. Considere que o contexto da coleção sai dele ao gerar. A prévia mostra antes o que será enviado.`,
    privacidadeCustoLocal: 'Sem custo por token. O modelo usa a memória e o processador deste computador.',
    privacidadeLogLMStudio: 'O LM Studio pode gravar o que recebe no log do servidor dele.',
    privacidadeLMLink: 'Com o LM Link ligado, o LM Studio pode enviar o contexto para outro computador.',
    privacidadeToken:
      'O token não vai para exportações nem para o histórico, e agentes MCP não conseguem ler nem trocar.',
  },

  geracao: {
    titulo: 'Gerar mocks com IA',
    descricao: 'A IA escreve o código de cada mock. Você confere e testa antes de criar.',
    gerarComIA: 'Gerar mocks com IA',

    pedido: 'Pedido',
    pedidoPlaceholder: 'ex.: CRUD em memória de produtos, com 404 para id desconhecido',
    pedidoGrande: 'O pedido passou de 8 KB. Encurte o texto.',

    alvos: 'Alvos',
    alvosDica: 'Cada requisição selecionada ganha um mock. Cada mock selecionado é ajustado.',
    contagemDeAlvos: (n: number, max: number) => `${n} de ${max}`,
    requisicoes: 'Requisições',
    mocksARever: 'Mocks com código',
    semRequisicoes: 'Esta coleção não tem requisições.',
    semMocksComCodigo: 'Nenhum mock com código nesta coleção.',
    filtrar: 'Filtrar por nome ou pasta',
    selecionarTodos: 'Selecionar todos',
    procurandoRota: (rota: string) => `Procurando a requisição de ${rota}…`,
    rotaSemRequisicao: (rota: string) =>
      `Nenhuma requisição tem a rota ${rota}. Selecione em Contexto a que deve ganhar o mock.`,
    alvosFixos: 'Para trocar o que gerar, os alvos ou o contexto, descarte o rascunho.',
    alvosSumidos: (n: number) =>
      n === 1 ? '1 alvo não existe mais na coleção.' : `${n} alvos não existem mais na coleção.`,
    deOutraColecao: (colecao: string) => `O resultado vai para a coleção “${colecao}”, que não é a aberta.`,

    contexto: 'Contexto',
    incluirExemplos: 'Incluir o corpo dos exemplos de resposta',
    incluirExemplosDica: 'Cortado e sem segredos. Desligado, vão só o nome, o status e o Content-Type.',
    incluirUltimasRespostas: 'Sem exemplo salvo, usar a última resposta recebida',
    incluirUltimasRespostasDica:
      'Vem do histórico, uma de cada status (até 3), com o Content-Type. O corpo segue a opção acima.',
    incluirCorpos: 'Incluir o corpo das requisições',
    incluirCorposDica: 'Sem segredos. Desligado, vão só as chaves e os tipos.',

    oQueSeraEnviado: 'O que será enviado',
    verOBloco: 'Ver o contexto',
    oQueSeraEnviadoDica: (tamanho: string) =>
      `Vão o contexto (${tamanho}), o seu pedido e, num ajuste, a conversa até aqui.`,
    previaVazia: 'Escreva o pedido e selecione um alvo para ver a prévia.',
    previaSemPedido: 'Escreva o pedido para ver a prévia.',
    previaCarregando: 'Montando a prévia…',
    erroNaPrevia: 'Não foi possível montar a prévia.',
    avisos: 'Avisos',
    avisosContagem: (n: number) => plural(n, 'aviso', 'avisos'),
    naoConfiavel: 'Coleção criada por um agente. O que for gerado só roda depois que você confiar nela.',

    modeloEmUso: (modelo: string, esforco: string) => `${modelo} · esforço ${esforco}`,
    semCredencialDe: (nome: string) => `${nome}: sem credencial configurada.`,
    abrirAbaIA: 'Configurar IA',
    semModeloLocal: (nome: string) => `${nome}: nenhum modelo escolhido.`,
    vaiPara: (nome: string, onde: string) => `Vai para: ${nome}, ${onde}`,
    nestaMaquina: 'neste computador',
    pelaInternet: 'pela internet',
    tokensEstimados: (n: string) => `≈ ${n} tokens`,
    janela: (n: string) => `janela de ${n} tokens`,
    cabeJusto: 'Quase não cabe no modelo. A resposta pode vir cortada.',
    naoCabe:
      'Não cabe no modelo. Selecione menos alvos, desligue o corpo dos exemplos ou use um modelo com janela maior.',
    configuracaoMudou: 'A configuração da IA mudou. Confira o provedor e o modelo e envie de novo.',

    gerar: 'Gerar',
    etapas: {
      sending: 'Enviando o pedido…',
      waiting: 'Esperando o modelo…',
      thinking: 'Pensando…',
      writing: 'Escrevendo…',
    },
    caracteres: (n: string) => (n === '1' ? '1 caractere recebido' : `${n} caracteres recebidos`),
    decorrido: (segundos: number) => `${segundos} s`,
    cancelada: 'Geração cancelada.',
    cortada: 'A conexão com o servidor caiu antes do fim da geração.',
    eventoIlegivel: 'Não foi possível ler a resposta da geração.',
    semFluxo: 'O servidor respondeu num formato inesperado.',
    falhou: 'A geração falhou',
    ajustarPedido: 'Ajustar o pedido',
    esperaLonga: 'Modelos locais podem levar minutos para começar, principalmente sem GPU.',
    contextoNaoCabe: 'Selecione menos alvos ou desligue o corpo dos exemplos.',
    contextoNaoCabeNaConversa: 'Descarte o rascunho e recomece com menos alvos ou sem o corpo dos exemplos.',
    tirarCorposDosExemplos: 'Remover os corpos das respostas',
    voltarAoRascunho: 'Voltar ao rascunho',

    rascunho: 'Rascunho',
    rascunhoDica: 'Nada foi salvo ainda. Teste os mocks e selecione os que devem ser criados.',
    rascunhoPronto: (n: number) =>
      n === 1 ? 'Rascunho pronto, com 1 mock.' : `Rascunho pronto, com ${n} mocks.`,
    novo: 'novo',
    revisto: 'alterado',
    substitui: 'substitui',
    conflitoNaRota: (nome: string, n: number) =>
      n === 1 ? `A rota já tem o mock “${nome}”.` : `A rota já tem ${n} mocks. O substituído será “${nome}”.`,
    substituir: (nome: string) => `Substituir “${nome}”`,
    substituirDica: 'O nome, a rota e o interruptor continuam os mesmos.',
    substituirDesligado: 'Esse mock está desligado e continua assim. Ligue-o na lista para ele responder.',
    substituirOcupado: 'Outro mock deste rascunho já vai substituí-lo.',
    criarOutro: 'Criar outro mock',
    criarOutroDica: (nome: string) => `Só responde com o header X-Resqui-Mock enquanto “${nome}” estiver ligado.`,
    criarOutroSemLigado: 'É ele que vai responder, porque nenhum outro da rota está ligado.',
    gravado: 'salvo',
    incluirMock: (nome: string) => `Incluir ${nome}`,
    erroDeSintaxe: 'Erro de sintaxe',
    naPosicao: (linha: number, coluna: number) => `linha ${linha}, coluna ${coluna}`,
    codigoDe: (nome: string) => `Código de ${nome}`,
    testar: 'Testar',
    ocultarTeste: 'Ocultar o teste',

    estadoInicial: 'Estado inicial proposto',
    estadoInvalido: 'O estado proposto não é um objeto JSON e não será salvo.',
    estadoExistentes: (chaves: string) => `Já existem e não mudam: ${chaves}.`,
    incluirEstado: (chaves: string) => `Adicionar ao estado inicial: ${chaves}`,

    notas: 'Notas da IA',
    consumo: 'Consumo',
    tokens: (entrada: string, saida: string) => `${entrada} tokens de entrada, ${saida} de saída`,
    /** O detalhe da entrada, na dica do mouse: a linha mostra só o total. */
    tokensDoCache: (novos: string, lidos: string, gravados: string) =>
      `Entrada: ${novos} novos, ${lidos} lidos do cache, ${gravados} gravados no cache`,
    semCustoPorToken: 'sem custo por token',
    modeloEDuracao: (modelo: string, duracao: string) => `${modelo}, em ${duracao}`,

    aplicar: (novos: number, revistos: number) => {
      if (revistos === 0) return `Criar ${plural(novos, 'mock', 'mocks')}`
      if (novos === 0) return `Atualizar ${plural(revistos, 'mock', 'mocks')}`
      return `Criar ${novos} e atualizar ${revistos}`
    },
    nadaMarcado: 'Nenhum mock selecionado',
    gravando: 'Salvando…',
    gravados: (n: number) => (n === 1 ? '1 mock salvo.' : `${n} mocks salvos.`),
    falhasAoGravar: (n: number) =>
      n === 1 ? 'Não foi possível salvar 1 mock.' : `Não foi possível salvar ${n} mocks.`,
    erroAoGravarEstado: 'Os mocks foram salvos, mas o estado inicial não.',

    ajustar: 'Ajustar',
    ajustarPlaceholder: 'ex.: devolva 422 quando o nome vier vazio',
    turnos: (n: number) => (n === 1 ? '1 pedido nesta conversa' : `${n} pedidos nesta conversa`),
    descartar: 'Descartar',
    fecharTitulo: 'Fechar sem criar os mocks?',
    fecharDescricao: 'O rascunho e a conversa se perdem.',
    fecharEDescartar: 'Fechar e descartar',
    continuarNoRascunho: 'Continuar no rascunho',
  },

  /**
   * A geração no destino "Serviço em contêiner": o modelo escreve os arquivos
   * de um servidor de verdade, que o Resqui roda numa predefinição. Os nomes
   * das linguagens vêm das predefinições, do servidor.
   */
  servico: {
    destino: 'O que gerar',
    destinoMocks: 'Mocks com código',
    destinoMocksDica: 'Um mock para cada requisição selecionada.',
    destinoServico: 'Serviço em contêiner',
    destinoServicoDica: 'Um servidor em Node.js, Python, Bun, PHP ou Go. Precisa do Docker ou do Podman.',
    semGerente: 'Este Resqui não tem serviços em contêiner.',
    teto: (max: number) => `A coleção já tem ${max} serviços, o máximo. Exclua um para criar outro.`,
    descricao: 'A IA escreve os arquivos do servidor. Você confere antes de criar o serviço.',

    linguagem: 'Linguagem',
    automatica: 'Automática',
    /** Só com Automática escolhida. */
    linguagemDica: 'Usa a linguagem que o pedido citar. Sem citação, Node.js ou Bun.',
    opcaoDaPredefinicao: (nome: string, mb: number) => `${nome} · imagem de ${mb} MB`,
    lendoPredefinicoes: 'Carregando as linguagens…',
    revendo: (nome: string, linguagem: string) => `Ajustando ${nome} (${linguagem})`,
    lendoServico: 'Carregando o serviço…',

    alvosDica: 'O servidor implementa as requisições selecionadas.',
    alvosDicaAjuste: 'Opcional. Os arquivos atuais já vão junto.',
    /** No ajuste de um serviço novo, no lugar de `geracao.alvosFixos`: a linguagem também ficou fixa. */
    alvosFixos: 'Para trocar o que gerar, a linguagem, os alvos ou o contexto, descarte o rascunho.',
    alvosAlemDoTeto: (max: number, total: number) => `Selecione até ${max} das ${total}. Das outras, vai só a rota.`,
    incluirConsole: (n: number) =>
      n === 1 ? 'Incluir a última linha do console (1)' : `Incluir as últimas linhas do console (${n})`,
    incluirConsoleDica: 'Até 200 linhas, sem segredos.',
    pedidoPlaceholder: 'ex.: um servidor que simule esta API, com os produtos em memória',
    pedidoCorrigir: 'Corrija o erro do console.',
    pedidoCorrigirComErro: 'O serviço falhou; corrija o erro do console.',
    rascunhoPronto: (n: number) =>
      n === 1 ? 'Rascunho do serviço pronto, com 1 arquivo.' : `Rascunho do serviço pronto, com ${n} arquivos.`,

    cabecalhoNovo: (linguagem: string, nome: string, prefixo: string) =>
      `${linguagem} · ${nome} · prefixo ${prefixo}`,
    cabecalhoRevisao: (nome: string) => `Mudanças em ${nome}`,
    rascunhoDica: 'Nada foi salvo ainda. Você pode editar os arquivos depois de criar o serviço.',
    rascunhoDicaRevisao: 'Nada foi salvo ainda.',
    arquivos: 'Arquivos',
    marcas: {
      novo: 'novo',
      alterado: 'alterado',
      removido: 'excluído',
      igual: 'igual',
    },
    conteudoDe: (caminho: string) => `Conteúdo de ${caminho}`,
    verDiferencas: 'Ver diferenças',
    grandeDemais: 'Arquivo grande demais para comparar. Este é o conteúdo novo.',
    linhasIguais: (n: number) => (n === 1 ? '1 linha igual' : `${n} linhas iguais`),
    resumoDoDiff: (mais: number, menos: number) =>
      `${mais === 1 ? '1 linha entra' : `${mais} linhas entram`}, ${menos === 1 ? '1 sai' : `${menos} saem`}`,
    soQuebraFinal: 'Só muda a quebra de linha no fim do arquivo.',
    arquivoRemovido: 'Este arquivo será excluído do serviço.',
    semMudanca: 'Nenhum arquivo muda. Veja as notas da IA.',
    semArquivos: 'A IA não devolveu nenhum arquivo.',
    erroAoLerAtual: 'Não foi possível carregar o serviço salvo para comparar.',

    criar: 'Criar serviço',
    atualizar: 'Atualizar serviço',
    gravando: 'Salvando…',
    criado: (nome: string) => `Serviço ${nome} criado.`,
    atualizado: (nome: string) => `Serviço ${nome} atualizado.`,
    gravado: 'salvo',
    erroAoGravar: 'Não foi possível salvar o serviço.',
    semPredefinicao: (id: string) => `A linguagem “${id}” não está disponível. Peça outra e gere de novo.`,
    abaSujaTitulo: (nome: string) => `Atualizar “${nome}” mesmo assim?`,
    abaSujaTexto: 'As mudanças não salvas na aba dele se perdem.',
    atualizarMesmoAssim: 'Atualizar mesmo assim',

    ligarMock: 'Ligar o servidor mock',
    baixarImagem: 'Baixar a imagem',
    corrigirComErro: 'Corrigir com IA',
    abrirAba: 'Abrir serviço',

    cartao: 'Gerar com IA',
    cartaoDica: 'Descreva o servidor. A IA escreve os arquivos.',

    fecharTitulo: 'Fechar sem salvar o serviço?',
  },

  /** Geração em formato de chat, na aba IA de um serviço ou mock. */
  chat: {
    aba: 'IA',
    abaSoPredefinicao: 'A IA só edita serviços criados de uma predefinição.',
    abaSalveAntes: 'Salve o serviço para usar a IA.',

    mensagens: 'Conversa com a IA',
    voce: 'Você',
    ia: 'IA',
    novaConversa: 'Nova conversa',
    novaConversaDica: 'A IA esquece os pedidos anteriores. O histórico fica.',
    separador: 'Nova conversa',
    limpar: 'Limpar conversa',
    limparTitulo: 'Limpar a conversa?',
    limparTexto: 'O histórico é excluído. O que já foi aplicado continua como está. Não dá para desfazer.',
    limparConfirmar: 'Limpar',
    lendoHistorico: 'Carregando a conversa…',
    historicoFalhou: 'Não foi possível carregar a conversa salva. Os pedidos novos são salvos.',
    erroAoGravarHistorico: 'Não foi possível salvar a conversa com a IA.',
    erroAoLimpar: 'Não foi possível limpar a conversa.',

    vazioServico: 'Peça uma mudança ou a correção de um erro. Os arquivos atuais vão junto.',
    vazioServicoNovo: 'Descreva o servidor. Você confere os arquivos antes de criar o serviço.',
    vazioMock: 'Diga o que o mock deve responder. Você confere o código antes de salvar.',
    exemplo: (texto: string) => `ex.: ${texto}`,
    exemploMock: 'devolva 404 quando o id não existir',
    exemploServico: 'guarde os produtos em memória e devolva 422 quando faltar o nome',

    campo: 'Pedido para a IA',
    enviar: 'Enviar',
    enviarDica: 'Enter envia; Shift+Enter quebra a linha.',
    faltaAlvo: 'Selecione ao menos uma requisição em Contexto.',
    procurandoAlvo: 'Procurando a requisição da rota…',

    contexto: 'Contexto',
    alvos: (n: number) => plural(n, 'alvo', 'alvos'),
    semAlvos: 'nenhum alvo',
    arquivosAtuais: 'arquivos atuais',
    esteMock: 'este mock',
    corposDosExemplos: 'corpo dos exemplos',
    ultimasRespostas: 'últimas respostas',
    corposDasRequisicoes: 'corpo das requisições',
    console: 'console',

    situacoes: {
      aplicada: 'aplicada',
      descartada: 'descartada',
      naoAplicada: 'não aplicada',
    },
    cancelada: 'Você cancelou este pedido.',
    mudancas: {
      new: 'novo',
      changed: 'alterado',
      removed: 'excluído',
    },
    oQueMudou: 'Mudanças',
    semMudancas: 'Nenhuma mudança.',
    soResumo: 'Só o resumo foi guardado. Para aplicar, peça de novo.',

    criarMock: 'Criar mock',
    atualizarMock: 'Atualizar mock',
    estadoEntra: (chaves: string) => `Também adiciona ao estado inicial: ${chaves}.`,
    recebeOCodigo: (nome: string) => `O mock “${nome}”, que já está nesta rota, passa a ter este código.`,
    convertendo: 'Ao atualizar, a resposta fixa deste mock dá lugar ao código.',

    novoServico: 'Novo serviço com IA',
    voltarAosCartoes: 'Voltar',
  },
}
