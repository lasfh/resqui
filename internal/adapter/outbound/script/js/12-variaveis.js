
  // ---------------------------------------------------------------- variáveis

  class Variable {
    constructor(def) {
      this.type = 'any';
      this.value = undefined;
      if (ehObjeto(def)) {
        aplicarBase(this, def);
        if ('key' in def) this.key = def.key; else if ('id' in def) this.key = def.id;
        this.update(def);
      }
    }
    update(o) {
      if (!ehObjeto(o)) return;
      if ('type' in o) this.valueType(o.type, 'value' in o);
      if ('value' in o) this.set(o.value);
      if ('system' in o) this.system = o.system;
      if ('disabled' in o) this.disabled = Boolean(o.disabled);
    }
    // set guarda o valor como veio quando o tipo é "any" (o padrão): um número
    // continua número DENTRO do script. A conversão para texto acontece só ao
    // substituir {{var}} e ao persistir. Uma função é guardada como função e
    // chamada a cada leitura.
    set(v) { this.value = ehFuncao(v) ? v : this.castIn(v); }
    get() { return this.castOut(ehFuncao(this.value) ? this.value() : this.value); }
    valueOf(v) { if (arguments.length) this.set(v); return this.get(); }
    toString() {
      const v = this.valueOf();
      if (v === null) return 'null';
      if (v === undefined || !ehFuncao(v.toString)) return '';
      return v.toString();
    }
    castIn(v) { return (Variable.types[this.type] || Variable.types.any).in(v); }
    castOut(v) { return (Variable.types[this.type] || Variable.types.any).out(v); }
    cast(v) { return this.castOut(v); }
    valueType(nome, semConverter) {
      if (ehNulo(nome)) return this.type;
      nome = String(nome).toLowerCase();
      if (nome === 'text') nome = 'string';
      if (!nome || !tem(Variable.types, nome)) return this.type;
      this.type = nome;
      if (!semConverter && !ehFuncao(this.value)) this.value = this.castIn(this.value);
      return this.type;
    }
    toJSON() {
      const o = {key: this.key, value: ehFuncao(this.value) ? this.get() : this.value, type: this.type};
      if (this.disabled) o.disabled = true;
      return o;
    }
    static isVariable(o) { return o instanceof Variable; }
  }
  const paraTextoJSON = (v) => { if (ehTexto(v)) return v; const j = emJSON(v); return j === undefined ? 'null' : j; };
  const deTextoJSON = (teste) => (v) => { try { const r = ehTexto(v) ? jsonParse(v) : v; return teste(r) ? r : undefined; } catch (e) { return undefined; } };
  Variable.types = {
    any: {in: (v) => v, out: (v) => v},
    string: {in: String, out: String},
    boolean: {in: Boolean, out: Boolean},
    number: {in: Number, out: Number},
    array: {in: paraTextoJSON, out: deTextoJSON(Array.isArray)},
    object: {in: paraTextoJSON, out: deTextoJSON((r) => ehObjeto(r) && !Array.isArray(r))},
  };
  Variable._postman_propertyName = 'Variable';
  Variable._postman_propertyIndexKey = 'key';

  class VariableList extends PropertyList {
    constructor(parent, populate) { super(Variable, parent, populate); }
    // Entre duplicatas vale a última que está ligada.
    oneNormalizedVariable(nome) {
      for (let i = this.members.length - 1; i >= 0; i--) {
        const v = this.members[i];
        if (v && v.key === nome && !v.disabled) return v;
      }
      return undefined;
    }
    replace(texto, overrides) { return substituir(texto, [].concat(overrides || [], [this])); }
    substitute(obj, overrides) { return substituirEm(obj, [].concat(overrides || [], [this])); }
    syncFromObject(obj, track, prune) {
      if (!ehObjeto(obj)) return;
      Object.keys(obj).forEach((k) => {
        const v = this.oneNormalizedVariable(k);
        if (v) v.set(obj[k]); else this.add({key: k, value: obj[k]});
      });
      if (prune !== false) this.remove((v) => !tem(obj, v.key));
    }
    syncToObject(alvo) {
      if (!ehObjeto(alvo)) return alvo;
      const atuais = this.toObject(true, true);
      Object.keys(alvo).forEach((k) => { if (!tem(atuais, k)) delete alvo[k]; });
      return Object.assign(alvo, atuais);
    }
    static isVariableList(o) { return o instanceof VariableList; }
  }
  VariableList._postman_propertyName = 'VariableList';

  // textoDaVariavel aplica a regra de conversão da substituição: vale o
  // toString() da variável (null vira "null", undefined vira texto vazio,
  // objeto vira "[object Object]"), e só quando o resultado é texto, número ou
  // booleano. undefined aqui significa "deixe o marcador como está".
  function textoDaVariavel(v) {
    let r;
    try { r = v.toString(); } catch (e) { return undefined; }
    const t = typeof r;
    return t === 'string' || t === 'number' || t === 'boolean' ? String(r) : undefined;
  }

  // substituir troca {{nome}} pelo valor. O algoritmo — as passadas, a ordem de
  // dentro para fora, o que fazer com o que não tem valor — é o vars.Expand do
  // Go, o mesmo usado fora dos scripts; daqui sai só a consulta, que conhece a
  // precedência das listas. As variáveis dinâmicas ({{$guid}}...) o Go resolve
  // sozinho quando a consulta não acha nada.
  function substituir(texto, listas) {
    if (!ehTexto(texto) || texto.indexOf('{{') < 0) return texto;
    return host.expand(texto, (nome) => {
      for (const lista of listas) {
        if (lista instanceof VariableList) {
          const v = lista.oneNormalizedVariable(nome);
          if (v) return textoDaVariavel(v);
        } else if (ehObjeto(lista) && tem(lista, nome)) {
          return textoDaVariavel({toString: () => (lista[nome] === null ? 'null' : (lista[nome] === undefined ? '' : lista[nome].toString()))});
        }
      }
      return undefined;
    });
  }
  function substituirEm(valor, listas, nivel) {
    nivel = nivel || 0;
    if (ehTexto(valor)) return substituir(valor, listas);
    if (nivel > 100) return valor;
    if (Array.isArray(valor)) return valor.map((v) => substituirEm(v, listas, nivel + 1));
    if (ehObjetoSimples(valor)) { const o = {}; Object.keys(valor).forEach((k) => { o[k] = substituirEm(valor[k], listas, nivel + 1); }); return o; }
    return valor;
  }

  // O que os escopos de pm.* registram de mutações é limitado em quantidade e
  // em bytes: a lista inteira volta para o Go no fim, e um laço que grava sem
  // parar não pode fazer o resultado crescer até o processo sofrer.
  const orcamento = {mutacoes: 0, bytesDeMutacoes: 0, bytesDeTestes: 0};

  // valorEmJSON devolve [valor, tamanho]: uma cópia do valor que com certeza
  // serializa, e quanto ela ocupa. O que não serializa (ciclo, toJSON que
  // lança) segue como o texto que a substituição daria.
  function valorEmJSON(v, texto) {
    const t = typeof v;
    if (v === null || v === undefined) return [null, 4];
    if (t === 'string') return [v, v.length + 2];
    if (t === 'boolean') return [v, 5];
    if (t === 'number') return [isFinite(v) ? v : null, 24];
    const j = emJSON(v);
    if (j === undefined) return [texto, texto.length + 2];
    return [jsonParse(j), j.length];
  }

  // VariableScope é um escopo (ambiente, globais, coleção, dados, local). As
  // "camadas" são os escopos mais largos consultados quando o próprio não tem
  // a variável; escrever, só no próprio. Nos escopos de pm.* cada escrita fica
  // anotada em `mutacoes`, que é o que volta para o Go — a lista de operações,
  // e não o escopo inteiro, para que o Go aplique só o que o script mexeu.
  class VariableScope {
    constructor(def, layers) {
      if (Array.isArray(def) || def instanceof VariableList) def = {values: def};
      def = ehObjeto(def) ? def : {};
      aplicarBase(this, def);
      this.values = new VariableList(this, def.values instanceof VariableList ? def.values.toJSON() : def.values);
      oculto(this, '_layers', []);
      oculto(this, '_rotulo', 'escopo');
      oculto(this, 'mutacoes', null);
      [].concat(layers || []).forEach((l) => this.addLayer(l));
    }
    addLayer(list) { if (list instanceof VariableList) this._layers.push(list); }
    // _rastrear liga o registro de mutações; só os escopos de pm.* o usam.
    _rastrear(rotulo) { this.mutacoes = []; this._rotulo = rotulo; return this; }
    _registrar(tupla, bytes) {
      if (!this.mutacoes) return;
      orcamento.mutacoes++;
      orcamento.bytesDeMutacoes += bytes + tupla[1].length;
      if (orcamento.mutacoes > limites.mutacoes) throw limite(traduzir('limiteDeMutacoes', this._rotulo, limites.mutacoes));
      if (orcamento.bytesDeMutacoes > limites.bytesDeMutacoes) throw limite(traduzir('bytesDeMutacoes', this._rotulo, limites.bytesDeMutacoes));
      this.mutacoes.push(tupla);
    }
    _achar(key) {
      const proprio = this.values.oneNormalizedVariable(key);
      if (proprio) return proprio;
      for (const l of this._layers) { const v = l.oneNormalizedVariable(key); if (v) return v; }
      return undefined;
    }
    has(key) { return this._achar(key) !== undefined; }
    get(key) { const v = this._achar(key); return v === undefined ? undefined : v.valueOf(); }
    set(key, value, type) {
      const existente = this.values.oneNormalizedVariable(key);
      const novo = {key, value};
      if (ehTexto(type)) novo.type = type;
      if (existente) existente.update(novo); else this.values.add(novo);
      if (!this.mutacoes) return;
      // O quarto elemento é o valor COMO TEXTO, pela mesma regra da
      // substituição de {{var}}. Vai pronto daqui porque só o JavaScript sabe
      // converter um valor de JavaScript (um objeto com toString próprio, por
      // exemplo); o Go grava esse texto sem reinventar a conversão.
      //
      // O valor é lido UMA vez: se for uma função, cada leitura é uma chamada,
      // e registrar a mutação não pode gastar duas.
      const guardada = this.values.oneNormalizedVariable(key);
      let texto = '', atual;
      try {
        atual = guardada ? guardada.get() : undefined;
        texto = atual === null ? 'null' : (atual === undefined || !ehFuncao(atual.toString) ? '' : String(atual.toString()));
      } catch (e) { texto = ''; }
      const seguro = valorEmJSON(atual, texto);
      this._registrar(['set', String(key), seguro[0], texto], seguro[1] + texto.length);
    }
    unset(key) {
      // As desligadas ficam: unset tira o que está valendo, não o que o
      // usuário deixou guardado desligado.
      this.values.remove((v) => v.key === key && !v.disabled);
      this._registrar(['unset', String(key)], 0);
    }
    clear() {
      const chaves = this.values.map((v) => String(v.key));
      this.values.clear();
      chaves.forEach((k) => this._registrar(['unset', k], 0));
    }
    replaceIn(template) {
      if (ehNulo(template)) return template;
      return substituirEm(template, [this.values].concat(this._layers));
    }
    // Variável desligada não existe: por padrão fica fora do objeto.
    toObject(excludeDisabled, caseSensitive) {
      const sem = excludeDisabled === undefined ? true : excludeDisabled;
      const out = {};
      this._layers.slice().reverse().concat([this.values]).forEach((l) => { Object.assign(out, l.toObject(sem, caseSensitive)); });
      return out;
    }
    variables(excludeDisabled, caseSensitive) { return this.toObject(excludeDisabled, caseSensitive); }
    syncVariablesFrom(obj, track, prune) { this.values.syncFromObject(obj, track, prune); }
    syncVariablesTo(obj) { return this.values.syncToObject(obj); }
    toJSON() {
      const o = {};
      if (this.id !== undefined) o.id = this.id;
      if (this.name !== undefined) o.name = this.name;
      o.values = this.values.toJSON();
      return o;
    }
    static isVariableScope(o) { return o instanceof VariableScope; }
  }
  VariableScope._postman_propertyName = 'VariableScope';
