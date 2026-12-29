import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'
import type { ia as base } from '../pt-BR/ia.ts'

const plural = (n: number, um: string, varios: string) => (n === 1 ? `1 ${um}` : `${n} ${varios}`)

/** La integración con los proveedores de IA, en español neutro. La forma viene del pt-BR. */
export const ia: typeof base = {
  aba: {
    explicacao: 'Genera mocks con código y servicios en contenedor a partir de tu prompt.',

    provedor: 'Proveedor',
    provedorDica: 'La elección vale al instante. Cada proveedor guarda su propia clave y su propio modelo.',
    provedorLinhas: {
      nuvem: 'en la nube · clave de API',
      local: 'en este equipo · sin costo por token',
    },
    provedorEstados: {
      configurado: 'configurado',
      faltaChave: 'falta la clave',
      consultando: 'consultando…',
      servidorEncontrado: 'servidor encontrado',
      semModelos: 'servidor sin modelos',
      naoRespondeu: 'servidor no disponible',
      semModeloEscolhido: 'ningún modelo elegido',
    },
    erroAoTrocarProvedor: 'No se pudo cambiar de proveedor.',

    credencial: 'Credencial',
    credencialDica:
      'Vale la primera que haya: clave guardada, ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN o inicio de sesión de ant.',
    carregando: 'Cargando la configuración…',
    fontes: {
      salva: 'Clave guardada.',
      salvaComFinal: (final: string) => `Clave guardada, terminada en ${final}.`,
      variavelChave: (variavel: ReactNode) => marcar('Clave de API de la variable de entorno ', variavel, '.'),
      variavelToken: (variavel: ReactNode) => marcar('Token de la variable de entorno ', variavel, '.'),
      perfil: (perfil: string) => `Inicio de sesión de ant, perfil «${perfil}».`,
      nenhuma: (nome: string) => `No hay ninguna credencial de ${nome}.`,
      naoPrecisa: 'No hace falta ninguna clave.',
    },
    comoConfigurar: (comando: ReactNode) =>
      marcar('Después de iniciar sesión con ', comando, ', haz clic en Actualizar. Si prefieres una clave, créala en la consola de Anthropic.'),
    credencialDicaOpenAI: 'La clave guardada tiene prioridad sobre la variable de entorno OPENAI_API_KEY.',
    comoConfigurarOpenAI:
      'Crea una clave en platform.openai.com y pégala abajo. La suscripción de ChatGPT no incluye la API.',
    credencialDicaGemini: 'Vale la primera que haya: clave guardada, GOOGLE_API_KEY o GEMINI_API_KEY.',
    comoConfigurarGemini: 'Crea una clave en aistudio.google.com y pégala abajo.',

    chave: 'Clave de API',
    chaveDica: 'Se queda en este equipo. Una vez guardada, solo se muestra el final.',
    chavePlaceholder: 'sk-ant-…',
    salvarChave: 'Guardar clave',
    removerChave: 'Quitar clave',
    removerChaveTitulo: '¿Quitar la clave guardada?',
    removerChaveDescricao: 'Sin otra credencial configurada, la IA deja de funcionar.',
    chaveComEspaco: 'La clave no puede tener espacios. Revisa lo que pegaste.',
    erroAoSalvarChave: 'No se pudo guardar la clave.',
    erroAoRemoverChave: 'No se pudo quitar la clave.',
    chavePlaceholderOpenAI: 'sk-…',
    chavePlaceholderGemini: 'AIza…',

    servidor: 'Servidor',
    servidorConsultando: 'Consultando el servidor…',
    servidorEncontrado: (nome: string, endereco: string, n: number) =>
      n === 1
        ? `${nome} encontrado en ${endereco}, con 1 modelo.`
        : `${nome} encontrado en ${endereco}, con ${n} modelos.`,
    servidorSemModelos: (nome: string, endereco: string) =>
      `${nome} respondió en ${endereco}, pero no tiene ningún modelo de chat.`,
    servidorNaoRespondeu: (nome: string, endereco: string) => `${nome} no respondió en ${endereco}.`,
    comoLigarLMStudio: (comando: ReactNode) =>
      marcar('Abre LM Studio y enciende el servidor local, o ejecuta ', comando, '.'),
    comoLigarOllama: (comando: ReactNode) => marcar('Abre Ollama o ejecuta ', comando, ' en la terminal.'),
    comoBaixarLMStudio: (comando: ReactNode) =>
      marcar('Descarga un modelo en LM Studio, o ejecuta ', comando, ', y haz clic en Actualizar.'),
    comoBaixarOllama: (comando: ReactNode) =>
      marcar('Ejecuta ', comando, ' con el nombre de un modelo y haz clic en Actualizar.'),
    endereco: 'Dirección del servidor',
    enderecoDica: (padrao: string) => `Solo acepta direcciones de este equipo. Predeterminada: ${padrao}.`,
    salvarEndereco: 'Guardar dirección',
    restaurarPadrao: 'Restaurar predeterminada',
    erroAoSalvarEndereco: 'No se pudo guardar la dirección.',
    trocarRemoveToken: 'Cambiar la dirección quita el token guardado.',
    tokenRemovidoPeloEndereco: 'Dirección guardada. Se quitó el token.',

    token: 'Token (opcional)',
    tokenDica: 'Solo hace falta si la autenticación está encendida en LM Studio. Se queda en este equipo.',
    tokenSalvo: 'Token guardado.',
    tokenSalvoComFinal: (final: string) => `Token guardado, terminado en ${final}.`,
    salvarToken: 'Guardar token',
    removerToken: 'Quitar token',
    removerTokenTitulo: '¿Quitar el token guardado?',
    removerTokenDescricao: 'Si la autenticación está encendida en LM Studio, empezará a rechazar las generaciones.',
    tokenComEspaco: 'El token no puede tener espacios. Revisa lo que pegaste.',
    erroAoSalvarToken: 'No se pudo guardar el token.',
    erroAoRemoverToken: 'No se pudo quitar el token.',

    modelo: 'Modelo',
    listaViva: 'Los modelos de tu cuenta que sirven para generar mocks.',
    listaDeReserva: 'Lista predeterminada. Usa Listar modelos para ver los de tu cuenta.',
    listaDeReservaMotivo: (motivo: string) =>
      `Lista predeterminada, porque la de tu cuenta no se pudo cargar. ${motivo}`,
    semModeloEscolhido: 'Elige un modelo',
    modeloJanela: (n: string) => `ventana de ${n} tokens`,
    modeloJanelaMaxima: (n: string) => `ventana de hasta ${n} tokens`,
    modeloCarregado: 'cargado',
    esforco: 'Esfuerzo',
    esforcoDica: 'Más esfuerzo suele acertar más, pero tarda y consume más tokens.',
    esforcos: {
      low: 'Bajo',
      medium: 'Medio',
      high: 'Alto',
    },
    esforcoPadraoDoModelo: 'Predeterminado del modelo',
    esforcoDicaLocal: 'Resqui no ajusta el esfuerzo de los modelos locales.',
    erroAoCarregar: 'No se pudo cargar la configuración de la IA.',
    erroAoSalvar: 'No se pudo guardar la configuración de la IA.',

    testar: 'Probar conexión',
    testando: 'Probando…',
    testeDica: 'No consume tokens.',
    erroAoTestar: 'No se pudo probar la conexión.',
    listarModelos: 'Listar modelos',
    atualizarModelos: 'Actualizar lista',
    listandoModelos: 'Listando…',
    erroAoListarModelos: 'No se pudieron listar los modelos.',
    conexaoOk: 'La conexión funciona.',
    conexaoOkLocalSemModelo: 'La conexión funciona. Falta elegir un modelo.',

    endpointDeTeste: (nome: string, variavel: string) =>
      `Las solicitudes van al servidor de prueba de ${variavel}, no a ${nome}.`,

    privacidade: 'Lo que sale de este equipo',
    privacidadeDetalhes: 'Más detalles',
    privacidadeQuando: (nome: string) =>
      `Nada se envía a ${nome} sin un clic tuyo. La colección solo se envía al generar, y la vista previa muestra antes lo que se enviará.`,
    privacidadeOQue:
      'Se envían tu prompt, los nombres, las rutas y las descripciones de la colección, la forma de los cuerpos, las respuestas, el código de los mocks o del servicio y su consola.',
    privacidadeLimpeza:
      'Los valores de variables, las credenciales, las cookies y los scripts nunca se envían. Los datos personales pueden enviarse.',
    privacidadeHistorico:
      'Del historial, solo se envía la última respuesta recibida de cada status (hasta 3), en las solicitudes seleccionadas sin ejemplo guardado: status, Content-Type y cuerpo, recortado y sin secretos. Puedes desactivarlo en Contexto.',
    privacidadeCusto: 'Cada generación consume tokens de tu cuenta de Anthropic.',
    privacidadeChave:
      'La clave no va a las exportaciones ni al historial, y los agentes MCP no pueden leerla ni cambiarla.',
    privacidadeCustoOpenAI:
      'Cada generación consume créditos de la API de OpenAI, que se cobran aparte de la suscripción de ChatGPT.',
    privacidadeRetencaoOpenAI: 'OpenAI puede conservar hasta 30 días lo que recibe para vigilar abusos.',
    privacidadeArmazenamentoOpenAI: 'Resqui le pide a OpenAI que no guarde la respuesta (store: false).',
    privacidadeCustoGemini: 'Cada generación consume cuota o créditos de tu clave en Google AI Studio.',
    privacidadeTreinoGemini: 'En el plan gratuito de la API de Gemini, Google puede usar lo que recibe para mejorar sus modelos.',
    privacidadeQuandoLocal: (nome: string) =>
      `El contexto de la colección va solo a ${nome}, en este equipo, y solo cuando generas. La vista previa muestra antes lo que se enviará.`,
    privacidadeConsultaLocal: (nome: string) =>
      `Abrir esta pestaña consulta ${nome} para listar los modelos, sin enviar datos de la colección.`,
    privacidadeQuandoForaDaMaquina: (nome: string) =>
      `No se pudo confirmar que ${nome} se ejecuta en este equipo. Considera que el contexto de la colección sale de él al generar. La vista previa muestra antes lo que se enviará.`,
    privacidadeCustoLocal: 'Sin costo por token. El modelo usa la memoria y el procesador de este equipo.',
    privacidadeLogLMStudio: 'LM Studio puede guardar lo que recibe en el log de su servidor.',
    privacidadeLMLink: 'Con LM Link encendido, LM Studio puede enviar el contexto a otro equipo.',
    privacidadeToken:
      'El token no va a las exportaciones ni al historial, y los agentes MCP no pueden leerlo ni cambiarlo.',
  },

  geracao: {
    titulo: 'Generar mocks con IA',
    descricao: 'La IA escribe el código de cada mock. Lo revisas y lo pruebas antes de crearlo.',
    gerarComIA: 'Generar mocks con IA',

    pedido: 'Prompt',
    pedidoPlaceholder: 'p. ej.: CRUD en memoria de productos, con 404 para un id desconocido',
    pedidoGrande: 'El prompt supera los 8 KB. Acorta el texto.',

    alvos: 'Destinos',
    alvosDica: 'Cada solicitud seleccionada recibe un mock. Cada mock seleccionado se ajusta.',
    contagemDeAlvos: (n: number, max: number) => `${n} de ${max}`,
    requisicoes: 'Solicitudes',
    mocksARever: 'Mocks con código',
    semRequisicoes: 'Esta colección no tiene solicitudes.',
    semMocksComCodigo: 'No hay mocks con código en esta colección.',
    filtrar: 'Filtrar por nombre o carpeta',
    selecionarTodos: 'Seleccionar todos',
    procurandoRota: (rota: string) => `Buscando la solicitud de ${rota}…`,
    rotaSemRequisicao: (rota: string) =>
      `Ninguna solicitud tiene la ruta ${rota}. Selecciona en Contexto la que debe recibir el mock.`,
    alvosFixos: 'Para cambiar qué generar, los destinos o el contexto, descarta el borrador.',
    alvosSumidos: (n: number) =>
      n === 1 ? '1 destino ya no existe en la colección.' : `${n} destinos ya no existen en la colección.`,
    deOutraColecao: (colecao: string) => `El resultado va a la colección «${colecao}», que no es la abierta.`,

    contexto: 'Contexto',
    incluirExemplos: 'Incluir el cuerpo de los ejemplos de respuesta',
    incluirExemplosDica:
      'Recortado y sin secretos. Si está desactivado, solo se envían el nombre, el status y el Content-Type.',
    incluirUltimasRespostas: 'Sin ejemplo guardado, usar la última respuesta recibida',
    incluirUltimasRespostasDica:
      'Viene del historial, una por status (hasta 3), con el Content-Type. El cuerpo sigue la opción de arriba.',
    incluirCorpos: 'Incluir el cuerpo de las solicitudes',
    incluirCorposDica: 'Sin secretos. Si está desactivado, solo se envían las claves y los tipos.',

    oQueSeraEnviado: 'Lo que se enviará',
    verOBloco: 'Ver el contexto',
    oQueSeraEnviadoDica: (tamanho: string) =>
      `Se envían el contexto (${tamanho}), tu prompt y, en un ajuste, la conversación hasta aquí.`,
    previaVazia: 'Escribe el prompt y selecciona un destino para ver la vista previa.',
    previaSemPedido: 'Escribe el prompt para ver la vista previa.',
    previaCarregando: 'Armando la vista previa…',
    erroNaPrevia: 'No se pudo armar la vista previa.',
    avisos: 'Advertencias',
    avisosContagem: (n: number) => plural(n, 'advertencia', 'advertencias'),
    naoConfiavel:
      'Colección creada por un agente. Lo que se genere solo se ejecuta después de que confíes en ella.',

    modeloEmUso: (modelo: string, esforco: string) => `${modelo} · esfuerzo ${esforco}`,
    semCredencialDe: (nome: string) => `${nome}: sin credencial configurada.`,
    abrirAbaIA: 'Configurar IA',
    semModeloLocal: (nome: string) => `${nome}: ningún modelo elegido.`,
    vaiPara: (nome: string, onde: string) => `Va a: ${nome}, ${onde}`,
    nestaMaquina: 'en este equipo',
    pelaInternet: 'por internet',
    tokensEstimados: (n: string) => `≈ ${n} tokens`,
    janela: (n: string) => `ventana de ${n} tokens`,
    cabeJusto: 'Apenas cabe en el modelo. La respuesta puede llegar truncada.',
    naoCabe:
      'No cabe en el modelo. Selecciona menos destinos, desactiva el cuerpo de los ejemplos o usa un modelo con una ventana mayor.',
    configuracaoMudou: 'La configuración de la IA cambió. Revisa el proveedor y el modelo y envía de nuevo.',

    gerar: 'Generar',
    etapas: {
      sending: 'Enviando el prompt…',
      waiting: 'Esperando al modelo…',
      thinking: 'Pensando…',
      writing: 'Escribiendo…',
    },
    caracteres: (n: string) => (n === '1' ? '1 carácter recibido' : `${n} caracteres recibidos`),
    decorrido: (segundos: number) => `${segundos} s`,
    cancelada: 'Generación cancelada.',
    cortada: 'La conexión con el servidor se cayó antes de que terminara la generación.',
    eventoIlegivel: 'No se pudo leer la respuesta de la generación.',
    semFluxo: 'El servidor respondió en un formato inesperado.',
    falhou: 'La generación falló',
    ajustarPedido: 'Ajustar el prompt',
    esperaLonga: 'Los modelos locales pueden tardar minutos en empezar, sobre todo sin GPU.',
    contextoNaoCabe: 'Selecciona menos destinos o desactiva el cuerpo de los ejemplos.',
    contextoNaoCabeNaConversa:
      'Descarta el borrador y vuelve a empezar con menos destinos o sin el cuerpo de los ejemplos.',
    tirarCorposDosExemplos: 'Quitar los cuerpos de las respuestas',
    voltarAoRascunho: 'Volver al borrador',

    rascunho: 'Borrador',
    rascunhoDica: 'Todavía no se guardó nada. Prueba los mocks y selecciona los que se deben crear.',
    rascunhoPronto: (n: number) =>
      n === 1 ? 'Borrador listo, con 1 mock.' : `Borrador listo, con ${n} mocks.`,
    novo: 'nuevo',
    revisto: 'cambiado',
    substitui: 'reemplaza',
    conflitoNaRota: (nome: string, n: number) =>
      n === 1 ? `La ruta ya tiene el mock «${nome}».` : `La ruta ya tiene ${n} mocks. El reemplazado será «${nome}».`,
    substituir: (nome: string) => `Reemplazar «${nome}»`,
    substituirDica: 'El nombre, la ruta y el interruptor siguen iguales.',
    substituirDesligado: 'Ese mock está apagado y sigue así. Enciéndelo en la lista para que responda.',
    substituirOcupado: 'Otro mock de este borrador ya lo va a reemplazar.',
    criarOutro: 'Crear otro mock',
    criarOutroDica: (nome: string) => `Solo responde con el header X-Resqui-Mock mientras «${nome}» esté encendido.`,
    criarOutroSemLigado: 'Es el que va a responder, porque ningún otro de la ruta está encendido.',
    gravado: 'guardado',
    incluirMock: (nome: string) => `Incluir ${nome}`,
    erroDeSintaxe: 'Error de sintaxis',
    naPosicao: (linha: number, coluna: number) => `línea ${linha}, columna ${coluna}`,
    codigoDe: (nome: string) => `Código de ${nome}`,
    testar: 'Probar',
    ocultarTeste: 'Ocultar la prueba',

    estadoInicial: 'Estado inicial propuesto',
    estadoInvalido: 'El estado propuesto no es un objeto JSON y no se guardará.',
    estadoExistentes: (chaves: string) => `Ya existen y no cambian: ${chaves}.`,
    incluirEstado: (chaves: string) => `Agregar al estado inicial: ${chaves}`,

    notas: 'Notas de la IA',
    consumo: 'Consumo',
    tokens: (entrada: string, saida: string) => `${entrada} tokens de entrada, ${saida} de salida`,
    /** O detalhe da entrada, na dica do mouse: a linha mostra só o total. */
    tokensDoCache: (novos: string, lidos: string, gravados: string) =>
      `Entrada: ${novos} nuevos, ${lidos} leídos de la caché, ${gravados} escritos en la caché`,
    semCustoPorToken: 'sin costo por token',
    modeloEDuracao: (modelo: string, duracao: string) => `${modelo}, en ${duracao}`,

    aplicar: (novos: number, revistos: number) => {
      if (revistos === 0) return `Crear ${plural(novos, 'mock', 'mocks')}`
      if (novos === 0) return `Actualizar ${plural(revistos, 'mock', 'mocks')}`
      return `Crear ${novos} y actualizar ${revistos}`
    },
    nadaMarcado: 'Ningún mock seleccionado',
    gravando: 'Guardando…',
    gravados: (n: number) => (n === 1 ? '1 mock guardado.' : `${n} mocks guardados.`),
    falhasAoGravar: (n: number) => (n === 1 ? 'No se pudo guardar 1 mock.' : `No se pudieron guardar ${n} mocks.`),
    erroAoGravarEstado: 'Los mocks se guardaron, pero el estado inicial no.',

    ajustar: 'Ajustar',
    ajustarPlaceholder: 'p. ej.: devuelve 422 cuando el nombre venga vacío',
    turnos: (n: number) => (n === 1 ? '1 prompt en esta conversación' : `${n} prompts en esta conversación`),
    descartar: 'Descartar',
    fecharTitulo: '¿Cerrar sin crear los mocks?',
    fecharDescricao: 'Se pierden el borrador y la conversación.',
    fecharEDescartar: 'Cerrar y descartar',
    continuarNoRascunho: 'Seguir en el borrador',
  },

  servico: {
    destino: 'Qué generar',
    destinoMocks: 'Mocks con código',
    destinoMocksDica: 'Un mock para cada solicitud seleccionada.',
    destinoServico: 'Servicio en contenedor',
    destinoServicoDica: 'Un servidor en Node.js, Python, Bun, PHP o Go. Necesita Docker o Podman.',
    semGerente: 'Este Resqui no tiene servicios en contenedor.',
    teto: (max: number) => `La colección ya tiene ${max} servicios, el máximo. Elimina uno para crear otro.`,
    descricao: 'La IA escribe los archivos del servidor. Los revisas antes de crear el servicio.',

    linguagem: 'Lenguaje',
    automatica: 'Automático',
    /** Só com Automática escolhida. */
    linguagemDica: 'Usa el lenguaje que indique el prompt. Si no indica ninguno, Node.js o Bun.',
    opcaoDaPredefinicao: (nome: string, mb: number) => `${nome} · imagen de ${mb} MB`,
    lendoPredefinicoes: 'Cargando los lenguajes…',
    revendo: (nome: string, linguagem: string) => `Ajustando ${nome} (${linguagem})`,
    lendoServico: 'Cargando el servicio…',

    alvosDica: 'El servidor implementa las solicitudes seleccionadas.',
    alvosDicaAjuste: 'Opcional. Los archivos actuales ya van incluidos.',
    /** Al ajustar un servicio nuevo, en lugar de `geracao.alvosFixos`: el lenguaje también quedó fijo. */
    alvosFixos: 'Para cambiar qué generar, el lenguaje, los destinos o el contexto, descarta el borrador.',
    alvosAlemDoTeto: (max: number, total: number) =>
      `Selecciona hasta ${max} de las ${total}. De las demás, solo se envía la ruta.`,
    incluirConsole: (n: number) =>
      n === 1 ? 'Incluir la última línea de la consola (1)' : `Incluir las últimas líneas de la consola (${n})`,
    incluirConsoleDica: 'Hasta 200 líneas, sin secretos.',
    pedidoPlaceholder: 'p. ej.: un servidor que simule esta API, con los productos en memoria',
    pedidoCorrigir: 'Corrige el error de la consola.',
    pedidoCorrigirComErro: 'El servicio falló; corrige el error de la consola.',
    rascunhoPronto: (n: number) =>
      n === 1 ? 'Borrador del servicio listo, con 1 archivo.' : `Borrador del servicio listo, con ${n} archivos.`,

    cabecalhoNovo: (linguagem: string, nome: string, prefixo: string) =>
      `${linguagem} · ${nome} · prefijo ${prefixo}`,
    cabecalhoRevisao: (nome: string) => `Cambios en ${nome}`,
    rascunhoDica: 'Todavía no se guardó nada. Puedes editar los archivos después de crear el servicio.',
    rascunhoDicaRevisao: 'Todavía no se guardó nada.',
    arquivos: 'Archivos',
    marcas: {
      novo: 'nuevo',
      alterado: 'cambiado',
      removido: 'eliminado',
      igual: 'igual',
    },
    conteudoDe: (caminho: string) => `Contenido de ${caminho}`,
    verDiferencas: 'Ver diferencias',
    grandeDemais: 'Archivo demasiado grande para comparar. Este es el contenido nuevo.',
    linhasIguais: (n: number) => (n === 1 ? '1 línea igual' : `${n} líneas iguales`),
    resumoDoDiff: (mais: number, menos: number) =>
      `${mais === 1 ? 'entra 1 línea' : `entran ${mais} líneas`}, ${menos === 1 ? 'sale 1' : `salen ${menos}`}`,
    soQuebraFinal: 'Solo cambia el salto de línea al final del archivo.',
    arquivoRemovido: 'Este archivo se eliminará del servicio.',
    semMudanca: 'Ningún archivo cambia. Mira las notas de la IA.',
    semArquivos: 'La IA no devolvió ningún archivo.',
    erroAoLerAtual: 'No se pudo cargar el servicio guardado para comparar.',

    criar: 'Crear servicio',
    atualizar: 'Actualizar servicio',
    gravando: 'Guardando…',
    criado: (nome: string) => `Servicio ${nome} creado.`,
    atualizado: (nome: string) => `Servicio ${nome} actualizado.`,
    gravado: 'guardado',
    erroAoGravar: 'No se pudo guardar el servicio.',
    semPredefinicao: (id: string) => `El lenguaje «${id}» no está disponible. Pide otro y genera de nuevo.`,
    abaSujaTitulo: (nome: string) => `¿Actualizar «${nome}» de todos modos?`,
    abaSujaTexto: 'Se pierden los cambios sin guardar de su pestaña.',
    atualizarMesmoAssim: 'Actualizar de todos modos',

    ligarMock: 'Encender el servidor de mocks',
    baixarImagem: 'Descargar la imagen',
    corrigirComErro: 'Corregir con IA',
    abrirAba: 'Abrir servicio',

    cartao: 'Generar con IA',
    cartaoDica: 'Describe el servidor. La IA escribe los archivos.',

    fecharTitulo: '¿Cerrar sin guardar el servicio?',
  },
  /** La generación como chat, en la pestaña IA del panel de un servicio o de un mock. */
  chat: {
    aba: 'IA',
    abaSoPredefinicao: 'La IA solo edita servicios creados desde un preajuste.',
    abaSalveAntes: 'Guarda el servicio para usar la IA.',

    mensagens: 'Conversación con la IA',
    voce: 'Tú',
    ia: 'IA',
    novaConversa: 'Nueva conversación',
    novaConversaDica: 'La IA olvida los prompts anteriores. El historial queda.',
    separador: 'Nueva conversación',
    limpar: 'Limpiar conversación',
    limparTitulo: '¿Limpiar la conversación?',
    limparTexto: 'El historial se elimina. Lo que ya se aplicó queda como está. No se puede deshacer.',
    limparConfirmar: 'Limpiar',
    lendoHistorico: 'Cargando la conversación…',
    historicoFalhou: 'No se pudo cargar la conversación guardada. Los prompts nuevos se guardan.',
    erroAoGravarHistorico: 'No se pudo guardar la conversación con la IA.',
    erroAoLimpar: 'No se pudo limpiar la conversación.',

    vazioServico: 'Pide un cambio o la corrección de un error. Los archivos actuales van incluidos.',
    vazioServicoNovo: 'Describe el servidor. Revisas los archivos antes de crear el servicio.',
    vazioMock: 'Di qué debe responder el mock. Revisas el código antes de guardar.',
    exemplo: (texto: string) => `p. ej.: ${texto}`,
    exemploMock: 'devuelve 404 cuando el id no exista',
    exemploServico: 'guarda los productos en memoria y devuelve 422 cuando falte el nombre',

    campo: 'Prompt para la IA',
    enviar: 'Enviar',
    enviarDica: 'Enter envía; Mayús+Enter agrega un salto de línea.',
    faltaAlvo: 'Selecciona al menos una solicitud en Contexto.',
    procurandoAlvo: 'Buscando la solicitud de la ruta…',

    contexto: 'Contexto',
    alvos: (n: number) => plural(n, 'destino', 'destinos'),
    semAlvos: 'ningún destino',
    arquivosAtuais: 'archivos actuales',
    esteMock: 'este mock',
    corposDosExemplos: 'cuerpo de los ejemplos',
    ultimasRespostas: 'últimas respuestas',
    corposDasRequisicoes: 'cuerpo de las solicitudes',
    console: 'consola',

    situacoes: {
      aplicada: 'aplicada',
      descartada: 'descartada',
      naoAplicada: 'sin aplicar',
    },
    cancelada: 'Cancelaste este prompt.',
    mudancas: {
      new: 'nuevo',
      changed: 'cambiado',
      removed: 'eliminado',
    },
    oQueMudou: 'Cambios',
    semMudancas: 'Ningún cambio.',
    soResumo: 'Solo se guardó el resumen. Para aplicar, pide de nuevo.',

    criarMock: 'Crear mock',
    atualizarMock: 'Actualizar mock',
    estadoEntra: (chaves: string) => `También agrega al estado inicial: ${chaves}.`,
    recebeOCodigo: (nome: string) => `El mock «${nome}», que ya está en esta ruta, pasa a tener este código.`,
    convertendo: 'Al actualizar, la respuesta fija de este mock deja lugar al código.',

    novoServico: 'Nuevo servicio con IA',
    voltarAosCartoes: 'Volver',
  },
}
