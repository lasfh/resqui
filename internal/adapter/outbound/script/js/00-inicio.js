// O lado JavaScript do sandbox de scripts do Resqui.
//
// Os arquivos desta pasta são TRECHOS DE UMA MESMA FUNÇÃO: o Go os concatena
// na ordem dos nomes e compila o resultado como um programa só (bootstrap.go). Este
// abre a função; 90-coleta.js a fecha. Nenhum deles é um módulo sozinho — o
// que um declara, os seguintes enxergam.
//
// O programa é compilado uma vez por processo e executado uma vez por script.
// Ele recebe do Go (a) `host`, um punhado de funções nativas, (b) `dadosJSON`,
// o contexto da execução como texto JSON, e (c) `corpoDaResposta`, o corpo à
// parte do JSON porque pode ter megabytes — e devolve a função que recolhe o
// resultado no fim.
//
// A regra que organiza tudo: pela fronteira Go/JS só passam DADOS (JSON) e
// funções escolhidas a dedo. Nenhum objeto Go é entregue ao script, e `host`
// nunca vira global. As classes que o script manipula (HeaderList, Url,
// Response...) são JavaScript de verdade — têm protótipo, passam por
// instanceof — e imitam o comportamento público da
// SDK de coleções do Postman.
(function (host, dadosJSON, corpoDaResposta) {
  'use strict';

  // Guardados antes de o script do usuário rodar: se ele trocar JSON.stringify
  // por outra coisa, o recolhimento do resultado continua funcionando.
  const jsonParse = JSON.parse;
  const jsonStringify = JSON.stringify;
  const dados = jsonParse(dadosJSON);
  const limites = dados.limites;
  const global = globalThis;

  const ehNulo = (v) => v === null || v === undefined;
  const ehObjeto = (v) => v !== null && typeof v === 'object';
  const ehTexto = (v) => typeof v === 'string';
  const ehFuncao = (v) => typeof v === 'function';
  const ehObjetoSimples = (v) => {
    if (!ehObjeto(v)) return false;
    const proto = Object.getPrototypeOf(v);
    return proto === null || proto === Object.prototype;
  };
  const tem = (o, k) => Object.prototype.hasOwnProperty.call(o, k);

  // semFuncao é o `replacer` de toda serialização que sai daqui: função não
  // tem forma em JSON, e BigInt faria o JSON.stringify lançar.
  const semFuncao = (k, v) => (typeof v === 'function' ? undefined : (typeof v === 'bigint' ? String(v) : v));

  // emJSON devolve o texto JSON de um valor do script, ou undefined quando ele
  // não é serializável (ciclo, toJSON que lança). Nunca lança.
  function emJSON(v) {
    try { return jsonStringify(v, semFuncao); } catch (e) { return undefined; }
  }

  // oculto define uma propriedade que não aparece em Object.keys, no
  // console.log nem no JSON — para o estado interno das classes.
  function oculto(alvo, nome, valor, gravavel) {
    Object.defineProperty(alvo, nome, {value: valor, writable: gravavel !== false, configurable: true, enumerable: false});
  }

  // limite é o erro de quando um script esbarra num teto do sandbox. É um
  // RangeError para que `instanceof` e o nome digam do que se trata.
  function limite(mensagem) {
    return new RangeError(mensagem);
  }
