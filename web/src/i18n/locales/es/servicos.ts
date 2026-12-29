import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'
import type { servicos as base } from '../pt-BR/servicos.ts'

/** Os serviços em contêiner, em espanhol neutro. A forma vem do pt-BR. */
export const servicos: typeof base = {
  lista: {
    titulo: 'Servicios',
    novo: 'Servicio',
    novoDica: 'Crea un servidor tuyo, en cualquier lenguaje, en un contenedor',
    limite: (n: number) => `La colección ya tiene ${n} servicios, el máximo.`,
    dica: (nome: string, prefixo: string, estado: string) => `${nome} en ${prefixo}\n${estado}`,
    mocks: 'Mocks',
    abrir: (nome: string) => `Abrir el servicio ${nome}`,
  },

  estados: {
    stopped: 'Apagado',
    sleeping: 'Dormido',
    'needs-approval': 'Necesita aprobación',
    untrusted: 'Colección no confiable',
    'no-engine': 'Sin Docker',
    'needs-image': 'Falta la imagen',
    pulling: 'Descargando',
    building: 'Construyendo',
    starting: 'Iniciando',
    ready: 'En marcha',
    exited: 'Salió',
    failed: 'Falló',
    limit: 'En el límite',
  },
  estadoDesconhecido: (estado: string) => `Estado ${estado}`,
  esperandoOMock: 'Esperando el servidor de mocks',

  frases: {
    dormindo: 'Arranca con la primera solicitud.',
    precisaAprovar: 'Vino de un archivo importado. Revisa lo que ejecuta antes de encenderlo.',
    naoConfiavel: 'Colección creada por un agente. Los servicios solo se ejecutan después de que confíes en ella.',
    precisaImagem: (imagem: string) => `La imagen ${imagem} no está en este equipo.`,
    baixando: (imagem: string) => `Descargando ${imagem}…`,
    pullAuth: 'Esta imagen pide iniciar sesión en el registro. Descárgala en tu terminal con el comando de abajo.',
    pullLimit:
      'Docker Hub limitó las descargas sin sesión. Inténtalo más tarde o descárgala en la terminal con sesión iniciada.',
    pullNaoExiste: (imagem: string) => `La imagen ${imagem} no existe en el registro (o es privada).`,
    pullFalhou: (detalhe: string) =>
      detalhe ? `No se pudo descargar la imagen: ${detalhe}.` : 'No se pudo descargar la imagen.',
    instalando: (comando: string) => (comando ? `Instalando dependencias (${comando})…` : 'Instalando dependencias…'),
    construindoDockerfile: 'Construyendo el Dockerfile…',
    construcaoFalhou: (passo: string) =>
      passo ? `La construcción falló en ${passo}. Mira la consola.` : 'La construcción falló. Mira la consola.',
    semBuildx: 'Falta BuildKit (buildx) en el Docker de este equipo. Actualiza Docker Desktop.',
    iniciando: (porta: number) => `Esperando que el servidor abra el puerto ${porta}…`,
    noAr: (porta: number, tempo: string) =>
      tempo
        ? `Puerto ${porta} en el contenedor, listo en ${tempo}`
        : `Puerto ${porta} en el contenedor`,
    naoEscuta: (porta: number, segundos: number) =>
      `El servidor no abrió el puerto ${porta} en ${segundos} s. Tiene que escuchar en 0.0.0.0 (y no solo en 127.0.0.1 o ::1), en el puerto de la variable PORT.`,
    saiu: (codigo: number) => `El servidor salió con el código ${codigo}. Mira la consola.`,
    saiuSemCodigo: 'El servidor salió. Mira la consola.',
    memoria: (mib: number) =>
      `El servidor se detuvo. Superó ${mib} MiB de memoria o lo detuvieron desde fuera de Resqui.`,
    motorRecusou: (motor: string, detalhe: string) =>
      detalhe ? `${motor} rechazó el contenedor: ${detalhe}.` : `${motor} rechazó el contenedor.`,
    falhou: (detalhe: string) => (detalhe ? `El servicio falló: ${detalhe}.` : 'El servicio falló. Mira la consola.'),
    limiteMemoria: (usados: number, limite: number) =>
      `Los servicios en marcha ya usan ${usados} de ${limite} MiB. Apaga otro o baja la memoria de este.`,
    limiteServicos: (n: number) => `Ya hay ${n} servicios en marcha, el máximo. Apaga otro para encender este.`,
    avisoRede:
      'Internet también da acceso a los programas de este equipo en 127.0.0.1, como la página de Resqui y los puertos de mock.',
    avisoEmulada: (arquitetura: string) => `Imagen ${arquitetura}: se ejecutará emulada, más lenta.`,
  },

  cabecalho: {
    nome: 'Nombre del servicio',
    placeholderNome: 'mi-servicio',
    naoSalvo: 'sin guardar',
    ligarDica: 'Encender el servicio',
    desligarDica: 'Apagar el servicio',
    reiniciar: 'Reiniciar',
    salvarDica: 'Guarda (Ctrl+S) y, si hace falta, reinicia el servicio en marcha',
    salveAntes: 'Guarda para encender el servicio.',
    endereco: 'Dirección',
    abrirRequisicao: 'Abrir solicitud',
    abrirRequisicaoDica: 'Abre una solicitud nueva con esta dirección',
    ligueOMock: 'Enciende el servidor de mocks para usar el servicio.',
    ligarMock: 'Encender el servidor de mocks',
    apagar: 'Eliminar el servicio',
    apagarTitulo: (nome: string) => `¿Eliminar el servicio «${nome}»?`,
    apagarTexto:
      'También se eliminarán sus archivos, su conversación con la IA y las imágenes que construyó Resqui. No se puede deshacer.',
    revisar: 'Revisar y aprobar',
    erroAoIniciar: 'No se pudo encender el servicio.',
    erroAoParar: 'No se pudo apagar el servicio.',
    erroAoReiniciar: 'No se pudo reiniciar el servicio.',
    ajustarComIA: 'Ajustar con IA',
    ajustarComIADica: 'Abre la pestaña IA para cambiar los archivos de este servicio',
    corrigirComIA: 'Corregir con IA',
    corrigirComIADica: 'Abre la pestaña IA con la consola y el prompt ya completados',
  },

  arquivos: {
    titulo: 'Archivos',
    novo: 'Nuevo archivo',
    nomeDoNovo: 'Ruta del archivo nuevo',
    renomearPara: 'Nueva ruta',
    placeholderCaminho: 'p. ej.: src/rutas.js',
    executavelDica: 'Permiso de ejecución (chmod +x)',
    marcarExecutavel: (caminho: string) => `Marcar ${caminho} como ejecutable`,
    desmarcarExecutavel: (caminho: string) => `Desmarcar ${caminho} como ejecutable`,
    renomear: (caminho: string) => `Cambiar nombre de ${caminho}`,
    apagar: (caminho: string) => `Eliminar ${caminho}`,
    vazia: 'Ningún archivo. Con una imagen lista, son opcionales.',
    escolha: 'Elige un archivo de la lista.',
    total: (usado: string, limite: string) => `${usado} de ${limite}`,
    conteudo: (caminho: string) => `Contenido de ${caminho}`,
    problemas: {
      vazio: 'Escribe la ruta del archivo.',
      absoluto: 'Empieza sin la barra, como src/rutas.js.',
      barraInvertida: 'Usa / para separar las carpetas.',
      segmento: 'La ruta no puede tener carpetas vacías, . ni ..',
      controle: 'La ruta no puede tener caracteres de control.',
      longo: 'La ruta pasa de 256 bytes.',
      repetido: 'Ya existe un archivo con esa ruta.',
    },
    muitos: (n: number) => `El servicio ya tiene ${n} archivos, el máximo.`,
    grande: (caminho: string) => `${caminho} pasa de 1 MB, el máximo por archivo.`,
    totalGrande: 'Los archivos pasan de 8 MB, el máximo por servicio.',
  },

  config: {
    titulo: 'Configuración',
    console: 'Consola',
    modo: 'Origen',
    modos: {
      preset: 'Preajuste',
      image: 'Imagen lista',
      dockerfile: 'Dockerfile propio',
    },
    modosDica: {
      preset: 'Un lenguaje listo para ejecutar. Las dependencias se instalan solas.',
      image: 'Una imagen que ya trae el servidor. Los archivos de aquí son opcionales.',
      dockerfile: 'Resqui vuelve a construir el Dockerfile cuando cambian los archivos.',
    },
    predefinicao: 'Preajuste',
    imagem: 'Imagen',
    imagemDicaPredefinicao: 'Cámbiala para usar otra versión del lenguaje.',
    imagemDicaPronta: 'p. ej.: wiremock/wiremock:3',
    verificar: 'Verificar',
    verificando: 'Verificando…',
    imagemPresente: (plataforma: string) => `Ya está en este equipo (${plataforma}).`,
    imagemAusente: 'No está en este equipo.',
    usarDaImagem: 'Usar el puerto, la carpeta y el comando de la imagen',
    dockerfile: 'Dockerfile',
    comando: 'Comando',
    comandoDica: 'Un argumento por línea. Vacío, usa el del preajuste o el de la imagen.',
    trocarEntrada: 'Reemplazar el entrypoint de la imagen por el primer argumento',
    instalacao: 'Comando de instalación',
    instalacaoDica: (manifestos: string) =>
      manifestos
        ? `Un argumento por línea. Se ejecuta cuando hay ${manifestos} entre los archivos.`
        : 'Este preajuste no instala dependencias. Para eso, usa un Dockerfile.',
    porta: 'Puerto dentro del contenedor',
    portaDica: 'El servidor recibe este puerto en la variable PORT.',
    prefixo: 'Prefijo',
    prefixoDica: 'Las solicitudes que empiezan con él van a este servicio.',
    tirarPrefixo: 'Quitar el prefijo antes de reenviar',
    tirarPrefixoDica: (prefixo: string, tirado: boolean) =>
      tirado
        ? `Ej.: ${prefixo}/hello llega al servidor como /hello.`
        : `Desactivado: ${prefixo}/hello llega al servidor como ${prefixo}/hello.`,
    cors: 'CORS',
    corsModos: {
      resqui: 'Resqui se encarga',
      service: 'Mi servidor se encarga',
    },
    corsDica: (credenciais: ReactNode) =>
      marcar('Si tu frontend usa cookies o ', credenciais, ', elige «Mi servidor se encarga».'),
    pasta: 'Carpeta de trabajo',
    pastaDica: 'Donde llegan los archivos dentro del contenedor.',
    variaveis: 'Variables de entorno',
    variavelNome: 'Nombre',
    variavelValor: 'Valor',
    segredo: 'Secreta',
    segredoDica: 'La exportación no lleva el valor, y no aparece en los logs',
    adicionarVariavel: 'Agregar variable',
    removerVariavel: (nome: string) => `Quitar ${nome || 'la variable'}`,
    variavelDoResqui: 'Nombre reservado por Resqui.',
    variavelInvalida: 'Letras, números y _, sin empezar con número.',
    variavelRepetida: 'Ya existe una variable con ese nombre.',
    semVariaveis: 'Ninguna. PORT y HOME ya vienen definidas.',
    redeConstrucao: 'Internet al construir',
    redeConstrucaoModos: {
      auto: 'Automática',
      internet: 'Siempre',
      none: 'Nunca',
    },
    redeConstrucaoAgora: (internet: boolean, porque: string) =>
      `Ahora ${internet ? 'con' : 'sin'} internet: ${porque}.`,
    avancado: 'Avanzado',
    usuario: 'Usuario',
    usuarioDica: 'Vacío, usa el de la imagen. Acepta uid o uid:gid.',
    memoria: 'Memoria (MiB)',
    cpus: 'CPU',
    prazo: 'Tiempo de espera para iniciar (s)',
    problemas: {
      nome: 'Nombre con 1 a 48 letras minúsculas, números o -, sin empezar con -.',
      porta: 'Puerto de 1 a 65535.',
      prefixo: 'Prefijo que empieza con /, con letras, números, . _ ~ o -, como /api/v1.',
      imagem: 'Escribe la imagen.',
      dockerfile: 'El Dockerfile tiene que estar entre los archivos.',
      memoria: 'Memoria de 128 a 4096 MiB.',
      cpus: 'CPU de 0,25 a 4, en pasos de 0,25.',
      prazo: 'Tiempo de espera de 1 a 300 s.',
      usuario: 'Usuario solo con números, como 1000 o 1000:1000.',
      pasta: 'Carpeta de trabajo con ruta absoluta, distinta de /.',
      variaveis: 'Revisa los nombres de las variables.',
    },
  },

  console: {
    aria: 'Consola del servicio',
    filtrar: 'Filtrar la consola',
    filtrarAria: 'Fuentes de la consola',
    fontes: {
      stdout: 'stdout',
      stderr: 'stderr',
      resqui: 'Resqui',
      request: 'solicitudes',
    },
    fontesDica: {
      stdout: 'La salida estándar del servidor',
      stderr: 'La salida de error del servidor',
      resqui: 'Lo que hizo Resqui: descargar, construir, arrancar, detener',
      request: 'Una línea por solicitud recibida',
    },
    limpar: 'Limpiar la pantalla',
    seguir: 'Seguir el final',
    vazio: 'Nada todavía. La salida del servidor aparece aquí en vivo.',
    nenhumaNoFiltro: 'Ninguna línea con ese filtro.',
    descartadas: (n: number) =>
      n === 1 ? '1 línea antigua se descartó.' : `${n} líneas antiguas se descartaron.`,
    reconectando: 'Reconectando con la consola…',
    desistiu: (porque: string) => `Consola desconectada: ${porque}.`,
    porqueDesistiu: {
      removido: 'el servicio ya no existe',
      recusado: 'Resqui rechazó el acceso',
      indisponivel: 'este Resqui no tiene servicios en contenedor',
    },
    tentarDeNovo: 'Reintentar',
  },

  predefinicoes: {
    titulo: 'Nuevo servicio',
    texto: 'Un servidor tuyo, en cualquier lenguaje, en el mismo puerto del servidor de mocks de esta colección.',
    noComputador: 'ya descargada',
    baixar: (mb: number) => `descargar ≈ ${mb} MB`,
    imagemPronta: 'Imagen lista',
    imagemProntaDica: 'Una imagen que ya trae el servidor, como WireMock o Prism.',
    dockerfile: 'Dockerfile propio',
    dockerfileDica: 'Tú escribes el Dockerfile y Resqui lo construye.',
    escolher: (nome: string) => `Crear un servicio ${nome}`,
    criando: 'Creando el servicio…',
    erroAoLer: 'No se pudieron cargar los preajustes.',
    tentarDeNovo: 'Reintentar',
    exemplo: 'Los lenguajes vienen con un ejemplo: GET /hello y un SSE en GET /events.',
    imagemSeraBaixada: 'La imagen del lenguaje solo se descarga cuando la pidas.',
  },

  semMotor: {
    titulo: 'Los servicios necesitan Docker o Podman',
    agora: (motivo: string) => `Los servicios están detenidos porque ${motivo}.`,
    mocksNaoPrecisam: 'Los demás mocks siguen funcionando.',
    instalarDocker: 'Instalar Docker Desktop',
    instalarPodman: 'Instalar Podman',
    verificarDeNovo: 'Verificar de nuevo',
    verificando: 'Verificando…',
    podeEditar: 'Puedes editar y guardar de todos modos.',
    motorPronto: (motor: string) => `${motor} respondió. Enciende el servicio.`,
  },

  imagem: {
    baixar: (mb: number) => (mb > 0 ? `Descargar la imagen (≈ ${mb} MB)` : 'Descargar la imagen'),
    cancelar: 'Cancelar la descarga',
    jaBaixei: 'Ya la descargué',
    erroAoBaixar: 'No se pudo descargar la imagen.',
    erroAoCancelar: 'No se pudo cancelar la descarga.',
    erroAoVerificar: 'No se pudo revisar la imagen.',
  },

  aprovacao: {
    titulo: 'Revisa antes de encender',
    texto: 'Este servicio vino de un archivo importado. Al encenderlo, esto se ejecuta en este equipo:',
    imagem: 'Imagen',
    imagensDoDockerfile: 'Imágenes del Dockerfile',
    precisaBaixar: 'hay que descargarla',
    baixadaNaConstrucao: 'se descargará al construir',
    noComputador: 'ya descargada',
    comando: 'Comando',
    comandoPadraoPredefinicao: 'el del preajuste',
    comandoPadraoImagem: 'el CMD de la imagen',
    construcao: 'Construcción',
    construcaoDockerfile: (caminho: string) => `a partir de ${caminho}`,
    construcaoInstalacao: (comando: string) => `ejecuta ${comando}`,
    semConstrucao: 'ninguna',
    conferindoPredefinicao: 'comprobando el preajuste…',
    construcaoPossivel: (arquivo: string, comInternet: boolean) =>
      comInternet
        ? `el preajuste puede instalar dependencias con internet (${arquivo} está entre los archivos)`
        : `el preajuste puede instalar dependencias (${arquivo} está entre los archivos)`,
    predefinicaoNaoLida: 'La lista de arriba muestra todo lo que el preajuste puede hacer.',
    redeConstrucao: 'Red al construir',
    porqueDaRede: {
      escolhida: 'elegida en el servicio',
      dockerfile: 'el Dockerfile suele descargar dependencias',
      manifesto: (arquivo: string) => `hay ${arquivo} entre los archivos`,
      nadaAInstalar: 'no hay nada que instalar',
    },
    usuario: 'Usuario',
    semRede: 'sin red',
    internet: 'internet',
    variaveis: 'Variables (solo los nombres)',
    semVariaveis: 'ninguna',
    arquivos: (n: number) => (n === 1 ? '1 archivo' : `${n} archivos`),
    aprovarELigar: 'Aprobar y encender',
    aprovando: 'Aprobando…',
    erro: 'No se pudo aprobar el servicio.',
  },

  referencia: {
    titulo: 'Cómo funciona un servicio',
    oQueE: 'Qué es',
    oQueETexto: (cabecalho: ReactNode) =>
      marcar(
        'Un servidor tuyo, en cualquier lenguaje, que se ejecuta en un contenedor, sin acceso a tus archivos, y responde en el puerto del servidor de mocks de esta colección. Recibe las solicitudes que empiezan con su prefijo y que ningún otro mock responde. Si sirve más de un prefijo, gana el más largo. Para llamar al servicio en una ruta que tiene mock, envía ',
        cabecalho,
        '.',
      ),
    precisa: 'Lo que tu servidor tiene que hacer',
    escutar: (porta: ReactNode, todos: ReactNode, local: ReactNode, ipv6: ReactNode) =>
      marcar(
        'Escuchar en el puerto de la variable ',
        porta,
        ', en ',
        todos,
        '. Un servidor que solo escucha en ',
        local,
        ' o ',
        ipv6,
        ' no es alcanzable.',
      ),
    logs:
      'Escribir los logs en la salida estándar o de error. Aparecen en la Consola, que muestra las últimas 5000 líneas y no guarda nada en disco.',
    gravar: (tmp: ReactNode, app: ReactNode) =>
      marcar(
        'Escribir solo lo que puedas perder. La carpeta del código (',
        app,
        ', o la elegida) y ',
        tmp,
        ' (256 MiB) se recrean cada vez que guardas o reinicias.',
      ),
    resquiFaz: 'Lo que hace Resqui',
    resquiFazTexto: (credenciais: ReactNode, cookie: ReactNode) =>
      marcar(
        'Guardar reinicia el servidor con el código nuevo y corta las conexiones abiertas (un EventSource se reconecta solo). Resqui responde el CORS por ti. Si tu frontend usa cookies o ',
        credenciais,
        ', elige «Mi servidor se encarga» y responde el CORS en tu código. ',
        cookie,
        ' llega al navegador sin cambios.',
      ),
    rede: 'Red',
    redeTexto:
      'El contenedor se ejecuta en la red predeterminada de Docker o Podman, con el puerto publicado solo en 127.0.0.1 en un puerto aleatorio para el proxy de Resqui. Al construir, la opción Automática abre internet cuando hay algo que instalar: con un Dockerfile propio, o cuando hay un package.json, requirements.txt o similar entre los archivos.',
    dockerfile: 'Dockerfile propio',
    dockerfileTexto: (build: ReactNode, run: ReactNode) =>
      marcar(
        'Resqui ejecuta un ',
        build,
        ' común, y Docker descarga las imágenes que faltan. Para una de un registro privado, ejecuta antes docker pull en la terminal. «Internet al construir: Nunca» corta la red solo de los pasos ',
        run,
        '. Las imágenes y un ADD de una URL se descargan igual.',
      ),
    limites: 'Límites',
    limitesTexto:
      'Cada servicio tiene 512 MiB y 1 CPU (ajustables), 256 procesos y 256 conexiones abiertas. Son hasta 4 servicios por colección y 8 en marcha a la vez, usando hasta el 40 % de la memoria de Docker.',
  },

  configuracoes: {
    titulo: 'Servicios de esta colección',
    dica: 'Responden en el mismo puerto, cada uno en su prefijo.',
    vazio: 'Todavía no hay servicios. Crea uno en Mocks, con «+ Servicio».',
    abrir: 'Abrir',
  },

  abas: {
    servico: 'Servicio',
    dica: (prefixo: string) => `Servicio en ${prefixo}`,
  },

  workspace: {
    salvo: 'Servicio guardado.',
    erroAoSalvar: 'No se pudo guardar el servicio.',
    erroAoAbrir: 'No se pudo abrir el servicio.',
    erroAoApagar: 'No se pudo eliminar el servicio.',
    erroAoLer: 'No se pudieron cargar los servicios de la colección.',
    saiu: (nome: string) => `El servicio «${nome}» ya no existe, y se cerró su pestaña.`,
    saiuRascunho: (nome: string) =>
      `El servicio «${nome}» ya no existe. Tus cambios quedaron en un servicio nuevo, sin guardar.`,
    recusa: (motivo: string) => `El servicio no se guardó: ${motivo}`,
    nomeNovo: 'servicio',
  },
}
