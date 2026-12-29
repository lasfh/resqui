# Resqui

Cliente de APIs e plataforma de mocks _local-first_, distribuído como um **binário único**: backend em Go com interface React (`shadcn/ui`) embutida.

Funciona como aplicativo de bandeja no **macOS, Linux e Windows**, como **extensão para o VS Code** (e Open VSX) e como **servidor MCP** para agentes de IA.

## Principais recursos

- **Protocolos**: HTTP/1.1, HTTP/2 e HTTP/3, **GraphQL**, **gRPC** (unário e streaming, via _Server Reflection_ ou arquivos `.proto`), **SSE** e **WebSocket**.
- **Organização e herança**: coleções e pastas aninhadas com ordenação livre, herança de headers, autenticação e scripts, além de cookie jar por coleção.
- **Variáveis e autenticação**: 5 escopos (`local`, `dados`, `ambiente`, `coleção`, `global`), variáveis dinâmicas e secretas, e 14 esquemas de autenticação (incluindo **OAuth 2.0 com PKCE**).
- **Scripts `pm.*`**: pré-requisição e testes em sandbox JavaScript compatíveis com o Postman, com marcação de erro na linha de origem.
- **Fluxos, rodadas e benchmark**: encadeamento de requisições com captura de variáveis (**Fluxos**), **Rodada de coleção** com iterações e arquivo de dados (JSON/CSV), e **Mini Benchmark / Teste de carga rápido** (concorrência, RPS, vazão e percentis `p50`, `p75`, `p90`, `p95`, `p99`).
- **Mocks e serviços em contêiner**:
  - Mocks fixos e mocks com código JavaScript (HTTP, SSE e WebSocket, com estado em memória e temporizadores) executados em subprocesso isolado (`resqui mock-worker`).
  - Seletor direto de mock de destino na requisição (`X-Resqui-Mock`) ao apontar para o host do servidor mock, além de _proxy fallback_ (com descompressão gzip).
  - Modal dedicado de **Inspetor ao vivo** acessível pelo rodapé.
  - **Serviços em contêiner** (Docker/Podman) em qualquer linguagem: um contêiner por serviço (`--init`) com porta aleatória publicada apenas em `127.0.0.1` atrás do proxy central do servidor mock, sem rede externa por padrão.
- **IA opcional (nuvem ou local)**: suporte a **Claude (Anthropic)**, **OpenAI**, **Gemini (Google)**, **LM Studio** e **Ollama** para gerar mocks, criar/ajustar serviços em contêiner e gerar corpos de requisição (`Body`) a partir de especificações OpenAPI/Swagger.
- **Agentes de IA (`resqui mcp`)**: configuração em 1 clique em **Configurações → MCP** (Claude Desktop, Claude Code, Cursor, Windsurf, VS Code, Antigravity e Gemini CLI), descoberta automática de múltiplos workspaces do VS Code e modo `-read-only`.
- **Extensão para o VS Code**: interface em aba do editor, sincronização automática de arquivos Swagger/OpenAPI (com deduplicação de irmãos `.json`/`.yaml`), _CodeLens_ nas operações, acompanhamento das cores do tema do editor e `resqui.autoStart` (`always`, `whenUsed`, `never`). Veja [`vscode/README.md`](vscode/README.md).
- **Importação, exportação e geração de código**: Postman v2.1, OpenAPI 3.x, Swagger 2.0, cURL e formato próprio do Resqui; geração de código em 10 alvos.
- **Idiomas**: português do Brasil (`pt-BR`), inglês (`en`) e espanhol (`es`) na interface, na API, na CLI, na bandeja e no MCP.

## Instalação

### Pacotes de release

Os pacotes são publicados pelo workflow [`.github/workflows/release.yml`](.github/workflows/release.yml) em tags `v*`, todos acompanhados de `checksums.txt` (SHA-256). Mais detalhes em [`packaging/README.md`](packaging/README.md).

- **macOS (`arm64`, `amd64`)**: `.dmg` e `.app.zip` (instale em `/Applications/Resqui.app`).
- **Linux (`amd64`, `arm64`)**: `.deb`, `.rpm`, `.tar.gz` ou instalação direta via `install.sh`.
- **Windows (`amd64`, `arm64`)**: instalador `-setup.exe` (Inno Setup 6, sem exigir Admin e com opção de `PATH`) ou `.zip` portátil.
- **Editores (`darwin-*`, `linux-*`, `win32-*`)**: pacotes `.vsix` por plataforma para VS Code Marketplace e Open VSX.

