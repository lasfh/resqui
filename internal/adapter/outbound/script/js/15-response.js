
  // ---------------------------------------------------------------- response

  class Cookie {
    constructor(options) {
      if (ehTexto(options)) options = Cookie.parse(options);
      if (ehObjeto(options)) { aplicarBase(this, options); this.update(options); }
    }
    update(o) {
      if (!ehObjeto(o)) return;
      this.name = ehNulo(o.name) ? o.key : o.name;
      this.value = o.value;
      if ('expires' in o && !ehNulo(o.expires)) this.expires = ehTexto(o.expires) || typeof o.expires === 'number' ? new Date(o.expires) : o.expires;
      if ('maxAge' in o && !ehNulo(o.maxAge)) this.maxAge = Number(o.maxAge);
      ['domain', 'path', 'extensions'].forEach((k) => { if (!ehNulo(o[k])) this[k] = o[k]; });
      ['secure', 'httpOnly', 'hostOnly', 'session'].forEach((k) => { if (k in o && !ehNulo(o[k])) this[k] = Boolean(o[k]); });
    }
    // O valor de um cookie costuma vir codificado; get() o entrega legível.
    valueOf() { try { return decodeURIComponent(this.value); } catch (e) { return this.value; } }
    toString() {
      let s = Cookie.unparseSingle(this);
      if (this.expires instanceof Date) { if (!isNaN(this.expires.getTime())) s += '; Expires=' + this.expires.toUTCString(); }
      else if (this.expires) s += '; Expires=' + this.expires;
      if (this.maxAge && this.maxAge !== Infinity) s += '; Max-Age=' + this.maxAge;
      if (this.domain && !this.hostOnly) s += '; Domain=' + this.domain;
      if (this.path) s += '; Path=' + this.path;
      if (this.secure) s += '; Secure';
      if (this.httpOnly) s += '; HttpOnly';
      if (Array.isArray(this.extensions)) this.extensions.forEach((x) => { if (ehObjeto(x)) s += '; ' + x.key + (x.value === true ? '' : '=' + x.value); });
      return s;
    }
    toJSON() {
      const o = {};
      Object.keys(this).forEach((k) => { if (this[k] !== undefined) o[k] = this[k]; });
      return o;
    }
    static parse(str) {
      if (!ehTexto(str)) return str;
      const partes = str.split(';').map((p) => p.trim());
      const primeiro = partes.shift();
      const igual = primeiro.indexOf('=');
      const out = igual < 0 ? {name: '', value: primeiro} : {name: primeiro.slice(0, igual).trim(), value: primeiro.slice(igual + 1).trim()};
      partes.forEach((p) => {
        if (!p) return;
        const i = p.indexOf('=');
        const k = (i < 0 ? p : p.slice(0, i)).trim(); const val = i < 0 ? '' : p.slice(i + 1).trim();
        const chave = k.toLowerCase();
        if (chave === 'httponly') out.httpOnly = true; else if (chave === 'secure') out.secure = true;
        else if (chave === 'domain') out.domain = val; else if (chave === 'path') out.path = val;
        else if (chave === 'max-age') out.maxAge = Number(val); else if (chave === 'expires') out.expires = val;
        else (out.extensions = out.extensions || []).push({key: k, value: i < 0 ? true : val});
      });
      if (!out.domain) out.hostOnly = true;
      return out;
    }
    static unparseSingle(c) {
      if (!ehObjeto(c)) return '';
      const valor = ehNulo(c.value) ? '' : c.value;
      return c.name ? c.name + '=' + valor : String(valor);
    }
    static unparse(cookies) {
      const lista = cookies instanceof PropertyList ? cookies.all() : (Array.isArray(cookies) ? cookies : []);
      return lista.map(Cookie.unparseSingle).join('; ');
    }
    static isCookie(o) { return o instanceof Cookie; }
  }
  Cookie._postman_propertyName = 'Cookie';
  Cookie._postman_propertyIndexKey = 'name';
  Cookie._postman_propertyIndexCaseInsensitive = true;
  Cookie._postman_propertyAllowsMultipleValues = true;

  class CookieList extends PropertyList {
    constructor(parent, cookies) { super(Cookie, parent, cookies); }
    static isCookieList(o) { return o instanceof CookieList; }
  }
  CookieList._postman_propertyName = 'CookieList';

  // Os nomes padrão dos códigos de status: o que reason() devolve quando o
  // servidor não mandou texto (em HTTP/2 nunca manda).
  const RAZOES = {100: 'Continue', 101: 'Switching Protocols', 102: 'Processing', 103: 'Early Hints', 200: 'OK', 201: 'Created', 202: 'Accepted', 203: 'Non-Authoritative Information', 204: 'No Content', 205: 'Reset Content', 206: 'Partial Content', 207: 'Multi-Status', 208: 'Already Reported', 226: 'IM Used', 300: 'Multiple Choices', 301: 'Moved Permanently', 302: 'Found', 303: 'See Other', 304: 'Not Modified', 305: 'Use Proxy', 307: 'Temporary Redirect', 308: 'Permanent Redirect', 400: 'Bad Request', 401: 'Unauthorized', 402: 'Payment Required', 403: 'Forbidden', 404: 'Not Found', 405: 'Method Not Allowed', 406: 'Not Acceptable', 407: 'Proxy Authentication Required', 408: 'Request Timeout', 409: 'Conflict', 410: 'Gone', 411: 'Length Required', 412: 'Precondition Failed', 413: 'Payload Too Large', 414: 'URI Too Long', 415: 'Unsupported Media Type', 416: 'Range Not Satisfiable', 417: 'Expectation Failed', 418: "I'm a teapot", 421: 'Misdirected Request', 422: 'Unprocessable Entity', 423: 'Locked', 424: 'Failed Dependency', 425: 'Too Early', 426: 'Upgrade Required', 428: 'Precondition Required', 429: 'Too Many Requests', 431: 'Request Header Fields Too Large', 451: 'Unavailable For Legal Reasons', 500: 'Internal Server Error', 501: 'Not Implemented', 502: 'Bad Gateway', 503: 'Service Unavailable', 504: 'Gateway Timeout', 505: 'HTTP Version Not Supported', 506: 'Variant Also Negotiates', 507: 'Insufficient Storage', 508: 'Loop Detected', 510: 'Not Extended', 511: 'Network Authentication Required'};

  // Extensão de arquivo dos tipos de conteúdo mais comuns em API: o bastante
  // para contentInfo() sugerir um nome de arquivo, sem embutir uma base de
  // tipos MIME inteira.
  const EXTENSOES = {'application/json': 'json', 'application/xml': 'xml', 'text/xml': 'xml', 'text/html': 'html', 'text/plain': 'txt', 'text/css': 'css', 'text/csv': 'csv', 'text/javascript': 'js', 'application/javascript': 'js', 'application/pdf': 'pdf', 'application/zip': 'zip', 'application/gzip': 'gz', 'application/octet-stream': 'bin', 'image/png': 'png', 'image/jpeg': 'jpeg', 'image/gif': 'gif', 'image/svg+xml': 'svg', 'image/webp': 'webp'};

  function formatoDoTipo(mime) {
    if (/[\/+]json$/.test(mime)) return 'json';
    if (/[\/+]xml$/.test(mime)) return 'xml';
    if (mime === 'text/html' || mime === 'application/xhtml+xml') return 'html';
    if (/javascript|ecmascript/.test(mime)) return 'script';
    const tipo = mime.split('/')[0];
    if (tipo === 'text') return 'plain';
    if (tipo === 'image' || tipo === 'audio' || tipo === 'video') return tipo;
    return 'raw';
  }

  class Response {
    constructor(options) { aplicarBase(this, options); this.update(ehObjeto(options) ? options : {}); }
    update(o) {
      if (!ehNulo(o.originalRequest)) this.originalRequest = o.originalRequest instanceof Request ? o.originalRequest : new Request(o.originalRequest);
      // O texto do status é o que o servidor mandou; sem ele, o nome padrão.
      this.status = ehTexto(o.status) && o.status !== '' ? o.status : (ehTexto(o.reason) ? o.reason : (RAZOES[o.code] || ''));
      this.code = o.code;
      this.headers = new HeaderList(this, o.header || o.headers);
      this.cookies = new CookieList(this, o.cookie || o.cookies);
      this.responseTime = o.responseTime;
      this.responseSize = o.responseSize;
      if (!ehNulo(o.downloadedBytes)) this.downloadedBytes = o.downloadedBytes;
      // O corpo fica fora da enumeração: um console.log(pm.response) não deve
      // despejar megabytes, e JSON.stringify também não.
      let corpo = '';
      if (ehTexto(o.body)) corpo = o.body;
      else if (!ehNulo(o.stream)) corpo = textoDeBytes(o.stream);
      else if (!ehNulo(o.body)) corpo = String(o.body);
      oculto(this, '_corpo', corpo);
    }
    get body() { return this._corpo; }
    set body(v) { this._corpo = ehNulo(v) ? '' : String(v); }
    // stream são os bytes do corpo. O texto chega do Go já decodificado, então
    // isto só equivale aos bytes originais quando a resposta era texto.
    get stream() { return global.Buffer.from(this._corpo, 'utf8'); }
    reason() { return this.status || RAZOES[this.code] || ''; }
    details() {
      const padrao = RAZOES[this.code] || '';
      return {name: padrao || this.reason(), detail: '', code: this.code, standardName: padrao};
    }
    text() { return this._corpo; }
    // json() interpreta o corpo de novo a cada chamada, como na SDK: quem
    // altera o objeto devolvido não estraga a chamada seguinte.
    json(reviver) {
      const texto = this._corpo.charCodeAt(0) === 0xfeff ? this._corpo.slice(1) : this._corpo;
      try { return jsonParse(texto, reviver); } catch (e) {
        const erro = new Error(e && e.message); erro.name = 'JSONError'; throw erro;
      }
    }
    jsonp(reviver) {
      const texto = this._corpo.replace(/^[^{(].*\(/, '').replace(/\)[^}].*$|\)$/, '');
      try { return jsonParse(texto, reviver); } catch (e) {
        const erro = new Error(e && e.message); erro.name = 'JSONError'; throw erro;
      }
    }
    size() {
      const body = typeof this.responseSize === 'number' ? this.responseSize : bytesEmUTF8(this._corpo);
      const header = ('HTTP/1.1 ' + this.code + ' ' + this.reason() + '\r\n\r\n').length + this.headers.contentSize();
      return {body, header, total: body + header};
    }
    encoding() {
      const declarada = this.headers.get('content-encoding');
      return declarada ? {format: declarada, source: 'header'} : {format: undefined, source: undefined};
    }
    contentInfo() {
      const bruto = String(this.headers.get('content-type') || '');
      const partes = bruto.split(';').map((p) => p.trim());
      const mimeType = (partes.shift() || 'text/plain').toLowerCase();
      let charset = 'utf8';
      partes.forEach((p) => { const m = /^charset\s*=\s*"?([^";]+)"?$/i.exec(p); if (m) charset = m[1].toLowerCase().replace(/^utf-8$/, 'utf8'); });
      let fileName;
      const disp = String(this.headers.get('content-disposition') || '');
      let m = /filename\*\s*=\s*[^']*'[^']*'([^;]+)/i.exec(disp);
      if (m) { try { fileName = decodeURIComponent(m[1].trim()); } catch (e) { fileName = m[1].trim(); } }
      else if ((m = /filename\s*=\s*("([^"]*)"|[^;]+)/i.exec(disp))) fileName = (m[2] === undefined ? m[1] : m[2]).trim();
      let fileExtension = EXTENSOES[mimeType];
      if (!fileName) fileName = 'response' + (fileExtension ? '.' + fileExtension : '');
      else if (!fileExtension && fileName.indexOf('.') > 0) fileExtension = fileName.split('.').pop();
      const info = {mimeType, mimeFormat: formatoDoTipo(mimeType), charset, fileName, contentType: bruto || mimeType};
      if (fileExtension) info.fileExtension = fileExtension;
      return info;
    }
    dataURI() {
      const info = this.contentInfo();
      return 'data:' + info.mimeType + ';base64,' + this.stream.toString('base64');
    }
    mime() { throw new Error('`Response#mime` has been discontinued, use `Response#contentInfo` instead.'); }
    static mimeInfo() { throw new Error('`Response.mimeInfo` has been discontinued, use `Response#contentInfo` instead.'); }
    toJSON() {
      const o = {};
      if (!ehNulo(this.id)) o.id = this.id;
      Object.assign(o, {status: this.status, code: this.code, header: this.headers.toJSON(), cookie: this.cookies.toJSON(), responseTime: this.responseTime, responseSize: this.responseSize});
      if (this.originalRequest) o.originalRequest = this.originalRequest.toJSON();
      return o;
    }
    static isResponse(o) { return o instanceof Response; }
  }
  Response._postman_propertyName = 'Response';
