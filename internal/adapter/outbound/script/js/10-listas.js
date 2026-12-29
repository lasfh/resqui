
  // ---------------------------------------------------------------- listas

  // predicadoDe aceita o que a SDK aceita em filter/find: uma
  // função, um objeto-modelo (`{key: 'x'}`), um par `['key', 'x']` ou o nome de
  // uma propriedade.
  function predicadoDe(regra, contexto) {
    if (ehFuncao(regra)) return ehObjeto(contexto) ? regra.bind(contexto) : regra;
    if (Array.isArray(regra)) return (m) => ehObjeto(m) && m[regra[0]] === regra[1];
    if (ehObjeto(regra)) { const chaves = Object.keys(regra); return (m) => ehObjeto(m) && chaves.every((k) => m[k] === regra[k]); }
    if (ehTexto(regra)) return (m) => ehObjeto(m) && Boolean(m[regra]);
    return () => true;
  }

  // PropertyList é a lista indexada por chave que serve de base a headers,
  // query, variáveis e cookies. O tipo dos itens diz qual campo é a chave, se
  // a busca ignora maiúsculas e se a mesma chave pode se repetir.
  //
  // A SDK mantém um índice à parte (`reference`); aqui a busca percorre
  // `members`, que é a única fonte da verdade. As listas são curtas, e assim um
  // script que mexe em `members` na mão não deixa índice desatualizado.
  class PropertyList {
    constructor(Type, parent, populate) {
      oculto(this, 'Type', Type, false);
      oculto(this, '__parent', parent);
      this.members = [];
      if (!ehNulo(populate)) this.populate(populate);
    }

    get _postman_listIndexKey() { return this.Type._postman_propertyIndexKey || 'id'; }
    get _postman_listIndexCaseInsensitive() { return Boolean(this.Type._postman_propertyIndexCaseInsensitive); }
    get _postman_listAllowsMultipleValues() { return Boolean(this.Type._postman_propertyAllowsMultipleValues); }

    // _indice devolve a chave de um item como ela é comparada, ou undefined
    // para o item sem chave — que existe na lista mas não é achável por nome.
    _indice(item) {
      const v = ehObjeto(item) ? item[this._postman_listIndexKey] : undefined;
      if (!v) return undefined;
      const s = String(v);
      return this._postman_listIndexCaseInsensitive ? s.toLowerCase() : s;
    }

    _alvo(id) {
      const s = String(id);
      return this._postman_listIndexCaseInsensitive ? s.toLowerCase() : s;
    }

    // one devolve o ÚLTIMO item com a chave: num header repetido, vale o de baixo.
    one(id) {
      const alvo = this._alvo(id);
      for (let i = this.members.length - 1; i >= 0; i--) {
        if (this._indice(this.members[i]) === alvo) return this.members[i];
      }
      return undefined;
    }

    // get devolve o VALOR, não o item — é o atalho que quase todo script usa.
    get(key) {
      const m = this.one(key);
      return m ? m.valueOf() : undefined;
    }

    has(item, value) {
      let achados;
      if (ehTexto(item)) {
        const alvo = this._alvo(item);
        achados = this.members.filter((m) => this._indice(m) === alvo);
      } else achados = this.members.filter((m) => m === item);
      if (!achados.length) return false;
      if (arguments.length < 2) return true;
      return achados.some((m) => (ehFuncao(m.valueOf) ? m.valueOf() : m) === value);
    }

    // add aceita o que o tipo da lista souber interpretar: objeto, texto
    // (`'Chave: valor'` num header) ou uma instância. `nome` só chega quando a
    // lista é povoada por um mapa `{Nome: valor}`.
    add(item, nome) {
      if (ehNulo(item) || (typeof item === 'number' && isNaN(item))) return;
      if (!(item instanceof this.Type)) {
        item = ehFuncao(this.Type.create) ? this.Type.create(item, ehTexto(nome) ? nome : undefined) : new this.Type(item);
      }
      this.insert(item);
    }

    append(item) { this.insert(item); }
    prepend(item) { this.insert(item, this.idx(0)); }

    insert(item, before) {
      if (!ehObjeto(item)) return;
      const ja = this.members.indexOf(item);
      if (ja >= 0) this.members.splice(ja, 1);
      try { oculto(item, '__parent', this); } catch (e) { /* item congelado: segue sem o vínculo */ }
      const pos = ehNulo(before) ? -1 : this.indexOf(before);
      if (pos >= 0) this.members.splice(pos, 0, item); else this.members.push(item);
    }

    insertAfter(item, after) { this.insert(item, this.idx(this.indexOf(after) + 1)); }

    // upsert devolve true quando criou e false quando atualizou.
    upsert(item) {
      if (ehNulo(item) || (typeof item === 'number' && isNaN(item))) return null;
      const existente = this.one(item[this._postman_listIndexKey]);
      if (existente) {
        if (!ehFuncao(existente.update)) throw new Error('collection: unable to upsert into a list of Type that does not support .update()');
        existente.update(item);
        return false;
      }
      this.add(item);
      return true;
    }

    remove(predicate, context) {
      let casa;
      if (ehTexto(predicate)) { const alvo = this._alvo(predicate); casa = (m) => this._indice(m) === alvo; }
      else if (predicate instanceof this.Type) casa = (m) => m === predicate;
      else if (ehFuncao(predicate)) { const ctx = context === undefined ? this.__parent : context; casa = (m, i) => predicate.call(ctx, m, i, this.members); }
      else return;
      // No lugar, como a SDK: quem guardou `members` continua vendo a lista.
      for (let i = this.members.length - 1; i >= 0; i--) {
        if (casa(this.members[i], i)) this.members.splice(i, 1);
      }
    }

    clear() { this.members.length = 0; }

    populate(items) {
      if (ehTexto(items) && ehFuncao(this.Type.parse)) items = this.Type.parse(items);
      if (items instanceof PropertyList) items = items.all();
      if (Array.isArray(items)) { items.forEach((i) => this.add(i)); return; }
      // Um mapa `{Nome: valor}` vira um item por chave quando o tipo sabe se
      // criar a partir de valor e nome (é o caso dos headers). O objeto que
      // traz a chave da lista E `value` é um item só, e não um mapa.
      if (ehObjetoSimples(items) && ehFuncao(this.Type.create) && !(tem(items, this._postman_listIndexKey) && tem(items, 'value'))) {
        Object.keys(items).forEach((k) => this.add(items[k], k));
        return;
      }
      this.add(items);
    }

    repopulate(items) { this.clear(); this.populate(items); }

    assimilate(source, prune) {
      const itens = source instanceof PropertyList ? source.all() : source;
      if (!Array.isArray(itens)) return;
      const vistos = [];
      itens.forEach((i) => {
        if (!ehObjeto(i) || !(this._postman_listIndexKey in i)) return;
        this.upsert(i);
        vistos.push(this._indice(i));
      });
      if (prune) this.remove((m) => vistos.indexOf(this._indice(m)) < 0);
    }

    all() { return this.members.slice(); }
    idx(i) { return this.members[i]; }
    count() { return this.members.length; }
    indexOf(item) { return this.members.indexOf(ehTexto(item) ? this.one(item) : item); }

    each(iterator, context) {
      if (!ehFuncao(iterator)) return;
      const ctx = context === undefined || context === null ? this.__parent : context;
      this.members.slice().forEach((m, i, todos) => iterator.call(ctx, m, i, todos));
    }
    filter(rule, context) { return this.members.filter(predicadoDe(rule, context)); }
    find(rule, context) { return this.members.find(predicadoDe(rule, context)); }
    map(iterator, context) {
      if (ehTexto(iterator)) return this.members.map((m) => (ehObjeto(m) ? m[iterator] : undefined));
      if (!ehFuncao(iterator)) return this.members.slice();
      return this.members.map(iterator, context === undefined || context === null ? this : context);
    }
    // Como na SDK, o acumulador inicial é o que foi passado — undefined
    // inclusive —, e nunca o primeiro item da lista.
    reduce(iterator, accumulator, context) {
      if (!ehFuncao(iterator)) return accumulator;
      return this.members.reduce(iterator.bind(context === undefined || context === null ? this : context), accumulator);
    }

    // toObject devolve chave → valor. Numa lista que ignora maiúsculas
    // (headers) as chaves saem minúsculas, a não ser que se peça o contrário.
    toObject(excludeDisabled, caseSensitive, multiValue, sanitizeKeys) {
      const out = {};
      const chave = this._postman_listIndexKey;
      const sensivel = !this._postman_listIndexCaseInsensitive || caseSensitive;
      const varios = this._postman_listAllowsMultipleValues || multiValue;
      this.members.forEach((m) => {
        if (!ehObjeto(m) || !(chave in m) || (excludeDisabled && m.disabled) || (sanitizeKeys && !m[chave])) return;
        const k = sensivel ? m[chave] : String(m[chave]).toLowerCase();
        const v = m.valueOf();
        if (varios && tem(out, k)) {
          if (!Array.isArray(out[k])) out[k] = [out[k]];
          out[k].push(v);
        } else out[k] = v;
      });
      return out;
    }

    eachParent(iterator, context) {
      if (!ehFuncao(iterator)) return;
      let pai = this.__parent, anterior = this;
      while (pai) { iterator.call(context || this, pai, anterior); anterior = pai; pai = pai.__parent; }
    }

    toString() { return ehFuncao(this.Type.unparse) ? this.Type.unparse(this.members) : ''; }
    toJSON() { return this.members.map((m) => (ehObjeto(m) && ehFuncao(m.toJSON) ? m.toJSON() : m)); }
    static isPropertyList(o) { return o instanceof PropertyList; }
  }
  PropertyList._postman_propertyName = 'PropertyList';
