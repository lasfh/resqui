import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'
import type { nucleo as base } from '../pt-BR/nucleo.ts'

// Los textos del núcleo en español, con las mismas claves y firmas que el pt-BR.
export const nucleo: typeof base = {
  cabecalho: {
    buscar: 'Buscar comandos (Cmd/Ctrl+K)',
    ambienteAtivo: 'Entorno activo',
    variaveisEmVigor: 'Variables vigentes',
    respostaAoLado: 'Mostrar la respuesta al lado',
    respostaAbaixo: 'Mostrar la respuesta abajo',
    temaClaro: 'Usar tema claro',
    temaEscuro: 'Usar tema oscuro',
  },

  paleta: {
    titulo: 'Paleta de comandos',
    placeholder: 'Buscar solicitudes, mocks, colecciones, entornos o acciones…',
    vazio: 'No se encontraron resultados.',
    ativa: 'activa',
    ativo: 'activo',
    passos: (n: number) => (n === 1 ? '1 paso' : `${n} pasos`),
    novaRequisicao: 'Nueva solicitud',
    configuracoes: 'Configuración',
    historico: 'Historial',
    variaveis: 'Variables vigentes',
    alternarTema: 'Alternar tema claro/oscuro',
    alternarLayout: 'Alternar diseño del editor',
    grupos: {
      requisicoes: 'Solicitudes',
      mocks: 'Mocks',
      colecoes: 'Colecciones',
      ambientes: 'Entornos',
      fluxos: 'Flujos',
      acoes: 'Acciones',
    },
  },

  fecharAbas: {
    titulo: '¿Cerrar todas las pestañas?',
    naoSalvas: (n: number) =>
      n === 1
        ? 'Una de las pestañas tiene cambios sin guardar, que se perderán.'
        : `${n} pestañas tienen cambios sin guardar, que se perderán.`,
    fecharTudo: 'Cerrar todo',
  },

  boasVindas: {
    titulo: 'Ninguna pestaña abierta',
    texto: 'Abre una solicitud o un mock en la barra lateral.',
    novaRequisicao: 'Nueva solicitud',
    crieUmaColecao: 'Crea una colección para empezar.',
  },

  conexao: {
    semServidor: 'No se pudo conectar con Resqui. Comprueba que esté en ejecución.',
    acessoNegado: 'Sesión ausente o caducada. Introduce el token de acceso o abre Resqui desde la aplicación.',
    falhaNaRequisicao: (status: number) => `Resqui respondió con un error (${status}).`,
    fluxoFechadoAntes: 'La conexión se cerró antes de que empezara la respuesta.',
    falhaNoWebSocket: 'Falló la sesión de WebSocket.',
    conexaoCaiu: 'Se perdió la conexión con Resqui.',
  },

  desbloqueio: {
    titulo: 'Desbloquear Resqui',
    descricao: 'Pega el token de acceso que aparece en el indicador de la barra de menú, en el log o en el archivo de token junto a la base de datos.',
    campo: 'Token de acceso',
    placeholder: 'Pega el token aquí',
    entrar: 'Entrar',
    entrando: 'Entrando…',
    tokenObrigatorio: 'Introduce el token de acceso.',
    tokenInvalido: 'Token de acceso no válido.',
    falhaConexao: 'No se pudo comprobar la sesión. Comprueba que Resqui esté en ejecución.',
    tentarNovamente: 'Intentar de nuevo',
    verificando: 'Comprobando sesión…',
  },

  execucao: {
    informeUrl: 'Indica la URL antes de enviar.',
    naoFoiPossivelExecutar: 'No se pudo enviar la solicitud.',
    passosAntes: (n: number) =>
      n === 1 ? 'Ejecutado hasta aquí, con 1 paso antes.' : `Ejecutado hasta aquí, con ${n} pasos antes.`,
    capturado: (nomes: string) => `Capturado: ${nomes}.`,
    naoFoiPossivelExecutarFluxo: 'No se pudo ejecutar el flujo.',
  },

  workspace: {
    carregarColecoes: 'No se pudieron cargar las colecciones.',
    carregarColecao: 'No se pudo cargar la colección.',
    carregarAmbientes: 'No se pudieron cargar los entornos.',
    restaurarAbas: 'No se pudieron restaurar las pestañas abiertas.',
    salvarVariavel: 'No se pudo guardar la variable.',
    abrirRequisicao: 'No se pudo abrir la solicitud.',
    crieOuSelecioneColecao: 'Primero crea o selecciona una colección.',
    requisicaoSalvaComRessalvas: 'Solicitud guardada con advertencias.',
    requisicaoSalva: 'Solicitud guardada.',
    salvarRequisicao: 'No se pudo guardar la solicitud.',
    criarColecao: 'No se pudo crear la colección.',
    renomearColecao: 'No se pudo cambiar el nombre de la colección.',
    salvarDescricaoColecao: 'No se pudo guardar la descripción de la colección.',
    removerColecao: 'No se pudo eliminar la colección.',
    criarPasta: 'No se pudo crear la carpeta.',
    renomearPasta: 'No se pudo cambiar el nombre de la carpeta.',
    salvarDescricaoPasta: 'No se pudo guardar la descripción de la carpeta.',
    removerPasta: 'No se pudo eliminar la carpeta.',
    renomearRequisicao: 'No se pudo cambiar el nombre de la solicitud.',
    removerRequisicao: 'No se pudo eliminar la solicitud.',
    duplicarRequisicao: 'No se pudo duplicar la solicitud.',
    moverItem: 'No se pudo mover el elemento.',
    colecaoConfiavel: (nome: string) => `«${nome}» ahora es de confianza.`,
    confiarColecao: 'No se pudo confiar en la colección.',
    carregarMocks: 'No se pudieron cargar los mocks.',
    carregarFluxos: 'No se pudieron cargar los flujos.',
    lerServidorMock: 'No se pudo cargar la configuración del servidor de mocks.',
    aplicarServidorMock: 'No se pudo aplicar la configuración del servidor de mocks.',
    ligarServidorMock:
      'No se pudo encender el servidor de mocks. Si el puerto está en uso, cámbialo en Configuración › Mock.',
    mockSalvo: 'Mock guardado.',
    salvarMock: 'No se pudo guardar el mock.',
    informeNomeDoMock: 'Indica el nombre del mock antes de guardar.',
    nomeDoMockRepetido: 'Ya existe un mock con ese nombre en esta colección.',
    informeCaminhoDoMock: 'Indica la ruta del mock antes de guardar.',
    codigoDoMockGrande: 'El código del mock supera el límite de 64 KB.',
    removerMock: 'No se pudo eliminar el mock.',
    alterarMock: 'No se pudo cambiar el mock.',
    recarregarMock: 'No se pudo recargar el mock.',
    mockSaiu: (nome: string) => `El mock «${nome}» ya no existe, y se cerró su pestaña.`,
    mockSaiuRascunho: (nome: string) =>
      `El mock «${nome}» ya no existe. Tus cambios quedaron en un mock nuevo, sin guardar.`,
  },

  nomesPadrao: {
    novaRequisicao: 'Nueva solicitud',
    novoMock: 'Nuevo mock',
    novoFluxo: 'Nuevo flujo',
    doHistorico: 'Del historial',
    testarMock: (nome: string) => `Probar ${nome}`,
  },


  avisos: {
    regiao: 'Notificaciones',
    fechar: 'Cerrar notificación',
  },

  rodape: {
    cliqueParaCopiar: (url: string) => `Copiar ${url}`,
    mockDesligado: 'Servidor de mocks apagado',
    desligarServidorMock: 'Apagar el servidor de mocks',
    ligarServidorMock: 'Encender el servidor de mocks',
    servindo: (n: number) => (n === 1 ? '(1 encendido)' : `(${n} encendidos)`),
    configurarMock: 'Configuración de mocks',
    abrirInspetor: 'Abrir inspector en vivo',
  },

  confianca: {
    avisoCompacto: 'Colección creada por un agente. Los scripts solo se ejecutan después de que confíes en ella.',
    aviso:
      'Colección creada por un agente. Los scripts, los mocks con código, los servicios y las variables globales solo funcionan después de que confíes en ella.',
    confiar: 'Confiar',
    titulo: (nome: string) => `¿Confiar en «${nome}»?`,
    descricao:
      'Los scripts de esta colección, escritos por un agente, se ejecutarán con acceso a tus variables globales. Los mocks con código y los servicios también podrán ejecutarse. Lee el código antes de confiar.',
    confiarNaColecao: 'Confiar en la colección',
  },

  sincronizada: {
    faixa: (arquivo: ReactNode) => marcar('Sincronizada con ', arquivo),
    faixaDetalhe: 'Solo lectura. Los cambios en una solicitud valen solo para el envío.',
    selo: 'solo lectura',
    seloDica: (arquivo: string) => `Sincronizada con ${arquivo}`,
    acaoBloqueada: 'Solo lectura. Modifica el archivo de origen o desvincula la colección.',
    rascunhoNaoSalvavel: 'La colección es de solo lectura. El borrador se puede enviar, pero no guardar.',
    desvincular: 'Desvincular',
    desvincularTitulo: (nome: string) => `¿Desvincular «${nome}» del archivo?`,
    desvincularDescricao: (arquivo: string) =>
      `La colección pasa a ser editable y deja de seguir ${arquivo}. No se puede volver a vincular.`,
    desvincularConfirmar: 'Desvincular la colección',
    desvinculada: (nome: string) => `«${nome}» se desvinculó y ya se puede editar.`,
    erroAoDesvincular: 'No se pudo desvincular la colección.',
    alterada: 'modificada · vale solo en el envío',
    alteradaDica: 'Tus cambios van en el envío, pero no se guardan.',
    restaurar: 'Restaurar desde el archivo',
    restaurarDica: 'Descarta tus cambios y vuelve a lo que está en el archivo.',
    requisicaoSaiu: (nome: string) => `«${nome}» salió del archivo de origen, y se cerró su pestaña.`,
    requisicaoSaiuRascunho: (nome: string) =>
      `«${nome}» salió del archivo de origen. Tus cambios quedaron en un borrador sin guardar.`,
    acompanhou: (nome: string, arquivo: string, m: { added: number; updated: number; removed: number }) => {
      const partes = [
        m.updated > 0 && (m.updated === 1 ? '1 modificada' : `${m.updated} modificadas`),
        m.added > 0 && (m.added === 1 ? '1 nueva' : `${m.added} nuevas`),
        m.removed > 0 && (m.removed === 1 ? '1 eliminada' : `${m.removed} eliminadas`),
      ].filter(Boolean)
      return `«${nome}» se sincronizó con ${arquivo}: ${partes.join(', ')}`
    },
    excluirDescricao: (arquivo: string) =>
      `También se eliminarán sus entornos, flujos, mocks y servicios. El archivo ${arquivo} no se modifica. No se puede deshacer.`,
    semOperacoes: 'El archivo de origen no tiene operaciones.',
    semDescricao: 'Sin descripción en el archivo de origen.',
    semExemplos: 'El archivo de origen no trae ejemplos para esta solicitud.',
    rascunhoSemExemplos: 'Un borrador de colección de solo lectura no guarda ejemplos.',
  },

  descricao: {
    campo: 'Descripción, en Markdown',
    exemplo: 'Parámetros aceptados, convenciones, advertencias. Admite Markdown.',
  },
}
