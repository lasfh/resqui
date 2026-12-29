// O prelúdio do runtime de uma coleção: roda antes de qualquer código de mock
// e devolve ao Go as funções com que ele conversa com o JavaScript. Nada do
// Go vai para o global — o código do mock enxerga o req e o ctx que recebe e,
// como no navegador, os temporizadores (setTimeout e afins), que são funções
// deste prelúdio.
//
// Tudo o que o prelúdio usa é guardado na entrada (JSON.parse e stringify,
// Object.keys, String...), antes de o código do mock poder trocá-los. O que
// o prelúdio serializa — os envelopes, a lista de headers, cada par e os
// logs — não herda de protótipo nenhum (lista()): os mocks da coleção dividem
// o runtime, e um toJSON posto no Array.prototype ou no Object.prototype por
// um deles trocaria os headers e os logs de todos os outros. Os valores do
// próprio código — o body que um mock devolve como objeto e o ctx.state —
// continuam passando por esse toJSON, de qualquer mock da coleção: são dados
// do código da coleção, no mesmo domínio de confiança. O pai confere de novo
// tudo o que sai daqui, então o que se protege é a utilidade da resposta e
// da mensagem de erro, não a fronteira.
(function (host, limitesTexto) {
  'use strict';
  const parse = JSON.parse;
  const stringify = JSON.stringify;
  const limites = parse(limitesTexto);
  const isArray = Array.isArray;
  const keys = Object.keys;
  const create = Object.create;
  const defineProperty = Object.defineProperty;
  const getOwnPropertyDescriptor = Object.getOwnPropertyDescriptor;
  const getPrototypeOf = Object.getPrototypeOf;
  const setPrototypeOf = Object.setPrototypeOf;
  const ownKeys = Reflect.ownKeys;
  const construct = Reflect.construct;
  const apply = Reflect.apply;
  const Str = String;
  const isInteger = Number.isInteger;
  const floor = Math.floor;
  const sliceDeTexto = String.prototype.slice;
  const indexOf = String.prototype.indexOf;
  const minusculas = String.prototype.toLowerCase;
  const partir = String.prototype.split;
  const aparar = String.prototype.trim;
  const Num = Number;
  const entao = Promise.prototype.then;
  const MapaFraco = WeakMap;
  const pegarDoMapa = WeakMap.prototype.get;
  const porNoMapa = WeakMap.prototype.set;
  const ErroDeFaixa = RangeError;
  const ErroDeTipo = TypeError;
  const global = globalThis;

  // Comparar um valor do código do mock com === só depois de saber o tipo
  // (typeof): no goja, `s === undefined` com s uma corda preguiçosa (s += s
  // trinta vezes) achata a corda inteira — 1 GiB numa chamada nativa.

  // pôr acrescenta ao fim de uma lista nossa sem passar por um setter que o
  // código do mock tenha posto no Array.prototype.
  function por(lista, valor) {
    defineProperty(lista, lista.length, {value: valor, writable: true, enumerable: true, configurable: true});
  }
  // lista é um array sem protótipo: continua array para o stringify (que olha
  // Array.isArray, e não a herança), mas um toJSON do Array.prototype ou do
  // Object.prototype não o alcança. Os itens vêm como argumentos.
  function lista() {
    const l = [];
    setPrototypeOf(l, null);
    for (let i = 0; i < arguments.length; i++) por(l, arguments[i]);
    return l;
  }
  // cortar corta um texto em n caracteres. Acima de 1 Mi caracteres nem o
  // corte: o slice de uma corda preguiçosa a achata inteira.
  function cortar(texto, n) {
    if (texto.length > 1 << 20) return '[string of ' + texto.length + ' characters]';
    return texto.length > n ? apply(sliceDeTexto, texto, [0, n]) : texto;
  }

  // --- tetos do lado do JavaScript -----------------------------------------
  //
  // Os mesmos dos scripts (internal/adapter/outbound/script/js/21-plataforma.js):
  // chamadas nativas alocam sem entrar no prazo do Interrupt. Com o teto, o
  // erro vira RangeError no estilo do V8 em vez de derrubar o trabalhador.
  const definir = (alvo, nome, fn) => defineProperty(alvo, nome, {value: fn, writable: true, configurable: true, enumerable: false});
  const textoGrande = () => new ErroDeFaixa('Invalid string length');
  const listaGrande = () => new ErroDeFaixa('Invalid array length');

  // Array aninhado virando texto é recursão nativa: passando o join por uma
  // função de JavaScript, cada nível volta a contar na pilha.
  const joinNativo = Array.prototype.join;
  definir(Array.prototype, 'join', function join(separador) {
    if (isArray(this) && this.length > limites.itens) throw listaGrande();
    return apply(joinNativo, this, [separador]);
  });
  const repeatNativo = String.prototype.repeat;
  definir(String.prototype, 'repeat', function repeat(vezes) {
    const n = Number(vezes);
    if (n > 0) {
      const tipo = typeof this;
      const tamanho = tipo === 'string' ? this.length : (tipo === 'undefined' || (tipo === 'object' && this === null) ? 0 : Str(this).length);
      if (tamanho * n > limites.texto) throw textoGrande();
    }
    return apply(repeatNativo, this, [vezes]);
  });
  ['padStart', 'padEnd'].forEach((nome) => {
    const nativo = String.prototype[nome];
    definir(String.prototype, nome, function (tamanho, preenchimento) {
      if (Number(tamanho) > limites.texto) throw textoGrande();
      return arguments.length > 1 ? apply(nativo, this, [tamanho, preenchimento]) : apply(nativo, this, [tamanho]);
    });
  });
  const fillNativo = Array.prototype.fill;
  definir(Array.prototype, 'fill', function fill() {
    if (isArray(this) && this.length > limites.itens) throw listaGrande();
    return apply(fillNativo, this, arguments);
  });
  const fromNativo = Array.from;
  definir(Array, 'from', function from(fonte) {
    if (typeof fonte === 'object' && fonte !== null && !isArray(fonte) && typeof fonte.length === 'number' &&
        fonte.length > limites.itens && typeof fonte[Symbol.iterator] !== 'function') throw listaGrande();
    return apply(fromNativo, this, arguments);
  });
  // ArrayBuffer e arrays tipados alocam de uma vez o que o tamanho pedir. O
  // construtor vira uma função que confere o tamanho e constrói o original
  // com o mesmo new.target (o extends continua valendo).
  const maxBytes = limites.texto * 4;
  const ArrayBufferOriginal = ArrayBuffer;
  ['ArrayBuffer', 'Int8Array', 'Uint8Array', 'Uint8ClampedArray', 'Int16Array', 'Uint16Array', 'Int32Array', 'Uint32Array',
    'Float32Array', 'Float64Array', 'BigInt64Array', 'BigUint64Array', 'Float16Array'].forEach((nome) => {
    const original = global[nome];
    if (typeof original !== 'function') return;
    const largura = original.BYTES_PER_ELEMENT || 1;
    const guardado = function () {
      if (new.target === undefined) throw new ErroDeTipo("Constructor " + nome + " requires 'new'");
      const a = arguments[0];
      const n = typeof a === 'number' ? a : (typeof a === 'object' && a !== null && !(a instanceof ArrayBufferOriginal) &&
        !ArrayBufferOriginal.isView(a) && typeof a.length === 'number' ? a.length : 0);
      if (n * largura > maxBytes) throw new ErroDeFaixa('Array buffer allocation failed');
      return construct(original, arguments, new.target);
    };
    ownKeys(original).forEach((k) => {
      if (k === 'prototype') return;
      const d = getOwnPropertyDescriptor(original, k);
      d.configurable = true;
      defineProperty(guardado, k, d);
    });
    defineProperty(guardado, 'prototype', {value: original.prototype, writable: false, enumerable: false, configurable: false});
    setPrototypeOf(guardado, getPrototypeOf(original));
    definir(original.prototype, 'constructor', guardado);
    definir(global, nome, guardado);
  });

  // --- tamanho antes de materializar ---------------------------------------
  //
  // tamanho estima por cima o texto JSON de v, e para de contar ao passar
  // do teto. É o que deixa recusar um corpo ou um estado grande ANTES do
  // stringify: no goja, `s += s` é preguiçoso, e trinta dobras custam
  // microssegundos até alguém ler o texto — aí são 1 GiB numa chamada nativa
  // só. O .length de uma corda é barato. Profundidade acima de
  // limites.profundidade conta como grande demais: o stringify nativo recursa
  // na pilha do Go.
  function tamanho(v, teto) {
    let total = 0;
    const pilha = create(null);
    let n = 0;
    pilha[n++] = v;
    pilha[n++] = 0;
    while (n > 0) {
      const prof = pilha[--n];
      const x = pilha[--n];
      if (typeof x === 'string') {
        total += x.length + 2;
      } else if (typeof x === 'undefined' || typeof x === 'boolean' || (typeof x === 'object' && x === null)) {
        total += 5;
      } else if (typeof x === 'number' || typeof x === 'bigint') {
        total += 24;
      } else if (typeof x === 'object') {
        if (prof >= limites.profundidade) return teto + 1;
        if (isArray(x)) {
          total += x.length + 2;
          if (total > teto) return total;
          for (let i = 0; i < x.length; i++) {
            pilha[n++] = x[i];
            pilha[n++] = prof + 1;
          }
        } else {
          const ks = keys(x);
          total += ks.length + 2;
          if (total > teto) return total;
          for (let i = 0; i < ks.length; i++) {
            total += ks[i].length + 3;
            pilha[n++] = x[ks[i]];
            pilha[n++] = prof + 1;
          }
        }
      }
      if (total > teto) return total;
    }
    return total;
  }

  // --- ctx -------------------------------------------------------------------

  let logs = lista();
  function formatar(v) {
    if (typeof v === 'string') return cortar(v, limites.log);
    if (typeof v === 'undefined') return 'undefined';
    if (typeof v === 'function') return '[function]';
    if (typeof v === 'object' && v !== null) {
      if (tamanho(v, limites.log * 4) > limites.log * 4) return '[object too large]';
      try {
        const t = stringify(v);
        return typeof t === 'string' ? t : Str(t);
      } catch (e) {
        return '[object]';
      }
    }
    return Str(v);
  }
  const ctx = {state: {}};
  const fixo = (nome, fn) => defineProperty(ctx, nome, {value: fn, writable: false, enumerable: true, configurable: false});
  fixo('fake', function fake(nome) {
    nome = Str(nome);
    if (nome.length > 64) throw new ErroDeTipo('ctx.fake: unknown name');
    return host.fake(nome);
  });
  fixo('uuid', function uuid() {
    return host.uuid();
  });
  fixo('log', function log() {
    if (logs.length >= limites.logs) return;
    let linha = '';
    for (let i = 0; i < arguments.length && linha.length <= limites.log; i++) {
      linha += (i > 0 ? ' ' : '') + formatar(arguments[i]);
    }
    por(logs, cortar(linha, limites.log));
  });

  // --- a resposta -------------------------------------------------------------

  // Os envelopes não herdam de Object.prototype: um toJSON posto lá pelo
  // código do mock não os alcança (as listas dentro deles também não; ver
  // lista()).
  function envelope(campo, valor) {
    const e = create(null);
    e[campo] = valor;
    return e;
  }
  function recusa(codigo, valor) {
    const e = envelope('recusa', codigo);
    e.valor = typeof valor === 'undefined' ? '' : Str(valor);
    return stringify(e);
  }

  // lerCabecalhos devolve a lista de pares dos headers h, ou o texto da
  // recusa: é a mesma conferência para a resposta comum e para a abertura de
  // um fluxo.
  function lerCabecalhos(h) {
    const cabecalhos = lista();
    if (typeof h !== 'undefined' && !(typeof h === 'object' && h === null)) {
      if (typeof h !== 'object' || isArray(h)) return recusa('cabecalho', typeof h);
      const nomes = keys(h);
      if (nomes.length > limites.cabecalhos) return recusa('cabecalho', nomes.length);
      for (let i = 0; i < nomes.length; i++) {
        const v = h[nomes[i]];
        if (typeof v === 'undefined' || (typeof v === 'object' && v === null)) continue;
        if (nomes[i].length > 256) return recusa('cabecalho', cortar(nomes[i], 64));
        const t = typeof v === 'string' ? v : Str(v);
        if (t.length > limites.valorCabecalho) return recusa('cabecalho', nomes[i]);
        por(cabecalhos, lista(nomes[i], t));
      }
    }
    return cabecalhos;
  }

  // responder normaliza o que o handle devolveu e o escreve como texto JSON:
  // {"res": {...}}, {"fluxo": {...}} (o handle devolveu ctx.sse ou
  // ctx.websocket, e a conexão con abre agora) ou {"recusa": motivo,
  // "valor": ...}. tardio é o valor de um handle async que só se resolveu
  // depois de o pai tratar o pedido como uma resposta que espera: aí um
  // fluxo não abre mais, e a recusa ensina a forma certa.
  //
  // A resposta tardia roda fora de qualquer callback, e o código do mock
  // ainda roda nela (o toJSON do corpo, um getter de status): o dono é o
  // próprio pedido, como no chamar. Sem isso ela herdava o dono que sobrou
  // da chamada anterior — de ninguém, e um setTimeout no toJSON lançava o
  // TypeError de "fora do handle", ou da conexão do último callback, e o
  // temporizador nascia com dono alheio e sobrevivia à resposta. Com o dono
  // certo, o fimDaChamada que vem depois larga o que ela armou.
  function responder(r, con, tardio) {
    if (tardio) {
      dono = con;
      donoAtual = con;
      tidAtual = 0;
    }
    if (typeof r === 'object' && r !== null) {
      const m = apply(pegarDoMapa, fluxos, [r]);
      if (typeof m !== 'undefined') return tardio ? recusa('fluxo-tardio', '') : abrirFluxo(m, con);
    }
    if (typeof r !== 'object' || r === null || isArray(r)) return recusa('objeto', typeof r === 'object' ? 'null' : typeof r);
    const out = create(null);

    let status = r.status;
    if (typeof status === 'undefined') status = 200;
    if (typeof status !== 'number' || !isInteger(status) || status < 100 || status > 599) {
      return recusa('status', typeof status === 'number' ? status : typeof status);
    }
    out.status = status;

    const cabecalhos = lerCabecalhos(r.headers);
    if (typeof cabecalhos === 'string') return cabecalhos;
    out.headers = cabecalhos;

    const b = r.body;
    out.body = '';
    out.corpo = true;
    out.json = false;
    if (typeof b === 'undefined') {
      out.corpo = false;
    } else if (typeof b === 'string') {
      if (b.length > limites.corpo) return recusa('corpo', b.length);
      out.body = b;
    } else if (typeof b === 'function' || typeof b === 'symbol' || typeof b === 'bigint') {
      return recusa('corpo', typeof b);
    } else {
      if (tamanho(b, limites.corpo) > limites.corpo) return recusa('corpo', '');
      const t = stringify(b);
      if (typeof t !== 'string') return recusa('corpo', typeof t);
      if (t.length > limites.corpo) return recusa('corpo', t.length);
      out.body = t;
      out.json = true;
    }

    let atraso = r.delayMs;
    if (typeof atraso === 'undefined' || (typeof atraso === 'object' && atraso === null)) atraso = 0;
    if (typeof atraso !== 'number' || !(atraso >= 0 && atraso <= limites.atraso)) {
      return recusa('atraso', typeof atraso === 'number' ? atraso : typeof atraso);
    }
    out.delayMs = floor(atraso);
    // O corpo de uma resposta tardia viaja na mesma linha das ações do lote,
    // e entra na conta que corta o lote (loteCheio): a conversa leva menos
    // que o limiar mais UMA chamada cheia, seja ela 4 MiB de ações ou um
    // corpo de 4 MiB. Fora da conta, um corpo grande e um evento que manda
    // 4 MiB na mesma conversa passavam da linha, e a resposta válida virava
    // o erro de corpo.
    if (tardio) bytesDoLote += utf8(out.body);
    return stringify(envelope('res', out));
  }

  // descrever escreve uma exceção como o V8 a mostraria ("TypeError: x is
  // not a function"), cortada. Roda dentro do prazo: um getter de message
  // que não termina é interrompido como o resto.
  function descrever(e) {
    try {
      if ((typeof e === 'object' && e !== null) || typeof e === 'function') {
        const nome = e.name;
        const mensagem = e.message;
        const n = typeof nome === 'string' && nome.length > 0 ? cortar(nome, 128) : 'Error';
        if (typeof mensagem === 'undefined') return n;
        return n + ': ' + cortar(typeof mensagem === 'string' ? mensagem : Str(mensagem), limites.mensagem);
      }
      if (typeof e === 'string') return cortar(e, limites.mensagem);
      return cortar(Str(e), limites.mensagem);
    } catch (outro) {
      return 'Error';
    }
  }

  // --- respostas em fluxo (SSE), WebSocket e temporizadores ------------------
  //
  // As conexões e os relógios moram no pai (fluxo.go); aqui moram só as
  // closures. Cada conversa do pai — chamar, ou um lote de eventos — devolve
  // uma lista de AÇÕES (evento, comentario, enviar, fechar, armar, desarmar)
  // que o pai confere de novo e executa. Nada aqui espera nem dorme: um
  // setTimeout é a ação "armar", e o vencimento volta do pai como um evento.
  //
  // Todo temporizador tem dono: a conexão do fluxo que o armou, ou o pedido
  // cujo handle ainda não respondeu (o async que espera um setTimeout).
  // Nenhum sobrevive à resposta: o de um handle que respondeu cai com ela
  // (fimDaChamada), o de uma conexão cai quando ela fecha, e o callback que
  // lança ou passa do prazo desarma o seu. Um temporizador da coleção, sem
  // dono, rodaria sem cliente nenhum para sempre e saturaria o trabalhador.
  //
  // O dono vale da entrada de uma conversa (chamar, um evento) até a
  // próxima, e não só até o callback voltar: as continuações de um await
  // rodam depois, quando o goja esvazia a fila de microtarefas no fim da
  // chamada do Go, e o setTimeout de dentro delas é do mesmo dono.

  // O fluxo que ctx.sse e ctx.websocket devolvem é reconhecido pelo próprio
  // objeto, guardado num mapa fraco desta closure: uma propriedade, mesmo
  // oculta, pode ser lida de um marcador verdadeiro e copiada para um
  // forjado, e um objeto que não está no mapa é só um objeto.
  const fluxos = new MapaFraco();
  // Os tamanhos dos binários vêm dos getters originais: um byteLength posto
  // no próprio objeto pelo código não mente o tamanho para o teto, e só um
  // ArrayBuffer ou uma vista dele passa por eles sem TypeError.
  const tamanhoDoBuffer = getOwnPropertyDescriptor(ArrayBufferOriginal.prototype, 'byteLength').get;
  const tamanhoDoTipado = getOwnPropertyDescriptor(getPrototypeOf(Uint8Array.prototype), 'byteLength').get;
  const tamanhoDaVista = getOwnPropertyDescriptor(DataView.prototype, 'byteLength').get;

  // acoes é a lista da CONVERSA (um chamar, ou um lote de eventos): é ela que
  // vai ao pai. Os tetos que o autor do mock vê — maxAcoes, maxBytesDeAcoes e
  // maxEnviosPorConexao — são por CHAMADA: o handle (com o que roda na mesma
  // conversa dele), um callback de temporizador ou de mensagem, um onClose.
  // nAcoes, bytesDeAcoes e enviosPorConexao contam a chamada em curso e zeram
  // no começo de cada uma (novaChamada); bytesDoLote, enviosDoLote e
  // maiorEnviosDoLote contam a conversa inteira, para o Go cortar o lote
  // (loteCheio). Contados só por conversa, a rajada de uma conexão gastava o
  // teto e o callback de outra conexão, no mesmo lote, levava o RangeError.
  let acoes = lista();
  let nAcoes = 0;
  let bytesDeAcoes = 0;
  let enviosPorConexao = create(null);
  let bytesDoLote = 0;
  let enviosDoLote = create(null);
  let maiorEnviosDoLote = 0;
  // conexoes: con → registro; temporizadores: tid → registro; porDono:
  // dono → {n, tids}.
  const conexoes = create(null);
  const temporizadores = create(null);
  const porDono = create(null);
  let nTemporizadores = 0;
  let proximoTid = 1;
  // dono é de quem é o temporizador armado agora (0: de ninguém, e então
  // setTimeout lança; donoFechado: de uma conexão que acabou de fechar no
  // callback em curso, e então o temporizador nasce morto); donoAtual e
  // tidAtual dizem, para falhou, de quem é o callback em curso.
  const donoFechado = -1;
  let dono = 0;
  let donoAtual = 0;
  let tidAtual = 0;
  // pedidoAtual é o que um fluxo precisa do pedido em curso, lido antes de o
  // handle receber o req (que ele pode mudar).
  let pedidoAtual = null;
  // aFechar são os onClose a rodar: no fim da conversa em que a conexão
  // fechou, se ainda couber, ou no começo da seguinte, um por vez e cada um
  // no seu prazo (drenarUm).
  let aFechar = lista();
  let inicioDeAFechar = 0;

  const mensagemDoOn = 'use ws.onMessage(fn): the message arrives directly in fn, not in an event';
  const mensagemDoOnClose = 'use ws.onClose(fn): the code and the reason arrive directly in fn(code, reason), not in an event';
  const mensagemDoWrite = 'use stream.send({ event, data })';
  const mensagemDoSleep = 'use await new Promise((r) => setTimeout(r, ms))';

  function log(linha) {
    if (logs.length < limites.logs) por(logs, cortar(linha, limites.log));
  }
  // utf8 é o tamanho em bytes UTF-8 de um texto: é nele que o pai confere o
  // teto de uma mensagem e o de bytes de uma chamada. Como o texto vai na
  // linha até o pai (com os escapes do JSON, ou em base64 quando eles o
  // incham) é assunto do protocolo, que garante que ele cabe: o autor do
  // mock vê só a regra simples, em bytes. Contados com os escapes, o eco de
  // uma mensagem legal de 700 KiB de caracteres de controle passava do teto
  // de bytes. Só para textos cujo .length já passou pelo teto (o host lê
  // o texto inteiro).
  function utf8(t) {
    return host.bytes(t);
  }
  // medir confere um texto no teto (em caracteres antes, que é barato, e em
  // bytes UTF-8 depois) e devolve os bytes, que entram na conta da chamada.
  function medir(t, teto, oque) {
    if (t.length > teto) throw new ErroDeFaixa(oque + ' too large (max ' + teto + ' bytes)');
    const n = utf8(t);
    if (n > teto) throw new ErroDeFaixa(oque + ' too large (max ' + teto + ' bytes)');
    return n;
  }
  function temQuebra(t, comNul) {
    return apply(indexOf, t, ['\n']) >= 0 || apply(indexOf, t, ['\r']) >= 0 || (comNul && apply(indexOf, t, ['\u0000']) >= 0);
  }
  function texto(v) {
    return typeof v === 'string' ? v : Str(v);
  }

  function acao(tipo, con) {
    const a = create(null);
    a.a = tipo;
    if (con) a.con = con;
    return a;
  }
  // registrarAcao põe a ação na lista da conversa, nos tetos da chamada em
  // curso: 1000 ações, 4 MiB (os textos em bytes UTF-8, o binário pelo
  // tamanho dele) e, para os envios (con dado), 256 por conexão. Nada é
  // contado antes de as três conferências passarem: a ação recusada não
  // gasta o teto de ninguém.
  function registrarAcao(a, bytes, con) {
    if (nAcoes >= limites.acoes) throw new ErroDeFaixa('too many messages in one call (max ' + limites.acoes + ')');
    let n = 0;
    if (con) {
      n = (enviosPorConexao[con] || 0) + 1;
      if (n > limites.enviosPorConexao) {
        throw new ErroDeFaixa('too many messages to one connection in one call (max ' + limites.enviosPorConexao + ')');
      }
    }
    if (bytesDeAcoes + bytes > limites.bytesAcoes) {
      throw new ErroDeFaixa('too much data sent in one call (max ' + limites.bytesAcoes + ' bytes)');
    }
    if (con) {
      enviosPorConexao[con] = n;
      const k = (enviosDoLote[con] || 0) + 1;
      enviosDoLote[con] = k;
      if (k > maiorEnviosDoLote) maiorEnviosDoLote = k;
    }
    nAcoes++;
    bytesDeAcoes += bytes;
    bytesDoLote += bytes;
    por(acoes, a);
  }
  // novaChamada zera os contadores da chamada: o teto de uma não é gasto
  // pela anterior, nem pela de outra conexão no mesmo lote. A lista da
  // conversa continua acumulando.
  function novaChamada() {
    nAcoes = 0;
    bytesDeAcoes = 0;
    enviosPorConexao = create(null);
  }
  // loteCheio diz se a conversa já juntou o bastante para o Go não começar
  // outra chamada nela: os eventos que faltam voltam ao pai, e o onClose que
  // ainda não rodou fica para a próxima conversa. acoes.length conta também
  // o que o prelúdio pôs fora dos tetos (o fechamento de quem falhou), que
  // também ocupa a linha. Os limiares e o porquê deles estão em limites.go.
  function loteCheio() {
    return acoes.length >= limites.corteAcoes || bytesDoLote >= limites.corteBytes ||
      maiorEnviosDoLote >= limites.corteEnvios;
  }

  // --- temporizadores
  function armar(fn, ms, args, repetir) {
    if (typeof fn !== 'function') throw new ErroDeTipo('the timer callback must be a function');
    if (dono === 0) throw new ErroDeTipo('timers only exist inside handle or inside a stream');
    // Um temporizador de conexão recém-fechada nasce morto para não vazar em
    // nTemporizadores (o pai ignoraria o armar). Retorna tid para clearTimeout.
    if (dono === donoFechado) return proximoTid++;
    let atraso = Num(ms);
    if (!(atraso >= 0)) atraso = 0;
    if (atraso > 2147483647) atraso = 2147483647;
    atraso = floor(atraso);
    const minimo = repetir ? limites.minIntervalo : limites.minTimeout;
    if (atraso < minimo) atraso = minimo;
    if (nTemporizadores >= limites.temporizadores) throw new ErroDeFaixa('too many timers (max ' + limites.temporizadores + ')');
    let d = porDono[dono];
    if (typeof d === 'undefined') {
      d = create(null);
      d.n = 0;
      d.tids = create(null);
      porDono[dono] = d;
    }
    if (d.n >= limites.temporizadoresPorDono) {
      throw new ErroDeFaixa('too many timers in this request or connection (max ' + limites.temporizadoresPorDono + ')');
    }
    const tid = proximoTid++;
    const a = acao('armar', 0);
    a.tid = tid;
    a.ms = atraso;
    a.rep = repetir;
    a.dono = dono;
    registrarAcao(a, 0, 0);
    const t = create(null);
    t.fn = fn;
    t.args = args;
    t.repetir = repetir;
    t.dono = dono;
    temporizadores[tid] = t;
    d.tids[tid] = true;
    d.n++;
    nTemporizadores++;
    return tid;
  }
  function esquecer(tid) {
    const t = temporizadores[tid];
    if (typeof t === 'undefined') return undefined;
    delete temporizadores[tid];
    nTemporizadores--;
    const d = porDono[t.dono];
    if (typeof d !== 'undefined' && d.tids[tid]) {
      delete d.tids[tid];
      d.n--;
    }
    return t;
  }
  function acaoDesarmar(tid) {
    const a = acao('desarmar', 0);
    a.tid = tid;
    return a;
  }
  function desarmar(tid) {
    const n = Num(tid);
    if (typeof temporizadores[n] === 'undefined') return;
    // A ação primeiro: se o teto da chamada recusa, o temporizador continua
    // aqui como continua no pai.
    registrarAcao(acaoDesarmar(n), 0, 0);
    esquecer(n);
  }
  // esquecerDoDono apaga, sem ação, os temporizadores de um dono que acabou
  // (o pai já desarmou os dele, ou vai desarmar ao saber), e diz quantos.
  function esquecerDoDono(con) {
    const d = porDono[con];
    if (typeof d === 'undefined') return 0;
    const tids = keys(d.tids);
    for (let i = 0; i < tids.length; i++) esquecer(Num(tids[i]));
    delete porDono[con];
    return tids.length;
  }
  // retirarArmarDe tira da lista da conversa os armar do dono con: o pai
  // nunca chega a armar o que o handle que respondeu deixou.
  function retirarArmarDe(con) {
    const antes = acoes;
    acoes = lista();
    for (let i = 0; i < antes.length; i++) {
      if (!(antes[i].a === 'armar' && antes[i].dono === con)) por(acoes, antes[i]);
    }
  }
  function argumentosDepois(args, de) {
    const l = lista();
    for (let i = de; i < args.length; i++) por(l, args[i]);
    return l;
  }
  definir(global, 'setTimeout', function setTimeout(fn, ms) { return armar(fn, ms, argumentosDepois(arguments, 2), false); });
  definir(global, 'setInterval', function setInterval(fn, ms) { return armar(fn, ms, argumentosDepois(arguments, 2), true); });
  definir(global, 'clearTimeout', function clearTimeout(tid) { desarmar(tid); });
  definir(global, 'clearInterval', function clearInterval(tid) { desarmar(tid); });

  // --- conexões
  function textoDeDados(d, oque) {
    let t;
    if (typeof d === 'string') {
      t = d;
    } else if (typeof d === 'undefined') {
      t = '';
    } else if (typeof d === 'function' || typeof d === 'symbol' || typeof d === 'bigint') {
      throw new ErroDeTipo('cannot send a ' + typeof d);
    } else if (typeof d === 'object' && d !== null) {
      if (tamanho(d, limites.mensagemFluxo) > limites.mensagemFluxo) throw new ErroDeFaixa(oque + ' too large (max ' + limites.mensagemFluxo + ' bytes)');
      t = stringify(d);
      if (typeof t !== 'string') t = Str(t);
    } else {
      t = Str(d);
    }
    return t;
  }
  function campoSSE(nome, v) {
    const t = texto(v);
    if (t.length > limites.campoSSE) throw new ErroDeFaixa('the ' + nome + ' of an event is too long (max ' + limites.campoSSE + ' bytes)');
    if (temQuebra(t, true)) throw new ErroDeTipo('the ' + nome + ' of an event must not contain line breaks or NUL');
    medir(t, limites.campoSSE, 'the ' + nome + ' of an event');
    return t;
  }
  function enviarSSE(r, ev) {
    if (!r.aberta) return false;
    let evento, id, retry, dados;
    if (typeof ev === 'string') {
      dados = ev;
    } else if (typeof ev === 'object' && ev !== null) {
      evento = ev.event;
      id = ev.id;
      retry = ev.retry;
      dados = ev.data;
    } else {
      throw new ErroDeTipo('stream.send expects {event, data, id, retry} or a string');
    }
    const a = acao('evento', r.con);
    let n = 16;
    if (typeof evento !== 'undefined') {
      a.event = campoSSE('event', evento);
      n += utf8(a.event);
    }
    if (typeof id !== 'undefined') {
      a.id = campoSSE('id', id);
      n += utf8(a.id);
    }
    if (typeof retry !== 'undefined') {
      const ms = Num(retry);
      if (!isInteger(ms) || ms < limites.minRetry || ms > limites.maxRetry) {
        throw new ErroDeFaixa('retry must be an integer from ' + limites.minRetry + ' to ' + limites.maxRetry + ' (ms)');
      }
      a.retry = ms;
    }
    if (typeof dados !== 'undefined') {
      a.data = textoDeDados(dados, 'event data');
      n += medir(a.data, limites.mensagemFluxo, 'event data');
    }
    registrarAcao(a, n, r.con);
    return true;
  }
  function comentar(r, t) {
    if (!r.aberta) return false;
    const c = typeof t === 'undefined' ? '' : texto(t);
    if (c.length > limites.comentario) throw new ErroDeFaixa('comment too long (max ' + limites.comentario + ' bytes)');
    if (temQuebra(c, false)) throw new ErroDeTipo('a comment must not contain line breaks');
    const a = acao('comentario', r.con);
    a.texto = c;
    registrarAcao(a, medir(c, limites.comentario, 'comment'), r.con);
    return true;
  }
  // bytesDoBinario é o tamanho de um ArrayBuffer ou de uma vista dele
  // (Uint8Array, DataView...), ou -1 se d não é nenhum dos dois.
  function bytesDoBinario(d) {
    if (typeof d !== 'object' || d === null) return -1;
    const getters = [tamanhoDoTipado, tamanhoDaVista, tamanhoDoBuffer];
    for (let i = 0; i < getters.length; i++) {
      try {
        return apply(getters[i], d, []);
      } catch (e) {
        // outro tipo: o getter recusa quem não é dele
      }
    }
    return -1;
  }
  function enviarWS(r, d) {
    if (!r.aberta) return false;
    const a = acao('enviar', r.con);
    const n = bytesDoBinario(d);
    if (n >= 0) {
      if (n > limites.mensagemFluxo) throw new ErroDeFaixa('message too large (max ' + limites.mensagemFluxo + ' bytes)');
      a.bin = host.base64(d);
      registrarAcao(a, n, r.con);
      return true;
    }
    a.texto = textoDeDados(d, 'message');
    registrarAcao(a, medir(a.texto, limites.mensagemFluxo, 'message'), r.con);
    return true;
  }
  function codigoDeFechamento(c) {
    if (typeof c === 'undefined') return 1000;
    const n = Num(c);
    if (isInteger(n) && ((n >= 1000 && n <= 1003) || (n >= 1007 && n <= 1014) || (n >= 3000 && n <= 4999))) return n;
    throw new ErroDeFaixa('invalid close code ' + Str(c) + ': use 1000, 1001, 1002, 1003, 1007-1014 or 3000-4999');
  }
  function fechar(r, codigo, motivo) {
    if (!r.aberta) return;
    const a = acao('fechar', r.con);
    let c = 0;
    let m = '';
    if (r.tipo === 'websocket') {
      c = codigoDeFechamento(codigo);
      m = typeof motivo === 'undefined' ? '' : texto(motivo);
      if (m.length > limites.motivo || utf8(m) > limites.motivo) {
        throw new ErroDeFaixa('the close reason must be at most ' + limites.motivo + ' bytes');
      }
      a.codigo = c;
      if (m !== '') a.motivo = m;
    }
    registrarAcao(a, 0, 0);
    encerrar(r, c, m);
  }
  // fecharPorFalha fecha a conexão cujo callback lançou ou passou do prazo:
  // 1011 no WebSocket, com a mensagem já cortada (ou, no prazo, o motivo
  // que o pai escreve no idioma da conexão), e fim do corpo no SSE. Fora
  // dos tetos da chamada: é o fechamento que um teto estourado provoca.
  function fecharPorFalha(r, motivo, interrompido) {
    if (!r.aberta) return;
    const a = acao('fechar', r.con);
    let c = 0;
    if (r.tipo === 'websocket') {
      c = 1011;
      a.codigo = c;
      if (!interrompido && motivo !== '') a.motivo = motivo;
    }
    if (interrompido) a.interrompido = true;
    por(acoes, a);
    encerrar(r, c, interrompido ? '' : motivo);
  }
  // encerrar marca a conexão como fechada, esquece os temporizadores dela e
  // agenda o onClose para depois do callback em curso (no fim da conversa,
  // se couber, ou no começo da seguinte).
  function encerrar(r, codigo, motivo) {
    if (!r.aberta) return;
    r.aberta = false;
    delete conexoes[r.con];
    esquecerDoDono(r.con);
    if (dono === r.con) dono = donoFechado;
    if (typeof r.aoFechar === 'function') {
      const f = create(null);
      f.r = r;
      f.codigo = codigo;
      f.motivo = motivo;
      por(aFechar, f);
    }
  }
  // vigiarPromessa fecha a conexão r com 1011 quando a promessa que um
  // callback dela devolveu (uma função async) rejeita: sem isso, o erro de
  // depois do primeiro await sumiria, e a conexão ficaria aberta e muda.
  function vigiarPromessa(v, r) {
    if (typeof v !== 'object' || v === null) return;
    try {
      apply(entao, v, [undefined, function (e) {
        if (!r.aberta) return;
        const mensagem = descrever(e);
        log(mensagem);
        fecharPorFalha(r, host.motivo(mensagem), false);
      }]);
    } catch (e) {
      // não é uma promessa
    }
  }
  function fixoEm(alvo, nome, valor) {
    defineProperty(alvo, nome, {value: valor, writable: false, enumerable: true, configurable: false});
  }
  // ensinar e acessorQueEnsina põem os reflexos de outras bibliotecas (o
  // ws.on do Node, o onmessage do navegador, o write e o sleep do Hono) como
  // um TypeError que diz a forma certa, em vez de "is not a function" ou de
  // uma atribuição que não faz nada.
  function ensinar(alvo, nome, mensagem) {
    defineProperty(alvo, nome, {value: function () { throw new ErroDeTipo(mensagem); }, writable: false, enumerable: false, configurable: false});
  }
  function acessorQueEnsina(alvo, nome, mensagem) {
    defineProperty(alvo, nome, {
      get: function () { return undefined; },
      set: function () { throw new ErroDeTipo(mensagem); },
      enumerable: false, configurable: false,
    });
  }
  function novaConexao(tipo, con, ultimoId, protocolo) {
    const r = create(null);
    r.tipo = tipo;
    r.con = con;
    r.aberta = true;
    r.aoMensagem = null;
    r.aoFechar = null;
    const c = {};
    const nome = tipo === 'sse' ? 'stream' : 'ws';
    fixoEm(c, 'id', con);
    fixoEm(c, 'type', tipo);
    defineProperty(c, 'open', {get: function open() { return r.aberta; }, enumerable: true, configurable: false});
    c.data = {};
    fixoEm(c, 'onClose', function onClose(fn) {
      if (typeof fn !== 'function') throw new ErroDeTipo(nome + '.onClose expects a function');
      r.aoFechar = fn;
    });
    if (tipo === 'sse') {
      fixoEm(c, 'lastEventId', ultimoId);
      fixoEm(c, 'send', function send(ev) { return enviarSSE(r, ev); });
      fixoEm(c, 'comment', function comment(t) { return comentar(r, t); });
      fixoEm(c, 'close', function close() { fechar(r); });
      ensinar(c, 'write', mensagemDoWrite);
      ensinar(c, 'writeSSE', mensagemDoWrite);
      ensinar(c, 'sleep', mensagemDoSleep);
    } else {
      fixoEm(c, 'protocol', protocolo);
      fixoEm(c, 'send', function send(d) { return enviarWS(r, d); });
      fixoEm(c, 'close', function close(codigo, motivo) { fechar(r, codigo, motivo); });
      fixoEm(c, 'onMessage', function onMessage(fn) {
        if (typeof fn !== 'function') throw new ErroDeTipo('ws.onMessage expects a function');
        r.aoMensagem = fn;
      });
      ensinar(c, 'on', mensagemDoOn);
      ensinar(c, 'addEventListener', mensagemDoOn);
      acessorQueEnsina(c, 'onmessage', mensagemDoOn);
      acessorQueEnsina(c, 'onclose', mensagemDoOnClose);
    }
    r.objeto = c;
    return r;
  }

  // marcador é o que ctx.sse e ctx.websocket devolvem: um objeto vazio,
  // reconhecido pelo mapa fraco. As opções são lidas agora, uma vez.
  function marcador(tipo, fn, opcoes) {
    if (typeof fn !== 'function') {
      throw new ErroDeTipo('ctx.' + tipo + ' expects a function: ctx.' + tipo + '((' + (tipo === 'sse' ? 'stream' : 'ws') + ') => { ... })');
    }
    const m = create(null);
    m.tipo = tipo;
    m.fn = fn;
    m.cabecalhos = undefined;
    m.protocolo = undefined;
    if (typeof opcoes === 'object' && opcoes !== null) {
      m.cabecalhos = opcoes.headers;
      m.protocolo = opcoes.protocol;
    }
    const r = {};
    apply(porNoMapa, fluxos, [r, m]);
    return r;
  }
  // ctx.sse, ctx.websocket e ctx.connections são graváveis, como o resto do
  // que um mock pendura no ctx: um mock salvo que atribui ctx.sse = …
  // continua funcionando (num valor não gravável, a atribuição lançaria em
  // modo estrito). O fluxo é reconhecido pelo mapa, não por elas.
  const trocavel = (nome, fn) => defineProperty(ctx, nome, {value: fn, writable: true, enumerable: true, configurable: true});
  trocavel('sse', function sse(fn, opcoes) { return marcador('sse', fn, opcoes); });
  trocavel('websocket', function websocket(fn, opcoes) { return marcador('websocket', fn, opcoes); });
  trocavel('connections', function connections() {
    const ids = keys(conexoes);
    const out = [];
    for (let i = 0; i < ids.length; i++) out[out.length] = conexoes[ids[i]].objeto;
    return out;
  });

  // lerPedido guarda do req o que um fluxo usa, antes de o handle o receber:
  // o Last-Event-ID, os subprotocolos oferecidos e se é um aperto de mão de
  // WebSocket — com a mesma regra do servidor de mock (GET, Upgrade:
  // websocket e o token upgrade em Connection, RFC 6455 4.1), para o fn só
  // rodar quando a conexão vai mesmo abrir.
  function lerPedido(req) {
    const p = create(null);
    p.ultimoId = '';
    p.protocolos = lista();
    p.aperto = false;
    const h = typeof req === 'object' && req !== null ? req.headers : undefined;
    if (typeof h !== 'object' || h === null) return p;
    const le = h['last-event-id'];
    if (typeof le === 'string') p.ultimoId = le;
    const up = h.upgrade;
    const con = h.connection;
    if (req.method === 'GET' && typeof up === 'string' && typeof con === 'string' &&
        apply(aparar, apply(minusculas, up, []), []) === 'websocket') {
      const tokens = apply(partir, apply(minusculas, con, []), [',']);
      for (let i = 0; i < tokens.length; i++) {
        if (apply(aparar, tokens[i], []) === 'upgrade') p.aperto = true;
      }
    }
    const sp = h['sec-websocket-protocol'];
    if (typeof sp === 'string') {
      const partes = apply(partir, sp, [',']);
      for (let i = 0; i < partes.length; i++) por(p.protocolos, apply(aparar, partes[i], []));
    }
    return p;
  }

  // abrirFluxo abre a conexão con — a identidade que o pai deu ao pedido — e
  // roda o fn do ctx.sse/ctx.websocket com ela. O envelope diz ao pai o tipo,
  // os headers e o subprotocolo. Num pedido que não é aperto de mão de
  // WebSocket, o servidor responde 426: o fn nem roda.
  function abrirFluxo(m, con) {
    const h = lerCabecalhos(m.cabecalhos);
    if (typeof h === 'string') return h;
    const p = pedidoAtual === null ? lerPedido(null) : pedidoAtual;
    let protocolo = '';
    if (m.tipo === 'websocket' && typeof m.protocolo === 'string') {
      for (let i = 0; i < p.protocolos.length; i++) {
        if (p.protocolos[i] === m.protocolo) protocolo = m.protocolo;
      }
    }
    const f = create(null);
    f.tipo = m.tipo;
    f.headers = h;
    f.protocolo = protocolo;
    if (m.tipo === 'websocket' && !p.aperto) return stringify(envelope('fluxo', f));
    const r = novaConexao(m.tipo, con, p.ultimoId, protocolo);
    conexoes[con] = r;
    dono = con;
    donoAtual = con;
    let ret;
    try {
      // Todo callback roda com this undefined via apply guardado: como método,
      // this exporia registros internos e permitiria corromper o protocolo.
      ret = apply(m.fn, undefined, lista(r.objeto));
    } catch (e) {
      // A conexão nem abriu: sem onClose, e os temporizadores dela caem.
      r.aoFechar = null;
      encerrar(r, 0, '');
      throw e;
    }
    vigiarPromessa(ret, r);
    return stringify(envelope('fluxo', f));
  }

  // evento entrega ao código um evento do pai: 'tempo' (tid), 'msg' (con e
  // os dados: texto, ou ArrayBuffer) ou 'fechou' (con, código e motivo). Cada
  // evento é uma chamada, com os tetos dela zerados.
  function evento(tipo, con, tid, dados, codigo, motivo) {
    novaChamada();
    dono = 0;
    donoAtual = 0;
    tidAtual = 0;
    if (tipo === 'tempo') {
      const t = temporizadores[tid];
      if (typeof t === 'undefined') return;
      if (!t.repetir) esquecer(tid);
      dono = t.dono;
      donoAtual = t.dono;
      tidAtual = tid;
      const ret = apply(t.fn, undefined, t.args);
      const r = conexoes[t.dono];
      if (typeof r !== 'undefined') vigiarPromessa(ret, r);
      return;
    }
    const r = conexoes[con];
    if (tipo === 'fechou') {
      if (typeof r === 'undefined') {
        esquecerDoDono(con);
        return;
      }
      encerrar(r, codigo, motivo);
      return;
    }
    if (tipo === 'msg' && typeof r !== 'undefined' && typeof r.aoMensagem === 'function') {
      dono = con;
      donoAtual = con;
      vigiarPromessa(apply(r.aoMensagem, undefined, lista(dados)), r);
    }
  }

  // falhou trata o callback em curso que lançou ou passou do prazo: o
  // temporizador dele é desarmado, a conexão dona fecha (fecharPorFalha) e
  // a mensagem vai para os logs (no prazo, quem escreve é o pai, no idioma
  // do pedido). Devolve o dono, para o Go responder o erro ao handle
  // pendente que for dele.
  function falhou(mensagem, motivo, interrompido) {
    if (mensagem !== '') log(mensagem);
    if (tidAtual !== 0 && typeof esquecer(tidAtual) !== 'undefined') por(acoes, acaoDesarmar(tidAtual));
    const d = donoAtual;
    const r = conexoes[d];
    if (typeof r !== 'undefined') fecharPorFalha(r, motivo, interrompido);
    dono = 0;
    donoAtual = 0;
    tidAtual = 0;
    return d;
  }

  return {
    // semear troca o estado pelo estado inicial (texto JSON; vazio é {}).
    semear(texto) {
      ctx.state = texto === '' ? {} : parse(texto);
    },
    // chamar monta o req e chama o handle; o Go cuida da promessa. con é a
    // identidade que o pai deu ao pedido: o dono dos temporizadores que o
    // handle armar e, se ele abrir um fluxo, a da conexão.
    chamar(handle, reqTexto, con) {
      logs = lista();
      const req = parse(reqTexto);
      if (req.bodyKind === 'json') {
        try {
          req.body = parse(req.rawBody);
        } catch (e) {
          req.body = null;
        }
      }
      delete req.bodyKind;
      novaChamada();
      pedidoAtual = lerPedido(req);
      dono = con;
      donoAtual = con;
      tidAtual = 0;
      return handle(req, ctx);
    },
    responder: responder,
    descrever: descrever,
    // comecarLote zera o registro de logs de um lote de eventos.
    comecarLote() {
      logs = lista();
    },
    evento: evento,
    falhou: falhou,
    // fimDaChamada fecha a conversa do pedido con: 'imediato' (o handle
    // respondeu) e 'falhou' (lançou, passou do prazo ou respondeu errado)
    // largam os temporizadores que ele armou e tiram os armar dele da lista
    // — nenhum sobrevive à resposta —, e 'imediato' devolve quantos caíram,
    // para a linha dos logs; 'fluxo' e 'pendente' os deixam com a conexão ou
    // com o pedido que espera.
    fimDaChamada(con, modo) {
      let n = 0;
      if (modo === 'imediato' || modo === 'falhou') {
        n = esquecerDoDono(con);
        retirarArmarDe(con);
      }
      dono = 0;
      donoAtual = 0;
      tidAtual = 0;
      pedidoAtual = null;
      return modo === 'imediato' ? n : 0;
    },
    // temporizadoresDe: quantos temporizadores o pedido (ou a conexão) con
    // tem. Um handle pendente sem nenhum nunca vai se resolver.
    temporizadoresDe(con) {
      const d = porDono[con];
      return typeof d === 'undefined' ? 0 : d.n;
    },
    // esquecerChamada: o cliente desistiu de um handle pendente.
    esquecerChamada(con) {
      esquecerDoDono(con);
    },
    // restaAFechar diz se há onClose agendado esperando a vez. É o Go quem
    // decide se o próximo começa nesta conversa (o limiar do lote, o prazo
    // dela) ou fica para a seguinte, na vez que o jejum der à fila deles.
    // Com a fila toda consumida, ela recomeça vazia aqui: o Go só chama
    // drenarUm quando há um, e sem isso a lista guardaria para sempre os
    // registros (e as closures) das conexões que já fecharam.
    restaAFechar() {
      if (inicioDeAFechar < aFechar.length) return true;
      if (aFechar.length > 0) {
        aFechar = lista();
        inicioDeAFechar = 0;
      }
      return false;
    },
    // drenarUm roda o próximo onClose agendado, se houver, e diz o que
    // sobrou: 'fim' (nenhum) ou 'mais' (outro para rodar). O Go chama um por
    // vez, cada um com o prazo inteiro de uma chamada, para um onClose preso
    // não levar as ações da conversa inteira. Cada onClose é uma chamada, com
    // os tetos dela zerados.
    drenarUm() {
      if (inicioDeAFechar >= aFechar.length) {
        aFechar = lista();
        inicioDeAFechar = 0;
        return 'fim';
      }
      // O lugar dele é esvaziado já: enquanto a fila não acaba (os onClose
      // que esperam a próxima conversa), ela não segura o que já rodou.
      const f = aFechar[inicioDeAFechar];
      aFechar[inicioDeAFechar++] = null;
      novaChamada();
      dono = 0;
      donoAtual = 0;
      tidAtual = 0;
      try {
        apply(f.r.aoFechar, undefined, f.r.tipo === 'websocket' ? lista(f.codigo, f.motivo) : lista());
      } catch (e) {
        log('onClose: ' + descrever(e));
      }
      return inicioDeAFechar < aFechar.length ? 'mais' : 'fim';
    },
    loteCheio: loteCheio,
    // acoes devolve as ações da conversa em texto JSON e zera a lista e os
    // contadores, os da chamada e os da conversa.
    acoes() {
      const t = stringify(acoes);
      acoes = lista();
      novaChamada();
      bytesDoLote = 0;
      enviosDoLote = create(null);
      maiorEnviosDoLote = 0;
      dono = 0;
      donoAtual = 0;
      tidAtual = 0;
      return t;
    },
    // logs devolve o ctx.log da chamada como texto JSON.
    logs() {
      return stringify(logs);
    },
    // estado devolve o instantâneo de ctx.state em texto JSON, ou null se
    // ele passa do teto.
    estado() {
      if (tamanho(ctx.state, limites.estado) > limites.estado) return null;
      const t = stringify(ctx.state);
      if (typeof t !== 'string') return stringify(null);
      return t.length > limites.estado ? null : t;
    },
  };
})
