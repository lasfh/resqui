import type { configuracoes as base } from "../pt-BR/configuracoes.ts";

// O diálogo de configurações e as abas dele, em espanhol neutro, tratando por "tú". A forma vem do pt-BR.
export const configuracoes: typeof base = {
  dialogo: {
    descricao: "Configuración de Resqui y de la colección abierta.",
  },

  abas: {
    execucao: "Ejecución",
    scripts: "Scripts",
    globais: "Globales",
    mock: "Mock",
    ia: "IA",
    mcp: "MCP",
  },

  nenhumaColecao: "No hay ninguna colección seleccionada.",

  colecao: {
    erroAoSalvar: "No se pudo guardar la colección.",
    descricaoPlaceholder:
      "Para qué sirve esta colección, parámetros comunes, advertencias. Acepta Markdown.",
    variaveis: "Variables de la colección",
    variaveisDica:
      "Úsalas como {{nombre}} en la solicitud. El entorno activo sobrescribe estos valores.",
    variaveisVazio:
      "No hay variables. Un valor puede citar otra, como {{host}}/v1.",
    headers: "Headers de la colección",
    headersDica: "Se envían en cada solicitud de la colección.",
    header: "Header",
    headersVazio: "No hay headers predeterminados.",
    auth: "Autenticación predeterminada",
    authDica: "Se aplica a las carpetas y solicitudes que la heredan.",
  },

  ambientes: {
    erroAoCriar: "No se pudo crear el entorno.",
    erroAoRemover: "No se pudo eliminar el entorno.",
    erroAoSalvar: "No se pudo guardar el entorno.",
    introducao: "El entorno activo sobrescribe las variables de la colección.",
    novo: "Nuevo entorno",
    novoPlaceholder: "p. ej.: producción, preproducción",
    vazio:
      "Todavía no hay entornos. Crea uno para cambiar de variables sin editar las solicitudes.",
    variaveisDe: (nome: string) => `Variables de «${nome}»`,
    excluir: "Eliminar entorno",
    excluirTitulo: (nome: string) => `¿Eliminar el entorno «${nome}»?`,
    excluirDescricao: "Se eliminarán sus variables. No se puede deshacer.",
    variaveisVazio: "No hay variables en este entorno.",
  },

  execucao: {
    erroAoSalvar: "No se pudieron guardar las opciones de ejecución.",
    introducao:
      "Valores predeterminados de la colección. Cada solicitud puede cambiarlos en Opciones.",
  },

  scripts: {
    erroAoSalvar: "No se pudieron guardar los scripts de la colección.",
  },

  redeLocal: {
    titulo: "Red local",
    dica: "De forma predeterminada, Resqui y los mocks responden solo en localhost (127.0.0.1).",
    liberar: "Permitir en la red local",
    liberarDica:
      "Al habilitar, expone la API, la interfaz y los mocks en la red.",
    enderecos: "Direcciones disponibles en la red",
    semEnderecos: "No se detectó ninguna dirección de red en este equipo.",
    copiar: "Copiar dirección",
    copiado: "Dirección copiada.",
    erroAoCopiar: "No se pudo copiar la dirección.",
    gerenciado: "No disponible en modo gestionado por la extensión de VS Code.",
    indisponivel:
      "La configuración de red local no está disponible en este proceso.",
    ativado: "Acceso en la red local habilitado.",
    desativado: "Acceso restringido de nuevo a localhost.",
    erroAoCarregar: "No se pudo consultar el estado de la red local.",
    erroAoSalvar: "No se pudo cambiar el acceso en la red local.",
  },

  atualizacoes: {
    titulo: "Actualizaciones",
    dica: "Consulta solo la última release pública.",
    verificarAutomaticamente: "Comprobar automáticamente",
    verificarAutomaticamenteDica:
      "Al activarlo, busca una nueva versión al iniciar y periódicamente.",
    versaoAtual: (v: string) => `Versión actual: v${v}`,
    verificarAgora: "Comprobar ahora",
    verificando: "Comprobando…",
    atualizado: "Estás usando la versión más reciente.",
    novaVersao: (v: string) => `Nueva versión disponible: v${v}`,
    verRelease: "Ver release",
    dispensar: "Descartar aviso",
    gerenciado: "No disponible en modo gestionado por la extensión de VS Code.",
    indisponivel:
      "La comprobación de actualizaciones no está disponible en este proceso.",
    ativado: "Comprobación automática de actualizaciones activada.",
    desativado: "Comprobación automática de actualizaciones desactivada.",
    erroAoCarregar: "No se pudo consultar el estado de las actualizaciones.",
    erroAoSalvar: "No se pudo cambiar la comprobación de actualizaciones.",
    erroAoVerificar: "No se pudieron comprobar actualizaciones ahora.",
  },

  transporte: {
    titulo: "Proxy y certificados (TLS / mTLS)",
    dica: "Configuración global guardada en config.json para todas las colecciones.",
    proxyUrl: "Proxy HTTP/HTTPS/SOCKS5",
    proxyPlaceholder: "http://127.0.0.1:8888",
    noProxy: "Omitir proxy para (no_proxy)",
    noProxyPlaceholder: "localhost,127.0.0.1,.interno",
    extraCa: "CA personalizada (archivo PEM)",
    extraCaPlaceholder: "/ruta/a/ca-interna.pem",
    certificadosCliente: "Certificados de cliente (mTLS)",
    certificadosDica:
      "Elige un par cert/key por host (exacto, *.dominio.com o *).",
    adicionarCert: "Agregar",
    removerCert: "Eliminar certificado",
    host: "Host",
    hostPlaceholder: "*.api.interna o *",
    certFile: "Certificado PEM",
    certPlaceholder: "/ruta/client.pem",
    keyFile: "Clave privada PEM",
    keyPlaceholder: "/ruta/client.key",
    passphrase: "Contraseña de la clave privada",
    passphrasePlaceholder: "Contraseña (opcional, para clave cifrada)",
    salvar: "Guardar",
    salvo: "Configuración de proxy y certificados guardada.",
    erroAoCarregar: "No se pudo leer la configuración de transporte.",
    erroAoSalvar: "No se pudo guardar la configuración de transporte.",
  },

  globais: {
    erroAoSalvar: "No se pudieron guardar las variables globales.",
    erroAoCarregar: "No se pudieron cargar las variables globales.",
    erroAoImportar: "No se pudieron importar las variables globales.",
    erroAoExportar: "No se pudieron exportar las variables globales.",
    carregando: "Cargando las variables globales…",
    titulo: "Variables globales",
    dica: "Se aplican a todas las colecciones. La colección y el entorno tienen prioridad si el nombre se repite.",
    vazio:
      "Todavía no hay variables globales. Úsalas para lo que es tuyo, como un token personal.",
    postmanDicaComSecretas:
      "El archivo exportado lleva los valores secretos en texto plano. Guárdalo como una contraseña.",
    importarDoPostman: "Importar desde Postman",
    exportarParaOPostman: "Exportar a Postman",
    importadas: "Variables globales importadas.",
    totalAgora: (n: number) =>
      n === 1 ? "1 variable ahora." : `${n} variables ahora.`,
    importacaoComAvisos: "La importación dejó advertencias.",
    avisoEMais: (mensagem: string, n: number) => `${mensagem} (y ${n} más)`,
    relato: {
      novas: (n: number) => (n === 1 ? "1 nueva" : `${n} nuevas`),
      preenchidas: (n: number) =>
        n === 1 ? "1 completada" : `${n} completadas`,
      alteradas: (n: number) => (n === 1 ? "1 modificada" : `${n} modificadas`),
      iguais: (n: number) => (n === 1 ? "1 sin cambios" : `${n} sin cambios`),
      removidas: (n: number) => (n === 1 ? "1 quitada" : `${n} quitadas`),
    },
  },

  mcp: {
    servidorTitulo: "Servidor MCP",
    servidorDica:
      "Expone tus colecciones, entornos, ejecuciones y mocks a agentes de IA locales mediante stdio, sin guardar el token en los archivos de configuración.",
    somenteLeitura: "Modo solo lectura (-read-only)",
    somenteLeituraDica:
      "Registra solo herramientas de lectura, evitando que la IA modifique colecciones o ejecute solicitudes.",
    avisoGerenciado:
      "Ejecutándose desde la extensión de VS Code: el comando guardado apunta al Resqui predeterminado; el servidor MCP detecta automáticamente el área de trabajo según el directorio y permite cambiar con list_workspaces y select_workspace.",
    instanciasTitulo: "Instancias y áreas de trabajo activas",
    instanciasDica:
      "El servidor MCP elige automáticamente la ventana de VS Code según el directorio actual o permite cambiar mediante list_workspaces y select_workspace.",
    instanciaVSCode: "VS Code",
    instanciaDesktop: "Escritorio",
    instanciaAtual: "Actual",
    semWorkspace:
      "Instancia principal (sin carpeta de área de trabajo asociada).",
    clientesTitulo: "Aplicaciones de IA en este equipo",
    clientesDica:
      'Agrega o quita solo la entrada "resqui", conservando los demás servidores MCP ya configurados.',
    indisponivel:
      "La configuración automática de MCP no está disponible en este proceso.",
    statusConfigurado: "Configurado",
    statusDetectado: "Detectado",
    statusDesatualizado: "Desactualizado",
    badgeSomenteLeitura: "Solo lectura",
    configurar: "Configurar",
    atualizar: "Actualizar",
    remover: "Quitar",
    removerAria: (nome: string) => `Quitar Resqui de ${nome}`,
    configuradoSucesso: (nome: string) => `Resqui configurado en ${nome}.`,
    removidoSucesso: (nome: string) => `Resqui quitado de ${nome}.`,
    erroAoCarregar: "No se pudieron verificar las aplicaciones de IA.",
    erroAoConfigurar: (nome: string) => `No se pudo configurar ${nome}.`,
    erroAoRemover: (nome: string) => `No se pudo quitar de ${nome}.`,
    erroJsonInvalido:
      "Este archivo no es un JSON válido (por ejemplo, contiene comentarios) y no se modificó. Usa el fragmento manual de abajo.",
    dicaReiniciar:
      "Reinicia la aplicación de IA después de configurar para cargar las herramientas de Resqui.",
    manualTitulo: "Configuración manual (JSON)",
    manualDica:
      "Usa este fragmento en cualquier otro cliente compatible con MCP por stdio.",
    copiarSnippet: "Copiar JSON",
    snippetCopiado: "Configuración JSON copiada.",
    erroAoCopiar: "No se pudo copiar al portapapeles.",
  },
};
