import type { scripts as base } from '../pt-BR/scripts.ts'

export const scripts: typeof base = {
  editor: {
    fases: {
      preRequest: 'Pre-solicitud',
      test: 'Post-respuesta',
    },
    nomeDoCampo: {
      preRequest: 'Script de pre-solicitud',
      test: 'Script de post-respuesta',
    },
    rotuloDasFases: 'Fase del script',
    comScript: '(con script)',
    mostrarTrechos: 'Mostrar fragmentos',
    esconderTrechos: 'Ocultar fragmentos',
    trechos: 'Fragmentos',
    ajuda: {
      request: {
        preRequest: 'Se ejecuta antes de enviar, después de los scripts de la colección y de las carpetas.',
        test:
          'Se ejecuta cuando llega la respuesta, después de los scripts de la colección y de las carpetas.',
      },
      folder: {
        preRequest:
          'Se ejecuta antes de cada solicitud de esta carpeta, después de los scripts de la colección y de las carpetas superiores.',
        test:
          'Se ejecuta con cada respuesta de las solicitudes de esta carpeta, antes del script de la solicitud.',
      },
      collection: {
        preRequest:
          'Se ejecuta antes de cada solicitud de la colección, antes de los scripts de las carpetas y de la solicitud.',
        test:
          'Se ejecuta con cada respuesta de la colección, antes de los scripts de las carpetas y de la solicitud.',
      },
    },
    exemplo: {
      preRequest: "// Ej.: pm.environment.set('ahora', Date.now())",
      test: "// Ej.: pm.test('El estado es 200', () => {\n//   pm.response.to.have.status(200)\n// })",
    },
  },

  painel: {
    rotulo: 'Fragmentos',
    rotuloDaBusca: 'Buscar fragmentos',
    buscar: 'Buscar fragmentos',
    nenhum: (busca: string) => `No hay fragmentos con «${busca}».`,
  },

  autocompletar: {
    rotulo: 'Miembros de pm',
    anuncio: (total: number, membro: string, descricao: string) =>
      `${total === 1 ? '1 sugerencia' : `${total} sugerencias`}. ${membro}: ${descricao} Las flechas eligen, Enter inserta, Esc cierra.`,
  },

  categorias: {
    testes: 'Pruebas de la respuesta',
    variaveis: 'Variables',
    requisicao: 'Solicitud',
    fluxo: 'Ejecución',
    console: 'Consola',
  },

  trechos: {
    status200: {
      titulo: 'El estado es 200',
      descricao: 'Comprueba que la respuesta llegó con el estado 200.',
      teste: 'El estado es 200',
    },
    statusSucesso: {
      titulo: 'Estado de éxito (2xx)',
      descricao: 'Comprueba que el estado está en el rango 200–299.',
      teste: 'La respuesta es de éxito',
    },
    statusUmDe: {
      titulo: 'El estado es uno de varios',
      descricao: 'Comprueba que el estado es uno de los códigos de la lista.',
      teste: 'El estado es uno de los esperados',
    },
    corpoContem: {
      titulo: 'El cuerpo contiene un texto',
      descricao: 'Comprueba que el cuerpo de la respuesta contiene un fragmento de texto.',
      teste: 'El cuerpo contiene el texto',
    },
    corpoIgual: {
      titulo: 'El cuerpo es igual a un texto',
      descricao: 'Comprueba que el cuerpo de la respuesta es exactamente el texto dado.',
      teste: 'El cuerpo es el esperado',
    },
    valorJson: {
      titulo: 'Valor de un campo JSON',
      descricao: 'Lee el cuerpo como JSON y comprueba el valor de un campo.',
      teste: 'El campo tiene el valor esperado',
    },
    campoJsonPresente: {
      titulo: 'Campo JSON presente',
      descricao: 'Comprueba que el cuerpo JSON tiene el campo en la ruta dada.',
      teste: 'El cuerpo tiene el campo',
    },
    headerPresente: {
      titulo: 'Header presente',
      descricao: 'Comprueba que la respuesta trajo un header.',
      teste: 'El header Content-Type está presente',
    },
    headerValor: {
      titulo: 'Header con valor',
      descricao: 'Comprueba el valor de un header de la respuesta.',
      teste: 'La respuesta es JSON',
    },
    cookiePresente: {
      titulo: 'Cookie presente',
      descricao: 'Comprueba que hay una cookie con el nombre dado para la URL de la solicitud.',
      teste: 'La cookie de sesión existe',
    },
    tempoAbaixo: {
      titulo: 'Respuesta en menos de 200 ms',
      descricao: 'Comprueba que la respuesta llegó en menos de 200 ms.',
      teste: 'La respuesta llegó en menos de 200 ms',
    },
    guardarDaResposta: {
      titulo: 'Guardar un valor de la respuesta',
      descricao: 'Guarda un campo del cuerpo JSON, como un token, en una variable de entorno.',
    },
    definirAmbiente: {
      titulo: 'Definir una variable de entorno',
      descricao: 'Define una variable en el entorno seleccionado.',
    },
    definirColecao: {
      titulo: 'Definir una variable de colección',
      descricao: 'Define una variable en la colección.',
    },
    definirGlobal: {
      titulo: 'Definir una variable global',
      descricao: 'Define una variable que se aplica a todas las colecciones.',
    },
    definirLocal: {
      titulo: 'Definir una variable local',
      descricao: 'Define una variable que solo vale en esta ejecución.',
    },
    lerVariavel: {
      titulo: 'Leer una variable',
      descricao: 'Lee una variable de cualquier ámbito, con la misma precedencia que {{nombre}}.',
    },
    lerAmbiente: {
      titulo: 'Leer una variable de entorno',
      descricao: 'Lee una variable solo del entorno seleccionado.',
    },
    substituirVariaveis: {
      titulo: 'Resolver {{variables}} en un texto',
      descricao:
        'Reemplaza los {{nombres}} de un texto por sus valores. En los scripts, esto no es automático.',
    },
    limparAmbiente: {
      titulo: 'Quitar una variable de entorno',
      descricao: 'Quita una variable del entorno seleccionado.',
    },
    limparColecao: {
      titulo: 'Quitar una variable de colección',
      descricao: 'Quita una variable de la colección.',
    },
    limparGlobal: {
      titulo: 'Quitar una variable global',
      descricao: 'Quita una variable global.',
    },
    headerNaRequisicao: {
      titulo: 'Agregar un header',
      descricao: 'Agrega un header a la solicitud, o reemplaza el del mismo nombre.',
    },
    queryNaRequisicao: {
      titulo: 'Agregar un parámetro de query',
      descricao: 'Agrega un parámetro a la URL de la solicitud.',
    },
    enviarGet: {
      titulo: 'Enviar otra solicitud',
      descricao: 'Envía otra solicitud desde el script. Usa replaceIn para las {{variables}}.',
    },
    enviarPost: {
      titulo: 'Enviar un POST con JSON',
      descricao: 'Envía un POST con cuerpo JSON y guarda un campo de la respuesta.',
    },
    proximaRequisicao: {
      titulo: 'Definir la próxima solicitud',
      descricao:
        'En una ejecución de colección, salta a la solicitud con este nombre o id. Fuera de ella, no hace nada.',
    },
    encerrarIteracao: {
      titulo: 'Terminar la iteración',
      descricao: 'En una ejecución de colección, termina la iteración después de esta solicitud.',
    },
    pularRequisicao: {
      titulo: 'No enviar la solicitud',
      descricao: 'Interrumpe el script y no envía la solicitud. Las pruebas tampoco se ejecutan.',
    },
    log: {
      titulo: 'Escribir en la consola',
      descricao: 'Escribe una línea en la consola de la ejecución.',
    },
    logResposta: {
      titulo: 'Mostrar el cuerpo en la consola',
      descricao: 'Escribe el cuerpo de la respuesta en la consola.',
    },
  },

  codigo: {
    dados: 'datos',
    campo: 'campo',
    erro: 'error',
    resposta: 'respuesta',
    nome: 'nombre',
    valor: 'valor',
    textoProcurado: 'texto_buscado',
    textoEsperado: 'texto_esperado',
    sessao: 'sesion',
    recurso: 'recurso',
    pagina: 'pagina',
    usuario: 'usuario',
    senha: 'contrasena',
    nomeDaRequisicao: 'Nombre de la solicitud',
    mensagem: 'mensaje',
  },

  parametros: {
    nome: 'nombre',
    valor: 'valor',
    texto: 'texto',
    chave: 'clave',
    codigo: 'codigo',
    esperado: 'esperado',
    caminho: 'ruta',
    requisicao: 'solicitud',
    nomes: 'nombres',
    cru: 'crudo',
    corpo: 'cuerpo',
    nomeOuId: 'nombreOId',
    dados: 'datos',
    valores: 'valores',
  },

  membros: {
    pm: {
      info: 'Datos de la ejecución: fase, iteración, solicitud.',
      request: 'La solicitud. Antes del envío, lo que cambies aquí es lo que se envía.',
      test: 'Registra una prueba, que falla si la función lanza un error.',
      expect: 'Aserción de prueba: pm.expect(x).to.eql(y).',
      variables:
        'Variables de todos los ámbitos, con la precedencia de {{nombre}}. El set solo vale en esta ejecución.',
      environment: 'Variables del entorno seleccionado.',
      collectionVariables: 'Variables de la colección.',
      globals: 'Variables globales.',
      iterationData: 'La fila del archivo de datos de esta iteración.',
      sendRequest: 'Envía otra solicitud. Sin callback, devuelve una Promise.',
      cookies: 'Las cookies del jar que se aplican a la URL de la solicitud.',
      execution: 'Control de la ejecución: próxima solicitud, omitir esta.',
      visualizer: 'Guarda una plantilla para visualizar la respuesta.',
      response: 'La respuesta. Solo existe en los scripts de post-respuesta.',
    },
    pmTest: {
      skip: 'Registra la prueba como omitida.',
    },
    pmInfo: {
      eventName: '"prerequest" o "test".',
      iteration: 'La iteración de la ejecución, a partir de 0.',
      iterationCount: 'Cuántas iteraciones tiene la ejecución.',
      requestName: 'El nombre de la solicitud.',
      requestId: 'El id de la solicitud.',
    },
    pmRequest: {
      url: 'La URL. Asignar un texto reemplaza la URL enviada.',
      method: 'El método, en mayúsculas.',
      headers: 'Los headers de la solicitud.',
      body: 'El cuerpo de la solicitud.',
      auth: 'La autenticación de la solicitud.',
      addHeader: 'Agrega un header: { key, value } o "Nombre: valor".',
      upsertHeader: 'Reemplaza el header del mismo nombre o agrega uno nuevo.',
      removeHeader: 'Quita un header.',
      addQueryParams: 'Agrega parámetros de query.',
      removeQueryParams: 'Quita parámetros de query.',
      to: 'Aserciones sobre la solicitud: pm.request.to.have.header(...).',
    },
    pmRequestUrl: {
      toString: 'La URL entera, con las variables de ruta reemplazadas.',
      getHost: 'El host.',
      getPath: 'La ruta.',
      getQueryString: 'La query, sin el "?".',
      getPathWithQuery: 'Ruta y query.',
      addQueryParams: 'Agrega parámetros de query.',
      removeQueryParams: 'Quita parámetros de query.',
      update: 'Reemplaza la URL entera.',
      query: 'Los parámetros de query.',
      variables: 'Las variables de ruta (:nombre).',
    },
    lista: {
      get: 'El valor del elemento con esta clave.',
      has: 'Indica si hay un elemento con esta clave.',
      one: 'El elemento con esta clave (el último, si hay repetidos).',
      all: 'Todos los elementos, en una lista.',
      each: 'Recorre los elementos.',
      count: 'Cuántos elementos hay.',
      toObject: 'Los elementos en un objeto clave → valor.',
    },
    pmRequestHeaders: {
      add: 'Agrega un header.',
      upsert: 'Reemplaza el header del mismo nombre o agrega uno nuevo.',
      remove: 'Quita un header.',
    },
    pmRequestBody: {
      mode: 'raw, urlencoded, formdata, file o graphql.',
      raw: 'El texto del cuerpo, en el modo raw.',
      urlencoded: 'Los campos, en el modo urlencoded.',
      formdata: 'Los campos, en el modo formdata.',
      graphql: 'Consulta y variables, en el modo graphql.',
      update: 'Reemplaza el cuerpo: un texto o { mode, raw }.',
      toString: 'El cuerpo como texto.',
      isEmpty: 'Indica si el cuerpo está vacío.',
    },
    pmResponse: {
      code: 'El estado, como número.',
      status: 'El texto del estado, como "OK".',
      headers: 'Los headers de la respuesta.',
      cookies: 'Las cookies que definió la respuesta.',
      responseTime: 'El tiempo de respuesta, en milisegundos.',
      responseSize: 'El tamaño del cuerpo, en bytes.',
      text: 'El cuerpo como texto.',
      json: 'El cuerpo interpretado como JSON. Lanza un error si no lo es.',
      reason: 'El texto del estado.',
      to: 'Aserciones sobre la respuesta: pm.response.to.have.status(200).',
    },
    pmResponseTo: {
      have: 'Aserciones de contenido: status, header, body, jsonBody…',
      be: 'Aserciones predefinidas: ok, success, json, notFound…',
      not: 'Niega la aserción siguiente.',
    },
    pmResponseToNot: {
      have: 'Aserciones de contenido, negadas.',
      be: 'Aserciones predefinidas, negadas.',
    },
    assercoesHave: {
      status: 'El estado es este código (número) o este texto, como "OK".',
      header: 'El header existe y, con un valor, es igual a él.',
      body: 'El cuerpo tiene contenido, es el texto, coincide con la regex o es el objeto.',
      jsonBody: 'El cuerpo es JSON. Con ruta, tiene el campo. Con valor, el campo es igual a él.',
      responseTime: 'Comprueba el tiempo de respuesta, como en .below(200).',
      responseSize: 'Comprueba el tamaño de la respuesta, headers y cuerpo, como en .below(1024).',
    },
    assercoesBe: {
      ok: 'Estado 200.',
      success: 'Estado 2xx.',
      info: 'Estado 1xx.',
      redirection: 'Estado 3xx.',
      clientError: 'Estado 4xx.',
      serverError: 'Estado 5xx.',
      error: 'Estado 4xx o 5xx.',
      json: 'El cuerpo es JSON válido.',
      withBody: 'El cuerpo no está vacío.',
      accepted: 'Estado 202.',
      withoutContent: 'Estado 204.',
      badRequest: 'Estado 400.',
      unauthorized: 'Estado 401.',
      forbidden: 'Estado 403.',
      notFound: 'Estado 404.',
      rateLimited: 'Estado 429.',
    },
    pmRequestTo: {
      have: 'Aserciones sobre la solicitud.',
    },
    pmRequestToHave: {
      header: 'El header existe y, con un valor, es igual a él.',
      body: 'El cuerpo tiene contenido o es el esperado.',
    },
    pmVariables: {
      get: 'Lee una variable de cualquier ámbito.',
      has: 'Indica si la variable existe en algún ámbito y está activada.',
      toObject: 'Las variables activadas de todos los ámbitos, en un objeto.',
      unset: 'Quita una variable local de esta ejecución.',
      set: 'Define una variable local, que solo vale en esta ejecución.',
      clear: 'Quita todas las variables locales de esta ejecución.',
      replaceIn: 'Reemplaza los {{nombres}} de un texto por sus valores.',
    },
    pmEnvironment: {
      get: 'Lee una variable del entorno.',
      has: 'Indica si la variable existe en el entorno y está activada.',
      toObject: 'Las variables activadas del entorno, en un objeto.',
      unset: 'Quita una variable del entorno.',
      set: 'Define una variable en el entorno.',
      clear: 'Quita todas las variables del entorno.',
      replaceIn: 'Reemplaza los {{nombres}} de un texto por los valores del entorno.',
      name: 'El nombre del entorno seleccionado.',
    },
    pmCollectionVariables: {
      get: 'Lee una variable de la colección.',
      has: 'Indica si la variable existe en la colección y está activada.',
      toObject: 'Las variables activadas de la colección, en un objeto.',
      unset: 'Quita una variable de la colección.',
      set: 'Define una variable en la colección.',
      clear: 'Quita todas las variables de la colección.',
      replaceIn: 'Reemplaza los {{nombres}} de un texto por los valores de la colección.',
    },
    pmGlobals: {
      get: 'Lee una variable global.',
      has: 'Indica si la variable global existe y está activada.',
      toObject: 'Las variables globales activadas, en un objeto.',
      unset: 'Quita una variable global.',
      set: 'Define una variable global.',
      clear: 'Quita todas las variables globales.',
      replaceIn: 'Reemplaza los {{nombres}} de un texto por los valores globales.',
    },
    pmIterationData: {
      get: 'Lee una variable de la fila de datos.',
      has: 'Indica si la fila de datos tiene la variable.',
      toObject: 'La fila de datos en un objeto.',
      unset: 'Quita una variable de la fila de datos.',
      toJSON: 'La fila de datos en el formato de Postman.',
    },
    pmCookies: {
      jar: 'El jar de la colección, para leer y definir cookies de cualquier URL.',
    },
    pmExecution: {
      setNextRequest: 'Define la próxima solicitud de la ejecución. null termina la iteración.',
      location: 'La ruta de la solicitud: colección, carpetas y nombre.',
      skipRequest: 'No envía la solicitud. Solo existe en el script de pre-solicitud.',
    },
    pmVisualizer: {
      set: 'Guarda la plantilla y los datos.',
      clear: 'Quita lo que se guardó.',
    },
    console: {
      log: 'Escribe una línea en la consola.',
      info: 'Escribe una línea de información.',
      warn: 'Escribe una advertencia.',
      error: 'Escribe un error.',
      debug: 'Escribe una línea de depuración.',
    },
  },
}
