
  // ---------------------------------------------------------------- asserções

  // AssertionError é o erro lançado por expect() quando uma asserção falha.
  // Mantém name, actual, expected e showDiff no formato esperado pelo relato
  // de testes e por scripts do usuário.
  class AssertionError extends Error {
    constructor(message, actual, expected) {
      super(message);
      this.name = 'AssertionError';
      this.actual = actual;
      this.expected = expected;
      this.showDiff = true;
    }
  }

  function inspecionarValor(v, vistos) {
    if (ehTexto(v)) return "'" + v + "'";
    if (v instanceof RegExp) return String(v);
    if (v === null || v === undefined || typeof v === 'number' || typeof v === 'boolean' || typeof v === 'bigint' || typeof v === 'symbol') {
      return String(v);
    }
    if (ehObjetoSimples(v)) {
      vistos = vistos || [];
      if (vistos.indexOf(v) >= 0) return '[Circular]';
      vistos.push(v);
      const ks = Object.keys(v);
      if (ks.length === 0) return '{}';
      return '{ ' + ks.map((k) => k + ': ' + inspecionarValor(v[k], vistos)).join(', ') + ' }';
    }
    return formatar(v, 1);
  }

  // eqlProfundo compara valores por estrutura com igualdade estrita de
  // primitivos (1 !== '1', NaN === NaN), tratando objetos simples com
  // protótipo null (ex.: querystring.parse) como iguais a literais {}.
  function eqlProfundo(a, b, vistos) {
    if (Object.is(a, b)) return true;
    if (!ehObjeto(a) || !ehObjeto(b)) return false;
    const protoA = Object.getPrototypeOf(a), protoB = Object.getPrototypeOf(b);
    const ambosSimples = (protoA === null || protoA === Object.prototype) && (protoB === null || protoB === Object.prototype);
    if (!ambosSimples && protoA !== protoB) return false;
    vistos = vistos || [];
    for (let i = 0; i < vistos.length; i++) if (vistos[i][0] === a && vistos[i][1] === b) return true;
    vistos.push([a, b]);
    if (a instanceof Date || b instanceof Date) return a instanceof Date && b instanceof Date && a.getTime() === b.getTime();
    if (a instanceof RegExp || b instanceof RegExp) return String(a) === String(b);
    if (a instanceof Map || b instanceof Map) {
      if (!(a instanceof Map && b instanceof Map) || a.size !== b.size) return false;
      for (const par of a) if (!b.has(par[0]) || !eqlProfundo(par[1], b.get(par[0]), vistos)) return false;
      return true;
    }
    if (a instanceof Set || b instanceof Set) {
      if (!(a instanceof Set && b instanceof Set) || a.size !== b.size) return false;
      for (const item of a) if (!b.has(item)) return false;
      return true;
    }
    if (ArrayBuffer.isView(a) || ArrayBuffer.isView(b)) {
      if (!(ArrayBuffer.isView(a) && ArrayBuffer.isView(b)) || a.length !== b.length) return false;
      for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
      return true;
    }
    if (Array.isArray(a) !== Array.isArray(b)) return false;
    const ka = Object.keys(a), kb = Object.keys(b);
    if (ka.length !== kb.length) return false;
    return ka.every((k) => tem(b, k) && eqlProfundo(a[k], b[k], vistos));
  }

  function formatarMensagem(modelo, atual, esperado, alvo) {
    return String(modelo)
      .replace(/#\{exp\}/g, () => inspecionarValor(esperado))
      .replace(/#\{act\}/g, () => inspecionarValor(atual))
      .replace(/#\{this\}/g, () => inspecionarValor(alvo));
  }

  // partesDoCaminho divide um caminho com pontos e colchetes (ex.: a.b[0].c,
  // a['b.c'], tags[1]) nos segmentos de chave.
  function partesDoCaminho(caminho) {
    const s = String(caminho);
    const partes = [];
    let i = 0;
    while (i < s.length) {
      const ch = s[i];
      if (ch === '.') {
        i++;
        continue;
      }
      if (ch === '[') {
        i++;
        if (i < s.length && (s[i] === "'" || s[i] === '"')) {
          const aspa = s[i++];
          let chave = '';
          while (i < s.length && s[i] !== aspa) {
            if (s[i] === '\\' && i + 1 < s.length) i++;
            chave += s[i++];
          }
          if (i < s.length && s[i] === aspa) i++;
          if (i < s.length && s[i] === ']') i++;
          partes.push(chave);
        } else {
          let chave = '';
          while (i < s.length && s[i] !== ']') chave += s[i++];
          if (i < s.length && s[i] === ']') i++;
          partes.push(chave);
        }
        continue;
      }
      let chave = '';
      while (i < s.length && s[i] !== '.' && s[i] !== '[') chave += s[i++];
      if (chave !== '') partes.push(chave);
    }
    return partes;
  }

  function temCaminho(obj, caminho) {
    const partes = Array.isArray(caminho) ? caminho : partesDoCaminho(caminho);
    if (partes.length === 0) return false;
    let cur = obj;
    for (let i = 0; i < partes.length; i++) {
      if (cur === null || (typeof cur !== 'object' && typeof cur !== 'function')) return false;
      if (!tem(cur, partes[i])) return false;
      cur = cur[partes[i]];
    }
    return true;
  }

  function lerCaminho(obj, caminho) {
    const partes = Array.isArray(caminho) ? caminho : partesDoCaminho(caminho);
    if (partes.length === 0) return undefined;
    let cur = obj;
    for (let i = 0; i < partes.length; i++) {
      if (cur === null || (typeof cur !== 'object' && typeof cur !== 'function')) return undefined;
      if (!tem(cur, partes[i])) return undefined;
      cur = cur[partes[i]];
    }
    return cur;
  }

  function tipoDe(v) {
    if (v === null) return 'null';
    if (v === undefined) return 'undefined';
    if (Array.isArray(v)) return 'array';
    if (v instanceof Date) return 'date';
    if (v instanceof RegExp) return 'regexp';
    if (v instanceof Map) return 'map';
    if (v instanceof Set) return 'set';
    if (v instanceof Error) return 'error';
    if (v instanceof Promise) return 'promise';
    const t = typeof v;
    if (t !== 'object') return t;
    return Object.prototype.toString.call(v).slice(8, -1).toLowerCase();
  }

  function tamanhoDe(v) {
    if (v instanceof Map || v instanceof Set) return v.size;
    if (ehObjeto(v) || ehTexto(v) || ehFuncao(v)) return v.length;
    return undefined;
  }

  function estaVazio(v) {
    if (ehTexto(v) || Array.isArray(v)) return v.length === 0;
    if (v instanceof Map || v instanceof Set) return v.size === 0;
    if (ehObjeto(v)) return Object.keys(v).length === 0;
    return false;
  }

  function encadeavel(self, metodo, antes) {
    const fn = function () {
      return metodo.apply(self, arguments);
    };
    return new Proxy(fn, {
      apply(target, thisArg, args) {
        return metodo.apply(self, args);
      },
      get(target, prop) {
        if (prop === 'then' || typeof prop === 'symbol') return undefined;
        if (antes) antes();
        const v = lerPropriedadeAssercao(self, prop);
        return ehFuncao(v) ? v.bind(self) : v;
      },
    });
  }

  function igualComFlag(self, a, b) {
    return self._deep ? eqlProfundo(a, b) : a === b;
  }

  function lerPropriedadeAssercao(self, prop) {
    if (typeof prop === 'symbol' || prop === 'then' || prop === 'valueOf' || prop === 'toString' || prop === 'inspect' || prop === 'constructor') {
      return Reflect.get(self, prop, self);
    }
    if (prop in self) {
      const v = self[prop];
      return v;
    }
    throw new Error('Invalid assertion property: ' + String(prop));
  }

  const CADEIAS_LINGUAGEM = ['to', 'be', 'been', 'is', 'that', 'which', 'and', 'has', 'have', 'with', 'at', 'of', 'same', 'but', 'does', 'still', 'also'];

  class Assertion {
    constructor(obj, msg) {
      this._obj = obj;
      this._msg = msg;
      this._not = false;
      this._deep = false;
      this._nested = false;
      this._own = false;
      this._all = false;
      this._any = false;
      this._include = false;
      this._proxy = new Proxy(this, {
        get(target, prop) {
          return lerPropriedadeAssercao(target, prop);
        },
      });
    }

    assert(expr, msg, negateMsg, expected, actual) {
      const ok = this._not ? !Boolean(expr) : Boolean(expr);
      if (ok) return this._proxy;
      const modelo = this._not ? negateMsg : msg;
      let texto = formatarMensagem(modelo, actual, expected, this._obj);
      if (this._msg !== undefined && this._msg !== null && String(this._msg) !== '') {
        texto = String(this._msg) + ': ' + texto;
      }
      throw new AssertionError(texto, actual, expected);
    }

    // Flags
    get not() { this._not = !this._not; return this._proxy; }
    get deep() { this._deep = true; return this._proxy; }
    get nested() { this._nested = true; return this._proxy; }
    get own() { this._own = true; return this._proxy; }
    get all() { this._all = true; return this._proxy; }
    get any() { this._any = true; return this._proxy; }

    // Igualdade
    equal(val) {
      const ok = igualComFlag(this, this._obj, val);
      return this.assert(
        ok,
        this._deep ? 'expected #{this} to deeply equal #{exp}' : 'expected #{this} to equal #{exp}',
        this._deep ? 'expected #{this} to not deeply equal #{exp}' : 'expected #{this} to not equal #{exp}',
        val,
        this._obj
      );
    }
    equals(val) { return this.equal(val); }
    eq(val) { return this.equal(val); }

    eql(val) {
      const ok = eqlProfundo(this._obj, val);
      return this.assert(
        ok,
        'expected #{this} to deeply equal #{exp}',
        'expected #{this} to not deeply equal #{exp}',
        val,
        this._obj
      );
    }
    eqls(val) { return this.eql(val); }

    // Tipo (encadeável para permitir .to.be.a('string') e .to.be.a.postmanResponse)
    get a() {
      return encadeavel(this, function (tipo) {
        const atual = tipoDe(this._obj);
        const esperado = String(tipo).toLowerCase();
        const artigo = 'aeiou'.indexOf(esperado[0]) >= 0 ? 'an ' : 'a ';
        return this.assert(
          atual === esperado,
          'expected #{this} to be ' + artigo + esperado,
          'expected #{this} not to be ' + artigo + esperado,
          esperado,
          atual
        );
      });
    }
    get an() { return this.a; }

    // Inclusão (encadeável para permitir .to.include(x) e .to.include.keys(...))
    get include() {
      return encadeavel(this, function (val) {
        const obj = this._obj;
        let ok = false;
        if (ehTexto(obj)) {
          ok = obj.indexOf(String(val)) >= 0;
        } else if (Array.isArray(obj)) {
          ok = obj.some((item) => igualComFlag(this, item, val));
        } else if (obj instanceof Set) {
          for (const item of obj) {
            if (igualComFlag(this, item, val)) { ok = true; break; }
          }
        } else if (ehObjeto(obj) && ehObjeto(val)) {
          ok = Object.keys(val).every((k) => tem(obj, k) && igualComFlag(this, obj[k], val[k]));
        } else if (ehObjeto(obj)) {
          ok = tem(obj, val);
        }
        return this.assert(
          ok,
          'expected #{this} to include #{exp}',
          'expected #{this} to not include #{exp}',
          val,
          obj
        );
      }, () => { this._include = true; });
    }
    get includes() { return this.include; }
    get contain() { return this.include; }
    get contains() { return this.include; }

    // Valores simples e verdade
    get ok() {
      if (Response.isResponse(this._obj)) {
        nomeado(this, 200, 'OK');
        return this._proxy;
      }
      return this.assert(Boolean(this._obj), 'expected #{this} to be truthy', 'expected #{this} to not be truthy', true, this._obj);
    }
    get true() { return this.assert(this._obj === true, 'expected #{this} to be true', 'expected #{this} to be false', true, this._obj); }
    get false() { return this.assert(this._obj === false, 'expected #{this} to be false', 'expected #{this} to be true', false, this._obj); }
    get null() { return this.assert(this._obj === null, 'expected #{this} to be null', 'expected #{this} not to be null', null, this._obj); }
    get undefined() { return this.assert(this._obj === undefined, 'expected #{this} to be undefined', 'expected #{this} not to be undefined', undefined, this._obj); }
    get NaN() { return this.assert(Number.isNaN(this._obj), 'expected #{this} to be NaN', 'expected #{this} not to be NaN', NaN, this._obj); }
    get exist() { return this.assert(!ehNulo(this._obj), 'expected #{this} to exist', 'expected #{this} to not exist', null, this._obj); }
    get empty() { return this.assert(estaVazio(this._obj), 'expected #{this} to be empty', 'expected #{this} not to be empty', null, this._obj); }

    // Comparações numéricas
    above(n) { return this.assert(this._obj > n, 'expected #{this} to be above #{exp}', 'expected #{this} to be at most #{exp}', n, this._obj); }
    gt(n) { return this.above(n); }
    least(n) { return this.assert(this._obj >= n, 'expected #{this} to be at least #{exp}', 'expected #{this} to be below #{exp}', n, this._obj); }
    gte(n) { return this.least(n); }
    below(n) { return this.assert(this._obj < n, 'expected #{this} to be below #{exp}', 'expected #{this} to be at least #{exp}', n, this._obj); }
    lt(n) { return this.below(n); }
    most(n) { return this.assert(this._obj <= n, 'expected #{this} to be at most #{exp}', 'expected #{this} to be above #{exp}', n, this._obj); }
    lte(n) { return this.most(n); }
    within(lo, hi) {
      return this.assert(
        this._obj >= lo && this._obj <= hi,
        'expected #{this} to be within ' + lo + '..' + hi,
        'expected #{this} to not be within ' + lo + '..' + hi,
        [lo, hi],
        this._obj
      );
    }
    closeTo(expected, delta) {
      const diff = Math.abs(this._obj - expected);
      return this.assert(
        diff <= delta,
        'expected #{this} to be close to #{exp} +/- ' + delta,
        'expected #{this} not to be close to #{exp} +/- ' + delta,
        expected,
        this._obj
      );
    }
    approximately(expected, delta) { return this.closeTo(expected, delta); }

    // Instância
    instanceof(ctor) {
      return this.assert(
        this._obj instanceof ctor,
        'expected #{this} to be an instance of ' + (ctor && ctor.name ? ctor.name : String(ctor)),
        'expected #{this} to not be an instance of ' + (ctor && ctor.name ? ctor.name : String(ctor)),
        ctor,
        this._obj
      );
    }
    instanceOf(ctor) { return this.instanceof(ctor); }

    // Propriedades
    property(name, val) {
      const obj = this._obj;
      const temProp = this._nested
        ? temCaminho(obj, name)
        : (obj !== null && (typeof obj === 'object' || typeof obj === 'function') && (this._own ? tem(obj, name) : (name in obj)));
      const propLabel = this._nested ? 'nested property ' + inspecionarValor(name) : (this._own ? 'own property ' + inspecionarValor(name) : 'property ' + inspecionarValor(name));
      this.assert(temProp, 'expected #{this} to have ' + propLabel, 'expected #{this} to not have ' + propLabel, name, obj);
      if (!temProp) return this._proxy;
      const atual = this._nested ? lerCaminho(obj, name) : obj[name];
      if (arguments.length >= 2) {
        this.assert(
          igualComFlag(this, atual, val),
          'expected #{this} to have ' + propLabel + ' of #{exp}, but got #{act}',
          'expected #{this} to not have ' + propLabel + ' of #{exp}',
          val,
          atual
        );
      }
      this._obj = atual;
      return this._proxy;
    }
    ownProperty(name, val) {
      const prev = this._own;
      this._own = true;
      try {
        return arguments.length >= 2 ? this.property(name, val) : this.property(name);
      } finally {
        this._own = prev;
      }
    }

    // Tamanho (encadeável para permitir .have.lengthOf(3) e .have.lengthOf.above(1))
    get lengthOf() {
      return encadeavel(this, function (n) {
        const len = tamanhoDe(this._obj);
        this.assert(typeof len === 'number', 'expected #{this} to have property length', 'expected #{this} to not have property length', null, this._obj);
        return this.assert(
          len === n,
          'expected #{this} to have a length of #{exp} but got #{act}',
          'expected #{this} to not have a length of #{exp}',
          n,
          len
        );
      }, () => {
        const len = tamanhoDe(this._obj);
        this.assert(typeof len === 'number', 'expected #{this} to have property length', 'expected #{this} to not have property length', null, this._obj);
        this._obj = len;
      });
    }
    get length() { return this.lengthOf; }

    // Regex e string
    match(re) {
      return this.assert(
        re instanceof RegExp ? re.test(this._obj) : String(this._obj).indexOf(String(re)) >= 0,
        'expected #{this} to match #{exp}',
        'expected #{this} not to match #{exp}',
        re,
        this._obj
      );
    }
    matches(re) { return this.match(re); }

    string(sub) {
      this.assert(ehTexto(this._obj), 'expected #{this} to be a string', 'expected #{this} not to be a string', 'string', tipoDe(this._obj));
      return this.assert(
        this._obj.indexOf(String(sub)) >= 0,
        'expected #{this} to contain #{exp}',
        'expected #{this} to not contain #{exp}',
        sub,
        this._obj
      );
    }

    // Chaves
    keys() {
      const obj = this._obj;
      if (!ehObjeto(obj) && !ehFuncao(obj)) {
        return this.assert(false, 'expected #{this} to be an object', 'expected #{this} not to be an object', 'object', tipoDe(obj));
      }
      let esperadas;
      if (arguments.length === 1 && Array.isArray(arguments[0])) {
        esperadas = arguments[0].map(String);
      } else if (arguments.length === 1 && ehObjeto(arguments[0])) {
        esperadas = Object.keys(arguments[0]);
      } else {
        esperadas = Array.prototype.slice.call(arguments).map(String);
      }
      const atuais = obj instanceof Map || obj instanceof Set ? Array.from(obj.keys()).map(String) : Object.keys(obj);
      const temChave = (k) => atuais.indexOf(k) >= 0;
      let ok;
      if (this._any) {
        ok = esperadas.some(temChave);
      } else if (this._include) {
        ok = esperadas.every(temChave);
      } else {
        ok = esperadas.length === atuais.length && esperadas.every(temChave);
      }
      const modo = this._any ? 'any keys ' : (this._include ? 'keys ' : 'all keys ');
      return this.assert(
        ok,
        'expected #{this} to have ' + modo + '#{exp}',
        'expected #{this} to not have ' + modo + '#{exp}',
        esperadas,
        atuais
      );
    }
    key() { return this.keys.apply(this, arguments); }

    // Exceções
    throw(errLike, msgLike) {
      const fn = this._obj;
      if (!ehFuncao(fn)) {
        throw new AssertionError('expected ' + inspecionarValor(fn) + ' to be a function', fn, 'function');
      }
      let ctor = null;
      let filtro = null;
      if (arguments.length === 1) {
        if (ehFuncao(errLike)) ctor = errLike;
        else if (errLike instanceof RegExp || ehTexto(errLike)) filtro = errLike;
      } else if (arguments.length >= 2) {
        if (ehFuncao(errLike)) ctor = errLike;
        if (msgLike instanceof RegExp || ehTexto(msgLike)) filtro = msgLike;
      }
      let lancou = false;
      let erro;
      try {
        fn();
      } catch (e) {
        lancou = true;
        erro = e;
      }
      if (!lancou) {
        return this.assert(false, 'expected #{this} to throw an error', 'expected #{this} to not throw an error', null, undefined);
      }
      let ok = true;
      if (ctor) ok = ok && (erro instanceof ctor);
      if (filtro !== null) {
        const texto = erro && erro.message !== undefined ? String(erro.message) : String(erro);
        ok = ok && (filtro instanceof RegExp ? filtro.test(texto) : texto.indexOf(filtro) >= 0);
      }
      return this.assert(
        ok,
        'expected #{this} to throw matching error but got #{act}',
        'expected #{this} to not throw matching error #{act}',
        filtro !== null ? filtro : ctor,
        erro
      );
    }
    throws(errLike, msgLike) { return this.throw(errLike, msgLike); }

    // Conjunto e predicado
    oneOf(list) {
      const ok = Array.isArray(list) && list.some((item) => this._obj === item);
      return this.assert(
        ok,
        'expected #{this} to be one of #{exp}',
        'expected #{this} to not be one of #{exp}',
        list,
        this._obj
      );
    }
    satisfy(fn) {
      return this.assert(
        Boolean(fn(this._obj)),
        'expected #{this} to satisfy #{exp}',
        'expected #{this} to not satisfy #{exp}',
        fn,
        this._obj
      );
    }
    satisfies(fn) { return this.satisfy(fn); }

    // --------------------------------------------------------- asserções Postman

    get postmanRequest() {
      return this.assert(Request.isRequest(this._obj), 'expecting a postman request object but got #{this}', 'not expecting a postman request object');
    }
    get postmanResponse() {
      return this.assert(Response.isResponse(this._obj), 'expecting a postman response object but got #{this}', 'not expecting a postman response object');
    }
    get postmanRequestOrResponse() {
      return this.assert(
        Request.isRequest(this._obj) || Response.isResponse(this._obj),
        'expecting a postman request or response object but got #{this}',
        'not expecting a postman request or response object'
      );
    }

    statusCodeClass(c) { return classeDeStatus(this, c); }
    get info() { return classeDeStatus(this, 1); }
    get success() { return classeDeStatus(this, 2); }
    get redirection() { return classeDeStatus(this, 3); }
    get clientError() { return classeDeStatus(this, 4); }
    get serverError() { return classeDeStatus(this, 5); }
    get error() {
      const r = exigirResposta(this);
      const c = Math.floor(r.code / 100);
      return this.assert(c === 4 || c === 5, 'expected response code to be 4XX or 5XX but found #{act}', 'expected response code to not be 4XX or 5XX', null, r.code);
    }

    statusCode(c) { return verificarCodigo(this, c); }
    statusReason(r) { return verificarRazao(this, String(r)); }
    // Número confere o código; qualquer outra coisa — inclusive '404' entre
    // aspas — confere o TEXTO do status. É uma pegadinha conhecida do Postman.
    status(v) {
      if (typeof v === 'number') return verificarCodigo(this, v);
      return verificarRazao(this, v);
    }

    get accepted() { return nomeado(this, 202, 'Accepted'); }
    get withoutContent() { return nomeado(this, 204, 'No Content'); }
    get badRequest() { return nomeado(this, 400, 'Bad Request'); }
    get unauthorized() { return nomeado(this, 401, 'Unauthorized'); }
    // A grafia britânica (`unauthorised`) é só um apelido: confere a mesma
    // razão padrão do 401 que a americana.
    get unauthorised() { return nomeado(this, 401, 'Unauthorized'); }
    get forbidden() { return nomeado(this, 403, 'Forbidden'); }
    get notFound() { return nomeado(this, 404, 'Not Found'); }
    get notAcceptable() { return nomeado(this, 406, 'Not Acceptable'); }
    get rateLimited() { return nomeado(this, 429, 'Too Many Requests'); }

    header(chave, valor) {
      const o = this._obj;
      new Assertion(o).postmanRequestOrResponse;
      const tipo = Request.isRequest(o) ? 'request' : 'response';
      const temHeader = o.headers.has(chave);
      this.assert(
        temHeader,
        'expected ' + tipo + " to have header with key '" + String(chave) + "'",
        'expected ' + tipo + " to not have header with key '" + String(chave) + "'",
        true,
        temHeader
      );
      if (arguments.length < 2) return this._proxy;
      const item = o.headers.one(chave);
      const atual = item ? item.value : undefined;
      return this.assert(
        atual === valor,
        "expected '" + String(chave) + "' " + tipo + ' header to be #{exp} but got #{act}',
        "expected '" + String(chave) + "' " + tipo + ' header to not be #{act}',
        valor,
        atual
      );
    }

    get withBody() { return comCorpo(this); }
    get json() { return ehJSON(this); }

    body(conteudo) {
      const r = exigirResposta(this);
      if (arguments.length === 0) return comCorpo(this);
      if (conteudo instanceof RegExp) {
        return this.assert(
          conteudo.exec(r.text()) !== null,
          'expected response body text to match #{exp} but got #{act}',
          'expected response body text #{act} to not match #{exp}',
          conteudo,
          r.text()
        );
      }
      if (ehObjeto(conteudo)) {
        const j = lerJSON(r);
        return this.assert(
          !j.erro && eqlProfundo(j.valor, conteudo),
          'expected response body json to equal #{exp} but got #{act}',
          'expected response body json to not equal #{exp} but got #{act}',
          conteudo,
          j.valor
        );
      }
      return this.assert(
        r.text() === conteudo,
        'expected response body to equal #{exp} but got #{act}',
        'expected response body to not equal #{exp}',
        conteudo,
        r.text()
      );
    }

    jsonBody(caminho, valor) {
      // Sem argumentos a pergunta é "é JSON?"; com caminho, "tem isto?"; com
      // caminho e valor, "isto vale aquilo?"; com um objeto, "o corpo é este?".
      if (arguments.length === 0) return ehJSON(this);
      const lido = lerJSON(exigirResposta(this));
      const corpo = lido.valor;
      if (!ehTexto(caminho)) {
        return this.assert(
          !lido.erro && eqlProfundo(corpo, caminho),
          'expected response body json to equal #{exp} but got #{act}',
          'expected response body json to not equal #{exp} but got #{act}',
          caminho,
          corpo
        );
      }
      if (arguments.length < 2) {
        return this.assert(
          temCaminho(corpo, caminho),
          'expected #{act} in response to contain property #{exp}',
          'expected #{act} in response to not contain property #{exp}',
          caminho,
          corpo
        );
      }
      const atual = lerCaminho(corpo, caminho);
      return this.assert(
        eqlProfundo(atual, valor),
        'expected response body json at "' + caminho + '" to contain #{exp} but got #{act}',
        'expected response body json at "' + caminho + '" to not contain #{exp} but got #{act}',
        valor,
        atual
      );
    }

    get responseTime() {
      return encadeavel(this, function (valor) {
        const t = exigirResposta(this).responseTime;
        this.assert(typeof t === 'number', 'expected response to have a valid response time but got #{act}', 'expected response to not have a valid response time but got #{act}', null, t);
        if (arguments.length) {
          return this.assert(t === valor, 'expected response time to equal #{exp} but got #{act}', 'expected response time to not equal #{exp} but got #{act}', valor, t);
        }
        return this._proxy;
      }, () => {
        this._obj = exigirResposta(this).responseTime;
      });
    }

    get responseSize() {
      return encadeavel(this, function (valor) {
        const t = exigirResposta(this).size();
        const s = (t.header || 0) + (t.body || 0);
        this.assert(typeof s === 'number', 'expected response to have a valid response size but got #{act}', 'expected response to not have a valid response size but got #{act}', null, s);
        if (arguments.length) {
          return this.assert(s === valor, 'expected response size to equal #{exp} but got #{act}', 'expected response size to not equal #{exp} but got #{act}', valor, s);
        }
        return this._proxy;
      }, () => {
        const t = exigirResposta(this).size();
        this._obj = (t.header || 0) + (t.body || 0);
      });
    }
  }

  for (let i = 0; i < CADEIAS_LINGUAGEM.length; i++) {
    Object.defineProperty(Assertion.prototype, CADEIAS_LINGUAGEM[i], {
      configurable: true,
      get() { return this._proxy; },
    });
  }

  function exigirResposta(a) {
    const o = a._obj;
    new Assertion(o).postmanResponse;
    return o;
  }

  function classeDeStatus(a, esperado) {
    const r = exigirResposta(a);
    const c = Math.floor(r.code / 100);
    return a.assert(c === esperado, 'expected response code to be #{exp}XX but found #{act}', 'expected response code to not be #{exp}XX', esperado, r.code);
  }

  function verificarCodigo(a, code) {
    const r = exigirResposta(a);
    return a.assert(r.code === Number(code), 'expected response to have status code #{exp} but got #{act}', 'expected response to not have status code #{act}', Number(code), r.code);
  }

  function verificarRazao(a, reason) {
    const r = exigirResposta(a);
    return a.assert(r.reason() === reason, 'expected response to have status reason #{exp} but got #{act}', 'expected response to not have status reason #{act}', reason, r.reason());
  }

  function nomeado(a, code, nome) {
    const r = exigirResposta(a);
    const esperada = nome.toUpperCase();
    const atual = String(r.reason()).toUpperCase();
    a.assert(atual === esperada, 'expected response to have status reason #{exp} but got #{act}', 'expected response to not have status reason #{act}', esperada, atual);
    return a.assert(Number(r.code) === code, 'expected response to have status code #{exp} but got #{act}', 'expected response to not have status code #{act}', code, Number(r.code));
  }

  function comCorpo(a) {
    const t = exigirResposta(a).text();
    return a.assert(ehTexto(t) && t.length > 0, 'expected response to have content in body', 'expected response to not have content in body');
  }

  function lerJSON(r) {
    try {
      return {valor: r.json()};
    } catch (e) {
      if (!e || e.name !== 'JSONError') throw e;
      return {erro: String(e.message).split('\n')[0]};
    }
  }

  function ehJSON(a) {
    const j = lerJSON(exigirResposta(a));
    a.assert(!j.erro, 'expected response body to be a valid json but got error ' + j.erro, 'expected response body not to be a valid json');
    return a._proxy;
  }

  function expect(val, msg) {
    return new Assertion(val, msg)._proxy;
  }
