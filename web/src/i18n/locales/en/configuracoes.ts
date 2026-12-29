import type { configuracoes as base } from "../pt-BR/configuracoes.ts";

// O diálogo de configurações e as abas dele, em inglês americano. A forma vem do pt-BR.
export const configuracoes: typeof base = {
  dialogo: {
    descricao: "Settings for Resqui and the open collection.",
  },

  abas: {
    execucao: "Run options",
    scripts: "Scripts",
    globais: "Globals",
    mock: "Mock",
    ia: "AI",
    mcp: "MCP",
  },

  nenhumaColecao: "No collection selected.",

  colecao: {
    erroAoSalvar: "Could not save the collection.",
    descricaoPlaceholder:
      "What this collection is for, common parameters, warnings. Markdown is supported.",
    variaveis: "Collection variables",
    variaveisDica:
      "Use as {{name}} in the request. The active environment overrides these values.",
    variaveisVazio:
      "No variables. A value can reference another one, like {{host}}/v1.",
    headers: "Collection headers",
    headersDica: "Sent with every request in the collection.",
    header: "Header",
    headersVazio: "No default headers.",
    auth: "Default authentication",
    authDica: "Applied to the folders and requests that inherit it.",
  },

  ambientes: {
    erroAoCriar: "Could not create the environment.",
    erroAoRemover: "Could not delete the environment.",
    erroAoSalvar: "Could not save the environment.",
    introducao: "The active environment overrides the collection variables.",
    novo: "New environment",
    novoPlaceholder: "e.g., production, staging",
    vazio:
      "No environments yet. Create one to switch variables without editing the requests.",
    variaveisDe: (nome: string) => `Variables in “${nome}”`,
    excluir: "Delete environment",
    excluirTitulo: (nome: string) => `Delete the environment “${nome}”?`,
    excluirDescricao: "Its variables will be deleted. This cannot be undone.",
    variaveisVazio: "No variables in this environment.",
  },

  execucao: {
    erroAoSalvar: "Could not save the run options.",
    introducao: "Collection defaults. Each request can change them in Options.",
  },

  scripts: {
    erroAoSalvar: "Could not save the collection's scripts.",
  },

  redeLocal: {
    titulo: "Local network",
    dica: "By default, Resqui and mocks respond only on localhost (127.0.0.1).",
    liberar: "Allow on local network",
    liberarDica:
      "When enabled, exposes the API, interface, and mocks on the network.",
    enderecos: "Available network addresses",
    semEnderecos: "No network address detected on this machine.",
    copiar: "Copy address",
    copiado: "Address copied.",
    erroAoCopiar: "Could not copy the address.",
    gerenciado: "Unavailable when managed by the VS Code extension.",
    indisponivel: "Local network settings are unavailable in this process.",
    ativado: "Local network access enabled.",
    desativado: "Access restricted back to localhost.",
    erroAoCarregar: "Could not load local network status.",
    erroAoSalvar: "Could not change local network access.",
  },

  atualizacoes: {
    titulo: "Updates",
    dica: "Checks only the latest public release.",
    verificarAutomaticamente: "Check automatically",
    verificarAutomaticamenteDica:
      "When enabled, checks for a new version on startup and periodically.",
    versaoAtual: (v: string) => `Current version: v${v}`,
    verificarAgora: "Check now",
    verificando: "Checking…",
    atualizado: "You are on the latest version.",
    novaVersao: (v: string) => `New version available: v${v}`,
    verRelease: "View release",
    dispensar: "Dismiss notice",
    gerenciado: "Unavailable when managed by the VS Code extension.",
    indisponivel: "Update checking is unavailable in this process.",
    ativado: "Automatic update checks enabled.",
    desativado: "Automatic update checks disabled.",
    erroAoCarregar: "Could not load update status.",
    erroAoSalvar: "Could not change update check setting.",
    erroAoVerificar: "Could not check for updates right now.",
  },

  transporte: {
    titulo: "Proxy and certificates (TLS / mTLS)",
    dica: "Global settings saved in config.json for all collections.",
    proxyUrl: "HTTP/HTTPS/SOCKS5 proxy",
    proxyPlaceholder: "http://127.0.0.1:8888",
    noProxy: "Bypass proxy for (no_proxy)",
    noProxyPlaceholder: "localhost,127.0.0.1,.internal",
    extraCa: "Custom CA (PEM file)",
    extraCaPlaceholder: "/path/to/internal-ca.pem",
    certificadosCliente: "Client certificates (mTLS)",
    certificadosDica:
      "Pick a cert/key pair per host (exact, *.domain.com, or *).",
    adicionarCert: "Add",
    removerCert: "Remove certificate",
    host: "Host",
    hostPlaceholder: "*.internal.api or *",
    certFile: "PEM certificate",
    certPlaceholder: "/path/client.pem",
    keyFile: "PEM private key",
    keyPlaceholder: "/path/client.key",
    passphrase: "Private key passphrase",
    passphrasePlaceholder: "Passphrase (optional, for encrypted key)",
    salvar: "Save",
    salvo: "Proxy and certificate settings saved.",
    erroAoCarregar: "Could not load transport settings.",
    erroAoSalvar: "Could not save transport settings.",
  },

  globais: {
    erroAoSalvar: "Could not save the global variables.",
    erroAoCarregar: "Could not load the global variables.",
    erroAoImportar: "Could not import the global variables.",
    erroAoExportar: "Could not export the global variables.",
    carregando: "Loading the global variables…",
    titulo: "Global variables",
    dica: "They apply to every collection. If a name repeats, the collection and environment take priority.",
    vazio:
      "No global variables yet. Use them for what is yours, like a personal token.",
    postmanDicaComSecretas:
      "The exported file carries secret values in plain text. Treat it like a password.",
    importarDoPostman: "Import from Postman",
    exportarParaOPostman: "Export to Postman",
    importadas: "Global variables imported.",
    totalAgora: (n: number) =>
      n === 1 ? "1 variable now." : `${n} variables now.`,
    importacaoComAvisos: "The import finished with warnings.",
    avisoEMais: (mensagem: string, n: number) => `${mensagem} (and ${n} more)`,
    relato: {
      novas: (n: number) => `${n} new`,
      preenchidas: (n: number) => `${n} filled`,
      alteradas: (n: number) => `${n} changed`,
      iguais: (n: number) => `${n} unchanged`,
      removidas: (n: number) => `${n} removed`,
    },
  },

  mcp: {
    servidorTitulo: "MCP server",
    servidorDica:
      "Exposes your collections, environments, runs and mocks to local AI agents over stdio without storing your token in config files.",
    somenteLeitura: "Read-only mode (-read-only)",
    somenteLeituraDica:
      "Registers only read tools, preventing the AI from changing collections or running requests.",
    avisoGerenciado:
      "Running inside the VS Code extension: the saved command points to the default Resqui binary; the MCP server auto-detects the workspace from the working directory and supports switching via list_workspaces and select_workspace.",
    instanciasTitulo: "Active instances and workspaces",
    instanciasDica:
      "The MCP server automatically picks the VS Code window from the current directory, or lets agents switch via list_workspaces and select_workspace.",
    instanciaVSCode: "VS Code",
    instanciaDesktop: "Desktop",
    instanciaAtual: "Current",
    semWorkspace: "Primary instance (no workspace folder attached).",
    clientesTitulo: "AI apps on this computer",
    clientesDica:
      'Adds or removes only the "resqui" entry, keeping all other MCP servers intact.',
    indisponivel: "Automatic MCP setup is not available in this process.",
    statusConfigurado: "Configured",
    statusDetectado: "Detected",
    statusDesatualizado: "Outdated",
    badgeSomenteLeitura: "Read-only",
    configurar: "Configure",
    atualizar: "Update",
    remover: "Remove",
    removerAria: (nome: string) => `Remove Resqui from ${nome}`,
    configuradoSucesso: (nome: string) => `Resqui configured in ${nome}.`,
    removidoSucesso: (nome: string) => `Resqui removed from ${nome}.`,
    erroAoCarregar: "Could not inspect AI apps.",
    erroAoConfigurar: (nome: string) => `Could not configure ${nome}.`,
    erroAoRemover: (nome: string) => `Could not remove from ${nome}.`,
    erroJsonInvalido:
      "This file is not valid JSON (for example, it contains comments) and was not modified. Use the manual snippet below.",
    dicaReiniciar: "Restart the AI app after configuring to load Resqui tools.",
    manualTitulo: "Manual configuration (JSON)",
    manualDica: "Use this snippet in any other stdio-compatible MCP client.",
    copiarSnippet: "Copy JSON",
    snippetCopiado: "JSON configuration copied.",
    erroAoCopiar: "Could not copy to the clipboard.",
  },
};
