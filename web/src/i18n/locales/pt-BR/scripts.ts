/**
 * O editor de scripts: as abas das fases, o painel de trechos prontos (título,
 * descrição e o que vai DENTRO do código inserido — o nome do teste e os nomes
 * de exemplo) e as descrições do autocompletar de `pm.*`.
 *
 * O código dos trechos mora em lib/script-snippets.ts; daqui vêm só as
 * palavras que mudam de língua. Os nomes de exemplo (`codigo.*`) entram no
 * código como identificador ou texto, então são sem acento e sem espaço,
 * menos os que vão entre aspas como texto livre.
 */
export const scripts = {
  editor: {
    // O nome de cada aba, como o Postman chama hoje.
    fases: {
      preRequest: 'Pré-requisição',
      test: 'Pós-resposta',
    },
    // O nome do campo de cada fase, para leitores de tela.
    nomeDoCampo: {
      preRequest: 'Script de pré-requisição',
      test: 'Script de pós-resposta',
    },
    rotuloDasFases: 'Fase do script',
    comScript: '(com script)',
    mostrarTrechos: 'Mostrar trechos',
    esconderTrechos: 'Ocultar trechos',
    trechos: 'Trechos',
    // O que cada script faz, por nível: a ordem de execução é o que mais confunde.
    ajuda: {
      request: {
        preRequest: 'Roda antes de enviar, depois dos scripts da coleção e das pastas.',
        test: 'Roda quando a resposta chega, depois dos scripts da coleção e das pastas.',
      },
      folder: {
        preRequest:
          'Roda antes de cada requisição desta pasta, depois dos scripts da coleção e das pastas acima.',
        test: 'Roda a cada resposta das requisições desta pasta, antes do script da requisição.',
      },
      collection: {
        preRequest: 'Roda antes de cada requisição da coleção, antes dos scripts das pastas e da requisição.',
        test: 'Roda a cada resposta da coleção, antes dos scripts das pastas e da requisição.',
      },
    },
    // O exemplo que aparece no campo vazio: é código, com o texto da língua.
    exemplo: {
      preRequest: "// Ex.: pm.environment.set('agora', Date.now())",
      test: "// Ex.: pm.test('O status é 200', () => {\n//   pm.response.to.have.status(200)\n// })",
    },
  },

  painel: {
    rotulo: 'Trechos',
    rotuloDaBusca: 'Buscar trechos',
    buscar: 'Buscar trechos',
    nenhum: (busca: string) => `Nenhum trecho com “${busca}”.`,
  },

  autocompletar: {
    rotulo: 'Membros de pm',
    // O que o leitor de tela anuncia a cada seta. `membro` já vem com a assinatura.
    anuncio: (total: number, membro: string, descricao: string) =>
      `${total === 1 ? '1 sugestão' : `${total} sugestões`}. ${membro}: ${descricao} Setas escolhem, Enter insere, Esc fecha.`,
  },

  // Os grupos do painel de trechos, na ordem em que aparecem.
  categorias: {
    testes: 'Testes da resposta',
    variaveis: 'Variáveis',
    requisicao: 'Requisição',
    fluxo: 'Execução',
    console: 'Console',
  },

  // Os trechos prontos. `teste` é o nome do pm.test dentro do código inserido.
  trechos: {
    status200: {
      titulo: 'Status é 200',
      descricao: 'Confere que a resposta veio com o status 200.',
      teste: 'O status é 200',
    },
    statusSucesso: {
      titulo: 'Status de sucesso (2xx)',
      descricao: 'Confere que o status está na faixa 200–299.',
      teste: 'A resposta é de sucesso',
    },
    statusUmDe: {
      titulo: 'Status é um de vários',
      descricao: 'Confere que o status é um dos códigos da lista.',
      teste: 'O status é um dos esperados',
    },
    corpoContem: {
      titulo: 'Corpo contém um texto',
      descricao: 'Confere que o corpo da resposta contém um trecho de texto.',
      teste: 'O corpo contém o texto',
    },
    corpoIgual: {
      titulo: 'Corpo é igual a um texto',
      descricao: 'Confere que o corpo da resposta é exatamente o texto dado.',
      teste: 'O corpo é o esperado',
    },
    valorJson: {
      titulo: 'Valor de um campo JSON',
      descricao: 'Lê o corpo como JSON e confere o valor de um campo.',
      teste: 'O campo tem o valor esperado',
    },
    campoJsonPresente: {
      titulo: 'Campo JSON presente',
      descricao: 'Confere que o corpo JSON tem o campo no caminho dado.',
      teste: 'O corpo tem o campo',
    },
    headerPresente: {
      titulo: 'Header presente',
      descricao: 'Confere que a resposta trouxe um header.',
      teste: 'O header Content-Type está presente',
    },
    headerValor: {
      titulo: 'Header com valor',
      descricao: 'Confere o valor de um header da resposta.',
      teste: 'A resposta é JSON',
    },
    cookiePresente: {
      titulo: 'Cookie presente',
      descricao: 'Confere que há um cookie com o nome dado para a URL da requisição.',
      teste: 'O cookie de sessão existe',
    },
    tempoAbaixo: {
      titulo: 'Resposta em menos de 200 ms',
      descricao: 'Confere que a resposta chegou em menos de 200 ms.',
      teste: 'A resposta chegou em menos de 200 ms',
    },
    guardarDaResposta: {
      titulo: 'Guardar valor da resposta',
      descricao: 'Guarda um campo do corpo JSON, como um token, numa variável de ambiente.',
    },
    definirAmbiente: {
      titulo: 'Definir variável de ambiente',
      descricao: 'Define uma variável no ambiente selecionado.',
    },
    definirColecao: {
      titulo: 'Definir variável da coleção',
      descricao: 'Define uma variável na coleção.',
    },
    definirGlobal: {
      titulo: 'Definir variável global',
      descricao: 'Define uma variável que vale para todas as coleções.',
    },
    definirLocal: {
      titulo: 'Definir variável local',
      descricao: 'Define uma variável que só vale nesta execução.',
    },
    lerVariavel: {
      titulo: 'Ler variável',
      descricao: 'Lê uma variável de qualquer escopo, com a mesma precedência de {{nome}}.',
    },
    lerAmbiente: {
      titulo: 'Ler variável de ambiente',
      descricao: 'Lê uma variável só do ambiente selecionado.',
    },
    substituirVariaveis: {
      titulo: 'Resolver {{variáveis}} num texto',
      descricao: 'Troca os {{nomes}} de um texto pelos valores. Em scripts, isso não é automático.',
    },
    limparAmbiente: {
      titulo: 'Remover variável de ambiente',
      descricao: 'Remove uma variável do ambiente selecionado.',
    },
    limparColecao: {
      titulo: 'Remover variável da coleção',
      descricao: 'Remove uma variável da coleção.',
    },
    limparGlobal: {
      titulo: 'Remover variável global',
      descricao: 'Remove uma variável global.',
    },
    headerNaRequisicao: {
      titulo: 'Adicionar header',
      descricao: 'Adiciona um header à requisição, ou troca o de mesmo nome.',
    },
    queryNaRequisicao: {
      titulo: 'Adicionar parâmetro de query',
      descricao: 'Adiciona um parâmetro à URL da requisição.',
    },
    enviarGet: {
      titulo: 'Enviar outra requisição',
      descricao: 'Envia outra requisição pelo script. Use replaceIn para as {{variáveis}}.',
    },
    enviarPost: {
      titulo: 'Enviar POST com JSON',
      descricao: 'Envia um POST com corpo JSON e guarda um campo da resposta.',
    },
    proximaRequisicao: {
      titulo: 'Definir a próxima requisição',
      descricao: 'Numa rodada, pula para a requisição com este nome ou id. Fora dela, não faz nada.',
    },
    encerrarIteracao: {
      titulo: 'Encerrar a iteração',
      descricao: 'Numa rodada, encerra a iteração depois desta requisição.',
    },
    pularRequisicao: {
      titulo: 'Não enviar a requisição',
      descricao: 'Interrompe o script e não envia a requisição. Os testes também não rodam.',
    },
    log: {
      titulo: 'Escrever no console',
      descricao: 'Escreve uma linha no console da execução.',
    },
    logResposta: {
      titulo: 'Mostrar o corpo no console',
      descricao: 'Escreve o corpo da resposta no console.',
    },
  },

  // Os nomes de exemplo dentro do código dos trechos: variáveis do script,
  // nomes de variável do Resqui, campos de exemplo. Sem acento nem espaço,
  // porque viram identificador — menos `nomeDaRequisicao` e `mensagem`, que
  // vão entre aspas.
  codigo: {
    dados: 'dados',
    campo: 'campo',
    erro: 'erro',
    resposta: 'resposta',
    nome: 'nome',
    valor: 'valor',
    textoProcurado: 'texto_procurado',
    textoEsperado: 'texto_esperado',
    sessao: 'sessao',
    recurso: 'recurso',
    pagina: 'pagina',
    usuario: 'usuario',
    senha: 'senha',
    nomeDaRequisicao: 'Nome da requisição',
    mensagem: 'mensagem',
  },

  // Os nomes dos parâmetros nas assinaturas do autocompletar, como `(nome, valor)`.
  // Os que são termo técnico (fn, callback, header, params, url, template)
  // ficam como estão e não aparecem aqui.
  parametros: {
    nome: 'nome',
    valor: 'valor',
    texto: 'texto',
    chave: 'chave',
    codigo: 'codigo',
    esperado: 'esperado',
    caminho: 'caminho',
    requisicao: 'requisicao',
    nomes: 'nomes',
    cru: 'cru',
    corpo: 'corpo',
    nomeOuId: 'nomeOuId',
    dados: 'dados',
    valores: 'valores',
  },

  // As descrições do autocompletar, por objeto da API `pm`. A chave de cada
  // grupo é o caminho do objeto em camelCase (`pm.request.url` → pmRequestUrl);
  // a de cada item, o nome do membro, que é código e não se traduz.
  membros: {
    pm: {
      info: 'Dados da execução: fase, iteração, requisição.',
      request: 'A requisição. Antes do envio, o que mudar aqui é o que sai.',
      test: 'Registra um teste, que falha se a função lançar um erro.',
      expect: 'Asserção de teste: pm.expect(x).to.eql(y).',
      variables:
        'Variáveis de todos os escopos, com a precedência de {{nome}}. O set só vale nesta execução.',
      environment: 'Variáveis do ambiente selecionado.',
      collectionVariables: 'Variáveis da coleção.',
      globals: 'Variáveis globais.',
      iterationData: 'A linha do arquivo de dados desta iteração.',
      sendRequest: 'Envia outra requisição. Sem callback, devolve uma Promise.',
      cookies: 'Os cookies do jar que valem para a URL da requisição.',
      execution: 'Controle da rodada: próxima requisição, pular esta.',
      visualizer: 'Guarda um template para visualizar a resposta.',
      response: 'A resposta. Só existe nos scripts de pós-resposta.',
    },
    pmTest: {
      skip: 'Registra o teste como pulado.',
    },
    pmInfo: {
      eventName: '"prerequest" ou "test".',
      iteration: 'A iteração da rodada, a partir de 0.',
      iterationCount: 'Quantas iterações a rodada tem.',
      requestName: 'O nome da requisição.',
      requestId: 'O id da requisição.',
    },
    pmRequest: {
      url: 'A URL. Atribuir um texto troca a URL enviada.',
      method: 'O método, em maiúsculas.',
      headers: 'Os headers da requisição.',
      body: 'O corpo da requisição.',
      auth: 'A autenticação da requisição.',
      addHeader: 'Adiciona um header: { key, value } ou "Nome: valor".',
      upsertHeader: 'Troca o header de mesmo nome ou adiciona um novo.',
      removeHeader: 'Remove um header.',
      addQueryParams: 'Adiciona parâmetros de query.',
      removeQueryParams: 'Remove parâmetros de query.',
      to: 'Asserções sobre a requisição: pm.request.to.have.header(...).',
    },
    pmRequestUrl: {
      toString: 'A URL inteira, com as variáveis de caminho trocadas.',
      getHost: 'O host.',
      getPath: 'O caminho.',
      getQueryString: 'A query, sem o "?".',
      getPathWithQuery: 'Caminho e query.',
      addQueryParams: 'Adiciona parâmetros de query.',
      removeQueryParams: 'Remove parâmetros de query.',
      update: 'Troca a URL inteira.',
      query: 'Os parâmetros de query.',
      variables: 'As variáveis de caminho (:nome).',
    },
    // Os métodos de uma lista de headers ou de cookies (a `PropertyList` do Postman).
    lista: {
      get: 'O valor do item com esta chave.',
      has: 'Diz se há um item com esta chave.',
      one: 'O item com esta chave (o último, havendo repetidos).',
      all: 'Todos os itens, numa lista.',
      each: 'Percorre os itens.',
      count: 'Quantos itens há.',
      toObject: 'Os itens num objeto chave → valor.',
    },
    pmRequestHeaders: {
      add: 'Adiciona um header.',
      upsert: 'Troca o header de mesmo nome ou adiciona um novo.',
      remove: 'Remove um header.',
    },
    pmRequestBody: {
      mode: 'raw, urlencoded, formdata, file ou graphql.',
      raw: 'O texto do corpo, no modo raw.',
      urlencoded: 'Os campos, no modo urlencoded.',
      formdata: 'Os campos, no modo formdata.',
      graphql: 'Consulta e variáveis, no modo graphql.',
      update: 'Troca o corpo: um texto ou { mode, raw }.',
      toString: 'O corpo como texto.',
      isEmpty: 'Diz se o corpo está vazio.',
    },
    pmResponse: {
      code: 'O status, em número.',
      status: 'O texto do status, como "OK".',
      headers: 'Os headers da resposta.',
      cookies: 'Os cookies que a resposta definiu.',
      responseTime: 'O tempo de resposta, em milissegundos.',
      responseSize: 'O tamanho do corpo, em bytes.',
      text: 'O corpo como texto.',
      json: 'O corpo interpretado como JSON. Lança um erro se não for.',
      reason: 'O texto do status.',
      to: 'Asserções sobre a resposta: pm.response.to.have.status(200).',
    },
    pmResponseTo: {
      have: 'Asserções de conteúdo: status, header, body, jsonBody…',
      be: 'Asserções prontas: ok, success, json, notFound…',
      not: 'Nega a asserção seguinte.',
    },
    pmResponseToNot: {
      have: 'Asserções de conteúdo, negadas.',
      be: 'Asserções prontas, negadas.',
    },
    // Os encadeamentos de asserção sobre a resposta e a requisição.
    assercoesHave: {
      status: 'O status é este código (número) ou este texto, como "OK".',
      header: 'O header existe e, com valor, é igual a ele.',
      body: 'O corpo tem conteúdo, é o texto, casa com a regex ou é o objeto.',
      jsonBody: 'O corpo é JSON. Com caminho, tem o campo. Com valor, o campo é igual a ele.',
      responseTime: 'Confere o tempo de resposta, como em .below(200).',
      responseSize: 'Confere o tamanho da resposta, headers e corpo, como em .below(1024).',
    },
    assercoesBe: {
      ok: 'Status 200.',
      success: 'Status 2xx.',
      info: 'Status 1xx.',
      redirection: 'Status 3xx.',
      clientError: 'Status 4xx.',
      serverError: 'Status 5xx.',
      error: 'Status 4xx ou 5xx.',
      json: 'O corpo é JSON válido.',
      withBody: 'O corpo não está vazio.',
      accepted: 'Status 202.',
      withoutContent: 'Status 204.',
      badRequest: 'Status 400.',
      unauthorized: 'Status 401.',
      forbidden: 'Status 403.',
      notFound: 'Status 404.',
      rateLimited: 'Status 429.',
    },
    pmRequestTo: {
      have: 'Asserções sobre a requisição.',
    },
    pmRequestToHave: {
      header: 'O header existe e, com valor, é igual a ele.',
      body: 'O corpo tem conteúdo ou é o esperado.',
    },
    // Os escopos de variáveis. Cada frase inteira por escopo: a preposição e o
    // artigo mudam com o escopo, em todas as línguas.
    pmVariables: {
      get: 'Lê uma variável de qualquer escopo.',
      has: 'Diz se a variável existe em algum escopo e está ativa.',
      toObject: 'As variáveis ativas de todos os escopos, num objeto.',
      unset: 'Remove uma variável local desta execução.',
      set: 'Define uma variável local, que só vale nesta execução.',
      clear: 'Remove todas as variáveis locais desta execução.',
      replaceIn: 'Troca os {{nomes}} de um texto pelos valores.',
    },
    pmEnvironment: {
      get: 'Lê uma variável do ambiente.',
      has: 'Diz se a variável existe no ambiente e está ativa.',
      toObject: 'As variáveis ativas do ambiente, num objeto.',
      unset: 'Remove uma variável do ambiente.',
      set: 'Define uma variável no ambiente.',
      clear: 'Remove todas as variáveis do ambiente.',
      replaceIn: 'Troca os {{nomes}} de um texto pelos valores do ambiente.',
      name: 'O nome do ambiente selecionado.',
    },
    pmCollectionVariables: {
      get: 'Lê uma variável da coleção.',
      has: 'Diz se a variável existe na coleção e está ativa.',
      toObject: 'As variáveis ativas da coleção, num objeto.',
      unset: 'Remove uma variável da coleção.',
      set: 'Define uma variável na coleção.',
      clear: 'Remove todas as variáveis da coleção.',
      replaceIn: 'Troca os {{nomes}} de um texto pelos valores da coleção.',
    },
    pmGlobals: {
      get: 'Lê uma variável global.',
      has: 'Diz se a variável global existe e está ativa.',
      toObject: 'As variáveis globais ativas, num objeto.',
      unset: 'Remove uma variável global.',
      set: 'Define uma variável global.',
      clear: 'Remove todas as variáveis globais.',
      replaceIn: 'Troca os {{nomes}} de um texto pelos valores globais.',
    },
    pmIterationData: {
      get: 'Lê uma variável da linha de dados.',
      has: 'Diz se a linha de dados tem a variável.',
      toObject: 'A linha de dados num objeto.',
      unset: 'Remove uma variável da linha de dados.',
      toJSON: 'A linha de dados no formato do Postman.',
    },
    pmCookies: {
      jar: 'O jar da coleção, para ler e definir cookies de qualquer URL.',
    },
    pmExecution: {
      setNextRequest: 'Define a próxima requisição da rodada. null encerra a iteração.',
      location: 'O caminho da requisição: coleção, pastas e nome.',
      skipRequest: 'Não envia a requisição. Só existe no script de pré-requisição.',
    },
    pmVisualizer: {
      set: 'Guarda o template e os dados.',
      clear: 'Remove o que foi guardado.',
    },
    console: {
      log: 'Escreve uma linha no console.',
      info: 'Escreve uma linha de informação.',
      warn: 'Escreve um aviso.',
      error: 'Escreve um erro.',
      debug: 'Escreve uma linha de depuração.',
    },
  },
}
