import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'

/**
 * Os textos da resposta: o painel e a linha do status, o corpo, os headers e
 * os cookies, os eventos de um fluxo SSE, as mensagens de um WebSocket, as
 * fases do tempo, os testes e o console dos scripts, os exemplos e o jar de
 * cookies da coleção.
 */
export const resposta = {
  // O painel de uma aba, antes de haver resposta e nas ações sobre ela.
  painel: {
    enviando: 'Enviando requisição…',
    vazio: 'Envie a requisição para ver a resposta aqui.',
    salvarComoExemplo: 'Salvar como exemplo',
    cookieVaiNaProxima: (nome: string) => `Cookie ${nome} adicionado à requisição.`,
    // `menu` é o item do menu da pasta, como a barra lateral o escreve.
    erroNoScriptDaPasta: (nome: string, menu: string) =>
      `O erro está na pasta “${nome}”. Abra “${menu}” no menu dela, em Scripts.`,
    erroNoScriptDaColecao: (nome: string) => `O erro está na coleção “${nome}”. Abra Configurações, em Scripts.`,
  },

  // A linha do status, acima das abas. Rótulos minúsculos: vêm ao lado do valor.
  status: {
    falha: 'Falha na requisição',
    naoEnviada: 'Não enviada',
    naoEnviadaDica: 'O script de pré-requisição impediu o envio. Veja a aba Testes.',
    aoVivo: 'ao vivo',
    tempo: 'tempo',
    tamanho: 'tamanho',
    fechado: (codigo: number) => `fechado ${codigo}`,
    semMotivo: 'sem motivo informado',
  },

  // Os gatilhos das abas que não estão em comum (Headers e Cookies não se traduzem).
  abas: {
    mensagens: 'Mensagens',
    eventos: 'Eventos',
    corpo: 'Body',
    enviado: 'Enviado',
  },

  // O painel da conexão, aberto pelo botão do protocolo.
  conexao: {
    resumo: 'conexão',
    detalhes: 'Detalhes da conexão',
    rede: 'Rede',
    protocolo: 'Protocolo',
    enderecoLocal: 'Endereço local',
    enderecoRemoto: 'Endereço remoto',
    reaproveitada: 'Conexão reaproveitada de uma execução anterior.',
    cifra: 'Cifra',
    certificado: 'Certificado',
    dono: 'Dono',
    emissor: 'Emissor',
    validoAte: 'Válido até',
    textoClaro: 'Sem TLS, o que foi enviado pode ser lido no caminho.',
  },

  corpo: {
    imagem: 'Resposta em imagem',
    binaria: 'O corpo é binário e não pode ser mostrado aqui.',
    soOComecoGuardado: 'Só o começo foi guardado.',
    vazio: 'Resposta sem corpo.',
    convertidoDe: (charset: string) => `convertido de ${charset}`,
    cortada: 'corpo cortado',
    cortadaDica: 'O corpo passou do limite. Aqui está só o começo.',
    semRealce: 'sem realce (corpo grande)',
    codigo: 'Código',
    previa: 'Prévia',
    formatado: 'Formatado',
    original: 'Original',
    // O nome do grupo “Formatado | Original” (ou “Código | Prévia”) para o leitor de tela.
    modo: 'Modo de exibição',
    previaDaResposta: 'Prévia da resposta',
    buscar: 'Buscar',
    buscarPlaceholder: 'Buscar no corpo da resposta (Enter / Shift+Enter)…',
    diferenciarMaiusculas: 'Diferenciar maiúsculas e minúsculas',
    soLinhas: 'Só linhas com ocorrência',
    semOcorrencias: 'Nenhuma linha contém o termo buscado.',
    anterior: 'Ocorrência anterior',
    proximo: 'Próxima ocorrência',
    fechar: 'Fechar',
    jsonPathPlaceholder: 'Expressão JSONPath',
    jsonPathItens: (n: number) => (n === 1 ? '1 item' : `${n} itens`),
    siglaMaiusculas: 'Aa',
    jsonPathErros: {
      inicio: () => 'A expressão deve começar com $.',
      propriedade: (d: string) => `Propriedade esperada na posição ${d}.`,
      colchete: () => 'Colchete não fechado.',
      filtro: (d: string) => `Filtro inválido: ${d}.`,
      intervalo: (d: string) => `Intervalo inválido: [${d}].`,
      indice: (d: string) => `Índice inválido: [${d}].`,
      caractere: (d: string) => `Caractere inesperado “${d}”.`,
    },
  },

  diff: {
    comparar: 'Comparar',
    titulo: 'Comparar resposta',
    descricao: 'Compare a resposta atual com um exemplo salvo ou uma execução anterior do histórico.',
    selecionarBase: 'Escolha a base de comparação',
    exemplo: 'Exemplo',
    carregando: 'Carregando histórico…',
    semBases: 'Nenhum exemplo salvo ou execução anterior disponível para comparar.',
    identicas: 'As respostas são idênticas.',
    status: 'Status',
    igual: 'igual',
    headersAlterados: 'Headers alterados',
    grandeDemais: 'O corpo é grande demais para gerar o diff linha a linha.',
    linhasIguais: (n: number) => (n === 1 ? '1 linha igual' : `${n} linhas iguais`),
  },

  headers: {
    vazio: 'Sem headers.',
    enviados: 'Headers enviados',
    corpoEnviado: 'Corpo enviado',
    trailers: 'Trailers',
  },

  // Os Set-Cookie da resposta e os atributos de um cookie (os nomes de
  // atributo do protocolo — secure, httpOnly, sameSite, max-age — não mudam).
  cookies: {
    nenhum: 'A resposta não trouxe cookies.',
    usar: 'Usar',
    usarDica: 'Adicionar este cookie à requisição',
    dominio: (dominio: string) => `domínio ${dominio}`,
    caminho: (caminho: string) => `caminho ${caminho}`,
    expira: (data: string) => `expira ${data}`,
    apagarAgora: 'remove o cookie',
    deSessao: 'de sessão',
  },

  // O jar de cookies da coleção, na seção Cookies da requisição.
  jar: {
    guardados: 'Guardados na coleção',
    // "Opções → Guardar cookies" é a aba e o interruptor do editor da requisição.
    explicacaoLigado: 'Enviados quando domínio e caminho combinam. No mesmo nome, vale o escrito acima.',
    explicacaoDesligado: 'Não são enviados nesta requisição. Para usá-los, ligue “Guardar cookies” em Opções.',
    vazio: 'Nenhum cookie guardado ainda.',
    remover: (nome: string) => `Remover ${nome}`,
    erroAoRemover: 'Não foi possível remover o cookie.',
    erroAoLimpar: 'Não foi possível limpar os cookies.',
  },

  // Os eventos de uma resposta em fluxo (SSE).
  eventos: {
    esperando: 'Conectado. Esperando o primeiro evento…',
    nenhum: 'O fluxo terminou sem nenhum evento.',
    // Os números chegam escritos por formatarNumero, aqui e em `mensagens`.
    escondidos: (guardados: string, total: string) => `Mostrando ${guardados} de ${total} eventos.`,
    semConteudo: 'sem conteúdo',
  },

  // A conversa de uma sessão de WebSocket.
  mensagens: {
    escondidas: (guardadas: string, total: string) => `Mostrando ${guardadas} de ${total} mensagens.`,
    conectado: 'Conectado. Nenhuma mensagem ainda.',
    nenhuma: 'A sessão terminou sem nenhuma mensagem.',
    escrever: 'Mensagem (Enter envia, Shift+Enter quebra a linha)',
    encerrada: 'Sessão encerrada',
    enviada: 'enviada',
    recebida: 'recebida',
    binaria: 'binário · base64',
    finalizarEnvio: 'Finalizar envio',
    envioFinalizado: 'Envio finalizado',
  },

  // Comum ao fluxo e à sessão.
  acompanharOFim: 'Acompanhar o fim',

  // A cascata do tempo de uma resposta.
  tempo: {
    titulo: 'Tempo',
    fasesAria: 'Fases do tempo da resposta',
    verFases: 'Ver as fases do tempo',
    naoHouve: 'não houve',
    reaproveitada: 'A conexão já estava aberta, por isso não há DNS, conexão nem TLS.',
    tlsNaConexao: 'No HTTP/3, a conexão já inclui o TLS.',
    sobreOutros: 'Envio do corpo, redirecionamentos e o trabalho do próprio Resqui.',
    // Por `FaseId` (lib/timings.ts).
    fases: {
      dns: 'DNS',
      connect: 'Conexão',
      tls: 'TLS',
      firstByte: 'Primeiro byte',
      download: 'Download',
      outros: 'Outros',
    },
  },

  // As fases dos scripts, com os nomes que o Postman usa hoje.
  fases: {
    prerequest: 'Pré-requisição',
    test: 'Pós-resposta',
    contract: 'Contrato OpenAPI',
  },
  // A mesma fase no meio de uma linha do console copiado.
  fasesNoTexto: {
    prerequest: 'pré-requisição',
    test: 'pós-resposta',
    contract: 'contrato',
  },

  // Os escopos de variável, na lista das alteradas pelos scripts.
  escopos: {
    globals: 'Globais',
    collection: 'Coleção',
    environment: 'Ambiente',
    local: 'Local',
  },

  // Os resultados dos testes e dos erros de script.
  testes: {
    filtros: {
      todos: 'Todos',
      aprovados: 'Aprovados',
      reprovados: 'Reprovados',
    },
    nenhum: (codigo: ReactNode) => marcar('Nenhum teste. Escreva ', codigo, ' no script de pós-resposta.'),
    envioPulado: (codigo: ReactNode) => marcar('O script de pré-requisição cancelou o envio com ', codigo, '.'),
    avisos: (n: number) => (n === 1 ? 'Aviso dos scripts' : `${n} avisos dos scripts`),
    scriptsEm: (duracao: ReactNode) => marcar('scripts em ', duracao),
    filtrarAria: 'Filtrar testes',
    nenhumReprovado: 'Nenhum teste reprovado.',
    nenhumAprovado: 'Nenhum teste aprovado.',
    daFase: (fase: string) => `Testes da fase ${fase}`,
    variaveisAlteradas: 'Variáveis alteradas',
    variaveisAlteradasAria: 'Variáveis alteradas pelos scripts',
    apagadaPeloScript: 'Removida pelo script',
    definidaPeloScript: 'Definida pelo script',
    apagada: '(removida)',
    // A situação de um teste, lida pelo leitor de tela antes do nome.
    situacao: {
      aprovado: 'aprovado',
      reprovado: 'reprovado',
      pulado: 'pulado',
    },
    // "3 de 4 aprovados": os pulados ficam fora da conta e aparecem à parte.
    resumo: (aprovados: number, avaliados: number) =>
      `${aprovados} de ${avaliados} ${avaliados === 1 ? 'aprovado' : 'aprovados'}`,
    resumoComPulados: (aprovados: number, avaliados: number, pulados: number) =>
      `${aprovados} de ${avaliados} ${avaliados === 1 ? 'aprovado' : 'aprovados'} · ${pulados} ${pulados === 1 ? 'pulado' : 'pulados'}`,
    // O que o leitor de tela lê no gatilho da aba.
    resumoDaAba: (aprovados: number, avaliados: number, quebrou: boolean) =>
      `(${aprovados} de ${avaliados} ${avaliados === 1 ? 'aprovado' : 'aprovados'}${quebrou ? ', com erro de script' : ''})`,
    erroDeScriptNaAba: '(erro de script)',
    erroNoScript: {
      prerequest: 'Erro no script de pré-requisição',
      test: 'Erro no script de pós-resposta',
      contract: 'Erro na validação de contrato',
    },
    linha: (linha: number) => `linha ${linha}`,
    linhaEColuna: (linha: number, coluna: number) => `linha ${linha}, coluna ${coluna}`,
    verScript: 'Ver o script',
    preScriptQuebrado: 'Por isso a requisição não foi enviada.',
    // A marca no editor quando o servidor não mandou mensagem.
    scriptParouAqui: 'O script parou aqui.',
  },

  // O console dos scripts.
  console: {
    vazio: (codigo: ReactNode) => marcar('Nada no console. Use ', codigo, ' num script para escrever aqui.'),
    filtrarAria: 'Filtrar por nível',
    todos: 'Todos',
    nenhumaLinha: 'Nenhuma linha nos níveis escolhidos.',
    aria: 'Console dos scripts',
    // Também escritos por formatarNumero: um laço chega a milhares de linhas.
    mostrarMais: (mais: string, restantes: string) => `Mostrar mais ${mais} de ${restantes}`,
    escritaNoScript: {
      prerequest: 'Escrita no script de pré-requisição',
      test: 'Escrita no script de pós-resposta',
      contract: 'Validação de contrato',
    },
    faseCurta: {
      prerequest: 'pré',
      test: 'pós',
      contract: 'ctr',
    },
  },

  // A lista de exemplos da requisição e o exemplo aberto.
  exemplos: {
    salveAntes: 'Salve a requisição para guardar exemplos.',
    nenhum: 'Nenhum exemplo ainda. Envie a requisição e use “Salvar como exemplo” na resposta.',
    erroAoRenomear: 'Não foi possível renomear o exemplo.',
    erroAoApagar: 'Não foi possível excluir o exemplo.',
    erroAoCriarMock: 'Não foi possível criar o mock.',
    mockCriado: (metodo: string, caminho: string) => `Mock criado em ${metodo} ${caminho}.`,
    // Com o servidor mock da coleção desligado, no lugar de `mockCriado`.
    mockCriadoDesligado: 'Mock criado. Ligue o servidor mock para usá-lo.',
    voltarAria: 'Voltar à lista de exemplos',
    criarMock: 'Criar mock',
    nome: 'Nome do exemplo',
    abrir: 'Abrir o exemplo',
    semNome: 'Sem nome',
    aguardando: 'Esperando o servidor…',
    renomearAria: (nome: string) => `Renomear o exemplo ${nome}`,
    criarMockAria: (nome: string) => `Criar mock do exemplo ${nome}`,
    apagarAria: (nome: string) => `Excluir o exemplo ${nome}`,
    apagar: 'Excluir',
    apagarTitulo: (nome: string) => `Excluir o exemplo “${nome}”?`,
    apagarDescricao: 'Os mocks criados a partir dele continuam. Não dá para desfazer.',
  },

  // "Salvar como exemplo" e os motivos para não poder.
  salvarExemplo: {
    titulo: 'Salvar como exemplo',
    descricao: 'Aparece na documentação, vai na exportação e pode virar mock.',
    salvar: 'Salvar exemplo',
    erroAoSalvar: 'Não foi possível salvar o exemplo.',
    requisicaoNaoSalva: 'Salve a requisição antes de guardar exemplos.',
    semResposta: 'A requisição falhou e não trouxe resposta.',
    webSocket: 'Uma sessão de WebSocket não vira exemplo.',
    fluxo: 'Uma resposta em fluxo (SSE) não vira exemplo.',
    notaBinario: 'O corpo é binário e fica fora do exemplo.',
    notaCortada: 'O corpo está cortado. O exemplo guarda só o começo.',
    notaTamanho: (tamanho: string) => `O corpo tem ${tamanho}. O exemplo guarda só até 1 MB.`,
    notaSetCookie: 'Os cookies da resposta (Set-Cookie) vão junto, também na exportação e no mock.',
  },

  // As classes de status oferecidas ao montar um mock (STATUS_HTTP, lib/format.ts).
  classesDeStatus: {
    sucesso: '2xx — sucesso',
    redirecionamento: '3xx — redirecionamento',
    erroDoCliente: '4xx — erro do cliente',
    erroDoServidor: '5xx — erro do servidor',
  },
}
