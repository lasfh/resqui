
  // ---------------------------------------------------------------- plataforma
  //
  // Os globais que o Postman oferece e o goja não traz: os da plataforma web
  // (atob, crypto, TextEncoder, URL, structuredClone) e o Buffer do Node. São
  // JavaScript fino sobre funções de bytes do host — a parte que exige UTF-8,
  // base64 ou aleatoriedade de verdade está em Go.

  // globalPreguicoso define um global que só é construído na primeira leitura
  // e depois se substitui pelo valor. Montar tudo de saída custaria tempo em
  // toda execução, e a maioria dos scripts não usa Buffer nem URL.
  function globalPreguicoso(nome, construir) {
    let ocupado = false;
    const fixar = (v) => Object.defineProperty(global, nome, {value: v, writable: true, configurable: true, enumerable: false});
    Object.defineProperty(global, nome, {
      configurable: true, enumerable: false,
      get() {
        // Leitura durante a própria construção:
        // responde undefined e continua preguiçoso, em vez de recomeçar a
        // carga ou de se fixar num valor que ainda não existe.
        if (ocupado) return undefined;
        ocupado = true;
        let v;
        try { v = construir(); } finally { ocupado = false; }
        if (v === undefined) return undefined;
        fixar(v);
        return v;
      },
      // Permite reatribuição do global sem `var`/`let`.
      set(v) { fixar(v); },
    });
  }

  // Métodos abreviados, e não `function`, para que os globais não tenham a
  // propriedade `prototype` que uma função nativa de navegador não tem.
  const plataforma = {
    queueMicrotask(fn) {
      if (!ehFuncao(fn)) throw new TypeError(traduzir('queueMicrotaskSemFuncao'));
      Promise.resolve().then(fn);
    },
    // atob e btoa seguem o navegador: btoa recusa caracteres acima de U+00FF em
    // vez de codificá-los em UTF-8 por conta própria, e atob recusa o que não
    // é base64. Quem quer tolerância usa Buffer.from(texto, 'base64').
    btoa(dado) {
      if (arguments.length === 0) throw new TypeError(traduzir('btoaSemArgumento'));
      const r = host.btoa(String(dado));
      if (r === null) throw erroDeCaractere(traduzir('btoaForaDoLatin1'));
      return r;
    },
    atob(dado) {
      if (arguments.length === 0) throw new TypeError(traduzir('atobSemArgumento'));
      const r = host.atob(String(dado));
      if (r === null) throw erroDeCaractere(traduzir('atobInvalido'));
      return r;
    },
    structuredClone(valor) { return clonar(valor, new Map()); },
  };
  function erroDeCaractere(mensagem) {
    const e = new TypeError(mensagem);
    e.name = 'InvalidCharacterError';
    return e;
  }
  ['queueMicrotask', 'btoa', 'atob', 'structuredClone'].forEach((n) => {
    Object.defineProperty(global, n, {value: plataforma[n], writable: true, configurable: true, enumerable: false});
  });

  // clonar é o algoritmo de structuredClone para os tipos que um script de API
  // manipula. Função não tem clone, como no padrão.
  function clonar(v, vistos) {
    if (!ehObjeto(v)) {
      if (ehFuncao(v) || typeof v === 'symbol') { const e = new Error(traduzir('naoClonavel')); e.name = 'DataCloneError'; throw e; }
      return v;
    }
    if (vistos.has(v)) return vistos.get(v);
    let c;
    if (v instanceof Date) return new Date(v.getTime());
    if (v instanceof RegExp) return new RegExp(v.source, v.flags);
    if (v instanceof ArrayBuffer) return v.slice(0);
    if (ArrayBuffer.isView(v)) return v instanceof DataView ? new DataView(v.buffer.slice(0), v.byteOffset, v.byteLength) : v.slice();
    if (v instanceof Map) { c = new Map(); vistos.set(v, c); v.forEach((valor, chave) => c.set(clonar(chave, vistos), clonar(valor, vistos))); return c; }
    if (v instanceof Set) { c = new Set(); vistos.set(v, c); v.forEach((valor) => c.add(clonar(valor, vistos))); return c; }
    if (v instanceof Error) { c = new v.constructor(v.message); vistos.set(v, c); if (v.stack) c.stack = v.stack; if ('cause' in v) c.cause = clonar(v.cause, vistos); return c; }
    c = Array.isArray(v) ? new Array(v.length) : {};
    vistos.set(v, c);
    Object.keys(v).forEach((k) => { c[k] = clonar(v[k], vistos); });
    return c;
  }

  // ---- Guardas e remendos de builtins ----

  (function () {
    const definir = (alvo, nome, fn) => Object.defineProperty(alvo, nome, {value: fn, writable: true, configurable: true, enumerable: false});
    const excessoDeTexto = () => limite(traduzir('excessoDeTexto', limites.texto));
    const excessoDeItens = () => limite(traduzir('excessoDeItens', limites.itens));

    // Array aninhado dentro de array aninhado... convertido em texto é recursão
    // NATIVA no goja: nenhum quadro de JavaScript no caminho, então o limite de
    // pilha do runtime não a enxerga, e com profundidade suficiente a pilha da
    // goroutine estoura — erro fatal, que derruba o processo e não se recupera.
    // Passando o join por uma função JavaScript, cada nível volta a contar como
    // chamada, e o que seria uma queda vira um RangeError comum.
    const joinNativo = Array.prototype.join;
    definir(Array.prototype, 'join', function join(separador) {
      if (Array.isArray(this) && this.length > limites.itens) throw excessoDeItens();
      return joinNativo.call(this, separador);
    });

    // Uma única chamada nativa destas aloca o que pedirem, e a interrupção do
    // prazo não entra em código nativo: 'x'.repeat(1e12) segue até a memória
    // acabar. O teto barra o acidente e o ataque ingênuo — não o determinado.
    const repeatNativo = String.prototype.repeat;
    definir(String.prototype, 'repeat', function repeat(vezes) {
      const n = Number(vezes);
      if (n > 0 && !ehNulo(this) && String(this).length * n > limites.texto) throw excessoDeTexto();
      return repeatNativo.call(this, vezes);
    });
    ['padStart', 'padEnd'].forEach((nome) => {
      const nativo = String.prototype[nome];
      definir(String.prototype, nome, function (tamanho, preenchimento) {
        if (Number(tamanho) > limites.texto) throw excessoDeTexto();
        return arguments.length > 1 ? nativo.call(this, tamanho, preenchimento) : nativo.call(this, tamanho);
      });
    });
    const fillNativo = Array.prototype.fill;
    definir(Array.prototype, 'fill', function fill(valor, inicio, fim) {
      if (Array.isArray(this) && this.length > limites.itens) throw excessoDeItens();
      return fillNativo.apply(this, arguments);
    });
    // ArrayBuffer e os arrays tipados alocam de uma vez o que o tamanho pedir:
    // `new Float64Array(3e8)` são 2,4 GB numa instrução só. O teto em bytes é
    // o mesmo do Buffer. O construtor vira uma função que confere o tamanho e
    // constrói o original com o mesmo new.target — assim `extends` (o Buffer é
    // subclasse de Uint8Array) continua funcionando. Não é um Proxy porque o
    // instanceof do goja recusa Proxy à direita. A função herda do original o
    // protótipo, os estáticos (from, of, isView, BYTES_PER_ELEMENT) e o nome,
    // e o `constructor` do protótipo passa a apontá-la, para
    // `x.constructor === Uint8Array` continuar verdadeiro. A troca é
    // preguiçosa, na primeira leitura do global: montar as treze funções em
    // toda execução custava um terço das alocações do bootstrap.
    const maxBytes = limites.texto * 4;
    const excessoDeBytes = () => limite(traduzir('excessoDeBytes', maxBytes));
    const arrayBufferOriginal = ArrayBuffer;
    ['ArrayBuffer', 'Int8Array', 'Uint8Array', 'Uint8ClampedArray', 'Int16Array', 'Uint16Array', 'Int32Array', 'Uint32Array', 'Float32Array',
      'Float64Array', 'BigInt64Array', 'BigUint64Array', 'Float16Array'].forEach((nome) => {
      const original = global[nome];
      if (!ehFuncao(original)) return;
      globalPreguicoso(nome, () => guardarConstrutor(nome, original));
    });
    function guardarConstrutor(nome, original) {
      const largura = original.BYTES_PER_ELEMENT || 1;
      const guardado = function () {
        if (new.target === undefined) throw new TypeError("Constructor " + nome + " requires 'new'");
        const a = arguments[0];
        // Só o tamanho pedido por número e o de um array-like (`{length: n}`)
        // alocam do nada; de um ArrayBuffer existente não sai byte novo.
        const n = typeof a === 'number' ? a : (ehObjeto(a) && !(a instanceof arrayBufferOriginal) && !arrayBufferOriginal.isView(a) && typeof a.length === 'number' ? a.length : 0);
        if (n * largura > maxBytes) throw excessoDeBytes();
        return Reflect.construct(original, arguments, new.target);
      };
      Reflect.ownKeys(original).forEach((k) => {
        if (k === 'prototype') return;
        const d = Object.getOwnPropertyDescriptor(original, k);
        d.configurable = true;
        Object.defineProperty(guardado, k, d);
      });
      Object.defineProperty(guardado, 'prototype', {value: original.prototype, writable: false, enumerable: false, configurable: false});
      Object.setPrototypeOf(guardado, Object.getPrototypeOf(original));
      definir(original.prototype, 'constructor', guardado);
      return guardado;
    }

    const fromNativo = Array.from;
    definir(Array, 'from', function from(fonte) {
      if (ehObjeto(fonte) && !Array.isArray(fonte) && typeof fonte.length === 'number' && fonte.length > limites.itens && !ehFuncao(fonte[Symbol.iterator])) throw excessoDeItens();
      return fromNativo.apply(this, arguments);
    });

    // No goja, Number.prototype.toLocaleString é o próprio toString(radix): um
    // locale no primeiro argumento vira base numérica e lança RangeError. Aqui o
    // locale é aceito e ignorado, e o número sai agrupado como em en-US — o
    // script não quebra, que é o que importa sem Intl.
    definir(Number.prototype, 'toLocaleString', function toLocaleString(locales, opcoes) {
      const n = Number(this);
      if (!isFinite(n)) return String(n);
      const o = ehObjeto(opcoes) ? opcoes : {};
      const min = Math.min(Math.max(Number(o.minimumFractionDigits) || 0, 0), 20);
      const max = Math.min(Math.max(o.maximumFractionDigits === undefined ? Math.max(3, min) : Number(o.maximumFractionDigits) || 0, min), 20);
      let [inteiro, fracao = ''] = Math.abs(n).toFixed(max).split('.');
      fracao = fracao.replace(/0+$/, '');
      while (fracao.length < min) fracao += '0';
      inteiro = inteiro.replace(/\B(?=(\d{3})+(?!\d))/g, ',');
      return (n < 0 ? '-' : '') + inteiro + (fracao ? '.' + fracao : '');
    });
  })();

  // ---- Bytes ----

  // janela devolve [buffer, início, tamanho] de qualquer coisa que guarde
  // bytes: ArrayBuffer, array tipado, DataView ou Buffer. `mensagem` é a
  // chave do texto do erro, uma frase inteira por caso (o substantivo muda de
  // gênero e de número de uma língua para outra); `onde` é o nome da API,
  // quando a frase o pede.
  function janela(dado, mensagem, onde) {
    if (dado instanceof ArrayBuffer) return [dado, 0, dado.byteLength];
    if (ArrayBuffer.isView(dado)) return [dado.buffer, dado.byteOffset, dado.byteLength];
    throw new TypeError(traduzir(mensagem || 'semBytesArgumento', onde));
  }

  // textoDeBytes lê como UTF-8 os bytes que um script entregou em qualquer das
  // formas acima — ou na forma JSON de um Buffer do Node.
  function textoDeBytes(dado) {
    if (ehTexto(dado)) return dado;
    if (ehObjeto(dado) && dado.type === 'Buffer' && Array.isArray(dado.data)) dado = new Uint8Array(dado.data);
    if (Array.isArray(dado)) dado = new Uint8Array(dado);
    try { const j = janela(dado); return host.decode(j[0], j[1], j[2], 'utf8', false, true); } catch (e) { return ''; }
  }

  class TextEncoder {
    get encoding() { return 'utf-8'; }
    encode(texto) { return new Uint8Array(host.encode(texto === undefined ? '' : String(texto), 'utf8')); }
    encodeInto(texto, destino) {
      if (!(destino instanceof Uint8Array)) throw new TypeError(traduzir('encodeIntoSemDestino'));
      texto = String(texto);
      // Só entram caracteres inteiros: um caractere que não cabe fica de fora.
      let lidos = 0, escritos = 0;
      while (lidos < texto.length) {
        const cp = texto.codePointAt(lidos);
        const unidades = cp > 0xffff ? 2 : 1;
        const tam = cp < 0x80 ? 1 : (cp < 0x800 ? 2 : (cp < 0x10000 ? 3 : 4));
        if (escritos + tam > destino.length) break;
        destino.set(new Uint8Array(host.encode(texto.substr(lidos, unidades), 'utf8')), escritos);
        lidos += unidades; escritos += tam;
      }
      return {read: lidos, written: escritos};
    }
  }

  class TextDecoder {
    constructor(rotulo, opcoes) {
      const nome = rotulo === undefined ? 'utf-8' : String(rotulo).trim().toLowerCase();
      const conhecidas = {'utf-8': 'utf-8', utf8: 'utf-8', 'unicode-1-1-utf-8': 'utf-8', 'utf-16le': 'utf-16le', 'utf-16': 'utf-16le', ucs2: 'utf-16le', 'ucs-2': 'utf-16le', latin1: 'windows-1252', 'iso-8859-1': 'windows-1252', 'windows-1252': 'windows-1252', ascii: 'windows-1252', 'us-ascii': 'windows-1252'};
      if (!tem(conhecidas, nome)) throw new RangeError(traduzir('codificacaoNaoSuportada', nome));
      oculto(this, '_enc', conhecidas[nome], false);
      oculto(this, '_fatal', Boolean(opcoes && opcoes.fatal), false);
      oculto(this, '_bom', Boolean(opcoes && opcoes.ignoreBOM), false);
    }
    get encoding() { return this._enc; }
    get fatal() { return this._fatal; }
    get ignoreBOM() { return this._bom; }
    decode(dado) {
      if (dado === undefined) return '';
      const j = janela(dado, 'semBytesDoDecode');
      const interno = this._enc === 'utf-8' ? 'utf8' : (this._enc === 'utf-16le' ? 'utf16le' : 'latin1');
      return host.decode(j[0], j[1], j[2], interno, this._fatal, !this._bom);
    }
  }
  global.TextEncoder = TextEncoder;
  global.TextDecoder = TextDecoder;
  Object.defineProperty(global, 'TextEncoder', {enumerable: false});
  Object.defineProperty(global, 'TextDecoder', {enumerable: false});

  // ---- crypto ----

  // O subconjunto da Web Crypto que scripts de API usam: aleatoriedade, UUID,
  // resumo e HMAC. O crypto-js 4 depende dele: procura `globalThis.crypto` AO
  // SER CARREGADO e usa getRandomValues para sortear — por isso este objeto
  // existe antes de qualquer biblioteca.
  const nomeDoAlgoritmo = (a) => String(ehObjeto(a) ? a.name : a).toUpperCase();
  const RESUMOS = {'SHA-1': 20, 'SHA-256': 32, 'SHA-384': 48, 'SHA-512': 64};
  function resumoDe(a, onde) {
    const nome = nomeDoAlgoritmo(a);
    if (!tem(RESUMOS, nome)) throw new Error(traduzir('resumoNaoSuportado', onde, nome));
    return nome;
  }
  const semSuporteSutil = (nome) => function () { return Promise.reject(new Error(traduzir('sutilNaoSuportado', nome))); };
  const prometer = (fn) => function () { try { return Promise.resolve(fn.apply(null, arguments)); } catch (e) { return Promise.reject(e); } };
  const bytesDaChave = new WeakMap();
  function exigirChaveHMAC(algoritmo, chave, uso) {
    if (nomeDoAlgoritmo(algoritmo) !== 'HMAC') throw new Error(traduzir('soHMAC', uso));
    if (!bytesDaChave.has(chave)) throw new TypeError(traduzir('chaveDeOutraOrigem', uso));
    if (chave.usages.indexOf(uso) < 0) throw new Error(traduzir('chaveSemUso', uso));
    return bytesDaChave.get(chave);
  }
  function assinarHMAC(chave, bytes, dado) {
    const d = janela(dado, 'semBytesDados', 'crypto.subtle');
    return host.hmac(chave.algorithm.hash.name, bytes.buffer, bytes.byteOffset, bytes.byteLength, d[0], d[1], d[2]);
  }
  const cryptoDoScript = {
    getRandomValues(alvo) {
      if (!ArrayBuffer.isView(alvo) || alvo instanceof DataView || alvo instanceof Float32Array || alvo instanceof Float64Array) {
        throw new TypeError(traduzir('getRandomValuesSemInteiros'));
      }
      host.randomFill(alvo.buffer, alvo.byteOffset, alvo.byteLength);
      return alvo;
    },
    randomUUID() { return host.uuid(); },
    subtle: {
      digest: prometer((algoritmo, dado) => {
        const d = janela(dado, 'semBytesDados', 'crypto.subtle.digest');
        return host.digest(resumoDe(algoritmo, 'crypto.subtle.digest'), d[0], d[1], d[2]);
      }),
      importKey: prometer((formato, material, algoritmo, extraivel, usos) => {
        if (formato !== 'raw') throw new Error(traduzir('soFormatoRaw'));
        if (nomeDoAlgoritmo(algoritmo) !== 'HMAC') throw new Error(traduzir('soHMAC', 'importKey'));
        const j = janela(material, 'semBytesChave');
        const chave = Object.freeze({type: 'secret', extractable: Boolean(extraivel), algorithm: Object.freeze({name: 'HMAC', hash: Object.freeze({name: resumoDe(algoritmo.hash, 'crypto.subtle.importKey')}), length: j[2] * 8}), usages: Object.freeze([].concat(usos || []).map(String))});
        // A cópia desvincula a chave do buffer do script, que pode ser reusado.
        bytesDaChave.set(chave, new Uint8Array(j[0].slice(j[1], j[1] + j[2])));
        return chave;
      }),
      exportKey: prometer((formato, chave) => {
        if (formato !== 'raw' || !bytesDaChave.has(chave)) throw new Error(traduzir('exportarSoRaw'));
        if (!chave.extractable) throw new Error(traduzir('chaveNaoExtraivel'));
        return bytesDaChave.get(chave).slice().buffer;
      }),
      sign: prometer((algoritmo, chave, dado) => assinarHMAC(chave, exigirChaveHMAC(algoritmo, chave, 'sign'), dado)),
      verify: prometer((algoritmo, chave, assinatura, dado) => {
        const esperado = new Uint8Array(assinarHMAC(chave, exigirChaveHMAC(algoritmo, chave, 'verify'), dado));
        const j = janela(assinatura, 'semBytesAssinatura');
        const dada = new Uint8Array(j[0], j[1], j[2]);
        // Sem atalho na primeira diferença: o tempo não deve dizer onde errou.
        let diferenca = esperado.length ^ dada.length;
        for (let i = 0; i < esperado.length; i++) diferenca |= esperado[i] ^ (i < dada.length ? dada[i] : 0);
        return diferenca === 0;
      }),
    },
  };
  ['encrypt', 'decrypt', 'generateKey', 'deriveKey', 'deriveBits', 'wrapKey', 'unwrapKey'].forEach((n) => { cryptoDoScript.subtle[n] = semSuporteSutil(n); });
  Object.defineProperty(global, 'crypto', {value: cryptoDoScript, writable: true, configurable: true, enumerable: false});

  // ---- Buffer ----

  // O Buffer do Node, como subclasse de Uint8Array — que é o que ele é no Node
  // também. `Buffer.from(texto).toString('base64')` está em toda coleção que
  // monta um header Authorization à mão.
  function criarBuffer() {
    const MAXIMO = limites.texto * 4;
    const CODIFICACOES = ['utf8', 'utf-8', 'hex', 'base64', 'base64url', 'latin1', 'binary', 'ascii', 'utf16le', 'utf-16le', 'ucs2', 'ucs-2'];
    const tamanhoValido = (n) => {
      if (typeof n !== 'number' || isNaN(n)) throw new TypeError('The "size" argument must be of type number.');
      if (n < 0 || n > MAXIMO) throw new RangeError('The value of "size" is out of range. It must be >= 0 && <= ' + MAXIMO + '.');
      return Math.floor(n);
    };
    const visao = (b) => new DataView(b.buffer, b.byteOffset, b.byteLength);
    const limitar = (v, padrao, max) => { v = v === undefined ? padrao : Math.trunc(Number(v)) || 0; return v < 0 ? Math.max(max + v, 0) : Math.min(v, max); };
    // agulha transforma o que se procura num Buffer em bytes.
    const agulha = (valor, enc) => (ehTexto(valor) ? new Uint8Array(host.encode(valor, enc)) : (ArrayBuffer.isView(valor) ? new Uint8Array(valor.buffer, valor.byteOffset, valor.byteLength) : null));
    function procurar(b, alvo, de, paraTras) {
      if (alvo.length === 0) return paraTras ? b.length : Math.min(de, b.length);
      const ultimo = b.length - alvo.length;
      for (let i = paraTras ? Math.min(de, ultimo) : de; paraTras ? i >= 0 : i <= ultimo; i += paraTras ? -1 : 1) {
        let j = 0;
        while (j < alvo.length && b[i + j] === alvo[j]) j++;
        if (j === alvo.length) return i;
      }
      return -1;
    }

    class Buffer extends Uint8Array {
      // O construtor também atende a espécie de Uint8Array (subarray, map e
      // slice criam o resultado com `new this.constructor(...)`), então o que
      // não é texto passa adiante como veio.
      constructor(arg, encOuInicio, tamanho) {
        if (ehTexto(arg)) super(host.encode(arg, encOuInicio));
        else if (typeof arg === 'number') super(tamanhoValido(arg));
        else if (arg instanceof ArrayBuffer) super(arg, encOuInicio, tamanho);
        else super(arg);
      }
      static from(valor, encOuInicio, tamanho) {
        if (ehTexto(valor)) return new Buffer(host.encode(valor, encOuInicio));
        if (valor instanceof ArrayBuffer) return new Buffer(valor, encOuInicio, tamanho);
        if (ArrayBuffer.isView(valor)) return new Buffer(valor instanceof DataView ? new Uint8Array(valor.buffer.slice(valor.byteOffset, valor.byteOffset + valor.byteLength)) : valor);
        if (Array.isArray(valor)) return new Buffer(valor);
        if (ehObjeto(valor)) {
          if (valor.type === 'Buffer' && Array.isArray(valor.data)) return new Buffer(valor.data);
          if (typeof valor.length === 'number') return new Buffer(Array.prototype.slice.call(valor));
          const primitivo = ehFuncao(valor.valueOf) ? valor.valueOf() : valor;
          if (primitivo !== valor && !ehNulo(primitivo)) return Buffer.from(primitivo, encOuInicio, tamanho);
        }
        throw new TypeError('The first argument must be of type string or an instance of Buffer, ArrayBuffer, or Array or an Array-like Object.');
      }
      static of() { return new Buffer(Array.prototype.slice.call(arguments)); }
      static alloc(n, preenchimento, enc) {
        const b = new Buffer(tamanhoValido(n));
        if (preenchimento !== undefined && preenchimento !== 0) b.fill(preenchimento, 0, b.length, enc);
        return b;
      }
      static allocUnsafe(n) { return new Buffer(tamanhoValido(n)); }
      static allocUnsafeSlow(n) { return new Buffer(tamanhoValido(n)); }
      static isBuffer(o) { return o instanceof Buffer; }
      static isEncoding(enc) { return ehTexto(enc) && CODIFICACOES.indexOf(enc.toLowerCase()) >= 0; }
      static byteLength(valor, enc) {
        if (ehTexto(valor)) return ehNulo(enc) || /^utf-?8$/i.test(enc) ? bytesEmUTF8(valor) : host.encode(valor, enc).byteLength;
        if (valor instanceof ArrayBuffer || ArrayBuffer.isView(valor)) return valor.byteLength;
        throw new TypeError('The "string" argument must be of type string or an instance of Buffer or ArrayBuffer.');
      }
      static concat(lista, total) {
        if (!Array.isArray(lista)) throw new TypeError('The "list" argument must be an instance of Array.');
        const partes = lista.map((p) => { if (!(p instanceof Uint8Array)) throw new TypeError('The "list" argument must contain only instances of Buffer or Uint8Array.'); return p; });
        if (total === undefined) total = partes.reduce((n, p) => n + p.length, 0);
        const out = Buffer.alloc(total);
        let pos = 0;
        for (const p of partes) {
          if (pos >= total) break;
          const cabe = Math.min(p.length, total - pos);
          out.set(cabe === p.length ? p : p.subarray(0, cabe), pos);
          pos += cabe;
        }
        return out;
      }
      static compare(a, b) {
        if (!(a instanceof Uint8Array) || !(b instanceof Uint8Array)) throw new TypeError('The "buf1" and "buf2" arguments must be instances of Buffer or Uint8Array.');
        const n = Math.min(a.length, b.length);
        for (let i = 0; i < n; i++) if (a[i] !== b[i]) return a[i] < b[i] ? -1 : 1;
        return a.length === b.length ? 0 : (a.length < b.length ? -1 : 1);
      }

      toString(enc, inicio, fim) {
        inicio = limitar(inicio, 0, this.length); fim = limitar(fim, this.length, this.length);
        if (fim <= inicio) return '';
        return host.decode(this.buffer, this.byteOffset + inicio, fim - inicio, enc, false, false);
      }
      toLocaleString(enc, inicio, fim) { return this.toString(enc, inicio, fim); }
      toJSON() { return {type: 'Buffer', data: Array.prototype.slice.call(this)}; }
      equals(outro) { return Buffer.compare(this, outro) === 0; }
      compare(outro, oi, of, ti, tf) {
        if (!(outro instanceof Uint8Array)) throw new TypeError('The "target" argument must be an instance of Buffer or Uint8Array.');
        return Buffer.compare(this.subarray(limitar(ti, 0, this.length), limitar(tf, this.length, this.length)), outro.subarray(limitar(oi, 0, outro.length), limitar(of, outro.length, outro.length)));
      }
      // No Node, slice de Buffer é uma janela sobre a mesma memória — ao
      // contrário de Uint8Array.prototype.slice, que copia.
      slice(inicio, fim) { return this.subarray(inicio, fim); }
      write(texto, inicio, tamanho, enc) {
        if (ehTexto(inicio)) { enc = inicio; inicio = 0; tamanho = undefined; } else if (ehTexto(tamanho)) { enc = tamanho; tamanho = undefined; }
        inicio = limitar(inicio, 0, this.length);
        const bytes = new Uint8Array(host.encode(String(texto), enc));
        const n = Math.min(bytes.length, this.length - inicio, tamanho === undefined ? Infinity : Math.max(Number(tamanho) || 0, 0));
        this.set(n === bytes.length ? bytes : bytes.subarray(0, n), inicio);
        return n;
      }
      fill(valor, inicio, fim, enc) {
        if (ehTexto(inicio)) { enc = inicio; inicio = undefined; fim = undefined; } else if (ehTexto(fim)) { enc = fim; fim = undefined; }
        inicio = limitar(inicio, 0, this.length); fim = limitar(fim, this.length, this.length);
        const padrao = agulha(valor, enc);
        if (!padrao) { super.fill(Number(valor) & 255, inicio, fim); return this; }
        if (padrao.length === 0) { super.fill(0, inicio, fim); return this; }
        for (let i = inicio, j = 0; i < fim; i++, j = (j + 1) % padrao.length) this[i] = padrao[j];
        return this;
      }
      indexOf(valor, de, enc) {
        if (ehTexto(de)) { enc = de; de = 0; }
        const alvo = agulha(valor, enc);
        if (!alvo) return super.indexOf(Number(valor) & 255, de);
        return procurar(this, alvo, limitar(de, 0, this.length), false);
      }
      lastIndexOf(valor, de, enc) {
        if (ehTexto(de)) { enc = de; de = undefined; }
        const alvo = agulha(valor, enc);
        if (!alvo) return de === undefined ? super.lastIndexOf(Number(valor) & 255) : super.lastIndexOf(Number(valor) & 255, de);
        return procurar(this, alvo, limitar(de, this.length, this.length), true);
      }
      includes(valor, de, enc) { return this.indexOf(valor, de, enc) !== -1; }
      copy(destino, destinoInicio, inicio, fim) {
        if (!(destino instanceof Uint8Array)) throw new TypeError('The "target" argument must be an instance of Buffer or Uint8Array.');
        destinoInicio = limitar(destinoInicio, 0, destino.length); inicio = limitar(inicio, 0, this.length); fim = limitar(fim, this.length, this.length);
        const n = Math.max(Math.min(fim - inicio, destino.length - destinoInicio), 0);
        if (n > 0) destino.set(this.subarray(inicio, inicio + n), destinoInicio);
        return n;
      }
      get parent() { return this.buffer; }
    }
    // A família read*/write* inteira sai de uma tabela: nome do Node, método
    // do DataView e tamanho em bytes.
    [['UInt8', 'Uint8', 1], ['UInt16', 'Uint16', 2], ['UInt32', 'Uint32', 4], ['Int8', 'Int8', 1], ['Int16', 'Int16', 2], ['Int32', 'Int32', 4],
      ['Float', 'Float32', 4], ['Double', 'Float64', 8], ['BigInt64', 'BigInt64', 8], ['BigUInt64', 'BigUint64', 8]].forEach((linha) => {
      const nome = linha[0], dv = linha[1], bytes = linha[2];
      (bytes === 1 ? [''] : ['LE', 'BE']).forEach((ordem) => {
        const pequeno = ordem === 'LE';
        const conferir = (b, posicao) => {
          posicao = posicao === undefined ? 0 : posicao;
          if (typeof posicao !== 'number' || posicao < 0 || posicao + bytes > b.length || Math.floor(posicao) !== posicao) throw new RangeError('The value of "offset" is out of range.');
          return posicao;
        };
        const ler = function (posicao) { posicao = conferir(this, posicao); return visao(this)['get' + dv](posicao, pequeno); };
        const gravar = function (valor, posicao) { posicao = conferir(this, posicao); visao(this)['set' + dv](posicao, valor, pequeno); return posicao + bytes; };
        [nome, nome.replace('UInt', 'Uint')].forEach((apelido) => {
          oculto(Buffer.prototype, 'read' + apelido + ordem, ler);
          oculto(Buffer.prototype, 'write' + apelido + ordem, gravar);
        });
      });
    });
    Buffer.poolSize = 8192;
    return Buffer;
  }
  globalPreguicoso('Buffer', criarBuffer);

  // ---- URL e URLSearchParams ----

  // As classes do padrão WHATWG. A análise e a codificação são do host
  // (url.go); aqui ficam as propriedades, os setters e a lista de parâmetros.
  function criarClassesDeURL() {
    const bemFormado = (s) => (ehFuncao(s.toWellFormed) ? s.toWellFormed() : s);
    const codificarForm = (s) => encodeURIComponent(bemFormado(String(s))).replace(/%20/g, '+').replace(/[!'()~]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase());
    const ehHex = (b) => (b >= 48 && b <= 57) || (b >= 65 && b <= 70) || (b >= 97 && b <= 102);
    function decodificarForm(s) {
      s = s.replace(/\+/g, ' ');
      if (s.indexOf('%') < 0) return s;
      try { return decodeURIComponent(s); } catch (e) { /* sequência inválida: segue pelo caminho tolerante */ }
      const bytes = new Uint8Array(host.encode(s, 'utf8'));
      const out = [];
      for (let i = 0; i < bytes.length; i++) {
        if (bytes[i] === 37 && i + 2 < bytes.length && ehHex(bytes[i + 1]) && ehHex(bytes[i + 2])) { out.push(parseInt(String.fromCharCode(bytes[i + 1], bytes[i + 2]), 16)); i += 2; } else out.push(bytes[i]);
      }
      const u = new Uint8Array(out);
      return host.decode(u.buffer, 0, u.length, 'utf8', false, false);
    }

    class URLSearchParams {
      constructor(inicial) {
        oculto(this, '_lista', []);
        oculto(this, '_url', null);
        if (ehNulo(inicial)) return;
        if (inicial instanceof URLSearchParams) this._lista = inicial._lista.map((p) => p.slice());
        else if (ehObjeto(inicial)) {
          if (ehFuncao(inicial[Symbol.iterator])) {
            for (const par of inicial) {
              const p = Array.from(par);
              if (p.length !== 2) throw new TypeError(traduzir('parDeDoisItens'));
              this._lista.push([String(p[0]), String(p[1])]);
            }
          } else Object.keys(inicial).forEach((k) => this._lista.push([k, String(inicial[k])]));
        } else this._analisar(String(inicial));
      }
      _analisar(texto) {
        if (texto.charAt(0) === '?') texto = texto.slice(1);
        this._lista = [];
        texto.split('&').forEach((par) => {
          if (!par) return;
          const i = par.indexOf('=');
          this._lista.push([decodificarForm(i < 0 ? par : par.slice(0, i)), decodificarForm(i < 0 ? '' : par.slice(i + 1))]);
        });
      }
      // _mudou leva a lista de volta para a URL dona, para que href e search
      // acompanhem o que se faz em searchParams.
      _mudou() { if (this._url) this._url._definirBusca(this.toString()); }
      get size() { return this._lista.length; }
      append(k, v) { this._lista.push([String(k), String(v)]); this._mudou(); }
      delete(k, v) {
        k = String(k);
        this._lista = this._lista.filter((p) => !(p[0] === k && (v === undefined || p[1] === String(v))));
        this._mudou();
      }
      get(k) { k = String(k); const p = this._lista.find((x) => x[0] === k); return p ? p[1] : null; }
      getAll(k) { k = String(k); return this._lista.filter((p) => p[0] === k).map((p) => p[1]); }
      has(k, v) { k = String(k); return this._lista.some((p) => p[0] === k && (v === undefined || p[1] === String(v))); }
      set(k, v) {
        k = String(k); v = String(v);
        const i = this._lista.findIndex((p) => p[0] === k);
        if (i < 0) this._lista.push([k, v]);
        else { this._lista[i][1] = v; this._lista = this._lista.filter((p, j) => j <= i || p[0] !== k); }
        this._mudou();
      }
      sort() {
        this._lista = this._lista.map((p, i) => [p, i]).sort((a, b) => (a[0][0] < b[0][0] ? -1 : (a[0][0] > b[0][0] ? 1 : a[1] - b[1]))).map((x) => x[0]);
        this._mudou();
      }
      forEach(cb, ctx) { this._lista.slice().forEach((p) => cb.call(ctx, p[1], p[0], this)); }
      keys() { return this._lista.map((p) => p[0])[Symbol.iterator](); }
      values() { return this._lista.map((p) => p[1])[Symbol.iterator](); }
      entries() { return this._lista.map((p) => p.slice())[Symbol.iterator](); }
      [Symbol.iterator]() { return this.entries(); }
      toString() { return this._lista.map((p) => codificarForm(p[0]) + '=' + codificarForm(p[1])).join('&'); }
    }

    const PARTES = ['protocol', 'username', 'password', 'host', 'hostname', 'port', 'pathname', 'search', 'hash'];
    class URL {
      constructor(url, base) {
        const json = host.urlParse(String(url), base === undefined ? undefined : String(base));
        if (json === null) { const e = new TypeError('Invalid URL'); e.code = 'ERR_INVALID_URL'; throw e; }
        oculto(this, '_p', jsonParse(json));
        const sp = new URLSearchParams(this._p.search);
        sp._url = this;
        oculto(this, '_sp', sp, false);
      }
      _aplicar(parte, valor) {
        const json = host.urlSet(this._p.href, parte, String(valor));
        if (json === null) return;
        this._p = jsonParse(json);
        this._sp._analisar(this._p.search);
      }
      // Chamado por searchParams: a lista de lá é a que vale, então só o
      // texto da URL é refeito.
      _definirBusca(texto) {
        const json = host.urlSet(this._p.href, 'search', texto);
        if (json !== null) this._p = jsonParse(json);
      }
      get href() { return this._p.href; }
      set href(v) {
        const json = host.urlParse(String(v), undefined);
        if (json === null) throw new TypeError('Invalid URL');
        this._p = jsonParse(json);
        this._sp._analisar(this._p.search);
      }
      get origin() { return this._p.origin; }
      get searchParams() { return this._sp; }
      toString() { return this._p.href; }
      toJSON() { return this._p.href; }
      static canParse(url, base) { return host.urlParse(String(url), base === undefined ? undefined : String(base)) !== null; }
      static parse(url, base) { try { return new URL(url, base); } catch (e) { return null; } }
    }
    PARTES.forEach((parte) => {
      Object.defineProperty(URL.prototype, parte, {
        configurable: true, enumerable: true,
        get() { return this._p[parte]; },
        set(v) { this._aplicar(parte, v); },
      });
    });
    return {URL, URLSearchParams};
  }
  let classesDeURL = null;
  const obterClassesDeURL = () => classesDeURL || (classesDeURL = criarClassesDeURL());
  globalPreguicoso('URL', () => obterClassesDeURL().URL);
  globalPreguicoso('URLSearchParams', () => obterClassesDeURL().URLSearchParams);
