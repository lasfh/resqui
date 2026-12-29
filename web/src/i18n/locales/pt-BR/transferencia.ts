/**
 * Importação, exportação e geração de código: os diálogos, os avisos de
 * conversão e as frases de reserva de lib/api-portable.ts e lib/api-codegen.ts
 * (a frase do servidor, quando vem, já chega no idioma do pedido).
 */

// Partes que mais de uma frase repete; a frase inteira continua sendo uma
// mensagem só, e cada uma decide onde a parte entra.
const pastas = (n: number) => (n === 1 ? '1 pasta' : `${n} pastas`)
const requisicoes = (n: number) => (n === 1 ? '1 requisição' : `${n} requisições`)
const variaveis = (n: number) => (n === 1 ? '1 variável' : `${n} variáveis`)

export const transferencia = {
  // lib/api-portable.ts — como a tela chama cada tipo de arquivo reconhecido.
  tipos: {
    resqui: 'Coleção do Resqui',
    postmanColecao: 'Coleção do Postman',
    postmanColecaoV1: 'Coleção do Postman (formato v1)',
    postmanAmbiente: 'Ambiente do Postman',
    postmanGlobais: 'Globais do Postman',
    openapi: 'OpenAPI / Swagger',
    curl: 'Comando cURL',
    desconhecido: 'Formato não reconhecido',
  },

  // lib/api-portable.ts — a reserva para quando o servidor não diz por que recusou.
  recusa: {
    formatoV1: 'Formato antigo do Postman (v1). Exporte de novo no Postman, escolhendo Collection v2.1.',
    naoReconhecido:
      'Use uma coleção do Resqui ou do Postman (v2.1), um OpenAPI, um ambiente, globais ou um comando cURL.',
  },

  // lib/api-portable.ts — o assunto de cada família de códigos de aviso.
  assuntos: {
    item: 'Itens da árvore',
    variaveis: 'Variáveis',
    scripts: 'Scripts',
    corpo: 'Corpo',
    autenticacao: 'Autenticação',
    opcoesDeEnvio: 'Opções de envio',
    url: 'URL',
    requisicao: 'Requisição',
    exemplos: 'Exemplos',
    linhasSemNome: 'Linhas sem nome',
    descricoes: 'Descrições',
    avisos: 'Avisos',
    exportacao: 'Exportação',
    fluxos: 'Fluxos',
    servidores: 'Servidores',
    variaveisDeCaminho: 'Variáveis de caminho',
    referencias: 'Referências',
    callbacks: 'Callbacks',
    webhooks: 'Webhooks',
    operacoes: 'Operações',
    servicos: 'Serviços',
    outros: 'Outros avisos',
  },

  // import-warnings.tsx
  avisos: {
    cabecalho: (n: number) => (n === 1 ? '1 aviso para conferir' : `${n} avisos para conferir`),
    copiar: 'Copiar avisos',
  },

  // import-dialog.tsx
  importacao: {
    descricao: 'Coleções do Resqui e do Postman (v2.1), OpenAPI, ambientes e globais do Postman, e cURL.',
    abaArquivos: 'Arquivos',
    textoColado: 'Texto colado',
    solteAqui: 'Solte os arquivos aqui ou',
    escolherArquivos: 'Escolher arquivos',
    rotuloDoTexto: 'Cole um comando cURL ou o conteúdo de um arquivo',
    exemploDeCurl: "curl 'https://api.exemplo.com/v1/pedidos' -H 'accept: application/json'",
    pareceCurl: 'O comando cURL vira uma requisição numa aba nova.',
    atalho: 'Ctrl+Enter para adicionar.',
    reconhecer: 'Adicionar',
    lista: 'Arquivos a importar',
    importarArquivos: (n: number) => (n === 1 ? 'Importar 1 item' : `Importar ${n} itens`),
    reconhecendo: 'Reconhecendo…',
    importando: 'Importando…',
    passaDoLimite: 'O arquivo passa do limite de 64 MB.',
    naoFoiPossivelImportar: 'Não foi possível importar.',
    escolhaOndeEntra: 'Escolha a coleção do ambiente.',
    colecaoCriada: (nome: string, nPastas: number, nRequisicoes: number) =>
      nPastas > 0
        ? `Coleção “${nome}” criada com ${pastas(nPastas)} e ${requisicoes(nRequisicoes)}.`
        : `Coleção “${nome}” criada com ${requisicoes(nRequisicoes)}.`,
    ambienteCriado: (nome: string, colecao: string) => `Ambiente “${nome}” criado em “${colecao}”.`,
    colecaoSemNome: 'coleção',
    rascunhoAberto: 'Aberto numa aba nova. Salve para guardar na coleção.',
    globaisImportadas: (total: number, novas: number, alteradas: number) => {
      const partes: string[] = []
      if (novas) partes.push(novas === 1 ? '1 nova' : `${novas} novas`)
      if (alteradas) partes.push(alteradas === 1 ? '1 alterada' : `${alteradas} alteradas`)
      const detalhe = partes.length ? ` (${partes.join(', ')})` : ''
      return `Globais importadas${detalhe}: ${variaveis(total)} no total.`
    },
    // Na lista, o tipo do arquivo e o nome que ele traz dentro.
    tipoComNome: (tipo: string, nome: string) => `${tipo} · “${nome}”`,
    tirarDaLista: (arquivo: string) => `Remover ${arquivo} da lista`,
    tirarDaListaDica: 'Remover da lista',
    ambienteSemColecao: 'Crie uma coleção antes de importar um ambiente.',
    entraNaColecao: 'Adicionar à coleção',
    escolhaAColecao: 'Escolha a coleção',
    importado: 'Importado',
    naoImportado: 'Não importado',
  },

  // export-dialog.tsx
  exportacao: {
    tituloGlobais: 'Exportar as variáveis globais',
    tituloAmbiente: (nome: string) => `Exportar o ambiente “${nome}”`,
    tituloColecao: (nome: string) => `Exportar a coleção “${nome}”`,
    descricaoColecao: 'Escolha o formato do arquivo.',
    descricaoAmbiente: 'O arquivo sai no formato do Postman, que o Resqui também importa.',
    descricaoGlobais: 'O arquivo sai no formato do Postman, que o Resqui também importa.',
    formatoResqui: 'Leva a coleção inteira. Pode ser importado de volta sem perda.',
    formatoPostman: 'Abre no Postman e no Newman. Parte do conteúdo muda ou fica de fora.',
    oQueMuda: 'O que muda no formato do Postman',
    // O que não tem lugar numa coleção do Postman, e o que acontece com cada coisa.
    perdas: {
      headers: 'Headers herdados',
      headersDestino: 'Copiados para cada requisição. Os desativados ficam de fora.',
      cookies: 'Cookies da requisição',
      cookiesDestino: 'Viram um header Cookie, só com os ativados.',
      opcoes: 'Opções de execução',
      opcoesDestino: 'Vão todas, menos o tempo limite e o HTTP/3.',
      ambientes: 'Ambientes',
      ambientesDestino: 'Ficam de fora. Exporte cada um abaixo.',
      mocks: 'Mocks, serviços e fluxos',
      mocksDestino: 'Ficam de fora.',
      arquivos: 'Arquivos do corpo',
      arquivosDestino: 'O conteúdo não vai. Escolha os arquivos de novo depois de importar.',
    },
    ambientesDaColecao: 'Ambientes desta coleção, um arquivo para cada',
    exportarAmbiente: (nome: string) => `Exportar o ambiente ${nome}`,
    textoClaro:
      'O arquivo leva senhas, tokens e variáveis secretas em texto claro. Confira antes de compartilhar.',
    arquivoSalvo: (nome: string) => `Arquivo “${nome}” salvo.`,
    naoFoiPossivelExportar: 'Não foi possível exportar.',
    salvoComAvisos: 'Arquivo salvo.',
  },

  // codegen-dialog.tsx e lib/api-codegen.ts
  codigo: {
    titulo: (nome: string) => `Código de “${nome}”`,
    descricao:
      'A requisição como seria enviada agora, com credenciais e variáveis preenchidas. Os scripts não são executados.',
    linguagem: 'Linguagem',
    shell: 'Shell',
    gerando: 'Gerando o código',
    montando: 'Gerando o código…',
    naoFoiPossivelGerar: 'Não foi possível gerar o código.',
    naoFoiPossivelListar: 'Não foi possível listar as linguagens.',
    copiar: 'Copiar código',
    shellCmd: 'Prompt do Windows (cmd)',
  },
}
