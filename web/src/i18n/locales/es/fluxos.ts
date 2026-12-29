import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'
import type { fluxos as base } from '../pt-BR/fluxos.ts'

const passosAntes = (n: number) => (n === 1 ? '1 paso antes' : `${n} pasos antes`)

/** Flujos y mocks, en español neutro. La forma viene del pt-BR. */
export const fluxos: typeof base = {
  dialogo: {
    tituloNovo: 'Nuevo flujo',
    tituloEditar: 'Editar flujo',
    descricao: 'Ejecuta solicitudes en orden. Cada una puede usar valores capturados de las anteriores.',
    placeholderNome: 'p. ej.: iniciar sesión y crear un pedido',
    placeholderDescricao: 'lo que prueba este flujo',
    abaPassos: 'Pasos',
    abaResultado: 'Resultado',
    executandoPassos: 'Ejecutando los pasos…',
    executando: 'Ejecutando',
    salvarEExecutar: 'Guardar y ejecutar',
    erroAoSalvar: 'No se pudo guardar el flujo.',
    erroAoExecutar: 'No se pudo ejecutar el flujo.',
  },

  lista: {
    novoFluxo: 'Nuevo flujo',
    vazia: 'Todavía no hay flujos. Un flujo ejecuta solicitudes en orden y pasa valores de una a otra.',
    remover: (nome: string) => `Eliminar ${nome}`,
    passos: (n: number) => (n === 1 ? '1 paso' : `${n} pasos`),
    excluirTitulo: (nome: string) => `¿Eliminar el flujo «${nome}»?`,
    excluirDescricao: 'No se puede deshacer.',
    erroAoRemover: 'No se pudo eliminar el flujo.',
  },

  relato: {
    passosExecutados: (executados: number, total: number) =>
      `${executados} de ${total} ${total === 1 ? 'paso ejecutado' : 'pasos ejecutados'}`,
    variaveisDoFluxo: 'Variables al final del flujo',
    puladoPeloScript: 'omitido por el script',
    naoExecutado: 'no ejecutado',
    corpoBinario: (tamanho: string) => `Cuerpo binario, ${tamanho}.`,
    vazio: '(vacío)',
  },

  passos: {
    colecaoSemRequisicoes: 'Esta colección todavía no tiene solicitudes.',
    nenhumPasso: 'Agrega las solicitudes en el orden en que deben ejecutarse.',
    escolhaARequisicao: 'Elige la solicitud',
    requisicaoRemovida: 'solicitud eliminada',
    apelido: 'Alias',
    dicaApelido: 'Nombre del paso en el resultado. Si está vacío, se usa el de la solicitud.',
    subir: (n: number) => `Subir el paso ${n}`,
    descer: (n: number) => `Bajar el paso ${n}`,
    remover: (n: number) => `Quitar el paso ${n}`,
    ativo: 'Activo',
    seguirMesmoSeFalhar: 'Continuar aunque falle',
    esperarAntes: 'Esperar antes',
    novoPasso: 'Agregar paso',
  },

  capturas: {
    placeholderVariavel: 'p. ej.: token',
    nomeDaVariavel: 'Nombre de la variable capturada',
    de: 'de',
    origens: {
      body: 'Cuerpo',
      header: 'Header',
      cookie: 'Cookie',
      status: 'Estado',
    },
    exemplosDeCaminho: {
      body: 'p. ej.: datos.token',
      header: 'p. ej.: Location',
      cookie: 'p. ej.: sesion',
    },
    caminhoACapturar: 'Ruta o nombre a capturar',
    placeholderParametro: 'parámetro',
    dicaParametro: 'Guarda solo este parámetro de la URL capturada',
    parametroDaUrl: 'Parámetro a extraer de la URL capturada',
    remover: 'Quitar captura',
    capturarDaResposta: 'Capturar de la respuesta',
  },

  ateAqui: {
    executarFluxo: 'Ejecutar flujo',
    executarAteAqui: 'Ejecutar hasta aquí',
    porQualFluxo: '¿Con qué flujo?',
    emVariosFluxos: (n: number) => `Elige entre los ${n} flujos de esta solicitud`,
    resumoFluxoInteiro: (antes: number) => `${passosAntes(antes)} · flujo completo`,
    resumoAteAqui: (antes: number) => `${passosAntes(antes)} · se detiene en esta solicitud`,
    dicaFluxoInteiro: (fluxo: string, antes: number) =>
      `Ejecuta «${fluxo}» completo (${passosAntes(antes)}), con lo que está en pantalla`,
    dicaAteAqui: (fluxo: string, antes: number) =>
      `Ejecuta «${fluxo}» hasta aquí (${passosAntes(antes)}), con lo que está en pantalla`,
  },

  mock: {
    naoSalvo: 'sin guardar',
    salvarDica: 'Guardar (Ctrl+S)',
    placeholderNome: 'p. ej.: pedido encontrado',
    caminho: 'Ruta',
    placeholderCaminho: '/pedidos/{{id}}',
    ajudaCaminho: (segmento: ReactNode) => marcar('Solo la ruta, sin host. ', segmento, ' acepta cualquier valor.'),
    statusAtual: 'Actual',
    classesDeStatus: {
      '2xx': '2xx — éxito',
      '3xx': '3xx — redirección',
      '4xx': '4xx — error del cliente',
      '5xx': '5xx — error del servidor',
    },
    atraso: 'Retraso (ms)',
    servir: 'Encendido',
    desligado: 'Apagado',
    headersDaResposta: 'Headers de la respuesta',
    semHeaders: 'No hay headers además de Content-Type.',
    corpo: 'Body',
    placeholderCorpo: '{\n  "campo": "valor"\n}',
    salvarETestar: 'Guardar y abrir solicitud',
    dicaSalvarETestar: 'Enciende el servidor de mocks si hace falta',
    erroAoSalvar: 'No se pudo guardar el mock.',

    tipo: 'Tipo',
    tipos: {
      fixa: 'Respuesta fija',
      codigo: 'Código',
    },
    tipoCodigoDica: 'La función handle arma la respuesta a cada solicitud, sin acceso a la red ni a archivos.',
    codigo: 'Código del mock',
    avisoDeRota: (header: ReactNode) =>
      marcar(
        'Otro mock de esta ruta responde antes, y los navegadores no envían ',
        header,
        ' en EventSource ni en WebSocket. Apaga el otro o cambia la ruta de este.',
      ),
    codigoGrande: 'El código supera los 64 KB.',
    reiniciaEstado: 'Guardar devuelve el estado de los mocks con código al inicial.',
    naoConfiavel: 'Colección creada por un agente. Los mocks con código solo responden después de que confíes en ella.',
    gerarComIA: 'Generar con IA',
    refinarComIA: 'Ajustar con IA',
    dicaGerarComIA: 'Abre la pestaña IA',
    versaoSalva: 'La IA lee la versión guardada. Guarda antes para incluir tus cambios.',
    nomeRepetido: 'Ya existe otro mock con ese nombre en esta colección.',
  },

  manipulador: {
    titulo: 'Referencia del código',
    method: 'el método, en mayúsculas',
    path: 'la ruta, sin la query',
    params: (exemplo: ReactNode) => marcar('los segmentos variables de la ruta del mock, como ', exemplo),
    query: 'la query; un nombre repetido se vuelve lista',
    headers: 'los headers, con el nombre en minúsculas; host entra, cookie no',
    body: 'el cuerpo ya leído: JSON, formulario o null',
    rawBody: 'el cuerpo como texto, hasta 1 MB',
    state:
      'el estado, compartido por los mocks con código de la colección; lo que guardas queda para la próxima solicitud',
    fake: (exemplo: ReactNode) => marcar('las variables dinámicas de Postman, sin el $, como ', exemplo),
    uuid: 'un UUID nuevo',
    log: 'escribe en los logs de la prueba',
    retorno: 'la respuesta: un objeto en body sale como JSON, un texto sale tal cual y delayMs retrasa el envío',
    naoExiste:
      'Existen Math, Date, JSON y RegExp. No existen require, import, fetch, process, pm, las variables de la colección, atob, btoa, URL, URLSearchParams, TextEncoder, TextDecoder, structuredClone, crypto ni queueMicrotask. Para un UUID, usa ctx.uuid(); para copiar un objeto, JSON.parse(JSON.stringify(x)).',
    erros: 'Un error lanzado se vuelve 500; pasar de 1 segundo se vuelve 504.',

    fluxo: {
      titulo: 'Respuestas en stream (SSE) y WebSocket',
      formas: 'Lo que devuelve handle decide la forma de la respuesta:',
      formaObjeto: 'una respuesta HTTP común',
      formaSse:
        'una respuesta 200 text/event-stream que queda abierta; fn(stream) se ejecuta en el acto. Sirve para cualquier método, incluso POST',
      formaWebsocket:
        'acepta el WebSocket; fn(ws) se ejecuta en el acto. Si la solicitud no es un handshake de WebSocket, el cliente recibe 426',
      antesDoAwait:
        "Devuelve ctx.sse(...) o ctx.websocket(...) antes del primer await de handle; si necesitas esperar, espera dentro de fn. Para saber qué quiere el cliente, mira req.headers.upgrade === 'websocket', req.headers.accept (text/event-stream) y req.headers['last-event-id']. El mock de WebSocket usa el método GET.",
      navegadores:
        'Los navegadores no envían el header X-Resqui-Mock en EventSource ni en WebSocket: responde el primer mock encendido de la ruta. Si no es este, apaga el otro o cambia la ruta.',
      stream: 'stream (SSE)',
      streamSend:
        'envía un evento, o solo un texto. En data, lo que no es texto va como JSON, y el texto con saltos de línea sale en varias líneas data:. event e id no aceptan saltos de línea; retry es un entero de 100 a 3600000 (ms). Devuelve false si la conexión ya se cerró',
      streamComment: 'envía una línea de comentario; el servidor ya envía una vacía cada 15 s de silencio',
      streamClose:
        'termina la respuesta. El EventSource del navegador se reconecta solo, con Last-Event-ID; para que pare, responde { status: 204 } a la reconexión',
      streamOnClose:
        'fn() cuando la conexión termina, por cualquier lado, salvo cuando un mock con código de la colección cambia, el estado vuelve al inicial o el mock se reinicia',
      streamCampos:
        "en este orden: el Last-Event-ID de la solicitud (o ''), si está abierta, el identificador, el tipo ('sse') y un objeto libre, para marcar la conexión",
      ws: 'ws (WebSocket)',
      wsSend:
        'envía texto como texto, ArrayBuffer o Uint8Array como binario y un objeto o una lista como JSON, hasta 1 MB. Devuelve false si ya se cerró',
      wsOnMessage: 'fn(mensaje): el texto llega como string, el binario como ArrayBuffer',
      wsClose:
        'cierra la conexión. code: 1000 (el predeterminado), 1001–1003, 1007–1014 o, para tus códigos, 3000–4999; reason: hasta 123 bytes',
      wsOnClose:
        'fn(code, reason). 1000 o 1001: el cliente salió; 1006: la conexión se cayó; 1008: el cliente no leía; 1011: tu código falló. Cuando un mock con código de la colección cambia, el estado vuelve al inicial o el mock se reinicia, el cliente recibe 1012 y onClose no se ejecuta, porque el código que lo registró ya fue reemplazado.',
      wsCampos:
        "en este orden: el subprotocolo aceptado (el de { protocol }, si el cliente lo ofreció; si no, ''), si está abierta, el identificador, el tipo ('websocket') y un objeto libre",
      naoExistem:
        'ws.on, ws.addEventListener, ws.onmessage, ws.onclose, stream.write y stream.sleep no existen; el error dice qué usar en su lugar.',
      temporizadores: 'Temporizadores',
      temporizadoresTexto:
        'setTimeout, setInterval, clearTimeout y clearInterval funcionan como en el navegador, en cualquier handle. Para esperar: await new Promise((r) => setTimeout(r, 300)). El mínimo es de 4 ms en setTimeout y de 10 ms en setInterval, y un intervalo atrasado no acumula disparos.',
      temporizadoresDono:
        'En un handle común, el temporizador vale hasta la respuesta; en ctx.sse o ctx.websocket, hasta que se cierra la conexión. Para algo que cambia después de la respuesta, guarda el plazo en ctx.state y compáralo con Date.now() en la solicitud siguiente (ejemplo 6).',
      broadcast: 'Broadcast',
      connections:
        'las conexiones abiertas (SSE y WebSocket) de todos los mocks con código de la colección, cada una con type, data, send y close. Es una copia: puedes cerrar una en medio del bucle. No las guardes en ctx.state, que solo acepta JSON',
      limites: 'Límites',
      limitesTexto:
        'Cada callback tiene 1 s, cada mensaje hasta 1 MB y cada colección hasta 32 conexiones. Un cliente que no lee se desconecta. Cuando el código cambia o el mock se reinicia, las conexiones se cierran. Cualquier página abierta en el navegador puede conectarse a un mock de WebSocket, como ya puede llamar a los mocks HTTP.',
      exemplos: 'Ejemplos',
      exemplo1: `// 1. Contador SSE: un evento por segundo; se detiene en el décimo y no vuelve a empezar.
function handle(req, ctx) {
  if (req.headers['last-event-id'] === '10') return { status: 204 }; // el EventSource deja de reconectarse
  return ctx.sse((stream) => {
    let n = Number(stream.lastEventId || 0);
    const t = setInterval(() => {
      n++;
      stream.send({ event: 'tick', id: String(n), data: { n } });
      if (n >= 10) { clearInterval(t); stream.close(); }
    }, 1000);
  });
}`,
      exemplo2: `// 2. Progreso, esperando dentro de la respuesta en stream.
function handle(req, ctx) {
  return ctx.sse(async (stream) => {
    for (let p = 0; p <= 100 && stream.open; p += 25) {
      stream.send({ event: 'progreso', data: { p } });
      await new Promise((r) => setTimeout(r, 500));
    }
    stream.close();
  });
}`,
      exemplo3: `// 3. Eco de WebSocket; la misma ruta responde JSON a un GET común.
function handle(req, ctx) {
  if (req.headers.upgrade !== 'websocket') return { body: { info: 'conéctate por WebSocket' } };
  return ctx.websocket((ws) => {
    ws.send('conectado');
    ws.onMessage((msg) => ws.send(msg)); // el texto vuelve como texto, ArrayBuffer como binario
  });
}`,
      exemplo4: `// 4. Chat con salas (ruta del mock: /salas/{{sala}}).
function handle(req, ctx) {
  const sala = req.params.sala;
  const deLaSala = () => ctx.connections().filter((c) => c.type === 'websocket' && c.data.sala === sala);
  return ctx.websocket((ws) => {
    ws.data.sala = sala;
    ws.data.nombre = req.query.nombre || 'anónimo';
    for (const c of deLaSala()) c.send({ tipo: 'entró', nombre: ws.data.nombre });
    ws.onMessage((texto) => {
      if (texto === '/salir') return ws.close(4000, 'hasta luego');
      for (const c of deLaSala()) c.send({ tipo: 'msg', de: ws.data.nombre, texto });
    });
    ws.onClose(() => { for (const c of deLaSala()) c.send({ tipo: 'salió', nombre: ws.data.nombre }); });
  }, { protocol: 'chat.v1' });
}`,
      exemplo5: `// 5. Un POST común que avisa a quien escucha el SSE de otro mock de la colección (GET /notificaciones abre ctx.sse).
function handle(req, ctx) {
  for (const c of ctx.connections()) {
    if (c.type === 'sse') c.send({ event: 'notificacion', data: req.body });
  }
  return { status: 202, body: { ok: true } };
}`,
      exemplo6: `// 6. Procesamiento largo: el estado guarda el plazo; ningún temporizador sobrevive a la respuesta.
// El mismo código en dos mocks: POST /jobs y GET /jobs/{{id}}.
async function handle(req, ctx) {
  if (!ctx.state.jobs) ctx.state.jobs = {};
  if (req.method === 'POST') {
    const id = ctx.uuid();
    ctx.state.jobs[id] = { listoEn: Date.now() + 5000 };
    await new Promise((r) => setTimeout(r, 300)); // latencia simulada
    return { status: 202, body: { id } };
  }
  const job = ctx.state.jobs[req.params.id];
  if (!job) return { status: 404 };
  return { body: { id: req.params.id, status: Date.now() >= job.listoEn ? 'listo' : 'procesando' } };
}`,
    },
  },

  testeDeMock: {
    titulo: 'Probar',
    dica: 'Ejecuta el código una vez, sin afectar el mock en marcha.',
    caminho: 'Ruta',
    query: 'Query',
    queryPlaceholder: 'pagina=2',
    headers: 'Headers, uno por línea',
    headersPlaceholder: 'Accept: application/json',
    corpo: 'Cuerpo',
    corpoGrande: 'El cuerpo supera 1 MB.',
    testar: 'Probar',
    testando: 'Probando…',
    resultado: 'Resultado',
    semCorpo: 'Sin cuerpo.',
    corpoCortado: 'Cuerpo truncado para la pantalla.',
    atraso: (ms: number) => `Retraso de ${ms} ms`,
    duracao: (duracao: string) => `Se ejecutó en ${duracao}`,
    logs: 'Logs',
    estadoDepois: 'Estado después de la prueba',
    estadoIlegivel: 'El mock respondió, pero no se pudo leer el estado',
    erros: {
      syntax: 'Error de sintaxis',
      runtime: 'Error al ejecutar',
      timeout: 'Tiempo agotado',
      'invalid-response': 'Respuesta inválida',
      memory: 'Memoria agotada',
      unavailable: 'El código no se ejecutó',
    },
    erroDesconhecido: 'Error',
    naPosicao: (linha: number, coluna: number) => `línea ${linha}, columna ${coluna}`,
    naLinha: (linha: number) => `línea ${linha}`,
    erroAoTestar: 'No se pudo probar el mock.',

    pedirComo: 'Probar como',
    comos: {
      http: 'HTTP',
      sse: 'SSE',
      websocket: 'WebSocket',
    },
    oQueOClienteManda: 'Mensajes del cliente',
    oQueOClienteMandaDica: (exemplo: ReactNode) =>
      marcar('Uno por línea, cada 500 ms. Para fijar el instante, usa ', exemplo, '.'),
    exemploDeInstante: '@<ms> texto',
    mensagensPlaceholder: 'hola\n@2000 {"tipo":"ping"}',
    fecharNoFim: 'Cerrar la conexión al final',
    simularPor: 'Tiempo simulado',
    segundos: (n: number) => `${n} s`,
    muitasMensagens: (max: number) => `La prueba acepta hasta ${max} mensajes del cliente.`,
    foraDoTempo: (n: number) =>
      n === 1
        ? '1 mensaje pasa del tiempo simulado y queda fuera.'
        : `${n} mensajes pasan del tiempo simulado y quedan fuera.`,
    resumoSse: (n: number, fim: string) => `SSE · ${n === 1 ? '1 evento' : `${n} eventos`} · ${fim}`,
    resumoWebsocket: (n: number, fim: string) => `WebSocket · ${n === 1 ? '1 mensaje' : `${n} mensajes`} · ${fim}`,
    fins: {
      closed: 'el mock cerró',
      idle: 'nada pendiente',
      horizon: 'fin del tiempo simulado',
      limit: 'cortado en el límite de la prueba',
    },
    fimPeloCliente: 'el cliente cerró',
    fimDaSessao: 'la sesión se cerró',
    semRespostaNoTempo: (duracao: string) => `El mock no respondió en ${duracao}. Aumenta el «Tiempo simulado».`,
    semResposta: (fim: string) => `El mock no respondió · ${fim}`,
    tempoSimulado: (duracao: string) => `${duracao} de tiempo simulado`,
    legendaSimulado: 'La prueba no espera el tiempo real. En el código, Date.now() da la hora real.',
    rodouEmProcesso: 'Se ejecutó en un proceso aparte',
  },

  listaDeMocks: {
    comCodigoDica: 'Mock con código',
    novoMock: 'Nuevo mock',
    vazia: 'Todavía no hay mocks. Un mock responde en lugar de la API real.',
    servir: (nome: string) => `Encender ${nome}`,
    pararDeServir: (nome: string) => `Apagar ${nome}`,
    remover: (nome: string) => `Eliminar ${nome}`,
    excluirTitulo: (nome: string) => `¿Eliminar el mock «${nome}»?`,
    excluirDescricao: 'Su conversación con la IA también se eliminará. No se puede deshacer.',
  },

  servidorMock: {
    abraUmaColecao: 'Abre una colección para configurar su servidor de mocks.',
    explicacao: 'Responde con los mocks de esta colección en lugar de la API real.',
    titulo: 'Servidor de mocks',
    desligado: 'No está en marcha. Puede que otro programa esté usando el puerto.',
    porta: 'Puerto',
    rotasServidas: 'Rutas',
    nenhumaRota: 'No hay rutas. Crea o enciende un mock en la barra lateral.',
    ajudaRotas: (header: ReactNode) =>
      marcar('Cuando la ruta tiene más de un mock, el header ', header, ' con el nombre del mock elige cuál responde.'),

    proxyFallback: {
      titulo: 'Proxy fallback',
      dica: 'Cuando ninguna ruta o servicio coincide, reenvía la solicitud al servidor real.',
      url: 'URL base del upstream',
      placeholder: 'https://api.ejemplo.com',
      erroUrl: 'Indica una URL válida que empiece con http:// o https://.',
    },

    inspetor: {
      aba: 'Tráfico',
      titulo: 'Inspector en vivo',
      dica: 'Sigue las solicitudes recibidas por el servidor de mocks en tiempo real.',
      buscar: 'Filtrar método, ruta o estado…',
      todos: 'Todos',
      limpar: 'Limpiar',
      vazio: 'Todavía no hay solicitudes registradas.',
      semResultados: 'Ninguna solicitud coincide con el filtro.',
      criarMock: 'Crear mock',
      abrirRequisicao: 'Abrir como solicitud',
      requisicao: 'Solicitud',
      resposta: 'Respuesta',
      headers: 'Headers',
      corpo: 'Body',
      semCorpo: 'Sin cuerpo.',
      truncado: 'Cuerpo truncado en el inspector (64 KB).',
      resultados: {
        mock: 'Mock',
        code: 'Código',
        service: 'Servicio',
        proxied: 'Proxy',
        not_found: '404',
        error: 'Error',
      },
      erroLimpar: 'No se pudo limpiar el inspector.',
    },

    estadoDosMocks: 'Estado de los mocks con código',
    estadoInicial: 'Estado inicial',
    estadoInicialDica: 'El valor de ctx.state cuando se enciende el servidor de mocks. Un objeto JSON.',
    salvarEstado: 'Guardar',
    estadoSalvo: 'Estado inicial guardado. El estado actual volvió a él.',
    estadoInvalido: (detalhe: string) => `No es un JSON válido: ${detalhe}`,
    estadoInvalidoSemDetalhe: 'No es un JSON válido.',
    estadoNaoObjeto: 'El estado inicial tiene que ser un objeto JSON, entre llaves.',
    estadoGrande: 'El estado inicial supera 1 MB.',
    erroAoSalvarEstado: 'No se pudo guardar el estado inicial.',
    estadoAtual: 'Estado actual',
    estadoAtualDica: 'Lo que guardaron los mocks con código. Se pierde al apagar el servidor de mocks.',
    estadoDesligado: 'Servidor de mocks apagado: vale el estado inicial.',
    estadoNoAr: (tamanho: string) => `${tamanho} guardados.`,
    estadoCortado: 'Aquí aparece solo el comienzo del estado.',
    estadoNaoLido: 'Cargando el estado…',
    isolamento: {
      motorDesconhecido: 'el motor de contenedores',
      motivos: {
        'no-engine': (_motor: string, _detalhe: string) => 'no se encontraron Docker ni Podman en este equipo',
        'engine-down': (motor: string, _detalhe: string) => `${motor} no se está ejecutando`,
        permission: (motor: string, _detalhe: string) => `tu usuario no tiene permiso para usar ${motor}`,
        remote: (motor: string, detalhe: string) =>
          detalhe ? `${motor} apunta a otro equipo (${detalhe})` : `${motor} apunta a otro equipo`,
        os: (_motor: string, _detalhe: string) => 'Docker está en el modo de contenedores Windows',
        arch: (motor: string, detalhe: string) =>
          `${motor} se ejecuta en ${detalhe || '?'}, y Resqui solo acepta amd64 y arm64`,
        artifact: (_motor: string, _detalhe: string) =>
          'este Resqui se compiló sin soporte de contenedores (usa make build)',
        'isolation-check': (motor: string, detalhe: string) =>
          `${motor} no aisló el contenedor como debía${detalhe ? ` (${detalhe})` : ''}`,
        'engine-slow': (motor: string, _detalhe: string) => `${motor} no respondió a tiempo`,
        'engine-error': (motor: string, detalhe: string) =>
          detalhe ? `${motor} rechazó el contenedor (${detalhe})` : `${motor} rechazó el contenedor`,
      },
      motivoDesconhecido: (motor: string) => `no se pudo usar ${motor}`,
    },
    zerar: 'Volver al inicial',
    estadoZerado: 'El estado volvió al inicial.',
    erroNoEstado: 'No se pudo cargar el estado de los mocks.',
    erroAoVoltarAoInicial: 'No se pudo volver al estado inicial.',
    reinicia: 'Guardar el estado inicial, o guardar o eliminar un mock con código, devuelve el estado actual al inicial.',
  },
}
