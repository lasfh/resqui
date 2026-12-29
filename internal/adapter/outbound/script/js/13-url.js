
  // ---------------------------------------------------------------- URL

  // O ponto separa rótulos do host, menos dentro de {{...}}.
  const SEPARA_HOST = /\.(?![^{]*\}\})/;

  // codificarReservados protege só o que quebraria a própria query, e nunca o
  // que está dentro de {{...}}: a codificação de verdade é de quem envia.
  function codificarReservados(s, ehChave) {
    return String(s).split(/(\{\{[^{}]*\}\})/).map((p, i) => (i % 2 ? p
      : p.replace(/[&#]/g, (c) => (c === '&' ? '%26' : '%23')).replace(/=/g, ehChave ? '%3D' : '='))).join('');
  }

  class QueryParam {
    constructor(options) { this.key = null; this.value = null; aplicarBase(this, options); this.update(options); }
    update(p) {
      if (ehTexto(p)) p = QueryParam.parseSingle(p);
      if (!ehObjeto(p)) return;
      this.key = ehNulo(p.key) ? null : p.key;
      this.value = p.value === undefined ? null : p.value;
      if ('disabled' in p) this.disabled = Boolean(p.disabled);
      if ('system' in p) this.system = p.system;
    }
    valueOf() { return ehTexto(this.value) ? this.value : ''; }
    toString() { return QueryParam.unparseSingle(this); }
    toJSON() {
      const o = {key: this.key, value: this.value};
      if (this.disabled) o.disabled = true;
      if (!ehNulo(this.description)) o.description = this.description;
      return o;
    }
    // "a" e "a=" são coisas diferentes: sem o sinal o valor é null, com ele é ''.
    // Um trecho vazio no meio (`a=1&&b=2`) vira um parâmetro sem chave nem
    // valor, para que a URL remontada seja a mesma.
    static parseSingle(p, i, todos) {
      if (p === '' && typeof i === 'number' && Array.isArray(todos) && i !== todos.length - 1) return {key: null, value: null};
      const igual = ehTexto(p) ? p.indexOf('=') : -1;
      return igual < 0 ? {key: ehTexto(p) ? p : '', value: null} : {key: p.slice(0, igual), value: p.slice(igual + 1)};
    }
    static parse(q) { return ehTexto(q) ? q.split('&').map(QueryParam.parseSingle) : []; }
    static unparseSingle(o) {
      if (!ehObjeto(o)) return '';
      let s = ehTexto(o.key) ? codificarReservados(o.key, true) : '';
      if (ehTexto(o.value)) s += '=' + codificarReservados(o.value, false);
      return s;
    }
    static unparse(params) {
      if (!params) return '';
      if (!Array.isArray(params) && !(params instanceof PropertyList)) {
        return ehObjeto(params) ? Object.keys(params).map((k) => QueryParam.unparseSingle({key: k, value: params[k]})).join('&') : '';
      }
      const lista = params instanceof PropertyList ? params.all() : params;
      return lista.filter((p) => p && p.disabled !== true).map(QueryParam.unparseSingle).join('&');
    }
  }
  QueryParam._postman_propertyName = 'QueryParam';
  QueryParam._postman_propertyIndexKey = 'key';
  QueryParam._postman_propertyAllowsMultipleValues = true;

  class Url {
    constructor(options) { aplicarBase(this, options); this.update(options); }

    // parse decompõe o texto de uma URL sem interpretá-lo: variáveis
    // ({{baseUrl}}) e variáveis de caminho (:id) ficam como estão, porque só
    // serão resolvidas na hora do envio.
    static parse(bruta) {
      let s = String(bruta).replace(/^\s+/, '');
      const out = {raw: s};
      let i = s.indexOf('#'); if (i >= 0) { out.hash = s.slice(i + 1); s = s.slice(0, i); }
      i = s.indexOf('?'); if (i >= 0) { out.query = QueryParam.parse(s.slice(i + 1)); s = s.slice(0, i); }
      const m = /^([^:\/?#]+):\/\//.exec(s); if (m) { out.protocol = m[1]; s = s.slice(m[0].length); }
      i = s.indexOf('/'); let autoridade = s;
      if (i >= 0) { autoridade = s.slice(0, i); const p = s.slice(i + 1); out.path = p === '' ? [''] : p.split('/'); }
      i = autoridade.lastIndexOf('@');
      if (i >= 0) {
        const cred = autoridade.slice(0, i); const dp = cred.indexOf(':');
        out.auth = dp < 0 ? {user: cred, password: undefined} : {user: cred.slice(0, dp), password: cred.slice(dp + 1)};
        autoridade = autoridade.slice(i + 1);
      }
      // A porta é o que vem depois do último ":", fora dos colchetes de um IPv6.
      const porta = /^(\[[^\]]*\]|[^\[]*):(\d*|\{\{[^{}]+\}\})$/.exec(autoridade);
      if (porta) { autoridade = porta[1]; if (porta[2] !== '') out.port = porta[2]; }
      if (autoridade) out.host = autoridade.charAt(0) === '[' ? [autoridade] : autoridade.split(SEPARA_HOST);
      const vistos = [];
      (out.path || []).forEach((seg) => {
        if (seg.charAt(0) !== ':' || seg.length < 2) return;
        const chave = seg.slice(1).split('.')[0];
        if (chave && vistos.indexOf(chave) < 0) vistos.push(chave);
      });
      if (vistos.length) out.variable = vistos.map((key) => ({key}));
      return out;
    }

    update(url) {
      let o = ehTexto(url) ? Url.parse(url) : (ehObjeto(url) ? url : {});
      // Um objeto que só traz `raw` (mais, talvez, a query e as variáveis de
      // caminho) é a forma curta que o Go manda: o texto é decomposto aqui, e
      // as listas que vieram prontas valem no lugar das deduzidas.
      if (ehTexto(o.raw) && ehNulo(o.host) && ehNulo(o.path) && ehNulo(o.protocol)) {
        const partes = Url.parse(o.raw);
        if (!ehNulo(o.query)) partes.query = o.query;
        const dadas = o.variable || o.variables;
        if (Array.isArray(dadas)) {
          const nomes = dadas.map((v) => ehObjeto(v) && (ehNulo(v.key) ? v.id : v.key));
          partes.variable = dadas.concat((partes.variable || []).filter((v) => nomes.indexOf(v.key) < 0));
        }
        o = partes;
      }
      this.auth = o.auth; this.protocol = o.protocol; this.port = o.port; this.hash = o.hash;
      this.host = ehTexto(o.host) ? o.host.split(SEPARA_HOST) : o.host;
      let path = o.path;
      if (ehTexto(path)) { path = path.replace(/^\//, ''); path = path ? path.split('/') : undefined; }
      this.path = path;
      let query = o.query;
      if (ehTexto(query)) query = QueryParam.parse(query);
      else if (ehObjetoSimples(query)) query = Object.keys(query).map((k) => ({key: k, value: query[k]}));
      this.query = new PropertyList(QueryParam, this, query || []);
      let variaveis = o.variable || o.variables;
      if (variaveis instanceof PropertyList) variaveis = variaveis.toJSON();
      if (Array.isArray(variaveis)) variaveis = variaveis.map((v) => (ehObjeto(v) && ehNulo(v.key) && !ehNulo(v.id) ? Object.assign({}, v, {key: v.id}) : v));
      this.variables = new VariableList(this, variaveis || []);
    }

    getHost() { return !this.host ? '' : (Array.isArray(this.host) ? this.host.join('.') : String(this.host)); }

    // getPath resolve as variáveis de caminho (`:id`), mantendo o sufixo depois
    // do ponto (`:id.json`). Sem valor, o segmento fica como está.
    getPath(options) {
      const cru = options === true || (ehObjeto(options) && options.unresolved);
      if (!this.path) return '/';
      const segs = Array.isArray(this.path) ? this.path : [String(this.path)];
      if (cru) return '/' + segs.join('/');
      return '/' + segs.map((seg) => {
        if (!ehTexto(seg) || seg.charAt(0) !== ':' || seg.length < 2) return seg;
        const ponto = seg.indexOf('.');
        let v = this.variables.one(seg.slice(1));
        let sufixo = '';
        if (!v && ponto > 1) { v = this.variables.one(seg.slice(1, ponto)); sufixo = seg.slice(ponto); }
        const valor = v ? v.valueOf() : undefined;
        return ehTexto(valor) ? valor + sufixo : (typeof valor === 'number' || typeof valor === 'boolean' ? String(valor) + sufixo : seg);
      }).join('/');
    }
    getQueryString() { return this.query && this.query.count() ? QueryParam.unparse(this.query.all()) : ''; }
    getPathWithQuery() { const q = this.getQueryString(); return this.getPath() + (q ? '?' + q : ''); }
    getRemote(options) {
      const forcar = options === true || (ehObjeto(options) && options.forcePort);
      const host = this.getHost();
      let porta = !ehNulo(this.port) && this.port !== '' ? String(this.port) : '';
      if (!porta && forcar) porta = this.protocol === 'https' ? '443' : '80';
      return porta ? host + ':' + porta : host;
    }
    getRaw() { throw new Error('`Url#getRaw` has been discontinued, use `Url#toString` instead.'); }
    getOAuth1BaseUrl() {
      const protocolo = this.protocol || 'http';
      let porta = !ehNulo(this.port) && this.port !== '' ? String(this.port) : '';
      if ((porta === '80' && protocolo === 'http') || (porta === '443' && protocolo === 'https')) porta = '';
      return protocolo + '://' + this.getHost().toLowerCase() + (porta ? ':' + porta : '') + this.getPath();
    }
    toString(forceProtocol) {
      let s = '';
      let protocolo = this.protocol;
      if (forceProtocol && !protocolo) protocolo = 'http';
      if (protocolo) s += /:\/\/$/.test(protocolo) ? protocolo : protocolo + '://';
      if (this.auth) {
        let cred;
        if (ehTexto(this.auth.user)) cred = this.auth.user;
        if (ehTexto(this.auth.password)) cred = (cred === undefined ? '' : cred) + ':' + this.auth.password;
        if (ehTexto(cred)) s += cred + '@';
      }
      if (this.host) s += this.getHost();
      if (!ehNulo(this.port) && this.port !== '') s += ':' + String(this.port);
      if (this.path) s += this.getPath();
      if (this.query && this.query.count()) {
        const q = this.getQueryString();
        // Query vazia com algum parâmetro ligado (`http://host?`) mantém o "?";
        // com todos desligados, some.
        if (q !== '' || this.query.find((p) => !(p && p.disabled))) s += '?' + q;
      }
      if (ehTexto(this.hash)) s += '#' + this.hash;
      return s;
    }
    addQueryParams(params) { this.query.populate(ehTexto(params) ? QueryParam.parse(params) : params); }
    removeQueryParams(params) {
      const nomes = (Array.isArray(params) ? params : [params]).map((p) => (ehObjeto(p) && p.key ? p.key : p));
      this.query.remove((p) => nomes.indexOf(p.key) >= 0);
    }
    toJSON() {
      const o = {raw: this.toString()};
      ['protocol', 'auth', 'host', 'port', 'path', 'hash'].forEach((k) => { if (!ehNulo(this[k])) o[k] = this[k]; });
      if (this.query && this.query.count()) o.query = this.query.toJSON();
      if (this.variables && this.variables.count()) o.variable = this.variables.toJSON();
      return o;
    }
    static isUrl(o) { return o instanceof Url; }
  }
  Url._postman_propertyName = 'Url';
