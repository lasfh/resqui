
  // ---------------------------------------------------------------- require

  // igualProfundo compara dois valores por estrutura; `estrito` separa 1 de '1'
  // e confere o protótipo, como o deepStrictEqual do Node.
  function igualProfundo(a, b, estrito, vistos) {
    if (estrito ? Object.is(a, b) : (a == b || (a !== a && b !== b))) return true; // eslint-disable-line eqeqeq
    if (!ehObjeto(a) || !ehObjeto(b)) return false;
    if (estrito && Object.getPrototypeOf(a) !== Object.getPrototypeOf(b)) return false;
    vistos = vistos || [];
    for (const par of vistos) if (par[0] === a && par[1] === b) return true;
    vistos.push([a, b]);
    if (a instanceof Date || b instanceof Date) return a instanceof Date && b instanceof Date && a.getTime() === b.getTime();
    if (a instanceof RegExp || b instanceof RegExp) return String(a) === String(b);
    if (a instanceof Map || b instanceof Map) {
      if (!(a instanceof Map && b instanceof Map) || a.size !== b.size) return false;
      for (const par of a) if (!b.has(par[0]) || !igualProfundo(par[1], b.get(par[0]), estrito, vistos)) return false;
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
    return ka.every((k) => tem(b, k) && igualProfundo(a[k], b[k], estrito, vistos));
  }

  function moduloUtil() {
    const inspect = (v) => formatar(v, 1);
    function format(modelo) {
      const args = Array.prototype.slice.call(arguments, 1);
      if (!ehTexto(modelo)) return Array.prototype.map.call(arguments, (a) => (ehTexto(a) ? a : inspect(a))).join(' ');
      let i = 0;
      const texto = modelo.replace(/%[sdifjoO%]/g, (m) => {
        if (m === '%%') return '%';
        if (i >= args.length) return m;
        const a = args[i++];
        if (m === '%s') return ehObjeto(a) ? inspect(a) : String(a);
        if (m === '%d') return typeof a === 'bigint' ? a + 'n' : String(Number(a));
        if (m === '%i') return String(parseInt(a, 10));
        if (m === '%f') return String(parseFloat(a));
        if (m === '%j') { const j = emJSON(a); return j === undefined ? '[Circular]' : j; }
        return inspect(a);
      });
      return [texto].concat(args.slice(i).map((a) => (ehTexto(a) ? a : inspect(a)))).join(' ');
    }
    const util = {
      format, inspect,
      inherits(filho, pai) {
        if (!ehFuncao(filho) || !ehFuncao(pai)) throw new TypeError(traduzir('inheritsSemConstrutores'));
        Object.defineProperty(filho, 'super_', {value: pai, writable: true, configurable: true});
        Object.setPrototypeOf(filho.prototype, pai.prototype);
      },
      promisify(fn) {
        if (!ehFuncao(fn)) throw new TypeError(traduzir('promisifySemFuncao'));
        return function () {
          const args = Array.prototype.slice.call(arguments);
          return new Promise((ok, falha) => fn.apply(this, args.concat([(err, valor) => (err ? falha(err) : ok(valor))])));
        };
      },
      callbackify(fn) {
        return function () {
          const args = Array.prototype.slice.call(arguments);
          const cb = args.pop();
          fn.apply(this, args).then((v) => cb(null, v), (e) => cb(e || new Error(traduzir('rejeitadaSemMotivo'))));
        };
      },
      deprecate: (fn) => fn,
      isDeepStrictEqual: (a, b) => igualProfundo(a, b, true),
      isArray: Array.isArray,
      isBoolean: (v) => typeof v === 'boolean', isNull: (v) => v === null, isNullOrUndefined: ehNulo,
      isNumber: (v) => typeof v === 'number', isString: ehTexto, isSymbol: (v) => typeof v === 'symbol',
      isUndefined: (v) => v === undefined, isRegExp: (v) => v instanceof RegExp, isObject: ehObjeto,
      isDate: (v) => v instanceof Date, isError: (v) => v instanceof Error, isFunction: ehFuncao,
      isPrimitive: (v) => !ehObjeto(v) && !ehFuncao(v),
      isBuffer: (v) => global.Buffer.isBuffer(v),
      TextEncoder: global.TextEncoder, TextDecoder: global.TextDecoder,
    };
    util.types = {isDate: util.isDate, isRegExp: util.isRegExp, isNativeError: util.isError, isPromise: (v) => v instanceof Promise, isMap: (v) => v instanceof Map, isSet: (v) => v instanceof Set, isTypedArray: (v) => ArrayBuffer.isView(v) && !(v instanceof DataView), isArrayBuffer: (v) => v instanceof ArrayBuffer, isUint8Array: (v) => v instanceof Uint8Array};
    return util;
  }

  // O módulo `path` do Node na variante POSIX. Não toca disco nenhum: é só
  // manipulação de texto, e `resolve` parte de "/" porque não existe diretório
  // de trabalho dentro do sandbox.
  function moduloPath() {
    const normalizarPartes = (partes, absoluto) => {
      const out = [];
      partes.forEach((p) => {
        if (!p || p === '.') return;
        if (p === '..') { if (out.length && out[out.length - 1] !== '..') out.pop(); else if (!absoluto) out.push('..'); } else out.push(p);
      });
      return out;
    };
    const exigirTexto = (v, nome) => { if (!ehTexto(v)) throw new TypeError('The "' + nome + '" argument must be of type string.'); return v; };
    const path = {
      sep: '/', delimiter: ':',
      normalize(p) {
        exigirTexto(p, 'path');
        if (!p) return '.';
        const absoluto = p.charAt(0) === '/', final = p.charAt(p.length - 1) === '/';
        let s = normalizarPartes(p.split('/'), absoluto).join('/');
        if (!s && !absoluto) s = '.';
        if (s && final) s += '/';
        return (absoluto ? '/' : '') + s;
      },
      join() {
        const partes = Array.prototype.filter.call(arguments, (p) => exigirTexto(p, 'path') !== '');
        return partes.length ? path.normalize(partes.join('/')) : '.';
      },
      resolve() {
        let resolvido = '';
        for (let i = arguments.length - 1; i >= 0 && resolvido.charAt(0) !== '/'; i--) {
          const p = exigirTexto(arguments[i], 'path');
          if (p) resolvido = p + (resolvido ? '/' + resolvido : '');
        }
        return '/' + normalizarPartes(resolvido.split('/'), true).join('/');
      },
      isAbsolute: (p) => exigirTexto(p, 'path').charAt(0) === '/',
      dirname(p) {
        exigirTexto(p, 'path');
        if (!p) return '.';
        const semFinal = p.length > 1 ? p.replace(/\/+$/, '') : p;
        const i = semFinal.lastIndexOf('/');
        if (i < 0) return '.';
        return i === 0 ? '/' : semFinal.slice(0, i).replace(/\/+$/, '') || '/';
      },
      basename(p, ext) {
        exigirTexto(p, 'path');
        let base = p.replace(/\/+$/, '');
        base = base.slice(base.lastIndexOf('/') + 1);
        if (ehTexto(ext) && ext && base !== ext && base.slice(-ext.length) === ext) base = base.slice(0, -ext.length);
        return base;
      },
      extname(p) {
        const base = path.basename(p);
        const i = base.lastIndexOf('.');
        return i <= 0 ? '' : base.slice(i);
      },
      relative(de, para) {
        const a = path.resolve(de).split('/').filter(Boolean), b = path.resolve(para).split('/').filter(Boolean);
        let comum = 0;
        while (comum < a.length && comum < b.length && a[comum] === b[comum]) comum++;
        return a.slice(comum).map(() => '..').concat(b.slice(comum)).join('/');
      },
      parse(p) {
        exigirTexto(p, 'path');
        const base = path.basename(p), ext = path.extname(p);
        const dir = path.dirname(p);
        return {root: p.charAt(0) === '/' ? '/' : '', dir: dir === '.' && p.indexOf('/') < 0 ? '' : dir, base, ext, name: ext ? base.slice(0, -ext.length) : base};
      },
      format(o) {
        if (!ehObjeto(o)) throw new TypeError('The "pathObject" argument must be of type object.');
        const dir = o.dir || o.root || '', base = o.base || (o.name || '') + (o.ext || '');
        return !dir ? base : (dir === o.root ? dir + base : dir + '/' + base);
      },
    };
    path.posix = path;
    return path;
  }

  function moduloEvents() {
    class EventEmitter {
      constructor() { oculto(this, '_eventos', new Map()); oculto(this, '_maximo', EventEmitter.defaultMaxListeners); }
      _lista(nome) { if (!this._eventos.has(nome)) this._eventos.set(nome, []); return this._eventos.get(nome); }
      _adicionar(nome, fn, umaVez, naFrente) {
        if (!ehFuncao(fn)) throw new TypeError('The "listener" argument must be of type function.');
        const item = {fn, umaVez: Boolean(umaVez)};
        if (naFrente) this._lista(nome).unshift(item); else this._lista(nome).push(item);
        return this;
      }
      on(nome, fn) { return this._adicionar(nome, fn, false, false); }
      addListener(nome, fn) { return this._adicionar(nome, fn, false, false); }
      once(nome, fn) { return this._adicionar(nome, fn, true, false); }
      prependListener(nome, fn) { return this._adicionar(nome, fn, false, true); }
      prependOnceListener(nome, fn) { return this._adicionar(nome, fn, true, true); }
      off(nome, fn) { return this.removeListener(nome, fn); }
      removeListener(nome, fn) {
        const lista = this._eventos.get(nome);
        if (!lista) return this;
        for (let i = lista.length - 1; i >= 0; i--) if (lista[i].fn === fn) { lista.splice(i, 1); break; }
        if (!lista.length) this._eventos.delete(nome);
        return this;
      }
      removeAllListeners(nome) { if (arguments.length) this._eventos.delete(nome); else this._eventos.clear(); return this; }
      emit(nome) {
        const lista = this._eventos.get(nome);
        const args = Array.prototype.slice.call(arguments, 1);
        if (!lista || !lista.length) {
          // Como no Node: um 'error' que ninguém escuta vira exceção.
          if (nome === 'error') throw (args[0] instanceof Error ? args[0] : new Error('Unhandled error.' + (args.length ? ' (' + String(args[0]) + ')' : '')));
          return false;
        }
        lista.slice().forEach((item) => {
          if (item.umaVez) this.removeListener(nome, item.fn);
          item.fn.apply(this, args);
        });
        return true;
      }
      listeners(nome) { return (this._eventos.get(nome) || []).map((i) => i.fn); }
      rawListeners(nome) { return this.listeners(nome); }
      listenerCount(nome) { return (this._eventos.get(nome) || []).length; }
      eventNames() { return Array.from(this._eventos.keys()); }
      setMaxListeners(n) { this._maximo = n; return this; }
      getMaxListeners() { return this._maximo; }
    }
    EventEmitter.defaultMaxListeners = 10;
    EventEmitter.EventEmitter = EventEmitter;
    EventEmitter.once = (emissor, nome) => new Promise((ok, falha) => {
      const aoErro = (e) => { emissor.removeListener(nome, aoEvento); falha(e); };
      const aoEvento = function () { emissor.removeListener('error', aoErro); ok(Array.prototype.slice.call(arguments)); };
      emissor.once(nome, aoEvento);
      if (nome !== 'error') emissor.once('error', aoErro);
    });
    return EventEmitter;
  }

  function moduloAssert() {
    class AssertionError extends Error {
      constructor(o) {
        o = ehObjeto(o) ? o : {};
        super(ehTexto(o.message) ? o.message : formatar(o.actual, 1) + ' ' + (o.operator || '==') + ' ' + formatar(o.expected, 1));
        this.name = 'AssertionError';
        this.code = 'ERR_ASSERTION';
        this.actual = o.actual; this.expected = o.expected; this.operator = o.operator;
        this.generatedMessage = !ehTexto(o.message);
      }
    }
    const falhar = (atual, esperado, mensagem, operador) => {
      if (mensagem instanceof Error) throw mensagem;
      throw new AssertionError({message: mensagem, actual: atual, expected: esperado, operator: operador});
    };
    const lancou = (fn) => { try { fn(); } catch (e) { return {erro: e}; } return null; };
    // casaErro confere o erro lançado contra o que throws/rejects esperava: uma
    // classe, uma regex sobre o texto, um objeto-modelo ou uma função.
    const casaErro = (erro, esperado) => {
      if (esperado === undefined) return true;
      if (esperado instanceof RegExp) return esperado.test(String(erro));
      if (ehFuncao(esperado)) return esperado.prototype !== undefined && erro instanceof esperado ? true : (Error.isPrototypeOf(esperado) ? false : esperado.call({}, erro) === true);
      if (ehObjeto(esperado)) return Object.keys(esperado).every((k) => (esperado[k] instanceof RegExp && ehTexto(erro[k]) ? esperado[k].test(erro[k]) : igualProfundo(erro[k], esperado[k], true)));
      return false;
    };
    const assert = function assert(valor, mensagem) { if (!valor) falhar(valor, true, mensagem, '=='); };
    Object.assign(assert, {
      AssertionError,
      ok: (valor, mensagem) => { if (!valor) falhar(valor, true, mensagem, '=='); },
      fail: (mensagem) => falhar(undefined, undefined, mensagem === undefined ? 'Failed' : mensagem, 'fail'),
      equal: (a, b, m) => { if (!(a == b || (a !== a && b !== b))) falhar(a, b, m, '=='); }, // eslint-disable-line eqeqeq
      notEqual: (a, b, m) => { if (a == b) falhar(a, b, m, '!='); }, // eslint-disable-line eqeqeq
      strictEqual: (a, b, m) => { if (!Object.is(a, b)) falhar(a, b, m, 'strictEqual'); },
      notStrictEqual: (a, b, m) => { if (Object.is(a, b)) falhar(a, b, m, 'notStrictEqual'); },
      deepEqual: (a, b, m) => { if (!igualProfundo(a, b, false)) falhar(a, b, m, 'deepEqual'); },
      notDeepEqual: (a, b, m) => { if (igualProfundo(a, b, false)) falhar(a, b, m, 'notDeepEqual'); },
      deepStrictEqual: (a, b, m) => { if (!igualProfundo(a, b, true)) falhar(a, b, m, 'deepStrictEqual'); },
      notDeepStrictEqual: (a, b, m) => { if (igualProfundo(a, b, true)) falhar(a, b, m, 'notDeepStrictEqual'); },
      match: (texto, regex, m) => { if (!ehTexto(texto) || !regex.test(texto)) falhar(texto, regex, m, 'match'); },
      doesNotMatch: (texto, regex, m) => { if (ehTexto(texto) && regex.test(texto)) falhar(texto, regex, m, 'doesNotMatch'); },
      ifError: (valor) => { if (!ehNulo(valor)) throw (valor instanceof Error ? valor : new AssertionError({message: 'ifError got unwanted exception: ' + formatar(valor, 1), actual: valor, operator: 'ifError'})); },
      throws(fn, esperado, mensagem) {
        if (ehTexto(esperado)) { mensagem = esperado; esperado = undefined; }
        const r = lancou(fn);
        if (!r) falhar(undefined, esperado, mensagem === undefined ? 'Missing expected exception.' : mensagem, 'throws');
        if (!casaErro(r.erro, esperado)) throw r.erro;
      },
      doesNotThrow(fn, esperado, mensagem) {
        if (ehTexto(esperado)) { mensagem = esperado; esperado = undefined; }
        const r = lancou(fn);
        if (r) falhar(r.erro, esperado, mensagem === undefined ? 'Got unwanted exception.' : mensagem, 'doesNotThrow');
      },
      rejects(promessa, esperado, mensagem) {
        if (ehTexto(esperado)) { mensagem = esperado; esperado = undefined; }
        return Promise.resolve().then(() => (ehFuncao(promessa) ? promessa() : promessa)).then(
          () => falhar(undefined, esperado, mensagem === undefined ? 'Missing expected rejection.' : mensagem, 'rejects'),
          (e) => { if (e instanceof AssertionError && e.operator === 'rejects') throw e; if (!casaErro(e, esperado)) throw e; });
      },
      doesNotReject(promessa, esperado, mensagem) {
        if (ehTexto(esperado)) { mensagem = esperado; esperado = undefined; }
        return Promise.resolve().then(() => (ehFuncao(promessa) ? promessa() : promessa)).then(() => undefined,
          (e) => falhar(e, esperado, mensagem === undefined ? 'Got unwanted rejection.' : mensagem, 'doesNotReject'));
      },
    });
    assert.strict = assert;
    return assert;
  }

  function moduloQuerystring() {
    const escapar = (s) => encodeURIComponent(ehFuncao(String(s).toWellFormed) ? String(s).toWellFormed() : String(s));
    const desescapar = (s) => { try { return decodeURIComponent(s); } catch (e) { return s; } };
    const emTextoSimples = (v) => (ehTexto(v) ? v : (typeof v === 'number' && isFinite(v) ? String(v) : (typeof v === 'boolean' || typeof v === 'bigint' ? String(v) : '')));
    const qs = {
      escape: escapar, unescape: desescapar,
      stringify(obj, sep, eq, opcoes) {
        sep = sep || '&'; eq = eq || '=';
        const codificar = opcoes && ehFuncao(opcoes.encodeURIComponent) ? opcoes.encodeURIComponent : escapar;
        if (!ehObjeto(obj)) return '';
        return Object.keys(obj).map((k) => {
          const chave = codificar(emTextoSimples(k)) + eq;
          return Array.isArray(obj[k]) ? obj[k].map((v) => chave + codificar(emTextoSimples(v))).join(sep) : chave + codificar(emTextoSimples(obj[k]));
        }).filter(Boolean).join(sep);
      },
      parse(texto, sep, eq, opcoes) {
        sep = sep || '&'; eq = eq || '=';
        const out = Object.create(null);
        if (!ehTexto(texto) || !texto) return out;
        const decodificar = opcoes && ehFuncao(opcoes.decodeURIComponent) ? opcoes.decodeURIComponent : desescapar;
        const maximo = opcoes && typeof opcoes.maxKeys === 'number' ? opcoes.maxKeys : 1000;
        let pares = texto.split(sep);
        if (maximo > 0 && pares.length > maximo) pares = pares.slice(0, maximo);
        pares.forEach((par) => {
          if (!par) return;
          const i = par.indexOf(eq);
          const k = decodificar((i < 0 ? par : par.slice(0, i)).replace(/\+/g, ' '));
          const v = i < 0 ? '' : decodificar(par.slice(i + eq.length).replace(/\+/g, ' '));
          if (!(k in out)) out[k] = v; else if (Array.isArray(out[k])) out[k].push(v); else out[k] = [out[k], v];
        });
        return out;
      },
    };
    qs.encode = qs.stringify;
    qs.decode = qs.parse;
    return qs;
  }

  // O módulo `url` do Node: as classes do padrão e a API antiga (parse, format,
  // resolve), que ainda aparece em scripts. A API antiga não normaliza nada —
  // só reparte o texto.
  function moduloUrl() {
    const qs = moduloQuerystring();
    const classes = obterClassesDeURL();
    function parse(texto, comQuery) {
      if (!ehTexto(texto)) throw new TypeError('The "url" argument must be of type string.');
      const o = {protocol: null, slashes: null, auth: null, host: null, port: null, hostname: null, hash: null, search: null, query: null, pathname: null, path: null, href: texto};
      let s = texto.trim();
      let i = s.indexOf('#'); if (i >= 0) { o.hash = s.slice(i); s = s.slice(0, i); }
      i = s.indexOf('?'); if (i >= 0) { o.search = s.slice(i); o.query = s.slice(i + 1); s = s.slice(0, i); }
      if (comQuery) o.query = qs.parse(o.query || '');
      const m = /^([a-zA-Z][a-zA-Z0-9+.\-]*:)/.exec(s);
      if (m) { o.protocol = m[1].toLowerCase(); s = s.slice(m[1].length); }
      if (s.slice(0, 2) === '//') {
        o.slashes = true; s = s.slice(2);
        let fim = s.indexOf('/'); if (fim < 0) fim = s.length;
        let autoridade = s.slice(0, fim); s = s.slice(fim);
        const arroba = autoridade.lastIndexOf('@');
        if (arroba >= 0) { o.auth = desescaparSeguro(autoridade.slice(0, arroba)); autoridade = autoridade.slice(arroba + 1); }
        const porta = /:(\d*)$/.exec(autoridade);
        if (porta) { if (porta[1]) o.port = porta[1]; autoridade = autoridade.slice(0, -porta[0].length); }
        o.hostname = autoridade.toLowerCase();
        o.host = o.hostname + (o.port ? ':' + o.port : '');
        if (!s) s = '/';
      }
      o.pathname = s || null;
      if (o.pathname !== null || o.search !== null) o.path = (o.pathname || '') + (o.search || '');
      o.href = format(o);
      return o;
    }
    const desescaparSeguro = (s) => { try { return decodeURIComponent(s); } catch (e) { return s; } };
    function format(o) {
      if (ehTexto(o)) return o;
      if (o instanceof classes.URL) return o.href;
      if (!ehObjeto(o)) throw new TypeError('The "urlObject" argument must be of type object or string.');
      let protocolo = o.protocol || '';
      if (protocolo && protocolo.slice(-1) !== ':') protocolo += ':';
      let host = '';
      if (o.host) host = o.host;
      else if (o.hostname) host = o.hostname + (o.port ? ':' + o.port : '');
      if (host && o.auth) host = encodeURIComponent(o.auth).replace(/%3A/i, ':') + '@' + host;
      let busca = o.search || '';
      if (!busca && ehObjeto(o.query) && Object.keys(o.query).length) busca = '?' + qs.stringify(o.query);
      if (busca && busca.charAt(0) !== '?') busca = '?' + busca;
      let hash = o.hash || '';
      if (hash && hash.charAt(0) !== '#') hash = '#' + hash;
      let caminho = o.pathname || '';
      const comBarras = o.slashes || /^(https?|ftp|file|wss?):$/.test(protocolo);
      if (host && caminho && caminho.charAt(0) !== '/') caminho = '/' + caminho;
      return protocolo + (comBarras && (host || protocolo === 'file:') ? '//' : '') + host + caminho.replace(/[?#]/g, encodeURIComponent) + busca.replace('#', '%23') + hash;
    }
    function resolve(de, para) {
      // Uma base absoluta resolve pelo padrão; uma base relativa não tem como,
      // e aí vale a junção de caminhos.
      const absoluta = classes.URL.parse(para, classes.URL.canParse(de) ? de : undefined);
      if (absoluta) return absoluta.href;
      const falsa = classes.URL.parse(para, 'resolve://x/' + String(de).replace(/^\/+/, ''));
      if (!falsa) return para;
      const resto = falsa.pathname + falsa.search + falsa.hash;
      return String(de).charAt(0) === '/' ? resto : resto.replace(/^\//, '');
    }
    return {
      URL: classes.URL, URLSearchParams: classes.URLSearchParams, parse, format, resolve,
      domainToASCII: (d) => String(d).toLowerCase(), domainToUnicode: (d) => String(d).toLowerCase(),
      fileURLToPath: (u) => { const url = u instanceof classes.URL ? u : new classes.URL(u); if (url.protocol !== 'file:') throw new TypeError('The URL must be of scheme file'); return desescaparSeguro(url.pathname); },
      pathToFileURL: (p) => new classes.URL('file://' + String(p).split('/').map(encodeURIComponent).join('/')),
    };
  }

  // ---- xml2js e csv-parse, sobre os leitores do Go ----

  // montarXML dá à árvore neutra que o Go devolve ([nome, atributos, texto,
  // filhos]) a forma de saída do xml2js, opção por opção.
  const PADROES_XML2JS = {attrkey: '$', charkey: '_', explicitArray: true, explicitRoot: true, explicitCharkey: false, trim: false, normalize: false, normalizeTags: false, mergeAttrs: false, ignoreAttrs: false, emptyTag: ''};
  const OPCOES_SEM_SUPORTE_XML2JS = ['explicitChildren', 'preserveChildrenOrder', 'charsAsChildren', 'includeWhiteChars', 'xmlns'];
  function montarXML(arvore, opcoes) {
    const o = Object.assign({}, PADROES_XML2JS, opcoes);
    OPCOES_SEM_SUPORTE_XML2JS.forEach((k) => { if (o[k]) throw new Error(traduzir('opcaoXml2js', k)); });
    const processar = (lista, valor, nome) => (Array.isArray(lista) ? lista.reduce((v, fn) => fn(v, nome), valor) : valor);
    const atribuir = (obj, chave, valor) => {
      if (!tem(obj, chave)) { Object.defineProperty(obj, chave, {value: o.explicitArray ? [valor] : valor, writable: true, enumerable: true, configurable: true}); return; }
      if (!Array.isArray(obj[chave])) obj[chave] = [obj[chave]];
      obj[chave].push(valor);
    };
    function no(n) {
      let obj = {};
      const attrs = n[1];
      let texto = n[2];
      const semTexto = /^\s*$/.test(texto);
      // O texto entra primeiro, como no xml2js: é a ordem em que as chaves
      // aparecem para quem itera.
      if (!semTexto) {
        if (o.trim) texto = texto.trim();
        if (o.normalize) texto = texto.replace(/\s{2,}/g, ' ').trim();
        obj[o.charkey] = processar(o.valueProcessors, texto, n[0]);
      }
      if (!o.ignoreAttrs) {
        for (let i = 0; i + 1 < attrs.length; i += 2) {
          const nome = processar(o.attrNameProcessors, attrs[i]);
          const valor = processar(o.attrValueProcessors, attrs[i + 1], attrs[i]);
          if (o.mergeAttrs) atribuir(obj, nome, valor);
          else { if (!tem(obj, o.attrkey)) obj[o.attrkey] = {}; Object.defineProperty(obj[o.attrkey], nome, {value: valor, writable: true, enumerable: true, configurable: true}); }
        }
      }
      n[3].forEach((filho) => atribuir(obj, nomeDe(filho), no(filho)));
      const chaves = Object.keys(obj);
      if (chaves.length === 0) return o.emptyTag;
      if (chaves.length === 1 && chaves[0] === o.charkey && !o.explicitCharkey) return obj[o.charkey];
      return obj;
    }
    const nomeDe = (n) => processar(o.tagNameProcessors, o.normalizeTags ? n[0].toLowerCase() : n[0]);
    const raiz = no(arvore);
    if (!o.explicitRoot) return raiz;
    const fora = {};
    Object.defineProperty(fora, nomeDe(arvore), {value: raiz, writable: true, enumerable: true, configurable: true});
    return fora;
  }

  function moduloXml2js() {
    const analisar = (xml, opcoes) => montarXML(jsonParse(host.xml(ehObjeto(xml) && ehFuncao(xml.toString) ? xml.toString() : String(xml))), opcoes);
    class Parser {
      constructor(opcoes) { this.options = Object.assign({}, PADROES_XML2JS, opcoes); }
      // Como no xml2js com `async: false` (o padrão), o callback roda antes de
      // parseString devolver.
      parseString(xml, cb) {
        let resultado;
        try { resultado = analisar(xml, this.options); } catch (e) { if (ehFuncao(cb)) { cb(e); return; } throw e; }
        if (ehFuncao(cb)) cb(null, resultado);
      }
      parseStringPromise(xml) { try { return Promise.resolve(analisar(xml, this.options)); } catch (e) { return Promise.reject(e); } }
    }
    const escaparXML = (s, deAtributo) => String(s).replace(/[&<>"]/g, (c) => (c === '&' ? '&amp;' : (c === '<' ? '&lt;' : (c === '>' ? '&gt;' : (deAtributo ? '&quot;' : c)))));
    class Builder {
      constructor(opcoes) { this.options = Object.assign({attrkey: '$', charkey: '_', rootName: 'root', headless: false, renderOpts: {pretty: true, indent: '  ', newline: '\n'}, xmldec: {version: '1.0', encoding: 'UTF-8', standalone: true}}, opcoes); }
      buildObject(raiz) {
        const o = this.options, r = o.renderOpts || {};
        const bonito = r.pretty !== false, recuo = r.indent === undefined ? '  ' : r.indent, nl = bonito ? (r.newline === undefined ? '\n' : r.newline) : '';
        let nomeDaRaiz = o.rootName;
        // Como no xml2js: um objeto de chave única, sem nome de raiz escolhido,
        // usa a própria chave como raiz.
        if (ehObjetoSimples(raiz) && Object.keys(raiz).length === 1 && o.rootName === 'root') { nomeDaRaiz = Object.keys(raiz)[0]; raiz = raiz[nomeDaRaiz]; }
        const escrever = (nome, valor, nivel) => {
          const margem = bonito ? recuo.repeat(nivel) : '';
          if (Array.isArray(valor)) return valor.map((v) => escrever(nome, v, nivel)).join(nl);
          if (!ehObjeto(valor)) { const t = ehNulo(valor) ? '' : escaparXML(valor); return margem + (t === '' ? '<' + nome + '/>' : '<' + nome + '>' + t + '</' + nome + '>'); }
          let attrs = '', texto = '';
          const filhos = [];
          Object.keys(valor).forEach((k) => {
            if (k === o.attrkey && ehObjeto(valor[k])) Object.keys(valor[k]).forEach((a) => { attrs += ' ' + a + '="' + escaparXML(valor[k][a], true) + '"'; });
            else if (k === o.charkey) texto = escaparXML(valor[k]);
            else filhos.push(escrever(k, valor[k], nivel + 1));
          });
          if (!filhos.length) return margem + (texto === '' ? '<' + nome + attrs + '/>' : '<' + nome + attrs + '>' + texto + '</' + nome + '>');
          return margem + '<' + nome + attrs + '>' + texto + nl + filhos.join(nl) + nl + margem + '</' + nome + '>';
        };
        const dec = o.xmldec || {};
        const cabecalho = o.headless ? '' : '<?xml version="' + (dec.version || '1.0') + '" encoding="' + (dec.encoding || 'UTF-8') + '"' + (dec.standalone === undefined ? '' : ' standalone="' + (dec.standalone ? 'yes' : 'no') + '"') + '?>' + nl;
        return cabecalho + escrever(nomeDaRaiz, raiz, 0);
      }
    }
    return {
      Parser, Builder,
      parseString(xml, opcoes, cb) { if (ehFuncao(opcoes)) { cb = opcoes; opcoes = undefined; } new Parser(opcoes).parseString(xml, cb); },
      parseStringPromise(xml, opcoes) { return new Parser(opcoes).parseStringPromise(xml); },
      defaults: {'0.2': Object.assign({}, PADROES_XML2JS)},
      processors: {
        normalize: (s) => String(s).toLowerCase(),
        firstCharLowerCase: (s) => String(s).charAt(0).toLowerCase() + String(s).slice(1),
        stripPrefix: (s) => String(s).replace(/(?!xmlns)^.*:/, ''),
        parseNumbers: (s) => (ehTexto(s) && s.trim() !== '' && !isNaN(s) ? (s % 1 === 0 ? parseInt(s, 10) : parseFloat(s)) : s),
        parseBooleans: (s) => (/^(?:true|false)$/i.test(s) ? String(s).toLowerCase() === 'true' : s),
      },
    };
  }

  // csv-parse/lib/sync: parse(texto, opções) devolve as linhas de uma vez. A
  // leitura é do encoding/csv do Go; colunas, recorte e conversão de tipos são
  // daqui.
  function moduloCsvParse() {
    return function parse(entrada, opcoes) {
      const o = ehObjeto(opcoes) ? opcoes : {};
      const texto = ehTexto(entrada) ? entrada : (ArrayBuffer.isView(entrada) || entrada instanceof ArrayBuffer ? textoDeBytes(entrada) : String(entrada));
      const quote = o.quote === undefined ? '"' : o.quote;
      if (quote !== '"' && quote !== true) throw new Error(traduzir('aspaDoCsv'));
      let linhas = jsonParse(host.csv(texto, jsonStringify({
        delimiter: ehNulo(o.delimiter) ? '' : String(o.delimiter), comment: ehNulo(o.comment) ? '' : String(o.comment),
        relax: Boolean(o.relax || o.relax_quotes), relaxColumnCount: Boolean(o.relax_column_count), ltrim: Boolean(o.ltrim || o.trim),
      })));
      if (o.rtrim || o.trim) linhas = linhas.map((l) => l.map((c) => c.replace(/\s+$/, '')));
      if (o.trim) linhas = linhas.map((l) => l.map((c) => c.replace(/^\s+/, '')));
      if (o.skip_lines_with_empty_values) linhas = linhas.filter((l) => l.some((c) => c.trim() !== ''));
      let colunas = o.columns;
      if (colunas === true) colunas = linhas.shift() || [];
      else if (ehFuncao(colunas)) colunas = colunas(linhas.shift() || []);
      const de = Math.max(Number(o.from) || 1, 1), ate = o.to === undefined ? Infinity : Number(o.to);
      linhas = linhas.filter((l, i) => i + 1 >= de && i + 1 <= ate);
      const converter = o.cast === undefined ? o.auto_parse : o.cast;
      if (converter) {
        const padrao = (c) => (c !== '' && !isNaN(c) && c.trim() === c ? Number(c) : c);
        linhas = linhas.map((l, i) => l.map((c, j) => (ehFuncao(converter) ? converter(c, {column: Array.isArray(colunas) ? colunas[j] : j, index: j, lines: i + 1}) : padrao(c))));
      }
      if (!Array.isArray(colunas)) return linhas;
      const registros = linhas.map((l) => {
        const r = {};
        colunas.forEach((nome, j) => { if (nome !== false && !ehNulo(nome)) r[ehObjeto(nome) ? nome.name : nome] = l[j]; });
        return r;
      });
      if (ehNulo(o.objname)) return registros;
      const porNome = {};
      registros.forEach((r) => { porNome[r[o.objname]] = r; });
      return porNome;
    };
  }

  // modulos é a lista fechada do que require() entrega. Não há caminho de
  // arquivo nem node_modules: o que não está aqui não existe.
  let sdk = null; // preenchido em 50-pm.js, quando as classes já existem todas
  const moduloUuid = () => { const v4 = () => host.uuid(); v4.v4 = v4; return v4; };
  const modulos = {
    uuid: moduloUuid, xml2js: moduloXml2js, 'csv-parse/lib/sync': moduloCsvParse,
    atob: () => global.atob, btoa: () => global.btoa,
    buffer: () => { const B = global.Buffer; return {Buffer: B, SlowBuffer: B, kMaxLength: limites.texto * 4, INSPECT_MAX_BYTES: 50, constants: {MAX_LENGTH: limites.texto * 4, MAX_STRING_LENGTH: limites.texto}}; },
    url: moduloUrl, querystring: moduloQuerystring, util: moduloUtil, path: moduloPath, events: moduloEvents, assert: moduloAssert,
    'postman-collection': () => sdk,
  };
  // Os que o Postman oferece e o Resqui não: o erro diz o que falta, em vez de
  // fazer o usuário procurar erro de digitação.
  const SEM_SUPORTE = ['chai', 'lodash', 'crypto-js', 'moment', 'ajv', 'tv4', 'cheerio', 'backbone', 'punycode', 'string_decoder', 'stream', 'timers', 'json', '_process', 'fs', 'os'];
  const prontos = {};
  function erroDeModulo(mensagem) {
    const e = new Error(mensagem);
    e.code = 'MODULE_NOT_FOUND';
    return e;
  }
  Object.defineProperty(global, 'require', {
    writable: true, configurable: true, enumerable: false,
    value: {
      require(nome) {
        nome = String(nome).replace(/^node:/, '');
        if (tem(prontos, nome)) return prontos[nome];
        if (tem(modulos, nome)) {
          const m = modulos[nome]();
          // As bibliotecas já têm o cache delas; os módulos montados aqui
          // ganham um, para que dois require() devolvam o mesmo objeto.
          if (m !== undefined) prontos[nome] = m;
          return m;
        }
        if (SEM_SUPORTE.indexOf(nome) >= 0) throw erroDeModulo(traduzir('moduloSemSuporte', nome));
        throw erroDeModulo(traduzir('moduloNaoEncontrado', nome, Object.keys(modulos).join(', ')));
      },
    }.require,
  });

  // Globais que o Resqui não oferece: ler um deles explica o porquê, em vez
  // do ReferenceError que faria pensar em erro de digitação.
  ['_', 'CryptoJS', 'tv4', 'moment', 'cheerio', 'Backbone'].forEach((nome) => {
    globalPreguicoso(nome, () => { throw new Error(traduzir('globalSemSuporte', nome)); });
  });
