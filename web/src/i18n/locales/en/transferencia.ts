import type { transferencia as base } from '../pt-BR/transferencia.ts'

/** Importação, exportação e geração de código, em inglês americano. A forma vem do pt-BR. */

const pastas = (n: number) => (n === 1 ? '1 folder' : `${n} folders`)
const requisicoes = (n: number) => (n === 1 ? '1 request' : `${n} requests`)
const variaveis = (n: number) => (n === 1 ? '1 variable' : `${n} variables`)

export const transferencia: typeof base = {
  tipos: {
    resqui: 'Resqui collection',
    postmanColecao: 'Postman collection',
    postmanColecaoV1: 'Postman collection (v1 format)',
    postmanAmbiente: 'Postman environment',
    postmanGlobais: 'Postman globals',
    openapi: 'OpenAPI / Swagger',
    curl: 'cURL command',
    desconhecido: 'Unrecognized format',
  },

  recusa: {
    formatoV1: 'Old Postman format (v1). Export it again in Postman, choosing Collection v2.1.',
    naoReconhecido:
      'Use a Resqui or Postman (v2.1) collection, an OpenAPI document, an environment, globals, or a cURL command.',
  },

  assuntos: {
    item: 'Tree items',
    variaveis: 'Variables',
    scripts: 'Scripts',
    corpo: 'Body',
    autenticacao: 'Authentication',
    opcoesDeEnvio: 'Send options',
    url: 'URL',
    requisicao: 'Request',
    exemplos: 'Examples',
    linhasSemNome: 'Unnamed rows',
    descricoes: 'Descriptions',
    avisos: 'Warnings',
    exportacao: 'Export',
    fluxos: 'Flows',
    servidores: 'Servers',
    variaveisDeCaminho: 'Path variables',
    referencias: 'References',
    callbacks: 'Callbacks',
    webhooks: 'Webhooks',
    operacoes: 'Operations',
    servicos: 'Services',
    outros: 'Other warnings',
  },

  avisos: {
    cabecalho: (n: number) => (n === 1 ? '1 warning to review' : `${n} warnings to review`),
    copiar: 'Copy warnings',
  },

  importacao: {
    descricao: 'Resqui and Postman (v2.1) collections, OpenAPI, Postman environments and globals, and cURL.',
    abaArquivos: 'Files',
    textoColado: 'Pasted text',
    solteAqui: 'Drop the files here or',
    escolherArquivos: 'Choose files',
    rotuloDoTexto: 'Paste a cURL command or the contents of a file',
    exemploDeCurl: "curl 'https://api.example.com/v1/orders' -H 'accept: application/json'",
    pareceCurl: 'The cURL command becomes a request in a new tab.',
    atalho: 'Ctrl+Enter to add.',
    reconhecer: 'Add',
    lista: 'Files to import',
    importarArquivos: (n: number) => (n === 1 ? 'Import 1 item' : `Import ${n} items`),
    reconhecendo: 'Detecting…',
    importando: 'Importing…',
    passaDoLimite: 'The file exceeds the 64 MB limit.',
    naoFoiPossivelImportar: 'Could not import.',
    escolhaOndeEntra: 'Choose the collection for the environment.',
    colecaoCriada: (nome: string, nPastas: number, nRequisicoes: number) =>
      nPastas > 0
        ? `Collection “${nome}” created with ${pastas(nPastas)} and ${requisicoes(nRequisicoes)}.`
        : `Collection “${nome}” created with ${requisicoes(nRequisicoes)}.`,
    ambienteCriado: (nome: string, colecao: string) => `Environment “${nome}” created in “${colecao}”.`,
    colecaoSemNome: 'collection',
    rascunhoAberto: 'Opened in a new tab. Save it to keep it in the collection.',
    globaisImportadas: (total: number, novas: number, alteradas: number) => {
      const partes: string[] = []
      if (novas) partes.push(`${novas} new`)
      if (alteradas) partes.push(`${alteradas} changed`)
      const detalhe = partes.length ? ` (${partes.join(', ')})` : ''
      return `Globals imported${detalhe}: ${variaveis(total)} in total.`
    },
    tipoComNome: (tipo: string, nome: string) => `${tipo} · “${nome}”`,
    tirarDaLista: (arquivo: string) => `Remove ${arquivo} from the list`,
    tirarDaListaDica: 'Remove from the list',
    ambienteSemColecao: 'Create a collection before importing an environment.',
    entraNaColecao: 'Add to collection',
    escolhaAColecao: 'Choose the collection',
    importado: 'Imported',
    naoImportado: 'Not imported',
  },

  exportacao: {
    tituloGlobais: 'Export the global variables',
    tituloAmbiente: (nome: string) => `Export the environment “${nome}”`,
    tituloColecao: (nome: string) => `Export the collection “${nome}”`,
    descricaoColecao: 'Choose the file format.',
    descricaoAmbiente: 'The file uses the Postman format, which Resqui also imports.',
    descricaoGlobais: 'The file uses the Postman format, which Resqui also imports.',
    formatoResqui: 'Includes the whole collection. Can be imported back without loss.',
    formatoPostman: 'Opens in Postman and Newman. Some content changes or is left out.',
    oQueMuda: 'What changes in the Postman format',
    perdas: {
      headers: 'Inherited headers',
      headersDestino: 'Copied to each request. Disabled ones are left out.',
      cookies: 'Request cookies',
      cookiesDestino: 'Become a Cookie header, with only the enabled ones.',
      opcoes: 'Run options',
      opcoesDestino: 'All are included except the timeout and HTTP/3.',
      ambientes: 'Environments',
      ambientesDestino: 'Left out. Export each one below.',
      mocks: 'Mocks, services, and flows',
      mocksDestino: 'Left out.',
      arquivos: 'Body files',
      arquivosDestino: 'Their content is not included. Choose the files again after importing.',
    },
    ambientesDaColecao: "This collection's environments, one file each",
    exportarAmbiente: (nome: string) => `Export the environment ${nome}`,
    textoClaro:
      'The file carries passwords, tokens, and secret variables in plain text. Review it before sharing.',
    arquivoSalvo: (nome: string) => `File “${nome}” saved.`,
    naoFoiPossivelExportar: 'Could not export.',
    salvoComAvisos: 'File saved.',
  },

  codigo: {
    titulo: (nome: string) => `Code for “${nome}”`,
    descricao:
      'The request as it would be sent now, with credentials and variables filled in. Scripts are not run.',
    linguagem: 'Language',
    shell: 'Shell',
    gerando: 'Generating the code',
    montando: 'Generating the code…',
    naoFoiPossivelGerar: 'Could not generate the code.',
    naoFoiPossivelListar: 'Could not list the languages.',
    copiar: 'Copy code',
    shellCmd: 'Windows Command Prompt (cmd)',
  },
}
