import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'

/** "1 passo antes", "3 passos antes": o preparo que roda antes desta requisição. */
const passosAntes = (n: number) => (n === 1 ? '1 passo antes' : `${n} passos antes`)

/**
 * Fluxos (o diálogo, a lista da barra lateral, o relato e o botão "executar até
 * aqui") e mocks (o diálogo, a lista e a aba do servidor nas configurações).
 */
export const fluxos = {
  dialogo: {
    tituloNovo: 'Novo fluxo',
    tituloEditar: 'Editar fluxo',
    descricao: 'Executa requisições em ordem. Cada uma pode usar valores capturados das anteriores.',
    placeholderNome: 'ex.: entrar e criar um pedido',
    placeholderDescricao: 'o que este fluxo testa',
    abaPassos: 'Passos',
    abaResultado: 'Resultado',
    executandoPassos: 'Executando os passos…',
    executando: 'Executando',
    salvarEExecutar: 'Salvar e executar',
    erroAoSalvar: 'Não foi possível salvar o fluxo.',
    erroAoExecutar: 'Não foi possível executar o fluxo.',
  },

  lista: {
    novoFluxo: 'Novo fluxo',
    vazia: 'Nenhum fluxo ainda. Um fluxo executa requisições em ordem e passa valores de uma para a outra.',
    remover: (nome: string) => `Excluir ${nome}`,
    passos: (n: number) => (n === 1 ? '1 passo' : `${n} passos`),
    excluirTitulo: (nome: string) => `Excluir o fluxo “${nome}”?`,
    excluirDescricao: 'Não dá para desfazer.',
    erroAoRemover: 'Não foi possível excluir o fluxo.',
  },

  relato: {
    passosExecutados: (executados: number, total: number) =>
      `${executados} de ${total} ${total === 1 ? 'passo executado' : 'passos executados'}`,
    variaveisDoFluxo: 'Variáveis ao fim do fluxo',
    puladoPeloScript: 'pulado pelo script',
    naoExecutado: 'não executado',
    corpoBinario: (tamanho: string) => `Corpo binário, ${tamanho}.`,
    vazio: '(vazio)',
  },

  passos: {
    colecaoSemRequisicoes: 'Esta coleção ainda não tem requisições.',
    nenhumPasso: 'Adicione as requisições na ordem em que devem ser executadas.',
    escolhaARequisicao: 'Escolha a requisição',
    requisicaoRemovida: 'requisição excluída',
    apelido: 'Apelido',
    dicaApelido: 'Nome do passo no resultado. Vazio, usa o da requisição.',
    subir: (n: number) => `Subir o passo ${n}`,
    descer: (n: number) => `Descer o passo ${n}`,
    remover: (n: number) => `Remover o passo ${n}`,
    // O interruptor do passo: desligado, o fluxo passa por cima dele.
    ativo: 'Ativo',
    seguirMesmoSeFalhar: 'Seguir mesmo se falhar',
    esperarAntes: 'Esperar antes',
    novoPasso: 'Adicionar passo',
  },

  capturas: {
    // O exemplo de nome de variável: `{{token}}` é o caso mais comum, e Token
    // fica como está nas três línguas.
    placeholderVariavel: 'ex.: token',
    nomeDaVariavel: 'Nome da variável capturada',
    // Entre o `{{nome}}` e a origem: "{{token}} de Corpo".
    de: 'de',
    origens: {
      body: 'Corpo',
      header: 'Header',
      cookie: 'Cookie',
      status: 'Status',
    },
    // Exemplo do que escrever no caminho, por origem. O status não tem caminho.
    exemplosDeCaminho: {
      body: 'ex.: dados.token',
      header: 'ex.: Location',
      cookie: 'ex.: sessao',
    },
    caminhoACapturar: 'Caminho ou nome a capturar',
    placeholderParametro: 'parâmetro',
    dicaParametro: 'Guarda só este parâmetro da URL capturada',
    parametroDaUrl: 'Parâmetro a tirar da URL capturada',
    remover: 'Remover captura',
    capturarDaResposta: 'Capturar da resposta',
  },

  ateAqui: {
    executarFluxo: 'Executar fluxo',
    executarAteAqui: 'Executar até aqui',
    porQualFluxo: 'Por qual fluxo?',
    emVariosFluxos: (n: number) => `Escolha entre os ${n} fluxos desta requisição`,
    resumoFluxoInteiro: (antes: number) => `${passosAntes(antes)} · fluxo inteiro`,
    resumoAteAqui: (antes: number) => `${passosAntes(antes)} · para nesta requisição`,
    dicaFluxoInteiro: (fluxo: string, antes: number) =>
      `Executa “${fluxo}” inteiro (${passosAntes(antes)}), com o que está na tela`,
    dicaAteAqui: (fluxo: string, antes: number) =>
      `Executa “${fluxo}” até aqui (${passosAntes(antes)}), com o que está na tela`,
  },

  mock: {
    naoSalvo: 'não salvo',
    salvarDica: 'Salvar (Ctrl+S)',
    placeholderNome: 'ex.: pedido encontrado',
    caminho: 'Caminho',
    placeholderCaminho: '/pedidos/{{id}}',
    ajudaCaminho: (segmento: ReactNode) => marcar('Só o caminho, sem host. ', segmento, ' aceita qualquer valor.'),
    statusAtual: 'Atual',
    // Os grupos da lista de status, pela classe do código.
    classesDeStatus: {
      '2xx': '2xx — sucesso',
      '3xx': '3xx — redirecionamento',
      '4xx': '4xx — erro do cliente',
      '5xx': '5xx — erro do servidor',
    },
    atraso: 'Atraso (ms)',
    // O rótulo do interruptor mostra o estado atual, e muda com ele.
    servir: 'Ligado',
    desligado: 'Desligado',
    headersDaResposta: 'Headers da resposta',
    semHeaders: 'Nenhum header além do Content-Type.',
    corpo: 'Body',
    placeholderCorpo: '{\n  "campo": "valor"\n}',
    salvarETestar: 'Salvar e abrir requisição',
    dicaSalvarETestar: 'Liga o servidor mock, se preciso',
    erroAoSalvar: 'Não foi possível salvar o mock.',

    // O mock com código: o tipo, o editor e o que a geração com IA oferece daqui.
    tipo: 'Tipo',
    tipos: {
      fixa: 'Resposta fixa',
      codigo: 'Código',
    },
    tipoCodigoDica: 'A função handle monta a resposta a cada requisição, sem acesso à rede nem a arquivos.',
    codigo: 'Código do mock',
    // O navegador não manda header num EventSource nem num new WebSocket.
    avisoDeRota: (header: ReactNode) =>
      marcar(
        'Outro mock desta rota responde antes, e navegadores não enviam ',
        header,
        ' em EventSource nem em WebSocket. Desligue o outro ou mude o caminho deste.',
      ),
    codigoGrande: 'O código passa de 64 KB.',
    reiniciaEstado: 'Salvar volta o estado dos mocks com código ao inicial.',
    naoConfiavel: 'Coleção criada por um agente. Os mocks com código só respondem depois que você confiar nela.',
    gerarComIA: 'Gerar com IA',
    refinarComIA: 'Ajustar com IA',
    dicaGerarComIA: 'Abre a aba IA',
    versaoSalva: 'A IA lê a versão salva. Salve antes para incluir as suas mudanças.',
    nomeRepetido: 'Já existe outro mock com esse nome nesta coleção.',
  },

  // Campos visíveis ao código do mock (`<code>` sem tradução).
  manipulador: {
    titulo: 'Referência do código',
    method: 'o método, em maiúsculas',
    path: 'o caminho, sem a query',
    params: (exemplo: ReactNode) => marcar('os segmentos variáveis do caminho do mock, como ', exemplo),
    query: 'a query; um nome repetido vira lista',
    headers: 'os headers, com o nome em minúsculas; host entra, cookie não',
    body: 'o corpo já lido: JSON, formulário ou null',
    rawBody: 'o corpo em texto, até 1 MB',
    state: 'o estado, dividido pelos mocks com código da coleção; o que você guarda fica para a próxima requisição',
    fake: (exemplo: ReactNode) => marcar('as variáveis dinâmicas do Postman, sem o $, como ', exemplo),
    uuid: 'um UUID novo',
    log: 'escreve nos logs do teste',
    retorno: 'a resposta: um objeto em body sai como JSON, um texto sai como está e delayMs atrasa o envio',
    naoExiste:
      'Existem Math, Date, JSON e RegExp. Não existem require, import, fetch, process, pm, as variáveis da coleção, atob, btoa, URL, URLSearchParams, TextEncoder, TextDecoder, structuredClone, crypto nem queueMicrotask. Para um UUID, use ctx.uuid(); para copiar um objeto, JSON.parse(JSON.stringify(x)).',
    erros: 'Um erro lançado vira 500; passar de 1 segundo vira 504.',

    // Seção de respostas em fluxo (SSE) e WebSocket (não usar "fluxo" sozinho).
    fluxo: {
      titulo: 'Respostas em fluxo (SSE) e WebSocket',
      formas: 'O que handle devolve decide a forma da resposta:',
      formaObjeto: 'resposta HTTP comum',
      formaSse:
        'resposta 200 text/event-stream que fica aberta; fn(stream) roda na hora. Serve para qualquer método, inclusive POST',
      formaWebsocket:
        'aceita o WebSocket; fn(ws) roda na hora. Se a requisição não for um aperto de mão de WebSocket, o cliente recebe 426',
      antesDoAwait:
        "Devolva ctx.sse(...) ou ctx.websocket(...) antes do primeiro await do handle; se precisar esperar, espere dentro de fn. Para saber o que o cliente quer, olhe req.headers.upgrade === 'websocket', req.headers.accept (text/event-stream) e req.headers['last-event-id']. O mock de WebSocket usa o método GET.",
      navegadores:
        'Navegadores não enviam o header X-Resqui-Mock em EventSource nem em WebSocket: quem responde é o primeiro mock ligado da rota. Se não for este, desligue o outro ou mude o caminho.',
      stream: 'stream (SSE)',
      streamSend:
        'envia um evento, ou só um texto. Em data, o que não é texto vai como JSON, e texto com quebras sai em várias linhas data:. event e id não aceitam quebra de linha; retry é um inteiro de 100 a 3600000 (ms). Devolve false se a conexão já fechou',
      streamComment: 'envia uma linha de comentário; o servidor já envia uma vazia a cada 15 s de silêncio',
      streamClose:
        'termina a resposta. O EventSource do navegador reconecta sozinho, com Last-Event-ID; para ele parar, responda { status: 204 } à reconexão',
      // `onClose` fica vinculado ao código registrado; ao trocar/reiniciar o mock, não é chamado.
      streamOnClose:
        'fn() quando a conexão acaba, por qualquer lado, menos quando um mock com código da coleção muda, o estado volta ao inicial ou o mock reinicia',
      streamCampos:
        "nesta ordem: o Last-Event-ID da requisição (ou ''), se está aberta, o identificador, o tipo ('sse') e um objeto livre, para marcar a conexão",
      ws: 'ws (WebSocket)',
      wsSend:
        'envia texto como texto, ArrayBuffer ou Uint8Array como binário e objeto ou lista como JSON, até 1 MB. Devolve false se já fechou',
      wsOnMessage: 'fn(mensagem): texto chega como string, binário como ArrayBuffer',
      wsClose:
        'fecha a conexão. code: 1000 (o padrão), 1001–1003, 1007–1014 ou, para os seus códigos, 3000–4999; reason: até 123 bytes',
      wsOnClose:
        'fn(code, reason). 1000 ou 1001: o cliente saiu; 1006: a conexão caiu; 1008: o cliente não lia; 1011: o seu código falhou. Quando um mock com código da coleção muda, o estado volta ao inicial ou o mock reinicia, o cliente recebe 1012 e o onClose não roda, porque o código que o registrou já foi trocado.',
      wsCampos:
        "nesta ordem: o subprotocolo aceito (o de { protocol }, se o cliente o ofereceu; senão, ''), se está aberta, o identificador, o tipo ('websocket') e um objeto livre",
      naoExistem:
        'ws.on, ws.addEventListener, ws.onmessage, ws.onclose, stream.write e stream.sleep não existem; o erro diz o que usar no lugar.',
      temporizadores: 'Temporizadores',
      temporizadoresTexto:
        'setTimeout, setInterval, clearTimeout e clearInterval funcionam como no navegador, em qualquer handle. Para esperar: await new Promise((r) => setTimeout(r, 300)). O mínimo é de 4 ms no setTimeout e de 10 ms no setInterval, e um intervalo atrasado não acumula disparos.',
      temporizadoresDono:
        'Num handle comum, o temporizador vale até a resposta; em ctx.sse ou ctx.websocket, até a conexão fechar. Para algo que muda depois da resposta, guarde o prazo em ctx.state e compare com Date.now() na requisição seguinte (exemplo 6).',
      broadcast: 'Broadcast',
      connections:
        'as conexões abertas (SSE e WebSocket) de todos os mocks com código da coleção, cada uma com type, data, send e close. É uma cópia: dá para fechar uma no meio do laço. Não as guarde em ctx.state, que só aceita JSON',
      limites: 'Limites',
      limitesTexto:
        'Cada callback tem 1 s, cada mensagem até 1 MB e cada coleção até 32 conexões. Um cliente que não lê é desconectado. Quando o código muda ou o mock reinicia, as conexões fecham. Qualquer página aberta no navegador consegue conectar num mock de WebSocket, como já consegue chamar os mocks HTTP.',
      exemplos: 'Exemplos',
      // Código de verdade, com os comentários e os textos no idioma da tela.
      exemplo1: `// 1. Contador SSE: um evento por segundo; para no décimo e não recomeça.
function handle(req, ctx) {
  if (req.headers['last-event-id'] === '10') return { status: 204 }; // o EventSource para de reconectar
  return ctx.sse((stream) => {
    let n = Number(stream.lastEventId || 0);
    const t = setInterval(() => {
      n++;
      stream.send({ event: 'tick', id: String(n), data: { n } });
      if (n >= 10) { clearInterval(t); stream.close(); }
    }, 1000);
  });
}`,
      exemplo2: `// 2. Progresso, esperando dentro da resposta em fluxo.
function handle(req, ctx) {
  return ctx.sse(async (stream) => {
    for (let p = 0; p <= 100 && stream.open; p += 25) {
      stream.send({ event: 'progresso', data: { p } });
      await new Promise((r) => setTimeout(r, 500));
    }
    stream.close();
  });
}`,
      exemplo3: `// 3. Eco de WebSocket; o mesmo caminho responde JSON a um GET comum.
function handle(req, ctx) {
  if (req.headers.upgrade !== 'websocket') return { body: { info: 'conecte por WebSocket' } };
  return ctx.websocket((ws) => {
    ws.send('conectado');
    ws.onMessage((msg) => ws.send(msg)); // texto volta como texto, ArrayBuffer como binário
  });
}`,
      exemplo4: `// 4. Chat com salas (caminho do mock: /salas/{{sala}}).
function handle(req, ctx) {
  const sala = req.params.sala;
  const daSala = () => ctx.connections().filter((c) => c.type === 'websocket' && c.data.sala === sala);
  return ctx.websocket((ws) => {
    ws.data.sala = sala;
    ws.data.nome = req.query.nome || 'anônimo';
    for (const c of daSala()) c.send({ tipo: 'entrou', nome: ws.data.nome });
    ws.onMessage((texto) => {
      if (texto === '/sair') return ws.close(4000, 'até logo');
      for (const c of daSala()) c.send({ tipo: 'msg', de: ws.data.nome, texto });
    });
    ws.onClose(() => { for (const c of daSala()) c.send({ tipo: 'saiu', nome: ws.data.nome }); });
  }, { protocol: 'chat.v1' });
}`,
      exemplo5: `// 5. Um POST comum que avisa quem ouve o SSE de outro mock da coleção (GET /notificacoes abre ctx.sse).
function handle(req, ctx) {
  for (const c of ctx.connections()) {
    if (c.type === 'sse') c.send({ event: 'notificacao', data: req.body });
  }
  return { status: 202, body: { ok: true } };
}`,
      exemplo6: `// 6. Processamento demorado: o estado guarda o prazo; nenhum temporizador sobrevive à resposta.
// O mesmo código em dois mocks: POST /jobs e GET /jobs/{{id}}.
async function handle(req, ctx) {
  if (!ctx.state.jobs) ctx.state.jobs = {};
  if (req.method === 'POST') {
    const id = ctx.uuid();
    ctx.state.jobs[id] = { prontoEm: Date.now() + 5000 };
    await new Promise((r) => setTimeout(r, 300)); // latência simulada
    return { status: 202, body: { id } };
  }
  const job = ctx.state.jobs[req.params.id];
  if (!job) return { status: 404 };
  return { body: { id: req.params.id, status: Date.now() >= job.prontoEm ? 'pronto' : 'processando' } };
}`,
    },
  },

  // O "Testar" de um mock com código: roda o código uma vez, à parte.
  testeDeMock: {
    titulo: 'Testar',
    dica: 'Roda o código uma vez, sem afetar o mock no ar.',
    caminho: 'Caminho',
    query: 'Query',
    queryPlaceholder: 'pagina=2',
    headers: 'Headers, um por linha',
    headersPlaceholder: 'Accept: application/json',
    corpo: 'Corpo',
    corpoGrande: 'O corpo passa de 1 MB.',
    testar: 'Testar',
    testando: 'Testando…',
    resultado: 'Resultado',
    semCorpo: 'Sem corpo.',
    corpoCortado: 'Corpo cortado para a tela.',
    atraso: (ms: number) => `Atraso de ${ms} ms`,
    duracao: (duracao: string) => `Rodou em ${duracao}`,
    logs: 'Logs',
    estadoDepois: 'Estado depois do teste',
    estadoIlegivel: 'O mock respondeu, mas não foi possível ler o estado',
    erros: {
      syntax: 'Erro de sintaxe',
      runtime: 'Erro ao rodar',
      timeout: 'Tempo esgotado',
      'invalid-response': 'Resposta inválida',
      memory: 'Memória esgotada',
      unavailable: 'O código não rodou',
    },
    erroDesconhecido: 'Erro',
    naPosicao: (linha: number, coluna: number) => `linha ${linha}, coluna ${coluna}`,
    naLinha: (linha: number) => `linha ${linha}`,
    erroAoTestar: 'Não foi possível testar o mock.',

    // O teste de um mock que abre uma resposta em fluxo (SSE) ou aceita um
    // WebSocket: o mesmo pedido, com os headers do tipo, num relógio simulado.
    pedirComo: 'Testar como',
    comos: {
      http: 'HTTP',
      sse: 'SSE',
      websocket: 'WebSocket',
    },
    oQueOClienteManda: 'Mensagens do cliente',
    oQueOClienteMandaDica: (exemplo: ReactNode) =>
      marcar('Uma por linha, a cada 500 ms. Para marcar o instante, use ', exemplo, '.'),
    exemploDeInstante: '@<ms> texto',
    mensagensPlaceholder: 'oi\n@2000 {"tipo":"ping"}',
    fecharNoFim: 'Fechar a conexão no fim',
    simularPor: 'Tempo simulado',
    segundos: (n: number) => `${n} s`,
    muitasMensagens: (max: number) => `O teste aceita até ${max} mensagens do cliente.`,
    foraDoTempo: (n: number) =>
      n === 1
        ? '1 mensagem passa do tempo simulado e fica de fora.'
        : `${n} mensagens passam do tempo simulado e ficam de fora.`,
    resumoSse: (n: number, fim: string) => `SSE · ${n === 1 ? '1 evento' : `${n} eventos`} · ${fim}`,
    resumoWebsocket: (n: number, fim: string) => `WebSocket · ${n === 1 ? '1 mensagem' : `${n} mensagens`} · ${fim}`,
    fins: {
      closed: 'o mock fechou',
      idle: 'nada pendente',
      horizon: 'fim do tempo simulado',
      limit: 'cortado no limite do teste',
    },
    // O servidor diz só que a sessão fechou; quem fechou sai do que o teste
    // mandou (quemFechou). Sem saber, a frase não acusa ninguém.
    fimPeloCliente: 'o cliente fechou',
    fimDaSessao: 'a sessão fechou',
    // Um handle comum que ficou esperando (um temporizador além do tempo
    // simulado, uma promessa que nunca resolve): sem resposta nem erro.
    semRespostaNoTempo: (duracao: string) => `O mock não respondeu em ${duracao}. Aumente o “Tempo simulado”.`,
    semResposta: (fim: string) => `O mock não respondeu · ${fim}`,
    tempoSimulado: (duracao: string) => `${duracao} de tempo simulado`,
    legendaSimulado: 'O teste não espera o tempo de verdade. No código, Date.now() dá a hora real.',
    rodouEmProcesso: 'Rodou num processo à parte',
  },

  listaDeMocks: {
    comCodigoDica: 'Mock com código',
    novoMock: 'Novo mock',
    vazia: 'Nenhum mock ainda. Um mock responde no lugar da API de verdade.',
    servir: (nome: string) => `Ligar ${nome}`,
    pararDeServir: (nome: string) => `Desligar ${nome}`,
    remover: (nome: string) => `Excluir ${nome}`,
    excluirTitulo: (nome: string) => `Excluir o mock “${nome}”?`,
    excluirDescricao: 'A conversa com a IA dele também será excluída. Não dá para desfazer.',
  },

  servidorMock: {
    abraUmaColecao: 'Abra uma coleção para configurar o servidor mock dela.',
    explicacao: 'Responde com os mocks desta coleção no lugar da API de verdade.',
    titulo: 'Servidor mock',
    // Só com o servidor ligado e fora do ar.
    desligado: 'Fora do ar. A porta pode estar em uso por outro programa.',
    porta: 'Porta',
    rotasServidas: 'Rotas',
    nenhumaRota: 'Nenhuma rota. Crie ou ligue um mock na barra lateral.',
    ajudaRotas: (header: ReactNode) =>
      marcar('Quando a rota tem mais de um mock, o header ', header, ' com o nome do mock escolhe quem responde.'),

    proxyFallback: {
      titulo: 'Proxy fallback',
      dica: 'Quando nenhuma rota ou serviço casa, encaminha a chamada para o servidor real.',
      url: 'URL base do upstream',
      placeholder: 'https://api.exemplo.com',
      erroUrl: 'Informe uma URL válida começando com http:// ou https://.',
    },

    inspetor: {
      aba: 'Tráfego',
      titulo: 'Inspetor ao vivo',
      dica: 'Acompanhe as chamadas recebidas pelo servidor mock em tempo real.',
      buscar: 'Filtrar método, caminho ou status…',
      todos: 'Todos',
      limpar: 'Limpar',
      vazio: 'Nenhuma requisição registrada ainda.',
      semResultados: 'Nenhuma requisição corresponde ao filtro.',
      criarMock: 'Criar mock',
      abrirRequisicao: 'Abrir como requisição',
      requisicao: 'Requisição',
      resposta: 'Resposta',
      headers: 'Headers',
      corpo: 'Body',
      semCorpo: 'Sem corpo.',
      truncado: 'Corpo truncado no inspetor (64 KB).',
      resultados: {
        mock: 'Mock',
        code: 'Código',
        service: 'Serviço',
        proxied: 'Proxy',
        not_found: '404',
        error: 'Erro',
      },
      erroLimpar: 'Não foi possível limpar o inspetor.',
    },

    // O estado dos mocks com código: o inicial (gravado) e o atual (em memória).
    estadoDosMocks: 'Estado dos mocks com código',
    estadoInicial: 'Estado inicial',
    estadoInicialDica: 'O valor de ctx.state quando o servidor mock liga. Um objeto JSON.',
    salvarEstado: 'Salvar',
    estadoSalvo: 'Estado inicial salvo. O estado atual voltou a ele.',
    estadoInvalido: (detalhe: string) => `Não é um JSON válido: ${detalhe}`,
    estadoInvalidoSemDetalhe: 'Não é um JSON válido.',
    estadoNaoObjeto: 'O estado inicial tem de ser um objeto JSON, entre chaves.',
    estadoGrande: 'O estado inicial passa de 1 MB.',
    erroAoSalvarEstado: 'Não foi possível salvar o estado inicial.',
    estadoAtual: 'Estado atual',
    estadoAtualDica: 'O que os mocks com código guardaram. Some ao desligar o servidor mock.',
    estadoDesligado: 'Servidor mock desligado: vale o estado inicial.',
    estadoNoAr: (tamanho: string) => `${tamanho} guardados.`,
    estadoCortado: 'Só o começo do estado aparece aqui.',
    estadoNaoLido: 'Carregando o estado…',
    isolamento: {
      // O nome quando o servidor não disse qual motor: entra no lugar de "Docker".
      motorDesconhecido: 'motor de contêiner',
      motivos: {
        'no-engine': (_motor: string, _detalhe: string) => 'o Docker e o Podman não foram encontrados neste computador',
        'engine-down': (motor: string, _detalhe: string) => `o ${motor} não está rodando`,
        permission: (motor: string, _detalhe: string) => `o seu usuário não tem permissão para usar o ${motor}`,
        remote: (motor: string, detalhe: string) =>
          detalhe ? `o ${motor} aponta para outro computador (${detalhe})` : `o ${motor} aponta para outro computador`,
        os: (_motor: string, _detalhe: string) => 'o Docker está no modo de contêineres Windows',
        arch: (motor: string, detalhe: string) =>
          `o ${motor} roda em ${detalhe || '?'}, e o Resqui só aceita amd64 e arm64`,
        artifact: (_motor: string, _detalhe: string) => 'este Resqui foi compilado sem o suporte a contêiner (use make build)',
        // O motor é o sujeito: com o nome genérico, "o contêiner do motor de
        // contêiner" se repetiria.
        'isolation-check': (motor: string, detalhe: string) =>
          `o ${motor} não isolou o contêiner como deveria${detalhe ? ` (${detalhe})` : ''}`,
        'engine-slow': (motor: string, _detalhe: string) => `o ${motor} não respondeu a tempo`,
        'engine-error': (motor: string, detalhe: string) =>
          detalhe ? `o ${motor} recusou o contêiner (${detalhe})` : `o ${motor} recusou o contêiner`,
      },
      // Um motivo que esta tela ainda não conhece (um servidor mais novo).
      motivoDesconhecido: (motor: string) => `o ${motor} não pôde ser usado`,
    },
    zerar: 'Voltar ao inicial',
    estadoZerado: 'O estado voltou ao inicial.',
    erroNoEstado: 'Não foi possível carregar o estado dos mocks.',
    erroAoVoltarAoInicial: 'Não foi possível voltar ao estado inicial.',
    reinicia: 'Salvar o estado inicial, ou salvar ou excluir um mock com código, volta o estado atual ao inicial.',
  },
}
