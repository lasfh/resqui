
  // ---------------------------------------------------------------- textos

  // As mensagens que o próprio sandbox escreve — recurso não suportado,
  // argumento inválido, limite estourado, aviso no console — saem no idioma
  // da execução, que o Go manda em `dados.idioma` (pt-BR, en ou es). As das
  // asserções, e as que imitam o Node e o V8
  // ("Invalid URL", "The \"size\" argument must be..."), continuam em inglês
  // nos três idiomas, como no Postman: há scripts que as comparam.
  //
  // Uso: traduzir('chave', valor0, valor1...). No texto, {0}, {1}... marcam onde
  // entra cada valor, para cada língua pôr as palavras na ordem dela. Os três
  // blocos têm as mesmas chaves e as mesmas marcas: TestDicionarioDoBootstrap
  // (internal/adapter/outbound/script/idioma_test.go) confere, e confere também que toda chave
  // usada nos outros arquivos existe.
  //
  // Custo: o dicionário só é montado na primeira mensagem, e só o do idioma
  // em vigor. A maior parte dos scripts não produz mensagem nenhuma, e não
  // paga nada além desta declaração.
  //
  // traduzir não chama método de protótipo nenhum (replace, split, charAt): o
  // script pode tê-los trocado, e a mensagem de um limite estourado tem de
  // sair mesmo assim.
  let textos = null;
  function traduzir(chave) {
    if (textos === null) textos = dicionario(dados.idioma);
    const modelo = textos[chave];
    let s = '';
    for (let i = 0; i < modelo.length; i++) {
      const c = modelo[i];
      if (c === '{' && modelo[i + 2] === '}') {
        s += arguments[(modelo[i + 1] - 0) + 1];
        i += 2;
      } else s += c;
    }
    return s;
  }

  // dicionario devolve as mensagens de um idioma. Idioma desconhecido cai no
  // pt-BR, o de origem — o Go só manda os suportados. Um quarto idioma é um
  // bloco a mais, com as chaves do bloco en.
  function dicionario(idioma) {
    if (idioma === 'en') {
      return {
        limiteDeMutacoes: '{0}: limit of {1} variable changes per script exceeded',
        bytesDeMutacoes: '{0}: the values written by this script exceed {1} bytes',
        valorNaoFormatado: '[value that could not be formatted]',
        getterQueLancou: '[getter that threw]',
        maisItens: '... {0} more',
        maisBytes: '... {0} more bytes',
        queueMicrotaskSemFuncao: 'queueMicrotask: the argument must be a function',
        btoaSemArgumento: 'btoa: missing argument',
        btoaForaDoLatin1: 'btoa: the string contains characters outside the Latin1 range',
        atobSemArgumento: 'atob: missing argument',
        atobInvalido: 'atob: the string is not valid base64',
        naoClonavel: 'structuredClone: the value cannot be cloned',
        excessoDeTexto: 'Invalid string length: the Resqui sandbox limits a text generated at once to {0} characters',
        excessoDeItens: 'Invalid array length: the Resqui sandbox limits a list filled at once to {0} items',
        excessoDeBytes: 'Array buffer allocation failed: the Resqui sandbox limits a block of bytes allocated at once to {0} bytes',
        semBytesArgumento: 'the argument must be an ArrayBuffer, a typed array or a Buffer',
        semBytesDoDecode: 'TextDecoder.decode: the argument must be an ArrayBuffer, a typed array or a Buffer',
        semBytesDados: '{0}: the data must be an ArrayBuffer, a typed array or a Buffer',
        semBytesChave: 'crypto.subtle.importKey: the key must be an ArrayBuffer, a typed array or a Buffer',
        semBytesAssinatura: 'crypto.subtle.verify: the signature must be an ArrayBuffer, a typed array or a Buffer',
        encodeIntoSemDestino: 'TextEncoder.encodeInto: the destination must be a Uint8Array',
        codificacaoNaoSuportada: 'TextDecoder: the "{0}" encoding is not supported',
        resumoNaoSuportado: '{0}: the "{1}" algorithm is not supported by Resqui (use SHA-1, SHA-256, SHA-384 or SHA-512)',
        sutilNaoSuportado: 'crypto.subtle.{0} is not supported by Resqui: use digest, importKey, sign and verify (HMAC)',
        soHMAC: 'crypto.subtle.{0}: only HMAC is supported by Resqui',
        chaveDeOutraOrigem: 'crypto.subtle.{0}: the key must come from crypto.subtle.importKey',
        chaveSemUso: 'crypto.subtle.{0}: the key was not imported for this usage',
        getRandomValuesSemInteiros: 'crypto.getRandomValues: the argument must be an integer typed array',
        soFormatoRaw: 'crypto.subtle.importKey: only the "raw" format is supported by Resqui',
        exportarSoRaw: 'crypto.subtle.exportKey: only HMAC keys in the "raw" format are supported by Resqui',
        chaveNaoExtraivel: 'crypto.subtle.exportKey: the key is not extractable',
        parDeDoisItens: 'URLSearchParams: each pair must have exactly two items',
        inheritsSemConstrutores: 'util.inherits: both arguments must be constructors',
        promisifySemFuncao: 'util.promisify: the argument must be a function',
        rejeitadaSemMotivo: 'promise rejected without a reason',
        opcaoXml2js: "xml2js: the '{0}' option is not supported by Resqui",
        aspaDoCsv: "csv-parse: only the double quote is supported by Resqui in the 'quote' option",
        moduloSemSuporte: "the Postman sandbox module '{0}' is not supported by Resqui yet",
        moduloNaoEncontrado: "module '{0}' not found: the Resqui sandbox does not load external packages or files, only the built-in modules ({1})",
        globalSemSuporte: '{0} is not supported by Resqui',
        limiteDeTestes: 'pm.test: limit of {0} tests per script exceeded',
        bytesDeTestes: "pm.test: this script's test results exceed {0} bytes",
        valorIndescritivel: 'the thrown value could not be described',
        testeLancou: 'the test threw {0}',
        arquivosRemovidos: 'pm.sendRequest: sending files is not supported in scripts; the file content was removed from the request',
        requisicaoNaoSerializavel: 'pm.sendRequest: the request is not serializable',
        runRequestSemSuporte: 'pm.execution.runRequest is not supported by Resqui yet',
        vaultSemSuporte: 'pm.vault is not supported by Resqui: keep the secret in an environment variable',
        visualizerNaoSerializavel: 'pm.visualizer.set: the data cannot be serialized to JSON',
        bytesDoVisualizer: 'pm.visualizer.set: template and data exceed {0} bytes',
        requireSemSuporte: "pm.require is not supported by Resqui: the package '{0}' cannot be loaded (the Postman package library and the npm and jsr registries do not exist here; use require() with one of the built-in modules)",
        intrinsecosCongelados: 'the JavaScript built-in objects (the script froze them after changing them)',
        parteTestes: 'the tests',
        parteRequest: 'pm.request',
        parteVariaveis: 'the variables',
        parteProxima: 'setNextRequest',
        parteVisualizer: 'pm.visualizer',
        testeAssincronoAberto: 'the asynchronous test did not finish: done() was not called or the promise never resolved',
        testeAberto: 'the test did not finish: the script was interrupted while it was running',
      };
    }
    if (idioma === 'es') {
      return {
        limiteDeMutacoes: '{0}: se superó el límite de {1} cambios de variables por script',
        bytesDeMutacoes: '{0}: los valores guardados por este script superan los {1} bytes',
        valorNaoFormatado: '[valor que no se pudo formatear]',
        getterQueLancou: '[getter que lanzó una excepción]',
        maisItens: '... {0} más',
        maisBytes: '... {0} bytes más',
        queueMicrotaskSemFuncao: 'queueMicrotask: el argumento debe ser una función',
        btoaSemArgumento: 'btoa: falta el argumento',
        btoaForaDoLatin1: 'btoa: la cadena contiene caracteres fuera del rango Latin1',
        atobSemArgumento: 'atob: falta el argumento',
        atobInvalido: 'atob: la cadena no es base64 válido',
        naoClonavel: 'structuredClone: el valor no se puede clonar',
        excessoDeTexto: 'Invalid string length: el sandbox de Resqui limita un texto generado de una vez a {0} caracteres',
        excessoDeItens: 'Invalid array length: el sandbox de Resqui limita una lista llenada de una vez a {0} elementos',
        excessoDeBytes: 'Array buffer allocation failed: el sandbox de Resqui limita un bloque de bytes asignado de una vez a {0} bytes',
        semBytesArgumento: 'el argumento debe ser un ArrayBuffer, un array tipado o un Buffer',
        semBytesDoDecode: 'TextDecoder.decode: el argumento debe ser un ArrayBuffer, un array tipado o un Buffer',
        semBytesDados: '{0}: los datos deben ser un ArrayBuffer, un array tipado o un Buffer',
        semBytesChave: 'crypto.subtle.importKey: la clave debe ser un ArrayBuffer, un array tipado o un Buffer',
        semBytesAssinatura: 'crypto.subtle.verify: la firma debe ser un ArrayBuffer, un array tipado o un Buffer',
        encodeIntoSemDestino: 'TextEncoder.encodeInto: el destino debe ser un Uint8Array',
        codificacaoNaoSuportada: 'TextDecoder: la codificación "{0}" no es compatible',
        resumoNaoSuportado: '{0}: el algoritmo "{1}" no es compatible con Resqui (usa SHA-1, SHA-256, SHA-384 o SHA-512)',
        sutilNaoSuportado: 'crypto.subtle.{0} no es compatible con Resqui: usa digest, importKey, sign y verify (HMAC)',
        soHMAC: 'crypto.subtle.{0}: solo HMAC es compatible con Resqui',
        chaveDeOutraOrigem: 'crypto.subtle.{0}: la clave debe venir de crypto.subtle.importKey',
        chaveSemUso: 'crypto.subtle.{0}: la clave no se importó para este uso',
        getRandomValuesSemInteiros: 'crypto.getRandomValues: el argumento debe ser un array tipado de enteros',
        soFormatoRaw: 'crypto.subtle.importKey: solo el formato "raw" es compatible con Resqui',
        exportarSoRaw: 'crypto.subtle.exportKey: solo las claves HMAC en formato "raw" son compatibles con Resqui',
        chaveNaoExtraivel: 'crypto.subtle.exportKey: la clave no es extraíble',
        parDeDoisItens: 'URLSearchParams: cada par debe tener exactamente dos elementos',
        inheritsSemConstrutores: 'util.inherits: los dos argumentos deben ser constructores',
        promisifySemFuncao: 'util.promisify: el argumento debe ser una función',
        rejeitadaSemMotivo: 'promesa rechazada sin motivo',
        opcaoXml2js: "xml2js: la opción '{0}' no es compatible con Resqui",
        aspaDoCsv: "csv-parse: solo la comilla doble es compatible con Resqui en la opción 'quote'",
        moduloSemSuporte: "el módulo '{0}' del sandbox de Postman aún no es compatible con Resqui",
        moduloNaoEncontrado: "módulo '{0}' no encontrado: el sandbox de Resqui no carga paquetes externos ni archivos, solo los módulos integrados ({1})",
        globalSemSuporte: '{0} no es compatible con Resqui',
        limiteDeTestes: 'pm.test: se superó el límite de {0} pruebas por script',
        bytesDeTestes: 'pm.test: los resultados de las pruebas de este script superan los {0} bytes',
        valorIndescritivel: 'no se pudo describir el valor lanzado',
        testeLancou: 'la prueba lanzó {0}',
        arquivosRemovidos: 'pm.sendRequest: el envío de archivos no se admite en scripts; el contenido del archivo se quitó de la solicitud',
        requisicaoNaoSerializavel: 'pm.sendRequest: la solicitud no es serializable',
        runRequestSemSuporte: 'pm.execution.runRequest aún no es compatible con Resqui',
        vaultSemSuporte: 'pm.vault no es compatible con Resqui: guarda el secreto en una variable de entorno',
        visualizerNaoSerializavel: 'pm.visualizer.set: los datos no se pueden serializar en JSON',
        bytesDoVisualizer: 'pm.visualizer.set: la plantilla y los datos superan los {0} bytes',
        requireSemSuporte: "pm.require no es compatible con Resqui: el paquete '{0}' no se puede cargar (la biblioteca de paquetes de Postman y los registros npm y jsr no existen aquí; usa require() con uno de los módulos integrados)",
        intrinsecosCongelados: 'los objetos integrados de JavaScript (el script los congeló después de modificarlos)',
        parteTestes: 'las pruebas',
        parteRequest: 'pm.request',
        parteVariaveis: 'las variables',
        parteProxima: 'setNextRequest',
        parteVisualizer: 'pm.visualizer',
        testeAssincronoAberto: 'la prueba asíncrona no terminó: no se llamó a done() o la promesa nunca se resolvió',
        testeAberto: 'la prueba no terminó: el script se interrumpió mientras se ejecutaba',
      };
    }
    // pt-BR: o texto de origem. Os testes existentes comparam estas frases;
    // mudá-las é mudar o que o usuário de hoje lê.
    return {
      limiteDeMutacoes: '{0}: limite de {1} alterações de variáveis por script excedido',
      bytesDeMutacoes: '{0}: os valores gravados por este script passam de {1} bytes',
      valorNaoFormatado: '[valor que não pôde ser formatado]',
      getterQueLancou: '[getter que lançou]',
      maisItens: '... mais {0}',
      maisBytes: '... mais {0} bytes',
      queueMicrotaskSemFuncao: 'queueMicrotask: o argumento deve ser uma função',
      btoaSemArgumento: 'btoa: falta o argumento',
      btoaForaDoLatin1: 'btoa: a string contém caracteres fora do intervalo Latin1',
      atobSemArgumento: 'atob: falta o argumento',
      atobInvalido: 'atob: a string não é base64 válido',
      naoClonavel: 'structuredClone: o valor não pode ser clonado',
      excessoDeTexto: 'Invalid string length: o sandbox do Resqui limita um texto gerado de uma vez a {0} caracteres',
      excessoDeItens: 'Invalid array length: o sandbox do Resqui limita uma lista preenchida de uma vez a {0} itens',
      excessoDeBytes: 'Array buffer allocation failed: o sandbox do Resqui limita um bloco de bytes alocado de uma vez a {0} bytes',
      semBytesArgumento: 'o argumento deve ser um ArrayBuffer, um array tipado ou um Buffer',
      semBytesDoDecode: 'TextDecoder.decode: o argumento deve ser um ArrayBuffer, um array tipado ou um Buffer',
      semBytesDados: '{0}: os dados devem ser um ArrayBuffer, um array tipado ou um Buffer',
      semBytesChave: 'crypto.subtle.importKey: a chave deve ser um ArrayBuffer, um array tipado ou um Buffer',
      semBytesAssinatura: 'crypto.subtle.verify: a assinatura deve ser um ArrayBuffer, um array tipado ou um Buffer',
      encodeIntoSemDestino: 'TextEncoder.encodeInto: o destino deve ser um Uint8Array',
      codificacaoNaoSuportada: 'TextDecoder: a codificação "{0}" não é suportada',
      resumoNaoSuportado: '{0}: o algoritmo "{1}" não é suportado pelo Resqui (use SHA-1, SHA-256, SHA-384 ou SHA-512)',
      sutilNaoSuportado: 'crypto.subtle.{0} não é suportado pelo Resqui: use digest, importKey, sign e verify (HMAC)',
      soHMAC: 'crypto.subtle.{0}: só HMAC é suportado pelo Resqui',
      chaveDeOutraOrigem: 'crypto.subtle.{0}: a chave deve vir de crypto.subtle.importKey',
      chaveSemUso: 'crypto.subtle.{0}: a chave não foi importada para este uso',
      getRandomValuesSemInteiros: 'crypto.getRandomValues: o argumento deve ser um array tipado de inteiros',
      soFormatoRaw: 'crypto.subtle.importKey: só o formato "raw" é suportado pelo Resqui',
      exportarSoRaw: 'crypto.subtle.exportKey: só chaves HMAC no formato "raw" são suportadas pelo Resqui',
      chaveNaoExtraivel: 'crypto.subtle.exportKey: a chave não é extraível',
      parDeDoisItens: 'URLSearchParams: cada par deve ter exatamente dois itens',
      inheritsSemConstrutores: 'util.inherits: os dois argumentos devem ser construtores',
      promisifySemFuncao: 'util.promisify: o argumento deve ser uma função',
      rejeitadaSemMotivo: 'promise rejeitada sem motivo',
      opcaoXml2js: "xml2js: a opção '{0}' não é suportada pelo Resqui",
      aspaDoCsv: "csv-parse: só a aspa dupla é suportada pelo Resqui na opção 'quote'",
      moduloSemSuporte: "o módulo '{0}' do sandbox do Postman ainda não é suportado pelo Resqui",
      moduloNaoEncontrado: "módulo '{0}' não encontrado: o sandbox do Resqui não carrega pacotes externos nem arquivos, só os módulos embutidos ({1})",
      globalSemSuporte: '{0} não é suportado pelo Resqui',
      limiteDeTestes: 'pm.test: limite de {0} testes por script excedido',
      bytesDeTestes: 'pm.test: os resultados dos testes deste script passam de {0} bytes',
      valorIndescritivel: 'o valor lançado não pôde ser descrito',
      testeLancou: 'o teste lançou {0}',
      arquivosRemovidos: 'pm.sendRequest: envio de arquivos não é suportado em scripts; o conteúdo de arquivo foi removido da requisição',
      requisicaoNaoSerializavel: 'pm.sendRequest: a requisição não é serializável',
      runRequestSemSuporte: 'pm.execution.runRequest ainda não é suportado pelo Resqui',
      vaultSemSuporte: 'pm.vault não é suportado pelo Resqui: guarde o segredo numa variável de ambiente',
      visualizerNaoSerializavel: 'pm.visualizer.set: os dados não são serializáveis em JSON',
      bytesDoVisualizer: 'pm.visualizer.set: template e dados passam de {0} bytes',
      requireSemSuporte: "pm.require não é suportado pelo Resqui: o pacote '{0}' não pode ser carregado (a biblioteca de pacotes do Postman e os registros npm e jsr não existem aqui; use require() com um dos módulos embutidos)",
      intrinsecosCongelados: 'os objetos embutidos do JavaScript (o script os congelou depois de alterá-los)',
      parteTestes: 'os testes',
      parteRequest: 'pm.request',
      parteVariaveis: 'as variáveis',
      parteProxima: 'setNextRequest',
      parteVisualizer: 'pm.visualizer',
      testeAssincronoAberto: 'o teste assíncrono não terminou: done() não foi chamado ou a promise nunca resolveu',
      testeAberto: 'o teste não terminou: o script foi interrompido enquanto ele rodava',
    };
  }
