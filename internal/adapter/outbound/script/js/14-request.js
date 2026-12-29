
  // ---------------------------------------------------------------- request

  class FormParam extends QueryParam {
    update(p) {
      super.update(p);
      if (ehObjeto(p)) ['type', 'src', 'contentType', 'fileName'].forEach((k) => { if (k in p) this[k] = p[k]; });
    }
    valueOf() { return this.value; }
    toJSON() {
      const o = super.toJSON();
      ['type', 'src', 'contentType', 'fileName'].forEach((k) => { if (!ehNulo(this[k])) o[k] = this[k]; });
      return o;
    }
  }
  FormParam._postman_propertyName = 'FormParam';
  FormParam._postman_propertyIndexKey = 'key';
  FormParam._postman_propertyAllowsMultipleValues = true;

  class RequestBody {
    constructor(options) { if (!ehNulo(options)) this.update(options); }
    update(o) {
      if (ehTexto(o)) o = {mode: 'raw', raw: o};
      if (!ehObjeto(o) || !o.mode) return;
      const mode = RequestBody.MODES[String(o.mode).toLowerCase()] || 'raw';
      let urlencoded = o.urlencoded, formdata = o.formdata, graphql = o.graphql, file = o.file, raw = o.raw;
      // Só o modo em uso ganha a sua lista: num corpo raw, `body.urlencoded`
      // é undefined, como na SDK.
      if (mode === 'formdata') formdata = formdata instanceof PropertyList ? formdata : new PropertyList(FormParam, this, ehTexto(formdata) ? QueryParam.parse(formdata) : (formdata || []));
      if (mode === 'urlencoded') urlencoded = urlencoded instanceof PropertyList ? urlencoded : new PropertyList(QueryParam, this, ehTexto(urlencoded) ? QueryParam.parse(urlencoded) : (urlencoded || []));
      if (mode === 'file' && ehTexto(file)) file = {src: file};
      if (mode === 'raw' && !raw) raw = '';
      if (mode === 'graphql' && !graphql) graphql = {};
      this.mode = mode; this.raw = raw; this.urlencoded = urlencoded; this.formdata = formdata; this.file = file; this.graphql = graphql;
      this.options = ehObjeto(o.options) ? o.options : undefined;
      this.disabled = o.disabled;
    }
    toString() {
      if (this.mode === 'urlencoded') {
        if (this.urlencoded instanceof PropertyList) return QueryParam.unparse(this.urlencoded.all());
        return this.urlencoded && ehFuncao(this.urlencoded.toString) ? String(this.urlencoded) : '';
      }
      if (this.mode === 'raw') return ehNulo(this.raw) ? '' : String(this.raw);
      return '';
    }
    isEmpty() {
      const d = this.mode && this[this.mode];
      if (!d) return true;
      if (this.mode === 'file') return !(d.src || d.content);
      if (ehTexto(d)) return d.length === 0;
      if (ehFuncao(d.count)) return d.count() === 0;
      return Object.keys(d).length === 0;
    }
    toJSON() {
      const o = {};
      ['mode', 'raw', 'urlencoded', 'formdata', 'file', 'graphql', 'options'].forEach((k) => {
        const v = this[k];
        if (v !== undefined) o[k] = v instanceof PropertyList ? v.toJSON() : v;
      });
      if (this.disabled) o.disabled = true;
      return o;
    }
  }
  RequestBody._postman_propertyName = 'RequestBody';
  RequestBody.MODES = {file: 'file', formdata: 'formdata', graphql: 'graphql', raw: 'raw', urlencoded: 'urlencoded'};

  // RequestAuth guarda o tipo em uso e, por tipo, a lista de parâmetros numa
  // propriedade de mesmo nome (`auth.basic`, `auth.bearer`...). Quem assina a
  // requisição é o Go, depois que os scripts terminam; aqui só mora a estrutura.
  class RequestAuth {
    constructor(options) {
      if (!ehObjeto(options)) return;
      if (tem(options, 'type')) this.use(options.type);
      Object.keys(options).forEach((k) => { if (k !== 'type') this.update(options[k], k); });
    }
    static isValidType(t) { return ehTexto(t) && t !== 'type'; }
    _lista(type) {
      if (!(this[type] instanceof VariableList)) this[type] = new VariableList(this);
      return this[type];
    }
    update(options, type) {
      if (!ehObjeto(options)) return;
      if (!RequestAuth.isValidType(type)) type = this.type;
      if (!RequestAuth.isValidType(type)) return;
      const lista = this._lista(type);
      if (Array.isArray(options) || options instanceof VariableList) lista.assimilate(options);
      else lista.syncFromObject(options, false, false);
    }
    use(type, options) {
      if (!RequestAuth.isValidType(type)) return;
      this.type = type;
      this._lista(type);
      if (!ehNulo(options)) this.update(options, type);
    }
    parameters() { return this[this.type]; }
    current() { const p = this.parameters(); return p ? p.toObject(true, true) : {}; }
    clear(type) {
      if (!RequestAuth.isValidType(type) || !(this[type] instanceof VariableList)) return;
      this[type].clear();
      if (type !== this.type) delete this[type];
    }
    toJSON() {
      const o = {};
      if (this.type !== undefined) o.type = this.type;
      Object.keys(this).forEach((k) => { if (this[k] instanceof VariableList) o[k] = this[k].toJSON(); });
      return o;
    }
    static isRequestAuth(o) { return o instanceof RequestAuth; }
  }
  RequestAuth._postman_propertyName = 'RequestAuth';

  class Request {
    constructor(options) {
      if (ehTexto(options)) options = {url: options};
      aplicarBase(this, options);
      this.url = new Url();
      this.headers = new HeaderList(this);
      this.method = 'GET';
      this.update(options);
    }
    update(o) {
      if (!ehObjeto(o)) return;
      if ('url' in o) { if (o.url instanceof Url) this.url = o.url; else this.url.update(o.url); }
      if (o.header) this.headers.repopulate(o.header);
      else if (o.headers) this.headers.repopulate(o.headers instanceof PropertyList ? o.headers.toJSON() : o.headers);
      if ('method' in o) this.method = ehNulo(o.method) ? 'GET' : String(o.method).toUpperCase();
      if (!ehNulo(o.body)) this.body = o.body instanceof RequestBody ? o.body : new RequestBody(o.body);
      // Sem autenticação escrita não se cria uma vazia: a ausência é o que
      // deixa herdar a do nível de cima.
      if (o.auth) this.auth = o.auth instanceof RequestAuth ? o.auth : new RequestAuth(o.auth);
    }
    getHeaders(options) {
      options = options || {};
      return this.headers.toObject(options.enabled, !options.ignoreCase, options.multiValue, options.sanitizeKeys);
    }
    forEachHeader(cb) { this.headers.all().forEach((h) => cb(h, this)); }
    addHeader(h) { this.headers.add(h); }
    removeHeader(toRemove, options) {
      let nome = ehObjeto(toRemove) ? toRemove.key : toRemove;
      if (!nome) return;
      const ic = Boolean(options && options.ignoreCase);
      if (ic) nome = String(nome).toLowerCase();
      this.headers.remove((h) => (ic ? String(h.key).toLowerCase() : h.key) === nome);
    }
    // Como na SDK, a busca aqui é pela grafia exata da chave: quem quer
    // ignorar maiúsculas usa headers.upsert.
    upsertHeader(h) {
      if (!h || !ehTexto(h.key)) return;
      const existente = this.headers.find((x) => x.key === h.key);
      if (existente) existente.value = h.value; else this.headers.add(h);
    }
    addQueryParams(p) { this.url.addQueryParams(p); }
    removeQueryParams(p) { this.url.removeQueryParams(p); }
    authorizeUsing(type, options) {
      if (ehObjeto(type) && ehNulo(options)) { options = Object.assign({}, type); delete options.type; type = type.type; }
      if (type === null) { delete this.auth; return; }
      if (!RequestAuth.isValidType(type)) return;
      if (!(this.auth instanceof RequestAuth)) this.auth = new RequestAuth(); else this.auth.clear(type);
      this.auth.use(type, options);
    }
    size() {
      const declarado = this.headers.get('content-length');
      const info = {body: 0, header: 0, total: 0, source: 'COMPUTED'};
      if (declarado && /^\d+$/.test(String(declarado))) { info.body = parseInt(declarado, 10); info.source = 'CONTENT-LENGTH'; }
      else if (this.body) info.body = bytesEmUTF8(this.body.toString());
      info.header = (this.method + ' ' + this.url.getPathWithQuery() + ' HTTP/1.1\r\n\r\n').length + this.headers.contentSize();
      info.total = info.body + info.header;
      return info;
    }
    toJSON() {
      const o = {method: this.method, url: this.url instanceof Url ? this.url.toJSON() : this.url};
      const headers = this.headers instanceof PropertyList ? this.headers.toJSON() : this.headers;
      if (Array.isArray(headers) ? headers.length : headers) o.header = headers;
      if (this.body) o.body = ehFuncao(this.body.toJSON) ? this.body.toJSON() : this.body;
      if (this.auth) o.auth = ehFuncao(this.auth.toJSON) ? this.auth.toJSON() : this.auth;
      ['id', 'name', 'description'].forEach((k) => { if (!ehNulo(this[k])) o[k] = this[k]; });
      return o;
    }
    clone() { return new Request(this.toJSON()); }
    static isRequest(o) { return o instanceof Request; }
  }
  Request._postman_propertyName = 'Request';

  // bytesEmUTF8 conta quantos bytes um texto ocupa em UTF-8 sem alocá-los.
  function bytesEmUTF8(s) {
    s = String(s);
    let n = 0;
    for (let i = 0; i < s.length; i++) {
      const c = s.charCodeAt(i);
      if (c < 0x80) n += 1;
      else if (c < 0x800) n += 2;
      else if (c >= 0xd800 && c <= 0xdbff && i + 1 < s.length && (s.charCodeAt(i + 1) & 0xfc00) === 0xdc00) { n += 4; i++; }
      else n += 3;
    }
    return n;
  }

  // ---- A requisição que atravessa a fronteira ----
  //
  // paraOGo monta a forma de pm.request que volta para o Go. NÃO é o toJSON
  // das classes: aquele imita a SDK e devolve o que estiver lá, e o script pode
  // ter deixado qualquer coisa — um número no valor de um header, a URL como
  // texto, o corpo como objeto solto. Aqui cada campo é lido com desconfiança
  // e sai no tipo que o Go espera, para que uma atribuição descuidada vire uma
  // requisição coerente em vez de um erro de decodificação.
  const comoTexto = (v) => (ehNulo(v) ? '' : (ehTexto(v) ? v : (ehObjeto(v) && !ehFuncao(v.toString) ? '' : String(v))));
  const textoOuNulo = (v) => (ehNulo(v) ? null : comoTexto(v));
  const copiaSegura = (v) => { const j = emJSON(v); return j === undefined ? undefined : jsonParse(j); };

  function itensDe(lista, analisar) {
    if (lista instanceof PropertyList) return lista.all();
    if (Array.isArray(lista)) return lista;
    if (ehTexto(lista) && analisar) return analisar(lista);
    if (ehObjetoSimples(lista)) return Object.keys(lista).map((k) => ({key: k, value: lista[k]}));
    return [];
  }

  function parametrosParaOGo(lista, deFormulario) {
    return itensDe(lista, QueryParam.parse).filter(ehObjeto).map((p) => {
      const o = {key: textoOuNulo(p.key), value: ehObjeto(p.value) ? (emJSON(p.value) || '') : textoOuNulo(p.value)};
      if (p.disabled) o.disabled = true;
      if (deFormulario) {
        if (!ehNulo(p.type)) o.type = comoTexto(p.type);
        if (!ehNulo(p.contentType)) o.contentType = comoTexto(p.contentType);
        if (!ehNulo(p.fileName)) o.fileName = comoTexto(p.fileName);
        const src = copiaSegura(p.src);
        if (!ehNulo(src)) o.src = src;
      }
      return o;
    });
  }

  function urlParaOGo(valor) {
    const url = valor instanceof Url ? valor : new Url(ehObjeto(valor) ? valor : comoTexto(valor));
    const o = {raw: comoTexto(url.toString())};
    ['protocol', 'auth', 'host', 'port', 'path', 'hash'].forEach((k) => { const c = copiaSegura(url[k]); if (!ehNulo(c)) o[k] = c; });
    const query = parametrosParaOGo(url.query, false);
    if (query.length) o.query = query;
    const variaveis = itensDe(url.variables).filter(ehObjeto).map((v) => {
      const item = {key: comoTexto(v.key), value: copiaSegura(v instanceof Variable ? v.get() : v.value)};
      if (item.value === undefined) item.value = null;
      if (ehTexto(v.type) && v.type !== 'any') item.type = v.type;
      if (v.disabled) item.disabled = true;
      return item;
    });
    if (variaveis.length) o.variable = variaveis;
    return o;
  }

  function corpoParaOGo(valor) {
    if (ehNulo(valor)) return undefined;
    const corpo = valor instanceof RequestBody ? valor : new RequestBody(valor);
    if (!corpo.mode) return undefined;
    const o = {mode: comoTexto(corpo.mode)};
    if (corpo.mode === 'raw') o.raw = comoTexto(corpo.raw);
    if (corpo.mode === 'urlencoded') o.urlencoded = parametrosParaOGo(corpo.urlencoded, false);
    if (corpo.mode === 'formdata') o.formdata = parametrosParaOGo(corpo.formdata, true);
    ['file', 'graphql'].forEach((k) => { if (corpo.mode === k) { const c = copiaSegura(corpo[k]); if (!ehNulo(c)) o[k] = c; } });
    const opcoes = copiaSegura(corpo.options);
    if (ehObjeto(opcoes)) o.options = opcoes;
    if (corpo.disabled) o.disabled = true;
    return o;
  }

  function requestParaOGo(req) {
    const o = {method: ehNulo(req.method) || req.method === '' ? 'GET' : comoTexto(req.method), url: urlParaOGo(req.url)};
    const headers = itensDe(req.headers, Header.parse).filter(ehObjeto).map((h) => {
      const item = {key: comoTexto(h.key), value: comoTexto(h.value)};
      if (h.disabled) item.disabled = true;
      return item;
    });
    if (headers.length) o.header = headers;
    const corpo = corpoParaOGo(req.body);
    if (corpo) o.body = corpo;
    if (req.auth) {
      const auth = copiaSegura(req.auth instanceof RequestAuth ? req.auth.toJSON() : new RequestAuth(req.auth).toJSON());
      if (ehObjeto(auth) && Object.keys(auth).length) o.auth = auth;
    }
    return o;
  }