### Compilando do código-fonte

Requisitos: **Go 1.27+** e **Node.js 22.18+**.

```sh
make deps      # instala dependências de Go, web/ e vscode/
make run       # compila tudo e sobe em http://localhost:7378
make build     # gera o binário autocontido em bin/resqui
make install   # macOS: empacota Resqui.app e copia para /Applications
make vscode    # compila binário em vscode/bin e prepara a extensão
```

Abrir o **Resqui** quando já há uma instância rodando na mesma porta não sobe um segundo servidor: ele reabre a interface da instância existente no navegador.

## Linha de comando

### Servidor (`resqui`)

```sh
resqui -addr 127.0.0.1:9000 -db ./meus-testes.db -v
```

| Flag         | Padrão                                 | Descrição                                                                  |
| ------------ | -------------------------------------- | -------------------------------------------------------------------------- |
| `-addr`      | `127.0.0.1:7378`                       | Endereço de escuta em loopback (endereços fora de localhost são recusados) |
| `-db`        | `<config do usuário>/resqui/resqui.db` | Caminho do banco SQLite                                                    |
| `-token`     | `RESQUI_TOKEN`, ou arquivo `token`     | Token mestre de acesso à API                                               |
| `-no-token`  | desligado                              | Desliga a exigência de token                                               |
| `-hosts`     | —                                      | Nomes de `Host` extras aceitos além de `localhost` e IPs                   |
| `-open`      | ligado (com bandeja)                   | Abre a interface no navegador ao iniciar (use `-open=false` para desativar) |
| `-no-tray`   | desligado                              | Não mostra o ícone na bandeja (servidor/CI)                                |
| `-lang`      | do ambiente                            | `pt-BR`, `en` ou `es`                                                      |
| `-workspace` | —                                      | Pasta de workspace associada à instância para descoberta MCP (repetível)   |
| `-managed`   | desligado                              | Modo gerenciado por outro programa (extensão do VS Code)                   |
| `-embed`     | —                                      | Permite emoldurar a interface; único valor aceito: `vscode`                |
| `-dev`       | desligado                              | Libera CORS apenas para o Vite (`localhost:5173`)                          |
| `-v`         | desligado                              | Log detalhado                                                              |

Variáveis de ambiente aceitas pelo servidor: `RESQUI_TOKEN` (evita expor o token em `ps`) e `RESQUI_LANG` (idioma padrão quando `-lang` não é informado).

No modo `-managed`, o servidor desativa bandeja e `-open`, imprime uma única linha JSON `{"event":"ready","url":"...","version":"..."}` no `stdout` quando pronto e encerra ao fechar o `stdin`.

### Servidor MCP (`resqui mcp`)

Liga um agente de IA à instância já ativa (ou descobre automaticamente a janela do VS Code correspondente ao diretório atual):

| Flag         | Padrão                                 | Descrição                                                                     |
| ------------ | -------------------------------------- | ----------------------------------------------------------------------------- |
| `-addr`      | `127.0.0.1:7378`                       | Endereço da instância do Resqui (ignora descoberta se passado explicitamente) |
| `-workspace` | —                                      | Caminho do workspace para selecionar a instância do VS Code                   |
| `-db`        | `<config do usuário>/resqui/resqui.db` | Banco usado para localizar o arquivo `token`                                  |
| `-token`     | arquivo `token`                        | Token de acesso à API                                                         |
| `-read-only` | desligado                              | Expõe apenas ferramentas que não alteram dados nem disparam ações             |
| `-max-body`  | `8192`                                 | Limite em bytes de corpo de resposta retornado por ferramenta                 |
| `-lang`      | do ambiente                            | `pt-BR`, `en` ou `es`                                                         |
| `-v`         | desligado                              | Log detalhado no `stderr`                                                     |

Os subcomandos internos `resqui mock-worker` (subprocesso dos mocks JS) e `resqui service-reaper` (limpeza de contêineres de serviço caso o processo principal caia) são gerenciados automaticamente pelo próprio binário.

## Segurança

