import type { navegacao as base } from '../pt-BR/navegacao.ts'

// Barra lateral, árvore, abas e histórico, com as mesmas chaves do pt-BR.
export const navegacao: typeof base = {
  novaRequisicao: 'Nueva solicitud',

  barraLateral: {
    mocks: 'Mocks',
    nenhumaColecao: 'Ninguna colección',
    acoesDaColecao: 'Acciones de la colección',
    novaColecao: 'Nueva colección',
    executarColecao: 'Ejecutar colección…',
    renomearColecao: 'Cambiar nombre de la colección',
    descricaoDaColecao: 'Descripción de la colección',
    excluirColecao: 'Eliminar colección',
    verDescricaoDaColecao: 'Ver la descripción de la colección',
    conteudoDaColecao: 'Contenido de la colección',
    semColecaoTitulo: 'Todavía no hay colecciones',
    semColecaoDica: 'Crea una colección para organizar tus solicitudes en carpetas.',
    nadaEncontrado: 'Ninguna carpeta o solicitud con ese nombre',
    colecaoVazia: 'Colección vacía',
    colecaoVaziaDica: 'Crea una solicitud o una carpeta para empezar.',
    naoFoiPossivelAbrirPasta: 'No se pudo abrir la carpeta.',
  },

  dialogos: {
    novaPasta: 'Nueva carpeta',
    renomearPasta: 'Cambiar nombre de la carpeta',
    renomearRequisicao: 'Cambiar nombre de la solicitud',
  },

  descricao: {
    titulo: (nome: string) => `Descripción de «${nome}»`,
  },

  exclusao: {
    titulo: (tipo, nome) =>
      tipo === 'colecao'
        ? `¿Eliminar la colección «${nome}»?`
        : tipo === 'pasta'
          ? `¿Eliminar la carpeta «${nome}»?`
          : `¿Eliminar la solicitud «${nome}»?`,
    colecao: 'También se eliminarán sus solicitudes, entornos, flujos, mocks y servicios. No se puede deshacer.',
    pasta: 'También se eliminarán sus subcarpetas y solicitudes. No se puede deshacer.',
    requisicao: 'No se puede deshacer.',
  },

  arvore: {
    descricaoDe: (nome: string) => `Descripción de ${nome}`,
    acoesDe: (nome: string) => `Acciones de ${nome}`,
    novaSubpasta: 'Nueva subcarpeta',
    configurarPasta: 'Configurar carpeta…',
    executarPasta: 'Ejecutar carpeta…',
    gerarCodigo: 'Generar código…',
    gerarMockComIA: 'Generar mock con IA…',
    moverParaCima: 'Subir',
    moverParaBaixo: 'Bajar',
    moverParaRaiz: 'Mover a la raíz',
    soltarNaRaiz: 'Suelta aquí para mover a la raíz',
    pastaVazia: 'carpeta vacía',
  },

  abas: {
    abertas: 'Pestañas abiertas',
    mock: 'Mock',
    dicaDoMock: (metodo: string, caminho: string) => `Mock · ${metodo} ${caminho}`,
    atalhos: 'Alt+←/→ mueve · Alt+Mayús+W cierra todas',
    fechar: (nome: string) => `Cerrar ${nome}`,
    fecharComAtalho: 'Cerrar (Alt+W)',
  },

  historico: {
    descricao: 'Haz clic en una solicitud para abrirla en una pestaña nueva.',
    vazio: 'El historial está vacío.',
    limpar: 'Limpiar historial',
    limparTitulo: '¿Limpiar el historial?',
    limparDescricao: 'Se eliminarán todas las ejecuciones registradas. No se puede deshacer.',
    naoFoiPossivelCarregar: 'No se pudo cargar el historial.',
    naoFoiPossivelLimpar: 'No se pudo limpiar el historial.',
  },
}
