import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'
import type { servicos as base } from '../pt-BR/servicos.ts'

/** Os serviços em contêiner, em inglês americano. A forma vem do pt-BR. */
export const servicos: typeof base = {
  lista: {
    titulo: 'Services',
    novo: 'Service',
    novoDica: 'Creates your own server, in any language, in a container',
    limite: (n: number) => `This collection already has ${n} services, the maximum.`,
    dica: (nome: string, prefixo: string, estado: string) => `${nome} at ${prefixo}\n${estado}`,
    mocks: 'Mocks',
    abrir: (nome: string) => `Open the ${nome} service`,
  },

  estados: {
    stopped: 'Off',
    sleeping: 'Sleeping',
    'needs-approval': 'Needs approval',
    untrusted: 'Untrusted collection',
    'no-engine': 'No Docker',
    'needs-image': 'Image missing',
    pulling: 'Downloading',
    building: 'Building',
    starting: 'Starting',
    ready: 'Running',
    exited: 'Exited',
    failed: 'Failed',
    limit: 'At the limit',
  },
  estadoDesconhecido: (estado: string) => `State ${estado}`,
  esperandoOMock: 'Waiting for the mock server',

  frases: {
    dormindo: 'Starts on the first request.',
    precisaAprovar: 'It came from an imported file. Check what it runs before turning it on.',
    naoConfiavel: 'Collection created by an agent. Services only run after you trust it.',
    precisaImagem: (imagem: string) => `The image ${imagem} is not on this computer.`,
    baixando: (imagem: string) => `Downloading ${imagem}…`,
    pullAuth: 'This image needs a registry login. Download it in your terminal with the command below.',
    pullLimit:
      'Docker Hub limited downloads without a login. Try again later or download in the terminal while logged in.',
    pullNaoExiste: (imagem: string) => `The image ${imagem} does not exist in the registry (or is private).`,
    pullFalhou: (detalhe: string) =>
      detalhe ? `Could not download the image: ${detalhe}.` : 'Could not download the image.',
    instalando: (comando: string) => (comando ? `Installing dependencies (${comando})…` : 'Installing dependencies…'),
    construindoDockerfile: 'Building the Dockerfile…',
    construcaoFalhou: (passo: string) =>
      passo ? `The build failed at ${passo}. See the console.` : 'The build failed. See the console.',
    semBuildx: "This computer's Docker is missing BuildKit (buildx). Update Docker Desktop.",
    iniciando: (porta: number) => `Waiting for the server to open port ${porta}…`,
    noAr: (porta: number, tempo: string) =>
      tempo
        ? `Port ${porta} in the container, ready in ${tempo}`
        : `Port ${porta} in the container`,
    naoEscuta: (porta: number, segundos: number) =>
      `The server did not open port ${porta} within ${segundos} s. It must listen on 0.0.0.0 (not just 127.0.0.1 or ::1), on the port in the PORT variable.`,
    saiu: (codigo: number) => `The server exited with code ${codigo}. See the console.`,
    saiuSemCodigo: 'The server exited. See the console.',
    memoria: (mib: number) =>
      `The server was stopped. It went over ${mib} MiB of memory or was stopped outside Resqui.`,
    motorRecusou: (motor: string, detalhe: string) =>
      detalhe ? `${motor} rejected the container: ${detalhe}.` : `${motor} rejected the container.`,
    falhou: (detalhe: string) => (detalhe ? `The service failed: ${detalhe}.` : 'The service failed. See the console.'),
    limiteMemoria: (usados: number, limite: number) =>
      `Running services already use ${usados} of ${limite} MiB. Turn another one off or lower this one's memory.`,
    limiteServicos: (n: number) => `There are already ${n} services running, the maximum. Turn another one off to turn this one on.`,
    avisoRede:
      'Internet access also reaches the programs on this computer at 127.0.0.1, such as the Resqui page and the mock ports.',
    avisoEmulada: (arquitetura: string) => `${arquitetura} image: it will run emulated, more slowly.`,
  },

  cabecalho: {
    nome: 'Service name',
    placeholderNome: 'my-service',
    naoSalvo: 'unsaved',
    ligarDica: 'Turn on the service',
    desligarDica: 'Turn off the service',
    reiniciar: 'Restart',
    salvarDica: 'Saves (Ctrl+S) and restarts the running service if needed',
    salveAntes: 'Save to turn on the service.',
    endereco: 'Address',
    abrirRequisicao: 'Open request',
    abrirRequisicaoDica: 'Opens a new request with this address',
    ligueOMock: 'Turn on the mock server to use the service.',
    ligarMock: 'Turn on the mock server',
    apagar: 'Delete the service',
    apagarTitulo: (nome: string) => `Delete the service “${nome}”?`,
    apagarTexto:
      'Its files, its AI conversation, and the images Resqui built will also be deleted. This cannot be undone.',
    revisar: 'Review and approve',
    erroAoIniciar: 'Could not turn on the service.',
    erroAoParar: 'Could not turn off the service.',
    erroAoReiniciar: 'Could not restart the service.',
    ajustarComIA: 'Adjust with AI',
    ajustarComIADica: "Opens the AI tab to change this service's files",
    corrigirComIA: 'Fix with AI',
    corrigirComIADica: 'Opens the AI tab with the console and the prompt already filled in',
  },

  arquivos: {
    titulo: 'Files',
    novo: 'New file',
    nomeDoNovo: 'Path of the new file',
    renomearPara: 'New path',
    placeholderCaminho: 'e.g. src/routes.js',
    executavelDica: 'Execute permission (chmod +x)',
    marcarExecutavel: (caminho: string) => `Mark ${caminho} as executable`,
    desmarcarExecutavel: (caminho: string) => `Unmark ${caminho} as executable`,
    renomear: (caminho: string) => `Rename ${caminho}`,
    apagar: (caminho: string) => `Delete ${caminho}`,
    vazia: 'No files. With a ready-made image, they are optional.',
    escolha: 'Choose a file in the list.',
    total: (usado: string, limite: string) => `${usado} of ${limite}`,
    conteudo: (caminho: string) => `Contents of ${caminho}`,
    problemas: {
      vazio: 'Write the file path.',
      absoluto: 'Start without the slash, like src/routes.js.',
      barraInvertida: 'Use / to separate folders.',
      segmento: 'The path cannot have empty folders, . or ..',
      controle: 'The path cannot have control characters.',
      longo: 'The path is longer than 256 bytes.',
      repetido: 'A file with this path already exists.',
    },
    muitos: (n: number) => `The service already has ${n} files, the maximum.`,
    grande: (caminho: string) => `${caminho} is over 1 MB, the maximum per file.`,
    totalGrande: 'The files are over 8 MB, the maximum per service.',
  },

  config: {
    titulo: 'Configuration',
    console: 'Console',
    modo: 'Source',
    modos: {
      preset: 'Preset',
      image: 'Ready-made image',
      dockerfile: 'Own Dockerfile',
    },
    modosDica: {
      preset: 'A language ready to run. Dependencies are installed automatically.',
      image: 'An image that already includes the server. The files here are optional.',
      dockerfile: 'Resqui rebuilds the Dockerfile when the files change.',
    },
    predefinicao: 'Preset',
    imagem: 'Image',
    imagemDicaPredefinicao: 'Change it to use another version of the language.',
    imagemDicaPronta: 'e.g. wiremock/wiremock:3',
    verificar: 'Check',
    verificando: 'Checking…',
    imagemPresente: (plataforma: string) => `Already on this computer (${plataforma}).`,
    imagemAusente: 'Not on this computer.',
    usarDaImagem: "Use the image's port, folder and command",
    dockerfile: 'Dockerfile',
    comando: 'Command',
    comandoDica: "One argument per line. If empty, uses the preset's or the image's.",
    trocarEntrada: "Replace the image's entrypoint with the first argument",
    instalacao: 'Install command',
    instalacaoDica: (manifestos: string) =>
      manifestos
        ? `One argument per line. Runs when ${manifestos} is among the files.`
        : 'This preset does not install dependencies. For that, use a Dockerfile.',
    porta: 'Port inside the container',
    portaDica: 'The server gets this port in the PORT variable.',
    prefixo: 'Prefix',
    prefixoDica: 'Requests that start with it go to this service.',
    tirarPrefixo: 'Strip the prefix before forwarding',
    tirarPrefixoDica: (prefixo: string, tirado: boolean) =>
      tirado
        ? `E.g. ${prefixo}/hello reaches the server as /hello.`
        : `Off: ${prefixo}/hello reaches the server as ${prefixo}/hello.`,
    cors: 'CORS',
    corsModos: {
      resqui: 'Resqui handles it',
      service: 'My server handles it',
    },
    corsDica: (credenciais: ReactNode) =>
      marcar('If your front end uses cookies or ', credenciais, ', choose “My server handles it”.'),
    pasta: 'Working folder',
    pastaDica: 'Where the files land inside the container.',
    variaveis: 'Environment variables',
    variavelNome: 'Name',
    variavelValor: 'Value',
    segredo: 'Secret',
    segredoDica: 'The value is left out of exports and never shows up in logs',
    adicionarVariavel: 'Add variable',
    removerVariavel: (nome: string) => `Remove ${nome || 'the variable'}`,
    variavelDoResqui: 'Name reserved by Resqui.',
    variavelInvalida: 'Letters, digits and _, not starting with a digit.',
    variavelRepetida: 'A variable with this name already exists.',
    semVariaveis: 'None. PORT and HOME are already set.',
    redeConstrucao: 'Internet while building',
    redeConstrucaoModos: {
      auto: 'Automatic',
      internet: 'Always',
      none: 'Never',
    },
    redeConstrucaoAgora: (internet: boolean, porque: string) =>
      `Right now ${internet ? 'with' : 'without'} internet: ${porque}.`,
    avancado: 'Advanced',
    usuario: 'User',
    usuarioDica: "If empty, uses the image's. Accepts uid or uid:gid.",
    memoria: 'Memory (MiB)',
    cpus: 'CPUs',
    prazo: 'Startup timeout (s)',
    problemas: {
      nome: 'Name with 1 to 48 lowercase letters, digits or -, not starting with -.',
      porta: 'Port from 1 to 65535.',
      prefixo: 'Prefix starting with /, with letters, digits, . _ ~ or -, like /api/v1.',
      imagem: 'Write the image.',
      dockerfile: 'The Dockerfile must be among the files.',
      memoria: 'Memory from 128 to 4096 MiB.',
      cpus: 'CPUs from 0.25 to 4, in steps of 0.25.',
      prazo: 'Timeout from 1 to 300 s.',
      usuario: 'User with digits only, like 1000 or 1000:1000.',
      pasta: 'Working folder with an absolute path other than /.',
      variaveis: 'Check the variable names.',
    },
  },

  console: {
    aria: 'Service console',
    filtrar: 'Filter the console',
    filtrarAria: 'Console sources',
    fontes: {
      stdout: 'stdout',
      stderr: 'stderr',
      resqui: 'Resqui',
      request: 'requests',
    },
    fontesDica: {
      stdout: "The server's standard output",
      stderr: "The server's standard error",
      resqui: 'What Resqui did: download, build, start, stop',
      request: 'One line per request received',
    },
    limpar: 'Clear the screen',
    seguir: 'Follow latest',
    vazio: "Nothing yet. The server's output shows up here live.",
    nenhumaNoFiltro: 'No lines with this filter.',
    descartadas: (n: number) =>
      n === 1 ? '1 old line was discarded.' : `${n} old lines were discarded.`,
    reconectando: 'Reconnecting to the console…',
    desistiu: (porque: string) => `Console disconnected: ${porque}.`,
    porqueDesistiu: {
      removido: 'the service no longer exists',
      recusado: 'Resqui refused access',
      indisponivel: 'this Resqui does not have container services',
    },
    tentarDeNovo: 'Try again',
  },

  predefinicoes: {
    titulo: 'New service',
    texto: "Your own server, in any language, on the same port as this collection's mock server.",
    noComputador: 'already downloaded',
    baixar: (mb: number) => `download ≈ ${mb} MB`,
    imagemPronta: 'Ready-made image',
    imagemProntaDica: 'An image that already includes the server, like WireMock or Prism.',
    dockerfile: 'Own Dockerfile',
    dockerfileDica: 'You write the Dockerfile and Resqui builds it.',
    escolher: (nome: string) => `Create a ${nome} service`,
    criando: 'Creating the service…',
    erroAoLer: 'Could not load the presets.',
    tentarDeNovo: 'Try again',
    exemplo: 'The languages come with an example: GET /hello and an SSE at GET /events.',
    imagemSeraBaixada: 'The language image is only downloaded when you ask.',
  },

  semMotor: {
    titulo: 'Services need Docker or Podman',
    agora: (motivo: string) => `Services are stopped because ${motivo}.`,
    mocksNaoPrecisam: 'The other mocks keep working.',
    instalarDocker: 'Install Docker Desktop',
    instalarPodman: 'Install Podman',
    verificarDeNovo: 'Check again',
    verificando: 'Checking…',
    podeEditar: 'You can edit and save anyway.',
    motorPronto: (motor: string) => `${motor} responded. Turn on the service.`,
  },

  imagem: {
    baixar: (mb: number) => (mb > 0 ? `Download the image (≈ ${mb} MB)` : 'Download the image'),
    cancelar: 'Cancel the download',
    jaBaixei: 'I downloaded it',
    erroAoBaixar: 'Could not download the image.',
    erroAoCancelar: 'Could not cancel the download.',
    erroAoVerificar: 'Could not check the image.',
  },

  aprovacao: {
    titulo: 'Check before turning it on',
    texto: 'This service came from an imported file. When turned on, it runs this on your computer:',
    imagem: 'Image',
    imagensDoDockerfile: 'Dockerfile images',
    precisaBaixar: 'needs a download',
    baixadaNaConstrucao: 'will be downloaded during the build',
    noComputador: 'already downloaded',
    comando: 'Command',
    comandoPadraoPredefinicao: "the preset's",
    comandoPadraoImagem: "the image's CMD",
    construcao: 'Build',
    construcaoDockerfile: (caminho: string) => `from ${caminho}`,
    construcaoInstalacao: (comando: string) => `runs ${comando}`,
    semConstrucao: 'none',
    conferindoPredefinicao: 'checking the preset…',
    construcaoPossivel: (arquivo: string, comInternet: boolean) =>
      comInternet
        ? `the preset may install dependencies with internet access (${arquivo} is among the files)`
        : `the preset may install dependencies (${arquivo} is among the files)`,
    predefinicaoNaoLida: 'The list above shows everything the preset can do.',
    redeConstrucao: 'Network while building',
    porqueDaRede: {
      escolhida: 'chosen in the service',
      dockerfile: 'the Dockerfile usually downloads dependencies',
      manifesto: (arquivo: string) => `${arquivo} is among the files`,
      nadaAInstalar: 'nothing to install',
    },
    usuario: 'User',
    semRede: 'no network',
    internet: 'internet',
    variaveis: 'Variables (names only)',
    semVariaveis: 'none',
    arquivos: (n: number) => (n === 1 ? '1 file' : `${n} files`),
    aprovarELigar: 'Approve and turn on',
    aprovando: 'Approving…',
    erro: 'Could not approve the service.',
  },

  referencia: {
    titulo: 'How a service works',
    oQueE: 'What it is',
    oQueETexto: (cabecalho: ReactNode) =>
      marcar(
        "Your own server, in any language, which runs in a container, without access to your files, and responds on the port of this collection's mock server. It receives the requests that start with its prefix and that no other mock responds to. If more than one prefix matches, the longest one wins. To call the service on a route that has a mock, send ",
        cabecalho,
        '.',
      ),
    precisa: 'What your server needs to do',
    escutar: (porta: ReactNode, todos: ReactNode, local: ReactNode, ipv6: ReactNode) =>
      marcar(
        'Listen on the port in the ',
        porta,
        ' variable, on ',
        todos,
        '. A server that only listens on ',
        local,
        ' or ',
        ipv6,
        ' is not reached.',
      ),
    logs:
      'Write logs to standard output or error. They show up in the Console, which shows the last 5000 lines and writes nothing to disk.',
    gravar: (tmp: ReactNode, app: ReactNode) =>
      marcar(
        'Write only what you can afford to lose. The code folder (',
        app,
        ', or the chosen one) and ',
        tmp,
        ' (256 MiB) are recreated on every save or restart.',
      ),
    resquiFaz: 'What Resqui does',
    resquiFazTexto: (credenciais: ReactNode, cookie: ReactNode) =>
      marcar(
        'Saving restarts the server with the new code and drops the open connections (an EventSource reconnects on its own). Resqui answers CORS for you. If your front end uses cookies or ',
        credenciais,
        ', choose “My server handles it” and answer CORS in your code. ',
        cookie,
        ' reaches the browser unchanged.',
      ),
    rede: 'Network',
    redeTexto:
      "The container runs on Docker's or Podman's default network, with its port published only on 127.0.0.1 on a random port for Resqui's proxy. While building, the Automatic option opens the internet when there is something to install: with your own Dockerfile, or when there is a package.json, requirements.txt or similar among the files.",
    dockerfile: 'Own Dockerfile',
    dockerfileTexto: (build: ReactNode, run: ReactNode) =>
      marcar(
        'Resqui runs a regular ',
        build,
        ', and Docker downloads the missing images. For one from a private registry, run docker pull in the terminal first. “Internet while building: Never” cuts the network only for the ',
        run,
        ' steps. The images and an ADD from a URL are downloaded anyway.',
      ),
    limites: 'Limits',
    limitesTexto:
      "Each service has 512 MiB and 1 CPU (adjustable), 256 processes and 256 open connections. Up to 4 services per collection and 8 running at once, using up to 40% of Docker's memory.",
  },

  configuracoes: {
    titulo: 'Services in this collection',
    dica: 'They respond on the same port, each at its own prefix.',
    vazio: 'No services yet. Create one in Mocks, with “+ Service”.',
    abrir: 'Open',
  },

  abas: {
    servico: 'Service',
    dica: (prefixo: string) => `Service at ${prefixo}`,
  },

  workspace: {
    salvo: 'Service saved.',
    erroAoSalvar: 'Could not save the service.',
    erroAoAbrir: 'Could not open the service.',
    erroAoApagar: 'Could not delete the service.',
    erroAoLer: "Could not load the collection's services.",
    saiu: (nome: string) => `The service “${nome}” no longer exists, so its tab was closed.`,
    saiuRascunho: (nome: string) =>
      `The service “${nome}” no longer exists. Your changes were kept in a new, unsaved service.`,
    recusa: (motivo: string) => `The service was not saved: ${motivo}`,
    nomeNovo: 'service',
  },
}
