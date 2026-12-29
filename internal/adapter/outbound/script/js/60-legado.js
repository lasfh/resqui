
  // ---------------------------------------------------------------- legado

  // A interface antiga (`postman.*`, `tests[...]`, `responseBody`) ainda está
  // em muita coleção exportada anos atrás. São globais comuns, montados uma
  // vez, e as escritas em `environment`/`globals` não voltam — só as feitas
  // pelos métodos de `postman`. O Postman avisa no console que estes nomes
  // estão descontinuados; aqui o aviso não é emitido, porque seria só ruído.
  const emTextoLegado = (v) => (v === false || (v && ehFuncao(v.toString)) ? v.toString() : v);
  // dadosDoCorpo é o `request.data` legado: o texto de um corpo raw, ou o mapa
  // de campos de um formulário.
  function dadosDoCorpo(corpo) {
    if (!corpo || !corpo.mode) return {};
    if (corpo.mode === 'raw') return ehNulo(corpo.raw) ? '' : corpo.raw;
    const lista = corpo[corpo.mode];
    return lista instanceof PropertyList ? lista.toObject(true) : {};
  }
  const legado = {
    tests: {},
    environment: environment.values.toObject(true, true),
    globals: globals.values.toObject(true, true),
    data: iterationData.values.toObject(true, true),
    iteration: dados.info.iteration || 0,
    request: {
      id: dados.info.requestId, name: dados.info.requestName, description: request.description,
      // Aqui as chaves vão em minúsculas — diferente de responseHeaders.
      headers: request.headers.toObject(true, false, true, true),
      method: request.method, url: request.url.toString(), data: dadosDoCorpo(request.body),
    },
  };
  const postman = {
    setEnvironmentVariable(k, v) { v = emTextoLegado(v); legado.environment[k] = v; environment.set(k, v); },
    getEnvironmentVariable(k) { return environment.get(k); },
    clearEnvironmentVariable(k) { delete legado.environment[k]; environment.unset(k); },
    clearEnvironmentVariables() { Object.keys(legado.environment).forEach((k) => { delete legado.environment[k]; }); environment.clear(); },
    setGlobalVariable(k, v) { v = emTextoLegado(v); legado.globals[k] = v; globals.set(k, v); },
    getGlobalVariable(k) { return globals.get(k); },
    clearGlobalVariable(k) { delete legado.globals[k]; globals.unset(k); },
    clearGlobalVariables() { Object.keys(legado.globals).forEach((k) => { delete legado.globals[k]; }); globals.clear(); },
    setNextRequest(alvo) { execution.setNextRequest(alvo); },
  };
  if (response) {
    // Só existem depois da resposta, como no Postman.
    postman.getResponseHeader = (nome) => { const h = response.headers.one(nome); return h ? h.value : undefined; };
    postman.getResponseCookie = (nome) => cookies.one(String(nome));
    legado.responseBody = response.text();
    legado.responseTime = response.responseTime;
    legado.responseCode = {code: response.code, name: response.reason(), detail: response.details().detail};
    // Aqui as chaves mantêm a grafia que o servidor mandou — diferente de
    // request.headers, que o Postman entrega em minúsculas.
    legado.responseHeaders = {};
    response.headers.each((h) => { if (h && !h.disabled) legado.responseHeaders[h.key] = h.value; });
    legado.responseCookies = cookies.all();
  }
  legado.postman = postman;
  // O xml2Json do Postman é o xml2js com explicitArray:false e trim:true, e
  // engole o erro de análise: XML inválido devolve undefined.
  legado.xml2Json = (xml) => {
    try { return montarXML(jsonParse(host.xml(String(xml))), {explicitArray: false, trim: true}); } catch (e) { return undefined; }
  };
  Object.keys(legado).forEach((k) => {
    Object.defineProperty(global, k, {value: legado[k], writable: true, configurable: true, enumerable: false});
  });
