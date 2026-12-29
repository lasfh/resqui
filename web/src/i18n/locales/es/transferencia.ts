import type { transferencia as base } from '../pt-BR/transferencia.ts'

/** Importación, exportación y generación de código, en español neutro (tú). La forma viene del pt-BR. */

const carpetas = (n: number) => (n === 1 ? '1 carpeta' : `${n} carpetas`)
const solicitudes = (n: number) => (n === 1 ? '1 solicitud' : `${n} solicitudes`)
const variables = (n: number) => (n === 1 ? '1 variable' : `${n} variables`)

export const transferencia: typeof base = {
  tipos: {
    resqui: 'Colección de Resqui',
    postmanColecao: 'Colección de Postman',
    postmanColecaoV1: 'Colección de Postman (formato v1)',
    postmanAmbiente: 'Entorno de Postman',
    postmanGlobais: 'Globales de Postman',
    openapi: 'OpenAPI / Swagger',
    curl: 'Comando cURL',
    desconhecido: 'Formato no reconocido',
  },

  recusa: {
    formatoV1: 'Formato antiguo de Postman (v1). Vuelve a exportar en Postman, eligiendo Collection v2.1.',
    naoReconhecido:
      'Usa una colección de Resqui o de Postman (v2.1), un OpenAPI, un entorno, globales o un comando cURL.',
  },

  assuntos: {
    item: 'Elementos del árbol',
    variaveis: 'Variables',
    scripts: 'Scripts',
    corpo: 'Cuerpo',
    autenticacao: 'Autenticación',
    opcoesDeEnvio: 'Opciones de envío',
    url: 'URL',
    requisicao: 'Solicitud',
    exemplos: 'Ejemplos',
    linhasSemNome: 'Filas sin nombre',
    descricoes: 'Descripciones',
    avisos: 'Advertencias',
    exportacao: 'Exportación',
    fluxos: 'Flujos',
    servidores: 'Servidores',
    variaveisDeCaminho: 'Variables de ruta',
    referencias: 'Referencias',
    callbacks: 'Callbacks',
    webhooks: 'Webhooks',
    operacoes: 'Operaciones',
    servicos: 'Servicios',
    outros: 'Otras advertencias',
  },

  avisos: {
    cabecalho: (n: number) => (n === 1 ? '1 advertencia por revisar' : `${n} advertencias por revisar`),
    copiar: 'Copiar advertencias',
  },

  importacao: {
    descricao: 'Colecciones de Resqui y de Postman (v2.1), OpenAPI, entornos y globales de Postman, y cURL.',
    abaArquivos: 'Archivos',
    textoColado: 'Texto pegado',
    solteAqui: 'Suelta los archivos aquí o',
    escolherArquivos: 'Elegir archivos',
    rotuloDoTexto: 'Pega un comando cURL o el contenido de un archivo',
    exemploDeCurl: "curl 'https://api.ejemplo.com/v1/pedidos' -H 'accept: application/json'",
    pareceCurl: 'El comando cURL se convierte en una solicitud en una pestaña nueva.',
    atalho: 'Ctrl+Enter para agregar.',
    reconhecer: 'Agregar',
    lista: 'Archivos para importar',
    importarArquivos: (n: number) => (n === 1 ? 'Importar 1 elemento' : `Importar ${n} elementos`),
    reconhecendo: 'Reconociendo…',
    importando: 'Importando…',
    passaDoLimite: 'El archivo supera el límite de 64 MB.',
    naoFoiPossivelImportar: 'No se pudo importar.',
    escolhaOndeEntra: 'Elige la colección del entorno.',
    colecaoCriada: (nome: string, nPastas: number, nRequisicoes: number) =>
      nPastas > 0
        ? `Colección «${nome}» creada con ${carpetas(nPastas)} y ${solicitudes(nRequisicoes)}.`
        : `Colección «${nome}» creada con ${solicitudes(nRequisicoes)}.`,
    ambienteCriado: (nome: string, colecao: string) => `Entorno «${nome}» creado en «${colecao}».`,
    colecaoSemNome: 'colección',
    rascunhoAberto: 'Abierto en una pestaña nueva. Guárdalo para conservarlo en la colección.',
    globaisImportadas: (total: number, novas: number, alteradas: number) => {
      const partes: string[] = []
      if (novas) partes.push(novas === 1 ? '1 nueva' : `${novas} nuevas`)
      if (alteradas) partes.push(alteradas === 1 ? '1 modificada' : `${alteradas} modificadas`)
      const detalhe = partes.length ? ` (${partes.join(', ')})` : ''
      return `Globales importadas${detalhe}: ${variables(total)} en total.`
    },
    tipoComNome: (tipo: string, nome: string) => `${tipo} · «${nome}»`,
    tirarDaLista: (arquivo: string) => `Quitar ${arquivo} de la lista`,
    tirarDaListaDica: 'Quitar de la lista',
    ambienteSemColecao: 'Crea una colección antes de importar un entorno.',
    entraNaColecao: 'Agregar a la colección',
    escolhaAColecao: 'Elige la colección',
    importado: 'Importado',
    naoImportado: 'No importado',
  },

  exportacao: {
    tituloGlobais: 'Exportar las variables globales',
    tituloAmbiente: (nome: string) => `Exportar el entorno «${nome}»`,
    tituloColecao: (nome: string) => `Exportar la colección «${nome}»`,
    descricaoColecao: 'Elige el formato del archivo.',
    descricaoAmbiente: 'El archivo sale en el formato de Postman, que Resqui también importa.',
    descricaoGlobais: 'El archivo sale en el formato de Postman, que Resqui también importa.',
    formatoResqui: 'Lleva la colección completa. Se puede volver a importar sin pérdidas.',
    formatoPostman: 'Se abre en Postman y en Newman. Parte del contenido cambia o queda fuera.',
    oQueMuda: 'Qué cambia en el formato de Postman',
    perdas: {
      headers: 'Headers heredados',
      headersDestino: 'Se copian a cada solicitud. Los desactivados quedan fuera.',
      cookies: 'Cookies de la solicitud',
      cookiesDestino: 'Se convierten en un header Cookie, solo con los activados.',
      opcoes: 'Opciones de ejecución',
      opcoesDestino: 'Se incluyen todas, menos el tiempo de espera y HTTP/3.',
      ambientes: 'Entornos',
      ambientesDestino: 'Quedan fuera. Exporta cada uno abajo.',
      mocks: 'Mocks, servicios y flujos',
      mocksDestino: 'Quedan fuera.',
      arquivos: 'Archivos del cuerpo',
      arquivosDestino: 'El contenido no se incluye. Vuelve a elegir los archivos después de importar.',
    },
    ambientesDaColecao: 'Entornos de esta colección, un archivo para cada uno',
    exportarAmbiente: (nome: string) => `Exportar el entorno ${nome}`,
    textoClaro:
      'El archivo lleva contraseñas, tokens y variables secretas en texto plano. Revísalo antes de compartirlo.',
    arquivoSalvo: (nome: string) => `Archivo «${nome}» guardado.`,
    naoFoiPossivelExportar: 'No se pudo exportar.',
    salvoComAvisos: 'Archivo guardado.',
  },

  codigo: {
    titulo: (nome: string) => `Código de «${nome}»`,
    descricao:
      'La solicitud como se enviaría ahora, con credenciales y variables completadas. Los scripts no se ejecutan.',
    linguagem: 'Lenguaje',
    shell: 'Shell',
    gerando: 'Generando el código',
    montando: 'Generando el código…',
    naoFoiPossivelGerar: 'No se pudo generar el código.',
    naoFoiPossivelListar: 'No se pudieron listar los lenguajes.',
    copiar: 'Copiar código',
    shellCmd: 'Símbolo del sistema de Windows (cmd)',
  },
}
