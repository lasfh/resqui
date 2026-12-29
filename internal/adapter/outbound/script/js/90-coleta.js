
  // ---------------------------------------------------------------- coleta

  // Os embutidos de que a coleta depende e que o script alcança. Um
  // `Object.prototype.toJSON = ...` faria o JSON.stringify guardado acima
  // devolver lixo no lugar de TODO o resultado; um `Array.prototype.sort`
  // trocado, ou um `String = null`, derrubaria a coleta dos testes. O runtime
  // é jogado fora depois da coleta, então dá para devolver a esses embutidos,
  // na hora de recolher, o que tinham ao fim do bootstrap (os tetos de
  // repeat/join/fill inclusive), sem efeito para o script, que já terminou.
  //
  // A lista é fechada, e não "todas as propriedades de todos os protótipos":
  // fotografar tudo custava mais que o bootstrap inteiro, em toda execução. As
  // classes de pm.* ficam de fora de propósito — adulterá-las estraga só a
  // parte que as usa (pm.request), e isso é acusado pelo nome.
  const chavesProprias = Reflect.ownKeys;
  const definirDescritor = Reflect.defineProperty, apagar = Reflect.deleteProperty;
  // Trincas planas alvo, chave, valor: um array só, poucas alocações.
  const fotografia = [];
  const fotografar = (alvo, chaves) => { for (let i = 0; i < chaves.length; i++) fotografia.push(alvo, chaves[i], alvo[chaves[i]]); };
  fotografar(global, ['Object', 'Array', 'String', 'Number', 'Boolean', 'Symbol', 'Function', 'JSON', 'Math', 'Reflect', 'RegExp', 'Date',
    'Error', 'TypeError', 'RangeError', 'Promise', 'Map', 'Set', 'WeakMap', 'isFinite', 'isNaN', 'parseInt', 'parseFloat',
    'encodeURIComponent', 'decodeURIComponent']);
  fotografar(Object, ['keys', 'assign', 'create', 'defineProperty', 'getPrototypeOf', 'getOwnPropertyNames', 'getOwnPropertyDescriptor', 'freeze', 'entries', 'values']);
  fotografar(Object.prototype, ['hasOwnProperty', 'toString', 'valueOf', 'isPrototypeOf', 'propertyIsEnumerable', 'constructor']);
  fotografar(Array, ['isArray', 'from', 'of']);
  fotografar(Array.prototype, ['push', 'pop', 'shift', 'unshift', 'splice', 'slice', 'sort', 'reverse', 'indexOf', 'lastIndexOf', 'includes', 'map',
    'filter', 'forEach', 'reduce', 'some', 'every', 'find', 'findIndex', 'concat', 'join', 'fill', 'keys', 'values', 'entries', 'toString',
    'constructor', Symbol.iterator]);
  fotografar(String, ['fromCharCode']);
  fotografar(String.prototype, ['slice', 'substring', 'substr', 'toLowerCase', 'toUpperCase', 'indexOf', 'lastIndexOf', 'includes', 'startsWith',
    'endsWith', 'replace', 'split', 'match', 'trim', 'charAt', 'charCodeAt', 'codePointAt', 'concat', 'repeat', 'padStart', 'padEnd',
    'toString', 'valueOf', Symbol.iterator]);
  fotografar(Number.prototype, ['toString', 'toFixed', 'valueOf']);
  fotografar(Function.prototype, ['call', 'apply', 'bind', 'toString']);
  fotografar(JSON, ['parse', 'stringify']);
  fotografar(Math, ['floor', 'ceil', 'max', 'min', 'abs', 'trunc', 'round']);
  fotografar(RegExp.prototype, ['exec', 'test', 'toString', Symbol.replace, Symbol.split, Symbol.match]);
  fotografar(Error.prototype, ['toString', 'name', 'message']);
  fotografar(Map.prototype, ['get', 'set', 'has', 'forEach']);
  fotografar(Set.prototype, ['add', 'has', 'forEach']);
  // Em Object.prototype e Array.prototype o que o script ACRESCENTOU também
  // atrapalha: um toJSON, ou um setter `disabled` que dispara na atribuição
  // `item.disabled = true`. Guarda-se a lista de chaves para apagar as novas.
  const chavesOriginais = [[Object.prototype, chavesProprias(Object.prototype)], [Array.prototype, chavesProprias(Array.prototype)]];

  // restaurarIntrinsecos desfaz, nos embutidos da lista, o que o script mexeu.
  // Usa só as referências guardadas acima e laços com índice. Devolve falso
  // quando não conseguiu (o script congelou um protótipo depois de
  // adulterá-lo): a coleta segue, e o que sair torto é acusado parte a parte.
  function restaurarIntrinsecos() {
    let tudo = true;
    for (let i = 0; i < chavesOriginais.length; i++) {
      const alvo = chavesOriginais[i][0], originais = chavesOriginais[i][1], atuais = chavesProprias(alvo);
      for (let j = 0; j < atuais.length; j++) {
        let conhecida = false;
        for (let k = 0; k < originais.length && !conhecida; k++) conhecida = originais[k] === atuais[j];
        if (!conhecida && !apagar(alvo, atuais[j])) tudo = false;
      }
    }
    for (let i = 0; i < fotografia.length; i += 3) {
      const alvo = fotografia[i], chave = fotografia[i + 1], valor = fotografia[i + 2];
      // A leitura direta não aloca um descritor por chave; um getter posto
      // pelo script roda aqui, mas código do script já roda na coleta de
      // qualquer jeito (um toJSON em pm.request), dentro do prazo dela.
      let igual = false;
      try { igual = alvo[chave] === valor; } catch (e) { igual = false; }
      if (igual) continue;
      // Os embutidos são todos graváveis, configuráveis e fora da enumeração.
      if (!definirDescritor(alvo, chave, {value: valor, writable: true, enumerable: false, configurable: true})) tudo = false;
    }
    return tudo;
  }

  // coletar roda depois que o laço esvaziou e devolve, em JSON, tudo o que o
  // Go precisa saber. É a única saída de dados do script.
  //
  // O script já passou por aqui e pode ter deixado o mundo torto. Primeiro os
  // objetos de que a coleta depende voltam ao que eram; depois cada parte é
  // recolhida em separado, e a que ainda assim falhar entra em `falhas` pelo
  // nome, sem levar as outras junto.
  return function coletar() {
    let restaurou = false;
    try { restaurou = restaurarIntrinsecos(); } catch (e) { restaurou = false; }
    const falhas = restaurou ? [] : [traduzir('intrinsecosCongelados')];
    // `chave` é a do nome da parte no dicionário: ele vai para a mensagem que
    // o usuário lê, e só é traduzido se a parte se perder.
    const parte = (chave, fn, padrao) => {
      // Índice, e não push: Array.prototype pode ter ficado torto.
      try { const v = fn(); if (v === undefined) throw new Error(chave); return v; } catch (e) { falhas[falhas.length] = traduzir(chave); return padrao; }
    };

    const testes = parte('parteTestes', () => {
      // Um teste aberto aqui nunca vai fechar: o laço acabou. No Postman ele
      // simplesmente some do relato; mostrar como falha é mais útil.
      const pendentes = abertos.splice(0);
      for (let i = 0; i < pendentes.length; i++) {
        const t = pendentes[i];
        falhar(t, new Error(t.async ? traduzir('testeAssincronoAberto') : traduzir('testeAberto')));
        saida.testes.push(t);
      }
      // `tests["nome"] = valor` vira um teste por chave, depois dos pm.test.
      // Em separado: `tests` é do script (pode ser um Proxy que lança), e um
      // defeito nele não pode apagar os resultados de pm.test.
      try {
        const antigos = global.tests;
        if (ehObjeto(antigos)) {
          const nomes = Object.keys(antigos);
          for (let i = 0; i < nomes.length && indice < limites.testes; i++) {
            const valor = antigos[nomes[i]];
            const t = {name: cortar(String(nomes[i]), 512), index: indice++, passed: true, skipped: false, async: false, error: null};
            if (!valor) falhar(t, {name: 'AssertionError', message: 'expected ' + String(valor) + ' to be truthy'});
            saida.testes.push(t);
          }
        }
      } catch (e) { falhas[falhas.length] = 'tests[...]'; }
      saida.testes.sort((a, b) => a.index - b.index);
      return emJSON(saida.testes);
    }, '[]');

    let requestMudou = false;
    const requestFinal = emPre ? parte('parteRequest', () => {
      const j = emJSON(requestParaOGo(request));
      requestMudou = j !== undefined && j !== requestInicial;
      return j;
    }, 'null') : 'null';

    const mutacoes = parte('parteVariaveis', () => emJSON({
      environment: environment.mutacoes, globals: globals.mutacoes, collection: collectionVariables.mutacoes, local: variables.mutacoes,
    }), '{"environment":[],"globals":[],"collection":[],"local":[]}');
    const proxima = parte('parteProxima', () => emJSON(saida.proxima), '{"definida":false,"valor":null}');
    const visualizador = parte('parteVisualizer', () => emJSON(saida.visualizer), 'null');

    // Texto por texto: uma string primitiva não passa por toJSON nenhum.
    let textoDasFalhas = '[';
    for (let i = 0; i < falhas.length; i++) textoDasFalhas += (i > 0 ? ',' : '') + jsonStringify(String(falhas[i]));
    textoDasFalhas += ']';
    return '{"testes":' + testes + ',"request":' + requestFinal + ',"requestMudou":' + (requestMudou ? 'true' : 'false') +
      ',"mutacoes":' + mutacoes + ',"proxima":' + proxima + ',"pular":' + (saida.pular ? 'true' : 'false') +
      ',"visualizer":' + visualizador + ',"falhas":' + textoDasFalhas + '}';
  };
})
