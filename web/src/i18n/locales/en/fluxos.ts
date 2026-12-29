import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'
import type { fluxos as base } from '../pt-BR/fluxos.ts'

const passosAntes = (n: number) => (n === 1 ? '1 step before' : `${n} steps before`)

/** Fluxos e mocks, em inglês americano. A forma vem do pt-BR. */
export const fluxos: typeof base = {
  dialogo: {
    tituloNovo: 'New flow',
    tituloEditar: 'Edit flow',
    descricao: 'Runs requests in order. Each one can use values captured from the previous ones.',
    placeholderNome: 'e.g., log in and create an order',
    placeholderDescricao: 'what this flow tests',
    abaPassos: 'Steps',
    abaResultado: 'Result',
    executandoPassos: 'Running the steps…',
    executando: 'Running',
    salvarEExecutar: 'Save and run',
    erroAoSalvar: 'Could not save the flow.',
    erroAoExecutar: 'Could not run the flow.',
  },

  lista: {
    novoFluxo: 'New flow',
    vazia: 'No flows yet. A flow runs requests in order and passes values from one to the next.',
    remover: (nome: string) => `Delete ${nome}`,
    passos: (n: number) => (n === 1 ? '1 step' : `${n} steps`),
    excluirTitulo: (nome: string) => `Delete the flow “${nome}”?`,
    excluirDescricao: 'This cannot be undone.',
    erroAoRemover: 'Could not delete the flow.',
  },

  relato: {
    passosExecutados: (executados: number, total: number) =>
      `${executados} of ${total} ${total === 1 ? 'step run' : 'steps run'}`,
    variaveisDoFluxo: 'Variables at the end of the flow',
    puladoPeloScript: 'skipped by the script',
    naoExecutado: 'not run',
    corpoBinario: (tamanho: string) => `Binary body, ${tamanho}.`,
    vazio: '(empty)',
  },

  passos: {
    colecaoSemRequisicoes: 'This collection has no requests yet.',
    nenhumPasso: 'Add the requests in the order they should run.',
    escolhaARequisicao: 'Choose the request',
    requisicaoRemovida: 'deleted request',
    apelido: 'Alias',
    dicaApelido: 'Step name in the result. If empty, the request name is used.',
    subir: (n: number) => `Move step ${n} up`,
    descer: (n: number) => `Move step ${n} down`,
    remover: (n: number) => `Remove step ${n}`,
    ativo: 'Enabled',
    seguirMesmoSeFalhar: 'Continue on failure',
    esperarAntes: 'Wait before',
    novoPasso: 'Add step',
  },

  capturas: {
    placeholderVariavel: 'e.g., token',
    nomeDaVariavel: 'Captured variable name',
    de: 'from',
    origens: {
      body: 'Body',
      header: 'Header',
      cookie: 'Cookie',
      status: 'Status',
    },
    exemplosDeCaminho: {
      body: 'e.g., data.token',
      header: 'e.g., Location',
      cookie: 'e.g., session',
    },
    caminhoACapturar: 'Path or name to capture',
    placeholderParametro: 'parameter',
    dicaParametro: 'Keeps only this parameter from the captured URL',
    parametroDaUrl: 'Parameter to take from the captured URL',
    remover: 'Remove capture',
    capturarDaResposta: 'Capture from response',
  },

  ateAqui: {
    executarFluxo: 'Run flow',
    executarAteAqui: 'Run up to here',
    porQualFluxo: 'Which flow?',
    emVariosFluxos: (n: number) => `Choose from the ${n} flows with this request`,
    resumoFluxoInteiro: (antes: number) => `${passosAntes(antes)} · whole flow`,
    resumoAteAqui: (antes: number) => `${passosAntes(antes)} · stops at this request`,
    dicaFluxoInteiro: (fluxo: string, antes: number) =>
      `Runs all of “${fluxo}” (${passosAntes(antes)}), with what is on screen`,
    dicaAteAqui: (fluxo: string, antes: number) =>
      `Runs “${fluxo}” up to here (${passosAntes(antes)}), with what is on screen`,
  },

  mock: {
    naoSalvo: 'unsaved',
    salvarDica: 'Save (Ctrl+S)',
    placeholderNome: 'e.g., order found',
    caminho: 'Path',
    placeholderCaminho: '/orders/{{id}}',
    ajudaCaminho: (segmento: ReactNode) => marcar('Path only, no host. ', segmento, ' accepts any value.'),
    statusAtual: 'Current',
    classesDeStatus: {
      '2xx': '2xx — success',
      '3xx': '3xx — redirection',
      '4xx': '4xx — client error',
      '5xx': '5xx — server error',
    },
    atraso: 'Delay (ms)',
    servir: 'On',
    desligado: 'Off',
    headersDaResposta: 'Response headers',
    semHeaders: 'No headers besides Content-Type.',
    corpo: 'Body',
    placeholderCorpo: '{\n  "field": "value"\n}',
    salvarETestar: 'Save and open request',
    dicaSalvarETestar: 'Turns on the mock server if needed',
    erroAoSalvar: 'Could not save the mock.',

    tipo: 'Type',
    tipos: {
      fixa: 'Fixed response',
      codigo: 'Code',
    },
    tipoCodigoDica: 'The handle function builds the response to each request, with no access to the network or files.',
    codigo: 'Mock code',
    avisoDeRota: (header: ReactNode) =>
      marcar(
        'Another mock on this route responds first, and browsers do not send ',
        header,
        ' with EventSource or WebSocket. Turn off the other one or change the path of this one.',
      ),
    codigoGrande: 'The code is larger than 64 KB.',
    reiniciaEstado: 'Saving resets the state of the code mocks to the initial one.',
    naoConfiavel: 'Collection created by an agent. Code mocks only respond after you trust it.',
    gerarComIA: 'Generate with AI',
    refinarComIA: 'Adjust with AI',
    dicaGerarComIA: 'Opens the AI tab',
    versaoSalva: 'The AI reads the saved version. Save first to include your changes.',
    nomeRepetido: 'Another mock in this collection already uses this name.',
  },

  manipulador: {
    titulo: 'Code reference',
    method: 'the method, in uppercase',
    path: 'the path, without the query',
    params: (exemplo: ReactNode) => marcar("the variable segments of the mock's path, like ", exemplo),
    query: 'the query; a repeated name becomes a list',
    headers: 'the headers, with lowercase names; host is included, cookie is not',
    body: 'the parsed body: JSON, form, or null',
    rawBody: 'the body as text, up to 1 MB',
    state: "the state, shared by the collection's code mocks; what you store stays for the next request",
    fake: (exemplo: ReactNode) => marcar("Postman's dynamic variables, without the $, like ", exemplo),
    uuid: 'a new UUID',
    log: 'writes to the test logs',
    retorno: 'the response: an object in body goes out as JSON, text goes out as is, and delayMs delays sending it',
    naoExiste:
      'Math, Date, JSON, and RegExp are available. There is no require, import, fetch, process, pm, collection variables, atob, btoa, URL, URLSearchParams, TextEncoder, TextDecoder, structuredClone, crypto, or queueMicrotask. For a UUID, use ctx.uuid(); to copy an object, JSON.parse(JSON.stringify(x)).',
    erros: 'A thrown error becomes a 500; going over 1 second becomes a 504.',

    fluxo: {
      titulo: 'Streamed responses (SSE) and WebSocket',
      formas: 'What handle returns decides the kind of response:',
      formaObjeto: 'a plain HTTP response',
      formaSse:
        'a 200 text/event-stream response that stays open; fn(stream) runs right away. It works for any method, including POST',
      formaWebsocket:
        'accepts the WebSocket; fn(ws) runs right away. If the request is not a WebSocket handshake, the client gets a 426',
      antesDoAwait:
        "Return ctx.sse(...) or ctx.websocket(...) before the first await in handle; if you need to wait, wait inside fn. To know what the client wants, look at req.headers.upgrade === 'websocket', req.headers.accept (text/event-stream), and req.headers['last-event-id']. A WebSocket mock uses the GET method.",
      navegadores:
        'Browsers do not send the X-Resqui-Mock header with EventSource or WebSocket: the first mock on the route that is turned on responds. If it is not this one, turn off the other or change the path.',
      stream: 'stream (SSE)',
      streamSend:
        'sends an event, or just text. In data, anything that is not text goes as JSON, and text with line breaks goes out in several data: lines. event and id do not accept line breaks; retry is an integer from 100 to 3600000 (ms). Returns false if the connection has already closed',
      streamComment: 'sends a comment line; the server already sends an empty one every 15 s of silence',
      streamClose:
        "ends the response. The browser's EventSource reconnects on its own, with Last-Event-ID; to make it stop, respond { status: 204 } when it reconnects",
      streamOnClose:
        'fn() when the connection ends, from either side, except when a code mock of the collection changes, the state is reset to the initial one, or the mock restarts',
      streamCampos:
        "in this order: the request's Last-Event-ID (or ''), whether it is open, the identifier, the type ('sse'), and a free-form object, to tag the connection",
      ws: 'ws (WebSocket)',
      wsSend:
        'sends text as text, ArrayBuffer or Uint8Array as binary, and an object or array as JSON, up to 1 MB. Returns false if it has already closed',
      wsOnMessage: 'fn(message): text arrives as a string, binary as an ArrayBuffer',
      wsClose:
        'closes the connection. code: 1000 (the default), 1001–1003, 1007–1014, or, for your own codes, 3000–4999; reason: up to 123 bytes',
      wsOnClose:
        'fn(code, reason). 1000 or 1001: the client left; 1006: the connection dropped; 1008: the client was not reading; 1011: your code failed. When a code mock of the collection changes, the state is reset to the initial one, or the mock restarts, the client gets 1012 and onClose does not run, because the code that registered it has already been replaced.',
      wsCampos:
        "in this order: the accepted subprotocol (the one in { protocol }, if the client offered it; otherwise, ''), whether it is open, the identifier, the type ('websocket'), and a free-form object",
      naoExistem:
        'ws.on, ws.addEventListener, ws.onmessage, ws.onclose, stream.write, and stream.sleep do not exist; the error says what to use instead.',
      temporizadores: 'Timers',
      temporizadoresTexto:
        'setTimeout, setInterval, clearTimeout, and clearInterval work as in the browser, in any handle. To wait: await new Promise((r) => setTimeout(r, 300)). The minimum is 4 ms for setTimeout and 10 ms for setInterval, and a late interval does not pile up runs.',
      temporizadoresDono:
        'In a plain handle, a timer lasts until the response; in ctx.sse or ctx.websocket, until the connection closes. For something that changes after the response, store the deadline in ctx.state and compare it with Date.now() on the next request (example 6).',
      broadcast: 'Broadcast',
      connections:
        "the open connections (SSE and WebSocket) of all the collection's code mocks, each with type, data, send, and close. It is a copy: you can close one in the middle of the loop. Do not keep them in ctx.state, which only accepts JSON",
      limites: 'Limits',
      limitesTexto:
        'Each callback has 1 s, each message up to 1 MB, and each collection up to 32 connections. A client that does not read is disconnected. When the code changes or the mock restarts, the connections close. Any page open in the browser can connect to a WebSocket mock, just as it can already call the HTTP mocks.',
      exemplos: 'Examples',
      exemplo1: `// 1. SSE counter: one event per second; stops at the tenth and does not start over.
function handle(req, ctx) {
  if (req.headers['last-event-id'] === '10') return { status: 204 }; // the EventSource stops reconnecting
  return ctx.sse((stream) => {
    let n = Number(stream.lastEventId || 0);
    const t = setInterval(() => {
      n++;
      stream.send({ event: 'tick', id: String(n), data: { n } });
      if (n >= 10) { clearInterval(t); stream.close(); }
    }, 1000);
  });
}`,
      exemplo2: `// 2. Progress, waiting inside the streamed response.
function handle(req, ctx) {
  return ctx.sse(async (stream) => {
    for (let p = 0; p <= 100 && stream.open; p += 25) {
      stream.send({ event: 'progress', data: { p } });
      await new Promise((r) => setTimeout(r, 500));
    }
    stream.close();
  });
}`,
      exemplo3: `// 3. WebSocket echo; the same path answers JSON to a plain GET.
function handle(req, ctx) {
  if (req.headers.upgrade !== 'websocket') return { body: { info: 'connect over WebSocket' } };
  return ctx.websocket((ws) => {
    ws.send('connected');
    ws.onMessage((msg) => ws.send(msg)); // text comes back as text, ArrayBuffer as binary
  });
}`,
      exemplo4: `// 4. Chat with rooms (mock path: /rooms/{{room}}).
function handle(req, ctx) {
  const room = req.params.room;
  const inRoom = () => ctx.connections().filter((c) => c.type === 'websocket' && c.data.room === room);
  return ctx.websocket((ws) => {
    ws.data.room = room;
    ws.data.name = req.query.name || 'anonymous';
    for (const c of inRoom()) c.send({ type: 'joined', name: ws.data.name });
    ws.onMessage((text) => {
      if (text === '/leave') return ws.close(4000, 'bye');
      for (const c of inRoom()) c.send({ type: 'msg', from: ws.data.name, text });
    });
    ws.onClose(() => { for (const c of inRoom()) c.send({ type: 'left', name: ws.data.name }); });
  }, { protocol: 'chat.v1' });
}`,
      exemplo5: `// 5. A plain POST that notifies whoever listens to another mock's SSE in the collection (GET /notifications opens ctx.sse).
function handle(req, ctx) {
  for (const c of ctx.connections()) {
    if (c.type === 'sse') c.send({ event: 'notification', data: req.body });
  }
  return { status: 202, body: { ok: true } };
}`,
      exemplo6: `// 6. Long-running job: the state keeps the deadline; no timer outlives the response.
// The same code in two mocks: POST /jobs and GET /jobs/{{id}}.
async function handle(req, ctx) {
  if (!ctx.state.jobs) ctx.state.jobs = {};
  if (req.method === 'POST') {
    const id = ctx.uuid();
    ctx.state.jobs[id] = { readyAt: Date.now() + 5000 };
    await new Promise((r) => setTimeout(r, 300)); // simulated latency
    return { status: 202, body: { id } };
  }
  const job = ctx.state.jobs[req.params.id];
  if (!job) return { status: 404 };
  return { body: { id: req.params.id, status: Date.now() >= job.readyAt ? 'ready' : 'processing' } };
}`,
    },
  },

  testeDeMock: {
    titulo: 'Test',
    dica: 'Runs the code once, without affecting the running mock.',
    caminho: 'Path',
    query: 'Query',
    queryPlaceholder: 'page=2',
    headers: 'Headers, one per line',
    headersPlaceholder: 'Accept: application/json',
    corpo: 'Body',
    corpoGrande: 'The body is larger than 1 MB.',
    testar: 'Test',
    testando: 'Testing…',
    resultado: 'Result',
    semCorpo: 'No body.',
    corpoCortado: 'Body truncated for display.',
    atraso: (ms: number) => `Delay of ${ms} ms`,
    duracao: (duracao: string) => `Ran in ${duracao}`,
    logs: 'Logs',
    estadoDepois: 'State after the test',
    estadoIlegivel: 'The mock responded, but its state could not be read',
    erros: {
      syntax: 'Syntax error',
      runtime: 'Runtime error',
      timeout: 'Timed out',
      'invalid-response': 'Invalid response',
      memory: 'Out of memory',
      unavailable: 'The code did not run',
    },
    erroDesconhecido: 'Error',
    naPosicao: (linha: number, coluna: number) => `line ${linha}, column ${coluna}`,
    naLinha: (linha: number) => `line ${linha}`,
    erroAoTestar: 'Could not test the mock.',

    pedirComo: 'Test as',
    comos: {
      http: 'HTTP',
      sse: 'SSE',
      websocket: 'WebSocket',
    },
    oQueOClienteManda: 'Client messages',
    oQueOClienteMandaDica: (exemplo: ReactNode) =>
      marcar('One per line, every 500 ms. To set the moment, use ', exemplo, '.'),
    exemploDeInstante: '@<ms> text',
    mensagensPlaceholder: 'hi\n@2000 {"type":"ping"}',
    fecharNoFim: 'Close the connection at the end',
    simularPor: 'Simulated time',
    segundos: (n: number) => `${n} s`,
    muitasMensagens: (max: number) => `The test takes up to ${max} client messages.`,
    foraDoTempo: (n: number) =>
      n === 1
        ? '1 message is past the simulated time and is left out.'
        : `${n} messages are past the simulated time and are left out.`,
    resumoSse: (n: number, fim: string) => `SSE · ${n === 1 ? '1 event' : `${n} events`} · ${fim}`,
    resumoWebsocket: (n: number, fim: string) => `WebSocket · ${n === 1 ? '1 message' : `${n} messages`} · ${fim}`,
    fins: {
      closed: 'the mock closed',
      idle: 'nothing pending',
      horizon: 'end of the simulated time',
      limit: 'cut at the test limit',
    },
    fimPeloCliente: 'the client closed',
    fimDaSessao: 'the session closed',
    semRespostaNoTempo: (duracao: string) => `The mock did not respond within ${duracao}. Increase “Simulated time”.`,
    semResposta: (fim: string) => `The mock did not respond · ${fim}`,
    tempoSimulado: (duracao: string) => `${duracao} of simulated time`,
    legendaSimulado: 'The test does not wait in real time. In the code, Date.now() gives the actual time.',
    rodouEmProcesso: 'Ran in a separate process',
  },

  listaDeMocks: {
    comCodigoDica: 'Code mock',
    novoMock: 'New mock',
    vazia: 'No mocks yet. A mock responds in place of the real API.',
    servir: (nome: string) => `Turn on ${nome}`,
    pararDeServir: (nome: string) => `Turn off ${nome}`,
    remover: (nome: string) => `Delete ${nome}`,
    excluirTitulo: (nome: string) => `Delete the mock “${nome}”?`,
    excluirDescricao: 'Its AI conversation will also be deleted. This cannot be undone.',
  },

  servidorMock: {
    abraUmaColecao: 'Open a collection to set up its mock server.',
    explicacao: "Responds with this collection's mocks in place of the real API.",
    titulo: 'Mock server',
    desligado: 'Not running. The port may be in use by another program.',
    porta: 'Port',
    rotasServidas: 'Routes',
    nenhumaRota: 'No routes. Create or turn on a mock in the sidebar.',
    ajudaRotas: (header: ReactNode) =>
      marcar('When a route has more than one mock, the ', header, ' header with the mock name chooses which one responds.'),

    proxyFallback: {
      titulo: 'Proxy fallback',
      dica: 'When no route or service matches, forwards the request to the real server.',
      url: 'Upstream base URL',
      placeholder: 'https://api.example.com',
      erroUrl: 'Enter a valid URL starting with http:// or https://.',
    },

    inspetor: {
      aba: 'Traffic',
      titulo: 'Live inspector',
      dica: 'Follow requests received by the mock server in real time.',
      buscar: 'Filter method, path, or status…',
      todos: 'All',
      limpar: 'Clear',
      vazio: 'No requests recorded yet.',
      semResultados: 'No requests match the filter.',
      criarMock: 'Create mock',
      abrirRequisicao: 'Open as request',
      requisicao: 'Request',
      resposta: 'Response',
      headers: 'Headers',
      corpo: 'Body',
      semCorpo: 'No body.',
      truncado: 'Body truncated in inspector (64 KB).',
      resultados: {
        mock: 'Mock',
        code: 'Code',
        service: 'Service',
        proxied: 'Proxy',
        not_found: '404',
        error: 'Error',
      },
      erroLimpar: 'Could not clear the inspector.',
    },

    estadoDosMocks: 'Code mock state',
    estadoInicial: 'Initial state',
    estadoInicialDica: 'The value of ctx.state when the mock server turns on. A JSON object.',
    salvarEstado: 'Save',
    estadoSalvo: 'Initial state saved. The current state was reset to it.',
    estadoInvalido: (detalhe: string) => `Not valid JSON: ${detalhe}`,
    estadoInvalidoSemDetalhe: 'Not valid JSON.',
    estadoNaoObjeto: 'The initial state must be a JSON object, in braces.',
    estadoGrande: 'The initial state is larger than 1 MB.',
    erroAoSalvarEstado: 'Could not save the initial state.',
    estadoAtual: 'Current state',
    estadoAtualDica: 'What the code mocks have stored. It is lost when the mock server is turned off.',
    estadoDesligado: 'Mock server off: the initial state applies.',
    estadoNoAr: (tamanho: string) => `${tamanho} stored.`,
    estadoCortado: 'Only the beginning of the state is shown here.',
    estadoNaoLido: 'Loading the state…',
    isolamento: {
      motorDesconhecido: 'the container engine',
      motivos: {
        'no-engine': (_motor: string, _detalhe: string) => 'neither Docker nor Podman was found on this computer',
        'engine-down': (motor: string, _detalhe: string) => `${motor} is not running`,
        permission: (motor: string, _detalhe: string) => `your user does not have permission to use ${motor}`,
        remote: (motor: string, detalhe: string) =>
          detalhe ? `${motor} points to another computer (${detalhe})` : `${motor} points to another computer`,
        os: (_motor: string, _detalhe: string) => 'Docker is in Windows containers mode',
        arch: (motor: string, detalhe: string) =>
          `${motor} runs on ${detalhe || '?'}, and Resqui only supports amd64 and arm64`,
        artifact: (_motor: string, _detalhe: string) =>
          'this Resqui was built without container support (use make build)',
        'isolation-check': (motor: string, detalhe: string) =>
          `${motor} did not isolate the container as it should${detalhe ? ` (${detalhe})` : ''}`,
        'engine-slow': (motor: string, _detalhe: string) => `${motor} did not respond in time`,
        'engine-error': (motor: string, detalhe: string) =>
          detalhe ? `${motor} refused the container (${detalhe})` : `${motor} refused the container`,
      },
      motivoDesconhecido: (motor: string) => `${motor} could not be used`,
    },
    zerar: 'Reset to initial',
    estadoZerado: 'The state was reset to the initial one.',
    erroNoEstado: 'Could not load the state of the mocks.',
    erroAoVoltarAoInicial: 'Could not reset to the initial state.',
    reinicia: 'Saving the initial state, or saving or deleting a code mock, resets the current state to the initial one.',
  },
}
