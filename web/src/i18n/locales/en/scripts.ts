import type { scripts as base } from '../pt-BR/scripts.ts'

export const scripts: typeof base = {
  editor: {
    fases: {
      preRequest: 'Pre-request',
      test: 'Post-response',
    },
    nomeDoCampo: {
      preRequest: 'Pre-request script',
      test: 'Post-response script',
    },
    rotuloDasFases: 'Script phase',
    comScript: '(has script)',
    mostrarTrechos: 'Show snippets',
    esconderTrechos: 'Hide snippets',
    trechos: 'Snippets',
    ajuda: {
      request: {
        preRequest: 'Runs before sending, after the collection and folder scripts.',
        test: 'Runs when the response arrives, after the collection and folder scripts.',
      },
      folder: {
        preRequest:
          'Runs before each request in this folder, after the collection and parent folder scripts.',
        test: 'Runs on each response to the requests in this folder, before the request script.',
      },
      collection: {
        preRequest: 'Runs before each request in the collection, before the folder and request scripts.',
        test: 'Runs on each response in the collection, before the folder and request scripts.',
      },
    },
    exemplo: {
      preRequest: "// E.g.: pm.environment.set('now', Date.now())",
      test: "// E.g.: pm.test('Status is 200', () => {\n//   pm.response.to.have.status(200)\n// })",
    },
  },

  painel: {
    rotulo: 'Snippets',
    rotuloDaBusca: 'Search snippets',
    buscar: 'Search snippets',
    nenhum: (busca: string) => `No snippets match “${busca}”.`,
  },

  autocompletar: {
    rotulo: 'pm members',
    anuncio: (total: number, membro: string, descricao: string) =>
      `${total === 1 ? '1 suggestion' : `${total} suggestions`}. ${membro}: ${descricao} Arrow keys move, Enter inserts, Esc closes.`,
  },

  categorias: {
    testes: 'Response tests',
    variaveis: 'Variables',
    requisicao: 'Request',
    fluxo: 'Execution',
    console: 'Console',
  },

  trechos: {
    status200: {
      titulo: 'Status is 200',
      descricao: 'Checks that the response came back with status 200.',
      teste: 'Status is 200',
    },
    statusSucesso: {
      titulo: 'Success status (2xx)',
      descricao: 'Checks that the status is in the 200–299 range.',
      teste: 'Response is successful',
    },
    statusUmDe: {
      titulo: 'Status is one of several',
      descricao: 'Checks that the status is one of the codes in the list.',
      teste: 'Status is one of the expected codes',
    },
    corpoContem: {
      titulo: 'Body contains a string',
      descricao: 'Checks that the response body contains a piece of text.',
      teste: 'Body contains the text',
    },
    corpoIgual: {
      titulo: 'Body equals a string',
      descricao: 'Checks that the response body is exactly the given text.',
      teste: 'Body is the expected one',
    },
    valorJson: {
      titulo: 'JSON field value',
      descricao: 'Reads the body as JSON and checks the value of a field.',
      teste: 'Field has the expected value',
    },
    campoJsonPresente: {
      titulo: 'JSON field present',
      descricao: 'Checks that the JSON body has the field at the given path.',
      teste: 'Body has the field',
    },
    headerPresente: {
      titulo: 'Header present',
      descricao: 'Checks that the response came with a header.',
      teste: 'Content-Type header is present',
    },
    headerValor: {
      titulo: 'Header with value',
      descricao: 'Checks the value of a response header.',
      teste: 'Response is JSON',
    },
    cookiePresente: {
      titulo: 'Cookie present',
      descricao: 'Checks that there is a cookie with the given name for the request URL.',
      teste: 'Session cookie exists',
    },
    tempoAbaixo: {
      titulo: 'Response in less than 200 ms',
      descricao: 'Checks that the response arrived in less than 200 ms.',
      teste: 'Response arrived in less than 200 ms',
    },
    guardarDaResposta: {
      titulo: 'Save a value from the response',
      descricao: 'Saves a field from the JSON body, such as a token, in an environment variable.',
    },
    definirAmbiente: {
      titulo: 'Set an environment variable',
      descricao: 'Sets a variable in the selected environment.',
    },
    definirColecao: {
      titulo: 'Set a collection variable',
      descricao: 'Sets a variable in the collection.',
    },
    definirGlobal: {
      titulo: 'Set a global variable',
      descricao: 'Sets a variable that applies to every collection.',
    },
    definirLocal: {
      titulo: 'Set a local variable',
      descricao: 'Sets a variable that only lasts for this run.',
    },
    lerVariavel: {
      titulo: 'Get a variable',
      descricao: 'Reads a variable from any scope, with the same precedence as {{name}}.',
    },
    lerAmbiente: {
      titulo: 'Get an environment variable',
      descricao: 'Reads a variable from the selected environment only.',
    },
    substituirVariaveis: {
      titulo: 'Resolve {{variables}} in a string',
      descricao: 'Replaces the {{names}} in a string with their values. In scripts, this is not automatic.',
    },
    limparAmbiente: {
      titulo: 'Remove an environment variable',
      descricao: 'Removes a variable from the selected environment.',
    },
    limparColecao: {
      titulo: 'Remove a collection variable',
      descricao: 'Removes a variable from the collection.',
    },
    limparGlobal: {
      titulo: 'Remove a global variable',
      descricao: 'Removes a global variable.',
    },
    headerNaRequisicao: {
      titulo: 'Add a header',
      descricao: 'Adds a header to the request, or replaces the one with the same name.',
    },
    queryNaRequisicao: {
      titulo: 'Add a query parameter',
      descricao: 'Adds a parameter to the request URL.',
    },
    enviarGet: {
      titulo: 'Send another request',
      descricao: 'Sends another request from the script. Use replaceIn for the {{variables}}.',
    },
    enviarPost: {
      titulo: 'Send a POST with JSON',
      descricao: 'Sends a POST with a JSON body and saves a field from the response.',
    },
    proximaRequisicao: {
      titulo: 'Set the next request',
      descricao:
        'In a collection run, jumps to the request with this name or id. Outside one, it does nothing.',
    },
    encerrarIteracao: {
      titulo: 'End the iteration',
      descricao: 'In a collection run, ends the iteration after this request.',
    },
    pularRequisicao: {
      titulo: 'Skip the request',
      descricao: 'Stops the script and does not send the request. The tests do not run either.',
    },
    log: {
      titulo: 'Write to the console',
      descricao: 'Writes a line to the run console.',
    },
    logResposta: {
      titulo: 'Show the body in the console',
      descricao: 'Writes the response body to the console.',
    },
  },

  codigo: {
    dados: 'data',
    campo: 'field',
    erro: 'error',
    resposta: 'response',
    nome: 'name',
    valor: 'value',
    textoProcurado: 'text_to_find',
    textoEsperado: 'expected_text',
    sessao: 'session',
    recurso: 'resource',
    pagina: 'page',
    usuario: 'username',
    senha: 'password',
    nomeDaRequisicao: 'Request name',
    mensagem: 'message',
  },

  parametros: {
    nome: 'name',
    valor: 'value',
    texto: 'text',
    chave: 'key',
    codigo: 'code',
    esperado: 'expected',
    caminho: 'path',
    requisicao: 'request',
    nomes: 'names',
    cru: 'raw',
    corpo: 'body',
    nomeOuId: 'nameOrId',
    dados: 'data',
    valores: 'values',
  },

  membros: {
    pm: {
      info: 'Run data: phase, iteration, request.',
      request: 'The request. Before sending, whatever you change here is what goes out.',
      test: 'Registers a test, which fails if the function throws an error.',
      expect: 'Test assertion: pm.expect(x).to.eql(y).',
      variables:
        'Variables from every scope, with the same precedence as {{name}}. What you set only lasts for this run.',
      environment: 'Variables of the selected environment.',
      collectionVariables: 'Collection variables.',
      globals: 'Global variables.',
      iterationData: 'The data file row for this iteration.',
      sendRequest: 'Sends another request. Without a callback, returns a Promise.',
      cookies: 'The cookies in the jar that apply to the request URL.',
      execution: 'Run control: next request, skip this one.',
      visualizer: 'Stores a template to visualize the response.',
      response: 'The response. Only exists in post-response scripts.',
    },
    pmTest: {
      skip: 'Registers the test as skipped.',
    },
    pmInfo: {
      eventName: '"prerequest" or "test".',
      iteration: 'The iteration of the run, starting at 0.',
      iterationCount: 'How many iterations the run has.',
      requestName: 'The name of the request.',
      requestId: 'The id of the request.',
    },
    pmRequest: {
      url: 'The URL. Assigning a string replaces the URL that is sent.',
      method: 'The method, in uppercase.',
      headers: 'The request headers.',
      body: 'The request body.',
      auth: 'The request authentication.',
      addHeader: 'Adds a header: { key, value } or "Name: value".',
      upsertHeader: 'Replaces the header with the same name or adds a new one.',
      removeHeader: 'Removes a header.',
      addQueryParams: 'Adds query parameters.',
      removeQueryParams: 'Removes query parameters.',
      to: 'Assertions on the request: pm.request.to.have.header(...).',
    },
    pmRequestUrl: {
      toString: 'The whole URL, with the path variables replaced.',
      getHost: 'The host.',
      getPath: 'The path.',
      getQueryString: 'The query, without the "?".',
      getPathWithQuery: 'Path and query.',
      addQueryParams: 'Adds query parameters.',
      removeQueryParams: 'Removes query parameters.',
      update: 'Replaces the whole URL.',
      query: 'The query parameters.',
      variables: 'The path variables (:name).',
    },
    lista: {
      get: 'The value of the item with this key.',
      has: 'Tells whether there is an item with this key.',
      one: 'The item with this key (the last one, if repeated).',
      all: 'All items, in a list.',
      each: 'Iterates over the items.',
      count: 'How many items there are.',
      toObject: 'The items as a key → value object.',
    },
    pmRequestHeaders: {
      add: 'Adds a header.',
      upsert: 'Replaces the header with the same name or adds a new one.',
      remove: 'Removes a header.',
    },
    pmRequestBody: {
      mode: 'raw, urlencoded, formdata, file, or graphql.',
      raw: 'The body text, in raw mode.',
      urlencoded: 'The fields, in urlencoded mode.',
      formdata: 'The fields, in formdata mode.',
      graphql: 'Query and variables, in graphql mode.',
      update: 'Replaces the body: a string or { mode, raw }.',
      toString: 'The body as text.',
      isEmpty: 'Tells whether the body is empty.',
    },
    pmResponse: {
      code: 'The status, as a number.',
      status: 'The status text, like "OK".',
      headers: 'The response headers.',
      cookies: 'The cookies the response set.',
      responseTime: 'The response time, in milliseconds.',
      responseSize: 'The body size, in bytes.',
      text: 'The body as text.',
      json: 'The body parsed as JSON. Throws an error if it is not.',
      reason: 'The status text.',
      to: 'Assertions on the response: pm.response.to.have.status(200).',
    },
    pmResponseTo: {
      have: 'Content assertions: status, header, body, jsonBody…',
      be: 'Ready-made assertions: ok, success, json, notFound…',
      not: 'Negates the next assertion.',
    },
    pmResponseToNot: {
      have: 'Content assertions, negated.',
      be: 'Ready-made assertions, negated.',
    },
    assercoesHave: {
      status: 'The status is this code (number) or this text, like "OK".',
      header: 'The header exists and, with a value, is equal to it.',
      body: 'The body has content, is the string, matches the regex, or is the object.',
      jsonBody: 'The body is JSON. With a path, it has the field. With a value, the field is equal to it.',
      responseTime: 'Checks the response time, as in .below(200).',
      responseSize: 'Checks the response size, headers and body, as in .below(1024).',
    },
    assercoesBe: {
      ok: 'Status 200.',
      success: 'Status 2xx.',
      info: 'Status 1xx.',
      redirection: 'Status 3xx.',
      clientError: 'Status 4xx.',
      serverError: 'Status 5xx.',
      error: 'Status 4xx or 5xx.',
      json: 'The body is valid JSON.',
      withBody: 'The body is not empty.',
      accepted: 'Status 202.',
      withoutContent: 'Status 204.',
      badRequest: 'Status 400.',
      unauthorized: 'Status 401.',
      forbidden: 'Status 403.',
      notFound: 'Status 404.',
      rateLimited: 'Status 429.',
    },
    pmRequestTo: {
      have: 'Assertions on the request.',
    },
    pmRequestToHave: {
      header: 'The header exists and, with a value, is equal to it.',
      body: 'The body has content or is the expected one.',
    },
    pmVariables: {
      get: 'Reads a variable from any scope.',
      has: 'Tells whether the variable exists in any scope and is enabled.',
      toObject: 'The enabled variables from every scope, as an object.',
      unset: 'Removes a local variable from this run.',
      set: 'Sets a local variable, which only lasts for this run.',
      clear: 'Removes all local variables from this run.',
      replaceIn: 'Replaces the {{names}} in a string with their values.',
    },
    pmEnvironment: {
      get: 'Reads a variable from the environment.',
      has: 'Tells whether the variable exists in the environment and is enabled.',
      toObject: 'The enabled environment variables, as an object.',
      unset: 'Removes a variable from the environment.',
      set: 'Sets a variable in the environment.',
      clear: 'Removes all environment variables.',
      replaceIn: 'Replaces the {{names}} in a string with the environment values.',
      name: 'The name of the selected environment.',
    },
    pmCollectionVariables: {
      get: 'Reads a variable from the collection.',
      has: 'Tells whether the variable exists in the collection and is enabled.',
      toObject: 'The enabled collection variables, as an object.',
      unset: 'Removes a variable from the collection.',
      set: 'Sets a variable in the collection.',
      clear: 'Removes all collection variables.',
      replaceIn: 'Replaces the {{names}} in a string with the collection values.',
    },
    pmGlobals: {
      get: 'Reads a global variable.',
      has: 'Tells whether the global variable exists and is enabled.',
      toObject: 'The enabled global variables, as an object.',
      unset: 'Removes a global variable.',
      set: 'Sets a global variable.',
      clear: 'Removes all global variables.',
      replaceIn: 'Replaces the {{names}} in a string with the global values.',
    },
    pmIterationData: {
      get: 'Reads a variable from the data row.',
      has: 'Tells whether the data row has the variable.',
      toObject: 'The data row as an object.',
      unset: 'Removes a variable from the data row.',
      toJSON: 'The data row in Postman format.',
    },
    pmCookies: {
      jar: 'The collection jar, to read and set cookies for any URL.',
    },
    pmExecution: {
      setNextRequest: 'Sets the next request in the run. null ends the iteration.',
      location: 'The request path: collection, folders, and name.',
      skipRequest: 'Does not send the request. Only exists in the pre-request script.',
    },
    pmVisualizer: {
      set: 'Stores the template and the data.',
      clear: 'Removes what was stored.',
    },
    console: {
      log: 'Writes a line to the console.',
      info: 'Writes an info line.',
      warn: 'Writes a warning.',
      error: 'Writes an error.',
      debug: 'Writes a debug line.',
    },
  },
}
