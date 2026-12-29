
  // ---------------------------------------------------------------- console

  // formatar transforma um valor no texto que o console mostra. Faz no JS o
  // que no Postman é do aplicativo: aqui o Go só recebe texto pronto, e nunca
  // precisa andar por um grafo de objetos do script.
  //
  // O valor é do script, então nada aqui confia nele: um getter que lança, um
  // Proxy, um ciclo e um array de um milhão de itens têm que virar texto — ou
  // uma marca de que não deu — sem derrubar a chamada de console.log. `conta`
  // é o orçamento de caracteres: o Go corta a entrada em 16 KiB de qualquer
  // jeito, e montar megabytes de texto para jogar fora seria só gastar tempo.
  const MAX_TEXTO_DE_CONSOLE = 20000;
  function formatar(v, nivel, vistos, conta) {
    nivel = nivel || 0; vistos = vistos || []; conta = conta || {n: 0};
    let s;
    try { s = formatarSemRede(v, nivel, vistos, conta); } catch (e) { s = traduzir('valorNaoFormatado'); }
    // Só as folhas contam: o texto de um objeto já foi contado pelos itens dele.
    conta.n += ehObjeto(v) ? 2 : s.length;
    return s;
  }
  function formatarSemRede(v, nivel, vistos, conta) {
    if (ehTexto(v)) return nivel === 0 ? v : jsonStringify(v.length > 2000 ? v.slice(0, 2000) + '…' : v);
    if (v === undefined) return 'undefined';
    if (v === null) return 'null';
    if (typeof v === 'function') return '[Function' + (v.name ? ': ' + v.name : ' (anonymous)') + ']';
    if (typeof v === 'bigint') return v + 'n';
    if (typeof v === 'symbol') return v.toString();
    if (typeof v !== 'object') return String(v);
    if (v instanceof Error) return (v.name || 'Error') + ': ' + v.message;
    if (v instanceof Date) return isNaN(v) ? 'Invalid Date' : v.toISOString();
    if (v instanceof RegExp) return String(v);
    if (vistos.indexOf(v) >= 0) return '[Circular]';
    if (nivel > 6) return Array.isArray(v) ? '[Array]' : '[Object]';
    if (conta.n > MAX_TEXTO_DE_CONSOLE) return '…';
    vistos = vistos.concat([v]);
    const dentro = (x) => formatar(x, nivel + 1, vistos, conta);
    // juntar para de formatar quando o orçamento acaba, e diz quantos faltaram.
    const juntar = (total, item) => {
      const partes = [];
      for (let i = 0; i < total; i++) {
        if (i >= 100 || conta.n > MAX_TEXTO_DE_CONSOLE) { partes.push(traduzir('maisItens', total - i)); break; }
        partes.push(item(i));
      }
      return partes.join(', ');
    };
    if (v instanceof Map) { const pares = Array.from(v); return 'Map(' + v.size + ') {' + juntar(pares.length, (i) => dentro(pares[i][0]) + ' => ' + dentro(pares[i][1])) + '}'; }
    if (v instanceof Set) { const itens = Array.from(v); return 'Set(' + v.size + ') {' + juntar(itens.length, (i) => dentro(itens[i])) + '}'; }
    if (Array.isArray(v)) return '[' + juntar(v.length, (i) => dentro(v[i])) + ']';
    if (ArrayBuffer.isView(v) && !(v instanceof DataView)) {
      if (ehFuncao(v.constructor) && v.constructor.name === 'Buffer') {
        const bytes = Array.prototype.slice.call(v, 0, 50).map((b) => (b < 16 ? '0' : '') + b.toString(16));
        return '<Buffer' + (bytes.length ? ' ' + bytes.join(' ') : '') + (v.length > 50 ? ' ' + traduzir('maisBytes', v.length - 50) : '') + '>';
      }
      return v.constructor.name + '(' + v.length + ') [' + Array.prototype.slice.call(v, 0, 50).join(', ') + (v.length > 50 ? ', ...' : '') + ']';
    }
    if (v instanceof ArrayBuffer) return 'ArrayBuffer { byteLength: ' + v.byteLength + ' }';
    if (v instanceof Promise) return 'Promise {}';
    // As classes de URL guardam o estado fora da enumeração; sem isto um
    // console.log(new URL(...)) mostraria um objeto vazio.
    if (ehFuncao(v.constructor) && v.constructor.name === 'URL' && ehTexto(v.href)) return 'URL ' + jsonStringify(v.href);
    if (ehFuncao(v.constructor) && v.constructor.name === 'URLSearchParams' && ehFuncao(v.toString)) return 'URLSearchParams ' + jsonStringify(v.toString());
    const nome = ehFuncao(v.constructor) && v.constructor.name && v.constructor.name !== 'Object' ? v.constructor.name + ' ' : '';
    const chaves = Object.keys(v);
    return nome + '{' + juntar(chaves.length, (i) => {
      const k = chaves[i];
      let valor;
      try { valor = dentro(v[k]); } catch (e) { valor = traduzir('getterQueLancou'); }
      return (/^[A-Za-z_$][\w$]*$/.test(k) ? k : jsonStringify(k)) + ': ' + valor;
    }) + '}';
  }

  // O console do Postman tem seis métodos (log, info, warn, error, debug,
  // clear). Os outros do navegador existem aqui para que um script não quebre
  // por causa de um log: `table` e `dir` escrevem como `log`, os de grupo e de
  // tempo não fazem nada. Especificadores de formato (%s, %d) não são
  // interpretados — o console do Postman também mostra os argumentos como são.
  const consoleDoScript = {};
  function escrever(nivel, args) {
    const conta = {n: 0};
    host.console(nivel, Array.prototype.map.call(args, (a) => formatar(a, 0, [], conta)));
  }
  ['log', 'info', 'warn', 'error', 'debug'].forEach((nivel) => {
    consoleDoScript[nivel] = function () { escrever(nivel, arguments); };
  });
  consoleDoScript.trace = function () { escrever('debug', arguments); };
  consoleDoScript.table = consoleDoScript.dir = consoleDoScript.dirxml = consoleDoScript.log;
  consoleDoScript.clear = function () { host.console('clear', []); };
  consoleDoScript.assert = function (ok) {
    if (!ok) escrever('error', ['Assertion failed'].concat(Array.prototype.slice.call(arguments, 1)));
  };
  ['group', 'groupEnd', 'groupCollapsed', 'time', 'timeEnd', 'timeLog', 'timeStamp', 'count', 'countReset', 'profile', 'profileEnd'].forEach((n) => { consoleDoScript[n] = function () {}; });
  global.console = consoleDoScript;
