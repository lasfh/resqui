/**
 * O diálogo de configurações e as abas dele (menos a de mock, que é dos
 * fluxos, e a "Geral", que está em comum.preferencias).
 */
export const configuracoes = {
  dialogo: {
    descricao: "Configurações do Resqui e da coleção aberta.",
  },

  // O texto do gatilho de cada aba.
  abas: {
    execucao: "Execução",
    scripts: "Scripts",
    globais: "Globais",
    mock: "Mock",
    ia: "IA",
    mcp: "MCP",
  },

  // As abas que trabalham sobre a coleção ativa, quando não há nenhuma.
  nenhumaColecao: "Nenhuma coleção selecionada.",

  colecao: {
    erroAoSalvar: "Não foi possível salvar a coleção.",
    descricaoPlaceholder:
      "Para que serve esta coleção, parâmetros comuns, avisos. Aceita Markdown.",
    variaveis: "Variáveis da coleção",
    variaveisDica:
      "Use como {{nome}} na requisição. O ambiente ativo sobrescreve estes valores.",
    variaveisVazio:
      "Nenhuma variável. Um valor pode citar outra, como {{host}}/v1.",
    headers: "Headers da coleção",
    headersDica: "Enviados em toda requisição da coleção.",
    header: "Header",
    headersVazio: "Nenhum header padrão.",
    auth: "Autenticação padrão",
    authDica: "Aplicada às pastas e requisições que herdam.",
  },

  ambientes: {
    erroAoCriar: "Não foi possível criar o ambiente.",
    erroAoRemover: "Não foi possível excluir o ambiente.",
    erroAoSalvar: "Não foi possível salvar o ambiente.",
    introducao: "O ambiente ativo sobrescreve as variáveis da coleção.",
    novo: "Novo ambiente",
    novoPlaceholder: "ex.: produção, homologação",
    vazio:
      "Nenhum ambiente ainda. Crie um para trocar de variáveis sem editar as requisições.",
    variaveisDe: (nome: string) => `Variáveis de “${nome}”`,
    excluir: "Excluir ambiente",
    excluirTitulo: (nome: string) => `Excluir o ambiente “${nome}”?`,
    excluirDescricao:
      "As variáveis dele serão excluídas. Não dá para desfazer.",
    variaveisVazio: "Nenhuma variável neste ambiente.",
  },

  execucao: {
    erroAoSalvar: "Não foi possível salvar as opções de execução.",
    introducao: "Padrão da coleção. Cada requisição pode mudar em Opções.",
  },

  scripts: {
    erroAoSalvar: "Não foi possível salvar os scripts da coleção.",
  },

  redeLocal: {
    titulo: "Rede local",
    dica: "Por padrão, o Resqui e os mocks respondem apenas em localhost (127.0.0.1).",
    liberar: "Liberar na rede local",
    liberarDica: "Ao habilitar, exporta a API, a interface e os mocks na rede.",
    enderecos: "Endereços disponíveis na rede",
    semEnderecos: "Nenhum endereço de rede detectado nesta máquina.",
    copiar: "Copiar endereço",
    copiado: "Endereço copiado.",
    erroAoCopiar: "Não foi possível copiar o endereço.",
    gerenciado: "Indisponível no modo gerenciado pela extensão do VS Code.",
    indisponivel: "Configuração de rede local indisponível neste processo.",
    ativado: "Acesso na rede local liberado.",
    desativado: "Acesso restrito novamente a localhost.",
    erroAoCarregar: "Não foi possível consultar o estado da rede local.",
    erroAoSalvar: "Não foi possível alterar o acesso na rede local.",
  },

  atualizacoes: {
    titulo: "Atualizações",
    dica: "Consulta apenas a última release pública.",
    verificarAutomaticamente: "Verificar automaticamente",
    verificarAutomaticamenteDica:
      "Ao ligar, verifica uma nova versão ao iniciar e periodicamente.",
    versaoAtual: (v: string) => `Versão atual: v${v}`,
    verificarAgora: "Verificar agora",
    verificando: "Verificando…",
    atualizado: "Você está usando a versão mais recente.",
    novaVersao: (v: string) => `Nova versão disponível: v${v}`,
    verRelease: "Ver release",
    dispensar: "Dispensar aviso",
    gerenciado: "Indisponível no modo gerenciado pela extensão do VS Code.",
    indisponivel: "Verificação de atualizações indisponível neste processo.",
    ativado: "Verificação automática de atualizações ativada.",
    desativado: "Verificação automática de atualizações desativada.",
    erroAoCarregar: "Não foi possível consultar o estado das atualizações.",
    erroAoSalvar: "Não foi possível alterar a verificação de atualizações.",
    erroAoVerificar: "Não foi possível verificar atualizações agora.",
  },

  transporte: {
    titulo: "Proxy e certificados (TLS / mTLS)",
    dica: "Configurações globais salvas em config.json para todas as coleções.",
    proxyUrl: "Proxy HTTP/HTTPS/SOCKS5",
    proxyPlaceholder: "http://127.0.0.1:8888",
    noProxy: "Ignorar proxy para (no_proxy)",
    noProxyPlaceholder: "localhost,127.0.0.1,.interno",
    extraCa: "CA customizada (arquivo PEM)",
    extraCaPlaceholder: "/caminho/para/ca-interna.pem",
    certificadosCliente: "Certificados de cliente (mTLS)",
    certificadosDica:
      "Escolha um par cert/key por host (exato, *.dominio.com ou *).",
    adicionarCert: "Adicionar",
    removerCert: "Remover certificado",
    host: "Host",
    hostPlaceholder: "*.api.interna ou *",
    certFile: "Certificado PEM",
    certPlaceholder: "/caminho/client.pem",
    keyFile: "Chave privada PEM",
    keyPlaceholder: "/caminho/client.key",
    passphrase: "Senha da chave privada",
    passphrasePlaceholder: "Senha (opcional, para chave criptografada)",
    salvar: "Salvar",
    salvo: "Configurações de proxy e certificados salvas.",
    erroAoCarregar: "Não foi possível ler as configurações de transporte.",
    erroAoSalvar: "Não foi possível salvar as configurações de transporte.",
  },

  globais: {
    erroAoSalvar: "Não foi possível salvar as variáveis globais.",
    erroAoCarregar: "Não foi possível carregar as variáveis globais.",
    erroAoImportar: "Não foi possível importar as variáveis globais.",
    erroAoExportar: "Não foi possível exportar as variáveis globais.",
    carregando: "Carregando as variáveis globais…",
    titulo: "Variáveis globais",
    dica: "Valem em todas as coleções. Coleção e ambiente têm prioridade se o nome se repetir.",
    vazio:
      "Nenhuma variável global ainda. Use para o que é seu, como um token pessoal.",
    postmanDicaComSecretas:
      "O arquivo exportado leva os valores secretos em texto puro. Guarde-o como uma senha.",
    importarDoPostman: "Importar do Postman",
    exportarParaOPostman: "Exportar para o Postman",
    importadas: "Variáveis globais importadas.",
    totalAgora: (n: number) =>
      n === 1 ? "1 variável agora." : `${n} variáveis agora.`,
    importacaoComAvisos: "A importação deixou avisos.",
    avisoEMais: (mensagem: string, n: number) => `${mensagem} (e mais ${n})`,
    // O que a mescla fez com cada chave, em "2 novas, 1 alterada.".
    relato: {
      novas: (n: number) => (n === 1 ? "1 nova" : `${n} novas`),
      preenchidas: (n: number) =>
        n === 1 ? "1 preenchida" : `${n} preenchidas`,
      alteradas: (n: number) => (n === 1 ? "1 alterada" : `${n} alteradas`),
      iguais: (n: number) => (n === 1 ? "1 igual" : `${n} iguais`),
      removidas: (n: number) => (n === 1 ? "1 removida" : `${n} removidas`),
    },
  },

  mcp: {
    servidorTitulo: "Servidor MCP",
    servidorDica:
      "Expõe suas coleções, ambientes, execuções e mocks para agentes de IA locais via stdio, sem gravar o token nos arquivos de configuração.",
    somenteLeitura: "Modo somente leitura (-read-only)",
    somenteLeituraDica:
      "Registra apenas ferramentas de leitura, impedindo que a IA altere coleções ou execute requisições.",
    avisoGerenciado:
      "Em execução pela extensão do VS Code: o comando salvo nos apps de IA aponta para o Resqui padrão; o servidor MCP detecta automaticamente o workspace pelo diretório de trabalho e permite alternar com list_workspaces e select_workspace.",
    instanciasTitulo: "Instâncias e workspaces ativos",
    instanciasDica:
      "O servidor MCP escolhe automaticamente a janela do VS Code pelo diretório atual ou aceita list_workspaces e select_workspace.",
    instanciaVSCode: "VS Code",
    instanciaDesktop: "Desktop",
    instanciaAtual: "Atual",
    semWorkspace: "Instância principal (sem pasta de workspace associada).",
    clientesTitulo: "Aplicativos de IA neste computador",
    clientesDica:
      'Adiciona ou remove apenas a entrada "resqui", preservando os demais servidores MCP já configurados.',
    indisponivel: "Configuração automática de MCP indisponível neste processo.",
    statusConfigurado: "Configurado",
    statusDetectado: "Detectado",
    statusDesatualizado: "Desatualizado",
    badgeSomenteLeitura: "Somente leitura",
    configurar: "Configurar",
    atualizar: "Atualizar",
    remover: "Remover",
    removerAria: (nome: string) => `Remover o Resqui de ${nome}`,
    configuradoSucesso: (nome: string) => `Resqui configurado em ${nome}.`,
    removidoSucesso: (nome: string) => `Resqui removido de ${nome}.`,
    erroAoCarregar: "Não foi possível verificar os aplicativos de IA.",
    erroAoConfigurar: (nome: string) => `Não foi possível configurar ${nome}.`,
    erroAoRemover: (nome: string) => `Não foi possível remover de ${nome}.`,
    erroJsonInvalido:
      "Este arquivo não é um JSON válido (por exemplo, contém comentários) e não foi alterado. Use o snippet manual abaixo.",
    dicaReiniciar:
      "Reinicie o aplicativo de IA após configurar para carregar as ferramentas do Resqui.",
    manualTitulo: "Configuração manual (JSON)",
    manualDica:
      "Use este trecho em qualquer outro cliente compatível com MCP via stdio.",
    copiarSnippet: "Copiar JSON",
    snippetCopiado: "Configuração JSON copiada.",
    erroAoCopiar: "Não foi possível copiar para a área de transferência.",
  },
};
