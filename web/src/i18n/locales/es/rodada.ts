import type { rodada as base } from '../pt-BR/rodada.ts'

/** La ejecución de colección, en español neutro (tú). La forma viene del pt-BR. */
export const rodada: typeof base = {
  configuracaoInvalida: {
    marqueUma: 'Selecciona al menos una solicitud.',
    iteracoesInteiras: 'El número de iteraciones debe ser un entero a partir de 1.',
    iteracoesAte: (maximo: string) => `El número máximo de iteraciones es ${maximo}.`,
    atrasoEntre: (maximo: string) => `El retraso va de 0 a ${maximo} ms.`,
  },

  eventos: {
    ilegivel: 'No se pudo leer la respuesta del servidor durante la ejecución.',
    semFluxo: 'El servidor no envió el progreso de la ejecución.',
  },

  arquivoDeDados: {
    jsonInvalido: 'El archivo no es un JSON válido.',
    jsonInvalidoPorque: (detalhe: string) => `El archivo no es un JSON válido: ${detalhe}.`,
    raizNaoELista: 'La raíz del JSON debe ser una lista de objetos, uno por iteración.',
    itemNaoEObjeto: (n: number) => `El elemento ${n} de la lista debe ser un objeto.`,
    aspaAberta: 'El archivo tiene una comilla que no se cierra.',
    csvVazio: 'El archivo está vacío: la primera línea debe tener los nombres de las variables.',
    csvSemCabecalho: 'La primera línea debe tener los nombres de las variables.',
  },

  dialogo: {
    titulo: (colecao: string) => `Ejecutar la colección «${colecao}»`,
    tituloDaPasta: (pasta: string) => `Ejecutar la carpeta «${pasta}»`,
    tituloSemNome: 'Ejecutar colección',
    descricao: 'Envía las solicitudes en secuencia, con los scripts y las pruebas de cada una.',
    abaResumo: 'Resumen',
    abaResumoAteAqui: 'Resumen hasta ahora',
    verUltima: 'Ver la última ejecución',
    rodarRequisicoes: (n: number) => (n === 1 ? 'Ejecutar 1 solicitud' : `Ejecutar ${n} solicitudes`),
    configurar: 'Configurar',
    conexaoTerminou: 'La conexión con el servidor terminó antes del final de la ejecución.',
    naoFoiPossivelRodar: 'No se pudieron ejecutar las solicitudes.',
  },

  situacao: {
    concluidaComFalhas: (n: number) =>
      n === 1 ? 'Ejecución terminada con 1 fallo.' : `Ejecución terminada con ${n} fallos.`,
    concluidaSemFalhas: 'Ejecución terminada sin fallos.',
    voceParou: 'Detuviste la ejecución.',
    parouAntesDoFim: 'La ejecución se detuvo antes del final.',
    falhou: 'La ejecución falló.',
  },

  configuracao: {
    oQueRodar: 'Qué ejecutar',
    colecaoInteira: (colecao: string) => `Colección completa · ${colecao}`,
    iteracoes: 'Iteraciones',
    iteracoesDica: 'Repeticiones de toda la lista.',
    iteracoesAlemDasLinhas: 'La última fila del archivo se repite.',
    atraso: 'Retraso (ms)',
    atrasoDica: 'Entre las solicitudes.',
    pararNoErro: 'Detener en el primer error',
    pararNoErroDica: 'Fallo de envío o error en un script.',
    pararNaFalha: 'Detener en el primer fallo',
    pararNaFalhaDica: 'También se detiene si falla una prueba.',
    manterVariaveis: 'Guardar las variables modificadas',
    manterVariaveisDica:
      'Lo que los scripts cambien en el entorno, la colección y las globales queda guardado.',
    guardarRespostas: 'Guardar respuestas',
    guardarRespostasDica: 'Incluye cuerpo y headers en los resultados. Pesa en ejecuciones largas.',
  },

  dados: {
    rotulo: 'Archivo de datos',
    passaDoLimite: (limite: string) => `El archivo supera el límite de ${limite}.`,
    tirar: 'Quitar el archivo de datos',
    lendo: 'Cargando…',
    escolher: 'Elegir CSV o JSON',
    dica: 'Una iteración por fila. Las columnas se convierten en variables y prevalecen sobre el entorno.',
    previa: (linhas: number, variaveis: number) =>
      `${linhas} ${linhas === 1 ? 'fila' : 'filas'}, ${variaveis} ${variaveis === 1 ? 'variable' : 'variables'}`,
    previaParcial: (linhas: number, variaveis: number, mostradas: number) =>
      `${linhas} ${linhas === 1 ? 'fila' : 'filas'}, ${variaveis} ${variaveis === 1 ? 'variable' : 'variables'} · las ${mostradas} primeras:`,
    previaLegenda: 'Vista previa del archivo de datos',
  },

  lista: {
    marcadas: (marcadas: number, total: number) =>
      `${marcadas} de ${total} ${total === 1 ? 'seleccionada' : 'seleccionadas'}`,
    marcarTodas: 'Seleccionar todas',
    desmarcarTodas: 'Desmarcar todas',
    ordemDaColecao: 'Restaurar orden',
    ordemDaColecaoDica: 'Vuelve al orden de la colección',
    vazia: 'No hay solicitudes para ejecutar.',
    subir: (nome: string) => `Subir ${nome}`,
    descer: (nome: string) => `Bajar ${nome}`,
  },

  progresso: {
    rotulo: 'Progreso de la ejecución',
    requisicoes: (feitas: number, esperadas: number) =>
      `${feitas} de ${esperadas} ${esperadas === 1 ? 'solicitud' : 'solicitudes'}`,
    iteracao: (atual: number, total: number) => `iteración ${atual} de ${total}`,
    enviando: 'Enviando',
    testesAprovados: 'Pruebas aprobadas',
    testesReprovados: 'Pruebas fallidas',
  },

  resultados: {
    filtrar: 'Filtrar resultados',
    todas: 'Todas',
    comFalha: 'Con fallo',
    puladasPeloPreScript: (n: number) => (n === 1 ? '1 omitida por script' : `${n} omitidas por script`),
    paginas: 'Páginas de resultados',
    paginaAnterior: 'Página anterior',
    proximaPagina: 'Página siguiente',
    pagina: (atual: number, total: number) => `Página ${atual} de ${total}`,
    nenhumaFalhaAteAqui: 'Sin fallos hasta ahora.',
    esperandoPrimeira: 'Esperando la primera respuesta…',
    nenhumaFalhou: 'Ninguna solicitud falló.',
    nenhumaRodou: 'No se ejecutó ninguna solicitud.',
    iteracao: (n: number) => `Iteración ${n}`,
  },

  linha: {
    pulada: 'omitida',
    testesAprovados: (aprovados: number, total: number) =>
      `${aprovados} de ${total} ${total === 1 ? 'prueba aprobada' : 'pruebas aprobadas'}`,
    erro: 'error',
    iconePulada: 'Omitida',
    iconeComFalha: 'Con fallo',
    iconeSemFalha: 'Sin fallos',
    encerrouIteracao: 'El script terminó la iteración aquí.',
    seguirPara: (destino: string) => `El script indicó continuar con «${destino}».`,
    erroNoPreScript: 'Error en el script de pre-solicitud: ',
    erroNoScriptDeTeste: 'Error en el script de post-respuesta: ',
    nenhumTeste: 'No hay pruebas en esta solicitud.',
    naoEnviada: 'La solicitud no se envió.',
    naoGuardada:
      'Respuesta no guardada. Activa «Guardar respuestas» en Configurar para ver el cuerpo y los headers.',
    testePulado: 'Omitida',
    testeAprovado: 'Aprobada',
    testeReprovado: 'Fallida',
    fasePre: 'pre',
    faseTeste: 'post',
  },

  resumo: {
    origemAssercao: 'Prueba',
    origemScript: 'Script',
    origemRequisicao: 'Solicitud',
    iteracoes: 'Iteraciones',
    scriptsDeTeste: 'Scripts de post-respuesta',
    scriptsDePreRequisicao: 'Scripts de pre-solicitud',
    assercoes: 'Pruebas',
    puladas: (n: number) => (n === 1 ? '1 omitida' : `${n} omitidas`),
    rodarDeNovo: 'Ejecutar de nuevo',
    exportarDica: 'Descarga un JSON con el resumen y cada solicitud',
    exportar: 'Exportar resultado',
    parcial: 'Resumen parcial. Los scripts sin salida no se cuentan.',
    legenda: 'Resumen de la ejecución',
    item: 'Elemento',
    executados: 'ejecutados',
    falharam: 'fallidos',
    duracaoTotal: 'Duración total',
    dadosRecebidos: 'Datos recibidos',
    aproximado: '(aprox.)',
    tempoMedio: 'Tiempo medio de respuesta',
    dispersao: (minimo: string, maximo: string, desvio: string) =>
      `[mín.: ${minimo}, máx.: ${maximo}, d.e.: ${desvio}]`,
    falhas: 'Fallos',
    maisFalhas: (n: number) =>
      n === 1
        ? 'Hay 1 fallo más en el resultado exportado.'
        : `Hay ${n} fallos más en el resultado exportado.`,
    nenhumaFalha: 'Sin fallos.',
    iteracao: (n: number) => `iteración ${n}`,
  },
}
