
  // ---------------------------------------------------------------- pm

  const evento = dados.evento;
  const emPre = evento === 'prerequest';
  const escopos = dados.escopos || {};

  const iterationData = new VariableScope(escopos.data || []);
  const environment = new VariableScope({name: escopos.environmentName, values: escopos.environment || []})._rastrear('pm.environment');
  const collectionVariables = new VariableScope(escopos.collection || [])._rastrear('pm.collectionVariables');
  const globals = new VariableScope(escopos.globals || [])._rastrear('pm.globals');
  // A ordem das camadas É a precedência: local (o próprio escopo) vence dados
  // da iteração, que vencem o ambiente, que vence a coleção, que vence globais.
  const variables = new VariableScope(escopos.local || [], [iterationData.values, environment.values, collectionVariables.values, globals.values])._rastrear('pm.variables');

  const request = new Request(dados.request || {});
  let response;
  if (dados.response) {
    dados.response.body = corpoDaResposta;
    response = new Response(dados.response);
  }
  const cookies = new CookieList(null, dados.cookies || []);
  // `to` é getter não enumerável: cada leitura começa uma asserção nova, e o
  // objeto continua serializável e imprimível. Só pm.request e pm.response o
  // têm — a resposta de pm.sendRequest não.
  [request, response].forEach((alvo) => {
    if (alvo) Object.defineProperty(alvo, 'to', {configurable: true, enumerable: false, get() { return expect(this).to; }});
  });
  // A requisição como chegou, já na forma em que volta para o Go: é contra
  // este texto que se decide, no fim, se o script mexeu nela.
  const requestInicial = emPre ? emJSON(requestParaOGo(request)) : undefined;

  const saida = {testes: [], proxima: {definida: false, valor: null}, pular: false, visualizer: null};
  const cortar = (s, max) => (s.length > max ? s.slice(0, max) + '…' : s);

  // --- pm.test ---
  let indice = 0;
  const abertos = [];
  function novoTeste(nome, pulado) {
    if (indice >= limites.testes) throw limite(traduzir('limiteDeTestes', limites.testes));
    const t = {name: cortar(String(nome), 512), index: indice, passed: true, skipped: Boolean(pulado), async: false, error: null};
    orcamento.bytesDeTestes += t.name.length + 96;
    if (orcamento.bytesDeTestes > limites.bytesDeTestes) throw limite(traduzir('bytesDeTestes', limites.bytesDeTestes));
    indice++;
    return t;
  }
  // descreverErro transforma o que foi lançado — qualquer valor — no relato de
  // uma falha. Nada aqui pode lançar: roda dentro do tratamento de erro.
  function descreverErro(e) {
    const info = {name: 'Error', message: ''};
    try {
      if (ehObjeto(e) || ehFuncao(e)) {
        if (!ehNulo(e.name) && e.name !== '') info.name = cortar(String(e.name), 128);
        info.message = e.message !== undefined ? String(e.message) : String(e);
        if ('actual' in e && 'expected' in e) { info.actual = cortar(formatar(e.actual, 1), 2048); info.expected = cortar(formatar(e.expected, 1), 2048); }
      } else info.message = String(e);
    } catch (x) { info.message = traduzir('valorIndescritivel'); }
    info.message = cortar(info.message, 4096);
    return info;
  }
  function falhar(t, e) {
    t.passed = false;
    let info = descreverErro(e);
    orcamento.bytesDeTestes += info.message.length + (info.actual ? info.actual.length + info.expected.length : 0);
    // Com o orçamento esgotado a falha continua registrada — é o que importa —,
    // só que sem os detalhes.
    if (orcamento.bytesDeTestes > limites.bytesDeTestes) info = {name: info.name, message: cortar(info.message, 120)};
    t.error = info;
  }
  function test(nome, fn) {
    const t = novoTeste(nome, false);
    if (!ehFuncao(fn)) { saida.testes.push(t); return pm; }
    let fechado = false;
    const fechar = (erro) => {
      if (fechado) return;
      fechado = true;
      const i = abertos.indexOf(t); if (i >= 0) abertos.splice(i, 1);
      if (erro !== null) falhar(t, erro);
      saida.testes.push(t);
    };
    // Todo teste fica "aberto" enquanto a função dele roda: se o script for
    // interrompido no meio, o teste aparece como falha em vez de sumir.
    abertos.push(t);
    try {
      if (fn.length > 0) {
        // Estilo callback: o teste só termina quando done() for chamado.
        t.async = true;
        fn(function done(err) { fechar(err ? err : null); });
      } else {
        const r = fn();
        if (r && ehFuncao(r.then)) {
          // DIVERGÊNCIA DELIBERADA: o Postman ignora a promise devolvida, e por
          // isso um teste `async` nele "passa" mesmo quando a asserção depois
          // do await falha. Aqui a promise é esperada — é o que quem escreveu
          // o teste queria que acontecesse.
          t.async = true;
          r.then(() => fechar(null), (e) => fechar(e === undefined || e === null ? new Error(traduzir('rejeitadaSemMotivo')) : e));
        } else fechar(null);
      }
    } catch (e) { fechar(e === undefined || e === null ? new Error(traduzir('testeLancou', String(e))) : e); }
    return pm;
  }
  // Métodos abreviados não servem aqui: `skip` e `index` são propriedades da
  // função test.
  test.skip = function (nome) { saida.testes.push(novoTeste(nome, true)); return pm; };
  test.index = function () { return indice; };

  // --- pm.sendRequest ---

  // O envio de arquivos por script não é suportado (no Postman também não): o
  // corpo em modo file e os campos de arquivo de um formulário saem, com aviso.
  function tirarArquivos(r) {
    if (!r.body) return;
    let tirou = false;
    if (r.body.mode === 'file') { delete r.body; tirou = true; }
    else if (r.body.mode === 'formdata' && Array.isArray(r.body.formdata)) {
      const antes = r.body.formdata.length;
      r.body.formdata = r.body.formdata.filter((p) => p.type !== 'file');
      tirou = r.body.formdata.length !== antes;
    }
    if (tirou) host.console('warn', [traduzir('arquivosRemovidos')]);
  }
  function sendRequest(req, callback) {
    const comCallback = ehFuncao(callback);
    const executar = (resolver, rejeitar) => {
      if (!req) return rejeitar(new Error('sendrequest: nothing to request'));
      let json;
      try {
        // As variáveis NÃO são resolvidas aqui, como no Postman: quem quer
        // {{var}} numa requisição de script usa pm.variables.replaceIn.
        const pronto = requestParaOGo(Request.isRequest(req) ? req : new Request(req));
        tirarArquivos(pronto);
        json = emJSON(pronto);
        if (json === undefined) throw new Error(traduzir('requisicaoNaoSerializavel'));
      } catch (e) { return rejeitar(e instanceof Error ? e : new Error(String(e))); }
      host.sendRequest(json, (erro, respostaJSON, corpo) => {
        if (erro) return rejeitar(new Error(erro));
        const def = jsonParse(respostaJSON);
        def.body = corpo;
        resolver(new Response(def));
      });
    };
    if (comCallback) {
      executar((res) => callback.call(pm, null, res), (e) => callback.call(pm, e));
      return pm;
    }
    return new Promise(executar);
  }

  // --- pm.cookies.jar() ---

  // O jar é o guarda-cookies da coleção, por URL. Toda operação é assíncrona,
  // como no Postman: devolve uma promise ou, havendo callback, chama-o depois.
  function criarJar() {
    const exigirUrl = (metodo, url) => {
      const texto = Url.isUrl(url) ? url.toString() : (ehTexto(url) ? url : '');
      if (!texto) throw new TypeError('CookieJar.' + metodo + '() requires a valid url');
      return texto;
    };
    const exigirNome = (metodo, nome) => { if (!ehTexto(nome)) throw new TypeError('CookieJar.' + metodo + '() requires cookie name to be a string'); };
    const exigirCallback = (metodo, cb) => { if (!ehNulo(cb) && !ehFuncao(cb)) throw new TypeError('CookieJar.' + metodo + '() callback needs to be a function'); };
    const cookieParaOGo = (c) => {
      const o = {name: comoTexto(c.name), value: comoTexto(c.value)};
      if (c.domain) o.domain = comoTexto(c.domain);
      if (c.path) o.path = comoTexto(c.path);
      ['secure', 'httpOnly', 'hostOnly'].forEach((k) => { if (c[k]) o[k] = true; });
      // Max-Age vence Expires, como no RFC 6265; os dois viram uma data.
      let expira = null;
      if (typeof c.maxAge === 'number' && isFinite(c.maxAge)) expira = new Date(Date.now() + c.maxAge * 1000);
      else if (c.expires instanceof Date) expira = c.expires;
      else if (!ehNulo(c.expires)) expira = new Date(c.expires);
      if (expira && !isNaN(expira.getTime())) {
        const ano = expira.getUTCFullYear();
        o.expires = ano > 9999 ? '9999-12-31T23:59:59.000Z' : (ano < 1 ? '0001-01-01T00:00:01.000Z' : expira.toISOString());
      }
      return o;
    };
    const operar = (op, url, args, callback, tratar) => {
      const promessa = new Promise((ok, falha) => {
        host.cookies(op, url, jsonStringify(args), (erro, json) => {
          if (erro) return falha(new Error(erro));
          try { ok(tratar(json === undefined ? undefined : jsonParse(json))); } catch (e) { falha(e); }
        });
      });
      if (!ehFuncao(callback)) return promessa;
      promessa.then((v) => callback(null, v), (e) => callback(e));
      return undefined;
    };
    return {
      get(url, name, callback) {
        const u = exigirUrl('get', url); exigirNome('get', name); exigirCallback('get', callback);
        return operar('list', u, {}, callback, (lista) => { const c = new CookieList(null, lista).one(name); return c ? c.valueOf() : null; });
      },
      getAll(url, options, callback) {
        if (ehFuncao(options)) { callback = options; options = undefined; }
        const u = exigirUrl('getAll', url); exigirCallback('getAll', callback);
        const o = ehObjeto(options) ? options : {};
        return operar('list', u, {}, callback, (lista) => new CookieList(null, lista.filter((c) => !(o.http === false && c.httpOnly) && !(o.secure === false && c.secure))));
      },
      set(url, name, value, callback) {
        const u = exigirUrl('set', url);
        if (ehFuncao(value) && !callback) { callback = value; value = null; }
        exigirCallback('set', callback);
        let cookie;
        if (name && ehTexto(name) && !ehNulo(value)) cookie = new Cookie({name, value: String(value)});
        else if (ehObjeto(name)) cookie = name instanceof Cookie ? name : new Cookie(name);
        else if (ehTexto(name) && name) cookie = new Cookie(name);
        else throw new TypeError('CookieJar.set() requires a valid set cookie arguments');
        return operar('set', u, {cookie: cookieParaOGo(cookie)}, callback, () => cookie);
      },
      unset(url, name, callback) {
        const u = exigirUrl('unset', url); exigirNome('unset', name); exigirCallback('unset', callback);
        return operar('remove', u, {name}, callback, () => undefined);
      },
      clear(url, callback) {
        const u = exigirUrl('clear', url); exigirCallback('clear', callback);
        return operar('clear', u, {}, callback, () => undefined);
      },
    };
  }
  oculto(cookies, 'jar', criarJar, false);

  // --- pm.execution ---
  const location = (dados.info.caminho || []).slice();
  // Fora da enumeração, para que `location` continue se comparando como o
  // array de nomes que é.
  oculto(location, 'current', dados.info.atual, false);
  const execution = {
    location,
    // Só tem efeito numa rodada de coleção; quem decide o que fazer com a
    // diretiva é quem chamou. null encerra a iteração depois desta requisição.
    setNextRequest(alvo) { saida.proxima = {definida: true, valor: ehNulo(alvo) ? null : String(alvo)}; },
    runRequest() { return Promise.reject(new Error(traduzir('runRequestSemSuporte'))); },
  };
  // Só existe antes do envio. Depois da resposta a propriedade não é definida,
  // e o script recebe o mesmo TypeError que receberia no Postman.
  if (emPre) execution.skipRequest = function skipRequest() { saida.pular = true; host.skip(); };

  // --- pm ---
  const semCofre = () => Promise.reject(new Error(traduzir('vaultSemSuporte')));
  const visualizer = {
    // O Resqui guarda o template e os dados; renderizar é trabalho da interface.
    set(template, data, options) {
      if (!ehTexto(template)) throw new Error('Invalid template. Template must be of type string, found ' + typeof template);
      if (data !== undefined && !ehObjeto(data)) throw new Error('Invalid data. Data must be an object, found ' + typeof data);
      if (options !== undefined && !ehObjeto(options)) throw new Error('Invalid options. Options must be an object, found ' + typeof options);
      const d = data === undefined ? undefined : emJSON(data), o = options === undefined ? undefined : emJSON(options);
      if ((data !== undefined && d === undefined) || (options !== undefined && o === undefined)) throw new Error(traduzir('visualizerNaoSerializavel'));
      if (template.length + (d ? d.length : 0) + (o ? o.length : 0) > limites.bytesDoVisualizer) throw limite(traduzir('bytesDoVisualizer', limites.bytesDoVisualizer));
      saida.visualizer = {template, data: d === undefined ? undefined : jsonParse(d), options: o === undefined ? undefined : jsonParse(o)};
    },
    clear() { saida.visualizer = null; },
  };
  const pm = {};
  // As propriedades de pm são somente leitura, como no Postman; o objeto em si
  // continua aberto, porque scripts penduram utilidades próprias nele.
  const definirEmPm = (nome, valor) => Object.defineProperty(pm, nome, {value: valor, writable: false, enumerable: true, configurable: false});
  definirEmPm('info', Object.freeze({eventName: evento, iteration: dados.info.iteration || 0, iterationCount: dados.info.iterationCount || 1, requestName: dados.info.requestName, requestId: dados.info.requestId}));
  definirEmPm('globals', globals);
  definirEmPm('environment', environment);
  definirEmPm('collectionVariables', collectionVariables);
  definirEmPm('variables', variables);
  definirEmPm('iterationData', iterationData);
  definirEmPm('request', request);
  // A resposta não existe antes do envio; ler pm.response num script de
  // pré-requisição dá undefined, como no Postman.
  if (response) definirEmPm('response', response);
  definirEmPm('cookies', cookies);
  definirEmPm('test', test);
  definirEmPm('expect', expect);
  definirEmPm('sendRequest', sendRequest);
  definirEmPm('execution', execution);
  definirEmPm('visualizer', visualizer);
  definirEmPm('vault', Object.freeze({get: semCofre, set: semCofre, unset: semCofre}));
  definirEmPm('require', function (nome) {
    throw new Error(traduzir('requireSemSuporte', String(nome)));
  });
  Object.defineProperty(global, 'pm', {value: pm, writable: true, configurable: true, enumerable: false});

  // O que require('postman-collection') entrega: as mesmas classes de pm.*.
  sdk = {PropertyList, Header, HeaderList, QueryParam, FormParam, Url, Variable, VariableList, VariableScope, RequestBody, RequestAuth, Request, Response, Cookie, CookieList};