- **Loopback por padrão (IPv4 e IPv6)**: a API e os mocks iniciam restritos a `127.0.0.1` e `[::1]`, sem exposição na rede local. A opção **Liberar na rede local** em **Configurações → Geral** é centralizada em `config.json` (junto às demais preferências da máquina) e reinicia a escuta em `:<porta>` somente quando habilitada (recusada em instâncias gerenciadas e pelo MCP).
- **Token mestre fora do HTML**: o token mestre fica em arquivo `token` (`0600`) ao lado do banco (ou em `RESQUI_TOKEN`) e nunca é embutido no HTML, em `window` ou na URL.
  - No navegador, o acesso usa cookie efêmero `HttpOnly; SameSite=Strict; Path=/api` (`resqui_session`) mais o header `X-Resqui-Client: 1`; a abertura pelo app troca um código descartável de uso único em `/auth/callback`.
  - No VS Code, o processo Node da extensão troca `RESQUI_TOKEN` por um `sessionToken` efêmero em `POST /api/auth/session` e o entrega apenas em memória via `postMessage`.
- **Proteção contra DNS rebinding e SSRF**: requisições com `Host` desconhecido recebem `421`, e nenhuma requisição disparada pelo Resqui (Enviar, fluxos, rodadas, `pm.sendRequest`, WebSocket, SSE, OAuth 2.0 ou proxy fallback dos mocks) alcança a porta da própria API.
- **Isolamento de execução**:
  - Scripts `pm.*` rodam em sandbox JavaScript sem acesso a disco, processo, ambiente ou rede direta.
  - Mocks com código rodam sempre em subprocesso local isolado (`resqui mock-worker`), com ambiente vazio, teto de memória, protocolo JSON via `stdin`/`stdout` e perfil Seatbelt no macOS.
  - Serviços em contêiner rodam sem rede externa por padrão (`--network none`), com porta aleatória em `127.0.0.1` e limpeza via `resqui service-reaper`; **Permitir internet** é escolha explícita do usuário.
  - Coleções e serviços importados ou criados por agentes MCP entram em quarentena até você clicar em **Confiar**.
- **Dados locais**: chaves de provedores de IA são salvas no chaveiro do sistema operacional (Keychain no macOS, Secret Service/D-Bus no Linux e Credential Manager no Windows) com escopo por banco, com fallback automático para o SQLite quando o chaveiro estiver indisponível ou desativado (`RESQUI_DISABLE_KEYRING=1`). Tokens, variáveis e demais dados ficam em texto claro no SQLite local (diretório padrão `0700`, banco novo `0600`). Marcar uma variável como secreta oculta o valor na interface e no MCP, mas não cifra o arquivo.

## Arquitetura

O backend segue Clean Architecture + Arquitetura Hexagonal com fronteiras validadas por testes em `internal/adapter/inbound/http/server`:

```
cmd/resqui/                 binário único: flags, servidor, `resqui mcp`, `mock-worker` e `service-reaper`
internal/
  domain/                   regras e entidades puras (collection, environment, execution, flow, grpc,
                            benchmark, mock, service, ai, mcpsetup, network, script, variable, redact, i18n...)
  application/              casos de uso e orquestração (engine, suiteengine, llm, mockgen e serviços por recurso)
  adapter/
    inbound/                http/ (dto, handler, middleware, routes, server), mcp/ e tray/
    outbound/               sqlite/, preferences/, httpclient/, grpcclient/, auth/, script/,
                            mockserver/, mockjs/, oci/, containerservice/, llm/, mcpsetup/ e format/
  infrastructure/           config/, loopback/, instances/, logging/, i18n/catalog/ e assets/
web/                        interface React, Vite, Tailwind e shadcn/ui
vscode/                     extensão para VS Code (TypeScript, sem dependências de runtime)
packaging/                  empacotamento macOS, Linux, Windows e VSIX
```

Documentação complementar:

- [`vscode/README.md`](vscode/README.md) — detalhes da extensão para VS Code.
- [`packaging/README.md`](packaging/README.md) — artefatos de distribuição e publicação de releases.

## Desenvolvimento e testes

Em dois terminais, com hot reload no frontend:

```sh
make dev-api   # API em 127.0.0.1:7378 com -dev
make dev-web   # Vite em localhost:5173 com proxy de /api
```

Principais alvos do `Makefile`:

```sh
make check              # gofmt, vet (macOS/Linux/Windows), go test -race, i18n, frontend e vscode-check
make test               # testes Go com LDFLAGS de versão
make i18n-check         # texto solto na interface e cobertura do catálogo do servidor
make vscode-check       # tipos, testes de unidade e paridade dos textos da extensão
make vscode-integracao  # teste dentro de um VS Code real com perfil temporário
make servicos-teste     # testes de serviços em contêiner usando o Docker local
make dmg                # gera .dmg e .app.zip em dist/ (macOS)
make vscode-pacote      # gera .vsix da plataforma atual em dist/
```
