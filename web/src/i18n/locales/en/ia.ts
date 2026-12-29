import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'
import type { ia as base } from '../pt-BR/ia.ts'

const plural = (n: number, um: string, varios: string) => (n === 1 ? `1 ${um}` : `${n} ${varios}`)

/** The AI provider integration, in American English. The shape comes from pt-BR. */
export const ia: typeof base = {
  aba: {
    explicacao: 'Generates code mocks and container services from your prompt.',

    provedor: 'Provider',
    provedorDica: 'Your choice takes effect right away. Each provider keeps its own key and model.',
    provedorLinhas: {
      nuvem: 'in the cloud · API key',
      local: 'on this computer · no per-token cost',
    },
    provedorEstados: {
      configurado: 'configured',
      faltaChave: 'key missing',
      consultando: 'checking…',
      servidorEncontrado: 'server found',
      semModelos: 'server has no models',
      naoRespondeu: 'server unavailable',
      semModeloEscolhido: 'no model chosen',
    },
    erroAoTrocarProvedor: 'Could not switch providers.',

    credencial: 'Credential',
    credencialDica: 'The first one found is used: saved key, ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN, or ant login.',
    carregando: 'Loading the settings…',
    fontes: {
      salva: 'Key saved.',
      salvaComFinal: (final: string) => `Key saved, ending in ${final}.`,
      variavelChave: (variavel: ReactNode) => marcar('API key from the ', variavel, ' environment variable.'),
      variavelToken: (variavel: ReactNode) => marcar('Token from the ', variavel, ' environment variable.'),
      perfil: (perfil: string) => `ant login, profile “${perfil}”.`,
      nenhuma: (nome: string) => `No ${nome} credential.`,
      naoPrecisa: 'No key needed.',
    },
    comoConfigurar: (comando: ReactNode) =>
      marcar('After signing in with ', comando, ', click Refresh. If you prefer a key, create one in the Anthropic Console.'),
    credencialDicaOpenAI: 'The saved key takes precedence over the OPENAI_API_KEY environment variable.',
    comoConfigurarOpenAI:
      'Create a key at platform.openai.com and paste it below. A ChatGPT subscription does not include the API.',
    credencialDicaGemini: 'The first one found is used: saved key, GOOGLE_API_KEY, or GEMINI_API_KEY.',
    comoConfigurarGemini: 'Create a key at aistudio.google.com and paste it below.',

    chave: 'API key',
    chaveDica: 'Stays on this computer. Once saved, only the ending is shown.',
    chavePlaceholder: 'sk-ant-…',
    salvarChave: 'Save key',
    removerChave: 'Remove key',
    removerChaveTitulo: 'Remove the saved key?',
    removerChaveDescricao: 'With no other credential configured, AI stops working.',
    chaveComEspaco: 'The key cannot contain spaces. Check what was pasted.',
    erroAoSalvarChave: 'Could not save the key.',
    erroAoRemoverChave: 'Could not remove the key.',
    chavePlaceholderOpenAI: 'sk-…',
    chavePlaceholderGemini: 'AIza…',

    servidor: 'Server',
    servidorConsultando: 'Checking the server…',
    servidorEncontrado: (nome: string, endereco: string, n: number) =>
      n === 1 ? `${nome} found at ${endereco}, with 1 model.` : `${nome} found at ${endereco}, with ${n} models.`,
    servidorSemModelos: (nome: string, endereco: string) =>
      `${nome} responded at ${endereco}, but has no chat models.`,
    servidorNaoRespondeu: (nome: string, endereco: string) => `${nome} did not respond at ${endereco}.`,
    comoLigarLMStudio: (comando: ReactNode) =>
      marcar('Open LM Studio and start the local server, or run ', comando, '.'),
    comoLigarOllama: (comando: ReactNode) => marcar('Open Ollama or run ', comando, ' in a terminal.'),
    comoBaixarLMStudio: (comando: ReactNode) =>
      marcar('Download a model in LM Studio, or run ', comando, ', and click Refresh.'),
    comoBaixarOllama: (comando: ReactNode) =>
      marcar('Run ', comando, ' with a model name and click Refresh.'),
    endereco: 'Server address',
    enderecoDica: (padrao: string) => `Only accepts addresses on this computer. Default: ${padrao}.`,
    salvarEndereco: 'Save address',
    restaurarPadrao: 'Restore default',
    erroAoSalvarEndereco: 'Could not save the address.',
    trocarRemoveToken: 'Changing the address removes the saved token.',
    tokenRemovidoPeloEndereco: 'Address saved. The token was removed.',

    token: 'Token (optional)',
    tokenDica: 'Only needed if authentication is on in LM Studio. Stays on this computer.',
    tokenSalvo: 'Token saved.',
    tokenSalvoComFinal: (final: string) => `Token saved, ending in ${final}.`,
    salvarToken: 'Save token',
    removerToken: 'Remove token',
    removerTokenTitulo: 'Remove the saved token?',
    removerTokenDescricao: 'If authentication is on in LM Studio, it will start rejecting generations.',
    tokenComEspaco: 'The token cannot contain spaces. Check what was pasted.',
    erroAoSalvarToken: 'Could not save the token.',
    erroAoRemoverToken: 'Could not remove the token.',

    modelo: 'Model',
    listaViva: 'The models in your account that can generate mocks.',
    listaDeReserva: 'Default list. Use List models to see the ones in your account.',
    listaDeReservaMotivo: (motivo: string) =>
      `Default list, because the one from your account could not be loaded. ${motivo}`,
    semModeloEscolhido: 'Choose a model',
    modeloJanela: (n: string) => `context window of ${n} tokens`,
    modeloJanelaMaxima: (n: string) => `context window of up to ${n} tokens`,
    modeloCarregado: 'loaded',
    esforco: 'Effort',
    esforcoDica: 'More effort tends to get more right, but takes longer and uses more tokens.',
    esforcos: {
      low: 'Low',
      medium: 'Medium',
      high: 'High',
    },
    esforcoPadraoDoModelo: "Model's default",
    esforcoDicaLocal: 'Resqui does not adjust the effort of local models.',
    erroAoCarregar: 'Could not load the AI settings.',
    erroAoSalvar: 'Could not save the AI settings.',

    testar: 'Test connection',
    testando: 'Testing…',
    testeDica: 'Uses no tokens.',
    erroAoTestar: 'Could not test the connection.',
    listarModelos: 'List models',
    atualizarModelos: 'Refresh list',
    listandoModelos: 'Listing…',
    erroAoListarModelos: 'Could not list the models.',
    conexaoOk: 'Connection working.',
    conexaoOkLocalSemModelo: 'Connection working. A model still needs to be chosen.',

    endpointDeTeste: (nome: string, variavel: string) =>
      `Requests go to the test server in ${variavel}, not to ${nome}.`,

    privacidade: 'What leaves this computer',
    privacidadeDetalhes: 'More details',
    privacidadeQuando: (nome: string) =>
      `Nothing goes to ${nome} unless you click. The collection is only sent when you generate, and the preview first shows what will be sent.`,
    privacidadeOQue:
      "Your prompt, the collection's names, routes, and descriptions, the shape of bodies, the responses, the code of the mocks or the service, and its console are sent.",
    privacidadeLimpeza: 'Variable values, credentials, cookies, and scripts are never sent. Personal data may be.',
    privacidadeHistorico:
      'From history, only the last response received for each status (up to 3) is sent, for selected requests without a saved example: status, Content-Type, and body, trimmed and without secrets. You can turn this off under Context.',
    privacidadeCusto: 'Each generation uses tokens from your Anthropic account.',
    privacidadeChave: 'The key does not go into exports or history, and MCP agents cannot read or change it.',
    privacidadeCustoOpenAI: 'Each generation uses OpenAI API credits, billed separately from the ChatGPT subscription.',
    privacidadeRetencaoOpenAI: 'OpenAI may retain what it receives for up to 30 days to monitor abuse.',
    privacidadeArmazenamentoOpenAI: 'Resqui asks OpenAI not to store the response (store: false).',
    privacidadeCustoGemini: 'Each generation uses quota or credits from your Google AI Studio key.',
    privacidadeTreinoGemini: 'On the free tier of the Gemini API, Google may use what it receives to improve its models.',
    privacidadeQuandoLocal: (nome: string) =>
      `The collection's context only goes to ${nome}, on this computer, and only when you generate. The preview first shows what will be sent.`,
    privacidadeConsultaLocal: (nome: string) =>
      `Opening this tab checks ${nome} to list the models, without sending collection data.`,
    privacidadeQuandoForaDaMaquina: (nome: string) =>
      `Could not confirm that ${nome} runs on this computer. Assume the collection's context leaves it when you generate. The preview first shows what will be sent.`,
    privacidadeCustoLocal: "No per-token cost. The model uses this computer's memory and processor.",
    privacidadeLogLMStudio: 'LM Studio may write what it receives to its server log.',
    privacidadeLMLink: 'With LM Link on, LM Studio may send the context to another computer.',
    privacidadeToken: 'The token does not go into exports or history, and MCP agents cannot read or change it.',
  },

  geracao: {
    titulo: 'Generate mocks with AI',
    descricao: 'The AI writes the code for each mock. You review and try them before creating.',
    gerarComIA: 'Generate mocks with AI',

    pedido: 'Prompt',
    pedidoPlaceholder: 'e.g., in-memory CRUD for products, with 404 for an unknown id',
    pedidoGrande: 'The prompt is over 8 KB. Shorten the text.',

    alvos: 'Targets',
    alvosDica: 'Each selected request gets a mock. Each selected mock is adjusted.',
    contagemDeAlvos: (n: number, max: number) => `${n} of ${max}`,
    requisicoes: 'Requests',
    mocksARever: 'Code mocks',
    semRequisicoes: 'This collection has no requests.',
    semMocksComCodigo: 'No code mocks in this collection.',
    filtrar: 'Filter by name or folder',
    selecionarTodos: 'Select all',
    procurandoRota: (rota: string) => `Looking for the request for ${rota}…`,
    rotaSemRequisicao: (rota: string) =>
      `No request has the route ${rota}. Under Context, select the one that should get the mock.`,
    alvosFixos: 'To change what to generate, the targets, or the context, discard the draft.',
    alvosSumidos: (n: number) =>
      n === 1
        ? '1 target no longer exists in the collection.'
        : `${n} targets no longer exist in the collection.`,
    deOutraColecao: (colecao: string) => `The result goes to the “${colecao}” collection, which is not the open one.`,

    contexto: 'Context',
    incluirExemplos: 'Include the body of response examples',
    incluirExemplosDica: 'Trimmed and without secrets. When off, only the name, status, and Content-Type are sent.',
    incluirUltimasRespostas: 'With no saved example, use the last response received',
    incluirUltimasRespostasDica:
      'From history, one per status (up to 3), with the Content-Type. The body follows the option above.',
    incluirCorpos: 'Include the body of requests',
    incluirCorposDica: 'Without secrets. When off, only keys and types are sent.',

    oQueSeraEnviado: 'What will be sent',
    verOBloco: 'Show the context',
    oQueSeraEnviadoDica: (tamanho: string) =>
      `The context (${tamanho}), your prompt, and, when adjusting, the conversation so far are sent.`,
    previaVazia: 'Write the prompt and select a target to see the preview.',
    previaSemPedido: 'Write the prompt to see the preview.',
    previaCarregando: 'Building the preview…',
    erroNaPrevia: 'Could not build the preview.',
    avisos: 'Warnings',
    avisosContagem: (n: number) => plural(n, 'warning', 'warnings'),
    naoConfiavel: 'Collection created by an agent. Whatever is generated only runs after you trust it.',

    modeloEmUso: (modelo: string, esforco: string) => `${modelo} · ${esforco} effort`,
    semCredencialDe: (nome: string) => `${nome}: no credential configured.`,
    abrirAbaIA: 'Configure AI',
    semModeloLocal: (nome: string) => `${nome}: no model chosen.`,
    vaiPara: (nome: string, onde: string) => `Goes to: ${nome}, ${onde}`,
    nestaMaquina: 'on this computer',
    pelaInternet: 'over the internet',
    tokensEstimados: (n: string) => `≈ ${n} tokens`,
    janela: (n: string) => `context window of ${n} tokens`,
    cabeJusto: 'It barely fits the model. The response may come back truncated.',
    naoCabe:
      'It does not fit the model. Select fewer targets, turn off the example bodies, or use a model with a larger window.',
    configuracaoMudou: 'The AI settings changed. Check the provider and the model and send again.',

    gerar: 'Generate',
    etapas: {
      sending: 'Sending the prompt…',
      waiting: 'Waiting for the model…',
      thinking: 'Thinking…',
      writing: 'Writing…',
    },
    caracteres: (n: string) => (n === '1' ? '1 character received' : `${n} characters received`),
    decorrido: (segundos: number) => `${segundos} s`,
    cancelada: 'Generation canceled.',
    cortada: 'The connection to the server dropped before the generation finished.',
    eventoIlegivel: 'Could not read the generation response.',
    semFluxo: 'The server responded in an unexpected format.',
    falhou: 'Generation failed',
    ajustarPedido: 'Adjust the prompt',
    esperaLonga: 'Local models can take minutes to start, especially without a GPU.',
    contextoNaoCabe: 'Select fewer targets or turn off the example bodies.',
    contextoNaoCabeNaConversa: 'Discard the draft and start over with fewer targets or without the example bodies.',
    tirarCorposDosExemplos: 'Remove the response bodies',
    voltarAoRascunho: 'Back to the draft',

    rascunho: 'Draft',
    rascunhoDica: 'Nothing has been saved yet. Try the mocks and select the ones to create.',
    rascunhoPronto: (n: number) => (n === 1 ? 'Draft ready, with 1 mock.' : `Draft ready, with ${n} mocks.`),
    novo: 'new',
    revisto: 'changed',
    substitui: 'replaces',
    conflitoNaRota: (nome: string, n: number) =>
      n === 1
        ? `The route already has the mock “${nome}”.`
        : `The route already has ${n} mocks. The one replaced will be “${nome}”.`,
    substituir: (nome: string) => `Replace “${nome}”`,
    substituirDica: 'Its name, route, and switch stay the same.',
    substituirDesligado: 'That mock is off and stays off. Turn it on in the list to make it respond.',
    substituirOcupado: 'Another mock in this draft already replaces it.',
    criarOutro: 'Create another mock',
    criarOutroDica: (nome: string) => `Only responds with the X-Resqui-Mock header while “${nome}” is on.`,
    criarOutroSemLigado: 'It will be the one to respond, because no other mock on the route is on.',
    gravado: 'saved',
    incluirMock: (nome: string) => `Include ${nome}`,
    erroDeSintaxe: 'Syntax error',
    naPosicao: (linha: number, coluna: number) => `line ${linha}, column ${coluna}`,
    codigoDe: (nome: string) => `Code for ${nome}`,
    testar: 'Test',
    ocultarTeste: 'Hide the test',

    estadoInicial: 'Proposed initial state',
    estadoInvalido: 'The proposed state is not a JSON object and will not be saved.',
    estadoExistentes: (chaves: string) => `Already exist and do not change: ${chaves}.`,
    incluirEstado: (chaves: string) => `Add to the initial state: ${chaves}`,

    notas: 'Notes from the AI',
    consumo: 'Usage',
    tokens: (entrada: string, saida: string) => `${entrada} input tokens, ${saida} output`,
    /** O detalhe da entrada, na dica do mouse: a linha mostra só o total. */
    tokensDoCache: (novos: string, lidos: string, gravados: string) =>
      `Input: ${novos} new, ${lidos} read from cache, ${gravados} written to cache`,
    semCustoPorToken: 'no per-token cost',
    modeloEDuracao: (modelo: string, duracao: string) => `${modelo}, in ${duracao}`,

    aplicar: (novos: number, revistos: number) => {
      if (revistos === 0) return `Create ${plural(novos, 'mock', 'mocks')}`
      if (novos === 0) return `Update ${plural(revistos, 'mock', 'mocks')}`
      return `Create ${novos} and update ${revistos}`
    },
    nadaMarcado: 'No mock selected',
    gravando: 'Saving…',
    gravados: (n: number) => (n === 1 ? '1 mock saved.' : `${n} mocks saved.`),
    falhasAoGravar: (n: number) => (n === 1 ? 'Could not save 1 mock.' : `Could not save ${n} mocks.`),
    erroAoGravarEstado: 'The mocks were saved, but the initial state was not.',

    ajustar: 'Adjust',
    ajustarPlaceholder: 'e.g., return 422 when the name is empty',
    turnos: (n: number) => (n === 1 ? '1 prompt in this conversation' : `${n} prompts in this conversation`),
    descartar: 'Discard',
    fecharTitulo: 'Close without creating the mocks?',
    fecharDescricao: 'The draft and the conversation are lost.',
    fecharEDescartar: 'Close and discard',
    continuarNoRascunho: 'Keep the draft',
  },

  servico: {
    destino: 'What to generate',
    destinoMocks: 'Code mocks',
    destinoMocksDica: 'One mock for each selected request.',
    destinoServico: 'Container service',
    destinoServicoDica: 'A server in Node.js, Python, Bun, PHP, or Go. Needs Docker or Podman.',
    semGerente: 'This Resqui has no container services.',
    teto: (max: number) => `The collection already has ${max} services, the maximum. Delete one to create another.`,
    descricao: 'The AI writes the server files. You review them before creating the service.',

    linguagem: 'Language',
    automatica: 'Automatic',
    /** Só com Automática escolhida. */
    linguagemDica: 'Uses the language the prompt names. If none, Node.js or Bun.',
    opcaoDaPredefinicao: (nome: string, mb: number) => `${nome} · ${mb} MB image`,
    lendoPredefinicoes: 'Loading the languages…',
    revendo: (nome: string, linguagem: string) => `Adjusting ${nome} (${linguagem})`,
    lendoServico: 'Loading the service…',

    alvosDica: 'The server implements the selected requests.',
    alvosDicaAjuste: 'Optional. The current files are already included.',
    /** When adjusting a new service, instead of `geracao.alvosFixos`: the language is fixed too. */
    alvosFixos: 'To change what to generate, the language, the targets, or the context, discard the draft.',
    alvosAlemDoTeto: (max: number, total: number) =>
      `Select up to ${max} of the ${total}. For the others, only the route is sent.`,
    incluirConsole: (n: number) =>
      n === 1 ? 'Include the last console line (1)' : `Include the last console lines (${n})`,
    incluirConsoleDica: 'Up to 200 lines, without secrets.',
    pedidoPlaceholder: 'e.g., a server that simulates this API, with the products in memory',
    pedidoCorrigir: 'Fix the error in the console.',
    pedidoCorrigirComErro: 'The service failed; fix the error in the console.',
    rascunhoPronto: (n: number) =>
      n === 1 ? 'Service draft ready, with 1 file.' : `Service draft ready, with ${n} files.`,

    cabecalhoNovo: (linguagem: string, nome: string, prefixo: string) =>
      `${linguagem} · ${nome} · prefix ${prefixo}`,
    cabecalhoRevisao: (nome: string) => `Changes to ${nome}`,
    rascunhoDica: 'Nothing has been saved yet. You can edit the files after creating the service.',
    rascunhoDicaRevisao: 'Nothing has been saved yet.',
    arquivos: 'Files',
    marcas: {
      novo: 'new',
      alterado: 'changed',
      removido: 'deleted',
      igual: 'unchanged',
    },
    conteudoDe: (caminho: string) => `Content of ${caminho}`,
    verDiferencas: 'Show changes',
    grandeDemais: 'File too large to compare. This is the new content.',
    linhasIguais: (n: number) => (n === 1 ? '1 unchanged line' : `${n} unchanged lines`),
    resumoDoDiff: (mais: number, menos: number) => `${mais === 1 ? '1 line in' : `${mais} lines in`}, ${menos} out`,
    soQuebraFinal: 'Only the line break at the end of the file changes.',
    arquivoRemovido: 'This file will be deleted from the service.',
    semMudanca: 'No file changes. See the AI notes.',
    semArquivos: 'The AI returned no file.',
    erroAoLerAtual: 'Could not load the saved service to compare.',

    criar: 'Create service',
    atualizar: 'Update service',
    gravando: 'Saving…',
    criado: (nome: string) => `Service ${nome} created.`,
    atualizado: (nome: string) => `Service ${nome} updated.`,
    gravado: 'saved',
    erroAoGravar: 'Could not save the service.',
    semPredefinicao: (id: string) => `The language “${id}” is not available. Ask for another one and generate again.`,
    abaSujaTitulo: (nome: string) => `Update “${nome}” anyway?`,
    abaSujaTexto: 'The unsaved changes in its tab are lost.',
    atualizarMesmoAssim: 'Update anyway',

    ligarMock: 'Turn on the mock server',
    baixarImagem: 'Download the image',
    corrigirComErro: 'Fix with AI',
    abrirAba: 'Open service',

    cartao: 'Generate with AI',
    cartaoDica: 'Describe the server. The AI writes the files.',

    fecharTitulo: 'Close without saving the service?',
  },
  /** The generation as a chat, in the AI tab of a service's or a mock's panel. */
  chat: {
    aba: 'AI',
    abaSoPredefinicao: 'The AI only edits services created from a preset.',
    abaSalveAntes: 'Save the service to use the AI.',

    mensagens: 'Conversation with the AI',
    voce: 'You',
    ia: 'AI',
    novaConversa: 'New conversation',
    novaConversaDica: 'The AI forgets the earlier prompts. The history stays.',
    separador: 'New conversation',
    limpar: 'Clear conversation',
    limparTitulo: 'Clear the conversation?',
    limparTexto: 'The history is deleted. Whatever was already applied stays as it is. This cannot be undone.',
    limparConfirmar: 'Clear',
    lendoHistorico: 'Loading the conversation…',
    historicoFalhou: 'Could not load the saved conversation. New prompts are saved.',
    erroAoGravarHistorico: 'Could not save the conversation with the AI.',
    erroAoLimpar: 'Could not clear the conversation.',

    vazioServico: 'Ask for a change or an error fix. The current files are included.',
    vazioServicoNovo: 'Describe the server. You review the files before creating the service.',
    vazioMock: 'Say what the mock should return. You review the code before saving.',
    exemplo: (texto: string) => `e.g., ${texto}`,
    exemploMock: 'return 404 when the id does not exist',
    exemploServico: 'keep the products in memory and return 422 when the name is missing',

    campo: 'Prompt for the AI',
    enviar: 'Send',
    enviarDica: 'Enter sends; Shift+Enter adds a line break.',
    faltaAlvo: 'Select at least one request under Context.',
    procurandoAlvo: "Looking for the route's request…",

    contexto: 'Context',
    alvos: (n: number) => plural(n, 'target', 'targets'),
    semAlvos: 'no targets',
    arquivosAtuais: 'current files',
    esteMock: 'this mock',
    corposDosExemplos: 'example bodies',
    ultimasRespostas: 'last responses',
    corposDasRequisicoes: 'request bodies',
    console: 'console',

    situacoes: {
      aplicada: 'applied',
      descartada: 'discarded',
      naoAplicada: 'not applied',
    },
    cancelada: 'You canceled this prompt.',
    mudancas: {
      new: 'new',
      changed: 'changed',
      removed: 'deleted',
    },
    oQueMudou: 'Changes',
    semMudancas: 'No changes.',
    soResumo: 'Only the summary was kept. To apply it, ask again.',

    criarMock: 'Create mock',
    atualizarMock: 'Update mock',
    estadoEntra: (chaves: string) => `Also adds to the initial state: ${chaves}.`,
    recebeOCodigo: (nome: string) => `The mock “${nome}”, already on this route, gets this code.`,
    convertendo: "When updated, this mock's fixed response gives way to the code.",

    novoServico: 'New service with AI',
    voltarAosCartoes: 'Back',
  },
}
