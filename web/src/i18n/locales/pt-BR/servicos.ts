import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'

/**
 * Textos dos serviços em contêiner (lista, aba, predefinições, motor, aprovação e configurações).
 * Evite usar "fluxo" sozinho para SSE ("Fluxos" é outro recurso).
 */
export const servicos = {
  lista: {
    titulo: 'Serviços',
    novo: 'Serviço',
    novoDica: 'Cria um servidor seu, em qualquer linguagem, num contêiner',
    limite: (n: number) => `A coleção já tem ${n} serviços, o máximo.`,
    dica: (nome: string, prefixo: string, estado: string) => `${nome} em ${prefixo}\n${estado}`,
    mocks: 'Mocks',
    abrir: (nome: string) => `Abrir o serviço ${nome}`,
  },

  /** O nome curto de cada estado: o selo da aba, o ponto da lista. */
  estados: {
    stopped: 'Desligado',
    sleeping: 'Dormindo',
    'needs-approval': 'Precisa de aprovação',
    untrusted: 'Coleção não confiável',
    'no-engine': 'Sem Docker',
    'needs-image': 'Falta a imagem',
    pulling: 'Baixando',
    building: 'Construindo',
    starting: 'Iniciando',
    ready: 'No ar',
    exited: 'Saiu',
    failed: 'Falhou',
    limit: 'No limite',
  },
  estadoDesconhecido: (estado: string) => `Estado ${estado}`,
  /** O selo do serviço ligado à espera da porta do mock (`stopped` com `port-off`). */
  esperandoOMock: 'Esperando o servidor mock',

  /** Frases de cada estado e motivo. */
  frases: {
    dormindo: 'Sobe na primeira requisição.',
    precisaAprovar: 'Veio de um arquivo importado. Confira o que ele roda antes de ligar.',
    naoConfiavel: 'Coleção criada por um agente. Os serviços só rodam depois que você confiar nela.',
    precisaImagem: (imagem: string) => `A imagem ${imagem} não está neste computador.`,
    baixando: (imagem: string) => `Baixando ${imagem}…`,
    pullAuth: 'Esta imagem pede login no registro. Baixe-a no seu terminal com o comando abaixo.',
    pullLimit: 'O Docker Hub limitou os downloads sem login. Tente mais tarde ou baixe no terminal com login.',
    pullNaoExiste: (imagem: string) => `A imagem ${imagem} não existe no registro (ou é privada).`,
    pullFalhou: (detalhe: string) =>
      detalhe ? `Não foi possível baixar a imagem: ${detalhe}.` : 'Não foi possível baixar a imagem.',
    instalando: (comando: string) => (comando ? `Instalando dependências (${comando})…` : 'Instalando dependências…'),
    construindoDockerfile: 'Construindo o Dockerfile…',
    construcaoFalhou: (passo: string) =>
      passo ? `A construção falhou em ${passo}. Veja o console.` : 'A construção falhou. Veja o console.',
    semBuildx: 'Falta o BuildKit (buildx) no Docker deste computador. Atualize o Docker Desktop.',
    iniciando: (porta: number) => `Esperando o servidor abrir a porta ${porta}…`,
    /** A dica do selo: ele já diz "No ar". */
    noAr: (porta: number, tempo: string) =>
      tempo ? `Porta ${porta} no contêiner, pronto em ${tempo}` : `Porta ${porta} no contêiner`,
    naoEscuta: (porta: number, segundos: number) =>
      `O servidor não abriu a porta ${porta} em ${segundos} s. Ele precisa escutar em 0.0.0.0 (e não só em 127.0.0.1 ou ::1), na porta da variável PORT.`,
    saiu: (codigo: number) => `O servidor saiu com o código ${codigo}. Veja o console.`,
    saiuSemCodigo: 'O servidor saiu. Veja o console.',
    memoria: (mib: number) =>
      `O servidor foi encerrado. Passou de ${mib} MiB de memória ou foi parado por fora do Resqui.`,
    motorRecusou: (motor: string, detalhe: string) =>
      detalhe ? `O ${motor} recusou o contêiner: ${detalhe}.` : `O ${motor} recusou o contêiner.`,
    falhou: (detalhe: string) => (detalhe ? `O serviço falhou: ${detalhe}.` : 'O serviço falhou. Veja o console.'),
    limiteMemoria: (usados: number, limite: number) =>
      `Os serviços no ar já usam ${usados} de ${limite} MiB. Desligue outro ou diminua a memória deste.`,
    limiteServicos: (n: number) => `Já há ${n} serviços no ar, o máximo. Desligue outro para ligar este.`,
    avisoRede:
      'A internet também dá acesso aos programas deste computador em 127.0.0.1, como a página do Resqui e as portas de mock.',
    avisoEmulada: (arquitetura: string) => `Imagem ${arquitetura}: vai rodar emulada, mais lenta.`,
  },

  cabecalho: {
    nome: 'Nome do serviço',
    placeholderNome: 'meu-servico',
    naoSalvo: 'não salvo',
    /** O nome acessível do interruptor; na tela, o rótulo dele é o selo do estado. */
    ligarDica: 'Ligar o serviço',
    desligarDica: 'Desligar o serviço',
    reiniciar: 'Reiniciar',
    salvarDica: 'Salva (Ctrl+S) e, se preciso, reinicia o serviço no ar',
    salveAntes: 'Salve para ligar o serviço.',
    endereco: 'Endereço',
    abrirRequisicao: 'Abrir requisição',
    abrirRequisicaoDica: 'Abre uma requisição nova com este endereço',
    ligueOMock: 'Ligue o servidor mock para usar o serviço.',
    ligarMock: 'Ligar o servidor mock',
    apagar: 'Excluir o serviço',
    apagarTitulo: (nome: string) => `Excluir o serviço “${nome}”?`,
    apagarTexto:
      'Os arquivos dele, a conversa com a IA e as imagens que o Resqui construiu também serão excluídos. Não dá para desfazer.',
    revisar: 'Revisar e aprovar',
    erroAoIniciar: 'Não foi possível ligar o serviço.',
    erroAoParar: 'Não foi possível desligar o serviço.',
    erroAoReiniciar: 'Não foi possível reiniciar o serviço.',
    ajustarComIA: 'Ajustar com IA',
    ajustarComIADica: 'Abre a aba IA para mudar os arquivos deste serviço',
    corrigirComIA: 'Corrigir com IA',
    corrigirComIADica: 'Abre a aba IA com o console e o pedido já preenchidos',
  },

  arquivos: {
    titulo: 'Arquivos',
    novo: 'Novo arquivo',
    nomeDoNovo: 'Caminho do arquivo novo',
    renomearPara: 'Novo caminho',
    placeholderCaminho: 'ex.: src/rotas.js',
    executavelDica: 'Permissão de execução (chmod +x)',
    marcarExecutavel: (caminho: string) => `Marcar ${caminho} como executável`,
    desmarcarExecutavel: (caminho: string) => `Desmarcar ${caminho} como executável`,
    renomear: (caminho: string) => `Renomear ${caminho}`,
    apagar: (caminho: string) => `Excluir ${caminho}`,
    vazia: 'Nenhum arquivo. Numa imagem pronta, eles são opcionais.',
    escolha: 'Escolha um arquivo na lista.',
    total: (usado: string, limite: string) => `${usado} de ${limite}`,
    conteudo: (caminho: string) => `Conteúdo de ${caminho}`,
    problemas: {
      vazio: 'Escreva o caminho do arquivo.',
      absoluto: 'Comece sem a barra, como src/rotas.js.',
      barraInvertida: 'Use / para separar as pastas.',
      segmento: 'O caminho não pode ter pastas vazias, . nem ..',
      controle: 'O caminho não pode ter caracteres de controle.',
      longo: 'O caminho passa de 256 bytes.',
      repetido: 'Já existe um arquivo com esse caminho.',
    },
    muitos: (n: number) => `O serviço já tem ${n} arquivos, o máximo.`,
    grande: (caminho: string) => `${caminho} passa de 1 MB, o máximo por arquivo.`,
    totalGrande: 'Os arquivos passam de 8 MB, o máximo por serviço.',
  },

  config: {
    titulo: 'Configuração',
    console: 'Console',
    modo: 'Origem',
    modos: {
      preset: 'Predefinição',
      image: 'Imagem pronta',
      dockerfile: 'Dockerfile próprio',
    },
    modosDica: {
      preset: 'Uma linguagem pronta para rodar. As dependências são instaladas sozinhas.',
      image: 'Uma imagem que já traz o servidor. Os arquivos daqui são opcionais.',
      dockerfile: 'O Resqui constrói o Dockerfile de novo quando os arquivos mudam.',
    },
    predefinicao: 'Predefinição',
    imagem: 'Imagem',
    imagemDicaPredefinicao: 'Mude para usar outra versão da linguagem.',
    imagemDicaPronta: 'ex.: wiremock/wiremock:3',
    verificar: 'Verificar',
    verificando: 'Verificando…',
    imagemPresente: (plataforma: string) => `Já está neste computador (${plataforma}).`,
    imagemAusente: 'Não está neste computador.',
    usarDaImagem: 'Usar a porta, a pasta e o comando da imagem',
    dockerfile: 'Dockerfile',
    comando: 'Comando',
    comandoDica: 'Um argumento por linha. Vazio, usa o da predefinição ou o da imagem.',
    trocarEntrada: 'Substituir o entrypoint da imagem pelo primeiro argumento',
    instalacao: 'Comando de instalação',
    instalacaoDica: (manifestos: string) =>
      manifestos
        ? `Um argumento por linha. Roda quando há ${manifestos} entre os arquivos.`
        : 'Esta predefinição não instala dependências. Para isso, use um Dockerfile.',
    porta: 'Porta dentro do contêiner',
    portaDica: 'O servidor recebe esta porta na variável PORT.',
    prefixo: 'Prefixo',
    prefixoDica: 'As requisições que começam com ele vão para este serviço.',
    tirarPrefixo: 'Tirar o prefixo antes de encaminhar',
    tirarPrefixoDica: (prefixo: string, tirado: boolean) =>
      tirado
        ? `Ex.: ${prefixo}/hello chega ao servidor como /hello.`
        : `Desligado: ${prefixo}/hello chega ao servidor como ${prefixo}/hello.`,
    cors: 'CORS',
    corsModos: {
      resqui: 'O Resqui cuida',
      service: 'Meu servidor cuida',
    },
    corsDica: (credenciais: ReactNode) =>
      marcar('Se o seu front usa cookies ou ', credenciais, ', escolha “Meu servidor cuida”.'),
    pasta: 'Pasta de trabalho',
    pastaDica: 'Onde os arquivos chegam dentro do contêiner.',
    variaveis: 'Variáveis de ambiente',
    variavelNome: 'Nome',
    variavelValor: 'Valor',
    segredo: 'Segredo',
    segredoDica: 'A exportação não leva o valor, e ele não aparece em log',
    adicionarVariavel: 'Adicionar variável',
    removerVariavel: (nome: string) => `Remover ${nome || 'a variável'}`,
    variavelDoResqui: 'Nome reservado pelo Resqui.',
    variavelInvalida: 'Letras, números e _, sem começar com número.',
    variavelRepetida: 'Já existe uma variável com esse nome.',
    semVariaveis: 'Nenhuma. PORT e HOME já vêm definidas.',
    redeConstrucao: 'Internet na construção',
    redeConstrucaoModos: {
      auto: 'Automática',
      internet: 'Sempre',
      none: 'Nunca',
    },
    redeConstrucaoAgora: (internet: boolean, porque: string) =>
      `Agora ${internet ? 'com' : 'sem'} internet: ${porque}.`,
    avancado: 'Avançado',
    usuario: 'Usuário',
    usuarioDica: 'Vazio, usa o da imagem. Aceita uid ou uid:gid.',
    memoria: 'Memória (MiB)',
    cpus: 'CPUs',
    prazo: 'Tempo limite para iniciar (s)',
    problemas: {
      nome: 'Nome com 1 a 48 letras minúsculas, números ou -, sem começar com -.',
      porta: 'Porta de 1 a 65535.',
      prefixo: 'Prefixo começado por /, com letras, números, . _ ~ ou -, como /api/v1.',
      imagem: 'Escreva a imagem.',
      dockerfile: 'O Dockerfile tem de estar entre os arquivos.',
      memoria: 'Memória de 128 a 4096 MiB.',
      cpus: 'CPUs de 0,25 a 4, em passos de 0,25.',
      prazo: 'Tempo limite de 1 a 300 s.',
      usuario: 'Usuário só com números, como 1000 ou 1000:1000.',
      pasta: 'Pasta de trabalho com caminho absoluto, diferente de /.',
      variaveis: 'Confira os nomes das variáveis.',
    },
  },

  console: {
    aria: 'Console do serviço',
    filtrar: 'Filtrar o console',
    filtrarAria: 'Fontes do console',
    fontes: {
      stdout: 'stdout',
      stderr: 'stderr',
      resqui: 'Resqui',
      request: 'requisições',
    },
    fontesDica: {
      stdout: 'A saída padrão do servidor',
      stderr: 'A saída de erro do servidor',
      resqui: 'O que o Resqui fez: baixar, construir, subir, parar',
      request: 'Uma linha por requisição recebida',
    },
    limpar: 'Limpar a tela',
    seguir: 'Acompanhar o fim',
    vazio: 'Nada ainda. A saída do servidor aparece aqui ao vivo.',
    nenhumaNoFiltro: 'Nenhuma linha com esse filtro.',
    descartadas: (n: number) =>
      n === 1 ? '1 linha antiga foi descartada.' : `${n} linhas antigas foram descartadas.`,
    reconectando: 'Reconectando ao console…',
    desistiu: (porque: string) => `Console desconectado: ${porque}.`,
    porqueDesistiu: {
      removido: 'o serviço não existe mais',
      recusado: 'o Resqui recusou o acesso',
      indisponivel: 'este Resqui não tem serviços em contêiner',
    },
    tentarDeNovo: 'Tentar de novo',
  },

  predefinicoes: {
    titulo: 'Novo serviço',
    texto: 'Um servidor seu, em qualquer linguagem, na mesma porta do servidor mock desta coleção.',
    noComputador: 'já baixada',
    baixar: (mb: number) => `baixar ≈ ${mb} MB`,
    imagemPronta: 'Imagem pronta',
    imagemProntaDica: 'Uma imagem que já traz o servidor, como WireMock ou Prism.',
    dockerfile: 'Dockerfile próprio',
    dockerfileDica: 'Você escreve o Dockerfile e o Resqui constrói.',
    escolher: (nome: string) => `Criar um serviço ${nome}`,
    criando: 'Criando o serviço…',
    erroAoLer: 'Não foi possível carregar as predefinições.',
    tentarDeNovo: 'Tentar de novo',
    exemplo: 'As linguagens vêm com um exemplo: GET /hello e um SSE em GET /events.',
    imagemSeraBaixada: 'A imagem da linguagem só é baixada quando você pedir.',
  },

  semMotor: {
    titulo: 'Os serviços precisam do Docker ou do Podman',
    agora: (motivo: string) => `Os serviços estão parados porque ${motivo}.`,
    mocksNaoPrecisam: 'Os outros mocks continuam funcionando.',
    instalarDocker: 'Instalar o Docker Desktop',
    instalarPodman: 'Instalar o Podman',
    verificarDeNovo: 'Verificar de novo',
    verificando: 'Verificando…',
    podeEditar: 'Você pode editar e salvar assim mesmo.',
    motorPronto: (motor: string) => `O ${motor} respondeu. Ligue o serviço.`,
  },

  imagem: {
    baixar: (mb: number) => (mb > 0 ? `Baixar a imagem (≈ ${mb} MB)` : 'Baixar a imagem'),
    cancelar: 'Cancelar o download',
    jaBaixei: 'Já baixei',
    erroAoBaixar: 'Não foi possível baixar a imagem.',
    erroAoCancelar: 'Não foi possível cancelar o download.',
    erroAoVerificar: 'Não foi possível conferir a imagem.',
  },

  aprovacao: {
    titulo: 'Confira antes de ligar',
    texto: 'Este serviço veio de um arquivo importado. Ao ligar, isto roda neste computador:',
    imagem: 'Imagem',
    imagensDoDockerfile: 'Imagens do Dockerfile',
    precisaBaixar: 'precisa baixar',
    /** Uma imagem do Dockerfile que não está aqui: o `docker buildx build` a baixa ao construir. */
    baixadaNaConstrucao: 'será baixada na construção',
    noComputador: 'já baixada',
    comando: 'Comando',
    comandoPadraoPredefinicao: 'o da predefinição',
    comandoPadraoImagem: 'o CMD da imagem',
    construcao: 'Construção',
    construcaoDockerfile: (caminho: string) => `a partir de ${caminho}`,
    construcaoInstalacao: (comando: string) => `roda ${comando}`,
    semConstrucao: 'nenhuma',
    /** Enquanto a predefinição não chegou (GET /api/services/presets): o Aprovar espera. */
    conferindoPredefinicao: 'conferindo a predefinição…',
    /** A predefinição não pôde ser lida: do lado seguro, o que ela pode fazer com o manifesto que está nos arquivos. */
    construcaoPossivel: (arquivo: string, comInternet: boolean) =>
      comInternet
        ? `a predefinição pode instalar dependências com internet (há ${arquivo} entre os arquivos)`
        : `a predefinição pode instalar dependências (há ${arquivo} entre os arquivos)`,
    predefinicaoNaoLida: 'A lista acima mostra tudo o que a predefinição pode fazer.',
    redeConstrucao: 'Rede na construção',
    /** Por que a construção tem (ou não) internet: a escolha, ou a regra da automática. */
    porqueDaRede: {
      escolhida: 'escolhida no serviço',
      dockerfile: 'o Dockerfile costuma baixar dependências',
      manifesto: (arquivo: string) => `há ${arquivo} entre os arquivos`,
      nadaAInstalar: 'não há o que instalar',
    },
    usuario: 'Usuário',
    semRede: 'sem rede',
    internet: 'internet',
    variaveis: 'Variáveis (só os nomes)',
    semVariaveis: 'nenhuma',
    arquivos: (n: number) => (n === 1 ? '1 arquivo' : `${n} arquivos`),
    aprovarELigar: 'Aprovar e ligar',
    aprovando: 'Aprovando…',
    erro: 'Não foi possível aprovar o serviço.',
  },

  referencia: {
    titulo: 'Como funciona um serviço',
    oQueE: 'O que é',
    oQueETexto: (cabecalho: ReactNode) =>
      marcar(
        'Um servidor seu, em qualquer linguagem, que roda num contêiner, sem acesso aos seus arquivos, e responde na porta do servidor mock desta coleção. Ele recebe as requisições que começam com o prefixo dele e que nenhum outro mock responde. Se mais de um prefixo serve, vence o mais longo. Para chamar o serviço numa rota que tem mock, envie ',
        cabecalho,
        '.',
      ),
    precisa: 'O que o seu servidor precisa fazer',
    escutar: (porta: ReactNode, todos: ReactNode, local: ReactNode, ipv6: ReactNode) =>
      marcar(
        'Escutar na porta da variável ',
        porta,
        ', em ',
        todos,
        '. Quem escuta só em ',
        local,
        ' ou ',
        ipv6,
        ' não é alcançado.',
      ),
    logs:
      'Escrever os logs na saída padrão ou de erro. Eles aparecem no Console, que mostra as últimas 5000 linhas e não grava nada em disco.',
    gravar: (tmp: ReactNode, app: ReactNode) =>
      marcar(
        'Gravar só o que puder perder. A pasta do código (',
        app,
        ', ou a escolhida) e ',
        tmp,
        ' (256 MiB) são recriadas a cada salvamento ou reinício.',
      ),
    resquiFaz: 'O que o Resqui faz',
    resquiFazTexto: (credenciais: ReactNode, cookie: ReactNode) =>
      marcar(
        'Salvar reinicia o servidor com o código novo e derruba as conexões abertas (um EventSource reconecta sozinho). O Resqui responde o CORS por você. Se o seu front usa cookies ou ',
        credenciais,
        ', escolha “Meu servidor cuida” e responda o CORS no seu código. ',
        cookie,
        ' chega ao navegador sem mudança.',
      ),
    rede: 'Rede',
    redeTexto:
      'O contêiner roda na rede padrão do Docker ou do Podman, com a porta exposta apenas em 127.0.0.1 em uma porta aleatória para o proxy do Resqui. Na construção, a opção Automática libera a internet quando há o que instalar: no Dockerfile próprio, ou quando há um package.json, requirements.txt ou parecido entre os arquivos.',
    dockerfile: 'Dockerfile próprio',
    dockerfileTexto: (build: ReactNode, run: ReactNode) =>
      marcar(
        'O Resqui roda um ',
        build,
        ' comum, e o Docker baixa as imagens que faltam. Para uma de registro privado, rode antes o docker pull no terminal. “Internet na construção: Nunca” corta a rede só dos passos ',
        run,
        '. As imagens e um ADD de URL são baixados assim mesmo.',
      ),
    limites: 'Limites',
    limitesTexto:
      'Cada serviço tem 512 MiB e 1 CPU (ajustáveis), 256 processos e 256 conexões abertas. São até 4 serviços por coleção e 8 no ar ao mesmo tempo, usando até 40% da memória do Docker.',
  },

  configuracoes: {
    titulo: 'Serviços desta coleção',
    dica: 'Respondem na mesma porta, cada um no seu prefixo.',
    vazio: 'Nenhum serviço ainda. Crie um em Mocks, com “+ Serviço”.',
    abrir: 'Abrir',
  },

  abas: {
    servico: 'Serviço',
    dica: (prefixo: string) => `Serviço em ${prefixo}`,
  },

  workspace: {
    salvo: 'Serviço salvo.',
    erroAoSalvar: 'Não foi possível salvar o serviço.',
    erroAoAbrir: 'Não foi possível abrir o serviço.',
    erroAoApagar: 'Não foi possível excluir o serviço.',
    erroAoLer: 'Não foi possível carregar os serviços da coleção.',
    saiu: (nome: string) => `O serviço “${nome}” não existe mais, e a aba dele foi fechada.`,
    saiuRascunho: (nome: string) =>
      `O serviço “${nome}” não existe mais. Suas alterações ficaram num serviço novo, não salvo.`,
    recusa: (motivo: string) => `O serviço não foi salvo: ${motivo}`,
    nomeNovo: 'servico',
  },
}
