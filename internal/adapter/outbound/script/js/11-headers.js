
  // ---------------------------------------------------------------- headers

  // aplicarBase copia os campos que toda propriedade da SDK aceita na
  // definição: identidade, nome e o estado de desligada.
  function aplicarBase(alvo, def) {
    if (!ehObjeto(def)) return;
    if (!ehNulo(def.id)) alvo.id = def.id;
    if (def.name) alvo.name = def.name;
    if ('disabled' in def) alvo.disabled = Boolean(def.disabled);
    if ('description' in def && !ehNulo(def.description)) alvo.description = def.description;
  }

  class Header {
    constructor(options, name) {
      if (ehTexto(options)) options = ehTexto(name) ? {key: name, value: options} : Header.parseSingle(options);
      this.key = ''; this.value = '';
      aplicarBase(this, options);
      this.update(options);
    }
    update(o) {
      if (!ehObjeto(o)) return;
      this.key = ehNulo(o.key) || o.key === false ? '' : o.key;
      this.value = ehNulo(o.value) ? '' : o.value;
      if ('system' in o) this.system = o.system;
      if ('disabled' in o) this.disabled = o.disabled;
    }
    toString() { return this.key + ': ' + this.value; }
    valueOf() { return this.value; }
    toJSON() {
      const o = {key: this.key, value: this.value};
      if (this.disabled) o.disabled = true;
      if (this.system) o.system = true;
      if (!ehNulo(this.description)) o.description = this.description;
      return o;
    }
    static create(options, name) { return new Header(options, name); }
    static parseSingle(h) {
      if (!ehTexto(h)) return {key: '', value: ''};
      const i = h.indexOf(':');
      return i < 0 ? {key: h.trim(), value: ''} : {key: h.slice(0, i).trim(), value: h.slice(i + 1).trim()};
    }
    static parse(s) {
      // Linha dobrada (continuação com espaço ou tab) volta a ser uma só.
      return ehTexto(s) ? s.replace(/\r?\n([ \t])/g, '$1').split(/\r?\n/).filter((l) => l.trim()).map(Header.parseSingle) : [];
    }
    static unparseSingle(h) { return ehObjeto(h) ? h.key + ': ' + h.value : ''; }
    static unparse(headers, separator) {
      const lista = headers instanceof PropertyList ? headers.all() : (Array.isArray(headers) ? headers : []);
      return lista.filter((h) => h && !h.disabled).map(Header.unparseSingle).join(separator === undefined ? '\r\n' : separator);
    }
    static isHeader(o) { return o instanceof Header; }
  }
  Header._postman_propertyName = 'Header';
  Header._postman_propertyIndexKey = 'key';
  Header._postman_propertyIndexCaseInsensitive = true;
  Header._postman_propertyAllowsMultipleValues = true;

  class HeaderList extends PropertyList {
    constructor(parent, headers) { super(Header, parent, headers); }
    // contentSize é o tamanho do bloco de headers como ele vai no fio: cada
    // linha com o seu CRLF.
    contentSize() {
      return this.members.reduce((n, h) => (h && !h.disabled ? n + Header.unparseSingle(h).length + 2 : n), 0);
    }
    static isHeaderList(o) { return o instanceof HeaderList; }
  }
  HeaderList._postman_propertyName = 'HeaderList';
